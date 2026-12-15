package chatpage

import (
	"math"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest/tester"
	"github.com/egoist/mygo/ui"
)

func TestWorkspaceDividerAndRestore(t *testing.T) {
	f := newChatFixture(t)
	f.click(t, "修登录页")
	f.push(`"session":"s1", "loading_history":false`)
	f.pushItems(`[{"kind":"user","id":"u1","text":"看看登录页"}]`)
	p := f.app.pane
	tester.Update(f.tt, func() { f.app.openWorkspace(p, wsPlan) })
	f.tt.Frame()
	f.see(t, "消息", "暂无计划", "隐藏工作区")
	panel := func() float32 {
		_, ok := f.tt.Find(locales.WsTabNew())
		if !ok {
			t.Fatalf("找不到标签栏：%v", f.tt.Texts())
		}
		return p.ws.width.Peek()
	}
	if got := panel(); got != 38 {
		t.Fatalf("初始比例 %v", got)
	}
	divider := func() ui.Point {
		return ui.Point{X: 1280 - (1280-f.shell.width-2)*panel()/100 - .5, Y: 357}
	}
	start := divider()
	before, _ := f.tt.Find("消息")
	f.tt.Press(start, 0)
	f.tt.MoveTo(ui.Point{X: start.X - 105, Y: start.Y})
	f.tt.Release(ui.Point{X: start.X - 105, Y: start.Y})
	f.tt.Advance(time.Second)
	f.tt.Frame()
	after, _ := f.tt.Find("消息")
	if got := panel(); got < 47 || got > 50 || before.W-after.W < 90 {
		t.Fatalf("拖动没有改变实际布局：%v → %v，百分比 %v", before, after, got)
	}
	width := panel()
	tester.Update(f.tt, func() { f.app.openWorkspace(p, wsTasks); f.app.workspaceMove(p, wsTasks, -1) })
	f.click(t, locales.WsTabHide())
	f.notSee(t, locales.WsTabNew())
	f.click(t, locales.WsShow())
	if panel() != width || p.ws.active != wsTasks || len(p.ws.tabs) != 2 {
		t.Fatalf("隐藏丢失标签或宽度：%+v", p.ws)
	}
	f.click(t, "新对话")
	f.notSee(t, locales.WsTabNew())
	f.click(t, "修登录页")
	f.push(`"session":"s1","loading_history":false`)
	f.pushItems(`[{"kind":"user","id":"u1","text":"看看登录页"}]`)
	p = f.app.pane
	if len(p.ws.tabs) != 2 || p.ws.tabs[0].id != wsTasks || p.ws.active != wsTasks || math.Abs(float64(panel()-width)) > 0.05 {
		t.Fatalf("重新打开对话没有恢复标签和宽度：%+v", p.ws)
	}
	f.tt.Advance(time.Second)
	at := divider()
	f.tt.ClickAt(at)
	f.tt.ClickCount(at, 2)
	f.tt.Frame()
	if panel() != workspaceDefaultPercent {
		t.Fatalf("双击没有重置比例：%v", panel())
	}
}

func TestWorkspaceNarrowAutoCollapse(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	p := f.app.pane
	tester.Update(f.tt, func() { f.app.openWorkspace(p, wsPlan) })
	f.see(t, "消息", "暂无计划")
	f.tt.Resize(860, 790)
	f.tt.Frame()
	f.see(t, "打开工作区", "消息")
	f.notSee(t, "暂无计划")
	f.tt.Resize(1280, 790)
	f.tt.Frame()
	f.see(t, "暂无计划", "消息")
	f.click(t, locales.WsHide())
	f.tt.Resize(850, 790)
	f.tt.Frame()
	f.tt.Resize(1280, 790)
	f.tt.Frame()
	f.notSee(t, "暂无计划")
	f.tt.Resize(850, 790)
	f.click(t, locales.WsShow())
	f.see(t, "暂无计划")
	f.notSee(t, "消息")
	f.click(t, locales.WsTabHide())
	f.see(t, "消息")
}

func TestWorkspaceAndDockedSummaryKeepSeparateWidths(t *testing.T) {
	f := newChatFixture(t)
	f.click(t, "修登录页")
	f.push(`"session":"s1","loading_history":false,` + todoList)
	f.pushItems(todoItems)
	f.click(t, "显示摘要")
	f.click(t, "停靠摘要")
	p := f.app.pane
	f.see(t, "任务进度")
	f.tt.Drag(ui.Point{X: 1280 - 300.5, Y: 462}, ui.Point{X: 1280 - 266.5, Y: 462})
	f.tt.Advance(time.Second)
	f.tt.Frame()
	if got := p.ws.summary.Peek(); math.Abs(float64(got-266)) > 1 {
		t.Fatalf("摘要拖动后宽度 %v", got)
	}
	f.click(t, "计划")
	if got := p.ws.width.Peek(); got != 38 {
		t.Fatalf("拖动摘要改变了标签区默认比例：%v", got)
	}
	f.click(t, locales.WsHide())
	f.see(t, "任务进度")
	if got := p.ws.summary.Peek(); math.Abs(float64(got-266)) > 1 {
		t.Fatalf("重开后摘要宽度 %v", got)
	}
}

func TestWorkspaceClosePrefersOpenerAndDropsReplacedPreview(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	p, a := f.app.pane, f.app
	tester.Update(f.tt, func() {
		a.openWorkspace(p, wsAgents)
		a.openWorkspace(p, wsPlan)
		a.openWorkspace(p, wsTasks)
		a.workspaceMove(p, wsTasks, -2)
		a.workspaceClose(p, wsTasks)
	})
	if p.ws.active != wsPlan {
		t.Fatalf("未回到打开标签的位置：%q", p.ws.active)
	}
	tester.Update(f.tt, func() {
		a.workspaceShow(p, &workspaceTab{id: "preview-1", kind: wsPlan, preview: true})
		a.workspaceShow(p, &workspaceTab{id: "preview-2", kind: wsPlan, preview: true})
		a.workspaceClose(p, "preview-2")
	})
	if p.ws.active != wsPlan || len(p.ws.tabs) != 2 || len(p.ws.closed) != 1 {
		t.Fatalf("临时预览不应进入关闭记录：%+v", p.ws)
	}
}
