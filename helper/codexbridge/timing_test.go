package codexbridge

import (
	"bytes"
	"context"
	"encoding/json"
	"math"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/bridgekit"
	"github.com/dzshzx/Zeta/helper/bridgeproto"
	"github.com/dzshzx/Zeta/helper/usage"
)

func TestCodexBridgeStepTimingExcludesToolsAndCompaction(t *testing.T) {
	now := time.Unix(1700000000, 0)
	var out bytes.Buffer
	b := &bridge{
		Runtime: bridgekit.NewRuntime(context.Background(), &out),
	}
	b.SetNowFunc(func() time.Time { return now })
	b.initBus(&out)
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
	ts.timing.MarkRequestStart(now.UnixMilli())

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

	// 第 2 步：t+1300ms 吐首字（TTFT 1300ms），期间收到重复的上一步 tokenUsage 不得清空第 2 步待报 TTFT，t+2300ms 结算（1000ms 输出 120 tokens）
	now = now.Add(1300 * time.Millisecond)
	b.onTextDelta(json.RawMessage(`{"itemId":"a1","delta":"结果如下"}`), "text")
	b.onTokenUsageUpdated(json.RawMessage(`{"turnId":"turn-1","tokenUsage":{"modelContextWindow":200000,"last":{"inputTokens":1000,"outputTokens":80},"total":{"inputTokens":1000,"outputTokens":80}}}`))
	now = now.Add(1000 * time.Millisecond)
	b.onTokenUsageUpdated(json.RawMessage(`{"turnId":"turn-1","tokenUsage":{"modelContextWindow":200000,"last":{"inputTokens":1500,"outputTokens":120},"total":{"inputTokens":2500,"outputTokens":200}}}`))

	// 第 2 轮仅带 Total（Last == nil）时，应扣减跨轮累计 b.lastTotalOut（200），而非重复计入前序轮次
	t2 := &turnState{
		sid:    "thr-1",
		turnID: "turn-2",
		start:  now,
		usage:  usage.CodexUsage{TurnID: "turn-2", Model: "gpt-5.4"},
	}
	b.activeTurn = t2
	ts2 := b.newTurnStream()
	t2.stream = ts2
	b.curStream = ts2
	ts2.timing.MarkRequestStart(now.UnixMilli())
	now = now.Add(1000 * time.Millisecond)
	b.onTextDelta(json.RawMessage(`{"itemId":"a2","delta":"第二轮"}`), "text")
	now = now.Add(1000 * time.Millisecond)
	b.onTokenUsageUpdated(json.RawMessage(`{"turnId":"turn-2","tokenUsage":{"modelContextWindow":200000,"total":{"inputTokens":3000,"outputTokens":300}}}`))

	tracker := usage.New()
	tracker.SetExternalTiming(true)
	for _, line := range bytes.Split(bytes.TrimSpace(out.Bytes()), []byte("\n")) {
		f, _, err := bridgeproto.Decode(line)
		if err != nil {
			t.Fatalf("invalid bus frame: %v (%s)", err, string(line))
		}
		if f.Harness != bridgeproto.HarnessCodex || f.BusProtocol != bridgeproto.ProtocolVersion {
			t.Fatalf("unexpected header: %+v", f.Header)
		}
		tracker.Observe(line)
	}
	snap := tracker.Snapshot(nil)
	if len(snap.Turns) != 2 {
		t.Fatalf("turns = %d, want 2", len(snap.Turns))
	}
	// 第 1 轮 TTFT: (700 + 1300) / 2 = 1000ms，第 2 轮 TTFT: 1000ms -> 总均值 1000ms
	if snap.AvgTTFTMs == nil || *snap.AvgTTFTMs != 1000 {
		t.Fatalf("AvgTTFTMs = %v, want 1000", snap.AvgTTFTMs)
	}
	// 端到端 tok/s：第 2 轮 100 / (1.0+1.0)s = 50 tok/s；两轮总计 (80+120+100) / (1.7+2.3+2.0)s = 50 tok/s
	if t2tps := snap.Turns[1].TokensPerSecond(); t2tps == nil || math.Abs(*t2tps-50) > 0.01 {
		t.Fatalf("turn 2 TokensPerSecond = %v, want 50", t2tps)
	}
	if snap.TokensPerSecond == nil || math.Abs(*snap.TokensPerSecond-50) > 0.01 {
		t.Fatalf("TokensPerSecond = %v, want 50", snap.TokensPerSecond)
	}
	// Codex reasoningOutputTokens 应计入单轮与总思考 token
	if snap.Turns[0].ThoughtTokens != 30 || snap.TotalThoughtTokens != 30 {
		t.Fatalf("Codex ThoughtTokens = (turn0=%d total=%d), want (30, 30)", snap.Turns[0].ThoughtTokens, snap.TotalThoughtTokens)
	}
}

func TestCodexBridgeMultiStepTotalDeltaNotOverwrittenByLast(t *testing.T) {
	now := time.Unix(1700000000, 0)
	var out bytes.Buffer
	b := &bridge{Runtime: bridgekit.NewRuntime(context.Background(), &out)}
	b.SetNowFunc(func() time.Time { return now })
	b.initBus(&out)
	b.SetSessionID("thr-multi")
	tState := &turnState{
		sid:    "thr-multi",
		turnID: "turn-1",
		start:  now,
		usage:  usage.CodexUsage{TurnID: "turn-1", Model: "gpt-5.4"},
	}
	b.activeTurn = tState
	ts := b.newTurnStream()
	tState.stream = ts
	b.curStream = ts

	// 第 1 步（未推中间 tokenUsage）：t=0..2s
	ts.timing.MarkRequestStart(now.UnixMilli())
	now = now.Add(500 * time.Millisecond)
	b.onTextDelta(json.RawMessage(`{"itemId":"m1","delta":"步一"}`), "text")
	now = now.Add(1500 * time.Millisecond)
	b.onItemStarted(json.RawMessage(`{"item":{"type":"commandExecution","id":"c1","command":"ls","status":"inProgress"}}`))
	now = now.Add(5 * time.Second)
	b.onItemCompleted(json.RawMessage(`{"item":{"type":"commandExecution","id":"c1","command":"ls","status":"completed"}}`))

	// 第 2 步：t=0..2s，汇总通知 Total=200（两步之和），但 Last=60（仅第 2 步）
	now = now.Add(500 * time.Millisecond)
	b.onTextDelta(json.RawMessage(`{"itemId":"m2","delta":"步二"}`), "text")
	now = now.Add(1500 * time.Millisecond)
	b.onTokenUsageUpdated(json.RawMessage(`{"turnId":"turn-1","tokenUsage":{"modelContextWindow":200000,"last":{"inputTokens":1500,"outputTokens":60,"reasoningOutputTokens":20},"total":{"inputTokens":2500,"outputTokens":200,"reasoningOutputTokens":70}}}`))

	tracker := usage.New()
	tracker.SetExternalTiming(true)
	for _, line := range bytes.Split(bytes.TrimSpace(out.Bytes()), []byte("\n")) {
		tracker.Observe(line)
	}
	snap := tracker.Snapshot(nil)
	// 应按 Total 增量 200 / (2.0+2.0)s = 50 tok/s，而非被 Last=60 覆盖成 15 tok/s
	if snap.TokensPerSecond == nil || math.Abs(*snap.TokensPerSecond-50) > 0.01 {
		t.Fatalf("跨步合并 tok/s = %v, want 50", snap.TokensPerSecond)
	}
	if snap.TotalThoughtTokens != 70 {
		t.Fatalf("跨步 TotalThoughtTokens = %d, want 70", snap.TotalThoughtTokens)
	}
}
