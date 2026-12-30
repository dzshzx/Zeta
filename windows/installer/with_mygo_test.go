package installer

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/internal/testinput"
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

	script, err := filepath.Abs("with-mygo.sh")
	if err != nil {
		t.Fatal(err)
	}

	t.Run("compile_and_vet", func(t *testing.T) {
		t.Parallel()
		outExe := filepath.Join(t.TempDir(), "windows.test.exe")
		cmd := exec.Command("bash", script, "bash", "-ec",
			`GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go test -c -o "$1" github.com/egoist/mygo/internal/windows && GOOS=windows GOARCH=arm64 CGO_ENABLED=0 go vet github.com/egoist/mygo/internal/windows`,
			"--", outExe)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("with-mygo.sh compile/vet failed: %v\n%s", err, out)
		}
	})

	t.Run("version_mismatch", func(t *testing.T) {
		t.Parallel()
		tmp := t.TempDir()
		proxyV := filepath.Join(tmp, "proxy", "github.com", "egoist", "mygo", "@v")
		if err := os.MkdirAll(proxyV, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(proxyV, "v1.0.0-beta.99.info"), []byte(`{"Version":"v1.0.0-beta.99"}`), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(proxyV, "v1.0.0-beta.99.mod"), []byte("module github.com/egoist/mygo\n\ngo 1.27.5\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		mismatchDir := filepath.Join(tmp, "mod")
		if err := os.MkdirAll(mismatchDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(mismatchDir, "go.mod"), []byte("module example.com/mismatch\n\ngo 1.27.5\n\nrequire github.com/egoist/mygo v1.0.0-beta.99\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		mismatch := exec.Command("bash", script, "true")
		mismatch.Dir = mismatchDir
		mismatch.Env = append(os.Environ(), "GOPROXY=file://"+filepath.ToSlash(filepath.Join(tmp, "proxy")), "GOSUMDB=off", "GOMODCACHE="+filepath.Join(tmp, "modcache"))
		out, err := mismatch.CombinedOutput()
		if err == nil {
			t.Fatalf("expected with-mygo.sh to fail on version mismatch, got success:\n%s", out)
		}
		if !strings.Contains(string(out), "v1.0.0-beta.99") {
			t.Fatalf("unexpected mismatch error output:\n%s", out)
		}
	})
}
