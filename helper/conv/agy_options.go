package conv

import (
	"errors"
	"slices"
	"time"

	"github.com/dzshzx/Zeta/helper/agystore"
	"github.com/dzshzx/Zeta/helper/transcript"
)

const defaultSwarmPoll = 3 * time.Second

func (c *Conversation) listArtifacts() []agystore.ArtifactInfo {
	if !c.isAgy() || c.session == "" || c.deps.Artifacts == nil {
		return []agystore.ArtifactInfo{}
	}
	list := c.deps.Artifacts(c.session)
	if list == nil {
		return []agystore.ArtifactInfo{}
	}
	return list
}

func (c *Conversation) readArtifact(name string) (agystore.ArtifactContent, error) {
	if !c.isAgy() || c.session == "" || c.deps.ReadArtifact == nil {
		return agystore.ArtifactContent{}, errors.New("当前对话没有可读取的产物")
	}
	return c.deps.ReadArtifact(c.session, name)
}

func (c *Conversation) swarmView() *agystore.SwarmState {
	if !c.isAgy() {
		return nil
	}
	return agystore.CloneSwarm(c.swarm)
}

// swarmWorkingCount 返回当前存活进程下正在工作的 swarm 成员数。
// agy acp 退出后所有成员进程随之终止，因此进程不在时记为 0，避免已结束的历史会话阻止空闲回收或误报后台任务。
func (c *Conversation) swarmWorkingCount() int {
	if c.proc == nil || c.swarm == nil {
		return 0
	}
	return c.swarm.WorkingCount
}

func (c *Conversation) readSwarmState() *agystore.SwarmState {
	if !c.isAgy() || c.session == "" || c.deps.Swarm == nil {
		return nil
	}
	return c.deps.Swarm(c.session).State()
}

// refreshSwarmOnly 从落盘同步慢变 swarm 状态，返回是否有变化（不触发 changed 和轮询启停）。
func (c *Conversation) refreshSwarmOnly() bool {
	next := c.readSwarmState()
	if swarmStateEqual(c.swarm, next) {
		return false
	}
	c.swarm = next
	return true
}

// refreshSwarm 从落盘刷新 swarm 状态，变化时标记推送并同步低频轮询状态。
func (c *Conversation) refreshSwarm() {
	if c.refreshSwarmOnly() {
		c.changed()
	}
	c.syncSwarmWatch()
}

// shouldPollSwarm：仅在 Antigravity 对话存在已落盘的 swarm，且进程仍存活或有客户端看着时低频刷新。
func (c *Conversation) shouldPollSwarm() bool {
	return c.isAgy() && c.session != "" && c.deps.Swarm != nil && c.swarm != nil && (c.proc != nil || len(c.holders) > 0)
}

func (c *Conversation) syncSwarmWatch() {
	if !c.shouldPollSwarm() {
		c.stopSwarmWatch()
		return
	}
	if c.watchingSwarm {
		return
	}
	c.watchingSwarm = true
	stop := make(chan struct{})
	c.swarmStop = stop
	session := c.session
	c.bg.Add(1)
	go func() {
		defer c.bg.Done()
		c.followSwarm(session, stop)
	}()
}

func (c *Conversation) stopSwarmWatch() {
	if !c.watchingSwarm {
		return
	}
	c.watchingSwarm = false
	if c.swarmStop != nil {
		close(c.swarmStop)
		c.swarmStop = nil
	}
}

func (c *Conversation) followSwarm(session string, stop <-chan struct{}) {
	interval := c.deps.SwarmPoll
	if interval <= 0 {
		interval = defaultSwarmPoll
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
		case <-stop:
			return
		case <-c.quit:
			return
		}
		snap := c.deps.Swarm(session)
		next := make(chan string, 1)
		c.do(func() { next <- c.swarmPolled(session, stop, snap) })
		select {
		case s, ok := <-next:
			if !ok || s == "" {
				return
			}
			session = s
		case <-stop:
			return
		case <-c.quit:
			return
		}
	}
}

func (c *Conversation) swarmPolled(session string, stop <-chan struct{}, snap *agystore.SwarmSnapshot) string {
	// 已被新一轮轮询替代或停掉
	if !c.watchingSwarm || c.swarmStop != stop {
		return ""
	}
	if session == c.session {
		next := snap.State()
		if !swarmStateEqual(c.swarm, next) {
			c.swarm = next
			c.changed()
		}
	}
	if !c.shouldPollSwarm() {
		c.stopSwarmWatch()
		return ""
	}
	return c.session
}

func swarmStateEqual(a, b *agystore.SwarmState) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.Title == b.Title &&
		a.WorkingCount == b.WorkingCount &&
		a.AlertCount == b.AlertCount &&
		a.RemoteUnsupported == b.RemoteUnsupported &&
		a.Backend == b.Backend &&
		a.ReadError == b.ReadError &&
		slices.Equal(a.Members, b.Members)
}

func isSwarmToolName(name string) bool {
	switch name {
	case "swarm", "post_message", "read_board", "swarm_wait":
		return true
	}
	return false
}

// observeSwarmAssistant 记录新发起的 swarm 相关工具调用并在有落盘时顺手刷新。
func (c *Conversation) observeSwarmAssistant(m *transcript.Message) {
	if !c.isAgy() || m == nil {
		return
	}
	hit := false
	for _, b := range m.Content.Blocks {
		if b.Type == "tool_use" && isSwarmToolName(b.Name) {
			if b.ID != "" {
				c.swarmToolIDs[b.ID] = true
			}
			hit = true
		}
	}
	if hit {
		c.refreshSwarm()
	}
}

// observeSwarmUser 在 swarm 相关工具调用返回结果后立即刷新落盘状态（第一次 swarm 调用完成后落盘目录已存在）。
func (c *Conversation) observeSwarmUser(m *transcript.Message) {
	if !c.isAgy() || m == nil || len(c.swarmToolIDs) == 0 {
		return
	}
	hit := false
	for _, b := range m.Content.Blocks {
		if b.Type == "tool_result" && c.swarmToolIDs[b.ToolUseID] {
			delete(c.swarmToolIDs, b.ToolUseID)
			hit = true
		}
	}
	if hit {
		c.refreshSwarm()
	}
}
