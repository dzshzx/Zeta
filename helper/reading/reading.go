// Package reading 是纯结构化的多工具额度读数记录器，供 accounts.QuotaStore、slotstore.QuotaStore、
// `zeta-helper usage record` 与状态栏调用方统一保存额度读数。
//
// 读数按 (tool, account) 追加在数据目录的 rate-limits*.jsonl（Claude 主号 rate-limits.jsonl，
// Claude 其余账号 rate-limits.<account>.jsonl，Codex / Antigravity 为 rate-limits.<tool>.<account>.jsonl，
// 因 account.Valid 禁止 '.' 故与 Claude 账号名绝不冲突）；去重状态 .state 按
// (tool, account, limit_id, window_minutes) 独立拆分，避免同账号多桶或多窗口互相覆盖。
package reading

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/dzshzx/Zeta/helper/acctlog"
	"github.com/dzshzx/Zeta/helper/atomicfile"
)

const (
	// PrimaryAccount 是历史上无后缀读数文件 rate-limits.jsonl 的兼容归属名（claude）。
	PrimaryAccount = acctlog.ToolClaude
	// ToolClaude 是 Claude Code 工具标识。
	ToolClaude = acctlog.ToolClaude
	// Window 是 Claude 7 天全模型限额的默认标识。
	Window = "seven_day"
	// FiveHourMinutes 与 WeeklyMinutes 是 5 小时与 7 天窗口的标准时长（分钟）。
	FiveHourMinutes = 300
	WeeklyMinutes   = 10080
	// ResetsJitter 是同一个窗口的重置时刻在各次响应之间的误差（秒），差这么多以内算同一个周期。
	ResetsJitter = 120
	// DropMin：同一窗口里读数比上一条低这么多个百分点才算回落（官方中途清零、重算档位）。
	DropMin = 3.0
)

// ErrNotReading 是交来的 JSON 不是认得的额度写法（供 CLI usage record 返回）。
var ErrNotReading = errors.New("不是认得的额度 JSON（rate_limit_event、rate_limit_info 或 get_usage 的应答）")

// Entry 是一条结构化额度窗口读数，交由 Append 去重并写入读数日志。
type Entry struct {
	Tool          string
	Account       string
	AccountID     string
	LimitID       string
	WindowMinutes int
	Used          float64
	ResetsAt      int64
	Step          float64
}

// Line 是读数文件（rate-limits*.jsonl）与去重状态文件（.state）中的一行。
// 兼容缺省字段的历史 Claude 行：空 Tool 视为 claude，空 LimitID 回退 Window（再回退 seven_day），
// 零 WindowMinutes 按 LimitID 推断，缺 Step（nil）按历史口径推断。
type Line struct {
	TS            int64    `json:"ts"`
	Tool          string   `json:"tool,omitempty"`
	Account       string   `json:"account,omitempty"`
	AccountID     string   `json:"account_id,omitempty"`
	Window        string   `json:"window,omitempty"`
	LimitID       string   `json:"limit_id,omitempty"`
	WindowMinutes int      `json:"window_minutes,omitempty"`
	Used          float64  `json:"used_percentage"`
	ResetsAt      int64    `json:"resets_at"`
	Step          *float64 `json:"step,omitempty"`
	DroppedFrom   *float64 `json:"dropped_from,omitempty"`
}

// EffectiveTool 返回归属工具名；历史记录省略 tool 时返回 claude。
func (l Line) EffectiveTool() string {
	return cmp.Or(strings.TrimSpace(l.Tool), ToolClaude)
}

// EffectiveLimitID 返回额度池标识；历史记录省略 limit_id 时回退 window，再回退 seven_day。
func (l Line) EffectiveLimitID() string {
	return cmp.Or(strings.TrimSpace(l.LimitID), strings.TrimSpace(l.Window), Window)
}

// EffectiveWindowMinutes 返回窗口时长（分钟）；历史记录省略时按 limit_id 推断。
func (l Line) EffectiveWindowMinutes() int {
	if l.WindowMinutes > 0 {
		return l.WindowMinutes
	}
	return inferWindowMinutes(l.EffectiveLimitID())
}

// EffectiveStep 返回读数精度步长（百分点）；显式写入的 Step（含连续浮点 0）原样返回，
// 历史未写 step 的行若含小数视为 0、否则视为 1。
func (l Line) EffectiveStep() float64 {
	if l.Step != nil {
		return *l.Step
	}
	if math.Abs(l.Used-math.Round(l.Used)) > 1e-9 {
		return 0
	}
	return 1
}

// LogFile 是数据目录下识别出的单个读数日志文件及其归属工具与账号名。
type LogFile struct {
	Path    string
	Tool    string
	Account string
}

// Dir 是 home 下的数据目录：环境变量 AGENT_USAGE_DATA_DIR 非空时取它，否则是 home/.local/share/agent-usage。
func Dir(home string) string {
	if d := os.Getenv("AGENT_USAGE_DATA_DIR"); d != "" {
		return d
	}
	return filepath.Join(home, ".local/share/agent-usage")
}

// LogPath 是 Claude 账号的读数文件：主号 rate-limits.jsonl，其余 rate-limits.<账号>.jsonl。
func LogPath(dir, name string) string {
	return LogPathFor(dir, ToolClaude, name)
}

// LogPathFor 返回 (tool, acct) 对应的读数日志路径。
// Claude 主号为 rate-limits.jsonl、其余 Claude 账号为 rate-limits.<account>.jsonl；
// 非 Claude 工具为 rate-limits.<tool>.<account>.jsonl，与 Claude 账号名互不冲突。
func LogPathFor(dir, tool, acct string) string {
	tool = normalizeTool(tool)
	acct = strings.TrimSpace(acct)
	if acct == "" {
		acct = acctlog.FirstSlot(tool)
	}
	if tool == ToolClaude {
		if acct == PrimaryAccount {
			return filepath.Join(dir, "rate-limits.jsonl")
		}
		return filepath.Join(dir, "rate-limits."+acct+".jsonl")
	}
	return filepath.Join(dir, "rate-limits."+tool+"."+acct+".jsonl")
}

// ParseLogFileName 解析读数日志文件名，返回归属工具与账号名。
func ParseLogFileName(base string) (tool, acct string, ok bool) {
	if base == "rate-limits.jsonl" {
		return ToolClaude, PrimaryAccount, true
	}
	stem, hasPrefix := strings.CutPrefix(base, "rate-limits.")
	if !hasPrefix {
		return "", "", false
	}
	stem, hasSuffix := strings.CutSuffix(stem, ".jsonl")
	if !hasSuffix || stem == "" {
		return "", "", false
	}
	if t, a, hasDot := strings.Cut(stem, "."); hasDot {
		if t == "" || a == "" || strings.Contains(a, ".") {
			return "", "", false
		}
		return t, a, true
	}
	return ToolClaude, stem, true
}

// ListLogs 列出 dir 下所有合法的 rate-limits*.jsonl 读数文件（按路径升序）。
func ListLogs(dir string) ([]LogFile, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []LogFile
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		tool, acct, ok := ParseLogFileName(e.Name())
		if !ok {
			continue
		}
		out = append(out, LogFile{
			Path:    filepath.Join(dir, e.Name()),
			Tool:    tool,
			Account: acct,
		})
	}
	slices.SortFunc(out, func(a, b LogFile) int { return strings.Compare(a.Path, b.Path) })
	return out, nil
}

// StatePath 返回 (tool, acct, limitID, windowMinutes) 独立的去重状态文件路径。
func StatePath(dir, tool, acct, limitID string, windowMinutes int) string {
	tool = normalizeTool(tool)
	acct = normalizeAccount(tool, acct)
	limitID = cmp.Or(strings.TrimSpace(limitID), Window)
	if windowMinutes <= 0 {
		windowMinutes = inferWindowMinutes(limitID)
	}
	name := fmt.Sprintf("rate-limits.%s.%s.%s.%dm.state",
		sanitizeSegment(tool), sanitizeSegment(acct), sanitizeSegment(limitID), windowMinutes)
	return filepath.Join(dir, name)
}

func legacyStatePath(dir, acct string) string {
	return strings.TrimSuffix(LogPath(dir, acct), ".jsonl") + ".state"
}

func normalizeTool(tool string) string {
	return cmp.Or(strings.ToLower(strings.TrimSpace(tool)), ToolClaude)
}

func normalizeAccount(tool, acct string) string {
	if s := strings.TrimSpace(acct); s != "" {
		return s
	}
	return acctlog.FirstSlot(tool)
}

func inferWindowMinutes(limitID string) int {
	switch strings.ToLower(strings.TrimSpace(limitID)) {
	case "five_hour", "session":
		return FiveHourMinutes
	default:
		return WeeklyMinutes
	}
}

func sanitizeSegment(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_' {
			b.WriteByte(c)
		} else {
			b.WriteByte('_')
		}
	}
	return b.String()
}

func isFinite(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }

// CleanPercent 清理比例换算或减法带来的二进制浮点尾差（如 10.2 - 7.2 = 3.000000000000001）。
func CleanPercent(p float64) float64 {
	if !isFinite(p) || math.Abs(p) >= 1e6 {
		return p
	}
	return math.Round(p*1e9) / 1e9
}

// Next 返回结构化读数 e 该追加的一行；ok 为 false 时不记。last 是同窗口上一条记下的读数（零值表示还没有）。
// 记的是：更晚的周期；同一周期里更高的百分比；同一周期里比上一条低 DropMin 个点以上（带 dropped_from）。
// 更早的周期迟到了、重置时刻无效或同一周期内未变/仅小幅回落时不记。
func Next(e Entry, now int64, last Line) (line Line, ok bool) {
	if e.ResetsAt <= 0 || !isFinite(e.Used) || !isFinite(e.Step) || e.Step < 0 {
		return line, false
	}
	if last.ResetsAt > 0 && e.ResetsAt < last.ResetsAt-ResetsJitter {
		return line, false
	}
	tool := normalizeTool(e.Tool)
	acct := normalizeAccount(tool, e.Account)
	limitID := cmp.Or(strings.TrimSpace(e.LimitID), Window)
	winMins := e.WindowMinutes
	if winMins <= 0 {
		winMins = inferWindowMinutes(limitID)
	}
	step := e.Step
	line = Line{
		TS:            now,
		Tool:          tool,
		Account:       acct,
		AccountID:     strings.TrimSpace(e.AccountID),
		Window:        limitID,
		LimitID:       limitID,
		WindowMinutes: winMins,
		Used:          e.Used,
		ResetsAt:      e.ResetsAt,
		Step:          &step,
	}
	if last.ResetsAt == 0 || e.ResetsAt-last.ResetsAt > ResetsJitter {
		return line, true
	}
	line.ResetsAt = last.ResetsAt
	if e.Used > last.Used {
		return line, true
	}
	if CleanPercent(last.Used-e.Used) >= DropMin {
		from := last.Used
		line.DroppedFrom = &from
		return line, true
	}
	return line, false
}

// Append 按 Next 将结构化读数 e 追加进 dir 下对应账号的读数文件，并更新独立 .state；记了一行时 recorded 为真。
// 并发写入由 dir 里的 rate-limits.lock 排队（flock），读 .state、追加、写 .state 为原子一步。
func Append(dir string, e Entry, now time.Time) (recorded bool, err error) {
	if dir == "" || e.ResetsAt <= 0 || !isFinite(e.Used) {
		return false, nil
	}
	tool := normalizeTool(e.Tool)
	acct := normalizeAccount(tool, e.Account)
	limitID := cmp.Or(strings.TrimSpace(e.LimitID), Window)
	winMins := e.WindowMinutes
	if winMins <= 0 {
		winMins = inferWindowMinutes(limitID)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return false, err
	}
	lock, err := os.OpenFile(filepath.Join(dir, "rate-limits.lock"), os.O_RDWR|os.O_CREATE, 0o644)
	if err != nil {
		return false, err
	}
	defer lock.Close()
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
		return false, err
	}
	state := StatePath(dir, tool, acct, limitID, winMins)
	last, err := readLastState(dir, state, tool, acct, limitID, winMins)
	if err != nil {
		return false, err
	}
	e.Tool, e.Account, e.LimitID, e.WindowMinutes = tool, acct, limitID, winMins
	line, ok := Next(e, now.Unix(), last)
	if !ok {
		return false, nil
	}
	encoded, err := json.Marshal(line)
	if err != nil {
		return false, err
	}
	logPath := LogPathFor(dir, tool, acct)
	f, err := os.OpenFile(logPath, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o644)
	if err != nil {
		return false, err
	}
	_, err = f.Write(append(encoded, '\n'))
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return false, err
	}
	return true, atomicfile.WriteAtomic(state, encoded)
}

func readLastState(dir, state, tool, acct, limitID string, winMins int) (Line, error) {
	data, err := os.ReadFile(state)
	if errors.Is(err, os.ErrNotExist) && tool == ToolClaude && limitID == Window && winMins == WeeklyMinutes {
		data, err = os.ReadFile(legacyStatePath(dir, acct))
		if errors.Is(err, os.ErrNotExist) && normalizeAccount(ToolClaude, acct) == acctlog.FirstSlot(ToolClaude) {
			data, err = os.ReadFile(filepath.Join(dir, "rate-limits.state"))
		}
	}
	if errors.Is(err, os.ErrNotExist) {
		return Line{}, nil
	}
	if err != nil {
		return Line{}, err
	}
	var last Line
	if json.Unmarshal(data, &last) != nil {
		return Line{}, nil
	}
	return last, nil
}

// ReadLog 读取单份 rate-limits*.jsonl 文件，兼容缺少新字段的历史行；坏行计入 badLines 并跳过。
func ReadLog(path string) (lines []Line, badLines int, err error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, 0, nil
	}
	if err != nil {
		return nil, 0, err
	}
	for raw := range bytes.SplitSeq(data, []byte{'\n'}) {
		trimmed := bytes.TrimSpace(raw)
		if len(trimmed) == 0 {
			continue
		}
		var l Line
		if json.Unmarshal(trimmed, &l) != nil || l.TS <= 0 || l.ResetsAt <= 0 || !isFinite(l.Used) {
			badLines++
			continue
		}
		lines = append(lines, l)
	}
	return lines, badLines, nil
}
