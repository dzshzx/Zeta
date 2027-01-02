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
	return hub.Ports{Conn: d, Files: d, SSHConfig: d}
}

func newCore(t *testing.T) (*Core, *hubtest.Devices) {
	c, d, _ := newWatchedCore(t)
	return c, d
}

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
	t.Cleanup(c.Close)
	return c, d, changed
}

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

func settle(t *testing.T, c *Core) {
	t.Helper()
	for range 2 {
		_ = call[Prompts](t, c, "prompts", nil)
	}
}

func drainChanged(t *testing.T, c *Core, changed <-chan struct{}) {
	t.Helper()
	settle(t, c)
	for len(changed) > 0 {
		<-changed
	}
}

func (c *Core) Call(method string, params []byte) (out []byte) {
	c.CallValueWith(method, params, func(result any, err error) {
		if err != nil {
			out, _ = json.Marshal(struct {
				Error string `json:"error"`
			}{Error: locales.ErrorText(err)})
			return
		}
		var merr error
		if out, merr = json.Marshal(result); merr != nil {
			out, _ = json.Marshal(struct {
				Error string `json:"error"`
			}{Error: merr.Error()})
		}
	})
	return out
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

func fullState(t *testing.T, c *Core) State {
	t.Helper()
	d := call[StateDelta](t, c, "state.delta", map[string]any{"since": 0})
	if !d.Full || d.State == nil {
		t.Fatalf("state.delta(since=0) 未返回全量：%+v", d)
	}
	return *d.State
}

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

func probeDevice(t *testing.T, c *Core, target, key string) Probed {
	t.Helper()
	hk := call[HostKeyReply](t, c, "hostkey.fetch", map[string]string{"target": target})
	params := map[string]string{"target": target, "expected": hk.HostKey}
	if key != "" {
		params["key"] = key
	}
	return call[Probed](t, c, "probe", params)
}

func TestProbeAddListOpen(t *testing.T) {
	c, d := newCore(t)
	p := probeDevice(t, c, " me@box ", "")
	if p.Token == "" || p.HostKey == "" {
		t.Fatalf("探测 %+v", p)
	}
	added := call[AddReply](t, c, "add", map[string]string{"token": p.Token})
	if added.Device.ID == "" || added.Device.Hostname != "me@box" || added.Device.Fingerprint == "" {
		t.Fatalf("add 返回异常：%+v", added)
	}
	if why := failure(c, "add", `{"token":"`+p.Token+`"}`); why != locales.MobileProbeFirst() {
		t.Errorf("凭据用了第二次：%q", why)
	}
	id := fullState(t, c).Devices[0].ID
	d.Push(id, hostlink.SessionsUpdate{Full: true, Upsert: []hostlink.Session{{ID: "s1", Title: "第一个", Cwd: "/home/me/w", Updated: 2}}})
	c.Do(func() {})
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
	call[OpenReply](t, c, "open", map[string]string{"backend": id, "id": "elsewhere"})
	if fg := fullState(t, c).ForegroundChat(); fg == nil || fg.Session != "elsewhere" || fg.Backend != id {
		t.Fatalf("列表外的会话 %+v", fg)
	}
	call[OpenReply](t, c, "open", map[string]string{"backend": id, "id": "s1"})
	fg := fullState(t, c).ForegroundChat()
	if fg == nil || fg.Session != "s1" || fg.Backend != id || fg.Title != "第一个" {
		t.Fatalf("对话 %+v", fg)
	}
	if want := "Antigravity conversation s1 | cwd: /home/me/w | host: me@box | title: 第一个"; fg.SessionLink != want {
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
