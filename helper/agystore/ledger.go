package agystore

import (
	"cmp"
	"strings"
	"sync"
	"time"

	"github.com/dzshzx/Zeta/helper/conv"
	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/dzshzx/Zeta/helper/usage"
)

const ledgerCacheMaxEntries = 1024

var defaultSessionLedgerReader = NewSessionLedgerReaderWithTree(defaultAgentTreeReader)

// SessionLedgerReader 以磁盘 transcript.jsonl + conv.db + 后代子会话为单一真相源，
// 增量维护 Antigravity 会话的完整各轮与后台协同成员用量账本。并发安全。
type SessionLedgerReader struct {
	tree *AgentTreeReader

	mu       sync.Mutex
	mains    map[string]*ledgerMainCache
	children map[string]*ledgerChildCache
}

// NewSessionLedgerReader 构造带独立缓存与执行树读取器的 Antigravity 会话账本读取器。
func NewSessionLedgerReader() *SessionLedgerReader {
	return NewSessionLedgerReaderWithTree(NewAgentTreeReader(NewSharedCache(), nil))
}

// NewSessionLedgerReaderWithTree 构造复用外部 AgentTreeReader（及其 SharedCache）的会话账本读取器。
func NewSessionLedgerReaderWithTree(tree *AgentTreeReader) *SessionLedgerReader {
	if tree == nil {
		tree = NewAgentTreeReader(NewSharedCache(), nil)
	}
	return &SessionLedgerReader{
		tree:     tree,
		mains:    map[string]*ledgerMainCache{},
		children: map[string]*ledgerChildCache{},
	}
}

type ledgerStep struct {
	stepIndex   int
	kind        string
	createdAtMs int64
	rawModel    string
	effort      string
	inTok       int64
	outTok      int64
	cacheRead   int64
	cw5m        int64
	cw1h        int64
	cwTotal     int64
	thought     int64
}

type ledgerInvokedChild struct {
	stepIndex int
	callID    string
	childID   string
}

type ledgerMainCache struct {
	stat         fsutil.FileStat
	offset       int64
	headAnchor   []byte
	tailAnchor   []byte
	steps        []ledgerStep
	pendingCalls callQueue
	invoked      []ledgerInvokedChild
}

type ledgerChildSummary struct {
	tokens      usage.Tokens
	thought     int64
	cost        float64
	hasCost     bool
	costPartial bool
	byModel     map[string][3]int64
}

func (s *ledgerChildSummary) addCost(usd float64, ok bool) {
	if !ok {
		s.costPartial = true
		return
	}
	s.cost += usd
	s.hasCost = true
}

func (s *ledgerChildSummary) add(other ledgerChildSummary, includeModels bool) {
	s.tokens = s.tokens.Add(other.tokens)
	s.thought += other.thought
	if other.costPartial {
		s.costPartial = true
	}
	if other.hasCost {
		s.cost += other.cost
		s.hasCost = true
	}
	if includeModels && len(other.byModel) > 0 {
		if s.byModel == nil {
			s.byModel = make(map[string][3]int64, len(other.byModel))
		}
		mergeModelTokens(s.byModel, other.byModel)
	}
}

type ledgerChildCache struct {
	stat    fsutil.FileStat
	dbStat  fsutil.FileStat
	walStat fsutil.FileStat
	summary ledgerChildSummary
}

// ReadSession 增量读取主会话 sessionID 与全部后代子会话，生成与 usagestats 同口径的完整账本快照。
// 若主会话或任一子会话的 conv.db 遭遇瞬时锁冲突/超时，返回 nil 以便上层保留上一份有效账本等待下周期重试。
func (r *SessionLedgerReader) ReadSession(agyDir, sessionID string) *usage.LedgerSnapshot {
	if agyDir == "" || !IsSessionID(sessionID) {
		return nil
	}
	mainSteps, invoked, ok := r.readMainStepsIncremental(agyDir, sessionID)
	if !ok {
		return nil
	}
	snap, _, dbOK := r.buildSnapshot(agyDir, sessionID, mainSteps, invoked, false)
	if !dbOK {
		return nil
	}
	return snap
}

// Forget 按会话（及已知后代 ID）淘汰账本主/子会话缓存，供删盘或重置会话时释放内存。
func (r *SessionLedgerReader) Forget(agyDir, sessionID string, extraIDs ...string) {
	if agyDir == "" || !IsSessionID(sessionID) {
		return
	}
	r.mu.Lock()
	delete(r.mains, TranscriptPath(agyDir, sessionID))
	delete(r.children, TranscriptPath(agyDir, sessionID))
	for _, id := range extraIDs {
		if IsSessionID(id) {
			p := TranscriptPath(agyDir, id)
			delete(r.mains, p)
			delete(r.children, p)
		}
	}
	r.mu.Unlock()
}

// ForgetDefaultSessionLedger 清理包级默认账本与执行树缓存中的指定会话及后代。
func ForgetDefaultSessionLedger(agyDir, sessionID string, extraIDs ...string) {
	if agyDir == "" || !IsSessionID(sessionID) {
		return
	}
	nodes := append(defaultAgentTreeReader.KnownDescendants(agyDir, sessionID), extraIDs...)
	defaultAgentTreeReader.Forget(agyDir, sessionID)
	defaultSessionLedgerReader.Forget(agyDir, sessionID, nodes...)
}

// SessionLedger 复用 ReadTimeline 已读解的父会话步骤生成完整账本快照，避免首次打开二次读盘。
func (tl *Timeline) SessionLedger(agyDir, parentTranscript string) *usage.LedgerSnapshot {
	if tl == nil {
		return nil
	}
	parsedDir, sid, ok := ParseTranscriptPath(parentTranscript)
	if !ok {
		return nil
	}
	if agyDir == "" {
		agyDir = parsedDir
	}
	if tl.steps == nil {
		return defaultSessionLedgerReader.ReadSession(agyDir, sid)
	}
	mainSteps, invoked := extractLedgerMainSteps(agyDir, sid, tl.steps, nil)
	snap, _, dbOK := defaultSessionLedgerReader.buildSnapshot(agyDir, sid, mainSteps, invoked, false)
	if !dbOK {
		return nil
	}
	return snap
}

// ConversationUsage 单次遍历父会话与全部后代子会话，同时生成账本快照与历史子代理按模型汇总，
// 避免首次打开长会话时分别执行 SessionLedger 与 HistoryUsage 造成双倍子会话树扫描。
func (tl *Timeline) ConversationUsage(agyDir, parentTranscript string) (*usage.LedgerSnapshot, conv.SessionHistoryUsage) {
	if tl == nil {
		return nil, emptyHistoryUsage()
	}
	parsedDir, sid, ok := ParseTranscriptPath(parentTranscript)
	if !ok {
		return nil, emptyHistoryUsage()
	}
	if agyDir == "" {
		agyDir = parsedDir
	}
	var (
		mainSteps []ledgerStep
		invoked   []ledgerInvokedChild
	)
	if tl.steps == nil {
		var ok bool
		mainSteps, invoked, ok = defaultSessionLedgerReader.readMainStepsIncremental(agyDir, sid)
		if !ok {
			return nil, emptyHistoryUsage()
		}
	} else {
		mainSteps, invoked = extractLedgerMainSteps(agyDir, sid, tl.steps, nil)
	}
	snap, histUsage, dbOK := defaultSessionLedgerReader.buildSnapshot(agyDir, sid, mainSteps, invoked, true)
	if !dbOK {
		return nil, histUsage
	}
	return snap, histUsage
}

func (r *SessionLedgerReader) readMainStepsIncremental(agyDir, sessionID string) ([]ledgerStep, []ledgerInvokedChild, bool) {
	path := TranscriptPath(agyDir, sessionID)
	st := fsutil.StatFile(path)
	r.mu.Lock()
	if !st.Exists || !st.Regular {
		delete(r.mains, path)
		r.mu.Unlock()
		return nil, nil, false
	}
	prev := r.mains[path]
	if prev != nil && prev.stat == st {
		// 缓存切片按不可变快照对待，命中热路径直接返回以免每次 2s 轮询整片拷贝。
		steps, invoked := prev.steps, prev.invoked
		r.mu.Unlock()
		return steps, invoked, true
	}
	var (
		baseOffset  int64
		baseHead    []byte
		baseTail    []byte
		baseIno     uint64
		baseMtimeNs int64
		baseSteps   []ledgerStep
		basePending callQueue
		baseInvoked []ledgerInvokedChild
	)
	if prev != nil {
		baseOffset = prev.offset
		baseHead = prev.headAnchor
		baseTail = prev.tailAnchor
		baseIno = prev.stat.Ino
		baseMtimeNs = prev.stat.MtimeNs
		baseSteps = prev.steps
		basePending = append(callQueue(nil), prev.pendingCalls...)
		baseInvoked = prev.invoked
	}
	r.mu.Unlock()

	f, realStat, err := fsutil.OpenRegularFile(path)
	if err != nil {
		return nil, nil, false
	}
	defer f.Close()

	state := TranscriptUsageState{
		Offset:     baseOffset,
		Scanned:    baseOffset > 0,
		Ino:        baseIno,
		MtimeNs:    baseMtimeNs,
		HeadAnchor: baseHead,
		TailAnchor: baseTail,
	}
	if usageStateRewritten(f, realStat, state) {
		baseOffset = 0
		baseHead, baseTail = nil, nil
		baseSteps = nil
		basePending = nil
		baseInvoked = nil
	}

	rawSteps, nextOffset, err := readTranscriptSteps(f, baseOffset, realStat.Size)
	if err != nil {
		return nil, nil, false
	}
	anchors, ok := refreshAnchors(f, fsutil.FileAnchors{Head: baseHead, Tail: baseTail}, baseOffset, nextOffset)
	if !ok {
		return nil, nil, false
	}

	newSteps, newInvoked := extractLedgerMainSteps(agyDir, sessionID, rawSteps, &basePending)
	allSteps := baseSteps
	if len(newSteps) > 0 {
		allSteps = make([]ledgerStep, len(baseSteps)+len(newSteps))
		copy(allSteps, baseSteps)
		copy(allSteps[len(baseSteps):], newSteps)
	}
	allInvoked := baseInvoked
	if len(newInvoked) > 0 {
		allInvoked = make([]ledgerInvokedChild, len(baseInvoked)+len(newInvoked))
		copy(allInvoked, baseInvoked)
		copy(allInvoked[len(baseInvoked):], newInvoked)
	}

	if fsutil.StatFile(path) == realStat {
		r.mu.Lock()
		if len(r.mains) >= ledgerCacheMaxEntries {
			clear(r.mains)
		}
		r.mains[path] = &ledgerMainCache{
			stat:         realStat,
			offset:       nextOffset,
			headAnchor:   anchors.Head,
			tailAnchor:   anchors.Tail,
			steps:        allSteps,
			pendingCalls: basePending,
			invoked:      allInvoked,
		}
		r.mu.Unlock()
	}
	return allSteps, allInvoked, true
}

func extractLedgerMainSteps(agyDir, sid string, rawSteps []rawStep, pendingPtr *callQueue) ([]ledgerStep, []ledgerInvokedChild) {
	var pending callQueue
	if pendingPtr != nil {
		pending = *pendingPtr
	}
	var (
		out     []ledgerStep
		invoked []ledgerInvokedChild
	)
	for _, st := range rawSteps {
		switch st.Type {
		case "USER_INPUT":
			pending = nil
			out = append(out, ledgerStep{
				stepIndex:   st.StepIndex,
				kind:        "USER_INPUT",
				createdAtMs: parseISOMillis(st.CreatedAt),
			})
		case "PLANNER_RESPONSE", "CHECKPOINT":
			var effort string
			if st.Type == "PLANNER_RESPONSE" {
				pending.push(sid, st)
				effort = st.Effort
			}
			out = append(out, ledgerStep{
				stepIndex:   st.StepIndex,
				kind:        st.Type,
				createdAtMs: parseISOMillis(st.CreatedAt),
				rawModel:    st.Model,
				effort:      effort,
				inTok:       st.InputTokens,
				outTok:      st.OutputTokens,
				cacheRead:   st.CacheReadTokens,
				cw5m:        st.CacheWrite5mTokens,
				cw1h:        st.CacheWrite1hTokens,
				cwTotal:     st.CacheWriteTokens,
				thought:     st.ThoughtTokens,
			})
		case "ERROR_MESSAGE":
			out = append(out, ledgerStep{
				stepIndex:   st.StepIndex,
				kind:        "ERROR_MESSAGE",
				createdAtMs: parseISOMillis(st.CreatedAt),
			})
		case "GENERIC":
			if call, ok := pending.pop(st); ok {
				if cid := invokedChildID(agyDir, call, st); cid != "" && cid != sid {
					invoked = append(invoked, ledgerInvokedChild{
						stepIndex: call.stepIndex,
						callID:    call.id,
						childID:   cid,
					})
				}
			}
		}
	}
	if pendingPtr != nil {
		*pendingPtr = pending
	}
	return out, invoked
}

type ledgerTurnAcc struct {
	userStepIndex   int
	userCreatedAtMs int64
	turnID          string
	ledgerChildSummary
	timing          usage.StepTiming
	model           string
	effort          string
	startedAtMs     int64
	endedAtMs       int64
	compactedBefore bool
	prevError       bool
	isError         bool
}

// IsDedicatedWorkerModel 判断原始模型名是否属于需独立按自身单价计费的专用执行器模型（*-worker-agy）。
func IsDedicatedWorkerModel(raw string) bool {
	return strings.HasSuffix(strings.ToLower(strings.TrimSpace(raw)), "-worker-agy")
}

// StepBillingModel 返回单步计费模型：专用执行器模型（*-worker-agy）保留自身单价，其余使用归因后的主模型。
func StepBillingModel(rawModel, resolvedModel string, isWorker bool) string {
	if isWorker && IsDedicatedWorkerModel(rawModel) {
		return strings.TrimSpace(rawModel)
	}
	return resolvedModel
}

type normalizedLedgerStep struct {
	tokens       usage.Tokens
	thought      int64
	rawCW5m      int64
	rawCW1h      int64
	model        string
	billingModel string
	worker       bool
}

func (n normalizedLedgerStep) nonZero() bool {
	return n.tokens.Total() > 0 || n.thought > 0
}

func normalizeLedgerStep(raw rawStep, realModel *string) normalizedLedgerStep {
	rawCW5m := max(int64(0), raw.CacheWrite5mTokens)
	rawCW1h := max(int64(0), raw.CacheWrite1hTokens)
	rawCWTotal := max(int64(0), raw.CacheWriteTokens)
	if rawCWTotal == 0 && (rawCW5m > 0 || rawCW1h > 0) {
		rawCWTotal = rawCW5m + rawCW1h
	}
	inTok, outTok, cacheRead, cacheWrite := NormalizeUsage(raw.InputTokens, raw.OutputTokens, raw.CacheReadTokens, rawCWTotal, raw.ThoughtTokens)
	thought := max(int64(0), raw.ThoughtTokens)

	worker := isInternalWorkerModel(raw.Model)
	model := raw.Model
	if (worker || !realModelName(model)) && *realModel != "" {
		model = *realModel
	}
	if !worker && realModelName(raw.Model) {
		*realModel = raw.Model
	}
	return normalizedLedgerStep{
		tokens: usage.Tokens{
			Input:      inTok,
			Output:     outTok,
			CacheRead:  cacheRead,
			CacheWrite: cacheWrite,
		},
		thought:      thought,
		rawCW5m:      rawCW5m,
		rawCW1h:      rawCW1h,
		model:        model,
		billingModel: StepBillingModel(raw.Model, model, worker),
		worker:       worker,
	}
}

func agyStepCost(ns normalizedLedgerStep, atMs int64) (float64, bool) {
	w5m := ns.rawCW5m
	w1h := ns.rawCW1h
	if w5m == 0 && w1h == 0 && ns.tokens.CacheWrite > 0 {
		w5m = ns.tokens.CacheWrite
	}
	at := time.Time{}
	if atMs > 0 {
		at = time.UnixMilli(atMs)
	}
	return usage.EstimateSubscriptionCost("agy", ns.billingModel, "standard", usage.TokenCounts{
		FreshInput:   ns.tokens.Input,
		CachedInput:  ns.tokens.CacheRead,
		CacheWrite5m: w5m,
		CacheWrite1h: w1h,
		Output:       ns.tokens.Output,
	}, at, false)
}

func (r *SessionLedgerReader) buildSnapshot(agyDir, sid string, steps []ledgerStep, invoked []ledgerInvokedChild, wantHistory bool) (*usage.LedgerSnapshot, conv.SessionHistoryUsage, bool) {
	dbTel, dbOK := r.tree.cache.readConvDBTelemetry(agyDir, sid)

	var histUsage conv.SessionHistoryUsage
	if wantHistory {
		histUsage = emptyHistoryUsage()
	}

	zmeta := ReadZetaMeta(agyDir, sid)
	var realModel, curEffort string
	if !isInternalWorkerModel(zmeta.Model) && realModelName(zmeta.Model) {
		realModel = zmeta.Model
	}
	curEffort = strings.TrimSpace(zmeta.Effort)

	var (
		buckets        []*ledgerTurnAcc
		userTurnIDs    []string
		cur            *ledgerTurnAcc
		compactions    int
		pendingCompact bool
		pendingError   bool
		lastContext    *int64
		maxClonedStep  = -1
	)

	startTurn := func(stepIdx int, createdMs int64, turnID string) *ledgerTurnAcc {
		acc := &ledgerTurnAcc{
			userStepIndex:   stepIdx,
			userCreatedAtMs: createdMs,
			turnID:          turnID,
			compactedBefore: pendingCompact,
			prevError:       pendingError,
		}
		pendingCompact = false
		pendingError = false
		buckets = append(buckets, acc)
		cur = acc
		return acc
	}

	applyModelStep := func(ls ledgerStep, isCheckpoint bool) {
		raw := rawStep{
			StepIndex:          ls.stepIndex,
			Model:              ls.rawModel,
			Effort:             ls.effort,
			InputTokens:        ls.inTok,
			OutputTokens:       ls.outTok,
			CacheReadTokens:    ls.cacheRead,
			CacheWrite5mTokens: ls.cw5m,
			CacheWrite1hTokens: ls.cw1h,
			CacheWriteTokens:   ls.cwTotal,
			ThoughtTokens:      ls.thought,
		}
		var dbStep convDBStepTelemetry
		var hasDB bool
		if dbStep, hasDB = dbTel.Step(ls.stepIndex); hasDB {
			if dbStep.ClonedFromParent {
				if ls.stepIndex > maxClonedStep {
					maxClonedStep = ls.stepIndex
				}
				return
			}
			raw = mergeConvDBStep(raw, dbStep)
		}
		if isCheckpoint {
			compactions++
		}

		ns := normalizeLedgerStep(raw, &realModel)
		if raw.Effort != "" {
			curEffort = raw.Effort
		}
		effort := cmp.Or(raw.Effort, variantEffort(ns.model), variantEffort(raw.Model), curEffort)

		if cur == nil && ns.nonZero() {
			startTurn(ls.stepIndex, ls.createdAtMs, FormatStepID(ls.stepIndex))
		}
		if cur == nil {
			if isCheckpoint {
				pendingCompact = true
			}
			return
		}

		stepStartMs := ls.createdAtMs
		if hasDB && dbStep.CreatedAtMs > 0 {
			stepStartMs = dbStep.CreatedAtMs
		}
		stepEndMs := stepStartMs
		if hasDB && dbStep.DurationMs > 0 {
			stepEndMs = stepStartMs + dbStep.DurationMs
		}
		if stepStartMs > 0 && (cur.startedAtMs == 0 || stepStartMs < cur.startedAtMs) {
			cur.startedAtMs = stepStartMs
		}
		if stepEndMs > cur.endedAtMs {
			cur.endedAtMs = stepEndMs
		}

		if !isCheckpoint {
			if !ns.worker && realModelName(ns.model) {
				cur.model = ns.model
			}
			if effort != "" {
				cur.effort = effort
			}
			if hasDB {
				if dbStep.TTFTMs > 0 {
					cur.timing = cur.timing.Add(usage.NewTTFTStep(dbStep.TTFTMs))
				}
				if dbStep.DurationMs > 0 && ns.tokens.Output > 0 {
					cur.timing = cur.timing.Add(usage.NewDecodeStep(dbStep.DurationMs, ns.tokens.Output))
				}
			}
		} else {
			pendingCompact = true
		}

		if !ns.nonZero() {
			return
		}
		cur.tokens = cur.tokens.Add(ns.tokens)
		cur.thought += ns.thought
		usd, ok := agyStepCost(ns, stepStartMs)
		cur.addCost(usd, ok)
		if wantHistory {
			histUsage.MainTotal[0] += ns.tokens.Input
			histUsage.MainTotal[1] += ns.tokens.Output
			histUsage.MainTotal[2] += ns.tokens.CacheRead
			histUsage.MainCacheWrite += ns.tokens.CacheWrite
			histUsage.MainThought += ns.thought
		}

		if !isCheckpoint && ns.tokens.Total() > 0 {
			v := ns.tokens.Total()
			lastContext = &v
		}
	}

	for _, ls := range steps {
		switch ls.kind {
		case "USER_INPUT":
			id := FormatStepID(ls.stepIndex)
			userTurnIDs = append(userTurnIDs, id)
			startTurn(ls.stepIndex, ls.createdAtMs, id)
		case "PLANNER_RESPONSE":
			applyModelStep(ls, false)
		case "CHECKPOINT":
			applyModelStep(ls, true)
		case "ERROR_MESSAGE":
			if cur != nil {
				cur.isError = true
			} else {
				pendingError = true
			}
		}
	}

	findTurnForStep := func(stepIdx int) *ledgerTurnAcc {
		var best *ledgerTurnAcc
		for _, b := range buckets {
			if b.userStepIndex <= stepIdx {
				best = b
			} else {
				break
			}
		}
		return best
	}

	isClonedStep := func(stepIdx int) bool {
		if dbStep, ok := dbTel.Step(stepIdx); ok && dbStep.ClonedFromParent {
			return true
		}
		return maxClonedStep >= 0 && stepIdx <= maxClonedStep
	}

	// 后代子会话三级归属（每个子会话树仅记一次）：
	// 1. invoke_subagent 调用所在父轮（分叉自父会话的克隆步仅标 claimed，不重复计入分支）；
	// 2. .system_generated/subagents/*.json 显式携带 spawnStepIndex 所在父轮；
	// 3. 跨多轮常驻 /swarm 或其余未绑定后代 → Background。
	var bgAcc ledgerChildSummary
	claimed := map[string]bool{sid: true}
	for _, inv := range invoked {
		if !IsSessionID(inv.childID) || claimed[inv.childID] {
			continue
		}
		if isClonedStep(inv.stepIndex) {
			r.markChildTreeClaimed(agyDir, inv.childID, claimed)
			continue
		}
		target := findTurnForStep(inv.stepIndex)
		summary, childOK := r.sumChildTree(agyDir, inv.childID, claimed, wantHistory)
		if !childOK {
			dbOK = false
		}
		if summary.tokens.Total() > 0 || summary.thought > 0 {
			if target != nil {
				target.add(summary, false)
			} else {
				bgAcc.add(summary, false)
			}
		}
		if wantHistory {
			if len(summary.byModel) > 0 {
				if inv.callID != "" {
					histUsage.ByCall[inv.callID] = summary.byModel
				} else {
					mergeModelTokens(histUsage.Unmatched, summary.byModel)
				}
				mergeModelTokens(histUsage.ChildModels, summary.byModel)
			}
			histUsage.ChildThought += summary.thought
		}
	}

	subDir := subagentsDirPath(agyDir, sid)
	if regNames, hasSubDir := r.tree.cache.ReadDirJSONNames(subDir); hasSubDir {
		for _, item := range r.tree.loadSubagentRegs(subDir, regNames, map[string]fsutil.FileStat{}) {
			cid := item.reg.ConversationID
			if !IsSessionID(cid) || claimed[cid] || item.reg.SpawnStepIndex == nil || *item.reg.SpawnStepIndex < 0 {
				continue
			}
			spawnStep := *item.reg.SpawnStepIndex
			if isClonedStep(spawnStep) {
				r.markChildTreeClaimed(agyDir, cid, claimed)
				continue
			}
			target := findTurnForStep(spawnStep)
			if target == nil {
				continue
			}
			summary, childOK := r.sumChildTree(agyDir, cid, claimed, wantHistory)
			if !childOK {
				dbOK = false
			}
			if summary.tokens.Total() > 0 || summary.thought > 0 {
				target.add(summary, false)
			}
			if wantHistory {
				if len(summary.byModel) > 0 {
					mergeModelTokens(histUsage.Unmatched, summary.byModel)
					mergeModelTokens(histUsage.ChildModels, summary.byModel)
				}
				histUsage.ChildThought += summary.thought
			}
		}
	}

	for _, cid := range r.tree.DiscoverDescendantIDs(agyDir, sid) {
		if !IsSessionID(cid) || claimed[cid] {
			continue
		}
		summary, childOK := r.sumChildTree(agyDir, cid, claimed, wantHistory)
		if !childOK {
			dbOK = false
		}
		if summary.tokens.Total() > 0 || summary.thought > 0 {
			bgAcc.add(summary, false)
		}
		if wantHistory {
			if len(summary.byModel) > 0 {
				mergeModelTokens(histUsage.Unmatched, summary.byModel)
				mergeModelTokens(histUsage.ChildModels, summary.byModel)
			}
			histUsage.ChildThought += summary.thought
		}
	}

	var turns []usage.Turn
	for _, b := range buckets {
		if b.tokens.Total() == 0 && b.thought == 0 {
			continue
		}
		var costPtr *float64
		if !b.costPartial && b.hasCost {
			v := b.cost
			costPtr = &v
		}
		var durPtr *int64
		startMs := cmp.Or(b.userCreatedAtMs, b.startedAtMs)
		if startMs > 0 && b.endedAtMs > startMs {
			d := b.endedAtMs - startMs
			durPtr = &d
		}
		turns = append(turns, usage.Turn{
			Number:          len(turns) + 1,
			TurnID:          b.turnID,
			Tokens:          b.tokens,
			ThoughtTokens:   b.thought,
			CostUSD:         costPtr,
			DurationMs:      durPtr,
			CostEstimated:   costPtr != nil,
			StepTiming:      b.timing,
			Model:           cmp.Or(b.model, realModel),
			Effort:          b.effort,
			StartedAtMs:     cmp.Or(b.startedAtMs, b.userCreatedAtMs),
			EndedAtMs:       b.endedAtMs,
			CompactedBefore: b.compactedBefore,
			PrevError:       b.prevError,
			IsError:         b.isError,
		})
	}

	var bg *usage.BackgroundUsage
	if bgAcc.tokens.Total() > 0 || bgAcc.thought > 0 {
		var costPtr *float64
		if !bgAcc.costPartial && bgAcc.hasCost {
			v := bgAcc.cost
			costPtr = &v
		}
		bg = &usage.BackgroundUsage{
			Tokens:        bgAcc.tokens,
			ThoughtTokens: bgAcc.thought,
			CostUSD:       costPtr,
			CostEstimated: costPtr != nil,
		}
	}

	return &usage.LedgerSnapshot{
		Model:         realModel,
		Turns:         turns,
		UserTurnIDs:   userTurnIDs,
		Background:    bg,
		Compactions:   compactions,
		ContextTokens: lastContext,
	}, histUsage, dbOK
}

func (r *SessionLedgerReader) markChildTreeClaimed(agyDir, rootID string, claimed map[string]bool) {
	if !IsSessionID(rootID) || claimed[rootID] {
		return
	}
	claimed[rootID] = true
	for _, cid := range r.tree.DiscoverDescendantIDs(agyDir, rootID) {
		if IsSessionID(cid) {
			claimed[cid] = true
		}
	}
}

func (r *SessionLedgerReader) sumChildTree(agyDir, rootID string, claimed map[string]bool, wantModels bool) (ledgerChildSummary, bool) {
	var total ledgerChildSummary
	if !IsSessionID(rootID) || claimed[rootID] {
		return total, true
	}
	allDBOK := true
	ids := append([]string{rootID}, r.tree.DiscoverDescendantIDs(agyDir, rootID)...)
	for _, cid := range ids {
		if !IsSessionID(cid) || claimed[cid] {
			continue
		}
		claimed[cid] = true
		if s, ok, dbOK := r.readChildSummary(agyDir, cid); ok {
			total.add(s, wantModels)
			if !dbOK {
				allDBOK = false
			}
		}
	}
	return total, allDBOK
}

func (r *SessionLedgerReader) readChildSummary(agyDir, sid string) (ledgerChildSummary, bool, bool) {
	path := TranscriptPath(agyDir, sid)
	st := fsutil.StatFile(path)
	_, dbStat, walStat := statConvDBPair(agyDir, sid)
	r.mu.Lock()
	if !st.Exists || !st.Regular {
		delete(r.children, path)
		r.mu.Unlock()
		return ledgerChildSummary{}, false, true
	}
	if hit := r.children[path]; hit != nil && hit.stat == st && hit.dbStat == dbStat && hit.walStat == walStat {
		s := hit.summary
		r.mu.Unlock()
		return s, true, true
	}
	r.mu.Unlock()

	realStat, steps, err := readStepsWithStat(path)
	if err != nil {
		return ledgerChildSummary{}, false, true
	}
	summary, dbOK := summarizeChildLedger(r.tree.cache, agyDir, sid, steps)
	if !dbOK {
		return summary, true, false
	}
	_, curDBStat, curWALStat := statConvDBPair(agyDir, sid)
	if fsutil.StatFile(path) == realStat && curDBStat == dbStat && curWALStat == walStat {
		r.mu.Lock()
		if len(r.children) >= ledgerCacheMaxEntries {
			clear(r.children)
		}
		r.children[path] = &ledgerChildCache{
			stat:    realStat,
			dbStat:  dbStat,
			walStat: walStat,
			summary: summary,
		}
		r.mu.Unlock()
	}
	return summary, true, true
}

func summarizeChildLedger(cache *SharedCache, agyDir, sid string, steps []rawStep) (ledgerChildSummary, bool) {
	var (
		out       ledgerChildSummary
		realModel string
		dbTel     *convDBTelemetry
		dbTelDone bool
		dbOK      = true
	)
	if m := ReadZetaMeta(agyDir, sid).Model; !isInternalWorkerModel(m) && realModelName(m) {
		realModel = m
	}
	for _, st := range steps {
		if st.Type != "PLANNER_RESPONSE" && st.Type != "CHECKPOINT" {
			continue
		}
		if !dbTelDone {
			dbTelDone = true
			dbTel, dbOK = cache.readConvDBTelemetry(agyDir, sid)
		}
		var dbStep convDBStepTelemetry
		var hasDB bool
		if dbStep, hasDB = dbTel.Step(st.StepIndex); hasDB {
			if dbStep.ClonedFromParent {
				continue
			}
			st = mergeConvDBStep(st, dbStep)
		}
		ns := normalizeLedgerStep(st, &realModel)
		if !ns.nonZero() {
			continue
		}
		out.tokens = out.tokens.Add(ns.tokens)
		out.thought += ns.thought
		if tok3 := [3]int64{ns.tokens.Input, ns.tokens.Output, ns.tokens.CacheRead}; tok3 != [3]int64{} && realModelName(ns.model) {
			if out.byModel == nil {
				out.byModel = map[string][3]int64{}
			}
			addModelTokens(out.byModel, ns.model, tok3)
		}
		atMs := parseISOMillis(st.CreatedAt)
		if hasDB && dbStep.CreatedAtMs > 0 {
			atMs = dbStep.CreatedAtMs
		}
		usd, ok := agyStepCost(ns, atMs)
		out.addCost(usd, ok)
	}
	return out, dbOK
}
