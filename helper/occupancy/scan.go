package occupancy

import (
	"bytes"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/dzshzx/Zeta/helper/agystore"
	"github.com/dzshzx/Zeta/helper/codexstore"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

// HostMark 是托管进程环境变量名，值为 <包名>/<托管标识>（例如 zeta/abc 或 zeta-dev/abc）。
const HostMark = "ZETA_HOST"

func (m *Manager) scanHolders(opts ScanOptions) []Holder {
	var out []Holder
	out = append(out, m.scanClaude(opts)...)
	out = append(out, m.scanProcAndHosted(opts)...)
	return out
}

func (m *Manager) scanClaude(opts ScanOptions) []Holder {
	if m.cfg.ClaudeSessionsDir == "" {
		return nil
	}
	entries, err := os.ReadDir(m.cfg.ClaudeSessionsDir)
	if err != nil {
		return nil
	}
	var out []Holder
	for _, ent := range entries {
		if ent.IsDir() || !strings.HasSuffix(ent.Name(), ".json") {
			continue
		}
		h, ok := m.parseClaudeRegistration(filepath.Join(m.cfg.ClaudeSessionsDir, ent.Name()), opts)
		if ok {
			out = append(out, h)
		}
	}
	return out
}

func (m *Manager) parseClaudeRegistration(path string, opts ScanOptions) (Holder, bool) {
	info := readJSONObject(path)
	if info == nil {
		return Holder{}, false
	}
	pid, ok := jsonInt(info["pid"])
	if !ok || pid <= 0 {
		return Holder{}, false
	}
	st, ok := m.proc.Stat(pid)
	if !ok || !st.alive() {
		return Holder{}, false
	}
	if mark := info["procStart"]; truthy(mark) && plainText(mark) != st.Start {
		return Holder{}, false
	}
	session, _ := info["sessionId"].(string)
	var hostDir string
	if opts.WithHost {
		hostDir, _ = m.HostDirOf(pid, session)
	}
	peerProto, _ := jsonInt(info["peerProtocol"])
	return Holder{
		PID:             pid,
		Start:           st.Start,
		Session:         session,
		Name:            asString(info["name"]),
		MessagingSocket: asString(info["messagingSocketPath"]),
		PeerProtocol:    peerProto,
		Status:          asString(info["status"]),
		WaitingFor:      asString(info["waitingFor"]),
		HostDir:         hostDir,
		Entrypoint:      asString(info["entrypoint"]),
		Harness:         sessionproto.HarnessClaude,
		OwnHost:         m.isOwnHost(hostDir),
	}, true
}

func (m *Manager) scanProcAndHosted(opts ScanOptions) []Holder {
	var out []Holder
	seenAgy := map[string]bool{}
	seenCodex := map[string]bool{}
	presencePrefix := m.agyPresencePrefix()
	self := m.proc.SelfPID()

	for _, pid := range m.proc.PIDs() {
		if pid <= 1 || pid == self {
			continue
		}
		if presencePrefix != "" {
			out = append(out, m.scanAgyPID(pid, presencePrefix, opts, seenAgy)...)
		}
		if h, ok := m.scanCodexPID(pid, opts, seenCodex); ok {
			out = append(out, h)
		}
	}
	if m.cfg.Host != nil {
		out = append(out, m.scanHostedOtherHarnesses(opts, seenAgy, seenCodex)...)
	}
	return out
}

func (m *Manager) agyPresencePrefix() string {
	if m.cfg.AgyDir == "" {
		return ""
	}
	dir := filepath.Clean(filepath.Join(m.cfg.AgyDir, "presence"))
	st, err := os.Stat(dir)
	if err != nil || !st.IsDir() {
		return ""
	}
	if resolved, err := filepath.EvalSymlinks(dir); err == nil {
		dir = resolved
	}
	return dir + string(filepath.Separator)
}

func (m *Manager) scanAgyPID(pid int, presencePrefix string, opts ScanOptions, seenHosts map[string]bool) []Holder {
	targets := m.proc.FDTargets(pid)
	cmdline, _ := m.proc.Cmdline(pid)
	shared := m.isAgySharedServer(cmdline, targets)
	var matched []string
	if shared {
		matched = agystore.SharedServerSessions(m.cfg.AgyDir, targets, func(id string) bool {
			return m.agyStatus(m.cfg.AgyDir, id) == sessionproto.StatusBusy
		})
	} else {
		matched = lockedAgySessions(targets, presencePrefix)
	}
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
	out := make([]Holder, 0, len(matched))
	for _, sid := range matched {
		var hostDir string
		// 共享 server 可能是某个 Zeta 会话里的命令拉起来的，带着那个会话的 ZETA_HOST，但它不归 Zeta 托管
		if opts.WithHost && !shared {
			hostDir, _ = m.HostDirOf(pid, sid)
		}
		itemEP := ep
		if hostDir == "" && itemEP != "cli" {
			itemEP = sessionproto.AppAgy
		}
		var status string
		if opts.WithStatus {
			status = m.agyStatus(m.cfg.AgyDir, sid)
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
			OwnHost:    m.isOwnHost(hostDir),
			Shared:     shared,
		})
	}
	return out
}

// isAgySharedServer 报告命令行是 cmdline、打开着 targets 的进程是不是 agy 的共享 server：命令行是 agy server，
// 或正持有 daemon/cli-server.lock（远程控制的常驻进程也是共享 server，命令行不同，但用的是同一把锁）。
func (m *Manager) isAgySharedServer(cmdline, targets []string) bool {
	if _, ok := agystore.SharedServerCommand(cmdline); ok {
		return true
	}
	dir := filepath.Join(m.cfg.AgyDir, "daemon")
	if resolved, err := filepath.EvalSymlinks(dir); err == nil {
		dir = resolved
	}
	return slices.Contains(targets, filepath.Join(dir, "cli-server.lock"))
}

func lockedAgySessions(targets []string, presencePrefix string) []string {
	var matched []string
	seen := map[string]bool{}
	for _, target := range targets {
		target = strings.TrimSuffix(target, " (deleted)")
		rest, ok := strings.CutPrefix(target, presencePrefix)
		if !ok {
			continue
		}
		id, ok := strings.CutSuffix(rest, ".lock")
		if !ok || !agystore.IsSessionID(id) || seen[id] {
			continue
		}
		seen[id] = true
		matched = append(matched, id)
	}
	return matched
}

func (m *Manager) scanCodexPID(pid int, opts ScanOptions, seenHosts map[string]bool) (Holder, bool) {
	cmdline, ok := m.proc.Cmdline(pid)
	if !ok {
		return Holder{}, false
	}
	if !codexstore.IsCodexSessionCmdline(cmdline) {
		if opts.writers != nil && codexstore.IsCodexManagedDaemonCmdline(cmdline) {
			m.collectCodexWriters(pid, opts.writers)
		}
		return Holder{}, false
	}
	sid := codexstore.SessionIDFromCmdline(cmdline)
	if sid == "" && opts.writers != nil {
		m.collectCodexWriters(pid, opts.writers)
	}
	if sid == "" {
		return Holder{}, false
	}
	st, ok := m.proc.Stat(pid)
	if !ok || !st.alive() {
		return Holder{}, false
	}
	ep := "cli"
	if strings.HasPrefix(filepath.Base(cmdline[0]), "zeta-helper") {
		ep = "sdk-cli"
	}
	var hostDir string
	if opts.WithHost {
		hostDir, _ = m.HostDirOf(pid, sid)
	}
	if hostDir != "" {
		seenHosts[hostDir] = true
	}
	return Holder{
		PID:        pid,
		Start:      st.Start,
		Session:    sid,
		Status:     m.hostedCodexStatus(hostDir, opts.WithStatus),
		HostDir:    hostDir,
		Entrypoint: ep,
		Harness:    sessionproto.HarnessCodex,
		OwnHost:    m.isOwnHost(hostDir),
	}, true
}

// codex resume --last 和交互恢复不在命令行带会话号。原生 app-server
// 持有 thread-writer-locks/<id>.lock，单纯读取 rollout 不算占用。
func (m *Manager) collectCodexWriters(pid int, writers map[string]string) {
	dir := filepath.Join(codexstore.Dir(m.cfg.Home), "thread-writer-locks")
	for _, target := range m.proc.FDTargets(pid) {
		if filepath.Dir(target) != dir {
			continue
		}
		id, ok := strings.CutSuffix(filepath.Base(target), ".lock")
		if !ok || !codexstore.IsSessionID(id) {
			continue
		}
		if st, ok := m.proc.Stat(pid); ok && st.alive() {
			writers[id] = strconv.Itoa(pid) + "/" + st.Start
		}
	}
}

func (m *Manager) scanHostedOtherHarnesses(opts ScanOptions, seenAgy, seenCodex map[string]bool) []Holder {
	var out []Holder
	for _, hp := range m.cfg.Host.ListHosts() {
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
			OwnHost:    m.isOwnHost(hp.Dir),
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
		return m.agyStatus(m.cfg.AgyDir, hp.Session)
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
	pkg, key, ok := strings.Cut(mark, "/")
	if !ok || !strings.HasPrefix(pkg, "zeta") || key == "" || key[0] == '.' || strings.Contains(key, "/") {
		return "", false
	}
	dir := filepath.Join(m.cfg.Home, ".cache", pkg, "hosts", key)
	if m.cfg.Host.SessionOf(dir) != session {
		return "", false
	}
	return dir, true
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
	switch sessionproto.NormalizeHarness(harness) {
	case sessionproto.HarnessAgy, sessionproto.HarnessCodex:
		return status == sessionproto.StatusIdle || status == sessionproto.StatusWaiting
	default:
		return status == sessionproto.StatusIdle || status == sessionproto.StatusWaiting || status == sessionproto.StatusUnknown
	}
}

func busyStatus(status string) bool {
	return status == sessionproto.StatusBusy || status == sessionproto.StatusShell || status == sessionproto.StatusWaiting
}

func readJSONObject(path string) map[string]any {
	data, err := os.ReadFile(path)
	if err != nil || !utf8.Valid(data) {
		return nil
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var m map[string]any
	if err := dec.Decode(&m); err != nil {
		return nil
	}
	return m
}

func jsonInt(v any) (int, bool) {
	switch t := v.(type) {
	case string:
		n, err := strconv.Atoi(strings.TrimSpace(t))
		return n, err == nil
	case json.Number:
		if n, err := t.Int64(); err == nil {
			return int(n), true
		}
		f, err := t.Float64()
		if err != nil || math.Abs(f) > 1<<62 {
			return 0, false
		}
		return int(f), true
	default:
		return 0, false
	}
}

func truthy(v any) bool {
	switch t := v.(type) {
	case nil:
		return false
	case bool:
		return t
	case string:
		return t != ""
	case json.Number:
		f, err := t.Float64()
		return err == nil && f != 0
	default:
		return true
	}
}

func plainText(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case json.Number:
		return t.String()
	default:
		return ""
	}
}

func asString(v any) string {
	s, _ := v.(string)
	return s
}
