package hubfix

import (
	"encoding/json"
	"testing"

	"github.com/dzshzx/Zeta/client/sshlink"
	"github.com/dzshzx/Zeta/hub"
	"github.com/dzshzx/Zeta/hub/hubtest"
	"github.com/dzshzx/Zeta/hub/settings"
)

// Hub 是不连设备的中枢：假设备（hubtest），后台的事当场跑完，设置在测试的临时目录里。还没 Start：调用方接好窗口再 Start。
func Hub(t testing.TB) (*hubtest.Devices, *hub.Hub) {
	t.Helper()
	return HubWithPost(t, func(fn func()) { fn() })
}

// HubWithPost 将设备结果交给测试窗口处理，模拟真窗口的主线程回调。
func HubWithPost(t testing.TB, post func(func())) (*hubtest.Devices, *hub.Hub) {
	t.Helper()
	s, err := settings.Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	d := hubtest.NewDevices()
	sync := func(f func()) { f() }
	h := hub.New(s, hub.Ports{Conn: d, Files: d, SSHConfig: d}, sync, post)
	h.SearchDelay = 0
	return d, h
}

// AddHosts 加好名叫 names 的几台（假设备上找到的样子）。
func AddHosts(t testing.TB, h *hub.Hub, d *hubtest.Devices, names ...string) []sshlink.Host {
	t.Helper()
	var hosts []sshlink.Host
	for _, name := range names {
		x, err := h.AddHost(name, "", d.Found(name))
		if err != nil {
			t.Fatal(err)
		}
		hosts = append(hosts, x)
	}
	return hosts
}

// ServeChats 让假设备上的对话连接都连上，像假的 serve 那样答：conv.open 时推来录好的整份（OpenRecording），
// 别的请求照 answers 答（没给的答成功；config.models.read 答空的清单）。answers 之后改了也照改过的答。
func ServeChats(d *hubtest.Devices, answers map[string]string) {
	d.OnChat = func(l *hubtest.ChatLink) {
		l.Connect()
		l.OnCall(func(c hubtest.Call) (json.RawMessage, error) {
			if c.Method == "conv.take_recalled" {
				l.Push(`{"type":"conv.state","conv":"` + c.Conv() + `","recalled":null}`) // 核心取走以后清掉
			}
			if c.Method == "conv.open" {
				for _, line := range OpenRecorded(c) {
					l.Push(line)
				}
			}
			if r := answers[c.Method]; r != "" {
				return json.RawMessage(r), nil
			}
			if c.Method == "config.models.read" {
				return json.RawMessage(`{}`), nil
			}
			return nil, nil
		})
	}
}

// OpenRecording：接着旧会话打开时推冷客户端首次打开已有会话录的（含完整历史），新对话推空的。
func OpenRecording(c hubtest.Call) string {
	if c.Str("session") != "" {
		return "history"
	}
	return "open"
}

// OpenRecorded 按真实核心的 conv.open 协议回显本次请求的 session、slot 与 fence，避免多轮切换时旧 fence 被栅栏丢弃或覆写会话编号。
func OpenRecorded(c hubtest.Call) []string {
	lines := hubtest.Recorded(OpenRecording(c), c.Conv())
	sid := c.Str("session")
	slot := c.Str("slot")
	fence := callUint(c.Params["fence"])
	out := make([]string, 0, len(lines))
	for _, line := range lines {
		var msg map[string]any
		if json.Unmarshal([]byte(line), &msg) != nil {
			out = append(out, line)
			continue
		}
		switch msg["type"] {
		case "conv.state":
			if sid != "" {
				msg["session"] = sid
			}
		case "conv.items":
			if slot != "" {
				msg["slot"] = slot
			} else {
				delete(msg, "slot")
			}
			if fence > 0 {
				msg["fence"] = fence
			} else {
				delete(msg, "fence")
			}
		}
		b, err := json.Marshal(msg)
		if err != nil {
			out = append(out, line)
			continue
		}
		out = append(out, string(b))
	}
	return out
}

func callUint(v any) uint64 {
	switch n := v.(type) {
	case uint64:
		return n
	case int:
		if n > 0 {
			return uint64(n)
		}
	case float64:
		if n > 0 {
			return uint64(n)
		}
	}
	return 0
}
