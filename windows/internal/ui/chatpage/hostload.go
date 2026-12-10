package chatpage

import (
	"context"
	"time"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/ui"
)

// 输入栏上的负载标识（同手机版 HostLoad.kt 的 HostCpuButton）：对话所在主机整机的 CPU 使用率，经那台核心的 system.cpu 隔几秒问一次；
// 对话里有了消息、聊天窗格开着时才问。圆里只写百分数（和底栏一样单色），悬停提示与读屏名字里写全。

const (
	hostLoadEvery = 5 * time.Second // 隔多久问一次（Claude Code 状态栏是 15 秒，这里在眼前，快一些）
)

// hostLoad 是一个对话窗格的负载读数。
type hostLoad struct {
	cpu    *coreapi.CPU // 最近一次读到的，还没读到或读不成时为 nil
	asking bool
	next   time.Time // 下次什么时候问
}

// hostLoadChip 是输入栏底栏最后、上下文圆环右边的负载标识：圆里写 CPU 百分数（两位，满载写 99）。还没有数（没问到、问不成、
// 那台不让读）时不画：这个圆钮只靠数字认得出，空着看不出是什么（同手机版）。
func (a *Page) hostLoadChip(c *ui.Context, p *chatPane) {
	if newChat(p) {
		return
	}
	a.pollHostLoad(c, p)
	cpu := p.load.cpu
	if cpu == nil || cpu.Percent == nil {
		return
	}
	n := *cpu.Percent
	tip := locales.HostLoadTip(a.hub.Name(p.src.Backend), n, cpu.Cores)
	widget.BarBadge(c, tip, func(ink ui.Color) { widget.BarDigits(c, n, ink) })
}

// pollHostLoad 到点时在后台问一次，下一次排在这次问的时刻之后 hostLoadEvery。
// 窗口不可见或失焦时暂停轮询，避免后台或被遮挡时持续发请求并触发整窗重建。
func (a *Page) pollHostLoad(c *ui.Context, p *chatPane) {
	w := a.shell.Window()
	if !w.Visible() || !w.Foreground() {
		return
	}
	now := c.Now()
	if p.load.asking {
		return
	}
	if wait := p.load.next.Sub(now); wait > 0 {
		c.After(wait)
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
