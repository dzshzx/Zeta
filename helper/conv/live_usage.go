package conv

import "time"

const defaultLiveUsagePoll = 2 * time.Second

// liveUsageState 管一个对话的落盘实时用量轮询定时器（Antigravity 主会话进行中步数与子代理 / swarm 成员）。
// 只在对话的 goroutine 里读写。
type liveUsageState struct {
	timer   *time.Timer
	reading bool
	readGen int
}

func (c *Conversation) stopLiveUsagePoll() {
	c.liveUsage.readGen++
	if c.liveUsage.timer != nil {
		c.liveUsage.timer.Stop()
		c.liveUsage.timer = nil
	}
}

func (c *Conversation) liveUsagePollInterval() (time.Duration, bool) {
	if c.session == "" || c.tool().LiveUsage == nil {
		return 0, false
	}
	if !c.busy && c.backgroundTasks == 0 && c.swarmWorkingCount() == 0 {
		return 0, false
	}
	return firstPositive(c.deps.LiveUsagePoll, defaultLiveUsagePoll), true
}

func (c *Conversation) syncLiveUsagePoll() {
	interval, ok := c.liveUsagePollInterval()
	if !ok {
		if c.liveUsage.timer != nil {
			c.liveUsage.timer.Stop()
			c.liveUsage.timer = nil
		}
		return
	}
	if c.liveUsage.reading || c.liveUsage.timer != nil {
		return
	}
	var t *time.Timer
	t = time.AfterFunc(interval, func() {
		c.do(func() {
			if c.liveUsage.timer != t {
				return
			}
			c.liveUsage.timer = nil
			c.refreshLiveUsage()
		})
	})
	c.liveUsage.timer = t
}

// refreshLiveUsage 异步读一次落盘主会话与子会话用量，写进 usage.Tracker 并同步轮询状态。
func (c *Conversation) refreshLiveUsage() {
	read := c.tool().LiveUsage
	if c.session == "" || read == nil || c.liveUsage.reading {
		c.syncLiveUsagePoll()
		return
	}
	session := c.session
	gen := c.liveUsage.readGen
	c.liveUsage.reading = true
	c.bg.Add(1)
	go func() {
		defer c.bg.Done()
		u := read(session)
		c.do(func() {
			c.liveUsage.reading = false
			if gen == c.liveUsage.readGen && session == c.session && u != nil {
				if c.usage.SetExternalUsage(*u) {
					c.changed()
				}
			}
			c.syncLiveUsagePoll()
		})
	}()
}
