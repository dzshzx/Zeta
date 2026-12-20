package main

import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

type devicetestCtl struct {
	dir       string
	home      string
	sshPort   int
	ctlPort   int
	token     string
	phoneBin  string
	agyBin    string
	sshdBin   string
	readyFile string

	mu      sync.Mutex
	sshdCmd *exec.Cmd
	sshdErr chan error
}

type execRequest struct {
	Script     string `json:"script"`
	TimeoutSec int    `json:"timeoutSec"`
}

type execResponse struct {
	Code int    `json:"code"`
	Out  string `json:"out"`
	Err  string `json:"err"`
}

func runDevicetestCtl(args []string) {
	fs := flag.NewFlagSet("devicetest-ctl", flag.ContinueOnError)
	c := &devicetestCtl{}
	fs.StringVar(&c.dir, "dir", "", "fixture runtime dir containing sshd_config")
	fs.StringVar(&c.home, "home", "", "isolated remote HOME dir")
	fs.IntVar(&c.sshPort, "ssh-port", 0, "workstation loopback port for sshd")
	fs.IntVar(&c.ctlPort, "ctl-port", 0, "workstation loopback port for control HTTP server")
	fs.StringVar(&c.token, "token", "", "bearer token for control HTTP server")
	fs.StringVar(&c.phoneBin, "phone-bin", "", "path to test zeta-phone-use binary")
	fs.StringVar(&c.agyBin, "agy-bin", "", "path to test fake-agy binary")
	fs.StringVar(&c.sshdBin, "sshd", "/usr/sbin/sshd", "path to sshd binary")
	fs.StringVar(&c.readyFile, "ready-file", "", "file to write once sshd and HTTP control server are ready")
	if err := fs.Parse(args); err != nil {
		die("devicetest-ctl 参数错误：%v", err)
	}
	if c.dir == "" || c.home == "" || c.sshPort <= 0 || c.ctlPort <= 0 || c.token == "" {
		die("devicetest-ctl 缺少必需参数（--dir/--home/--ssh-port/--ctl-port/--token）")
	}

	sigCh := make(chan os.Signal, 2)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	if err := c.startSSHD(); err != nil {
		die("启动临时 sshd 失败：%v", err)
	}
	err := c.serve(sigCh)
	c.stopSSHD() // die 直接退出进程，不能靠 defer
	if err != nil {
		die("%v", err)
	}
}

// serve 起控制服务，收到 sigCh 的信号后收尾返回。
func (c *devicetestCtl) serve(sigCh <-chan os.Signal) error {
	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", c.ctlPort))
	if err != nil {
		return fmt.Errorf("监听控制端口 127.0.0.1:%d 失败：%w", c.ctlPort, err)
	}
	srv := &http.Server{
		Handler:           c.handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	if c.readyFile != "" {
		tmp := c.readyFile + ".tmp"
		if err := os.WriteFile(tmp, []byte("ready\n"), 0o600); err != nil {
			return fmt.Errorf("写 ready 文件失败：%w", err)
		}
		if err := os.Rename(tmp, c.readyFile); err != nil {
			return fmt.Errorf("重命名 ready 文件失败：%w", err)
		}
	}

	errCh := make(chan error, 1)
	go func() {
		errCh <- srv.Serve(ln)
	}()

	select {
	case <-sigCh:
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		_ = srv.Shutdown(ctx)
		cancel()
	case err := <-errCh:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			return fmt.Errorf("控制服务异常退出：%w", err)
		}
	}
	return nil
}

func (c *devicetestCtl) startSSHD() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.startSSHDLocked()
}

func (c *devicetestCtl) startSSHDLocked() error {
	cfg := filepath.Join(c.dir, "sshd_config")
	logFile, err := os.OpenFile(filepath.Join(c.dir, "sshd.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	cmd := exec.Command(c.sshdBin, "-D", "-e", "-f", cfg)
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	if err := cmd.Start(); err != nil {
		_ = logFile.Close()
		return err
	}
	done := make(chan error, 1)
	go func() {
		err := cmd.Wait()
		_ = logFile.Close()
		done <- err
	}()
	c.sshdCmd = cmd
	c.sshdErr = done

	addr := fmt.Sprintf("127.0.0.1:%d", c.sshPort)
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case err := <-done:
			c.sshdCmd = nil
			c.sshdErr = nil
			return fmt.Errorf("sshd 提前退出：%v", err)
		default:
		}
		conn, err := net.DialTimeout("tcp", addr, 200*time.Millisecond)
		if err == nil {
			_ = conn.Close()
			return nil
		}
		time.Sleep(50 * time.Millisecond)
	}
	c.stopSSHDLocked()
	return fmt.Errorf("等待 sshd 监听 %s 超时", addr)
}

func (c *devicetestCtl) stopSSHD() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.stopSSHDLocked()
}

func (c *devicetestCtl) stopSSHDLocked() {
	if c.sshdCmd == nil || c.sshdCmd.Process == nil {
		return
	}
	_ = c.sshdCmd.Process.Signal(syscall.SIGTERM)
	select {
	case <-c.sshdErr:
	case <-time.After(5 * time.Second):
		_ = c.sshdCmd.Process.Kill()
		<-c.sshdErr
	}
	c.sshdCmd = nil
	c.sshdErr = nil
}

func (c *devicetestCtl) restartSSHD() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.stopSSHDLocked()
	return c.startSSHDLocked()
}

func (c *devicetestCtl) authorized(r *http.Request) bool {
	want := "Bearer " + c.token
	got := r.Header.Get("Authorization")
	return len(got) == len(want) && subtle.ConstantTimeCompare([]byte(got), []byte(want)) == 1
}

func (c *devicetestCtl) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/exec", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if !c.authorized(r) {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		var req execRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "bad json: "+err.Error(), http.StatusBadRequest)
			return
		}
		timeout := req.TimeoutSec
		if timeout <= 0 {
			timeout = 60
		}
		if timeout > 300 {
			timeout = 300
		}
		resp := c.runScript(r.Context(), req.Script, time.Duration(timeout)*time.Second)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	})
	mux.HandleFunc("/restart-sshd", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if !c.authorized(r) {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if err := c.restartSSHD(); err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "err": err.Error()})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true})
	})
	return mux
}

func (c *devicetestCtl) execEnv() []string {
	var env []string
	for _, e := range os.Environ() {
		if strings.HasPrefix(e, "HOME=") ||
			strings.HasPrefix(e, "ZETA_NAME=") ||
			strings.HasPrefix(e, "FAKE_AGY_MCP_BIN=") ||
			strings.HasPrefix(e, "ZETA_AGY_BIN=") {
			continue
		}
		env = append(env, e)
	}
	env = append(env, "HOME="+c.home, "ZETA_NAME=zeta-dev")
	if c.phoneBin != "" {
		env = append(env, "FAKE_AGY_MCP_BIN="+c.phoneBin)
	}
	if c.agyBin != "" {
		env = append(env, "ZETA_AGY_BIN="+c.agyBin)
	}
	return env
}

func (c *devicetestCtl) runScript(parent context.Context, script string, timeout time.Duration) execResponse {
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()

	cmd := exec.Command("bash", "-c", script)
	cmd.Dir = c.home
	cmd.Env = c.execEnv()
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Start(); err != nil {
		return execResponse{Code: 127, Err: err.Error()}
	}
	done := make(chan error, 1)
	go func() {
		done <- cmd.Wait()
	}()

	var err error
	timedOut := false
	select {
	case err = <-done:
	case <-ctx.Done():
		timedOut = true
		if cmd.Process != nil {
			_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		}
		err = <-done
	}

	if timedOut {
		errText := stderr.String()
		if errText != "" && !strings.HasSuffix(errText, "\n") {
			errText += "\n"
		}
		errText += "timeout after " + strconv.Itoa(int(timeout.Seconds())) + "s"
		return execResponse{Code: 124, Out: stdout.String(), Err: errText}
	}
	code := 0
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		code = exit.ExitCode()
	} else if err != nil {
		code = 1
	}
	return execResponse{Code: code, Out: stdout.String(), Err: stderr.String()}
}
