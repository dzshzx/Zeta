package codexbridge

import (
	"bytes"
	"context"
	"encoding/json"
	"math"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/bridgekit"
	"github.com/dzshzx/Zeta/helper/usage"
)

func TestCodexBridgeStepTimingExcludesToolsAndCompaction(t *testing.T) {
	now := time.Unix(1700000000, 0)
	var out bytes.Buffer
	b := &bridge{
		Runtime: bridgekit.NewRuntime(context.Background(), &out),
	}
	b.SetNowFunc(func() time.Time { return now })
	b.SetSessionID("thr-1")
	tState := &turnState{
		sid:    "thr-1",
		turnID: "turn-1",
		start:  now,
		usage:  usage.CodexUsage{TurnID: "turn-1", Model: "gpt-5.4"},
	}
	b.activeTurn = tState
	ts := b.newTurnStream()
	tState.stream = ts
	b.curStream = ts

	// 第 1 步：t=0 发起请求；t+700ms 首个 reasoning delta（TTFT 700ms）；t+1700ms 发起两个并行工具，随后上报 usage（80 tokens / 1000ms = 80 tok/s）
	ts.timing.markRequestStart(now.UnixMilli())

	now = now.Add(700 * time.Millisecond)
	b.onTextDelta(json.RawMessage(`{"itemId":"r1","delta":"思考"}`), "thinking")

	now = now.Add(1000 * time.Millisecond)
	b.onItemStarted(json.RawMessage(`{"item":{"type":"commandExecution","id":"c1","command":"ls","status":"inProgress"}}`))
	b.onItemStarted(json.RawMessage(`{"item":{"type":"commandExecution","id":"c2","command":"pwd","status":"inProgress"}}`))

	// 即使 tokenUsage 晚 500ms 到达（工具已开始跑），decodeMs 仍锁定在工具开始前（1000ms）
	now = now.Add(500 * time.Millisecond)
	b.onTokenUsageUpdated(json.RawMessage(`{"turnId":"turn-1","tokenUsage":{"modelContextWindow":200000,"last":{"inputTokens":1000,"outputTokens":80,"reasoningOutputTokens":30},"total":{"inputTokens":1000,"outputTokens":80,"reasoningOutputTokens":30}}}`))

	// 工具 c1 在 3s 后完成，但 c2 还在跑，不应开始下一步 TTFT 计时
	now = now.Add(3 * time.Second)
	b.onItemCompleted(json.RawMessage(`{"item":{"type":"commandExecution","id":"c1","command":"ls","status":"completed","aggregatedOutput":"ok"}}`))
	// 工具 c2 再过 4s 完成，此时全部工具完成，记下第 2 步 reqStart
	now = now.Add(4 * time.Second)
	b.onItemCompleted(json.RawMessage(`{"item":{"type":"commandExecution","id":"c2","command":"pwd","status":"completed","aggregatedOutput":"/tmp"}}`))

	// 第 2 步：t+1300ms 吐首字（TTFT 1300ms），t+2300ms 结束（1000ms 输出 120 tokens -> 120 tok/s）
	now = now.Add(1300 * time.Millisecond)
	b.onTextDelta(json.RawMessage(`{"itemId":"a1","delta":"结果如下"}`), "text")
	now = now.Add(1000 * time.Millisecond)
	b.onTokenUsageUpdated(json.RawMessage(`{"turnId":"turn-1","tokenUsage":{"modelContextWindow":200000,"last":{"inputTokens":1500,"outputTokens":120},"total":{"inputTokens":2500,"outputTokens":200}}}`))

	tracker := usage.New()
	tracker.SetExternalTiming(true)
	for _, line := range bytes.Split(bytes.TrimSpace(out.Bytes()), []byte("\n")) {
		tracker.Observe(line)
	}
	snap := tracker.Snapshot(nil)
	if len(snap.Turns) != 1 {
		t.Fatalf("turns = %d, want 1", len(snap.Turns))
	}
	// TTFT: (700 + 1300) / 2 = 1000ms
	if snap.AvgTTFTMs == nil || *snap.AvgTTFTMs != 1000 {
		t.Fatalf("AvgTTFTMs = %v, want 1000", snap.AvgTTFTMs)
	}
	// tok/s: (80 + 120) / (1.0s + 1.0s) = 100 tok/s
	if snap.TokensPerSecond == nil || math.Abs(*snap.TokensPerSecond-100) > 0.01 {
		t.Fatalf("TokensPerSecond = %v, want 100", snap.TokensPerSecond)
	}
}
