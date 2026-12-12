package ready

import (
	"io"
	"os"
	"os/exec"
	"testing"
	"time"
)

// 等子进程已被回收再读。保留一个写端模拟登录脚本的后台进程。
func TestReadyPrecedesExit(t *testing.T) {
	for _, tc := range []struct {
		script string
		want   byte
	}{{"printf '\\001' >&3", 1}, {"exit 0", 0}} {
		r, w, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		defer r.Close()
		defer w.Close()
		if err := r.SetReadDeadline(time.Now().Add(5 * time.Second)); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command("sh", "-c", tc.script)
		cmd.ExtraFiles = []*os.File{w}
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		if err := <-reap(cmd, w); err != nil {
			t.Fatal(err)
		}
		var got [1]byte
		if _, err := io.ReadFull(r, got[:]); err != nil || got[0] != tc.want {
			t.Fatalf("收到 %d，期望 %d，错误 %v", got[0], tc.want, err)
		}
	}
}

func TestTakeDoesNotPassPipeToCLI(t *testing.T) {
	if os.Getenv("ZETA_READY_TEST_CHILD") == "1" {
		notify, err := Take()
		if err != nil {
			t.Fatal(err)
		}
		if err := exec.Command("sh", "-c", "test ! -e /proc/self/fd/3").Run(); err != nil {
			t.Fatal("CLI 继承了通知管道")
		}
		notify()
		return
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestTakeDoesNotPassPipeToCLI$")
	cmd.Env = append(os.Environ(), "ZETA_READY_TEST_CHILD=1")
	done, err := Start(cmd, time.Now().Add(5*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestLoginScriptRedirectsDescriptor(t *testing.T) {
	if os.Getenv("ZETA_REDIRECT_READY_TEST") == "1" {
		notify, err := Take()
		if err != nil {
			t.Fatal(err)
		}
		notify()
		return
	}
	file := t.TempDir() + "/profile.log"
	cmd := exec.Command("sh", "-c", `exec 3>"$1"; exec "$2" -test.run=^TestLoginScriptRedirectsDescriptor$`, "login", file, os.Args[0])
	cmd.Env = append(os.Environ(), "ZETA_REDIRECT_READY_TEST=1")
	done, err := Start(cmd, time.Now().Add(5*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(file); err != nil || len(b) != 0 {
		t.Fatalf("就绪通知写入了登录脚本的文件，长度 %d，错误 %v", len(b), err)
	}
}
