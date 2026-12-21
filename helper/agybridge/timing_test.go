package agybridge

import (
	"bytes"
	"encoding/json"
	"math"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/usage"
)

func TestAgyBridgeStepTimingPerStepUsageUpdateAndFallback(t *testing.T) {
	now := time.Unix(1700000000, 0)
	var out, acp bytes.Buffer
	b := newTestBridge(&out, &acp)
	b.SetNowFunc(func() time.Time { return now })
	b.SetSessionID("s-1")
	b.currentModel = "gemini-4-pro"

	ts := b.newTurnStream()
	b.curStream = ts

	// 第 1 步：t=0 发起请求；t+600ms 首个 thought chunk（TTFT 600ms）；t+1600ms 调工具；t+1650ms 收到 usage_update 带 turnUsage（100 output -> 100 tok/s）
	ts.timing.MarkRequestStart(now.UnixMilli())
	now = now.Add(600 * time.Millisecond)
	b.onTextOrThoughtChunk(json.RawMessage(`{"content":{"type":"text","text":"思考"}}`), "thinking")
	now = now.Add(1000 * time.Millisecond)
	b.onToolUpdate(json.RawMessage(`{"toolCallId":"tc-1","title":"read_file","status":"in_progress"}`))
	now = now.Add(50 * time.Millisecond)
	b.onUsageUpdate(json.RawMessage(`{"used":12000,"size":1000000,"_meta":{"antigravity":{"turnUsage":{"inputTokens":2000,"outputTokens":100,"cachedReadTokens":10000,"thoughtTokens":80}}}}`))

	// 工具执行 5 秒后完成 -> 第 2 步起点
	now = now.Add(5 * time.Second)
	b.onToolUpdate(json.RawMessage(`{"toolCallId":"tc-1","title":"read_file","status":"completed"}`))

	// 第 2 步：t+1400ms 吐首字（TTFT 1400ms），t+3400ms 轮末 session/prompt 结算总计 200 output（未走 usage_update 的残余 100 output / 2000ms = 50 tok/s）
	now = now.Add(1400 * time.Millisecond)
	b.onTextOrThoughtChunk(json.RawMessage(`{"content":{"type":"text","text":"答复"}}`), "text")
	now = now.Add(2000 * time.Millisecond)
	b.emitPromptResultWithTiming("s-1", acpPromptResult{
		StopReason: "end_turn",
		Usage:      &acpUsage{InputTokens: 3000, OutputTokens: 200, CachedReadTokens: 15000, ThoughtTokens: 80},
	}, 10050, "", ts)

	tracker := usage.New()
	tracker.SetExternalTiming(true)
	for _, line := range bytes.Split(bytes.TrimSpace(out.Bytes()), []byte("\n")) {
		tracker.Observe(line)
	}
	snap := tracker.Snapshot(nil)
	if len(snap.Turns) != 1 {
		t.Fatalf("turns = %d, want 1", len(snap.Turns))
	}
	// TTFT: (600 + 1400) / 2 = 1000ms
	if snap.AvgTTFTMs == nil || *snap.AvgTTFTMs != 1000 {
		t.Fatalf("AvgTTFTMs = %v, want 1000", snap.AvgTTFTMs)
	}
	// 端到端 tok/s: (100 + 100) / ((0.6+1.0)s + (1.4+2.0)s) = 200 / 5.0s = 40.0 tok/s（含 TTFT，不含 5s 工具耗时）
	if snap.TokensPerSecond == nil || math.Abs(*snap.TokensPerSecond-40.0) > 0.01 {
		t.Fatalf("TokensPerSecond = %v, want 40.0", snap.TokensPerSecond)
	}
}

func TestAgyBridgeSilentBufferedToolCallE2E(t *testing.T) {
	now := time.Unix(1700000000, 0)
	var out, acp bytes.Buffer
	b := newTestBridge(&out, &acp)
	b.SetNowFunc(func() time.Time { return now })
	b.SetSessionID("s-silent")
	b.currentModel = "gemini-4-neon"

	ts := b.newTurnStream()
	b.curStream = ts
	// 模拟整块缓冲 tool call：发请求后 15s 才一次性收到工具调用，无文本/思考流片，输出 1500 tokens -> 100 tok/s（不飙千级）
	ts.timing.MarkRequestStart(now.UnixMilli())
	now = now.Add(15 * time.Second)
	b.onToolUpdate(json.RawMessage(`{"toolCallId":"tc-edit","title":"edit_file","status":"in_progress"}`))
	now = now.Add(50 * time.Millisecond)
	b.onUsageUpdate(json.RawMessage(`{"used":20000,"size":1000000,"_meta":{"antigravity":{"turnUsage":{"inputTokens":2000,"outputTokens":1500,"cachedReadTokens":18000,"thoughtTokens":40}}}}`))
	b.emitPromptResultWithTiming("s-silent", acpPromptResult{
		StopReason: "end_turn",
		Usage:      &acpUsage{InputTokens: 2000, OutputTokens: 1500, CachedReadTokens: 18000, ThoughtTokens: 40},
	}, 15050, "", ts)

	tracker := usage.New()
	tracker.SetExternalTiming(true)
	for _, line := range bytes.Split(bytes.TrimSpace(out.Bytes()), []byte("\n")) {
		tracker.Observe(line)
	}
	snap := tracker.Snapshot(nil)
	if snap.TokensPerSecond == nil || math.Abs(*snap.TokensPerSecond-100.0) > 0.01 {
		t.Fatalf("整块工具调用端到端 tok/s = %v, want 100.0", snap.TokensPerSecond)
	}
}

func TestAgyBridgeOutOfTurnSkipsInitialTTFT(t *testing.T) {
	now := time.Unix(1700000000, 0)
	var out, acp bytes.Buffer
	b := newTestBridge(&out, &acp)
	b.SetNowFunc(func() time.Time { return now })
	b.SetSessionID("s-oot")
	b.currentModel = "gemini-4-pro"

	b.startOutOfTurnStreamLocked()
	now = now.Add(2 * time.Second)
	b.onTextOrThoughtChunk(json.RawMessage(`{"content":{"type":"text","text":"后台消息"}}`), "text")
	now = now.Add(1 * time.Second)
	b.onTextOrThoughtChunk(json.RawMessage(`{"content":{"type":"text","text":"到了"}}`), "text")
	// 模拟末尾无 usage_update 而是 3 秒空闲超时触发收尾，3 秒空闲等待不得计入解码耗时
	b.curStream.turnUsage = &acpUsage{InputTokens: 1000, OutputTokens: 45}
	now = now.Add(3 * time.Second)
	b.onOutOfTurnIdle(b.curStream, b.curStream.idleGen)

	tracker := usage.New()
	tracker.SetExternalTiming(true)
	for _, line := range bytes.Split(bytes.TrimSpace(out.Bytes()), []byte("\n")) {
		tracker.Observe(line)
	}
	snap := tracker.Snapshot(nil)
	if snap.AvgTTFTMs != nil {
		t.Fatalf("轮外唤醒首步不应伪造 TTFT，实际 %v", *snap.AvgTTFTMs)
	}
	if snap.TokensPerSecond == nil || math.Abs(*snap.TokensPerSecond-45) > 0.01 {
		t.Fatalf("轮外唤醒 decode 速度 = %v, want 45（不应计入 3 秒空闲等待）", snap.TokensPerSecond)
	}
}
