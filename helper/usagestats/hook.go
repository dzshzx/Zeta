// hook session-start：Claude Code 的 SessionStart hook，记下这个会话属于哪个 claude.ai 账号。
//
// 几个账号冷切换时共用同一份 ~/.claude/projects 会话日志，日志里看不出哪段属于哪个号；
// 这份登记让用量统计把 token 分回各账号。每次会话启动（startup、resume、clear、compact）经 acctlog
// 向数据目录的 session-accounts.jsonl 追加一行会话归属记录，当前是非账号目标时另带 "target": true。
// 没有登记的会话归主号 claude，所以只用一个账号时不装这个 hook 也行。
//
// SessionStart 的 stdout 会注入会话上下文，所以从不输出；出错只写 stderr、照常以 0 退出，不影响会话。
package usagestats

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/dzshzx/Zeta/helper/acctlog"
	"github.com/dzshzx/Zeta/helper/claudeswitch"
	"github.com/dzshzx/Zeta/helper/claudeswitch/account"
)

// currentAccount 返回本进程所属的名字（account.NameAt）、稳定账号 ID（非目标时）与是否为非账号目标。
func currentAccount() (name, accountID string, target bool) {
	home, err := os.UserHomeDir()
	name = account.NameAt(home)
	if err != nil {
		return name, "", false
	}
	target = account.IsTarget(home, name)
	if !target {
		accountID = claudeswitch.CurrentAccountIDForEnv(home)
	}
	return name, accountID, target
}

// runHook 是 hook <事件>，目前只有 session-start。
func runHook(args *Args, stdin io.Reader, stderr io.Writer, now time.Time) {
	if err := registerSession(args, stdin, now); err != nil {
		fmt.Fprintf(stderr, "zeta-helper usage hook session-start: %s\n", err)
	}
}

func registerSession(args *Args, stdin io.Reader, now time.Time) error {
	data, err := io.ReadAll(stdin)
	if err != nil {
		return err
	}
	var payload struct {
		SessionID string `json:"session_id"`
		Source    string `json:"source"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return fmt.Errorf("stdin 不是 hook 的 JSON: %w", err)
	}
	if payload.SessionID == "" {
		return fmt.Errorf("hook 输入里没有 session_id")
	}
	name, accountID, target := currentAccount()
	return acctlog.AppendSession(args.DataDir, acctlog.SessionEntry{
		Tool:      acctlog.ToolClaude,
		SessionID: payload.SessionID,
		Account:   name,
		AccountID: accountID,
		Target:    target,
		Source:    payload.Source,
	}, now)
}
