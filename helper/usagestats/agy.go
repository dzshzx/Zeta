// Antigravity 来源：复用 helper/agystore 扫描顶层与 invoke_subagent / /swarm 后代会话步骤，
// 按统一账号归属日志分到各账号，按 helper/usage 多池（gemini / claude_gpt）与订阅倍率计价。
package usagestats

import (
	"encoding/json"
	"strings"

	"github.com/dzshzx/Zeta/helper/acctlog"
	"github.com/dzshzx/Zeta/helper/agystore"
	"github.com/dzshzx/Zeta/helper/usage"
)

const agyDefaultAccount = acctlog.ToolAgy

var (
	agyPrimary   = newAgySource(agyDefaultAccount)
	agyTargetSrc = agyPrimary.cloneAs(targetSource)
)

type agySource struct {
	baseSource
}

func newAgySource(acct string) *agySource {
	name := sourceKey(acctlog.ToolAgy, acct)
	if isTargetSource(acct) {
		name = targetSourceFor(acctlog.ToolAgy)
	}
	return &agySource{
		baseSource: baseSource{
			name:               name,
			tool:               acctlog.ToolAgy,
			account:            acct,
			currency:           "USD",
			symbol:             "$",
			builtInPricing:     true,
			longContextPremium: true,
		},
	}
}

func (s *agySource) cloneAs(acct string) *agySource {
	own := newAgySource(acct)
	own.priceFrom = agyPrimary.name
	return own
}

func (s *agySource) ParsePrices(string) []PriceRow { return nil }

func (s *agySource) ModelKey(model string) string {
	return usage.ModelKey(acctlog.ToolAgy, model)
}

func (s *agySource) CollectReadings(ctx *Context) error {
	return collectReadingsFor(ctx, s)
}

// Sync 扫描 Antigravity 全部会话（含 invoke_subagent 与 /swarm 后代），所有 Agy 账号共用同一轮扫描结果。
func (s *agySource) Sync(ctx *Context) (SyncStats, error) {
	if s != agyPrimary {
		return sessionStats(ctx, s)
	}
	root := ctx.Args.AgyHome
	if root == "" || !isDir(root) {
		ctx.toolSync[acctlog.ToolAgy] = &toolSyncStats{added: map[string]int{}}
		return SyncStats{}, nil
	}
	paths := agystore.AllTranscriptFiles(root)
	attrib, err := ctx.loadToolAttribution(acctlog.ToolAgy)
	if err != nil {
		return SyncStats{}, err
	}
	addedBySource := map[string]int{}
	var stats SyncStats
	err = ctx.DB.Tx(func() error {
		return syncAgyFiles(ctx, root, paths, attrib, addedBySource, &stats)
	})
	if err != nil {
		return stats, err
	}
	ctx.toolSync[acctlog.ToolAgy] = &toolSyncStats{SyncStats: stats, added: addedBySource}
	stats.EventsAdded = addedBySource[s.name]
	return stats, nil
}

type agyPendingFile struct {
	key       string
	state     agystore.TranscriptUsageState
	steps     []agystore.StepUsage
	filesRead bool
}

func syncAgyFiles(ctx *Context, root string, paths []string, attrib *toolAttribution, addedBySource map[string]int, stats *SyncStats) error {
	states, err := loadToolFileStates(ctx.DB, agyPrimary.name)
	if err != nil {
		return err
	}
	invokedByParent := map[string][]agystore.ChildSessionRef{}
	pending := make([]agyPendingFile, 0, len(paths))
	for _, path := range paths {
		stats.FilesScanned++
		key := agystore.StableFileKey(path)
		var state agystore.TranscriptUsageState
		if raw := states[key]; raw != "" {
			_ = json.Unmarshal([]byte(raw), &state)
		}
		res, err := agystore.ScanTranscriptUsage(root, path, state)
		if err != nil {
			continue
		}
		if res.FilesRead {
			stats.FilesRead++
		}
		if sid := agySessionIDFromKey(key); sid != "" && len(res.State.InvokedChildren) > 0 {
			invokedByParent[sid] = append(invokedByParent[sid], res.State.InvokedChildren...)
		}
		pending = append(pending, agyPendingFile{key: key, state: res.State, steps: res.Steps, filesRead: res.FilesRead})
	}
	graph := agystore.BuildSessionGraph(root, invokedByParent)
	for _, pf := range pending {
		for _, step := range pf.steps {
			if err := ingestAgyStep(ctx, attrib, graph, step, addedBySource); err != nil {
				return err
			}
		}
		if pf.filesRead {
			encoded, err := json.Marshal(pf.state)
			if err != nil {
				return err
			}
			if _, err := ctx.DB.Exec("INSERT OR REPLACE INTO files VALUES (?, ?, ?, ?)",
				agyPrimary.name, pf.key, pf.state.Offset, string(encoded)); err != nil {
				return err
			}
		}
	}
	return nil
}

func agySessionIDFromKey(key string) string {
	sid, _, ok := strings.Cut(key, "/")
	if !ok {
		return ""
	}
	return sid
}

func ingestAgyStep(ctx *Context, attrib *toolAttribution, graph *agystore.SessionGraph, step agystore.StepUsage, addedBySource map[string]int) error {
	rootID := step.RootSessionID
	if rootID == "" && graph != nil {
		rootID = graph.RootOf(step.SessionID)
	}
	if rootID == "" {
		rootID = step.SessionID
	}
	parentID := step.ParentSessionID
	if parentID == "" && graph != nil {
		parentID = graph.ParentOf(step.SessionID)
	}
	agentName := step.Agent
	if agentName == "" && graph != nil {
		agentName = graph.AgentOf(step.SessionID)
	}
	if agentName == "" {
		agentName = mainAgent
	}

	acct, acctID, isTarget := attrib.resolve(step.SessionID, rootID, step.Ts)
	var dst Source
	if isTarget {
		dst = agyTargetSrc
	} else {
		dst = toolSource(acctlog.ToolAgy, acct)
	}
	pool := usage.PoolOf(acctlog.ToolAgy, step.Model, "standard")
	file := step.File
	if parentID != "" && rootID != "" && rootID != step.SessionID {
		file = rootID + "/subagents/" + step.SessionID
	}
	ukey := step.Ukey
	if !strings.HasPrefix(ukey, "agy:") {
		ukey = "agy:" + ukey
	}
	var model *string
	if step.Model != "" {
		model = strp(step.Model)
	}
	var effort *string
	if step.Effort != "" {
		effort = strp(step.Effort)
	}
	write5m := step.CacheWrite5mTokens
	if write5m == 0 && step.CacheWrite1hTokens == 0 && step.CacheWriteTokens > 0 {
		write5m = step.CacheWriteTokens
	}
	ev := &Event{
		Tool:               acctlog.ToolAgy,
		Account:            dst.AccountName(),
		AccountID:          acctID,
		Ukey:               ukey,
		Ts:                 step.Ts,
		File:               file,
		Model:              model,
		Tier:               "standard",
		FreshInputTokens:   step.FreshInputTokens,
		CachedInputTokens:  step.CachedInputTokens,
		CacheWrite5mTokens: write5m,
		CacheWrite1hTokens: step.CacheWrite1hTokens,
		OutputTokens:       step.OutputTokens,
		ReasoningTokens:    step.ReasoningTokens,
		LimitID:            strp(pool.LimitID),
		Agent:              strp(agentName),
		Effort:             effort,
	}
	added, err := ctx.AddEvent(dst, ev)
	if err != nil {
		return err
	}
	if added {
		addedBySource[dst.Name()]++
	}
	return nil
}
