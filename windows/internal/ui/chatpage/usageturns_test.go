package chatpage

import (
	"fmt"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
)

// 用量弹出框里有各轮明细（同手机版）：新的在上，一行「第 N 轮 · 用时」和费用（估的带 ≈，算不出是 —），下面一行 token 明细；
// 累计区展示缓存率，下面仅在部分轮次的费用未计入或未含更早的记录时给简短说明（不再额外解释 ≈ 估算）。
func TestUsagePopoverListsTurns(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.push(`"earlier":120,"usage":{"context_tokens":42000,"context_window":100000,"fraction":0.42,"level":"normal",` +
		`"turns":[` +
		`{"tokens":{"input":1234,"output":56,"cache_read":0,"cache_write":7000},"cost_usd":0.0123,"duration_ms":65000},` +
		`{"tokens":{"input":10,"output":2000,"cache_read":123456,"cache_write":0}},` +
		`{"tokens":{"input":5,"output":300,"cache_read":26618,"cache_write":0},"cost_usd":1.5,"cost_estimated":true,"duration_ms":3000}],` +
		`"total":{"input":1249,"output":2356,"cache_read":150074,"cache_write":7000},"total_cost":1.5123,"cost_partial":true,"cost_estimated":true}`)
	f.click(t, "上下文用量：42%")
	f.see(t, "本对话累计 · 3 轮", "缓存读取", "缓存率", "94.8%", "缓存写入", "费用", "各轮",
		"第 1 轮 · 1 分 05 秒", "$0.0123", "输入 1.2K · 缓存读 0 · 缓存写 7K · 输出 56",
		"第 2 轮", "—", "输入 10 · 缓存读 123K（100.0%） · 缓存写 0 · 输出 2K",
		"第 3 轮 · 3 秒", "≈$1.50", "输入 5 · 缓存读 26.6K（100.0%） · 缓存写 0 · 输出 300",
		"部分轮次的费用未计入 · 未含更早的记录")
	f.notSee(t, "按 API 标价", "价目表")
	// 新的在上
	newest, _ := f.tt.Find("第 3 轮 · 3 秒")
	oldest, _ := f.tt.Find("第 1 轮 · 1 分 05 秒")
	if newest.Y >= oldest.Y {
		t.Errorf("第 3 轮在 %v，第 1 轮在 %v：新的要在上", newest, oldest)
	}
}

func TestUsagePopoverUpdatesWhileOpen(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.push(`"usage":{"context_tokens":20,"context_window":100,"fraction":0.2}`)
	f.click(t, locales.ComposerContextPercent(20))
	f.see(t, "20 / 100 · 20.0%")
	f.push(`"usage":{"context_tokens":40,"context_window":100,"fraction":0.4}`)
	f.see(t, "40 / 100 · 40.0%", locales.ComposerCompact())
	if _, ok := f.tt.AccessNamed(locales.ComposerContextPercent(40)); !ok {
		t.Fatal("弹出框打开期间，底栏按钮也应显示最新用量")
	}
}

func TestUsagePopoverWithoutTurns(t *testing.T) {
	t.Run("空对话隐藏整节且无双分割线", func(t *testing.T) {
		f := newChatFixture(t)
		f.newChat(t)
		f.push(`"usage":{"level":"normal","total":{}}`)
		f.click(t, "上下文用量")
		f.see(t, "首轮后显示", "压缩上下文")
		// 输入区的提示语也包含「输入」，此处检查用量行的完整标题。
		if _, ok := f.tt.Find("输入"); ok {
			t.Error("首轮前不应有输入用量行")
		}
		f.notSee(t, "本对话累计", "缓存读取", "缓存率", "缓存写入", "输出", "费用", "各轮", "第 1 轮")
		noteRect, ok := f.tt.Find("首轮后显示")
		if !ok {
			t.Fatalf("没有上下文说明：%q", f.tt.Texts())
		}
		btn, ok := f.tt.AccessNamed("压缩上下文")
		if !ok {
			t.Fatalf("没有压缩上下文按钮：%q", f.tt.Texts())
		}
		img := f.tt.Image()
		x := int(noteRect.X + noteRect.W/2)
		yTop := int(noteRect.Y+noteRect.H) + 2
		yBot := int(btn.Bounds.Y) - 2
		bg := img.RGBAAt(x, yTop)
		bands := 0
		inLine := false
		for y := yTop; y <= yBot; y++ {
			if img.RGBAAt(x, y) != bg {
				if !inLine {
					bands++
					inLine = true
				}
			} else {
				inLine = false
			}
		}
		if bands != 1 {
			t.Errorf("上下文说明与压缩上下文按钮之间有 %d 条分隔线，期望恰好 1 条（y=%d..%d）", bands, yTop, yBot)
		}
	})

	t.Run("首轮进行中不显示0轮", func(t *testing.T) {
		f := newChatFixture(t)
		f.newChat(t)
		f.push(`"usage":{"level":"normal","total":{"input":1000,"output":200,"cache_read":9000}}`)
		f.click(t, "上下文用量")
		f.see(t, "本对话累计", "输入", "缓存读取", "缓存率", "90.0%", "输出")
		f.notSee(t, "0 轮", "缓存写入", "各轮", "第 1 轮")
	})

	t.Run("有未载入更早历史时保留累计说明", func(t *testing.T) {
		f := newChatFixture(t)
		f.newChat(t)
		f.push(`"earlier":5,"usage":{"level":"normal","total":{}}`)
		f.click(t, "上下文用量")
		f.see(t, "本对话累计", "未含更早的记录")
		f.notSee(t, "0 轮", "缓存读取", "缓存率", "缓存写入", "各轮")
	})

	t.Run("仅估算费用时不显示累计脚注", func(t *testing.T) {
		f := newChatFixture(t)
		f.newChat(t)
		f.push(`"usage":{"level":"normal","total":{"input":1000,"output":200},"total_cost":0.12,"cost_estimated":true}`)
		f.click(t, "上下文用量")
		f.see(t, "本对话累计", "费用", "≈$0.120")
		f.notSee(t, "部分轮次的费用未计入", "未含更早的记录", "估算")
	})
}

// 按整场对话是否产生缓存读/写动态隐藏恒为 0 的缓存项；无缓存中转全隐缓存列，0-token 轮次不渲染空行。
func TestUsagePopoverHidesUnusedCache(t *testing.T) {
	t.Run("仅读缓存时隐藏缓存写入并显示缓存率", func(t *testing.T) {
		f := newChatFixture(t)
		f.newChat(t)
		f.push(`"usage":{"level":"normal",` +
			`"turns":[{"tokens":{"input":2700,"output":500,"cache_read":97300,"cache_write":0}}],` +
			`"total":{"input":2700,"output":500,"cache_read":97300,"cache_write":0}}`)
		f.click(t, "上下文用量")
		f.see(t, "本对话累计 · 1 轮", "缓存读取", "缓存率", "97.3%", "输入 2.7K · 缓存读 97.3K（97.3%） · 输出 500")
		f.notSee(t, "缓存写入", "缓存写")
	})

	t.Run("无缓存中转全隐缓存列且0-token轮次不渲染明细", func(t *testing.T) {
		f := newChatFixture(t)
		f.newChat(t)
		f.push(`"usage":{"level":"normal",` +
			`"turns":[{"tokens":{"input":1200,"output":300}},{"tokens":{}}],` +
			`"total":{"input":1200,"output":300}}`)
		f.click(t, "上下文用量")
		f.see(t, "本对话累计 · 2 轮", "输入", "输出", "第 1 轮", "输入 1.2K · 输出 300", "第 2 轮")
		f.notSee(t, "缓存读取", "缓存率", "缓存写入", "缓存读", "缓存写", "输入 0")
	})
}

func TestUsageTurnsKeepsLatest(t *testing.T) {
	turns := make([]string, 55)
	for i := range turns {
		turns[i] = fmt.Sprintf(`{"tokens":{"input":%d,"output":0,"cache_read":0,"cache_write":0}}`, i+1)
	}
	f := newChatFixture(t)
	f.newChat(t)
	f.push(`"usage":{"level":"normal","total":{"input":1540},"turns":[` + strings.Join(turns, ",") + `]}`)
	f.click(t, "上下文用量")
	if !f.shows("第 55 轮") {
		t.Fatalf("没有最新的一轮：%q", f.tt.Texts())
	}
	if !f.shows("第 6 轮") {
		t.Errorf("没有第 6 轮：%q", f.tt.Texts())
	}
	if f.shows("第 5 轮") {
		t.Errorf("第 5 轮不在最近 50 轮里")
	}
}

func TestUsagePopoverLeavesRoomForScrollbar(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.push(`"usage":{"context_tokens":42000,"context_window":100000,"fraction":0.42,"level":"normal","total":{}}`)
	f.click(t, "上下文用量：42%")
	box, ok := f.tt.AccessNamed(locales.ComposerUsage())
	if !ok {
		t.Fatalf("没有用量的滚动区：%q", f.tt.Texts())
	}
	value, ok := f.tt.Find("42K / 100K · 42.0%")
	if !ok {
		t.Fatalf("没有上下文那一行：%q", f.tt.Texts())
	}
	if right, limit := value.X+value.W, box.Bounds.X+box.Bounds.W-widget.ScrollbarTrack; right > limit+0.5 {
		t.Errorf("数字右边到 %v，滚动条从 %v 起：会被挡住", right, limit)
	}
}

func TestUsagePopoverShowsTTFTAndOutputSpeed(t *testing.T) {
	t.Run("有首字延迟与输出速度时在累计与各轮分别展示", func(t *testing.T) {
		f := newChatFixture(t)
		f.newChat(t)
		f.push(`"usage":{"level":"normal","avg_ttft_ms":1200,"tokens_per_second":42.4,` +
			`"turns":[{"tokens":{"input":1000,"output":200},"duration_ms":6000,"ttft_ms":1200,"ttft_steps":1,"decode_ms":4717,"decode_tokens":200}],` +
			`"total":{"input":1000,"output":200}}`)
		f.click(t, "上下文用量")
		f.see(t, "首字延迟", "1.2 秒", "输出速度", "42 tok/s", "输入 1K · 输出 200 · 首字 1.2 秒 · 42 tok/s")
	})

	t.Run("历史旧记录无计时数据时隐藏首字延迟与输出速度", func(t *testing.T) {
		f := newChatFixture(t)
		f.newChat(t)
		f.push(`"usage":{"level":"normal",` +
			`"turns":[{"tokens":{"input":1000,"output":200},"duration_ms":6000}],` +
			`"total":{"input":1000,"output":200}}`)
		f.click(t, "上下文用量")
		f.see(t, "本对话累计 · 1 轮", "输入 1K · 输出 200")
		f.notSee(t, "首字延迟", "输出速度", "tok/s", "首字 ")
	})
}
