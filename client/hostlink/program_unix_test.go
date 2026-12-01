//go:build unix

package hostlink

import (
	"crypto/rand"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// 装到一半被结束（到时限时那边的 timeout 给整组进程发 TERM）不留下临时文件：传到一半的程序有十几 MB，每失败一次留一个会越积越多。
// 等的是「已经收进一部分内容」和「进程退出」这两件事，不等秒数。
func TestInstallInterruptedLeavesNothing(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, ".cache", testName, "bin")
	c := exec.Command("bash", "-c", installFixture.InstallCommand(testName, installBinary))
	c.Env = append(os.Environ(), "HOME="+home)
	c.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	stdin, err := c.StdinPipe() // 一直不关：像传到一半
	if err != nil {
		t.Fatal(err)
	}
	defer stdin.Close()
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	exited := make(chan error, 1)
	go func() { exited <- c.Wait() }()
	// 传过去前一半：压不动的内容，解压的那一头收多少就写出多少
	noise := make([]byte, 1<<20)
	if _, err := rand.Read(noise); err != nil {
		t.Fatal(err)
	}
	half := packed(t, noise)
	if _, err := stdin.Write(half[:len(half)/2]); err != nil {
		t.Fatal(err)
	}
	received := func() bool {
		entries, _ := os.ReadDir(dir)
		if len(entries) != 1 {
			return false
		}
		info, err := entries[0].Info()
		return err == nil && info.Size() > 0
	}
	deadline := time.After(20 * time.Second)
	for !received() {
		select {
		case err := <-exited:
			t.Fatalf("还没收完就退出了：%v", err)
		case <-deadline:
			t.Fatal("一直没把收到的内容写进临时文件")
		case <-time.After(5 * time.Millisecond):
		}
	}
	if err := syscall.Kill(-c.Process.Pid, syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	select {
	case <-exited:
	case <-deadline:
		t.Fatal("收到 TERM 后没退出")
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Errorf("留下了 %d 个文件：%v", len(entries), entries)
	}
}
