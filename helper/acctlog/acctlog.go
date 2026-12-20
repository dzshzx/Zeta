// Package acctlog 读写统一的账号切换日志（account-switches.jsonl）与会话归属日志（session-accounts.jsonl），
// 供终端切号、客户端账号操作、SessionStart 登记与多工具用量统计共用。
//
// 两条日志均存放在数据目录（DataDir）下，每条记录以 O_APPEND 单次短写追加一行 JSON，并发写入不会互相截断。
// 会话归属日志兼容不带 tool 字段的历史 Claude 记录（读取时视为 ToolClaude）。
package acctlog

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const (
	// ToolClaude 仅用于历史只读兼容；ToolCodex、ToolAgy 标识当前受支持的两家工具。
	ToolClaude = "claude"
	ToolCodex  = "codex"
	ToolAgy    = "agy"

	// SessionLogFile 是会话归属日志文件名。
	SessionLogFile = "session-accounts.jsonl"
	// SwitchLogFile 是账号切换日志文件名。
	SwitchLogFile = "account-switches.jsonl"
)

// DataDir 返回用量统计与账号归属日志的数据目录：AGENT_USAGE_DATA_DIR 非空时取它，否则为 home/.local/share/agent-usage。
func DataDir(home string) string {
	if d := os.Getenv("AGENT_USAGE_DATA_DIR"); d != "" {
		return d
	}
	return filepath.Join(home, ".local/share/agent-usage")
}

// SessionLogPath 返回 dataDir 下的会话归属日志路径。
func SessionLogPath(dataDir string) string {
	return filepath.Join(dataDir, SessionLogFile)
}

// SwitchLogPath 返回 dataDir 下的账号切换日志路径。
func SwitchLogPath(dataDir string) string {
	return filepath.Join(dataDir, SwitchLogFile)
}

// SessionEntry 是会话归属日志（session-accounts.jsonl）里的一行。
// target 为真表示非账号目标（中转）。
type SessionEntry struct {
	TS        float64 `json:"ts"`
	Tool      string  `json:"tool"`
	SessionID string  `json:"session_id"`
	Account   string  `json:"account"`
	AccountID string  `json:"account_id,omitempty"`
	Target    bool    `json:"target,omitempty"`
	Source    string  `json:"source,omitempty"`
}

// EffectiveTool 返回归属工具名（零空值回退）。
func (e SessionEntry) EffectiveTool() string {
	return strings.TrimSpace(e.Tool)
}

// SwitchEntry 是统一账号切换日志（account-switches.jsonl）里的一行。
type SwitchEntry struct {
	TS        float64 `json:"ts"`
	Tool      string  `json:"tool"`
	Account   string  `json:"account"`
	AccountID string  `json:"account_id,omitempty"`
	Target    bool    `json:"target,omitempty"`
	Before    string  `json:"before,omitempty"`
	Action    string  `json:"action,omitempty"`
}

// AppendSession 向 dataDir 的 session-accounts.jsonl 追加一行会话归属记录。
// entry.TS <= 0 时按 now 自动填充（now 为零值时取当前时间）。
func AppendSession(dataDir string, entry SessionEntry, now time.Time) error {
	entry.Tool = strings.TrimSpace(entry.Tool)
	entry.SessionID = strings.TrimSpace(entry.SessionID)
	entry.Account = strings.TrimSpace(entry.Account)
	if entry.Tool == "" {
		return errors.New("会话归属记录缺少 tool")
	}
	if entry.SessionID == "" {
		return errors.New("会话归属记录缺少 session_id")
	}
	if entry.Account == "" {
		return errors.New("会话归属记录缺少 account")
	}
	entry.TS = resolveTS(entry.TS, now)
	return appendJSONLine(SessionLogPath(dataDir), entry)
}

// AppendSwitch 向 dataDir 的 account-switches.jsonl 追加一行账号切换记录。
// entry.TS <= 0 时按 now 自动填充（now 为零值时取当前时间）。
func AppendSwitch(dataDir string, entry SwitchEntry, now time.Time) error {
	entry.Tool = strings.TrimSpace(entry.Tool)
	entry.Account = strings.TrimSpace(entry.Account)
	if entry.Tool == "" {
		return errors.New("账号切换记录缺少 tool")
	}
	if entry.Account == "" {
		return errors.New("账号切换记录缺少 account")
	}
	entry.TS = resolveTS(entry.TS, now)
	return appendJSONLine(SwitchLogPath(dataDir), entry)
}

// ReadSessions 读取 dataDir 的 session-accounts.jsonl，按 tool 过滤（tool 为空时返回全部）。
// 文件不存在时返回空切片与 nil；无法解析或缺少必填字段的行计入 badLines 并跳过。
func ReadSessions(dataDir, tool string) (entries []SessionEntry, badLines int, err error) {
	lines, err := readNonEmptyLines(SessionLogPath(dataDir))
	if err != nil {
		return nil, 0, err
	}
	for _, line := range lines {
		var e SessionEntry
		if json.Unmarshal(line, &e) != nil || e.TS <= 0 || strings.TrimSpace(e.Tool) == "" || e.SessionID == "" || e.Account == "" {
			badLines++
			continue
		}
		if tool != "" && e.EffectiveTool() != tool {
			continue
		}
		entries = append(entries, e)
	}
	return entries, badLines, nil
}

// ReadSwitches 读取 dataDir 的 account-switches.jsonl，按 tool 过滤（tool 为空时返回全部）。
// 文件不存在时返回空切片与 nil；无法解析或缺少必填字段的行计入 badLines 并跳过。
func ReadSwitches(dataDir, tool string) (entries []SwitchEntry, badLines int, err error) {
	lines, err := readNonEmptyLines(SwitchLogPath(dataDir))
	if err != nil {
		return nil, 0, err
	}
	for _, line := range lines {
		var e SwitchEntry
		if json.Unmarshal(line, &e) != nil || e.TS <= 0 || e.Tool == "" || e.Account == "" {
			badLines++
			continue
		}
		if tool != "" && e.Tool != tool {
			continue
		}
		entries = append(entries, e)
	}
	return entries, badLines, nil
}

// LookupAt 在按时间升序排列的记录中查找 ts 时刻已生效的最新一条（即首条 > ts 记录的前驱）；
// 所有记录均晚于 ts 或切片为空时返回零值与 false。
func LookupAt[T any](rows []T, ts float64, tsOf func(T) float64) (T, bool) {
	if len(rows) == 1 {
		if tsOf(rows[0]) <= ts {
			return rows[0], true
		}
		var zero T
		return zero, false
	}
	i := sort.Search(len(rows), func(i int) bool { return tsOf(rows[i]) > ts })
	if i > 0 {
		return rows[i-1], true
	}
	var zero T
	return zero, false
}

func resolveTS(ts float64, now time.Time) float64 {
	if ts > 0 {
		return ts
	}
	if now.IsZero() {
		now = time.Now()
	}
	return float64(now.Unix()) + float64(now.Nanosecond())/1e9
}

func appendJSONLine(path string, v any) error {
	line, err := json.Marshal(v)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o644)
	if err != nil {
		return fmt.Errorf("打开日志 %s 失败: %w", path, err)
	}
	_, err = f.Write(append(line, '\n'))
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	return err
}

func readNonEmptyLines(path string) ([][]byte, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out [][]byte
	for _, line := range bytes.Split(data, []byte{'\n'}) {
		if trimmed := bytes.TrimSpace(line); len(trimmed) > 0 {
			out = append(out, trimmed)
		}
	}
	return out, nil
}
