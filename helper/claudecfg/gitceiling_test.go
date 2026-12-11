package claudecfg

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// nestedRunEnv 标记本进程是 TestProjectTestsIgnoreGitAboveTempDir 再起的嵌套运行，避免无限递归。
const nestedRunEnv = "ZETA_CLAUDECFG_NESTED_GIT_RUN"

// 会从工作目录往上找项目根的测试：它们只认自己钉住的项目根，不受临时目录上层残留的 .git 影响。
var projectRootTests = []string{
	"TestClaudeHooksIsolationAndCRUD",
	"TestClaudeMemoryHierarchyRulesAndAutoDream",
	"TestClaudeProjectSkillsAgentsAndCommands",
	"TestMemoryOverviewAndEditing",
}

// TestProjectTestsIgnoreGitAboveTempDir 在临时目录的上一层放一个空的 .git，把上面这些测试放到它下面重跑一遍：
// 往上找项目根时若越出测试自己建的目录，就会把这一层当成项目根而失败。
func TestProjectTestsIgnoreGitAboveTempDir(t *testing.T) {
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
