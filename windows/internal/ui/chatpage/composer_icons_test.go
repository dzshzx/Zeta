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

func (f *chatFixture) checkHoverTip(t *testing.T, b ui.AccessInfo) {
	t.Helper()
	f.tt.MoveTo(ui.Point{})
	f.tt.Frame()
	before := countText(f.tt.Texts(), b.Name)
	f.tt.MoveTo(b.Bounds.Center())
	f.tt.Advance(time.Second)
	f.tt.Frame()
	if got := countText(f.tt.Texts(), b.Name); got != before+1 {
		t.Errorf("悬停 %q 后没有提示气泡：%q", b.Name, f.tt.Texts())
	}
	f.tt.MoveTo(ui.Point{})
	f.tt.Frame()
}

func (f *chatFixture) checkIconsOnly(t *testing.T, names, glyphs, hidden []string) {
	t.Helper()
	buttons := f.toolbarButtons(t, names...)
	for i, b := range buttons {
		if b.Bounds.W != widget.BarButtonSize || b.Bounds.H != widget.BarButtonSize {
			t.Errorf("%q 不是 %v 的圆钮：%v", b.Name, widget.BarButtonSize, b.Bounds)
		}
		// Tooltip 与读屏名字相同时 mygo 在构建无障碍树时会省略 Description，避免读屏重复朗读。
		if b.Description != "" {
			t.Errorf("%q 的读屏描述应省略重复提示，实际是 %q", b.Name, b.Description)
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
	for _, b := range buttons {
		f.checkHoverTip(t, b)
	}
}

func TestComposerLabelsFollowChatWidth(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.replay("turn")
	const name = "project-specific-long-model-name-with-a-version"
	f.push(`"reported_model":"` + name + `"`)
	check := func(showMode, showModel bool) {
		t.Helper()
		buttons := f.toolbarButtons(t, locales.ComposerPermissionMode("逐项确认"), locales.ComposerModelDescription(name), locales.ComposerSend())
		for i, shown := range []bool{showMode, showModel} {
			b := buttons[i]
			value := []string{"逐项确认", name}[i]
			if b.Description != "" || (b.Bounds.W > widget.BarButtonSize) != shown {
				t.Errorf("按钮 %q 的名称显示状态应为 %v，实际 %+v", value, shown, b)
			}
			r, ok := f.tt.Find(value)
			if ok != shown || ok && !f.within(t, r, b.Name) {
				t.Errorf("按钮 %q 的文字位置不正确，文字 %v，按钮 %v", value, r, b.Bounds)
			}
			f.checkHoverTip(t, b)
		}
		if buttons[1].Bounds.X+buttons[1].Bounds.W > buttons[2].Bounds.X || buttons[0].Bounds.Y != buttons[1].Bounds.Y {
			t.Fatalf("长模型名挤出了工具栏 %v", buttons)
		}
	}
	check(true, true)
	f.tt.Resize(1100, 860)
	f.push(todoList)
	f.click(t, "显示摘要")
	f.click(t, "停靠摘要")
	f.see(t, "隐藏摘要")
	check(false, false)
	f.click(t, "隐藏摘要")
	check(true, true)
	f.tt.Resize(880, 860)
	f.tt.Frame()
	check(false, true)
}

func TestCompactComposerToolbarIconsOnly(t *testing.T) {
	f := newChatFixture(t)
	f.tt.Resize(760, 860)
	f.answers["system.cpu"] = `{"percent":93,"cores":8}`
	f.withHosts(t, "lab")
	f.hub.ListAll()
	f.newChat(t)
	f.checkIconsOnly(t, []string{
		locales.ComposerAddAttachment(),
		locales.ComposerPermissionMode("默认模式"),
		locales.EmptyChatHostLabel("box"),
		locales.ComposerHarness("Antigravity"),
		locales.HarnesscfgAgentModel(),
		locales.HarnesscfgAgentEffort(),
		locales.ComposerContextUsage(),
	}, nil, []string{"默认模式", "默认", "思考：默认", "上下文"})

	f.replay("turn")
	f.tt.Frame()
	f.tt.Frame()
	tip := locales.HostLoadTip("box", 93, 8)
	f.checkIconsOnly(t, []string{
		locales.ComposerAddAttachment(),
		locales.ComposerPermissionMode("逐项确认"),
		locales.ComposerModelDescription("agy-fake"),
		locales.ComposerEffortChosen("中"),
		locales.ComposerContextPercent(0),
		tip,
	}, []string{"93"}, []string{"逐项确认", "agy-fake", "思考：默认（中）", "上下文 0%", "CPU 93%"})
	if f.shows(locales.ComposerHarness("Antigravity")) || f.shows(locales.EmptyChatHostLabel("box")) {
		t.Errorf("有了消息还能换设备或工具：%q", f.tt.Texts())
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

func TestComposerModelButtonGraysWhenLocked(t *testing.T) {
	f := newChatFixture(t)
	f.answers["config.models.read"] = `{"relay":"","model":"","models":[{"id":"gemini-4-neon","displayName":"Gemini 4 Neon"}]}`
	f.newChat(t)
	open := f.toolbarButtons(t, locales.HarnesscfgAgentModel())[0]
	if open.Disabled {
		t.Fatalf("能切换时模型按钮点不了：%+v", open)
	}
	ink := darkestLuma(f.tt.Image(), open.Bounds)

	f = newChatFixture(t)
	f.answers["config.models.read"] = `{"relay":"gw","models":[]}`
	f.newChat(t)
	locked := f.toolbarButtons(t, locales.HarnesscfgAgentModel())[0]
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
	f.tt.Resize(760, 860)
	f.tt.Frame()
	name := locales.ComposerModelDescription("Neon")
	f.checkIconsOnly(t, []string{name}, []string{"Ne"}, nil)
	if r, ok := f.tt.Find("Ne"); !ok || !f.within(t, r, name) {
		t.Fatalf("模型按钮上没写 Ne：%q", f.tt.Texts())
	}
	f.push(`"reported_model":"gemini-helium-xhigh"`)
	name = locales.ComposerModelDescription("Helium")
	f.checkIconsOnly(t, []string{name}, []string{"He"}, []string{"Ne"})
	if r, ok := f.tt.Find("He"); !ok || !f.within(t, r, name) {
		t.Fatalf("Helium 模型按钮上没写 He：%q", f.tt.Texts())
	}
	f.push(`"reported_model":"gemini-pro-orchestrator"`)
	name = locales.ComposerModelDescription("gemini-pro-orchestrator")
	f.checkIconsOnly(t, []string{name}, []string{"C"}, []string{"He"})
	if r, ok := f.tt.Find("C"); !ok || !f.within(t, r, name) {
		t.Fatalf("Orchestrator (Carbon) 外框中间没写 C：%q", f.tt.Texts())
	}
}

func (f *chatFixture) within(t *testing.T, r ui.Rect, name string) bool {
	b := f.toolbarButtons(t, name)[0].Bounds
	cx, cy := r.X+r.W/2, r.Y+r.H/2
	return cx >= b.X && cx < b.X+b.W && cy >= b.Y && cy < b.Y+b.H
}

func TestComposerShortcuts(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	asked := f.pickReturns()
	f.tt.Key(ui.Cmd, ui.KeyU)
	if !slices.Equal(*asked, []string{locales.ComposerPickFiles()}) {
		t.Fatalf("Ctrl+U 文件选择次数或类型有误 %v", *asked)
	}
	f.replay("turn")
	f.tt.Key(ui.Cmd, ui.KeyF)
	f.tt.Key(ui.Alt, ui.KeyL)
	f.tt.Frame()
	if !f.tt.Focused(locales.ComposerMessage()) || f.app.pane.find.open {
		t.Fatal("Alt+L 没有回到输入框")
	}
	f.tt.Type("继续")
	f.tt.Key(ui.Ctrl|ui.Shift, ui.KeyM)
	f.tt.Frame()
	if len(f.itemsByRole(ui.RoleMenuItemRadio)) == 0 {
		t.Fatal("Ctrl+Shift+M 没有打开思考强度菜单")
	}
	f.tt.Key(0, ui.KeyEscape)
	f.tt.Frame()
	if !f.tt.Focused(locales.ComposerMessage()) || f.app.pane.draft != "继续" {
		t.Fatal("关闭菜单后输入框焦点或草稿丢失")
	}
	f.tt.Key(ui.Ctrl|ui.Shift, ui.KeyM)
	f.clickMenuItem(t, "高")
	if got := f.sent("conv.effort"); !slices.Equal(got, []string{`{"conv":"w1","value":"high"}`}) {
		t.Fatalf("思考强度请求 %v", got)
	}
}
