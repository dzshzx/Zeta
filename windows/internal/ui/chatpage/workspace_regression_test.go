package chatpage

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/hub/hubtest"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest/tester"
	"github.com/egoist/mygo/ui"
)

func TestWorkspaceProbeRespectsHiddenPanel(t *testing.T) {
	for _, auto := range []bool{false, true} {
		t.Run(fmt.Sprint("auto=", auto), func(t *testing.T) {
			f, root := workspaceTestFiles(t)
			a, p := f.app, f.app.pane
			a.openWorkspace(p, wsFiles)
			tester.Refresh(f.tt)
			waitFor(t, f, func() bool { return f.shows("src") })
			f.devices.Handle("files.stat", func(_ *hubtest.ChatLink, c hubtest.Call) (json.RawMessage, error) {
				return hubtest.JSON(coreapi.FileStat{Path: root + "/src", Dir: true})
			})
			run := a.run
			var job func()
			a.run = func(fn func()) { job = fn }
			a.workspaceFile(p, root+"/src", 0, true)
			a.run = run
			tester.Refresh(f.tt)
			if auto {
				f.tt.Resize(850, 790)
				f.tt.Frame()
			} else {
				f.click(t, locales.WsHide())
			}
			f.click(t, locales.InspectorShow())
			if job == nil {
				t.Fatal("缺少文件查询")
			}
			job()
			tester.Refresh(f.tt)
			if p.ws.visible() || p.ws.autoHidden != auto || p.ws.active != wsFiles || !p.ws.popup.Peek() || len(p.ws.tabs) != 1 {
				t.Fatalf("迟到的探测改变了显隐或焦点：%+v", p.ws)
			}
			if auto {
				f.tt.Resize(1280, 790)
				f.tt.Frame()
				f.see(t, "src")
			}
		})
	}
}

func TestWorkspaceFindRevealsMainChat(t *testing.T) {
	for _, narrow := range []bool{false, true} {
		t.Run(fmt.Sprint("narrow=", narrow), func(t *testing.T) {
			f := newChatFixture(t)
			f.showTurn(t)
			p := f.app.pane
			if narrow {
				f.tt.Resize(850, 790)
			}
			tester.Update(f.tt, func() {
				f.app.openWorkspace(p, wsPlan)
				if !narrow {
					f.app.workspaceExpand(p)
				}
			})
			f.notSee(t, "消息")
			f.tt.Key(ui.Cmd, ui.KeyF)
			f.tt.Frame()
			if !f.tt.Focused(locales.ChatFindInThread()) || p.ws.visible() == narrow || p.ws.active != wsPlan {
				t.Fatalf("没有显示查找栏或丢了标签：%v", f.tt.Texts())
			}
		})
	}
}

func TestWorkspaceReviewClearsInvisibleSearch(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	show := func(count int) {
		var steps []string
		for i := 0; i < count; i++ {
			steps = append(steps, fmt.Sprintf(`{"kind":"tool","id":"e%d","name":"Edit","status":"success","diff":{"path":"file%d.go","numbered":true,"hunks":[{"lines":[{"kind":"added","text":"new","new":1}]}]}}`, i, i))
		}
		f.pushItems(`[{"kind":"user","id":"u","text":"修改源码"},{"kind":"work","id":"w","steps":[` + strings.Join(steps, ",") + `]}]`)
	}
	show(13)
	p := f.app.pane
	tester.Update(f.tt, func() { f.app.workspaceLastTurn(p) })
	r := p.ws.current().review
	f.click(t, locales.WsReviewSearch())
	f.tt.Type("file12")
	f.tt.Frame()
	if r.search == "" {
		t.Fatal("未进入筛选状态")
	}
	show(1)
	if r.search != "" || len(r.overview.Files) != 1 {
		t.Fatalf("筛选框已隐藏，仍按 %q 过滤", r.search)
	}
	f.see(t, "file0.go")
}

func TestWorkspaceArtifactAcquiresPath(t *testing.T) {
	f := newChatFixture(t)
	f.click(t, "修登录页")
	f.push(`"session":"s1","loading_history":false`)
	a, p := f.app, f.app.pane
	const file = "/home/box/report.md"
	f.link().OnCall(func(c hubtest.Call) (json.RawMessage, error) {
		if c.Method == "conv.artifact_read" {
			return hubtest.JSON(coreapi.ArtifactContent{Name: "report.md", Path: file, Kind: coreapi.ArtifactMarkdown, Content: "# Report"})
		}
		return nil, nil
	})
	tester.Update(f.tt, func() {
		a.openWorkspace(p, wsArtifacts)
		a.openArtifact(p, coreapi.ArtifactInfo{Name: "report.md", Kind: coreapi.ArtifactMarkdown})
	})
	id := wsDoc + ":" + file
	waitFor(t, f, func() bool { return p.ws.active == id })
	key := p.ws.key
	saved, ok := a.hub.Settings().Workspace(key.backend, key.tool, key.session)
	if !ok || saved.Active != id || len(saved.Tabs) != 2 || saved.Tabs[1].Opener != wsArtifacts {
		t.Fatalf("补齐路径后标签未保留：%+v", saved)
	}
	tester.Update(f.tt, func() {
		tab, _ := a.showWorkspaceFile(p, "", "other.md", false, 0)
		a.openWorkspace(p, wsPlan)
		a.resolveArtifactTab(p, tab, file)
	})
	if len(p.ws.tabs) != 3 || p.ws.active != wsPlan || p.ws.current().opener != id {
		t.Fatalf("重复路径没有合并或改变了当前标签：%+v", p.ws)
	}
}

func TestSubagentPageStackOpensFileAtLine(t *testing.T) {
	f, root := workspaceTestFiles(t)
	p, a := f.app.pane, f.app
	tester.Update(f.tt, func() {
		a.openAgentTree(p)
		a.openSubagent(p, "toolu_a1")
	})
	v := a.location().top.agent
	if v == nil {
		t.Fatal("缺少整页代理")
	}
	tester.Update(f.tt, func() { v.list.OnOpenFileAt("src/main.go", 121, 121) })
	waitFor(t, f, func() bool { d := a.location().top.doc; return d != nil && d.code.state != nil })
	d := a.location().top.doc
	if d.path != root+"/src/main.go" || d.code.state.CursorPos().Line != 120 || p.ws.visible() {
		t.Fatalf("文件位置或页栈错误：%s %v", d.path, d.code.state.CursorPos())
	}
	f.click(t, locales.WidgetBack())
	if a.location().top.agent != v {
		t.Fatal("没有返回原代理")
	}
	var job func()
	run := a.run
	a.run = func(fn func()) { job = fn }
	v.list.OnOpenFileAt("src/main.go", 42, 42)
	a.run = run
	f.click(t, locales.WidgetBack())
	if job == nil {
		t.Fatal("没有探测文件")
	}
	job()
	tester.Refresh(f.tt)
	if a.location().top.agentTree == nil || p.ws.visible() {
		t.Fatal("原详情关闭后仍然打开了预览")
	}
}

func TestSubagentWatchWaitsForPreviousRequest(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	p, a := f.app.pane, f.app
	tester.Update(f.tt, func() { a.workspaceAgent(p, "toolu_a1", true) })
	f.sent("conv.subagent")
	// 暂不让第一项的完成回调进窗口，后面的请求不能越过它。
	a.workspaceToggle(p)
	a.workspaceToggle(p)
	if got := f.sent("conv.subagent"); len(got) != 1 || !strings.Contains(got[0], `"watch":false`) {
		t.Fatalf("退订未完成就发了订阅：%v", got)
	}
	tester.Refresh(f.tt)
	if got := f.sent("conv.subagent"); len(got) != 1 || !strings.Contains(got[0], `"watch":true`) {
		t.Fatalf("未恢复最新订阅：%v", got)
	}
}

func TestSubagentWatchFollowsReplacedConversation(t *testing.T) {
	f := newChatFixture(t)
	f.click(t, "修登录页")
	p, a := f.app.pane, f.app
	f.push(`"session":"s1","loading_history":false`)
	tester.Update(f.tt, func() { a.workspaceAgent(p, "toolu_a1", true) })
	f.link().Push(`{"type":"conv.subagent","conv":"w1","tool_use_id":"toolu_a1","full":true,"items":[{"id":"a1","kind":"answer","text":"重连前"}]}`)
	f.tt.Frame()
	old := p.src.Conv
	for _, on := range []bool{false, true} {
		if err := f.hub.SetConnected(f.id, on); err != nil {
			t.Fatal(err)
		}
		tester.Refresh(f.tt)
	}
	f.push(`"session":"s1","loading_history":false`)
	if f.app.pane != p || p.src.Conv == old {
		t.Fatal("未在同一窗格更换连接")
	}
	if got := f.sent("conv.subagent"); len(got) != 1 || !strings.Contains(got[0], `"watch":true`) {
		t.Fatalf("重连后没有重新订阅：%v", got)
	}
	f.link().Push(`{"type":"conv.subagent","conv":"w1","tool_use_id":"toolu_a1","full":true,"items":[{"id":"a2","kind":"answer","text":"重连后"}]}`)
	f.tt.Frame()
	f.see(t, "重连后")
	f.notSee(t, "重连前")
}
