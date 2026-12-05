package main

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"io"
	"maps"
	"os"
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/dzshzx/Zeta/helper/accounts"
	"github.com/dzshzx/Zeta/helper/agyacct"
	"github.com/dzshzx/Zeta/helper/agystore"
	"github.com/dzshzx/Zeta/helper/claudecfg"
	"github.com/dzshzx/Zeta/helper/conv"
	"github.com/dzshzx/Zeta/helper/harnessdef"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	ctxusage "github.com/dzshzx/Zeta/helper/usage"
)

// harness 是核心对一种工具（Claude Code、Antigravity）的了解：不依赖主机的那部分（叫什么、能做什么、进程怎么起）嵌着
// harnessdef.Harness，这里加上在这台主机上要做的事：账号与额度、配置、对话的部件、会话记录与会话。每种工具一个实现。
// 按协议里的名字取（harnessFor），或按会话记录、会话号认出是哪种（recordHarness、sessionHarness）；调用方只调方法，
// 不按名字分支，加一种工具只加一个实现。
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
	// config 是 config.* 方法要用的配置 s（已经是这种工具的）：要在请求里按需取的东西绑上去（ctx 是这个请求的）。
	config(ctx context.Context, s *claudecfg.Store) *claudecfg.Store
	// relayModels 是配置 s 所属的这种工具在中转上的模型目录和默认模型（config.models 等）。
	relayModels(s *claudecfg.Store) relayModelOps
	// conversation 是这种工具给对话的部件（conv.Deps.Harnesses），一个核心进程建一份：里面的读取器带缓存，
	// 额度存了以后调 quotaChanged。
	conversation(e *env, quotaChanged func()) *conv.Harness
	// ownsProcess：命令行 argv 是这种工具在跑的会话进程。
	ownsProcess(argv [][]byte) bool
	// debugLogs 是这种工具自己的调试或运行日志在 e 这台主机上的目录，和要算进来的文件名后缀（空是都算），诊断页列它们（diag.files）。
	debugLogs(e *env) (dir, suffix string)

	// ownsRecord：会话记录 path 带着这种工具的记号。没有自己记号的工具（默认工具 Claude Code）总是假，由 recordHarness 兜底认领。
	ownsRecord(path string) bool
	// summarize 读会话记录 path 的概要；known 不为 nil 时另定下最新回答时间 replied（见 summarizeAfter）。
	summarize(path string, known *replyMark) (summary, bool, error)
	// rename 把清理过的标题 title 写进会话记录 path。
	rename(path, title string) error
	// deleteRecord 删会话记录 path 和附带的东西；记录已经不在不算出错。
	deleteRecord(e *env, path string) (deletedRecord, error)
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
	// sessionID 是会话记录 path 的会话号。
	sessionID(path string) string
	// readTimeline 把会话记录 path 读成要显示的事件（history）。
	readTimeline(path string) (*timeline, error)
	// exportBlocks 是会话记录 path 导出要的块和各工具调用的结果（按调用的 id）。
	exportBlocks(path string) ([]exportBlock, map[string]obj, error)
	// search 照 s 在会话记录 path 里找第一处命中（searcher.file）。
	search(s searcher, path string) (role, snip string, found bool)
	// title 读会话记录 path 现在的标题；跟读的状态记在 f 里（titleFollower.read）。
	title(f *titleFollower, path string) string
	// metaStamp 是会话记录 path 之外、改了会让概要变的东西的变化标记，没有这类东西时是空串；
	// dbRows 由调用方在一次快照里共用（recordMetaStamp）。
	metaStamp(path string, dbRows map[string]map[string]string) string
	// image 按 history 给出的位置 position 取回会话记录 path 里的一张图片（sessionImage）。
	image(path, position string) (recordImage, error)
	// subagentUsages 是会话记录 path 里各子代理的用量（newSubagentUsages）。
	subagentUsages(e *env, path string) subagentUsages
	// subagentEvents 把子代理记录 path 从第 line 行起读到的整行 data 转成事件（格式同 history），返回事件和读完后的行号。
	subagentEvents(path string, data []byte, line int64) ([]obj, int64)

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

// 会话的两种标记（harness.mark）。
const (
	markArchived = "archived"
	markPinned   = "pinned"
)

// harnesses 是核心认得的全部工具，harnessdef 里的每种工具一个实现。
var harnesses = []harness{agyHarness{harnessdef.Agy}, claudeHarness{harnessdef.Claude}}

// harnessOf 是工具 d 在核心里的实现。
func harnessOf(d harnessdef.Harness) harness {
	return harnesses[slices.IndexFunc(harnesses, func(h harness) bool { return h.Name() == d.Name() })]
}

// harnessFor 是名字 name 的工具；空串和不认识的是默认工具（harnessdef.For）。
func harnessFor(name string) harness { return harnessOf(harnessdef.For(name)) }

// recordHarness 是会话记录 path 所属的工具。
func recordHarness(path string) harness {
	return pickHarness(func(h harness) bool { return h.ownsRecord(path) })
}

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
	// LoginStart、LoginSubmit、LoginCancel 是 accounts.login_start、accounts.login_code、accounts.login_cancel：起登录、
	// 交授权码、放弃进行中的登录（没有时什么也不做）。
	LoginStart(context.Context) (any, error)
	LoginSubmit(ctx context.Context, code string) (any, error)
	LoginCancel()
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
	return logins.start(ctx, a.e, a.Host)
}
func (a claudeAccounts) LoginSubmit(ctx context.Context, code string) (any, error) {
	return logins.submit(ctx, a.Host, code)
}
func (claudeAccounts) LoginCancel()                       { logins.cancel() }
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

func (claudeHarness) config(_ context.Context, s *claudecfg.Store) *claudecfg.Store { return s }

func (claudeHarness) relayModels(s *claudecfg.Store) relayModelOps {
	home := s.Home()
	return relayModelOps{
		readCatalog:     func(ctx context.Context) (accounts.ModelCatalog, error) { return accounts.ReadModelCatalog(ctx, home) },
		defaultModel:    func(ctx context.Context) (string, error) { return accounts.RelayDefaultModel(ctx, home) },
		setDefaultModel: func(ctx context.Context, v string) (bool, error) { return accounts.SetRelayDefaultModel(ctx, home, v) },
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

func (claudeHarness) ownsRecord(string) bool { return false }

func (claudeHarness) summarize(path string, known *replyMark) (summary, bool, error) {
	return scanClaudeSummary(path, known)
}

func (claudeHarness) rename(path, title string) error { return appendCustomTitle(path, title) }

func (claudeHarness) deleteRecord(e *env, path string) (deletedRecord, error) {
	return deleteClaudeRecord(e, path)
}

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

func (claudeHarness) sessionID(path string) string { return dropRunes(baseName(path), 6) }

func (claudeHarness) readTimeline(path string) (*timeline, error) { return readClaudeEvents(path) }

func (claudeHarness) exportBlocks(path string) ([]exportBlock, map[string]obj, error) {
	return exportClaudeBlocks(path)
}

func (claudeHarness) search(s searcher, path string) (string, string, bool) {
	return s.claudeFile(path)
}

func (claudeHarness) title(f *titleFollower, path string) string { return f.readClaude(path) }

func (claudeHarness) image(path, position string) (recordImage, error) {
	return claudeImage(path, position)
}

func (claudeHarness) metaStamp(string, map[string]map[string]string) string { return "" }

func (claudeHarness) subagentUsages(e *env, path string) subagentUsages {
	return claudeSubagentUsages(e, path)
}

func (claudeHarness) subagentEvents(_ string, data []byte, line int64) ([]obj, int64) {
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

var agyLogins agyacct.LoginFlow

type agyAccounts struct{ *agyacct.Host }

func (a agyAccounts) LoginStart(ctx context.Context) (any, error) {
	return agyLogins.Start(ctx, a.Host)
}
func (a agyAccounts) LoginSubmit(ctx context.Context, code string) (any, error) {
	return agyLogins.Submit(ctx, a.Host, code)
}
func (agyAccounts) LoginCancel() { agyLogins.Cancel() }

func (agyHarness) accounts(e *env, lang string) accountHost {
	return agyAccounts{&agyacct.Host{Home: e.tilde(), Lang: lang, Package: e.name, EndIdle: func() { endIdleHosted(e) }}}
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

// config 给 s 绑上按需探测的模型目录（新对话默认模型与思考强度读写共用，一个请求里最多探测一次；在用中转时不探测）。
func (agyHarness) config(ctx context.Context, s *claudecfg.Store) *claudecfg.Store {
	home := s.Home()
	var once sync.Once
	var cached agystore.ModelCatalog
	return s.WithAgyCatalog(func() agystore.ModelCatalog {
		once.Do(func() {
			if agyacct.CurrentRelay(home) != "" {
				return
			}
			if cat, err := getAgyModelCatalog(ctx, home); err == nil {
				cached = cat
			}
		})
		return cached
	})
}

// relayModels：不在用中转时模型目录取探测到的（s 上绑的，见 config），目录的默认模型取新对话默认值里的。
func (agyHarness) relayModels(s *claudecfg.Store) relayModelOps {
	home := s.Home()
	return relayModelOps{
		readCatalog: func(ctx context.Context) (accounts.ModelCatalog, error) {
			out, err := agyacct.ReadModelCatalog(ctx, home)
			if err != nil || out.Relay != "" {
				return out, err
			}
			cat := s.AgyCatalog()
			models := make([]accounts.RelayModel, len(cat.Models))
			for i, m := range cat.Models {
				supports := len(m.SupportedEffortLevels) > 0
				models[i] = accounts.RelayModel{
					ID:                    m.ID,
					DisplayName:           m.DisplayName,
					SupportsEffort:        &supports,
					SupportedEffortLevels: slices.Clone(m.SupportedEffortLevels),
				}
			}
			// 用户级设置读不到时仍可列出模型，只是没有默认模型
			d, _ := s.Defaults()
			return accounts.ModelCatalog{Models: models, Model: d.Model}, nil
		},
		defaultModel:    func(context.Context) (string, error) { return agyacct.RelayDefaultModel(home), nil },
		setDefaultModel: func(_ context.Context, v string) (bool, error) { return agyacct.SetRelayDefaultModel(home, v) },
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

func (agyHarness) ownsRecord(path string) bool {
	_, _, ok := agystore.ParseTranscriptPath(path)
	return ok
}

func (agyHarness) summarize(path string, _ *replyMark) (summary, bool, error) {
	agyDir, _, _ := agystore.ParseTranscriptPath(path)
	return summarizeAgy(agyDir, path)
}

func (agyHarness) rename(path, title string) error {
	agyDir, id, _ := agystore.ParseTranscriptPath(path)
	return agystore.Rename(agyDir, id, title)
}

func (agyHarness) deleteRecord(e *env, path string) (deletedRecord, error) {
	_, id, _ := agystore.ParseTranscriptPath(path)
	had, err := agystore.Delete(e.agy, id)
	return deletedRecord{File: path, Dir: had}, err
}

func (h agyHarness) deleteUnrecorded(e *env, id string) (deletedRecord, bool, error) {
	if !agystore.HasSessionData(e.agy, id) {
		return deletedRecord{}, false, nil
	}
	d, err := h.deleteRecord(e, agystore.TranscriptPath(e.agy, id))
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

func (agyHarness) sessionID(path string) string {
	_, id, _ := agystore.ParseTranscriptPath(path)
	return id
}

func (agyHarness) readTimeline(path string) (*timeline, error) {
	tl, err := agystore.ReadTimeline(path)
	if err != nil {
		return nil, err
	}
	agyDir, _, _ := agystore.ParseTranscriptPath(path)
	return &timeline{
		events:     tl.Events,
		owners:     tl.Owners,
		metaModel:  tl.Model,
		metaEffort: tl.Effort,
		usages: func(_ *env, p string) subagentUsages {
			return subagentUsages{agySubagents{tl.HistoryUsage(agyDir, p)}}
		},
	}, nil
}

func (agyHarness) exportBlocks(path string) ([]exportBlock, map[string]obj, error) {
	return exportAgyBlocks(path)
}

func (agyHarness) search(s searcher, path string) (string, string, bool) { return s.agyFile(path) }

func (agyHarness) title(_ *titleFollower, path string) string {
	agyDir, id, _ := agystore.ParseTranscriptPath(path)
	return agystore.ReadTitle(agyDir, id)
}

// image：位置是 agy 会话里的（agystore.IsImageRef）。
func (agyHarness) image(path, position string) (recordImage, error) {
	agyDir, id, _ := agystore.ParseTranscriptPath(path)
	mt, data, err := agystore.ReadSessionImage(agyDir, id, position)
	if err != nil {
		return recordImage{}, err
	}
	return recordImage{MediaType: mt, Data: data}, nil
}

func (agyHarness) metaStamp(path string, dbRows map[string]map[string]string) string {
	agyDir, id, _ := agystore.ParseTranscriptPath(path)
	return agyMetaStamp(agyDir, id, dbRows)
}

func (agyHarness) subagentUsages(_ *env, path string) subagentUsages {
	agyDir, _, _ := agystore.ParseTranscriptPath(path)
	return subagentUsages{agySubagents{agystore.HistoryUsage(agyDir, path)}}
}

func (agyHarness) subagentEvents(path string, data []byte, line int64) ([]obj, int64) {
	return agystore.SubagentChunkEventsWithSeed(path, data, line)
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

// systemHarnessesMethod 做 system.harnesses：核心认得的每种工具的描述（harnessdef.Infos，docs/core.md「工具描述」）。
// 叫法按源语言写、带种类码，不按这条连接的语言说：中枢缓存着它，换了界面语言时自己重说。
func systemHarnessesMethod(*env, oneShotParams) (any, error) {
	return sessionproto.HarnessesReply{Harnesses: harnessdef.Infos()}, nil
}
