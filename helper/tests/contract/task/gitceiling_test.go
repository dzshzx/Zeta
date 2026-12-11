package task

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/helper/tests/contract/harness"
)

// nestedRunEnv 标记本进程是 TestSubagentRecordsIgnoreGitAboveTempDir 再起的嵌套运行，避免无限递归。
const nestedRunEnv = "ZETA_TASK_CONTRACT_NESTED_GIT_RUN"

// 按项目目录找子代理记录的测试：真 Claude Code 从工作目录往上找 .git 定项目根，越出测试目录时会多建一个项目目录。
var projectRootTests = []string{
	"TestStoppedSubagentStartsATurn",
	"TestForegroundSubagentIsRecordedAndOnlyPartlyStreamed",
	"TestBackgroundSubagentRecordIsReadWhileItRuns",
}

// TestSubagentRecordsIgnoreGitAboveTempDir 在临时目录的上一层放一个空的 .git，把上面这些测试放到它下面重跑一遍：
// harness 把测试工作目录钉成项目根，上层残留的 .git 不应改变子代理记录所在的项目目录。
func TestSubagentRecordsIgnoreGitAboveTempDir(t *testing.T) {
	if os.Getenv(nestedRunEnv) != "" {
		t.Skip("已在嵌套运行里")
	}
	harness.RequireClaude(t)
	outer := t.TempDir()
	if err := os.Mkdir(filepath.Join(outer, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	inner := filepath.Join(outer, "tmp")
	if err := os.Mkdir(inner, 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(os.Args[0], "-test.run", "^("+strings.Join(projectRootTests, "|")+")$", "-test.count=1", "-test.v")
	cmd.Env = append(os.Environ(), "TMPDIR="+inner, nestedRunEnv+"=1")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("上层有 .git 时测试失败：%v\n%s", err, out)
	}
	for _, name := range projectRootTests {
		if !strings.Contains(string(out), "--- PASS: "+name+" ") {
			t.Fatalf("嵌套运行里没看到 %s 通过：\n%s", name, out)
		}
	}
}
