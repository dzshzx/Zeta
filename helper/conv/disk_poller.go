package conv

import "time"

// diskPoller 是供 swarmObserver 与 agentTreeObserver 共用的自适应落盘轮询骨架，
// 只在对话的 goroutine 里读写。
type diskPoller struct {
	reading  bool
	readGen  uint64
	timer    *time.Timer
	interval time.Duration
}

func (p *diskPoller) stopPoll() {
	if p.timer != nil {
		p.timer.Stop()
		p.timer = nil
	}
	p.interval = 0
}

// syncPoll 按 intervalFn 算出的最新间隔启停或重排下一次异步轮询；正在读时不重复排定时器。
func (p *diskPoller) syncPoll(
	do func(func()),
	intervalFn func() (time.Duration, bool),
	trigger func(),
) {
	interval, ok := intervalFn()
	if !ok {
		p.stopPoll()
		return
	}
	if p.reading {
		return
	}
	if p.timer != nil {
		if p.interval == interval {
			return
		}
		p.stopPoll()
	}
	var t *time.Timer
	t = time.AfterFunc(interval, func() {
		do(func() {
			if p.timer != t {
				return
			}
			p.timer = nil
			p.interval = 0
			trigger()
		})
	})
	p.timer = t
	p.interval = interval
}

// startAsync 在后台 goroutine 执行 ioFn，并经 do 回调回对话 goroutine；
// 若 readGen 在读取期间递增，stale 回调可由调用方过滤丢弃。
func (p *diskPoller) startAsync(
	do func(func()),
	bgAdd func(int),
	bgDone func(),
	ioFn func(),
	onDone func(gen uint64),
) bool {
	if p.reading {
		return false
	}
	gen := p.readGen
	p.reading = true
	if bgAdd != nil {
		bgAdd(1)
	}
	go func() {
		if bgDone != nil {
			defer bgDone()
		}
		ioFn()
		do(func() {
			p.reading = false
			onDone(gen)
		})
	}()
	return true
}
