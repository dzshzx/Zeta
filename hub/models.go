package hub

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/hub/chat"
	"github.com/dzshzx/Zeta/hub/chat/items"
	"github.com/egoist/mygo/i18n"
)

const (
	ModelsTimeout = time.Minute
	ModelsTTL     = 5 * time.Minute
	ModelsRetry   = 30 * time.Second
)

// ModelCatalogReady 判断一次 ModelCatalog 拉取结果是否可用（无错，或已识别出中转名）。
func ModelCatalogReady(catalog coreapi.ModelCatalog, err error) bool {
	return err == nil || catalog.Relay != ""
}

// ModelCatalogTTL 返回本次模型目录结果的有效期：未就绪或中转未返回模型列表时短间隔重试。
func ModelCatalogTTL(ready bool, catalog coreapi.ModelCatalog) time.Duration {
	if !ready || (catalog.Relay != "" && len(catalog.Models) == 0) {
		return ModelsRetry
	}
	return ModelsTTL
}

// ModelCatalogFresh 判断缓存的模型目录在 now 时刻是否仍在有效期内。
func ModelCatalogFresh(ready bool, catalog coreapi.ModelCatalog, readAt, now time.Time) bool {
	if readAt.IsZero() {
		return false
	}
	return now.Sub(readAt) < ModelCatalogTTL(ready, catalog)
}

type modelKey struct {
	backend string
	harness string
}

// ModelHarness 是某份模型来源对应的工具自报清单实例。
// 同一来源定期重查时保留同一实例；切过中转或重建来源时换新实例，防止切换前对话的清单写回新来源。
type ModelHarness struct {
	list []chat.ModelOption
}

// ModelSource 对应一台设备上某个工具（规范化后的 harness）的模型来源缓存：
// 包含中转/目录（config.models.read）与工具自报清单（来自活跃对话或临时 conv.prepare 探测）。
// 同一来源到期重查时原地更新；换了连接或账号设置（ModelRevision）时换新对象，旧请求只能写回旧对象。
// 所有读写均在 Hub 主线程进行，后台请求通过 Hub 注入的 run/post 调度。
type ModelSource struct {
	hub           *Hub
	backend       string
	remote        *Remote
	tool          string
	revision      uint64
	key           string
	ready         bool
	pending       bool
	catalog       coreapi.ModelCatalog
	catalogOpts   []chat.ModelOption
	harness       *ModelHarness
	probing       bool
	readAt        time.Time
	gen           uint64
	rereadFor     map[string]bool
	rereading     bool
	rereadPending bool // 目录请求在途期间清空了默认模型，待本次回包后立即补读一次最新目录

	catalogDone chan struct{}
	probeDone   chan struct{}
}

func (h *Hub) nowTime() time.Time {
	if h.Now != nil {
		return h.Now()
	}
	return time.Now()
}

// ModelSource 取设备 backend 上工具 tool 当前连接的模型来源缓存，必要时发起后台刷新。仅在主线程调用。
func (h *Hub) ModelSource(backend, tool string, reopen bool) *ModelSource {
	return h.ModelSourceFor(backend, tool, h.Remote(backend), reopen)
}

// ModelSourceFor 取设备 backend 上工具 tool 在连接 r 下的模型来源缓存，必要时发起后台 config.models.read。
// r 为 nil 时清除对应缓存并返回 nil；仅在主线程调用。
func (h *Hub) ModelSourceFor(backend, tool string, r *Remote, reopen bool) *ModelSource {
	parsed, err := sessionproto.ParseHarness(tool)
	if err != nil {
		return nil
	}
	tool = parsed
	k := modelKey{backend: backend, harness: tool}
	if r == nil {
		if _, ok := h.modelLists[k]; ok {
			delete(h.modelLists, k)
			h.revs.Models++
		}
		return nil
	}
	s := h.modelLists[k]
	switch {
	case !s.Current(r):
		h.modelSeq++
		s = &ModelSource{
			hub:      h,
			backend:  backend,
			remote:   r,
			tool:     tool,
			revision: r.AccountsFor(tool).ModelRevision(),
			key:      fmt.Sprintf("model/%s:%s/%d", backend, tool, h.modelSeq),
			harness:  &ModelHarness{},
		}
		if h.modelLists == nil {
			h.modelLists = map[modelKey]*ModelSource{}
		}
		h.modelLists[k] = s
		h.revs.Models++
	case s.reuse(h.nowTime(), reopen):
		return s
	case s.catalog.Relay != "":
		s.harness = &ModelHarness{}
		s.gen++
		h.revs.Models++
	}
	h.readModelCatalog(s)
	return s
}

// CachedModelSource 返回已缓存的模型来源，不触发网络请求；仅在主线程调用。
func (h *Hub) CachedModelSource(backend, tool string) *ModelSource {
	if backend == "" || h.modelLists == nil {
		return nil
	}
	parsed, err := sessionproto.ParseHarness(tool)
	if err != nil {
		return nil
	}
	s := h.modelLists[modelKey{backend: backend, harness: parsed}]
	if s != nil && !s.Current(s.remote) {
		return nil
	}
	return s
}

// ModelLists 返回用于解析模型显示名的有序候选清单（对话已报清单优先，其次缓存的工具与目录清单），不触发网络请求。
func (h *Hub) ModelLists(backend, tool string, reported []chat.ModelOption) [][]chat.ModelOption {
	return h.CachedModelSource(backend, tool).ModelLists(reported)
}

// ModelsPending 报告当前是否有尚未完成的模型目录后台请求。仅在主线程调用。
func (h *Hub) ModelsPending() bool {
	for _, s := range h.modelLists {
		if s.pending {
			return true
		}
	}
	return false
}

// ForgetModels 丢掉设备 backend 下所有工具的模型来源缓存。仅在主线程调用。
func (h *Hub) ForgetModels(backend string) {
	removed := false
	for k := range h.modelLists {
		if k.backend == backend {
			delete(h.modelLists, k)
			removed = true
		}
	}
	if removed {
		h.revs.Models++
	}
}

// SyncDefaults 在配置页保存设备默认项后，同步更新对应当前来源缓存的默认模型与默认思考强度并递增版本号；
// 仅当默认模型被显式清空回工具内置默认（modelCleared=true）时触发重读目录，以回填工具真实的内置默认模型。仅在主线程调用。
func (h *Hub) SyncDefaults(backend, tool string, r *Remote, d coreapi.Defaults, modelCleared bool) {
	s := h.CachedModelSource(backend, tool)
	if !s.Current(r) {
		return
	}
	var efforts map[string]string
	for _, v := range d.Efforts {
		if v.Model != "" && v.Level != "" {
			if efforts == nil {
				efforts = map[string]string{}
			}
			efforts[v.Model] = v.Level
		}
	}
	nextModel := s.catalog.Model
	if d.Model != "" {
		nextModel = d.Model
	} else if modelCleared {
		nextModel = ""
		if s.catalog.Relay == "" && len(s.catalog.Models) > 0 && chat.CatalogIsList(s.tool) {
			nextModel = s.catalog.Models[0].ID
		}
	}
	if s.catalog.Relay == "" && nextModel != "" && d.Effort != "" && len(efforts) == 0 && !h.Harness(s.backend, s.tool).Caps.EffortStandalone {
		efforts = map[string]string{nextModel: d.Effort}
	}
	changed := s.catalog.Model != nextModel || s.catalog.Effort != d.Effort || !maps.Equal(s.catalog.ModelEfforts, efforts)
	if changed {
		s.catalog.Model = nextModel
		s.catalog.Effort = d.Effort
		s.catalog.ModelEfforts = efforts
		s.gen++
		h.revs.Models++
	}
	if modelCleared {
		if s.pending {
			s.rereadPending = true
		} else {
			h.readModelCatalog(s)
		}
	}
}

func (h *Hub) readModelCatalog(s *ModelSource) {
	s.pending = true
	done := make(chan struct{})
	s.catalogDone = done
	h.fetchModelCatalog(s, done)
}

func (h *Hub) fetchModelCatalog(s *ModelSource, done chan struct{}) {
	core := s.remote.CoreFor(s.tool)
	h.run(func() {
		ctx, cancel := context.WithTimeout(context.Background(), ModelsTimeout)
		defer cancel()
		catalog, err := core.ModelCatalog(ctx)
		h.post(func() {
			if s.rereadPending {
				s.rereadPending = false
				s.rereading = false
				if h.modelLists[modelKey{backend: s.backend, harness: s.tool}] == s && s.Current(s.remote) {
					h.fetchModelCatalog(s, done)
					return
				}
			}
			s.setCatalog(catalog, err, h.nowTime())
			if s.catalogDone == done {
				s.catalogDone = nil
			}
			close(done)
		})
	})
}

// Key 返回模型来源的稳定唯一键。
func (s *ModelSource) Key() string {
	if s == nil {
		return ""
	}
	return s.key
}

// Tool 返回规范化后的工具名。
func (s *ModelSource) Tool() string {
	if s == nil {
		return ""
	}
	return s.tool
}

func (s *ModelSource) Ready() bool { return s != nil && s.ready }

func (s *ModelSource) Pending() bool { return s != nil && s.pending }

// Probing 报告是否正在后台通过临时对话探测工具模型清单。
func (s *ModelSource) Probing() bool { return s != nil && s.probing }

// Gen 返回可选模型或默认模型的变化版本号。
func (s *ModelSource) Gen() uint64 {
	if s == nil {
		return 0
	}
	return s.gen
}

func (s *ModelSource) Catalog() coreapi.ModelCatalog {
	if s == nil {
		return coreapi.ModelCatalog{}
	}
	return s.catalog
}

// HarnessModels 返回工具自报的模型清单。
func (s *ModelSource) HarnessModels() []chat.ModelOption {
	if s == nil || s.harness == nil {
		return nil
	}
	return s.harness.list
}

// AccountWorking 报告该设备该工具当前是否正在切换或保存账号。
func (s *ModelSource) AccountWorking() bool {
	return s != nil && s.remote != nil && s.remote.AccountsFor(s.tool).Working() != ""
}

// Available 报告模型来源已就绪且账号未在切换中。
func (s *ModelSource) Available() bool {
	return s != nil && s.ready && !s.AccountWorking()
}

// Current 报告 s 是否仍对应连接 r 及当前的账号模型版本。
func (s *ModelSource) Current(r *Remote) bool {
	return s != nil && r != nil && s.remote == r && s.revision == r.AccountsFor(s.tool).ModelRevision()
}

// CatalogDone 返回当前在途模型目录请求的完成通知通道；无在途请求时返回 nil。
func (s *ModelSource) CatalogDone() <-chan struct{} {
	if s == nil || !s.pending {
		return nil
	}
	return s.catalogDone
}

func (s *ModelSource) reuse(now time.Time, reopen bool) bool {
	if s.pending {
		return true
	}
	if reopen && (!s.ready || s.catalog.Relay != "") {
		return false
	}
	return ModelCatalogFresh(s.ready, s.catalog, s.readAt, now)
}

func (s *ModelSource) setCatalog(catalog coreapi.ModelCatalog, err error, at time.Time) {
	if s.rereading {
		s.rereading = false
		if err != nil && s.ready {
			s.pending = false
			return
		}
	}
	s.catalog = catalog
	s.catalogOpts = chat.CatalogModelOptions(catalog.Models)
	s.ready, s.pending, s.readAt = ModelCatalogReady(catalog, err), false, at
	if s.catalogIsList() {
		s.setHarness(s.catalogOpts)
	}
	s.gen++
	if s.hub != nil {
		s.hub.revs.Models++
	}
}

func equalBoolPtr(a, b *bool) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

func (s *ModelSource) setHarness(list []chat.ModelOption) {
	h := s.harness
	if slices.EqualFunc(h.list, list, func(a, b chat.ModelOption) bool {
		return a.Value == b.Value && a.DisplayName == b.DisplayName && a.Description == b.Description &&
			a.ResolvedModel == b.ResolvedModel && a.DefaultEffort == b.DefaultEffort &&
			equalBoolPtr(a.SupportsEffort, b.SupportsEffort) &&
			equalBoolPtr(a.SupportsFastMode, b.SupportsFastMode) &&
			slices.Equal(a.SupportedEffortLevels, b.SupportedEffortLevels) &&
			slices.Equal(a.SpeedTiers, b.SpeedTiers)
	}) {
		return
	}
	h.list = list
	s.gen++
	if s.hub != nil {
		s.hub.revs.Models++
	}
}

// ObserveConversation 在对话工具与当前来源匹配时绑定 token，并在非中转且 token 仍指向当前来源时采纳工具自报的模型清单；
// 目录即工具清单的工具（catalogIsList）不采纳，只在对不上时重读目录。
// token 可为 nil（调用方不按对话跟踪来源切换时）。
func (s *ModelSource) ObserveConversation(token **ModelHarness, tool string, reported []chat.ModelOption) {
	parsed, err := sessionproto.ParseHarness(tool)
	if s == nil || err != nil || parsed != s.tool {
		return
	}
	if token != nil {
		if *token == nil {
			*token = s.harness
		}
		if *token != s.harness {
			return
		}
	}
	if !s.ready || s.catalog.Relay != "" || len(reported) == 0 {
		return
	}
	if s.catalogIsList() {
		s.rereadIfDiffers(reported)
		return
	}
	s.setHarness(reported)
}

func (s *ModelSource) rereadIfDiffers(reported []chat.ModelOption) {
	if s.pending || s.hub == nil {
		return
	}
	if slices.EqualFunc(reported, s.harness.list, func(a, b chat.ModelOption) bool {
		return a.Value == b.Value && a.DefaultEffort == b.DefaultEffort && slices.Equal(a.SupportedEffortLevels, b.SupportedEffortLevels) && slices.Equal(a.SpeedTiers, b.SpeedTiers)
	}) {
		return
	}
	key := modelSetKey(reported)
	if key == modelSetKey(s.harness.list) || s.rereadFor[key] {
		return
	}
	if s.rereadFor == nil {
		s.rereadFor = map[string]bool{}
	}
	s.rereadFor[key] = true
	s.rereading = true
	s.hub.readModelCatalog(s)
}

func modelSetKey(list []chat.ModelOption) string {
	values := make([]string, len(list))
	for i, m := range list {
		values[i] = strings.Join([]string{m.Value, m.DefaultEffort, strings.Join(m.SupportedEffortLevels, ","), strings.Join(m.SpeedTiers, ",")}, " ")
	}
	slices.Sort(values)
	return strings.Join(values, "\n")
}

func (s *ModelSource) catalogIsList() bool {
	return s.catalog.Relay == "" && len(s.catalogOpts) > 0 && chat.CatalogIsList(s.tool)
}

// Probe 在无中转且尚无工具自报模型清单时，通过临时 conv.prepare 探测设备上的模型清单。
// 发起或复用在途探测时返回完成通知通道（即使同步调度已完成也返回已关闭通道）；无需探测时返回 nil。
func (s *ModelSource) Probe(cwd string) <-chan struct{} {
	if s == nil || !s.Available() || s.catalog.Relay != "" || len(s.harness.list) > 0 {
		return nil
	}
	if s.probing {
		return s.probeDone
	}
	s.probing = true
	done := make(chan struct{})
	s.probeDone = done
	remote, tool, h := s.remote, s.tool, s.hub
	h.run(func() {
		ctx, cancel := context.WithTimeout(context.Background(), ModelsTimeout)
		defer cancel()
		list, err := remote.ModelsFor(ctx, cwd, tool)
		h.post(func() {
			s.probing = false
			if s.probeDone == done {
				s.probeDone = nil
			}
			if err == nil && len(s.harness.list) == 0 {
				s.setHarness(list)
			}
			close(done)
		})
	})
	return done
}

// Choices 返回分好两层（latest、older）的可选模型。
func (s *ModelSource) Choices() (latest, older []chat.ModelOption) {
	if s == nil || !s.ready {
		return nil, nil
	}
	return chat.ResolveModelOptions(s.catalog, s.harness.list, s.tool)
}

// BuildChoices 返回设置页默认模型下拉选项列表。
func (s *ModelSource) BuildChoices() []chat.ModelChoice {
	latest, older := s.Choices()
	return chat.BuildModelChoices(latest, older)
}

// BuildMenu 计算输入栏模型菜单投影（s 为 nil 时按 tool 与 state 生成未就绪菜单）。
func (s *ModelSource) BuildMenu(tool string, state chat.State) chat.ModelMenuSpec {
	if parsed, err := sessionproto.ParseHarness(tool); err == nil {
		tool = parsed
	}
	in := chat.ModelMenuInput{State: state, Tool: tool}
	if s != nil {
		in.Tool = s.tool
		in.Catalog = s.catalog
		in.HarnessModels = s.harness.list
		in.Ready = s.ready
		in.AccountWorking = s.AccountWorking()
	}
	return chat.BuildModelMenu(in)
}

// ModelLists 返回用于解析模型显示名的有序候选清单（对话已报清单优先，其次缓存的工具与目录清单）。
func (s *ModelSource) ModelLists(reported []chat.ModelOption) [][]chat.ModelOption {
	var lists [][]chat.ModelOption
	if len(reported) > 0 {
		lists = append(lists, reported)
	}
	if s == nil {
		return lists
	}
	if s.harness != nil && len(s.harness.list) > 0 {
		lists = append(lists, s.harness.list)
	}
	if len(s.catalogOpts) > 0 {
		lists = append(lists, s.catalogOpts)
	}
	return lists
}

// ModelsFor 问这台设备上指定 harness 名称对应的模型清单：开一个不发消息的临时对话调 conv.prepare 等清单推来。
func (r *Remote) ModelsFor(ctx context.Context, cwd, harness string) ([]chat.ModelOption, error) {
	parsed, err := sessionproto.ParseHarness(harness)
	if err != nil {
		return nil, err
	}
	conv, err := r.conn.client.Open(ctx, chat.Spec{Cwd: cwd, Harness: parsed})
	if err != nil {
		return nil, err
	}
	defer func() {
		done, cancel := context.WithTimeout(context.WithoutCancel(ctx), chat.OpenTimeout)
		defer cancel()
		_ = conv.End(done)
		_ = conv.Close(done)
	}()
	if err := conv.Prepare(ctx); err != nil {
		return nil, err
	}
	var failed string
	err = conv.Wait(ctx, func(s chat.State, list []items.Item) bool {
		for _, it := range list {
			if it.Kind == items.Notice && it.Code == "noticeStartFailed" {
				failed = it.Said(i18n.Locale())
			}
		}
		return len(s.Models) > 0 || failed != ""
	})
	switch {
	case err != nil:
		return nil, err
	case failed != "":
		return nil, errors.New(failed)
	}
	return conv.State().Models, nil
}
