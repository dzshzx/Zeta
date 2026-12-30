package sessions

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"sync"
	"time"

	"github.com/dzshzx/Zeta/helper/conv"
	"github.com/dzshzx/Zeta/helper/core"
	"github.com/dzshzx/Zeta/helper/internal/files"
	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/dzshzx/Zeta/helper/internal/harness"
	"github.com/dzshzx/Zeta/helper/locales"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

// ReadStateHooks 把归档与删除会话同步到主机权威的 read_state.json 存储，避免 sessions 反向依赖 internal/readstate。
type ReadStateHooks struct {
	MarkArchived func(session string)
	Forget       func(session string)
}

// SessionOps 做 sessions.search 以外的会话操作（sessions.rename/archive/pin/order/delete/end/export/handoff/lookup/image）。
type SessionOps struct {
	Env       *harness.Env
	Convs     *conv.Manager
	Lists     *SessionsHandler
	ReadState ReadStateHooks
}

type sessionParams struct {
	Session   string   `json:"session"`
	Title     string   `json:"title"`
	Archived  bool     `json:"archived"`
	Pinned    bool     `json:"pinned"`
	Rank      *float64 `json:"rank"`
	Sessions  []string `json:"sessions"`
	File      string   `json:"file"`
	Ref       string   `json:"ref"`
	MaxEdge   int      `json:"max_edge"`
	MinEdge   int      `json:"min_edge"`
	UTCOffset *int     `json:"utc_offset"`

	lang string
	ctx  context.Context
}

func (p sessionParams) context() context.Context {
	if p.ctx != nil {
		return p.ctx
	}
	return context.Background()
}

type sessionMethod struct {
	run     func(SessionOps, sessionParams) (any, error)
	session bool
	push    bool
}

var sessionMethods = map[string]sessionMethod{
	"sessions.rename":  {run: SessionOps.rename, session: true, push: true},
	"sessions.archive": {run: SessionOps.archive, session: true, push: true},
	"sessions.pin":     {run: SessionOps.pin, session: true, push: true},
	"sessions.order":   {run: SessionOps.order, session: true, push: true},
	"sessions.delete":  {run: SessionOps.deleteSession, session: true, push: true},
	"sessions.end":     {run: SessionOps.end, session: true, push: true},
	"sessions.export":  {run: SessionOps.export},
	"sessions.handoff": {run: SessionOps.handoff, session: true},
	"sessions.lookup":  {run: SessionOps.lookup},
	"sessions.image":   {run: SessionOps.image},
}

var (
	ErrNoSession  = fsutil.NewCodedError(sessionproto.CodeNoSession, locales.Err("errNoSession"))
	ErrActive     = fsutil.NewCodedError(sessionproto.CodeActive, locales.Err("errSessionActive"))
	ErrBadSession = errors.New("bad session id")
)

func (h SessionOps) Request(c *core.Client, r core.Request) (any, error) {
	return h.RequestContext(context.Background(), c, r)
}

func (h SessionOps) RequestContext(ctx context.Context, c *core.Client, r core.Request) (any, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	m, ok := sessionMethods[r.Method]
	if !ok {
		return nil, errors.New("unknown method: " + r.Method)
	}
	var p sessionParams
	if err := json.Unmarshal(r.Raw, &p); err != nil {
		return nil, errors.New("bad params: " + err.Error())
	}
	if m.session && !fsutil.IsSessionID(p.Session) {
		return nil, ErrBadSession
	}
	if c != nil {
		p.lang = c.Lang()
	}
	p.ctx = ctx
	result, err := m.run(h, p)
	if err == nil && m.push {
		h.Lists.Push(p.Session)
	}
	return result, err
}

func (SessionOps) Gone(*core.Client) {}
func (SessionOps) Idle() bool        { return true }

// SessionSearches 做 sessions.search：边找边推 sessions.match，找完答汇总（SearchDone）。
type SessionSearches struct {
	e     *harness.Env
	cache *SummaryCache

	mu      sync.Mutex
	running map[*core.Client]*runningSearch
}

// 同一客户端的新搜索会取消旧搜索。断开时连同还在收尾的旧搜索一起等。
type runningSearch struct {
	cancel context.CancelFunc
	active int
	done   chan struct{}
}

func NewSessionSearches(e *harness.Env) *SessionSearches {
	return &SessionSearches{e: e, cache: NewSummaryCache(), running: map[*core.Client]*runningSearch{}}
}

func (s *SessionSearches) Request(c *core.Client, r core.Request) (any, error) {
	var p struct {
		Query  string          `json:"query"`
		Search json.RawMessage `json:"search"`
	}
	if err := json.Unmarshal(r.Raw, &p); err != nil {
		return nil, errors.New("bad params: " + err.Error())
	}
	name := searchName(p.Search, r.ID)
	ctx, finish := s.start(c)
	go func() {
		defer finish()
		done, err := SearchSessions(ctx, s.e, s.cache, p.Query, c.Lang(), func(m SearchMatch) {
			msg := fsutil.Obj{"type": "sessions.match", "search": name, "id": m.ID, "role": m.Role, "snippet": m.Snippet}
			if m.Item != nil {
				msg["item"] = m.Item
			}
			_ = c.Send(msg)
		})
		if err != nil {
			c.Reply(r.ID, nil, err)
			return
		}
		c.Reply(r.ID, done, nil)
	}()
	return core.Later, nil
}

func searchName(named, id json.RawMessage) json.RawMessage {
	if len(named) == 0 || string(named) == "null" {
		return id
	}
	return named
}

func (s *SessionSearches) start(c *core.Client) (context.Context, func()) {
	ctx, cancel := context.WithCancel(context.Background())
	s.mu.Lock()
	group := s.running[c]
	if group == nil {
		group = &runningSearch{done: make(chan struct{})}
		s.running[c] = group
	} else {
		group.cancel()
	}
	group.cancel = cancel
	group.active++
	s.mu.Unlock()
	return ctx, func() {
		cancel()
		s.mu.Lock()
		defer s.mu.Unlock()
		group.active--
		if group.active == 0 {
			if s.running[c] == group {
				delete(s.running, c)
			}
			close(group.done)
		}
	}
}

func (s *SessionSearches) Gone(c *core.Client) {
	s.mu.Lock()
	group := s.running[c]
	delete(s.running, c)
	s.mu.Unlock()
	if group != nil {
		group.cancel()
		<-group.done
	}
}

func (*SessionSearches) Idle() bool { return true }

// EndElsewhereHandler 做 sessions.end_elsewhere {session}。
type EndElsewhereHandler struct{ Env *harness.Env }

func (h EndElsewhereHandler) Request(c *core.Client, r core.Request) (any, error) {
	return h.RequestContext(context.Background(), c, r)
}

func (h EndElsewhereHandler) RequestContext(ctx context.Context, _ *core.Client, r core.Request) (any, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var p struct {
		Session string `json:"session"`
	}
	if err := json.Unmarshal(r.Raw, &p); err != nil {
		return nil, errors.New("bad params: " + err.Error())
	}
	if !fsutil.IsSessionID(p.Session) {
		return nil, ErrBadSession
	}
	ended, err := h.Env.EndElsewhereContext(ctx, p.Session)
	if err != nil {
		return nil, err
	}
	return harness.EndedResult{Ended: ended}, nil
}

func (EndElsewhereHandler) Gone(*core.Client) {}
func (EndElsewhereHandler) Idle() bool        { return true }

func (h SessionOps) record(session string) (string, error) {
	if path := h.Env.SessionFile(session); path != "" {
		return path, nil
	}
	return "", ErrNoSession
}

func (h SessionOps) rename(q sessionParams) (any, error) {
	path, err := h.record(q.Session)
	if err != nil {
		return nil, err
	}
	if title, open, err := h.Convs.RenameSession(q.Session, q.Title); open {
		if err != nil {
			return nil, err
		}
		return fsutil.Obj{"title": title}, nil
	}
	title, err := harness.RenameSession(path, q.Title)
	if err != nil {
		return nil, err
	}
	return fsutil.Obj{"title": title}, nil
}

func (h SessionOps) archive(q sessionParams) (any, error) {
	if err := ArchiveSessions(h.Env, []string{q.Session}, q.Archived); err != nil {
		return nil, err
	}
	if q.Archived && h.ReadState.MarkArchived != nil {
		h.ReadState.MarkArchived(q.Session)
	}
	return fsutil.Obj{"archived": q.Archived}, nil
}

func (h SessionOps) pin(q sessionParams) (any, error) {
	if err := PinSessions(h.Env, []string{q.Session}, q.Pinned); err != nil {
		return nil, err
	}
	return fsutil.Obj{"pinned": q.Pinned}, nil
}

func (h SessionOps) order(q sessionParams) (any, error) {
	if q.Rank == nil || math.IsInf(*q.Rank, 0) || math.IsNaN(*q.Rank) {
		return nil, errors.New("bad params: rank must be a finite number")
	}
	rev, err := OrderSession(h.Env, q.Session, *q.Rank)
	if err != nil {
		return nil, err
	}
	return fsutil.Obj{"rank": *q.Rank, "rank_rev": rev}, nil
}

func (h SessionOps) deleteSession(q sessionParams) (any, error) {
	ctx := q.context()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if h.activeSession(q.Session) {
		return nil, ErrActive
	}
	if _, err := h.endOwn(ctx, q.Session); err != nil {
		return nil, err
	}
	deleted := []harness.DeletedRecord{}
	for _, path := range h.Env.SessionFilesNamed(q.Session) {
		if !h.Env.InsideRoot(path) {
			continue
		}
		d, err := harness.DeleteRecord(h.Env, path)
		if err != nil {
			return nil, err
		}
		deleted = append(deleted, d)
	}
	if len(deleted) == 0 {
		if hh := harness.SessionHarness(h.Env, q.Session); hh != nil {
			if d, ok, err := hh.DeleteUnrecorded(h.Env, q.Session); err != nil {
				return nil, err
			} else if ok {
				deleted = append(deleted, d)
			}
		}
	}
	h.Env.ForgetSession(q.Session)
	h.Convs.ForgetSessionEffort(q.Session)
	if h.ReadState.Forget != nil {
		h.ReadState.Forget(q.Session)
	}
	return fsutil.Obj{"deleted": deleted}, nil
}

func (h SessionOps) end(q sessionParams) (any, error) {
	ended, err := h.endOwn(q.context(), q.Session)
	if err != nil {
		return nil, err
	}
	return harness.EndedResult{Ended: ended}, nil
}

func (h SessionOps) endOwn(ctx context.Context, session string) (int, error) {
	if h.Convs.EndSession(session) {
		if err := h.Env.WaitOwnHostGoneContext(ctx, session, harness.ReleaseGrace+6*time.Second); err != nil {
			return 1, err
		}
		return 1, nil
	}
	ended := h.Env.OccupancyManager().EndOwnHostedContext(ctx, session)
	if err := ctx.Err(); err != nil {
		return ended, err
	}
	return ended, nil
}

func (h SessionOps) activeSession(session string) bool {
	if state := h.Convs.SessionActivity(session).State; state != "" && state != "idle" {
		return true
	}
	return h.Env.OccupancyManager().Active(session)
}

func (h SessionOps) export(q sessionParams) (any, error) {
	at := time.Now()
	if q.UTCOffset != nil {
		at = sessionproto.AtOffset(at, *q.UTCOffset)
	}
	if len(q.Sessions) > 0 {
		if !fsutil.AllOf(q.Sessions, fsutil.IsSessionID) {
			return nil, ErrBadSession
		}
		return h.exportMany(q.context(), q.Sessions, at, q.lang)
	}
	if !fsutil.IsSessionID(q.Session) {
		return nil, ErrBadSession
	}
	ex, err := h.exportOne(q.Session, q.lang)
	if err != nil {
		return nil, err
	}
	return fsutil.Obj{"title": ex.Title, "markdown": ex.Markdown, "file_name": sessionproto.ExportFileName(ex.Title, at, q.lang)}, nil
}

func (h SessionOps) exportOne(session, lang string) (sessionproto.ExportPart, error) {
	path, err := h.record(session)
	if err != nil {
		return sessionproto.ExportPart{}, err
	}
	markdown, title, err := ExportSession(path, lang)
	if err != nil {
		if fsutil.IsNotExist(err) {
			return sessionproto.ExportPart{}, ErrNoSession
		}
		return sessionproto.ExportPart{}, err
	}
	return sessionproto.ExportPart{Session: session, Title: title, Markdown: markdown}, nil
}

func (h SessionOps) exportMany(ctx context.Context, sessions []string, at time.Time, lang string) (any, error) {
	var parts []sessionproto.ExportPart
	done, failed := []string{}, []string{}
	var problem error
	seen := map[string]bool{}
	for _, id := range sessions {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if seen[id] {
			continue
		}
		seen[id] = true
		ex, err := h.exportOne(id, lang)
		if err != nil {
			failed = append(failed, id)
			if problem == nil && !errors.Is(err, ErrNoSession) {
				problem = err
			}
			continue
		}
		parts = append(parts, ex)
		done = append(done, id)
	}
	if len(parts) == 0 {
		if problem != nil {
			return nil, problem
		}
		return nil, ErrNoSession
	}
	title, markdown := sessionproto.CombineExports(parts, lang)
	return fsutil.Obj{
		"title": title, "markdown": markdown, "file_name": sessionproto.ExportFileName(title, at, lang),
		"exported": done, "failed": failed, "parts": parts,
	}, nil
}

func (h SessionOps) lookup(q sessionParams) (any, error) {
	if !fsutil.AllOf(q.Sessions, fsutil.IsSessionID) {
		return nil, ErrBadSession
	}
	return LookupSessions(h.Env, q.Sessions), nil
}

func (h SessionOps) image(q sessionParams) (any, error) {
	if q.File == "" {
		return nil, errors.New("bad params: no file")
	}
	if !fsutil.Lexists(q.File) {
		return nil, ErrNoSession
	}
	if !h.Env.InsideRoot(q.File) {
		return nil, errors.New("not a session record")
	}
	img, err := harness.SessionImage(q.File, q.Ref)
	if err != nil {
		return nil, err
	}
	return files.Thumbnail(img, q.MaxEdge, q.MinEdge), nil
}

func (h SessionOps) handoff(q sessionParams) (any, error) {
	return h.Convs.HandOffSessionContext(q.context(), q.Session)
}
