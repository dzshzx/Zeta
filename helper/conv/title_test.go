package conv

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/dzshzx/Zeta/helper/host"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/helper/transcript"
)

func TestReopenedSessionNeverNamesItselfFromAReply(t *testing.T) {
	for _, tool := range []string{"codex", "claude", "agy"} {
		t.Run(tool, func(t *testing.T) {
			h := newHarness(t)
			h.history = HistoryResult{Preview: "/skill 初始任务", Events: []HistoryEvent{histUser("u1", "/skill 初始任务"), histUser("u2", "是的")}}
			h.historyHold = make(chan struct{})
			h.call(1, "conv.open", map[string]any{"conv": "a", "session": "s1", "file": "/f", "harness": tool, "options": map[string]any{"auto_title": true}})
			c := h.conv(1, "a")
			wait := h.sendWhileLoading("继续")
			close(h.historyHold)
			if _, err := wait(); err != nil {
				t.Fatal(err)
			}
			waitLoaded(t, h, c)
			l := h.link(0)
			h.feed(c, l, initLine("s1"), resultOK)
			h.call(1, "conv.send", map[string]any{"conv": "a", "text": "/more"})
			h.settle(c)
			if got := h.state(1, "preview"); h.state(1, "title") != "" || got != "/skill 初始任务" || h.starts[0].Title != "" || len(l.lines("control_request/generate_session_title")) != 0 {
				t.Fatalf("显示 %q，启动标题 %q", got, h.starts[0].Title)
			}
		})
	}
}

func TestReopenedSessionHasListPreviewWhileLoading(t *testing.T) {
	h := newHarness(t)
	h.call(1, "conv.open", map[string]any{"conv": "a", "session": "s1", "file": "/f", "preview": "来自列表的首句", "harness": "codex"})
	c := h.conv(1, "a")
	waitLoaded(t, h, c)
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "继续"})
	h.settle(c)
	if h.state(1, "title") != "" || h.state(1, "preview") != "来自列表的首句" || h.starts[0].Title != "" {
		t.Fatal("预览被覆盖或当作了正式名称")
	}
}

func TestReopenWithPreviewReadsSavedTitle(t *testing.T) {
	h := newHarness(t)
	h.history = HistoryResult{Title: "记录中的标题", Preview: "首句"}
	h.call(1, "conv.open", map[string]any{"conv": "a", "session": "s1", "file": "/f", "preview": "首句"})
	waitLoaded(t, h, h.conv(1, "a"))
	if h.state(1, "title") != "记录中的标题" || h.state(1, "preview") != "首句" {
		t.Fatal("列表中的预览不应阻止从会话记录读取标题")
	}
}

func TestFirstPromptIsOnlyAPreview(t *testing.T) {
	for _, tool := range []string{"codex", "agy"} {
		for _, prepare := range []bool{false, true} {
			h := newHarness(t)
			h.call(1, "conv.open", map[string]any{"conv": "a", "harness": tool})
			if prepare {
				h.call(1, "conv.prepare", map[string]any{"conv": "a"})
			}
			h.call(1, "conv.send", map[string]any{"conv": "a", "text": "/skill 原始请求"})
			c, l := h.conv(1, "a"), h.link(0)
			h.feed(c, l, initLine("s1"), resultOK)
			h.call(1, "conv.send", map[string]any{"conv": "a", "text": "是的"})
			h.settle(c)
			if got := h.state(1, "preview"); h.state(1, "title") != "" || got != "/skill 原始请求" || slices.Contains(h.starts[0].Args, "--title") || len(l.lines("control_request/rename_session")) != 0 {
				t.Fatalf("%s 预启动 %v，标题 %q，首句只能用于预览", tool, prepare, got)
			}
			h.feed(c, l, `{"type":"system","subtype":"session_title_changed","title":"工具给的标题"}`)
			if got := h.state(1, "title"); got != "工具给的标题" {
				t.Fatalf("%s 没采用原生标题 %q", tool, got)
			}
		}
	}
}

func TestClearSeparatesTitleRequests(t *testing.T) {
	h := newHarness(t)
	h.call(1, "conv.open", map[string]any{"conv": "a", "options": map[string]any{"auto_title": true}})
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "请整理上一季度的客户回访表"})
	c, l := h.conv(1, "a"), h.link(0)
	h.feed(c, l, initLine("s1"), resultOK)
	_, oldID := lastRequest(t, l, "generate_session_title")
	h.feed(c, l, `{"type":"conversation_reset","new_conversation_id":"s2"}`, initLine("s2"), resultOK)
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "请计算今年各门店销售总额"})
	h.feed(c, l, initLine("s2"), resultOK)
	req, id := lastRequest(t, l, "generate_session_title")
	if id == oldID || strings.Contains(req["description"].(string), "回访") {
		t.Fatalf("清空后混入旧记录 %v", req)
	}
	h.respond(c, l, oldID, `{"title":"旧标题"}`, "")
	h.respond(c, l, id, `{"title":"销售总额"}`, "")
	if got := h.state(1, "title"); got != "销售总额" {
		t.Fatal(got)
	}
}

func TestClaudeLongConversationReevaluatesAutoTitle(t *testing.T) {
	h := newHarness(t)
	h.call(1, "conv.open", map[string]any{"conv": "a", "options": map[string]any{"auto_title": true}})
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "先排查一下登录接口超时的原因"})
	c, l := h.conv(1, "a"), h.link(0)
	h.feed(c, l, initLine("s1"))
	h.feed(c, l, answerLines("m1", "正在检查登录接口的超时配置")...)
	h.feed(c, l, resultOK)

	_, firstID := lastRequest(t, l, "generate_session_title")
	h.respond(c, l, firstID, `{"title":"排查登录超时"}`, "")
	if got := h.state(1, "title"); got != "排查登录超时" {
		t.Fatalf("初始自动标题 = %q", got)
	}

	// 再推进 titleReevalTurns - 1 轮，不应触发重评。
	for i := 1; i < titleReevalTurns; i++ {
		h.call(1, "conv.send", map[string]any{"conv": "a", "text": "现在我们转去重构订单结算导出模块"})
		h.feed(c, l, initLine("s1"))
		h.feed(c, l, answerLines("m-step", "已梳理订单结算导出字段和接口")...)
		h.feed(c, l, resultOK)
	}
	if got := len(l.lines("control_request/generate_session_title")); got != 1 {
		t.Fatalf("未到重评周期却发了 %d 次起标题请求", got)
	}

	// 第 titleReevalTurns 轮结束后应带 current_title 发起重评并更新标题。
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "继续完善订单结算导出的单元测试"})
	h.feed(c, l, initLine("s1"))
	h.feed(c, l, answerLines("m-reeval", "已补齐订单结算导出全部单元测试")...)
	h.feed(c, l, resultOK)

	if got := len(l.lines("control_request/generate_session_title")); got != 2 {
		t.Fatalf("到重评周期后请求次数 = %d，应为 2", got)
	}
	req, reevalID := lastRequest(t, l, "generate_session_title")
	if req["current_title"] != "排查登录超时" || req["persist"] != true {
		t.Fatalf("重评请求参数不对：%v", req)
	}
	h.respond(c, l, reevalID, `{"title":"重构订单结算导出"}`, "")
	if got := h.state(1, "title"); got != "重构订单结算导出" {
		t.Fatalf("重评后标题 = %q，应为 重构订单结算导出", got)
	}
}

func TestClaudeReopenedCustomTitleNeverReevaluates(t *testing.T) {
	h := newHarness(t)
	h.history = HistoryResult{
		Title:       "用户自定义名",
		TitleCustom: true,
		Preview:     "原始问题",
		Events:      []HistoryEvent{histUser("u1", "原始问题")},
	}
	h.call(1, "conv.open", map[string]any{"conv": "a", "session": "s1", "file": "/f", "title": "用户自定义名", "options": map[string]any{"auto_title": true}})
	c := h.conv(1, "a")
	waitLoaded(t, h, c)
	for i := 0; i < titleReevalTurns+1; i++ {
		h.call(1, "conv.send", map[string]any{"conv": "a", "text": "换个新主题讨论数据库索引优化"})
		l := h.link(0)
		h.feed(c, l, initLine("s1"))
		h.feed(c, l, answerLines("m-c", "已分析索引方案")...)
		h.feed(c, l, resultOK)
	}
	if n := len(h.link(0).lines("control_request/generate_session_title")); n != 0 {
		t.Fatalf("custom-title 会话不应触发自动重评，发了 %d 次", n)
	}
}

func TestDescribeWindowKeepsHeadAndTail(t *testing.T) {
	items := []*transcript.Item{
		{Kind: transcript.KindUser, Text: strings.Repeat("甲", 600)},
		{Kind: transcript.KindAnswer, Text: strings.Repeat("乙", 1200)},
		{Kind: transcript.KindUser, Text: strings.Repeat("丙", 600)},
	}
	got := describeWindow(items)
	if utf8.RuneCountInString(got) > titleMaxDescription {
		t.Fatalf("窗口长度 %d 超上限 %d", utf8.RuneCountInString(got), titleMaxDescription)
	}
	if !strings.HasPrefix(got, "甲") || !strings.HasSuffix(got, "丙") || !strings.Contains(got, "\n…\n") {
		t.Fatalf("窗口未保留首尾：head=%q tail=%q", got[:12], got[len(got)-12:])
	}
}

func TestCodexAutoTitleOnceAndProcessRenameConsistency(t *testing.T) {
	h := newHarness(t)
	names := &renamer{}
	h.m.deps.Store.Rename = names.rename
	h.m.deps.Store.SessionFile = func(session string) string { return "/p/" + session + ".jsonl" }

	h.call(1, "conv.open", map[string]any{"conv": "a", "harness": "codex", "options": map[string]any{"auto_title": true}})
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "帮我排查 Codex 桥接的标题同步问题"})
	c, l := h.conv(1, "a"), h.link(0)
	h.feed(c, l, initLine("s1"))
	h.feed(c, l, answerLines("m1", "正在检查 codexbridge")...)
	h.feed(c, l, resultOK)

	_, genID := lastRequest(t, l, "generate_session_title")
	h.respond(c, l, genID, `{"title":"排查 Codex 标题同步"}`, "")
	if got := h.state(1, "title"); got != "排查 Codex 标题同步" {
		t.Fatalf("Codex 自动标题 = %q", got)
	}

	// Codex 不做长对话重评：继续聊满周期也不应再发 generate_session_title。
	for i := 0; i < titleReevalTurns; i++ {
		h.call(1, "conv.send", map[string]any{"conv": "a", "text": "继续检查另一组问题"})
		h.feed(c, l, initLine("s1"))
		h.feed(c, l, answerLines("m-next", "好的")...)
		h.feed(c, l, resultOK)
	}
	if n := len(l.lines("control_request/generate_session_title")); n != 1 {
		t.Fatalf("Codex 不应长对话重评，请求数 = %d", n)
	}

	waitRenameReq := func(wantCount int) string {
		t.Helper()
		waitFor(t, "rename_session", func() bool {
			return len(l.lines("control_request/rename_session")) >= wantCount
		})
		_, id := lastRequest(t, l, "rename_session")
		return id
	}

	// 活跃 Codex 改名走子进程（不先调 Store.Rename）：子进程报错时应返回错误且不改标题。
	errCh := make(chan error, 1)
	go func() {
		_, _, err := h.m.RenameSession("s1", "新标题失败")
		errCh <- err
	}()
	failID := waitRenameReq(1)
	h.respond(c, l, failID, "", "thread/name/set failed")
	if err := <-errCh; err == nil {
		t.Fatal("子进程改名失败应返回错误")
	}
	if len(names.calls) != 0 || h.state(1, "title") != "排查 Codex 标题同步" {
		t.Fatalf("失败后不应写盘或改标题：calls=%v title=%q", names.calls, h.state(1, "title"))
	}

	// 子进程返回成功时更新标题且依然不双写 Store.Rename。
	okCh := make(chan string, 1)
	go func() {
		w, _, err := h.m.RenameSession("s1", "  人工新名  ")
		if err != nil {
			t.Errorf("RenameSession err: %v", err)
		}
		okCh <- w
	}()
	okID := waitRenameReq(2)
	h.respond(c, l, okID, `{}`, "")
	if w := <-okCh; w != "人工新名" || h.state(1, "title") != "人工新名" || len(names.calls) != 0 {
		t.Fatalf("成功改名异常：written=%q title=%q calls=%v", w, h.state(1, "title"), names.calls)
	}
}

func TestUnblockRefreshesTitleChangedExternally(t *testing.T) {
	dir := t.TempDir()
	rec := filepath.Join(dir, "s1.jsonl")
	if err := os.WriteFile(rec, []byte("v1\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	h := newHarness(t)
	h.m.deps.Store.SessionFile = func(session string) string { return rec }
	diskTitle := "外部改的新名"
	h.m.deps.Store.SessionTitle = func(file string) (string, bool) { return diskTitle, false }
	h.history = HistoryResult{Title: "旧名", Preview: "首句", Events: []HistoryEvent{histUser("u1", "首句")}}
	busy := "busy"
	h.m.deps.Coord.Occupant = func(string) sessionproto.Occupancy { return sessionproto.Occupancy{App: "cli", Status: &busy} }
	h.m.deps.Coord.Handoff = func(string) sessionproto.Handoff { return sessionproto.Handoff{Handed: true} }

	h.call(1, "conv.open", map[string]any{"conv": "a", "session": "s1", "file": rec, "title": "旧名", "harness": "codex"})
	c := h.conv(1, "a")
	waitLoaded(t, h, c)
	if h.state(1, "blocked") != true {
		t.Fatal("前置条件失败：会话应处于 blocked 状态")
	}

	// 场景 1：主记录文件未变（Codex/Agy 仅外部改索引），交接解锁仍应通过 SessionTitle 刷新标题。
	if _, err := h.m.HandOffSession("s1"); err != nil {
		t.Fatalf("HandOffSession: %v", err)
	}
	h.settle(c)
	if got := h.state(1, "title"); got != "外部改的新名" {
		t.Fatalf("文件未变时外部改名未刷新：got %q", got)
	}

	// 场景 2：主记录文件有变动时，reloadHistory 应带 NeedTitle 刷新标题。
	h.call(1, "conv.open", map[string]any{"conv": "b", "session": "s2", "file": rec, "title": "旧名2", "harness": "claude"})
	c2 := h.conv(1, "b")
	waitLoaded(t, h, c2)
	if h.state(1, "blocked") != true {
		t.Fatal("前置条件失败：会话 s2 应处于 blocked 状态")
	}
	if err := os.WriteFile(rec, []byte("v1\nv2\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	h.history = HistoryResult{Title: "终端重命名后的标题", TitleCustom: true, Preview: "首句", Events: []HistoryEvent{histUser("u1", "首句")}}
	if _, err := h.m.HandOffSession("s2"); err != nil {
		t.Fatalf("HandOffSession s2: %v", err)
	}
	h.settle(c2)
	if got := h.state(1, "title"); got != "终端重命名后的标题" {
		t.Fatalf("reloadHistory 未刷新外部改名：got %q", got)
	}
}

func TestPendingAutoTitleRecoversAfterProcessExit(t *testing.T) {
	h := newHarness(t)
	h.call(1, "conv.open", map[string]any{"conv": "a", "options": map[string]any{"auto_title": true}})
	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "排查一下进程意外断开后的自动起名"})
	c, l0 := h.conv(1, "a"), h.link(0)
	h.feed(c, l0, initLine("s1"))
	h.feed(c, l0, answerLines("m1", "正在排查")...)
	h.feed(c, l0, resultOK)

	if n := len(l0.lines("control_request/generate_session_title")); n != 1 {
		t.Fatalf("首轮应发出 1 次起标题请求，实际 %d", n)
	}
	// 尚未回复 generate_session_title 时进程退出，pending 必须复位以便下次起进程继续起名。
	l0.emit(host.Exit{Reason: "exit"})
	h.settle(c)

	h.call(1, "conv.send", map[string]any{"conv": "a", "text": "继续补充报错堆栈细节"})
	l1 := h.link(1)
	h.feed(c, l1, initLine("s1"))
	h.feed(c, l1, answerLines("m2", "定位到原因了")...)
	h.feed(c, l1, resultOK)

	_, retryID := lastRequest(t, l1, "generate_session_title")
	h.respond(c, l1, retryID, `{"title":"恢复自动起名"}`, "")
	if got := h.state(1, "title"); got != "恢复自动起名" {
		t.Fatalf("进程退出后 pending 未复位：title=%q", got)
	}
}
