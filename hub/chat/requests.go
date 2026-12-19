package chat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/prompt"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/hub/locales"
)

// Send 发一条消息；回答进行中时核心让它排队。
func (c *Conversation) Send(ctx context.Context, m coreapi.Outgoing) error {
	return c.do(func(v coreapi.Conv) error { return v.Send(ctx, m) })
}

// Interrupt 停止这一轮，排队的消息撤回。
func (c *Conversation) Interrupt(ctx context.Context) error {
	return c.do(func(v coreapi.Conv) error { return v.Interrupt(ctx) })
}

// Steer 立即插话（终端里的 send now）：把排队的第一条马上送进这一轮。
func (c *Conversation) Steer(ctx context.Context) error {
	return c.do(func(v coreapi.Conv) error { return v.Steer(ctx) })
}

// Cancel 撤回一条排队的消息；recall 时放回输入框（State.Recalled）。
func (c *Conversation) Cancel(ctx context.Context, uuid string, recall bool) error {
	return c.do(func(v coreapi.Conv) error { return v.Cancel(ctx, uuid, recall) })
}

// TakeRecalled 取走撤回放回输入框的那条，输入框把它填进去。没有时返回 nil。
func (c *Conversation) TakeRecalled(ctx context.Context) (*coreapi.Message, error) {
	if err := c.ready(); err != nil {
		return nil, err
	}
	m, err := c.api.TakeRecalled(ctx)
	return m, err
}

func (c *Conversation) Answer(ctx context.Context, requestID string, r prompt.Reply) error {
	reply := coreapi.Reply{Kind: coreapi.ReplyKind(r.Kind), Feedback: r.Feedback, Mode: r.Mode, Answers: r.Answers, Notes: r.Notes}
	return c.do(func(v coreapi.Conv) error { return v.Answer(ctx, requestID, reply) })
}

// FormError 是 MCP 表单填得不对：键 → 那一项的问题。表单留着，改了再交。
type FormError map[string]string

func (e FormError) Error() string {
	keys := slices.Sorted(maps.Keys(e))
	parts := make([]string, len(keys))
	for i, k := range keys {
		parts[i] = locales.ChatFormProblem(k, e[k])
	}
	return locales.ChatFormInvalid(strings.Join(parts, locales.ChatFormProblemSeparator()))
}

// Elicit 回应 MCP 表单或网址。values 是表单里填的：键 → 输入框里的字，多选是选中的各值，开关是 "true"/"false"。
// 填得不对时返回 FormError。
func (c *Conversation) Elicit(ctx context.Context, requestID string, action prompt.ElicitAction, values map[string][]string) error {
	if err := c.ready(); err != nil {
		return err
	}
	problems, err := c.api.Elicit(ctx, requestID, coreapi.ElicitAction(action), values)
	if len(problems) > 0 {
		return FormError(problems)
	}
	return err
}

// SetModel、SetEffort、SetMode 只管这个对话的模型、思考强度、权限模式；nil 回到默认。选的这边也记着，
// 之后打开时带上（coreapi.Choices）：这次没送到、或核心里那份没了，重新打开时核心照它补回来。
func (c *Conversation) SetModel(ctx context.Context, value *string) error {
	c.keepChoice(&c.spec.Choices.Model, value)
	return c.do(func(v coreapi.Conv) error { return v.SetModel(ctx, value) })
}

// SetEffort 见 SetModel。
func (c *Conversation) SetEffort(ctx context.Context, value *string) error {
	c.keepChoice(&c.spec.Choices.Effort, value)
	return c.do(func(v coreapi.Conv) error { return v.SetEffort(ctx, value) })
}

// SetSpeed 选 Codex 对话的速度档（sessionproto.SpeedStandard 等），下一轮起生效；记进 Choices，见 SetModel。
func (c *Conversation) SetSpeed(ctx context.Context, value string) error {
	c.keepChoice(&c.spec.Choices.Speed, &value)
	return c.do(func(v coreapi.Conv) error { return v.SetSpeed(ctx, value) })
}

// SetMode 见 SetModel。
func (c *Conversation) SetMode(ctx context.Context, value *string) error {
	c.keepChoice(&c.spec.Choices.Mode, value)
	err := c.do(func(v coreapi.Conv) error { return v.SetMode(ctx, value) })
	// 核心收下后隔一会才推状态，断着时重开才补回去：先按选的显示，接着选的也在它上面算。
	if err == nil || errors.Is(err, errNotConnected) {
		c.showMode(value)
	}
	return err
}

func (c *Conversation) showMode(value *string) {
	user := ""
	if value != nil {
		user = *value
	}
	c.mu.Lock()
	same := c.state.Mode.User == user
	if !same {
		c.state.Mode.User = user
		c.revs.Core++
		c.revs.Composer++
	}
	c.mu.Unlock()
	if !same {
		c.changed()
		c.client.notify()
	}
}

// TogglePermission 在这个对话现在的模式上选中逐项权限 key 的 value，已经选中的再选一次是取消（sessionproto.HarnessInfo.TogglePermission）。
func (c *Conversation) TogglePermission(ctx context.Context, key, value string) error {
	c.toggling.Lock()
	defer c.toggling.Unlock()
	s := c.State()
	info := harnessInfo(s.Harness)
	if !info.HasPermission(key, value) {
		return fmt.Errorf("unknown permission: %s=%s", key, value)
	}
	mode := info.TogglePermission(s.Mode.Effective(), key, value)
	return c.SetMode(ctx, &mode)
}

// SetAllowAll 开关 Antigravity 对话的「本对话全部放行」：只管这个对话，不改设置；锁定时（State.AllowAll.Locked）关不掉。
// 同 SetMode 记进 Choices。
func (c *Conversation) SetAllowAll(ctx context.Context, on bool) error {
	c.mu.Lock()
	c.spec.Choices.AllowAll = &on
	c.mu.Unlock()
	return c.do(func(v coreapi.Conv) error { return v.SetAllowAll(ctx, on) })
}

// SetHarness 切换尚未开始的新对话所用的 CLI 工具，并记录进 Choices.Harness。
func (c *Conversation) SetHarness(ctx context.Context, value string) error {
	h := sessionproto.NormalizeHarness(value)
	if err := c.do(func(v coreapi.Conv) error { return v.SetHarness(ctx, h) }); err != nil {
		return err
	}
	c.mu.Lock()
	c.spec.Harness = h
	c.spec.Choices.Harness = &h
	c.spec.Choices.Model = nil
	c.spec.Choices.Effort = nil
	c.spec.Choices.Mode = nil
	c.spec.Choices.AllowAll = nil
	c.spec.Choices.Agent = nil
	c.spec.Choices.Sandbox = nil
	c.spec.Choices.Ultracode = nil
	c.spec.Choices.Speed = nil
	if c.state.Session == "" && c.state.Harness != h {
		c.state.Harness = h
		c.state.Ultracode = nil
		c.state.Speed = nil
		c.revs.Core++
		c.revs.Composer++
	}
	c.mu.Unlock()
	c.changed()
	c.client.notify()
	return nil
}

// SetAgent 设新对话（两种工具都行）的 `--agent` 启动项。
func (c *Conversation) SetAgent(ctx context.Context, agent string) error {
	a := strings.TrimSpace(agent)
	c.mu.Lock()
	c.spec.Choices.Agent = &a
	c.mu.Unlock()
	return c.do(func(v coreapi.Conv) error { return v.SetAgent(ctx, agent) })
}

// SetExtraDirs 设新对话（两种工具都行）的 `--add-dir` 附加目录清单。
func (c *Conversation) SetExtraDirs(ctx context.Context, dirs []string) error {
	cloned := slices.Clone(dirs)
	c.mu.Lock()
	c.spec.Choices.ExtraDirs = &cloned
	c.mu.Unlock()
	return c.do(func(v coreapi.Conv) error { return v.SetExtraDirs(ctx, dirs) })
}

// SetSandbox 设新 Antigravity 对话的 `--sandbox` 终端沙箱开关。
func (c *Conversation) SetSandbox(ctx context.Context, sandbox bool) error {
	c.mu.Lock()
	c.spec.Choices.Sandbox = &sandbox
	c.mu.Unlock()
	return c.do(func(v coreapi.Conv) error { return v.SetSandbox(ctx, sandbox) })
}

// SetUltracode 开关 Claude Code 对话的 Ultracode，只管本次会话进程，进程结束就关；还没有会话号时也记进 Choices，重新打开时补回。
func (c *Conversation) SetUltracode(ctx context.Context, on bool) error {
	c.mu.Lock()
	c.spec.Choices.Ultracode = &on
	c.mu.Unlock()
	return c.do(func(v coreapi.Conv) error { return v.SetUltracode(ctx, on) })
}

// Artifacts 列出 Antigravity 对话产物摘要。
func (c *Conversation) Artifacts(ctx context.Context) ([]coreapi.ArtifactInfo, error) {
	return doValue(c, func(v coreapi.Conv) ([]coreapi.ArtifactInfo, error) { return v.Artifacts(ctx) })
}

// ReadArtifact 读取 Antigravity 会话的一份产物正文。
func (c *Conversation) ReadArtifact(ctx context.Context, name string) (coreapi.ArtifactContent, error) {
	return doValue(c, func(v coreapi.Conv) (coreapi.ArtifactContent, error) { return v.ReadArtifact(ctx, name) })
}

func (c *Conversation) keepChoice(field **string, value *string) {
	v := ""
	if value != nil {
		v = *value
	}
	c.mu.Lock()
	*field = &v
	c.mu.Unlock()
}

// SetOptions 改起进程用的设置，下次起进程时生效；重连后重新打开时也用它。
func (c *Conversation) SetOptions(ctx context.Context, o coreapi.Options) error {
	return c.applyOptions(ctx, func(cur *coreapi.Options) { *cur = o })
}

// Prepare 只起好 Claude Code 进程、不发消息（conv.prepare；打 / 时、设置要设备的模型清单时）：起好后斜杠命令和模型清单随 conv.state 推来。
// 已经接着进程时核心什么也不做。
func (c *Conversation) Prepare(ctx context.Context) error {
	return c.do(func(v coreapi.Conv) error { return v.Prepare(ctx) })
}

func (c *Conversation) Compact(ctx context.Context) error {
	return c.do(func(v coreapi.Conv) error { return v.Compact(ctx) })
}

func (c *Conversation) StopTask(ctx context.Context, task string) error {
	return c.do(func(v coreapi.Conv) error { return v.StopTask(ctx, task) })
}

// End 结束 Claude Code 进程（等于终端里的 /exit）；对话内容留着，下次发消息时接上。
func (c *Conversation) End(ctx context.Context) error {
	return c.do(func(v coreapi.Conv) error { return v.End(ctx) })
}

// DetachSlot 通知核心解除该对话游标绑定的可抢占槽位（conv.detach_slot），并清除本端槽位标记。
func (c *Conversation) DetachSlot(ctx context.Context) error {
	c.mu.Lock()
	c.openedWithSlot = false
	c.mu.Unlock()
	return c.do(func(v coreapi.Conv) error { return v.DetachSlot(ctx) })
}

// Close 放开这个对话：核心里没人拿着、又闲着时会断开进程。之后这个 Conversation 不再收到推送，重连后也不再打开。
// 连接断着时不发：那条连接一断，核心那边就放开了。
func (c *Conversation) Close(ctx context.Context) error {
	c.client.forget(c)
	c.mu.Lock()
	connected := c.connected
	wasOpened := c.opened
	prevKey := c.state.Key
	prevSession := c.state.Session
	if prevSession == "" {
		prevSession = c.spec.Session
	}
	c.connected, c.opened, c.stale, c.turnRunning, c.closed = false, false, false, false, true
	c.resetWatchStreamsLocked()
	for key, s := range c.watchStreams {
		if s.refs == 0 {
			delete(c.watchStreams, key)
		}
	}
	if connected {
		c.revs.Connected++
		c.revs.Core++
		c.revs.Composer++
		c.revs.StateUrgent++
	}
	c.mu.Unlock()
	if wasOpened {
		if fn := c.client.eventsSnapshot().OnClose; fn != nil && c.ClaimCloseNotify() {
			fn(c, prevKey, prevSession)
		}
	}
	if !connected {
		return nil
	}
	return c.api.Close(ctx)
}

var errNotConnected error = notConnected{}

type notConnected struct{}

func (notConnected) Error() string { return locales.ChatNotConnected() }

func (c *Conversation) ready() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.connected {
		return errNotConnected
	}
	return nil
}

func (c *Conversation) do(send func(v coreapi.Conv) error) error {
	if err := c.ready(); err != nil {
		return err
	}
	return send(c.api)
}

func doValue[T any](c *Conversation, f func(coreapi.Conv) (T, error)) (T, error) {
	var out T
	err := c.do(func(v coreapi.Conv) error {
		var e error
		out, e = f(v)
		return e
	})
	return out, err
}

// LoadEarlier 载入更早的一页接到最前面（rest 时载完剩下的全部）：新的一页经 conv.items 推来（从 0 起插入），读完才返回。
// 会话记录在别处改过时的错误 IsEarlierStale 认得出，重试没用，要重新打开对话。
func (c *Conversation) LoadEarlier(ctx context.Context, rest bool) error {
	return c.do(func(v coreapi.Conv) error { return v.LoadEarlier(ctx, rest) })
}

// IsEarlierStale：err 是 conv.earlier 因为会话记录在别处改过而没读成（核心答的 code 是 history_changed），重试没用。
func IsEarlierStale(err error) bool {
	code, _ := hostlink.ReplyCode(err)
	return code == sessionproto.CodeHistoryChanged
}

// Quota 借这个对话开着的 Claude Code 进程问一次订阅额度（conv.quota），返回 get_usage 应答的原文，交给 quota.usage 读。
// 没有进程时核心答出错。
func (c *Conversation) Quota(ctx context.Context) (json.RawMessage, error) {
	if err := c.ready(); err != nil {
		return nil, err
	}
	return c.api.Quota(ctx)
}
