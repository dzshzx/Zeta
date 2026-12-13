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

func TestCompactConfigAndAutoTitleFollowCoreSettings(t *testing.T) {
	compactEnabled := true
	compactPct := 70
	autoTitle := false
	deps := Deps{
		Settings: func() sessionproto.CoreSettings {
			return sessionproto.CoreSettings{
				DefaultHarness:     sessionproto.HarnessClaude,
				AutoTitle:          autoTitle,
				AutoCompactPercent: compactPct,
				IdleMinutes:        10,
			}
		},
		AutoCompactEnabled: func() bool { return compactEnabled },
	}
	c := New("c1", Spec{Cwd: "/p", Harness: sessionproto.HarnessClaude}, deps, func(int, any) {})
	defer c.close()

	if c.autoTitleEnabled() {
		t.Fatal("核心设置 auto_title=false 时 autoTitleEnabled 应为 false")
	}
	autoTitle = true
	if !c.autoTitleEnabled() {
		t.Fatal("核心设置 auto_title=true 时 autoTitleEnabled 应为 true")
	}

	env, pct := c.compactConfig()
	if pct != 70 || env["CLAUDE_AUTOCOMPACT_PCT_OVERRIDE"] != "70" || env["DISABLE_AUTO_COMPACT"] != "" {
		t.Fatalf("开启自动压缩且设 70%% 时不符：env=%v pct=%d", env, pct)
	}

	compactEnabled = false
	env, pct = c.compactConfig()
	if pct != 0 || env["DISABLE_AUTO_COMPACT"] != "1" || env["CLAUDE_AUTOCOMPACT_PCT_OVERRIDE"] != "" {
		t.Fatalf("关闭自动压缩时应注 DISABLE_AUTO_COMPACT=1 且 pct=0：env=%v pct=%d", env, pct)
	}

	agyConv := New("c2", Spec{Cwd: "/p", Harness: sessionproto.HarnessAgy}, deps, func(int, any) {})
	defer agyConv.close()
	env, pct = agyConv.compactConfig()
	if pct != 0 || len(env) != 0 {
		t.Fatalf("非自动压缩工具不应注入压缩环境变量：env=%v pct=%d", env, pct)
	}
}
