package chatpage

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/hub"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest"
)

// 没有连接的设备用中枢编进去的描述：每种工具都有界面上的名字，空的工具名是默认工具。
func TestHarnessFallsBackToBuiltin(t *testing.T) {
	h := new(hub.Hub) // 没有任何设备、连接
	list := h.Harnesses("no-such-device")
	if len(list) == 0 {
		t.Fatal("编进去的描述是空的")
	}
	for _, info := range list {
		if info.Names.Title == "" {
			t.Errorf("%s 没有名字", info.Name)
		}
	}
	if got := Harness(h, "no-such-device", ""); got.Name != list[0].Name {
		t.Errorf("空的工具名得到 %q，要默认工具 %q", got.Name, list[0].Name)
	}
}

// 那台的核心没下发某种工具时，这种工具什么能力都没有，界面上的名字照编进去的那份，不是空的。
func TestHarnessKeepsNameWhenCoreOmitsTool(t *testing.T) {
	f := newChatFixture(t)
	if f.hub.Remote(f.id) == nil {
		t.Fatal("设备没连上")
	}
	l := f.link()
	l.SetHarnesses(func() (json.RawMessage, error) {
		return json.RawMessage(`{"harnesses":[{"name":"claude","names":{"title":"Claude Code"}}]}`), nil
	})
	l.Drop("断了")
	l.Connect()
	uitest.Until(t, f.tt, nil, "换上核心下发的描述", 10*time.Second, func() bool { return len(f.hub.Harnesses(f.id)) == 1 })
	agy := Harness(f.hub, f.id, sessionproto.HarnessAgy)
	if agy.Name != sessionproto.HarnessAgy || agy.Names.Title == "" || agy.Caps.Sandbox || len(agy.Tools) > 0 {
		t.Fatalf("核心没下发的工具：%+v", agy)
	}
}
