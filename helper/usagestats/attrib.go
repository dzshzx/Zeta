// 多工具统一账号归属：结合 session-accounts.jsonl 与 account-switches.jsonl 将各工具会话的请求归属到对应账号或非账号目标。
package usagestats

import (
	"fmt"
	"sort"

	"github.com/dzshzx/Zeta/helper/acctlog"
)

// toolAttribution 缓存单个工具的会话归属记录与全局账号切换时间线。
type toolAttribution struct {
	ctx      *Context
	tool     string
	sessions map[string][]accountRow
	switches []accountRow
}

// loadToolAttribution 读取并按时间排序工具 tool 的会话登记与账号切换日志。
func (ctx *Context) loadToolAttribution(tool string) (*toolAttribution, error) {
	if a, ok := ctx.attrib[tool]; ok {
		return a, nil
	}
	a := &toolAttribution{
		ctx:      ctx,
		tool:     tool,
		sessions: map[string][]accountRow{},
	}
	sessions, badSess, err := acctlog.ReadSessions(ctx.Args.DataDir, tool)
	if err != nil {
		return nil, err
	}
	if badSess > 0 {
		ctx.warn(fmt.Sprintf("%s: 会话账号登记 %s 有 %d 行无法解析，已跳过", tool, acctlog.SessionLogPath(ctx.Args.DataDir), badSess))
	}
	for _, e := range sessions {
		if !e.Target && !validToolAccount(tool, e.Account) {
			continue
		}
		a.sessions[e.SessionID] = append(a.sessions[e.SessionID], accountRow{
			ts:        e.TS,
			account:   e.Account,
			accountID: e.AccountID,
			target:    e.Target,
		})
	}
	for _, rows := range a.sessions {
		sortAccountRows(rows)
	}

	switches, badSw, err := acctlog.ReadSwitches(ctx.Args.DataDir, tool)
	if err != nil {
		return nil, err
	}
	if badSw > 0 {
		ctx.warn(fmt.Sprintf("%s: 账号切换日志 %s 有 %d 行无法解析，已跳过", tool, acctlog.SwitchLogPath(ctx.Args.DataDir), badSw))
	}
	for _, e := range switches {
		if !e.Target && !validToolAccount(tool, e.Account) {
			continue
		}
		a.switches = append(a.switches, accountRow{
			ts:        e.TS,
			account:   e.Account,
			accountID: e.AccountID,
			target:    e.Target,
		})
	}
	sortAccountRows(a.switches)
	ctx.attrib[tool] = a
	return a, nil
}

func sortAccountRows(rows []accountRow) {
	sort.SliceStable(rows, func(i, j int) bool {
		if rows[i].ts != rows[j].ts {
			return rows[i].ts < rows[j].ts
		}
		return rows[i].account < rows[j].account
	})
}

func lookupAccountRow(rows []accountRow, ts float64) (accountRow, bool) {
	i := sort.Search(len(rows), func(i int) bool { return rows[i].ts > ts })
	if i > 0 {
		return rows[i-1], true
	}
	return accountRow{}, false
}

// resolve 返回在 ts 时刻该工具会话（先按 sessionID，再按备用 rootSessionID，最后按全局切换日志）归属的
// (accountName, accountID, isTarget)；都没有记录时回退默认账号名 tool。
func (a *toolAttribution) resolve(sessionID, rootSessionID string, ts float64) (account, accountID string, target bool) {
	acct, id, isTarget, _ := a.resolveWithSource(sessionID, rootSessionID, ts)
	return acct, id, isTarget
}

// resolveWithSource 与 resolve 相同，额外返回 exactSession 表示是否由精确会话登记命中（非全局切换日志或默认回退）。
func (a *toolAttribution) resolveWithSource(sessionID, rootSessionID string, ts float64) (account, accountID string, target, exactSession bool) {
	for _, sid := range []string{sessionID, rootSessionID} {
		if sid == "" {
			continue
		}
		if row, ok := lookupAccountRow(a.sessions[sid], ts); ok {
			return row.account, row.accountID, row.target, true
		}
	}
	if row, ok := lookupAccountRow(a.switches, ts); ok {
		return row.account, row.accountID, row.target, false
	}
	if a.ctx != nil {
		return a.ctx.defaultAccountFor(a.tool, ts), "", false, false
	}
	return acctlog.FirstSlot(a.tool), "", false, false
}
