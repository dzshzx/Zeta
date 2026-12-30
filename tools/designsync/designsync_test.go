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

	// 先以代码真源归一化临时夹具基线，再人工注入由真源派生的过期值，确认 generate 会准确修复且二次运行完全幂等。
	if err := GenerateRepo(dir); err != nil {
		t.Fatal(err)
	}
	baseA, _ := os.ReadFile(androidPath)
	baseW, _ := os.ReadFile(windowsPath)
	aTok, err := ExtractAndroid(dir)
	if err != nil {
		t.Fatal(err)
	}
	var warningLight string
	for _, c := range aTok.ZetaColors {
		if c.Name == "warning" {
			warningLight = c.Light
			break
		}
	}
	if warningLight == "" {
		t.Fatal("ExtractAndroid 未返回 warning 色值")
	}
	wantLine := `warning: "` + warningLight + `"`
	tampered := strings.Replace(string(baseA), wantLine, `warning: "#000000"`, 1)
	if tampered == string(baseA) {
		t.Fatalf("fixture 未包含预期的 %s", wantLine)
	}
	if err := os.WriteFile(androidPath, []byte(tampered), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := GenerateRepo(dir); err != nil {
		t.Fatal(err)
	}
	after1A, _ := os.ReadFile(androidPath)
	after1W, _ := os.ReadFile(windowsPath)
	if string(after1A) != string(baseA) {
		t.Fatalf("generate 后 android-design.md 与基线不一致")
	}
	if string(after1W) != string(baseW) {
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
	if err := GenerateRepo(dir); err != nil {
		t.Fatal(err)
	}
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
	if err := GenerateRepo(dir); err != nil {
		t.Fatal(err)
	}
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

func TestReadLocalAgentsProjects(t *testing.T) {
	cases := []struct {
		name string
		md   string
		key  string
		want []string
	}{
		{
			name: "blank-key-must-not-swallow-next-line",
			md:   "stitch_android_projects:\nstitch_windows_projects: win-111\n",
			key:  "stitch_android_projects",
			want: nil,
		},
		{
			name: "comment-only-value-returns-nil",
			md:   "stitch_android_projects: # fill later\nstitch_windows_projects: win-111\n",
			key:  "stitch_android_projects",
			want: nil,
		},
		{
			name: "strip-inline-comment-unquoted",
			md:   "stitch_android_projects: proj-a, `proj-b` # team canvas\n",
			key:  "stitch_android_projects",
			want: []string{"proj-a", "proj-b"},
		},
		{
			name: "markdown-bullet-backtick-key",
			md:   "- `stitch_android_projects`: proj-bt1, proj-bt2 # note\n",
			key:  "stitch_android_projects",
			want: []string{"proj-bt1", "proj-bt2"},
		},
		{
			name: "markdown-star-bold-key",
			md:   "* **stitch_windows_projects**: proj-bold\n",
			key:  "stitch_windows_projects",
			want: []string{"proj-bold"},
		},
		{
			name: "mismatched-key-delimiter-rejected",
			md:   "- `stitch_android_projects**: proj-bad\n",
			key:  "stitch_android_projects",
			want: nil,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := filepath.Join(t.TempDir(), "AGENTS.local.md")
			if err := os.WriteFile(p, []byte(tc.md), 0o644); err != nil {
				t.Fatal(err)
			}
			got := readLocalAgentsProjects(p, tc.key)
			if !slices.Equal(got, tc.want) {
				t.Fatalf("got=%v want=%v", got, tc.want)
			}
		})
	}
}

func TestGate4StateMachineHardening(t *testing.T) {
	newFixture := func(t *testing.T) (string, string, string) {
		t.Helper()
		dir := t.TempDir()
		copyRepoFixture(t, dir)
		if err := GenerateRepo(dir); err != nil {
			t.Fatal(err)
		}
		docPath := filepath.Join(dir, filepath.FromSlash(AndroidSpecPath))
		b, err := os.ReadFile(docPath)
		if err != nil {
			t.Fatal(err)
		}
		return dir, docPath, string(b)
	}

	t.Run("cross-platform-baseline-blocked", func(t *testing.T) {
		dir, _, _ := newFixture(t)
		oldDoc := "# windows baseline\n"
		if err := saveState(filepath.Join(dir, filepath.FromSlash(StateRelPath)), map[string]StateEntry{
			"proj-x": {Platform: "windows", ETag: "v1", SHA256: sha256Hex(oldDoc)},
		}); err != nil {
			t.Fatal(err)
		}
		var saved bool
		err := Sync(context.Background(), SyncOptions{
			Root:             dir,
			Platform:         "android",
			Projects:         "proj-x",
			SkipDesignMDLint: true,
			Runner: &mockRunner{handler: func(name string, args []string) ([]byte, []byte, error) {
				if name == "stitch" && args[0] == "get" {
					return makeStitchGetJSON(false, "v1", oldDoc), nil, nil
				}
				if name == "stitch" && args[0] == "save" {
					saved = true
					return makeStitchGetJSON(false, "v2", ""), nil, nil
				}
				return nil, nil, errors.New("unexpected")
			}},
			Stdout: &bytes.Buffer{},
			Stderr: &bytes.Buffer{},
		})
		if !errors.Is(err, ErrReverseDrift) || saved {
			t.Fatalf("跨平台覆盖必须被 ErrReverseDrift 阻断且零保存，实际 err=%v saved=%v", err, saved)
		}
	})

	t.Run("stitch-get-success-false-on-exit-0", func(t *testing.T) {
		dir, _, _ := newFixture(t)
		statePath := filepath.Join(dir, filepath.FromSlash(StateRelPath))
		origState := map[string]StateEntry{"proj-x": {Platform: "android", ETag: "v1", SHA256: "old"}}
		if err := saveState(statePath, origState); err != nil {
			t.Fatal(err)
		}
		err := Sync(context.Background(), SyncOptions{
			Root:             dir,
			Platform:         "android",
			Projects:         "proj-x",
			SkipDesignMDLint: true,
			Runner: &mockRunner{handler: func(name string, args []string) ([]byte, []byte, error) {
				return []byte(`{"success":false,"error":"permission denied"}`), nil, nil
			}},
			Stdout: &bytes.Buffer{},
			Stderr: &bytes.Buffer{},
		})
		if err == nil || !strings.Contains(err.Error(), "permission denied") {
			t.Fatalf("stitch get success=false 必须报错，实际: %v", err)
		}
		got, _ := loadState(statePath)
		if got["proj-x"].ETag != "v1" || got["proj-x"].SHA256 != "old" {
			t.Fatalf("失败时不得修改状态缓存: %+v", got["proj-x"])
		}
	})

	t.Run("stitch-save-success-false-and-invalid-json-do-not-mutate-state", func(t *testing.T) {
		for _, tc := range []struct {
			name string
			resp []byte
		}{
			{"create-success-false", []byte(`{"success":false,"error":"quota exceeded"}`)},
			{"create-invalid-json", []byte(`not-json`)},
		} {
			t.Run(tc.name, func(t *testing.T) {
				dir, _, _ := newFixture(t)
				statePath := filepath.Join(dir, filepath.FromSlash(StateRelPath))
				err := Sync(context.Background(), SyncOptions{
					Root:             dir,
					Platform:         "android",
					Projects:         "proj-x",
					SkipDesignMDLint: true,
					Runner: &mockRunner{handler: func(name string, args []string) ([]byte, []byte, error) {
						if name == "stitch" && args[0] == "get" {
							return makeStitchGetJSON(true, "", ""), nil, nil
						}
						if name == "stitch" && args[0] == "save" {
							return tc.resp, nil, nil
						}
						return nil, nil, errors.New("unexpected")
					}},
					Stdout: &bytes.Buffer{},
					Stderr: &bytes.Buffer{},
				})
				if err == nil {
					t.Fatalf("期望 stitch save 失败返回错误")
				}
				got, _ := loadState(statePath)
				if _, exists := got["proj-x"]; exists {
					t.Fatalf("save 失败时不得写入 state[proj-x]: %+v", got["proj-x"])
				}
			})
		}

		dir, _, _ := newFixture(t)
		oldDoc := "# old baseline\n"
		statePath := filepath.Join(dir, filepath.FromSlash(StateRelPath))
		if err := saveState(statePath, map[string]StateEntry{
			"proj-x": {Platform: "android", ETag: "v1", SHA256: sha256Hex(oldDoc)},
		}); err != nil {
			t.Fatal(err)
		}
		err := Sync(context.Background(), SyncOptions{
			Root:             dir,
			Platform:         "android",
			Projects:         "proj-x",
			SkipDesignMDLint: true,
			Runner: &mockRunner{handler: func(name string, args []string) ([]byte, []byte, error) {
				if name == "stitch" && args[0] == "get" {
					return makeStitchGetJSON(false, "v1", oldDoc), nil, nil
				}
				return []byte(`{"success":false,"error":"etag mismatch"}`), nil, nil
			}},
			Stdout: &bytes.Buffer{},
			Stderr: &bytes.Buffer{},
		})
		if err == nil {
			t.Fatalf("push success=false 必须报错")
		}
		got, _ := loadState(statePath)
		if got["proj-x"].ETag != "v1" || got["proj-x"].SHA256 != sha256Hex(oldDoc) {
			t.Fatalf("push 失败时不得修改 state: %+v", got["proj-x"])
		}
	})

	t.Run("remote-deleted-after-baseline-is-reverse-drift", func(t *testing.T) {
		dir, _, _ := newFixture(t)
		if err := saveState(filepath.Join(dir, filepath.FromSlash(StateRelPath)), map[string]StateEntry{
			"proj-x": {Platform: "android", ETag: "v1", SHA256: "oldsha"},
		}); err != nil {
			t.Fatal(err)
		}
		var saved bool
		err := Sync(context.Background(), SyncOptions{
			Root:             dir,
			Platform:         "android",
			Projects:         "proj-x",
			SkipDesignMDLint: true,
			Runner: &mockRunner{handler: func(name string, args []string) ([]byte, []byte, error) {
				if name == "stitch" && args[0] == "get" {
					return makeStitchGetJSON(true, "", ""), nil, nil
				}
				if name == "stitch" && args[0] == "save" {
					saved = true
					return makeStitchGetJSON(false, "v2", ""), nil, nil
				}
				return nil, nil, errors.New("unexpected")
			}},
			Stdout: &bytes.Buffer{},
			Stderr: &bytes.Buffer{},
		})
		if !errors.Is(err, ErrReverseDrift) || saved {
			t.Fatalf("基线后远端删除必须阻断为 ErrReverseDrift 且零保存，实际 err=%v saved=%v", err, saved)
		}
	})

	t.Run("empty-remote-etag-fails-closed-before-save", func(t *testing.T) {
		dir, _, _ := newFixture(t)
		oldDoc := "# old baseline\n"
		if err := saveState(filepath.Join(dir, filepath.FromSlash(StateRelPath)), map[string]StateEntry{
			"proj-x": {Platform: "android", ETag: "v1", SHA256: sha256Hex(oldDoc)},
		}); err != nil {
			t.Fatal(err)
		}
		var saved bool
		err := Sync(context.Background(), SyncOptions{
			Root:             dir,
			Platform:         "android",
			Projects:         "proj-x",
			OverwriteRemote:  true,
			SkipDesignMDLint: true,
			Runner: &mockRunner{handler: func(name string, args []string) ([]byte, []byte, error) {
				if name == "stitch" && args[0] == "get" {
					return makeStitchGetJSON(false, "   ", oldDoc), nil, nil
				}
				if name == "stitch" && args[0] == "save" {
					saved = true
					return makeStitchGetJSON(false, "v2", ""), nil, nil
				}
				return nil, nil, errors.New("unexpected")
			}},
			Stdout: &bytes.Buffer{},
			Stderr: &bytes.Buffer{},
		})
		if err == nil || saved {
			t.Fatalf("远端缺少 ETag 必须 fail-closed 且不得调用 stitch save，实际 err=%v saved=%v", err, saved)
		}
	})

	t.Run("null-state-json-rejected-before-remote-calls", func(t *testing.T) {
		dir, _, _ := newFixture(t)
		statePath := filepath.Join(dir, filepath.FromSlash(StateRelPath))
		if err := os.MkdirAll(filepath.Dir(statePath), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(statePath, []byte("null\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		var calledStitch bool
		err := Sync(context.Background(), SyncOptions{
			Root:             dir,
			Platform:         "android",
			Projects:         "proj-x",
			SkipDesignMDLint: true,
			Runner: &mockRunner{handler: func(name string, args []string) ([]byte, []byte, error) {
				if name == "stitch" {
					calledStitch = true
				}
				return makeStitchGetJSON(true, "", ""), nil, nil
			}},
			Stdout: &bytes.Buffer{},
			Stderr: &bytes.Buffer{},
		})
		if err == nil || calledStitch {
			t.Fatalf("state JSON 为 null 时必须在任何远端调用前报错，实际 err=%v calledStitch=%v", err, calledStitch)
		}
	})
}

func TestSyncTOCTOUSnapshotImmutable(t *testing.T) {
	dir := t.TempDir()
	copyRepoFixture(t, dir)
	if err := GenerateRepo(dir); err != nil {
		t.Fatal(err)
	}
	docPath := filepath.Join(dir, filepath.FromSlash(AndroidSpecPath))
	origBytes, err := os.ReadFile(docPath)
	if err != nil {
		t.Fatal(err)
	}
	origSHA := sha256Hex(string(origBytes))

	var lintPath, savePath string
	var lintBytes, saveBytes []byte
	err = Sync(context.Background(), SyncOptions{
		Root:     dir,
		Platform: "android",
		Projects: "proj-snap",
		Runner: &mockRunner{handler: func(name string, args []string) ([]byte, []byte, error) {
			if name == "npx" {
				lintPath = args[len(args)-1]
				lintBytes, _ = os.ReadFile(lintPath)
				// 模拟校验过程中磁盘上的源文件被并发篡改为包含实时模糊红线。
				if wErr := os.WriteFile(docPath, []byte("backdrop-filter: blur(8px)\n"), 0o644); wErr != nil {
					return nil, nil, wErr
				}
				return []byte(`{"findings":[],"summary":{"errors":0,"warnings":0,"infos":0}}`), nil, nil
			}
			if name == "stitch" && args[0] == "get" {
				return makeStitchGetJSON(true, "", ""), nil, nil
			}
			if name == "stitch" && args[0] == "save" {
				savePath = args[slices.Index(args, "--file")+1]
				saveBytes, _ = os.ReadFile(savePath)
				return makeStitchGetJSON(false, "v1", ""), nil, nil
			}
			return nil, nil, errors.New("unexpected")
		}},
		Stdout: &bytes.Buffer{},
		Stderr: &bytes.Buffer{},
	})
	if err != nil {
		t.Fatalf("Sync 失败: %v", err)
	}
	if lintPath == docPath || savePath == docPath || lintPath != savePath {
		t.Fatalf("Gate 3 与 Gate 4 必须使用同一私有快照文件而非原路径: doc=%s lint=%s save=%s", docPath, lintPath, savePath)
	}
	if !bytes.Equal(lintBytes, origBytes) || !bytes.Equal(saveBytes, origBytes) {
		t.Fatalf("快照内容必须严格等于首次读取并校验的字节")
	}
	if _, statErr := os.Stat(lintPath); !os.IsNotExist(statErr) {
		t.Fatalf("Sync 退出后应清理临时快照文件: %s err=%v", lintPath, statErr)
	}
	state, err := loadState(filepath.Join(dir, filepath.FromSlash(StateRelPath)))
	if err != nil {
		t.Fatal(err)
	}
	if state["proj-snap"].SHA256 != origSHA {
		t.Fatalf("state SHA256 必须来自快照而非篡改后文件: got=%s want=%s", state["proj-snap"].SHA256, origSHA)
	}
}

func TestSyncAndResolveProjectsRelativeRoot(t *testing.T) {
	parent := t.TempDir()
	subName := "repo-sub"
	absRoot := filepath.Join(parent, subName)
	copyRepoFixture(t, absRoot)
	if err := GenerateRepo(absRoot); err != nil {
		t.Fatal(err)
	}
	t.Chdir(parent)

	var gitDirs []string
	ids, err := ResolveProjects(context.Background(), subName, "android", "", func(string) string { return "" }, &mockRunner{
		handler: func(name string, args []string) ([]byte, []byte, error) {
			if name == "git" && len(args) >= 2 && args[0] == "-C" {
				gitDirs = append(gitDirs, args[1])
				return []byte("proj-rel-1\n"), nil, nil
			}
			return nil, nil, errors.New("unexpected")
		},
	})
	if err != nil || !slices.Equal(ids, []string{"proj-rel-1"}) {
		t.Fatalf("相对 root ResolveProjects 失败: ids=%v err=%v", ids, err)
	}
	if len(gitDirs) == 0 || !filepath.IsAbs(gitDirs[0]) || gitDirs[0] != absRoot {
		t.Fatalf("git -C 必须传入绝对路径 %s，实际 %v", absRoot, gitDirs)
	}

	gitDirs = nil
	err = Sync(context.Background(), SyncOptions{
		Root:             subName,
		Platform:         "android",
		SkipDesignMDLint: true,
		Runner: &mockRunner{
			handler: func(name string, args []string) ([]byte, []byte, error) {
				if name == "git" && len(args) >= 2 && args[0] == "-C" {
					gitDirs = append(gitDirs, args[1])
					return []byte("proj-rel-1\n"), nil, nil
				}
				if name == "stitch" && args[0] == "get" {
					return makeStitchGetJSON(true, "", ""), nil, nil
				}
				if name == "stitch" && args[0] == "save" {
					return makeStitchGetJSON(false, "v1", ""), nil, nil
				}
				return nil, nil, errors.New("unexpected")
			},
		},
		Stdout: &bytes.Buffer{},
		Stderr: &bytes.Buffer{},
	})
	if err != nil {
		t.Fatalf("相对 root Sync 失败: %v", err)
	}
	if len(gitDirs) == 0 || !filepath.IsAbs(gitDirs[0]) || gitDirs[0] != absRoot {
		t.Fatalf("Sync 内 git -C 必须使用绝对路径 %s，实际 %v", absRoot, gitDirs)
	}
}

func TestGate3MissingSummaryWithErrorFinding(t *testing.T) {
	dir := t.TempDir()
	copyRepoFixture(t, dir)
	if err := GenerateRepo(dir); err != nil {
		t.Fatal(err)
	}
	for _, sev := range []string{"error", "ERROR"} {
		t.Run(sev, func(t *testing.T) {
			var calledStitch bool
			err := Sync(context.Background(), SyncOptions{
				Root:     dir,
				Platform: "windows",
				Projects: "win-1",
				Runner: &mockRunner{handler: func(name string, args []string) ([]byte, []byte, error) {
					if name == "stitch" {
						calledStitch = true
					}
					return []byte(`{"findings":[{"severity":"` + sev + `","path":"colors","message":"bad"}]}`), nil, nil
				}},
				Stdout: &bytes.Buffer{},
				Stderr: &bytes.Buffer{},
			})
			if err == nil || calledStitch {
				t.Fatalf("缺少 summary 但存在 %s finding 时必须阻断且不调 stitch（err=%v, calledStitch=%v）", sev, err, calledStitch)
			}
		})
	}
}

func TestGate2RedlineBypasses(t *testing.T) {
	a := &AndroidTokens{
		Spacing:     make([]DimToken, 10),
		ControlSize: make([]DimToken, 7),
		Corner:      make([]DimToken, 9),
	}

	mustFlag := []struct {
		name     string
		platform string
		md       string
		wantRule string
	}{
		{"without-no-longer-whitelists-clearglass", "android", "Apply ClearGlass without extra shaders.\n", "zero-blur"},
		{"zero-blur-no-longer-whitelists-clearglass", "android", "Zero-blur cards use ClearGlass.\n", "zero-blur"},
		{"ban-word-boundary-abandon", "android", "Abandon old ClearGlass styling.\n", "zero-blur"},
		{"windows-without-no-longer-whitelists-surface-blur", "windows", "Set Surface.Blur without exceeding 24 DIP.\n", "removed-surface-blur"},
		{"compound-backdrop-filter-blur", "android", "backdrop-filter: saturate(180%) blur(20px);\n", "zero-blur"},
		{"tilde-fence-blocks-blur", "android", "~~~css\n.a { backdrop-filter: saturate(120%); }\n~~~\n", "zero-blur"},
		{"four-backtick-fence-not-closed-by-three", "android", "````md\n```\nbackdrop-filter: saturate(120%)\n```\n````\n", "zero-blur"},
		{"tilde-fence-windows-surface-blur", "windows", "~~~go\nSurface.Blur = 16 // removed\n~~~\n", "removed-surface-blur"},
		{"letterspacing-does-not-hide-fontsize-frac-sp", "android", "Text(letterSpacing = 0.25.sp, fontSize = 14.5.sp)\n", "fractional-sp"},
		{"blur-id-clearGlass", "android", "Use clearGlass modifier.\n", "zero-blur"},
		{"blur-id-clearPanelGlass", "android", "Use clearPanelGlass modifier.\n", "zero-blur"},
		{"blur-id-ClearGlassButton", "android", "Use ClearGlassButton here.\n", "zero-blur"},
		{"blur-id-PageLayerBackdrop", "android", "Pass PageLayerBackdrop down.\n", "zero-blur"},
		{"blur-id-pageBlurSource", "android", "Wire pageBlurSource.\n", "zero-blur"},
		{"blur-id-rememberPageBackdrop", "android", "Call rememberPageBackdrop().\n", "zero-blur"},
		{"tier-claim-plain-4dp", "android", "A 7-tier 4dp baseline governs layout.\n", "prose-tier-mismatch"},
		{"tier-claim-corner-prefix", "android", "An 8-tier ZetaCorner ladder.\n", "prose-tier-mismatch"},
		{"tier-claim-corner-parens", "android", "Uses `ZetaCorner` (8 tiers).\n", "prose-tier-mismatch"},
		{"tier-claim-spacing-parens", "android", "Uses `ZetaSpacing` (9 tiers).\n", "prose-tier-mismatch"},
		{"tier-claim-control-parens", "android", "Uses `ZetaControlSize` (6 tiers).\n", "prose-tier-mismatch"},
	}
	for _, tc := range mustFlag {
		t.Run(tc.name, func(t *testing.T) {
			var tok *AndroidTokens
			if tc.platform == "android" {
				tok = a
			}
			ds := ValidateRedlines("test.md", tc.md, tc.platform, tok)
			if !hasDriftRule(ds, tc.wantRule) {
				t.Fatalf("期望捕获规则 %q，实际: %v", tc.wantRule, ds)
			}
		})
	}

	t.Run("letterspacing-only-fractional-sp-allowed", func(t *testing.T) {
		ds := ValidateRedlines("test.md", "Text(letterSpacing = (-0.25).sp, fontSize = 14.sp)\n", "android", a)
		if hasDriftRule(ds, "fractional-sp") {
			t.Fatalf("纯 letterSpacing 小数 .sp 应放行，实际: %v", ds)
		}
	})
}

func TestExtractAndroidFailClosed(t *testing.T) {
	t.Run("block-commented-private-val-ignored", func(t *testing.T) {
		dir := t.TempDir()
		copyRepoFixture(t, dir)
		p := filepath.Join(dir, "app/src/main/kotlin/com/dzshzx/zeta/ui/components/ZetaColors.kt")
		b, _ := os.ReadFile(p)
		mut := strings.Replace(string(b), "private val SuccessGreenLight = Color(0xFF1E8E3E)", "/*\nprivate val SuccessGreenLight = Color(0xFF1E8E3E)\n*/", 1)
		if mut == string(b) {
			t.Fatal("未能注释 SuccessGreenLight")
		}
		if err := os.WriteFile(p, []byte(mut), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := ExtractAndroid(dir); err == nil {
			t.Fatal("块注释掉的 private val 不得被正则误提取")
		}
	})

	t.Run("multiline-ktfmt-get-and-trailing-comment", func(t *testing.T) {
		dir := t.TempDir()
		copyRepoFixture(t, dir)
		p := filepath.Join(dir, "app/src/main/kotlin/com/dzshzx/zeta/ui/components/ZetaColors.kt")
		b, _ := os.ReadFile(p)
		old := "val Colors.userBubble: Color\n    get() = if (isDark) Color(0xFF202634) else Color(0xFFEEF2FA)"
		next := "val Colors.userBubble: Color\n    get() =\n        if (isDark)\n            Color(0xFF112233) // dark\n        else\n            Color(0xFF445566) // light"
		mut := strings.Replace(string(b), old, next, 1)
		if mut == string(b) {
			t.Fatal("未能改写 userBubble 为多行")
		}
		if err := os.WriteFile(p, []byte(mut), 0o644); err != nil {
			t.Fatal(err)
		}
		tok, err := ExtractAndroid(dir)
		if err != nil {
			t.Fatalf("多行 ktfmt 颜色属性应正常解析: %v", err)
		}
		var found ColorPair
		for _, c := range tok.ZetaColors {
			if c.Name == "user-bubble" {
				found = c
			}
		}
		if found.Light != "#445566" || found.Dark != "#112233" {
			t.Fatalf("期望 #445566 / #112233，实际: %+v", found)
		}
	})

	t.Run("status-tone-when-branch-authoritative", func(t *testing.T) {
		dir := t.TempDir()
		copyRepoFixture(t, dir)
		p := filepath.Join(dir, "app/src/main/kotlin/com/dzshzx/zeta/ui/components/StatusTone.kt")
		b, _ := os.ReadFile(p)
		mut := strings.Replace(string(b), "StatusTone.AwaitingUser -> if (colors.isDark) WarningBrightDark else WarningGraphicLight", "StatusTone.AwaitingUser -> Color(0xFFAA5500)", 1)
		if mut == string(b) {
			t.Fatal("未能修改 StatusTone.kt 分支")
		}
		if err := os.WriteFile(p, []byte(mut), 0o644); err != nil {
			t.Fatal(err)
		}
		tok, err := ExtractAndroid(dir)
		if err != nil {
			t.Fatalf("直接解析 StatusTone.kt 分支失败: %v", err)
		}
		var found ColorPair
		for _, c := range tok.ZetaColors {
			if c.Name == "warning" {
				found = c
			}
		}
		if found.Light != "#AA5500" || found.Dark != "#AA5500" {
			t.Fatalf("warning 应从 when 分支直接提取为 #AA5500/#AA5500，实际: %+v", found)
		}

		bad := strings.Replace(mut, "Color(0xFFAA5500)", "unsupportedHelper(colors)", 1)
		if err := os.WriteFile(p, []byte(bad), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := ExtractAndroid(dir); err == nil {
			t.Fatal("StatusTone.kt 不支持的 when 分支表达式必须显式报错")
		}
	})

	t.Run("motion-dynamic-const-rename-and-unresolved-fail", func(t *testing.T) {
		dir := t.TempDir()
		copyRepoFixture(t, dir)
		p := filepath.Join(dir, "app/src/main/kotlin/com/dzshzx/zeta/ui/components/ZetaMotion.kt")
		b, _ := os.ReadFile(p)
		mut := strings.ReplaceAll(string(b), "SpatialStandardDamping", "CustomStdDamp")
		mut = strings.Replace(mut, "private const val CustomStdDamp = 0.95f", "private const val CustomStdDamp = 0.88f", 1)
		mut = strings.Replace(mut, "folmeSpring(damping = CustomStdDamp, response = SpatialStandardResponse)", "folmeSpring(damping = CustomStdDamp, response = 0.31f)", 1)
		if err := os.WriteFile(p, []byte(mut), 0o644); err != nil {
			t.Fatal(err)
		}
		tok, err := ExtractAndroid(dir)
		if err != nil {
			t.Fatalf("重命名常量后动态解析失败: %v", err)
		}
		var found MotionSpring
		for _, s := range tok.MotionSprings {
			if s.Name == "spatial-standard" {
				found = s
			}
		}
		if found.Damping != "0.88" || found.Response != "0.31" {
			t.Fatalf("期望 dynamic 0.88/0.31，实际: %+v", found)
		}

		bad := strings.Replace(mut, "CustomStdDamp", "UndefinedDamp", 1)
		if err := os.WriteFile(p, []byte(bad), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := ExtractAndroid(dir); err == nil {
			t.Fatal("引用未定义动效常量必须报错")
		}
	})

	t.Run("dim-and-alpha-typed-ok-arithmetic-rejected", func(t *testing.T) {
		dir := t.TempDir()
		copyRepoFixture(t, dir)
		sp := filepath.Join(dir, "app/src/main/kotlin/com/dzshzx/zeta/ui/components/ZetaSpacing.kt")
		sb, _ := os.ReadFile(sp)
		typedSp := strings.Replace(string(sb), "val Xxs = 2.dp", "val Xxs: Dp = 2.dp", 1)
		if err := os.WriteFile(sp, []byte(typedSp), 0o644); err != nil {
			t.Fatal(err)
		}
		ap := filepath.Join(dir, "app/src/main/kotlin/com/dzshzx/zeta/ui/components/ZetaAlpha.kt")
		ab, _ := os.ReadFile(ap)
		typedAp := strings.Replace(string(ab), "const val Disabled = 0.40f", "const val Disabled: Float = 0.40f", 1)
		if err := os.WriteFile(ap, []byte(typedAp), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := ExtractAndroid(dir); err != nil {
			t.Fatalf("带显式类型注解的 dp / alpha 应正常提取: %v", err)
		}

		badSp := strings.Replace(string(sb), "val Xxs = 2.dp", "val Xxs = 4.dp + 2.dp", 1)
		if err := os.WriteFile(sp, []byte(badSp), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := ExtractAndroid(dir); err == nil {
			t.Fatal("ZetaSpacing 算术表达式必须 fail-closed 报错")
		}
		if err := os.WriteFile(sp, sb, 0o644); err != nil {
			t.Fatal(err)
		}

		badAp := strings.Replace(string(ab), "const val Disabled = 0.40f", "const val Disabled = 0.40f * 0.5f", 1)
		if err := os.WriteFile(ap, []byte(badAp), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := ExtractAndroid(dir); err == nil {
			t.Fatal("ZetaAlpha 算术表达式必须 fail-closed 报错")
		}
	})
}

func TestExtractWindowsAndRenderFailClosed(t *testing.T) {
	t.Run("rgb-chained-alpha-octal", func(t *testing.T) {
		dir := t.TempDir()
		copyRepoFixture(t, dir)
		cp := filepath.Join(dir, "windows/internal/ui/widget/colors.go")
		cb, _ := os.ReadFile(cp)
		mut := strings.Replace(string(cb), `Window:       s.Hex("#FFFFFF"),`, `Window:       s.RGB(014, 20, 30),`, 1)
		mut = strings.Replace(mut, `FindMatch:     s.Hex("#FFC300").Alpha(0.30),`, `FindMatch:     s.Hex("#FFC300").Alpha(0.5).Alpha(0.5),`, 1)
		if err := os.WriteFile(cp, []byte(mut), 0o644); err != nil {
			t.Fatal(err)
		}
		rp := filepath.Join(dir, "windows/internal/ui/widget/shape.go")
		rb, _ := os.ReadFile(rp)
		mutR := strings.Replace(string(rb), "RadiusMicro    float32 = 4", "RadiusMicro    float32 = 014", 1)
		if err := os.WriteFile(rp, []byte(mutR), 0o644); err != nil {
			t.Fatal(err)
		}
		tok, err := ExtractWindows(dir)
		if err != nil {
			t.Fatalf("RGB / chained Alpha / octal 解析失败: %v", err)
		}
		var winLight, fmLight string
		for _, c := range tok.Colors {
			if c.Name == "Window" {
				winLight = c.Light
			}
			if c.Name == "FindMatch" {
				fmLight = c.Light
			}
		}
		if winLight != "#0C141E" {
			t.Fatalf("s.RGB(014, 20, 30) 期望 #0C141E，实际 %s", winLight)
		}
		if fmLight != "#FFC30040" {
			t.Fatalf("chained Alpha(0.5).Alpha(0.5) 期望 #FFC30040，实际 %s", fmLight)
		}
		if tok.Radii[0].Value != "12" {
			t.Fatalf("八进制 RadiusMicro=014 期望 12，实际 %s", tok.Radii[0].Value)
		}
	})

	t.Run("unevaluable-color-and-mismatch-fail", func(t *testing.T) {
		dir := t.TempDir()
		copyRepoFixture(t, dir)
		cp := filepath.Join(dir, "windows/internal/ui/widget/colors.go")
		cb, _ := os.ReadFile(cp)
		bad := strings.Replace(string(cb), `Window:       s.Hex("#FFFFFF"),`, `Window:       unknownColor(),`, 1)
		if err := os.WriteFile(cp, []byte(bad), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := ExtractWindows(dir); err == nil {
			t.Fatal("无法求值的颜色字段必须报错")
		}

		mismatch := strings.Replace(string(cb), `PopupGlass: s.Hex("#1E1E1E"),`, ``, 1)
		if err := os.WriteFile(cp, []byte(mismatch), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := ExtractWindows(dir); err == nil {
			t.Fatal("light/dark 颜色字段集合不一致必须报错")
		}
	})

	t.Run("unevaluable-theme-and-dim-fail", func(t *testing.T) {
		dir := t.TempDir()
		copyRepoFixture(t, dir)
		tp := filepath.Join(dir, "windows/internal/ui/widget/theme.go")
		tb, _ := os.ReadFile(tp)
		badSz := strings.Replace(string(tb), "SizeHeadlineM  = 20", "SizeHeadlineM  = 10 + 10", 1)
		if err := os.WriteFile(tp, []byte(badSz), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := ExtractWindows(dir); err == nil {
			t.Fatal("无法求值的 Size* 常量必须报错")
		}
		badW := strings.Replace(string(tb), "WeightBody            = weightRegular", "WeightBody            = weightMissing", 1)
		if err := os.WriteFile(tp, []byte(badW), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := ExtractWindows(dir); err == nil {
			t.Fatal("无法求值的 Weight* 常量必须报错")
		}
		if err := os.WriteFile(tp, tb, 0o644); err != nil {
			t.Fatal(err)
		}
		rp := filepath.Join(dir, "windows/internal/ui/widget/shape.go")
		rb, _ := os.ReadFile(rp)
		badR := strings.Replace(string(rb), "RadiusMicro    float32 = 4", "RadiusMicro    float32 = 2 + 2", 1)
		if err := os.WriteFile(rp, []byte(badR), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := ExtractWindows(dir); err == nil {
			t.Fatal("无法求值的 Radius* 常量必须报错")
		}
	})

	t.Run("render-windows-fontfamily-from-sans", func(t *testing.T) {
		blocks := RenderWindowsBlocks(WindowsTokens{
			Sans:      `'Inter Variable', system-ui`,
			Mono:      "Mono, monospace",
			FontSizes: []IntToken{{Name: "SizeBodyM", Value: 14}},
		})
		if !strings.Contains(blocks["windows-typography"], `fontFamily: "Inter Variable"`) {
			t.Fatalf("typography fontFamily 应派生自 t.Sans 首项，实际:\n%s", blocks["windows-typography"])
		}
	})
}

func TestManagedBlocksNoTrailingBlankLine(t *testing.T) {
	dir := t.TempDir()
	copyRepoFixture(t, dir)
	aTok, err := ExtractAndroid(dir)
	if err != nil {
		t.Fatal(err)
	}
	wTok, err := ExtractWindows(dir)
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range RenderAndroidBlocks(aTok) {
		if strings.HasSuffix(v, "\n") {
			t.Fatalf("Android 托管块 %s 不应以换行符结尾", k)
		}
	}
	for k, v := range RenderWindowsBlocks(wTok) {
		if strings.HasSuffix(v, "\n") {
			t.Fatalf("Windows 托管块 %s 不应以换行符结尾", k)
		}
	}
	want := map[string]string{"demo": "line1\nline2"}
	md := "<!-- designsync:begin demo -->\nline1\nline2\n\n<!-- designsync:end demo -->\n"
	ds := VerifyManagedBlocks("demo.md", md, want)
	if !hasDriftRule(ds, "token-drift") {
		t.Fatalf("托管块末尾多出空行必须报告 token-drift，实际: %v", ds)
	}
}
