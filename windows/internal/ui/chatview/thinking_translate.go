package chatview

import (
	"cmp"
	"container/list"
	"context"
	"crypto/sha256"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/dzshzx/Zeta/helper/thinktranslate"
	"github.com/dzshzx/Zeta/hub/chat/items"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/viewstate"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const maxThinkingTranslateAttempts = 1024

// ThinkingTranslateStatus 是思考块翻译请求返回的结果状态。
type ThinkingTranslateStatus string

const (
	ThinkingTranslateStatusTranslated ThinkingTranslateStatus = "translated"
	ThinkingTranslateStatusSkipped    ThinkingTranslateStatus = "skipped"
	ThinkingTranslateStatusDisabled   ThinkingTranslateStatus = "disabled"
	ThinkingTranslateStatusTooLong    ThinkingTranslateStatus = "too_long"
	ThinkingTranslateStatusError      ThinkingTranslateStatus = "error"
)

// ThinkingTranslateResult 是思考块翻译单次调用的结果。
type ThinkingTranslateResult struct {
	Status      ThinkingTranslateStatus
	Translation string
	Reason      string
}

// ThinkingTranslateConfig 描述当前对话所在主机的思维链翻译配置快照（可比较值类型）。
type ThinkingTranslateConfig struct {
	Backend string
	Enabled bool
	BaseURL string
	Model   string
	HasKey  bool
	KeyRev  uint64
	Offline bool
}

func (c ThinkingTranslateConfig) normalized() ThinkingTranslateConfig {
	c.BaseURL = strings.TrimSpace(c.BaseURL)
	c.Model = strings.TrimSpace(c.Model)
	return c
}

// Ready 返回该主机是否在线、已启用思维链翻译并配置了必需的端点地址与模型。
func (c ThinkingTranslateConfig) Ready() bool {
	c = c.normalized()
	return !c.Offline && c.Enabled && c.BaseURL != "" && c.Model != ""
}

// ThinkingTranslateKey 唯一标识一条已缓存的思考块译文（不含 KeyRev，仅密钥轮换不丢弃同端点同模型译文）。
type ThinkingTranslateKey struct {
	Backend      string
	TargetLocale string
	BaseURL      string
	Model        string
	ContentHash  [32]byte
}

type thinkingTranslateAttemptKey struct {
	ThinkingTranslateKey
	KeyRev uint64
}

// ThinkingTranslateState 表示当前思考块在指定配置与界面语言下的本地翻译状态。
type ThinkingTranslateState uint8

const (
	ThinkingTranslateIdle ThinkingTranslateState = iota
	ThinkingTranslatePending
	ThinkingTranslateTranslated
	ThinkingTranslateFailed
	ThinkingTranslateSkipped
)

type thinkingTranslateAttemptItem struct {
	key   thinkingTranslateAttemptKey
	state ThinkingTranslateState
}

type thinkingTranslateWaiter struct {
	ctx    context.Context
	onDone func()
	stop   func() bool
}

type thinkingTranslateFlight struct {
	key      thinkingTranslateAttemptKey
	startGen uint64
	manual   bool
	ctx      context.Context
	cancel   context.CancelFunc
	waiters  map[uint64]*thinkingTranslateWaiter
	done     bool
}

type thinkingTranslateSeenConfig struct {
	has     bool
	enabled bool
	offline bool
	baseURL string
	model   string
	keyRev  uint64
}

var thinkingTranslateOwnerSeq atomic.Uint64

func nextThinkingTranslateOwner() uint64 {
	return thinkingTranslateOwnerSeq.Add(1)
}

// ThinkingTranslateStore 是桌面端思考块译文的有界内存 LRU 缓存与单飞去重状态机：
//   - 双上限淘汰：默认最多 256 条、译文总字节不超过 4 MiB；
//   - 配置定向失效：baseURL/model 变更清该主机译文与失败态并取消在途请求，仅 keyRev 变更只清失败/跳过态并保留已有译文；
//   - 单飞去重与会话级取消：同键并发请求合并为一次上游调用，单个调用方取消不连坐其他活跃等待者，全部取消时立即取消上游。
type ThinkingTranslateStore struct {
	mu         sync.Mutex
	cache      byteLRU[ThinkingTranslateKey, string]
	attempts   map[thinkingTranslateAttemptKey]*list.Element
	attemptOrd *list.List // Front=oldest, Back=newest
	inflight   map[thinkingTranslateAttemptKey]*thinkingTranslateFlight
	seen       map[string]thinkingTranslateSeenConfig
	backendGen map[string]uint64
	pending    sync.WaitGroup
}

// NewThinkingTranslateStore 创建思考块译文 LRU 缓存；maxEntries 或 maxBytes <= 0 时使用默认值（256 条 / 4 MiB）。
func NewThinkingTranslateStore(maxEntries int, maxBytes int64) *ThinkingTranslateStore {
	if maxEntries <= 0 {
		maxEntries = thinktranslate.DefaultMaxCacheEntries
	}
	if maxBytes <= 0 {
		maxBytes = thinktranslate.DefaultMaxCacheBytes
	}
	return &ThinkingTranslateStore{
		cache:      newByteLRU[ThinkingTranslateKey, string](maxEntries, maxBytes),
		attempts:   map[thinkingTranslateAttemptKey]*list.Element{},
		attemptOrd: list.New(),
		inflight:   map[thinkingTranslateAttemptKey]*thinkingTranslateFlight{},
		seen:       map[string]thinkingTranslateSeenConfig{},
		backendGen: map[string]uint64{},
	}
}

func makeThinkingTranslateKeys(cfg ThinkingTranslateConfig, targetLocale, text string) (ThinkingTranslateKey, thinkingTranslateAttemptKey) {
	cfg = cfg.normalized()
	k := ThinkingTranslateKey{
		Backend:      cfg.Backend,
		TargetLocale: targetLocale,
		BaseURL:      cfg.BaseURL,
		Model:        cfg.Model,
		ContentHash:  sha256.Sum256([]byte(text)),
	}
	return k, thinkingTranslateAttemptKey{ThinkingTranslateKey: k, KeyRev: cfg.KeyRev}
}

// MaxEntries 返回缓存条数上限。
func (s *ThinkingTranslateStore) MaxEntries() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cache.MaxEntries()
}

// MaxBytes 返回译文总字节上限。
func (s *ThinkingTranslateStore) MaxBytes() int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cache.MaxBytes()
}

// Len 返回当前已缓存译文条数。
func (s *ThinkingTranslateStore) Len() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cache.Len()
}

// UsedBytes 返回当前已缓存译文总字节数。
func (s *ThinkingTranslateStore) UsedBytes() int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cache.UsedBytes()
}

func cancelAll(cancels []context.CancelFunc) {
	for _, cancel := range cancels {
		cancel()
	}
}

// SyncConfig 同步主机配置并按需执行定向失效与在途取消。
func (s *ThinkingTranslateStore) SyncConfig(cfg ThinkingTranslateConfig) {
	if s == nil {
		return
	}
	s.mu.Lock()
	cancels := s.syncConfigLocked(cfg.normalized())
	s.mu.Unlock()
	cancelAll(cancels)
}

func (s *ThinkingTranslateStore) syncConfigLocked(cfg ThinkingTranslateConfig) []context.CancelFunc {
	prev := s.seen[cfg.Backend]
	next := thinkingTranslateSeenConfig{
		has:     true,
		enabled: cfg.Enabled,
		offline: cfg.Offline,
		baseURL: cfg.BaseURL,
		model:   cfg.Model,
		keyRev:  cfg.KeyRev,
	}
	s.seen[cfg.Backend] = next
	if !prev.has {
		return nil
	}
	endpointChanged := prev.baseURL != next.baseURL || prev.model != next.model
	keyChanged := prev.keyRev != next.keyRev
	enabledNow := !prev.enabled && next.enabled
	disabledNow := (prev.enabled && !next.enabled) || (!prev.offline && next.offline)
	if !endpointChanged && !keyChanged && !enabledNow && !disabledNow {
		return nil
	}
	s.backendGen[cfg.Backend]++
	cancels := s.cancelFlightsLocked(func(k thinkingTranslateAttemptKey) bool { return k.Backend == cfg.Backend })
	if endpointChanged {
		s.cache.DeleteFunc(func(k ThinkingTranslateKey) bool { return k.Backend == cfg.Backend })
		s.evictBackendAttemptsLocked(cfg.Backend)
	} else if keyChanged || enabledNow {
		s.evictBackendAttemptsLocked(cfg.Backend)
	}
	return cancels
}

func (s *ThinkingTranslateStore) cancelFlightsLocked(match func(thinkingTranslateAttemptKey) bool) []context.CancelFunc {
	var cancels []context.CancelFunc
	for k, f := range s.inflight {
		if match != nil && !match(k) {
			continue
		}
		f.done = true
		for _, w := range f.waiters {
			if w.stop != nil {
				w.stop()
			}
		}
		clear(f.waiters)
		cancels = append(cancels, f.cancel)
		delete(s.inflight, k)
	}
	return cancels
}

func (s *ThinkingTranslateStore) evictBackendAttemptsLocked(backend string) {
	for el := s.attemptOrd.Front(); el != nil; {
		next := el.Next()
		item := el.Value.(*thinkingTranslateAttemptItem)
		if item.key.Backend == backend {
			delete(s.attempts, item.key)
			s.attemptOrd.Remove(el)
		}
		el = next
	}
}

// Lookup 查询思考块正文在当前配置与界面语言下的状态与译文；命中译文时提升至 MRU。
func (s *ThinkingTranslateStore) Lookup(cfg ThinkingTranslateConfig, targetLocale, text string) (ThinkingTranslateState, string) {
	if s == nil || strings.TrimSpace(text) == "" {
		return ThinkingTranslateIdle, ""
	}
	cfg = cfg.normalized()
	key, attemptKey := makeThinkingTranslateKeys(cfg, targetLocale, text)
	s.mu.Lock()
	cancels := s.syncConfigLocked(cfg)
	if tr, ok := s.cache.Get(key); ok {
		s.mu.Unlock()
		cancelAll(cancels)
		return ThinkingTranslateTranslated, tr
	}
	if _, ok := s.inflight[attemptKey]; ok {
		s.mu.Unlock()
		cancelAll(cancels)
		return ThinkingTranslatePending, ""
	}
	st := s.attemptStateLocked(attemptKey)
	s.mu.Unlock()
	cancelAll(cancels)
	return st, ""
}

func (s *ThinkingTranslateStore) lookupOrStart(
	waitCtx context.Context,
	owner uint64,
	cfg ThinkingTranslateConfig,
	targetLocale, text string,
	live bool,
	call func(ctx context.Context, text, targetLocale string, manual bool) (ThinkingTranslateResult, error),
	onDone func(),
) (ThinkingTranslateState, string) {
	if s == nil {
		return ThinkingTranslateIdle, ""
	}
	cfg = cfg.normalized()
	if strings.TrimSpace(text) == "" || !cfg.Ready() {
		if cfg.Backend != "" {
			s.SyncConfig(cfg)
		}
		return ThinkingTranslateIdle, ""
	}
	if waitCtx == nil {
		waitCtx = context.Background()
	}
	key, attemptKey := makeThinkingTranslateKeys(cfg, targetLocale, text)
	s.mu.Lock()
	cancels := s.syncConfigLocked(cfg)
	if tr, ok := s.cache.Get(key); ok {
		s.mu.Unlock()
		cancelAll(cancels)
		return ThinkingTranslateTranslated, tr
	}
	_, isPending := s.inflight[attemptKey]
	st := s.attemptStateLocked(attemptKey)
	var flight *thinkingTranslateFlight
	if isPending {
		st = ThinkingTranslatePending
	}
	if call != nil && waitCtx.Err() == nil && ((st == ThinkingTranslateIdle && live) || isPending) {
		var started bool
		flight, started = s.startLocked(waitCtx, owner, cfg, attemptKey, false, onDone)
		if started {
			st = ThinkingTranslatePending
		}
	}
	s.mu.Unlock()
	cancelAll(cancels)
	if flight != nil {
		go s.runFlight(flight, key, cfg.Backend, targetLocale, text, call)
	}
	return st, ""
}

// Start 为指定思考块发起（或单飞复用）翻译请求；返回是否进入在途状态。
// owner 标识调用方（每个 Chat 持有唯一 owner），防止同窗口重排重复挂载等待者；
// waitCtx 取消时仅退出当前等待者，当全部等待者退出时取消底层请求，且不记为失败态。
func (s *ThinkingTranslateStore) Start(
	waitCtx context.Context,
	owner uint64,
	cfg ThinkingTranslateConfig,
	targetLocale, text string,
	manual bool,
	call func(ctx context.Context, text, targetLocale string, manual bool) (ThinkingTranslateResult, error),
	onDone func(),
) bool {
	if s == nil || call == nil || strings.TrimSpace(text) == "" {
		return false
	}
	cfg = cfg.normalized()
	if !cfg.Ready() {
		s.SyncConfig(cfg)
		return false
	}
	if waitCtx == nil {
		waitCtx = context.Background()
	}
	if waitCtx.Err() != nil {
		return false
	}
	key, attemptKey := makeThinkingTranslateKeys(cfg, targetLocale, text)
	s.mu.Lock()
	cancels := s.syncConfigLocked(cfg)
	if _, ok := s.cache.Get(key); ok {
		s.mu.Unlock()
		cancelAll(cancels)
		return false
	}
	flight, started := s.startLocked(waitCtx, owner, cfg, attemptKey, manual, onDone)
	s.mu.Unlock()
	cancelAll(cancels)
	if flight != nil {
		go s.runFlight(flight, key, cfg.Backend, targetLocale, text, call)
	}
	return started
}

func (s *ThinkingTranslateStore) startLocked(
	waitCtx context.Context,
	owner uint64,
	cfg ThinkingTranslateConfig,
	attemptKey thinkingTranslateAttemptKey,
	manual bool,
	onDone func(),
) (*thinkingTranslateFlight, bool) {
	if !manual {
		if prev := s.attemptStateLocked(attemptKey); prev == ThinkingTranslateFailed || prev == ThinkingTranslateSkipped {
			return nil, false
		}
	}
	if existing, ok := s.inflight[attemptKey]; ok {
		prev, attached := existing.waiters[owner]
		if !attached || prev.ctx != waitCtx || prev.ctx.Err() != nil {
			if attached && prev.stop != nil {
				prev.stop()
			}
			s.attachWaiterLocked(existing, owner, waitCtx, onDone)
		}
		return nil, true
	}
	if manual {
		s.deleteAttemptLocked(attemptKey)
	}
	fCtx, fCancel := context.WithCancel(context.Background())
	flight := &thinkingTranslateFlight{
		key:      attemptKey,
		startGen: s.backendGen[cfg.Backend],
		manual:   manual,
		ctx:      fCtx,
		cancel:   fCancel,
		waiters:  map[uint64]*thinkingTranslateWaiter{},
	}
	s.attachWaiterLocked(flight, owner, waitCtx, onDone)
	s.inflight[attemptKey] = flight
	s.pending.Add(1)
	return flight, true
}

func (s *ThinkingTranslateStore) attachWaiterLocked(f *thinkingTranslateFlight, owner uint64, waitCtx context.Context, onDone func()) {
	w := &thinkingTranslateWaiter{ctx: waitCtx, onDone: onDone}
	if waitCtx.Done() != nil {
		w.stop = context.AfterFunc(waitCtx, func() {
			var cancelFlight context.CancelFunc
			s.mu.Lock()
			if !f.done {
				if cur, ok := f.waiters[owner]; ok && cur == w {
					delete(f.waiters, owner)
					if len(f.waiters) == 0 {
						f.done = true
						if s.inflight[f.key] == f {
							delete(s.inflight, f.key)
						}
						cancelFlight = f.cancel
					}
				}
			}
			s.mu.Unlock()
			if cancelFlight != nil {
				cancelFlight()
			}
		})
	}
	f.waiters[owner] = w
}

func (s *ThinkingTranslateStore) runFlight(
	f *thinkingTranslateFlight,
	key ThinkingTranslateKey,
	backend, targetLocale, text string,
	call func(ctx context.Context, text, targetLocale string, manual bool) (ThinkingTranslateResult, error),
) {
	defer s.pending.Done()
	defer f.cancel()

	res, err := call(f.ctx, text, targetLocale, f.manual)

	s.mu.Lock()
	stillCurrent := !f.done && s.inflight[f.key] == f && s.backendGen[backend] == f.startGen
	f.done = true
	if s.inflight[f.key] == f {
		delete(s.inflight, f.key)
	}
	callbacks := make([]func(), 0, len(f.waiters))
	for _, w := range f.waiters {
		if w.stop != nil {
			w.stop()
		}
		if w.onDone != nil {
			callbacks = append(callbacks, w.onDone)
		}
	}
	clear(f.waiters)

	if stillCurrent && f.ctx.Err() == nil {
		switch {
		case err != nil || res.Status == ThinkingTranslateStatusError:
			s.setAttemptLocked(f.key, ThinkingTranslateFailed)
		case res.Status == ThinkingTranslateStatusTranslated:
			if strings.TrimSpace(res.Translation) != "" {
				if s.cache.Put(key, res.Translation, int64(len(res.Translation))) {
					s.deleteAttemptLocked(f.key)
				} else {
					s.setAttemptLocked(f.key, ThinkingTranslateSkipped)
				}
			} else {
				s.setAttemptLocked(f.key, ThinkingTranslateFailed)
			}
		case res.Status == ThinkingTranslateStatusSkipped || res.Status == ThinkingTranslateStatusTooLong || res.Status == ThinkingTranslateStatusDisabled:
			s.setAttemptLocked(f.key, ThinkingTranslateSkipped)
		default:
			s.setAttemptLocked(f.key, ThinkingTranslateFailed)
		}
	}
	s.mu.Unlock()

	for _, cb := range callbacks {
		cb()
	}
}

func (s *ThinkingTranslateStore) attemptStateLocked(k thinkingTranslateAttemptKey) ThinkingTranslateState {
	if el, ok := s.attempts[k]; ok {
		return el.Value.(*thinkingTranslateAttemptItem).state
	}
	return ThinkingTranslateIdle
}

func (s *ThinkingTranslateStore) setAttemptLocked(k thinkingTranslateAttemptKey, st ThinkingTranslateState) {
	if el, ok := s.attempts[k]; ok {
		el.Value.(*thinkingTranslateAttemptItem).state = st
		s.attemptOrd.MoveToBack(el)
		return
	}
	el := s.attemptOrd.PushBack(&thinkingTranslateAttemptItem{key: k, state: st})
	s.attempts[k] = el
	for s.attemptOrd.Len() > maxThinkingTranslateAttempts {
		old := s.attemptOrd.Front()
		delete(s.attempts, old.Value.(*thinkingTranslateAttemptItem).key)
		s.attemptOrd.Remove(old)
	}
}

func (s *ThinkingTranslateStore) deleteAttemptLocked(k thinkingTranslateAttemptKey) {
	if el, ok := s.attempts[k]; ok {
		delete(s.attempts, k)
		s.attemptOrd.Remove(el)
	}
}

// Clear 取消全部在途请求并清空缓存与失败状态。
func (s *ThinkingTranslateStore) Clear() {
	if s == nil {
		return
	}
	s.mu.Lock()
	cancels := s.cancelFlightsLocked(nil)
	for b := range s.backendGen {
		s.backendGen[b]++
	}
	s.cache.Clear()
	clear(s.attempts)
	s.attemptOrd.Init()
	clear(s.seen)
	s.mu.Unlock()
	cancelAll(cancels)
}

// WaitPending 等待所有后台翻译 goroutine 退出（主要用于单测收尾）。
func (s *ThinkingTranslateStore) WaitPending() {
	if s == nil {
		return
	}
	s.pending.Wait()
}

func (ch *Chat) thinkingTranslateStore() *ThinkingTranslateStore {
	return cmp.Or(ch.ThinkingTranslations, ch.fallbackThinkingTranslations)
}

func (ch *Chat) thinkingTranslateConfig() ThinkingTranslateConfig {
	if ch.ThinkingTranslateConfig == nil {
		return ThinkingTranslateConfig{}
	}
	return ch.ThinkingTranslateConfig().normalized()
}

func (ch *Chat) thinkingOriginalFlag(stepID string) *ui.Signal[bool] {
	if p := ch.thinkingOriginal[stepID]; p != nil {
		return p
	}
	p := ui.NewSignal(false)
	ch.thinkingOriginal[stepID] = p
	return p
}

func (ch *Chat) ensureTranslateCtx() context.Context {
	ch.translateMu.Lock()
	defer ch.translateMu.Unlock()
	if ch.translateCtx == nil || ch.translateCtx.Err() != nil {
		ch.translateCtx, ch.translateCancel = context.WithCancel(context.Background())
	}
	return ch.translateCtx
}

// CancelThinkingTranslations 取消当前会话所有在途思考块翻译等待（切换会话或关闭窗口时调用）。
func (ch *Chat) CancelThinkingTranslations() {
	if ch == nil {
		return
	}
	ch.translateMu.Lock()
	cancel := ch.translateCancel
	ch.translateCtx = nil
	ch.translateCancel = nil
	ch.translateMu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (ch *Chat) thinkingTranslateDone(c *ui.Context, waitCtx context.Context) func() {
	return func() {
		if waitCtx.Err() != nil {
			return
		}
		c.Post(func() {
			ch.thinkingTranslateRev.Update(func(v uint64) uint64 { return v + 1 })
			viewstate.Refresh()
		})
	}
}

func (ch *Chat) startThinkingTranslate(c *ui.Context, cfg ThinkingTranslateConfig, targetLocale, text string, manual bool) bool {
	call := ch.TranslateThinking
	if call == nil {
		return false
	}
	waitCtx := ch.ensureTranslateCtx()
	store := ch.thinkingTranslateStore()
	return store.Start(waitCtx, ch.thinkingTranslateOwner, cfg, targetLocale, text, manual, call, ch.thinkingTranslateDone(c, waitCtx))
}

func (ch *Chat) thinkingStepPanel(s items.Step) {
	c := ui.Current()
	window := viewstate.Changes()
	showOrig := ch.thinkingOriginalFlag(s.ID)
	running := s.Running()
	hasText := strings.TrimSpace(s.Text) != ""
	type translateInput struct {
		locale  string
		cfg     ThinkingTranslateConfig
		rev     uint64
		hasCall bool
	}
	type translateResolved struct {
		showBar     bool
		st          ThinkingTranslateState
		translation string
		locale      string
	}
	type barKey struct {
		showBar  bool
		st       ThinkingTranslateState
		showOrig bool
		locale   string
	}
	input := ui.NewMemo(func() translateInput {
		window()
		return translateInput{
			locale:  c.Locale(),
			cfg:     ch.thinkingTranslateConfig(),
			rev:     ch.thinkingTranslateRev.Get(),
			hasCall: ch.TranslateThinking != nil,
		}
	})
	resolved := ui.NewMemo(func() translateResolved {
		in := input.Get()
		store := ch.thinkingTranslateStore()
		if running || !in.hasCall || !hasText || !in.cfg.Ready() {
			if in.cfg.Backend != "" {
				store.SyncConfig(in.cfg)
			}
			return translateResolved{locale: in.locale}
		}
		waitCtx := ch.ensureTranslateCtx()
		st, translated := store.lookupOrStart(waitCtx, ch.thinkingTranslateOwner, in.cfg, in.locale, s.Text, s.Live, ch.TranslateThinking, ch.thinkingTranslateDone(c, waitCtx))
		return translateResolved{
			showBar:     true,
			st:          st,
			translation: translated,
			locale:      in.locale,
		}
	})
	ui.DynamicOn(func() barKey {
		res := resolved.Get()
		return barKey{
			showBar:  res.showBar,
			st:       res.st,
			showOrig: showOrig.Get(),
			locale:   res.locale,
		}
	}, func(bk barKey) {
		if !bk.showBar {
			return
		}
		ch.thinkingTranslateBar(bk.st, bk.showOrig, showOrig, func() {
			showOrig.Set(false)
			ch.startThinkingTranslate(c, ch.thinkingTranslateConfig(), c.Locale(), s.Text, true)
			ch.thinkingTranslateRev.Update(func(v uint64) uint64 { return v + 1 })
		})
	})
	ui.DynamicOn(func() string {
		res := resolved.Get()
		if res.showBar && res.st == ThinkingTranslateTranslated && !showOrig.Get() && res.translation != "" {
			return res.translation
		}
		return s.Text
	}, func(display string) {
		ch.stepDetailView(s, display)
	})
}

func (ch *Chat) thinkingTranslateBar(st ThinkingTranslateState, showOrig bool, showOrigSig *ui.Signal[bool], triggerManual func()) {
	k := widget.Of()
	ui.Row().Key("thinking-translate-bar").Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(6)).Children(func() {
		switch st {
		case ThinkingTranslatePending:
			widget.Spinner().Style(style.Width(widget.SpinnerXS), style.Height(widget.SpinnerXS))
			ui.Text(locales.ChatThinkingTranslating()).Style(style.FontSize(widget.SizeBodyXS), style.TextColor(k.Tertiary), style.SingleLine(true))
		case ThinkingTranslateTranslated:
			label := locales.ChatThinkingShowOriginal()
			nextOrig := true
			if showOrig {
				label = locales.ChatThinkingShowTranslation()
				nextOrig = false
			}
			widget.MutedTextButton(label).Key("thinking-translate-toggle").
				Style(style.Margin(0, 0, 0, -widget.TextButtonPadX)).
				OnClick(func() {
					showOrigSig.Set(nextOrig)
					if ch.list != nil {
						ch.list.HoldPlace()
					}
				})
		default:
			label := locales.ChatThinkingTranslate()
			key := "thinking-translate-trigger"
			if st == ThinkingTranslateFailed {
				label = locales.CommonRetry()
				key = "thinking-translate-retry"
			}
			widget.MutedTextButton(label).Key(key).
				Style(style.Margin(0, 0, 0, -widget.TextButtonPadX)).
				OnClick(func() {
					triggerManual()
					if ch.list != nil {
						ch.list.HoldPlace()
					}
				})
		}
	})
}
