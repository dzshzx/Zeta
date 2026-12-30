package chatpage

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/hub/hubtest"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest/tester"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func workspaceTestFiles(t *testing.T) (*chatFixture, string) {
	t.Helper()
	f := newChatFixture(t)
	f.newChat(t)
	f.pushItems(`[{"kind":"answer","id":"a1","text":"检查 [main.go](file:///home/zeta/src/main.go#L121-L127) 的启动逻辑。"}]`)
	root := f.app.workspaceRoot(f.app.pane)
	if root == "" {
		t.Fatal("测试对话缺少工作目录")
	}
	f.devices.Handle("files.ls", func(_ *hubtest.ChatLink, c hubtest.Call) (json.RawMessage, error) {
		dir := c.Str("path")
		var entries []coreapi.DirEntry
		switch dir {
		case root:
			entries = []coreapi.DirEntry{{Name: "src", Dir: true, Kind: "dir"}, {Name: "README.md", Kind: "file"}}
		case root + "/src":
			entries = []coreapi.DirEntry{{Name: "main.go", Kind: "file"}, {Name: "retry.go", Kind: "file"}}
		default:
			return nil, hubtest.Refuse("找不到目录", coreapi.FileMissing)
		}
		return hubtest.JSON(coreapi.Listing{Path: dir, Total: len(entries), Entries: entries})
	})
	f.devices.Handle("files.stat", func(_ *hubtest.ChatLink, c hubtest.Call) (json.RawMessage, error) {
		kind := coreapi.ArtifactText
		if strings.HasSuffix(c.Str("path"), ".md") {
			kind = coreapi.ArtifactMarkdown
		}
		return hubtest.JSON(coreapi.FileStat{Path: c.Str("path"), Kind: kind})
	})
	f.devices.Handle("files.read", func(_ *hubtest.ChatLink, c hubtest.Call) (json.RawMessage, error) {
		if strings.HasSuffix(c.Str("path"), ".md") {
			return hubtest.JSON(coreapi.FilePreview{Text: "# 使用说明\n\n这是工作区里的文档。"})
		}
		var body strings.Builder
		body.WriteString("package main\n\n")
		for i := 3; i <= 405; i++ {
			fmt.Fprintf(&body, "var value%d = %d\n", i, i)
		}
		return hubtest.JSON(coreapi.FilePreview{Text: body.String(), Size: int64(body.Len())})
	})
	return f, root
}

func TestWorkspaceFilesExpandPreviewKeepAndReveal(t *testing.T) {
	f, root := workspaceTestFiles(t)
	p := f.app.pane
	f.app.openWorkspace(p, wsFiles)
	tester.Refresh(f.tt)
	waitFor(t, f, func() bool { return f.shows("src") })
	f.notSee(t, "retry.go")
	f.click(t, "src")
	waitFor(t, f, func() bool { return f.shows("retry.go") })
	f.click(t, "retry.go")
	waitFor(t, f, func() bool { return p.ws.current().top().doc != nil && p.ws.current().top().doc.code.state != nil })
	tmp := p.ws.current()
	if !tmp.preview || tmp.path != root+"/src/retry.go" {
		t.Fatalf("文件树未开临时标签：%+v", tmp)
	}
	f.app.workspaceFileNavigation(p, tmp)
	tester.Refresh(f.tt)
	f.see(t, "retry.go")
	f.click(t, "README.md")
	waitFor(t, f, func() bool { return f.shows("使用说明") })
	if p.ws.byID(tmp.id) != nil || len(p.ws.tabs) != 2 {
		t.Fatalf("未替换临时预览：%v", p.ws.tabs)
	}
	f.click(t, locales.WsFileKeep())
	if p.ws.current().preview {
		t.Fatal("点击保留后仍是临时页")
	}
	f.app.workspaceFile(p, "src/main.go", 202, true)
	tester.Refresh(f.tt)
	waitFor(t, f, func() bool { return f.shows(locales.WsFileLine(202)) })
	doc := p.ws.current().top().doc
	if len(p.ws.tabs) != 3 || doc.code.state.CursorPos().Line != 201 || !doc.code.state.ReadOnly {
		t.Fatal("定位源码应保留其他标签并停在第 202 行")
	}
	f.app.workspaceFile(p, root+"/src/main.go", 27, false)
	tester.Refresh(f.tt)
	if p.ws.current().preview || p.ws.current().top().doc != doc || doc.code.state.CursorPos().Line != 26 {
		t.Fatal("重复打开同一路径必须复用并更新行号")
	}
	f.click(t, locales.WsFileReveal())
	waitFor(t, f, func() bool { return p.ws.current().kind == wsFiles && f.shows("retry.go") })
	f.click(t, locales.WsFileCollapse())
	f.notSee(t, "retry.go")
	f.app.workspaceSelect(p, wsDoc+":"+root+"/src/main.go")
	tester.Refresh(f.tt)
	f.click(t, locales.WsFileReveal())
	waitFor(t, f, func() bool { return f.shows("retry.go") })
	if p.ws.current().files.selected != root+"/src/main.go" {
		t.Fatal("重新展开后应选中定位的文件")
	}
}

func TestWorkspaceFilesMarkdownAnchorAndRestore(t *testing.T) {
	f, _ := workspaceTestFiles(t)
	p := f.app.pane
	clickLink(t, f.tt, "main.go")
	waitFor(t, f, func() bool { return f.shows(locales.WsFileLineRange(121, 127)) })
	tab := p.ws.current()
	code := tab.top().doc.code.state
	if tab.preview || code.CursorPos().Line != 120 {
		t.Fatalf("聊天链接未定位到首行：%v", code.CursorPos())
	}
	if len(code.LineBackgrounds) != 1 || code.LineBackgrounds[0].First != 120 || code.LineBackgrounds[0].Last != 126 {
		t.Fatalf("未标亮目标行范围：%v", code.LineBackgrounds)
	}
	f.app.workspaceClose(p, tab.id)
	f.app.workspaceRestore(p)
	tester.Refresh(f.tt)
	waitFor(t, f, func() bool { return p.ws.current().top().doc != nil && p.ws.current().top().doc.code.state != nil })
	if fresh := p.ws.current(); fresh == tab || fresh.id != tab.id || fresh.top().doc.code.state == code {
		t.Fatal("恢复标签应重新从主机读取内容")
	}
	f.app.workspaceFile(p, tab.path, 2000, false)
	tester.Refresh(f.tt)
	f.see(t, locales.WsFileLineMissing(2000))
}

func TestWorkspaceFilesLateResponseDoesNotSelectOrResurrect(t *testing.T) {
	f, root := workspaceTestFiles(t)
	p := f.app.pane
	var jobs []func()
	run := f.app.run
	f.app.run = func(fn func()) { jobs = append(jobs, fn) }
	f.app.workspaceFile(p, "src/main.go", 1, true)
	f.app.workspaceFile(p, "src/retry.go", 2, true)
	f.app.openWorkspace(p, wsArtifacts)
	f.app.run = run
	if len(jobs) != 2 {
		t.Fatalf("应有两次文件查询，实际 %d", len(jobs))
	}
	jobs[1]()
	jobs[0]()
	tester.Refresh(f.tt)
	waitFor(t, f, func() bool { return p.ws.byID(wsDoc+":"+root+"/src/retry.go").top().doc.content != nil })
	if p.ws.current().kind != wsArtifacts || p.ws.byID(wsDoc+":"+root+"/src/main.go") != nil {
		t.Fatal("晚到的结果抢走焦点或重新打开已替换的标签")
	}
}

func TestWorkspaceFilesClickInEditorKeepsPreview(t *testing.T) {
	f, _ := workspaceTestFiles(t)
	p := f.app.pane
	f.app.workspaceFile(p, "src/main.go", 1, true)
	tester.Refresh(f.tt)
	waitFor(t, f, func() bool { return f.shows(locales.WsFileLine(1)) })
	b, ok := f.tt.AccessByRole(ui.RoleTextField, "main.go")
	if !ok {
		t.Fatalf("找不到源码编辑器：%v", f.tt.Texts())
	}
	f.tt.ClickAt(b.Bounds.Center())
	f.tt.Frame()
	if p.ws.current().preview {
		t.Fatal("点击文档内容后未转为常驻")
	}
}

func TestWorkspaceFilesLongDirectoryRevealAndReload(t *testing.T) {
	f, root := workspaceTestFiles(t)
	p := f.app.pane
	calls := 0
	f.devices.Handle("files.ls", func(_ *hubtest.ChatLink, c hubtest.Call) (json.RawMessage, error) {
		calls++
		if calls == 1 {
			return nil, hubtest.Refuse("读取失败", coreapi.FileDenied)
		}
		entries := make([]coreapi.DirEntry, 2000)
		for i := range entries {
			entries[i] = coreapi.DirEntry{Name: fmt.Sprintf("example-%04d.go", i), Kind: "file"}
		}
		return hubtest.JSON(coreapi.Listing{Path: c.Str("path"), Entries: entries, Total: 2010, Truncated: true})
	})
	f.app.openWorkspace(p, wsFiles)
	tester.Refresh(f.tt)
	waitFor(t, f, func() bool { return f.shows(locales.CommonRetry()) })
	f.click(t, locales.CommonRetry())
	waitFor(t, f, func() bool { return f.shows("example-0000.go") })
	if f.shows("example-1999.go") {
		t.Fatal("长目录不应一次挂载所有条目")
	}
	f.app.workspaceFile(p, root+"/example-1999.go", 1, false)
	tester.Refresh(f.tt)
	waitFor(t, f, func() bool { return f.shows(locales.WsFileLine(1)) })
	f.click(t, locales.WsFileReveal())
	waitFor(t, f, func() bool { return f.shows("example-1999.go") })
	f.see(t, locales.WsFileMore(2010))
	if calls != 2 {
		t.Fatalf("切换标签时重复请求目录：%d", calls)
	}
}

func TestWorkspaceFilesHTMLKeepsSessionUntilReplaced(t *testing.T) {
	f, root := workspaceTestFiles(t)
	p := f.app.pane
	f.devices.DownloadFiles = map[string][]byte{root + "/report.html": []byte("<p>预览</p>")}
	f.devices.Handle("files.stat", func(_ *hubtest.ChatLink, c hubtest.Call) (json.RawMessage, error) {
		kind := coreapi.ArtifactText
		if strings.HasSuffix(c.Str("path"), ".html") {
			kind = coreapi.ArtifactHTML
		}
		return hubtest.JSON(coreapi.FileStat{Path: c.Str("path"), Kind: kind})
	})
	wv := &fakePreviewWebView{}
	f.app.newWebView = func(opts mygo.WebViewOptions) (previewWebView, error) { wv.opts = opts; return wv, nil }
	tester.Update(f.tt, func() { f.app.workspaceFile(p, "report.html", 0, true) })
	waitFor(t, f, func() bool { web := p.ws.current().top().web; return web != nil && web.sess != nil })
	first := p.ws.current()
	sess := first.top().web.sess
	tester.Update(f.tt, func() { f.app.openWorkspace(p, wsFiles) })
	tester.Update(f.tt, func() { f.app.workspaceFile(p, "report.html", 0, true) })
	if p.ws.current() != first || first.top().web.sess != sess {
		t.Fatal("切换标签不应重开网页")
	}
	tester.Update(f.tt, func() { f.app.workspaceFile(p, "src/main.go", 10, true) })
	waitFor(t, f, func() bool { return f.shows(locales.WsFileLine(10)) })
	if _, destroyed := wv.snapshot(); destroyed != 1 || first.top().web.sess != nil {
		t.Fatalf("被替换的网页资源未释放，销毁次数：%d", destroyed)
	}
}

func TestWorkspaceFilesContextMenuSeparatesFilesAndFolders(t *testing.T) {
	f, root := workspaceTestFiles(t)
	p := f.app.pane
	f.app.openWorkspace(p, wsFiles)
	tester.Refresh(f.tt)
	waitFor(t, f, func() bool { return f.shows("README.md") && f.shows("src") })

	// 文件行提供「复制路径」后紧跟「复制文件名」
	f.tt.SetClipboard("")
	if err := f.tt.RightClick("README.md"); err != nil {
		t.Fatalf("右键文件行 README.md：%v", err)
	}
	fileMenu := uitest.MenuItems(f.tt)
	pathIdx := slices.Index(fileMenu, locales.ChatCopyFilePath())
	nameIdx := slices.Index(fileMenu, locales.ChatCopyFileName())
	if pathIdx < 0 || nameIdx != pathIdx+1 {
		t.Fatalf("文件行右键菜单顺序错误：%q", fileMenu)
	}
	if err := uitest.ChooseMenuItem(f.tt, locales.ChatCopyFileName()); err != nil {
		t.Fatal(err)
	}
	f.tt.Frame()
	if got := f.tt.Clipboard(); got != "README.md" {
		t.Fatalf("文件行复制文件名 = %q, want README.md", got)
	}

	// 目录行已知是目录，即使路径无尾随斜杠也仅提供「复制路径」
	f.tt.SetClipboard("")
	if err := f.tt.RightClick("src"); err != nil {
		t.Fatalf("右键目录行 src：%v", err)
	}
	folderMenu := uitest.MenuItems(f.tt)
	if !slices.Contains(folderMenu, locales.ChatCopyFilePath()) || slices.Contains(folderMenu, locales.ChatCopyFileName()) {
		t.Fatalf("目录行右键菜单不应包含复制文件名：%q", folderMenu)
	}
	if err := uitest.ChooseMenuItem(f.tt, locales.ChatCopyFilePath()); err != nil {
		t.Fatal(err)
	}
	f.tt.Frame()
	if got := f.tt.Clipboard(); got != root+"/src" {
		t.Fatalf("目录行复制路径 = %q, want %q", got, root+"/src")
	}

	// 工作区根路径头已知是目录，仅提供「复制路径」
	f.tt.SetClipboard("")
	if err := f.tt.RightClick(root); err != nil {
		t.Fatalf("右键工作区根路径 %q：%v", root, err)
	}
	rootMenu := uitest.MenuItems(f.tt)
	if !slices.Contains(rootMenu, locales.ChatCopyFilePath()) || slices.Contains(rootMenu, locales.ChatCopyFileName()) {
		t.Fatalf("工作区根路径右键菜单不应包含复制文件名：%q", rootMenu)
	}
	uitest.CloseMenu(f.tt)
}

func TestWorkspaceFilesCollapseAllResetsScrollToTop(t *testing.T) {
	f, root := workspaceTestFiles(t)
	p := f.app.pane
	rootEntries := make([]coreapi.DirEntry, 0, 40)
	rootEntries = append(rootEntries, coreapi.DirEntry{Name: "dir-00", Dir: true, Kind: "dir"})
	for i := 1; i <= 39; i++ {
		rootEntries = append(rootEntries, coreapi.DirEntry{Name: fmt.Sprintf("file-%02d.go", i), Kind: "file"})
	}
	childEntries := make([]coreapi.DirEntry, 0, 30)
	for i := 0; i < 30; i++ {
		childEntries = append(childEntries, coreapi.DirEntry{Name: fmt.Sprintf("child-%02d.go", i), Kind: "file"})
	}
	f.devices.Handle("files.ls", func(_ *hubtest.ChatLink, c hubtest.Call) (json.RawMessage, error) {
		dir := c.Str("path")
		switch dir {
		case root:
			return hubtest.JSON(coreapi.Listing{Path: dir, Total: len(rootEntries), Entries: rootEntries})
		case root + "/dir-00":
			return hubtest.JSON(coreapi.Listing{Path: dir, Total: len(childEntries), Entries: childEntries})
		default:
			return nil, hubtest.Refuse("找不到目录", coreapi.FileMissing)
		}
	})

	f.app.openWorkspace(p, wsFiles)
	tester.Refresh(f.tt)
	waitFor(t, f, func() bool { return f.shows("dir-00") })
	f.click(t, "dir-00")
	waitFor(t, f, func() bool { return f.shows("child-00.go") })

	tree, ok := f.tt.AccessByRole(ui.RoleList, locales.WsFileTree())
	if !ok || tree.Bounds.Empty() {
		t.Fatalf("找不到文件树视口：ok=%v bounds=%v", ok, tree.Bounds)
	}
	vp := tree.Bounds
	for range 12 {
		f.tt.Scroll(vp.Center(), 0, 400)
	}
	f.tt.Frame()

	files := p.ws.current().files
	if files.scroll.Y() <= 0 {
		t.Fatalf("折叠前未向下滚动：scroll.Y=%v MaxY=%v", files.scroll.Y(), files.scroll.MaxY())
	}
	if dir, ok := f.tt.AccessByRole(ui.RoleButton, "dir-00"); ok && !dir.UnclippedBounds.Intersect(vp).Empty() {
		t.Fatalf("折叠前 dir-00 仍在视口 %v 内（Bounds=%v, UnclippedBounds=%v）", vp, dir.Bounds, dir.UnclippedBounds)
	}

	f.click(t, locales.WsFileCollapse())
	f.tt.Frame()

	scroll := p.ws.current().files.scroll
	if scroll.Y() != 0 {
		t.Errorf("全部收起后未回到顶部：scroll.Y=%v MaxY=%v", scroll.Y(), scroll.MaxY())
	}
	dir, ok := f.tt.AccessByRole(ui.RoleButton, "dir-00")
	if !ok {
		t.Fatalf("全部收起后未找到 dir-00（视口 %v）", vp)
	}
	u := dir.UnclippedBounds
	if dir.Bounds.Empty() || u.Empty() || u.X < vp.X-0.5 || u.Y < vp.Y-0.5 || u.X+u.W > vp.X+vp.W+0.5 || u.Y+u.H > vp.Y+vp.H+0.5 {
		t.Fatalf("全部收起后 dir-00 未完整落在文件树视口 %v 内（Bounds=%v, UnclippedBounds=%v, scroll.Y=%v）", vp, dir.Bounds, u, scroll.Y())
	}
}
