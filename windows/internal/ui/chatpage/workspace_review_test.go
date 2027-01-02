package chatpage

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/hub/chat/items"
	"github.com/dzshzx/Zeta/hub/hubtest"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/chatview"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest/tester"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

const reviewSample = `diff --git a/retry.go b/retry.go
--- a/retry.go
+++ b/retry.go
@@ -38,5 +38,7 @@ func reconnect() {
     start := time.Now()
     timer := time.NewTimer(delay)
-    wait()
+    if online() {
+        timer.Wake()
+    }
     timer.Wait()
     logElapsed(start)
`

func reviewFixture(t *testing.T) *chatFixture {
	t.Helper()
	f := newChatFixture(t)
	f.newChat(t)
	f.pushItems(`[{"kind":"user","id":"u1","text":"帮我查一下为什么重连慢了。"},{"kind":"answer","id":"a1","text":"已找到延迟的原因，正在验证重连逻辑。"}]`)
	f.devices.Handle("files.review", func(_ *hubtest.ChatLink, c hubtest.Call) (json.RawMessage, error) {
		q := c.Params["query"].(coreapi.ReviewQuery)
		res := coreapi.ReviewResult{Root: "/test", Branch: "feature", Base: "main", Branches: []string{"main", "origin/main"}, Commit: "b8abcd12", Commits: []coreapi.ReviewCommit{{SHA: "b8abcd12", Subject: "重试"}, {SHA: "b7bacd12", Subject: "缓存"}}}
		switch q.Path {
		case "retry.go":
			res.Diff = reviewSample
		case "retry_test.go":
			res.Diff = strings.ReplaceAll(reviewSample, "retry.go", "retry_test.go")
		default:
			if q.Scope != "staged" {
				res.Files = []coreapi.ReviewFile{{Path: "retry.go", Status: "M", Added: 3, Deleted: 1}, {Path: "retry_test.go", Status: "M", Added: 1, Deleted: 1}}
			}
		}
		return hubtest.JSON(res)
	})
	return f
}

func TestWorkspaceReviewScopesAndSource(t *testing.T) {
	f := reviewFixture(t)
	a, p := f.app, f.app.pane
	a.openWorkspace(p, wsReview)
	tester.Refresh(f.tt)
	r := p.ws.current().review
	waitFor(t, f, func() bool { return r.diff.view != nil })
	f.see(t, "未提交", "已更改 · 2", "retry.go", "retry_test.go", "+3", "−1")
	if r.diff.line != 40 || r.diff.view.Layout != editor.DiffUnified {
		t.Fatalf("首次变更行 %d，布局 %d", r.diff.line, r.diff.view.Layout)
	}
	f.click(t, "retry_test.go")
	waitFor(t, f, func() bool { return r.selected == "retry_test.go" && r.diff.view != nil })
	f.tt.Key(ui.Cmd|ui.Shift, ui.KeyE)
	f.notSee(t, "已更改 · 2")
	f.tt.Key(ui.Cmd|ui.Shift, ui.KeyE)
	f.click(t, "未提交")
	f.clickMenuItem(t, "已暂存")
	waitFor(t, f, func() bool { return f.shows("没有匹配的改动") })
	f.notSee(t, "retry.go", "retry_test.go")
	f.click(t, "已暂存")
	f.clickMenuItem(t, "分支比较")
	waitFor(t, f, func() bool { return f.shows("main") && r.diff.view != nil })
	f.click(t, "main")
	f.clickMenuItem(t, "origin/main")
	waitFor(t, f, func() bool { return r.base == "origin/main" && r.diff.view != nil })
	f.tt.Key(ui.Cmd|ui.Shift, ui.KeyB)
	f.click(t, locales.WsReviewSplit())
	if r.diff.view.Layout != editor.DiffSplit {
		t.Fatal("没有切到并排")
	}
	f.click(t, locales.WsReviewOptions())
	f.clickMenuItem(t, locales.WsReviewContext(20))
	waitFor(t, f, func() bool { return r.contextLines == 20 && r.diff.view != nil })
	f.devices.Reply("files.stat", `{"kind":"text","path":"/test/retry.go"}`)
	f.devices.Reply("files.read", `{"text":"package main"}`)
	f.click(t, locales.WsReviewOpenLocation(40))
	waitFor(t, f, func() bool { return p.ws.current().kind == wsDoc })
	if p.ws.current().path != "/test/retry.go" || p.ws.byID(wsReview).review != r {
		t.Fatal("打开源码后丢失变更标签或仓库根路径")
	}
}

func TestWorkspaceReviewTurnLazyAndLate(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.pushItems(`[{"kind":"user","id":"u1","text":"编辑文件"},{"kind":"work","id":"w1","steps":[{"kind":"tool","id":"e1","name":"Edit","status":"success","diff":{"path":"app.go","numbered":true,"deferred":true,"added":1,"line_count":1}},{"kind":"tool","id":"e2","name":"Edit","status":"success","diff":{"path":"src/app.go","numbered":true,"hunks":[{"lines":[{"kind":"added","text":"new","new":67}]}]}}]}]`)
	a, p := f.app, f.app.pane
	tester.Update(f.tt, func() {
		p.list.LoadToolDetailFull = func(id, lang string, full bool) (chatview.ToolDetailValue, error) {
			if id != "e1" || full {
				t.Fatalf("越界读取或误传 full：%q full=%v", id, full)
			}
			return chatview.ToolDetailValue{Diff: &items.Diff{Numbered: true, Hunks: []items.Hunk{{Lines: []items.Line{{Kind: items.Added, New: 8, Text: "ok"}}}}}}, nil
		}
	})
	var jobs []func()
	run := a.run
	a.run = func(fn func()) { jobs = append(jobs, fn) }
	a.workspaceLastTurn(p)
	tester.Refresh(f.tt)
	r := p.ws.current().review
	if len(jobs) != 1 || !r.diff.loading {
		t.Fatalf("应只取可见改动：%v，界面：%v", len(jobs), f.tt.Texts())
	}
	f.click(t, "src/app.go")
	if r.diff.line != 67 {
		t.Fatalf("切换行号：%d", r.diff.line)
	}
	a.run = run
	jobs[0]()
	f.tt.Frame()
	if r.diff.line != 67 {
		t.Fatal("迟到的第一次读取覆盖了新文件")
	}
	f.clickButton(t, "app.go", len(f.buttons("app.go"))-1)
	waitFor(t, f, func() bool { return r.diff.line == 8 })
	f.pushItems(`[{"kind":"user","id":"u2","text":"查看进度"}]`)
	f.see(t, locales.WsReviewEmpty())
}

func TestWorkspaceReviewLargePatchFallback(t *testing.T) {
	r := gitReviewDiff(coreapi.ReviewResult{Diff: "@@ -1,2 +1,2 @@\n-abc", Truncated: true})
	if r.fallback == nil || !r.partial || !r.fallback.ReadOnly {
		t.Fatal("不完整补丁没有保留只读原文")
	}
	if d := turnReviewDiff(&items.Diff{Deferred: true}); d.problem == "" || d.loading {
		t.Fatal("未读到差异应提示重试")
	}
}

func TestWorkspaceReviewCommitAndLocalFailure(t *testing.T) {
	f := reviewFixture(t)
	a, p := f.app, f.app.pane
	f.devices.FailMethod("files.review", hubtest.Refuse("not a repository", coreapi.ReviewNoRepo))
	a.openWorkspace(p, wsReview)
	tester.Refresh(f.tt)
	r := p.ws.current().review
	waitFor(t, f, func() bool { return f.shows(locales.WsReviewNoRepo()) })
	f.devices.Handle("files.review", func(_ *hubtest.ChatLink, c hubtest.Call) (json.RawMessage, error) {
		q := c.Params["query"].(coreapi.ReviewQuery)
		data := coreapi.ReviewResult{Root: "/work", Commit: "badf00d", Files: []coreapi.ReviewFile{{Path: "file.go", Status: "M"}}}
		if q.Path != "" {
			if q.Scope == "commit" && q.Commit != data.Commit {
				t.Errorf("读取详情时提交发生漂移：%q", q.Commit)
			}
			data.Diff = "@@ -1,1 +1,1 @@\n-before\n+after\n@@ -77,1 +77,1 @@\n-old\n+new\n"
		}
		return hubtest.JSON(data)
	})
	f.click(t, locales.CommonRetry())
	waitFor(t, f, func() bool { return r.diff.view != nil })
	f.click(t, locales.WsReviewWorking())
	f.clickMenuItem(t, locales.WsReviewCommit())
	waitFor(t, f, func() bool { return r.scope == "commit" && r.diff.view != nil })
	f.see(t, "badf00d", locales.WsReviewNextHunk())
	f.click(t, locales.WsReviewNextHunk())
	if line := r.diff.sourceLine(); line != 77 {
		t.Fatalf("第二处差异对应的原文件行号 = %d", line)
	}
	f.click(t, locales.WsReviewPrevHunk())
	if line := r.diff.sourceLine(); line != 1 {
		t.Fatalf("第一处差异对应的原文件行号 = %d", line)
	}
	f.devices.Reply("files.ls", `{"entries":[{"name":"other.go","kind":"file"}]}`)
	f.click(t, locales.WsReviewAllFiles())
	waitFor(t, f, func() bool { return f.shows("other.go") })
	f.click(t, locales.WsReviewChangedCount(1))
	f.notSee(t, "other.go")
	f.see(t, "file.go")
}

func TestWorkspaceReviewDiscardLateGitReply(t *testing.T) {
	f := reviewFixture(t)
	a, p := f.app, f.app.pane
	var jobs []func()
	normal := a.run
	a.run = func(job func()) { jobs = append(jobs, job) }
	a.openWorkspace(p, wsReview)
	tester.Refresh(f.tt)
	if len(jobs) != 1 {
		t.Fatalf("查询个数 = %d", len(jobs))
	}
	old := p.ws.current()
	a.workspaceClose(p, old.id)
	a.run = normal
	a.workspaceLastTurn(p)
	tester.Refresh(f.tt)
	jobs[0]()
	f.tt.Frame()
	if p.ws.current() == old || p.ws.current().review.scope != turnScope || len(old.review.overview.Files) != 0 {
		t.Fatal("关闭后的旧请求覆盖了新标签")
	}
	f.see(t, locales.WsReviewEmpty())
}

func TestWorkspaceReviewCommentPreservesDraftAndRestoresChat(t *testing.T) {
	f := reviewFixture(t)
	a, p := f.app, f.app.pane
	f.click(t, locales.ComposerMessage())
	f.tt.Type("保留原草稿")
	f.tt.Key(ui.Cmd, ui.KeyA)
	a.openWorkspace(p, wsReview)
	tester.Refresh(f.tt)
	tab := p.ws.current()
	waitFor(t, f, func() bool { return tab.review.diff.view != nil })
	f.tt.Key(ui.Cmd|ui.Shift, ui.KeyB)
	f.tt.Frame()
	if !p.ws.full {
		t.Fatal("应先进入全宽工作区")
	}
	v := tab.review.diff.view
	if v.OnGutterButton == nil {
		t.Fatal("已编号的补丁缺少逐行评论")
	}
	f.click(t, locales.WsReviewSplit())
	sep, ok := f.tt.Find("@@ -38,5 +38,7 @@ func reconnect() {")
	if !ok {
		t.Fatalf("找不到差异分隔条：%v", f.tt.Texts())
	}
	f.tt.MoveTo(ui.Point{X: sep.X + 30, Y: sep.Y + float32(v.LineTop(editor.DiffOld, 2)) + 8})
	f.tt.Frame()
	f.click(t, locales.WsReviewCommentAt(locales.WsReviewOldSide(), 40))
	f.tt.Frame()
	if p.ws.full || !f.tt.Focused(locales.ComposerMessage()) {
		t.Fatalf("全宽后没有回到主对话：%v", f.tt.Texts())
	}
	if want := "保留原草稿\n> 未提交 · 旧版 · /test/retry.go:40\n"; p.draft != want {
		t.Fatalf("原草稿和引用 = %q，期望 %q", p.draft, want)
	}
	f.tt.Type("为什么要删除这行？")
	f.tt.Frame()
	if !strings.HasSuffix(p.draft, "\n为什么要删除这行？") || len(f.sent("conv.send")) != 0 {
		t.Fatalf("仅追加到原草稿，不能发送：%q", p.draft)
	}
	tester.Update(f.tt, func() {
		tab.review.diff.view.OnGutterButton(editor.DiffLineRange{Side: editor.DiffNew, Start: 3, End: 3})
	})
	if !strings.Contains(p.draft, "> 未提交 · 新版 · /test/retry.go:41") {
		t.Fatalf("新版坐标：%q", p.draft)
	}
}

func TestWorkspaceReviewCoordinatesUseEachPatchSide(t *testing.T) {
	d := gitReviewDiff(coreapi.ReviewResult{Diff: "@@ -2,2 +2,1 @@\n-first\n same\n@@ -428,1 +427,2 @@\n same\n+tail\n"})
	if d.fileLine(editor.DiffOld, 2) != 428 || d.fileLine(editor.DiffNew, 2) != 428 || d.fileLine(editor.DiffNew, 1) != 427 || d.fileLine(editor.DiffOld, 3) != 0 {
		t.Fatalf("补丁两侧位移错误：%v", d.ranges)
	}
	unknown := turnReviewDiff(&items.Diff{Hunks: []items.Hunk{{Lines: []items.Line{{New: 1, Kind: items.Added}}}}})
	if unknown.fileLine(editor.DiffNew, 0) != 0 {
		t.Fatal("未编号的记录不能当作实际坐标")
	}
}
