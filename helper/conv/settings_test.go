package conv

import (
	"testing"

	"github.com/dzshzx/Zeta/helper/sessionproto"
)

func TestOpenUsesCoreDefaultHarnessAndCwd(t *testing.T) {
	deps := Deps{
		Settings: func() sessionproto.CoreSettings {
			return sessionproto.CoreSettings{
				DefaultHarness: sessionproto.HarnessAgy,
				AutoTitle:      true,
				DefaultCwd:     "/workspace/core-default",
				IdleMinutes:    10,
			}
		},
	}
	m := NewManager(deps, func(int, any) {})
	defer m.Release()

	if _, err := m.Start(1, "conv.open", []byte(`{"conv":"w1"}`)); err != nil {
		t.Fatalf("conv.open 失败：%v", err)
	}
	c := m.find(1, "w1")
	if c == nil {
		t.Fatal("未找到刚打开的对话")
	}
	if c.harness != sessionproto.HarnessAgy {
		t.Fatalf("新对话应使用核心默认工具 agy，实际 %q", c.harness)
	}
	if c.cwd != "/workspace/core-default" {
		t.Fatalf("新对话未传 cwd 时应回退核心默认目录，实际 %q", c.cwd)
	}
}

func TestAutoTitleFollowsCoreSettings(t *testing.T) {
	autoTitle := false
	deps := Deps{
		Settings: func() sessionproto.CoreSettings {
			return sessionproto.CoreSettings{
				DefaultHarness: sessionproto.HarnessAgy,
				AutoTitle:      autoTitle,
				IdleMinutes:    10,
			}
		},
	}
	c := New("c1", Spec{Cwd: "/p", Harness: sessionproto.HarnessAgy}, deps, func(int, any) {})
	defer c.close()

	if c.autoTitleEnabled() {
		t.Fatal("核心设置 auto_title=false 时 autoTitleEnabled 应为 false")
	}
	autoTitle = true
	if !c.autoTitleEnabled() {
		t.Fatal("核心设置 auto_title=true 时 autoTitleEnabled 应为 true")
	}
}
