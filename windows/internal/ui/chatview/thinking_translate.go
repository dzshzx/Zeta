package chatview

import (
	"cmp"
	"container/list"
	"context"
	"crypto/sha256"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"unicode/utf8"

	"github.com/dzshzx/Zeta/helper/thinktranslate"
	"github.com/dzshzx/Zeta/hub/chat/items"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/viewstate"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

const (
	maxThinkingTranslateAttempts         = 1024
	maxThinkingTranslateBlockConcurrency = 2
)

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
	Backend         string
	Enabled         bool
	BaseURL         string
	Model           string
	ReasoningEffort string
	HasKey          bool
	KeyRev          uint64
	Offline         bool
}

func (c ThinkingTranslateConfig) normalized() ThinkingTranslateConfig {
	c.BaseURL = strings.TrimSpace(c.BaseURL)
	c.Model = strings.TrimSpace(c.Model)
	c.ReasoningEffort = strings.TrimSpace(c.ReasoningEffort)
	return c
}

// Ready 返回该主机是否在线、已启用思维链翻译并配置了必需的端点地址与模型。
func (c ThinkingTranslateConfig) Ready() bool {
	c = c.normalized()
	return !c.Offline && c.Enabled && c.BaseURL != "" && c.Model != ""
}

// ThinkingTranslateKey 唯一标识一条已缓存的思考块译文（不含 KeyRev，仅密钥轮换不丢弃同端点同模型译文）。
type ThinkingTranslateKey struct {
	Backend         string
	TargetLocale    string
	BaseURL         string
	Model           string
	ReasoningEffort string
	ContentHash     [32]byte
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
	has             bool
	enabled         bool
	offline         bool
	baseURL         string
	model           string
	reasoningEffort string
	keyRev          uint64
}

var thinkingTranslateOwnerSeq atomic.Uint64

func nextThinkingTranslateOwner() uint64 {
	return thinkingTranslateOwnerSeq.Add(1)
}

// ThinkingTranslateStore 是桌面端思考块译文的有界内存 LRU 缓存与单飞去重状态机：
//   - 双上限淘汰：默认最多 2048 条、译文总字节不超过 4 MiB；
//   - 配置定向失效：baseURL/model/reasoningEffort 变更清该主机译文与失败态并取消在途请求，仅 keyRev 变更只清失败/跳过态并保留已有译文；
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

// NewThinkingTranslateStore 创建思考块译文 LRU 缓存；maxEntries 或 maxBytes <= 0 时使用默认值（2048 条 / 4 MiB）。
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
		Backend:         cfg.Backend,
		TargetLocale:    targetLocale,
		BaseURL:         cfg.BaseURL,
		Model:           cfg.Model,
		ReasoningEffort: cfg.ReasoningEffort,
		ContentHash:     sha256.Sum256([]byte(text)),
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
		has:             true,
		enabled:         cfg.Enabled,
		offline:         cfg.Offline,
		baseURL:         cfg.BaseURL,
		model:           cfg.Model,
		reasoningEffort: cfg.ReasoningEffort,
		keyRev:          cfg.KeyRev,
	}
	s.seen[cfg.Backend] = next
	if !prev.has {
		return nil
	}
	endpointChanged := prev.baseURL != next.baseURL || prev.model != next.model || prev.reasoningEffort != next.reasoningEffort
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

type thinkingStepCfgKey struct {
	backend         string
	baseURL         string
	model           string
	reasoningEffort string
	keyRev          uint64
	locale          string
}

type thinkingStepState struct {
	cfgKey      thinkingStepCfgKey
	manualQueue map[[32]byte]struct{}
	continueAll bool
}

type thinkingTranslateBarAction uint8

const (
	thinkingBarNone thinkingTranslateBarAction = iota
	thinkingBarPending
	thinkingBarRetry
	thinkingBarContinue
	thinkingBarToggle
	thinkingBarTranslate
)

type resolvedThinkingSeg struct {
	text        string
	passthrough bool
	open        bool
	state       ThinkingTranslateState
	translation string
}

type thinkingStepResolved struct {
	showBar        bool
	action         thinkingTranslateBarAction
	hasTranslated  bool
	hasPending     bool
	hasFailed      bool
	budgetExceeded bool
	locale         string
	segs           []resolvedThinkingSeg
}

func makeThinkingStepCfgKey(cfg ThinkingTranslateConfig, locale string) thinkingStepCfgKey {
	cfg = cfg.normalized()
	return thinkingStepCfgKey{
		backend:         cfg.Backend,
		baseURL:         cfg.BaseURL,
		model:           cfg.Model,
		reasoningEffort: cfg.ReasoningEffort,
		keyRev:          cfg.KeyRev,
		locale:          locale,
	}
}

func (ch *Chat) ensureThinkingStepStateLocked(stepID string, key thinkingStepCfgKey) (*thinkingStepState, bool) {
	if ch.thinkingSteps == nil {
		ch.thinkingSteps = map[string]*thinkingStepState{}
	}
	st := ch.thinkingSteps[stepID]
	if st == nil {
		st = &thinkingStepState{cfgKey: key}
		ch.thinkingSteps[stepID] = st
		return st, false
	}
	if st.cfgKey != key {
		st.cfgKey = key
		clear(st.manualQueue)
		st.continueAll = false
		return st, true
	}
	return st, false
}

func (ch *Chat) pauseThinkingStep(stepID string) {
	if ch == nil || stepID == "" {
		return
	}
	ch.translateMu.Lock()
	if st := ch.thinkingSteps[stepID]; st != nil {
		clear(st.manualQueue)
		st.continueAll = false
	}
	ch.translateMu.Unlock()
}

// CancelThinkingTranslations 取消当前会话所有在途思考块翻译等待，并清空待派发段队列（切换会话或关闭窗口时调用）。
func (ch *Chat) CancelThinkingTranslations() {
	if ch == nil {
		return
	}
	ch.translateMu.Lock()
	cancel := ch.translateCancel
	ch.translateCtx = nil
	ch.translateCancel = nil
	ch.translatePaused = true
	for _, st := range ch.thinkingSteps {
		clear(st.manualQueue)
		st.continueAll = false
	}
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

func (ch *Chat) triggerThinkingAction(c *ui.Context, s items.Step, running bool, action thinkingTranslateBarAction) {
	cfg := ch.thinkingTranslateConfig()
	if ch.TranslateThinking == nil || !cfg.Ready() || strings.TrimSpace(s.Text) == "" {
		return
	}
	locale := c.Locale()
	store := ch.thinkingTranslateStore()
	store.SyncConfig(cfg)
	rawSegs := thinktranslate.SplitThinkingSegments(s.Text, running)
	cfgKey := makeThinkingStepCfgKey(cfg, locale)

	ch.translateMu.Lock()
	ch.translatePaused = false
	st, _ := ch.ensureThinkingStepStateLocked(s.ID, cfgKey)
	switch action {
	case thinkingBarContinue:
		st.continueAll = true
	case thinkingBarRetry:
		if st.manualQueue == nil {
			st.manualQueue = map[[32]byte]struct{}{}
		}
		for _, seg := range rawSegs {
			if seg.Passthrough || seg.Open || strings.TrimSpace(seg.Text) == "" {
				continue
			}
			cur, _ := store.Lookup(cfg, locale, seg.Text)
			if cur == ThinkingTranslateFailed {
				st.manualQueue[sha256.Sum256([]byte(seg.Text))] = struct{}{}
			}
		}
	case thinkingBarTranslate:
		if st.manualQueue == nil {
			st.manualQueue = map[[32]byte]struct{}{}
		}
		for _, seg := range rawSegs {
			if seg.Passthrough || seg.Open || strings.TrimSpace(seg.Text) == "" {
				continue
			}
			cur, _ := store.Lookup(cfg, locale, seg.Text)
			if cur == ThinkingTranslateIdle || cur == ThinkingTranslateSkipped {
				st.manualQueue[sha256.Sum256([]byte(seg.Text))] = struct{}{}
			}
		}
	}
	ch.translateMu.Unlock()
	ch.thinkingOriginalFlag(s.ID).Set(false)
	ch.thinkingTranslateRev.Update(func(v uint64) uint64 { return v + 1 })
}

func (ch *Chat) resolveThinkingSegments(c *ui.Context, s items.Step, running bool, cfg ThinkingTranslateConfig, locale string, hasCall bool) thinkingStepResolved {
	store := ch.thinkingTranslateStore()
	hasText := strings.TrimSpace(s.Text) != ""
	if !hasCall || !hasText || !cfg.Ready() {
		if cfg.Backend != "" {
			store.SyncConfig(cfg)
		}
		return thinkingStepResolved{locale: locale}
	}
	store.SyncConfig(cfg)
	rawSegs := thinktranslate.SplitThinkingSegments(s.Text, running)
	if len(rawSegs) == 0 {
		return thinkingStepResolved{locale: locale}
	}

	ch.translateMu.Lock()
	paused := ch.translatePaused
	st, cfgReset := ch.ensureThinkingStepStateLocked(s.ID, makeThinkingStepCfgKey(cfg, locale))
	ch.translateMu.Unlock()
	if cfgReset {
		if orig := ch.thinkingOriginal[s.ID]; orig != nil {
			orig.Set(false)
		}
	}

	var waitCtx context.Context
	var onDone func()
	if !paused {
		waitCtx = ch.ensureTranslateCtx()
		onDone = ch.thinkingTranslateDone(c, waitCtx)
	}

	outSegs := make([]resolvedThinkingSeg, len(rawSegs))
	segHashes := make([][32]byte, len(rawSegs))
	pendingHashes := map[[32]byte]struct{}{}
	eligibleCount := 0

	// 第一遍：读取各段当前状态并挂载仍在途段的等待者，统计当前唯一并发槽位。
	for i, seg := range rawSegs {
		rseg := resolvedThinkingSeg{
			text:        seg.Text,
			passthrough: seg.Passthrough,
			open:        seg.Open,
		}
		if !seg.Passthrough && !seg.Open && strings.TrimSpace(seg.Text) != "" {
			eligibleCount++
			segHashes[i] = sha256.Sum256([]byte(seg.Text))
			state, tr := store.Lookup(cfg, locale, seg.Text)
			if state == ThinkingTranslatePending {
				if !paused && waitCtx != nil && waitCtx.Err() == nil {
					state, tr = store.lookupOrStart(waitCtx, ch.thinkingTranslateOwner, cfg, locale, seg.Text, false, ch.TranslateThinking, onDone)
				}
				if state == ThinkingTranslatePending {
					pendingHashes[segHashes[i]] = struct{}{}
				}
			}
			rseg.state = state
			rseg.translation = tr
		}
		outSegs[i] = rseg
	}

	if eligibleCount == 0 {
		return thinkingStepResolved{
			showBar: false,
			locale:  locale,
			segs:    outSegs,
		}
	}

	// 第二遍：自上而下按单块最多 2 并发与 24k 自动预算推进待发段。
	inFlight := len(pendingHashes)
	autoRunesUsed := 0
	autoBudgetHit := false
	hasTranslated := false
	hasPending := false
	hasFailed := false
	hasSkipped := false
	hasUnqueuedManualIdle := false
	budgetExceeded := false
	startedHashes := map[[32]byte]struct{}{}

	canLaunch := func() bool {
		return !paused && waitCtx != nil && waitCtx.Err() == nil && inFlight < maxThinkingTranslateBlockConcurrency
	}

	launch := func(i int, h [32]byte, text string, manual bool) {
		if store.Start(waitCtx, ch.thinkingTranslateOwner, cfg, locale, text, manual, ch.TranslateThinking, onDone) {
			outSegs[i].state = ThinkingTranslatePending
			startedHashes[h] = struct{}{}
			if _, exists := pendingHashes[h]; !exists {
				pendingHashes[h] = struct{}{}
				inFlight++
			}
			hasPending = true
		}
	}

	for i, seg := range rawSegs {
		if seg.Passthrough || seg.Open || strings.TrimSpace(seg.Text) == "" {
			continue
		}
		h := segHashes[i]
		segRunes := utf8.RuneCountInString(seg.Text)
		if _, justStarted := startedHashes[h]; justStarted {
			outSegs[i].state = ThinkingTranslatePending
			autoRunesUsed += segRunes
			hasPending = true
			continue
		}
		cur := outSegs[i].state
		switch cur {
		case ThinkingTranslateTranslated:
			autoRunesUsed += segRunes
			hasTranslated = true
			ch.translateMu.Lock()
			delete(st.manualQueue, h)
			ch.translateMu.Unlock()
		case ThinkingTranslatePending:
			autoRunesUsed += segRunes
			hasPending = true
			ch.translateMu.Lock()
			delete(st.manualQueue, h)
			ch.translateMu.Unlock()
		case ThinkingTranslateFailed:
			autoRunesUsed += segRunes
			ch.translateMu.Lock()
			_, queued := st.manualQueue[h]
			if queued && canLaunch() {
				delete(st.manualQueue, h)
				ch.translateMu.Unlock()
				launch(i, h, seg.Text, true)
				continue
			}
			ch.translateMu.Unlock()
			hasFailed = true
		case ThinkingTranslateSkipped:
			autoRunesUsed += segRunes
			ch.translateMu.Lock()
			_, queued := st.manualQueue[h]
			if queued && canLaunch() {
				delete(st.manualQueue, h)
				ch.translateMu.Unlock()
				launch(i, h, seg.Text, true)
				continue
			}
			ch.translateMu.Unlock()
			hasSkipped = true
		case ThinkingTranslateIdle:
			ch.translateMu.Lock()
			_, queued := st.manualQueue[h]
			contAll := st.continueAll
			if queued {
				if canLaunch() {
					delete(st.manualQueue, h)
					ch.translateMu.Unlock()
					autoRunesUsed += segRunes
					launch(i, h, seg.Text, true)
					continue
				}
				ch.translateMu.Unlock()
				autoRunesUsed += segRunes
				continue
			}
			ch.translateMu.Unlock()

			if contAll {
				autoRunesUsed += segRunes
				if canLaunch() {
					launch(i, h, seg.Text, true)
				}
				continue
			}
			if !s.Live {
				hasUnqueuedManualIdle = true
				continue
			}
			if autoBudgetHit || autoRunesUsed+segRunes > thinktranslate.DefaultMaxAutoRunes {
				autoBudgetHit = true
				budgetExceeded = true
				continue
			}
			autoRunesUsed += segRunes
			if canLaunch() {
				launch(i, h, seg.Text, false)
			}
		}
	}

	// 严格单按钮 5 级互斥优先级：正在翻译… > 重试 > 继续翻译 > 原文/译文 > 翻译。
	action := thinkingBarTranslate
	switch {
	case hasPending:
		action = thinkingBarPending
	case hasFailed:
		action = thinkingBarRetry
	case budgetExceeded || (hasUnqueuedManualIdle && (hasTranslated || hasSkipped)):
		action = thinkingBarContinue
	case hasTranslated:
		action = thinkingBarToggle
	}

	return thinkingStepResolved{
		showBar:        true,
		action:         action,
		hasTranslated:  hasTranslated,
		hasPending:     hasPending,
		hasFailed:      hasFailed,
		budgetExceeded: budgetExceeded,
		locale:         locale,
		segs:           outSegs,
	}
}

type thinkingStepView struct {
	showOrig *ui.Signal[bool]
	resolved *ui.Memo[*thinkingStepResolved]
	trigger  func(thinkingTranslateBarAction)
}

func (tv thinkingStepView) hasControl() bool {
	return tv.resolved != nil && tv.resolved.Get().showBar
}

func (ch *Chat) bindThinkingStep(s items.Step, open *ui.Signal[bool]) thinkingStepView {
	c := ui.Current()
	window := viewstate.Changes()
	showOrig := ch.thinkingOriginalFlag(s.ID)
	running := s.Running()
	type translateInput struct {
		locale  string
		cfg     ThinkingTranslateConfig
		rev     uint64
		hasCall bool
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
	resolved := ui.NewMemo(func() *thinkingStepResolved {
		if open != nil && !open.Get() {
			return &thinkingStepResolved{}
		}
		in := input.Get()
		res := ch.resolveThinkingSegments(c, s, running, in.cfg, in.locale, in.hasCall)
		return &res
	})
	return thinkingStepView{
		showOrig: showOrig,
		resolved: resolved,
		trigger: func(act thinkingTranslateBarAction) {
			ch.triggerThinkingAction(c, s, running, act)
		},
	}
}

func (ch *Chat) thinkingTranslateHeaderControl(tv thinkingStepView) {
	if tv.resolved == nil {
		return
	}
	type barKey struct {
		showBar  bool
		action   thinkingTranslateBarAction
		showOrig bool
		locale   string
	}
	ui.DynamicOn(func() barKey {
		res := tv.resolved.Get()
		if !res.showBar {
			return barKey{}
		}
		return barKey{
			showBar:  true,
			action:   res.action,
			showOrig: tv.showOrig.Get(),
			locale:   res.locale,
		}
	}, func(bk barKey) {
		if !bk.showBar {
			return
		}
		ch.thinkingTranslateControl(bk.action, bk.showOrig, tv.showOrig, tv.trigger)
	})
}

func (ch *Chat) thinkingStepBody(s items.Step, tv thinkingStepView) {
	if tv.resolved == nil {
		ch.stepDetailView(s, s.Text)
		return
	}
	type segRenderKey struct {
		display string
		blank   bool
	}
	ui.DynamicOn(func() int {
		return len(tv.resolved.Get().segs)
	}, func(n int) {
		if n == 0 {
			ch.stepDetailView(s, s.Text)
			return
		}
		ch.SelectableContent(func() ui.Element {
			port := ui.Column().Style(style.Width(style.Fill), style.Gap(thinkingSegmentGap)).Selectable().CopyData(markdown.CopyData)
			port.Children(func() {
				for i := range n {
					idx := i
					ui.DynamicOn(func() segRenderKey {
						res := tv.resolved.Get()
						if idx >= len(res.segs) {
							return segRenderKey{blank: true}
						}
						seg := res.segs[idx]
						display := seg.text
						if !seg.passthrough && !seg.open && !tv.showOrig.Get() && seg.state == ThinkingTranslateTranslated && seg.translation != "" {
							display = seg.translation
						}
						return segRenderKey{
							display: display,
							blank:   strings.TrimSpace(display) == "",
						}
					}, func(rk segRenderKey) {
						if rk.blank {
							return
						}
						markdown.View(ch.preparedMarkdownFor("", rk.display, false), &ch.thinking).
							Key("thinking-seg-" + strconv.Itoa(idx)).
							Style(style.Width(style.Fill))
					})
				}
			})
			return port
		})
	})
}

// thinkingTranslateControl 画紧邻思考块标题折角右侧的独立翻译控件（对齐手机端 ThinkingTranslateControl）：
// 外层透明命中区铺满步骤标题行高（不撑高时间轴且与左侧折叠热区隔离），无底色或边框包裹，
// 可点态与加载态保持统一水平留白，仅以字重和中性灰度层次轻量区分。
func (ch *Chat) thinkingTranslateControl(action thinkingTranslateBarAction, showOrig bool, showOrigSig *ui.Signal[bool], triggerAction func(thinkingTranslateBarAction)) {
	k := widget.Of()
	if action == thinkingBarPending {
		label := locales.ChatThinkingTranslating()
		ui.Row().Key("thinking-translate-pending").Role(ui.RoleStatus).Label(label).
			Style(style.MinHeight(timelineRow), style.Padding(0, 8), style.Align(style.Center), style.NoShrink(true)).
			Children(func() {
				ui.Text(label).
					Style(style.FontSize(widget.SizeBodyXS), style.TextColor(k.Tertiary), style.SingleLine(true)).
					Unselectable()
			})
		return
	}
	var key, label string
	var onClick func()
	switch action {
	case thinkingBarRetry:
		key = "thinking-translate-retry"
		label = locales.CommonRetry()
		onClick = func() { triggerAction(thinkingBarRetry) }
	case thinkingBarContinue:
		key = "thinking-translate-continue"
		label = locales.ChatThinkingContinueTranslate()
		onClick = func() { triggerAction(thinkingBarContinue) }
	case thinkingBarToggle:
		key = "thinking-translate-toggle"
		label = locales.ChatThinkingShowOriginal()
		nextOrig := true
		if showOrig {
			label = locales.ChatThinkingShowTranslation()
			nextOrig = false
		}
		onClick = func() { showOrigSig.Set(nextOrig) }
	case thinkingBarTranslate:
		key = "thinking-translate-trigger"
		label = locales.ChatThinkingTranslate()
		onClick = func() { triggerAction(thinkingBarTranslate) }
	default:
		return
	}
	b := ui.ButtonBase().Key(key).Label(label).
		Style(
			style.MinHeight(timelineRow),
			style.Padding(0, 8),
			style.Justify(style.Center),
			style.Align(style.Center),
			style.NoShrink(true),
			style.TextColor(k.Secondary),
			style.Hover(style.TextColor(k.Text)),
			style.Disabled(style.TextColor(k.Tertiary)),
		).FocusRingOffset(-2).
		OnClick(func() {
			onClick()
			if ch.list != nil {
				ch.list.HoldPlace()
			}
		})
	widget.Surface{Shape: widget.ShapeControl}.PaintInteractive(b)
	b.Children(func() {
		ui.Text(label).Style(
			style.FontSize(widget.SizeBodyXS),
			style.FontWeight(style.Weight(widget.WeightLabel)),
			style.SingleLine(true),
		)
	})
}
