package chat

import (
	"context"
	"strings"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/hub/chat/items"
)

// Events 是 Client 上所有对话的结构化生命周期事件回调。
// 回调在收推送或操作的 goroutine 上同步触发，不得阻塞。
type Events struct {
	// OnState 在 conv.state 合并完成后触发，携带前后两份 State 快照。
	OnState func(conv *Conversation, prev, next State)
	// OnTurnFinish 在收到 conv.turn(finished) 时触发，此时 conv.Busy() 仍为 true。
	// 调用方应先触发 turnEnding，再调用 clearBusy() 将 busy 置为 false，最后触发 turnFinished。
	// 未设置时由 Conversation 同步清除 busy。
	OnTurnFinish func(conv *Conversation, turn Turn, answer string, clearBusy func())
	// OnClose 在对话关闭（Close）时触发，携带关闭前的核心 key 与 session。
	OnClose func(conv *Conversation, key, session string)
}

// SetDesiredAway 同步更新本地 away 期望状态；值变化或此前下发失败尚未对齐时返回 true，提示调用方触发 FlushOptions。
func (c *Conversation) SetDesiredAway(away bool) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.spec.Options.Away != away {
		c.spec.Options.Away = away
		c.optSeq++
	}
	return c.optSeq > c.sentOptSeq
}

// SetAway 通知核心该对话的持有者当前是否不在前台观看（经 conv.options 串行下发，重连时沿用）。已对齐时跳过发送。
func (c *Conversation) SetAway(ctx context.Context, away bool) error {
	if !c.SetDesiredAway(away) {
		return nil
	}
	return c.FlushOptions(ctx)
}

// FlushOptions 在单对话串行锁保护下把最新 Options 下发给核心；
// 若下发期间又有新改动，则自动再冲刷一轮，避免并发切换乱序覆盖；若失败则保留未对齐序号供下次重试。
func (c *Conversation) FlushOptions(ctx context.Context) error {
	c.optMu.Lock()
	defer c.optMu.Unlock()
	for {
		c.mu.Lock()
		seq := c.optSeq
		if c.sentOptSeq >= seq {
			c.mu.Unlock()
			return nil
		}
		o := c.spec.Options
		c.mu.Unlock()
		if err := c.do(func(v coreapi.Conv) error { return v.SetOptions(ctx, o) }); err != nil {
			return err
		}
		c.mu.Lock()
		if c.sentOptSeq < seq {
			c.sentOptSeq = seq
		}
		done := c.optSeq <= c.sentOptSeq
		c.mu.Unlock()
		if done {
			return nil
		}
	}
}

// Preset 给该对话预设模型、思考强度与追加系统提示词（conv.preset，定时任务/通知触发用）。
func (c *Conversation) Preset(ctx context.Context, model, effort, hint string) error {
	return c.do(func(v coreapi.Conv) error { return v.Preset(ctx, model, effort, hint) })
}

// Busy 报告该对话此刻是否仍处于回答轮次中（包含 conv.state.busy 与尚未完成 turnFinished 收尾的轮次）。
func (c *Conversation) Busy() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.state.Busy || c.turnRunning
}

// LastAnswer 返回本轮（最后一条用户消息之后）最后一条助手回答的文本，没有时为空。
func (c *Conversation) LastAnswer() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return lastAnswerText(c.items)
}

func lastAnswerText(list []items.Item) string {
	for i := len(list) - 1; i >= 0; i-- {
		if list[i].Kind == items.User {
			break
		}
		if list[i].Kind == items.Answer {
			if strings.TrimSpace(list[i].Text) == "" && strings.TrimSpace(list[i].DisplayText()) == "" {
				continue
			}
			return strings.TrimSpace(list[i].DisplayText())
		}
	}
	return ""
}
