package conv

import (
	"errors"
	"slices"

	"github.com/dzshzx/Zeta/helper/agystore"
	"github.com/dzshzx/Zeta/helper/transcript"
)

// listArtifacts 是这个会话的工件；工具没有工件或还没有会话号时是空的。
func (c *Conversation) listArtifacts() []agystore.ArtifactInfo {
	artifacts := c.tool().Artifacts
	if c.session == "" || artifacts == nil {
		return []agystore.ArtifactInfo{}
	}
	list := artifacts(c.session)
	if list == nil {
		return []agystore.ArtifactInfo{}
	}
	return list
}

func (c *Conversation) readArtifact(name string) (agystore.ArtifactContent, error) {
	read := c.tool().ReadArtifact
	if c.session == "" || read == nil {
		return agystore.ArtifactContent{}, errors.New("当前对话没有可读取的产物")
	}
	return read(c.session, name)
}

// swarmView 是推出去的工作板；只有工具读得到工作板（Harness.Swarm）时才会有。
func (c *Conversation) swarmView() *agystore.SwarmState {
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

func (c *Conversation) readSwarmSnapshot() *agystore.SwarmSnapshot {
	read := c.tool().Swarm
	if c.session == "" || read == nil {
		return nil
	}
	return read(c.session)
}

// refreshSwarmOnly 从落盘同步慢变 swarm 状态与活跃看板订阅，返回慢变状态是否有变化（不触发 changed 和轮询启停）。
func (c *Conversation) refreshSwarmOnly() bool {
	c.swarmWatch.readGen++
	return c.applySwarmSnapshot(c.readSwarmSnapshot())
}

// refreshSwarm 从落盘刷新 swarm 状态，变化时标记推送并同步轮询状态。
func (c *Conversation) refreshSwarm() {
	if c.refreshSwarmOnly() {
		c.changed()
	}
	c.syncSwarmPoll()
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

// observeSwarmAssistant 记录新发起的 swarm 相关工具调用并在有落盘时顺手刷新。
func (c *Conversation) observeSwarmAssistant(m *transcript.Message) {
	if c.tool().Swarm == nil || m == nil {
		return
	}
	hit := false
	for _, b := range m.Content.Blocks {
		if b.Type == "tool_use" && agystore.IsSwarmTool(b.Name) {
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
	if c.tool().Swarm == nil || m == nil || len(c.swarmToolIDs) == 0 {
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
