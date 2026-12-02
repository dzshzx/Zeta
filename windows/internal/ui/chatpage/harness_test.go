package chatpage

import (
	"slices"
	"testing"

	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/hub"
)

// 比本版新的核心下发了本版不认识的工具时，工具菜单、设备页的切换只列认得的，先后照描述。
func TestKnownHarnessesSkipsUnknownTools(t *testing.T) {
	list := []sessionproto.HarnessInfo{{Name: sessionproto.HarnessClaude}, {Name: "codex"}, {Name: sessionproto.HarnessAgy}, {Name: ""}}
	var got []string
	for _, h := range known(list) {
		got = append(got, h.Name)
	}
	if want := []string{sessionproto.HarnessClaude, sessionproto.HarnessAgy}; !slices.Equal(got, want) {
		t.Fatalf("得到 %v，要 %v", got, want)
	}
}

// 没有连接的设备用中枢编进去的描述：每种工具都有界面上的名字，空的工具名是默认工具。
func TestHarnessFallsBackToBuiltin(t *testing.T) {
	h := new(hub.Hub) // 没有任何设备、连接
	list := Harnesses(h, "no-such-device")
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
