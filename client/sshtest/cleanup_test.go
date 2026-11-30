package sshtest

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"
)

// SSH 命令经 setsid 甩出去、持续往 ~/.cache/zeta-dev/hosts/<key> 写文件的后台进程，
// 在测试收尾时先被结束并等退出，不会与 t.TempDir() 的删除冲突。
func TestCleanupStopsDetachedHostWritersBeforeTempDirRemoval(t *testing.T) {
	if _, err := os.Stat("/proc/self/stat"); err != nil {
		if os.Getenv("CI") != "" {
			t.Skip("CI 上缺 Linux /proc")
		}
		t.Fatalf("缺 Linux /proc：%v", err)
	}
	var writerPID int
	var hostDir string
	t.Run("sub", func(t *testing.T) {
		key := NewKey(t)
		home := t.TempDir()
		server := Start(t, home, key.PublicKey())
		cfg := &ssh.ClientConfig{
			User:            "zeta",
			Auth:            []ssh.AuthMethod{ssh.PublicKeys(key)},
			HostKeyCallback: ssh.InsecureIgnoreHostKey(),
		}
		conn, err := ssh.Dial("tcp", server.Addr, cfg)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = conn.Close() })
		sess, err := conn.NewSession()
		if err != nil {
			t.Fatal(err)
		}
		defer sess.Close()
		out, err := sess.Output(`setsid bash -c '
			d="$HOME/.cache/zeta-dev/hosts/k1"
			mkdir -p "$d"
			while :; do : > "$d/tick"; rm -f "$d/tick"; done
		' </dev/null >/dev/null 2>&1 & echo $!`)
		if err != nil {
			t.Fatalf("起后台写进程失败：%v", err)
		}
		writerPID, err = strconv.Atoi(strings.TrimSpace(string(out)))
		if err != nil || writerPID <= 0 {
			t.Fatalf("后台进程号不对：%q %v", out, err)
		}
		hostDir = filepath.Join(home, ".cache/zeta-dev/hosts/k1")
	})
	if procStartTime(writerPID) != 0 {
		t.Fatalf("子测试结束后 setsid 后台进程 %d 还在跑", writerPID)
	}
	if _, err := os.Stat(hostDir); !os.IsNotExist(err) {
		t.Fatalf("临时托管目录还存在：%v", err)
	}
}
