package chatpage

import (
	"context"
	"sync"
	"time"

	"github.com/dzshzx/Zeta/hub/chat"
	clientlocales "github.com/dzshzx/Zeta/hub/locales"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/viewstate"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const swarmDashEvalTimeout = 5 * time.Second

type swarmDashSnapshot struct {
	board chat.SwarmBoard
	lang  string
	dark  bool
}

// swarmDashSession 持有协同工作板 WebView2 仪表盘实例与增量推送去重状态。
type swarmDashSession struct {
	sess    *previewSession
	err     error
	ready   bool
	loadSeq uint64

	pushedHasPayload bool
	pushedLoaded     bool
	pushedBoardRev   int
	pushedStateRev   uint64
	pushedLang       string
	pushedDark       bool
	knownConvIDs     map[string]bool

	onEvalFailed func()

	pushMu  sync.Mutex
	pending *swarmDashSnapshot
	pushing bool
}

func (ds *swarmDashSession) close() {
	if ds == nil {
		return
	}
	ds.pushMu.Lock()
	ds.pending = nil
	ds.pushMu.Unlock()
	if ds.sess != nil {
		ds.sess.Destroy()
		ds.sess = nil
	}
	ds.ready = false
	ds.pushedHasPayload = false
	ds.knownConvIDs = nil
}

// enqueueSnapshot 将最新只读看板快照合并入队，在后台线程执行投影、JSON 序列化并投递到沙箱 WebView。
func (ds *swarmDashSession) enqueueSnapshot(snap swarmDashSnapshot) {
	if ds == nil || ds.sess == nil {
		return
	}
	ds.pushMu.Lock()
	ds.pending = &snap
	if ds.pushing {
		ds.pushMu.Unlock()
		return
	}
	ds.pushing = true
	sess := ds.sess
	ds.pushMu.Unlock()

	go func() {
		for {
			ds.pushMu.Lock()
			next := ds.pending
			ds.pending = nil
			if next == nil || sess.ctx.Err() != nil {
				ds.pushing = false
				ds.pushMu.Unlock()
				return
			}
			ds.pushMu.Unlock()

			dash := chat.BuildSwarmDashboard(next.board, next.lang, time.Local)
			code, err := chat.BuildSwarmDashboardUpdateScript(dash, next.dark)
			if err != nil {
				if sess.ctx.Err() == nil && ds.onEvalFailed != nil {
					ds.onEvalFailed()
				}
				continue
			}
			if sess.ctx.Err() != nil {
				continue
			}
			ctx, cancel := context.WithTimeout(sess.ctx, swarmDashEvalTimeout)
			_, evalErr := sess.EvalContext(ctx, code)
			cancel()
			if evalErr != nil && sess.ctx.Err() == nil && ds.onEvalFailed != nil {
				ds.onEvalFailed()
			}
		}
	}()
}

func swarmHasConversationID(p *chatPane, convID string) bool {
	if p == nil || convID == "" {
		return false
	}
	if p.src != nil && p.src.Conv != nil {
		b := p.src.Conv.SwarmBoard()
		for _, m := range b.Members {
			if m.ConversationID == convID {
				return true
			}
		}
		for _, al := range b.Alerts {
			if al.ConversationID == convID {
				return true
			}
		}
	}
	if p.state.Swarm != nil {
		for _, m := range p.state.Swarm.Members {
			if m.ConversationID == convID {
				return true
			}
		}
	}
	return false
}

func (a *Page) ensureSwarmDashboard(p *chatPane, v *swarmView) {
	if v == nil || v.dash != nil {
		return
	}
	ds := &swarmDashSession{}
	ds.onEvalFailed = func() {
		a.post(func() {
			if v.dash == ds {
				ds.pushedHasPayload = false
			}
		})
	}
	v.dash = ds
	sess, err := a.openPreviewSession(previewDocument{kind: previewKindSwarmDash}, false, true, func(sess *previewSession) {
		sess.OnWillNavigate(func(e *mygo.NavigateEvent) {
			if e == nil || sess.sameSessionURL(e.URL) {
				return
			}
			e.PreventDefault()
			// 仪表盘成员点击由脚本赋值 location.href 触发，不可依赖 e.UserInitiated。
			if convID, ok := chat.ParseSwarmDashboardOpenMember(e.URL); ok {
				a.post(func() {
					if p != a.pane || !v.dashboard || v.dash != ds {
						return
					}
					if len(p.pages.stack) == 0 || p.pages.stack[len(p.pages.stack)-1].swarm != v {
						return
					}
					if !swarmHasConversationID(p, convID) && !ds.knownConvIDs[convID] {
						return
					}
					a.openSubagent(p, convID)
				})
			}
		})
		sess.SetWindowOpenHandler(func(mygo.WindowOpenRequest) *mygo.WindowOptions {
			return nil
		})
		sess.OnDidFinishLoad(func() {
			a.post(func() {
				if v.dash == ds && ds.sess != nil {
					ds.err = nil
					ds.ready = true
					ds.loadSeq++
					ds.pushedHasPayload = false
					viewstate.Refresh()
				}
			})
		})
		sess.OnDidFailLoad(func(err *mygo.LoadError) {
			if err != nil && (err.URL == "" || sess.sameSessionURL(err.URL)) {
				a.post(func() {
					if v.dash == ds {
						ds.close()
						ds.err = err
						viewstate.Refresh()
					}
				})
			}
		})
	})
	if err != nil {
		ds.err = err
		return
	}
	ds.sess = sess
}

func (a *Page) syncSwarmDashboard(v *swarmView, board chat.SwarmBoard, stateRev uint64, lang string, dark bool) {
	if v == nil || v.dash == nil {
		return
	}
	ds := v.dash
	if ds.sess == nil || ds.err != nil || !ds.ready {
		return
	}
	sameData := ds.pushedLoaded == board.Loaded &&
		((board.Loaded && ds.pushedBoardRev == board.Rev) || (!board.Loaded && ds.pushedStateRev == stateRev))
	if ds.pushedHasPayload && sameData && ds.pushedLang == lang && ds.pushedDark == dark {
		return
	}
	ds.pushedHasPayload = true
	ds.pushedLoaded = board.Loaded
	ds.pushedBoardRev = board.Rev
	ds.pushedStateRev = stateRev
	ds.pushedLang = lang
	ds.pushedDark = dark
	known := make(map[string]bool, len(board.Members)+len(board.Alerts))
	for _, m := range board.Members {
		if m.ConversationID != "" {
			known[m.ConversationID] = true
		}
	}
	for _, al := range board.Alerts {
		if al.ConversationID != "" {
			known[al.ConversationID] = true
		}
	}
	ds.knownConvIDs = known
	ds.enqueueSnapshot(swarmDashSnapshot{board: board, lang: lang, dark: dark})
}

func (a *Page) swarmDashboardBody(p *chatPane, v *swarmView, current func() chat.SwarmBoard) {
	c := ui.Current()
	ui.Divider().Style(style.NoShrink(true))

	effectiveBoard := func() chat.SwarmBoard {
		b := current()
		if !b.Loaded && p.state.Swarm != nil {
			return chat.SwarmBoardFromState(p.state.Swarm)
		}
		return b
	}
	pushLatest := func() {
		a.syncSwarmDashboard(v, effectiveBoard(), p.revs.Swarm, c.Locale(), widget.Of().Dark)
	}

	isRemote := func() bool {
		remote := p.state.Swarm != nil && p.state.Swarm.RemoteUnsupported
		if p.src.Conv != nil {
			if b := p.src.Conv.SwarmBoard(); b.Loaded {
				remote = b.RemoteUnsupported
			}
		}
		return remote
	}
	if isRemote() {
		v.closeDashboard()
	} else {
		a.ensureSwarmDashboard(p, v)
	}
	ui.Watch(viewstate.Bind(isRemote), func(remote, _ bool) {
		if remote {
			v.closeDashboard()
		} else if v.dash == nil {
			a.ensureSwarmDashboard(p, v)
			viewstate.Refresh()
		}
	})

	type syncKey struct {
		boardRev uint64
		stateRev uint64
		loadSeq  uint64
		ready    bool
		lang     string
		dark     bool
	}
	ui.Watch(viewstate.Bind(func() syncKey {
		ds := v.dash
		ready := ds != nil && ds.ready && ds.sess != nil && ds.err == nil
		var loadSeq uint64
		if ds != nil {
			loadSeq = ds.loadSeq
		}
		return syncKey{
			boardRev: p.revs.SwarmBoard,
			stateRev: p.revs.Swarm,
			loadSeq:  loadSeq,
			ready:    ready,
			lang:     c.Locale(),
			dark:     widget.Of().Dark,
		}
	}), func(k, _ syncKey) {
		if k.ready {
			pushLatest()
		}
	})

	type viewKey struct {
		remote         bool
		hasSess        bool
		errText        string
		watchFailed    string
		noticeBoardRev uint64
		noticeStateRev uint64
		lang           string
	}
	ui.DynamicOn(viewstate.Bind(func() viewKey {
		remote := isRemote()
		ds := v.dash
		errText := ""
		if ds != nil && ds.err != nil {
			errText = clientlocales.ErrorText(ds.err)
		}
		hasSess := !remote && ds != nil && ds.sess != nil && ds.err == nil
		var noticeBoardRev, noticeStateRev uint64
		if !hasSess {
			noticeBoardRev = p.revs.SwarmBoard
			noticeStateRev = p.revs.Swarm
		}
		return viewKey{
			remote:         remote,
			hasSess:        hasSess,
			errText:        errText,
			watchFailed:    v.watchFailed,
			noticeBoardRev: noticeBoardRev,
			noticeStateRev: noticeStateRev,
			lang:           c.Locale(),
		}
	}), func(k viewKey) {
		if k.remote {
			widget.Body("swarm/dashboard-remote", func() {
				swarmBoardNotices(v, effectiveBoard())
			})
			return
		}
		ds := v.dash
		if !k.hasSess || ds == nil || ds.sess == nil {
			widget.Body("swarm/dashboard-fallback", func() {
				swarmBoardNotices(v, effectiveBoard())
				boardNoticeBox(locales.SwarmDashboardUnavailable(k.errText), widget.Failure)
				ui.Row().Style(style.Padding(8, 16), style.Gap(8)).Children(func() {
					widget.SmallButton(locales.SwarmModeNative()).OnClick(viewstate.Action(func() {
						v.dashboard = false
						v.closeDashboard()
					}))
				})
			})
			return
		}
		if ds.ready {
			pushLatest()
		}
		ui.Box().Key("swarm-dashboard-webview").Style(style.Grow(1), style.MinHeight(0), style.Width(style.Fill)).Children(func() {
			ui.WebView(ds.sess.Native()).Style(style.Width(style.Fill), style.Height(style.Fill))
		})
	})
}
