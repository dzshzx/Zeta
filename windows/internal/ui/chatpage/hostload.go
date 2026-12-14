package chatpage

import (
	"context"
	"time"

	"github.com/dzshzx/Zeta/windows/internal/ui/viewstate"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// 输入栏上的负载标识（同手机版 HostLoad.kt 的 HostCpuButton）：对话所在主机整机的 CPU 使用率，经那台核心的 system.cpu 隔几秒问一次；
// 对话里有了消息、聊天窗格开着时才问。圆里只写百分数（和底栏一样单色），悬停提示与读屏名字里写全。

const (
	hostLoadEvery = 5 * time.Second // 隔多久问一次（Claude Code 状态栏是 15 秒，这里在眼前，快一些）
)

type hostLoad struct {
	cpu    *coreapi.CPU // 最近一次读到的，还没读到或读不成时为 nil
	asking bool
	next   time.Time // 下次什么时候问
}

// hostLoadChip 是输入栏底栏最后、上下文圆环右边的负载标识：圆里写 CPU 百分数（两位，满载写 99）。还没有数（没问到、问不成、
// 那台不让读）时不画：这个圆钮只靠数字认得出，空着看不出是什么（同手机版）。
func (a *Page) hostLoadChip(p *chatPane) {
	c := ui.Current()
	query := func() {
		if !newChat(p) {
			a.pollHostLoad(p)
		}
	}
	type pollState struct {
		asking, active bool
		next           time.Time
	}
	// 定时器属于当前页。失焦、隐藏或切换对话时取消，回到前台重新检查到期时间。
	ui.DynamicOn(viewstate.Bind(func() pollState {
		w := a.shell.Window()
		return pollState{p.load.asking, !newChat(p) && w.Visible() && w.Foreground(), p.load.next}
	}), func(s pollState) {
		if !s.active || s.asking {
			return
		}
		if wait := s.next.Sub(c.Now()); wait > 0 {
			ui.OnCleanup(c.After(wait, query))
			return
		}
		query()
	})
	chatBranch(func() *coreapi.CPU { return p.load.cpu }, func() {
		cpu := p.load.cpu
		if newChat(p) || cpu == nil || cpu.Percent == nil {
			return
		}
		n := *cpu.Percent
		tip := locales.HostLoadTip(a.hub.Name(p.src.Backend), n, cpu.Cores)
		widget.BarBadge(tip, func(ink s.Color) { widget.BarDigits(n, ink) })
	})
}

// pollHostLoad 到点时在后台问一次，下一次排在这次问的时刻之后 hostLoadEvery。
// 窗口不可见或失焦时暂停轮询，避免后台或被遮挡时持续发请求并触发整窗重建。
func (a *Page) pollHostLoad(p *chatPane) {
	c := ui.Current()
	w := a.shell.Window()
	if !w.Visible() || !w.Foreground() {
		return
	}
	now := c.Now()
	if p.load.asking {
		return
	}
	if now.Before(p.load.next) {
		return
	}
	r := a.hub.Remote(p.src.Backend)
	if r == nil {
		return
	}
	p.load.asking, p.load.next = true, now.Add(hostLoadEvery) // 界面的时钟（测试里拨得动）
	core := r.Core
	a.async(func() func() {
		ctx, cancel := context.WithTimeout(context.Background(), hostLoadEvery)
		defer cancel()
		cpu, err := core.CPU(ctx)
		return func() {
			p.load.asking = false
			p.load.cpu = nil
			if err == nil {
				p.load.cpu = &cpu
			}
		}
	})
}
