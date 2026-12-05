package diag

import (
	"testing"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/windows/internal/locales"
)

func TestDebugGroups(t *testing.T) {
	// 无调试日志时保留单个通用分组
	if gs := debugGroups(nil); len(gs) != 1 || gs[0].title != locales.DiagDebugGroup() || len(gs[0].files) != 0 {
		t.Fatalf("空列表：%#v", gs)
	}

	// 旧核心未返回 Harness 时保持兼容
	legacy := []coreapi.DiagFile{
		{Kind: coreapi.DiagRunning, Path: "/tmp/a/err.log"},
		{Kind: coreapi.DiagDebug, Path: "/tmp/old.log"},
	}
	if gs := debugGroups(legacy); len(gs) != 1 || gs[0].title != locales.DiagDebugGroup() || len(gs[0].files) != 1 {
		t.Fatalf("旧核心兼容：%#v", gs)
	}

	// 同时有 agy 和 claude 时按工具顺序（Claude Code 在前，Antigravity 在后）分组，未知工具和无工具名跟在后面
	mixed := []coreapi.DiagFile{
		{Kind: coreapi.DiagFinished, Path: "/tmp/f.log"},
		{Kind: coreapi.DiagDebug, Harness: "agy", Path: "/tmp/agy.log"},
		{Kind: coreapi.DiagDebug, Harness: "claude", Path: "/tmp/claude.log"},
		{Kind: coreapi.DiagDebug, Harness: "other", Path: "/tmp/other.log"},
		{Kind: coreapi.DiagDebug, Path: "/tmp/legacy.log"},
	}
	gs := debugGroups(mixed)
	if len(gs) != 4 {
		t.Fatalf("分组数 = %d，要 4：%#v", len(gs), gs)
	}
	wantTitles := []string{
		locales.DiagHarnessDebugGroup("Claude Code"),
		locales.DiagHarnessDebugGroup("Antigravity"),
		locales.DiagHarnessDebugGroup("other"),
		locales.DiagDebugGroup(),
	}
	for i, want := range wantTitles {
		if gs[i].title != want || len(gs[i].files) != 1 {
			t.Errorf("第 %d 组 = %q (%d 个)，要 %q (1 个)", i, gs[i].title, len(gs[i].files), want)
		}
	}
}
