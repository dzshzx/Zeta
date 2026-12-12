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

	"github.com/dzshzx/Zeta/helper/bridgekit"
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
	// FinishWait 是收尾时保存新账号（Hooks.Finish）最多用的时间，同核心账号请求的时限。
	FinishWait = 2 * time.Minute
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
	// starting 让 Start 一个接一个做：后到的先结束前一个再开始，免得两个登录都拿到网址、前一个没人管。
	starting sync.Mutex
	mu       sync.Mutex
	cur      *loginRun
	// last 是拿到授权网址的最近一次登录（结束后仍留着）：Cancel 等它收尾做完；
	// 用户在登录已经自己完成后才贴回授权码时按它的结果答。
	last *loginRun
	// saved 是最近一次收尾记下了新号的登录。
	saved Saved
	// onSaved 在登录收尾记下新号后调用（见 OnSaved）。
	onSaved func(Saved)
	// onAborted 在登录中止、OnAbort 做完后调用（见 OnAborted）。
	onAborted func()
}

// Saved 是一次收尾记下了新号的登录：ID 是 Start 结果里的 id，Name 是记下的账号名，Before 是开始登录时
// 调用方经 WithBefore 交来的登录前在用的号（不推给客户端）。ID 为空时表示还没有过。
type Saved struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Before string `json:"-"`
}

// loginIDs 给登录编号（Start 结果里的 id）：整个进程共用一个序号、带本进程的随机段，各工具的登录、核心重启前后都不重号。
var loginIDs bridgekit.IDSource

type beforeKey struct{}

// WithBefore 把「读现在在用的号」放进 Start 的 ctx：Start 结束上一个登录（上一个登录存档前的号已恢复）之后、
// Prepare 之前调它，得到的号在收尾记下新号时随 Saved.Before 交给 OnSaved。
// 从放进去到 Flow.Start 之间的各层都要原样转交 ctx（不换成 context.Background 之类），否则 Before 为空。
func WithBefore(ctx context.Context, current func() string) context.Context {
	return context.WithValue(ctx, beforeKey{}, current)
}

// OnSaved 设置登录收尾记下新号后要做的事（记切换日志、推送账号变化等），在收尾的 goroutine 里、
// 答复贴码之前同步调用，耗时的事要自己放到后台。不论登录是用户贴回授权码完成的，还是登录命令自己完成的，
// 都会调到。只有一个回调位，再设会换掉上一个。
func (f *Flow) OnSaved(fn func(Saved)) {
	if f == nil {
		return
	}
	f.mu.Lock()
	f.onSaved = fn
	f.mu.Unlock()
}

// OnAborted 设置登录中止（OnAbort 恢复了登录前的号）之后要做的事（推送账号变化等），在中止的那个 goroutine 里
// 同步调用，耗时的事要自己放到后台。不论中止是取消、超时、贴错码、登录命令自己失败退出还是保存失败引起的，都会调到。
// 只有一个回调位，再设会换掉上一个。
func (f *Flow) OnAborted(fn func()) {
	if f == nil {
		return
	}
	f.mu.Lock()
	f.onAborted = fn
	f.mu.Unlock()
}

// Aborted 告诉 Flow 调用方在它之外中止了一次登录、已恢复登录前的号（如 Codex 用 API Key 登录失败），照常调 OnAborted。
func (f *Flow) Aborted() {
	if f == nil {
		return
	}
	f.mu.Lock()
	onAborted := f.onAborted
	f.mu.Unlock()
	if onAborted != nil {
		onAborted()
	}
}

// LastSaved 返回最近一次收尾记下了新号的登录；还没有过时 ID 为空。
func (f *Flow) LastSaved() Saved {
	if f == nil {
		return Saved{}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.saved
}

type loginRun struct {
	id         string // 拿到授权网址时编的号
	before     string // 开始登录时调用方交来的登录前在用的号（WithBefore）
	name       string
	hooks      Hooks
	timeouts   Timeouts
	cmd        *exec.Cmd
	stdin      io.WriteCloser
	output     [2]io.ReadCloser
	url        chan string
	authURL    string // 发进 url 之前写入，读取方都在从 url 收到之后
	urlOnce    sync.Once
	urlSent    atomic.Bool
	complaints chan string
	done       chan struct{}
	life       *time.Timer
	abortOnce  sync.Once
	settled    chan struct{} // 收尾做完后关闭，之后 saved、err 可读
	saved      string
	err        error
	answered   atomic.Bool // 收尾的结果已答给一次贴码，之后再贴码说没有在等的登录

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

// Start 取消上一个登录并等它收尾做完、执行 Prepare 并启动登录进程等待授权网址，返回 {url, name, id}：
// id 是这次登录的编号，收尾记下新号后 LastSaved 报的就是它。
func (f *Flow) Start(ctx context.Context, hooks Hooks, timeouts Timeouts) (map[string]string, error) {
	f.starting.Lock()
	defer f.starting.Unlock()
	f.takeOver()
	// 排队等锁、等上一个登录收尾可能耗掉整个请求时限；请求已经结束就不再存档账号、起登录进程。
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	before := ""
	if current, ok := ctx.Value(beforeKey{}).(func() string); ok && current != nil {
		before = current()
	}
	timeouts = timeouts.withDefaults()
	name, err := hooks.Prepare(ctx)
	if err != nil {
		return nil, err
	}
	onAbort := hooks.OnAbort
	hooks.OnAbort = func() {
		if onAbort != nil {
			onAbort()
		}
		f.Aborted()
	}
	if err := ctx.Err(); err != nil {
		hooks.OnAbort()
		return nil, err
	}
	run, err := startRun(name, hooks, timeouts)
	if err != nil {
		hooks.OnAbort()
		return nil, err
	}
	u, err := run.waitURL(ctx)
	if err != nil {
		run.abort()
		return nil, err
	}
	f.mu.Lock()
	run.id = loginIDs.Next("")
	run.before = before
	f.cur, f.last = run, run
	run.life = time.AfterFunc(timeouts.Life, func() { f.stop(run) })
	f.mu.Unlock()
	go f.watch(run)
	return map[string]string{"url": u, "name": name, "id": run.id}, nil
}

// waitURL 等登录进程给出授权网址；进程没给就退出了，或等过 URLWait（这时杀掉它）时返回错误。
func (r *loginRun) waitURL(ctx context.Context) (string, error) {
	select {
	case u, ok := <-r.url:
		return r.urlResult(u, ok)
	case <-ctx.Done():
		r.kill()
		<-r.done
		return "", ctx.Err()
	case <-time.After(r.timeouts.URLWait):
		return r.urlAtDeadline()
	}
}

func (r *loginRun) urlResult(u string, ok bool) (string, error) {
	if !ok {
		return "", r.failure(locales.Err("errLoginNoURL"))
	}
	return u, nil
}

// 超时和网址可同时就绪。已发出的网址优先，没有才中止并等读取协程退出。
func (r *loginRun) urlAtDeadline() (string, error) {
	select {
	case u, ok := <-r.url:
		return r.urlResult(u, ok)
	default:
		r.kill()
		<-r.done
		return "", locales.Err("errLoginURLTimeout")
	}
}

// watch 等登录进程退出后收尾：进程以 0 退出就调 Finish 保存新账号（最多 FinishWait），否则中止。
// 不论是用户贴回授权码后退出，还是浏览器把回调直接送到登录进程、进程自己完成登录退出，都走这里。
// run 已不是当前登录说明它是被 stop 结束的（取消、超时、转交失败）。
func (f *Flow) watch(run *loginRun) {
	<-run.done
	stopped := !f.take(run)
	run.life.Stop()
	defer close(run.settled)
	switch {
	case stopped:
		run.err = Problem{CodeNoLogin, locales.Err("errLoginEnded")}
	case run.cmd.ProcessState == nil || run.cmd.ProcessState.ExitCode() != 0:
		run.err = run.failure(locales.Err("errLoginFailed"))
	case run.hooks.Finish != nil:
		ctx, cancel := context.WithTimeout(context.Background(), FinishWait)
		run.saved, run.err = run.hooks.Finish(ctx, run.name)
		cancel()
	default:
		run.saved = run.name
	}
	if run.err != nil {
		run.abort()
		return
	}
	f.record(Saved{ID: run.id, Name: run.saved, Before: run.before})
}

// Record 记下一次不经 Start 完成的登录（如 Codex 用 API Key 登录）：编一个号，同收尾一样更新 LastSaved、调 OnSaved，
// 让所有登录都从同一个出口记切换日志、通知客户端。before 是登录前在用的号。
func (f *Flow) Record(name, before string) {
	if f != nil && name != "" {
		f.record(Saved{ID: loginIDs.Next(""), Name: name, Before: before})
	}
}

func (f *Flow) record(saved Saved) {
	f.mu.Lock()
	f.saved = saved
	onSaved := f.onSaved
	f.mu.Unlock()
	if onSaved != nil {
		onSaved(saved)
	}
}

// Submit 把授权码交给等待中的登录进程（默认写入标准输入，见 Hooks.Deliver），等登录进程退出、收尾做完后返回 {name}。
// 登录进程已经自己完成了登录时直接答那次的结果。每次登录的结果只答一次。
func (f *Flow) Submit(ctx context.Context, code string) (map[string]string, error) {
	f.mu.Lock()
	run, last := f.cur, f.last
	f.mu.Unlock()
	if run == nil {
		if last == nil {
			return nil, Problem{CodeNoLogin, locales.Err("errLoginEnded")}
		}
		return last.result(ctx)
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
		// 转交失败可能是登录进程刚自己完成登录退出了（回调服务已关）：它退出了就等收尾、答收尾的结果。
		if run.exitsWithin(run.timeouts.ComplaintSettle) {
			return run.result(ctx)
		}
		f.stop(run)
		return nil, Problem{CodeNoLogin, locales.Err("errLoginExited")}
	}
	return f.waitResult(ctx, run)
}

// result 等收尾做完后答它的结果（成功时是保存的账号名）；已经答过一次的说没有在等的登录。
// ctx 先到期时不算答过，之后再贴码还能拿到。
func (r *loginRun) result(ctx context.Context) (map[string]string, error) {
	select {
	case <-r.settled:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if !r.answered.CompareAndSwap(false, true) {
		return nil, Problem{CodeNoLogin, locales.Err("errLoginEnded")}
	}
	if r.err != nil {
		return nil, r.err
	}
	return map[string]string{"name": r.saved}, nil
}

// exitsWithin 判断登录进程是否在 d 之内退出。只看进程是否退出，不看收尾（Finish）要多久。
func (r *loginRun) exitsWithin(d time.Duration) bool {
	select {
	case <-r.done:
		return true
	case <-time.After(d):
		return false
	}
}

func (f *Flow) waitResult(ctx context.Context, run *loginRun) (map[string]string, error) {
	select {
	case <-run.done:
	case line := <-run.complaints:
		// 授权码不对时进程也可能先写 stderr 再立刻退出：稍等片刻，还活着才表示在等改过的码。
		if !run.exitsWithin(run.timeouts.ComplaintSettle) {
			return nil, Problem{CodeIncomplete, run.explain(line)}
		}
	case <-time.After(run.timeouts.CodeWait):
		if f.stop(run) {
			return nil, locales.Err("errLoginCodeTimeout")
		}
	case <-ctx.Done():
		// 请求先到期：登录接着等，进程自己完成或之后再贴码时照常收尾。
		return nil, ctx.Err()
	}
	return run.result(ctx)
}

// Exclusive 在 Flow 之外做一次登录（如 Codex 用 API Key 登录）：和 Start 排同一个队，先结束上一个登录并等它收尾，
// 再跑 fn，免得与别的登录交错改同一份账号状态。fn 记下新号后自己调 Record。
func (f *Flow) Exclusive(fn func()) {
	f.starting.Lock()
	defer f.starting.Unlock()
	f.takeOver()
	fn()
}

// takeOver 结束上一个登录并等它收尾做完，忘掉它的结果（之后贴码不再按它答）。调用方持有 starting。
func (f *Flow) takeOver() {
	f.Cancel()
	f.mu.Lock()
	f.last = nil
	f.mu.Unlock()
}

// Cancel 终止正在进行的登录进程并触发 OnAbort，再等最近一次登录收尾做完才返回（含自己完成登录、
// 正在保存新账号的），免得之后的 Prepare 与它的 Finish、OnAbort 交错改同一份账号状态。没有时什么也不做。
func (f *Flow) Cancel() {
	if f == nil {
		return
	}
	f.Stop()
	f.mu.Lock()
	last := f.last
	f.mu.Unlock()
	if last != nil {
		<-last.settled
	}
}

// Stop 终止正在进行的登录进程并触发 OnAbort，不等收尾做完就返回（「取消登录」请求用）；
// 进程已经自己退出、正在保存新账号的不受影响。没有时什么也不做。
func (f *Flow) Stop() {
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

// stop 在 run 仍是当前登录时结束它（取消、超时、转交失败）：杀掉登录进程并中止，返回是否由这次结束。
// 登录进程已经自己退出、交给 watch 收尾的不再动；计时器由 watch 在进程退出后停掉。
func (f *Flow) stop(run *loginRun) bool {
	if !f.take(run) {
		return false
	}
	run.kill()
	run.abort()
	return true
}

// take 在 run 仍是当前登录时把它取下，返回是否取下；watch 与 stop 谁先取下谁负责收尾或中止。
func (f *Flow) take(run *loginRun) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.cur != run {
		return false
	}
	f.cur = nil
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
		output:     [2]io.ReadCloser{stdout, stderr},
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
		// 两条输出流都读完才关闭。先发出的网址一定排在关闭之前。
		close(run.url)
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
	// 子进程的后代也可能继承输出管道，不能靠它们关闭写端来结束读取。
	for _, stream := range r.output {
		if stream != nil {
			_ = stream.Close()
		}
	}
}
