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
	"sync/atomic"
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
	// Deliver 把用户提交的授权码交给登录进程，authURL 是本次登录给出的授权网址；nil 时写入登录进程标准输入。
	// 返回 Problem 时原样交给客户端、登录进程继续等；返回其他错误按登录进程已退出处理。
	Deliver func(ctx context.Context, authURL, code string) error
	// ExtractURL 从输出文本里提取授权网址；nil 时按默认 https://\S+ 匹配。
	ExtractURL func(text string) string
	// ScanStderrURL 为真时也从标准错误里提取授权网址。
	ScanStderrURL bool
	// ExplainError 把登录进程错误输出的一行转成给用户看的错误；nil 时原样返回 errors.New(line)。
	ExplainError func(line string) error
	// Finish 在登录进程以 0 退出后保存/归档新账号，返回最终账号名。登录进程自己完成登录退出（浏览器把回调直接送到了
	// 本机的登录进程，用户没贴回授权码）时同样调用。
	Finish func(ctx context.Context, name string) (string, error)
	// OnAbort 在 Prepare 成功后，因启动失败、无网址、超时、取消、退出失败或 Finish 失败而中止时调用（保证最多调用一次）。
	OnAbort func()
}

// Flow 管理单个正在进行的 CLI OAuth 登录，同时最多一个（零值可用，并发安全）。
type Flow struct {
	mu  sync.Mutex
	cur *loginRun
	// last 是自己退出了、结果还没答给贴码的人的上一个登录：用户在登录已经完成后才贴回授权码时按它的结果答，只答一次。
	last *loginRun
}

type loginRun struct {
	name       string
	hooks      Hooks
	timeouts   Timeouts
	cmd        *exec.Cmd
	stdin      io.WriteCloser
	url        chan string
	authURL    string // 发进 url 之前写入，读取方都在从 url 收到之后
	urlOnce    sync.Once
	urlSent    atomic.Bool
	complaints chan string
	done       chan struct{}
	life       *time.Timer
	abortOnce  sync.Once
	stopped    atomic.Bool   // 被取消、超时或转交授权码失败而结束，不是登录进程自己退出
	settled    chan struct{} // 收尾做完后关闭，之后 saved、err 可读
	saved      string
	err        error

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
	f.mu.Lock()
	f.last = nil
	f.mu.Unlock()
	timeouts = timeouts.withDefaults()
	name, err := hooks.Prepare(ctx)
	if err != nil {
		return nil, err
	}
	run, err := startRun(name, hooks, timeouts)
	if err != nil {
		if hooks.OnAbort != nil {
			hooks.OnAbort()
		}
		return nil, err
	}
	select {
	case u := <-run.url:
		f.mu.Lock()
		f.cur = run
		run.life = time.AfterFunc(timeouts.Life, func() { f.stop(run) })
		f.mu.Unlock()
		go f.watch(run)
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

// watch 等登录进程退出后收尾：进程以 0 退出就调 Finish 保存新账号，否则中止。
// 不论是用户贴回授权码后退出，还是浏览器把回调直接送到登录进程、进程自己完成登录退出，都走这里。
func (f *Flow) watch(run *loginRun) {
	<-run.done
	f.mu.Lock()
	if f.cur == run {
		f.cur = nil
		f.last = run
	}
	f.mu.Unlock()
	if run.life != nil {
		run.life.Stop()
	}
	defer close(run.settled)
	switch {
	case run.stopped.Load():
		run.err = Problem{CodeNoLogin, locales.Err("errLoginEnded")}
	case run.cmd.ProcessState == nil || run.cmd.ProcessState.ExitCode() != 0:
		run.err = run.failure(locales.Err("errLoginFailed"))
	case run.hooks.Finish != nil:
		run.saved, run.err = run.hooks.Finish(context.Background(), run.name)
	default:
		run.saved = run.name
	}
	if run.err != nil {
		run.abort()
	}
}

// Submit 把授权码交给等待中的登录进程（默认写入标准输入，见 Hooks.Deliver），等登录进程退出、收尾做完后返回 {name}。
// 登录进程已经自己完成了登录时直接答那次的结果。
func (f *Flow) Submit(ctx context.Context, code string) (map[string]string, error) {
	f.mu.Lock()
	run, last := f.cur, f.last
	f.last = nil
	f.mu.Unlock()
	if run == nil {
		return f.lastResult(ctx, last)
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
	if err := run.deliver(ctx, code); err != nil {
		var p Problem
		if errors.As(err, &p) {
			return nil, p
		}
		// 转交失败可能是登录进程刚自己完成登录退出了（回调服务已关）：稍等它收尾，等到就答收尾的结果。
		select {
		case <-run.settled:
			return run.result()
		case <-time.After(run.timeouts.ComplaintSettle):
		}
		f.stop(run)
		return nil, Problem{CodeNoLogin, locales.Err("errLoginExited")}
	}
	res, err := f.waitResult(run)
	// 这次的结果已经答给了贴码的人，之后再交码说没有在等的登录。
	f.mu.Lock()
	if f.last == run {
		f.last = nil
	}
	f.mu.Unlock()
	return res, err
}

// lastResult 答已经自己结束了的上一个登录：成功时返回它保存的账号名，否则说没有在等的登录。
func (f *Flow) lastResult(ctx context.Context, last *loginRun) (map[string]string, error) {
	if last == nil {
		return nil, Problem{CodeNoLogin, locales.Err("errLoginEnded")}
	}
	select {
	case <-last.settled:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if last.err != nil {
		return nil, Problem{CodeNoLogin, locales.Err("errLoginEnded")}
	}
	return last.result()
}

func (r *loginRun) result() (map[string]string, error) {
	if r.err != nil {
		return nil, r.err
	}
	return map[string]string{"name": r.saved}, nil
}

func (f *Flow) waitResult(run *loginRun) (map[string]string, error) {
	select {
	case <-run.settled:
	case line := <-run.complaints:
		// 授权码不对时进程也可能先写 stderr 再立刻退出：稍等片刻，还活着才表示在等改过的码。
		select {
		case <-run.settled:
		case <-time.After(run.timeouts.ComplaintSettle):
			return nil, Problem{CodeIncomplete, run.explain(line)}
		}
	case <-time.After(run.timeouts.CodeWait):
		if f.stop(run) {
			return nil, locales.Err("errLoginCodeTimeout")
		}
		<-run.settled
	}
	return run.result()
}

// Cancel 终止正在进行的登录进程并触发 OnAbort（没有时什么也不做）。
func (f *Flow) Cancel() {
	if f == nil {
		return
	}
	f.mu.Lock()
	run := f.cur
	f.mu.Unlock()
	if run != nil {
		f.stop(run)
	}
}

// stop 在 run 仍是当前登录时结束它（取消、超时、转交失败）：标记为被结束、杀掉登录进程并中止，返回是否由这次结束。
// 登录进程已经自己退出、交给 watch 收尾的不再动。
func (f *Flow) stop(run *loginRun) bool {
	f.mu.Lock()
	wasCur := f.cur == run
	if wasCur {
		f.cur = nil
		run.stopped.Store(true)
	}
	f.mu.Unlock()
	if !wasCur {
		return false
	}
	if run.life != nil {
		run.life.Stop()
	}
	run.kill()
	run.abort()
	return true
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
		settled:    make(chan struct{}),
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
	tryURL := func() {
		if !scanURL || r.urlSent.Load() {
			return
		}
		if r.trySendURL(allBuf.String()) {
			allBuf.Reset()
		}
	}
	for {
		b, err := br.ReadByte()
		if err != nil {
			tryURL()
			if isErr {
				r.recordComplaint(lineBuf.String())
			}
			return
		}
		if scanURL && !r.urlSent.Load() {
			allBuf.WriteByte(b)
		}
		if b == '\n' {
			tryURL()
			if isErr {
				r.recordComplaint(lineBuf.String())
			}
			lineBuf.Reset()
			continue
		}
		lineBuf.WriteByte(b)
		if b == '>' || b == ' ' || b == '\t' || b == '\r' {
			tryURL()
		}
	}
}

func (r *loginRun) trySendURL(text string) bool {
	var u string
	if r.hooks.ExtractURL != nil {
		u = r.hooks.ExtractURL(text)
	} else {
		u = defaultURLPattern.FindString(text)
	}
	u = strings.TrimRight(u, ".,;)>'\"")
	if u == "" {
		return false
	}
	r.urlOnce.Do(func() {
		r.authURL = u
		r.urlSent.Store(true)
		r.url <- u
	})
	return true
}

func (r *loginRun) deliver(ctx context.Context, code string) error {
	if r.hooks.Deliver != nil {
		return r.hooks.Deliver(ctx, r.authURL, code)
	}
	_, err := io.WriteString(r.stdin, code+"\n")
	return err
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
