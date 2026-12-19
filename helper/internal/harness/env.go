package harness

import (
	"cmp"
	"context"
	"encoding/json"
	"os"
	"os/user"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/dzshzx/Zeta/helper/accounts"
	"github.com/dzshzx/Zeta/helper/accounts/agy"
	"github.com/dzshzx/Zeta/helper/accounts/codex"
	"github.com/dzshzx/Zeta/helper/agystore"
	"github.com/dzshzx/Zeta/helper/claudestore"
	"github.com/dzshzx/Zeta/helper/clilogin"
	"github.com/dzshzx/Zeta/helper/codexstore"
	"github.com/dzshzx/Zeta/helper/conv"
	"github.com/dzshzx/Zeta/helper/harnessdef"
	"github.com/dzshzx/Zeta/helper/host"
	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/dzshzx/Zeta/helper/internal/storage"
	"github.com/dzshzx/Zeta/helper/internal/sysops"
	"github.com/dzshzx/Zeta/helper/occupancy"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

const (
	DefaultSearchTime  = 10 * time.Second
	DefaultSearchLimit = 80
	ReleaseGrace       = 10 * time.Second
	EndGrace           = 10 * time.Second
	HostMark           = occupancy.HostMark
)

var handoffGrace atomic.Int64

func init() {
	handoffGrace.Store(int64(15 * time.Second))
}

// SetHandoffGrace 设置 SIGINT 后等待终端进程退出的超时时间（供测试缩短等待）。
func SetHandoffGrace(d time.Duration) { handoffGrace.Store(int64(d)) }

// HandoffGrace 返回当前 SIGINT 交接等待时间。
func HandoffGrace() time.Duration { return time.Duration(handoffGrace.Load()) }

// EndedResult 是 sessions.end 与 sessions.end_elsewhere 的结果：结束了几个进程。
type EndedResult struct {
	Ended int `json:"ended"`
}

// Env 是各命令和核心服务要用的主机路径与运行时依赖。
type Env struct {
	Home     string // 家目录，去掉末尾的斜杠（可能是空串，表示根目录）
	Name     string // Zeta 自己的目录名（zeta 或 zeta-dev）
	Claude   string // ~/.claude
	Agy      string // ~/.gemini/antigravity-cli
	Root     string // ~/.claude/projects
	Sessions string // ~/.claude/sessions
	Hosts    string // ~/.cache/<name>/hosts
	Uploads  string // ~/.cache/<name>/files
	Archive  string // ~/.config/<name>/archived
	Pinned   string // ~/.config/<name>/pinned
	Order    string // ~/.config/<name>/order
	Settings string // ~/.config/<name>/settings.json
	Idle     string // ~/.config/<name>/idle-minutes（旧版单文件，首次读取时迁移进 Settings）
	AptRoot  string // /var/cache/apt
	TmpDir   string // /tmp

	SearchTime  time.Duration
	SearchLimit int

	AccountGate *accounts.Gate
	ClaudeLogin *clilogin.Flow
	AgyLogin    *agy.LoginFlow
	CodexLogin  *codex.LoginFlow

	trees *envAgentTrees
}

type envAgentTrees struct {
	claudeOnce sync.Once
	claude     *claudestore.AgentTreeReader

	agyOnce  sync.Once
	agyCache *agystore.SharedCache
	agyTree  *agystore.AgentTreeReader

	codexOnce     sync.Once
	codex         *codexstore.AgentTreeReader
	codexSubagent *codexstore.SubagentCache
}

func (e *Env) claudeAgentTree() *claudestore.AgentTreeReader {
	if e == nil || e.trees == nil {
		return claudestore.NewAgentTreeReader()
	}
	e.trees.claudeOnce.Do(func() {
		e.trees.claude = claudestore.NewAgentTreeReader()
	})
	return e.trees.claude
}

func (e *Env) agyAgentTree() (*agystore.SharedCache, *agystore.AgentTreeReader) {
	if e == nil || e.trees == nil {
		cache := agystore.NewSharedCache()
		return cache, agystore.NewAgentTreeReader(cache, nil)
	}
	e.trees.agyOnce.Do(func() {
		e.trees.agyCache = agystore.NewSharedCache()
		e.trees.agyTree = agystore.NewAgentTreeReader(e.trees.agyCache, nil)
	})
	return e.trees.agyCache, e.trees.agyTree
}

func (e *Env) codexCaches() (*codexstore.AgentTreeReader, *codexstore.SubagentCache) {
	if e == nil || e.trees == nil {
		return codexstore.NewAgentTreeReader(), nil
	}
	e.trees.codexOnce.Do(func() {
		e.trees.codex = codexstore.NewAgentTreeReader()
		e.trees.codexSubagent = codexstore.NewSubagentCache()
	})
	return e.trees.codex, e.trees.codexSubagent
}

func (e *Env) codexAgentTree() *codexstore.AgentTreeReader {
	tree, _ := e.codexCaches()
	return tree
}

func (e *Env) codexSubagentCache() *codexstore.SubagentCache {
	_, cache := e.codexCaches()
	return cache
}

// CodexSubagentCacheStats 返回当前 Env 持有的 Codex 子线程增量与 .zst 缓存统计快照。
func (e *Env) CodexSubagentCacheStats() codexstore.SubagentCacheStats {
	return e.codexSubagentCache().Stats()
}

// ForgetSession 清掉当前 Env 里会话 id（连同它派出的子代理）在各工具读取器中的缓存，记录已经先从磁盘上删掉也清得到。
func (e *Env) ForgetSession(id string) {
	if e == nil || id == "" || e.trees == nil {
		return
	}
	e.claudeAgentTree().Forget(id)
	_, agyTree := e.agyAgentTree()
	agyTree.Forget(e.Agy, id)
	e.forgetCodexSession(codexstore.Dir(e.Home), id)
}

func NewEnv() *Env {
	name := os.Getenv("ZETA_NAME")
	if name == "" {
		name = "zeta"
	}
	return NewEnvAt(userHome(), name)
}

func NewEnvAt(home, name string) *Env {
	home = strings.TrimRight(home, "/")
	claudeDir := claudestore.Dir(home)
	return &Env{
		Home:     home,
		Name:     name,
		Claude:   claudeDir,
		Agy:      agystore.Dir(home),
		Root:     claudestore.ProjectsDir(claudeDir),
		Sessions: claudestore.SessionsDir(claudeDir),
		Hosts:    home + "/.cache/" + name + "/hosts",
		Uploads:  home + "/.cache/" + name + "/files",
		Archive:  home + "/.config/" + name + "/archived",
		Pinned:   home + "/.config/" + name + "/pinned",
		Order:    home + "/.config/" + name + "/order",
		Settings: home + "/.config/" + name + "/settings.json",
		Idle:     home + "/.config/" + name + "/idle-minutes",
		AptRoot:  "/var/cache/apt",
		TmpDir:   "/tmp",

		SearchTime:  DefaultSearchTime,
		SearchLimit: DefaultSearchLimit,
		AccountGate: accounts.NewGate(),
		ClaudeLogin: &clilogin.Flow{},
		AgyLogin:    &agy.LoginFlow{},
		CodexLogin:  &codex.LoginFlow{},
		trees:       &envAgentTrees{},
	}
}

func userHome() string {
	if home, ok := os.LookupEnv("HOME"); ok {
		return home
	}
	if u, err := user.Current(); err == nil {
		return u.HomeDir
	}
	return "~"
}

// Tilde 是“~”展开后的家目录，家目录是根目录时为 "/"。
func (e *Env) Tilde() string {
	if e.Home == "" {
		return "/"
	}
	return e.Home
}

// ExpandUser 展开路径开头的 ~ 和 ~用户名；用户不存在时原样返回。
func (e *Env) ExpandUser(p string) string {
	if !strings.HasPrefix(p, "~") {
		return p
	}
	i := strings.IndexByte(p[1:], '/') + 1
	if i == 0 {
		i = len(p)
	}
	home := e.Home
	if i > 1 {
		u, err := user.Lookup(p[1:i])
		if err != nil {
			return p
		}
		home = strings.TrimRight(u.HomeDir, "/")
	}
	if home+p[i:] == "" {
		return "/"
	}
	return home + p[i:]
}

// DiagCache 是 Zeta 自己的缓存目录 ~/.cache/<name>。
func (e *Env) DiagCache() string { return filepath.Dir(e.Hosts) }

// DebugLogSources 返回所有已注册工具在主机上的调试日志目录配置。
func (e *Env) DebugLogSources() []sysops.DebugLogSource {
	out := make([]sysops.DebugLogSource, 0, len(harnessdef.All))
	for _, d := range harnessdef.All {
		dir, suffix := Of(d).DebugLogs(e)
		out = append(out, sysops.DebugLogSource{Harness: d.Name(), Dir: dir, Suffix: suffix})
	}
	return out
}

// StorageHostPaths 返回存储扫描/清理所需的主机路径与查询回调。
func (e *Env) StorageHostPaths() storage.HostPaths {
	return storage.HostPaths{
		Home:              e.Home,
		Tilde:             e.Tilde(),
		Name:              e.Name,
		Claude:            e.Claude,
		Agy:               e.Agy,
		Root:              e.Root,
		Hosts:             e.Hosts,
		Uploads:           e.Uploads,
		AptRoot:           e.AptRoot,
		TmpDir:            e.TmpDir,
		SessionIDs:        e.SessionIDs,
		SessionFilesNamed: e.SessionFilesNamed,
		OccupancyHolders: func() []occupancy.Holder {
			return e.OccupancyManager().Holders(occupancy.ScanOptions{WithHost: true})
		},
		CleanupPeriodDays: func() *json.Number {
			return claudestore.CleanupPeriodDays(e.Claude)
		},
	}
}

func (e *Env) OccupancyManager() *occupancy.Manager {
	return occupancy.New(occupancy.Config{
		Home:              e.Home,
		Package:           e.Name,
		ClaudeSessionsDir: e.Sessions,
		AgyDir:            e.Agy,
		Host:              &occupancy.HostSocketBackend{Home: e.Home},
		HandoffGrace:      HandoffGrace(),
		ReleaseGrace:      ReleaseGrace,
		EndGrace:          EndGrace,
	})
}

func (e *Env) HostManager() *host.Manager {
	return &host.Manager{
		Home: e.Home,
		Name: e.Name,
		HeldElsewhere: func(_, session string) bool {
			return e.Occupancy(session).Status != nil
		},
	}
}

func (e *Env) Occupancy(id string) sessionproto.Occupancy {
	return e.OccupancyManager().Query(id)
}

func (e *Env) ResolveClaudePeer(pid int, procStart, from string) (sessionID, displayName string) {
	return e.OccupancyManager().ResolveClaudePeer(pid, procStart, from)
}

func (e *Env) LiveClaudePeers() map[string]bool {
	return e.OccupancyManager().LiveClaudePeers()
}

// PeerOccupancy 单次扫描本机占用，返回原生可达的在线 Claude Code 会话集合与被外部终端占用的会话集合。
func (e *Env) PeerOccupancy() (liveClaude, external map[string]bool) {
	return e.OccupancyManager().PeerOccupancy()
}

func (e *Env) HandOff(id string) sessionproto.Handoff {
	return e.OccupancyManager().HandOff(id)
}

func (e *Env) ReleaseSession(id string) (released int, busy bool) {
	return e.OccupancyManager().ReleaseHosted(id)
}

func (e *Env) EndElsewhere(id string) (int, error) {
	return e.OccupancyManager().EndElsewhere(id)
}

func (e *Env) WaitOwnHostGone(id string, wait time.Duration) {
	m := e.OccupancyManager()
	deadline := time.Now().Add(wait)
	for (slices.ContainsFunc(m.HostedHolders(id), func(h occupancy.Holder) bool { return h.OwnHost }) || len(e.OwnHostKeys(id)) > 0) && time.Now().Before(deadline) {
		time.Sleep(100 * time.Millisecond)
	}
}

func (e *Env) OwnHostKeys(session string) []string {
	if session == "" {
		return nil
	}
	var keys []string
	for _, snap := range e.HostManager().List() {
		if snap.Meta.Session == session {
			keys = append(keys, snap.Key)
		}
	}
	return keys
}

func (e *Env) StopOwnHosts(session string) int {
	keys := e.OwnHostKeys(session)
	mgr := e.HostManager()
	for _, key := range keys {
		go func(k string) { _ = mgr.Stop(k, false) }(key)
	}
	return len(keys)
}

func (e *Env) EndIdleHosted() {
	var stopping []<-chan struct{}
	for _, h := range e.HostedProcesses() {
		if !h.Active() {
			stopping = append(stopping, host.Stop(h.Key))
		}
	}
	for _, done := range stopping {
		<-done
	}
}

func (e *Env) HostedProcesses() []conv.Hosted {
	e.PruneUploads()
	snaps := e.HostManager().List()
	hosted := make([]conv.Hosted, 0, len(snaps))
	for _, snap := range snaps {
		hosted = append(hosted, e.HostItem(snap))
	}
	return hosted
}

func (e *Env) HostItem(snap host.Snapshot) conv.Hosted {
	session := snap.Meta.Session
	file := e.SessionFile(session)
	title := ""
	if file != "" {
		title = SessionTitle(file)
	}
	if title == "" {
		title = snap.Meta.Title
	}
	return conv.Hosted{
		Key:        snap.Key,
		Cwd:        cmp.Or(snap.Meta.Cwd, e.Tilde()),
		Title:      title,
		Harness:    sessionproto.NormalizeHarness(snap.Meta.Harness),
		Session:    session,
		File:       file,
		Lines:      snap.Lines,
		Busy:       snap.Busy,
		Pending:    snap.Pending,
		Mode:       snap.Mode,
		UserMode:   snap.Meta.UserMode,
		UserEffort: snap.Meta.UserEffort,
		Ultracode:  snap.Meta.Ultracode,
		AllowAll:   snap.Meta.AllowAll,
		Tasks:      snap.Tasks,
		TaskEvents: snap.TaskEvents,
	}
}

func (e *Env) PruneUploads() {
	limit := float64(time.Now().UnixNano())/1e9 - 7*86400
	for _, name := range fsutil.GlobNames(e.Uploads, false, nil) {
		dir := fsutil.JoinPath(e.Uploads, name)
		if fi, err := os.Stat(dir); err == nil && fsutil.MtimeOf(fi) < limit {
			fsutil.RemoveTree(dir)
		}
	}
}

// SessionFiles 是全部会话记录：各工具的按 harnessdef.All 的先后接起来。
func (e *Env) SessionFiles() []string {
	var files []string
	for _, d := range harnessdef.All {
		files = append(files, Of(d).Records(e)...)
	}
	return files
}

// PinnedArchives 补充正常列表之外、需要与普通记录一同选取有效副本的置顶归档。
func (e *Env) PinnedArchives(ctx context.Context, pins map[string]bool) []string {
	return codexstore.PinnedArchives(ctx, codexstore.Dir(e.Home), pins)
}

// SessionFilesNamed 是会话号 id 的会话记录（存在就算，包括断链）。
func (e *Env) SessionFilesNamed(id string) []string {
	return e.SessionFilesByID(context.Background(), []string{id})[id]
}

// SessionFilesByID 批量查找会话记录。按工具顺序保留同号副本，也保留请求里的大小写。
func (e *Env) SessionFilesByID(ctx context.Context, ids []string) map[string][]string {
	if len(ids) == 0 {
		return nil
	}
	files := make(map[string][]string, len(ids))
	for _, id := range ids {
		files[id] = nil
	}
	for _, d := range harnessdef.All {
		if ctx.Err() != nil {
			return nil
		}
		Of(d).AppendRecordsNamed(ctx, e, files)
	}
	return files
}

// SessionIDs 是全部会话记录的 id。
func (e *Env) SessionIDs() map[string]bool {
	ids := map[string]bool{}
	for _, p := range e.SessionFiles() {
		ids[SessionIDOfPath(p)] = true
	}
	return ids
}

// InsideRoot 判断 p 的真实路径是否是这台主机上某种工具存会话记录的地方里的一份记录。
func (e *Env) InsideRoot(p string) bool {
	real := fsutil.RealPath(p)
	return slices.ContainsFunc(All, func(h Harness) bool { return h.HoldsRecord(e, real) })
}

// SessionFile 返回会话号 session 的记录路径。有多份时取最新的有效副本。
func (e *Env) SessionFile(session string) string {
	if !fsutil.IsSessionID(session) {
		return ""
	}
	return pickSessionFile(e.SessionFilesNamed(session))
}

// SessionFileFor 按指定工具名优先定位会话号 session 的记录路径，查不到时回退到全工具查找。
func (e *Env) SessionFileFor(harnessName, session string) string {
	if !fsutil.IsSessionID(session) {
		return ""
	}
	if harnessName != "" {
		files := map[string][]string{session: nil}
		For(harnessName).AppendRecordsNamed(context.Background(), e, files)
		if picked := pickSessionFile(files[session]); picked != "" {
			return picked
		}
	}
	return e.SessionFile(session)
}

func pickSessionFile(files []string) string {
	if len(files) == 1 {
		return files[0]
	}
	fsutil.SortNewestFirst(files)
	for _, path := range files {
		if ValidCopy(OpenRecord(path), fsutil.StatFile(path)) {
			return path
		}
	}
	return ""
}

// DetectDefaultHarness 按 harnessdef.All 顺序（Claude Code 优先，与探测推荐一致）检测这台主机上第一个已安装的 CLI 工具；都未装时返回默认工具名。
// 仅检查 PATH 与 ~/.local/bin 下的可执行文件存在性，不派生子进程。
func (e *Env) DetectDefaultHarness() string {
	home := ""
	if e != nil {
		home = e.Home
	}
	for _, def := range harnessdef.All {
		h := For(def.Name())
		bin := strings.TrimSpace(os.Getenv("ZETA_" + strings.ToUpper(h.Name()) + "_BIN"))
		if bin == "" {
			if cli := h.CLI(); cli != nil {
				bin = cli.Command
			}
		}
		if harnessdef.HasCLI(bin, home) {
			return h.Name()
		}
	}
	return harnessdef.Default.Name()
}

// ClaudeAutoCompactEnabled 读取 ~/.claude/settings.json 的 autoCompactEnabled；缺失或读取失败时返回 true（与 Claude Code 默认一致）。
func (e *Env) ClaudeAutoCompactEnabled() bool {
	if e == nil || e.Claude == "" {
		return true
	}
	data, err := os.ReadFile(filepath.Join(e.Claude, "settings.json"))
	if err != nil {
		return true
	}
	var s struct {
		AutoCompactEnabled *bool `json:"autoCompactEnabled"`
	}
	if json.Unmarshal(data, &s) != nil || s.AutoCompactEnabled == nil {
		return true
	}
	return *s.AutoCompactEnabled
}
