package diag

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest/tester"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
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

func TestFileRowsDeduplicateStatusPrefix(t *testing.T) {
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	p := New(Options{Now: func() time.Time { return now }})
	files := []coreapi.DiagFile{
		{Kind: coreapi.DiagRunning, Path: "/tmp/run.log", Title: "活跃会话", Size: 2048, Modified: now.Add(-2 * time.Minute).UnixMilli()},
		{Kind: coreapi.DiagFinished, Path: "/tmp/done.log", Size: 1024, Modified: now.Add(-10 * time.Minute).UnixMilli()},
		{Kind: coreapi.DiagDebug, Path: "/tmp/debug.log", Size: 4096, Modified: now.Add(-5 * time.Minute).UnixMilli()},
	}
	tt := tester.New(t, func() {
		widget.Body("diag-test", func() {
			widget.Group("stderr", "", func(l *widget.List) {
				p.fileRows(l, Device{}, files, locales.DiagStderrEmpty(), coreapi.DiagRunning, coreapi.DiagFinished)
			})
			widget.Group("debug", "", func(l *widget.List) {
				p.fileRows(l, Device{}, files, locales.DiagDebugEmpty(), coreapi.DiagDebug)
			})
			widget.Group("empty", "", func(l *widget.List) {
				p.fileRows(l, Device{}, nil, locales.DiagDebugEmpty(), coreapi.DiagDebug)
			})
		})
	}, 720, 900)
	texts := tt.Texts()
	for _, want := range []string{"活跃会话", "运行中", "done.log", "已结束", "debug.log", locales.DiagDebugEmpty()} {
		if !slices.Contains(texts, want) {
			t.Fatalf("缺少 %q：%q", want, texts)
		}
	}
	for _, text := range texts {
		for _, prefix := range []string{locales.DiagKindRunning() + " · ", locales.DiagKindFinished() + " · ", locales.DiagKindDebug() + " · "} {
			if strings.HasPrefix(text, prefix) {
				t.Fatalf("副标题不应带状态前缀 %q：%q", prefix, text)
			}
		}
	}
}
