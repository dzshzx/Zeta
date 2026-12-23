package conv

import (
	"time"

	"github.com/dzshzx/Zeta/helper/usage"
)

const defaultLiveUsagePoll = 2 * time.Second

// liveUsageState 管一个对话的磁盘实时账本轮询定时器（Antigravity 主会话进行中步数与子代理 / swarm 成员）。
// 只在对话的 goroutine 里读写。
type liveUsageState struct {
	timer   *time.Timer
	reading bool
	pending bool
	dirty   bool
	readGen int
}

func (s *liveUsageState) stopTimer() {
	if s.timer != nil {
		s.timer.Stop()
		s.timer = nil
	}
}

func (c *Conversation) stopLiveUsagePoll() {
	c.liveUsage.readGen++
	c.liveUsage.pending = false
	c.liveUsage.dirty = false
	c.liveUsage.stopTimer()
}

func (c *Conversation) liveUsagePollInterval() (time.Duration, bool) {
	if c.session == "" || c.tool().LiveUsage == nil {
		return 0, false
	}
	if c.allHoldersAway() {
		return 0, false
	}
	if !c.busy && c.activeBackgroundCount() == 0 {
		return 0, false
	}
	return firstPositive(c.deps.Poll.LiveUsage, defaultLiveUsagePoll), true
}

func (c *Conversation) syncLiveUsagePoll() {
	interval, ok := c.liveUsagePollInterval()
	if !ok {
		c.liveUsage.stopTimer()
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

// refreshLiveUsage 异步读一次磁盘上的完整会话账本快照，写进 usage.Tracker、同步实时用户消息的稳定 TurnID 并同步轮询状态。
// 若前一次读取尚未返回，登记 pending 并在其完成后立即补读，避免回合或任务结束时的终态刷新被丢弃。
func (c *Conversation) refreshLiveUsage() {
	if c.allHoldersAway() {
		dirty := c.session != "" && c.tool().LiveUsage != nil
		c.stopLiveUsagePoll()
		c.liveUsage.dirty = dirty
		return
	}
	read := c.tool().LiveUsage
	if c.session == "" || read == nil {
		c.syncLiveUsagePoll()
		return
	}
	c.liveUsage.dirty = false
	if c.liveUsage.reading {
		c.liveUsage.pending = true
		return
	}
	c.liveUsage.pending = false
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
				changed := c.usage.SetLedger(*u)
				if c.syncLedgerTurnIDs(u) {
					changed = true
				}
				if changed {
					c.changed()
				}
			}
			if c.liveUsage.pending {
				c.liveUsage.pending = false
				c.refreshLiveUsage()
				return
			}
			c.syncLiveUsagePoll()
		})
	}()
}

// syncLedgerTurnIDs 将磁盘账本中尚未绑定的真实用户轮 TurnID（step-<N>）按时间顺序绑定到实时发出的未绑定用户消息条目，
// 优先使用包含 0-token 轮且不含合成前导轮的 UserTurnIDs，避免取消轮或前导模型步导致后续 TurnStats 胶囊错位。
func (c *Conversation) syncLedgerTurnIDs(snap *usage.LedgerSnapshot) bool {
	if snap == nil || len(c.r.Items) == 0 {
		return false
	}
	hasUnbound := false
	for _, it := range c.r.Items {
		if isUser(it) && it.TurnID == "" {
			hasUnbound = true
			break
		}
	}
	if !hasUnbound {
		return false
	}
	turnIDs := snap.UserTurnIDs
	if len(turnIDs) == 0 {
		if len(snap.Turns) == 0 {
			return false
		}
		turnIDs = make([]string, 0, len(snap.Turns))
		for _, t := range snap.Turns {
			if t.TurnID != "" {
				turnIDs = append(turnIDs, t.TurnID)
			}
		}
	}
	if len(turnIDs) == 0 {
		return false
	}
	turnIdxByID := make(map[string]int, len(turnIDs))
	for i, id := range turnIDs {
		if id != "" {
			turnIdxByID[id] = i
		}
	}
	lastBoundTurnIdx := -1
	lastBoundItemIdx := -1
	for i, it := range c.r.Items {
		if !isUser(it) || it.TurnID == "" {
			continue
		}
		if idx, ok := turnIdxByID[it.TurnID]; ok {
			if idx > lastBoundTurnIdx {
				lastBoundTurnIdx = idx
			}
			lastBoundItemIdx = i
		}
	}
	turnPos := lastBoundTurnIdx + 1
	changed := false
	for i := lastBoundItemIdx + 1; i < len(c.r.Items) && turnPos < len(turnIDs); i++ {
		it := c.r.Items[i]
		if !isUser(it) || it.TurnID != "" {
			continue
		}
		for turnPos < len(turnIDs) && turnIDs[turnPos] == "" {
			turnPos++
		}
		if turnPos >= len(turnIDs) {
			break
		}
		it.SetTurnID(turnIDs[turnPos])
		turnPos++
		changed = true
	}
	return changed
}
