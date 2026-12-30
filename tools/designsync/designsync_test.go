package designsync

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

var repoFixtureFiles = []string{
	"gradle/libs.versions.toml",
	"app/src/main/kotlin/com/dzshzx/zeta/ui/components/ZetaColors.kt",
	"app/src/main/kotlin/com/dzshzx/zeta/ui/components/StatusTone.kt",
	"app/src/main/kotlin/com/dzshzx/zeta/ui/components/ZetaSpacing.kt",
	"app/src/main/kotlin/com/dzshzx/zeta/ui/components/ZetaSizing.kt",
	"app/src/main/kotlin/com/dzshzx/zeta/ui/components/ZetaType.kt",
	"app/src/main/kotlin/com/dzshzx/zeta/ui/components/ZetaFonts.kt",
	"app/src/main/kotlin/com/dzshzx/zeta/ui/components/ZetaMotion.kt",
	"app/src/main/kotlin/com/dzshzx/zeta/ui/components/ZetaAlpha.kt",
	"app/src/main/kotlin/com/dzshzx/zeta/ui/components/miuix/Surfaces.kt",
	"windows/internal/ui/widget/colors.go",
	"windows/internal/ui/widget/theme.go",
	"windows/internal/ui/widget/shape.go",
	"windows/internal/ui/widget/status.go",
	AndroidSpecPath,
	WindowsSpecPath,
}

func copyRepoFixture(t *testing.T, dst string) {
	t.Helper()
	srcRoot := filepath.Clean("../..")
	for _, rel := range repoFixtureFiles {
		b, err := os.ReadFile(filepath.Join(srcRoot, filepath.FromSlash(rel)))
		if err != nil {
			t.Fatalf("读取 %s 失败: %v", rel, err)
		}
		target := filepath.Join(dst, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(target, b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func hasDriftRule(ds []Drift, rule string) bool {
	for _, d := range ds {
		if d.Rule == rule {
			return true
		}
	}
	return false
}

func TestRepoDesignSpecsInSyncAndClean(t *testing.T) {
	root := filepath.Clean("../..")
	drifts, err := CheckRepo(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(drifts) > 0 {
		for _, d := range drifts {
			t.Error(d.String())
		}
	}
}

func TestGenerateIdempotent(t *testing.T) {
	dir := t.TempDir()
	copyRepoFixture(t, dir)

	androidPath := filepath.Join(dir, filepath.FromSlash(AndroidSpecPath))
	windowsPath := filepath.Join(dir, filepath.FromSlash(WindowsSpecPath))
	origA, _ := os.ReadFile(androidPath)
	origW, _ := os.ReadFile(windowsPath)

	// 先人工注入过期值，确认 generate 会准确修复且二次运行完全幂等。
	tampered := strings.Replace(string(origA), `warning: "#C86500"`, `warning: "#000000"`, 1)
	if tampered == string(origA) {
		t.Fatal("fixture 未包含预期的 warning 色值")
	}
	if err := os.WriteFile(androidPath, []byte(tampered), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := GenerateRepo(dir); err != nil {
		t.Fatal(err)
	}
	after1A, _ := os.ReadFile(androidPath)
	after1W, _ := os.ReadFile(windowsPath)
	if string(after1A) != string(origA) {
		t.Fatalf("generate 后 android-design.md 与基线不一致")
	}
	if string(after1W) != string(origW) {
		t.Fatalf("generate 后 windows-design.md 与基线不一致")
	}
	if err := GenerateRepo(dir); err != nil {
		t.Fatal(err)
	}
	after2A, _ := os.ReadFile(androidPath)
	if !bytes.Equal(after1A, after2A) {
		t.Fatal("二次 generate 结果非幂等")
	}
}

func TestGate1DetectsHexAndTierDrift(t *testing.T) {
	t.Run("android-one-hex-drift", func(t *testing.T) {
		dir := t.TempDir()
		copyRepoFixture(t, dir)
		p := filepath.Join(dir, filepath.FromSlash(AndroidSpecPath))
		b, _ := os.ReadFile(p)
		mut := strings.Replace(string(b), `accent-purple: "#6B38D4"`, `accent-purple: "#6B38D5"`, 1)
		if mut == string(b) {
			t.Fatal("未能制造 Android hex 漂移")
		}
		if err := os.WriteFile(p, []byte(mut), 0o644); err != nil {
			t.Fatal(err)
		}
		ds, err := CheckPlatform(dir, "android")
		if err != nil {
			t.Fatal(err)
		}
		if !hasDriftRule(ds, "token-drift") {
			t.Fatalf("期望捕获 token-drift，实际: %v", ds)
		}
	})

	t.Run("windows-one-hex-drift", func(t *testing.T) {
		dir := t.TempDir()
		copyRepoFixture(t, dir)
		p := filepath.Join(dir, filepath.FromSlash(WindowsSpecPath))
		b, _ := os.ReadFile(p)
		mut := strings.Replace(string(b), `nested-block: "#F5F5F5"`, `nested-block: "#F5F5F4"`, 1)
		if mut == string(b) {
			t.Fatal("未能制造 Windows hex 漂移")
		}
		if err := os.WriteFile(p, []byte(mut), 0o644); err != nil {
			t.Fatal(err)
		}
		ds, err := CheckPlatform(dir, "windows")
		if err != nil {
			t.Fatal(err)
		}
		if !hasDriftRule(ds, "token-drift") {
			t.Fatalf("期望捕获 token-drift，实际: %v", ds)
		}
	})

	t.Run("miuix-version-mismatch", func(t *testing.T) {
		dir := t.TempDir()
		copyRepoFixture(t, dir)
		p := filepath.Join(dir, "gradle", "libs.versions.toml")
		b, _ := os.ReadFile(p)
		mut := strings.Replace(string(b), `miuix = "`+PinnedMiuixVersion+`"`, `miuix = "0.9.6"`, 1)
		if mut == string(b) {
			t.Fatal("未能修改 libs.versions.toml")
		}
		if err := os.WriteFile(p, []byte(mut), 0o644); err != nil {
			t.Fatal(err)
		}
		_, err := CheckPlatform(dir, "android")
		if err == nil || !strings.Contains(err.Error(), "miuixBaselineColors") {
			t.Fatalf("期望 Miuix 版本不匹配显式报错并提示刷新基线，实际: %v", err)
		}
	})
}

func TestGate2DetectsRedlineViolations(t *testing.T) {
	a := &AndroidTokens{
		Spacing:     make([]DimToken, 10),
		ControlSize: make([]DimToken, 7),
	}

	cases := []struct {
		name     string
		platform string
		md       string
		wantRule string
	}{
		{
			name:     "android-css-blur",
			platform: "android",
			md:       "Use backdrop-filter: blur(12px) on floating headers.\n",
			wantRule: "zero-blur",
		},
		{
			name:     "android-css-blur-in-yaml",
			platform: "android",
			md:       "```css\n.capsule { backdrop-filter: blur(8px); }\n```\n",
			wantRule: "zero-blur",
		},
		{
			name:     "android-fractional-sp",
			platform: "android",
			md:       "Body uses 14.5.sp for tighter rhythm.\n",
			wantRule: "fractional-sp",
		},
		{
			name:     "android-single-canvas-regression",
			platform: "android",
			md:       "## Single Canvas Project\nKeep everything in one Zeta Android Stitch Canvas project.\n",
			wantRule: "single-canvas-regression",
		},
		{
			name:     "android-windows-bleed",
			platform: "android",
			md:       "Wrap code in NestedBlockSurface and widget.Frost.\n",
			wantRule: "platform-bleed",
		},
		{
			name:     "android-outdated-tier-count",
			platform: "android",
			md:       "A strict 7-tier `4dp` baseline governs layout.\n",
			wantRule: "prose-tier-mismatch",
		},
		{
			name:     "windows-android-bleed",
			platform: "windows",
			md:       "Read colors from MiuixTheme and ZetaCorner.Sheet.\n",
			wantRule: "platform-bleed",
		},
		{
			name:     "windows-active-surface-blur",
			platform: "windows",
			md:       "Set Surface.Blur to 16 DIP on dialogs.\n",
			wantRule: "removed-surface-blur",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var tok *AndroidTokens
			if tc.platform == "android" {
				tok = a
			}
			ds := ValidateRedlines("test.md", tc.md, tc.platform, tok)
			if !hasDriftRule(ds, tc.wantRule) {
				t.Fatalf("期望规则 %q，实际: %v", tc.wantRule, ds)
			}
		})
	}
}

type mockCall struct {
	name string
	args []string
}

type mockRunner struct {
	calls   []mockCall
	handler func(name string, args []string) ([]byte, []byte, error)
}

func (m *mockRunner) Run(_ context.Context, name string, args ...string) ([]byte, []byte, error) {
	cp := append([]string(nil), args...)
	m.calls = append(m.calls, mockCall{name: name, args: cp})
	return m.handler(name, args)
}

func makeStitchGetJSON(missing bool, etag, content string) []byte {
	resp := map[string]any{
		"success": true,
		"data": map[string]any{
			"path":    "DESIGN.md",
			"missing": missing,
			"etag":    etag,
			"content": content,
		},
	}
	b, _ := json.Marshal(resp)
	return b
}

func TestSyncMultiProjectAndReverseDrift(t *testing.T) {
	dir := t.TempDir()
	copyRepoFixture(t, dir)
	docPath := filepath.Join(dir, filepath.FromSlash(AndroidSpecPath))
	origBytes, err := os.ReadFile(docPath)
	if err != nil {
		t.Fatal(err)
	}
	localContent := string(origBytes)
	localSHA := sha256Hex(localContent)
	oldBaseline := "# older local baseline\n"
	oldSHA := sha256Hex(oldBaseline)
	remoteEdited := "# stitch agent edited this externally\n"

	// 预置 proj-ff（干净基线）与 proj-drift（远端被 Stitch Agent 改写）的缓存记录。
	if err := saveState(filepath.Join(dir, filepath.FromSlash(StateRelPath)), map[string]StateEntry{
		"proj-ff":    {Platform: "android", ETag: `"v1"`, SHA256: oldSHA},
		"proj-drift": {Platform: "android", ETag: `"v1"`, SHA256: oldSHA},
	}); err != nil {
		t.Fatal(err)
	}

	rawLintOK := []byte(`{"findings":[],"summary":{"errors":0,"warnings":0,"infos":1}}`)
	var savedCalls []mockCall
	mr := &mockRunner{}
	mr.handler = func(name string, args []string) ([]byte, []byte, error) {
		if name == "npx" {
			return rawLintOK, nil, nil
		}
		if name == "stitch" && len(args) >= 2 && args[0] == "get" {
			pid := args[slices.Index(args, "--project")+1]
			switch pid {
			case "proj-missing":
				return makeStitchGetJSON(true, "", ""), nil, nil
			case "proj-sync":
				return makeStitchGetJSON(false, `"v5"`, localContent), nil, nil
			case "proj-ff":
				return makeStitchGetJSON(false, `raw-etag-ff`, oldBaseline), nil, nil
			case "proj-drift":
				return makeStitchGetJSON(false, `"v2-agent"`, remoteEdited), nil, nil
			}
		}
		if name == "stitch" && len(args) >= 2 && args[0] == "save" {
			savedCalls = append(savedCalls, mockCall{name: name, args: append([]string(nil), args...)})
			return makeStitchGetJSON(false, `"v-new"`, ""), nil, nil
		}
		return nil, nil, errors.New("unexpected command: " + name + " " + strings.Join(args, " "))
	}

	var stdout, stderr bytes.Buffer
	err = Sync(context.Background(), SyncOptions{
		Root:     dir,
		Platform: "android",
		Projects: "proj-missing,proj-sync,proj-ff,proj-drift",
		Runner:   mr,
		Stdout:   &stdout,
		Stderr:   &stderr,
		Now:      func() time.Time { return time.Date(2026, 12, 30, 6, 0, 0, 0, time.UTC) },
	})
	if !errors.Is(err, ErrReverseDrift) {
		t.Fatalf("期望返回 ErrReverseDrift，实际: %v\nstdout:\n%s\nstderr:\n%s", err, stdout.String(), stderr.String())
	}
	if !strings.Contains(stderr.String(), "BLOCKED REVERSE-DRIFT") || !strings.Contains(stderr.String(), remoteEdited[:10]) {
		t.Fatalf("stderr 应包含 REVERSE-DRIFT 与 diff 详情，实际:\n%s", stderr.String())
	}
	// 验证仅 proj-missing 与 proj-ff 执行了保存，proj-sync 与 proj-drift 未被推送。
	if len(savedCalls) != 2 {
		t.Fatalf("期望 2 次 stitch save（missing + ff），实际 %d: %v", len(savedCalls), savedCalls)
	}
	// 验证 fast-forward 透传原始 ETag（不额外加双引号）。
	ffArgs := savedCalls[1].args
	etagIdx := slices.Index(ffArgs, "--etag")
	if etagIdx < 0 || ffArgs[etagIdx+1] != "raw-etag-ff" {
		t.Fatalf("fast-forward 应原样传递 --etag raw-etag-ff，实际: %v", ffArgs)
	}
	// 本地 Git 真源绝不能被改写。
	afterLocal, _ := os.ReadFile(docPath)
	if !bytes.Equal(afterLocal, origBytes) {
		t.Fatal("SYNC 绝不应修改本地 Git 设计文档")
	}

	// 二次确认：加 --overwrite-remote 后应覆盖 proj-drift 并透传带原始引号的 `"v2-agent"`，且更新状态缓存。
	savedCalls = nil
	stdout.Reset()
	stderr.Reset()
	err = Sync(context.Background(), SyncOptions{
		Root:            dir,
		Platform:        "android",
		Projects:        "proj-drift",
		OverwriteRemote: true,
		Runner:          mr,
		Stdout:          &stdout,
		Stderr:          &stderr,
		Now:             func() time.Time { return time.Date(2026, 12, 30, 6, 5, 0, 0, time.UTC) },
	})
	if err != nil {
		t.Fatalf("期望 --overwrite-remote 成功，实际: %v\nstderr:\n%s", err, stderr.String())
	}
	if len(savedCalls) != 1 {
		t.Fatalf("期望 1 次覆盖推送，实际 %d", len(savedCalls))
	}
	etagIdx = slices.Index(savedCalls[0].args, "--etag")
	if etagIdx < 0 || savedCalls[0].args[etagIdx+1] != `"v2-agent"` {
		t.Fatalf("覆盖推送应原样透传 etag `\"v2-agent\"`，实际: %v", savedCalls[0].args)
	}
	state, err := loadState(filepath.Join(dir, filepath.FromSlash(StateRelPath)))
	if err != nil {
		t.Fatal(err)
	}
	if state["proj-drift"].SHA256 != localSHA || state["proj-drift"].ETag != `"v-new"` {
		t.Fatalf("覆盖推送后状态缓存未刷新: %+v", state["proj-drift"])
	}
}

func TestResolveProjectsPriorityAndGate3Blocks(t *testing.T) {
	dir := t.TempDir()
	copyRepoFixture(t, dir)
	if err := os.WriteFile(filepath.Join(dir, "AGENTS.local.md"), []byte("stitch_windows_projects: `win-local-1`, win-local-2\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// AGENTS.local.md 兜底
	got, err := ResolveProjects(context.Background(), dir, "windows", "", func(string) string { return "" }, &mockRunner{
		handler: func(string, []string) ([]byte, []byte, error) { return nil, nil, errors.New("no git config") },
	})
	if err != nil || !slices.Equal(got, []string{"win-local-1", "win-local-2"}) {
		t.Fatalf("AGENTS.local.md 解析异常: got=%v err=%v", got, err)
	}

	// git config 优先于 AGENTS.local.md
	got, err = ResolveProjects(context.Background(), dir, "windows", "", func(string) string { return "" }, &mockRunner{
		handler: func(name string, args []string) ([]byte, []byte, error) {
			if name == "git" {
				return []byte("win-git-1\n"), nil, nil
			}
			return nil, nil, errors.New("unexpected")
		},
	})
	if err != nil || !slices.Equal(got, []string{"win-git-1"}) {
		t.Fatalf("git config 优先级异常: got=%v err=%v", got, err)
	}

	// 环境变量优先于 git config
	got, err = ResolveProjects(context.Background(), dir, "windows", "", func(k string) string {
		if k == "ZETA_STITCH_WINDOWS_PROJECTS" {
			return "win-env-1, win-env-2"
		}
		return ""
	}, &mockRunner{
		handler: func(string, []string) ([]byte, []byte, error) { return []byte("win-git-1"), nil, nil },
	})
	if err != nil || !slices.Equal(got, []string{"win-env-1", "win-env-2"}) {
		t.Fatalf("env 优先级异常: got=%v err=%v", got, err)
	}

	// Gate 3 失败必须阻断任何 stitch 调用
	var calledStitch bool
	err = Sync(context.Background(), SyncOptions{
		Root:     dir,
		Platform: "windows",
		Projects: "win-1",
		Runner: &mockRunner{
			handler: func(name string, args []string) ([]byte, []byte, error) {
				if name == "stitch" {
					calledStitch = true
				}
				return []byte(`{"findings":[{"severity":"error","path":"colors","message":"bad"}],"summary":{"errors":1,"warnings":0,"infos":0}}`), nil, errors.New("exit 1")
			},
		},
		Stdout: &bytes.Buffer{},
		Stderr: &bytes.Buffer{},
	})
	if err == nil || calledStitch {
		t.Fatalf("Gate 3 失败时必须报错且不调 stitch（err=%v, calledStitch=%v）", err, calledStitch)
	}
}
