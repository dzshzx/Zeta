// Package codex 管理一台主机上的 OpenAI Codex CLI（codex）账号、ChatGPT OAuth 登录、OpenAI API 中转与订阅额度。
// 通用文件槽位状态机、文件锁、中转 CRUD 与双槽额度缓存由 helper/accounts/slotstore 实现，本包仅保留 Codex 专属差异。
package codex

import (
	"cmp"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/dzshzx/Zeta/helper/accounts"
	"github.com/dzshzx/Zeta/helper/accounts/slotstore"
	"github.com/dzshzx/Zeta/helper/claudecfg"
	"github.com/dzshzx/Zeta/helper/codexstore"
	"github.com/dzshzx/Zeta/helper/host"
	"github.com/dzshzx/Zeta/helper/locales"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

const (
	// StateRelDir 是 codex 账号与中转状态目录（相对家目录）。
	StateRelDir = ".local/state/zeta-codex-accounts"
	// DefaultOpenAIBaseURL 是 OpenAI API 默认的上游地址。
	DefaultOpenAIBaseURL = "https://api.openai.com"
	builtin              = "codex"
	codexQuotaProbeEnv   = "ZETA_CODEX_QUOTA_PROBE"
)

var store = slotstore.New(slotstore.Spec{
	WithRelayModel:  claudecfg.WithCodexRelayModel,
	StateRelDir:     StateRelDir,
	LockFile:        ".lock",
	SlotsDir:        "auths",
	SlotExt:         ".json",
	Builtin:         builtin,
	QuotaPrefix:     builtin,
	Subscription:    "codex",
	DefaultPlan:     "Codex",
	DefaultDisplay:  "ChatGPT OAuth",
	TrimFingerprint: true,
	RelayNameErr:    locales.Err("errCodexRelayName"),
	AccountInUseErr: locales.Err("errAgyAccountInUse"),
	LoginMissingErr: locales.Err("errLoginIncomplete"),
	BlockedElsewhere: func(others, othersBusy int) locales.Msg {
		return locales.M("errCodexBlockedElsewhere", "others", others, "othersBusy", othersBusy)
	},
	BlockedBoth: func(apps []locales.Msg, count, busy, others, othersBusy int) locales.Msg {
		return locales.M("errCodexBlockedBoth", "apps", apps, "count", count, "busy", busy, "others", others, "othersBusy", othersBusy)
	},
	DefaultRelayBaseURL: DefaultOpenAIBaseURL,
	RelayKeyEnv:         "OPENAI_API_KEY",
	RelayBaseURLEnv:     "OPENAI_BASE_URL",
	RelayAccountID: func(name, baseURL, keyFP string) string {
		if sessionproto.IsOfficialOpenAIBaseURL(baseURL) {
			return sessionproto.APIKeyAccountID(slotstore.AccountKey("relay:"+name+":"+keyFP, ""))
		}
		return ""
	},
	NonQuotaAccountID: sessionproto.APIKeyAccountID,
	FetchModels:       fetchOpenAIModels,
	ActiveCredPath:    authFilePath,
	ParseCred:         parseCodexCred,
	MetaDefaults:      codexMetaDefaults,
	OnAuthChanged:     restartManagedDaemon,
	ScanProcs:         scanCodexProcs,
})

func parseCodexCred(data []byte) slotstore.CredInfo {
	st := ParseAuthStatus(data)
	if !st.LoggedIn {
		return slotstore.CredInfo{}
	}
	display, plan := codexMetaDefaults(string(st.Mode))
	return slotstore.CredInfo{
		Valid:         true,
		QuotaEligible: st.Mode != AuthAPIKey && st.HasTokens,
		AccountID:     st.AccountID,
		Email:         st.Email,
		AuthMode:      string(st.Mode),
		DisplayName:   display,
		DefaultPlan:   plan,
	}
}

func codexMetaDefaults(authMode string) (display, plan string) {
	if AuthMode(authMode) == AuthAPIKey {
		return "OpenAI API Key", "API Key"
	}
	return "ChatGPT OAuth", "Codex"
}

// Host 是一台主机上的 Codex 账号与中转管理器。
type Host struct {
	*slotstore.Host
	Login *LoginFlow
}

// NewHost 创建一台主机上的 Codex 账号管理器，并复用持久化的登录流与核心闸门。
func NewHost(home, lang, pkg string, gate *accounts.Gate, login *LoginFlow, endIdle func()) *Host {
	if login == nil {
		login = &LoginFlow{}
	}
	return &Host{
		Host: &slotstore.Host{
			Store:   store,
			Home:    home,
			Lang:    lang,
			Package: pkg,
			Gate:    gate,
			EndIdle: endIdle,
		},
		Login: login,
	}
}

func (h *Host) loginFlow() *LoginFlow {
	if h.Login == nil {
		h.Login = &LoginFlow{}
	}
	return h.Login
}

// LoginStart 启动 Codex 登录流程。
func (h *Host) LoginStart(ctx context.Context) (any, error) { return h.loginFlow().Start(ctx, h) }

// LoginSubmit 向进行中的 Codex 登录流程提交授权码或回调地址。
func (h *Host) LoginSubmit(ctx context.Context, code string) (any, error) {
	return h.loginFlow().Submit(ctx, h, code)
}

// LoginCancel 取消进行中的 Codex 登录流程。
func (h *Host) LoginCancel() { h.loginFlow().Cancel() }

// LoginActive 判断是否有正在等待输入的 Codex 登录流程。
func (h *Host) LoginActive() bool { return h.loginFlow().Active() }

// NewQuotaStore 创建一台主机上的 Codex 额度存储。
func NewQuotaStore(home string) slotstore.QuotaStore {
	return slotstore.QuotaStore{Store: store, Home: home}
}

// RelayProvider 返回 Codex 的中转能力提供方（供核心统一装配 claudecfg.RelayOps）。
func RelayProvider() accounts.RelayProvider { return store }

// WithModelLock 串行化模型配置与账号切换。
func WithModelLock(home string, fn func() error) error { return store.WithModelLock(home, fn) }

// CurrentRelay 返回当前启用的 Codex 中转名；处于官方登录或未登录时返回空串。
func CurrentRelay(home string) string { return store.CurrentRelay(home) }

// ActiveRelayEnv 返回当前启用的 Codex 中转需注入子进程的环境变量。
func ActiveRelayEnv(home string) map[string]string { return store.ActiveRelayEnv(home) }

// SaveCurrentMeta 将 account/read 报出的真实邮箱与套餐名按稳定账号键持久化到 state.json。
func SaveCurrentMeta(home, stamp, email, plan string) {
	store.SaveMetaForAccount(home, stamp, email, plan)
}

// CurrentAccount 返回当前活跃 Codex 账号或中转的名字、稳定账号身份键与是否为中转。
func CurrentAccount(home string) (name, accountID string, isRelay bool) {
	return store.CurrentAccount(home)
}

// CurrentAttribution 返回当前 Codex 默认槽位归属的名称、身份键与是否为非订阅目标（中转或 API Key）。
func CurrentAttribution(home string) (name, accountID string, isTarget bool) {
	return store.CurrentAttribution(home)
}

// CurrentSessionAttribution 返回当前 Codex 会话进程（结合 OPENAI_BASE_URL / OPENAI_API_KEY 环境覆盖）的归属名称、身份键与是否为非订阅目标。
func CurrentSessionAttribution(home string) (name, accountID string, isTarget bool) {
	envBase := strings.TrimSpace(os.Getenv("OPENAI_BASE_URL"))
	if !sessionproto.IsOfficialOpenAIBaseURL(envBase) {
		return cmp.Or(CurrentRelay(home), "env-relay"), "", true
	}
	envKey := strings.TrimSpace(os.Getenv("OPENAI_API_KEY"))
	if envBase != "" && envKey != "" && CurrentRelay(home) != "" {
		return "apikey", sessionproto.APIKeyAccountID(slotstore.AccountKey("env:openai:"+envKey, "")), true
	}
	name, accountID, isTarget = CurrentAttribution(home)
	if name == "" && accountID == "" && !isTarget && envKey != "" {
		return "apikey", sessionproto.APIKeyAccountID(slotstore.AccountKey("env:openai:"+envKey, "")), true
	}
	return name, accountID, isTarget
}

// IsNonQuotaSlot 判断已归档 Codex 槽位 name 是否为 API Key 凭据槽位。
func IsNonQuotaSlot(home, name string) bool {
	return store.IsNonQuotaSlot(home, name)
}

func fetchOpenAIModels(ctx context.Context, baseURL, key string) ([]accounts.RelayModel, error) {
	body, err := accounts.FetchModelsJSON(ctx, openaiModelsEndpoint(baseURL), map[string]string{
		"Authorization": "Bearer " + key,
	})
	if err != nil {
		return nil, err
	}
	models, err := parseOpenAIModels(body)
	if err != nil {
		return nil, err
	}
	return accounts.FilterReflectedModels(models, key), nil
}

func openaiModelsEndpoint(baseURL string) string {
	trimmed := strings.TrimRight(baseURL, "/")
	if strings.HasSuffix(trimmed, "/v1") {
		return trimmed + "/models"
	}
	return trimmed + "/v1/models"
}

func parseOpenAIModels(body []byte) ([]accounts.RelayModel, error) {
	var payload struct {
		Data []struct {
			ID          string `json:"id"`
			DisplayName string `json:"display_name"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, locales.Err("errModelsNotJSON")
	}
	out := make([]accounts.RelayModel, 0, len(payload.Data))
	seen := map[string]bool{}
	for _, m := range payload.Data {
		id := strings.TrimSpace(m.ID)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, accounts.RelayModel{
			ID:          id,
			DisplayName: cmp.Or(strings.TrimSpace(m.DisplayName), id),
		})
	}
	slices.SortFunc(out, func(a, b accounts.RelayModel) int {
		return strings.Compare(strings.ToLower(a.ID), strings.ToLower(b.ID))
	})
	return out, nil
}

func scanCodexProcs(home string) []accounts.Proc {
	seenPID := map[int]bool{}
	seenMark := map[string]bool{}
	out := scanHostedCodexProcs(home, seenPID, seenMark)
	return append(out, scanProcCodex(home, seenPID, seenMark)...)
}

func scanHostedCodexProcs(home string, seenPID map[int]bool, seenMark map[string]bool) []accounts.Proc {
	cacheDir := filepath.Join(strings.TrimRight(home, "/"), ".cache")
	pkgs, err := os.ReadDir(cacheDir)
	if err != nil {
		return nil
	}
	var out []accounts.Proc
	for _, pkg := range pkgs {
		if !pkg.IsDir() || !strings.HasPrefix(pkg.Name(), "zeta") {
			continue
		}
		hostsDir := filepath.Join(cacheDir, pkg.Name(), "hosts")
		entries, err := os.ReadDir(hostsDir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
				continue
			}
			if p, ok := inspectHostedCodexDir(filepath.Join(hostsDir, e.Name()), pkg.Name(), e.Name(), seenPID, seenMark); ok {
				out = append(out, p)
			}
		}
	}
	return out
}

func inspectHostedCodexDir(dir, pkgName, key string, seenPID map[int]bool, seenMark map[string]bool) (accounts.Proc, bool) {
	meta, err := host.ReadMeta(dir)
	if err != nil || sessionproto.NormalizeHarness(meta.Harness) != sessionproto.HarnessCodex {
		return accounts.Proc{}, false
	}
	snap, err := host.SnapshotDir(dir)
	if err != nil || sessionproto.NormalizeHarness(snap.Meta.Harness) != sessionproto.HarnessCodex {
		return accounts.Proc{}, false
	}
	pid := snap.Meta.PID
	if pid <= 0 || seenPID[pid] {
		return accounts.Proc{}, false
	}
	if _, state, ok := accounts.ReadProcStat(pid); !ok || state == 'Z' {
		return accounts.Proc{}, false
	}
	seenPID[pid] = true
	seenMark[pkgName+"/"+key] = true
	status := "idle"
	if snap.Busy || snap.Tasks > 0 {
		status = "busy"
	}
	return accounts.Proc{
		PID:    pid,
		Owner:  pkgName,
		Status: status,
		Kind:   "sdk-cli",
	}, true
}

func scanProcCodex(home string, seenPID map[int]bool, seenMark map[string]bool) []accounts.Proc {
	cleanHome := filepath.Clean(home)
	cleanCodexDir := filepath.Clean(CodexDir(home))
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil
	}
	self := os.Getpid()
	var out []accounts.Proc
	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		if err != nil || pid <= 1 || pid == self || seenPID[pid] {
			continue
		}
		if p, ok := inspectCodexProc(pid, cleanHome, cleanCodexDir, seenMark); ok {
			seenPID[pid] = true
			out = append(out, p)
		}
	}
	return out
}

func inspectCodexProc(pid int, cleanHome, cleanCodexDir string, seenMark map[string]bool) (accounts.Proc, bool) {
	return accounts.InspectSessionProc(pid, accounts.SessionProcMatch{
		Kind:    "codex",
		Cmdline: codexstore.IsCodexSessionCmdline,
		Env: func(pid int) bool {
			return accounts.ReadProcEnv(pid, codexQuotaProbeEnv) != "1" && codexProcMatchesHome(pid, cleanHome, cleanCodexDir)
		},
		SkipMark: func(mark string) bool { return mark != "" && seenMark[mark] },
	})
}

func codexProcMatchesHome(pid int, cleanHome, cleanCodexDir string) bool {
	if codexHome := accounts.ReadProcEnv(pid, "CODEX_HOME"); codexHome != "" {
		return filepath.Clean(codexHome) == cleanCodexDir
	}
	pHome := accounts.ReadProcEnv(pid, "HOME")
	return pHome != "" && filepath.Clean(pHome) == cleanHome
}
