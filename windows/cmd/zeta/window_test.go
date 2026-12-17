package main

import (
	"encoding/xml"
	"strings"
	"sync/atomic"
	"testing"
	"unicode/utf16"

	zui "github.com/dzshzx/Zeta/windows/internal/ui"
	"github.com/dzshzx/Zeta/windows/internal/wintoast"
)

type stubToastBackend struct {
	onRaw   func(appID, args string)
	shown   []string
	removed []string
}

func (s *stubToastBackend) Init(_ wintoast.Identity, onRaw func(appID, args string)) error {
	s.onRaw = onRaw
	return nil
}
func (s *stubToastBackend) Show(_, _, xmlStr string) error {
	s.shown = append(s.shown, xmlStr)
	return nil
}
func (s *stubToastBackend) Remove(tag, group string) error {
	s.removed = append(s.removed, group+":"+tag)
	return nil
}
func (s *stubToastBackend) Close() error { return nil }

func TestDesktopWindowToastRouting(t *testing.T) {
	backend := &stubToastBackend{}
	var showed, posted, opened, approved int
	post := func(fn func()) {
		posted++
		fn()
	}
	show := func() { showed++ }
	mgr := wintoast.NewManager(wintoast.DevIdentity, backend, nil, wintoast.Callbacks{
		OnOpen: func(open func()) {
			post(func() {
				show()
				if open != nil {
					open()
				}
			})
		},
		OnFallbackOpen: func() { post(show) },
	}, nil)
	defer mgr.Close()

	var toastMgr atomic.Pointer[wintoast.Manager]
	toastMgr.Store(mgr)
	w := desktopWindow{show: show, post: post, toasts: &toastMgr}
	w.Notify(zui.Note{
		ID:        "zeta-box/s1",
		Title:     "测试对话",
		Body:      "需要你确认：ls",
		RequestID: "req-1",
		Open:      func() { opened++ },
		Actions: []zui.NotifyAction{
			{ID: zui.NotifyActionApprove, Label: "允许", OnClick: func() { approved++ }},
		},
	})
	if len(backend.shown) != 1 {
		t.Fatalf("shown = %d, want 1", len(backend.shown))
	}

	var parsed struct {
		Launch  string `xml:"launch,attr"`
		Actions struct {
			List []struct {
				Arguments string `xml:"arguments,attr"`
			} `xml:"action"`
		} `xml:"actions"`
	}
	if err := xml.Unmarshal([]byte(backend.shown[0]), &parsed); err != nil {
		t.Fatalf("unmarshal toast xml: %v", err)
	}
	if len(parsed.Actions.List) != 1 {
		t.Fatalf("actions = %d, want 1", len(parsed.Actions.List))
	}

	// 点击快捷按钮：经 post 在后台执行审批，绝不调用 show 强拉主窗口
	backend.onRaw(wintoast.DevIdentity.AUMID, parsed.Actions.List[0].Arguments)
	if approved != 1 || posted != 1 || showed != 0 || opened != 0 {
		t.Fatalf("action click: approved=%d posted=%d showed=%d opened=%d", approved, posted, showed, opened)
	}

	// 点击通知本体：经 post 呼出主窗口并打开会话
	backend.onRaw(wintoast.DevIdentity.AUMID, parsed.Launch)
	if showed != 1 || opened != 1 || posted != 2 {
		t.Fatalf("body click: showed=%d opened=%d posted=%d", showed, opened, posted)
	}

	w.Withdraw("zeta-box/s1")
	if len(backend.removed) != 1 {
		t.Fatalf("removed = %q", backend.removed)
	}
}

func TestClipUTF16(t *testing.T) {
	if got := clipUTF16("短标题", 63); got != "短标题" {
		t.Fatalf("short string changed: %q", got)
	}
	longTitle := strings.Repeat("字", 70)
	got := clipUTF16(longTitle, winNotifyMaxTitleUTF16)
	if !strings.HasSuffix(got, "…") {
		t.Fatalf("missing ellipsis: %q", got)
	}
	if n := len(utf16.Encode([]rune(got))); n > winNotifyMaxTitleUTF16 {
		t.Fatalf("UTF-16 units = %d > %d", n, winNotifyMaxTitleUTF16)
	}
	// 包含代理对（每个 emoji 占 2 个 UTF-16 码元）：不得切坏码点或超上限
	emojis := strings.Repeat("🚀", 40)
	gotEmoji := clipUTF16(emojis, 10)
	if n := len(utf16.Encode([]rune(gotEmoji))); n > 10 {
		t.Fatalf("emoji UTF-16 units = %d > 10 (%q)", n, gotEmoji)
	}
	if !strings.HasSuffix(gotEmoji, "…") {
		t.Fatalf("emoji missing ellipsis: %q", gotEmoji)
	}
}
