package mobile

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/hub"
	"github.com/dzshzx/Zeta/hub/hubtest"
	"github.com/dzshzx/Zeta/hub/locales"
	"github.com/dzshzx/Zeta/hub/settings"
)

func testPorts(d *hubtest.Devices) hub.Ports {
	return hub.Ports{Conn: d, Files: d, SSHConfig: d, Local: d}
}

func newCore(t *testing.T) (*Core, *hubtest.Devices) {
	c, d, _ := newWatchedCore(t)
	return c, d
}

// newWatchedCore 另给一个收「有变化了」的通道（每次变化最多攒一个）。
func newWatchedCore(t *testing.T) (*Core, *hubtest.Devices, chan struct{}) {
	t.Helper()
	s, err := settings.Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	d := hubtest.NewDevices()
	changed := make(chan struct{}, 1)
	c := New(s, testPorts(d), func() {
		select {
		case changed <- struct{}{}:
		default:
		}
	})
	c.Do(c.hub.Start)
	// 测试结束先关核心（等后台的草稿写盘写完），再轮到 t.TempDir 删设置目录
	t.Cleanup(c.Close)
	return c, d, changed
}

// until 等到 ok 为真：每有一次变化看一次（ok 在核心的 goroutine 上跑）。等的是事件，不设时限，卡住时由 go test 的超时报出来。
func until(t *testing.T, c *Core, changed chan struct{}, ok func() bool) {
	t.Helper()
	for {
		var done bool
		c.Do(func() { done = ok() })
		if done {
			return
		}
		<-changed
	}
}

// settle 等到此前排进核心的事都处理完、该发的「有变化了」也发了。核心按批处理、整批做完才通知，
// 所以读两次：第一次可能与前面的事同一批，第二次必在下一批。读不算变化，自己不会引出通知。
func settle(t *testing.T, c *Core) {
	t.Helper()
	for range 2 {
		_ = call[Prompts](t, c, "prompts", nil)
	}
}

// drainChanged 等核心安静下来，取走已有的「有变化了」。
func drainChanged(t *testing.T, c *Core, changed <-chan struct{}) {
	t.Helper()
	settle(t, c)
	for len(changed) > 0 {
		<-changed
	}
}

func call[T any](t *testing.T, c *Core, method string, params any) T {
	t.Helper()
	raw, _ := json.Marshal(params)
	out := c.Call(method, raw)
	var failed struct{ Error string }
	var keys map[string]json.RawMessage
	if json.Unmarshal(out, &failed) == nil && failed.Error != "" &&
		json.Unmarshal(out, &keys) == nil && len(keys) == 1 {
		t.Fatalf("%s：%s", method, failed.Error)
	}
	var v T
	if err := json.Unmarshal(out, &v); err != nil {
		t.Fatalf("%s 的结果 %s：%v", method, out, err)
	}
	return v
}

func failure(c *Core, method string, params string) string {
	var failed struct{ Error string }
	_ = json.Unmarshal(c.Call(method, []byte(params)), &failed)
	return failed.Error
}

// fullState 经 state.delta(since=0) 拉取全量快照（只读无副作用）。
func fullState(t *testing.T, c *Core) State {
	t.Helper()
	d := call[StateDelta](t, c, "state.delta", map[string]any{"since": 0})
	if !d.Full || d.State == nil {
		t.Fatalf("state.delta(since=0) 未返回全量：%+v", d)
	}
	return *d.State
}

// deltaClient 模拟持游标的增量客户端，用于验证 state.delta 增量流。
type deltaClient struct {
	state  State
	cursor string
}

func newDeltaClient(t *testing.T, c *Core) *deltaClient {
	t.Helper()
	d := call[StateDelta](t, c, "state.delta", map[string]any{"since": 0})
	if !d.Full || d.State == nil {
		t.Fatalf("initial state.delta(since=0) = %+v", d)
	}
	return &deltaClient{state: *d.State, cursor: d.Cursor}
}

func (dc *deltaClient) pull(t *testing.T, c *Core) StateDelta {
	t.Helper()
	d := call[StateDelta](t, c, "state.delta", map[string]any{"since": dc.state.Seq, "cursor": dc.cursor})
	dc.state = ApplyDelta(dc.state, d)
	if d.Cursor != "" {
		dc.cursor = d.Cursor
	}
	return d
}

func (dc *deltaClient) pullRaw(t *testing.T, c *Core) ([]byte, StateDelta) {
	t.Helper()
	raw := c.Call("state.delta", mustJSON(map[string]any{"since": dc.state.Seq, "cursor": dc.cursor}))
	var d StateDelta
	if err := json.Unmarshal(raw, &d); err != nil {
		t.Fatalf("unmarshal state.delta: %v (%s)", err, raw)
	}
	dc.state = ApplyDelta(dc.state, d)
	if d.Cursor != "" {
		dc.cursor = d.Cursor
	}
	return raw, d
}

// 加设备要先探测，探测的凭据只能用一次；加上以后列着它的会话，点开一个就是聊天页里正在打开的对话。
func TestProbeAddListOpen(t *testing.T) {
	c, d := newCore(t)
	p := call[Probed](t, c, "probe.via", map[string]string{"target": " me@box "})
	if p.Token == "" || p.Fingerprint == "" || p.Hostname != "me@box" {
		t.Fatalf("探测 %+v", p)
	}
	added := call[AddReply](t, c, "add", map[string]string{"token": p.Token})
	if added.ID == "" || added.Device.ID != added.ID {
		t.Fatalf("add 返回异常：%+v", added)
	}
	if why := failure(c, "add", `{"token":"`+p.Token+`"}`); why != locales.MobileProbeFirst() {
		t.Errorf("凭据用了第二次：%q", why)
	}
	id := fullState(t, c).Devices[0].ID
	d.Push(id, hostlink.SessionsUpdate{Full: true, Upsert: []hostlink.Session{{ID: "s1", Title: "第一个", Cwd: "/home/me/w", Updated: 2}}})
	c.Do(func() {}) // 推送经 post 排进核心的 goroutine，等它跑完
	st := fullState(t, c)
	if len(st.Devices) != 1 || st.Devices[0].Target != "me@box" || st.Backend != id || st.Listed != id {
		t.Fatalf("设备 %+v，backend %q，listed %q", st.Devices, st.Backend, st.Listed)
	}
	if len(st.Sessions) != 1 || st.Sessions[0].Title != "第一个" || st.Sessions[0].Place != "w" || st.ForegroundChat() != nil {
		t.Fatalf("会话 %+v，对话 %+v", st.Sessions, st.ForegroundChat())
	}
	if why := failure(c, "open", `{"backend":"gone","id":"s1"}`); why != locales.MobileSessionGone() {
		t.Errorf("点开没有的设备上的：%q", why)
	}
	// 列表里没有的（点通知打开另一台上的）只带设备和会话号去开
	call[OpenReply](t, c, "open", map[string]string{"backend": id, "id": "elsewhere"})
	if fg := fullState(t, c).ForegroundChat(); fg == nil || fg.Session != "elsewhere" || fg.Backend != id {
		t.Fatalf("列表外的会话 %+v", fg)
	}
	call[OpenReply](t, c, "open", map[string]string{"backend": id, "id": "s1"})
	fg := fullState(t, c).ForegroundChat()
	if fg == nil || fg.Session != "s1" || fg.Backend != id || fg.Title != "第一个" {
		t.Fatalf("对话 %+v", fg)
	}
	if want := "Claude Code session s1 | cwd: /home/me/w | host: me@box | title: 第一个"; fg.SessionLink != want {
		t.Fatalf("会话链接 %q，要的是 %q", fg.SessionLink, want)
	}
	call[OpenReply](t, c, "new", map[string]string{"backend": id})
	if fg = fullState(t, c).ForegroundChat(); fg == nil || fg.SessionLink != "" {
		t.Fatalf("空白新对话有会话链接 %+v", fg)
	}
	call[map[string]bool](t, c, "close", nil)
	if fg = fullState(t, c).ForegroundChat(); fg != nil {
		t.Errorf("关掉后还有对话 %+v", fg)
	}
	call[map[string]bool](t, c, "remove", map[string]string{"id": id})
	if st = fullState(t, c); len(st.Devices) != 0 {
		t.Errorf("删掉后还有设备 %+v", st.Devices)
	}
}

func TestBadCalls(t *testing.T) {
	c, _ := newCore(t)
	if why := failure(c, "nope", ""); !strings.Contains(why, "unknown method") {
		t.Errorf("没有的方法：%q", why)
	}
	if why := failure(c, "state.delta", "[1]"); !strings.Contains(why, "JSON object") {
		t.Errorf("参数不是对象：%q", why)
	}
	if why := failure(c, "interrupt", ""); why != locales.MobileChatNotOpen() {
		t.Errorf("没有对话时停止：%q", why)
	}
}

// await 不白等：start 里 panic 答那次 panic；等结果时核心关了、关了以后再调，都答 errClosed。
func TestAwaitReturnsWhenTheCoreIsGone(t *testing.T) {
	c, _ := newCore(t)
	if _, err := c.await(func(done func(error)) { done(nil) }); err != nil {
		t.Fatalf("成了的：%v", err)
	}
	if _, err := c.await(func(func(error)) { panic("坏了") }); err == nil || !strings.Contains(err.Error(), "坏了") {
		t.Fatalf("start 里 panic：%v", err)
	}
	started := make(chan struct{})
	result := make(chan error, 1)
	go func() {
		_, err := c.await(func(func(error)) { close(started) })
		result <- err
	}()
	<-started
	c.Close()
	if err := <-result; !errors.Is(err, errClosed) {
		t.Fatalf("等结果时核心关了：%v", err)
	}
	if _, err := c.await(func(done func(error)) { done(nil) }); !errors.Is(err, errClosed) {
		t.Fatalf("核心关了以后：%v", err)
	}
}
