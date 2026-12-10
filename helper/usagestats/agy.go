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

const (
	agyDefaultAccount           = acctlog.ToolAgy
	agyWorkerModelRepairMetaKey = "agy_worker_model_repaired"
)

var (
	agyPrimary   = newBuiltInToolSource(acctlog.ToolAgy, agyDefaultAccount, true, nil)
	agyTargetSrc = agyPrimary.cloneAs(targetSource)
)

func init() { agyPrimary.syncFn = syncAgySource }

// syncAgySource 扫描 Antigravity 全部会话（含 invoke_subagent 与 /swarm 后代），所有 Agy 账号共用同一轮扫描结果。
func syncAgySource(ctx *Context) (SyncStats, error) {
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
	stats.EventsAdded = sumAdded(addedBySource)
	return stats, nil
}

type agyPendingFile struct {
	key       string
	state     agystore.TranscriptUsageState
	steps     []agystore.StepUsage
	filesRead bool
}

func syncAgyFiles(ctx *Context, root string, paths []string, attrib *toolAttribution, addedBySource map[string]int, stats *SyncStats) error {
	needMarkRepaired, err := resetAgyOrchestratorFilesOnce(ctx)
	if err != nil {
		return err
	}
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
	if needMarkRepaired {
		return ctx.DB.setMeta(agyWorkerModelRepairMetaKey, "1")
	}
	return nil
}

// resetAgyOrchestratorFilesOnce 首次升级时重置含 Orchestrator 记录的本机会话游标，
// 以便把先前归并到规划器下的内部执行器步骤按原始模型原地重算。
func resetAgyOrchestratorFilesOnce(ctx *Context) (bool, error) {
	if v, err := ctx.DB.meta(agyWorkerModelRepairMetaKey); err != nil || v != nil {
		return false, err
	}
	rows, err := ctx.DB.Query(
		"SELECT DISTINCT ukey FROM events WHERE tool=? AND origin IS NULL AND model LIKE 'gemini-pro-orchestrator%'",
		acctlog.ToolAgy,
	)
	if err != nil {
		return false, err
	}
	seen := map[string]bool{}
	for _, r := range rows {
		sid := agySessionIDFromUkey(r.Str("ukey"))
		if sid == "" || seen[sid] {
			continue
		}
		seen[sid] = true
		if _, err := ctx.DB.Exec("DELETE FROM files WHERE source=? AND name=?", agyPrimary.name, sid+"/transcript.jsonl"); err != nil {
			return false, err
		}
	}
	return true, nil
}

func agySessionIDFromUkey(ukey string) string {
	rest, ok := strings.CutPrefix(ukey, "agy:")
	if !ok {
		return ""
	}
	sid, _, ok := strings.Cut(rest, ":")
	if !ok {
		return ""
	}
	return sid
}

func isDedicatedWorkerRawModel(raw string) bool {
	return strings.HasSuffix(strings.ToLower(strings.TrimSpace(raw)), "-worker-agy")
}

func agyStepBillingModel(step agystore.StepUsage) string {
	if step.IsWorkerModel && isDedicatedWorkerRawModel(step.RawModel) {
		return strings.TrimSpace(step.RawModel)
	}
	return step.Model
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
	billingModel := agyStepBillingModel(step)
	pool := usage.PoolOf(acctlog.ToolAgy, billingModel, "standard")
	file := step.File
	if parentID != "" && rootID != "" && rootID != step.SessionID {
		file = rootID + "/subagents/" + step.SessionID
	}
	ukey := step.Ukey
	if !strings.HasPrefix(ukey, "agy:") {
		ukey = "agy:" + ukey
	}
	var model *string
	if billingModel != "" {
		model = strp(billingModel)
	}
	var effort *string
	if !isDedicatedWorkerRawModel(step.RawModel) && step.Effort != "" {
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
