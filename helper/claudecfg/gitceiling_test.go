package claudecfg

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// nestedRunEnv 标记本进程是 TestProjectTestsIgnoreGitAboveTempDir 再起的嵌套运行，避免无限递归。
const nestedRunEnv = "ZETA_CLAUDECFG_NESTED_GIT_RUN"

// fakeClaudeEnv 把父进程编好的假 claude 路径交给嵌套运行，父进程等嵌套运行结束才删它。
const fakeClaudeEnv = "ZETA_CLAUDECFG_FAKE_CLAUDE"

func TestProjectTestsIgnoreGitAboveTempDir(t *testing.T) {
	if testing.Short() {
		t.Skip("嵌套重跑整包的测试仅在全量检查执行")
	}
	if os.Getenv(nestedRunEnv) != "" {
		t.Skip("已在嵌套运行里")
	}
	outer := t.TempDir()
	if err := os.Mkdir(filepath.Join(outer, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	inner := filepath.Join(outer, "tmp")
	if err := os.Mkdir(inner, 0o755); err != nil {
		t.Fatal(err)
	}
	// 父进程的 -short 与时限一并带下去：-short 时子进程也跳过长测试，父进程到时限时子进程随之结束
	args := []string{"-test.run", ".", "-test.count=1", "-test.v"}
	if testing.Short() {
		args = append(args, "-test.short")
	}
	ctx := t.Context()
	if deadline, ok := t.Deadline(); ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithDeadline(ctx, deadline)
		defer cancel()
	}
	cmd := exec.CommandContext(ctx, os.Args[0], args...)
	cmd.Env = append(os.Environ(), "TMPDIR="+inner, nestedRunEnv+"=1", fakeClaudeEnv+"="+fakeClaude)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("上层有 .git 时测试失败：%v\n%s", err, out)
	}
	if !strings.Contains(string(out), "--- PASS: TestClaudeMemoryHierarchyRulesAndAutoDream ") {
		t.Fatalf("嵌套运行没有跑到包里的测试：\n%s", out)
	}
}
