package chatpage

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/hub"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
)

// HarnessIcon 按工具名返回各自图标，未知或空名字回退默认新建工具（Antigravity）。
func TestHarnessIcon(t *testing.T) {
	if got := HarnessIcon(sessionproto.HarnessAgy); got != widget.IconHarnessAgy {
		t.Errorf("agy 图标不对")
	}
	if got := HarnessIcon(sessionproto.HarnessCodex); got != widget.IconHarnessCodex {
		t.Errorf("codex 图标不对")
	}
	if got := HarnessIcon(""); got != widget.IconHarnessAgy {
		t.Errorf("空工具名应回退默认新建工具（agy）图标")
	}
	if got := HarnessIcon("unknown"); got != widget.IconHarnessAgy {
		t.Errorf("未知工具名应回退默认新建工具（agy）图标")
	}
}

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
	def, ok := sessionproto.FindHarness(list, sessionproto.DefaultNewHarness())
	if !ok {
		t.Fatalf("内置描述缺少默认工具 %q", sessionproto.DefaultNewHarness())
	}
	if got := Harness(h, "no-such-device", ""); got.Name != def.Name {
		t.Errorf("空的工具名得到 %q，要默认工具 %q", got.Name, def.Name)
	}
}

func TestHarnessKeepsNameWhenCoreOmitsTool(t *testing.T) {
	f := newChatFixture(t)
	if f.hub.Remote(f.id) == nil {
		t.Fatal("设备没连上")
	}
	l := f.link()
	l.SetHarnesses(func() (json.RawMessage, error) {
		return json.RawMessage(`{"harnesses":[{"name":"agy","names":{"title":"Antigravity"}}]}`), nil
	})
	l.Drop("断了")
	l.Connect()
	uitest.Until(t, f.tt, nil, "换上核心下发的描述", 10*time.Second, func() bool { return len(f.hub.Harnesses(f.id)) == 1 })
	codex := Harness(f.hub, f.id, sessionproto.HarnessCodex)
	if codex.Name != sessionproto.HarnessCodex || codex.Names.Title == "" || codex.Caps.Sandbox || len(codex.Tools) > 0 {
		t.Fatalf("核心没下发的 Codex 工具：%+v", codex)
	}
}
