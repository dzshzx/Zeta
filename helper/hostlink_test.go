package main

import (
	"testing"

	"github.com/dzshzx/Zeta/helper/claudecfg"
	"github.com/dzshzx/Zeta/helper/conv"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

func TestPrepareHostLaunchAgyCompactOverride(t *testing.T) {
	home := t.TempDir()
	e := &env{home: home}
	st := claudecfg.New(home).ForHarness(sessionproto.HarnessAgy)

	// 未设时不注入 AGY_CLI_AUTO_COMPACT_OVERRIDE，沿用主机默认环境
	_, launchEnv := prepareHostLaunch(e, conv.StartOptions{Harness: sessionproto.HarnessAgy})
	if v, ok := launchEnv["AGY_CLI_AUTO_COMPACT_OVERRIDE"]; ok {
		t.Fatalf("未设阈值时不应注入环境变量，实际得到 %q", v)
	}

	// 设置为 400K 后注入到 agy 启动环境
	if _, err := st.SetCompactWindow(400_000); err != nil {
		t.Fatal(err)
	}
	_, launchEnv = prepareHostLaunch(e, conv.StartOptions{Harness: sessionproto.HarnessAgy})
	if got := launchEnv["AGY_CLI_AUTO_COMPACT_OVERRIDE"]; got != "400000" {
		t.Fatalf("AGY_CLI_AUTO_COMPACT_OVERRIDE = %q, want 400000", got)
	}

	// 调用方显式指定时保持调用方的值
	_, launchEnv = prepareHostLaunch(e, conv.StartOptions{
		Harness: sessionproto.HarnessAgy,
		Env:     map[string]string{"AGY_CLI_AUTO_COMPACT_OVERRIDE": "800K"},
	})
	if got := launchEnv["AGY_CLI_AUTO_COMPACT_OVERRIDE"]; got != "800K" {
		t.Fatalf("显式传入应优先，got %q, want 800K", got)
	}

	// Claude 会话不受 agy 阈值设置影响
	_, claudeEnv := prepareHostLaunch(e, conv.StartOptions{Harness: sessionproto.HarnessClaude})
	if v, ok := claudeEnv["AGY_CLI_AUTO_COMPACT_OVERRIDE"]; ok {
		t.Fatalf("Claude 会话不应收到 agy 环境变量，实际得到 %q", v)
	}

	// 清零后不再注入
	if _, err := st.SetCompactWindow(0); err != nil {
		t.Fatal(err)
	}
	_, launchEnv = prepareHostLaunch(e, conv.StartOptions{Harness: sessionproto.HarnessAgy})
	if v, ok := launchEnv["AGY_CLI_AUTO_COMPACT_OVERRIDE"]; ok {
		t.Fatalf("清零后不应注入环境变量，实际得到 %q", v)
	}
}
