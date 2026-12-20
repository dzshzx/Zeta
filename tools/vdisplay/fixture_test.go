package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDevicetestCtlExecAndAuth(t *testing.T) {
	home := t.TempDir()
	ctl := &devicetestCtl{
		home:     home,
		token:    "secret-tok",
		phoneBin: "/tmp/fake-zeta-phone-use",
		agyBin:   "/tmp/fake-agy",
	}
	srv := httptest.NewServer(ctl.handler())
	defer srv.Close()

	// 未携带 token 应返回 401
	resp, err := http.Post(srv.URL+"/exec", "application/json", strings.NewReader(`{"script":"echo hi"}`))
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthorized status = %d, want 401", resp.StatusCode)
	}

	// 携带正确 token 在隔离 HOME 与环境变量下执行
	req, _ := http.NewRequest(http.MethodPost, srv.URL+"/exec", bytes.NewBufferString(`{"script":"pwd && printf '%s|%s|%s|%s' \"$HOME\" \"$ZETA_NAME\" \"$FAKE_AGY_MCP_BIN\" \"$ZETA_AGY_BIN\""}`))
	req.Header.Set("Authorization", "Bearer secret-tok")
	req.Header.Set("Content-Type", "application/json")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	var body execResponse
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	want := home + "\n" + home + "|zeta-dev|/tmp/fake-zeta-phone-use|/tmp/fake-agy"
	if body.Code != 0 || body.Out != want {
		t.Fatalf("exec = %+v, want code=0 out=%q", body, want)
	}

	// 超时应返回 124 并结束子进程组
	req2, _ := http.NewRequest(http.MethodPost, srv.URL+"/exec", bytes.NewBufferString(`{"script":"sleep 5","timeoutSec":1}`))
	req2.Header.Set("Authorization", "Bearer secret-tok")
	resp2, err := http.DefaultClient.Do(req2)
	if err != nil {
		t.Fatal(err)
	}
	defer resp2.Body.Close()
	var body2 execResponse
	if err := json.NewDecoder(resp2.Body).Decode(&body2); err != nil {
		t.Fatal(err)
	}
	if body2.Code != 124 {
		t.Fatalf("timeout exec = %+v, want code=124", body2)
	}
}

func TestDevicetestCtlRestartSSHD(t *testing.T) {
	if _, err := os.Stat("/usr/sbin/sshd"); err != nil {
		t.Skip("no /usr/sbin/sshd")
	}
	// 用本测试的 Go 进程无法直接做假 sshd，但可以用真实的 ssh-keygen + /usr/sbin/sshd 跑一遍真实启停与重启！
	dir := t.TempDir()
	home := filepath.Join(dir, "home")
	if err := os.MkdirAll(filepath.Join(home, ".ssh"), 0o700); err != nil {
		t.Fatal(err)
	}
	if code, out := run(t, os.Environ(), "ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-f", filepath.Join(dir, "host_key")); code != 0 {
		t.Fatalf("ssh-keygen: %s", out)
	}
	// 选一个临时端口
	ln := httptest.NewServer(http.NewServeMux())
	addr := ln.Listener.Addr().String()
	ln.Close()
	portStr := addr[strings.LastIndex(addr, ":")+1:]
	var port int
	for _, ch := range portStr {
		port = port*10 + int(ch-'0')
	}
	cfg := "ListenAddress 127.0.0.1:" + portStr + "\n" +
		"HostKey " + filepath.Join(dir, "host_key") + "\n" +
		"PidFile " + filepath.Join(dir, "sshd.pid") + "\n" +
		"AuthorizedKeysFile " + filepath.Join(home, ".ssh", "authorized_keys") + "\n" +
		"StrictModes no\nUsePAM no\nPasswordAuthentication no\nKbdInteractiveAuthentication no\nPubkeyAuthentication yes\n" +
		"SetEnv HOME=" + home + " ZETA_NAME=zeta-dev\n" +
		"Subsystem sftp internal-sftp\n"
	if err := os.WriteFile(filepath.Join(dir, "sshd_config"), []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	ctl := &devicetestCtl{
		dir:     dir,
		home:    home,
		sshPort: port,
		token:   "tok",
		sshdBin: "/usr/sbin/sshd",
	}
	if err := ctl.startSSHD(); err != nil {
		t.Fatalf("startSSHD: %v", err)
	}
	defer ctl.stopSSHD()

	srv := httptest.NewServer(ctl.handler())
	defer srv.Close()

	req, _ := http.NewRequest(http.MethodPost, srv.URL+"/restart-sshd", nil)
	req.Header.Set("Authorization", "Bearer tok")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("restart-sshd status = %d", resp.StatusCode)
	}
}
