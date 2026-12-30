package ui

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/hub"
	"github.com/dzshzx/Zeta/hub/chat"
	"github.com/dzshzx/Zeta/hub/hubtest"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/chatview"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest/tester"
	"github.com/egoist/mygo/ui"
)

func longItemsJSON(prefix string, pairs int) string {
	var b strings.Builder
	b.WriteByte('[')
	for i := range pairs {
		if i > 0 {
			b.WriteByte(',')
		}
		fmt.Fprintf(&b, `{"kind":"user","id":"%su%d","text":"第 %d 个问题"},`, prefix, i, i)
		fmt.Fprintf(&b, `{"kind":"answer","id":"%sa%d","text":"第 %d 个回答：%s"}`, prefix, i, i, strings.Repeat("这是一段用于撑开聊天列表高度的回复内容。", 6))
	}
	b.WriteByte(']')
	return b.String()
}

func TestWindowFocusSyncsReadStateAndWithdrawsFinishedNote(t *testing.T) {
	f := newChatFixture(t)
	sess := hostlink.Session{Backend: f.id, ID: "s1", File: "/home/box/.gemini/antigravity-cli/brain/s1/transcript.jsonl", Title: "修登录页", Cwd: "/home/box/web", Harness: "agy"}
	note := "zeta-" + f.id + "/s1"

	f.click(t, "修登录页")
	f.link().Push(`{"type":"conv.state","conv":"w1","full":true,"session":"s1","loading_history":false,"turn_end":100}`)
	f.link().Push(`{"type":"conv.items","conv":"w1","full":true,"items":` + longItemsJSON("init-", 2) + `}`)
	f.devices.PushReadState(f.id, hostlink.ReadStateUpdate{
		Full:    true,
		Entries: map[string]hostlink.ReadStateEntry{"s1": {TurnEnd: 100, SeenAt: 100}},
	})
	tester.Refresh(f.tt)
	f.tt.Frame()

	// 窗口失焦：syncModel 同步 SetWindowFocused(false)，不得断开会话订阅。
	f.win.front = false
	tester.Refresh(f.tt)
	f.tt.Frame()
	if f.hub.Status(sess, hub.Local{}).Activity == hub.Unread {
		t.Fatal("基线已读时不应显示未读")
	}

	// 失焦期间新回合结束：保留未读并弹出完成通知。
	f.link().Push(`{"type":"conv.turn","conv":"w1","phase":"finished","outcome":"done","code":"turnDone","text":"已完成","preview":"后台完成","turn_end":200}`)
	f.devices.PushReadState(f.id, hostlink.ReadStateUpdate{
		Entries: map[string]hostlink.ReadStateEntry{
			"s1": {TurnEnd: 200, SeenAt: 100, TurnOutcome: chat.OutcomeDone, TurnPreview: "后台完成"},
		},
	})
	tester.Refresh(f.tt)
	f.tt.Frame()

	if f.hub.Status(sess, hub.Local{}).Activity != hub.Unread {
		t.Fatal("窗口失焦时新回合到达应保持未读")
	}
	if got := f.devices.ReadState(f.id)["s1"].SeenAt; got != 100 {
		t.Fatalf("窗口失焦时不应上报已读，SeenAt=%d", got)
	}
	if len(f.win.notes) != 1 || !strings.Contains(f.win.notes[0], "后台完成") {
		t.Fatalf("窗口失焦时应弹出完成通知，notes=%q", f.win.notes)
	}

	// 窗口重新聚焦且在底部：syncModel 触发 SetWindowFocused(true)，自动上报已读并撤回完成通知。
	f.win.front = true
	tester.Refresh(f.tt)
	f.tt.Frame()

	if got := f.devices.ReadState(f.id)["s1"].SeenAt; got != 200 {
		t.Fatalf("窗口重新聚焦且在底部应自动上报已读，SeenAt=%d", got)
	}
	if f.hub.Status(sess, hub.Local{}).Activity == hub.Unread {
		t.Fatal("自动上报已读后不应再显示未读")
	}
	if !reflect.DeepEqual(f.win.withdrawn, []string{note}) {
		t.Fatalf("自动标已读后应撤回完成通知，withdrawn=%q want=[%q]", f.win.withdrawn, note)
	}
}

func TestWindowHiddenOrSettingsPageBlocksAutoMarkRead(t *testing.T) {
	f := newChatFixture(t)
	sess := hostlink.Session{Backend: f.id, ID: "s1", File: "/home/box/.gemini/antigravity-cli/brain/s1/transcript.jsonl", Title: "修登录页", Cwd: "/home/box/web", Harness: "agy"}

	f.click(t, "修登录页")
	f.link().Push(`{"type":"conv.state","conv":"w1","full":true,"session":"s1","loading_history":false,"turn_end":100}`)
	f.link().Push(`{"type":"conv.items","conv":"w1","full":true,"items":` + longItemsJSON("hid-", 2) + `}`)
	f.devices.PushReadState(f.id, hostlink.ReadStateUpdate{
		Full:    true,
		Entries: map[string]hostlink.ReadStateEntry{"s1": {TurnEnd: 100, SeenAt: 100}},
	})
	tester.Refresh(f.tt)
	f.tt.Frame()

	// 1. 窗口最小化/隐藏/锁屏（Visible=false）即便 front=true 也必须向 Hub 报失焦并阻止自动标已读。
	f.win.hidden = true
	tester.Refresh(f.tt)
	f.link().Push(`{"type":"conv.turn","conv":"w1","phase":"finished","outcome":"done","code":"turnDone","text":"已完成","turn_end":200}`)
	f.devices.PushReadState(f.id, hostlink.ReadStateUpdate{
		Entries: map[string]hostlink.ReadStateEntry{
			"s1": {TurnEnd: 200, SeenAt: 100, TurnOutcome: chat.OutcomeDone, TurnPreview: "隐藏期间完成"},
		},
	})
	tester.Refresh(f.tt)
	f.tt.Frame()
	if got := f.devices.ReadState(f.id)["s1"].SeenAt; got != 100 || f.hub.Status(sess, hub.Local{}).Activity != hub.Unread {
		t.Fatalf("窗口不可见时不应自动标已读：SeenAt=%d activity=%v", got, f.hub.Status(sess, hub.Local{}).Activity)
	}

	// 2. 切到设置页后恢复窗口可见：主区域不是聊天页，仍不得自动标已读。
	f.app.open(pageSettings)
	f.win.hidden = false
	tester.Refresh(f.tt)
	f.tt.Frame()
	if got := f.devices.ReadState(f.id)["s1"].SeenAt; got != 100 || f.hub.Status(sess, hub.Local{}).Activity != hub.Unread {
		t.Fatalf("在设置页恢复焦点不应自动标已读：SeenAt=%d activity=%v", got, f.hub.Status(sess, hub.Local{}).Activity)
	}

	// 3. 回到聊天首页且在底部、窗口聚焦可见：自动上报已读。
	f.app.open(pageHome)
	tester.Refresh(f.tt)
	f.tt.Frame()
	if got := f.devices.ReadState(f.id)["s1"].SeenAt; got != 200 || f.hub.Status(sess, hub.Local{}).Activity == hub.Unread {
		t.Fatalf("回到聊天首页后应自动标已读：SeenAt=%d activity=%v", got, f.hub.Status(sess, hub.Local{}).Activity)
	}
}

func TestScrolledUpBlocksAutoMarkReadUntilScrollToBottom(t *testing.T) {
	f := newChatFixture(t)
	sess := hostlink.Session{Backend: f.id, ID: "s1", File: "/home/box/.gemini/antigravity-cli/brain/s1/transcript.jsonl", Title: "修登录页", Cwd: "/home/box/web", Harness: "agy"}

	f.click(t, "修登录页")
	f.link().Push(`{"type":"conv.state","conv":"w1","full":true,"session":"s1","loading_history":false,"turn_end":100}`)
	f.link().Push(`{"type":"conv.items","conv":"w1","full":true,"items":` + longItemsJSON("scr-", 16) + `}`)
	f.devices.PushReadState(f.id, hostlink.ReadStateUpdate{
		Full:    true,
		Entries: map[string]hostlink.ReadStateEntry{"s1": {TurnEnd: 100, SeenAt: 100}},
	})
	tester.Refresh(f.tt)
	f.tt.Frame()

	// 在聊天区向上滚动离开底部（不额外调 tester.Refresh，验证响应式 OnAtEndChange）。
	chatPoint := ui.Point{X: 700, Y: 360}
	f.tt.Scroll(chatPoint, 0, -600)
	f.tt.Frame()
	if _, ok := f.tt.AccessNamed(locales.ChatScrollToBottom()); !ok {
		t.Fatalf("上翻后应显示「%s」按钮：%q", locales.ChatScrollToBottom(), f.tt.Texts())
	}

	// 窗口聚焦但用户正在上翻看历史：新回合完成必须保持未读。
	f.link().Push(`{"type":"conv.turn","conv":"w1","phase":"finished","outcome":"done","code":"turnDone","text":"已完成","turn_end":200}`)
	f.devices.PushReadState(f.id, hostlink.ReadStateUpdate{
		Entries: map[string]hostlink.ReadStateEntry{
			"s1": {TurnEnd: 200, SeenAt: 100, TurnOutcome: chat.OutcomeDone, TurnPreview: "上翻期间新回复"},
		},
	})
	tester.Refresh(f.tt)
	f.tt.Frame()
	if got := f.devices.ReadState(f.id)["s1"].SeenAt; got != 100 || f.hub.Status(sess, hub.Local{}).Activity != hub.Unread {
		t.Fatalf("聚焦但上翻看历史时不应自动标已读：SeenAt=%d activity=%v", got, f.hub.Status(sess, hub.Local{}).Activity)
	}

	// 直接滚回底部（不手动触发 tester.Refresh）：应立即回调 SetReadingAtBottom(true) 并上报已读。
	f.tt.Scroll(chatPoint, 0, 2000)
	f.tt.Frame()
	if got := f.devices.ReadState(f.id)["s1"].SeenAt; got != 200 {
		t.Fatalf("滚回底部后应立即自动上报已读，SeenAt=%d", got)
	}
	if f.hub.Status(sess, hub.Local{}).Activity == hub.Unread {
		t.Fatal("滚回底部自动标已读后不应再显示未读")
	}
}

func TestResumeSavedReadingPositionBlocksAutoMarkRead(t *testing.T) {
	f := newChatFixture(t)
	f.devices.Push(f.id, hostlink.SessionsUpdate{Full: true, Upsert: []hostlink.Session{
		{ID: "s1", File: "/home/box/.gemini/antigravity-cli/brain/s1/transcript.jsonl", Title: "修登录页", Cwd: "/home/box/web", Harness: "agy", Updated: at(14)},
		{ID: "s2", File: "/home/box/.gemini/antigravity-cli/brain/s2/transcript.jsonl", Title: "另一对话", Cwd: "/home/box/web", Harness: "agy", Updated: at(13)},
	}})
	tester.Refresh(f.tt)
	sess1 := hostlink.Session{Backend: f.id, ID: "s1", File: "/home/box/.gemini/antigravity-cli/brain/s1/transcript.jsonl", Title: "修登录页", Cwd: "/home/box/web", Harness: "agy"}
	items := longItemsJSON("res-", 16)
	s1TurnEnd := "100"
	f.devices.OnChat = func(l *hubtest.ChatLink) {
		l.Connect()
		l.OnCall(func(c hubtest.Call) (json.RawMessage, error) {
			if c.Method == "conv.open" {
				conv := c.Conv()
				if c.Str("session") == "s1" {
					l.Push(`{"type":"conv.state","conv":"` + conv + `","full":true,"session":"s1","loading_history":false,"turn_end":` + s1TurnEnd + `}`)
					l.Push(`{"type":"conv.items","conv":"` + conv + `","full":true,"items":` + items + `}`)
				} else {
					l.Push(`{"type":"conv.state","conv":"` + conv + `","full":true,"session":"s2","loading_history":false}`)
					l.Push(`{"type":"conv.items","conv":"` + conv + `","full":true,"items":[]}`)
				}
			}
			return nil, nil
		})
	}
	f.devices.PushReadState(f.id, hostlink.ReadStateUpdate{
		Full:    true,
		Entries: map[string]hostlink.ReadStateEntry{"s1": {TurnEnd: 100, SeenAt: 100}},
	})

	f.click(t, "修登录页")
	tester.Refresh(f.tt)
	f.tt.Frame()

	// 在 s1 向上滚动保存阅读位置，然后切到 s2。
	f.tt.Scroll(ui.Point{X: 700, Y: 360}, 0, -600)
	f.tt.Frame()
	if _, ok := f.tt.AccessNamed(locales.ChatScrollToBottom()); !ok {
		t.Fatal("s1 应已处于上翻状态")
	}
	f.click(t, "另一对话")
	f.tt.Frame()

	// s1 收到新回合（未读）。
	s1TurnEnd = "200"
	f.devices.PushReadState(f.id, hostlink.ReadStateUpdate{
		Entries: map[string]hostlink.ReadStateEntry{
			"s1": {TurnEnd: 200, SeenAt: 100, TurnOutcome: chat.OutcomeDone, TurnPreview: "切回前的新回复"},
		},
	})
	tester.Refresh(f.tt)
	f.tt.Frame()

	// 切回 s1：Resume 恢复上翻位置期间及恢复完成后，都不得误标已读。
	f.click(t, "修登录页")
	tester.Refresh(f.tt)
	for range 5 {
		f.tt.Frame()
	}
	if got := f.devices.ReadState(f.id)["s1"].SeenAt; got != 100 || f.hub.Status(sess1, hub.Local{}).Activity != hub.Unread {
		t.Fatalf("切回恢复上翻位置期间不应误标已读：SeenAt=%d activity=%v", got, f.hub.Status(sess1, hub.Local{}).Activity)
	}
	if _, ok := f.tt.AccessNamed(locales.ChatScrollToBottom()); !ok {
		t.Fatalf("切回 s1 后应保持上翻状态并显示「%s」", locales.ChatScrollToBottom())
	}

	// 点击「回到底部」：立即同步 SetReadingAtBottom(true) 并上报已读。
	f.click(t, locales.ChatScrollToBottom())
	for range 3 {
		f.tt.Frame()
	}
	if got := f.devices.ReadState(f.id)["s1"].SeenAt; got != 200 || f.hub.Status(sess1, hub.Local{}).Activity == hub.Unread {
		t.Fatalf("点击回到底部后应自动上报已读：SeenAt=%d activity=%v", got, f.hub.Status(sess1, hub.Local{}).Activity)
	}
}

func TestChatViewUnmountedReadingAtBottomIsFalse(t *testing.T) {
	ch := chatview.New()
	if ch.ReadingAtBottom() {
		t.Fatal("列表未挂载（list == nil）时 ReadingAtBottom 必须返回 false")
	}
}

func TestNarrowSidebarBlocksAutoMarkRead(t *testing.T) {
	f := newChatFixture(t)
	sess := hostlink.Session{Backend: f.id, ID: "s1", File: "/home/box/.gemini/antigravity-cli/brain/s1/transcript.jsonl", Title: "修登录页", Cwd: "/home/box/web", Harness: "agy"}

	f.click(t, "修登录页")
	f.link().Push(`{"type":"conv.state","conv":"w1","full":true,"session":"s1","loading_history":false,"turn_end":100}`)
	f.link().Push(`{"type":"conv.items","conv":"w1","full":true,"items":` + longItemsJSON("nar-", 2) + `}`)
	f.devices.PushReadState(f.id, hostlink.ReadStateUpdate{
		Full:    true,
		Entries: map[string]hostlink.ReadStateEntry{"s1": {TurnEnd: 100, SeenAt: 100}},
	})
	tester.Refresh(f.tt)
	f.tt.Frame()

	// 缩到窄窗口并手动展开侧栏：此时侧栏完全替代聊天区域。
	f.tt.Resize(700, 600)
	f.tt.Frame()
	if !f.app.layout.narrow {
		t.Fatal("窗口宽度 700 应进入窄窗口布局")
	}
	f.app.toggleSidebar()
	tester.Refresh(f.tt)
	f.tt.Frame()
	if f.app.layout.sidebarHidden() {
		t.Fatal("窄窗口切换侧栏后应处于展开状态")
	}

	// 新回合完成时聊天区被窄窗口侧栏完全遮挡，不得自动标已读。
	f.link().Push(`{"type":"conv.turn","conv":"w1","phase":"finished","outcome":"done","code":"turnDone","text":"已完成","turn_end":200}`)
	f.devices.PushReadState(f.id, hostlink.ReadStateUpdate{
		Entries: map[string]hostlink.ReadStateEntry{
			"s1": {TurnEnd: 200, SeenAt: 100, TurnOutcome: chat.OutcomeDone, TurnPreview: "窄窗侧栏期间完成"},
		},
	})
	tester.Refresh(f.tt)
	f.tt.Frame()
	if got := f.devices.ReadState(f.id)["s1"].SeenAt; got != 100 || f.hub.Status(sess, hub.Local{}).Activity != hub.Unread {
		t.Fatalf("窄窗口展开侧栏时不应自动标已读：SeenAt=%d activity=%v", got, f.hub.Status(sess, hub.Local{}).Activity)
	}

	// 收起侧栏回到聊天区后，列表重新挂载并在底部，应自动上报已读。
	f.app.toggleSidebar()
	tester.Refresh(f.tt)
	for range 3 {
		f.tt.Frame()
	}
	if got := f.devices.ReadState(f.id)["s1"].SeenAt; got != 200 || f.hub.Status(sess, hub.Local{}).Activity == hub.Unread {
		t.Fatalf("收起窄窗口侧栏回到聊天区后应自动标已读：SeenAt=%d activity=%v", got, f.hub.Status(sess, hub.Local{}).Activity)
	}
}

func tinyPNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 8, 8))
	for y := range 8 {
		for x := range 8 {
			img.Set(x, y, color.RGBA{R: 60, G: 120, B: 200, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestFullscreenViewerBlocksAutoMarkRead(t *testing.T) {
	f := newChatFixture(t)
	shot := tinyPNG(t)
	f.devices.Handle("sessions.image", func(*hubtest.ChatLink, hubtest.Call) (json.RawMessage, error) {
		return hubtest.PNG(shot)
	})
	sess := hostlink.Session{Backend: f.id, ID: "s1", File: "/home/box/.gemini/antigravity-cli/brain/s1/transcript.jsonl", Title: "修登录页", Cwd: "/home/box/web", Harness: "agy"}

	f.click(t, "修登录页")
	f.link().Push(`{"type":"conv.state","conv":"w1","full":true,"session":"s1","loading_history":false,"turn_end":100}`)
	f.link().Push(`{"type":"conv.items","conv":"w1","full":true,"items":[{"kind":"user","id":"u1","text":"看这张图","images":[{"kind":"session","file":"/s.jsonl","ref":"1.0"}]}]}`)
	f.devices.PushReadState(f.id, hostlink.ReadStateUpdate{
		Full:    true,
		Entries: map[string]hostlink.ReadStateEntry{"s1": {TurnEnd: 100, SeenAt: 100}},
	})
	tester.Refresh(f.tt)
	f.tt.Frame()

	// 等待图片缩略图可点击并打开全屏看大图。
	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, ok := f.tt.AccessNamed("图片"); ok {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("等待图片超时：%q", f.tt.Texts())
		}
		time.Sleep(10 * time.Millisecond)
		tester.Refresh(f.tt)
		f.tt.Frame()
	}
	f.click(t, "图片")
	f.tt.Advance(time.Second)
	f.tt.Frame()

	// 全屏看大图遮盖整个窗口时，新回合完成不得自动标已读。
	f.link().Push(`{"type":"conv.turn","conv":"w1","phase":"finished","outcome":"done","code":"turnDone","text":"已完成","turn_end":200}`)
	f.devices.PushReadState(f.id, hostlink.ReadStateUpdate{
		Entries: map[string]hostlink.ReadStateEntry{
			"s1": {TurnEnd: 200, SeenAt: 100, TurnOutcome: chat.OutcomeDone, TurnPreview: "看大图期间完成"},
		},
	})
	tester.Refresh(f.tt)
	f.tt.Frame()
	if got := f.devices.ReadState(f.id)["s1"].SeenAt; got != 100 || f.hub.Status(sess, hub.Local{}).Activity != hub.Unread {
		t.Fatalf("全屏看大图期间不应自动标已读：SeenAt=%d activity=%v", got, f.hub.Status(sess, hub.Local{}).Activity)
	}

	// 关闭全屏看大图后回到聊天区底部，应立即自动上报已读。
	f.tt.Key(0, ui.KeyEscape)
	f.tt.Advance(time.Second)
	for range 3 {
		f.tt.Frame()
	}
	if got := f.devices.ReadState(f.id)["s1"].SeenAt; got != 200 || f.hub.Status(sess, hub.Local{}).Activity == hub.Unread {
		t.Fatalf("关闭全屏看大图后应自动标已读：SeenAt=%d activity=%v", got, f.hub.Status(sess, hub.Local{}).Activity)
	}
}
