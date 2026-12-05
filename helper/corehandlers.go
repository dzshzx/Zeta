package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"runtime/debug"
	"sync"
	"time"

	"github.com/dzshzx/Zeta/helper/claudecfg"
	"github.com/dzshzx/Zeta/helper/core"
	"github.com/dzshzx/Zeta/helper/locales"
)

// 核心上挂的处理器：按方法前缀分发（core.Mux）。serve 只转发，所有方法的逻辑都在这里，几个客户端共用一份。

// watchOptions 是会话列表订阅的节奏。
type watchOptions struct {
	debounce time.Duration // 会话目录变了以后等这么久再重读，其间的变化合成一次
	poll     time.Duration // 盯不了目录（inotify 用不了）、或要盯的目录还没有时，隔这么久重读一次
}

var defaultWatchOptions = watchOptions{debounce: 2 * time.Second, poll: 10 * time.Second}

// coreHandler 是核心上挂的处理器。只在这个进程拿到核心的锁以后才建（建的时候会接回托管进程）。
func coreHandler(e *env) core.Handler { return newCoreHandler(e, defaultWatchOptions) }

func newCoreHandler(e *env, watch watchOptions) core.Handler {
	var m core.Mux
	quota := newQuotaWatch(e)
	convs := newConversations(e, quota)
	m.Handle("conv.", convs)
	// 会话列表的订阅在请求的顺序里做。同一个处理器挂了两个前缀，断开时 Gone 来两次，第二次已经没有它的订阅，什么也不做
	sessions := &sessionsHandler{e: e, opts: watch, watches: map[*core.Client]*sessionWatch{}}
	m.Handle("sessions.watch", sessions)
	m.Handle("sessions.unwatch", sessions)
	m.Handle("sessions.search", newSessionSearches(e))
	// 别的 sessions.* 是侧栏对会话的操作，见 sessionmethods.go
	m.HandleAsync("sessions.", sessionOps{e: e, convs: convs.m, lists: sessions})
	m.HandleAsync("sessions.end_elsewhere", endElsewhereHandler{e}) // 见 endelsewhere.go
	// 存储页、文件浏览、按路径取图片、主机负载：做完就答，见 oneshots.go
	ops := oneShotHandler{e}
	m.HandleAsync("storage.", ops)
	m.HandleAsync("files.", ops)
	m.HandleAsync("images.", ops)
	m.HandleAsync("system.", ops) // 输入栏上的负载标识，见 cpu.go
	m.HandleAsync("diag.", ops)   // 诊断页读的日志，见 diag.go
	// 改登录状态的要先等进程退出，慢：各在自己的 goroutine 里做，不挡同一个客户端后面的请求
	accounts := accountsHandler{e: e, quota: quota}
	m.HandleAsync("accounts.", accounts)
	m.HandleAsync("quota.", accounts)
	// 标「慢」的几个要跑 claude、连 MCP 服务器，十几秒到一分钟
	m.HandleAsync("config.", configHandler{newConfigStore(e.home)})
	return &m
}

// sessionsHandler 管会话列表的订阅：sessions.watch 先推一行整份的 zeta_sessions（full 为真），之后会话目录有变化时只推变了的几项
// （见 sessionWatch）；再发一次就再给一份整份的。sessions.unwatch 退订，客户端断开时也退订。
type sessionsHandler struct {
	e    *env
	opts watchOptions

	mu      sync.Mutex
	watches map[*core.Client]*sessionWatch
}

func (h *sessionsHandler) Request(c *core.Client, r core.Request) (any, error) {
	switch r.Method {
	case "sessions.unwatch":
		h.Gone(c)
		return nil, nil
	case "sessions.watch":
	default:
		return nil, errors.New("unknown method: " + r.Method)
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if w := h.watches[c]; w != nil {
		w.resend()
		return nil, nil
	}
	h.watches[c] = startSessionWatch(h.e, h.opts, c.Send)
	return nil, nil
}

func (h *sessionsHandler) Gone(c *core.Client) {
	h.mu.Lock()
	w := h.watches[c]
	delete(h.watches, c)
	h.mu.Unlock()
	if w != nil {
		w.close()
	}
}

// Idle：订阅不让核心留着，有客户端连着时核心本来就不退。
func (h *sessionsHandler) Idle() bool { return true }

// push 让各订阅者马上推 ids 这几项，不管变没变（sessionWatch.force）：侧栏的写操作写完以后调。
func (h *sessionsHandler) push(ids ...string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, w := range h.watches {
		w.force(ids)
	}
}

// accountsHandler 做 accounts.* 和 quota.*（见 docs/core.md「账号与额度」、accounts.go）。
// quota.watch 在这里订阅；存了额度、换了号以后告诉 quota，由它推给订阅的客户端。
type accountsHandler struct {
	e     *env
	quota *quotaWatch
	// handle 做 quota.watch 以外的请求，nil 时是 handleAccounts；测试换成别的。
	handle func(ctx context.Context, e *env, method, lang string, params json.RawMessage) (any, error)
}

// Request 自行兜住处理中的 panic 以返回本地化错误 errAccountsInternal（HandleAsync 已统一做 panic 隔离）。
func (h accountsHandler) Request(c *core.Client, r core.Request) (result any, err error) {
	defer func() {
		if p := recover(); p != nil {
			log.Printf("%s panic: %v\n%s", r.Method, p, debug.Stack())
			result, err = nil, locales.Err("errAccountsInternal", "detail", fmt.Sprint(p))
		}
	}()
	var hdr struct {
		Watch   *bool  `json:"watch"`
		Harness string `json:"harness"`
	}
	_ = json.Unmarshal(r.Raw, &hdr)
	if r.Method == "quota.watch" {
		// 不带 watch 时是订阅，同 conv.activity
		h.quota.watchFor(c, hdr.Harness, hdr.Watch == nil || *hdr.Watch)
		return nil, nil
	}
	handle := h.handle
	if handle == nil {
		handle = handleAccounts
	}
	v, err := handle(context.Background(), h.e, r.Method, c.Lang(), r.Raw)
	if err == nil && changesQuota[r.Method] {
		h.quota.changedFor(hdr.Harness)
	}
	return v, err
}

// changesQuota 是做完以后在用账号的额度可能变了的方法：存了新的数，或换了在用的号。
var changesQuota = map[string]bool{
	"quota.usage": true, "quota.event": true,
	"accounts.switch": true, "accounts.prepare_login": true, "accounts.save": true, "accounts.remove": true,
	"accounts.login_start": true, "accounts.login_code": true, "accounts.login_cancel": true,
	"accounts.logout": true, "accounts.relay_save": true,
}

func (h accountsHandler) Gone(c *core.Client) { h.quota.gone(c) }

// Drain：核心退出、换核心前关上改登录状态的闸门，等手上的换号做完（见 accounts.Gate）。
func (h accountsHandler) Drain() { h.e.accountGate.Close() }

// Idle：有登录在等授权码时不算闲着，核心不因闲置退出、丢下它。
func (h accountsHandler) Idle() bool {
	if h.e == nil {
		return true
	}
	for _, item := range harnesses {
		if item.accounts(h.e, "").LoginActive() {
			return false
		}
	}
	return true
}

// configHandler 做 config.*：读写这台主机上 Claude Code 自己的配置（见 docs/core.md「Claude Code 配置」、config.go）。
type configHandler struct{ store *claudecfg.Store }

func (h configHandler) Request(c *core.Client, r core.Request) (any, error) {
	// 工具权限页的说明这类 Zeta 自己写的字只回给这个客户端，按它的语言写
	return handleConfigAt(context.Background(), h.store.In(c.Lang()), r.Method, r.Raw)
}

func (configHandler) Gone(*core.Client) {}
func (configHandler) Idle() bool        { return true }
