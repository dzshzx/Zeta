package mobile

import (
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/dzshzx/Zeta/hub/chat/items"
	"github.com/dzshzx/Zeta/hub/hubtest"
)

// 订阅的后台对话：订阅时整份、之后只交变化、套上后和快照一样；没订阅的不交；换进聊天窗格时归 chat、换出来后从整份开始。
func TestBackgroundWatchDelta(t *testing.T) {
	c, d, changed, id := setupDeltaCore(t)
	// 假核心像真的一样：每次 conv.open 交状态和这个对话到现在为止的全部条目
	var mu sync.Mutex
	pushed := map[string][]string{}
	d.OnChat = func(l *hubtest.ChatLink) {
		l.Connect()
		l.OnCall(func(call hubtest.Call) (json.RawMessage, error) {
			if call.Method == "conv.open" {
				mu.Lock()
				all := strings.Join(pushed[call.Conv()], ",")
				mu.Unlock()
				l.Push(hubtest.Recorded("open", call.Conv())[0])
				l.Push(`{"type":"conv.items","conv":"` + call.Conv() + `","full":true,"items":[` + all + `]}`)
			}
			return nil, nil
		})
	}
	cur := ApplyDelta(State{}, call[StateDelta](t, c, "state.delta", map[string]any{"since": 0}))
	call[OKReply](t, c, "new", map[string]string{"backend": id})
	until(t, c, changed, func() bool { ch := c.hub.Conv(c.hub.ForegroundID()); return ch != nil && !ch.Opening })
	waitModelCatalogReady(t, c, changed)
	bg := call[BackgroundInfo](t, c, "bg.open_and_send", map[string]any{"backend": id, "session_id": "sid-b"})
	var name string
	c.Do(func() {
		name = c.hub.Conv(bg.ConvID).Conv.Name()
	})
	l := d.Chat(id)
	push := func(text string) {
		item := fmt.Sprintf(`{"kind":"answer","id":"b-%s","text":"%s"}`, text, text)
		mu.Lock()
		n := len(pushed[name])
		pushed[name] = append(pushed[name], item)
		mu.Unlock()
		l.Push(fmt.Sprintf(`{"type":"conv.items","conv":"%s","at":%d,"remove":0,"items":[%s]}`, name, n, item))
		until(t, c, changed, func() bool {
			ch := c.hub.Conv(bg.ConvID)
			return ch != nil && ch.Conv != nil && slices.ContainsFunc(ch.Conv.Items(), func(it items.Item) bool { return it.ID == "b-"+text })
		})
	}
	delta := func() StateDelta {
		dl := call[StateDelta](t, c, "state.delta", map[string]any{"since": cur.Seq})
		cur = ApplyDelta(cur, dl)
		return dl
	}
	delta()

	push("一")
	if dl := delta(); dl.Full || len(dl.Background) != 0 {
		t.Fatalf("没订阅的后台对话不该交：%+v", dl)
	}

	call[OKReply](t, c, "bg.watch", map[string]any{"conv_ids": []string{bg.ConvID, "no-such"}})
	dl := delta()
	if dl.Full || len(dl.Background) != 1 || dl.Background[0].ConvID != bg.ConvID {
		t.Fatalf("订阅后应只交这一个后台对话：%+v", dl)
	}
	if n, ok := fullItems(&dl.Background[0]); !ok || n != 1 {
		t.Fatalf("订阅后第一次应整份交条目：%+v", dl.Background[0].Items)
	}

	push("二")
	dl = delta()
	if len(dl.Background) != 1 || len(dl.Background[0].Items) != 1 || dl.Background[0].Items[0].Full {
		t.Fatalf("之后只交变化：%+v", dl.Background)
	}
	snap := call[State](t, c, "state.snapshot", nil)
	cur = ApplyDelta(cur, StateDelta{Seq: cur.Seq, BaseSeq: cur.Seq})
	if !reflect.DeepEqual(cur.Background, snap.Background) {
		t.Fatalf("套上的和快照不一样：\napplied: %s\nsnapshot: %s", mustJSON(cur.Background), mustJSON(snap.Background))
	}
	if n, _ := fullItems(&snap.Background[0]); n != 2 {
		t.Fatalf("快照应整份带两条：%+v", snap.Background[0].Items)
	}
	cur = snap

	// 换进聊天窗格：条目归 chat（整份），background 不再带它
	call[OpenReply](t, c, "open", map[string]string{"backend": id, "id": "sid-b"})
	until(t, c, changed, func() bool {
		ch := c.hub.Conv(c.hub.ForegroundID())
		return ch != nil && !ch.Opening && c.hub.ForegroundID() == bg.ConvID
	})
	dl = call[StateDelta](t, c, "state.delta", map[string]any{"since": cur.Seq})
	if dl.State == nil || dl.State.Chat == nil || dl.State.Chat.ConvID != bg.ConvID || len(dl.State.Background) != 0 {
		t.Fatalf("换进聊天窗格后应由 chat 交、background 不带：%+v", dl)
	}
	cur = ApplyDelta(cur, dl)
	push("三")
	dl = delta()
	if len(dl.Background) != 0 || dl.Chat == nil || len(dl.Chat.Items) != 1 {
		t.Fatalf("在聊天窗格里时条目只从 chat 交：%+v", dl)
	}

	// 取消订阅：再有变化也不交
	call[OKReply](t, c, "bg.watch", map[string]any{"conv_ids": []string{}})
	call[OKReply](t, c, "new", map[string]string{"backend": id})
	until(t, c, changed, func() bool {
		ch := c.hub.Conv(c.hub.ForegroundID())
		return ch != nil && !ch.Opening && c.hub.ForegroundID() != bg.ConvID
	})
	cur = ApplyDelta(cur, call[StateDelta](t, c, "state.delta", map[string]any{"since": cur.Seq}))
	if len(cur.Background) != 0 {
		t.Fatalf("没订阅时不该有 background：%+v", cur.Background)
	}
}

// 订阅着的对话从聊天窗格换出来、回到后台：background 从整份重新开始，不接着 chat 交过的那些。
func TestBackgroundWatchAfterLeavingChat(t *testing.T) {
	c, d, changed, id := setupDeltaCore(t)
	c.Do(func() { c.hub.SetTrackRunning(true) })
	call[OKReply](t, c, "new", map[string]string{"backend": id})
	until(t, c, changed, func() bool { ch := c.hub.Conv(c.hub.ForegroundID()); return ch != nil && !ch.Opening })
	first := c.hub.ForegroundID()
	call[OKReply](t, c, "bg.watch", map[string]any{"conv_ids": []string{first}})
	cur := ApplyDelta(State{}, call[StateDelta](t, c, "state.delta", map[string]any{"since": 0}))
	if len(cur.Background) != 0 {
		t.Fatalf("在聊天窗格里时 background 不带它：%+v", cur.Background)
	}
	// 让它忙着：换走聊天窗格时留在后台
	var name string
	c.Do(func() { name = c.hub.Conv(c.hub.ForegroundID()).Conv.Name() })
	d.Chat(id).Push(`{"type":"conv.state","conv":"` + name + `","busy":true}`)
	until(t, c, changed, func() bool { return c.hub.Conv(c.hub.ForegroundID()).Conv.Busy() })
	call[OKReply](t, c, "new", map[string]string{"backend": id})
	until(t, c, changed, func() bool {
		ch := c.hub.Conv(c.hub.ForegroundID())
		return ch != nil && !ch.Opening && c.hub.ForegroundID() != first
	})
	var open bool
	c.Do(func() { ch := c.hub.Conv(first); open = ch != nil && ch.Conv != nil })
	if !open {
		t.Fatal("忙着的对话换走后应留在后台")
	}
	dl := call[StateDelta](t, c, "state.delta", map[string]any{"since": cur.Seq})
	bgs := dl.Background
	if dl.State != nil {
		bgs = dl.State.Background
	}
	if len(bgs) != 1 || bgs[0].ConvID != first {
		t.Fatalf("换出聊天窗格后应在 background 里：%+v", dl)
	}
	if _, ok := fullItems(&bgs[0]); !ok {
		t.Fatalf("换出来后应从整份开始：%+v", bgs[0].Items)
	}
}
