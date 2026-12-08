package agybridge

import (
	"os"
	"slices"
	"strings"
	"time"

	"github.com/dzshzx/Zeta/helper/agystore"
)

const (
	defaultOutOfTurnIdleTimeout = 3 * time.Second
	swarmOutputLookupTries      = 5
	swarmOutputRecheckDelay     = 50 * time.Millisecond
	swarmOutputAwaitingMax      = 32
)

func (b *bridge) outOfTurnTimeout() time.Duration {
	if b.outOfTurnIdleTimeout > 0 {
		return b.outOfTurnIdleTimeout
	}
	return defaultOutOfTurnIdleTimeout
}

func (b *bridge) initReaders() {
	b.readersOnce.Do(func() {
		if b.sharedCache == nil {
			b.sharedCache = agystore.NewSharedCache()
		}
		if b.swarmReader == nil {
			b.swarmReader = agystore.NewSwarmReaderWithCache(b.sharedCache, b.Now)
		}
		if b.agentTreeReader == nil {
			b.agentTreeReader = agystore.NewAgentTreeReader(b.sharedCache, b.Now)
		}
	})
}

func (b *bridge) getSwarmReader() *agystore.SwarmReader {
	b.initReaders()
	return b.swarmReader
}

func (b *bridge) getAgentTreeReader() *agystore.AgentTreeReader {
	b.initReaders()
	return b.agentTreeReader
}

func (b *bridge) readSwarmSnapshot() *agystore.SwarmSnapshot {
	sid := b.SessionID()
	if b.agyDir == "" || !agystore.IsSessionID(sid) {
		return nil
	}
	return b.getSwarmReader().Read(b.agyDir, sid)
}

func (b *bridge) resolveSwarmMemberLabel(agentID string) string {
	snap := b.readSwarmSnapshot()
	if snap == nil {
		return ""
	}
	if m, ok := snap.MemberByConversationID(agentID); ok {
		return strings.TrimSpace(m.Name)
	}
	return ""
}

func (b *bridge) hasActiveSwarm() bool {
	if b.curStream != nil && b.curStream.usedSwarm {
		return true
	}
	snap := b.readSwarmSnapshot()
	return snap != nil && snap.WorkingCount > 0
}

// canPreemptActiveTurn 判断当前是否允许并发发送新的 session/prompt 抢占挂起的前一轮：
// 仅在存在活跃 swarm、协调者正停在等待成员阶段、且当前没有尚未完成的抢占交接或待执行 /clear 时为真。
func (b *bridge) canPreemptActiveTurn() bool {
	if b.activeTurn == nil || b.activeTurn.q.Clear || b.preemptedTurn != nil || b.pendingTurn != nil {
		return false
	}
	if b.SessionID() == "" || b.queue.HasClear() {
		return false
	}
	ts := b.curStream
	if ts == nil || ts.outOfTurn || ts != b.activeTurn.stream {
		return false
	}
	return ts.isCoordinatorWaiting() && b.hasActiveSwarm()
}

// startOutOfTurnStreamLocked 在没有进行中 session/prompt 时收到协调者推送事件，
// 自动开启一段轮外流，让上层进入忙碌流式展示状态，并武装无活动收尾定时器。
func (b *bridge) startOutOfTurnStreamLocked() *turnStream {
	ts := b.newTurnStream()
	ts.outOfTurn = true
	ts.startedAt = b.Now()
	b.curStream = ts
	b.emitSystemInitLocked(b.SessionID(), b.currentModel)
	return ts
}

func (b *bridge) touchOutOfTurnLocked() {
	ts := b.curStream
	if ts == nil || !ts.outOfTurn {
		return
	}
	b.stopOutOfTurnTimerLocked()
	ts.idleGen++
	gen := ts.idleGen
	timeout := b.outOfTurnTimeout()
	b.outOfTurnStop = b.afterOnLoop(timerOutOfTurnIdle, timeout, func() { b.onOutOfTurnIdle(ts, gen) })
}

func (b *bridge) stopOutOfTurnTimerLocked() {
	if b.outOfTurnStop != nil {
		b.outOfTurnStop()
		b.outOfTurnStop = nil
	}
}

func (b *bridge) onOutOfTurnIdle(ts *turnStream, gen int) {
	if b.Closing.Load() || b.curStream != ts || !ts.outOfTurn || ts.idleGen != gen {
		return
	}
	if ts.hasRunningTool() || b.hasCoordinatorPendingPrompt() {
		return
	}
	b.finishOutOfTurnLocked("end_turn")
}

func (b *bridge) finishOutOfTurnLocked(stopReason string) {
	ts := b.curStream
	if ts == nil || !ts.outOfTurn {
		return
	}
	b.stopOutOfTurnTimerLocked()
	ts.CloseOpenBlock()
	b.curStream = nil
	b.cancelPendingPrompts(stopReason == "cancelled")
	durMs := max(int64(0), b.Now().Sub(ts.startedAt).Milliseconds())
	b.emitPromptResult(b.SessionID(), acpPromptResult{StopReason: stopReason}, durMs)
}

type awaitingSwarmTool struct {
	callID string
	tr     *trackedTool
}

type transcriptFileStat struct {
	exists  bool
	size    int64
	mtimeNs int64
}

func statTranscriptFile(path string) transcriptFileStat {
	fi, err := os.Stat(path)
	if err != nil {
		return transcriptFileStat{}
	}
	return transcriptFileStat{exists: true, size: fi.Size(), mtimeNs: fi.ModTime().UnixNano()}
}

// swarmOutputBackfill 记着哪些协同工具完成时输出还没写入磁盘，与已认领过的步骤下标，
// 在记录写入文件后延迟补查并重发 tool_result，同时避开历史同名调用与重复扫尾窗。
type swarmOutputBackfill struct {
	minStep     int
	claimed     map[int]bool
	awaiting    []awaitingSwarmTool
	rechecks    int
	lastStat    transcriptFileStat
	hasLastStat bool
	stopRecheck func() bool
}

func (s *swarmOutputBackfill) baseline(minStep int) {
	s.reset()
	s.minStep = minStep
}

func (s *swarmOutputBackfill) reset() {
	s.stopWaiting()
	*s = swarmOutputBackfill{}
}

func (s *swarmOutputBackfill) stopWaiting() {
	if s.stopRecheck != nil {
		s.stopRecheck()
	}
	s.awaiting, s.rechecks, s.stopRecheck, s.hasLastStat = nil, 0, nil, false
}

func (s *swarmOutputBackfill) claimStep(stepIdx int) {
	if stepIdx < 0 {
		return
	}
	if s.claimed == nil {
		s.claimed = map[int]bool{}
	}
	s.claimed[stepIdx] = true
}

func (s *swarmOutputBackfill) await(callID string, tr *trackedTool) {
	for _, a := range s.awaiting {
		if a.callID == callID {
			return
		}
	}
	if len(s.awaiting) >= swarmOutputAwaitingMax {
		s.awaiting = slices.Delete(s.awaiting, 0, len(s.awaiting)-swarmOutputAwaitingMax+1)
	}
	s.awaiting = append(s.awaiting, awaitingSwarmTool{callID: callID, tr: tr})
}

// fillSwarmToolFromTranscript：agy 的 ACP 在 swarm/post_message/read_board/swarm_wait 完成时不带输出，
// 且完成通知可能比记录写入文件早几毫秒；若此刻还没写进记录，先记入等待队列并延迟复查补全。
func (b *bridge) fillSwarmToolFromTranscript(callID string, tr *trackedTool, u acpToolUpdate) {
	if toolResultText(tr, u.RawOutput) != "" {
		return
	}
	sid := b.SessionID()
	if b.agyDir == "" || !agystore.IsSessionID(sid) {
		return
	}
	s := &b.swarmOutputs
	stBefore := statTranscriptFile(agystore.TranscriptPath(b.agyDir, sid))
	if out, stepIdx, ok := agystore.FindToolOutputAfter(b.agyDir, sid, tr.name, callID, tr.rawInput, s.minStep, s.claimed); ok {
		s.claimStep(stepIdx)
		tr.texts = []string{out}
		return
	}
	s.await(callID, tr)
	s.lastStat = stBefore
	s.hasLastStat = true
	s.rechecks = swarmOutputLookupTries
	b.scheduleSwarmOutputRecheck()
}

func (b *bridge) claimSwarmOutputs(force bool) {
	s := &b.swarmOutputs
	if len(s.awaiting) == 0 {
		return
	}
	sid := b.SessionID()
	if b.agyDir == "" || !agystore.IsSessionID(sid) {
		return
	}
	st := statTranscriptFile(agystore.TranscriptPath(b.agyDir, sid))
	if !force && s.hasLastStat && st == s.lastStat {
		return
	}
	tail := agystore.ReadToolOutputTail(b.agyDir, sid)
	kept := s.awaiting[:0]
	for _, a := range s.awaiting {
		out, stepIdx, ok := tail.FindAfter(a.tr.name, a.callID, a.tr.rawInput, s.minStep, s.claimed)
		if !ok {
			kept = append(kept, a)
			continue
		}
		s.claimStep(stepIdx)
		a.tr.texts = []string{out}
		if a.tr.done {
			b.emitToolResult(a.callID, a.tr)
		}
	}
	s.awaiting = kept
	if len(s.awaiting) == 0 {
		s.stopWaiting()
		return
	}
	s.lastStat = st
	s.hasLastStat = true
}

func (b *bridge) scheduleSwarmOutputRecheck() {
	s := &b.swarmOutputs
	if s.stopRecheck != nil || s.rechecks <= 0 || len(s.awaiting) == 0 {
		return
	}
	s.stopRecheck = b.afterOnLoop(timerSwarmOutputRecheck, swarmOutputRecheckDelay, b.onSwarmOutputRecheck)
}

func (b *bridge) onSwarmOutputRecheck() {
	s := &b.swarmOutputs
	if s.stopRecheck == nil || b.Closing.Load() {
		return
	}
	s.stopRecheck = nil
	s.rechecks--
	b.claimSwarmOutputs(false)
	if len(s.awaiting) > 0 {
		b.scheduleSwarmOutputRecheck()
	}
}

func (b *bridge) settleSwarmOutputs() {
	b.claimSwarmOutputs(true)
	b.swarmOutputs.stopWaiting()
}
