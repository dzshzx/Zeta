package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log"
	"strings"
	"sync"
	"time"

	"github.com/dzshzx/Zeta/helper/accounts"
)

// 核心的账号与额度：accounts.* 和 quota.* 方法都从 handleAccounts 进（挂在核心上，见 corehandlers.go），方法与参数见 docs/core.md「账号与额度」。
//
// 可以放进 goroutine 并发调用：accounts.* 里改登录状态的要先等开着的 Claude Code 退出（最多约 8 秒），慢；quota.* 只读写家目录下的小文件，快。改登录状态的几个由 accounts 包一个一个来。

// accountsTimeout 是一个账号请求最多做多久。
const accountsTimeout = 2 * time.Minute

// accountsParams 是请求里和 id、method 平级的参数；整行交来也行，多的键不管。
type accountsParams struct {
	// Harness 是目标引擎（claude 或 agy），缺省为 claude。
	Harness string `json:"harness"`
	// Name 是 accounts.switch、accounts.remove 的账号名，accounts.switch、accounts.relay_save、accounts.relay_remove 的中转名。
	Name string `json:"name"`
	// Response 是 quota.usage 的 get_usage 应答（control_response 的 response.response），Info 是 quota.event 的 rate_limit_info。
	Response json.RawMessage `json:"response"`
	Info     json.RawMessage `json:"info"`
	// Code 是 accounts.login_code 交的授权码。
	Code string `json:"code"`
	// BaseURL、Key、Create 是 accounts.relay_save 的中转地址、密钥（修改时空串表示不改）和是不是添加（Name 是中转名）。
	BaseURL string `json:"baseUrl"`
	Key     string `json:"key"`
	Create  bool   `json:"create"`
	// Model 是 accounts.relay_save 的默认模型。
	Model string `json:"model"`
}

// codedError 是带代号的出错：核心回 ok:false 时把代号放进 reply 的 code，客户端按它认出要做什么（比如说清是谁挡着换号）。
type codedError struct {
	code string
	err  error
}

func (e codedError) Error() string { return e.err.Error() }
func (e codedError) Code() string  { return e.code }
func (e codedError) Unwrap() error { return e.err }

type quotaStore interface {
	Get() (*accounts.Snapshot, error)
	Usage([]byte, time.Time) (accounts.Snapshot, bool, error)
	Event([]byte, time.Time) (accounts.Snapshot, bool, error)
}

// quotaBackend 是一种工具的订阅额度（harness.quota）：存在哪、在用的是不是中转、登录还在不在、怎么现问。
type quotaBackend struct {
	harness      string
	store        quotaStore
	currentRelay func() string
	// loginEnded 报告在用的登录已经结束（没有订阅额度可问，见 accounts.LoginEnded）；nil 是不分（agy）。
	loginEnded func() bool
	// loginStamp 认得出在用的登录换没换（accounts.QuotaStore.LoginStamp），起进程时顺便问额度按它算间隔；nil 是不分。
	loginStamp func() string
	fetchUsage func(context.Context) (json.RawMessage, error)
}

// isLoginEnded 是 b.loginEnded 的结果，没有时为假。
func (b quotaBackend) isLoginEnded() bool { return b.loginEnded != nil && b.loginEnded() }

// claudeLoginEnded 报告这台主机在用的 Claude 登录已经结束；读不了凭据时当作没结束：照常读存着的额度，问不到时有出错可看。
func claudeLoginEnded(home string) bool {
	out, _ := accounts.LoginEnded(home)
	return out
}

// handleAccounts 处理一个 accounts.* 或 quota.* 请求（e 是家目录和包，lang 是发请求的客户端的语言），返回放进 reply 的 result。
func handleAccounts(ctx context.Context, e *env, method, lang string, params json.RawMessage) (any, error) {
	var p accountsParams
	if len(params) > 0 {
		if err := json.Unmarshal(params, &p); err != nil {
			return nil, errors.New("bad params: " + err.Error())
		}
	}
	h := harnessFor(p.Harness)
	if strings.HasPrefix(method, "quota.") {
		return handleQuota(ctx, h.quota(e), method, p)
	}
	if !strings.HasPrefix(method, "accounts.") {
		return nil, errors.New("unknown method: " + method)
	}
	ctx, cancel := context.WithTimeout(ctx, accountsTimeout)
	defer cancel()
	return dispatchAccounts(ctx, method, p, h.accounts(e, lang))
}

func dispatchAccounts(ctx context.Context, method string, p accountsParams, h accountHost) (any, error) {
	var (
		result any
		err    error
	)
	switch method {
	case "accounts.list":
		result, err = h.List(ctx)
	case "accounts.switch":
		err = h.Switch(ctx, p.Name)
		result = struct{}{}
	case "accounts.save":
		var name string
		name, err = h.Save(ctx)
		result = map[string]string{"name": name}
	case "accounts.prepare_login":
		var name string
		name, err = h.PrepareLogin(ctx)
		result = map[string]string{"name": name}
	case "accounts.login_start":
		result, err = h.LoginStart(ctx)
	case "accounts.login_code":
		result, err = h.LoginSubmit(ctx, p.Code)
	case "accounts.login_cancel":
		h.LoginCancel()
		result = struct{}{}
	case "accounts.logout":
		err = h.Logout(ctx)
		result = struct{}{}
	case "accounts.remove":
		err = h.Remove(ctx, p.Name)
		result = struct{}{}
	case "accounts.relay_save":
		err = h.SaveRelay(ctx, accounts.RelayInput{Name: p.Name, BaseURL: p.BaseURL, Key: p.Key, Model: p.Model, Create: p.Create})
		result = struct{}{}
	case "accounts.relay_remove":
		err = h.RemoveRelay(ctx, p.Name)
		result = struct{}{}
	case "accounts.relay_models":
		var models []accounts.RelayModel
		models, err = h.RelayModels(ctx, accounts.ModelsQuery{Name: p.Name, BaseURL: p.BaseURL, Key: p.Key})
		result = map[string]any{"models": models}
	default:
		return nil, errors.New("unknown method: " + method)
	}
	if err != nil {
		return nil, accountsError(err)
	}
	return result, nil
}

// accountsError 给认得出的出错加上代号。
func accountsError(err error) error {
	var busy *accounts.BusyError
	switch {
	case errors.As(err, &busy):
		return codedError{"busy", err}
	case errors.Is(err, accounts.ErrMissing):
		return codedError{"no_account", err}
	}
	return err
}

// handleQuota 处理 quota.get、quota.usage、quota.event。quota.usage 没带应答时核心自己问一次（fetchUsage：单起一个 Claude Code，
// 或查 agy）。在用中转（非账号目标）时没有订阅额度：不读、不存，snapshot 为 null，
// relay 是那个中转的名字（客户端据它说「正在用中转」，不显示额度）；在用账号时 relay 为空。在用的登录已经结束（Claude Code
// 把续期令牌清空了）时同样不读、不问、不存（它这时答的「这种登录没有订阅额度」不算数），snapshot 为 null、loginEnded 为真，
// 客户端只说「登录已失效」。
func handleQuota(ctx context.Context, b quotaBackend, method string, p accountsParams) (any, error) {
	now := time.Now()
	if relay := b.currentRelay(); relay != "" {
		return noQuotaReply(b.harness, method, relay, false)
	}
	if b.isLoginEnded() {
		return noQuotaReply(b.harness, method, "", true)
	}
	switch method {
	case "quota.get":
		snap, err := b.store.Get()
		return map[string]any{"harness": b.harness, "snapshot": snap, "relay": "", "loginEnded": false}, err
	case "quota.usage":
		raw := p.Response
		trimmed := bytes.TrimSpace(raw)
		if (len(trimmed) == 0 || string(trimmed) == "null") && b.fetchUsage != nil {
			beforeStamp := ""
			if b.loginStamp != nil {
				beforeStamp = b.loginStamp()
			}
			var err error
			raw, err = b.fetchUsage(ctx)
			if err != nil {
				return nil, err
			}
			// 查询耗时期间若发生切号或登出，不把旧账号结果写入新账号缓存
			if b.loginStamp != nil && beforeStamp != "" && b.loginStamp() != beforeStamp {
				snap, err := b.store.Get()
				return map[string]any{"harness": b.harness, "snapshot": snap, "fresh": false}, err
			}
			if len(bytes.TrimSpace(raw)) == 0 { // 没有可问的：答存着的
				snap, err := b.store.Get()
				return map[string]any{"harness": b.harness, "snapshot": snap, "fresh": false}, err
			}
		}
		snap, fresh, err := b.store.Usage(raw, now)
		if err != nil {
			return nil, err
		}
		return map[string]any{"harness": b.harness, "snapshot": snap, "fresh": fresh}, nil
	case "quota.event":
		snap, changed, err := b.store.Event(p.Info, now)
		if err != nil {
			return nil, err
		}
		return map[string]any{"harness": b.harness, "snapshot": snap, "changed": changed}, nil
	}
	return nil, errors.New("unknown method: " + method)
}

// noQuotaReply 是没有订阅额度时的结果：在用中转 relay，或在用的登录已经结束（loginEnded）。
func noQuotaReply(harness, method, relay string, loginEnded bool) (any, error) {
	out := map[string]any{"harness": harness, "snapshot": nil, "relay": relay, "loginEnded": loginEnded}
	switch method {
	case "quota.get":
	case "quota.usage":
		out["fresh"] = false
	case "quota.event":
		out["changed"] = false
	default:
		return nil, errors.New("unknown method: " + method)
	}
	return out, nil
}

// autoQuotaEvery 是起对话进程时顺便问额度的最短间隔，这台主机上的对话共用：Claude Code 取额度的接口会限流。只对同一份
// 登录算：登录换了（quotaBackend.loginStamp 变了）以后起的头一个进程照问。
const autoQuotaEvery = 5 * time.Minute

// quotaSink 是对话交来的额度的去处（conv.Harness.Quota，一种工具一个）：输出里的 rate_limit_event、起进程时顺便问的 get_usage，
// 和客户端经 quota.event、quota.usage 交来的一样存进额度存储，quota.get 读到的就是它们。
type quotaSink struct {
	backend   quotaBackend
	logPrefix string
	now       func() time.Time
	changed   func() // 存了以后调（推给订阅的客户端，见 quotaWatch）；可以是 nil

	mu        sync.Mutex
	lastAsked time.Time // 上次起进程时顺便问的时刻
	askedAs   string    // 那次问的是哪份登录（quotaBackend.loginStamp）
}

// newQuotaSink 是额度 b 的去处（一种工具一个，几个对话共用）。
func newQuotaSink(b quotaBackend, changed func()) *quotaSink {
	return &quotaSink{backend: b, logPrefix: "存额度（" + b.harness + "）", now: time.Now, changed: changed}
}

func (q *quotaSink) stored() {
	if q.changed != nil {
		q.changed()
	}
}

// Subscribed 是这台主机有订阅额度可问：在用订阅账号（不是中转），登录也没结束。只有这时才问、才存额度。
func (q *quotaSink) Subscribed() bool {
	return q.backend.currentRelay() == "" && !q.backend.isLoginEnded()
}

func (q *quotaSink) RateLimit(info json.RawMessage) {
	if !q.Subscribed() {
		return
	}
	if _, changed, err := q.backend.store.Event(info, q.now()); err != nil {
		log.Print(q.logPrefix+"（rate_limit_event）：", err)
	} else if changed {
		q.stored()
	}
}

func (q *quotaSink) ClaimQuery() bool {
	if !q.Subscribed() {
		return false
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	stamp := ""
	if q.backend.loginStamp != nil {
		stamp = q.backend.loginStamp()
	}
	now := q.now()
	if !q.lastAsked.IsZero() && now.Sub(q.lastAsked) < autoQuotaEvery && stamp == q.askedAs {
		return false
	}
	q.lastAsked, q.askedAs = now, stamp
	return true
}

// QueryDropped：问了的那次没等到应答（进程先结束了），不算问过，下一个起来的进程照问。
func (q *quotaSink) QueryDropped() {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.lastAsked = time.Time{}
}

func (q *quotaSink) Usage(response json.RawMessage) {
	if !q.Subscribed() {
		return
	}
	if _, _, err := q.backend.store.Usage(response, q.now()); err != nil {
		log.Print(q.logPrefix+"（get_usage）：", err)
	} else {
		q.stored()
	}
}
