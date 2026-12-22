// Package agy 管理一台主机上的 Antigravity CLI（agy）账号、Google OAuth 登录、Gemini API Key 中转与订阅额度。
// 通用文件槽位状态机、文件锁、中转 CRUD 与双槽额度缓存由 helper/accounts/slotstore 实现，本包仅保留 agy 专属差异。
package agy

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/dzshzx/Zeta/helper/accounts"
	"github.com/dzshzx/Zeta/helper/accounts/slotstore"
	"github.com/dzshzx/Zeta/helper/agystore"
	"github.com/dzshzx/Zeta/helper/harnesscfg/agyparse"
	"github.com/dzshzx/Zeta/helper/harnessdef"
	"github.com/dzshzx/Zeta/helper/host"
	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/dzshzx/Zeta/helper/locales"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

const (
	// StateRelDir 是 agy 账号与中转状态目录（相对家目录）。
	StateRelDir = ".local/state/zeta-agy-accounts"
	// DefaultGeminiBaseURL 是 Gemini API 默认的上游地址。
	DefaultGeminiBaseURL = "https://generativelanguage.googleapis.com"
	builtin              = "agy"
)

var store = slotstore.New(slotstore.Spec{
	StateRelDir:     StateRelDir,
	LockFile:        "state.lock",
	SlotsDir:        "tokens",
	SlotExt:         ".token",
	Builtin:         builtin,
	QuotaPrefix:     builtin,
	Subscription:    "antigravity",
	DefaultPlan:     "Antigravity",
	DefaultDisplay:  "Google OAuth",
	RelayNameErr:    locales.Err("errAgyRelayName"),
	AccountInUseErr: locales.Err("errAgyAccountInUse"),
	LoginMissingErr: locales.Err("errLoginFailed"),
	BlockedElsewhere: func(others, othersBusy int) locales.Msg {
		return locales.M("errAgyBlockedElsewhere", "others", others, "othersBusy", othersBusy)
	},
	BlockedBoth: func(apps []locales.Msg, count, busy, others, othersBusy int) locales.Msg {
		return locales.M("errAgyBlockedBoth", "apps", apps, "count", count, "busy", busy, "others", others, "othersBusy", othersBusy)
	},
	DefaultRelayBaseURL: DefaultGeminiBaseURL,
	RelayKeyEnv:         "GEMINI_API_KEY",
	RelayBaseURLEnv:     "GOOGLE_GEMINI_BASE_URL",
	FetchModels:         fetchGeminiModels,
	ActiveCredPath:      oauthTokenPath,
	ParseCred:           parseAgyCred,
	CheckRelaySettings:  checkAgySettings,
	EnableRelaySettings: enableRelaySettings,
	ClearRelaySettings:  clearRelaySettings,
	OnAuthChanged:       onAuthChanged,
	AfterAuthChanged:    restartSharedServer,
	ScanProcs:           scanAgyProcs,
	ScanProcsContext:    scanAgyProcsContext,
})

func parseAgyCred(data []byte) slotstore.CredInfo {
	if len(bytes.TrimSpace(data)) == 0 {
		return slotstore.CredInfo{}
	}
	var raw struct {
		IDTokenEmail string `json:"id_token_email"`
	}
	_ = json.Unmarshal(data, &raw)
	email := strings.TrimSpace(raw.IDTokenEmail)
	return slotstore.CredInfo{
		Valid:         true,
		QuotaEligible: true,
		AccountID:     strings.ToLower(email),
		Email:         email,
		DisplayName:   "Google OAuth",
		DefaultPlan:   "Antigravity",
	}
}

// AgyDir 返回家目录 home 下的 Antigravity CLI 数据目录。
func AgyDir(home string) string { return agystore.Dir(home) }

func oauthTokenPath(home string) string {
	return filepath.Join(AgyDir(home), "antigravity-oauth-token")
}

func onAuthChanged(home string) {
	agystore.InvalidateModelCatalog(home)
	clearAccountCaches(home)
}

// clearAccountCaches 在账号或中转切换、登录、退出时移除 agy 不按账号区分的单文件缓存，
// 避免新账号沿用上一账号的凭据作用域、ACP 认证方式或首次引导完成标记；
// 不触碰 plugin-secrets.json 等凭据库以及会话记录。
func clearAccountCaches(home string) {
	if home == "" {
		return
	}
	agyDir := AgyDir(home)
	_ = os.Remove(filepath.Join(agyDir, "cache", "onboarding.json"))
	_ = os.Remove(filepath.Join(agyDir, "cache", "acp-auth-state.json"))
	for _, dir := range antigravityConfigDirs(home) {
		_ = os.Remove(filepath.Join(dir, "credential-user-scope"))
	}
}

func antigravityConfigDirs(home string) []string {
	dirs := []string{filepath.Join(home, ".config", "antigravity")}
	if runtime.GOOS == "darwin" {
		dirs = append(dirs, filepath.Join(home, "Library", "Application Support", "antigravity"))
	}
	if xdg := strings.TrimSpace(os.Getenv("XDG_CONFIG_HOME")); filepath.IsAbs(xdg) {
		if userHome, err := os.UserHomeDir(); err == nil && filepath.Clean(home) == filepath.Clean(userHome) {
			xdgDir := filepath.Join(xdg, "antigravity")
			if filepath.Clean(xdgDir) != filepath.Clean(dirs[0]) {
				dirs = append(dirs, xdgDir)
			}
		}
	}
	return dirs
}

// Host 是一台主机上的 Antigravity 账号与中转管理器。
type Host struct {
	*slotstore.Host
	Login *LoginFlow
	// ProbePlan 起一次临时 ACP 会话问当前账号的套餐名（agybridge.ProbeTier）；为 nil 时登录后不问。
	ProbePlan func(ctx context.Context, home string) (string, error)
}

// NewHost 创建一台主机上的 Antigravity 账号管理器。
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

// planProbeWait 是登录收尾问套餐最多等多久（实测约 4 秒）。
const planProbeWait = 10 * time.Second

// finishLogin 记下新号后问一次它的套餐名存下：agy 只在开会话（session/new）时报套餐，不问的话新号要等第一次
// 对话后才知道套餐。在收尾里问完再答登录完成（最多 planProbeWait），客户端登录后重读的账号列表就带着套餐；
// 账号列表没有推送，放到后台问的话要等下次重读才显示。账号闸门在 FinishLogin 返回时已放开，不挡换号等操作；
// 紧接着开始的下一次登录要等这次收尾做完，会多等这一下。
// 问不到只记日志，不影响登录。
func (h *Host) finishLogin(ctx context.Context, name string) (string, error) {
	saved, err := h.FinishLogin(ctx, name)
	if err != nil || h.ProbePlan == nil {
		return saved, err
	}
	pctx, cancel := context.WithTimeout(ctx, planProbeWait)
	defer cancel()
	// 问的这几秒里别处可能换了号：套餐按写入时在用的号记，换过就不记，免得记到别的号上
	id := store.ActiveAccountID(h.Home)
	plan, perr := h.ProbePlan(pctx, h.Home)
	switch {
	case perr != nil:
		log.Printf("agy: 登录后问套餐失败: %v", perr)
	case plan != "" && id != "" && store.ActiveAccountID(h.Home) == id:
		SaveCurrentPlan(h.Home, plan)
	}
	return saved, nil
}

func (h *Host) loginFlow() *LoginFlow {
	if h.Login == nil {
		h.Login = &LoginFlow{}
	}
	return h.Login
}

// LoginStart 启动 Antigravity 登录流程。
func (h *Host) LoginStart(ctx context.Context) (any, error) { return h.loginFlow().Start(ctx, h) }

// LoginSubmit 向进行中的 Antigravity 登录流程提交授权码或回调地址。
func (h *Host) LoginSubmit(ctx context.Context, code string) (any, error) {
	return h.loginFlow().Submit(ctx, h, code)
}

// LoginCancel 取消进行中的 Antigravity 登录流程。
func (h *Host) LoginCancel() { h.loginFlow().Cancel() }

// LoginActive 判断是否有正在等待输入的 Antigravity 登录流程。
func (h *Host) LoginActive() bool { return h.loginFlow().Active() }

// NewQuotaStore 创建一台主机上的 Antigravity 额度存储。
func NewQuotaStore(home string) slotstore.QuotaStore {
	return slotstore.QuotaStore{Store: store, Home: home}
}

// RelayProvider 返回 Antigravity 的中转能力提供方（供核心统一装配 harnesscfg.RelayOps）。
func RelayProvider() accounts.RelayProvider { return store }

// CurrentRelay 返回当前启用的 agy 中转名；处于 Google OAuth 账号或未登录时返回空串。
func CurrentRelay(home string) string { return store.CurrentRelay(home) }

// ActiveRelayEnv 返回当前启用的 agy 中转需注入子进程的环境变量。
func ActiveRelayEnv(home string) map[string]string { return store.ActiveRelayEnv(home) }

// SaveCurrentPlan 将 ACP session/new 报出的真实套餐名按稳定账号键持久化到 state.json。
func SaveCurrentPlan(home, plan string) { store.SaveCurrentMeta(home, "", plan) }

// CurrentAccount 返回当前活跃 Antigravity 账号或中转的名字、稳定账号身份键与是否为中转。
func CurrentAccount(home string) (name, accountID string, isRelay bool) {
	return store.CurrentAccount(home)
}

func fetchGeminiModels(ctx context.Context, baseURL, key string) ([]accounts.RelayModel, error) {
	body, err := accounts.FetchModelsJSON(ctx, geminiModelsEndpoint(baseURL), map[string]string{
		"x-goog-api-key": key,
	})
	if err != nil {
		return nil, err
	}
	models, err := parseGeminiOrOpenAIModels(body)
	if err != nil {
		return nil, err
	}
	return accounts.FilterReflectedModels(models, key), nil
}

func geminiModelsEndpoint(baseURL string) string {
	trimmed := strings.TrimRight(baseURL, "/")
	trimmed = strings.TrimSuffix(trimmed, "/v1beta")
	return trimmed + "/v1beta/models?pageSize=1000"
}

func parseGeminiOrOpenAIModels(body []byte) ([]accounts.RelayModel, error) {
	var payload struct {
		Models []struct {
			Name        string `json:"name"`
			DisplayName string `json:"displayName"`
		} `json:"models"`
		Data []struct {
			ID          string `json:"id"`
			DisplayName string `json:"display_name"`
		} `json:"data"`
	}
	if json.Unmarshal(body, &payload) != nil || (payload.Models == nil && payload.Data == nil) {
		return nil, locales.Err("errModelsNotJSON")
	}
	out := []accounts.RelayModel{}
	seen := map[string]bool{}
	add := func(id, display string) {
		if id == "" || seen[id] {
			return
		}
		seen[id] = true
		out = append(out, accounts.RelayModel{ID: id, DisplayName: cmp.Or(strings.TrimSpace(display), id)})
	}
	for _, m := range payload.Models {
		add(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(m.Name), "models/")), m.DisplayName)
	}
	for _, m := range payload.Data {
		add(strings.TrimSpace(m.ID), m.DisplayName)
	}
	return out, nil
}

// errAgySettingsInvalid：agy 的 settings.json 不是 JSON 对象，中转的设置写不进去。
var errAgySettingsInvalid = locales.Err("cfgSettingsInvalid", "path", harnessdef.Agy.Info().Files.Settings)

func checkAgySettings(home string) error {
	data, err := os.ReadFile(agyparse.SettingsPath(home))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err == nil {
		_, err = parseAgySettingsMap(data)
	}
	return err
}

func enableRelaySettings(home, model string, recordPrev bool) (prevModel string, setModel bool, err error) {
	err = updateAgySettings(home, func(obj map[string]json.RawMessage, _ bool) bool {
		prevModel, setModel = "", false
		obj["modelProvider"], _ = json.Marshal("gemini")
		if m := strings.TrimSpace(model); m != "" {
			if recordPrev {
				if raw, ok := obj["model"]; ok {
					_ = json.Unmarshal(raw, &prevModel)
				}
			}
			obj["model"], _ = json.Marshal(m)
			setModel = true
		}
		return true
	})
	return prevModel, setModel, err
}

func clearRelaySettings(home string, clearProvider, clearModel bool, prevModel string) error {
	if !clearProvider && !clearModel {
		return nil
	}
	err := updateAgySettings(home, func(obj map[string]json.RawMessage, existed bool) bool {
		if clearProvider {
			var cur string
			if rawProv, ok := obj["modelProvider"]; ok && json.Unmarshal(rawProv, &cur) == nil && cur == "gemini" {
				delete(obj, "modelProvider")
			}
		}
		if clearModel {
			if prevModel != "" {
				obj["model"], _ = json.Marshal(prevModel)
			} else {
				delete(obj, "model")
			}
		}
		return len(obj) > 0 || existed
	})
	if errors.Is(err, errAgySettingsInvalid) {
		return nil
	}
	return err
}

func updateAgySettings(home string, mutate func(obj map[string]json.RawMessage, existed bool) bool) error {
	err := agyparse.EditSettings(home, func(raw []byte, existed bool) ([]byte, error) {
		obj, err := parseAgySettingsMap(raw)
		if err != nil || !mutate(obj, existed) {
			return nil, err
		}
		return fsutil.MarshalIndentJSON(obj)
	})
	switch name := filepath.Base(agyparse.SettingsPath(home)); {
	case errors.Is(err, fsutil.ErrEditBusy):
		return locales.Err("cfgSettingsBusy", "name", name)
	case errors.Is(err, fsutil.ErrEditRead):
		return locales.Err("cfgCantRead", "name", name)
	}
	return err
}

func parseAgySettingsMap(data []byte) (map[string]json.RawMessage, error) {
	obj := map[string]json.RawMessage{}
	if len(bytes.TrimSpace(data)) == 0 {
		return obj, nil
	}
	if json.NewDecoder(bytes.NewReader(data)).Decode(&obj) != nil || obj == nil {
		return nil, errAgySettingsInvalid
	}
	return obj, nil
}

func isAgySessionActive(status string) bool {
	return status == sessionproto.StatusBusy || status == sessionproto.StatusWaiting
}

func scanAgyProcs(home string) []accounts.Proc {
	return scanAgyProcsContext(context.Background(), home)
}

func scanAgyProcsContext(ctx context.Context, home string) []accounts.Proc {
	if ctx == nil {
		ctx = context.Background()
	}
	seen := map[int]bool{}
	skipped := map[int]bool{}
	heldSessions := map[string]bool{}
	markSnaps := map[string]cachedHostSnap{}
	var out []accounts.Proc
	agyDir := AgyDir(home)
	for _, holder := range agystore.ActiveHolders(agyDir, "") {
		if skipped[holder.PID] {
			continue
		}
		if !seen[holder.PID] {
			// 命令行不是会话进程的跳过，其中共享 server 由下方的单次 /proc 扫描另看
			if cmd := agystore.ReadCmdline(holder.PID); len(cmd) > 0 && filepath.Base(cmd[0]) == "agy" && !agystore.IsAgySessionCmdline(cmd) {
				skipped[holder.PID] = true
				continue
			}
			seen[holder.PID] = true
			status := "idle"
			if isAgySessionActive(agystore.SessionRunStatus(agyDir, holder.Session)) || hostedMarkActive(home, holder.HostMark, holder.Session, markSnaps) {
				status = "busy"
			}
			out = append(out, accounts.Proc{
				PID:    holder.PID,
				Owner:  accounts.OwnerFromMark(holder.HostMark),
				Status: status,
				Kind:   holder.Entrypoint,
			})
		}
		if holder.Session != "" {
			heldSessions[holder.Session] = true
		}
	}
	bridges, servers := scanAgyBridgeAndServerProcs(home, seen, skipped, markSnaps)
	for _, srv := range servers {
		if ctx.Err() != nil {
			break
		}
		if busyPID := busySharedServerFor(ctx, home, srv, heldSessions); busyPID > 0 {
			out = append(out, accounts.Proc{PID: busyPID, Status: "busy", Kind: "server"})
			break
		}
	}
	return append(out, bridges...)
}

func scanAgyBridgeAndServerProcs(home string, seen, skipped map[int]bool, markSnaps map[string]cachedHostSnap) (bridges []accounts.Proc, servers []sharedServerProc) {
	cleanHome := filepath.Clean(home)
	self := os.Getpid()
	for _, pid := range fsutil.ProcIDs() {
		if pid <= 1 || pid == self || seen[pid] {
			continue
		}
		start, state, ok := accounts.ReadProcStat(pid)
		if !ok || state == 'Z' {
			continue
		}
		argv := agystore.ReadCmdline(pid)
		if len(argv) == 0 {
			continue
		}
		if at, ok := agystore.SharedServerCommand(argv); ok && agyProcMatchesHome(pid, cleanHome) {
			servers = append(servers, sharedServerProc{pid: pid, start: start, globals: argv[:at]})
			continue
		}
		if skipped[pid] || !agystore.IsAgySessionCmdline(argv) {
			continue
		}
		if agystore.IsCommandSandbox(pid) || !agyProcMatchesHome(pid, cleanHome) {
			continue
		}
		seen[pid] = true
		mark := accounts.ReadProcEnv(pid, fsutil.HostMark)
		status := "idle"
		if hostedMarkActive(home, mark, "", markSnaps) {
			status = "busy"
		}
		bridges = append(bridges, accounts.Proc{
			PID:    pid,
			Owner:  accounts.OwnerFromMark(mark),
			Status: status,
			Kind:   "agy",
		})
	}
	return bridges, servers
}

type cachedHostSnap struct {
	snap host.Snapshot
	ok   bool
}

func hostedMarkActive(home, mark, session string, cache map[string]cachedHostSnap) bool {
	if mark == "" {
		return false
	}
	entry, seen := cache[mark]
	if !seen {
		if dir, ok := host.HostDirFromMark(home, mark); ok {
			if snap, err := host.SnapshotDir(dir); err == nil {
				entry = cachedHostSnap{snap: snap, ok: true}
			}
		}
		cache[mark] = entry
	}
	if !entry.ok || !entry.snap.Active() {
		return false
	}
	if session != "" && entry.snap.Meta.Session != session {
		return false
	}
	return true
}

func agyProcMatchesHome(pid int, cleanHome string) bool {
	pHome := accounts.ReadProcEnv(pid, "HOME")
	return pHome != "" && filepath.Clean(pHome) == cleanHome
}
