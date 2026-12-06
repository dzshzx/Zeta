package agybridge

import (
	"strings"
	"time"

	"github.com/dzshzx/Zeta/helper/agystore"
)

const defaultOutOfTurnIdleTimeout = 3 * time.Second

func (b *bridge) outOfTurnTimeout() time.Duration {
	if b.outOfTurnIdleTimeout > 0 {
		return b.outOfTurnIdleTimeout
	}
	return defaultOutOfTurnIdleTimeout
}

func (b *bridge) readSwarmSnapshot() *agystore.SwarmSnapshot {
	sid := b.SessionID()
	if b.agyDir == "" || !agystore.IsSessionID(sid) {
		return nil
	}
	if b.swarmReader == nil {
		b.swarmReader = agystore.NewSwarmReader(b.Now)
	}
	return b.swarmReader.Read(b.agyDir, sid)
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
	b.turnSeq++
	ts := b.newTurnStream(b.turnSeq)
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

// fillSwarmToolFromTranscript：agy 1.5.20 的 ACP 在 swarm/post_message/read_board/swarm_wait 完成时不带输出，
// 从协调者 transcript.jsonl 回填对应调用的输出文字。
func (b *bridge) fillSwarmToolFromTranscript(callID string, tr *trackedTool, u acpToolUpdate) {
	if toolResultText(tr, u.RawOutput) != "" {
		return
	}
	if out := agystore.FindToolOutput(b.agyDir, b.SessionID(), tr.name, callID, tr.rawInput); out != "" {
		tr.texts = []string{out}
	}
}
