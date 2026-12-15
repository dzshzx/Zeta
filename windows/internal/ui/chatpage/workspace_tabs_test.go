package chatpage

import (
	"slices"
	"testing"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest/tester"
	"github.com/dzshzx/Zeta/windows/internal/ui/viewstate"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// 让标签栏在固定宽度下单独运行，点击和快捷键仍由实际工作区处理。
func workspaceBarFixture(t *testing.T, width int) (*ui.Tester, *chatPane) {
	t.Helper()
	a, p := &Page{}, &chatPane{}
	p.state.Todos = []sessionproto.Todo{{Content: "检查"}}
	p.state.Artifacts = []coreapi.ArtifactInfo{{}}
	p.crews.agents.active = []agentPanelRow{{id: "a1"}}
	tt := tester.New(t, func() {
		ui.Current().SetTheme(widget.Theme(false))
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
			a.workspaceShortcuts(p)
			ui.Show(viewstate.Bind(p.ws.visible), func() {
				a.workspaceBar(p)
				ui.Show(viewstate.Bind(func() bool { return len(p.ws.tabs) == 0 }), func() { a.workspaceEmpty(p) })
			})
		})
	}, width, 430)
	return tt, p
}

func TestWorkspaceTabsMenuShortcutsAndReopen(t *testing.T) {
	tt, p := workspaceBarFixture(t, 720)
	for _, kind := range []string{wsPlan, wsTasks, wsArtifacts} {
		tt.Key(ui.Cmd, ui.KeyT)
		if err := uitest.ChooseMenuItem(tt, workspaceTabTitle(kind)); err != nil {
			t.Fatalf("Ctrl+T 打开 %q：%v，菜单 %v", kind, err, uitest.MenuItems(tt))
		}
		if p.ws.active != kind {
			t.Fatalf("当前标签 %q，想要 %q", p.ws.active, kind)
		}
	}
	tt.Key(ui.Cmd, ui.KeyPageDown)
	if p.ws.active != wsPlan {
		t.Fatalf("未从末尾回到首项：%q", p.ws.active)
	}
	tt.Key(ui.Cmd|ui.Shift, ui.KeyBracketRight)
	tt.Key(ui.Cmd, ui.KeyW)
	if p.ws.byID(wsTasks) != nil || p.ws.active != wsPlan {
		t.Fatalf("关闭后未回到来源：%+v", p.ws)
	}
	tt.Key(ui.Cmd|ui.Shift, ui.KeyT)
	if p.ws.active != wsTasks || len(p.ws.tabs) != 3 {
		t.Fatalf("恢复已关标签：%+v", p.ws)
	}
	tt.Key(ui.Cmd|ui.Alt, ui.KeyW)
	if len(p.ws.tabs) != 1 || p.ws.active != wsTasks {
		t.Fatalf("关闭其他项：%+v", p.ws)
	}
	tt.Key(ui.Cmd|ui.Shift, ui.KeyB)
	if !p.ws.full {
		t.Fatal("没有展开工作区")
	}
	tt.Key(ui.Ctrl|ui.Alt, ui.KeyB)
	if p.ws.open || p.ws.active != wsTasks {
		t.Fatal("隐藏工作区没有保留选中项")
	}
	tt.Key(ui.Ctrl|ui.Alt, ui.KeyB)
	if !p.ws.open || p.ws.active != wsTasks {
		t.Fatal("重新显示工作区没有恢复选中项")
	}
}

func TestWorkspaceTabShortcutReopensAutoHidden(t *testing.T) {
	tt, p := workspaceBarFixture(t, 320)
	tester.Update(tt, func() {
		p.ws = workspace{open: true, autoHidden: true, active: wsAgents, tabs: []*workspaceTab{{kind: wsAgents, id: wsAgents}}}
	})
	tt.Key(ui.Cmd, ui.KeyT)
	if err := uitest.ChooseMenuItem(tt, locales.WsTabPlan()); err != nil {
		t.Fatal(err)
	}
	if !p.ws.visible() || p.ws.active != wsPlan || p.ws.byID(wsAgents) == nil {
		t.Fatalf("Ctrl+T 应恢复工作区并保留旧标签，实际 %+v", p.ws)
	}
}

func TestWorkspaceTabPreviewAndReordering(t *testing.T) {
	tt, p := workspaceBarFixture(t, 720)
	file := &workspaceTab{kind: wsDoc, id: "doc:/work/retry.go", title: "retry.go", preview: true}
	tester.Update(tt, func() {
		p.ws = workspace{open: true, active: file.id, tabs: []*workspaceTab{{kind: wsAgents, id: wsAgents}, file, {kind: wsTasks, id: wsTasks}}}
	})
	at := func(title string) ui.Point {
		t.Helper()
		node, ok := tt.AccessByRole(ui.RoleTab, title)
		if !ok {
			t.Fatalf("找不到标签 %q：%v", title, tt.Texts())
		}
		return node.Bounds.Center()
	}
	tt.ClickCount(at(file.title), 2)
	if file.preview {
		t.Fatal("双击预览后应变成常驻标签")
	}
	tt.Drag(at(file.title), at(locales.WsTabAgents()))
	if p.ws.tabs[0] != file {
		t.Fatalf("拖到首项失败，标签序号 %d", slices.Index(p.ws.tabs, file))
	}
	tt.RightClickAt(at(file.title))
	if err := uitest.ChooseMenuItem(tt, locales.WsTabMoveRight()); err != nil {
		t.Fatal(err)
	}
	if p.ws.tabs[1] != file {
		t.Fatal("未向右移动")
	}
	tt.RightClickAt(at(file.title))
	if err := uitest.ChooseMenuItem(tt, locales.WsTabCloseRight()); err != nil {
		t.Fatal(err)
	}
	if len(p.ws.tabs) != 2 || p.ws.tabs[1] != file {
		t.Fatalf("右侧标签没有关闭：%+v", p.ws)
	}
	point := at(file.title)
	tt.PressButton(point, 2, 1)
	tt.ReleaseButton(point, 2)
	if len(p.ws.tabs) != 1 || p.ws.active != wsAgents {
		t.Fatal("中键没有关闭文件")
	}
}

func TestWorkspaceTabsNarrowBarRevealsActive(t *testing.T) {
	tt, p := workspaceBarFixture(t, 320)
	file := &workspaceTab{kind: wsDoc, id: "doc:/work/unusually-long-file-name-that-needs-truncation.go", title: "unusually-long-file-name-that-needs-truncation.go"}
	tester.Update(tt, func() {
		p.ws = workspace{open: true, active: wsAgents, tabs: []*workspaceTab{{kind: wsAgents, id: wsAgents}, {kind: wsPlan, id: wsPlan}, file}}
	})
	tt.Key(ui.Cmd, ui.KeyPageUp)
	tt.Frame()
	closeBtn, ok := tt.Find(locales.WsTabCloseNamed(file.title))
	newBtn, newOK := tt.Find(locales.WsTabNew())
	name, visible := tt.AccessByRole(ui.RoleTab, file.title)
	if !ok || !newOK || !visible || name.Bounds.X < 0 || closeBtn.X+closeBtn.W > newBtn.X || newBtn.X+newBtn.W > 320 {
		t.Fatalf("窄栏未将整个活动标签滚入视口：标题 %+v，关闭 %v，新建 %v", name.Bounds, closeBtn, newBtn)
	}
	if err := tt.Click(locales.WsTabList()); err != nil {
		t.Fatal(err)
	}
	if err := uitest.ChooseMenuItem(tt, locales.WsTabAgents()); err != nil {
		t.Fatal(err)
	}
	if p.ws.active != wsAgents {
		t.Fatalf("溢出菜单没有选中首项：%+v", p.ws)
	}
}

func TestWorkspaceTabsShortcutsKeepDraft(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.push(todoList)
	f.clickField(t, locales.ComposerMessage())
	f.tt.Type("未发出的草稿")
	f.tt.Key(ui.Cmd, ui.KeyT)
	if err := uitest.ChooseMenuItem(f.tt, locales.WsTabPlan()); err != nil {
		t.Fatalf("输入框内快捷键未打开新建菜单：%v，%v", err, uitest.MenuItems(f.tt))
	}
	p := f.app.pane
	if !p.ws.visible() || p.ws.active != wsPlan {
		t.Fatalf("计划标签打开失败：%+v", p.ws)
	}
	f.tt.Key(ui.Cmd|ui.Shift, ui.KeyB)
	if !p.ws.full {
		t.Fatal("工作区没有展开")
	}
	f.tt.Key(ui.Cmd, ui.KeyW)
	if p.ws.visible() || p.draft != "未发出的草稿" || !f.tt.Focused(locales.ComposerMessage()) {
		t.Fatalf("关闭最后一页时未恢复输入，工作区 %+v，草稿 %q，焦点 %t", p.ws, p.draft, f.tt.Focused(locales.ComposerMessage()))
	}
}
