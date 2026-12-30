package hub

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"log"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/client/sshlink"
	"github.com/dzshzx/Zeta/helper/coreapi"
	corelocales "github.com/dzshzx/Zeta/helper/locales"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/hub/locales"
	"github.com/egoist/mygo/i18n"
)

const sessionsTimeout = 2 * time.Minute

func (h *Hub) sessionsCall(backend string) *coreapi.Client {
	return coreapi.New(connCaller{h: h, backend: backend, conn: h.chatConn(backend)})
}

type connCaller struct {
	h       *Hub
	backend string
	conn    *chatConn
}

func (c connCaller) Call(ctx context.Context, method string, params map[string]any) (json.RawMessage, error) {
	raw, err := c.conn.Call(ctx, method, params)
	if _, replied := hostlink.ReplyCode(err); err != nil && !replied {
		c.h.post(func() { c.h.dropDeadConn(c.backend, c.conn) })
	}
	return raw, err
}

func callers(list []hostlink.Session, open func(backend string) *coreapi.Client) map[string]*coreapi.Client {
	calls := map[string]*coreapi.Client{}
	for _, s := range list {
		if calls[s.Backend] == nil {
			calls[s.Backend] = open(s.Backend)
		}
	}
	return calls
}

func (h *Hub) background(timeout time.Duration, work func(ctx context.Context) func()) {
	h.run(func() {
		ctx := context.Background()
		if timeout > 0 {
			var cancel context.CancelFunc
			ctx, cancel = context.WithTimeout(ctx, timeout)
			defer cancel()
		}
		if then := work(ctx); then != nil {
			h.post(then)
		}
	})
}

func sameSession(a, b hostlink.Session) bool { return a.Backend == b.Backend && a.ID == b.ID }

func (h *Hub) patch(s hostlink.Session, change func(x *hostlink.Session)) {
	h.updateCopies(s, change, true)
}

func (h *Hub) updateCopies(s hostlink.Session, change func(x *hostlink.Session), notify bool) {
	for i := range h.sessions {
		if sameSession(h.sessions[i], s) {
			change(&h.sessions[i])
		}
	}
	key := Key(s)
	if extra, ok := h.search.extra[key]; ok {
		change(&extra)
		h.search.extra[key] = extra
	}
	for _, e := range h.convs.entries {
		if !sameSession(e.session, s) {
			if s.ID == "" || e.backend != s.Backend || e.sessionID() != s.ID {
				continue
			}
			if e.session.ID == "" {
				e.session.Backend = cmp.Or(e.session.Backend, e.backend, s.Backend)
				e.session.ID = s.ID
			} else {
				e.session = e.resolvedSessionFor(s.ID)
			}
		}
		change(&e.session)
		if notify {
			e.touchMeta()
		}
	}
	if notify {
		if _, isUnread := h.unreadEntry(s.Backend, s.ID); isUnread || h.activity[s.Backend][s.ID].State != "" || h.showing(s.Backend, s.ID) {
			h.revs.Side++
		}
		h.changed()
	}
}

func (h *Hub) forget(s hostlink.Session) (restore func()) {
	same := func(x hostlink.Session) bool { return sameSession(x, s) }
	at := slices.IndexFunc(h.sessions, same)
	key := Key(s)
	entry, hadEntry := h.readState[s.Backend][s.ID]
	pending, hadPending := h.pendingRead[key]
	alerted, hadAlerted := h.lastAlertedTurnEnd[key]
	query := h.needle()
	var old hostlink.Session
	if at >= 0 {
		old = h.sessions[at]
		h.sessions = slices.Delete(h.sessions, at, at+1)
	}
	oldExtra, hadExtra := h.search.extra[key]
	if hadExtra {
		delete(h.search.extra, key)
	}
	if hadEntry {
		delete(h.readState[s.Backend], s.ID)
	}
	if hadPending {
		delete(h.pendingRead, key)
	}
	if hadAlerted {
		delete(h.lastAlertedTurnEnd, key)
	}
	if hadEntry || hadPending {
		h.revs.Side++
	}
	h.changed()
	return func() {
		restored := false
		if at >= 0 && !slices.ContainsFunc(h.sessions, same) {
			h.sessions = slices.Insert(h.sessions, min(at, len(h.sessions)), old)
			restored = true
		}
		if hadExtra && h.needle() == query && h.search.extra != nil && !slices.ContainsFunc(h.sessions, same) {
			h.search.extra[key] = oldExtra
			restored = true
		}
		if h.hostIndex(s.Backend) >= 0 {
			if hadEntry {
				if h.readState[s.Backend] == nil {
					h.readState[s.Backend] = map[string]hostlink.ReadStateEntry{}
				}
				if _, exists := h.readState[s.Backend][s.ID]; !exists {
					h.readState[s.Backend][s.ID] = entry
					h.revs.Side++
					restored = true
				}
			}
			if hadPending && h.pendingRead[key] < pending {
				h.pendingRead[key] = pending
				h.revs.Side++
				restored = true
			}
			if hadAlerted && h.lastAlertedTurnEnd[key] < alerted {
				h.lastAlertedTurnEnd[key] = alerted
			}
		}
		if restored {
			h.changed()
		}
	}
}

// Rename 给会话 s 改名（sessions.rename；核心里开着它的对话，标题由核心跟着改）。先显示 title 原样，核心答了换成它实际写下的
// （空白压过、截过的）；没改成时改回去，原因交给 failed（主线程上）。title 是空白时什么也不做。
func (h *Hub) Rename(s hostlink.Session, title string, failed func(error)) {
	if strings.TrimSpace(title) == "" || s.ID == "" {
		return
	}
	old := s.Title
	h.patch(s, func(x *hostlink.Session) { x.Title = title })
	core := h.sessionsCall(s.Backend)
	h.background(sessionsTimeout, func(ctx context.Context) func() {
		written, err := core.RenameSession(ctx, s.ID, title)
		return func() {
			h.patch(s, func(x *hostlink.Session) {
				switch {
				case x.Title != title:
				case err != nil:
					x.Title = old
				default:
					x.Title = written
				}
			})
			if err != nil {
				failed(err)
			}
		}
	})
}

// SetArchived 归档（archived 为真）或取消归档 list：只是列表里显不显示，会话记录不动。
// 归档的里面有聊天窗格正开着的，聊天窗格关掉它（还在进行的在核心里接着跑完）；取消归档时移到目标分组开头（规则同 TogglePin）。
// 没改成的改回去，原因交给 failed。
func (h *Hub) SetArchived(list []hostlink.Session, archived bool, failed func(error)) {
	list = h.archiveTargets(list, archived)
	if len(list) == 0 {
		return
	}
	var batch rankBatch
	if !archived {
		batch = h.applyRankChanges(h.batchEntryRankChanges(list, h.Pinned))
	}
	gens := h.markArchivedOptimistic(list, archived)
	failedKeys := map[string]bool{}
	succeeded := 0
	h.eachDone(list, func(ctx context.Context, core *coreapi.Client, s hostlink.Session) error {
		return core.ArchiveSession(ctx, s.ID, archived)
	}, func(s hostlink.Session, err error) {
		if err != nil {
			key := Key(s)
			failedKeys[key] = true
			h.revertArchived(s, archived, gens[key], batch)
			return
		}
		succeeded++
	}, func(err error) {
		h.finishUnarchiveOrder(batch, failedKeys, succeeded, failed)
		if err != nil && failed != nil {
			failed(err)
		}
	})
}

func (h *Hub) archiveTargets(list []hostlink.Session, archived bool) []hostlink.Session {
	seen := make(map[string]bool, len(list))
	out := make([]hostlink.Session, 0, len(list))
	for _, s := range list {
		if s.ID == "" {
			continue
		}
		if cur, ok := h.Session(s.Backend, s.ID); ok {
			s = cur
		}
		if s.Archived == archived || seen[Key(s)] {
			continue
		}
		seen[Key(s)] = true
		out = append(out, s)
	}
	return out
}

func (h *Hub) markArchivedOptimistic(list []hostlink.Session, archived bool) map[string]uint64 {
	gens := make(map[string]uint64, len(list))
	for _, s := range list {
		if archived && h.showing(s.Backend, s.ID) {
			h.defocusCurrent()
		}
		if archived {
			if _, unread := h.unreadEntry(s.Backend, s.ID); unread {
				h.emitSessionRead(s.Backend, s.ID)
				h.revs.Side++
			}
		}
		key := Key(s)
		h.archiveGen[key]++
		gens[key] = h.archiveGen[key]
		h.patch(s, func(x *hostlink.Session) { x.Archived = archived })
	}
	return gens
}

func (h *Hub) revertArchived(s hostlink.Session, archived bool, gen uint64, batch rankBatch) {
	key := Key(s)
	if h.archiveGen[key] == gen {
		h.patch(s, func(x *hostlink.Session) {
			if x.Archived == archived {
				x.Archived = !archived
			}
		})
	}
	batch.revertOne(h, s)
}

func (h *Hub) finishUnarchiveOrder(batch rankBatch, failedKeys map[string]bool, succeeded int, failed func(error)) {
	if len(batch.moved) == 0 {
		return
	}
	if succeeded == 0 {
		batch.revert(h)
		return
	}
	commitMoved := slices.DeleteFunc(slices.Clone(batch.moved), func(s hostlink.Session) bool { return failedKeys[Key(s)] })
	h.orderMoved(commitMoved, batch.writes, failed)
}

// ErrActive：要删的会话正在进行，核心没删（sessions.delete 答 code active）。说法按界面当前的语言出。
var ErrActive error = activeError{}

type activeError struct{}

func (activeError) Error() string { return locales.HubSessionActive() }

type someFailed struct {
	bad   int
	first error
}

func (e *someFailed) Error() string { return locales.HubSessionSomeFailed(e.bad, e.first.Error()) }
func (e *someFailed) Unwrap() error { return e.first }

// Delete 删掉 list 里的会话：会话记录连同 CLI 存在同名目录里的东西（核心顺手结束开着它的进程）。
// 能不能删由核心定，这边不预先筛：正在进行的它不删，答 active，这边换成 ErrActive。
// 列表里、新回答的标记马上去掉，删成了的聊天窗格开着时关掉；答 active 的核心没动，照原样放回列表；别的没删成的不知道删到哪一步，
// 收尾时那几台各重订一次列表、拿整份对上。原因交给 failed（几个里有没删成的时包着第一个原因）。
// 真删掉了的（连同本来就不在的）交给 gone，让调用方清掉跟着会话走的东西（草稿）；gone 可以是 nil，它返回的 wait（可以是 nil）
// 是那些东西的存盘，在后台等它写完才收尾。
func (h *Hub) Delete(list []hostlink.Session, gone func(deleted []hostlink.Session) (wait func()), failed func(error)) {
	list = slices.DeleteFunc(slices.Clone(list), func(s hostlink.Session) bool { return s.ID == "" })
	if len(list) == 0 {
		return
	}
	restore := map[string]func(){}
	wasUnread := map[string]bool{}
	for _, s := range list {
		key := Key(s)
		if _, unread := h.unreadEntry(s.Backend, s.ID); unread {
			wasUnread[key] = true
		}
		restore[key] = h.forget(s)
	}
	stale := map[string]bool{}
	var deleted []hostlink.Session
	h.eachDone(list, func(ctx context.Context, core *coreapi.Client, s hostlink.Session) error {
		_, err := core.DeleteSession(ctx, s.ID)
		switch code, _ := hostlink.ReplyCode(err); code {
		case sessionproto.CodeNoSession:
			return nil
		case sessionproto.CodeActive:
			return ErrActive
		}
		return err
	}, func(s hostlink.Session, err error) {
		switch {
		case errors.Is(err, ErrActive):
			restore[Key(s)]()
		case err != nil:
			stale[s.Backend] = true
		default:
			key := Key(s)
			delete(h.pendingRanks, key)
			if wasUnread[key] {
				h.emitSessionRead(s.Backend, s.ID)
			}
			deleted = append(deleted, s)
			if h.showing(s.Backend, s.ID) {
				h.closeEntry(h.convs.foreground(), "deleted", nil)
			}
			h.snapshotCache().Delete(s.Backend, s.ID)
		}
	}, func(err error) {
		finish := func() {
			for _, id := range slices.Sorted(maps.Keys(stale)) {
				h.rewatch(id)
			}
			if err != nil {
				failed(err)
			}
		}
		if saveErr := h.settings.DeleteWorkspaces(deleted); saveErr != nil {
			log.Printf("hub: failed to remove workspace layouts for deleted sessions: %v", saveErr)
		}
		var wait func()
		if gone != nil && len(deleted) > 0 {
			wait = gone(deleted)
		}
		if wait == nil {
			finish()
			return
		}
		h.background(0, func(context.Context) func() {
			wait()
			return finish
		})
	})
}

// End 结束 list 里还在运行的会话的 CLI 进程（等于终端里 /exit），对话内容留着，下次发消息时接上。
// Zeta 自己的进程经核心的 sessions.end；别处运行的（External）经 sessions.end_elsewhere，不管那边闲不闲。没在运行的（Ended）跳过。
// 结束了的在列表里马上标成已结束；聊天窗格开着它时照常开着，核心推的 conv.state 说进程没了。原因交给 failed。
func (h *Hub) End(list []hostlink.Session, failed func(error)) {
	h.endWith(list, func(err error) {
		if err != nil && failed != nil {
			failed(err)
		}
	})
}

func (h *Hub) endWith(list []hostlink.Session, done func(error)) {
	list = slices.DeleteFunc(slices.Clone(list), func(s hostlink.Session) bool { return s.Ended || s.ID == "" })
	if len(list) == 0 {
		if done != nil {
			done(nil)
		}
		return
	}
	for i := range list {
		if !list[i].External {
			continue
		}
		if e := h.convs.findByIdentity(list[i].Backend, list[i].ID, "", false); e != nil && e.conv != nil {
			if st := e.conv.State(); !st.Blocked && st.Process {
				list[i].External = false
			}
		}
	}
	h.eachDone(list, func(ctx context.Context, core *coreapi.Client, s hostlink.Session) error {
		if s.External {
			_, err := core.EndElsewhere(ctx, s.ID)
			return err
		}
		_, err := core.EndSession(ctx, s.ID)
		return err
	}, func(s hostlink.Session, err error) {
		if err == nil {
			h.patch(s, func(x *hostlink.Session) { x.Ended, x.External = true, false })
			if e := h.convs.findByIdentity(s.Backend, s.ID, "", false); e != nil && !e.keepAlive && !h.showing(s.Backend, s.ID) {
				h.closeEntry(e, "ended", nil)
			}
		}
	}, func(err error) {
		if done != nil {
			done(err)
		}
	})
}

// EndChat 结束对话 convID（空则解析为前台对话）背后的进程：
// 正在别处运行时经 sessions.end_elsewhere 停掉外部进程并标成已结束，否则经 conv.end 结束本端托管的进程。
// 主线程上调用，结果经 done（可为 nil）回到主线程。
func (h *Hub) EndChat(convID string, done func(error)) {
	e := h.convs.resolve(convID)
	if e == nil || e.conv == nil {
		if done != nil {
			done(nil)
		}
		return
	}
	st := e.conv.State()
	sid := cmp.Or(st.Session, e.sessionID())
	if st.Blocked && sid != "" {
		s := e.session
		s.Backend, s.ID, s.Ended, s.External = e.backend, sid, false, true
		h.endWith([]hostlink.Session{s}, done)
		return
	}
	conv := e.conv
	h.background(sessionsTimeout, func(ctx context.Context) func() {
		err := conv.End(ctx)
		return func() {
			if done != nil {
				done(err)
			}
		}
	})
}

func (h *Hub) each(list []hostlink.Session, do func(ctx context.Context, core *coreapi.Client, s hostlink.Session) error,
	settle func(s hostlink.Session, err error), failed func(error)) {
	h.eachDone(list, do, settle, func(err error) {
		if err != nil && failed != nil {
			failed(err)
		}
	})
}

func (h *Hub) eachDone(list []hostlink.Session, do func(ctx context.Context, core *coreapi.Client, s hostlink.Session) error,
	settle func(s hostlink.Session, err error), done func(error)) {
	calls := callers(list, h.sessionsCall)
	h.background(sessionsTimeout, func(ctx context.Context) func() {
		errs := fanOut(list, func(s hostlink.Session) error { return do(ctx, calls[s.Backend], s) })
		return func() {
			bad := 0
			var first error
			for i, err := range errs {
				settle(list[i], err)
				if err != nil {
					bad++
					first = cmp.Or(first, err)
				}
			}
			switch {
			case first == nil || len(list) == 1:
				done(first)
			default:
				done(&someFailed{bad, first})
			}
		}
	})
}

const perDevice = 4

func fanOut[T any](list []hostlink.Session, do func(s hostlink.Session) T) []T {
	out := make([]T, len(list))
	slots := map[string]chan struct{}{}
	for _, s := range list {
		if slots[s.Backend] == nil {
			slots[s.Backend] = make(chan struct{}, perDevice)
		}
	}
	var wg sync.WaitGroup
	for i, s := range list {
		slot := slots[s.Backend]
		wg.Go(func() {
			slot <- struct{}{}
			defer func() { <-slot }()
			sshlink.RunSafe("hub.fanOut", func() { out[i] = do(s) })
		})
	}
	wg.Wait()
	return out
}

func (h *Hub) rewatch(id string) {
	if _, ok := h.watches[id]; ok {
		h.unwatch(id)
		h.watch(id)
	}
}

// Exported 是导出成的一份 Markdown：存成的文件名和内容。
type Exported struct {
	Name, Content string
}

// Export 把 list 导出成 Markdown，交给主线程上的 done。每台设备发一次 sessions.export（带 sessions），
// 各台答来的各个会话的导出（parts）按 list 的先后排好，用 sessionproto.CombineExports 合成，文件名用 sessionproto.ExportFileName，
// 时刻是 now（utc_offset 也照它的时区）。只选了一台、一个会话时也是这样。导不出来的跳过，一个都没导出来时把原因交给 failed。
func (h *Hub) Export(list []hostlink.Session, now time.Time, done func(Exported), failed func(error)) {
	if len(list) == 0 {
		return
	}
	var heads []hostlink.Session
	ids := map[string][]string{}
	for _, s := range list {
		if ids[s.Backend] == nil {
			heads = append(heads, s)
		}
		ids[s.Backend] = append(ids[s.Backend], s.ID)
	}
	_, offset := now.Zone()
	calls := callers(heads, h.bulkCall)
	h.background(sessionsTimeout, func(ctx context.Context) func() {
		type result struct {
			parts []sessionproto.ExportPart
			err   error
		}
		results := fanOut(heads, func(s hostlink.Session) (r result) {
			answer, err := calls[s.Backend].ExportSessions(ctx, ids[s.Backend], offset/60)
			return result{answer.Parts, err}
		})
		got := map[string]sessionproto.ExportPart{}
		var first error
		for i, r := range results {
			first = cmp.Or(first, r.err)
			for _, p := range r.parts {
				got[Key(hostlink.Session{Backend: heads[i].Backend, ID: p.Session})] = p
			}
		}
		var parts []sessionproto.ExportPart
		for _, s := range list {
			if p, ok := got[Key(s)]; ok {
				parts = append(parts, p)
				delete(got, Key(s))
			}
		}
		return func() {
			if len(parts) == 0 {
				failed(cmp.Or(first, error(errNothingExported)))
				return
			}
			title, markdown := sessionproto.CombineExports(parts, i18n.Locale())
			done(Exported{Name: sessionproto.ExportFileName(title, now, i18n.Locale()), Content: markdown})
		}
	})
}

var errNothingExported error = nothingExported{}

type nothingExported struct{}

func (nothingExported) Error() string { return locales.HubSessionNothingExported() }

// SessionLabel 是侧栏、标题栏里会话 s 的叫法，用界面语言 locale 说：有标题时是标题，没有时是第一句话；
// 第一句话是核心写的占位（只发了图时的「[图片]」，preview_code）时有种类码，取字规则见 `corelocales.Msg.InOr`。
func SessionLabel(s hostlink.Session, locale string) string {
	if strings.TrimSpace(s.Title) == "" {
		return corelocales.Msg{Key: s.PreviewCode}.InOr(locale, s.Preview)
	}
	return s.Label()
}
