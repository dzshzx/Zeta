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
	FetchModels:         fetchOpenAIModels,
	ActiveCredPath:      authFilePath,
	ParseCred:           parseCodexCred,
	MetaDefaults:        codexMetaDefaults,
	ScanProcs:           scanCodexProcs,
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

// FreeName 挑第一个不在 taken 里的账号名：codex、codex-b……
func FreeName(taken map[string]bool) string { return store.FreeName(taken) }

// CurrentRelay 返回当前启用的 Codex 中转名；处于官方登录或未登录时返回空串。
func CurrentRelay(home string) string { return store.CurrentRelay(home) }

// ActiveRelayEnv 返回当前启用的 Codex 中转需注入子进程的环境变量。
func ActiveRelayEnv(home string) map[string]string { return store.ActiveRelayEnv(home) }

// RelayDefaultModel 读取当前生效 Codex 中转的默认模型。
func RelayDefaultModel(home string) string {
	m, _ := store.RelayDefaultModel(context.Background(), home)
	return m
}

// SetRelayDefaultModel 修改当前生效 Codex 中转的默认模型；未启用中转时返回 false。
func SetRelayDefaultModel(home, model string) (bool, error) {
	return store.SetRelayDefaultModel(context.Background(), home, model)
}

// ReadModelCatalog 读取生效 Codex 中转的模型目录；未启用中转时 Relay 为空。
func ReadModelCatalog(ctx context.Context, home string) (accounts.ModelCatalog, error) {
	return store.ReadModelCatalog(ctx, home)
}

// SaveCurrentMeta 将 account/read 报出的真实邮箱与套餐名按稳定账号键持久化到 state.json。
func SaveCurrentMeta(home, email, plan string) { store.SaveCurrentMeta(home, email, plan) }

// ActiveAccountID 返回当前活跃非中转 Codex 登录的稳定账号身份键；处于中转或未登录时返回空串。
func ActiveAccountID(home string) string { return store.ActiveAccountID(home) }

// SlotAccountID 返回归档槽位 name 的稳定账号身份键；槽位不存在或无效时返回空串。
func SlotAccountID(home, name string) string { return store.SlotAccountID(home, name) }

// CurrentAccount 返回当前活跃 Codex 账号或中转的名字、稳定账号身份键与是否为中转。
func CurrentAccount(home string) (name, accountID string, isRelay bool) {
	return store.CurrentAccount(home)
}

// ---------- OpenAI 模型拉取 ----------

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

// ---------- 活跃 Codex 进程扫描 ----------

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
