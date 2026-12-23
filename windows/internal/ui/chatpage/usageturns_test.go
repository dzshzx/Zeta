package chatpage

import (
	"fmt"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/ui"
)

// 用量弹出框里有各轮明细（同手机版）：新的在上，一行「第 N 轮 · 用时」和费用（估的带 ≈，算不出是 —），下面一行 token 明细；
// 累计区展示缓存率，下面仅在部分轮次的费用未计入或未含更早的记录时给简短说明（不再额外解释 ≈ 估算）。
func TestUsagePopoverListsTurns(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.push(`"earlier":120,"usage":{"context_tokens":42000,"context_window":100000,"fraction":0.42,"level":"normal","incomplete":true,` +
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
	f.push(`"usage":{"context_tokens":40,"context_window":100,"fraction":0.4,"turns":[{"tokens":{"input":18,"output":22}}]}`)
	f.see(t, "40 / 100 · 40.0%", "输入 18 · 输出 22", locales.ComposerCompact())
	f.push(`"usage":{"context_tokens":40,"context_window":100,"fraction":0.4,"turns":[{"tokens":{"input":19,"output":21}}]}`)
	f.see(t, "输入 19 · 输出 21")
	f.notSee(t, "输入 18 · 输出 22")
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
		f.push(`"earlier":5,"usage":{"level":"normal","incomplete":true,"total":{}}`)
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
	f.see(t, "仅显示最近 50 轮，共 55 轮")
}

func TestUsagePopoverDecouplesIncompleteAndShowsInFlightAndBackground(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.push(`"earlier":120,"usage":{"level":"normal",` +
		`"turns":[{"number":56,"in_flight":true,"tokens":{"input":1000,"cache_read":4000,"output":200},"cost_usd":1.2,"cost_estimated":true}],` +
		`"background":{"tokens":{"input":500,"cache_read":2000,"output":50},"thought_tokens":30,"cost_usd":0.8,"cost_estimated":true},` +
		`"total":{"input":1500,"cache_read":6000,"output":250},"total_cost":2.0,"cost_estimated":true}`)
	f.click(t, "上下文用量")
	f.see(t, "第 56 轮 · 进行中", "≈$1.20", "协同与后台代理", "≈$0.8000")
	f.notSee(t, "未含更早的记录")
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
	track := box.Bounds.X + box.Bounds.W - widget.ScrollbarTrack
	if gap := track - (value.X + value.W); gap < 4 {
		t.Errorf("数字与滚动条之间只剩 %v，需要至少 4 DIP", gap)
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

	t.Run("发生缓存掉底时在对应轮次下展示归因", func(t *testing.T) {
		f := newChatFixture(t)
		f.newChat(t)
		f.push(`"usage":{"level":"normal",` +
			`"turns":[` +
			`{"tokens":{"input":2000,"cache_read":80000,"output":200}},` +
			`{"tokens":{"input":82000,"output":300},"cache_drop":{"reason":"idle_ttl","gap_sec":360}}` +
			`],"total":{"input":84000,"cache_read":80000,"output":500}}`)
		f.click(t, "上下文用量")
		f.see(t, "缓存掉底 · 空闲 6 分 00 秒，超过服务端保活期")
	})
}

// 新对话的输入框在窗口中间，浮层空间比整个窗口矮得多。展开后再缩放窗口，
// 系统按钮不能盖住套餐名，底部按钮必须留在浮层内，只有明细滚动。
func TestUsagePopoverFitsAroundComposer(t *testing.T) {
	f := newChatFixture(t)
	f.tt.SetScale(1.75)
	f.tt.SetTitleBar(uitest.WindowTitleBar)
	f.tt.Resize(1010, 980)
	f.answers["quota.get"] = `{"snapshot":{"subscription":"antigravity","plan":"Google AI Ultra","updatedAt":"2099-01-01T00:00:00Z",
		"windows":[
			{"label":"每周 · Gemini","used":0.66,"resetsAt":"2099-01-02T00:00:00Z"},
			{"label":"5 小时 · Gemini","used":0.12,"resetsAt":"2099-01-02T00:00:00Z"},
			{"label":"每周 · Claude / GPT","used":0.01,"resetsAt":"2099-01-02T00:00:00Z"},
			{"label":"5 小时 · Claude / GPT","used":0.02,"resetsAt":"2099-01-02T00:00:00Z"}],
		"extra":{"enabled":true,"balanceMinor":2200,"currency":"credits","decimalPlaces":0}}}`
	f.newChat(t)
	f.push(`"harness":"agy"`)
	f.click(t, "上下文用量")
	f.see(t, "Google AI Ultra")
	for _, height := range []float32{980, 660, 480, 860} {
		f.tt.Resize(1010, height)
		body, button := f.checkUsagePanel(t, height)
		if height == 980 {
			if refresh, ok := f.tt.Find("刷新"); !ok || refresh.Y+refresh.H > body.Y+body.H {
				t.Errorf("刷新按钮 %v 在滚动区 %v 初始位置显示不全", refresh, body)
			}
		}
		if height == 660 {
			// 在浮层的右边缘拖动滑块，验证滚动条实际可用的位置。
			x := body.X + body.W - widget.ScrollbarTrack/2
			f.tt.Drag(ui.Point{X: x, Y: body.Y + 12}, ui.Point{X: x, Y: body.Y + body.H - 4})
			if last, ok := f.tt.Find("首轮后显示"); !ok || last.Y < body.Y || last.Y+last.H > body.Y+body.H {
				t.Errorf("滚到底时上下文说明 %v 没有完整露在滚动区 %v 内", last, body)
			}
			if after, _ := f.tt.Find("压缩上下文"); after != button {
				t.Errorf("滚动后压缩按钮移动了：%v → %v", button, after)
			}
		}
	}
}

func (f *chatFixture) checkUsagePanel(t *testing.T, height float32) (body, button ui.Rect) {
	t.Helper()
	popups := f.itemsByRole(ui.RolePopup)
	if len(popups) != 1 {
		t.Fatalf("窗口高 %v，找不到用量浮层：%v", height, popups)
	}
	panel := popups[0].Bounds
	if panel.Y < uitest.WindowTitleBar.Bottom || panel.Y+panel.H > height {
		t.Errorf("窗口高 %v，浮层 %v 侵入标题栏或超出窗口", height, panel)
	}
	body, _ = f.tt.Find("用量")
	if gap := panel.X + panel.W - (body.X + body.W); gap < 0 || gap > 1.5 {
		t.Errorf("滚动区右侧应贴着浮层内沿，实际间距 %v", gap)
	}
	button, _ = f.tt.Find("压缩上下文")
	if body.Empty() || button.Empty() || body.Y < panel.Y || body.Y+body.H > button.Y || button.Y+button.H > panel.Y+panel.H {
		t.Errorf("窗口高 %v，滚动区 %v 和压缩按钮 %v 没有在浮层 %v 内排开", height, body, button, panel)
	}
	return body, button
}

func TestUsagePopoverClearsComposerAndStopButton(t *testing.T) {
	f := newChatFixture(t)
	f.tt.SetTitleBar(uitest.WindowTitleBar)
	f.newChat(t)
	f.replay("turn")
	f.push(`"process":true,"busy":true,` + manyTurnsUsage(12))
	f.click(t, "上下文用量：40%")

	popups := f.itemsByRole(ui.RolePopup)
	if len(popups) != 1 {
		t.Fatalf("找不到用量浮层：%v", popups)
	}
	panel := popups[0].Bounds
	input, ok1 := f.tt.Find(locales.ComposerMessage())
	stop, ok2 := f.tt.Find(locales.CommonStop())
	if !ok1 || !ok2 {
		t.Fatalf("缺少输入框或停止按钮：input=%v stop=%v", ok1, ok2)
	}
	if panel.Y+panel.H > input.Y {
		t.Errorf("用量浮层底沿 %.1f 侵入了输入框顶沿 %.1f（panel=%v input=%v）", panel.Y+panel.H, input.Y, panel, input)
	}
	if panel.Y+panel.H > stop.Y {
		t.Errorf("用量浮层底沿 %.1f 遮挡了停止按钮 %.1f（panel=%v stop=%v）", panel.Y+panel.H, stop.Y, panel, stop)
	}
}
