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
	"sync/atomic"
	"time"

	"github.com/dzshzx/Zeta/helper/accounts"
	"github.com/dzshzx/Zeta/helper/clilogin"
	"github.com/dzshzx/Zeta/helper/core"
	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/dzshzx/Zeta/helper/locales"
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
	Usage([]byte, time.Time) (accounts.Snapshot, bool, error)
	Event([]byte, time.Time) (accounts.Snapshot, bool, error)
}

// StampedQuotaStore 是带登录指纹的额度存储。
type StampedQuotaStore interface {
	QuotaStore
	LoginStamp() string
}

// QuotaBackend 是一种工具的订阅额度后端。
type QuotaBackend struct {
	Harness      string
	Store        QuotaStore
	CurrentRelay func() string
	LoginEnded   func() bool
	LoginStamp   func() string
	// LastLogin 报最近一次收尾记下了新号的登录，进额度推送（QuotaPush.Login）；可以为 nil。
	ConsumeResetCredit func(context.Context, string) (string, error)
	LastLogin          func() clilogin.Saved
	FetchUsage         func(context.Context) (json.RawMessage, error)
	// RefreshBalance 另问一次余额并进已存的额度（Claude 的预付余额不在 get_usage 里）；没有时不问。changed 为真时返回现在的额度。
	RefreshBalance func(context.Context) (accounts.Snapshot, bool, error)
}

// NewQuotaBackend 构造带登录指纹检查的额度后端。
func NewQuotaBackend(
	harnessName string,
	store StampedQuotaStore,
	currentRelay func() string,
	loginEnded func() bool,
	query func(context.Context) (json.RawMessage, error),
) QuotaBackend {
	return QuotaBackend{
		Harness:      harnessName,
		Store:        store,
		CurrentRelay: currentRelay,
		LoginEnded:   loginEnded,
		LoginStamp:   store.LoginStamp,
		FetchUsage: func(ctx context.Context) (json.RawMessage, error) {
			if store.LoginStamp() == "" {
				return nil, nil
			}
			return query(ctx)
		},
	}
}

func (b QuotaBackend) isLoginEnded() bool { return b.LoginEnded != nil && b.LoginEnded() }

// balanceTimeout：另问余额最多等这么久，问不到就先用没有新余额的额度（quota.usage 的应答要等它）。
const balanceTimeout = 5 * time.Second

// refreshBalance 另问一次余额（RefreshBalance）；问不到只记日志。
func (b QuotaBackend) refreshBalance(ctx context.Context) (accounts.Snapshot, bool) {
	if b.RefreshBalance == nil {
		return accounts.Snapshot{}, false
	}
	ctx, cancel := context.WithTimeout(ctx, balanceTimeout)
	defer cancel()
	snap, changed, err := b.RefreshBalance(ctx)
	if err != nil {
		log.Printf("问余额（%s）：%v", b.Harness, err)
		return accounts.Snapshot{}, false
	}
	return snap, changed
}

// ClaudeLoginEnded 报告这台主机在用的 Claude 登录已经结束；读不了凭据时当作没结束。
func ClaudeLoginEnded(home string) bool {
	out, _ := accounts.LoginEnded(home)
	return out
}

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
	if method == "quota.consumeResetCredit" {
		b := r.Quota(p.Harness)
		if b.ConsumeResetCredit == nil || p.Key == "" || b.CurrentRelay() != "" || b.isLoginEnded() {
			return nil, locales.Err("errNoSubscription")
		}
		ctx, leave, err := r.Gate.Enter(ctx)
		if err != nil {
			return nil, err
		}
		defer leave()
		return b.ConsumeResetCredit(ctx, p.Key)
	}
	if strings.HasPrefix(method, "quota.") {
		return HandleQuota(ctx, r.Quota(p.Harness), method, p.Response, p.Info)
	}
	if !strings.HasPrefix(method, "accounts.") {
		return nil, errors.New("unknown method: " + method)
	}
	ctx, cancel := context.WithTimeout(ctx, accountsTimeout)
	defer cancel()
	return dispatchAccounts(ctx, r.Home, method, p, r.Accounts(p.Harness, lang))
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

// recordSwitchLogged 记一条切换日志，记不下只写进核心日志。
func recordSwitchLogged(home, harness, target, before, action string) {
	if err := RecordSwitch(home, harness, target, before, action, time.Now()); err != nil {
		log.Printf("记录账号切换日志失败（%s/%s）：%v", NormalizeTool(harness), action, err)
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
		raw := response
		trimmed := bytes.TrimSpace(raw)
		if (len(trimmed) == 0 || string(trimmed) == "null") && b.FetchUsage != nil {
			beforeStamp := ""
			if b.LoginStamp != nil {
				beforeStamp = b.LoginStamp()
			}
			var err error
			raw, err = b.FetchUsage(ctx)
			if err != nil {
				return nil, err
			}
			if b.LoginStamp != nil && beforeStamp != "" && b.LoginStamp() != beforeStamp {
				snap, err := b.Store.Get()
				return map[string]any{"harness": b.Harness, "snapshot": snap, "fresh": false}, err
			}
			if len(bytes.TrimSpace(raw)) == 0 {
				snap, err := b.Store.Get()
				return map[string]any{"harness": b.Harness, "snapshot": snap, "fresh": false}, err
			}
		}
		snap, fresh, err := b.Store.Usage(raw, now)
		if err != nil {
			return nil, err
		}
		if withBalance, changed := b.refreshBalance(ctx); changed {
			snap = withBalance
		}
		return map[string]any{"harness": b.Harness, "snapshot": snap, "fresh": fresh}, nil
	case "quota.event":
		snap, changed, err := b.Store.Event(info, now)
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
	// balanceBusy：后台正在补问余额，这时再来的 get_usage 不另起一个。
	balanceBusy atomic.Bool
}

func NewQuotaSink(b QuotaBackend, changed func()) *QuotaSink {
	return &QuotaSink{Backend: b, logPrefix: "存额度（" + b.Harness + "）", Now: time.Now, changed: changed}
}

func (q *QuotaSink) stored() {
	if q.changed != nil {
		q.changed()
	}
}

func (q *QuotaSink) Subscribed() bool {
	return q.Backend.CurrentRelay() == "" && !q.Backend.isLoginEnded()
}

func (q *QuotaSink) RateLimit(info json.RawMessage) {
	if !q.Subscribed() {
		return
	}
	if _, changed, err := q.Backend.Store.Event(info, q.Now()); err != nil {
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

func (q *QuotaSink) Usage(response json.RawMessage) {
	if !q.Subscribed() {
		return
	}
	if _, _, err := q.Backend.Store.Usage(response, q.Now()); err != nil {
		log.Print(q.logPrefix+"（get_usage）：", err)
		return
	}
	q.stored()
	if q.Backend.RefreshBalance != nil && q.balanceBusy.CompareAndSwap(false, true) {
		// 余额要联网另问，放到后台：这里是对话处理进程输出的地方，不能等。
		go func() {
			defer q.balanceBusy.Store(false)
			if _, changed := q.Backend.refreshBalance(context.Background()); changed {
				q.stored()
			}
		}()
	}
}

// Handler 做核心的 accounts.* 和 quota.* 请求。
type Handler struct {
	Resolver Resolver
	Quota    *QuotaWatch
	// HandleFn 可在测试中替换默认 Handle。
	HandleFn func(ctx context.Context, method, lang string, params json.RawMessage) (any, error)
}

var changesQuota = map[string]bool{
	"quota.usage": true, "quota.event": true,
	"accounts.switch": true, "accounts.prepare_login": true, "accounts.save": true, "accounts.remove": true,
	"accounts.login_start": true, "accounts.login_cancel": true,
	"accounts.logout": true, "accounts.relay_save": true,
}

func (h Handler) Request(c *core.Client, r core.Request) (result any, err error) {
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
		h.Quota.WatchFor(c, hdr.Harness, hdr.Watch == nil || *hdr.Watch)
		return nil, nil
	}
	// 在启动 OAuth 登录前先以当前已有登录 ID 为基线登记 loginClients，避免与异步 OnSaved 回调竞态；失败时撤回。
	if r.Method == "accounts.login_start" && h.Quota != nil {
		h.Quota.WatchLogin(c, hdr.Harness, true)
	}
	var v any
	if h.HandleFn != nil {
		v, err = h.HandleFn(context.Background(), r.Method, c.Lang(), r.Raw)
	} else {
		v, err = Handle(context.Background(), h.Resolver, r.Method, c.Lang(), r.Raw)
	}
	if h.Quota != nil {
		if err != nil {
			switch r.Method {
			case "accounts.login_start":
				h.Quota.WatchLogin(c, hdr.Harness, false)
			case "accounts.login_code":
				var ce interface{ Code() string }
				if !errors.As(err, &ce) || ce.Code() != CodeLoginIncomplete {
					h.Quota.WatchLogin(c, hdr.Harness, false)
				}
			}
		} else {
			switch r.Method {
			case "accounts.login_cancel", "accounts.login_code":
				h.Quota.WatchLogin(c, hdr.Harness, false)
			}
			if changesQuota[r.Method] {
				h.Quota.ChangedFor(hdr.Harness)
			}
		}
	}
	return v, err
}

func (h Handler) Gone(c *core.Client) {
	if h.Quota != nil {
		h.Quota.Gone(c)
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
