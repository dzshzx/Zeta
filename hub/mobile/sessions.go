package mobile

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/hub"
	"github.com/dzshzx/Zeta/hub/locales"
	"github.com/egoist/mygo/i18n"
)

// Side 是 state 里侧栏的其余部分。
type Side struct {
	// Searching：在搜，sessions 换成了搜索结果；Search 是对话内容搜到哪了：running、done、partial、failed，不在搜时为空。
	Searching bool   `json:"searching"`
	Search    string `json:"search"`
	// Background 是后台任务面板的「后台对话」（hub.BackgroundChats），保留用于侧栏未列出对话的活动徽标。
	Background []BackgroundChat `json:"background"`
	// ActiveChats 是中枢统一的跨 Agent 待办中心列表（hub.ActiveChats）：待审批置顶、协同提醒、进行中与未读完工/报错。
	ActiveChats []ActiveChat `json:"active_chats,omitempty"`
	// ActiveCounts 是待办中心各分类数量，供侧栏入口直接展示。
	ActiveCounts *ActiveChatCounts `json:"active_counts,omitempty"`
	Failed       string            `json:"failed"`
	// DraftsForgotten 是刚被删掉会话、已由中枢清掉草稿的会话号，交出去一次就清掉，供界面同步清理内存草稿。
	DraftsForgotten []string `json:"drafts_forgotten,omitempty"`
}

// BackgroundChat 是「后台对话」的一行：Activity 是核心报的 waiting、answering、background、idle。
type BackgroundChat struct {
	Backend  string `json:"backend"`
	ID       string `json:"id"`
	Title    string `json:"title"`
	Activity string `json:"activity"`
	Tasks    int    `json:"tasks"`
	Harness  string `json:"harness,omitempty"`
}

// ActiveChat 是中枢统一推送给移动端的跨 Agent 待办/进行中条目。
type ActiveChat struct {
	Backend          string `json:"backend"`
	ID               string `json:"id"`
	Title            string `json:"title"`
	Device           string `json:"device,omitempty"`
	Harness          string `json:"harness,omitempty"`
	Activity         string `json:"activity,omitempty"`
	Tasks            int    `json:"tasks,omitempty"`
	Current          bool   `json:"current,omitempty"`
	PendingCount     int    `json:"pending_count,omitempty"`
	PendingSummary   string `json:"pending_summary,omitempty"`
	SwarmAlertKind   string `json:"swarm_alert_kind,omitempty"`
	SwarmAlertDetail string `json:"swarm_alert_detail,omitempty"`
	Unread           bool   `json:"unread,omitempty"`
	UnreadOutcome    string `json:"unread_outcome,omitempty"`
	UnreadPreview    string `json:"unread_preview,omitempty"`
	UnreadTurnEnd    int64  `json:"unread_turn_end,omitempty"`
}

// ActiveChatCounts 是中枢统一计算的侧栏待办入口计数。
type ActiveChatCounts struct {
	Waiting      int `json:"waiting,omitempty"`
	SwarmAlerts  int `json:"swarm_alerts,omitempty"`
	Answering    int `json:"answering,omitempty"`
	Background   int `json:"background,omitempty"`
	UnreadDone   int `json:"unread_done,omitempty"`
	UnreadFailed int `json:"unread_failed,omitempty"`
}

const maxSideLogEntries = 128

type (
	sideFailedEntry struct {
		seq uint64
		msg string
	}
	sideForgottenEntry struct {
		seq uint64
		ids []string
	}
)

type sidebar struct {
	seq       uint64
	minSeq    uint64
	urgentRev uint64
	failed    []sideFailedEntry
	forgotten []sideForgottenEntry
}

func (s *sidebar) headSeq() uint64 { return s.seq }

func (s *sidebar) canRead(since uint64) bool {
	return since >= s.minSeq && since <= s.seq
}

func (s *sidebar) hasSince(since uint64) bool {
	return since < s.seq
}

func (s *sidebar) recordFailed(msg string) {
	s.seq++
	s.urgentRev++
	s.failed = append(s.failed, sideFailedEntry{seq: s.seq, msg: msg})
	if len(s.failed) > maxSideLogEntries {
		drop := len(s.failed) - maxSideLogEntries
		if base := s.failed[drop-1].seq; base > s.minSeq {
			s.minSeq = base
		}
		s.failed = slices.Clone(s.failed[drop:])
	}
}

func (s *sidebar) recordForgotten(ids []string) {
	if len(ids) == 0 {
		return
	}
	s.seq++
	s.forgotten = append(s.forgotten, sideForgottenEntry{seq: s.seq, ids: slices.Clone(ids)})
	if len(s.forgotten) > maxSideLogEntries {
		drop := len(s.forgotten) - maxSideLogEntries
		if base := s.forgotten[drop-1].seq; base > s.minSeq {
			s.minSeq = base
		}
		s.forgotten = slices.Clone(s.forgotten[drop:])
	}
}

func (c *Core) currentActiveSource() (hostlink.Session, hub.Local) {
	ch := c.hub.Conv(c.hub.ForegroundID())
	if ch == nil {
		return hostlink.Session{}, hub.Local{}
	}
	if ch.Conv != nil {
		s := ch.Conv.State()
		return hub.MergeCurrentSession(ch, &s), hub.LocalFromState(s)
	}
	return hub.MergeCurrentSession(ch, nil), hub.Local{}
}

func (c *Core) sideSince(since uint64, full bool, current hostlink.Session, local hub.Local) Side {
	h := c.hub
	locale := i18n.Locale()
	out := Side{
		Searching:  h.Searching(),
		Search:     h.SearchProgress().String(),
		Background: []BackgroundChat{},
	}
	if !full {
		for i := len(c.sidebar.failed) - 1; i >= 0; i-- {
			if c.sidebar.failed[i].seq > since {
				out.Failed = c.sidebar.failed[i].msg
				break
			}
		}
		for _, e := range c.sidebar.forgotten {
			if e.seq > since {
				out.DraftsForgotten = append(out.DraftsForgotten, e.ids...)
			}
		}
	}
	for _, b := range h.BackgroundChats() {
		s := b.Session
		out.Background = append(out.Background, BackgroundChat{
			Backend:  s.Backend,
			ID:       s.ID,
			Title:    hub.SessionTitle(s, locale, locales.In(locale).ChatNewTitle()),
			Activity: b.Activity.State,
			Tasks:    b.Activity.Tasks,
			Harness:  s.Harness,
		})
	}
	active := h.ActiveChats(current, local)
	counts := hub.TodoCountsOf(active)
	if counts.Total() > 0 {
		out.ActiveCounts = &ActiveChatCounts{
			Waiting:      counts.Waiting,
			SwarmAlerts:  counts.SwarmAlerts,
			Answering:    counts.Answering,
			Background:   counts.Background,
			UnreadDone:   counts.UnreadDone,
			UnreadFailed: counts.UnreadFailed,
		}
	}
	for _, a := range active {
		s := a.Session
		title := hub.SessionTitle(s, locale, locales.In(locale).ChatNewTitle())
		device := ""
		if h.AllHosts() {
			device = h.Name(s.Backend)
		}
		out.ActiveChats = append(out.ActiveChats, ActiveChat{
			Backend:          s.Backend,
			ID:               s.ID,
			Title:            title,
			Device:           device,
			Harness:          s.Harness,
			Activity:         a.Activity.State,
			Tasks:            a.Activity.Tasks,
			Current:          a.Current,
			PendingCount:     a.Activity.PendingCount,
			PendingSummary:   a.Activity.PendingSummary,
			SwarmAlertKind:   a.Activity.SwarmAlertKind,
			SwarmAlertDetail: a.Activity.SwarmAlertDetail,
			Unread:           a.Unread,
			UnreadOutcome:    a.UnreadOutcome,
			UnreadPreview:    a.UnreadPreview,
			UnreadTurnEnd:    a.UnreadTurnEnd,
		})
	}
	return out
}

func (c *Core) failed(what string) func(error) {
	return func(err error) {
		msg := locales.ErrorText(err)
		if what != "" {
			msg = what + "\n" + msg
		}
		c.sidebar.recordFailed(msg)
	}
}

type (
	sessionRef struct {
		Backend string `json:"backend"`
		ID      string `json:"id"`
	}
	sessionsParams struct {
		Sessions  []sessionRef `json:"sessions"`
		Archived  bool         `json:"archived"`
		Confirmed bool         `json:"confirmed,omitempty"`
	}
	renameParams struct {
		sessionRef
		Title string `json:"title"`
	}
	queryParams struct {
		Query string `json:"query"`
	}
	readingBottomParams struct {
		AtBottom bool `json:"at_bottom"`
	}
	windowFocusedParams struct {
		Focused bool `json:"focused"`
	}
	moveParams struct {
		sessionRef
		Target       *sessionRef `json:"target,omitempty"`
		TargetPinned *bool       `json:"target_pinned,omitempty"`
		Below        bool        `json:"below"`
	}
	lookupParams struct {
		Backend string   `json:"backend"`
		IDs     []string `json:"ids"`
	}
	lookupAnyParams struct {
		ID               string `json:"id"`
		PreferredBackend string `json:"preferred_backend,omitempty"`
	}
)

// LookupSessionsReply 是 sessions.lookup 的应答：返回命中的中枢投影会话列表。
type LookupSessionsReply struct {
	Sessions []Session `json:"sessions"`
}

// LookupAnyReply 是 sessions.lookup_any 的应答：命中时 Found 为真并带 Session。
type LookupAnyReply struct {
	Found   bool     `json:"found"`
	Session *Session `json:"session,omitempty"`
}

// Exported 是 export 答的：存成的文件名和 Markdown。
type Exported struct {
	Name    string `json:"name"`
	Content string `json:"content"`
}

const (
	exportTimeout           = 90 * time.Second
	sessionLookupAnyTimeout = 10 * time.Second
)

func init() {
	onLoop("pin", func(c *Core, p sessionRef) (any, error) {
		s, err := c.find(p)
		if err == nil {
			c.hub.TogglePin(s, c.failed(""))
		}
		return ok, err
	})
	onLoop("rename", func(c *Core, p renameParams) (any, error) {
		s, err := c.find(p.sessionRef)
		if err == nil {
			c.hub.Rename(s, p.Title, c.failed(""))
		}
		return ok, err
	})
	onLoop("archive", func(c *Core, p sessionsParams) (any, error) {
		list, err := c.findAll(p.Sessions)
		if err != nil {
			return nil, err
		}
		if confirm := c.hub.RequestArchiveSessions(list, p.Archived, p.Confirmed, i18n.Locale(), c.failed(""), c.failed("")); confirm != nil {
			return ActionReply{OK: false, Confirm: confirm}, nil
		}
		return ActionReply{OK: true}, nil
	})
	onLoop("delete", func(c *Core, p sessionsParams) (any, error) {
		return ok, c.deleteSessions(p.Sessions)
	})
	onLoop("end", func(c *Core, p sessionsParams) (any, error) {
		list, err := c.findAll(p.Sessions)
		if err != nil {
			return nil, err
		}
		if confirm := c.hub.RequestEndSessions(list, p.Confirmed, i18n.Locale(), c.failed("")); confirm != nil {
			return ActionReply{OK: false, Confirm: confirm}, nil
		}
		return ActionReply{OK: true}, nil
	})
	blocking("export", func(c *Core, p sessionsParams) (any, error) {
		type result struct {
			e   Exported
			err error
		}
		done := make(chan result, 1)
		var err error
		c.Do(func() {
			var list []hostlink.Session
			if list, err = c.findAll(p.Sessions); err != nil {
				return
			}
			c.hub.Export(list, c.Now(), func(e hub.Exported) { done <- result{e: Exported{Name: e.Name, Content: e.Content}} },
				func(err error) { done <- result{err: err} })
		})
		if err != nil {
			return nil, err
		}
		select {
		case r := <-done:
			return r.e, r.err
		case <-time.After(exportTimeout):
			return nil, locales.Err(locales.HubSessionNothingExported)
		}
	})
	onLoop("search", func(c *Core, p queryParams) (any, error) {
		c.hub.SetQuery(p.Query)
		return ok, nil
	})
	onLoop("search.clear", func(c *Core, _ none) (any, error) {
		c.hub.SetQuery("")
		return ok, nil
	})
	onLoop("session.seen", func(c *Core, p sessionRef) (any, error) {
		if p.Backend != "" && p.ID != "" {
			c.hub.MarkSeen(hostlink.Session{Backend: p.Backend, ID: p.ID})
		}
		return ok, nil
	})
	onLoop("session.reading_bottom", func(c *Core, p readingBottomParams) (any, error) {
		c.hub.SetReadingAtBottom(p.AtBottom)
		return ok, nil
	})
	onLoop("session.window_focused", func(c *Core, p windowFocusedParams) (any, error) {
		c.hub.SetWindowFocused(p.Focused)
		return ok, nil
	})
	onLoop("move", func(c *Core, p moveParams) (any, error) {
		s, err := c.find(p.sessionRef)
		if err != nil {
			return nil, err
		}
		var target *hostlink.Session
		if p.Target != nil && p.Target.ID != "" {
			t, terr := c.find(*p.Target)
			if terr != nil {
				return nil, terr
			}
			target = &t
		}
		targetPinned := c.hub.Pinned(s)
		if p.TargetPinned != nil {
			targetPinned = *p.TargetPinned
		} else if target != nil {
			targetPinned = c.hub.Pinned(*target)
		}
		return OKReply{OK: c.hub.Move(s, target, targetPinned, p.Below, c.failed(""))}, nil
	})
	blocking("sessions.lookup", func(c *Core, p lookupParams) (any, error) {
		return c.lookupSessions(p.Backend, p.IDs)
	})
	blocking("sessions.lookup_any", func(c *Core, p lookupAnyParams) (any, error) {
		return c.lookupAnySession(p.ID, p.PreferredBackend)
	})
}

func (c *Core) projectSession(s hostlink.Session) Session {
	sess := mobileSessionFromHostlink(s)
	sess.CanEnd = c.hub.CanEndSession(s)
	sess.SessionLink = c.hub.RowLink(s)
	return sess
}

func (c *Core) lookupContext(timeout time.Duration) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	go func() {
		select {
		case <-c.loopDone:
			cancel()
		case <-ctx.Done():
		}
	}()
	return ctx, cancel
}

func (c *Core) lookupSessions(backend string, ids []string) (LookupSessionsReply, error) {
	if backend == "" {
		return LookupSessionsReply{}, errors.New("backend required")
	}
	clean := make([]string, 0, len(ids))
	seen := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		if id == "" {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		clean = append(clean, id)
	}
	if len(clean) == 0 {
		return LookupSessionsReply{Sessions: []Session{}}, nil
	}
	var (
		byID      = make(map[string]Session, len(clean))
		missing   []string
		remote    *hub.Remote
		remoteErr error
	)
	if !c.doOK(func() {
		if !c.hub.Usable(backend) {
			remoteErr = errors.New(c.hub.Unavailable(backend))
			return
		}
		for _, id := range clean {
			if s, ok := c.hub.Session(backend, id); ok && s.File != "" {
				byID[id] = c.projectSession(s)
			} else {
				missing = append(missing, id)
			}
		}
		if len(missing) > 0 {
			remote, remoteErr = c.loopRemote(backend)
		}
	}) {
		return LookupSessionsReply{}, errClosed
	}
	if remoteErr != nil {
		return LookupSessionsReply{}, remoteErr
	}
	if len(missing) > 0 {
		ctx, cancel := c.lookupContext(sessionLookupAnyTimeout)
		defer cancel()
		fetched, err := hub.LookupRemoteSessions(ctx, remote, backend, missing)
		if err != nil {
			return LookupSessionsReply{}, err
		}
		if len(fetched) > 0 {
			if !c.doOK(func() {
				for _, s := range fetched {
					byID[s.ID] = c.projectSession(s)
				}
			}) {
				return LookupSessionsReply{}, errClosed
			}
		}
	}
	out := make([]Session, 0, len(byID))
	for _, id := range clean {
		if s, ok := byID[id]; ok {
			out = append(out, s)
		}
	}
	return LookupSessionsReply{Sessions: out}, nil
}

func (c *Core) lookupAnySession(id, preferredBackend string) (LookupAnyReply, error) {
	if id == "" {
		return LookupAnyReply{}, nil
	}
	var (
		projected Session
		hit       bool
		targets   []hub.RemoteSessionTarget
	)
	if !c.doOK(func() {
		var cached hostlink.Session
		cached, hit, targets = c.hub.PrepareSessionLookup(id, preferredBackend)
		if hit {
			projected = c.projectSession(cached)
		}
	}) {
		return LookupAnyReply{}, errClosed
	}
	if hit {
		return LookupAnyReply{Found: true, Session: &projected}, nil
	}
	if len(targets) == 0 {
		return LookupAnyReply{}, nil
	}
	ctx, cancel := c.lookupContext(sessionLookupAnyTimeout)
	defer cancel()
	s, ok, err := hub.LookupSessionTargets(ctx, targets, id)
	if err != nil {
		return LookupAnyReply{}, err
	}
	if !ok {
		return LookupAnyReply{}, nil
	}
	var sess Session
	if !c.doOK(func() {
		sess = c.projectSession(s)
	}) {
		return LookupAnyReply{}, errClosed
	}
	return LookupAnyReply{Found: true, Session: &sess}, nil
}

func mobileSessionFromHostlink(s hostlink.Session) Session {
	return Session{
		Backend:     s.Backend,
		ID:          s.ID,
		Harness:     s.Harness,
		Title:       s.Title,
		Updated:     s.Updated,
		Pinned:      s.Pinned,
		External:    s.External,
		CanEnd:      !s.Ended && !s.Shared,
		Ended:       s.Ended,
		Archived:    s.Archived,
		File:        s.File,
		Cwd:         s.Cwd,
		Preview:     s.Preview,
		PreviewCode: s.PreviewCode,
	}
}

func (c *Core) deleteSessions(refs []sessionRef) error {
	list, err := c.findAll(refs)
	if err != nil {
		return err
	}
	c.hub.Delete(list, c.forgetDeletedDrafts, c.failed(""))
	return nil
}

func (c *Core) forgetDeletedDrafts(gone []hostlink.Session) (wait func()) {
	ids := make([]string, 0, len(gone))
	for _, s := range gone {
		if s.ID != "" {
			ids = append(ids, s.ID)
		}
	}
	if len(ids) > 0 {
		c.sidebar.recordForgotten(ids)
		c.draftsRowRev++
	}
	if c.draftBook == nil {
		return nil
	}
	return c.drafts().Forget(ids)
}

func (c *Core) find(r sessionRef) (hostlink.Session, error) {
	s, found := c.session(r.Backend, r.ID)
	if !found {
		return s, locales.Err(locales.MobileSessionGone)
	}
	return s, nil
}

func (c *Core) findAll(refs []sessionRef) ([]hostlink.Session, error) {
	list := make([]hostlink.Session, 0, len(refs))
	for _, r := range refs {
		s, err := c.find(r)
		if err != nil {
			return nil, err
		}
		if !slices.ContainsFunc(list, func(x hostlink.Session) bool { return x.Backend == s.Backend && x.ID == s.ID }) {
			list = append(list, s)
		}
	}
	return list, nil
}
