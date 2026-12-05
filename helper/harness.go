package main

import (
	"bytes"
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
	"time"
	"unicode/utf8"

	"github.com/dzshzx/Zeta/helper/accounts"
	"github.com/dzshzx/Zeta/helper/agyacct"
	"github.com/dzshzx/Zeta/helper/agystore"
	"github.com/dzshzx/Zeta/helper/claudecfg"
	"github.com/dzshzx/Zeta/helper/clilogin"
	"github.com/dzshzx/Zeta/helper/codexstore"
	"github.com/dzshzx/Zeta/helper/conv"
	"github.com/dzshzx/Zeta/helper/harnessdef"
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
	// ownsProcess：命令行 argv 是这种工具在跑的会话进程。
	ownsProcess(argv [][]byte) bool
	// debugLogs 是这种工具自己的调试或运行日志在 e 这台主机上的目录，和要算进来的文件名后缀（空是都算），诊断页列它们（diag.files）。
	debugLogs(e *env) (dir, suffix string)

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
	// registrations 是这种工具在跑的进程占着的会话；withHost 为假时不查托管目录，withStatus 为假时不查忙闲（查起来慢的）。
	registrations(e *env, withHost, withStatus bool) []registered
	// handsOver：这种工具在别处的进程报着忙闲 status（registered.status，见 statusOf）时能交给 Zeta
	// （sessionproto.Occupancy 的 HandsOver）。
	handsOver(status string) bool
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
	// subagentEvents 把子代理记录从第 line 行起读到的整行 data 转成事件（格式同 history），返回事件和读完后的行号。
	subagentEvents(data []byte, line int64) ([]obj, int64)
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

func (h claudeHarness) quota(e *env) quotaBackend {
	home := e.tilde()
	store := accounts.QuotaStore{Home: home}
	return quotaBackend{
		harness:      h.Name(),
		store:        store,
		currentRelay: func() string { return accounts.CurrentRelay(home) },
		loginEnded:   func() bool { return claudeLoginEnded(home) },
		loginStamp:   store.LoginStamp,
		fetchUsage: func(ctx context.Context) (json.RawMessage, error) {
			if store.LoginStamp() == "" {
				return nil, nil // 没登录：没有可问的
			}
			return accounts.QueryUsage(ctx, home, e.name)
		},
	}
}

func (claudeHarness) launch(e *env, args []string, env map[string]string) ([]string, map[string]string) {
	return launchArgs(e.tilde(), args), env
}

func toConfigCatalog(cat accounts.ModelCatalog) claudecfg.ModelCatalog {
	models := make([]claudecfg.RelayModel, len(cat.Models))
	for i, m := range cat.Models {
		models[i] = claudecfg.RelayModel{
			ID:                    m.ID,
			DisplayName:           m.DisplayName,
			SupportsEffort:        m.SupportsEffort,
			SupportedEffortLevels: m.SupportedEffortLevels,
		}
	}
	return claudecfg.ModelCatalog{Relay: cat.Relay, Model: cat.Model, Models: models}
}

func (claudeHarness) relayOps(home string) claudecfg.RelayOps {
	return claudecfg.RelayOps{
		Active: func() bool { return accounts.CurrentRelay(home) != "" },
		ReadCatalog: func(ctx context.Context) (claudecfg.ModelCatalog, error) {
			cat, err := accounts.ReadModelCatalog(ctx, home)
			if err != nil {
				return claudecfg.ModelCatalog{}, err
			}
			return toConfigCatalog(cat), nil
		},
		DefaultModel:    func(ctx context.Context) (string, error) { return accounts.RelayDefaultModel(ctx, home) },
		SetDefaultModel: func(ctx context.Context, v string) (bool, error) { return accounts.SetRelayDefaultModel(ctx, home, v) },
	}
}

func (h claudeHarness) conversation(e *env, quotaChanged func()) *conv.Harness {
	return &conv.Harness{
		DefaultMode: (&defaultModeCache{path: e.claude + "/settings.json"}).get,
		Quota:       newQuotaSink(h.quota(e), quotaChanged),
	}
}

func (claudeHarness) ownsProcess(argv [][]byte) bool {
	return slices.ContainsFunc(argv, func(a []byte) bool { return bytes.Contains(a, []byte("claude")) })
}

func (claudeHarness) debugLogs(e *env) (string, string) { return e.claude + "/debug", "" }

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

func (claudeRecord) subagentEvents(data []byte, line int64) ([]obj, int64) {
	return claudeSubagentEvents(data, line)
}

func (claudeHarness) ownsSession(*env, string) bool { return false }

func (claudeHarness) mark(*env, string, string, bool) (bool, error) { return false, nil }

func (claudeHarness) registrations(e *env, withHost, _ bool) []registered {
	return e.claudeRegistrations(withHost)
}

// handsOver：旧版 Claude Code 不报忙闲（StatusUnknown）时也交。
func (claudeHarness) handsOver(status string) bool {
	return status == sessionproto.StatusIdle || status == sessionproto.StatusWaiting || status == sessionproto.StatusUnknown
}

func (claudeHarness) resume(w io.Writer, e *env, id, cwd string) {
	runResume(w, id, cwd, accounts.Settings(e.tilde()))
}

func (claudeHarness) resumeCommand(id string) string { return "claude --resume " + id }

// agyHarness 是 Antigravity CLI（agy）：配置和会话都在 ~/.gemini/antigravity-cli（helper/agystore），账号由 helper/agyacct 管，
// 对话经 zeta-helper agy-bridge 起。
type agyHarness struct{ harnessdef.Harness }

type agyAccounts struct {
	*agyacct.Host
	login *agyacct.LoginFlow
}

func (a agyAccounts) LoginStart(ctx context.Context) (any, error) {
	return a.login.Start(ctx, a.Host)
}
func (a agyAccounts) LoginSubmit(ctx context.Context, code string) (any, error) {
	return a.login.Submit(ctx, a.Host, code)
}
func (a agyAccounts) LoginCancel()      { a.login.Cancel() }
func (a agyAccounts) LoginActive() bool { return a.login.Active() }

func (agyHarness) accounts(e *env, lang string) accountHost {
	return agyAccounts{
		Host:  &agyacct.Host{Home: e.tilde(), Lang: lang, Package: e.name, EndIdle: func() { endIdleHosted(e) }},
		login: e.agyLogin,
	}
}

func (h agyHarness) quota(e *env) quotaBackend {
	home := e.tilde()
	store := agyacct.QuotaStore{Home: home}
	return quotaBackend{
		harness:      h.Name(),
		store:        store,
		currentRelay: func() string { return agyacct.CurrentRelay(home) },
		loginStamp:   store.LoginStamp,
		fetchUsage: func(ctx context.Context) (json.RawMessage, error) {
			if store.LoginStamp() == "" {
				return nil, nil // 未登录：没有可问的，与 Claude 一致
			}
			return agyacct.QueryUsageJSON(ctx, home)
		},
	}
}

func (agyHarness) launch(e *env, args []string, env map[string]string) ([]string, map[string]string) {
	env = maps.Clone(env)
	if env == nil {
		env = map[string]string{}
	}
	if exe, err := os.Executable(); err == nil && exe != "" {
		env["ZETA_HELPER_BIN"] = exe
	}
	for k, v := range agyacct.ActiveRelayEnv(e.tilde()) {
		if env[k] == "" {
			env[k] = v
		}
	}
	return args, env
}

func (agyHarness) relayOps(home string) claudecfg.RelayOps {
	return claudecfg.RelayOps{
		Active: func() bool { return agyacct.CurrentRelay(home) != "" },
		ReadCatalog: func(ctx context.Context) (claudecfg.ModelCatalog, error) {
			cat, err := agyacct.ReadModelCatalog(ctx, home)
			if err != nil {
				return claudecfg.ModelCatalog{}, err
			}
			return toConfigCatalog(cat), nil
		},
		DefaultModel:    func(context.Context) (string, error) { return agyacct.RelayDefaultModel(home), nil },
		SetDefaultModel: func(_ context.Context, v string) (bool, error) { return agyacct.SetRelayDefaultModel(home, v) },
	}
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
		Artifacts:      func(session string) []agystore.ArtifactInfo { return artifacts.List(e.agy, session) },
		ReadArtifact: func(session, name string) (agystore.ArtifactContent, error) {
			return agystore.ReadArtifact(e.agy, session, name)
		},
		Swarm: func(session string) *agystore.SwarmSnapshot { return swarm.Read(e.agy, session) },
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

func (agyHarness) ownsProcess(argv [][]byte) bool { return isAgyArgv(argv) }

// debugLogs：agy 的运行日志（跳过 cli.log 这类符号链接由 newestFiles 管）。
func (agyHarness) debugLogs(e *env) (string, string) { return e.agy + "/log", ".log" }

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
			return subagentUsages{agySubagents{tl.HistoryUsage(r.agyDir, r.path)}}
		},
	}, nil
}

func (r agyRecord) exportBlocks() ([]exportBlock, map[string]obj, error) {
	return exportAgyBlocks(r.path)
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
	return subagentUsages{agySubagents{agystore.HistoryUsage(r.agyDir, r.path)}}
}

func (r agyRecord) subagentEvents(data []byte, line int64) ([]obj, int64) {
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

func (agyHarness) registrations(e *env, withHost, withStatus bool) []registered {
	return e.agyRegistrations(withHost, withStatus)
}

// handsOver：看不出忙闲（StatusUnknown，没装 sqlite3 读不到运行态）时不交，免得中断正忙着的 agy。
func (agyHarness) handsOver(status string) bool {
	return status == sessionproto.StatusIdle || status == sessionproto.StatusWaiting
}

func (agyHarness) resume(w io.Writer, e *env, id, cwd string) { runAgyResume(w, e.tilde(), id, cwd) }

func (agyHarness) resumeCommand(id string) string { return "agy --conversation " + id }

// codexHarness 是 Codex CLI（codex）的底座占位实现，由 Phase 2 接入 codexstore / codexacct / codexbridge。
type codexHarness struct{ harnessdef.Harness }

var errCodexNotImplemented = errors.New("codex backend not yet implemented")

type codexStubAccounts struct{}

func (codexStubAccounts) List(context.Context) (accounts.State, error) { return accounts.State{}, nil }
func (codexStubAccounts) Switch(context.Context, string) error         { return errCodexNotImplemented }
func (codexStubAccounts) Save(context.Context) (string, error)         { return "", errCodexNotImplemented }
func (codexStubAccounts) PrepareLogin(context.Context) (string, error) { return "", errCodexNotImplemented }
func (codexStubAccounts) Remove(context.Context, string) error         { return errCodexNotImplemented }
func (codexStubAccounts) SaveRelay(context.Context, accounts.RelayInput) error {
	return errCodexNotImplemented
}
func (codexStubAccounts) RemoveRelay(context.Context, string) error { return errCodexNotImplemented }
func (codexStubAccounts) RelayModels(context.Context, accounts.ModelsQuery) ([]accounts.RelayModel, error) {
	return nil, errCodexNotImplemented
}
func (codexStubAccounts) LoginStart(context.Context) (any, error)          { return nil, errCodexNotImplemented }
func (codexStubAccounts) LoginSubmit(context.Context, string) (any, error) { return nil, errCodexNotImplemented }
func (codexStubAccounts) LoginCancel()                                     {}
func (codexStubAccounts) LoginActive() bool                                { return false }
func (codexStubAccounts) Logout(context.Context) error                     { return errCodexNotImplemented }

type codexStubQuotaStore struct{}

func (codexStubQuotaStore) Get() (*accounts.Snapshot, error) { return nil, nil }
func (codexStubQuotaStore) Usage([]byte, time.Time) (accounts.Snapshot, bool, error) {
	return accounts.Snapshot{}, false, nil
}
func (codexStubQuotaStore) Event([]byte, time.Time) (accounts.Snapshot, bool, error) {
	return accounts.Snapshot{}, false, nil
}

func (codexHarness) accounts(*env, string) accountHost { return codexStubAccounts{} }

func (h codexHarness) quota(*env) quotaBackend {
	return quotaBackend{
		harness:      h.Name(),
		store:        codexStubQuotaStore{},
		currentRelay: func() string { return "" },
		fetchUsage:   func(context.Context) (json.RawMessage, error) { return nil, nil },
	}
}

func (codexHarness) launch(_ *env, args []string, env map[string]string) ([]string, map[string]string) {
	env = maps.Clone(env)
	if env == nil {
		env = map[string]string{}
	}
	if exe, err := os.Executable(); err == nil && exe != "" {
		env["ZETA_HELPER_BIN"] = exe
	}
	return args, env
}

func (codexHarness) relayOps(string) claudecfg.RelayOps { return claudecfg.RelayOps{} }

func (h codexHarness) conversation(e *env, quotaChanged func()) *conv.Harness {
	quota := h.quota(e)
	return &conv.Harness{
		Quota:      newQuotaSink(quota, quotaChanged),
		QueryQuota: func() (json.RawMessage, error) { return quota.fetchUsage(context.Background()) },
	}
}

func (codexHarness) ownsProcess(argv [][]byte) bool {
	args := make([]string, 0, len(argv))
	for _, a := range argv {
		if len(a) > 0 {
			args = append(args, string(a))
		}
	}
	return codexstore.IsCodexSessionCmdline(args)
}

func (codexHarness) debugLogs(e *env) (string, string) { return codexstore.Dir(e.home) + "/log", ".log" }

func (codexHarness) ownsRecord(path string) bool {
	_, _, ok := codexstore.ParseTranscriptPath(path)
	return ok
}

func (codexHarness) summarize(path string, _ *replyMark) (summary, bool, error) {
	codexDir, _, ok := codexstore.ParseTranscriptPath(path)
	if !ok {
		return summary{}, false, nil
	}
	cs, ok, err := codexstore.Summarize(codexDir, path)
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

func (codexHarness) rename(path, title string) error {
	codexDir, id, ok := codexstore.ParseTranscriptPath(path)
	if !ok {
		return errCodexNotImplemented
	}
	return codexstore.Rename(codexDir, id, title)
}

func (codexHarness) deleteRecord(e *env, path string) (deletedRecord, error) {
	codexDir, id, ok := codexstore.ParseTranscriptPath(path)
	if !ok {
		codexDir = codexstore.Dir(e.home)
	}
	if id == "" {
		return deletedRecord{File: path}, nil
	}
	had, err := codexstore.Delete(codexDir, id)
	return deletedRecord{File: path, Dir: had}, err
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

func (codexHarness) sessionID(path string) string {
	_, id, _ := codexstore.ParseTranscriptPath(path)
	return id
}

func (codexHarness) readTimeline(path string) (*timeline, error) {
	tl, err := codexstore.ReadTimeline(path)
	if err != nil {
		return nil, err
	}
	return &timeline{
		events:     tl.Events,
		owners:     tl.Owners,
		metaModel:  tl.Model,
		metaEffort: tl.Effort,
	}, nil
}

func (codexHarness) exportBlocks(path string) ([]exportBlock, map[string]obj, error) {
	tl, err := codexstore.ReadTimeline(path)
	if err != nil {
		return nil, nil, err
	}
	r := &exportReader{results: map[string]obj{}}
	for i, ev := range tl.Events {
		if i < len(tl.Owners) {
			r.row = tl.Owners[i]
		}
		r.record(ev, nil)
	}
	return r.blocks, r.results, nil
}

func (codexHarness) search(s searcher, path string) (string, string, bool) {
	role, text, ok := codexstore.SearchTranscript(s.ctx, path, s.needle)
	if !ok || text == "" {
		return "", "", false
	}
	lower := strings.ToLower(text)
	at := max(0, strings.Index(lower, s.needle))
	return role, snippet(text, utf8.RuneCountInString(lower[:at]), runeLen(s.needle)), true
}

func (codexHarness) title(_ *titleFollower, path string) string {
	codexDir, id, ok := codexstore.ParseTranscriptPath(path)
	if !ok {
		return ""
	}
	return codexstore.ReadTitle(codexDir, id)
}

func (codexHarness) metaStamp(path string, _ map[string]map[string]string) string {
	codexDir, _, ok := codexstore.ParseTranscriptPath(path)
	if !ok {
		return ""
	}
	return codexstore.IndexStamp(codexDir)
}

func (codexHarness) image(string, string) (recordImage, error) {
	return recordImage{}, errCodexNotImplemented
}

func (codexHarness) subagentUsages(*env, string) subagentUsages { return subagentUsages{} }
func (codexHarness) subagentEvents(string, []byte, int64) ([]obj, int64) {
	return nil, 0
}

func (codexHarness) ownsSession(e *env, id string) bool {
	if len(codexstore.RecordsNamed(codexstore.Dir(e.home), id)) > 0 {
		return true
	}
	for _, key := range globNames(e.hosts, true, nil) {
		dir := joinPath(e.hosts, key)
		if readText(joinPath(dir, "harness")) == sessionproto.HarnessCodex && hostSessionNow(dir) == id {
			return true
		}
	}
	return false
}

func (codexHarness) mark(*env, string, string, bool) (bool, error) { return false, nil }

func (codexHarness) registrations(e *env, withHost, _ bool) []registered {
	var out []registered
	seen := map[string]bool{}
	for _, h := range codexstore.ActiveHolders() {
		started, ok := procStart(h.PID)
		if !ok {
			continue
		}
		var host string
		if withHost {
			host, _ = e.hostDirOf(h.PID, h.Session)
		}
		out = append(out, registered{
			pid:        h.PID,
			start:      started,
			session:    h.Session,
			host:       host,
			entrypoint: h.Entrypoint,
			harness:    sessionproto.HarnessCodex,
		})
		if host != "" {
			seen[host] = true
		}
	}
	for _, dir := range e.allHostDirs() {
		if seen[dir] || readText(joinPath(dir, "harness")) != sessionproto.HarnessCodex {
			continue
		}
		pid, known := readPid(joinPath(dir, "pid"))
		if !hostRunning(dir, pid, known) {
			continue
		}
		session := hostSessionNow(dir)
		started, ok := procStart(pid)
		if session == "" || !ok {
			continue
		}
		out = append(out, registered{
			pid:        pid,
			start:      started,
			session:    session,
			host:       dir,
			entrypoint: "sdk-cli",
			harness:    sessionproto.HarnessCodex,
		})
	}
	return out
}

func (codexHarness) handsOver(status string) bool {
	return status == sessionproto.StatusIdle || status == sessionproto.StatusWaiting
}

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
