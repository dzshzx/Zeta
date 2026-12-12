package hub

import (
	"context"
	"log"
	"slices"
	"strings"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/hub/settings"
)

// Pinned：会话 s 置顶了（核心报的，或本机设置里还没迁过去的）。
func (h *Hub) Pinned(s hostlink.Session) bool { return s.Pinned || h.pins.has(s) }

// PinnedKeys 返回当前所有置顶会话的键集合（合并核心已报置顶与本机待迁置顶，已去重排序）。
func (h *Hub) PinnedKeys() []string {
	seen := make(map[string]struct{}, len(h.pins.keys))
	for k := range h.pins.keys {
		if trimmed := strings.TrimSpace(k); trimmed != "" {
			seen[trimmed] = struct{}{}
		}
	}
	add := func(s hostlink.Session) {
		if s.Pinned && s.ID != "" {
			seen[settings.PinKey(s.Backend, s.ID)] = struct{}{}
		}
	}
	for _, s := range h.sessions {
		add(s)
	}
	for _, s := range h.search.extra {
		add(s)
	}
	out := make([]string, 0, len(seen))
	for k := range seen {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// TogglePin 置顶或取消置顶会话 s（sessions.pin）：只是标记，会话记录不动。置顶已归档会话时会一并取消归档，
// 使其显示在侧栏置顶区。移入目标分组时同时调整到分组开头（置顶区放首位；对话区里活动会话放首位，已结束会话放最后一个活动会话下方）。
// 界面先改，核心改完经 sessions.watch 推来；没改成时改回去，原因交给 failed（主线程上）。
// 取消置顶时本机设置里还没迁过去的那一项也删掉。
func (h *Hub) TogglePin(s hostlink.Session, failed func(error)) {
	if s.ID == "" {
		return
	}
	if cur, ok := h.Session(s.Backend, s.ID); ok {
		s = cur
	}
	nextPinned := !h.Pinned(s)
	var batch rankBatch
	if !s.Archived || nextPinned {
		batch = h.applyRankChanges(h.entryRankChanges(s, nextPinned))
	}
	h.setPinned(s, nextPinned, true, func() {
		batch.commit(h, failed)
	}, func(err error) {
		batch.revert(h)
		if failed != nil {
			failed(err)
		}
	})
}

func (h *Hub) setPinned(s hostlink.Session, pinned, allowUnarchive bool, onSuccess func(), onFail func(error)) {
	hadCorePin := s.Pinned
	if cur, ok := h.Session(s.Backend, s.ID); ok {
		hadCorePin = cur.Pinned
	}
	var localPinKey string
	if !pinned && h.pins.has(s) {
		localPinKey = settings.PinKey(s.Backend, s.ID)
		delete(h.pins.keys, localPinKey)
	}
	var unarchive bool
	var gen uint64
	if allowUnarchive {
		unarchive, gen = h.beginUnarchiveOnPin(s, pinned)
	}
	h.patch(s, func(x *hostlink.Session) {
		x.Pinned = pinned
		if unarchive {
			x.Archived = false
		}
	})
	core := h.sessionsCall(s.Backend)
	h.background(sessionsTimeout, func(ctx context.Context) func() {
		pinErr := core.PinSession(ctx, s.ID, pinned)
		err := pinErr
		if err == nil && unarchive {
			err = core.ArchiveSession(ctx, s.ID, false)
		}
		return func() {
			h.finishSetPinned(s, pinned, hadCorePin, localPinKey, unarchive, gen, pinErr, err, onSuccess, onFail)
		}
	})
}

func (h *Hub) beginUnarchiveOnPin(s hostlink.Session, pinned bool) (bool, uint64) {
	if !pinned {
		return false, 0
	}
	archived := s.Archived
	if cur, ok := h.Session(s.Backend, s.ID); ok {
		archived = cur.Archived
	}
	key := Key(s)
	if !archived && h.unarchiving[key] <= 0 {
		return false, 0
	}
	h.archiveGen[key]++
	h.unarchiving[key]++
	return true, h.archiveGen[key]
}

func (h *Hub) finishSetPinned(
	s hostlink.Session,
	pinned, hadCorePin bool,
	localPinKey string,
	unarchive bool,
	gen uint64,
	pinErr, err error,
	onSuccess func(),
	onFail func(error),
) {
	key := Key(s)
	if unarchive {
		h.unarchiving[key]--
		if h.unarchiving[key] <= 0 {
			delete(h.unarchiving, key)
		}
	}
	if pinErr == nil && localPinKey != "" {
		logSave(h.settings.SetPins(slices.DeleteFunc(h.settings.Pins(), func(k string) bool { return k == localPinKey })))
	}
	if err == nil {
		if onSuccess != nil {
			onSuccess()
		}
		return
	}
	if pinErr != nil && localPinKey != "" {
		h.pins.keys[localPinKey] = true
	}
	revertArchive := unarchive && h.archiveGen[key] == gen
	h.patch(s, func(x *hostlink.Session) {
		if pinErr != nil && x.Pinned == pinned && x.Pinned != hadCorePin {
			x.Pinned = hadCorePin
		}
		if revertArchive && !x.Archived {
			x.Archived = true
		}
	})
	if onFail != nil {
		onFail(err)
	}
}

type localPins struct {
	keys    map[string]bool
	tried   map[string]bool
	greeted map[string]bool
}

func loadPins(s *settings.Settings) localPins {
	p := localPins{keys: map[string]bool{}, tried: map[string]bool{}, greeted: map[string]bool{}}
	for _, k := range s.Pins() {
		p.keys[k] = true
	}
	return p
}

// SyncPins 用外部（如备份恢复）同步过来的置顶清单替换本机待迁置顶并保存；
// 已收到招呼且仍在订阅中的设备随即向核心迁移，界面立即可见最新置顶状态。
func (h *Hub) SyncPins(pins []string) error {
	clean := normalizePins(pins)
	if err := h.settings.SetPins(clean); err != nil {
		return err
	}
	next := make(map[string]bool, len(clean))
	for _, k := range clean {
		next[k] = true
	}
	h.pins.keys = next
	h.pins.tried = map[string]bool{}
	h.changed()
	for id := range h.pins.greeted {
		if _, watched := h.watches[id]; watched {
			h.migratePins(id)
		}
	}
	return nil
}

func normalizePins(pins []string) []string {
	out := make([]string, 0, len(pins))
	for _, raw := range pins {
		if k := strings.TrimSpace(raw); k != "" {
			out = append(out, k)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

func (p localPins) has(s hostlink.Session) bool {
	if len(p.keys) == 0 {
		return false
	}
	return p.keys[settings.PinKey(s.Backend, s.ID)]
}

func (h *Hub) migratePins(id string) {
	if h.pins.tried[id] {
		return
	}
	prefix := settings.PinKey(id, "")
	var list []hostlink.Session
	for k := range h.pins.keys {
		if prefix == "" && strings.Contains(k, "/") {
			continue
		}
		if sid, ok := strings.CutPrefix(k, prefix); ok && sid != "" {
			list = append(list, hostlink.Session{Backend: id, ID: sid})
		}
	}
	if len(list) == 0 {
		return
	}
	slices.SortFunc(list, func(a, b hostlink.Session) int { return strings.Compare(a.ID, b.ID) })
	h.pins.tried[id] = true
	core := h.sessionsCall(id)
	h.background(sessionsTimeout, func(ctx context.Context) func() {
		errs := fanOut(list, func(s hostlink.Session) error { return core.PinSession(ctx, s.ID, true) })
		return func() {
			var done []string
			for i, err := range errs {
				s := list[i]
				code, _ := hostlink.ReplyCode(err)
				switch {
				case err == nil:
					h.patch(s, func(x *hostlink.Session) { x.Pinned = true })
				case code != sessionproto.CodeNoSession:
					log.Printf("zeta: 置顶没迁到「%s」：%v", h.Name(id), err)
					continue
				}
				done = append(done, s.ID)
			}
			h.dropLocalPins(id, done)
		}
	})
}

func (h *Hub) dropLocalPins(id string, sessions []string) {
	drop := map[string]bool{}
	for _, sid := range sessions {
		if k := settings.PinKey(id, sid); h.pins.keys[k] {
			drop[k] = true
			delete(h.pins.keys, k)
		}
	}
	if len(drop) == 0 {
		return
	}
	h.changed()
	logSave(h.settings.SetPins(slices.DeleteFunc(h.settings.Pins(), func(k string) bool { return drop[k] })))
}
