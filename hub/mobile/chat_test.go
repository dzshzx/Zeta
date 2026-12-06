package mobile

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/dzshzx/Zeta/hub/chat/items"
	"github.com/dzshzx/Zeta/hub/hubtest"
)

// 界面像这样套 state 交来的条目变化：Full 换掉整份，别的按 at、remove 剪接。
func apply(t *testing.T, shown []items.Item, st State) []items.Item {
	t.Helper()
	for _, ch := range st.Chat.Items {
		if ch.Full {
			shown = ch.Items
			continue
		}
		var err error
		if shown, err = items.Splice(shown, ch.At, ch.Remove, ch.Items); err != nil {
			t.Fatal(err)
		}
	}
	return shown
}

// 新对话：打开时 state 交整份条目，之后只交变化，套上以后和整份（items）一样；等确认时 state 带着请求，answer 把回应交给核心。
func TestChatItemsAndAnswer(t *testing.T) {
	c, d, changed := newWatchedCore(t)
	d.OnChat = func(l *hubtest.ChatLink) {
		l.Connect()
		l.OnCall(func(call hubtest.Call) (json.RawMessage, error) {
			if call.Method == "conv.open" {
				for _, line := range hubtest.Recorded("open", call.Conv()) {
					l.Push(line)
				}
			}
			return nil, nil
		})
	}
	p := call[Probed](t, c, "probe", map[string]string{"target": "me@box"})
	call[AddReply](t, c, "add", map[string]string{"token": p.Token})
	id := call[State](t, c, "state", nil).Devices[0].ID
	call[OpenReply](t, c, "new", map[string]string{"backend": id})
	until(t, c, changed, func() bool { ch := c.hub.Conv(c.hub.ForegroundID()); return ch != nil && !ch.Opening })
	st := call[State](t, c, "state", nil)
	if st.Chat == nil || st.Chat.Opening || !st.Chat.Connected || len(st.Chat.Items) != 1 || !st.Chat.Items[0].Full {
		t.Fatalf("打开后 %+v", st.Chat)
	}
	shown := apply(t, nil, st)

	l := d.Chat(id)
	push := func(name string) {
		for _, line := range hubtest.Recorded(name, "w1") {
			l.Push(line)
		}
		c.Do(func() {})
	}
	push("turn")
	st = call[State](t, c, "state", nil)
	if len(st.Chat.Items) == 0 || st.Chat.Items[0].Full {
		t.Fatalf("一轮里交的不是变化：%+v", st.Chat.Items)
	}
	shown = apply(t, shown, st)
	// resync 以后 state 整份重交，和套出来的一样
	call[map[string]bool](t, c, "resync", nil)
	st = call[State](t, c, "state", nil)
	if len(st.Chat.Items) != 1 || !st.Chat.Items[0].Full || len(shown) == 0 || !reflect.DeepEqual(shown, st.Chat.Items[0].Items) {
		t.Fatalf("套出来的 %+v，整份 %+v", shown, st.Chat.Items)
	}

	push("permission")
	st = call[State](t, c, "state", nil)
	if len(st.Chat.Prompts) != 1 || st.Chat.Prompts[0].RequestID == "" {
		t.Fatalf("确认 %+v", st.Chat.Prompts)
	}
	request := st.Chat.Prompts[0].RequestID
	call[map[string]bool](t, c, "answer", map[string]any{"request_id": request, "reply": map[string]string{"kind": "allow"}})
	var answered *hubtest.Call
	until(t, c, changed, func() bool {
		for _, x := range l.Took() {
			if x.Method == "conv.answer" {
				answered = &x
			}
		}
		return answered != nil
	})
	if answered == nil || answered.Str("request_id") != request || replyJSON(answered.Params["reply"]) != `{"kind":"allow"}` {
		t.Fatalf("交给核心的 %+v", answered)
	}
}

func replyJSON(v any) string {
	data, _ := json.Marshal(v)
	return string(data)
}

// 切换到 Conv==nil 的对话（正在打开或设备已断开）时，state 必须带 Full:true 空条目清掉旧对话条目，且离线设备标明 Off=true。
func TestChatSwitchClearsItemsAndReportsOff(t *testing.T) {
	c, d, changed := newWatchedCore(t)
	blockOpen := false
	releaseOpen := make(chan struct{})
	d.OnChat = func(l *hubtest.ChatLink) {
		l.Connect()
		l.OnCall(func(x hubtest.Call) (json.RawMessage, error) {
			if x.Method == "conv.open" {
				if blockOpen {
					<-releaseOpen
				}
				for _, line := range hubtest.Recorded("open", x.Conv()) {
					l.Push(line)
				}
			}
			return nil, nil
		})
	}
	p := call[Probed](t, c, "probe", map[string]string{"target": "me@box"})
	call[AddReply](t, c, "add", map[string]string{"token": p.Token})
	id := call[State](t, c, "state", nil).Devices[0].ID
	call[OpenReply](t, c, "new", map[string]string{"backend": id})
	until(t, c, changed, func() bool { ch := c.hub.Conv(c.hub.ForegroundID()); return ch != nil && ch.Conv != nil && !ch.Opening })

	l := d.Chat(id)
	for _, line := range hubtest.Recorded("turn", "w1") {
		l.Push(line)
	}
	c.Do(func() {})
	st := call[State](t, c, "state", nil)
	shown := apply(t, nil, st)
	if len(shown) == 0 {
		t.Fatal("第一个对话应有条目")
	}

	// 1) 切到一个正在打开中的新对话（Conv==nil）：必须发 Full:true 空条目，apply 后清空旧条目
	blockOpen = true
	call[OpenReply](t, c, "new", map[string]string{"backend": id})
	st = call[State](t, c, "state", nil)
	if st.Chat == nil || !st.Chat.Opening || st.Chat.Off {
		t.Fatalf("打开中状态异常：%+v", st.Chat)
	}
	if len(st.Chat.Items) != 1 || !st.Chat.Items[0].Full || len(st.Chat.Items[0].Items) != 0 {
		t.Fatalf("Conv==nil 时应发 Full:true 空条目，实际 %+v", st.Chat.Items)
	}
	if shown = apply(t, shown, st); len(shown) != 0 {
		t.Fatalf("切换后残留旧条目：%d", len(shown))
	}
	close(releaseOpen)
	until(t, c, changed, func() bool { ch := c.hub.Conv(c.hub.ForegroundID()); return ch != nil && ch.Conv != nil && !ch.Opening })

	// 2) 设备断开（Off=true）后再打开新对话：Chat.Off 为真，且同样清空条目
	call[map[string]bool](t, c, "connect", map[string]any{"id": id, "on": false})
	call[OpenReply](t, c, "new", map[string]string{"backend": id})
	st = call[State](t, c, "state", nil)
	if st.Chat == nil || !st.Chat.Off || st.Chat.Opening {
		t.Fatalf("离线设备状态异常：%+v", st.Chat)
	}
	if len(st.Chat.Items) != 1 || !st.Chat.Items[0].Full || len(st.Chat.Items[0].Items) != 0 {
		t.Fatalf("离线设备应发 Full:true 空条目，实际 %+v", st.Chat.Items)
	}
}
