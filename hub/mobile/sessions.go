package mobile

import (
	"slices"
	"time"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/hub"
	"github.com/dzshzx/Zeta/hub/locales"
	"github.com/egoist/mygo/i18n"
)

// 会话列表的管理（同桌面版 sessionops.go、search.go、sidebarsort.go、alltasks.go、notify.go 调中枢的方式）：
// 置顶、改名、归档、删除、结束、导出、搜索、手动拖动，后台对话和别的会话的提醒。逻辑都在中枢里，这里只转。
// 没成的原因放进下一次 state 的 side.failed（交出去一次就清掉）。

// Side 是 state 里侧栏的其余部分。
type Side struct {
	// Searching：在搜，sessions 换成了搜索结果；Search 是对话内容搜到哪了：running、done、partial、failed，不在搜时为空。
	Searching bool   `json:"searching"`
	Search    string `json:"search"`
	// Background 是后台任务面板的「后台对话」（hub.BackgroundChats）。
	Background []BackgroundChat `json:"background"`
	// Alerts 是上次 state 以后中枢报来的别的会话的提醒（hub.Alert），交出去就清掉；要先调过 alerts 才有。
	Alerts []Alert `json:"alerts"`
	Failed string  `json:"failed"`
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

// Alert 是一个提醒：Kind 是 finished（答完一轮）、waiting（开始等你回应）、settled（不再等了，撤掉等回应的通知）。
type Alert struct {
	Backend string `json:"backend"`
	ID      string `json:"id"`
	Title   string `json:"title"`
	Kind    string `json:"kind"`
}

const maxSideLogEntries = 128

type (
	sideAlertEntry struct {
		seq   uint64
		alert Alert
	}
	sideFailedEntry struct {
		seq uint64
		msg string
	}
	sideForgottenEntry struct {
		seq uint64
		ids []string
	}
)

// sidebar 是 Core 上侧栏瞬态事件的有界单调序号缓冲（只在核心 goroutine 上读写）。
// 读取接口按游标切片，绝不消费或修改缓冲区。
type sidebar struct {
	seq       uint64
	minSeq    uint64
	urgentRev uint64
	alerts    []sideAlertEntry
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

func (s *sidebar) recordAlert(a Alert) {
	s.seq++
	s.urgentRev++
	s.alerts = append(s.alerts, sideAlertEntry{seq: s.seq, alert: a})
	if len(s.alerts) > maxSideLogEntries {
		drop := len(s.alerts) - maxSideLogEntries
		if base := s.alerts[drop-1].seq; base > s.minSeq {
			s.minSeq = base
		}
		s.alerts = slices.Clone(s.alerts[drop:])
	}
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
		Alerts:     []Alert{},
	}
	if !full {
		for _, e := range c.sidebar.alerts {
			if e.seq > since {
				out.Alerts = append(out.Alerts, e.alert)
			}
		}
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

// failed 是交给中枢的没成时的回调：原因放进 side.failed；what 是说明做的什么（可以为空），原因接在后面。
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
)

// Exported 是 export 答的：存成的文件名和 Markdown。
type Exported struct {
	Name    string `json:"name"`
	Content string `json:"content"`
}

// exportTimeout 是 export 最多等多久（中枢自己的时限之外再留一点）。
const exportTimeout = 90 * time.Second

func init() {
	onLoop("alerts", func(c *Core, _ none) (any, error) {
		c.hub.OnAlert(func(a hub.Alert) {
			c.sidebar.recordAlert(Alert{Backend: a.Session.Backend, ID: a.Session.ID,
				Title: hub.SessionLabel(a.Session, i18n.Locale()), Kind: a.Kind.String()})
		})
		return ok, nil
	})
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
	if c.draftBook == nil && c.uiDrafts {
		return nil
	}
	return c.drafts().Forget(ids)
}

// find 找列着的会话（搜索结果、归档的也算）。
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
