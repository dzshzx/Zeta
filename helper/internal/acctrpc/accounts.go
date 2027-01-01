package acctrpc

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"runtime/debug"
	"strings"
	"sync"
	"time"

	"github.com/dzshzx/Zeta/helper/accounts"
	"github.com/dzshzx/Zeta/helper/bridgeproto"
	"github.com/dzshzx/Zeta/helper/clilogin"
	"github.com/dzshzx/Zeta/helper/core"
	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/dzshzx/Zeta/helper/locales"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

const accountsTimeout = 2 * time.Minute

// Host 是一种工具在这台主机上的账号操作接口（accounts.* 方法）。
type Host interface {
	List(context.Context) (accounts.State, error)
	Switch(context.Context, string) error
	Save(context.Context) (string, error)
	PrepareLogin(context.Context) (string, error)
	Remove(context.Context, string) error
	SaveRelay(context.Context, accounts.RelayInput) error
	RemoveRelay(context.Context, string) error
	RelayModels(context.Context, accounts.ModelsQuery) ([]accounts.RelayModel, error)
	LoginStart(context.Context) (any, error)
	LoginSubmit(ctx context.Context, code string) (any, error)
	LoginCancel()
	LoginActive() bool
	Logout(context.Context) error
}

// QuotaStore 是额度存储接口。
type QuotaStore interface {
	Get() (*accounts.Snapshot, error)
	Usage(accounts.Snapshot, time.Time) (accounts.Snapshot, bool, error)
	Event(accounts.RateLimitUpdate, time.Time) (accounts.Snapshot, bool, error)
}

// StampedQuotaStore 是带登录指纹的额度存储。
type StampedQuotaStore interface {
	QuotaStore
	LoginStamp() string
}

// QuotaBackend 是一种工具的订阅额度后端。
type QuotaBackend struct {
	Harness            string
	Store              QuotaStore
	CurrentRelay       func() string
	LoginEnded         func() bool
	LoginStamp         func() string
	ConsumeResetCredit func(context.Context, string) (string, error)
	FetchUsage         func(context.Context) (*accounts.Snapshot, error)
}

// NewQuotaBackend 构造带登录指纹检查的额度后端。
func NewQuotaBackend(
	harnessName string,
	store StampedQuotaStore,
	currentRelay func() string,
	loginEnded func() bool,
	query func(context.Context) (accounts.Snapshot, error),
) QuotaBackend {
	return QuotaBackend{
		Harness:      harnessName,
		Store:        store,
		CurrentRelay: currentRelay,
		LoginEnded:   loginEnded,
		LoginStamp:   store.LoginStamp,
		FetchUsage: func(ctx context.Context) (*accounts.Snapshot, error) {
			if store.LoginStamp() == "" {
				return nil, nil
			}
			snap, err := query(ctx)
			if err != nil {
				return nil, err
			}
			return &snap, nil
		},
	}
}

func (b QuotaBackend) isLoginEnded() bool { return b.LoginEnded != nil && b.LoginEnded() }

// Resolver 按引擎名解析账号主机、额度后端与登录活跃态。
type Resolver struct {
	Home           string
	Accounts       func(harness, lang string) Host
	Quota          func(harness string) QuotaBackend
	AnyLoginActive func() bool
	Gate           *accounts.Gate
}

type accountsParams struct {
	Harness  string          `json:"harness"`
	Name     string          `json:"name"`
	Response json.RawMessage `json:"response"`
	Info     json.RawMessage `json:"info"`
	Code     string          `json:"code"`
	BaseURL  string          `json:"baseUrl"`
	Key      string          `json:"key"`
	Create   bool            `json:"create"`
	Model    string          `json:"model"`
}

// Handle 处理一个 accounts.* 或 quota.* 请求。
func Handle(ctx context.Context, r Resolver, method, lang string, params json.RawMessage) (any, error) {
	var p accountsParams
	if len(params) > 0 {
		if err := json.Unmarshal(params, &p); err != nil {
			return nil, errors.New("bad params: " + err.Error())
		}
	}
	harness, err := sessionproto.ParseHarness(p.Harness)
	if err != nil {
		return nil, err
	}
	p.Harness = harness
	if method == "quota.consumeResetCredit" {
		b := r.Quota(p.Harness)
		if b.ConsumeResetCredit == nil || p.Key == "" || b.CurrentRelay() != "" || b.isLoginEnded() {
			return nil, locales.Err("errNoSubscription")
		}
		// 写操作不随单客户端断连中途打断，仅在 Gate.Close() 时以 accounts.ErrClosing 取消。
		ctx, leave, err := r.Gate.Enter(context.WithoutCancel(ctx))
		if err != nil {
			return nil, err
		}
		defer leave()
		return b.ConsumeResetCredit(ctx, p.Key)
	}
	if strings.HasPrefix(method, "quota.") {
		b := r.Quota(p.Harness)
		if b.Store == nil {
			return nil, sessionproto.ErrUnsupportedHarness
		}
		return HandleQuota(ctx, b, method, p.Response, p.Info)
	}
	if !strings.HasPrefix(method, "accounts.") {
		return nil, errors.New("unknown method: " + method)
	}
	h := r.Accounts(p.Harness, lang)
	if h == nil {
		return nil, sessionproto.ErrUnsupportedHarness
	}
	baseCtx := ctx
	// 会进入 accounts.Gate 的写操作仅由 Gate.Close()（accounts.ErrClosing）与 accountsTimeout 约束，
	// 避免单客户端断连中途打断凭据写入后的 AfterAuthChanged，也避免 async.Drain() 的 a.stop() 覆盖 ErrClosing。
	if isGatedAccountWrite(method) {
		baseCtx = context.WithoutCancel(ctx)
	}
	ctx, cancel := context.WithTimeout(baseCtx, accountsTimeout)
	defer cancel()
	return dispatchAccounts(ctx, r.Home, method, p, h)
}

func isGatedAccountWrite(method string) bool {
	switch method {
	case "accounts.switch", "accounts.save", "accounts.prepare_login", "accounts.remove",
		"accounts.logout", "accounts.relay_save", "accounts.relay_remove":
		return true
	}
	return false
}

func dispatchAccounts(ctx context.Context, home, method string, p accountsParams, h Host) (any, error) {
	var (
		result     any
		err        error
		beforeName string
	)
	if home != "" {
		switch method {
		case "accounts.switch", "accounts.save":
			beforeName, _, _ = CurrentAccount(home, p.Harness)
		}
	}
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
		result, err = h.LoginStart(clilogin.WithBefore(ctx, func() string {
			if home == "" {
				return ""
			}
			name, _, _ := CurrentAccount(home, p.Harness)
			return name
		}))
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
	if home != "" {
		recordAccountRPC(home, method, p, result, beforeName)
	}
	return result, nil
}

// RecordLoginSaved 在登录收尾记下新号 name 后记一条 login 切换日志，before 是开始这次登录前在用的号。
// 不论登录是用户贴回授权码完成的，还是登录命令自己完成的，都由登录状态机的收尾回调调到这里（harness.WatchLogins）。
func RecordLoginSaved(home, harness, name, before string) {
	if home != "" && name != "" {
		recordSwitchLogged(home, harness, name, before, "login")
	}
}

func recordSwitchLogged(home, harness, target, before, action string) {
	if err := RecordSwitch(home, harness, target, before, action, time.Now()); err != nil {
		log.Printf("记录账号切换日志失败（%s/%s）：%v", harness, action, err)
	}
}

func recordAccountRPC(home, method string, p accountsParams, result any, beforeName string) {
	var action, target string
	switch method {
	case "accounts.switch":
		action, target = "switch", p.Name
	case "accounts.save":
		if m, ok := result.(map[string]string); ok && m["name"] != "" {
			action, target = "save", m["name"]
		}
	}
	if action == "" {
		return
	}
	recordSwitchLogged(home, p.Harness, target, beforeName, action)
}

func accountsError(err error) error {
	var busy *accounts.BusyError
	switch {
	case errors.As(err, &busy):
		return fsutil.NewCodedError("busy", err)
	case errors.Is(err, accounts.ErrMissing):
		return fsutil.NewCodedError("no_account", err)
	}
	return err
}

// HandleQuota 处理 quota.get、quota.usage、quota.event。
func HandleQuota(ctx context.Context, b QuotaBackend, method string, response, info json.RawMessage) (any, error) {
	now := time.Now()
	if relay := b.CurrentRelay(); relay != "" {
		return noQuotaReply(b.Harness, method, relay, false)
	}
	if b.isLoginEnded() {
		return noQuotaReply(b.Harness, method, "", true)
	}
	switch method {
	case "quota.get":
		snap, err := b.Store.Get()
		return map[string]any{"harness": b.Harness, "snapshot": snap, "relay": "", "loginEnded": false}, err
	case "quota.usage":
		var parsed accounts.Snapshot
		trimmed := bytes.TrimSpace(response)
		if len(trimmed) == 0 || string(trimmed) == "null" {
			if b.FetchUsage == nil {
				return nil, accounts.ErrNotUsage
			}
			beforeStamp := ""
			if b.LoginStamp != nil {
				beforeStamp = b.LoginStamp()
			}
			fetched, err := b.FetchUsage(ctx)
			if err != nil {
				if relay := b.CurrentRelay(); relay != "" {
					return noQuotaReply(b.Harness, method, relay, false)
				}
				if b.isLoginEnded() {
					return noQuotaReply(b.Harness, method, "", true)
				}
				return nil, err
			}
			if b.LoginStamp != nil && beforeStamp != "" && b.LoginStamp() != beforeStamp {
				snap, err := b.Store.Get()
				return map[string]any{"harness": b.Harness, "snapshot": snap, "fresh": false}, err
			}
			if fetched == nil {
				snap, err := b.Store.Get()
				return map[string]any{"harness": b.Harness, "snapshot": snap, "fresh": false}, err
			}
			parsed = *fetched
		} else {
			var err error
			parsed, err = accounts.UnmarshalSnapshot(trimmed)
			if err != nil {
				return nil, err
			}
		}
		snap, fresh, err := b.Store.Usage(parsed, now)
		if err != nil {
			return nil, err
		}
		return map[string]any{"harness": b.Harness, "snapshot": snap, "fresh": fresh}, nil
	case "quota.event":
		update, err := accounts.UnmarshalRateLimitUpdate(info)
		if err != nil {
			return nil, err
		}
		snap, changed, err := b.Store.Event(update, now)
		if err != nil {
			return nil, err
		}
		return map[string]any{"harness": b.Harness, "snapshot": snap, "changed": changed}, nil
	}
	return nil, errors.New("unknown method: " + method)
}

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

const AutoQuotaEvery = 5 * time.Minute

// QuotaSink 是对话交来的额度的去处（conv.Harness.Quota，一种工具一个）。
type QuotaSink struct {
	Backend   QuotaBackend
	logPrefix string
	Now       func() time.Time
	changed   func()

	mu        sync.Mutex
	lastAsked time.Time
	askedAs   string
}

func NewQuotaSink(b QuotaBackend, changed func()) *QuotaSink {
	return &QuotaSink{Backend: b, logPrefix: "存额度（" + b.Harness + "）", Now: time.Now, changed: changed}
}

func (q *QuotaSink) stored() {
	if q.changed != nil {
		q.changed()
	}
}

// NotifyChanged 通知额度或登录失效状态可能已变化，触发订阅端重推。
func (q *QuotaSink) NotifyChanged() { q.stored() }

func (q *QuotaSink) Subscribed() bool {
	return q.Backend.CurrentRelay() == "" && !q.Backend.isLoginEnded()
}

func (q *QuotaSink) RateLimit(ev bridgeproto.RateLimitBody) {
	if !q.Subscribed() {
		return
	}
	if _, changed, err := q.Backend.Store.Event(accounts.RateLimitUpdateFromBody(ev), q.Now()); err != nil {
		log.Print(q.logPrefix+"（rate_limit_event）：", err)
	} else if changed {
		q.stored()
	}
}

func (q *QuotaSink) ClaimQuery() bool {
	if !q.Subscribed() {
		return false
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	stamp := ""
	if q.Backend.LoginStamp != nil {
		stamp = q.Backend.LoginStamp()
	}
	now := q.Now()
	if !q.lastAsked.IsZero() && now.Sub(q.lastAsked) < AutoQuotaEvery && stamp == q.askedAs {
		return false
	}
	q.lastAsked, q.askedAs = now, stamp
	return true
}

func (q *QuotaSink) QueryDropped() {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.lastAsked = time.Time{}
}

func (q *QuotaSink) Usage(snap accounts.Snapshot) {
	if !q.Subscribed() {
		return
	}
	if _, _, err := q.Backend.Store.Usage(snap, q.Now()); err != nil {
		log.Print(q.logPrefix+"（get_usage）：", err)
		return
	}
	q.stored()
}

// Handler 做核心的 accounts.* 和 quota.* 请求。实现 core.ContextHandler，经 core.Mux.HandleAsync 挂载后
// 随客户端断开或核心排空取消在途外部查询与账号操作。
type Handler struct {
	Resolver Resolver
	Quota    *QuotaWatch
	Logins   *LoginWatch
	// HandleFn 可在测试中替换默认 Handle。
	HandleFn func(ctx context.Context, method, lang string, params json.RawMessage) (any, error)
}

var changesQuota = map[string]bool{
	"quota.usage": true, "quota.event": true,
	"accounts.switch": true, "accounts.prepare_login": true, "accounts.save": true, "accounts.remove": true,
	"accounts.login_start": true, "accounts.login_cancel": true,
	"accounts.logout": true, "accounts.relay_save": true,
}

func (h Handler) Request(c *core.Client, r core.Request) (any, error) {
	return h.RequestContext(context.Background(), c, r)
}

func (h Handler) RequestContext(ctx context.Context, c *core.Client, r core.Request) (result any, err error) {
	defer func() {
		if p := recover(); p != nil {
			log.Printf("%s panic: %v\n%s", r.Method, p, debug.Stack())
			result, err = nil, locales.Err("errAccountsInternal", "detail", fmt.Sprint(p))
		}
	}()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var hdr struct {
		Watch   *bool  `json:"watch"`
		Harness string `json:"harness"`
	}
	_ = json.Unmarshal(r.Raw, &hdr)
	on := hdr.Watch == nil || *hdr.Watch
	switch r.Method {
	case "quota.watch":
		harness, err := sessionproto.ParseHarness(hdr.Harness)
		if err != nil {
			return nil, err
		}
		h.Quota.WatchFor(c, harness, on)
		return nil, nil
	case "accounts.watch":
		h.Logins.Watch(c, on)
		return nil, nil
	}
	lang := ""
	if c != nil {
		lang = c.Lang()
	}
	var v any
	if h.HandleFn != nil {
		v, err = h.HandleFn(ctx, r.Method, lang, r.Raw)
	} else {
		v, err = Handle(ctx, h.Resolver, r.Method, lang, r.Raw)
	}
	if h.Quota != nil && err == nil && changesQuota[r.Method] {
		h.Quota.ChangedFor(hdr.Harness)
	}
	return v, err
}

func (h Handler) Gone(c *core.Client) {
	if h.Quota != nil {
		h.Quota.Gone(c)
	}
	if h.Logins != nil {
		h.Logins.Gone(c)
	}
}

func (h Handler) Drain() {
	if h.Resolver.Gate != nil {
		h.Resolver.Gate.Close()
	}
}

func (h Handler) Idle() bool {
	if h.Resolver.AnyLoginActive == nil {
		return true
	}
	return !h.Resolver.AnyLoginActive()
}
