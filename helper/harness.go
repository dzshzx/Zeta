package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"slices"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/dzshzx/Zeta/helper/accounts"
	"github.com/dzshzx/Zeta/helper/accounts/agy"
	"github.com/dzshzx/Zeta/helper/accounts/codex"
	"github.com/dzshzx/Zeta/helper/agystore"
	"github.com/dzshzx/Zeta/helper/claudecfg"
	"github.com/dzshzx/Zeta/helper/clilogin"
	"github.com/dzshzx/Zeta/helper/codexstore"
	"github.com/dzshzx/Zeta/helper/conv"
	"github.com/dzshzx/Zeta/helper/harnessdef"
	"github.com/dzshzx/Zeta/helper/locales"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	ctxusage "github.com/dzshzx/Zeta/helper/usage"
)

// harness 是核心对一种工具（Claude Code、Antigravity）的了解：不依赖主机的那部分（叫什么、能做什么、进程怎么起）嵌着
// harnessdef.Harness，这里加上在这台主机上要做的事：账号与额度、配置、对话的部件、会话与记录目录。每种工具一个实现。
// 按协议里的名字取（harnessFor），按会话号认出是哪种（sessionHarness），按会话记录路径打开记录对象（openRecord）；
// 调用方只调方法，不按名字分支，加一种工具只加一个实现。
//
// 实现都是没有状态的值（只在 harnesses 里建）：要用这台主机的目录时传 e，要缓存的由调用方拿着（conversation 建的部件）。
// 方法可以在几个 goroutine 里同时调。
type harness interface {
	harnessdef.Harness

	// accounts 是这种工具在这台主机上的账号（accounts.* 方法），lang 是发请求的客户端的语言。
	accounts(e *env, lang string) accountHost
	// quota 是这种工具的订阅额度（quota.* 方法、对话交来的额度、quota.watch）。
	quota(e *env) quotaBackend

	// launch 是起托管进程前对参数和环境的最后一步（在用中转时带上中转的设置）。不改传进来的 env。
	launch(e *env, args []string, env map[string]string) ([]string, map[string]string)
	// relayOps 是这种工具在中转上的模型目录与默认模型回调（注入给 claudecfg.Store）。
	relayOps(home string) claudecfg.RelayOps
	// conversation 是这种工具给对话的部件（conv.Deps.Harnesses），一个核心进程建一份：里面的读取器带缓存，
	// 额度存了以后调 quotaChanged。
	conversation(e *env, quotaChanged func()) *conv.Harness
	// debugLogs 是这种工具自己的调试或运行日志在 e 这台主机上的目录，和要算进来的文件名后缀（空是都算），诊断页列它们（diag.files）。
	debugLogs(e *env) (dir, suffix string)
	// cli 是这种工具在这台主机上的 CLI 版本查询、更新与安装配置（system.cli*）。
	cli() *cliTool
	// sessionStart 识别终端 SessionStart hook 的输入载荷，返回释放目标与忙时回复；不属于本工具时 ok 为假。
	sessionStart(input obj) (sessionStartInfo, bool)
	// findSubagent 在本工具存储下定位发起子代理的工具调用 toolUse（或已知子代理 ID hint）对应的记录。
	findSubagent(e *env, toolUse, hint string, sessions []string) (subagentFound, bool, error)
	// storagePlans 返回本工具在存储页注册的可统计/可清理项。
	storagePlans() []storagePlanDef
	// storageProjects 统计本工具在存储页展示的会话项目条目。
	storageProjects(ctx *storageCtx) []storageProject
	// storageSessions 列出本工具名下项目 project 的各会话占用；不属于本工具项目时 ok 为假。
	storageSessions(ctx *storageCtx, project string) (projectUsage, bool, error)

	// openRecord 按会话记录路径认领并打开一份记录对象；没有自己记号的默认工具总是返回假，由 openRecord(path) 兜底。
	openRecord(path string) (record, bool)
	// deleteUnrecorded 删会话 id 只存在这种工具自己存储里的数据（找不到会话记录文件时）；没有这样的数据时 ok 为假。
	deleteUnrecorded(e *env, id string) (d deletedRecord, ok bool, err error)
	// holdsRecord：真实路径 real 是 e 这台主机上这种工具存会话记录的地方里的一份记录（insideRoot）。
	holdsRecord(e *env, real string) bool
	// records 是 e 这台主机上这种工具的全部会话记录（sessionFiles）。
	records(e *env) []string
	// recordsNamed 是 e 这台主机上这种工具里会话号 id 的会话记录（sessionFilesNamed）：存在就算，包括断了的链接。
	recordsNamed(e *env, id string) []string
	// watchDirs 是会话列表要盯的这种工具的目录（sessionWatch.wantedDirs）：里面变了，会话列表或忙闲就可能变了。
	// 还不在的也列上，调用方盯它的上级等它建出来。
	watchDirs(e *env) []string

	// ownsSession：会话号 id 认得出是这种工具的，还没有会话记录（托管进程刚起）时也算。没有自己记号的工具（默认工具
	// Claude Code）总是假，由 sessionHarness 兜底认领。
	ownsSession(e *env, id string) bool
	// mark 把会话 id 的归档或置顶（mark 是 markArchived 或 markPinned）记在这种工具自己的存储里，返回记了没有；
	// 没记的由调用方记进 Zeta 的标记文件（markSessions）。
	mark(e *env, id, mark string, on bool) (bool, error)
	// resume 在终端窗口里接着会话 id（工作目录 cwd），等它退出；起不了时说给 w。resumeCommand 是提示里给的那条命令。
	resume(w io.Writer, e *env, id, cwd string)
	resumeCommand(id string) string
}

// record 是一份已经定位到所属工具的会话记录（由 openRecord 打开），打开时只解析一次路径，后续方法不再重复传入路径。
type record interface {
	// harness 返回这份记录所属的工具实现。
	harness() harness
	// summarize 读这份记录的概要；known 不为 nil 时另定下最新回答时间 replied（见 summarizeAfter）。
	summarize(known *replyMark) (summary, bool, error)
	// rename 把清理过的标题 title 写进这份记录。
	rename(title string) error
	// delete 删这份记录和附带的东西；记录已经不在不算出错。
	delete(e *env) (deletedRecord, error)
	// sessionID 是这份记录的会话号。
	sessionID() string
	// readTimeline 把这份记录读成要显示的事件（readHistory）。
	readTimeline() (*timeline, error)
	// exportBlocks 是这份记录导出要的块和各工具调用的结果（按调用的 id）。
	exportBlocks() ([]exportBlock, map[string]obj, error)
	// search 照 s 在这份记录里找第一处命中（searcher.file）。
	search(s searcher) (role, snip string, found bool)
	// title 读这份记录现在的标题；跟读的状态记在 f 里（titleFollower.read）。
	title(f *titleFollower) string
	// metaStamp 是这份记录之外、改了会让概要变的东西的变化标记，没有这类东西时是空串；
	// dbRows 由调用方在一次快照里共用（recordMetaStamp）。
	metaStamp(dbRows map[string]map[string]string) string
	// image 按 history 给出的位置 position 取回这份记录里的一张图片（sessionImage）。
	image(position string) (recordImage, error)
	// subagentUsages 是这份记录里各子代理的用量（newSubagentUsages）。
	subagentUsages(e *env) subagentUsages
	// readSubagentChunk 从 offset（第 line 行）起增量读取最多 chunk 字节的子代理记录整行块。
	readSubagentChunk(offset, line int64, chunk int) (subagentRead, error)
	// subagentEvents 把子代理记录从第 line 行起读到的整行 data 直接转成强类型 SubagentEvent，返回事件和读完后的行号。
	subagentEvents(data []byte, line int64) ([]conv.SubagentEvent, int64)
}

// 会话的两种标记（harness.mark）。
const (
	markArchived = "archived"
	markPinned   = "pinned"
)

// harnesses 是核心认得的全部工具，harnessdef 里的每种工具一个实现。
var harnesses = []harness{agyHarness{harnessdef.Agy}, codexHarness{harnessdef.Codex}, claudeHarness{harnessdef.Claude}}

// harnessOf 是工具 d 在核心里的实现。
func harnessOf(d harnessdef.Harness) harness {
	return harnesses[slices.IndexFunc(harnesses, func(h harness) bool { return h.Name() == d.Name() })]
}

// harnessFor 是名字 name 的工具；空串和不认识的是默认工具（harnessdef.For）。
func harnessFor(name string) harness { return harnessOf(harnessdef.For(name)) }

// openRecord 按会话记录路径认领并打开对应的记录对象；都不认领时由默认工具（Claude Code）兜底。
func openRecord(path string) record {
	for _, h := range harnesses {
		if r, ok := h.openRecord(path); ok {
			return r
		}
	}
	return claudeRecord{h: harnessOf(harnessdef.Default).(claudeHarness), path: path}
}

// recordHarness 是会话记录 path 所属的工具。
func recordHarness(path string) harness { return openRecord(path).harness() }

// sessionHarness 是会话号 id 所属的工具。
func sessionHarness(e *env, id string) harness {
	return pickHarness(func(h harness) bool { return h.ownsSession(e, id) })
}

// pickHarness 是 harnesses 里 owns 认的那个；都不认时是默认工具（harnessdef.Default）。
func pickHarness(owns func(harness) bool) harness {
	for _, h := range harnesses {
		if owns(h) {
			return h
		}
	}
	return harnessOf(harnessdef.Default)
}

// accountHost 是一种工具在这台主机上的账号：accounts.* 方法照它做（dispatchAccounts）。
type accountHost interface {
	List(context.Context) (accounts.State, error)
	Switch(context.Context, string) error
	Save(context.Context) (string, error)
	PrepareLogin(context.Context) (string, error)
	Remove(context.Context, string) error
	SaveRelay(context.Context, accounts.RelayInput) error
	RemoveRelay(context.Context, string) error
	RelayModels(context.Context, accounts.ModelsQuery) ([]accounts.RelayModel, error)
	// LoginStart、LoginSubmit、LoginCancel、LoginActive 是 accounts.login_*：起登录、交授权码、放弃进行中的登录、判定是否有登录在等授权码。
	LoginStart(context.Context) (any, error)
	LoginSubmit(ctx context.Context, code string) (any, error)
	LoginCancel()
	LoginActive() bool
	// Logout 退出在用的登录（accounts.logout）。
	Logout(context.Context) error
}

// claudeHarness 是 Claude Code：配置在 ~/.claude，会话记录在 ~/.claude/projects，账号由 claude-switch 管（helper/accounts）。
type claudeHarness struct{ harnessdef.Harness }

type claudeAccounts struct {
	*accounts.Host
	e *env
}

func (a claudeAccounts) LoginStart(ctx context.Context) (any, error) {
	return a.e.claudeLogin.Start(ctx, claudeLoginHooks(a.e, a.Host), clilogin.Timeouts{})
}
func (a claudeAccounts) LoginSubmit(ctx context.Context, code string) (any, error) {
	return a.e.claudeLogin.Submit(ctx, code)
}
func (a claudeAccounts) LoginCancel() { a.e.claudeLogin.Cancel() }
func (a claudeAccounts) LoginActive() bool {
	return a.e != nil && a.e.claudeLogin.Active()
}
func (a claudeAccounts) Logout(ctx context.Context) error { return logoutClaude(ctx, a.e) }

func (claudeHarness) accounts(e *env, lang string) accountHost {
	return claudeAccounts{&accounts.Host{Home: e.tilde(), Lang: lang, Package: e.name, Gate: e.accountGate,
		EndIdle: func() { endIdleHosted(e) }}, e}
}

type stampedQuotaStore interface {
	quotaStore
	LoginStamp() string
}

func newQuotaBackend(
	harnessName string,
	store stampedQuotaStore,
	currentRelay func() string,
	loginEnded func() bool,
	query func(context.Context) (json.RawMessage, error),
) quotaBackend {
	return quotaBackend{
		harness:      harnessName,
		store:        store,
		currentRelay: currentRelay,
		loginEnded:   loginEnded,
		loginStamp:   store.LoginStamp,
		fetchUsage: func(ctx context.Context) (json.RawMessage, error) {
			if store.LoginStamp() == "" {
				return nil, nil
			}
			return query(ctx)
		},
	}
}

func relayOpsFor(p accounts.RelayProvider, home string) claudecfg.RelayOps {
	return claudecfg.RelayOps{
		Active:          func() bool { return p.CurrentRelay(home) != "" },
		ReadCatalog:     func(ctx context.Context) (claudecfg.ModelCatalog, error) { return p.ReadModelCatalog(ctx, home) },
		DefaultModel:    func(ctx context.Context) (string, error) { return p.RelayDefaultModel(ctx, home) },
		SetDefaultModel: func(ctx context.Context, v string) (bool, error) { return p.SetRelayDefaultModel(ctx, home, v) },
	}
}

func launchWithRelayEnv(args []string, env, relayEnv map[string]string) ([]string, map[string]string) {
	env = maps.Clone(env)
	if env == nil {
		env = map[string]string{}
	}
	if exe, err := os.Executable(); err == nil && exe != "" {
		env["ZETA_HELPER_BIN"] = exe
	}
	for k, v := range relayEnv {
		if env[k] == "" {
			env[k] = v
		}
	}
	return args, env
}

func (h claudeHarness) quota(e *env) quotaBackend {
	home := e.tilde()
	return newQuotaBackend(
		h.Name(),
		accounts.QuotaStore{Home: home},
		func() string { return accounts.CurrentRelay(home) },
		func() bool { return claudeLoginEnded(home) },
		func(ctx context.Context) (json.RawMessage, error) { return accounts.QueryUsage(ctx, home, e.name) },
	)
}

func (claudeHarness) launch(e *env, args []string, env map[string]string) ([]string, map[string]string) {
	return launchArgs(e.tilde(), args), env
}

// launchArgs 是交给 claude 的参数：切换记录指着中转（claude-switch 的非账号目标）时前面加上 --settings <那份设置>，
// Claude Code 才照它的 env.ANTHROPIC_BASE_URL 和 apiKeyHelper 连中转；不带时它当成没登录（2.1.330 实测：
// 「Not logged in · Please run /login」）。每次起进程时读，换过中转、换回账号后新起的进程跟着变。
func launchArgs(home string, args []string) []string {
	if s := accounts.Settings(home); s != "" {
		return append([]string{"--settings", s}, args...)
	}
	return args
}

func (claudeHarness) relayOps(home string) claudecfg.RelayOps {
	return relayOpsFor(accounts.ClaudeRelayProvider(), home)
}

func (h claudeHarness) conversation(e *env, quotaChanged func()) *conv.Harness {
	return &conv.Harness{
		DefaultMode: (&defaultModeCache{path: e.claude + "/settings.json"}).get,
		Quota:       newQuotaSink(h.quota(e), quotaChanged),
	}
}

func (claudeHarness) debugLogs(e *env) (string, string) { return e.claude + "/debug", "" }

var claudeCLI = cliTool{
	script:          `PATH="$PATH:$HOME/.local/bin"; exec claude "$@"`,
	argv0:           "zeta-claude",
	installURL:      "https://claude.ai/install.sh",
	busyErr:         func() error { return locales.Err("errClaudeUpdating") },
	installNoBinMsg: locales.M("errClaudeInstallVerify"),
	parseVersion: func(out string) string {
		version, _, _ := strings.Cut(out, " ")
		return version
	},
	enrichStatus: enrichClaudeStatus,
}

func (claudeHarness) cli() *cliTool { return &claudeCLI }

func (claudeHarness) sessionStart(input obj) (sessionStartInfo, bool) {
	sid := asString(input["session_id"])
	if sid == "" || !isSessionID(sid) || asString(input["source"]) != "resume" {
		return sessionStartInfo{}, false
	}
	return sessionStartInfo{
		harness:   sessionproto.HarnessClaude,
		id:        sid,
		resumeCmd: "claude --resume",
		busyReply: func(msg string) obj { return obj{"systemMessage": msg} },
	}, true
}

func (claudeHarness) findSubagent(e *env, toolUse, hint string, sessions []string) (subagentFound, bool, error) {
	return e.findClaudeSubagent(toolUse, hint, sessions)
}

func (claudeHarness) storagePlans() []storagePlanDef { return claudeStoragePlans() }

func (claudeHarness) storageProjects(ctx *storageCtx) []storageProject {
	return scanClaudeProjects(ctx)
}

func (claudeHarness) storageSessions(ctx *storageCtx, project string) (projectUsage, bool, error) {
	return storageClaudeSessions(ctx, project)
}

func (claudeHarness) openRecord(string) (record, bool) { return nil, false }

func (claudeHarness) deleteUnrecorded(*env, string) (deletedRecord, bool, error) {
	return deletedRecord{}, false, nil
}

func (claudeHarness) holdsRecord(e *env, real string) bool {
	return strings.HasPrefix(real, realPath(e.root)+"/") && strings.HasSuffix(real, ".jsonl")
}

// records：~/.claude/projects 下各项目里的 *.jsonl。
func (claudeHarness) records(e *env) []string {
	var files []string
	for _, project := range globNames(e.root, true, nil) {
		dir := joinPath(e.root, project)
		for _, name := range globNames(dir, false, func(n string) bool { return strings.HasSuffix(n, ".jsonl") }) {
			files = append(files, joinPath(dir, name))
		}
	}
	return files
}

// recordsNamed：各项目里叫 <id>.jsonl 的。
func (claudeHarness) recordsNamed(e *env, id string) []string {
	var files []string
	for _, project := range globNames(e.root, true, nil) {
		if p := joinPath(joinPath(e.root, project), id+".jsonl"); lexists(p) {
			files = append(files, p)
		}
	}
	return files
}

// watchDirs：存会话记录的目录和其中各项目，加上 Claude Code 各进程登记自己会话的目录。
func (claudeHarness) watchDirs(e *env) []string {
	dirs := []string{e.root, e.sessions}
	for _, project := range globNames(e.root, true, nil) {
		dirs = append(dirs, joinPath(e.root, project))
	}
	return dirs
}

// claudeRecord 是 Claude Code 的一份会话记录（~/.claude/projects 下的一份 .jsonl）。
type claudeRecord struct {
	h    claudeHarness
	path string
}

func (r claudeRecord) harness() harness { return r.h }

func (r claudeRecord) summarize(known *replyMark) (summary, bool, error) {
	return scanClaudeSummary(r.path, known)
}

func (r claudeRecord) rename(title string) error { return appendCustomTitle(r.path, title) }

func (r claudeRecord) delete(e *env) (deletedRecord, error) { return deleteClaudeRecord(e, r.path) }

func (r claudeRecord) sessionID() string { return dropRunes(baseName(r.path), 6) }

func (r claudeRecord) readTimeline() (*timeline, error) { return readClaudeEvents(r.path) }

func (r claudeRecord) exportBlocks() ([]exportBlock, map[string]obj, error) {
	return exportClaudeBlocks(r.path)
}

func (r claudeRecord) search(s searcher) (string, string, bool) { return s.claudeFile(r.path) }

func (r claudeRecord) title(f *titleFollower) string { return f.readClaude(r.path) }

func (r claudeRecord) image(position string) (recordImage, error) {
	return claudeImage(r.path, position)
}

func (claudeRecord) metaStamp(map[string]map[string]string) string { return "" }

func (r claudeRecord) subagentUsages(e *env) subagentUsages { return claudeSubagentUsages(e, r.path) }

func (r claudeRecord) readSubagentChunk(offset, line int64, chunk int) (subagentRead, error) {
	return readJSONLSubagentChunk(r.path, offset, line, chunk)
}

func (claudeRecord) subagentEvents(data []byte, line int64) ([]conv.SubagentEvent, int64) {
	return claudeSubagentEvents(data, line)
}

func (claudeHarness) ownsSession(*env, string) bool { return false }

func (claudeHarness) mark(*env, string, string, bool) (bool, error) { return false, nil }

func (claudeHarness) resume(w io.Writer, e *env, id, cwd string) {
	runResume(w, id, cwd, accounts.Settings(e.tilde()))
}

func (claudeHarness) resumeCommand(id string) string { return "claude --resume " + id }

// agyHarness 是 Antigravity CLI（agy）：配置和会话都在 ~/.gemini/antigravity-cli（helper/agystore），账号由 helper/accounts/agy 管，
// 对话由 host-run 在自己进程里跑 agy 桥接（helper/agybridge）。
type agyHarness struct{ harnessdef.Harness }

func (agyHarness) accounts(e *env, lang string) accountHost {
	return agy.NewHost(e.tilde(), lang, e.name, e.accountGate, e.agyLogin, func() { endIdleHosted(e) })
}

func (h agyHarness) quota(e *env) quotaBackend {
	home := e.tilde()
	return newQuotaBackend(
		h.Name(),
		agy.NewQuotaStore(home),
		func() string { return agy.CurrentRelay(home) },
		nil,
		func(ctx context.Context) (json.RawMessage, error) { return agy.QueryUsageJSON(ctx, home) },
	)
}

func (agyHarness) launch(e *env, args []string, env map[string]string) ([]string, map[string]string) {
	return launchWithRelayEnv(args, env, agy.ActiveRelayEnv(e.tilde()))
}

func (agyHarness) relayOps(home string) claudecfg.RelayOps {
	return relayOpsFor(agy.RelayProvider(), home)
}

func (h agyHarness) conversation(e *env, quotaChanged func()) *conv.Harness {
	artifacts, swarm, liveUsage := new(agystore.ArtifactReader), agystore.NewSwarmReader(nil), agystore.NewUsageReader()
	settings := e.agy + "/settings.json"
	toolPermission := (&defaultModeCache{path: settings, parse: claudecfg.AgyToolPermissionFromSettings}).get
	quota := h.quota(e)
	return &conv.Harness{
		DefaultMode:    (&defaultModeCache{path: settings, parse: claudecfg.AgyDefaultModeFromSettings}).get,
		Quota:          newQuotaSink(quota, quotaChanged),
		QueryQuota:     func() (json.RawMessage, error) { return quota.fetchUsage(context.Background()) },
		AllowAllLocked: func() bool { return toolPermission() == harnessdef.AgyToolAlwaysProceed },
		Artifacts:      func(session string) []sessionproto.ArtifactInfo { return artifacts.List(e.agy, session) },
		ReadArtifact: func(session, name string) (sessionproto.ArtifactContent, error) {
			return agystore.ReadArtifact(e.agy, session, name)
		},
		Swarm: func(session string) *sessionproto.SwarmSnapshot { return swarm.Read(e.agy, session) },
		LiveUsage: func(session string) *ctxusage.ExternalUsage {
			u := liveUsage.ReadSession(e.agy, session)
			if u == nil {
				return nil
			}
			return &ctxusage.ExternalUsage{
				MainTotal:       agyTokens(u.MainTotal),
				MainLatestModel: u.MainLatestModel,
				Children:        agyModelTokens(u.ChildModels),
			}
		},
		CachedModels: func() json.RawMessage { return agyCachedModelsJSON(e.home) },
	}
}

func agyCachedModelsJSON(home string) json.RawMessage {
	cat, ok := agystore.LoadModelCatalog(home, 0)
	if !ok || len(cat.Models) == 0 {
		return nil
	}
	type modelEntry struct {
		Value                 string   `json:"value"`
		DisplayName           string   `json:"displayName"`
		SupportsEffort        bool     `json:"supportsEffort"`
		SupportedEffortLevels []string `json:"supportedEffortLevels,omitempty"`
	}
	models := make([]modelEntry, len(cat.Models))
	for i, m := range cat.Models {
		models[i] = modelEntry{
			Value:                 m.ID,
			DisplayName:           cmp.Or(m.DisplayName, m.ID),
			SupportsEffort:        len(m.SupportedEffortLevels) > 0,
			SupportedEffortLevels: m.SupportedEffortLevels,
		}
	}
	raw, err := json.Marshal(models)
	if err != nil {
		return nil
	}
	return raw
}

// debugLogs：agy 的运行日志（跳过 cli.log 这类符号链接由 newestFiles 管）。
func (agyHarness) debugLogs(e *env) (string, string) { return e.agy + "/log", ".log" }

var agyCLI = cliTool{
	script:          `PATH="$PATH:$HOME/.local/bin"; exec "${ZETA_AGY_BIN:-agy}" "$@"`,
	argv0:           "zeta-agy",
	installURL:      "https://antigravity.google/cli/install.sh",
	busyErr:         func() error { return locales.Err("errAgyUpdating") },
	installNoBinMsg: locales.M("errAgyInstallVerify"),
	parseVersion:    parseAgyVersion,
	onSuccess:       agystore.InvalidateModelCatalog,
}

func (agyHarness) cli() *cliTool { return &agyCLI }

func (agyHarness) sessionStart(input obj) (sessionStartInfo, bool) {
	cid := cmp.Or(asString(input["conversationId"]), asString(input["conversation_id"]))
	src := asString(input["source"])
	if !isSessionID(cid) || (src != "" && src != "resume") {
		return sessionStartInfo{}, false
	}
	return sessionStartInfo{
		harness:   sessionproto.HarnessAgy,
		id:        cid,
		resumeCmd: "agy --conversation",
		busyReply: func(msg string) obj {
			return obj{"injectSteps": []obj{{"systemMessage": obj{"systemMessage": msg}}}}
		},
	}, true
}

func (agyHarness) findSubagent(e *env, toolUse, hint string, sessions []string) (subagentFound, bool, error) {
	if f, ok := agystore.FindSubagent(e.agy, toolUse, hint, sessions); ok {
		return subagentFound{path: f.Path, meta: f.Meta}, true, nil
	}
	return subagentFound{}, false, nil
}

func (agyHarness) storagePlans() []storagePlanDef {
	return []storagePlanDef{
		{"agy-logs", planAgyLogs},
		{"agy-orphan", planAgyOrphan},
	}
}

func (agyHarness) storageProjects(ctx *storageCtx) []storageProject {
	brainRoot := joinPath(ctx.e.agy, "brain")
	convRoot := joinPath(ctx.e.agy, "conversations")
	subagents := agystore.SubagentSessionIDs(ctx.e.agy)
	var totalBytes, totalFiles int64
	sessions := 0
	for _, id := range children(brainRoot) {
		if !agystore.IsSessionID(id) || subagents[id] {
			continue
		}
		path := joinPath(brainRoot, id)
		if !isRealDir(path) {
			continue
		}
		sessions++
		u := measure(path, ctx.seen)
		totalBytes += u.bytes
		totalFiles += u.files
		for _, suffix := range []string{".db", ".db-wal", ".db-shm", ".pb", ".lock"} {
			if cu := measure(joinPath(convRoot, id+suffix), ctx.seen); cu.bytes > 0 || cu.files > 0 {
				totalBytes += cu.bytes
				totalFiles += cu.files
			}
		}
	}
	if sessions == 0 {
		return nil
	}
	return []storageProject{{Dir: agyStorageProjectDir, Bytes: totalBytes, Files: totalFiles, Sessions: sessions, Cwd: "Antigravity"}}
}

func (agyHarness) storageSessions(ctx *storageCtx, project string) (projectUsage, bool, error) {
	if project != agyStorageProjectDir {
		return projectUsage{}, false, nil
	}
	brainRoot := joinPath(ctx.e.agy, "brain")
	convRoot := joinPath(ctx.e.agy, "conversations")
	subagents := agystore.SubagentSessionIDs(ctx.e.agy)
	u := projectUsage{Sessions: []sessionUsage{}}
	for _, id := range children(brainRoot) {
		if !agystore.IsSessionID(id) || subagents[id] {
			continue
		}
		dir := joinPath(brainRoot, id)
		if !isRealDir(dir) {
			continue
		}
		m := measure(dir, ctx.seen)
		size := m.bytes
		for _, suffix := range []string{".db", ".db-wal", ".db-shm", ".pb", ".lock"} {
			size += measure(joinPath(convRoot, id+suffix), ctx.seen).bytes
		}
		file := agystore.TranscriptPath(ctx.e.agy, id)
		updated := int64(m.newest * 1000)
		if lexists(file) {
			updated = millis(mtimeFollow(file))
		}
		u.Sessions = append(u.Sessions, sessionUsage{
			ID:      id,
			File:    file,
			Bytes:   size,
			Updated: updated,
			Live:    ctx.keep[id],
		})
	}
	return u, true, nil
}

func (h agyHarness) openRecord(path string) (record, bool) {
	agyDir, id, ok := agystore.ParseTranscriptPath(path)
	if !ok {
		return nil, false
	}
	return agyRecord{h: h, path: path, agyDir: agyDir, id: id}, true
}

func (h agyHarness) deleteUnrecorded(e *env, id string) (deletedRecord, bool, error) {
	if !agystore.HasSessionData(e.agy, id) {
		return deletedRecord{}, false, nil
	}
	d, err := agyRecord{h: h, path: agystore.TranscriptPath(e.agy, id), agyDir: e.agy, id: id}.delete(e)
	return d, true, err
}

func (agyHarness) holdsRecord(e *env, real string) bool {
	_, ok := agystore.SessionIDFromTranscript(realPath(e.agy), real)
	return ok
}

// records：会话列表里的那些会话的顶层记录（agystore.ListedTranscriptFiles）。
func (agyHarness) records(e *env) []string { return agystore.ListedTranscriptFiles(e.agy) }

func (agyHarness) recordsNamed(e *env, id string) []string {
	if !agystore.IsSessionID(id) {
		return nil
	}
	if p := agystore.TranscriptPath(e.agy, id); lexists(p) {
		return []string{p}
	}
	return nil
}

// watchDirs：agy 的目录和其中的会话目录（brain）、标记（annotations）、在跑的进程（presence），
// 加上最新的 listLimit 个会话目录和它们的记录所在的目录。
func (agyHarness) watchDirs(e *env) []string {
	brain := joinPath(e.agy, "brain")
	dirs := []string{e.agy, brain, joinPath(e.agy, "annotations"), joinPath(e.agy, "presence")}
	for _, d := range recentBrainDirs(brain, listLimit) {
		dirs = append(dirs, d, joinPath(d, ".system_generated/logs"))
	}
	return dirs
}

// recentBrainDirs 返回 brainRoot 下按修改时间最新的 limit 个会话目录，避免历史与子代理目录耗尽 inotify watch。
func recentBrainDirs(brainRoot string, limit int) []string {
	ids := globNames(brainRoot, true, nil)
	if len(ids) == 0 {
		return nil
	}
	type timed struct {
		dir   string
		mtime float64
	}
	list := make([]timed, 0, len(ids))
	for _, id := range ids {
		d := joinPath(brainRoot, id)
		mt := max(mtimeFollow(d), mtimeFollow(joinPath(d, ".system_generated/logs/transcript.jsonl")))
		list = append(list, timed{dir: d, mtime: mt})
	}
	sort.Slice(list, func(i, j int) bool { return list[i].mtime > list[j].mtime })
	if len(list) > limit {
		list = list[:limit]
	}
	out := make([]string, len(list))
	for i, it := range list {
		out[i] = it.dir
	}
	return out
}

// agyRecord 是 Antigravity 的一份会话记录，打开时已解析好 agy 目录和会话号。
type agyRecord struct {
	h      agyHarness
	path   string
	agyDir string
	id     string
}

func (r agyRecord) harness() harness { return r.h }

func (r agyRecord) summarize(*replyMark) (summary, bool, error) {
	return summarizeAgy(r.agyDir, r.path)
}

func (r agyRecord) rename(title string) error { return agystore.Rename(r.agyDir, r.id, title) }

func (r agyRecord) delete(e *env) (deletedRecord, error) {
	had, err := agystore.Delete(e.agy, r.id)
	return deletedRecord{File: r.path, Dir: had}, err
}

func (r agyRecord) sessionID() string { return r.id }

func (r agyRecord) readTimeline() (*timeline, error) {
	tl, err := agystore.ReadTimeline(r.path)
	if err != nil {
		return nil, err
	}
	return &timeline{
		events:     tl.Events,
		owners:     tl.Owners,
		metaModel:  tl.Model,
		metaEffort: tl.Effort,
		usages: func(*env) subagentUsages {
			return subagentUsages{newAgySubagents(tl.HistoryUsage(r.agyDir, r.path))}
		},
	}, nil
}

func (r agyRecord) exportBlocks() ([]exportBlock, map[string]obj, error) {
	tl, err := agystore.ReadTimeline(r.path)
	if err != nil {
		return nil, nil, err
	}
	blocks, results := exportTimelineBlocks(tl.Events)
	return blocks, results, nil
}

func (r agyRecord) search(s searcher) (string, string, bool) { return s.agyFile(r.path) }

func (r agyRecord) title(*titleFollower) string { return agystore.ReadTitle(r.agyDir, r.id) }

// image：读取 agy 会话里的图片。
func (r agyRecord) image(position string) (recordImage, error) {
	mt, data, err := agystore.ReadSessionImage(r.agyDir, r.id, position)
	if err != nil {
		return recordImage{}, err
	}
	return recordImage{MediaType: mt, Data: data}, nil
}

func (r agyRecord) metaStamp(dbRows map[string]map[string]string) string {
	return agyMetaStamp(r.agyDir, r.id, dbRows)
}

func (r agyRecord) subagentUsages(*env) subagentUsages {
	return subagentUsages{newAgySubagents(agystore.HistoryUsage(r.agyDir, r.path))}
}

func (r agyRecord) readSubagentChunk(offset, line int64, chunk int) (subagentRead, error) {
	return readJSONLSubagentChunk(r.path, offset, line, chunk)
}

func (r agyRecord) subagentEvents(data []byte, line int64) ([]conv.SubagentEvent, int64) {
	return agystore.SubagentChunkEventsWithSeed(r.path, data, line)
}

func (agyHarness) ownsSession(e *env, id string) bool { return e.isAgyDeskSession(id) }

func (agyHarness) mark(e *env, id, mark string, on bool) (bool, error) {
	if !agystore.IsSessionID(id) || !agystore.HasSessionData(e.agy, id) {
		return false, nil
	}
	if mark == markPinned {
		return true, agystore.SetAnnotationPinned(e.agy, id, on)
	}
	return true, agystore.SetAnnotationArchived(e.agy, id, on)
}

func (agyHarness) resume(w io.Writer, e *env, id, cwd string) { runAgyResume(w, e.tilde(), id, cwd) }

func (agyHarness) resumeCommand(id string) string { return "agy --conversation " + id }

// codexHarness 是 Codex CLI（codex）的核心实现：会话存储由 helper/codexstore 管，账号与额度由 helper/accounts/codex 管，
// 对话由 host-run 在自己进程里跑 codex 桥接（helper/codexbridge）。
type codexHarness struct{ harnessdef.Harness }

var errCodexNotImplemented = errors.New("codex backend not yet implemented")

func (codexHarness) accounts(e *env, lang string) accountHost {
	return codex.NewHost(e.tilde(), lang, e.name, e.accountGate, e.codexLogin, func() { endIdleHosted(e) })
}

func (h codexHarness) quota(e *env) quotaBackend {
	home := e.tilde()
	return newQuotaBackend(
		h.Name(),
		codex.NewQuotaStore(home),
		func() string { return codex.CurrentRelay(home) },
		nil,
		func(ctx context.Context) (json.RawMessage, error) { return codex.QueryUsageJSON(ctx, home) },
	)
}

func (codexHarness) launch(e *env, args []string, env map[string]string) ([]string, map[string]string) {
	return launchWithRelayEnv(args, env, codex.ActiveRelayEnv(e.tilde()))
}

func (codexHarness) relayOps(home string) claudecfg.RelayOps {
	return relayOpsFor(codex.RelayProvider(), home)
}

func (h codexHarness) conversation(e *env, quotaChanged func()) *conv.Harness {
	quota := h.quota(e)
	cfgPath := codexstore.Dir(e.home) + "/config.toml"
	return &conv.Harness{
		DefaultMode: (&defaultModeCache{path: cfgPath, parse: claudecfg.CodexDefaultModeFromConfig}).get,
		Quota:       newQuotaSink(quota, quotaChanged),
		QueryQuota:  func() (json.RawMessage, error) { return quota.fetchUsage(context.Background()) },
	}
}

func (codexHarness) debugLogs(e *env) (string, string) {
	return codexstore.Dir(e.home) + "/log", ".log"
}

var codexCLI = cliTool{
	script:          `PATH="$PATH:$HOME/.local/bin"; exec "${ZETA_CODEX_BIN:-codex}" "$@"`,
	argv0:           "zeta-codex",
	installURL:      "https://chatgpt.com/codex/install.sh",
	installEnv:      []string{"CODEX_NON_INTERACTIVE=1"},
	busyErr:         func() error { return locales.Err("errCodexUpdating") },
	installNoBinMsg: locales.M("errCodexInstallVerify"),
	parseVersion:    parseAgyVersion,
}

func (codexHarness) cli() *cliTool { return &codexCLI }

func (codexHarness) sessionStart(input obj) (sessionStartInfo, bool) {
	tid := cmp.Or(asString(input["thread_id"]), asString(input["threadId"]))
	src := asString(input["source"])
	if !isSessionID(tid) || (src != "" && src != "resume") {
		return sessionStartInfo{}, false
	}
	return sessionStartInfo{
		harness:   sessionproto.HarnessCodex,
		id:        tid,
		resumeCmd: "codex resume",
		busyReply: func(msg string) obj { return obj{"systemMessage": msg} },
	}, true
}

func (codexHarness) findSubagent(e *env, toolUse, hint string, sessions []string) (subagentFound, bool, error) {
	if f, ok := codexstore.FindSubagent(codexstore.Dir(e.home), toolUse, hint, sessions); ok {
		return subagentFound{path: f.Path, meta: f.Meta}, true, nil
	}
	return subagentFound{}, false, nil
}

func (codexHarness) storagePlans() []storagePlanDef {
	return []storagePlanDef{{"codex-logs", planCodexLogs}}
}

func (codexHarness) storageProjects(ctx *storageCtx) []storageProject {
	files := codexstore.ListedTranscriptFiles(codexstore.Dir(ctx.e.home))
	if len(files) == 0 {
		return nil
	}
	var totalBytes, totalFiles int64
	for _, f := range files {
		u := measure(f, ctx.seen)
		totalBytes += u.bytes
		totalFiles += u.files
	}
	return []storageProject{{Dir: codexStorageProjectDir, Bytes: totalBytes, Files: totalFiles, Sessions: len(files), Cwd: "Codex"}}
}

func (codexHarness) storageSessions(ctx *storageCtx, project string) (projectUsage, bool, error) {
	if project != codexStorageProjectDir {
		return projectUsage{}, false, nil
	}
	files := codexstore.ListedTranscriptFiles(codexstore.Dir(ctx.e.home))
	u := projectUsage{Sessions: []sessionUsage{}}
	for _, f := range files {
		_, id, ok := codexstore.ParseTranscriptPath(f)
		if !ok {
			continue
		}
		m := measure(f, ctx.seen)
		u.Sessions = append(u.Sessions, sessionUsage{
			ID:      id,
			File:    f,
			Bytes:   m.bytes,
			Updated: millis(mtimeFollow(f)),
			Live:    ctx.keep[id],
		})
	}
	return u, true, nil
}

func (h codexHarness) openRecord(path string) (record, bool) {
	codexDir, id, ok := codexstore.ParseTranscriptPath(path)
	if !ok {
		return nil, false
	}
	return codexRecord{h: h, path: path, codexDir: codexDir, id: id}, true
}

func (codexHarness) deleteUnrecorded(e *env, id string) (deletedRecord, bool, error) {
	if !codexstore.IsSessionID(id) {
		return deletedRecord{}, false, nil
	}
	files := codexstore.RecordsNamed(codexstore.Dir(e.home), id)
	if len(files) == 0 {
		return deletedRecord{}, false, nil
	}
	had, err := codexstore.Delete(codexstore.Dir(e.home), id)
	return deletedRecord{File: files[0], Dir: had}, true, err
}

func (codexHarness) holdsRecord(e *env, real string) bool {
	_, ok := codexstore.SessionIDFromTranscript(realPath(codexstore.Dir(e.home)), real)
	return ok
}

func (codexHarness) records(e *env) []string {
	return codexstore.ListedTranscriptFiles(codexstore.Dir(e.home))
}

func (codexHarness) recordsNamed(e *env, id string) []string {
	return codexstore.RecordsNamed(codexstore.Dir(e.home), id)
}

func (codexHarness) watchDirs(e *env) []string {
	return codexstore.WatchDirs(codexstore.Dir(e.home), 32)
}

// codexRecord 是 Codex 的一份会话记录，打开时已解析好 codex 目录和会话号。
type codexRecord struct {
	h        codexHarness
	path     string
	codexDir string
	id       string
}

func (r codexRecord) harness() harness { return r.h }

func (r codexRecord) summarize(*replyMark) (summary, bool, error) {
	cs, ok, err := codexstore.Summarize(r.codexDir, r.path)
	if err != nil || !ok {
		return summary{}, false, err
	}
	return summary{
		id:        cs.ID,
		file:      cs.File,
		cwd:       cs.Cwd,
		title:     cs.Title,
		preview:   cs.Preview,
		updated:   cs.Updated,
		created:   cs.Created,
		replied:   cs.Replied,
		harness:   sessionproto.HarnessCodex,
		fullReply: true,
	}, true, nil
}

func (r codexRecord) rename(title string) error {
	return codexstore.Rename(r.codexDir, r.id, title)
}

func (r codexRecord) delete(e *env) (deletedRecord, error) {
	dir := r.codexDir
	if dir == "" {
		dir = codexstore.Dir(e.home)
	}
	if r.id == "" {
		return deletedRecord{File: r.path}, nil
	}
	had, err := codexstore.Delete(dir, r.id)
	return deletedRecord{File: r.path, Dir: had}, err
}

func (r codexRecord) sessionID() string { return r.id }

func (r codexRecord) readTimeline() (*timeline, error) {
	tl, err := codexstore.ReadTimeline(r.path)
	if err != nil {
		return nil, err
	}
	return &timeline{
		events:     tl.Events,
		owners:     tl.Owners,
		metaModel:  tl.Model,
		metaEffort: tl.Effort,
		usages: func(*env) subagentUsages {
			return subagentUsages{newCodexSubagents(tl.HistoryUsage(r.codexDir, r.path))}
		},
	}, nil
}

func (r codexRecord) exportBlocks() ([]exportBlock, map[string]obj, error) {
	tl, err := codexstore.ReadTimeline(r.path)
	if err != nil {
		return nil, nil, err
	}
	blocks, results := exportTimelineBlocks(tl.Events)
	return blocks, results, nil
}

func (r codexRecord) search(s searcher) (string, string, bool) {
	role, text, ok := codexstore.SearchTranscript(s.ctx, r.path, s.needle)
	if !ok || text == "" {
		return "", "", false
	}
	lower := strings.ToLower(text)
	at := max(0, strings.Index(lower, s.needle))
	return role, snippet(text, utf8.RuneCountInString(lower[:at]), runeLen(s.needle)), true
}

func (r codexRecord) title(*titleFollower) string {
	return codexstore.ReadTitle(r.codexDir, r.id)
}

func (r codexRecord) metaStamp(dbRows map[string]map[string]string) string {
	rows, ok := dbRows[r.codexDir]
	if !ok {
		rows = codexstore.ReadIndex(r.codexDir)
		dbRows[r.codexDir] = rows
	}
	return rows[r.id]
}

func (r codexRecord) image(string) (recordImage, error) {
	return recordImage{}, errCodexNotImplemented
}

func (r codexRecord) subagentUsages(*env) subagentUsages {
	return subagentUsages{newCodexSubagents(codexstore.HistoryUsage(r.codexDir, r.path))}
}

func (r codexRecord) readSubagentChunk(offset, line int64, chunk int) (subagentRead, error) {
	if !strings.HasSuffix(r.path, ".zst") {
		return readJSONLSubagentChunk(r.path, offset, line, chunk)
	}
	fi, err := os.Stat(r.path)
	if err != nil {
		return subagentRead{}, err
	}
	if offset >= fi.Size() {
		return subagentRead{offset: offset, nextOffset: offset, line: line}, nil
	}
	data, err := codexstore.ReadSubagentZst(r.path)
	if err != nil {
		return subagentRead{}, err
	}
	return subagentRead{data: data, offset: 0, nextOffset: fi.Size(), line: 0, reset: offset > 0}, nil
}

func (r codexRecord) subagentEvents(data []byte, line int64) ([]conv.SubagentEvent, int64) {
	return codexstore.SubagentChunkEvents(r.path, data, line)
}

func (codexHarness) ownsSession(e *env, id string) bool {
	if codexstore.HasRecordNamed(codexstore.Dir(e.home), id) {
		return true
	}
	for _, snap := range e.hostManager().List() {
		if snap.Meta.Harness == sessionproto.HarnessCodex && snap.Meta.Session == id {
			return true
		}
	}
	return false
}

func (codexHarness) mark(*env, string, string, bool) (bool, error) { return false, nil }

func (codexHarness) resume(w io.Writer, _ *env, id, cwd string) {
	shell := os.Getenv("SHELL")
	if shell == "" {
		shell = "/bin/bash"
	}
	cmd := exec.Command(shell, "-ic", `export PATH="$PATH:$HOME/.local/bin"; codex resume "$1"`, "zeta-desk", id)
	cmd.Dir = cwd
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		if _, exited := err.(*exec.ExitError); !exited {
			fmt.Fprintf(w, "起不了 codex：%v\n", err)
		}
	}
}

func (codexHarness) resumeCommand(id string) string { return "codex resume " + id }

// systemHarnessesMethod 做 system.harnesses：核心认得的每种工具的描述（harnessdef.Infos，docs/core.md「工具描述」）。
// 叫法按源语言写、带种类码，不按这条连接的语言说：中枢缓存着它，换了界面语言时自己重说。
func systemHarnessesMethod(*env, oneShotParams) (any, error) {
	return sessionproto.HarnessesReply{Harnesses: harnessdef.Infos()}, nil
}
