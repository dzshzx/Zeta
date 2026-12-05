// Package clilogin 提供基于子进程标准输入/输出的 CLI OAuth 远程登录状态机（供 Claude Code 与 Antigravity 共用）。
package clilogin

import (
	"bufio"
	"cmp"
	"context"
	"errors"
	"io"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/dzshzx/Zeta/helper/locales"
)

// 登录流程可识别的协议错误代号（客户端据此决定留在输入框还是重新开始）。
const (
	CodeIncomplete = "login_incomplete" // 授权码不完整，登录进程仍在等输入
	CodeNoLogin    = "no_login"         // 当前没有等待授权码的登录
)

// 默认各阶段时限。
const (
	DefaultURLWait         = 30 * time.Second
	DefaultCodeWait        = time.Minute
	DefaultLife            = 15 * time.Minute
	DefaultComplaintSettle = time.Second
)

var defaultURLPattern = regexp.MustCompile(`https://\S+`)

// Problem 是带协议错误代号的登录错误。
type Problem struct {
	ErrCode string
	Err     error
}

func (e Problem) Error() string { return e.Err.Error() }
func (e Problem) Code() string  { return e.ErrCode }
func (e Problem) Unwrap() error { return e.Err }

// Timeouts 是登录流程各阶段时限，零值项回落到默认值。
type Timeouts struct {
	URLWait         time.Duration
	CodeWait        time.Duration
	Life            time.Duration
	ComplaintSettle time.Duration
}

func (t Timeouts) withDefaults() Timeouts {
	t.URLWait = cmp.Or(t.URLWait, DefaultURLWait)
	t.CodeWait = cmp.Or(t.CodeWait, DefaultCodeWait)
	t.Life = cmp.Or(t.Life, DefaultLife)
	t.ComplaintSettle = cmp.Or(t.ComplaintSettle, DefaultComplaintSettle)
	return t
}

// Hooks 是各工具接入登录状态机时提供的回调。
type Hooks struct {
	// Prepare 在起登录进程前归档并清空当前登录，返回新账号预定名。
	Prepare func(ctx context.Context) (string, error)
	// Command 生成执行登录命令的子进程。
	Command func() *exec.Cmd
	// ValidateCode 预检用户提交的授权码（已 TrimSpace）；返回非 nil 错误时以 CodeIncomplete 拒收，不终止登录进程。
	ValidateCode func(code string) error
	// ExtractURL 从输出文本里提取授权网址；nil 时按默认 https://\S+ 匹配。
	ExtractURL func(text string) string
	// ScanStderrURL 为真时也从标准错误里提取授权网址。
	ScanStderrURL bool
	// ExplainError 把登录进程错误输出的一行转成给用户看的错误；nil 时原样返回 errors.New(line)。
	ExplainError func(line string) error
	// Finish 在登录进程以 0 退出后落盘/归档新账号，返回最终账号名。
	Finish func(ctx context.Context, name string) (string, error)
	// OnAbort 在 Prepare 成功后，因启动失败、无网址、超时、取消、退出失败或 Finish 失败而中止时调用（保证最多调用一次）。
	OnAbort func()
}

// Flow 管理单个正在进行的 CLI OAuth 登录，同时最多一个（零值可用，并发安全）。
type Flow struct {
	mu  sync.Mutex
	cur *loginRun
}

type loginRun struct {
	name       string
	hooks      Hooks
	timeouts   Timeouts
	cmd        *exec.Cmd
	stdin      io.WriteCloser
	url        chan string
	urlOnce    sync.Once
	complaints chan string
	done       chan struct{}
	life       *time.Timer
	abortOnce  sync.Once

	mu      sync.Mutex
	lastErr string
}

// Active 返回当前是否有正在等待授权码的登录进程。
func (f *Flow) Active() bool {
	if f == nil {
		return false
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.cur != nil
}

// Start 取消上一个登录、执行 Prepare 并启动登录进程等待授权网址，返回 {url, name}。
func (f *Flow) Start(ctx context.Context, hooks Hooks, timeouts Timeouts) (map[string]string, error) {
	f.Cancel()
	timeouts = timeouts.withDefaults()
	name, err := hooks.Prepare(ctx)
	if err != nil {
		return nil, err
	}
	var abortOnce sync.Once
	abort := func() {
		if hooks.OnAbort != nil {
			abortOnce.Do(hooks.OnAbort)
		}
	}
	run, err := startRun(name, hooks, timeouts)
	if err != nil {
		abort()
		return nil, err
	}
	select {
	case u := <-run.url:
		f.mu.Lock()
		f.cur = run
		f.mu.Unlock()
		run.life = time.AfterFunc(timeouts.Life, func() {
			if f.end(run) {
				run.abort()
			}
		})
		return map[string]string{"url": u, "name": name}, nil
	case <-run.done:
		run.abort()
		return nil, run.failure(locales.Err("errLoginNoURL"))
	case <-time.After(timeouts.URLWait):
		run.kill()
		run.abort()
		return nil, locales.Err("errLoginURLTimeout")
	}
}

// Submit 把授权码写入等待中的登录进程标准输入，等待结果并在成功时调用 Finish 返回 {name}。
func (f *Flow) Submit(ctx context.Context, code string) (map[string]string, error) {
	f.mu.Lock()
	run := f.cur
	f.mu.Unlock()
	if run == nil {
		return nil, Problem{CodeNoLogin, locales.Err("errLoginEnded")}
	}
	code = strings.TrimSpace(code)
	if run.hooks.ValidateCode != nil {
		if err := run.hooks.ValidateCode(code); err != nil {
			return nil, Problem{CodeIncomplete, err}
		}
	}
	for len(run.complaints) > 0 {
		<-run.complaints
	}
	if _, err := io.WriteString(run.stdin, code+"\n"); err != nil {
		if f.end(run) {
			run.abort()
		}
		return nil, Problem{CodeNoLogin, locales.Err("errLoginExited")}
	}
	if err := f.waitResult(run); err != nil {
		var p Problem
		if !errors.As(err, &p) || p.ErrCode != CodeIncomplete {
			run.abort()
		}
		return nil, err
	}
	saved := run.name
	if run.hooks.Finish != nil {
		var err error
		saved, err = run.hooks.Finish(ctx, run.name)
		if err != nil {
			run.abort()
			return nil, err
		}
	}
	return map[string]string{"name": saved}, nil
}

func (f *Flow) waitResult(run *loginRun) error {
	select {
	case <-run.done:
	case line := <-run.complaints:
		// 授权码不对时进程也可能先写 stderr 再立刻退出：稍等片刻，还活着才表示在等改过的码。
		select {
		case <-run.done:
		case <-time.After(run.timeouts.ComplaintSettle):
			return Problem{CodeIncomplete, run.explain(line)}
		}
	case <-time.After(run.timeouts.CodeWait):
		f.end(run)
		return locales.Err("errLoginCodeTimeout")
	}
	f.end(run)
	if run.cmd.ProcessState == nil || run.cmd.ProcessState.ExitCode() != 0 {
		return run.failure(locales.Err("errLoginFailed"))
	}
	return nil
}

// Cancel 终止正在进行的登录进程并触发 OnAbort（没有时什么也不做）。
func (f *Flow) Cancel() {
	if f == nil {
		return
	}
	f.mu.Lock()
	run := f.cur
	f.mu.Unlock()
	if run != nil && f.end(run) {
		run.abort()
	}
}

func (f *Flow) end(run *loginRun) bool {
	f.mu.Lock()
	wasCur := f.cur == run
	if wasCur {
		f.cur = nil
	}
	f.mu.Unlock()
	if run.life != nil {
		run.life.Stop()
	}
	run.kill()
	return wasCur
}

func startRun(name string, hooks Hooks, timeouts Timeouts) (*loginRun, error) {
	cmd := hooks.Command()
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, locales.Err("errLoginStart", "detail", err.Error())
	}
	run := &loginRun{
		name:       name,
		hooks:      hooks,
		timeouts:   timeouts,
		cmd:        cmd,
		stdin:      stdin,
		url:        make(chan string, 1),
		complaints: make(chan string, 16),
		done:       make(chan struct{}),
	}
	var wg sync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); run.scanStream(stdout, true, false) }()
	go func() { defer wg.Done(); run.scanStream(stderr, hooks.ScanStderrURL, true) }()
	go func() {
		wg.Wait()
		_ = cmd.Wait()
		close(run.done)
	}()
	return run, nil
}

func (r *loginRun) scanStream(rd io.Reader, scanURL, isErr bool) {
	br := bufio.NewReader(rd)
	var lineBuf strings.Builder
	var allBuf strings.Builder
	for {
		b, err := br.ReadByte()
		if err != nil {
			if scanURL {
				r.trySendURL(allBuf.String(), true)
			}
			if isErr {
				r.recordComplaint(lineBuf.String())
			}
			return
		}
		allBuf.WriteByte(b)
		if b == '\n' {
			if scanURL {
				r.trySendURL(allBuf.String(), false)
			}
			if isErr {
				r.recordComplaint(lineBuf.String())
			}
			lineBuf.Reset()
			continue
		}
		lineBuf.WriteByte(b)
		if scanURL && (b == '>' || b == ':' || b == ' ') {
			r.trySendURL(allBuf.String(), false)
		}
	}
}

func (r *loginRun) trySendURL(text string, eof bool) {
	if !eof && !strings.Contains(text, "\n") && !strings.HasSuffix(text, " ") && !strings.HasSuffix(text, ">") && !strings.HasSuffix(text, ":") {
		return
	}
	var u string
	if r.hooks.ExtractURL != nil {
		u = r.hooks.ExtractURL(text)
	} else {
		u = defaultURLPattern.FindString(text)
	}
	u = strings.TrimRight(u, ".,;)>'\"")
	if u == "" {
		return
	}
	r.urlOnce.Do(func() { r.url <- u })
}

func (r *loginRun) recordComplaint(raw string) {
	line := strings.TrimSpace(raw)
	if line == "" || defaultURLPattern.MatchString(line) {
		return
	}
	r.mu.Lock()
	r.lastErr = line
	r.mu.Unlock()
	select {
	case r.complaints <- line:
	default:
	}
}

func (r *loginRun) explain(line string) error {
	if r.hooks.ExplainError != nil {
		return r.hooks.ExplainError(line)
	}
	return errors.New(line)
}

func (r *loginRun) failure(fallback error) error {
	r.mu.Lock()
	last := r.lastErr
	r.mu.Unlock()
	if last == "" {
		return fallback
	}
	return r.explain(last)
}

func (r *loginRun) abort() {
	if r.hooks.OnAbort != nil {
		r.abortOnce.Do(r.hooks.OnAbort)
	}
}

func (r *loginRun) kill() {
	if r.cmd != nil && r.cmd.Process != nil {
		if r.cmd.SysProcAttr != nil && r.cmd.SysProcAttr.Setpgid {
			_ = syscall.Kill(-r.cmd.Process.Pid, syscall.SIGKILL)
		} else {
			_ = r.cmd.Process.Kill()
		}
	}
}
