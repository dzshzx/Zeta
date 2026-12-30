package occupancy

import (
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/dzshzx/Zeta/helper/agystore"
	"github.com/dzshzx/Zeta/helper/codexstore"
	"github.com/dzshzx/Zeta/helper/harnessdef"
	"github.com/dzshzx/Zeta/helper/host"
	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

// HostMark 是托管进程环境变量名，值为 <包名>/<托管标识>（例如 zeta/abc 或 zeta-dev/abc）。
const HostMark = fsutil.HostMark

func (m *Manager) scanHolders(opts ScanOptions) []Holder {
	return m.scanProcAndHosted(opts)
}

func (m *Manager) scanProcAndHosted(opts ScanOptions) []Holder {
	var out []Holder
	seenAgy := map[string]bool{}
	seenCodex := map[string]bool{}
	agyPaths, scanAgy := m.agyScanPaths()
	self := m.proc.SelfPID()
	var (
		hostsLoaded bool
		hosts       []HostedProcess
	)
	loadHosts := func() []HostedProcess {
		if !hostsLoaded && m.cfg.Host != nil {
			hosts = m.cfg.Host.ListHosts()
			hostsLoaded = true
		}
		return hosts
	}
	var codexLockPrefix string
	codexPrefix := func() string {
		if codexLockPrefix == "" {
			codexLockPrefix = fsutil.ResolvedPrefix(codexstore.Dir(m.cfg.Home), "thread-writer-locks")
		}
		return codexLockPrefix
	}

	for _, pid := range m.proc.PIDs() {
		if pid <= 1 || pid == self {
			continue
		}
		var (
			cmdLoaded bool
			cmdline   []string
			cmdOK     bool
			fdsLoaded bool
			fdTargets []string
		)
		loadCmd := func() ([]string, bool) {
			if !cmdLoaded {
				cmdline, cmdOK = m.proc.Cmdline(pid)
				cmdLoaded = true
			}
			return cmdline, cmdOK
		}
		loadFDs := func() []string {
			if !fdsLoaded {
				fdTargets = m.proc.FDTargets(pid)
				fdsLoaded = true
			}
			return fdTargets
		}
		if scanAgy {
			out = append(out, m.scanAgyPID(pid, loadCmd, loadFDs, agyPaths, opts, seenAgy)...)
		}
		out = append(out, m.scanCodexPID(pid, loadCmd, loadFDs, codexPrefix, loadHosts, opts, seenCodex)...)
	}
	if m.cfg.Host != nil {
		out = append(out, m.scanHostedOtherHarnesses(loadHosts(), opts, seenAgy, seenCodex)...)
	}
	return dropShadowedUnattached(out)
}

// dropShadowedUnattached 去掉只靠会话库认出的共享 server 占用，如果同一会话另有占用者：用户退出终端后 server 还开着会话库约 30 秒，
// 这时接着跑这个会话的是那个占用者（Zeta 托管的 agy acp、独立终端），不是 server。
func dropShadowedUnattached(holders []Holder) []Holder {
	held := map[string]bool{}
	for _, h := range holders {
		if !h.unattached {
			held[h.Session] = true
		}
	}
	return slices.DeleteFunc(holders, func(h Holder) bool { return h.unattached && held[h.Session] })
}

// agyScanPaths 是比对进程打开的文件用的 agy 路径（都已解析符号链接），每次扫描算一次。
type agyScanPaths struct {
	presence, conversations, serverLock string
}

// holdsSession 报告打开的文件 target 是不是会话锁或会话库，二者都不开的进程不可能占着会话。
func (p agyScanPaths) holdsSession(target string) bool {
	return strings.HasPrefix(target, p.presence) || strings.HasPrefix(target, p.conversations)
}

// agyScanPaths 在有 presence 目录时返回扫描 agy 进程要比对的路径，没有时 ok 为假，不扫 agy。
func (m *Manager) agyScanPaths() (agyScanPaths, bool) {
	dir := m.cfg.AgyDir
	if dir == "" {
		return agyScanPaths{}, false
	}
	if st, err := os.Stat(filepath.Join(dir, "presence")); err != nil || !st.IsDir() {
		return agyScanPaths{}, false
	}
	return agyScanPaths{
		presence:      fsutil.ResolvedPrefix(dir, "presence"),
		conversations: fsutil.ResolvedPrefix(dir, "conversations"),
		serverLock:    agystore.SharedServerLock(dir),
	}, true
}

func (m *Manager) scanAgyPID(pid int, loadCmd func() ([]string, bool), loadFDs func() []string, paths agyScanPaths, opts ScanOptions, seenHosts map[string]bool) []Holder {
	targets := loadFDs()
	// 每个进程都会走到这里，先用打开的文件排除绝大多数，再读命令行
	if !slices.ContainsFunc(targets, paths.holdsSession) {
		return nil
	}
	cmdline, _ := loadCmd()
	shared := agystore.IsSharedServer(cmdline, targets, paths.serverLock)
	var (
		matched, unattached []string
		statuses            map[string]string
	)
	if shared {
		statuses = map[string]string{}
		matched, unattached = agystore.SharedServerSessions(targets, paths.presence, paths.conversations, func(id string) bool {
			st := m.agyStatus(m.cfg.AgyDir, id)
			statuses[id] = st
			return st == sessionproto.StatusBusy || st == sessionproto.StatusWaiting
		})
	} else {
		matched = agystore.SessionIDsIn(targets, paths.presence, ".lock")
	}
	attachedLen := len(matched)
	matched = append(matched, unattached...)
	if len(matched) == 0 {
		return nil
	}
	st, ok := m.proc.Stat(pid)
	if !ok || !st.alive() {
		return nil
	}
	ep := "cli"
	if !shared && slices.Contains(cmdline, "acp") {
		ep = "sdk-cli"
	}
	var (
		hostMark  string
		delegated bool
	)
	// 共享 server 可能是某个 Zeta 会话里的命令拉起来的，带着那个会话的 ZETA_HOST 或 ZETA_DELEGATED，但它不归 Zeta 托管也不是委派子会话
	if !shared {
		if opts.WithHost {
			envs := m.proc.Envs(pid, HostMark, sessionproto.DelegatedMark)
			hostMark = envs[HostMark]
			delegated = envs[sessionproto.DelegatedMark] == "1"
		} else {
			delegated = m.isDelegated(pid)
		}
	}
	cwd := m.proc.Cwd(pid)
	out := make([]Holder, 0, len(matched))
	for i, sid := range matched {
		var hostDir string
		if opts.WithHost && !shared {
			hostDir, _ = m.hostDirForMark(hostMark, sid)
		}
		itemEP := ep
		if hostDir == "" && itemEP != "cli" {
			itemEP = sessionproto.AppAgy
		}
		var status string
		if opts.WithStatus {
			if cached, ok := statuses[sid]; ok {
				status = cached
			} else {
				status = m.agyStatus(m.cfg.AgyDir, sid)
			}
			if status != sessionproto.StatusBusy && hostDir != "" && m.cfg.Host != nil && m.cfg.Host.IsBusy(hostDir) {
				status = sessionproto.StatusBusy
			}
		}
		if hostDir != "" {
			seenHosts[hostDir] = true
		}
		out = append(out, Holder{
			PID:        pid,
			Start:      st.Start,
			Session:    sid,
			Status:     status,
			HostDir:    hostDir,
			Entrypoint: itemEP,
			Harness:    sessionproto.HarnessAgy,
			Cwd:        cwd,
			OwnHost:    m.isOwnHost(hostDir),
			Delegated:  delegated,
			Shared:     shared,
			unattached: i >= attachedLen,
		})
	}
	return out
}

func (m *Manager) scanCodexPID(pid int, loadCmd func() ([]string, bool), loadFDs func() []string, codexPrefix func() string, loadHosts func() []HostedProcess, opts ScanOptions, seenHosts map[string]bool) []Holder {
	cmdline, ok := loadCmd()
	if !ok {
		return nil
	}
	if harnessdef.IsCodexManagedDaemonCmdline(cmdline) {
		return m.codexWriterHolders(pid, cmdline, true, loadFDs, codexPrefix, loadHosts)
	}
	if !codexstore.IsCodexSessionCmdline(cmdline) {
		return nil
	}
	sid := codexstore.SessionIDFromCmdline(cmdline)
	if sid == "" {
		return m.codexWriterHolders(pid, cmdline, false, loadFDs, codexPrefix, loadHosts)
	}
	st, ok := m.proc.Stat(pid)
	if !ok || !st.alive() {
		return nil
	}
	ep := "cli"
	if strings.HasPrefix(filepath.Base(cmdline[0]), "zeta-helper") {
		ep = "sdk-cli"
	}
	var (
		hostDir   string
		delegated bool
	)
	if opts.WithHost {
		envs := m.proc.Envs(pid, HostMark, sessionproto.DelegatedMark)
		hostDir, _ = m.hostDirForMark(envs[HostMark], sid)
		delegated = envs[sessionproto.DelegatedMark] == "1"
	} else {
		delegated = m.isDelegated(pid)
	}
	if hostDir != "" {
		seenHosts[hostDir] = true
	}
	return []Holder{{
		PID:        pid,
		Start:      st.Start,
		Session:    sid,
		Status:     m.hostedCodexStatus(hostDir, opts.WithStatus),
		HostDir:    hostDir,
		Entrypoint: ep,
		Harness:    sessionproto.HarnessCodex,
		Cwd:        m.proc.Cwd(pid),
		OwnHost:    m.isOwnHost(hostDir),
		Delegated:  delegated,
	}}
}

// codexWriterHolders 认命令行不带会话号的 Codex 进程占着的会话：codex resume --last、交互恢复，以及 Codex 常驻后台服务（daemon）、
// IDE 起的 app-server，都按它持有的 thread-writer-locks/<id>.lock 认，单纯读取 rollout 不算占用。有进程持锁时 Codex 拒绝
// 别的进程恢复这个会话（0.179.0 实测报 already has an active writer）；终端连着常驻后台服务时锁在服务手里，终端退出约 1 分钟后放开。
//
// app-server（含常驻后台服务）一个进程托管多个会话，记为 Shared：不接管、不发信号。Zeta 托管的 Codex 进程（hostsCodex）不在这里认，
// 由 ListHosts 认，它持着锁的可能是刚换掉的旧会话，不能算成别处占着；常驻后台服务例外，在托管的 Codex 对话里拉起时它带着
// 那个对话的 ZETA_HOST，却不是 Zeta 托管的。
//
// 锁文件已删掉的（fd 目标带 " (deleted)"）不算：别的进程在原路径新建的锁是另一个文件，Codex 不会因此拒绝恢复。
func (m *Manager) codexWriterHolders(pid int, cmdline []string, daemon bool, loadFDs func() []string, codexPrefix func() string, loadHosts func() []HostedProcess) []Holder {
	ids := fsutil.LiveIDsIn(loadFDs(), codexPrefix(), ".lock", codexstore.IsSessionID)
	if len(ids) == 0 {
		return nil
	}
	st, ok := m.proc.Stat(pid)
	if !ok || !st.alive() {
		return nil
	}
	shared := daemon || harnessdef.IsCodexAppServerCmdline(cmdline)
	if !daemon && shared && m.hostsCodex(pid, st.PPID, loadHosts) {
		return nil
	}
	delegated := !shared && m.isDelegated(pid)
	cwd := m.proc.Cwd(pid)
	out := make([]Holder, 0, len(ids))
	for _, id := range ids {
		out = append(out, Holder{
			PID:        pid,
			Start:      st.Start,
			Session:    id,
			Entrypoint: "cli",
			Harness:    sessionproto.HarnessCodex,
			Cwd:        cwd,
			Delegated:  delegated,
			Shared:     shared,
		})
	}
	return out
}

func (m *Manager) scanHostedOtherHarnesses(hosts []HostedProcess, opts ScanOptions, seenAgy, seenCodex map[string]bool) []Holder {
	var out []Holder
	for _, hp := range hosts {
		if hp.Session == "" || hp.Dir == "" {
			continue
		}
		if !wantHostedHarness(hp.Harness, hp.Dir, seenAgy, seenCodex) {
			continue
		}
		st, ok := m.proc.Stat(hp.PID)
		if !ok || !st.alive() {
			continue
		}
		var status string
		if opts.WithStatus {
			status = m.hostedHarnessStatus(hp)
		}
		out = append(out, Holder{
			PID:        hp.PID,
			Start:      st.Start,
			Session:    hp.Session,
			Status:     status,
			HostDir:    hp.Dir,
			Entrypoint: "sdk-cli",
			Harness:    hp.Harness,
			Cwd:        m.proc.Cwd(hp.PID),
			OwnHost:    m.isOwnHost(hp.Dir),
			Delegated:  m.isDelegated(hp.PID),
		})
	}
	return out
}

func wantHostedHarness(harness, dir string, seenAgy, seenCodex map[string]bool) bool {
	switch harness {
	case sessionproto.HarnessAgy:
		return !seenAgy[dir]
	case sessionproto.HarnessCodex:
		return !seenCodex[dir]
	default:
		return false
	}
}

func (m *Manager) hostedHarnessStatus(hp HostedProcess) string {
	switch hp.Harness {
	case sessionproto.HarnessAgy:
		status := m.agyStatus(m.cfg.AgyDir, hp.Session)
		if status != sessionproto.StatusBusy && hp.Dir != "" && m.cfg.Host != nil && m.cfg.Host.IsBusy(hp.Dir) {
			return sessionproto.StatusBusy
		}
		return status
	case sessionproto.HarnessCodex:
		return m.hostedCodexStatus(hp.Dir, true)
	default:
		return ""
	}
}

func (m *Manager) hostedCodexStatus(hostDir string, withStatus bool) string {
	if !withStatus || hostDir == "" || m.cfg.Host == nil {
		return ""
	}
	if m.cfg.Host.IsBusy(hostDir) {
		return sessionproto.StatusBusy
	}
	return sessionproto.StatusIdle
}

// HostDirOf 根据进程环境中的 ZETA_HOST 与托管目录当前会话确认该进程所属的托管目录。
func (m *Manager) HostDirOf(pid int, session string) (string, bool) {
	if session == "" || m.cfg.Host == nil {
		return "", false
	}
	mark, ok := m.proc.Env(pid, HostMark)
	if !ok {
		return "", false
	}
	return m.hostDirForMark(mark, session)
}

func (m *Manager) hostDirForMark(mark, session string) (string, bool) {
	if session == "" || mark == "" || m.cfg.Host == nil {
		return "", false
	}
	dir, ok := m.hostDirFromMark(mark)
	if !ok || m.cfg.Host.SessionOf(dir) != session {
		return "", false
	}
	return dir, true
}

func (m *Manager) isDelegated(pid int) bool {
	v, ok := m.proc.Env(pid, sessionproto.DelegatedMark)
	return ok && v == "1"
}

// markedHostDir 是 pid 环境里 ZETA_HOST 指向的托管目录，还没核对那边托管着什么。
func (m *Manager) markedHostDir(pid int) (string, bool) {
	if m.cfg.Host == nil {
		return "", false
	}
	mark, ok := m.proc.Env(pid, HostMark)
	if !ok {
		return "", false
	}
	return m.hostDirFromMark(mark)
}

func (m *Manager) hostDirFromMark(mark string) (string, bool) {
	return host.HostDirFromMark(m.cfg.Home, mark)
}

// hostsCodex 报告 pid（调用方已确认为 Codex app-server）是不是 Zeta 托管的 Codex 进程：
// ZETA_HOST 指向正在运行且托管 Codex 的主机记录 hp，且进程父链从 ppid 向上直达 hp.PID
// （允许中间隔薄启动包装如 node shim，途中不得经过另一个 codex app-server）。
// 托管对话里再起的嵌套 codex app-server 或脱离父链的 IDE app-server 即使带着 ZETA_HOST 也不豁免。
func (m *Manager) hostsCodex(pid, ppid int, loadHosts func() []HostedProcess) bool {
	dir, ok := m.markedHostDir(pid)
	if !ok {
		return false
	}
	var hostPID int
	for _, hp := range loadHosts() {
		if hp.Dir == dir && hp.Harness == sessionproto.HarnessCodex {
			hostPID = hp.PID
			break
		}
	}
	if hostPID <= 1 {
		return false
	}
	return m.isDirectHostedCodexChild(ppid, hostPID)
}

func (m *Manager) isDirectHostedCodexChild(ppid, hostPID int) bool {
	const maxWrapperDepth = 8
	seen := map[int]bool{}
	cur := ppid
	for range maxWrapperDepth + 1 {
		if cur == hostPID {
			return true
		}
		if cur <= 1 || seen[cur] {
			return false
		}
		seen[cur] = true
		if cmd, ok := m.proc.Cmdline(cur); !ok || harnessdef.IsCodexAppServerCmdline(cmd) {
			return false
		}
		pst, ok := m.proc.Stat(cur)
		if !ok || !pst.alive() {
			return false
		}
		cur = pst.PPID
	}
	return false
}

func (m *Manager) isOwnHost(hostDir string) bool {
	if hostDir == "" {
		return false
	}
	return strings.HasPrefix(hostDir, m.ownHostsPrefix)
}

func appOf(h Holder) string {
	if h.HostDir != "" {
		return filepath.Base(filepath.Dir(filepath.Dir(h.HostDir)))
	}
	if h.Shared {
		return sessionproto.AppShared
	}
	if h.Entrypoint == "cli" {
		return sessionproto.AppTerminal
	}
	return h.Entrypoint
}

func statusOf(h Holder) string {
	if h.Status == "" {
		return sessionproto.StatusUnknown
	}
	return h.Status
}

func statusRank(status string) int {
	switch status {
	case sessionproto.StatusIdle:
		return 0
	case sessionproto.StatusUnknown:
		return 1
	case sessionproto.StatusWaiting:
		return 2
	default:
		return 3
	}
}

func handsOver(harness, status string) bool {
	switch harness {
	case sessionproto.HarnessAgy, sessionproto.HarnessCodex:
		return status == sessionproto.StatusIdle || status == sessionproto.StatusWaiting
	default:
		return false
	}
}

func busyStatus(status string) bool {
	return status == sessionproto.StatusBusy || status == sessionproto.StatusShell || status == sessionproto.StatusWaiting
}
