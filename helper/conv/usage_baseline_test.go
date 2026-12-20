package conv

import (
	"testing"

	"github.com/dzshzx/Zeta/helper/bridgeproto"
	"github.com/dzshzx/Zeta/helper/host"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/helper/usage"
)

func lastTurn(t *testing.T, c *Conversation) usage.Turn {
	t.Helper()
	v, _ := c.Call(func() (any, error) { return c.usageView(), nil })
	turns := v.(usage.Usage).Turns
	if len(turns) == 0 {
		t.Fatal("没有这一轮的用量")
	}
	return turns[len(turns)-1]
}

func TestAgyLiveUsageThoughtTokensAndWindowBaseline(t *testing.T) {
	h := newHarness(t)
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w", "harness": sessionproto.HarnessAgy})
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "分析一下"})
	c, l := h.conv(1, "a"), h.link(0)

	h.feed(c, l,
		initLineFor(bridgeproto.HarnessAgy, "s1"),
		busOut(bridgeproto.HarnessAgy, bridgeproto.UsageUpdateBody{
			ContextUsed:   12000,
			ContextWindow: 1000000,
			Model:         "gemini-4-neon",
			Timing:        &bridgeproto.StepTiming{TTFTMs: 180, DurationMs: 900, OutputTokens: 320, TokensPerSec: 355.5},
		}),
		busOut(bridgeproto.HarnessAgy, bridgeproto.TurnResultBody{
			Outcome:    bridgeproto.OutcomeCompleted,
			StopReason: bridgeproto.StopReasonEndTurn,
			DurationMs: 1200,
			Usage: &bridgeproto.TokenUsage{
				InputTokens:     12000,
				OutputTokens:    320,
				ThoughtTokens:   840,
				CacheReadTokens: 4000,
			},
			ModelUsage: map[string]bridgeproto.ModelUsageEntry{
				"gemini-4-neon": {
					InputTokens:     12000,
					OutputTokens:    320,
					ThoughtTokens:   840,
					CacheReadTokens: 4000,
					ContextWindow:   1000000,
				},
			},
		}),
	)

	v, _ := c.Call(func() (any, error) { return c.usageView(), nil })
	u := v.(usage.Usage)
	if u.ContextWindow == nil || *u.ContextWindow != 1000000 {
		t.Fatalf("上下文窗口基线不对：%+v", u.ContextWindow)
	}
	if u.ContextTokens == nil || *u.ContextTokens != 12000 {
		t.Fatalf("实时上下文占用不对：%+v", u.ContextTokens)
	}
	turn := lastTurn(t, c)
	if turn.Tokens.Input != 12000 || turn.Tokens.Output != 320 || turn.Tokens.CacheRead != 4000 || turn.ThoughtTokens != 840 {
		t.Fatalf("AGY 轮次用量与独立 ThoughtTokens 不对：%+v", turn)
	}
}

func TestCodexLiveUsageAndSettledTurnBaseline(t *testing.T) {
	h := newHarness(t)
	h.call(1, "conv.open", map[string]any{"conv": "a", "cwd": "/w", "harness": sessionproto.HarnessCodex})
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "第一轮"})
	c, l := h.conv(1, "a"), h.link(0)

	h.feed(c, l,
		initLineFor(bridgeproto.HarnessCodex, "s-codex"),
		busOutHdr(bridgeproto.Header{Harness: bridgeproto.HarnessCodex, TurnID: "turn-1"}, bridgeproto.UsageUpdateBody{
			Model:         "gpt-5-codex",
			ContextWindow: 258400,
			ContextUsed:   5000,
			LastUsage:     &bridgeproto.TokenUsage{InputTokens: 5000, OutputTokens: 200, CacheReadTokens: 1000},
			TotalUsage:    &bridgeproto.TokenUsage{InputTokens: 5000, OutputTokens: 200, CacheReadTokens: 1000},
		}),
		busOutHdr(bridgeproto.Header{Harness: bridgeproto.HarnessCodex, TurnID: "turn-1"}, bridgeproto.TurnResultBody{
			Outcome:    bridgeproto.OutcomeCompleted,
			StopReason: bridgeproto.StopReasonEndTurn,
			DurationMs: 800,
		}),
	)

	v, _ := c.Call(func() (any, error) { return c.usageView(), nil })
	u := v.(usage.Usage)
	if u.ContextWindow == nil || *u.ContextWindow != 258400 {
		t.Fatalf("Codex 窗口基线不对：%+v", u.ContextWindow)
	}
	t1 := lastTurn(t, c)
	if t1.Tokens.Input != 5000 || t1.Tokens.Output != 200 || t1.InFlight {
		t.Fatalf("Codex 第一轮结算用量不对：%+v", t1)
	}

	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "第二轮"})
	h.feed(c, l,
		initLineFor(bridgeproto.HarnessCodex, "s-codex"),
		busOutHdr(bridgeproto.Header{Harness: bridgeproto.HarnessCodex, TurnID: "turn-2"}, bridgeproto.UsageUpdateBody{
			Model:         "gpt-5-codex",
			ContextWindow: 258400,
			ContextUsed:   8200,
			LastUsage:     &bridgeproto.TokenUsage{InputTokens: 8200, OutputTokens: 350, CacheReadTokens: 3000},
			TotalUsage:    &bridgeproto.TokenUsage{InputTokens: 13200, OutputTokens: 550, CacheReadTokens: 4000},
		}),
		busOutHdr(bridgeproto.Header{Harness: bridgeproto.HarnessCodex, TurnID: "turn-2"}, bridgeproto.TurnResultBody{
			Outcome:    bridgeproto.OutcomeCompleted,
			StopReason: bridgeproto.StopReasonEndTurn,
			DurationMs: 600,
		}),
	)
	t2 := lastTurn(t, c)
	if t2.Tokens.Input != 8200 || t2.Tokens.Output != 350 || t2.InFlight {
		t.Fatalf("Codex 第二轮增量结算不对：%+v", t2)
	}
}

func TestReopenedConversationContinuesTheRunningProcess(t *testing.T) {
	h := newHarness(t)
	h.history = HistoryResult{}
	h.m.Adopt([]Hosted{{Key: "run", Session: "s1", Cwd: "/w", Lines: 2, Busy: true}})
	waitAttachCount(t, h, 1)
	h.call(1, "conv.open", map[string]any{"conv": "a", "session": "s1", "cwd": "/w"})
	c := h.conv(1, "a")
	l := linkOf(t, h, "run")
	l.emit(host.Attached{Key: "run", From: 3})
	h.feed(c, l, busOut(bridgeproto.HarnessAgy, bridgeproto.TurnResultBody{
		Outcome:    bridgeproto.OutcomeCompleted,
		StopReason: bridgeproto.StopReasonEndTurn,
		Usage:      &bridgeproto.TokenUsage{InputTokens: 15, OutputTokens: 6, ThoughtTokens: 4},
	}))
	if turn := lastTurn(t, c); turn.Tokens.Input != 15 || turn.Tokens.Output != 6 || turn.ThoughtTokens != 4 {
		t.Fatalf("接回后台进程的那一轮：%+v", turn)
	}
}
