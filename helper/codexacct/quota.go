package codexacct

import (
	"bufio"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/dzshzx/Zeta/helper/accounts"
	"github.com/dzshzx/Zeta/helper/atomicfile"
	"github.com/dzshzx/Zeta/helper/locales"
)

const (
	quotaRelDir       = ".cache/zeta-quota"
	usageQueryTimeout = 20 * time.Second
)

var codexQuotaMu sync.Mutex

// QuotaStore 读写一台主机上 Codex 账号最近一次的额度（~/.cache/zeta-quota/codex.json）。
type QuotaStore struct {
	Home string
}

// NewQuotaStore 创建一台主机上的 Codex 额度存储。
func NewQuotaStore(home string) QuotaStore {
	return QuotaStore{Home: home}
}

type cachedQuota struct {
	Account string `json:"account,omitempty"`
	accounts.Snapshot
}

func (s QuotaStore) activePath() string {
	return filepath.Join(s.Home, quotaRelDir, "codex.json")
}

func (s QuotaStore) slotPath(fp string) string {
	return filepath.Join(s.Home, quotaRelDir, "codex-"+planKey(fp)+".json")
}

// LoginStamp 返回当前在用官方登录的稳定标识；在中转或未登录时为空。
func (s QuotaStore) LoginStamp() string {
	fp, _, ok := s.activeAuth()
	if !ok {
		return ""
	}
	return planKey(fp)
}

func (s QuotaStore) activeAuth() (fp, plan string, ok bool) {
	ds := loadDiskState(s.Home)
	if activeRelayFromState(s.Home, ds) != "" {
		return "", "", false
	}
	if !ReadAuthStatus(s.Home).LoggedIn {
		return "", "", false
	}
	fp, ok = fileFingerprint(authFilePath(s.Home))
	if !ok {
		return "", "", false
	}
	return fp, ds.Plans[planKey(fp)], true
}

func (s QuotaStore) getForFP(fp, fallbackPlan string) (*accounts.Snapshot, error) {
	key := planKey(fp)
	if snap, err := loadCachedQuota(s.activePath(), key, fallbackPlan); snap != nil || err != nil {
		return snap, err
	}
	return loadCachedQuota(s.slotPath(fp), key, fallbackPlan)
}

// Get 读取当前在用 Codex 账号最近一次缓存的额度；在用中转、未登录或尚无读数时返回 nil。
func (s QuotaStore) Get() (*accounts.Snapshot, error) {
	fp, plan, ok := s.activeAuth()
	if !ok {
		return nil, nil
	}
	return s.getForFP(fp, plan)
}

func loadCachedQuota(path, wantAccount, fallbackPlan string) (*accounts.Snapshot, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var c cachedQuota
	if json.Unmarshal(data, &c) != nil || c.UpdatedAt.IsZero() {
		return nil, nil
	}
	if c.Account != "" && wantAccount != "" && c.Account != wantAccount {
		return nil, nil
	}
	snap := normalizeSnapshot(c.Snapshot, fallbackPlan)
	return &snap, nil
}

func normalizeSnapshot(s accounts.Snapshot, fallbackPlan string) accounts.Snapshot {
	s.Subscription = cmp.Or(s.Subscription, "codex")
	s.Plan = cmp.Or(fallbackPlan, s.Plan, "Codex")
	return s
}

// Usage 解析并保存一次额度应答（兼容 accounts.ParseUsage 输入格式）。
func (s QuotaStore) Usage(raw []byte, now time.Time) (accounts.Snapshot, bool, error) {
	parsed, err := accounts.ParseUsage(raw, now)
	if err != nil {
		return accounts.Snapshot{}, false, err
	}
	codexQuotaMu.Lock()
	defer codexQuotaMu.Unlock()
	fp, plan, ok := s.activeAuth()
	parsed = normalizeSnapshot(parsed, plan)
	if !ok {
		return parsed.At(now), true, nil
	}
	prev, err := s.getForFP(fp, plan)
	if err != nil {
		return accounts.Snapshot{}, false, err
	}
	merged, fresh := accounts.MergeUsage(prev, parsed, now)
	if !fresh {
		return merged, false, nil
	}
	if err := s.save(fp, merged); err != nil {
		return accounts.Snapshot{}, false, err
	}
	return merged, true, nil
}

// Event 将一条 rate_limit_event 并入当前 Codex 账号额度。
func (s QuotaStore) Event(info []byte, now time.Time) (accounts.Snapshot, bool, error) {
	codexQuotaMu.Lock()
	defer codexQuotaMu.Unlock()
	fp, plan, ok := s.activeAuth()
	if !ok {
		return accounts.Snapshot{}, false, nil
	}
	prev, err := s.getForFP(fp, plan)
	if err != nil {
		return accounts.Snapshot{}, false, err
	}
	snap, changed, err := accounts.ApplyEvent(prev, info, now)
	if err != nil {
		return snap, changed, err
	}
	snap = normalizeSnapshot(snap, plan)
	if !changed {
		return snap, false, nil
	}
	return snap, true, s.save(fp, snap)
}

func (s QuotaStore) save(fp string, snap accounts.Snapshot) error {
	data, err := json.Marshal(cachedQuota{Account: planKey(fp), Snapshot: snap})
	if err != nil {
		return err
	}
	if err := atomicfile.Write(s.slotPath(fp), data, 0o600); err != nil {
		return err
	}
	return atomicfile.Write(s.activePath(), data, 0o600)
}

func migrateQuotaSlot(home, oldFP, newFP string) {
	oldKey, newKey := planKey(oldFP), planKey(newFP)
	if oldKey == "" || newKey == "" || oldKey == newKey {
		return
	}
	codexQuotaMu.Lock()
	defer codexQuotaMu.Unlock()
	s := QuotaStore{Home: home}
	oldPath := s.slotPath(oldFP)
	data, err := os.ReadFile(oldPath)
	if err != nil {
		return
	}
	var c cachedQuota
	if json.Unmarshal(data, &c) != nil || c.UpdatedAt.IsZero() {
		return
	}
	c.Account = newKey
	if updated, err := json.Marshal(c); err == nil {
		if atomicfile.Write(s.slotPath(newFP), updated, 0o600) == nil {
			_ = accounts.Removed(oldPath)
		}
	}
}

func syncQuotaCache(home string) {
	codexQuotaMu.Lock()
	defer codexQuotaMu.Unlock()
	s := QuotaStore{Home: home}
	if fp, _, ok := s.activeAuth(); ok {
		if data, err := os.ReadFile(s.slotPath(fp)); err == nil {
			_ = atomicfile.Write(s.activePath(), data, 0o600)
			return
		}
	}
	_ = accounts.Removed(s.activePath())
}

// ---------- codex app-server 只读账号与限额查询 ----------

// AppServerSnapshot 是经 `codex app-server` 只读查询 account/read 与 account/rateLimits/read 的结构化结果。
type AppServerSnapshot struct {
	AccountType string
	Email       string
	PlanType    string
	Primary     *RateLimitWindow
	Secondary   *RateLimitWindow
}

// RateLimitWindow 对应 app-server `account/rateLimits/read` 中的 primary / secondary 限额窗口。
type RateLimitWindow struct {
	UsedPercent        float64 `json:"usedPercent"`
	ResetsAt           any     `json:"resetsAt,omitempty"`
	WindowDurationMins int     `json:"windowDurationMins,omitempty"`
}

// AppServerQueryFunc 执行一次隔离的 `codex app-server` 只读查询；单测可替换。
var AppServerQueryFunc = queryCodexAppServer

// QueryUsageJSON 通过隔离的 `codex app-server` 查询账号与限额（account/read + account/rateLimits/read），
// 返回符合 accounts.ParseUsage 输入格式的 JSON；未登录、使用 API Key 或 CLI 不可用时优雅降级。
func QueryUsageJSON(ctx context.Context, home string) (json.RawMessage, error) {
	if CurrentRelay(home) != "" {
		return nil, locales.Err("errNoSubscription")
	}
	st := ReadAuthStatus(home)
	if !st.LoggedIn || st.Mode == AuthAPIKey {
		return nil, locales.Err("errNoSubscription")
	}
	ctx, cancel := context.WithTimeout(ctx, usageQueryTimeout)
	defer cancel()

	snap, err := AppServerQueryFunc(ctx, home)
	if err != nil {
		return nil, err
	}
	if snap.Email != "" || snap.PlanType != "" {
		SaveCurrentMeta(home, snap.Email, formatPlanType(snap.PlanType))
	}
	return FormatUsageSnapshot(snap)
}

// FormatUsageSnapshot 将 AppServerSnapshot 归一化为 accounts.ParseUsage 兼容的 JSON 载荷。
func FormatUsageSnapshot(snap AppServerSnapshot) (json.RawMessage, error) {
	rows := buildUsageRows(snap)
	if len(rows) == 0 {
		return nil, locales.Err("errNoSubscription")
	}
	return marshalUsagePayload(rows, formatPlanType(snap.PlanType))
}

// FormatUsageFromRaw 将 codex app-server 的 account/read 与 account/rateLimits/read 原始 JSON 响应
// 归一化为 accounts.ParseUsage 兼容的 JSON 载荷（供 codex-bridge 复用现有 app-server 连接，免于多起子进程）。
func FormatUsageFromRaw(accountRaw, rateLimitsRaw json.RawMessage) (json.RawMessage, error) {
	var snap AppServerSnapshot
	if len(accountRaw) > 0 {
		applyAccountReadResult(&snap, accountRaw)
	}
	if err := applyRateLimitsResult(&snap, rateLimitsRaw); err != nil {
		return nil, err
	}
	return FormatUsageSnapshot(snap)
}

func applyRateLimitsResult(snap *AppServerSnapshot, raw json.RawMessage) error {
	var rlResp struct {
		RateLimits *struct {
			Primary   *RateLimitWindow `json:"primary"`
			Secondary *RateLimitWindow `json:"secondary"`
			PlanType  string           `json:"planType"`
		} `json:"rateLimits"`
	}
	if err := json.Unmarshal(raw, &rlResp); err != nil {
		return err
	}
	if rlResp.RateLimits != nil {
		snap.Primary = rlResp.RateLimits.Primary
		snap.Secondary = rlResp.RateLimits.Secondary
		if snap.PlanType == "" {
			snap.PlanType = rlResp.RateLimits.PlanType
		}
	}
	return nil
}

func formatPlanType(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	switch strings.ToLower(s) {
	case "plus":
		return "ChatGPT Plus"
	case "pro":
		return "ChatGPT Pro"
	case "team":
		return "ChatGPT Team"
	case "enterprise":
		return "ChatGPT Enterprise"
	case "free":
		return "ChatGPT Free"
	default:
		return s
	}
}

type outUsageRow struct {
	Kind          string  `json:"kind"`
	Group         string  `json:"group"`
	WindowSeconds int     `json:"window_seconds,omitempty"`
	Percent       float64 `json:"percent"`
	ResetsAt      string  `json:"resets_at"`
	Active        bool    `json:"is_active,omitempty"`
}

func buildUsageRows(snap AppServerSnapshot) []outUsageRow {
	var rows []outUsageRow
	if snap.Primary != nil {
		rows = append(rows, windowToOutRow(*snap.Primary, "session", 18000))
	}
	if snap.Secondary != nil {
		rows = append(rows, windowToOutRow(*snap.Secondary, "weekly_all", 604800))
	}
	if len(rows) == 1 {
		rows[0].Active = true
	} else if len(rows) > 1 {
		// 优先展示周限（若有），与 agyacct 习惯一致
		activeIdx := 0
		for i := range rows {
			if rows[i].Group == "weekly" {
				activeIdx = i
				break
			}
		}
		rows[activeIdx].Active = true
	}
	return rows
}

func windowToOutRow(w RateLimitWindow, defaultKind string, defaultSec int) outUsageRow {
	winSec := defaultSec
	if w.WindowDurationMins > 0 {
		winSec = w.WindowDurationMins * 60
	}
	kind, group := classifyWindow(winSec, defaultKind)
	pct := math.Round(max(0.0, min(100.0, w.UsedPercent))*100) / 100
	return outUsageRow{
		Kind:          kind,
		Group:         group,
		WindowSeconds: winSec,
		Percent:       pct,
		ResetsAt:      formatResetAt(w.ResetsAt),
	}
}

func classifyWindow(sec int, fallbackKind string) (kind, group string) {
	if sec >= 5*24*3600 {
		return "weekly_all", "weekly"
	}
	if sec > 0 && sec <= 24*3600 {
		return "session", "session"
	}
	if fallbackKind == "weekly_all" {
		return "weekly_all", "weekly"
	}
	return "session", "session"
}

func formatResetAt(v any) string {
	switch x := v.(type) {
	case string:
		s := strings.TrimSpace(x)
		if t, err := time.Parse(time.RFC3339Nano, s); err == nil && t.Year() > 1971 {
			return t.UTC().Format(time.RFC3339)
		}
		return ""
	case float64:
		if x <= 0 {
			return ""
		}
		sec := int64(x)
		if sec > 1e12 {
			sec /= 1000
		}
		t := time.Unix(sec, 0).UTC()
		if t.Year() <= 1971 {
			return ""
		}
		return t.Format(time.RFC3339)
	case int64:
		if x <= 0 {
			return ""
		}
		if x > 1e12 {
			x /= 1000
		}
		t := time.Unix(x, 0).UTC()
		if t.Year() <= 1971 {
			return ""
		}
		return t.Format(time.RFC3339)
	default:
		return ""
	}
}

func marshalUsagePayload(rows []outUsageRow, plan string) (json.RawMessage, error) {
	payload := map[string]any{
		"rate_limits_available": true,
		"subscription_type":     "codex",
		"rate_limits":           map[string]any{"limits": rows},
	}
	if plan != "" {
		payload["plan_name"] = plan
	}
	b, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	return json.RawMessage(b), nil
}

// queryCodexAppServer 启动隔离的 `codex app-server --listen stdio://`，执行握手并只读查询 account/read 与 account/rateLimits/read。
func queryCodexAppServer(ctx context.Context, home string) (AppServerSnapshot, error) {
	if home == "" {
		home = "/"
	}
	cmd := exec.CommandContext(ctx, "bash", "-lc",
		`export PATH="$PATH:$HOME/.local/bin"; exec "${ZETA_CODEX_BIN:-codex}" app-server --listen stdio://`)
	cmd.Dir = os.TempDir()
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = time.Second
	env := make([]string, 0, len(os.Environ())+2)
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "HOME=") && !strings.HasPrefix(kv, "CODEX_HOME=") {
			env = append(env, kv)
		}
	}
	cmd.Env = append(env, "HOME="+home, "CODEX_HOME="+CodexDir(home))

	stdin, err := cmd.StdinPipe()
	if err != nil {
		return AppServerSnapshot{}, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return AppServerSnapshot{}, err
	}
	if err := cmd.Start(); err != nil {
		return AppServerSnapshot{}, err
	}
	defer func() {
		_ = stdin.Close()
		if cmd.Process != nil {
			_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		}
		_ = cmd.Wait()
	}()

	return runAppServerQuery(ctx, stdin, stdout)
}

func sendAppServerMsg(w io.Writer, msg any) error {
	b, err := json.Marshal(msg)
	if err != nil {
		return err
	}
	b = append(b, '\n')
	_, err = w.Write(b)
	return err
}

func readAppServerResp(ctx context.Context, scanner *bufio.Scanner, wantID int) (json.RawMessage, error) {
	for scanner.Scan() {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		var env struct {
			ID     *int            `json:"id"`
			Result json.RawMessage `json:"result"`
			Error  *struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if json.Unmarshal(scanner.Bytes(), &env) != nil || env.ID == nil || *env.ID != wantID {
			continue
		}
		if env.Error != nil {
			return nil, errors.New(cmp.Or(env.Error.Message, "app-server error"))
		}
		return env.Result, nil
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	return nil, io.ErrUnexpectedEOF
}

func applyAccountReadResult(snap *AppServerSnapshot, raw json.RawMessage) {
	var accResp struct {
		Account *struct {
			Type     string `json:"type"`
			Email    string `json:"email"`
			PlanType string `json:"planType"`
		} `json:"account"`
	}
	if json.Unmarshal(raw, &accResp) == nil && accResp.Account != nil {
		snap.AccountType = accResp.Account.Type
		snap.Email = accResp.Account.Email
		snap.PlanType = accResp.Account.PlanType
	}
}

func runAppServerQuery(ctx context.Context, w io.Writer, r io.Reader) (AppServerSnapshot, error) {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 64*1024), 4*1024*1024)

	// 1. initialize
	if err := sendAppServerMsg(w, map[string]any{
		"id":     1,
		"method": "initialize",
		"params": map[string]any{
			"clientInfo":   map[string]any{"name": "zeta", "version": "0.1"},
			"capabilities": map[string]any{"experimentalApi": true},
		},
	}); err != nil {
		return AppServerSnapshot{}, err
	}
	if _, err := readAppServerResp(ctx, scanner, 1); err != nil {
		return AppServerSnapshot{}, err
	}
	// 2. initialized notification
	if err := sendAppServerMsg(w, map[string]any{"method": "initialized"}); err != nil {
		return AppServerSnapshot{}, err
	}

	var snap AppServerSnapshot
	// 3. account/read（失败不致命，继续查 rateLimits）
	if err := sendAppServerMsg(w, map[string]any{
		"id":     2,
		"method": "account/read",
		"params": map[string]any{"refreshToken": false},
	}); err == nil {
		if raw, err := readAppServerResp(ctx, scanner, 2); err == nil {
			applyAccountReadResult(&snap, raw)
		}
	}

	// 4. account/rateLimits/read
	if err := sendAppServerMsg(w, map[string]any{
		"id":     3,
		"method": "account/rateLimits/read",
		"params": map[string]any{},
	}); err != nil {
		return snap, err
	}
	raw, err := readAppServerResp(ctx, scanner, 3)
	if err != nil {
		return snap, err
	}
	var rlResp struct {
		RateLimits *struct {
			Primary   *RateLimitWindow `json:"primary"`
			Secondary *RateLimitWindow `json:"secondary"`
			PlanType  string           `json:"planType"`
		} `json:"rateLimits"`
	}
	if err := json.Unmarshal(raw, &rlResp); err != nil {
		return snap, err
	}
	if rlResp.RateLimits != nil {
		snap.Primary = rlResp.RateLimits.Primary
		snap.Secondary = rlResp.RateLimits.Secondary
		if snap.PlanType == "" {
			snap.PlanType = rlResp.RateLimits.PlanType
		}
	}
	return snap, nil
}
