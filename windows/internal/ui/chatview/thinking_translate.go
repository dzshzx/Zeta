package chatview

import (
	"cmp"
	"container/list"
	"context"
	"crypto/sha256"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/dzshzx/Zeta/hub/chat/items"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/viewstate"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	defaultThinkingTranslateMaxEntries = 256
	defaultThinkingTranslateMaxBytes   = 4 << 20 // 4 MiB
	maxThinkingTranslateAttempts       = 1024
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

type thinkingTranslateCacheItem struct {
	key         ThinkingTranslateKey
	translation string
	bytes       int64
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
	maxEntries int
	maxBytes   int64
	usedBytes  int64
	entries    map[ThinkingTranslateKey]*list.Element
	order      *list.List // Front=MRU, Back=LRU
	attempts   map[thinkingTranslateAttemptKey]ThinkingTranslateState
	attemptOrd []thinkingTranslateAttemptKey
	inflight   map[thinkingTranslateAttemptKey]*thinkingTranslateFlight
	seen       map[string]thinkingTranslateSeenConfig
	backendGen map[string]uint64
	pending    sync.WaitGroup
}

// NewThinkingTranslateStore 创建思考块译文 LRU 缓存；maxEntries 或 maxBytes <= 0 时使用默认值（256 条 / 4 MiB）。
func NewThinkingTranslateStore(maxEntries int, maxBytes int64) *ThinkingTranslateStore {
	if maxEntries <= 0 {
		maxEntries = defaultThinkingTranslateMaxEntries
	}
	if maxBytes <= 0 {
		maxBytes = defaultThinkingTranslateMaxBytes
	}
	return &ThinkingTranslateStore{
		maxEntries: maxEntries,
		maxBytes:   maxBytes,
		entries:    map[ThinkingTranslateKey]*list.Element{},
		order:      list.New(),
		attempts:   map[thinkingTranslateAttemptKey]ThinkingTranslateState{},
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
	return s.maxEntries
}

// MaxBytes 返回译文总字节上限。
func (s *ThinkingTranslateStore) MaxBytes() int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.maxBytes
}

// Len 返回当前已缓存译文条数。
func (s *ThinkingTranslateStore) Len() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.order.Len()
}

// UsedBytes 返回当前已缓存译文总字节数。
func (s *ThinkingTranslateStore) UsedBytes() int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.usedBytes
}

// SyncConfig 同步主机配置并按需执行定向失效与在途取消。
func (s *ThinkingTranslateStore) SyncConfig(cfg ThinkingTranslateConfig) {
	if s == nil {
		return
	}
	s.mu.Lock()
	cancelList := s.syncConfigLocked(cfg.normalized())
	s.mu.Unlock()
	for _, cancel := range cancelList {
		cancel()
	}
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
	cancels := s.cancelBackendFlightsLocked(cfg.Backend)
	if endpointChanged {
		s.evictBackendEntriesLocked(cfg.Backend)
		s.evictBackendAttemptsLocked(cfg.Backend)
	} else if keyChanged || enabledNow {
		s.evictBackendAttemptsLocked(cfg.Backend)
	}
	return cancels
}

func (s *ThinkingTranslateStore) cancelBackendFlightsLocked(backend string) []context.CancelFunc {
	var cancels []context.CancelFunc
	for k, f := range s.inflight {
		if k.Backend != backend {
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

func (s *ThinkingTranslateStore) evictBackendEntriesLocked(backend string) {
	for el := s.order.Front(); el != nil; {
		next := el.Next()
		if el.Value.(*thinkingTranslateCacheItem).key.Backend == backend {
			s.removeLocked(el)
		}
		el = next
	}
}

func (s *ThinkingTranslateStore) evictBackendAttemptsLocked(backend string) {
	kept := s.attemptOrd[:0]
	for _, k := range s.attemptOrd {
		if k.Backend == backend {
			delete(s.attempts, k)
			continue
		}
		if _, ok := s.attempts[k]; ok {
			kept = append(kept, k)
		}
	}
	clear(s.attemptOrd[len(kept):])
	s.attemptOrd = kept
	for k := range s.attempts {
		if k.Backend == backend {
			delete(s.attempts, k)
		}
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
	if el, ok := s.entries[key]; ok {
		s.order.MoveToFront(el)
		tr := el.Value.(*thinkingTranslateCacheItem).translation
		s.mu.Unlock()
		for _, cancel := range cancels {
			cancel()
		}
		return ThinkingTranslateTranslated, tr
	}
	if _, ok := s.inflight[attemptKey]; ok {
		s.mu.Unlock()
		for _, cancel := range cancels {
			cancel()
		}
		return ThinkingTranslatePending, ""
	}
	st := s.attempts[attemptKey]
	s.mu.Unlock()
	for _, cancel := range cancels {
		cancel()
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
	if _, ok := s.entries[key]; ok {
		s.mu.Unlock()
		for _, cancel := range cancels {
			cancel()
		}
		return false
	}
	if !manual {
		if prev := s.attempts[attemptKey]; prev == ThinkingTranslateFailed || prev == ThinkingTranslateSkipped {
			s.mu.Unlock()
			for _, cancel := range cancels {
				cancel()
			}
			return false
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
		s.mu.Unlock()
		for _, cancel := range cancels {
			cancel()
		}
		return true
	}
	if manual {
		delete(s.attempts, attemptKey)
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
	s.mu.Unlock()
	for _, cancel := range cancels {
		cancel()
	}

	go s.runFlight(flight, key, cfg.Backend, targetLocale, text, call)
	return true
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
				if s.putLocked(key, res.Translation) {
					delete(s.attempts, f.key)
				} else {
					s.setAttemptLocked(f.key, ThinkingTranslateSkipped)
				}
			} else {
				s.setAttemptLocked(f.key, ThinkingTranslateFailed)
			}
		case res.Status == ThinkingTranslateStatusSkipped || res.Status == ThinkingTranslateStatusTooLong:
			s.setAttemptLocked(f.key, ThinkingTranslateSkipped)
		case res.Status == ThinkingTranslateStatusDisabled:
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

func (s *ThinkingTranslateStore) setAttemptLocked(k thinkingTranslateAttemptKey, st ThinkingTranslateState) {
	if _, exists := s.attempts[k]; !exists {
		s.attemptOrd = append(s.attemptOrd, k)
	}
	s.attempts[k] = st
	for len(s.attempts) > maxThinkingTranslateAttempts && len(s.attemptOrd) > 0 {
		old := s.attemptOrd[0]
		s.attemptOrd = s.attemptOrd[1:]
		delete(s.attempts, old)
	}
}

func (s *ThinkingTranslateStore) putLocked(key ThinkingTranslateKey, translation string) bool {
	size := int64(len(translation))
	if size <= 0 {
		size = 1
	}
	if size > s.maxBytes {
		if old, ok := s.entries[key]; ok {
			s.removeLocked(old)
		}
		return false
	}
	if el, ok := s.entries[key]; ok {
		it := el.Value.(*thinkingTranslateCacheItem)
		s.usedBytes -= it.bytes
		it.translation = translation
		it.bytes = size
		s.usedBytes += size
		s.order.MoveToFront(el)
	} else {
		it := &thinkingTranslateCacheItem{key: key, translation: translation, bytes: size}
		el := s.order.PushFront(it)
		s.entries[key] = el
		s.usedBytes += size
	}
	for (s.order.Len() > s.maxEntries || s.usedBytes > s.maxBytes) && s.order.Len() > 0 {
		s.removeLocked(s.order.Back())
	}
	return true
}

func (s *ThinkingTranslateStore) removeLocked(el *list.Element) {
	it := el.Value.(*thinkingTranslateCacheItem)
	s.usedBytes -= it.bytes
	if s.usedBytes < 0 {
		s.usedBytes = 0
	}
	delete(s.entries, it.key)
	s.order.Remove(el)
}

// Clear 取消全部在途请求并清空缓存与失败状态。
func (s *ThinkingTranslateStore) Clear() {
	if s == nil {
		return
	}
	s.mu.Lock()
	cancels := make([]context.CancelFunc, 0, len(s.inflight))
	for k, f := range s.inflight {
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
	for b := range s.backendGen {
		s.backendGen[b]++
	}
	clear(s.entries)
	s.order.Init()
	s.usedBytes = 0
	clear(s.attempts)
	s.attemptOrd = nil
	clear(s.seen)
	s.mu.Unlock()
	for _, cancel := range cancels {
		cancel()
	}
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

func (ch *Chat) startThinkingTranslate(c *ui.Context, cfg ThinkingTranslateConfig, targetLocale, text string, manual bool) bool {
	call := ch.TranslateThinking
	if call == nil {
		return false
	}
	waitCtx := ch.ensureTranslateCtx()
	store := ch.thinkingTranslateStore()
	return store.Start(waitCtx, ch.thinkingTranslateOwner, cfg, targetLocale, text, manual, call, func() {
		if waitCtx.Err() != nil {
			return
		}
		c.Post(func() {
			ch.thinkingTranslateRev.Update(func(v uint64) uint64 { return v + 1 })
			viewstate.Refresh()
		})
	})
}

func (ch *Chat) thinkingStepPanel(s items.Step) {
	c := ui.Current()
	window := viewstate.Changes()
	showOrig := ch.thinkingOriginalFlag(s.ID)
	type panelKey struct {
		text     string
		locale   string
		live     bool
		running  bool
		cfg      ThinkingTranslateConfig
		rev      uint64
		showOrig bool
		hasCall  bool
	}
	ui.DynamicOn(func() panelKey {
		window()
		rev := ch.thinkingTranslateRev.Get()
		cfg := ch.thinkingTranslateConfig()
		return panelKey{
			text:     s.Text,
			locale:   c.Locale(),
			live:     s.Live,
			running:  s.Running(),
			cfg:      cfg,
			rev:      rev,
			showOrig: showOrig.Get(),
			hasCall:  ch.TranslateThinking != nil,
		}
	}, func(pk panelKey) {
		if pk.running || !pk.hasCall || strings.TrimSpace(pk.text) == "" {
			ch.stepDetailView(s, pk.text)
			return
		}
		store := ch.thinkingTranslateStore()
		store.SyncConfig(pk.cfg)
		if !pk.cfg.Ready() {
			ch.stepDetailView(s, pk.text)
			return
		}
		st, translated := store.Lookup(pk.cfg, pk.locale, pk.text)
		if (st == ThinkingTranslateIdle && pk.live) || st == ThinkingTranslatePending {
			ch.startThinkingTranslate(c, pk.cfg, pk.locale, pk.text, false)
			st, translated = store.Lookup(pk.cfg, pk.locale, pk.text)
		}
		ch.thinkingTranslateBar(st, pk.showOrig, showOrig, func() {
			showOrig.Set(false)
			ch.startThinkingTranslate(c, pk.cfg, pk.locale, pk.text, true)
			ch.thinkingTranslateRev.Update(func(v uint64) uint64 { return v + 1 })
		})
		display := pk.text
		if st == ThinkingTranslateTranslated && !pk.showOrig && translated != "" {
			display = translated
		}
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
		case ThinkingTranslateFailed:
			widget.MutedTextButton(locales.CommonRetry()).Key("thinking-translate-retry").
				Style(style.Margin(0, 0, 0, -widget.TextButtonPadX)).
				OnClick(func() {
					triggerManual()
					if ch.list != nil {
						ch.list.HoldPlace()
					}
				})
		default:
			widget.MutedTextButton(locales.ChatThinkingTranslate()).Key("thinking-translate-trigger").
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
