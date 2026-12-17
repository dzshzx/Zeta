package mobile

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/client/sshlink"
	"github.com/dzshzx/Zeta/hub"
	"github.com/dzshzx/Zeta/hub/locales"
	"github.com/egoist/mygo/i18n"
)

// Side 是 state 里侧栏的其余部分。
type Side struct {
	// Searching：在搜，sessions 换成了搜索结果；Search 是对话内容搜到哪了：running、done、partial、failed，不在搜时为空。
	Searching bool   `json:"searching"`
	Search    string `json:"search"`
	// Background 是后台任务面板的「后台对话」（hub.BackgroundChats）。
	Background []BackgroundChat `json:"background"`
	Failed     string           `json:"failed"`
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

func (c *Core) sideSince(since uint64, full bool) Side {
	h := c.hub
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
		out.Background = append(out.Background, BackgroundChat{Backend: s.Backend, ID: s.ID, Title: hub.SessionLabel(s, i18n.Locale()),
			Activity: b.Activity.State, Tasks: b.Activity.Tasks, Harness: s.Harness})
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
	moveParams struct {
		sessionRef
		Target       *sessionRef `json:"target,omitempty"`
		TargetPinned *bool       `json:"target_pinned,omitempty"`
		Below        bool        `json:"below"`
	}
	lookupAnyParams struct {
		ID               string `json:"id"`
		PreferredBackend string `json:"preferred_backend,omitempty"`
	}
)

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
	blocking("sessions.lookup_any", func(c *Core, p lookupAnyParams) (any, error) {
		return c.lookupAnySession(p.ID, p.PreferredBackend)
	})
}

func (c *Core) lookupAnySession(id, preferredBackend string) (LookupAnyReply, error) {
	if id == "" {
		return LookupAnyReply{}, nil
	}
	type target struct {
		backend string
		remote  *hub.Remote
	}
	closed := true
	var cached *Session
	var targets []target
	c.Do(func() {
		closed = false
		hosts := c.hub.Hosts()
		order := make([]string, 0, len(hosts))
		seen := make(map[string]bool, len(hosts))
		add := func(bid string) {
			if bid == "" || seen[bid] {
				return
			}
			for _, x := range hosts {
				if x.ID == bid && !x.Off {
					seen[bid] = true
					order = append(order, bid)
					return
				}
			}
		}
		add(preferredBackend)
		for _, x := range hosts {
			add(x.ID)
		}
		for _, bid := range order {
			if s, ok := c.hub.Session(bid, id); ok && s.File != "" {
				sess := mobileSessionFromHostlink(s)
				cached = &sess
				return
			}
		}
		for _, bid := range order {
			if r := c.hub.Remote(bid); r != nil {
				targets = append(targets, target{backend: bid, remote: r})
			}
		}
	})
	if closed {
		return LookupAnyReply{}, errClosed
	}
	if cached != nil {
		return LookupAnyReply{Found: true, Session: cached}, nil
	}
	if len(targets) == 0 {
		return LookupAnyReply{}, nil
	}

	ctx, cancel := context.WithTimeout(context.Background(), sessionLookupAnyTimeout)
	defer cancel()

	type outcome struct {
		session hostlink.Session
		found   bool
		err     error
	}
	ch := make(chan outcome, len(targets))
	for _, t := range targets {
		sshlink.Go("mobile.lookup_any", func() {
			s, ok, err := hub.LookupRemoteSession(ctx, t.remote, t.backend, id)
			ch <- outcome{session: s, found: ok, err: err}
		})
	}
	var firstErr error
	anySuccess := false
	for range targets {
		res := <-ch
		if res.found {
			cancel()
			sess := mobileSessionFromHostlink(res.session)
			return LookupAnyReply{Found: true, Session: &sess}, nil
		}
		if res.err == nil {
			anySuccess = true
		} else if firstErr == nil && !errors.Is(res.err, context.Canceled) {
			firstErr = res.err
		}
	}
	if !anySuccess && firstErr != nil {
		return LookupAnyReply{}, firstErr
	}
	return LookupAnyReply{}, nil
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
