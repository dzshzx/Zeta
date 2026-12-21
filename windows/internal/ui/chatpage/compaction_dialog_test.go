package chatpage

import (
	"encoding/json"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/dzshzx/Zeta/hub/hubtest"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/egoist/mygo/ui"
)

func TestCompactionDialogLazyLoadsSummaryAndPreservesContextRing(t *testing.T) {
	f := newChatFixture(t)
	var noticeCalls atomic.Int32
	var gotNoticeID string
	f.devices.Handle("conv.notice_detail", func(_ *hubtest.ChatLink, req hubtest.Call) (json.RawMessage, error) {
		noticeCalls.Add(1)
		gotNoticeID = req.Str("notice_id")
		return json.RawMessage(`{
			"available": true,
			"truncated": true,
			"summary": "## 压缩要点\n\n- 已完成登录页重构\n- 保留核心会话上下文",
			"trigger": "auto",
			"pre_tokens": 160000,
			"post_tokens": 24000,
			"post_tokens_excludes_system": true,
			"covered_turns": 9
		}`), nil
	})

	f.newChat(t)
	f.push(`"key":"k-cmp","usage":{"context_tokens":42000,"context_window":100000,"fraction":0.42,"level":"normal","compactions":1}`)
	f.pushItems(`[
		{"kind":"user","id":"u1","text":"帮我重构登录页"},
		{"kind":"notice","id":"n-cmp","text":"上下文已自动压缩（压缩前 160K）","code":"noticeAutoCompactedFrom","args":{"tokens":"160K"},
		 "compaction":{"trigger":"auto","pre_tokens":160000,"post_tokens":24000,"post_tokens_excludes_system":true,"covered_turns":9,"has_summary":true}},
		{"kind":"answer","id":"a1","text":"继续下一步。"}
	]`)

	// 未点击胶囊前绝不提前拉取 conv.notice_detail（懒加载）。
	if got := noticeCalls.Load(); got != 0 {
		t.Fatalf("未点开压缩胶囊不应请求 conv.notice_detail：calls=%d", got)
	}
	if _, ok := f.tt.AccessNamed(locales.ComposerContextPercent(42)); !ok {
		t.Fatalf("初始上下文圆环应显示 42%%：%v", f.tt.AccessAll())
	}

	// 点击成功态压缩胶囊打开 WideDialog。
	f.click(t, "上下文已自动压缩（压缩前 160K）")
	if got := noticeCalls.Load(); got != 1 || gotNoticeID != "n-cmp" {
		t.Fatalf("conv.notice_detail 调用 = (%d, %q), want (1, n-cmp)", got, gotNoticeID)
	}

	f.see(t,
		locales.ChatCompactionTitle(),
		locales.ChatCompactionTrigger(),
		locales.ChatCompactionTriggerAuto(),
		locales.ChatCompactionCoveredTurns(),
		locales.ChatCompactionTurns(9),
		locales.ChatCompactionPreTokens(),
		"160K",
		locales.ChatCompactionPostTokens(),
		"24K",
		locales.ChatCompactionPostExcludesSystem(),
		"压缩要点",
		"已完成登录页重构",
		"保留核心会话上下文",
		locales.ChatCompactionTruncated(),
	)

	// 工作区页顶部复制按钮复制 Markdown 摘要原文。
	f.tt.SetClipboard("")
	f.click(t, locales.ChatCopyDiffContent())
	if got := f.tt.Clipboard(); !strings.Contains(got, "## 压缩要点") || !strings.Contains(got, "已完成登录页重构") {
		t.Fatalf("复制压缩摘要剪贴板 = %q", got)
	}

	// 关闭工作区标签后，底栏上下文圆环保持 42%，绝不被误清。
	f.click(t, locales.WsTabCloseNamed(locales.ChatCompactionTitle()))
	f.notSee(t, "已完成登录页重构")
	if _, ok := f.tt.AccessNamed(locales.ComposerContextPercent(42)); !ok {
		t.Fatalf("打开并关闭压缩摘要弹窗后上下文圆环被误清：%v", f.tt.AccessAll())
	}
	if f.app.pane.state.Usage.ContextTokens == nil || *f.app.pane.state.Usage.ContextTokens != 42000 {
		t.Fatalf("Usage.ContextTokens 被改动：%+v", f.app.pane.state.Usage)
	}
}

func TestCompactionDialogLegacyDegradationWithoutAnchor(t *testing.T) {
	f := newChatFixture(t)
	var noticeCalls atomic.Int32
	f.devices.Handle("conv.notice_detail", func(_ *hubtest.ChatLink, req hubtest.Call) (json.RawMessage, error) {
		noticeCalls.Add(1)
		return json.RawMessage(`{
			"available": false,
			"trigger": "manual",
			"pre_tokens": 90000,
			"covered_turns": 4
		}`), nil
	})

	f.newChat(t)
	f.push(`"key":"k-leg","usage":{"context_tokens":30000,"context_window":100000,"fraction":0.30,"level":"normal"}`)
	f.pushItems(`[
		{"kind":"notice","id":"n-noanchor","text":"上下文已压缩（压缩前 90K）","code":"noticeCompactedFrom","args":{"tokens":"90K"},
		 "compaction":{"trigger":"manual","pre_tokens":90000,"covered_turns":4,"has_summary":false}},
		{"kind":"notice","id":"n-oldcore","text":"上下文已压缩","code":"noticeCompacted"}
	]`)

	// 场景 A：带轻量元信息但历史记录无锚点/密文摘要（available=false）-> 展示统计与平滑降级提示，不显示红错。
	f.click(t, "上下文已压缩（压缩前 90K）")
	if got := noticeCalls.Load(); got != 1 {
		t.Fatalf("带 compaction 元信息应查询一次 conv.notice_detail：calls=%d", got)
	}
	f.see(t,
		locales.ChatCompactionTitle(),
		locales.ChatCompactionTriggerManual(),
		locales.ChatCompactionTurns(4),
		"90K",
		locales.ChatCompactionUnavailable(),
	)
	f.notSee(t, locales.ChatCompactionLoadFailed(), locales.ChatCompactionPostExcludesSystem())
	f.click(t, locales.WsTabCloseNamed(locales.ChatCompactionTitle()))

	// 场景 B：旧协议记录无 compaction 字段 -> 不发 RPC 直接平滑降级，也不误清上下文圆环。
	f.click(t, "上下文已压缩")
	if got := noticeCalls.Load(); got != 1 {
		t.Fatalf("无 compaction 字段的旧记录不应额外发 conv.notice_detail：calls=%d", got)
	}
	f.see(t, locales.ChatCompactionTitle(), locales.ChatCompactionUnavailable())
	f.notSee(t, locales.ChatCompactionLoadFailed())
	f.click(t, locales.WsTabCloseNamed(locales.ChatCompactionTitle()))

	if _, ok := f.tt.AccessNamed(locales.ComposerContextPercent(30)); !ok {
		t.Fatalf("旧记录降级后上下文圆环应保持 30%%：%v", f.tt.AccessAll())
	}
}

func TestCompactionDialogErrorAndRetry(t *testing.T) {
	f := newChatFixture(t)
	var calls atomic.Int32
	f.devices.Handle("conv.notice_detail", func(_ *hubtest.ChatLink, req hubtest.Call) (json.RawMessage, error) {
		if calls.Add(1) == 1 {
			return nil, hubtest.Refuse("读取超时", "errTimeout")
		}
		return json.RawMessage(`{"available":true,"summary":"重试后成功加载的摘要内容"}`), nil
	})

	f.newChat(t)
	f.push(`"key":"k-retry"`)
	f.pushItems(`[
		{"kind":"notice","id":"n-retry","text":"上下文已压缩","code":"noticeCompacted","compaction":{"trigger":"manual","has_summary":true}}
	]`)

	f.click(t, "上下文已压缩")
	f.see(t, locales.ChatCompactionLoadFailed(), "读取超时", locales.CommonRetry())

	f.click(t, locales.CommonRetry())
	f.see(t, "重试后成功加载的摘要内容")
	f.notSee(t, locales.ChatCompactionLoadFailed())
}

func TestCompactionFailureStaysPlainNotice(t *testing.T) {
	f := newChatFixture(t)
	var calls atomic.Int32
	f.devices.Handle("conv.notice_detail", func(_ *hubtest.ChatLink, _ hubtest.Call) (json.RawMessage, error) {
		calls.Add(1)
		return json.RawMessage(`{"available":true,"summary":"不应被打开"}`), nil
	})

	f.newChat(t)
	f.push(`"key":"k-fail"`)
	f.pushItems(`[
		{"kind":"notice","id":"n-fail","text":"压缩上下文失败","code":"noticeCompactFailed","error":true}
	]`)

	f.see(t, "压缩上下文失败")
	if _, ok := f.tt.AccessByRole(ui.RoleButton, "压缩上下文失败"); ok {
		t.Fatalf("失败态压缩提示绝不能渲染为可点胶囊按钮：%v", f.tt.AccessAll())
	}
	if calls.Load() != 0 {
		t.Fatalf("失败态不应调用 conv.notice_detail：calls=%d", calls.Load())
	}
}
