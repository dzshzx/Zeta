package androidbridge

import (
	"slices"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/hub/hubtest"
	"github.com/dzshzx/Zeta/hub/mobile"
)

func TestBridgeInitPhoneKeepAliveAndSetConfig(t *testing.T) {
	h := startHarness(t)
	h.initDefault(map[string]any{
		"away":               true,
		"silent":             true,
		"phone":              true,
		"phone_keep_alive":   true,
		"phone_tools":        []map[string]any{{"name": "screen"}},
		"phone_instructions": "keep alive",
	})

	p := decodeAs[mobile.Probed](t, h.call("probe", map[string]any{"target": "me@box"}))
	h.call("add", map[string]any{"token": p.Token})
	st, _ := h.fullState()
	hostID := st.Devices[0].ID

	// 息屏后台添加主机后也应立即建连 chatConn 并发送 phone.register，同时不恢复 WatchSessions。
	var link *hubtest.ChatLink
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		link = h.dev.Chat(hostID)
		if link != nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if link == nil || link.Closed() {
		t.Fatal("phone_keep_alive=true 时息屏后台应主动建立 chatConn")
	}
	if slices.Contains(h.dev.Watching(), hostID) {
		t.Fatal("息屏后台不得恢复 WatchSessions")
	}
	link.Connect()
	deadline = time.Now().Add(5 * time.Second)
	var sawReg bool
	for time.Now().Before(deadline) {
		for _, c := range link.Took() {
			if c.Method == "phone.register" {
				sawReg = true
			}
		}
		if sawReg {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !sawReg {
		t.Fatal("phone_keep_alive=true 未触发 phone.register")
	}

	// 通过 phone.set_config 关闭 keep_alive，空闲连接应立即干净断连。
	h.call("phone.set_config", map[string]any{
		"enabled":    true,
		"keep_alive": false,
	})
	if !link.Closed() {
		t.Fatal("phone.set_config keep_alive=false 后息屏空闲 chatConn 应立即关闭")
	}
}
