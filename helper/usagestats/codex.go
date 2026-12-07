// Codex 来源：复用 helper/codexstore 扫描 sessions 与 archived_sessions（含 .jsonl.zst），
// 按统一账号归属日志分到各账号，按 helper/usage 多池（codex / codex_bengalfox）与订阅倍率计价。
package usagestats

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/dzshzx/Zeta/helper/accounts/slotstore"
	"github.com/dzshzx/Zeta/helper/acctlog"
	"github.com/dzshzx/Zeta/helper/codexstore"
	"github.com/dzshzx/Zeta/helper/usage"
)

const codexDefaultAccount = acctlog.ToolCodex

var (
	codexPrimary   = newCodexSource(codexDefaultAccount)
	codexTargetSrc = codexPrimary.cloneAs(targetSource)
)

type codexSource struct {
	baseSource
}

func newCodexSource(acct string) *codexSource {
	name := sourceKey(acctlog.ToolCodex, acct)
	if isTargetSource(acct) {
		name = targetSourceFor(acctlog.ToolCodex)
	}
	return &codexSource{
		baseSource: baseSource{
			name:               name,
			tool:               acctlog.ToolCodex,
			account:            acct,
			currency:           "USD",
			symbol:             "$",
			builtInPricing:     true,
			longContextPremium: false,
		},
	}
}

func (s *codexSource) cloneAs(acct string) *codexSource {
	own := newCodexSource(acct)
	own.priceFrom = codexPrimary.name
	return own
}

func (s *codexSource) ParsePrices(string) []PriceRow { return nil }

func (s *codexSource) ModelKey(model string) string {
	return usage.ModelKey(acctlog.ToolCodex, model)
}

func (s *codexSource) CollectReadings(ctx *Context) error {
	return collectReadingsFor(ctx, s)
}

// Sync 扫描 Codex 的 sessions 与 archived_sessions，所有 Codex 账号共用同一轮扫描结果。
func (s *codexSource) Sync(ctx *Context) (SyncStats, error) {
	if s != codexPrimary {
		return sessionStats(ctx, s)
	}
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
	addedBySource := map[string]int{}
	var stats SyncStats
	err = ctx.DB.Tx(func() error {
		return syncCodexFiles(ctx, paths, attrib, addedBySource, &stats)
	})
	if err != nil {
		return stats, err
	}
	ctx.toolSync[acctlog.ToolCodex] = &toolSyncStats{SyncStats: stats, added: addedBySource}
	stats.EventsAdded = addedBySource[s.name]
	return stats, nil
}

func syncCodexFiles(ctx *Context, paths []string, attrib *toolAttribution, addedBySource map[string]int, stats *SyncStats) error {
	states, err := loadToolFileStates(ctx.DB, codexPrimary.name)
	if err != nil {
		return err
	}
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
			if err := ingestCodexEvent(ctx, attrib, re, addedBySource); err != nil {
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
	return nil
}

func ingestCodexEvent(ctx *Context, attrib *toolAttribution, re codexstore.RolloutUsageEvent, addedBySource map[string]int) error {
	acct, acctID, isTarget := attrib.resolve(re.ThreadID, re.RootSessionID, re.Ts)
	if acctID == "" && re.CreatorAccountID != "" {
		// rollout 里的 creator_account_id 是原始账号 ID，须按 slotstore.AccountKey 归一为 16 位短哈希，
		// 与 slotstore / acctlog / reading 保持同一口径，避免跨机同步误判为同名异号。
		acctID = slotstore.AccountKey(re.CreatorAccountID, "")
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
		return ingestCodexRolloutRateLimit(ctx, dst, acctID, re.Ts, re.RateLimit)
	}
	return nil
}

func ingestCodexRolloutRateLimit(ctx *Context, dst Source, acctID string, ts float64, rl *codexstore.RolloutRateLimit) error {
	limitID := strings.TrimSpace(rl.LimitID)
	if limitID == "" {
		limitID = "codex"
	}
	if !isSubscriptionPool(limitID) {
		return nil
	}
	for _, w := range rl.Windows {
		if w.WindowMinutes < minWeeklyWindowMinutes || w.ResetsAt <= 0 {
			continue
		}
		// Codex rollout 的 used_percent 固定为 1% 整数步进。
		const codexStep = 1.0
		if _, err := ctx.AddReadingFull(
			dst.Name(), dst.Tool(), dst.AccountName(), acctID,
			limitID, w.WindowMinutes, ts, w.UsedPercent, codexStep, w.ResetsAt, nil,
		); err != nil {
			return err
		}
	}
	return nil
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
