package mobile

import (
	"encoding/json"
	"sync"
	"testing"

	"github.com/dzshzx/Zeta/hub/hubtest"
)

// new 同时带设备和工作目录、设备又不是上次选的那台时（Android 每次都这样发），只开一个对话：
// 换设备不能先在默认目录开一个、再在指定目录开一个，否则设备上会多起一个 Claude Code 进程。
func TestNewOnOtherBackendWithCwdOpensOnce(t *testing.T) {
	c, d, changed := newWatchedCore(t)
	var mu sync.Mutex
	var cwds []string
	d.OnChat = func(l *hubtest.ChatLink) {
		l.Connect()
		l.OnCall(func(call hubtest.Call) (json.RawMessage, error) {
			if call.Method == "conv.open" {
				mu.Lock()
				cwds = append(cwds, call.Str("cwd"))
				mu.Unlock()
				for _, line := range hubtest.Recorded("open", call.Conv()) {
					l.Push(line)
				}
			}
			return nil, nil
		})
	}
	for _, target := range []string{"me@box", "me@box2"} {
		p := call[Probed](t, c, "probe", map[string]string{"target": target})
		call[AddReply](t, c, "add", map[string]string{"token": p.Token})
	}
	var id string
	for _, dev := range call[State](t, c, "state", nil).Devices {
		if dev.ID != c.hub.Backend() && dev.ID != "local" {
			id = dev.ID
		}
	}
	if id == "" {
		t.Fatalf("前提不成立：找不到 Backend（%s）以外的远程设备", c.hub.Backend())
	}
	call[OpenReply](t, c, "new", map[string]string{"backend": id, "cwd": "/work"})
	until(t, c, changed, func() bool { ch := c.hub.Conv(c.hub.ForegroundID()); return ch != nil && !ch.Opening })
	c.Do(func() {})
	mu.Lock()
	defer mu.Unlock()
	if len(cwds) != 1 || cwds[0] != "/work" {
		t.Fatalf("conv.open 的工作目录依次是 %q，应只开一次、开在 /work", cwds)
	}
	if got := c.hub.Backend(); got != id {
		t.Fatalf("Backend 是 %q，应记成 %q", got, id)
	}
}
