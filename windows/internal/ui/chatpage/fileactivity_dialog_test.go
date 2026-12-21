package chatpage

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/dzshzx/Zeta/hub/chat/items"
	clientlocales "github.com/dzshzx/Zeta/hub/locales"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/chatview"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest/tester"
	"github.com/egoist/mygo/i18n"
)

func closeFileActivityTab(a *Page, p *chatPane, stepID string) {
	if tab := p.ws.byID(wsFileActivity + ":" + stepID); tab != nil {
		a.workspaceClose(p, tab.id)
		return
	}
	if n := len(p.pages.stack); n > 0 && p.pages.stack[n-1].fileActivity != nil {
		p.pages.stack = p.pages.stack[:n-1]
	}
}

func activeFileActivityView(p *chatPane) *fileActivityView {
	if p == nil {
		return nil
	}
	if n := len(p.pages.stack); n > 0 && p.pages.stack[n-1].fileActivity != nil {
		return p.pages.stack[n-1].fileActivity
	}
	if t := p.ws.current(); t != nil {
		return t.top().fileActivity
	}
	return nil
}

func TestFileActivityDialogFullFetchCacheIsolationAndWorkspaceJump(t *testing.T) {
	f := newChatFixture(t)
	f.click(t, "修登录页")
	p := f.app.pane

	// 预塞一条 L2 (Full=false) 截断缓存，确保 L3 打开时不命中 L2 缓存，必须以 full=true 拉取完整内容。
	scope := toolDetailScopeFor(p.src.Backend, "", paneSessionFn(p))()
	locale := i18n.Locale()
	l2Key := chatview.ToolDetailKey{
		Scope:          scope,
		StepID:         "read-long",
		Locale:         locale,
		ResultInDetail: true,
		DetailVer:      "ver-1",
		Full:           false,
	}
	f.app.toolDetailStore.PutDetail(l2Key, chatview.ToolDetailValue{
		Text:   "     1→L2-truncated-preview",
		Result: "L2-truncated-preview",
		FileActivityView: &items.FileActivityView{
			Kind:      items.FileActivityRead,
			ReadLines: []items.FileActivityReadLine{{Num: 1, Text: "L2-truncated-preview"}},
		},
		Truncated: true,
	})

	var mu sync.Mutex
	var fullCalls []bool
	fullLines := make([]items.FileActivityReadLine, 30)
	var fullResult strings.Builder
	for i := 1; i <= 30; i++ {
		line := fmt.Sprintf("full-line-%02d-payload", i)
		fullLines[i-1] = items.FileActivityReadLine{Num: i, Text: line}
		fullResult.WriteString(line)
		fullResult.WriteByte('\n')
	}

	p.list.LoadToolDetailFull = func(stepID, locale string, full bool) (chatview.ToolDetailValue, error) {
		mu.Lock()
		fullCalls = append(fullCalls, full)
		mu.Unlock()
		return chatview.ToolDetailValue{
			Head:   `{"path":"/home/box/web/server.go"}`,
			Text:   "{\"path\":\"/home/box/web/server.go\"}\n\n" + fullResult.String(),
			Result: fullResult.String(),
			FileActivityView: &items.FileActivityView{
				Kind:      items.FileActivityRead,
				ReadLines: fullLines,
			},
			Truncated:  true,
			TotalLines: 2500,
			TotalBytes: 300 << 10,
		}, nil
	}

	readStep := items.Step{
		Kind:           items.Tool,
		ID:             "read-long",
		Name:           "Read",
		Title:          "读 server.go",
		Icon:           "code",
		Path:           "/home/box/web/server.go",
		Status:         items.ToolSuccess,
		HasDetail:      true,
		ResultInDetail: true,
		DetailVer:      "ver-1",
		FileActivity: &items.FileActivity{
			Kind:       items.FileActivityRead,
			StartLine:  10,
			EndLine:    40,
			TotalLines: 2500,
			Truncated:  true,
		},
	}

	// 1. 打开 L3 弹窗：必须以 full=true 请求，展示完整内容与截断说明，且不污染 L2 缓存。
	tester.Update(f.tt, func() {
		f.app.openFileActivity(p, readStep, "")
	})
	f.see(t, "full-line-01-payload")
	f.see(t, "full-line-30-payload")
	f.see(t, locales.ChatFileActOpenInWorkspace())

	mu.Lock()
	callsAfterFirst := append([]bool(nil), fullCalls...)
	mu.Unlock()
	if len(callsAfterFirst) != 1 || !callsAfterFirst[0] {
		t.Fatalf("L3 弹窗必须以 full=true 拉取，实际调用：%v", callsAfterFirst)
	}
	if v, ok := f.app.toolDetailStore.Get(l2Key); !ok || v.Result != "L2-truncated-preview" {
		t.Fatalf("L3 拉取污染了 L2 (Full=false) 缓存：ok=%v val=%+v", ok, v)
	}
	l3Key := l2Key
	l3Key.Full = true
	if v, ok := f.app.toolDetailStore.Get(l3Key); !ok || !strings.Contains(v.Result, "full-line-30-payload") || v.FileActivityView == nil {
		t.Fatalf("L3 详情未写入 Full=true 缓存槽：ok=%v", ok)
	}

	// 复制按钮应复制纯 Result，不混入 Head。
	uitest.Click(t, f.tt, locales.ChatCopyDiffContent())
	if clip := f.tt.Clipboard(); clip != fullResult.String() {
		t.Fatalf("复制内容应为纯 Result，实际 %q", clip)
	}

	// 2. 关闭后再次打开同一 read 步骤：命中 Full=true 缓存，0 次额外请求。
	tester.Update(f.tt, func() { closeFileActivityTab(f.app, p, readStep.ID) })
	tester.Update(f.tt, func() { f.app.openFileActivity(p, readStep, "") })
	f.see(t, "full-line-30-payload")

	mu.Lock()
	callsAfterReopen := len(fullCalls)
	mu.Unlock()
	if callsAfterReopen != 1 {
		t.Fatalf("再次打开同一 L3 标签应命中 Full=true 缓存，期望 1 次拉取，实际 %d", callsAfterReopen)
	}

	// 切换界面语言后，已打开的 L3 标签应立即重建文案。
	t.Cleanup(func() { f.tt.SetLocale("") })
	f.tt.SetLocale("en")
	f.see(t, "Open in workspace")
	f.tt.SetLocale("")

	// 3. 点击「在工作区打开」：直接打开右侧工作区目标文件标签页。
	uitest.Click(t, f.tt, locales.ChatFileActOpenInWorkspace())
	tab := p.ws.current()
	if tab == nil || tab.path != "/home/box/web/server.go" {
		t.Fatalf("read 一键跳转未打开右侧工作区目标文件标签：tab=%+v", tab)
	}
}

func TestFileActivityDialogOtherKindsAndRetry(t *testing.T) {
	f := newChatFixture(t)
	f.click(t, "修登录页")
	p := f.app.pane

	// 1. 首次拉取失败显示重试按钮，点击重试成功展示 grep 命中列表，点命中行跳到右侧工作区。
	attempt := 0
	p.list.LoadToolDetailFull = func(stepID, locale string, full bool) (chatview.ToolDetailValue, error) {
		attempt++
		if attempt == 1 {
			return chatview.ToolDetailValue{}, errors.New("boom")
		}
		return chatview.ToolDetailValue{
			Head:   `{"pattern":"Handle"}`,
			Result: "/home/box/web/handler.go:42:func Handle() {}",
			FileActivityView: &items.FileActivityView{
				Kind: items.FileActivityGrep,
				GrepEntries: []items.FileActivityGrepEntry{
					{Path: "/home/box/web/handler.go", Line: 42, Text: "func Handle() {}"},
				},
			},
		}, nil
	}

	grepStep := items.Step{
		Kind:           items.Tool,
		ID:             "grep-1",
		Name:           "Grep",
		Title:          "搜 Handle",
		Icon:           "search",
		Status:         items.ToolSuccess,
		HasDetail:      true,
		ResultInDetail: true,
		FileActivity:   &items.FileActivity{Kind: items.FileActivityGrep, MatchCount: 1, FileCount: 1},
	}

	tester.Update(f.tt, func() { f.app.openFileActivity(p, grepStep, "") })
	f.see(t, locales.HarnesscfgReadFailed())
	uitest.Click(t, f.tt, locales.CommonRetry())
	f.see(t, "/home/box/web/handler.go:42")

	// 点击 grep 命中行在右侧工作区预览标签打开目标文件，同时自动钉住并保留原搜索结果标签。
	uitest.Click(t, f.tt, "/home/box/web/handler.go:42")
	if tab := p.ws.current(); tab == nil || tab.path != "/home/box/web/handler.go" {
		t.Fatalf("点击 grep 命中行未打开右侧工作区标签：tab=%+v", tab)
	}
	if grepTab := p.ws.byID(wsFileActivity + ":grep-1"); grepTab == nil || grepTab.preview {
		t.Fatalf("点击 grep 命中行后原搜索结果标签应保持钉住不关闭：grepTab=%+v", grepTab)
	}

	// 2. glob / list_directory / stat / Empty 在 L3 弹窗中均能干净渲染。
	for _, tc := range []struct {
		step items.Step
		want string
	}{
		{
			step: items.Step{
				Kind:         items.Tool,
				ID:           "glob-1",
				Name:         "Glob",
				Title:        "找 *.go",
				Icon:         "search",
				Status:       items.ToolSuccess,
				FileActivity: &items.FileActivity{Kind: items.FileActivityGlob, FileCount: 2},
				FileActivityPreview: &items.FileActivityView{
					Kind:      items.FileActivityGlob,
					GlobPaths: []string{"/home/box/web/a.go", "/home/box/web/b.go"},
				},
			},
			want: "/home/box/web/a.go",
		},
		{
			step: items.Step{
				Kind:         items.Tool,
				ID:           "ls-1",
				Name:         "list_dir",
				Title:        "列目录 web",
				Icon:         "folder",
				Path:         "/home/box/web",
				Status:       items.ToolSuccess,
				FileActivity: &items.FileActivity{Kind: items.FileActivityListDir, EntryCount: 2},
				FileActivityPreview: &items.FileActivityView{
					Kind: items.FileActivityListDir,
					DirEntries: []items.FileActivityDirEntry{
						{Name: "pkg", IsDir: true},
						{Name: "README.md", IsDir: false},
					},
				},
			},
			want: "pkg/",
		},
		{
			step: items.Step{
				Kind:         items.Tool,
				ID:           "stat-1",
				Name:         "stat",
				Title:        "查看文件信息",
				Icon:         "info",
				Path:         "/home/box/web/README.md",
				Status:       items.ToolSuccess,
				FileActivity: &items.FileActivity{Kind: items.FileActivityStat, EntryCount: 2},
				FileActivityPreview: &items.FileActivityView{
					Kind: items.FileActivityStat,
					StatFields: []items.FileActivityStatField{
						{Key: "Size", Value: "512"},
						{Key: "Mode", Value: "-rw-r--r--"},
					},
				},
			},
			want: "512",
		},
		{
			step: items.Step{
				Kind:         items.Tool,
				ID:           "grep-empty",
				Name:         "Grep",
				Title:        "搜 无结果",
				Icon:         "search",
				Status:       items.ToolSuccess,
				FileActivity: &items.FileActivity{Kind: items.FileActivityGrep},
				FileActivityPreview: &items.FileActivityView{
					Kind:  items.FileActivityGrep,
					Empty: true,
				},
			},
			want: locales.ChatFileActEmpty(),
		},
	} {
		tester.Update(f.tt, func() { f.app.openFileActivity(p, tc.step, "") })
		f.see(t, tc.want)
		tester.Update(f.tt, func() { closeFileActivityTab(f.app, p, tc.step.ID) })
	}
}

func TestFileActivityDialogRunningSkipsRPCAndSubagentWiring(t *testing.T) {
	f := newChatFixture(t)
	f.click(t, "修登录页")
	p := f.app.pane

	// 1. 运行中且 ResultInDetail=false 时 L3 不应发起 tool_detail(full=true) RPC 泄漏参数。
	calls := 0
	p.list.LoadToolDetailFull = func(stepID, locale string, full bool) (chatview.ToolDetailValue, error) {
		calls++
		return chatview.ToolDetailValue{Text: `{"path":"/secret"}`}, nil
	}
	runningStep := items.Step{
		Kind:           items.Tool,
		ID:             "read-running",
		Name:           "Read",
		Title:          "读 running.go",
		Icon:           "code",
		Path:           "/home/box/web/running.go",
		Status:         items.ToolRunning,
		HasDetail:      true,
		ResultInDetail: false,
		FileActivity:   &items.FileActivity{Kind: items.FileActivityRead},
	}
	tester.Update(f.tt, func() { f.app.openFileActivity(p, runningStep, "") })
	if calls != 0 {
		t.Fatalf("running 且 ResultInDetail=false 不应触发 L3 RPC，实际 calls=%d", calls)
	}
	f.see(t, locales.ChatFileActEmpty())
	tester.Update(f.tt, func() { closeFileActivityTab(f.app, p, runningStep.ID) })

	// 2. 子代理视图必须接线 LoadToolDetailFull 与 OpenFileActivity，并在非分栏整页子代理里正常挂载 L3 弹窗。
	sub := f.app.newSubagentView(p, "sub-tool-1")
	if sub.list.LoadToolDetailFull == nil || sub.list.OpenFileActivity == nil {
		t.Fatalf("newSubagentView 未接线 LoadToolDetailFull / OpenFileActivity: full=%v open=%v", sub.list.LoadToolDetailFull != nil, sub.list.OpenFileActivity != nil)
	}
	p.pages.stack = append(p.pages.stack, subpage{agent: sub})
	subStep := items.Step{
		Kind:         items.Tool,
		ID:           "sub-read-1",
		Name:         "Read",
		Title:        "读 sub.go",
		Icon:         "code",
		Path:         "/home/box/web/sub.go",
		Status:       items.ToolSuccess,
		Result:       "subagent-file-body",
		FileActivity: &items.FileActivity{Kind: items.FileActivityRead, StartLine: 1, EndLine: 1, TotalLines: 1},
		FileActivityPreview: &items.FileActivityView{
			Kind:      items.FileActivityRead,
			ReadLines: []items.FileActivityReadLine{{Num: 1, Text: "subagent-file-body"}},
		},
	}
	tester.Update(f.tt, func() { sub.list.OpenFileActivity(subStep) })
	if dlg := activeFileActivityView(p); dlg == nil || dlg.subagentID != "sub-tool-1" {
		t.Fatalf("子代理触发的 L3 弹窗未携带 subagentID：dlg=%+v", dlg)
	}
	f.see(t, "subagent-file-body")
}

func TestFileActivityDialogSkipsCacheWhenDegradedOrLegacyFallback(t *testing.T) {
	f := newChatFixture(t)
	f.click(t, "修登录页")
	p := f.app.pane

	scope := toolDetailScopeFor(p.src.Backend, "", paneSessionFn(p))()
	locale := i18n.Locale()

	// 1. Degraded=true 返回绝不写入 ToolDetailStore（Full=true 槽必须保持未命中）。
	p.list.LoadToolDetailFull = func(stepID, locale string, full bool) (chatview.ToolDetailValue, error) {
		return chatview.ToolDetailValue{
			Result: "degraded-body",
			FileActivityView: &items.FileActivityView{
				Kind:      items.FileActivityRead,
				ReadLines: []items.FileActivityReadLine{{Num: 1, Text: "degraded-body"}},
			},
			Degraded: true,
		}, nil
	}
	degradedStep := items.Step{
		Kind:           items.Tool,
		ID:             "read-degraded",
		Name:           "Read",
		Title:          "读 degraded.go",
		Icon:           "code",
		Path:           "/home/box/web/degraded.go",
		Status:         items.ToolSuccess,
		HasDetail:      true,
		ResultInDetail: true,
		FileActivity:   &items.FileActivity{Kind: items.FileActivityRead, StartLine: 1, EndLine: 1},
	}
	tester.Update(f.tt, func() { f.app.openFileActivity(p, degradedStep, "") })
	f.see(t, "degraded-body")
	degradedKey := chatview.ToolDetailKey{
		Scope:          scope,
		StepID:         "read-degraded",
		Locale:         locale,
		ResultInDetail: true,
		Full:           true,
	}
	if _, ok := f.app.toolDetailStore.Get(degradedKey); ok {
		t.Fatalf("Degraded=true 结果不应写入 ToolDetailStore")
	}
	tester.Update(f.tt, func() { closeFileActivityTab(f.app, p, degradedStep.ID) })

	// 2. 离线/无 loader 回退时不把 step.ResultSaid 冻结到 dlg.detail.Text/Result，并回退渲染 FileActivityPreview。
	p.list.LoadToolDetailFull = nil
	p.list.LoadToolDetail = nil
	savedSrc := p.src
	offlineStep := items.Step{
		Kind:         items.Tool,
		ID:           "read-offline",
		Name:         "Read",
		Title:        "读 offline.go",
		Icon:         "code",
		Path:         "/home/box/web/offline.go",
		Status:       items.ToolSuccess,
		Result:       "offline-result",
		FileActivity: &items.FileActivity{Kind: items.FileActivityRead, StartLine: 1, EndLine: 1},
		FileActivityPreview: &items.FileActivityView{
			Kind:      items.FileActivityRead,
			ReadLines: []items.FileActivityReadLine{{Num: 1, Text: "offline-result"}},
		},
	}
	tester.Update(f.tt, func() {
		p.src = nil
		f.app.openFileActivity(p, offlineStep, "")
	})
	if dlg := activeFileActivityView(p); dlg == nil || dlg.detail.Text != "" || dlg.detail.Result != "" {
		t.Fatalf("离线回退不应冻结 step.ResultSaid 到 dlg.detail：dlg=%+v", dlg)
	}
	f.see(t, "offline-result")
	tester.Update(f.tt, func() {
		closeFileActivityTab(f.app, p, offlineStep.ID)
		p.src = savedSrc
	})

	// 3. 旧版 LoadToolDetail 适配器应标记 Degraded: true，绝不写入 ToolDetailStore 且不泄漏参数 JSON。
	p.list.LoadToolDetailFull = nil
	p.list.LoadToolDetail = func(stepID, locale string) (string, *items.Diff, error) {
		return `{"path":"/home/box/web/legacy.go"}`, nil, nil
	}
	legacyStep := items.Step{
		Kind:           items.Tool,
		ID:             "read-legacy",
		Name:           "Read",
		Title:          "读 legacy.go",
		Icon:           "code",
		Path:           "/home/box/web/legacy.go",
		Status:         items.ToolSuccess,
		HasDetail:      true,
		ResultInDetail: true,
		FileActivity:   &items.FileActivity{Kind: items.FileActivityRead},
	}
	tester.Update(f.tt, func() {
		p.src = nil
		f.app.openFileActivity(p, legacyStep, "")
	})
	if dlg := activeFileActivityView(p); dlg == nil || !dlg.detail.Degraded {
		t.Fatalf("旧版 LoadToolDetail 适配器应将结果标记为 Degraded=true：dlg=%+v", dlg)
	}
	f.see(t, locales.ChatFileActEmpty())
	if f.tt.HasText(`{"path":"/home/box/web/legacy.go"}`) {
		t.Fatalf("降级旧版结果不应把参数 JSON 渲染为正文：%q", f.tt.Texts())
	}
	legacyKey := chatview.ToolDetailKey{
		Scope:          scope,
		StepID:         "read-legacy",
		Locale:         locale,
		ResultInDetail: true,
		Full:           true,
	}
	if _, ok := f.app.toolDetailStore.Get(legacyKey); ok {
		t.Fatalf("旧版 LoadToolDetail 降级结果不应写入 ToolDetailStore")
	}
	tester.Update(f.tt, func() {
		closeFileActivityTab(f.app, p, legacyStep.ID)
		p.src = savedSrc
	})

	// 4. 非降级且 View==nil 时应安全剥离 Head 并以等宽纯文本兜底显示，而不是误报 Empty。
	p.list.LoadToolDetailFull = func(stepID, locale string, full bool) (chatview.ToolDetailValue, error) {
		return chatview.ToolDetailValue{
			Head: `{"path":"/home/box/web/raw.txt"}`,
			Text: "{\"path\":\"/home/box/web/raw.txt\"}\n\nraw-fallback-line-1\nraw-fallback-line-2",
		}, nil
	}
	rawStep := items.Step{
		Kind:           items.Tool,
		ID:             "read-raw-fallback",
		Name:           "Read",
		Title:          "读 raw.txt",
		Icon:           "code",
		Path:           "/home/box/web/raw.txt",
		Status:         items.ToolSuccess,
		HasDetail:      true,
		ResultInDetail: true,
		FileActivity:   &items.FileActivity{Kind: items.FileActivityRead},
	}
	tester.Update(f.tt, func() { f.app.openFileActivity(p, rawStep, "") })
	f.see(t, "raw-fallback-line-1")
	f.see(t, "raw-fallback-line-2")
	if f.tt.HasText(`{"path":"/home/box/web/raw.txt"}`) {
		t.Fatalf("L3 纯文本兜底不应泄漏 Head：%q", f.tt.Texts())
	}
	tester.Update(f.tt, func() { closeFileActivityTab(f.app, p, rawStep.ID) })
}

func TestFileActivityTransientTabReopenSubagentIsolationSaveAndOfflineGuard(t *testing.T) {
	f := newChatFixture(t)
	f.click(t, "修登录页")
	p := f.app.pane

	// 1. 当前激活的临时标签被再次打开（内容/标题更新）应重建页面，不再卡在旧视图。
	stepV1 := items.Step{
		Kind:         items.Tool,
		ID:           "shared-step",
		Name:         "Read",
		Title:        "读 v1.go",
		Icon:         "code",
		Path:         "/home/box/web/v1.go",
		Status:       items.ToolSuccess,
		FileActivity: &items.FileActivity{Kind: items.FileActivityRead, StartLine: 1, EndLine: 1},
		FileActivityPreview: &items.FileActivityView{
			Kind:      items.FileActivityRead,
			ReadLines: []items.FileActivityReadLine{{Num: 1, Text: "content-version-one"}},
		},
	}
	stepV2 := stepV1
	stepV2.Path = "/home/box/web/v2.go"
	stepV2.FileActivityPreview = &items.FileActivityView{
		Kind:      items.FileActivityRead,
		ReadLines: []items.FileActivityReadLine{{Num: 1, Text: "content-version-two"}},
	}
	tester.Update(f.tt, func() { f.app.openFileActivity(p, stepV1, "") })
	f.see(t, "content-version-one")
	tester.Update(f.tt, func() { f.app.openFileActivity(p, stepV2, "") })
	f.see(t, "content-version-two")
	if cur := p.ws.current(); cur == nil || cur.title != "v2.go" || cur.path != "/home/box/web/v2.go" {
		t.Fatalf("复用临时标签应刷新 title 与 path：cur=%+v", cur)
	}

	// 2. 钉住主对话标签后，同 step.ID 的子代理步骤必须使用独立 tabID，不覆盖主对话标签。
	subStep := stepV1
	subStep.FileActivityPreview = &items.FileActivityView{
		Kind:      items.FileActivityRead,
		ReadLines: []items.FileActivityReadLine{{Num: 1, Text: "subagent-version"}},
	}
	tester.Update(f.tt, func() {
		f.app.workspaceKeep(p, wsFileActivity+":shared-step")
		f.app.openFileActivity(p, subStep, "sub-a")
	})
	f.see(t, "subagent-version")
	if p.ws.byID(wsFileActivity+":shared-step") == nil || p.ws.byID(wsFileActivity+":sub-a:shared-step") == nil {
		t.Fatalf("主对话与子代理的同 ID 文件活动应独立建标签：tabs=%d", len(p.ws.tabs))
	}

	// 3. 持久化保存遇到「常驻标签 -> 临时标签(opener=常驻) -> 预览文件(opener=临时)」时，Active 必须回溯到常驻标签而非悬空临时 ID。
	tester.Update(f.tt, func() {
		p.ws.tabs = []*workspaceTab{
			{kind: wsDoc, id: "doc:/home/box/web/keep.go", title: "keep.go", path: "/home/box/web/keep.go"},
			{kind: wsFileActivity, id: "fileactivity:g1", title: "搜 foo", preview: false, opener: "doc:/home/box/web/keep.go"},
			{kind: wsDoc, id: "doc:/home/box/web/hit.go", title: "hit.go", path: "/home/box/web/hit.go", preview: true, opener: "fileactivity:g1"},
		}
		p.ws.active = "doc:/home/box/web/hit.go"
		p.ws.open = true
		f.app.workspaceSave(p)
	})
	saved, ok := f.app.hub.Settings().Workspace(p.ws.key.backend, p.ws.key.tool, p.ws.key.session)
	if !ok {
		t.Fatalf("未读取到已保存的工作区状态")
	}
	if saved.Active != "doc:/home/box/web/keep.go" {
		t.Fatalf("workspaceSave Active 应回溯到常驻标签，实际 %q (tabs=%+v)", saved.Active, saved.Tabs)
	}

	// 4. 离线时在临时 grep 标签点击命中项：保持留在缓存列表并弹离线提示，不钉住标签也不切去离线占位页。
	grepStep := items.Step{
		Kind:         items.Tool,
		ID:           "grep-off",
		Name:         "Grep",
		Title:        "搜 offline",
		Icon:         "search",
		Status:       items.ToolSuccess,
		FileActivity: &items.FileActivity{Kind: items.FileActivityGrep, MatchCount: 1, FileCount: 1},
		FileActivityPreview: &items.FileActivityView{
			Kind:        items.FileActivityGrep,
			GrepEntries: []items.FileActivityGrepEntry{{Path: "/home/box/web/off.go", Line: 9, Text: "offlineHit()"}},
		},
	}
	tester.Update(f.tt, func() { f.app.openFileActivity(p, grepStep, "") })
	f.see(t, "/home/box/web/off.go:9")
	tester.Update(f.tt, func() { f.app.hub.SetConnected(p.src.Backend, false) })
	t.Cleanup(func() { f.app.hub.SetConnected(p.src.Backend, true) })
	uitest.Click(t, f.tt, "/home/box/web/off.go:9")
	f.see(t, "/home/box/web/off.go:9")
	if cur := p.ws.current(); cur == nil || cur.id != wsFileActivity+":grep-off" {
		t.Fatalf("离线点击命中不应切离原临时标签：cur=%+v", cur)
	}
	if docTab := p.ws.byID("doc:/home/box/web/off.go"); docTab != nil {
		t.Fatalf("离线点击命中不应新建离线文档标签：docTab=%+v", docTab)
	}
	f.see(t, clientlocales.HubOffline(f.app.hub.Name(p.src.Backend)))
}
