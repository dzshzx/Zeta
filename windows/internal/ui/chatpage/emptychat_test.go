package chatpage

import (
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest/tester"
	"github.com/egoist/mygo/ui"
)

func TestEmptyChat(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.see(t, "开始新对话")
	f.replay("turn")
	f.notSee(t, "开始新对话")
	f.see(t, "你好，介绍一下自己")

	f.click(t, "修登录页")
	f.notSee(t, "开始新对话")
	conv := ""
	for _, c := range f.link().Took() {
		if c.Method == "conv.open" {
			conv = c.Conv()
		}
	}
	f.link().Push(`{"type":"conv.items","conv":"` + conv + `","full":true,"at":0,"remove":0,"items":[]}`)
	f.tt.Frame()
	if len(f.app.pane.list.Items()) != 0 {
		t.Fatalf("条目没清空：%d", len(f.app.pane.list.Items()))
	}
	f.notSee(t, "开始新对话")
}

func hostPill(name string) string { return locales.EmptyChatHostLabel(name) }

func TestEmptyChatPicksTheDevice(t *testing.T) {
	f := newChatFixture(t)
	lab := f.withHosts(t, "lab")[0]
	f.newChat(t)
	if f.shows(hostPill("box")) {
		t.Fatal("只列一台时也有设备胶囊")
	}
	f.hub.ListAll() // 侧栏的设备切换里选「全部设备」
	tester.Refresh(f.tt)
	f.see(t, "开始新对话")
	f.click(t, hostPill("box"))
	f.clickMenuItem(t, "lab")
	if c := f.hub.Conv(f.hub.ForegroundID()); c == nil || c.Backend != lab.ID || c.Session.Cwd != "/home/lab" || !c.Fresh() {
		t.Fatalf("换到 lab 的新对话：%+v", c)
	}
	if open := f.devices.Chat(lab.ID).Took(); len(open) != 2 || open[0].Method != "conv.open" || open[0].Str("cwd") != "/home/lab" || open[1].Method != "config.models.read" {
		t.Fatalf("lab 上的打开：%+v", open)
	}
	if !f.hub.AllHosts() {
		t.Error("换设备以后侧栏不列全部了")
	}
	f.see(t, "开始新对话", "修登录页") // box 上的会话还列着
	if !f.showsPrefix("lab · ") {
		t.Errorf("新对话目录旁没有显示设备 lab：%q", f.tt.Texts())
	}

	f.click(t, "新对话")
	if c := f.hub.Conv(f.hub.ForegroundID()); c.Backend != lab.ID {
		t.Errorf("Ctrl+N 开在 %q", c.Backend)
	}

	// lab 已断开：说明下面照样能换回 box
	if err := f.hub.SetConnected(lab.ID, false); err != nil {
		t.Fatal(err)
	}
	tester.Refresh(f.tt)
	f.see(t, "「lab」已断开")
	f.click(t, hostPill("lab"))
	f.clickMenuItem(t, "box")
	if c := f.hub.Conv(f.hub.ForegroundID()); c.Backend != f.id || c.Conv == nil {
		t.Fatalf("换回 box：%+v", c)
	}

	// box 上打不开：说明下面也有
	f.failOn("conv.open", "核心不在")
	f.click(t, "新对话")
	f.see(t, "无法打开该对话：核心不在")
	if !f.shows(hostPill("box")) {
		t.Error("打不开时没有设备胶囊")
	}

	f.click(t, "修登录页")
	f.see(t, "无法打开该对话：核心不在")
	if f.shows(hostPill("box")) {
		t.Error("接着旧会话也有设备胶囊")
	}
}

func TestNewChatComposerPlacement(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.push(`"cwd":"/home/box/` + strings.Repeat("subdirectory/", 18) + `"`)
	box := func(label string) ui.Rect {
		t.Helper()
		r, ok := f.tt.Find(label)
		if !ok {
			t.Fatalf("找不到 %q", label)
		}
		return r
	}
	title, input := box(locales.EmptyChatTitle()), box(locales.ComposerMessage())
	dir, prompts := box(locales.ChatChangeCwd()), box(locales.ComposerSavedPrompts())
	if gap := input.Y - title.Y - title.H; gap < 12 || gap > 64 || input.Y < 220 || input.Y > 460 {
		t.Fatalf("标题和输入栏没有一起居中，标题 %v，输入栏 %v", title, input)
	}
	if dir.Y < input.Y+input.H || dir.X+dir.W > prompts.X || prompts.X+prompts.W > input.X+input.W+12 || dir.Y != prompts.Y {
		t.Fatalf("长路径挤出了输入栏下方的操作，目录 %v，指令 %v，输入栏 %v", dir, prompts, input)
	}
	f.click(t, locales.ComposerSavedPrompts())
	f.see(t, locales.SavedPromptsEmpty())
	f.click(t, locales.CommonClose())
	f.replay("turn")
	f.notSee(t, locales.EmptyChatTitle(), locales.ComposerSavedPrompts())
	if bottom := box(locales.ComposerMessage()); bottom.Y < 650 {
		t.Fatalf("有消息后输入栏没有回到底部，位置 %v", bottom)
	}
}

func TestNewChatResizeKeepsComposition(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	if !f.tt.Focused(locales.ComposerMessage()) {
		t.Fatal("打开新对话后无法直接输入")
	}
	f.tt.Type("请")
	f.tt.Compose("jian cha", 8)
	for _, width := range []int{720, 1280} {
		f.tt.Resize(float32(width), 860)
		f.tt.Frame()
		if _, ok := f.tt.TextCaret(); !ok || !f.tt.Focused(locales.ComposerMessage()) {
			t.Fatalf("窗口宽度改为 %d 时中断了输入", width)
		}
	}
	f.tt.Type("检查")
	if got := f.app.pane.draft; got != "请检查" {
		t.Fatalf("窗口缩放后草稿为 %q", got)
	}
}

func TestProjectHeadingOpensDirectoryPicker(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.tt.Type("先保留草稿")
	f.push(`"cwd":"/home/box/Zeta"`)
	if b, ok := f.tt.AccessByRole(ui.RoleButton, "Zeta"); !ok || b.Description != "/home/box/Zeta\n"+locales.ChatChangeCwd() {
		t.Fatalf("工作目录没有出现在标题中 %+v", b)
	}
	f.click(t, "Zeta")
	f.see(t, "目录路径")
	f.tt.Key(0, ui.KeyEscape)
	f.tt.Frame()
	if got := f.app.pane.draft; got != "先保留草稿" {
		t.Fatalf("取消目录选择时草稿变成 %q", got)
	}
	f.push(`"cwd":"/"`)
	if _, ok := f.tt.AccessByRole(ui.RoleButton, "/"); ok {
		t.Fatal("根目录不能当作项目名")
	}
	f.see(t, locales.EmptyChatTitle())
}
