package mobile

import (
	"testing"

	"github.com/dzshzx/Zeta/helper/usage"
)

func TestUsageViewTTFTAndSpeed(t *testing.T) {
	avgTTFT := int64(1200)
	tps := 42.4
	dur := int64(6000)
	u := usage.Usage{
		Total:           usage.Tokens{Input: 1000, Output: 200},
		AvgTTFTMs:       &avgTTFT,
		TokensPerSecond: &tps,
		Turns: []usage.Turn{
			{
				Tokens:     usage.Tokens{Input: 1000, Output: 200},
				DurationMs: &dur,
				StepTiming: usage.StepTiming{TTFTMs: 1200, TTFTSteps: 1, DecodeMs: 4717, DecodeTokens: 200},
			},
		},
	}

	zh := usageView(u, 0, true, "zh-Hans")
	if zh.TTFT != "1.2 秒" || zh.Speed != "42 tok/s" {
		t.Fatalf("zh usageView = (ttft=%q, speed=%q), want (1.2 秒, 42 tok/s)", zh.TTFT, zh.Speed)
	}
	if len(zh.Turns) != 1 || zh.Turns[0].Detail != "输入 1K · 输出 200 · 首字 1.2 秒 · 42 tok/s" {
		t.Fatalf("zh turn detail = %+v", zh.Turns)
	}
	if zh.Turns[0].TTFT != "1.2 秒" || zh.Turns[0].Speed != "42 tok/s" {
		t.Fatalf("zh turn timing = (ttft=%q, speed=%q), want (1.2 秒, 42 tok/s)", zh.Turns[0].TTFT, zh.Turns[0].Speed)
	}

	en := usageView(u, 0, true, "en")
	if en.TTFT != "1.2 s" || en.Speed != "42 tok/s" {
		t.Fatalf("en usageView = (ttft=%q, speed=%q), want (1.2 s, 42 tok/s)", en.TTFT, en.Speed)
	}
	if len(en.Turns) != 1 || en.Turns[0].Detail != "In 1K · Out 200 · TTFT 1.2 s · 42 tok/s" {
		t.Fatalf("en turn detail = %+v", en.Turns)
	}
	if en.Turns[0].TTFT != "1.2 s" || en.Turns[0].Speed != "42 tok/s" {
		t.Fatalf("en turn timing = (ttft=%q, speed=%q), want (1.2 s, 42 tok/s)", en.Turns[0].TTFT, en.Turns[0].Speed)
	}

	plain := usageView(usage.Usage{
		Total: usage.Tokens{Input: 100, Output: 50},
		Turns: []usage.Turn{{Tokens: usage.Tokens{Input: 100, Output: 50}}},
	}, 0, true, "zh-Hans")
	if plain.TTFT != "" || plain.Speed != "" || plain.Turns[0].TTFT != "" || plain.Turns[0].Speed != "" {
		t.Fatalf("无计时数据时应隐藏 ttft 和 speed，实际 (%q, %q) turn=(%q, %q)", plain.TTFT, plain.Speed, plain.Turns[0].TTFT, plain.Turns[0].Speed)
	}
}
