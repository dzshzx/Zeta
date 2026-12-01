package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"maps"
	"os"
	"slices"
	"sync"

	"github.com/dzshzx/Zeta/helper/accounts"
	"github.com/dzshzx/Zeta/helper/agyacct"
	"github.com/dzshzx/Zeta/helper/agystore"
	"github.com/dzshzx/Zeta/helper/claudecfg"
	"github.com/dzshzx/Zeta/helper/conv"
	"github.com/dzshzx/Zeta/helper/harnessdef"
	"github.com/dzshzx/Zeta/helper/sessionproto"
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
	// cancelLogin 放弃进行中的登录（accounts.login_cancel），没有时什么也不做。
	cancelLogin()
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

	// ownsRecord：会话记录 path 带着这种工具的记号。没有自己记号的工具（默认工具 Claude Code）总是假，由 recordHarness 兜底认领。
	ownsRecord(path string) bool
	// summarize 读会话记录 path 的概要；known 不为 nil 时另定下最新回答时间 replied（见 summarizeAfter）。
	summarize(path string, known *replyMark) (summary, bool, error)
	// rename 把清理过的标题 title 写进会话记录 path。
	rename(path, title string) error
	// deleteRecord 删会话记录 path 和附带的东西；记录已经不在不算出错。
	deleteRecord(e *env, path string) (deletedRecord, error)

	// ownsSession：会话号 id 认得出是这种工具的，还没有会话记录（托管进程刚起）时也算。没有自己记号的工具（默认工具
	// Claude Code）总是假，由 sessionHarness 兜底认领。
	ownsSession(e *env, id string) bool
	// mark 把会话 id 的归档或置顶（mark 是 markArchived 或 markPinned）记在这种工具自己的存储里，返回记了没有；
	// 没记的由调用方记进 Zeta 的标记文件（markSessions）。
	mark(e *env, id, mark string, on bool) (bool, error)
	// registrations 是这种工具在跑的进程占着的会话；withHost 为假时不查托管目录，withStatus 为假时不查忙闲（查起来慢的）。
	registrations(e *env, withHost, withStatus bool) []registered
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
	// LoginStart、LoginSubmit 是 accounts.login_start、accounts.login_code：起登录、交授权码。
	LoginStart(context.Context) (any, error)
	LoginSubmit(ctx context.Context, code string) (any, error)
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

func (claudeHarness) accounts(e *env, lang string) accountHost {
	return claudeAccounts{&accounts.Host{Home: e.home, Lang: lang, Package: e.name, Gate: e.accountGate,
		EndIdle: func() { endIdleHosted(e) }}, e}
}

func (claudeHarness) cancelLogin() { logins.cancel() }

func (claudeHarness) quota(e *env) quotaBackend {
	store := accounts.QuotaStore{Home: e.home}
	return quotaBackend{
		harness:      sessionproto.HarnessClaude,
		store:        store,
		currentRelay: func() string { return accounts.CurrentRelay(e.home) },
		loginEnded:   func() bool { return claudeLoginEnded(e.home) },
		loginStamp:   store.LoginStamp,
		fetchUsage: func(ctx context.Context) (json.RawMessage, error) {
			if store.LoginStamp() == "" {
				return nil, nil // 没登录：没有可问的
			}
			return accounts.QueryUsage(ctx, e.home, e.name)
		},
	}
}

func (claudeHarness) launch(e *env, args []string, env map[string]string) ([]string, map[string]string) {
	return launchArgs(e.home, args), env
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

func (claudeHarness) ownsRecord(string) bool { return false }

func (claudeHarness) summarize(path string, known *replyMark) (summary, bool, error) {
	return scanClaudeSummary(path, known)
}

func (claudeHarness) rename(path, title string) error { return appendCustomTitle(path, title) }

func (claudeHarness) deleteRecord(e *env, path string) (deletedRecord, error) {
	return deleteClaudeRecord(e, path)
}

func (claudeHarness) ownsSession(*env, string) bool { return false }

func (claudeHarness) mark(*env, string, string, bool) (bool, error) { return false, nil }

func (claudeHarness) registrations(e *env, withHost, _ bool) []registered {
	return e.claudeRegistrations(withHost)
}

func (claudeHarness) resume(w io.Writer, e *env, id, cwd string) {
	runResume(w, id, cwd, accounts.Settings(e.home))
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

func (agyHarness) accounts(e *env, lang string) accountHost {
	return agyAccounts{&agyacct.Host{Home: e.home, Lang: lang, Package: e.name, EndIdle: func() { endIdleHosted(e) }}}
}

func (agyHarness) cancelLogin() { agyLogins.Cancel() }

func (agyHarness) quota(e *env) quotaBackend {
	return quotaBackend{
		harness:      sessionproto.HarnessAgy,
		store:        agyacct.QuotaStore{Home: e.home},
		currentRelay: func() string { return agyacct.CurrentRelay(e.home) },
		fetchUsage: func(ctx context.Context) (json.RawMessage, error) {
			return agyacct.QueryUsageJSON(ctx, e.home)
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
	for k, v := range agyacct.ActiveRelayEnv(e.home) {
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

// relayModels：不在用中转时模型目录取探测到的（s 上绑的，见 config），默认模型总从新对话默认值里取。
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
			return accounts.ModelCatalog{Models: models}, nil
		},
		defaultModel:      func(context.Context) (string, error) { return agyacct.RelayDefaultModel(home), nil },
		setDefaultModel:   func(_ context.Context, v string) (bool, error) { return agyacct.SetRelayDefaultModel(home, v) },
		modelFromDefaults: true,
	}
}

func (h agyHarness) conversation(e *env, quotaChanged func()) *conv.Harness {
	artifacts, swarm := new(agystore.ArtifactReader), agystore.NewSwarmReader(nil)
	settings := e.agy + "/settings.json"
	toolPermission := (&defaultModeCache{path: settings, parse: claudecfg.AgyToolPermissionFromSettings}).get
	quota := h.quota(e)
	return &conv.Harness{
		DefaultMode:    (&defaultModeCache{path: settings, parse: claudecfg.AgyDefaultModeFromSettings}).get,
		Quota:          newQuotaSink(quota, quotaChanged),
		QueryQuota:     func() (json.RawMessage, error) { return quota.fetchUsage(context.Background()) },
		AllowAllLocked: func() bool { return toolPermission() == claudecfg.AgyToolAlwaysProceed },
		Artifacts:      func(session string) []agystore.ArtifactInfo { return artifacts.List(e.agy, session) },
		ReadArtifact: func(session, name string) (agystore.ArtifactContent, error) {
			return agystore.ReadArtifact(e.agy, session, name)
		},
		Swarm: func(session string) *agystore.SwarmSnapshot { return swarm.Read(e.agy, session) },
	}
}

func (agyHarness) ownsProcess(argv [][]byte) bool { return isAgyArgv(argv) }

func (agyHarness) ownsRecord(path string) bool {
	_, _, ok := agyDirFromTranscript(path)
	return ok
}

func (agyHarness) summarize(path string, _ *replyMark) (summary, bool, error) {
	agyDir, _, _ := agyDirFromTranscript(path)
	return summarizeAgy(agyDir, path)
}

func (agyHarness) rename(path, title string) error {
	agyDir, id, _ := agyDirFromTranscript(path)
	return agystore.Rename(agyDir, id, title)
}

func (agyHarness) deleteRecord(e *env, path string) (deletedRecord, error) {
	_, id, _ := agyDirFromTranscript(path)
	had, err := agystore.Delete(e.agy, id)
	return deletedRecord{File: path, Dir: had}, err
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

func (agyHarness) resume(w io.Writer, e *env, id, cwd string) { runAgyResume(w, e.home, id, cwd) }

func (agyHarness) resumeCommand(id string) string { return "agy --conversation " + id }
