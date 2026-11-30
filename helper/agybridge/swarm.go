package agybridge

import (
	"encoding/json"
	"strings"
	"time"

	"github.com/dzshzx/Zeta/helper/agystore"
)

const defaultOutOfTurnIdleTimeout = 3 * time.Second

func isSwarmTool(name string) bool {
	switch name {
	case "swarm", "post_message", "read_board", "swarm_wait":
		return true
	}
	return false
}

func (b *bridge) now() time.Time {
	if b.nowFunc != nil {
		return b.nowFunc()
	}
	return time.Now()
}

func (b *bridge) outOfTurnTimeout() time.Duration {
	if b.outOfTurnIdleTimeout > 0 {
		return b.outOfTurnIdleTimeout
	}
	return defaultOutOfTurnIdleTimeout
}

func (b *bridge) readSwarmSnapshot() *agystore.SwarmSnapshot {
	if b.agyDir == "" || !agystore.IsSessionID(b.sessionID) {
		return nil
	}
	if b.swarmReader == nil {
		b.swarmReader = agystore.NewSwarmReader(b.nowFunc)
	}
	return b.swarmReader.Read(b.agyDir, b.sessionID)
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
	if b.activeTurn == nil || b.activeTurn.q.clear || b.preemptedTurn != nil || b.pendingTurn != nil {
		return false
	}
	if b.sessionID == "" || b.hasQueuedClear() {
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
	ts := newTurnStream(b.turnSeq)
	ts.outOfTurn = true
	ts.startedAt = b.now()
	b.curStream = ts
	b.emit(b.withModeFields(map[string]any{
		"type":       "system",
		"subtype":    "init",
		"session_id": b.sessionID,
		"model":      b.currentModel,
	}))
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
	fire := func() {
		b.postToLoop(func() {
			b.onOutOfTurnIdle(ts, gen)
		})
	}
	if b.afterFunc != nil {
		b.outOfTurnStop = b.afterFunc(timeout, fire)
		return
	}
	timer := time.AfterFunc(timeout, fire)
	b.outOfTurnStop = timer.Stop
}

func (b *bridge) stopOutOfTurnTimerLocked() {
	if b.outOfTurnStop != nil {
		b.outOfTurnStop()
		b.outOfTurnStop = nil
	}
}

func (b *bridge) onOutOfTurnIdle(ts *turnStream, gen int) {
	if b.closing.Load() || b.curStream != ts || !ts.outOfTurn || ts.idleGen != gen {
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
	b.closeOpenBlock(ts)
	b.curStream = nil
	b.cancelPendingPrompts(stopReason == "cancelled")
	durMs := max(int64(0), b.now().Sub(ts.startedAt).Milliseconds())
	b.emitPromptResult(b.sessionID, acpPromptResult{StopReason: stopReason}, durMs)
}

// fillSwarmToolFromTranscript：agy 1.5.20 的 ACP 在 swarm/post_message/read_board/swarm_wait 完成时不带输出，
// 从协调者 transcript.jsonl 回填对应调用的输出文字。
func (b *bridge) fillSwarmToolFromTranscript(callID string, tr *trackedTool, u acpToolUpdate) {
	if toolResultText(tr, u.RawOutput) != "" {
		return
	}
	if b.agyDir == "" || !agystore.IsSessionID(b.sessionID) {
		return
	}
	if out := findSwarmToolOutput(b.agyDir, b.sessionID, tr.name, callID, tr.rawInput); out != "" {
		tr.texts = []string{out}
	}
}

type transcriptToolUse struct {
	id    string
	name  string
	input map[string]any
}

func findSwarmToolOutput(agyDir, sessionID, toolName, callID string, rawInput json.RawMessage) string {
	tl, err := agystore.ReadTimeline(agystore.TranscriptPath(agyDir, sessionID))
	if err != nil || tl == nil {
		return ""
	}
	uses, results := collectTranscriptTools(tl.Events, toolName)
	if callID != "" {
		if out := results[callID]; out != "" {
			return out
		}
	}
	wantInput := decodeJSONNumberMap(rawInput)
	var fallback string
	for i := len(uses) - 1; i >= 0; i-- {
		out := results[uses[i].id]
		if out == "" {
			continue
		}
		if fallback == "" {
			fallback = out
		}
		if len(wantInput) > 0 && toolInputMatches(wantInput, uses[i].input) {
			return out
		}
	}
	return fallback
}

func collectTranscriptTools(events []map[string]any, wantName string) ([]transcriptToolUse, map[string]string) {
	var uses []transcriptToolUse
	results := map[string]string{}
	for _, ev := range events {
		msg, _ := ev["message"].(map[string]any)
		blocks, _ := msg["content"].([]any)
		for _, rawBlk := range blocks {
			blk, _ := rawBlk.(map[string]any)
			switch blk["type"] {
			case "tool_use":
				name, _ := blk["name"].(string)
				id, _ := blk["id"].(string)
				if name == wantName && id != "" {
					in, _ := blk["input"].(map[string]any)
					uses = append(uses, transcriptToolUse{id: id, name: name, input: in})
				}
			case "tool_result":
				id, _ := blk["tool_use_id"].(string)
				content, _ := blk["content"].(string)
				if id != "" && content != "" {
					results[id] = content
				}
			}
		}
	}
	return uses, results
}

func decodeJSONNumberMap(raw json.RawMessage) map[string]any {
	if len(raw) == 0 {
		return nil
	}
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.UseNumber()
	var m map[string]any
	if dec.Decode(&m) != nil {
		return nil
	}
	return m
}

func toolInputMatches(want, got map[string]any) bool {
	if len(want) == 0 || len(got) == 0 {
		return false
	}
	for k, wv := range want {
		gv, ok := got[k]
		if !ok {
			return false
		}
		wb, err1 := json.Marshal(wv)
		gb, err2 := json.Marshal(gv)
		if err1 != nil || err2 != nil || string(wb) != string(gb) {
			return false
		}
	}
	return true
}
