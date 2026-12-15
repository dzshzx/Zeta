package chatpage

import (
	"encoding/json"
	"math"
	"slices"
	"testing"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/hub/hubtest"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest/tester"
	"github.com/egoist/mygo/ui"
)

func TestSummaryPlacement(t *testing.T) {
	for _, tc := range []struct {
		room, width       float32
		docked, workspace bool
		want              summaryMode
	}{
		{1095, 300, false, false, summaryOverlay},
		{1096, 300, false, false, summaryShift},
		{1535, 300, false, false, summaryShift},
		{1536, 300, false, false, summaryGutter},
		{1155, 360, false, true, summaryOverlay},
		{1156, 360, false, true, summaryShift},
		{1656, 360, false, true, summaryGutter},
		{719, 300, true, false, summaryOverlay},
		{720, 300, true, false, summaryDocked},
		{959, 480, true, false, summaryOverlay},
		{960, 480, true, false, summaryDocked},
		{1800, 300, true, true, summaryOverlay},
	} {
		if got := summaryPlacement(tc.room, tc.width, tc.docked, tc.workspace); got != tc.want {
			t.Errorf("%+v，实际模式 %d", tc, got)
		}
	}
}

func TestSummaryFollowsChatWidthAndGlobalPin(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.notSee(t, "显示摘要", "隐藏摘要", "停靠摘要")
	f.pushItems(todoItems)
	f.see(t, "显示摘要")
	f.notSee(t, "停靠摘要", "任务进度")
	f.click(t, "显示摘要")
	f.see(t, "停靠摘要", "文件", "变更", "隐藏摘要")
	f.push(todoList)
	f.see(t, "任务进度", "隐藏摘要")
	f.tt.Key(0, ui.KeyEscape)
	f.tt.Frame()
	f.notSee(t, "停靠摘要", "任务进度")
	f.click(t, "显示摘要")
	f.tt.ClickAt(ui.Point{X: 400, Y: 640})
	f.tt.Frame()
	f.notSee(t, "停靠摘要")
	f.click(t, "显示摘要")
	// 左栏占 261，剩余宽度刚好 1096，常驻后不能同时出现两份摘要。
	f.tt.Resize(1357, 860)
	f.see(t, "停靠摘要", "隐藏摘要", "任务进度")
	if f.app.pane.ws.popup.Peek() || f.rows("停靠摘要") != 1 {
		t.Fatal("切到常驻时浮层未退场")
	}
	f.push(`"todos":[],"busy":false`)
	f.see(t, "停靠摘要", "文件", "隐藏摘要")
	f.click(t, "隐藏摘要")
	f.notSee(t, "停靠摘要")
	f.push(`"busy":true,` + todoList)
	f.notSee(t, "停靠摘要", "任务进度")
	f.click(t, "修登录页")
	f.see(t, "显示摘要")
	f.notSee(t, "停靠摘要")
	f.tt.Resize(1120, 860)
	f.click(t, "显示摘要")
	f.see(t, "停靠摘要", "隐藏摘要")
	f.tt.Resize(1797, 860)
	f.notSee(t, "停靠摘要", "隐藏摘要")
	f.click(t, "显示摘要")
	f.see(t, "停靠摘要", "隐藏摘要")
	field, ok := f.tt.Find("消息")
	if !ok || math.Abs(float64(field.Center().X-1029)) > 2 {
		t.Fatalf("留白充足时输入框没有居中：%v", field)
	}
	f.tt.Resize(1120, 860)
	f.notSee(t, "停靠摘要")
	f.click(t, "显示摘要")
	f.click(t, "新对话")
	f.notSee(t, "停靠摘要", "显示摘要", "隐藏摘要")
}

func TestSummaryAndWorkspaceAreIndependent(t *testing.T) {
	f := newWideChatFixture(t)
	f.newChat(t)
	f.push(todoList)
	f.see(t, "停靠摘要", "任务进度")
	f.click(t, "计划")
	f.see(t, "隐藏工作区", "显示摘要")
	f.notSee(t, "停靠摘要")
	f.click(t, "显示摘要")
	f.see(t, "停靠摘要", "隐藏工作区")
	f.click(t, "停靠摘要")
	f.see(t, "隐藏工作区", "取消停靠摘要")
	p := f.app.pane
	if p.ws.active != wsPlan || !p.ws.visible() {
		t.Fatal("停靠摘要替换了当前标签")
	}
	f.click(t, "隐藏摘要")
	f.notSee(t, "停靠摘要")
	f.click(t, "隐藏工作区")
	f.see(t, "取消停靠摘要")
	f.click(t, "取消停靠摘要")
	f.click(t, "打开工作区")
	f.tt.Resize(2240, 860)
	f.see(t, "停靠摘要", "隐藏工作区", "消息")
	if p.ws.active != wsPlan || len(p.ws.tabs) != 1 {
		t.Fatal("宽屏并排显示丢失了原来的标签")
	}
	f.tt.Key(ui.Cmd|ui.Shift, ui.KeyB)
	f.tt.Frame()
	f.notSee(t, "停靠摘要", "消息")
	f.click(t, "显示摘要")
	f.see(t, "停靠摘要", "隐藏工作区")
	f.tt.Key(0, ui.KeyEscape)
	f.tt.Frame()
	f.notSee(t, "停靠摘要")
	f.tt.Key(ui.Cmd|ui.Shift, ui.KeyB)
	f.tt.Frame()
	f.see(t, "停靠摘要", "消息", "隐藏工作区")
}

func TestWorkspaceRestoresAfterNarrowSessionSwitch(t *testing.T) {
	f := newChatFixture(t)
	f.click(t, "修登录页")
	tester.Update(f.tt, func() { f.app.openWorkspace(f.app.pane, wsPlan) })
	f.see(t, "暂无计划")
	f.click(t, "新对话")
	f.tt.Resize(960, 840)
	f.click(t, "修登录页")
	f.see(t, "消息", "打开工作区")
	f.notSee(t, "暂无计划")
	f.tt.Resize(961, 840)
	f.see(t, "暂无计划", "消息")
	f.tt.Resize(960, 840)
	f.see(t, "打开工作区")
	f.click(t, "打开工作区")
	f.click(t, "隐藏工作区")
	f.tt.Resize(1280, 840)
	f.notSee(t, "暂无计划")
}

func TestWorkspaceLauncherFollowsRepositoryAndActivity(t *testing.T) {
	f := newChatFixture(t)
	f.devices.FailMethod("files.review", hubtest.Refuse("not a repository", coreapi.ReviewNoRepo))
	f.newChat(t)
	f.pushItems(todoItems)
	p := f.app.pane
	waitFor(t, f, func() bool { return p.ws.repo.unavailable })
	if got := f.app.workspaceChoices(p); !slices.Equal(got, []string{wsFiles}) {
		t.Fatalf("非仓库目录只应有文件入口：%v", got)
	}
	f.click(t, "显示摘要")
	f.see(t, "文件")
	f.notSee(t, "变更", "计划", "子代理")
	f.click(t, "打开工作区")
	if !p.ws.visible() || p.ws.active != wsFiles || p.ws.popup.Peek() {
		t.Fatal("唯一入口应直达文件，关闭浮层")
	}
	f.click(t, "隐藏工作区")
	f.pushItems(`[{"kind":"user","id":"u1","text":"修改文案"},{"kind":"work","id":"w1","steps":[{"kind":"tool","id":"e2","name":"Edit","status":"success","diff":{"path":"app.go","numbered":true,"hunks":[{"lines":[{"kind":"added","text":"new","new":67}]}]}}]}]`)
	f.click(t, "显示摘要")
	f.click(t, "变更")
	if p.ws.current().review.scope != turnScope || p.ws.popup.Peek() {
		t.Fatal("非仓库内的改动应使用本轮记录")
	}
	f.click(t, "隐藏工作区")
	f.click(t, "打开工作区")
	if p.ws.active != wsReview || len(p.ws.tabs) != 2 {
		t.Fatal("已有标签需恢复上次选择")
	}
}

func TestSummaryRepoDoesNotFollowStaleReplies(t *testing.T) {
	f := newWideChatFixture(t)
	f.newChat(t)
	var requests []string
	f.devices.Handle("files.review", func(_ *hubtest.ChatLink, c hubtest.Call) (json.RawMessage, error) {
		q := c.Params["query"].(coreapi.ReviewQuery)
		if q.Scope != coreapi.ReviewRepository || q.Path != "" {
			t.Fatal("显示摘要不应请求补丁或文件清单")
		}
		requests = append(requests, q.Cwd)
		return hubtest.JSON(coreapi.ReviewResult{Root: q.Cwd, Branch: "branch-" + q.Cwd})
	})
	var jobs []func()
	run := f.app.run
	f.app.run = func(fn func()) { jobs = append(jobs, fn) }
	f.push(`"cwd":"/one","session":"s1"`)
	f.push(`"cwd":"/two"`)
	f.app.run = run
	// 除了目录查询，窗口也可能排了其他后台工作。反过来交付所有结果。
	for i := len(jobs) - 1; i >= 0; i-- {
		jobs[i]()
	}
	f.tt.Frame()
	f.see(t, "branch-/two")
	n := len(requests)
	if !slices.Contains(requests, "/two") {
		t.Fatalf("没有读取当前目录：%v", requests)
	}
	f.notSee(t, "branch-/one")
	f.pushItems(todoItems)
	f.push(todoList)
	if len(requests) != n {
		t.Fatal("消息更新时重复读取仓库")
	}
}

func TestSummaryDragStopsBeforeOverlay(t *testing.T) {
	f := newWideChatFixture(t)
	f.showTurn(t)
	f.see(t, "隐藏摘要", "停靠摘要")
	start := ui.Point{X: summaryWindowWidth - 300.5, Y: 310}
	f.tt.Drag(start, ui.Point{X: start.X - 168, Y: start.Y})
	f.tt.Frame()
	f.see(t, "隐藏摘要", "停靠摘要")
	if width := f.app.pane.ws.summary.Peek(); width < 382 || width > 383 {
		t.Fatalf("拖动时摘要应留在聊天区旁，宽度 %v", width)
	}
	f.tt.Resize(1100, 860)
	f.notSee(t, "停靠摘要")
	f.tt.Resize(summaryWindowWidth, 860)
	f.see(t, "停靠摘要")
}

func TestWorkspaceFollowsCollapsedSidebarBreakpoint(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	p := f.app.pane
	f.shell.hidden = true
	tester.Update(f.tt, func() { f.app.openWorkspace(p, wsPlan); f.app.workspaceExpand(p) })
	f.see(t, "恢复分栏", "暂无计划")
	f.tt.Resize(721, 790)
	f.see(t, "恢复分栏", "暂无计划")
	f.tt.Resize(720, 790)
	f.see(t, "消息", "打开工作区")
	f.notSee(t, "暂无计划")
	f.tt.Resize(721, 790)
	f.see(t, "恢复分栏", "暂无计划")
	f.tt.Resize(720, 790)
	f.click(t, "打开工作区")
	f.see(t, "暂无计划")
	f.click(t, "隐藏工作区")
	f.tt.Resize(1100, 790)
	f.notSee(t, "暂无计划")
}
