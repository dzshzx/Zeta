package agy

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/dzshzx/Zeta/helper/accounts"
	"github.com/dzshzx/Zeta/helper/agystore"
	"github.com/dzshzx/Zeta/helper/bridgekit"
	"github.com/dzshzx/Zeta/helper/harnessdef"
	"github.com/dzshzx/Zeta/helper/internal/fsutil"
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
	cmd.Dir = accounts.EnsureQuotaProbeDir(home)
	fsutil.SetProcessGroupKill(cmd, time.Second)
	cmd.Env = bridgekit.ReplaceEnvHome(os.Environ(), home)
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

// QueryUsage 并发通过 `agy usage --json` 与 `agy -p "/credits" --output-format json` 无会话查询订阅额度与 AI Credits，
// 直接返回强类型 accounts.Snapshot；积分查询失败时不影响订阅窗口。
func QueryUsage(ctx context.Context, home string) (accounts.Snapshot, error) {
	qs := NewQuotaStore(home)
	stamp, beforeFP := qs.ActiveCredStamp()
	if stamp == "" {
		return accounts.Snapshot{}, locales.Err("errNoSubscription")
	}
	ctx, cancel := context.WithTimeout(ctx, usageQueryTimeout)
	defer cancel()

	creditsCtx, cancelCredits := context.WithCancel(ctx)
	defer cancelCredits()

	creditsCh := make(chan []byte, 1)
	go func() {
		if CreditsCommandFunc == nil {
			creditsCh <- nil
			return
		}
		out, _ := CreditsCommandFunc(creditsCtx, home)
		if convID := extractConversationID(out); agystore.IsSessionID(convID) {
			_, _ = agystore.Delete(AgyDir(home), convID)
		}
		creditsCh <- out
	}()

	usageOut, usageErr := UsageCommandFunc(ctx, home)
	if isAgyAuthRequired(usageOut, usageErr) {
		qs.MarkLoginEnded(stamp, beforeFP)
		cancelCredits()
		<-creditsCh
		return accounts.Snapshot{}, locales.Err("errNoSubscription")
	}
	windows, err := parseAgyUsageWindows(usageOut, usageErr)
	if err != nil {
		cancelCredits()
		<-creditsCh
		return accounts.Snapshot{}, err
	}
	qs.ClearLoginEnded(stamp)
	extra := parseAgyCreditsExtra(<-creditsCh)
	return accounts.Snapshot{
		AccountKey:   stamp,
		Windows:      windows,
		Extra:        extra,
		Subscription: "antigravity",
	}, nil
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
	RemainingAmount   *int64   `json:"remaining_amount"`
	RemainingFraction *float64 `json:"remaining_fraction"`
	ResetTime         string   `json:"reset_time"`
}

func isAgyAuthRequired(raw []byte, runErr error) bool {
	rawLower := strings.ToLower(string(raw))
	errLower := ""
	if runErr != nil {
		errLower = strings.ToLower(runErr.Error())
	}
	for _, marker := range []string{"please sign in", "authentication required", "accounts.google.com/o/oauth2"} {
		if strings.Contains(rawLower, marker) || (errLower != "" && strings.Contains(errLower, marker)) {
			return true
		}
	}
	return false
}

func parseAgyUsageWindows(raw []byte, runErr error) ([]accounts.Window, error) {
	if isAgyAuthRequired(raw, runErr) {
		return nil, locales.Err("errNoSubscription")
	}
	env, err := decodeJSONMatch(raw, func(v agyUsageEnvelope) bool {
		return (v.Command != nil && v.Command.Data != nil) || v.Error != ""
	})
	if err != nil {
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
	windows := buildAgyWindows(env.Command.Data.Groups)
	markDefaultActive(windows)
	return windows, nil
}

func buildAgyWindows(groups []agyUsageGroup) []accounts.Window {
	windows := []accounts.Window{}
	for _, g := range groups {
		rawName := cmp.Or(g.Name, g.Label, g.Title, g.Group)
		scope := mapAgyGroupScope(rawName)
		limitID := mapAgyGroupLimitID(rawName, scope)
		for _, b := range g.Buckets {
			windows = append(windows, bucketToWindow(scope, limitID, b))
		}
	}
	return windows
}

func bucketToWindow(scope, limitID string, b agyUsageBucket) accounts.Window {
	kind, group, winMins := mapAgyBucketWindow(b.Window, scope)
	resetsAt := parseAgyResetTime(b.ResetTime)
	if b.RemainingFraction != nil {
		return accounts.NewPercentWindow(kind, group, scope, limitID, winMins, 0, (1-*b.RemainingFraction)*100, resetsAt)
	}
	w := accounts.Window{
		Kind:          kind,
		Group:         group,
		Scope:         scope,
		LimitID:       limitID,
		WindowMinutes: winMins,
		ResetsAt:      resetsAt,
	}
	if b.RemainingAmount != nil && *b.RemainingAmount >= 0 {
		rem := *b.RemainingAmount
		w.Remaining = &rem
	} else {
		w.Unavailable = true
	}
	return accounts.NormalizeWindow(w)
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
func markDefaultActive(windows []accounts.Window) {
	if len(windows) == 0 {
		return
	}
	best := 0
	rank := func(w accounts.Window) int {
		if w.Unavailable {
			return 0
		}
		if w.Group != "weekly" {
			return 1
		}
		if w.Scope == "Gemini" {
			return 3
		}
		return 2
	}
	bestRank := rank(windows[0])
	for i := 1; i < len(windows); i++ {
		w, prev := windows[i], windows[best]
		score := rank(w)
		wHasPct := w.Remaining == nil && !w.Unavailable
		prevHasPct := prev.Remaining == nil && !prev.Unavailable
		if score > bestRank || (score == bestRank && wHasPct && prevHasPct && w.Used > prev.Used) {
			best, bestRank = i, score
		}
	}
	windows[best].Active = true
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

func mapAgyBucketWindow(window, scope string) (kind, group string, minutes int) {
	switch strings.ToLower(strings.TrimSpace(window)) {
	case "5h":
		if scope != "" {
			return "session_scoped", "session", 300
		}
		return "session", "session", 300
	case "weekly":
		if scope != "" {
			return "weekly_scoped", "weekly", 10080
		}
		return "weekly_all", "weekly", 10080
	default:
		w := cmp.Or(strings.TrimSpace(window), "session")
		return w, w, 0
	}
}

func parseAgyResetTime(raw string) time.Time {
	s := strings.TrimSpace(raw)
	if s == "" {
		return time.Time{}
	}
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil || t.Year() <= 1971 {
		return time.Time{}
	}
	return t.UTC()
}

// parseAgyCreditsExtra 读 `/credits` 的应答：查询失败（没有 credits 命令的应答）时返回 nil，合并时沿用旧余额；
// 应答里没有 remaining_credits 时返回未启用，清掉旧余额。
func parseAgyCreditsExtra(raw []byte) *accounts.Extra {
	type creditsEnvelope struct {
		Command *struct {
			Name string `json:"name"`
			Data *struct {
				RemainingCredits *float64 `json:"remaining_credits"`
			} `json:"data"`
		} `json:"command"`
	}
	env, err := decodeJSONMatch(raw, func(v creditsEnvelope) bool {
		return v.Command != nil && v.Command.Name == "credits"
	})
	if err != nil {
		return nil
	}
	if env.Command.Data == nil || env.Command.Data.RemainingCredits == nil {
		return &accounts.Extra{Enabled: false}
	}
	return accounts.NewCreditsExtra(*env.Command.Data.RemainingCredits)
}

func extractConversationID(raw []byte) string {
	type convEnvelope struct {
		ConversationID string `json:"conversation_id"`
	}
	top, err := decodeJSONMatch(raw, func(v convEnvelope) bool { return v.ConversationID != "" })
	if err != nil {
		return ""
	}
	return top.ConversationID
}

func decodeJSONMatch[T any](raw []byte, accept func(T) bool) (T, error) {
	var zero T
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return zero, errors.New("empty json")
	}
	matches := func(v T) bool { return accept == nil || accept(v) }
	var whole T
	if json.Unmarshal(trimmed, &whole) == nil && matches(whole) {
		return whole, nil
	}
	for line := range bytes.Lines(trimmed) {
		l := bytes.TrimSpace(line)
		if len(l) == 0 || l[0] != '{' {
			continue
		}
		var item T
		if json.Unmarshal(l, &item) == nil && matches(item) {
			return item, nil
		}
	}
	return zero, errors.New("invalid json")
}
