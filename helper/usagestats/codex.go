// Codex 来源：复用 helper/codexstore 扫描 sessions 与 archived_sessions（含 .jsonl.zst），
// 按统一账号归属日志分到各账号，按 helper/usage 多池（codex / codex_bengalfox）与订阅倍率计价。
package usagestats

import (
	"cmp"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/dzshzx/Zeta/helper/accounts/slotstore"
	"github.com/dzshzx/Zeta/helper/acctlog"
	"github.com/dzshzx/Zeta/helper/codexstore"
	"github.com/dzshzx/Zeta/helper/reading"
	"github.com/dzshzx/Zeta/helper/usage"
)

const codexDefaultAccount = acctlog.ToolCodex

var (
	codexPrimary   = newBuiltInToolSource(acctlog.ToolCodex, codexDefaultAccount, false, nil)
	codexTargetSrc = codexPrimary.cloneAs(targetSource)
)

func init() { codexPrimary.syncFn = syncCodexSource }

// syncCodexSource 扫描 Codex 的 sessions 与 archived_sessions，所有 Codex 账号共用同一轮扫描结果。
func syncCodexSource(ctx *Context) (SyncStats, error) {
	root := ctx.Args.CodexHome
	if root == "" || !isDir(root) {
		ctx.toolSync[acctlog.ToolCodex] = &toolSyncStats{added: map[string]int{}}
		return SyncStats{}, nil
	}
	paths := codexstore.UsageTranscriptFiles(root)
	attrib, err := ctx.loadToolAttribution(acctlog.ToolCodex)
	if err != nil {
		return SyncStats{}, err
	}
	known, err := loadCodexAccountIndex(ctx)
	if err != nil {
		return SyncStats{}, err
	}
	addedBySource := map[string]int{}
	var stats SyncStats
	err = ctx.DB.Tx(func() error {
		return syncCodexFiles(ctx, paths, attrib, known, addedBySource, &stats)
	})
	if err != nil {
		return stats, err
	}
	ctx.toolSync[acctlog.ToolCodex] = &toolSyncStats{SyncStats: stats, added: addedBySource}
	stats.EventsAdded = addedBySource[codexPrimary.name]
	return stats, nil
}

type codexAccountIndex struct {
	byID   map[string]string
	byAcct map[string]string
}

func loadCodexAccountIndex(ctx *Context) (codexAccountIndex, error) {
	idx := codexAccountIndex{
		byID:   map[string]string{},
		byAcct: map[string]string{},
	}
	accts, err := localSyncAccounts(ctx)
	if err != nil {
		return idx, err
	}
	for _, a := range accts {
		if a.Tool != acctlog.ToolCodex || a.AccountID == "" {
			continue
		}
		idx.byID[a.AccountID] = a.Account
		idx.byAcct[a.Account] = a.AccountID
	}
	return idx, nil
}

func syncCodexFiles(ctx *Context, paths []string, attrib *toolAttribution, known codexAccountIndex, addedBySource map[string]int, stats *SyncStats) error {
	states, err := loadToolFileStates(ctx.DB, codexPrimary.name)
	if err != nil {
		return err
	}
	var pendingReadings []pendingCodexReading
	for _, path := range paths {
		stats.FilesScanned++
		key := codexstore.StableFileKey(path)
		var state codexstore.RolloutUsageState
		if raw := states[key]; raw != "" {
			_ = json.Unmarshal([]byte(raw), &state)
		}
		res, err := codexstore.ReadRolloutUsage(path, state)
		if err != nil {
			continue
		}
		if res.FilesRead {
			stats.FilesRead++
		}
		if len(res.BadLines) > 0 {
			ctx.warn(fmt.Sprintf("codex: 跳过 %d 行异常日志 %s（首行 %d: %s）",
				len(res.BadLines), path, res.BadLines[0].Line, truncateRunes(res.BadLines[0].Err, 160)))
		}
		for _, re := range res.Events {
			if err := ingestCodexEvent(ctx, attrib, known, re, addedBySource, &pendingReadings); err != nil {
				return err
			}
		}
		if res.FilesRead {
			encoded, err := json.Marshal(res.State)
			if err != nil {
				return err
			}
			if _, err := ctx.DB.Exec("INSERT OR REPLACE INTO files VALUES (?, ?, ?, ?)",
				codexPrimary.name, key, res.State.Offset, string(encoded)); err != nil {
				return err
			}
		}
	}
	return flushCodexRolloutReadings(ctx, pendingReadings)
}

type pendingCodexReading struct {
	source        string
	tool          string
	account       string
	accountID     string
	limitID       string
	windowMinutes int64
	ts            float64
	usedPercent   float64
	resetsAt      int64
}

func ingestCodexEvent(ctx *Context, attrib *toolAttribution, known codexAccountIndex, re codexstore.RolloutUsageEvent, addedBySource map[string]int, pending *[]pendingCodexReading) error {
	acct, acctID, isTarget := attrib.resolve(re.ThreadID, re.RootSessionID, re.Ts)
	if !isTarget && acctID == "" && re.CreatorAccountID != "" {
		// rollout 里的 creator_account_id 是原始账号 ID，须按 slotstore.AccountKey 归一为 16 位短哈希，
		// 与 slotstore / acctlog / reading 保持同一口径；先按已知 account_id 反查槽位，
		// 未命中且目标槽位已被另一账号占用时不强塞冲突标识。
		creatorID := slotstore.AccountKey(re.CreatorAccountID, "")
		if mapped, ok := known.byID[creatorID]; ok {
			acct, acctID = mapped, creatorID
		} else if existing, ok := known.byAcct[acct]; !ok || existing == creatorID {
			acctID = creatorID
		}
	}
	var dst Source
	if isTarget {
		dst = codexTargetSrc
	} else {
		dst = toolSource(acctlog.ToolCodex, acct)
	}
	pool := usage.PoolOf(acctlog.ToolCodex, re.Model, re.Tier)
	tier := re.Tier
	if tier == "" {
		tier = "standard"
	}
	file := re.File
	if re.ParentThreadID != "" && re.RootSessionID != "" && re.RootSessionID != re.ThreadID {
		file = re.RootSessionID + "/subagents/" + re.File
	}
	ukey := re.Ukey
	if !strings.HasPrefix(ukey, "codex:") {
		ukey = "codex:" + ukey
	}
	var model *string
	if re.Model != "" {
		model = strp(re.Model)
	}
	var agent *string
	if re.Agent != "" {
		agent = strp(re.Agent)
	} else {
		agent = strp(mainAgent)
	}
	var effort *string
	if re.Effort != "" {
		effort = strp(re.Effort)
	}
	ev := &Event{
		Tool:               acctlog.ToolCodex,
		Account:            dst.AccountName(),
		AccountID:          acctID,
		Ukey:               ukey,
		Ts:                 re.Ts,
		File:               file,
		Model:              model,
		Tier:               tier,
		FreshInputTokens:   re.FreshInputTokens,
		CachedInputTokens:  re.CachedInputTokens,
		CacheWrite5mTokens: re.CacheWrite5mTokens,
		CacheWrite1hTokens: re.CacheWrite1hTokens,
		OutputTokens:       re.OutputTokens,
		ReasoningTokens:    re.ReasoningTokens,
		AutoApproved:       re.IsAutoReview,
		LimitID:            strp(pool.LimitID),
		Agent:              agent,
		Effort:             effort,
	}
	added, err := ctx.AddEvent(dst, ev)
	if err != nil {
		return err
	}
	if added {
		addedBySource[dst.Name()]++
	}
	if !isTarget && re.RateLimit != nil {
		collectCodexRolloutRateLimit(dst, acctID, re.Ts, re.RateLimit, pending)
	}
	return nil
}

func collectCodexRolloutRateLimit(dst Source, acctID string, ts float64, rl *codexstore.RolloutRateLimit, pending *[]pendingCodexReading) {
	limitID := strings.TrimSpace(rl.LimitID)
	if limitID == "" {
		limitID = "codex"
	}
	if !isSubscriptionPool(limitID) {
		return
	}
	for _, w := range rl.Windows {
		if w.WindowMinutes < minWeeklyWindowMinutes || w.ResetsAt <= 0 {
			continue
		}
		*pending = append(*pending, pendingCodexReading{
			source:        dst.Name(),
			tool:          dst.Tool(),
			account:       dst.AccountName(),
			accountID:     acctID,
			limitID:       limitID,
			windowMinutes: w.WindowMinutes,
			ts:            ts,
			usedPercent:   w.UsedPercent,
			resetsAt:      w.ResetsAt,
		})
	}
}

// flushCodexRolloutReadings 按时间顺序对 Codex rollout 读数应用 reading.Next 去重与同周期回落检测后再入库。
func flushCodexRolloutReadings(ctx *Context, pending []pendingCodexReading) error {
	if len(pending) == 0 {
		return nil
	}
	slices.SortStableFunc(pending, func(a, b pendingCodexReading) int {
		if c := cmp.Compare(a.source, b.source); c != 0 {
			return c
		}
		if c := cmp.Compare(a.limitID, b.limitID); c != 0 {
			return c
		}
		return cmp.Compare(a.ts, b.ts)
	})
	const codexStep = 1.0
	lastByPool := map[[2]string]reading.Line{}
	for _, r := range pending {
		k := [2]string{r.source, r.limitID}
		last, loaded := lastByPool[k]
		if !loaded {
			var err error
			last, err = loadLatestReading(ctx.DB, r.source, r.limitID)
			if err != nil {
				return err
			}
			lastByPool[k] = last
		}
		line, ok := reading.Next(reading.Entry{
			Tool:          r.tool,
			Account:       r.account,
			AccountID:     r.accountID,
			LimitID:       r.limitID,
			WindowMinutes: int(r.windowMinutes),
			Used:          r.usedPercent,
			ResetsAt:      r.resetsAt,
			Step:          codexStep,
		}, int64(r.ts), last)
		if !ok {
			continue
		}
		if _, err := ctx.AddReadingFull(
			r.source, r.tool, r.account, r.accountID,
			r.limitID, r.windowMinutes, r.ts, line.Used, codexStep, line.ResetsAt, line.DroppedFrom,
		); err != nil {
			return err
		}
		lastByPool[k] = line
	}
	return nil
}

func loadLatestReading(db *DB, source, limitID string) (reading.Line, error) {
	rows, err := db.Query(
		"SELECT ts, used_percent, resets_at FROM readings WHERE source=? AND limit_id=? ORDER BY ts DESC LIMIT 1",
		source, limitID,
	)
	if err != nil || len(rows) == 0 {
		return reading.Line{}, err
	}
	return reading.Line{
		TS:       int64(rows[0].Float("ts")),
		Used:     rows[0].Float("used_percent"),
		ResetsAt: rows[0].Int("resets_at"),
	}, nil
}

func loadToolFileStates(db *DB, source string) (map[string]string, error) {
	rows, err := db.Query("SELECT name, state FROM files WHERE source=?", source)
	if err != nil {
		return nil, err
	}
	out := make(map[string]string, len(rows))
	for _, r := range rows {
		out[r.Str("name")] = r.Str("state")
	}
	return out, nil
}
