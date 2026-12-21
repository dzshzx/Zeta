package chatpage

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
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

const (
	swarmDashActionScheme = "zeta-action"
	swarmDashOpenHost     = "open-member"
	swarmDashEvalTimeout  = 5 * time.Second
)

// swarmDashSession 持有协同工作板 WebView2 仪表盘实例与增量推送去重状态。
type swarmDashSession struct {
	sess  *previewSession
	err   error
	ready bool

	pushedHasPayload bool
	pushedRev        int
	pushedLoaded     bool
	pushedTotal      int
	pushedAlertCount int
	pushedLang       string
	pushedDark       bool

	pushMu    sync.Mutex
	pendingJS string
	pushing   bool
}

func (ds *swarmDashSession) close() {
	if ds == nil {
		return
	}
	ds.pushMu.Lock()
	ds.pendingJS = ""
	ds.pushMu.Unlock()
	if ds.sess != nil {
		ds.sess.Destroy()
		ds.sess = nil
	}
	ds.ready = false
	ds.pushedHasPayload = false
}

// enqueueEval 将仪表盘更新脚本串行合并后投递到沙箱 WebView，避免阻塞界面线程并丢弃过时的中间快照。
func (ds *swarmDashSession) enqueueEval(script string) {
	if ds == nil || ds.sess == nil || script == "" {
		return
	}
	ds.pushMu.Lock()
	ds.pendingJS = script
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
			code := ds.pendingJS
			ds.pendingJS = ""
			if code == "" || sess.ctx.Err() != nil {
				ds.pushing = false
				ds.pushMu.Unlock()
				return
			}
			ds.pushMu.Unlock()

			ctx, cancel := context.WithTimeout(sess.ctx, swarmDashEvalTimeout)
			_, _ = sess.EvalContext(ctx, code)
			cancel()
		}
	}()
}

// parseSwarmDashOpenMember 解析仪表盘回跳原生子对话的自定义动作链接 `zeta-action://open-member?id=<convID>`。
func parseSwarmDashOpenMember(rawURL string) (string, bool) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return "", false
	}
	if !strings.EqualFold(u.Scheme, swarmDashActionScheme) || !strings.EqualFold(u.Host, swarmDashOpenHost) {
		return "", false
	}
	id := strings.TrimSpace(u.Query().Get("id"))
	return id, id != ""
}

// buildSwarmDashUpdateScript 构造向沙箱 WebView 推送最新协同仪表盘状态与深浅色主题的脚本。
func buildSwarmDashUpdateScript(dash chat.SwarmDashboard, dark bool) (string, error) {
	raw, err := json.Marshal(dash)
	if err != nil {
		return "", err
	}
	safe := strings.NewReplacer(
		"\u2028", `\u2028`,
		"\u2029", `\u2029`,
		"</", `<\/`,
	).Replace(string(raw))
	return fmt.Sprintf("window.__zetaSwarmUpdate && window.__zetaSwarmUpdate(%s, %t);", safe, dark), nil
}

func (a *Page) ensureSwarmDashboard(p *chatPane, v *swarmView) {
	if v == nil || v.dash != nil {
		return
	}
	ds := &swarmDashSession{}
	v.dash = ds
	if err := registerPreviewProtocol(); err != nil {
		ds.err = err
		return
	}
	wv, err := a.createWebView(mygo.WebViewOptions{
		Page: mygo.PageOptions{
			Untrusted:   true,
			Session:     mygo.NewEphemeralSession(),
			ZoomControl: true,
			PinchZoom:   true,
		},
	})
	if err != nil {
		ds.err = err
		return
	}
	sess := newPreviewSession(wv, previewDocument{kind: previewKindSwarmDash}, false)
	ds.sess = sess

	sess.OnWillNavigate(func(e *mygo.NavigateEvent) {
		if e == nil || sess.sameSessionURL(e.URL) {
			return
		}
		e.PreventDefault()
		if convID, ok := parseSwarmDashOpenMember(e.URL); ok {
			a.post(func() {
				if p == a.pane {
					a.openSubagent(p, convID)
				}
			})
		}
	})
	sess.SetWindowOpenHandler(func(mygo.WindowOpenRequest) *mygo.WindowOptions {
		return nil
	})
	sess.OnDidFinishLoad(func() {
		a.post(func() {
			if v.dash == ds {
				ds.ready = true
				ds.pushedHasPayload = false
				viewstate.Refresh()
			}
		})
	})
	sess.OnDidFailLoad(func(err *mygo.LoadError) {
		if err != nil && (err.URL == "" || sess.sameSessionURL(err.URL)) {
			a.post(func() {
				if v.dash == ds {
					ds.err = err
					viewstate.Refresh()
				}
			})
		}
	})
	if err := wv.LoadURL(sess.url); err != nil {
		sess.Destroy()
		ds.sess = nil
		ds.err = err
	}
}

func (a *Page) syncSwarmDashboard(v *swarmView, board chat.SwarmBoard, lang string, dark bool) {
	if v == nil || v.dash == nil {
		return
	}
	ds := v.dash
	if ds.sess == nil || ds.err != nil || !ds.ready {
		return
	}
	if ds.pushedHasPayload &&
		ds.pushedRev == board.Rev &&
		ds.pushedLoaded == board.Loaded &&
		ds.pushedTotal == board.Total &&
		ds.pushedAlertCount == board.AlertCount &&
		ds.pushedLang == lang &&
		ds.pushedDark == dark {
		return
	}
	dash := chat.BuildSwarmDashboard(board, lang, time.Local)
	script, err := buildSwarmDashUpdateScript(dash, dark)
	if err != nil {
		return
	}
	ds.pushedHasPayload = true
	ds.pushedRev = board.Rev
	ds.pushedLoaded = board.Loaded
	ds.pushedTotal = board.Total
	ds.pushedAlertCount = board.AlertCount
	ds.pushedLang = lang
	ds.pushedDark = dark
	ds.enqueueEval(script)
}

func (a *Page) swarmDashboardBody(p *chatPane, v *swarmView, current func() chat.SwarmBoard) {
	c := ui.Current()
	ui.Divider().Style(style.NoShrink(true))
	ui.DynamicOn(viewstate.Changes(), func(uint64) {
		board := current()
		if !board.Loaded && p.state.Swarm != nil {
			board = chat.SwarmBoardFromState(p.state.Swarm)
		}
		if board.RemoteUnsupported {
			widget.Body("swarm/dashboard-remote", func() {
				swarmBoardNotices(v, board)
			})
			return
		}
		a.ensureSwarmDashboard(p, v)
		ds := v.dash
		if ds == nil || ds.err != nil || ds.sess == nil {
			errText := ""
			if ds != nil && ds.err != nil {
				errText = clientlocales.ErrorText(ds.err)
			}
			widget.Body("swarm/dashboard-fallback", func() {
				swarmBoardNotices(v, board)
				boardNoticeBox(locales.SwarmDashboardUnavailable(errText), widget.Failure)
				ui.Row().Style(style.Padding(8, 16), style.Gap(8)).Children(func() {
					widget.SmallButton(locales.SwarmModeNative()).OnClick(viewstate.Action(func() {
						v.dashboard = false
						v.closeDashboard()
					}))
				})
			})
			return
		}
		a.syncSwarmDashboard(v, board, c.Locale(), widget.Of().Dark)
		ui.Box().Key("swarm-dashboard-webview").Style(style.Grow(1), style.MinHeight(0), style.Width(style.Fill)).Children(func() {
			ui.WebView(ds.sess.Native()).Style(style.Width(style.Fill), style.Height(style.Fill))
		})
	})
}
