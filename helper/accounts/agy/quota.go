package agy

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"math"
	"os"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/dzshzx/Zeta/helper/accounts"
	"github.com/dzshzx/Zeta/helper/agystore"
	"github.com/dzshzx/Zeta/helper/harnessdef"
	"github.com/dzshzx/Zeta/helper/locales"
)

const usageQueryTimeout = 25 * time.Second

// UsageCommandFunc 执行 `agy usage --json` 并返回标准输出；单元测试可替换。
var UsageCommandFunc = defaultUsageCommand

// CreditsCommandFunc 执行 `agy -p "/credits" --output-format json` 并返回标准输出；单元测试可替换。
var CreditsCommandFunc = defaultCreditsCommand

func defaultUsageCommand(ctx context.Context, home string) ([]byte, error) {
	return runAgyCommand(ctx, home, "usage", "--json")
}

func defaultCreditsCommand(ctx context.Context, home string) ([]byte, error) {
	return runAgyCommand(ctx, home, "-p", "/credits", "--output-format", "json")
}

func runAgyCommand(ctx context.Context, home string, agyArgs ...string) ([]byte, error) {
	if home == "" {
		home = "/"
	}
	args := append([]string{"-lc", harnessdef.ShellPath + `exec ` + harnessdef.AgyBin + ` "$@"`, "zeta-agy"}, agyArgs...)
	cmd := exec.CommandContext(ctx, "bash", args...)
	cmd.Dir = os.TempDir()
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = time.Second
	env := make([]string, 0, len(os.Environ())+1)
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "HOME=") {
			env = append(env, kv)
		}
	}
	cmd.Env = append(env, "HOME="+home)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	if err != nil {
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			err = errors.New(msg)
		}
		if len(bytes.TrimSpace(stdout.Bytes())) == 0 {
			return nil, err
		}
	}
	return stdout.Bytes(), err
}

// QueryUsageJSON 并发通过 `agy usage --json` 与 `agy -p "/credits" --output-format json` 无会话查询订阅额度与 AI Credits，
// 返回符合 accounts.ParseUsage 输入格式的 JSON；积分查询失败时不影响订阅窗口。
func QueryUsageJSON(ctx context.Context, home string) (json.RawMessage, error) {
	if CurrentRelay(home) != "" {
		return nil, locales.Err("errNoSubscription")
	}
	if _, err := os.Stat(oauthTokenPath(home)); err != nil {
		return nil, locales.Err("errNoSubscription")
	}
	ctx, cancel := context.WithTimeout(ctx, usageQueryTimeout)
	defer cancel()

	var (
		usageOut, creditsOut []byte
		usageErr             error
		wg                   sync.WaitGroup
	)
	wg.Add(2)
	go func() {
		defer wg.Done()
		usageOut, usageErr = UsageCommandFunc(ctx, home)
	}()
	go func() {
		defer wg.Done()
		if CreditsCommandFunc == nil {
			return
		}
		out, _ := CreditsCommandFunc(ctx, home)
		if convID := extractConversationID(out); agystore.IsSessionID(convID) {
			_, _ = agystore.Delete(AgyDir(home), convID)
		}
		creditsOut = out
	}()
	wg.Wait()

	rows, err := parseAgyUsageRows(usageOut, usageErr)
	if err != nil {
		return nil, err
	}
	extra := parseAgyCreditsExtra(creditsOut)
	return accounts.MarshalUsagePayloadWithExtra("antigravity", "", rows, extra)
}

type agyUsageEnvelope struct {
	Error   string `json:"error"`
	Command *struct {
		Data *struct {
			Groups []agyUsageGroup `json:"groups"`
		} `json:"data"`
	} `json:"command"`
}

type agyUsageGroup struct {
	Name    string           `json:"name"`
	Label   string           `json:"label"`
	Title   string           `json:"title"`
	Group   string           `json:"group"`
	Buckets []agyUsageBucket `json:"buckets"`
}

type agyUsageBucket struct {
	Window            string   `json:"window"`
	RemainingFraction *float64 `json:"remaining_fraction"`
	ResetTime         string   `json:"reset_time"`
}

func isAgyAuthRequired(raw []byte, runErr error) bool {
	for _, marker := range []string{"Please sign in", "Authentication required", "accounts.google.com/o/oauth2"} {
		if bytes.Contains(raw, []byte(marker)) {
			return true
		}
		if runErr != nil && strings.Contains(runErr.Error(), marker) {
			return true
		}
	}
	return false
}

func parseAgyUsageRows(raw []byte, runErr error) ([]accounts.UsageRow, error) {
	if isAgyAuthRequired(raw, runErr) {
		return nil, locales.Err("errNoSubscription")
	}
	var env agyUsageEnvelope
	if err := decodeJSONEnvelope(raw, &env); err != nil {
		if runErr != nil {
			return nil, runErr
		}
		return nil, errors.New("unrecognized agy usage output")
	}
	if env.Command == nil || env.Command.Data == nil {
		if env.Error != "" {
			return nil, errors.New(env.Error)
		}
		if runErr != nil {
			return nil, runErr
		}
		return nil, errors.New("missing command.data in agy usage output")
	}
	rows := buildOutRows(env.Command.Data.Groups)
	markDefaultActive(rows)
	return rows, nil
}

func buildOutRows(groups []agyUsageGroup) []accounts.UsageRow {
	rows := []accounts.UsageRow{}
	for _, g := range groups {
		rawName := cmp.Or(g.Name, g.Label, g.Title, g.Group)
		scope := mapAgyGroupScope(rawName)
		limitID := mapAgyGroupLimitID(rawName, scope)
		for _, b := range g.Buckets {
			rows = append(rows, bucketToOutRow(scope, limitID, b))
		}
	}
	return rows
}

func bucketToOutRow(scope, limitID string, b agyUsageBucket) accounts.UsageRow {
	rem := 1.0
	if b.RemainingFraction != nil {
		rem = *b.RemainingFraction
	}
	kind, group, winSec := mapAgyBucketWindow(b.Window, scope)
	// Antigravity remaining_fraction 为连续浮点比例，显式步长为 0。
	return accounts.NewUsageRow(kind, group, scope, winSec, (1.0-rem)*100.0, cleanAgyResetTime(b.ResetTime)).
		WithMeta(limitID, 0)
}

func mapAgyGroupLimitID(rawName, scope string) string {
	lower := strings.ToLower(strings.TrimSpace(cmp.Or(scope, rawName)))
	switch {
	case strings.Contains(lower, "gemini"):
		return "gemini"
	case strings.Contains(lower, "claude") || strings.Contains(lower, "gpt"):
		return "claude_gpt"
	}
	return accounts.NormalizeIDToken(lower)
}

// markDefaultActive 标出 Antigravity 默认展示的额度窗口：优先 Gemini 周限，其次任意周限中用量最高的，最后退回全部窗口中最高的。
func markDefaultActive(rows []accounts.UsageRow) {
	if len(rows) == 0 {
		return
	}
	bestWeekly, bestAll := -1, 0
	for i := range rows {
		if rows[i].Group == "weekly" {
			if rows[i].ScopeName() == "Gemini" {
				rows[i].Active = true
				return
			}
			if bestWeekly < 0 || rows[i].Percent > rows[bestWeekly].Percent {
				bestWeekly = i
			}
		}
		if rows[i].Percent > rows[bestAll].Percent {
			bestAll = i
		}
	}
	if bestWeekly >= 0 {
		rows[bestWeekly].Active = true
		return
	}
	rows[bestAll].Active = true
}

func mapAgyGroupScope(raw string) string {
	trimmed := strings.TrimSpace(raw)
	switch strings.ToLower(trimmed) {
	case "gemini models":
		return "Gemini"
	case "claude and gpt models":
		return "Claude / GPT"
	}
	return trimmed
}

func mapAgyBucketWindow(window, scope string) (kind, group string, seconds int) {
	switch strings.ToLower(strings.TrimSpace(window)) {
	case "5h":
		if scope != "" {
			return "session_scoped", "session", 18000
		}
		return "session", "session", 18000
	case "weekly":
		if scope != "" {
			return "weekly_scoped", "weekly", 604800
		}
		return "weekly_all", "weekly", 604800
	default:
		w := cmp.Or(strings.TrimSpace(window), "session")
		return w, w, 0
	}
}

func cleanAgyResetTime(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil || t.Year() <= 1971 {
		return ""
	}
	return s
}

func parseAgyCreditsExtra(raw []byte) *accounts.UsageExtra {
	var env struct {
		Command *struct {
			Data *struct {
				RemainingCredits *float64 `json:"remaining_credits"`
			} `json:"data"`
		} `json:"command"`
	}
	if decodeJSONEnvelope(raw, &env) != nil || env.Command == nil || env.Command.Data == nil || env.Command.Data.RemainingCredits == nil {
		return nil
	}
	rem := *env.Command.Data.RemainingCredits
	if math.IsNaN(rem) || math.IsInf(rem, 0) || rem < 0 {
		return nil
	}
	rounded := math.Round(rem)
	if math.IsInf(rounded, 0) {
		return nil
	}
	if rounded == 0 {
		rounded = 0
	}
	dp := 0
	return &accounts.UsageExtra{
		Enabled:        true,
		BalanceCredits: &rounded,
		Currency:       "credits",
		DecimalPlaces:  &dp,
	}
}

func extractConversationID(raw []byte) string {
	var top struct {
		ConversationID string `json:"conversation_id"`
	}
	for line := range bytes.Lines(raw) {
		trimmed := bytes.TrimSpace(line)
		if len(trimmed) > 0 && trimmed[0] == '{' && json.Unmarshal(trimmed, &top) == nil && top.ConversationID != "" {
			return top.ConversationID
		}
	}
	if json.Unmarshal(bytes.TrimSpace(raw), &top) == nil {
		return top.ConversationID
	}
	return ""
}

func decodeJSONEnvelope(raw []byte, dst any) error {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return errors.New("empty json")
	}
	if json.Unmarshal(trimmed, dst) == nil {
		return nil
	}
	for line := range bytes.Lines(trimmed) {
		l := bytes.TrimSpace(line)
		if len(l) > 0 && l[0] == '{' && json.Unmarshal(l, dst) == nil {
			return nil
		}
	}
	return errors.New("invalid json")
}
