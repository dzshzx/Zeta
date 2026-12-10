package chatpage

import (
	"image"
	"slices"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/ui"
)

// toolbarButtons 是输入栏底栏里名字在 names 里的控件，按 names 的次序；缺了哪个直接失败。
func (f *chatFixture) toolbarButtons(t *testing.T, names ...string) []ui.AccessInfo {
	t.Helper()
	all := f.tt.AccessAll()
	out := make([]ui.AccessInfo, 0, len(names))
	for _, name := range names {
		i := slices.IndexFunc(all, func(a ui.AccessInfo) bool { return a.Name == name && a.Role != ui.RoleText })
		if i < 0 {
			t.Fatalf("底栏没有 %q；全部：%q", name, f.tt.Texts())
		}
		out = append(out, all[i])
	}
	return out
}

// checkIconsOnly 核对底栏圆钮：都是 BarButtonSize 的方块（不被文字撑宽）、照手机版的次序从左往右排、悬停提示（读屏描述）与读屏名字
// 都是完整说明；圆钮里除了 glyphs（模型的元素符号、负载数字）不画字，旧胶囊上的那些字（hidden）界面上一处都不再有。
func (f *chatFixture) checkIconsOnly(t *testing.T, names, glyphs, hidden []string) {
	t.Helper()
	buttons := f.toolbarButtons(t, names...)
	for i, b := range buttons {
		if b.Bounds.W != widget.BarButtonSize || b.Bounds.H != widget.BarButtonSize {
			t.Errorf("%q 不是 %v 的圆钮：%v", b.Name, widget.BarButtonSize, b.Bounds)
		}
		if b.Description != b.Name {
			t.Errorf("%q 的悬停提示是 %q", b.Name, b.Description)
		}
		if i > 0 && b.Bounds.X <= buttons[i-1].Bounds.X {
			t.Errorf("%q 排在 %q 前面", b.Name, buttons[i-1].Name)
		}
		// 没悬停时完整说明只是读屏名字，不在圆钮上再写一遍
		if n := countText(f.tt.Texts(), b.Name); n != 1 {
			t.Errorf("%q 在界面上出现了 %d 次", b.Name, n)
		}
	}
	inside := func(r ui.Rect) string {
		cx, cy := r.X+r.W/2, r.Y+r.H/2
		for _, b := range buttons {
			if cx >= b.Bounds.X && cx < b.Bounds.X+b.Bounds.W && cy >= b.Bounds.Y && cy < b.Bounds.Y+b.Bounds.H {
				return b.Name
			}
		}
		return ""
	}
	for _, s := range f.tt.Texts() {
		r, _ := f.tt.Find(s)
		if b := inside(r); b != "" && s != b && !slices.Contains(glyphs, s) {
			t.Errorf("圆钮 %q 上写着 %q", b, s)
		}
	}
	for _, s := range hidden {
		if slices.Contains(f.tt.Texts(), s) {
			t.Errorf("界面上还写着 %q：%q", s, f.tt.Texts())
		}
	}
}

// 输入栏底栏全是只画图标的圆钮（同手机版）：新对话时有添加附件、权限、设备、命令行工具、模型、思考强度、用量，有了消息后设备、
// 工具收起，最后多一个写着 CPU 百分数的负载圆钮；当前值都在悬停提示和读屏名字里写全。
func TestComposerToolbarIconsOnly(t *testing.T) {
	f := newChatFixture(t)
	f.answers["system.cpu"] = `{"percent":93,"cores":8}`
	f.withHosts(t, "lab")
	f.hub.ListAll()
	f.newChat(t)
	f.checkIconsOnly(t, []string{
		locales.ComposerAddAttachment(),
		locales.ComposerPermissionMode("默认权限"),
		locales.EmptyChatHostLabel("box"),
		locales.ComposerHarness("Claude Code"),
		locales.ComposerModelDescription("默认"),
		locales.ComposerEffortDefault(),
		locales.ComposerContextUsage(),
	}, nil, []string{"默认权限", "默认", "思考：默认", "上下文"})

	f.replay("turn")
	f.tt.Frame()
	f.tt.Frame()
	tip := locales.HostLoadTip("box", 93, 8)
	f.checkIconsOnly(t, []string{
		locales.ComposerAddAttachment(),
		locales.ComposerPermissionMode("逐项确认"),
		locales.ComposerModelDescription("默认（claude-fake）"),
		locales.ComposerEffortApplied("中"),
		locales.ComposerContextPercent(0),
		tip,
	}, []string{"93"}, []string{"逐项确认", "默认（claude-fake）", "思考：默认（中）", "上下文 0%", "CPU 93%"})
	if f.shows(locales.ComposerHarness("Claude Code")) || f.shows(locales.EmptyChatHostLabel("box")) {
		t.Errorf("有了消息还能换设备或工具：%q", f.tt.Texts())
	}

	// 悬停在圆钮上一会儿，提示气泡里是完整说明
	model := f.toolbarButtons(t, locales.ComposerModelDescription("默认（claude-fake）"))[0]
	before := countText(f.tt.Texts(), model.Name)
	f.tt.Move(model.Bounds.X+model.Bounds.W/2, model.Bounds.Y+model.Bounds.H/2)
	f.tt.Advance(time.Second)
	f.tt.Frame()
	if got := countText(f.tt.Texts(), model.Name); got != before+1 {
		t.Fatalf("悬停后没有提示气泡 %q：%q", model.Name, f.tt.Texts())
	}
}

func countText(texts []string, s string) int {
	n := 0
	for _, t := range texts {
		if t == s {
			n++
		}
	}
	return n
}

// 负载圆钮里写百分数，满载写 99（两位放得下），确切的数在提示里；还没有数（读不了 CPU 计数）时不画。
func TestHostLoadDigits(t *testing.T) {
	f := newChatFixture(t)
	f.answers["system.cpu"] = `{"percent":100,"cores":4}`
	f.newChat(t)
	f.replay("turn")
	f.tt.Frame()
	f.tt.Frame()
	tip := locales.HostLoadTip("box", 100, 4)
	f.checkIconsOnly(t, []string{tip}, []string{"99"}, []string{"100"})
	if !slices.Contains(f.tt.Texts(), "99") {
		t.Fatalf("满载没写 99：%q", f.tt.Texts())
	}

	f.answers["system.cpu"] = `{"percent":null,"cores":4}`
	f.tt.Advance(hostLoadEvery)
	f.tt.Frame()
	f.tt.Frame()
	if f.tt.HasText("CPU") || slices.Contains(f.tt.Texts(), "99") {
		t.Fatalf("读不了 CPU 计数时还画着负载：%q", f.tt.Texts())
	}
}

// darkestLuma 是图里 r 那一块最暗的像素的亮度（0–255）：浅色主题里图标的墨色。
func darkestLuma(img *image.RGBA, r ui.Rect) int {
	darkest := 255
	for y := int(r.Y) + 1; y < int(r.Y+r.H)-1; y++ {
		for x := int(r.X) + 1; x < int(r.X+r.W)-1; x++ {
			p := img.RGBAAt(x, y)
			darkest = min(darkest, (299*int(p.R)+587*int(p.G)+114*int(p.B))/1000)
		}
	}
	return darkest
}

// 模型不能切换时（中转没有可用模型）按钮还在，但点不开、图标变灰；能切换时图标是正文色。
func TestComposerModelButtonGraysWhenLocked(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	open := f.toolbarButtons(t, locales.ComposerModelDescription("默认"))[0]
	if open.Disabled {
		t.Fatalf("能切换时模型按钮点不了：%+v", open)
	}
	ink := darkestLuma(f.tt.Image(), open.Bounds)

	f = newChatFixture(t)
	f.answers["config.models.read"] = `{"relay":"gw","models":[]}`
	f.newChat(t)
	locked := f.toolbarButtons(t, locales.ComposerModelDescription("默认"))[0]
	if !locked.Disabled {
		t.Fatalf("中转没有模型时模型按钮还能点：%+v", locked)
	}
	gray := darkestLuma(f.tt.Image(), locked.Bounds)
	if ink > 80 || gray < ink+60 {
		t.Fatalf("模型按钮不能切换时没变灰：能切换时最暗 %d，不能切换时最暗 %d", ink, gray)
	}
}

// 模型按钮按中枢的图标键画：Antigravity 的元素写符号，Orchestrator 的外框中间写它用的元素（同手机版 ModelIcon）。
func TestComposerModelButtonDrawsIconKey(t *testing.T) {
	f := agyChat(t, `{"on":false,"locked":false}`)
	name := locales.ComposerModelDescription("默认（gemini-4-neon）")
	f.checkIconsOnly(t, []string{name}, []string{"Ne"}, nil)
	if r, ok := f.tt.Find("Ne"); !ok || !f.within(t, r, name) {
		t.Fatalf("模型按钮上没写 Ne：%q", f.tt.Texts())
	}
	f.push(`"reported_model":"gemini-pro-orchestrator-carbon"`)
	name = locales.ComposerModelDescription("默认（gemini-pro-orchestrator-carbon）")
	f.checkIconsOnly(t, []string{name}, []string{"C"}, []string{"Ne"})
	if r, ok := f.tt.Find("C"); !ok || !f.within(t, r, name) {
		t.Fatalf("Orchestrator 外框中间没写 C：%q", f.tt.Texts())
	}
}

// within：r 的中心落在底栏名叫 name 的圆钮里。
func (f *chatFixture) within(t *testing.T, r ui.Rect, name string) bool {
	b := f.toolbarButtons(t, name)[0].Bounds
	cx, cy := r.X+r.W/2, r.Y+r.H/2
	return cx >= b.X && cx < b.X+b.W && cy >= b.Y && cy < b.Y+b.H
}
