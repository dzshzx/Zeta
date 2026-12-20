package chat

import (
	"context"
	"strconv"

	"github.com/dzshzx/Zeta/helper/coreapi"
)

// ForkSpec 是 ForkWith 的参数（类比 Open 的 Spec），用于在 conv.fork 应答返回前绑定新建对话的标识。
type ForkSpec struct {
	Last       string
	BeforeFork func(*Conversation)
}

// Fork 从条目 last 所在那一轮之后分支：返回新的对话，由这个客户端拿着（核心推来它的整份状态和条目），原对话不动。
// 新对话还没有会话号，发出第一条消息时才有；在那之前断线重连按核心给的 key 重新打开。
func (c *Conversation) Fork(ctx context.Context, last string) (*Conversation, error) {
	return c.ForkWith(ctx, ForkSpec{Last: last})
}

// ForkWith 同 Fork，可在发出 conv.fork 之前经 BeforeFork 完成编号与元数据绑定。
func (c *Conversation) ForkWith(ctx context.Context, spec ForkSpec) (*Conversation, error) {
	cl := c.client
	c.mu.Lock()
	openSpec := Spec{Cwd: c.state.Cwd, Harness: c.state.Harness, Options: c.spec.Options}
	if openSpec.Cwd == "" {
		openSpec.Cwd = c.spec.Cwd
	}
	c.mu.Unlock()
	resolved, harness, err := resolveSpecHarness(openSpec)
	if err != nil {
		return nil, err
	}
	cl.mu.Lock()
	cl.seq++
	fork := newResolvedConversation(cl, "w"+strconv.Itoa(cl.seq), resolved, harness, nil, "", 0)
	fork.forked = true
	cl.convs[fork.name] = fork
	cl.mu.Unlock()
	if spec.BeforeFork != nil {
		spec.BeforeFork(fork)
	}
	if err := c.do(func(v coreapi.Conv) error { return v.Fork(ctx, coreapi.ForkSpec{As: fork.name, Last: spec.Last}) }); err != nil {
		cl.forget(fork)
		return nil, err
	}
	fork.markOpened(0, 0)
	cl.notify()
	return fork, nil
}
