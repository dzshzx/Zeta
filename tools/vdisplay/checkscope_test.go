package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/internal/testinput"
)

func TestChangedFilesBlindPredicates(t *testing.T) {
	scriptPath := filepath.Join("..", "..", "scripts", "changed-files.sh")
	if _, err := os.ReadFile(scriptPath); err != nil {
		t.Fatal(err)
	}

	type want struct {
		gradle   bool
		coreGo   bool
		winGo    bool
		goStatic bool
	}
	cases := []struct {
		file string
		want want
	}{
		{"README.md", want{true, true, true, true}},
		{"docs/testing.md", want{true, true, true, true}},
		{".agents/skills/verify-zeta/SKILL.md", want{true, true, true, true}},
		{"THIRD_PARTY.md", want{false, true, true, true}},
		{"app/src/main/kotlin/com/dzshzx/zeta/ui/chat/ChatScreen.kt", want{false, true, true, true}},
		{"app/src/test/kotlin/com/dzshzx/zeta/ui/AppPagesTest.kt", want{false, true, true, true}},
		{"gradle/libs.versions.toml", want{false, true, true, true}},
		{"app/build.gradle.kts", want{false, true, true, true}},
		{"app/src/main/kotlin/com/dzshzx/zeta/ui/components/miuix/ZetaIcons.kt", want{false, true, false, true}},
		{"devicetest/src/main/kotlin/com/dzshzx/zeta/devicetest/LocalChatTest.kt", want{false, true, true, true}},
		{"devicetest/src/main/kotlin/com/dzshzx/zeta/devicetest/HelperInstallTest.kt", want{false, false, true, true}},
		{"windows/internal/ui/chatpage/swarmboard.go", want{true, true, false, false}},
		{"windows/internal/ui/chatpage/swarm_test.go", want{true, true, false, false}},
		{"helper/conv/conv.go", want{false, false, false, false}},
		{"hub/chat/state.go", want{false, false, false, false}},
		{"client/hostlink/hostlink.go", want{false, false, false, false}},
		{"helper/testdata/transcript/sample.items.json", want{false, false, false, false}},
		{"hub/go-deps-allowlist.txt", want{false, false, false, false}},
		{"helper/serve_test.go", want{true, false, true, false}},
		{"helper/conv/conv_test.go", want{true, false, true, false}},
		{"hub/sessions_e2e_test.go", want{true, false, true, false}},
		{"client/hostlink/main_test.go", want{true, false, true, false}},
		{"helper/hosttest/hosttest.go", want{true, false, true, false}},
		{"helper/tests/contract/agy/agy_contract_test.go", want{true, false, true, false}},
		{"internal/testinput/testinput.go", want{true, false, false, false}},
		{"hub/hubtest/hubtest.go", want{true, false, false, false}},
		{"hub/testasset/testasset.go", want{true, false, false, false}},
		{"hub/harnesscfg/cfgtest/cfgtest.go", want{true, false, false, false}},
		{"client/sshtest/sshtest.go", want{true, false, false, false}},
		{"tools/fake-agy/main.go", want{false, false, false, false}},
		{"helper/tests/contract/fakeagy/fakeagy.go", want{false, false, false, false}},
		{"tools/designsync/check.go", want{true, true, true, false}},
		{"tools/acceptance", want{true, true, true, false}},
		{"scripts/source-rules.sh", want{true, true, true, false}},
		{"scripts/harness-count.sh", want{true, true, true, false}},
		{"scripts/check.sh", want{false, false, false, false}},
		{"scripts/changed-files.sh", want{false, false, false, false}},
		{"go.mod", want{false, false, false, false}},
		{"tools/assets.sh", want{true, false, false, false}},
		{"tools/build-helper.sh", want{false, false, false, false}},
		{"tools/gradle", want{false, true, true, false}},
	}

	var query strings.Builder
	fmt.Fprintf(&query, "set -euo pipefail\nsource %q\n", scriptPath)
	for i, tc := range cases {
		fmt.Fprintf(&query, "printf '%d '", i)
		for _, fn := range []string{"gradle_blind", "core_go_blind", "windows_go_blind", "go_static_blind"} {
			fmt.Fprintf(&query, "; if %s %q; then printf '1 '; else printf '0 '; fi", fn, tc.file)
		}
		query.WriteString("; echo\n")
	}

	out, err := exec.Command("bash", "-c", query.String()).CombinedOutput()
	if err != nil {
		t.Fatalf("执行 changed-files.sh 判定函数失败：%v\n%s", err, out)
	}

	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	if len(lines) != len(cases) {
		t.Fatalf("输出行数 %d 与用例数 %d 不符：\n%s", len(lines), len(cases), out)
	}
	for i, line := range lines {
		tc := cases[i]
		fields := strings.Fields(line)
		if len(fields) != 5 {
			t.Fatalf("格式异常：%q", line)
		}
		got := want{
			gradle:   fields[1] == "1",
			coreGo:   fields[2] == "1",
			winGo:    fields[3] == "1",
			goStatic: fields[4] == "1",
		}
		if got != tc.want {
			t.Errorf("%s 盲区判定不符：got=%+v want=%+v", tc.file, got, tc.want)
		}
	}
}

func TestBlindPredicatesMatchGoDepClosures(t *testing.T) {
	scriptPath, err := filepath.Abs(filepath.Join("..", "..", "scripts", "changed-files.sh"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.ReadFile(scriptPath); err != nil {
		t.Fatal(err)
	}
	root, err := testinput.RepoRoot()
	if err != nil {
		t.Fatal(err)
	}
	if err := testinput.GoInputs(root, "helper", "client", "hub", "windows", "internal", "tools"); err != nil {
		t.Fatal(err)
	}

	collectFiles := func(goos string, withTest bool, testPrefix string, pkgs ...string) []string {
		t.Helper()
		args := []string{"list", "-tags", "no_embed_assets", "-deps"}
		tmpl := `{{if and .Module .Module.Main}}{{$d := .Dir}}{{range .GoFiles}}{{$d}}/{{.}}{{"\n"}}{{end}}{{end}}`
		if withTest {
			args = append(args, "-test")
			tmpl = fmt.Sprintf(`{{if and .Module .Module.Main}}{{$d := .Dir}}{{range .GoFiles}}{{$d}}/{{.}}{{"\n"}}{{end}}{{if or .ForTest (eq %q "")}}{{range .TestGoFiles}}{{$d}}/{{.}}{{"\n"}}{{end}}{{range .XTestGoFiles}}{{$d}}/{{.}}{{"\n"}}{{end}}{{end}}{{end}}`, testPrefix)
		}
		args = append(args, "-f", tmpl)
		for _, p := range pkgs {
			args = append(args, "../../"+strings.TrimPrefix(p, "./"))
		}
		cmd := exec.Command("go", args...)
		cmd.Dir = filepath.Join(root, "tools", "vdisplay")
		cmd.Env = append(os.Environ(), "CGO_ENABLED=0", "GOOS="+goos, "GOARCH=amd64")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("go list (%s %v): %v\n%s", goos, pkgs, err, out)
		}
		seen := map[string]bool{}
		var rels []string
		for line := range strings.SplitSeq(strings.TrimSpace(string(out)), "\n") {
			line = strings.TrimSpace(line)
			if line == "" {
				continue
			}
			rel, err := filepath.Rel(root, line)
			if err != nil {
				t.Fatal(err)
			}
			rel = filepath.ToSlash(rel)
			if !seen[rel] {
				seen[rel] = true
				rels = append(rels, rel)
			}
		}
		return rels
	}

	assertNoneBlind := func(pred string, files []string) {
		t.Helper()
		if len(files) == 0 {
			t.Fatalf("%s 未收集到任何依赖源文件", pred)
		}
		var script strings.Builder
		fmt.Fprintf(&script, "set -euo pipefail\nsource %q\nwhile IFS= read -r f; do if %s \"$f\"; then printf '%%s\\n' \"$f\"; fi; done\n", scriptPath, pred)
		cmd := exec.Command("bash", "-c", script.String())
		cmd.Stdin = strings.NewReader(strings.Join(files, "\n") + "\n")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%s 执行失败：%v\n%s", pred, err, out)
		}
		if bad := strings.TrimSpace(string(out)); bad != "" {
			t.Errorf("%s 误将实际参与构建/测试的 Go 源文件判为盲区：\n%s", pred, bad)
		}
	}

	assertNoneBlind("gradle_blind", collectFiles("linux", false, "", "./helper", "./hub/cmd/zeta-hub", "./tools/fake-agy", "./helper/cmd/ktlocales"))
	assertNoneBlind("windows_go_blind", collectFiles("windows", true, "windows", "./windows/..."))
	assertNoneBlind("core_go_blind", collectFiles("linux", true, "", "./internal/...", "./helper/...", "./client/...", "./hub/..."))
}
