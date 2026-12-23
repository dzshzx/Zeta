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

	// 同时有 agy 和 codex 时按工具顺序（Antigravity 在前，Codex 在后）分组，未知工具和无工具名跟在后面
	mixed := []coreapi.DiagFile{
		{Kind: coreapi.DiagFinished, Path: "/tmp/f.log"},
		{Kind: coreapi.DiagDebug, Harness: "codex", Path: "/tmp/codex.log"},
		{Kind: coreapi.DiagDebug, Harness: "agy", Path: "/tmp/agy.log"},
		{Kind: coreapi.DiagDebug, Harness: "other", Path: "/tmp/other.log"},
		{Kind: coreapi.DiagDebug, Path: "/tmp/legacy.log"},
	}
	gs := debugGroups(mixed)
	if len(gs) != 4 {
		t.Fatalf("分组数 = %d，要 4：%#v", len(gs), gs)
	}
	wantTitles := []string{
		locales.DiagHarnessDebugGroup("Antigravity"),
		locales.DiagHarnessDebugGroup("Codex"),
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
		for _, prefix := range []string{locales.DiagKindRunning() + " · ", locales.DiagKindFinished() + " · "} {
			if strings.HasPrefix(text, prefix) {
				t.Fatalf("副标题不应带状态前缀 %q：%q", prefix, text)
			}
		}
	}
}

func TestEnvGroupStructuredDeviceAndSingleLineOS(t *testing.T) {
	p := New(Options{})
	lines := []Line{
		{Name: "Zeta 版本", Value: "0.10.2（102）"},
		{Name: "操作系统", Value: "Windows 11 24H2 (Build 26100)"},
		{Name: "设备 · dev-workstation", Value: "地址 dev@10.0.0.1:22 · 私钥 按 ~/.ssh/config · 连接 已开启 · 主机名 dev-box · 指纹 SHA256:abcdef123456 · 默认工作目录 /home/dev"},
	}
	tt := tester.New(t, func() {
		widget.Body("env-test", func() { p.envGroup(lines) })
	}, 840, 600)
	osLabel, ok1 := tt.Find("操作系统")
	osVal, ok2 := tt.Find("Windows 11 24H2 (Build 26100)")
	if !ok1 || !ok2 {
		t.Fatalf("缺少操作系统键值：%q", tt.Texts())
	}
	if diff := osLabel.Center().Y - osVal.Center().Y; diff < -4 || diff > 4 {
		t.Errorf("操作系统键值应在同一行展示：label=%v val=%v", osLabel, osVal)
	}
	fpLabel, ok3 := tt.Find("指纹")
	fpVal, ok4 := tt.Find("SHA256:abcdef123456")
	if !ok3 || !ok4 {
		t.Fatalf("缺少结构化指纹字段：%q", tt.Texts())
	}
	if diff := fpLabel.Center().Y - fpVal.Center().Y; diff < -4 || diff > 4 {
		t.Errorf("指纹标签与 SHA256 值应同行展示而非跨行劈裂：label=%v val=%v", fpLabel, fpVal)
	}
	if _, ok := tt.Find("私钥"); !ok {
		t.Fatalf("私钥标签切分错误：%q", tt.Texts())
	}
	if _, ok := tt.Find("按 ~/.ssh/config"); !ok {
		t.Fatalf("私钥值应保留完整「按 ~/.ssh/config」：%q", tt.Texts())
	}
}

func TestLogTailSpansPreserveExactText(t *testing.T) {
	const sample = "2026-12-23T10:02:15.123+08:00 INFO [core] ready\n" +
		"2026-12-23T10:02:16.456+08:00 WARN ssh: retrying handshake\n" +
		"2026-12-23T10:02:17.789+08:00 ERROR [agent] timeout\n" +
		"plain continuation line\n"
	spans := logTailSpans(widget.For(false), sample)
	if len(spans) < 10 {
		t.Fatalf("期望按时间戳/级别/模块拆分出多段 span，实际仅 %d 段", len(spans))
	}
	var b strings.Builder
	for _, sp := range spans {
		b.WriteString(sp.Text)
	}
	if b.String() != sample {
		t.Fatalf("拆分着色后文本与原文不一致：\ngot:  %q\nwant: %q", b.String(), sample)
	}
}
