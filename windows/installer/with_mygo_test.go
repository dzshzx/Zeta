package installer

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/client/testinput"
)

// with-mygo.sh 的补丁（Exiting 释放 WebView2 环境、DirectManipulation COM 回调互斥与判空保护）须零偏移打上并通过 Windows 双架构编译与静态检查；
// 升级 mygo 版本而未核对补丁时须直接非零退出，防止静默跳过补丁。
func TestWithMygoPatch(t *testing.T) {
	if _, err := os.ReadFile("with-mygo.sh"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.ReadFile("../../go.mod"); err != nil {
		t.Fatal(err)
	}
	if err := testinput.Tree("."); err != nil {
		t.Fatal(err)
	}

	dir := t.TempDir()
	script, err := filepath.Abs("with-mygo.sh")
	if err != nil {
		t.Fatal(err)
	}

	cmd := exec.Command("bash", script, "go", "test", "-c", "-o", filepath.Join(dir, "windows.test.exe"), "github.com/egoist/mygo/internal/windows")
	cmd.Env = append(os.Environ(), "GOOS=windows", "GOARCH=amd64", "CGO_ENABLED=0")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("with-mygo.sh windows/amd64 test compile failed: %v\n%s", err, out)
	}

	vet := exec.Command("bash", script, "go", "vet", "github.com/egoist/mygo/internal/windows")
	vet.Env = append(os.Environ(), "GOOS=windows", "GOARCH=arm64", "CGO_ENABLED=0")
	if out, err := vet.CombinedOutput(); err != nil {
		t.Fatalf("with-mygo.sh windows/arm64 vet failed: %v\n%s", err, out)
	}

	mismatchDir := filepath.Join(dir, "mismatch")
	if err := os.MkdirAll(mismatchDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(mismatchDir, "go.mod"), []byte("module example.com/mismatch\n\ngo 1.27.5\n\nrequire github.com/egoist/mygo v1.0.0-beta.99\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	mismatch := exec.Command("bash", script, "true")
	mismatch.Dir = mismatchDir
	out, err := mismatch.CombinedOutput()
	if err == nil {
		t.Fatalf("expected with-mygo.sh to fail on version mismatch, got success:\n%s", out)
	}
	if !strings.Contains(string(out), "v1.0.0-beta.99") {
		t.Fatalf("unexpected mismatch error output:\n%s", out)
	}
}
