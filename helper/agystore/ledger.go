package agystore

import (
	"cmp"
	"strings"
	"sync"
	"time"

	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/dzshzx/Zeta/helper/usage"
)

const ledgerCacheMaxEntries = 1024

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
}

func (s *ledgerChildSummary) add(other ledgerChildSummary) {
	s.tokens = s.tokens.Add(other.tokens)
	s.thought += other.thought
	if other.costPartial {
		s.costPartial = true
	}
	if other.hasCost {
		s.cost += other.cost
		s.hasCost = true
	}
}

type ledgerChildCache struct {
	stat    fsutil.FileStat
	dbStat  fsutil.FileStat
	walStat fsutil.FileStat
	summary ledgerChildSummary
}

// ReadSession 增量读取主会话 sessionID 与全部后代子会话，生成与 usagestats 同口径的完整账本快照。
func (r *SessionLedgerReader) ReadSession(agyDir, sessionID string) *usage.LedgerSnapshot {
	if agyDir == "" || !IsSessionID(sessionID) {
		return nil
	}
	mainSteps, invoked, ok := r.readMainStepsIncremental(agyDir, sessionID)
	if !ok {
		return nil
	}
	return r.buildSnapshot(agyDir, sessionID, mainSteps, invoked)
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
		return NewSessionLedgerReaderWithTree(defaultAgentTreeReader).ReadSession(agyDir, sid)
	}
	mainSteps, invoked := extractLedgerMainSteps(agyDir, sid, tl.steps, nil)
	r := NewSessionLedgerReaderWithTree(defaultAgentTreeReader)
	return r.buildSnapshot(agyDir, sid, mainSteps, invoked)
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
		steps := append([]ledgerStep(nil), prev.steps...)
		invoked := append([]ledgerInvokedChild(nil), prev.invoked...)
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
		baseSteps = append([]ledgerStep(nil), prev.steps...)
		basePending = append(callQueue(nil), prev.pendingCalls...)
		baseInvoked = append([]ledgerInvokedChild(nil), prev.invoked...)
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
	allSteps := append(baseSteps, newSteps...)
	allInvoked := append(baseInvoked, newInvoked...)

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
			steps:        append([]ledgerStep(nil), allSteps...),
			pendingCalls: append(callQueue(nil), basePending...),
			invoked:      append([]ledgerInvokedChild(nil), allInvoked...),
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
		case "PLANNER_RESPONSE":
			pending.push(sid, st)
			out = append(out, ledgerStep{
				stepIndex:   st.StepIndex,
				kind:        "PLANNER_RESPONSE",
				createdAtMs: parseISOMillis(st.CreatedAt),
				rawModel:    st.Model,
				effort:      st.Effort,
				inTok:       st.InputTokens,
				outTok:      st.OutputTokens,
				cacheRead:   st.CacheReadTokens,
				cw5m:        st.CacheWrite5mTokens,
				cw1h:        st.CacheWrite1hTokens,
				cwTotal:     st.CacheWriteTokens,
				thought:     st.ThoughtTokens,
			})
		case "CHECKPOINT":
			out = append(out, ledgerStep{
				stepIndex:   st.StepIndex,
				kind:        "CHECKPOINT",
				createdAtMs: parseISOMillis(st.CreatedAt),
				rawModel:    st.Model,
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
	tokens          usage.Tokens
	thought         int64
	cost            float64
	hasCost         bool
	costPartial     bool
	timing          usage.StepTiming
	model           string
	effort          string
	startedAtMs     int64
	endedAtMs       int64
	compactedBefore bool
	prevError       bool
	isError         bool
}

func (a *ledgerTurnAcc) addCost(usd float64, ok bool) {
	if !ok {
		a.costPartial = true
		return
	}
	a.cost += usd
	a.hasCost = true
}

func (a *ledgerTurnAcc) addChild(child ledgerChildSummary) {
	a.tokens = a.tokens.Add(child.tokens)
	a.thought += child.thought
	if child.costPartial {
		a.costPartial = true
	}
	if child.hasCost {
		a.cost += child.cost
		a.hasCost = true
	}
}

func agyStepBillingModel(rawModel, resolvedModel string, isWorker bool) string {
	if isWorker && strings.HasSuffix(strings.ToLower(strings.TrimSpace(rawModel)), "-worker-agy") {
		return strings.TrimSpace(rawModel)
	}
	return resolvedModel
}

func agyStepCost(billingModel string, inTok, cacheRead, cw5m, cw1h, cwTotal, outTok int64, atMs int64) (float64, bool) {
	w5m := max(int64(0), cw5m)
	w1h := max(int64(0), cw1h)
	if w5m == 0 && w1h == 0 && cwTotal > 0 {
		w5m = cwTotal
	}
	at := time.Time{}
	if atMs > 0 {
		at = time.UnixMilli(atMs)
	}
	return usage.EstimateSubscriptionCost("agy", billingModel, "standard", usage.TokenCounts{
		FreshInput:   inTok,
		CachedInput:  cacheRead,
		CacheWrite5m: w5m,
		CacheWrite1h: w1h,
		Output:       outTok,
	}, at, false)
}

func (r *SessionLedgerReader) buildSnapshot(agyDir, sid string, steps []ledgerStep, invoked []ledgerInvokedChild) *usage.LedgerSnapshot {
	dbTel, _ := r.tree.cache.readConvDBTelemetry(agyDir, sid)

	zmeta := ReadZetaMeta(agyDir, sid)
	var realModel, latestModel, curEffort string
	if !isInternalWorkerModel(zmeta.Model) && realModelName(zmeta.Model) {
		realModel = zmeta.Model
		latestModel = zmeta.Model
	}
	curEffort = strings.TrimSpace(zmeta.Effort)

	var (
		buckets        []*ledgerTurnAcc
		cur            *ledgerTurnAcc
		compactions    int
		pendingCompact bool
		pendingError   bool
		lastContext    *int64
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
				return
			}
			raw = mergeConvDBStep(raw, dbStep)
		}
		if isCheckpoint {
			compactions++
		}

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
		if (worker || !realModelName(model)) && realModel != "" {
			model = realModel
		}
		if !worker && realModelName(raw.Model) {
			realModel = raw.Model
			latestModel = raw.Model
		}
		if raw.Effort != "" {
			curEffort = raw.Effort
		}
		effort := cmp.Or(raw.Effort, variantEffort(model), variantEffort(raw.Model), curEffort)
		billingModel := agyStepBillingModel(raw.Model, model, worker)

		if cur == nil && (inTok > 0 || outTok > 0 || cacheRead > 0 || cacheWrite > 0 || thought > 0) {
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
			if !worker && realModelName(model) {
				cur.model = model
			}
			if effort != "" {
				cur.effort = effort
			}
			if hasDB {
				if dbStep.TTFTMs > 0 {
					cur.timing = cur.timing.Add(usage.NewTTFTStep(dbStep.TTFTMs))
				}
				if dbStep.DurationMs > 0 && outTok > 0 {
					cur.timing = cur.timing.Add(usage.NewDecodeStep(dbStep.DurationMs, outTok))
				}
			}
		} else {
			pendingCompact = true
		}

		if inTok == 0 && outTok == 0 && cacheRead == 0 && cacheWrite == 0 && thought == 0 {
			return
		}
		tok := usage.Tokens{
			Input:      inTok,
			Output:     outTok,
			CacheRead:  cacheRead,
			CacheWrite: cacheWrite,
		}
		cur.tokens = cur.tokens.Add(tok)
		cur.thought += thought
		usd, ok := agyStepCost(billingModel, inTok, cacheRead, rawCW5m, rawCW1h, cacheWrite, outTok, stepStartMs)
		cur.addCost(usd, ok)

		if !isCheckpoint && tok.Total() > 0 {
			v := tok.Total()
			lastContext = &v
		}
	}

	for _, ls := range steps {
		switch ls.kind {
		case "USER_INPUT":
			startTurn(ls.stepIndex, ls.createdAtMs, FormatStepID(ls.stepIndex))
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

	// 后代子会话三级归属（每个子会话树仅记一次）：
	// 1. invoke_subagent 调用所在父轮；
	// 2. .system_generated/subagents/*.json 的 spawnStepIndex 所在父轮；
	// 3. 跨多轮常驻 /swarm 或其余未绑定后代 → Background。
	claimed := map[string]bool{sid: true}
	for _, inv := range invoked {
		if !IsSessionID(inv.childID) || claimed[inv.childID] {
			continue
		}
		target := findTurnForStep(inv.stepIndex)
		if target == nil {
			continue
		}
		summary := r.sumChildTree(agyDir, inv.childID, claimed)
		if summary.tokens.Total() > 0 || summary.thought > 0 {
			target.addChild(summary)
		}
	}

	subDir := subagentsDirPath(agyDir, sid)
	if regNames, hasSubDir := r.tree.cache.ReadDirJSONNames(subDir); hasSubDir {
		for _, item := range r.tree.loadSubagentRegs(subDir, regNames, map[string]fsutil.FileStat{}) {
			cid := item.reg.ConversationID
			if !IsSessionID(cid) || claimed[cid] || item.reg.SpawnStepIndex < 0 {
				continue
			}
			target := findTurnForStep(item.reg.SpawnStepIndex)
			if target == nil {
				continue
			}
			summary := r.sumChildTree(agyDir, cid, claimed)
			if summary.tokens.Total() > 0 || summary.thought > 0 {
				target.addChild(summary)
			}
		}
	}

	var bgAcc ledgerChildSummary
	for _, cid := range r.tree.DiscoverDescendantIDs(agyDir, sid) {
		if !IsSessionID(cid) || claimed[cid] {
			continue
		}
		summary := r.sumChildTree(agyDir, cid, claimed)
		if summary.tokens.Total() > 0 || summary.thought > 0 {
			bgAcc.add(summary)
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
			Model:           cmp.Or(b.model, latestModel),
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
		Model:         latestModel,
		Turns:         turns,
		Background:    bg,
		Compactions:   compactions,
		ContextTokens: lastContext,
	}
}

func (r *SessionLedgerReader) sumChildTree(agyDir, rootID string, claimed map[string]bool) ledgerChildSummary {
	var total ledgerChildSummary
	if !IsSessionID(rootID) || claimed[rootID] {
		return total
	}
	ids := append([]string{rootID}, r.tree.DiscoverDescendantIDs(agyDir, rootID)...)
	for _, cid := range ids {
		if !IsSessionID(cid) || claimed[cid] {
			continue
		}
		claimed[cid] = true
		if s, ok := r.readChildSummary(agyDir, cid); ok {
			total.add(s)
		}
	}
	return total
}

func (r *SessionLedgerReader) readChildSummary(agyDir, sid string) (ledgerChildSummary, bool) {
	path := TranscriptPath(agyDir, sid)
	st := fsutil.StatFile(path)
	_, dbStat, walStat := statConvDBPair(agyDir, sid)
	r.mu.Lock()
	if !st.Exists || !st.Regular {
		delete(r.children, path)
		r.mu.Unlock()
		return ledgerChildSummary{}, false
	}
	if hit := r.children[path]; hit != nil && hit.stat == st && hit.dbStat == dbStat && hit.walStat == walStat {
		s := hit.summary
		r.mu.Unlock()
		return s, true
	}
	r.mu.Unlock()

	realStat, steps, err := readStepsWithStat(path)
	if err != nil {
		return ledgerChildSummary{}, false
	}
	summary, dbOK := summarizeChildLedger(r.tree.cache, agyDir, sid, steps)
	if !dbOK {
		return summary, true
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
	return summary, true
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
		rawCW5m := max(int64(0), st.CacheWrite5mTokens)
		rawCW1h := max(int64(0), st.CacheWrite1hTokens)
		rawCWTotal := max(int64(0), st.CacheWriteTokens)
		if rawCWTotal == 0 && (rawCW5m > 0 || rawCW1h > 0) {
			rawCWTotal = rawCW5m + rawCW1h
		}
		inTok, outTok, cacheRead, cacheWrite := NormalizeUsage(st.InputTokens, st.OutputTokens, st.CacheReadTokens, rawCWTotal, st.ThoughtTokens)
		thought := max(int64(0), st.ThoughtTokens)
		worker := isInternalWorkerModel(st.Model)
		model := st.Model
		if (worker || !realModelName(model)) && realModel != "" {
			model = realModel
		}
		if !worker && realModelName(st.Model) {
			realModel = st.Model
		}
		if inTok == 0 && outTok == 0 && cacheRead == 0 && cacheWrite == 0 && thought == 0 {
			continue
		}
		out.tokens = out.tokens.Add(usage.Tokens{
			Input:      inTok,
			Output:     outTok,
			CacheRead:  cacheRead,
			CacheWrite: cacheWrite,
		})
		out.thought += thought
		atMs := parseISOMillis(st.CreatedAt)
		if hasDB && dbStep.CreatedAtMs > 0 {
			atMs = dbStep.CreatedAtMs
		}
		billingModel := agyStepBillingModel(st.Model, model, worker)
		if usd, ok := agyStepCost(billingModel, inTok, cacheRead, rawCW5m, rawCW1h, cacheWrite, outTok, atMs); ok {
			out.cost += usd
			out.hasCost = true
		} else {
			out.costPartial = true
		}
	}
	return out, dbOK
}

// ForgetSession 从账本缓存中淘汰指定会话，供删除或重置会话时调用。
func (r *SessionLedgerReader) ForgetSession(agyDir, sessionID string) {
	if agyDir == "" || !IsSessionID(sessionID) {
		return
	}
	p := TranscriptPath(agyDir, sessionID)
	r.mu.Lock()
	delete(r.mains, p)
	delete(r.children, p)
	r.mu.Unlock()
}
