// Package occupancy 统一管理 Antigravity 与 Codex 引擎的会话占用探测、
// 设备归属识别、会话交接、托管释放与外部进程强杀。
package occupancy

import (
	"cmp"
	"context"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/dzshzx/Zeta/helper/agystore"
	"github.com/dzshzx/Zeta/helper/locales"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

// ErrSharedServer：会话开在 agy 的共享 server 里，从外面结束不了单个会话，只能在打开它的终端或 Agent View 里退出。
// ErrCodexSharedServer 是 Codex 的：会话开在常驻后台服务或 IDE 起的 app-server 里。
var (
	ErrSharedServer      = locales.Err("errAgySharedServer")
	ErrCodexSharedServer = locales.Err("errCodexSharedServer")
)

const (
	defaultHandoffGrace = 15 * time.Second
	defaultReleaseGrace = 10 * time.Second
	defaultEndGrace     = 10 * time.Second
	defaultPollInterval = 100 * time.Millisecond
	defaultSigtermWait  = 5 * time.Second
	defaultSigkillWait  = 2 * time.Second
)

// Holder 表示一个正在占用某个会话的存活进程。
type Holder struct {
	PID        int
	Start      string
	Session    string
	Status     string
	WaitingFor string
	HostDir    string
	Entrypoint string
	Harness    string
	// Cwd 是进程当前工作目录（Linux 经 /proc/<pid>/cwd 读取，不可读或已删除时为空）。
	Cwd     string
	OwnHost bool
	// Delegated 表示该进程是 Zeta 核心托管的无头跨工具委派子会话（ZETA_DELEGATED=1），不得泄漏进顶层对等发现。
	Delegated bool
	// Shared：占着会话的是一个进程托管多个会话的服务：agy 的共享 server（见 agystore.SharedServerCommand），
	// 或 Codex 的 app-server（常驻后台服务、IDE 起的，见 codexWriterHolders）。
	// 会话确实被占着（agy acp 恢复它不会报错，但两边各写各的、历史分叉；Codex 直接拒绝恢复），却不能向这个进程发信号：会连带结束别的会话。
	Shared bool
	// unattached：共享 server 没持锁、只开着会话库、摘要说在跑才认出来的（见 agystore.SharedServerSessions）
	unattached bool
}

// ScanOptions 控制扫描存活占用时的附加查询开关。
type ScanOptions struct {
	WithHost   bool
	WithStatus bool
}

// HostedProcess 表示 Zeta 某个包正在运行的托管进程。
type HostedProcess struct {
	Dir     string
	Package string
	PID     int
	Harness string
	Session string
	Device  Device
}

// HostBackend 抽象 Zeta 托管进程目录的读取、忙闲判断与释放动作。
type HostBackend interface {
	ListHosts() []HostedProcess
	SessionOf(dir string) string
	DeviceOf(dir string) Device
	IsBusy(dir string) bool
	RequestRelease(dir string) error
}

// Config 是创建 Manager 所需的目录、托管后端与超时参数。
type Config struct {
	Home         string
	Package      string
	AgyDir       string
	Host         HostBackend
	Tailscale    *TailscaleResolver
	HandoffGrace time.Duration
	ReleaseGrace time.Duration
	EndGrace     time.Duration
}

// Manager 是会话占用探测与交接模块的单一入口。
type Manager struct {
	cfg            Config
	ownHostsPrefix string
	tailscale      *TailscaleResolver

	proc         procTable
	agyStatus    func(agyDir, session string) string
	now          func() time.Time
	sleep        func(time.Duration)
	pollInterval time.Duration
	sigtermWait  time.Duration
	sigkillWait  time.Duration
}

// New 根据 cfg 创建占用管理器，未指定的超时和依赖使用默认值。
func New(cfg Config) *Manager {
	cfg.Home = strings.TrimRight(cfg.Home, "/")
	if cfg.Package == "" {
		cfg.Package = "zeta"
	}
	if cfg.HandoffGrace <= 0 {
		cfg.HandoffGrace = defaultHandoffGrace
	}
	if cfg.ReleaseGrace <= 0 {
		cfg.ReleaseGrace = defaultReleaseGrace
	}
	if cfg.EndGrace <= 0 {
		cfg.EndGrace = defaultEndGrace
	}
	ts := cfg.Tailscale
	if ts == nil {
		ts = DefaultTailscale
	}
	return &Manager{
		cfg:            cfg,
		ownHostsPrefix: filepath.Join(cfg.Home, ".cache", cfg.Package, "hosts") + string(filepath.Separator),
		tailscale:      ts,
		proc:           osProc{},
		agyStatus:      agystore.SessionRunStatus,
		now:            time.Now,
		pollInterval:   defaultPollInterval,
		sigtermWait:    defaultSigtermWait,
		sigkillWait:    defaultSigkillWait,
	}
}

// Holders 返回当前存活的全部会话占用进程。
func (m *Manager) Holders(opts ScanOptions) []Holder {
	return m.scanHolders(opts)
}

// OutsideHolders 返回本包之外（终端或其他包托管）且带有会话号的占用进程。
func (m *Manager) OutsideHolders(withStatus bool) []Holder {
	var out []Holder
	for _, h := range m.scanHolders(ScanOptions{WithHost: true, WithStatus: withStatus}) {
		if h.Session != "" && !h.OwnHost {
			out = append(out, h)
		}
	}
	return out
}

// HostedHolders 返回所有 Zeta 包托管的、占着会话 session 的进程。
func (m *Manager) HostedHolders(session string) []Holder {
	var out []Holder
	for _, h := range m.scanHolders(ScanOptions{WithHost: true}) {
		if h.HostDir != "" && h.Session == session {
			out = append(out, h)
		}
	}
	return out
}

// ListMarks 是单次占用扫描产出的列表标记：各会话的进程身份、外部占用集合与共享服务占用（sessionID -> 说明文案键，未知工具为空串）。
type ListMarks struct {
	Owners   map[string]string
	External map[string]bool
	Shared   map[string]string
}

// SessionOwners 与订阅使用相同的托管去重规则，避免将 host-run 和工具进程当成两次启动。
func (m *Manager) SessionOwners() map[string]string {
	return m.SessionMarks().Owners
}

// SessionMarks 同一次扫描同时取得进程身份、外部占用集合与共享服务占用集合。
func (m *Manager) SessionMarks() ListMarks {
	out := ListMarks{
		Owners:   map[string]string{},
		External: map[string]bool{},
		Shared:   map[string]string{},
	}
	for _, h := range m.scanHolders(ScanOptions{WithHost: true}) {
		if h.Session == "" {
			continue
		}
		if !h.OwnHost {
			out.External[h.Session] = true
		}
		if h.Shared {
			code, _ := sharedServer(h.Harness)
			if prev, exists := out.Shared[h.Session]; !exists || (prev == "" && code != "") {
				out.Shared[h.Session] = code
			}
		}
		owner := strconv.Itoa(h.PID) + "/" + h.Start
		if prev := out.Owners[h.Session]; prev == "" || owner < prev {
			out.Owners[h.Session] = owner
		}
	}
	return out
}

// Query 查询会话 session 被本包之外占用的状态、应用与设备归属。
func (m *Manager) Query(session string) sessionproto.Occupancy {
	holders, top := m.occupied(session)
	if len(holders) == 0 {
		return sessionproto.Occupancy{HandsOver: true}
	}
	status := statusOf(top)
	where := m.DeviceOf(top)
	harness := top.Harness
	sharedIdx := slices.IndexFunc(holders, isShared)
	shared := sharedIdx >= 0
	res := sessionproto.Occupancy{
		Status:    &status,
		HandsOver: !shared && handsOver(harness, status),
		App:       appOf(top),
		Harness:   harness,
		Device:    where.Name,
		Local:     where.Local,
	}
	if shared {
		res.Shared = true
		if code, _ := sharedServer(holders[sharedIdx].Harness); code != "" {
			res.SharedNoteCode, res.SharedNote = code, locales.Msg{Key: code}.String()
		}
	}
	if status == sessionproto.StatusWaiting && top.WaitingFor != "" {
		waiting := top.WaitingFor
		res.WaitingFor = &waiting
	}
	return res
}

// HandOff 将会话 session 从本包之外接管到当前包：空闲或等确认时通知退出并等待，忙时不动，开在共享服务（agy 共享 server、Codex app-server）里时也不动。
func (m *Manager) HandOff(session string) sessionproto.Handoff {
	res, _ := m.HandOffContext(context.Background(), session)
	return res
}

// HandOffContext 同 HandOff，等待期间响应 ctx 取消，避免核心交班排空被外部进程退出的宽限期阻塞。
func (m *Manager) HandOffContext(ctx context.Context, session string) (sessionproto.Handoff, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return sessionproto.Handoff{}, err
	}
	holders, top := m.occupied(session)
	if len(holders) == 0 {
		return sessionproto.Handoff{Handed: true}, nil
	}
	status := statusOf(top)
	if !canHandOver(holders, top) {
		return sessionproto.Handoff{Status: &status}, nil
	}
	var terminal, hosted []Holder
	for _, h := range holders {
		if h.HostDir != "" {
			hosted = append(hosted, h)
		} else {
			terminal = append(terminal, h)
		}
	}
	signaled := m.signalHolders(terminal, syscall.SIGINT)
	m.endHostedContext(ctx, hosted)
	if err := ctx.Err(); err != nil {
		return sessionproto.Handoff{}, err
	}
	if len(m.waitGoneContext(ctx, signaled, m.cfg.HandoffGrace)) > 0 {
		if err := ctx.Err(); err != nil {
			return sessionproto.Handoff{}, err
		}
		stuck := sessionproto.StatusStuck
		return sessionproto.Handoff{Status: &stuck}, nil
	}
	return sessionproto.Handoff{Handed: true}, nil
}

// EndElsewhere 强制结束本包之外占着会话 session 的进程（先 SIGTERM，超时后 SIGKILL），返回发出信号的进程数。
// 会话开在 agy 共享 server 里时不动它，返回 ErrSharedServer；开在 Codex 的 app-server 里时返回 ErrCodexSharedServer。
func (m *Manager) EndElsewhere(session string) (int, error) {
	return m.EndElsewhereContext(context.Background(), session)
}

// EndElsewhereContext 同 EndElsewhere，等待进程退出期间响应 ctx 取消。
func (m *Manager) EndElsewhereContext(ctx context.Context, session string) (int, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	var holders []Holder
	for _, h := range m.OutsideHolders(false) {
		if h.Session != session {
			continue
		}
		if h.Shared {
			_, err := sharedServer(h.Harness)
			return 0, err
		}
		holders = append(holders, h)
	}
	signaled := m.signalHolders(holders, syscall.SIGTERM)
	m.escalateContext(ctx, signaled, m.cfg.EndGrace, syscall.SIGKILL)
	if err := ctx.Err(); err != nil {
		return len(signaled), err
	}
	return len(signaled), nil
}

// ReleaseHosted 释放所有 Zeta 包占着会话 session 的空闲托管进程；任一进程正忙时不动并返回 busy=true。
// 当前进程的祖先进程不会被释放。
func (m *Manager) ReleaseHosted(session string) (released int, busy bool) {
	skip := m.ancestors(m.proc.SelfPID())
	holders := m.releasableHolders(session, skip)
	for _, h := range holders {
		if m.cfg.Host != nil && m.cfg.Host.IsBusy(h.HostDir) {
			return 0, true
		}
	}
	m.endHosted(holders)
	return len(holders), false
}

func (m *Manager) releasableHolders(session string, skip map[int]bool) []Holder {
	var out []Holder
	for _, h := range m.HostedHolders(session) {
		if !skip[h.PID] {
			out = append(out, h)
		}
	}
	return out
}

// EndOwnHosted 结束本包托管、占着会话 session 的进程并等待退出，返回结束的进程数。
func (m *Manager) EndOwnHosted(session string) int {
	return m.EndOwnHostedContext(context.Background(), session)
}

// EndOwnHostedContext 同 EndOwnHosted，等待退出期间响应 ctx 取消。
func (m *Manager) EndOwnHostedContext(ctx context.Context, session string) int {
	if ctx != nil && ctx.Err() != nil {
		return 0
	}
	own := slices.DeleteFunc(m.HostedHolders(session), func(h Holder) bool { return !h.OwnHost })
	m.endHostedContext(ctx, own)
	return len(own)
}

// Active 报告会话 session 是否被外部进程占用，或被本包托管进程占用且处于忙/等确认状态。
func (m *Manager) Active(session string) bool {
	for _, h := range m.scanHolders(ScanOptions{WithHost: true, WithStatus: true}) {
		if h.Session == session && (!h.OwnHost || busyStatus(h.Status)) {
			return true
		}
	}
	return false
}

// PathOccupants 返回当前存活的会话持有者中，工作目录等于或位于 path 之下的非当前进程列表。
// 返回完整 Holder（保留 Delegated、Shared、OwnHost、HostDir、Status、Cwd 等字段），供调用方区分占用类型。
func (m *Manager) PathOccupants(path string) []Holder {
	return FilterPathOccupants(path, m.scanHolders(ScanOptions{WithHost: true, WithStatus: true}), m.proc.SelfPID())
}

// FilterPathOccupants 从 holders 中筛选工作目录等于或位于 path 之下、且 PID 不等于 selfPID 的持有者。
// selfPID <= 0 时按当前进程 os.Getpid() 排除；目标路径与各持有者 Cwd 均经 EvalSymlinks + filepath.Clean 归一化。
func FilterPathOccupants(path string, holders []Holder, selfPID int) []Holder {
	target := normalizePath(path)
	if target == "" {
		return nil
	}
	if selfPID <= 0 {
		selfPID = os.Getpid()
	}
	var out []Holder
	for _, h := range holders {
		if h.PID == selfPID || h.Cwd == "" {
			continue
		}
		if isSameOrWithin(target, normalizePath(h.Cwd)) {
			out = append(out, h)
		}
	}
	return out
}

func normalizePath(p string) string {
	p = strings.TrimSpace(p)
	if p == "" {
		return ""
	}
	if abs, err := filepath.Abs(p); err == nil {
		p = abs
	}
	p = filepath.Clean(p)
	if resolved, err := filepath.EvalSymlinks(p); err == nil {
		p = filepath.Clean(resolved)
	}
	return p
}

func isSameOrWithin(target, candidate string) bool {
	if target == "" || candidate == "" {
		return false
	}
	rel, err := filepath.Rel(target, candidate)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

// DeviceOf 返回占用进程 h 所在的设备：托管进程读托管目录记录，外部进程按 SSH_CONNECTION 解析。
// 共享服务（agy 共享 server、Codex app-server）的环境是最先拉起它的那个终端的，和打开这个会话的终端未必在同一台设备上，所以不知道。
func (m *Manager) DeviceOf(h Holder) Device {
	if h.Shared {
		return Device{}
	}
	if h.HostDir != "" {
		if m.cfg.Host == nil {
			return Device{}
		}
		return m.cfg.Host.DeviceOf(h.HostDir)
	}
	conn, _ := m.proc.Env(h.PID, "SSH_CONNECTION")
	return m.tailscale.PlaceOf(conn, "")
}

// PlaceOf 根据 SSH_CONNECTION 与客户端上报设备名确定所在设备。
func (m *Manager) PlaceOf(sshConnection, reported string) Device {
	return m.tailscale.PlaceOf(sshConnection, reported)
}

// IntroducedDevice 根据客户端握手信息确定所在设备。
func (m *Manager) IntroducedDevice(device, ssh string, ok bool) Device {
	return m.tailscale.IntroducedDevice(device, ssh, ok)
}

// canHandOver 报告占着会话的 holders（top 是其中状态最要紧的）能否交出：开在共享 server 里的不能，向它发信号会连带结束它托管的所有会话。
func canHandOver(holders []Holder, top Holder) bool {
	return !slices.ContainsFunc(holders, isShared) && handsOver(top.Harness, statusOf(top))
}

func isShared(h Holder) bool { return h.Shared }

// sharedServer 是占着会话的共享服务属于 harness 时，给界面看的说明（helper/locales 的文案键）与结束会话时的报错。
func sharedServer(harness string) (note string, err error) {
	switch harness {
	case sessionproto.HarnessCodex:
		return "occupancySharedCodex", ErrCodexSharedServer
	case sessionproto.HarnessAgy:
		return "occupancySharedAgy", ErrSharedServer
	default:
		return "", ErrSharedServer
	}
}

func (m *Manager) occupied(session string) (holders []Holder, top Holder) {
	for _, h := range m.OutsideHolders(true) {
		if h.Session != session {
			continue
		}
		if len(holders) == 0 || statusRank(statusOf(h)) > statusRank(statusOf(top)) {
			top = h
		}
		holders = append(holders, h)
	}
	return holders, top
}

func (m *Manager) endHosted(holders []Holder) {
	m.endHostedContext(context.Background(), holders)
}

func (m *Manager) endHostedContext(ctx context.Context, holders []Holder) {
	if len(holders) == 0 {
		return
	}
	procs := make(map[int]string, len(holders))
	for _, h := range holders {
		var err error
		if m.cfg.Host != nil {
			err = m.cfg.Host.RequestRelease(h.HostDir)
		}
		if err != nil && m.running(h.PID, h.Start) {
			_ = m.proc.Signal(h.PID, syscall.SIGTERM)
		}
		procs[h.PID] = cmp.Or(h.Start, m.currentStart(h.PID))
	}
	m.escalateContext(ctx, procs, m.cfg.ReleaseGrace, syscall.SIGTERM, syscall.SIGKILL)
}

func (m *Manager) currentStart(pid int) string {
	if st, ok := m.proc.Stat(pid); ok {
		return st.Start
	}
	return ""
}
