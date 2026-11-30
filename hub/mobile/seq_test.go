package mobile

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/hub"
	"github.com/dzshzx/Zeta/hub/hubtest"
	"github.com/dzshzx/Zeta/hub/locales"
)

func TestUnifiedSeqAcrossChangedAndEventsDoesNotBreakDelta(t *testing.T) {
	c, d, changed := newWatchedCore(t)
	d.OnChat = func(l *hubtest.ChatLink) {
		l.Connect()
		l.OnCall(func(req hubtest.Call) (json.RawMessage, error) {
			if req.Method == "conv.open" {
				for _, line := range hubtest.Recorded("open", req.Conv()) {
					l.Push(line)
				}
			}
			return nil, nil
		})
	}
	var evMu sync.Mutex
	var events []Event
	turnFinishedCh := make(chan struct{}, 1)
	c.SetEventHandler(func(ev Event) {
		evMu.Lock()
		events = append(events, ev)
		evMu.Unlock()
		if ev.Type == hub.EventTurnFinished {
			select {
			case turnFinishedCh <- struct{}{}:
			default:
			}
		}
	})

	p := call[Probed](t, c, "probe", map[string]string{"target": "me@box"})
	call[OKReply](t, c, "add", map[string]string{"token": p.Token})
	id := call[State](t, c, "state", nil).Devices[0].ID

	cur := ApplyDelta(State{}, call[StateDelta](t, c, "state.delta", map[string]any{"since": 0}))
	openRep := call[OpenReply](t, c, "new", map[string]string{"backend": id})
	if !openRep.OK || openRep.ConvID == "" {
		t.Fatalf("openRep = %+v", openRep)
	}
	until(t, c, changed, func() bool { ch := c.hub.Chat(); return ch != nil && ch.Conv != nil && !ch.Opening })
	cur = ApplyDelta(cur, call[StateDelta](t, c, "state.delta", map[string]any{"since": cur.Seq}))

	l := d.Chat(id)
	convName := ""
	c.Do(func() { convName = c.hub.Chat().Conv.Name() })
	for _, line := range hubtest.Recorded("permission", convName) {
		l.Push(line)
	}
	for _, line := range hubtest.Recorded("turn", convName) {
		l.Push(line)
	}
	select {
	case <-turnFinishedCh:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for turnFinished event")
	}
	c.Do(func() {})

	evMu.Lock()
	gotEvents := slices.Clone(events)
	evMu.Unlock()
	if len(gotEvents) < 3 {
		t.Fatalf("expected pendingChanged + turnEnding + turnFinished, got %+v", gotEvents)
	}
	var prev uint64
	for _, ev := range gotEvents {
		if ev.Seq == 0 || ev.Seq <= prev {
			t.Fatalf("event seq not strictly increasing: prev=%d ev=%+v all=%+v", prev, ev, gotEvents)
		}
		prev = ev.Seq
	}
	if prev > c.Seq() {
		t.Fatalf("last event seq %d exceeded Core.Seq %d", prev, c.Seq())
	}

	// 事件消耗了部分序号后，客户端仍以旧 since=cur.Seq 拉取 state.delta，不得破坏 baseline.seq 对齐而误回退全量。
	delta := call[StateDelta](t, c, "state.delta", map[string]any{"since": cur.Seq})
	if delta.Full {
		t.Fatalf("emitEvent must not force full delta fallback: since=%d delta=%+v", cur.Seq, delta)
	}
	if delta.Seq < prev {
		t.Fatalf("delta.Seq=%d < last event seq=%d", delta.Seq, prev)
	}
}

type gatedSeqEnv struct {
	c           *Core
	hostID      string
	gateMu      sync.Mutex
	releaseOpen chan struct{}
	releaseFork chan struct{}
	openErr     error
	forkErr     error
	callsCh     chan hubtest.Call
}

func newGatedSeqEnv(t *testing.T) *gatedSeqEnv {
	t.Helper()
	c, d, _ := newWatchedCore(t)
	env := &gatedSeqEnv{
		c:           c,
		releaseOpen: make(chan struct{}),
		releaseFork: make(chan struct{}),
		callsCh:     make(chan hubtest.Call, 32),
	}
	d.OnChat = func(l *hubtest.ChatLink) {
		l.Connect()
		l.OnCall(func(req hubtest.Call) (json.RawMessage, error) {
			env.callsCh <- req
			return env.handleCall(l, req)
		})
	}
	p := call[Probed](t, c, "probe", map[string]string{"target": "me@box"})
	call[OKReply](t, c, "add", map[string]string{"token": p.Token})
	env.hostID = call[State](t, c, "state", nil).Devices[0].ID
	return env
}

func (e *gatedSeqEnv) handleCall(l *hubtest.ChatLink, req hubtest.Call) (json.RawMessage, error) {
	switch req.Method {
	case "conv.open":
		e.gateMu.Lock()
		rel, err := e.releaseOpen, e.openErr
		e.gateMu.Unlock()
		if rel != nil {
			<-rel
		}
		if err != nil {
			return nil, err
		}
		for _, line := range hubtest.Recorded("open", req.Conv()) {
			l.Push(line)
		}
	case "conv.fork":
		e.gateMu.Lock()
		rel, err := e.releaseFork, e.forkErr
		e.gateMu.Unlock()
		if rel != nil {
			<-rel
		}
		if err != nil {
			return nil, err
		}
		l.Push(`{"type":"conv.state","conv":"` + req.Str("as") + `","full":true,"key":"k-fork","title":"分支"}`)
	case "conv.code_changes":
		return json.RawMessage(`{"files":["a.go"],"insertions":1,"deletions":0}`), nil
	}
	return nil, nil
}

func (e *gatedSeqEnv) waitMethods(t *testing.T, want ...string) map[string]hubtest.Call {
	t.Helper()
	seen := map[string]hubtest.Call{}
	need := map[string]bool{}
	for _, m := range want {
		need[m] = true
	}
	deadline := time.After(5 * time.Second)
	for len(need) > 0 {
		select {
		case got := <-e.callsCh:
			seen[got.Method] = got
			delete(need, got.Method)
		case <-deadline:
			t.Fatalf("timed out waiting for methods %v (missing=%v seen=%v)", want, need, seen)
		}
	}
	return seen
}

func assertOpeningConvID(t *testing.T, c *Core, wantConvID string) {
	t.Helper()
	st := call[State](t, c, "state", nil)
	if st.Chat == nil || !st.Chat.Opening || st.Chat.ConvID != wantConvID {
		t.Fatalf("opening state chat = %+v, want ConvID=%q", st.Chat, wantConvID)
	}
}

func TestOpenNewForkImmediateConvIDAndWaitChatReady(t *testing.T) {
	env := newGatedSeqEnv(t)

	// 1. conv.open 阻塞期间：new 立即返回 conv_id，state.Chat 带相同 conv_id，inChat/chatConv 等待完成后执行
	newRep := call[OpenReply](t, env.c, "new", map[string]string{"backend": env.hostID})
	if !newRep.OK || newRep.ConvID == "" {
		t.Fatalf("newRep = %+v", newRep)
	}
	assertOpeningConvID(t, env.c, newRep.ConvID)
	runInFlightAndRelease(t, env, env.releaseOpen, [][2]string{
		{"chat.send", `{"text":"hello"}`},
		{"composer.model", `{"value":"opus"}`},
		{"chat.prepare", `{}`},
		{"codechanges", `{"target":"u1"}`},
	}, "conv.open")
	env.waitMethods(t, "conv.send", "conv.model", "conv.prepare", "conv.code_changes")

	// 2. conv.fork 阻塞期间：fork 立即返回新 conv_id，chat.send 等待分支完成后再发往新对话
	forkRep := call[OpenReply](t, env.c, "fork", map[string]string{"last": "a1"})
	if !forkRep.OK || forkRep.ConvID == "" || forkRep.ConvID == newRep.ConvID {
		t.Fatalf("forkRep = %+v (old=%q)", forkRep, newRep.ConvID)
	}
	assertOpeningConvID(t, env.c, forkRep.ConvID)
	runInFlightAndRelease(t, env, env.releaseFork, [][2]string{
		{"chat.send", `{"text":"after fork"}`},
	}, "conv.fork")
	sendCall := env.waitMethods(t, "conv.send")["conv.send"]
	var forkConvName string
	env.c.Do(func() { forkConvName = env.c.hub.Chat().Conv.Name() })
	if sendCall.Conv() != forkConvName {
		t.Fatalf("send after fork went to %q, want %q", sendCall.Conv(), forkConvName)
	}

	// 3. open 失败时 WaitChatReady 返回打开错误，而不是 MobileChatNotOpen
	verifyOpenFailurePropagates(t, env)

	// 4. 离线设备打开仍分配确定性 conv_id 并出现在 OpenReply 与 state.Chat 中
	call[OKReply](t, env.c, "connect", map[string]any{"id": env.hostID, "on": false})
	offRep := call[OpenReply](t, env.c, "new", map[string]string{"backend": env.hostID})
	st := call[State](t, env.c, "state", nil)
	if offRep.ConvID == "" || st.Chat == nil || !st.Chat.Off || st.Chat.ConvID != offRep.ConvID {
		t.Fatalf("offline open: rep=%+v chat=%+v", offRep, st.Chat)
	}
}

func runInFlightAndRelease(t *testing.T, env *gatedSeqEnv, release chan struct{}, calls [][2]string, waitMethod string) {
	t.Helper()
	var wg sync.WaitGroup
	errs := make(chan string, len(calls))
	for _, spec := range calls {
		wg.Add(1)
		go func(method, body string) {
			defer wg.Done()
			if why := failure(env.c, method, body); why != "" {
				errs <- method + ": " + why
			}
		}(spec[0], spec[1])
	}
	env.waitMethods(t, waitMethod)
	close(release)
	wg.Wait()
	close(errs)
	for e := range errs {
		t.Fatalf("in-flight wait failed: %s", e)
	}
}

func verifyOpenFailurePropagates(t *testing.T, env *gatedSeqEnv) {
	t.Helper()
	relFail := make(chan struct{})
	env.gateMu.Lock()
	env.releaseOpen, env.openErr = relFail, errors.New("ssh down")
	env.gateMu.Unlock()
	openFailRep := call[OpenReply](t, env.c, "open", map[string]string{"backend": env.hostID, "id": "s-fail"})
	if !openFailRep.OK || openFailRep.ConvID == "" {
		t.Fatalf("openFailRep = %+v", openFailRep)
	}
	failMsg := make(chan string, 1)
	go func() { failMsg <- failure(env.c, "chat.send", `{"text":"never"}`) }()
	close(relFail)
	gotFail := <-failMsg
	if gotFail == "" || strings.Contains(gotFail, locales.MobileChatNotOpen()) || !strings.Contains(gotFail, "ssh down") {
		t.Fatalf("expected open failure error, got %q", gotFail)
	}
}
