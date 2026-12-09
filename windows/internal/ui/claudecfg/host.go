package claudecfg

import (
	"context"
	"slices"

	"github.com/dzshzx/Zeta/helper/coreapi"
	cfg "github.com/dzshzx/Zeta/hub/claudecfg"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/async"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/ui"
)

// Host 是一台主机上不分工具、整台一份的设置（现在是闲置超时 system.idle，存在那台主机上，各工具的进程共用），
// 画在设备页「这台设备」一组里；各工具自己的设置在 Page。
type Host struct {
	core        *coreapi.Client
	run, post   func(func()) // 同 Options 的 Run、Post
	scope       *async.Scope
	idle        *int // 闲置超时（分钟），还没读到时是 nil
	idleWorking bool // 正在改闲置超时
	notice      *notice
}

// NewHost 建一台主机的整台设置；core 是那台的核心（用哪种工具的都行，system.idle 不分工具），run、post 同 Options。
func NewHost(core *coreapi.Client, run, post func(func())) *Host {
	h := &Host{core: core, run: run, post: post}
	h.scope = async.NewScope(async.FromRunPost(
		func(fn func()) { h.run(fn) },
		func(fn func()) { h.post(fn) },
	))
	return h
}

// Load 读那台的闲置超时（可能在别的客户端上改过）。读不到（那边的 Zeta 服务比这个旧）时那一项灰着。
func (h *Host) Load() {
	h.scope.GoTimeout(timeout, func(ctx context.Context) func() {
		m, err := h.core.IdleMinutes(ctx)
		return func() {
			if err == nil {
				h.idle = &m
			}
		}
	})
}

// IdleRow 是「闲置超时」：存着的值不在几档里时（在别的客户端上设的）也列出来；还没读到时灰着。
func (h *Host) IdleRow(l *widget.List) {
	c := l.Context()
	points := slices.Clone(cfg.IdleChoices)
	selected := -1
	if h.idle != nil {
		if !slices.Contains(points, *h.idle) {
			points = append(points, *h.idle)
		}
		selected = slices.Index(points, *h.idle)
	}
	var labels []string
	for _, m := range points {
		labels = append(labels, idleLabel(m))
	}
	item(l, locales.ClaudecfgIdleTimeout(), "", func() {
		value := "—"
		if selected >= 0 && selected < len(labels) {
			value = labels[selected]
		}
		widget.SelectMenuWithValue(c, "idle-timeout", locales.ClaudecfgIdleTimeout(), value, labels, selected, h.idle == nil || h.idleWorking, func(i int) {
			if h.idleWorking {
				return
			}
			minutes := points[i]
			h.idleWorking = true
			h.scope.GoTimeout(timeout, func(ctx context.Context) func() {
				m, err := h.core.SetIdleMinutes(ctx, minutes)
				return func() {
					h.idleWorking = false
					if err != nil {
						h.notice = &notice{title: locales.ClaudecfgChangeFailed(), message: err.Error(), open: true}
						return
					}
					h.idle = &m
				}
			})
		})
	})
}

// Dialogs 是改没成时的提示框；和 IdleRow 画在同一页上。
func (h *Host) Dialogs(c *ui.Context) {
	n := h.notice
	if n == nil {
		return
	}
	widget.Alert(c, &n.open, n.title, n.message, widget.Action{Label: locales.ClaudecfgOK(), Style: widget.Recommend})
	if !n.open {
		h.notice = nil
	}
}
