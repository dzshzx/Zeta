package conv

// 分支：`--resume <原会话> --fork-session` 起一个新进程，它在内存里复制原会话，发出第一条消息时才写出新的记录文件，
// 原会话一字不动。从中间某一轮分支时，先在新进程里把下一轮剪掉（rewind_conversation），再发消息。

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/dzshzx/Zeta/helper/locales"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/helper/transcript"
	"github.com/dzshzx/Zeta/helper/usage"
)

// forkState 是一个还没发过消息的分支要做的剪切或定点分叉信息。
type forkState struct {
	cut       string   // 发第一条消息前要剪掉的下一轮的用户消息；空是整个复制
	messageID string   // 按点分叉时截断到的消息标识（如 Antigravity 的 "step-<N>"），空串表示整会话分叉
	lastSeen  string   // 剪的时候报给 Claude Code 的最后一条用户消息：进程里是原会话的全部内容，报原会话的
	cutIn     *process // 已经在这个进程里剪过了；换了进程要重新剪
}

func (c *Conversation) forkMessageID() string {
	if c.fork == nil {
		return ""
	}
	return c.fork.messageID
}

// forkPending：这是个还没发过消息的分支，当前进程里还是原会话的全部内容。
func (c *Conversation) forkPending() bool {
	return c.fork != nil && c.session == "" && (c.proc == nil || c.fork.cutIn != c.proc)
}

// forkCutDone：在进程 p 里剪过了（改写、删除一轮的那一刀也算：它剪得比分支要剪的更靠前）。
func (c *Conversation) forkCutDone(p *process) {
	if c.fork != nil {
		c.fork.cutIn = p
	}
}

// deliver 把消息交给进程。分支的第一条消息要先在新进程里剪掉原会话的后几轮，剪成了再交；没剪成时消息放回输入框。
func (c *Conversation) deliver(p *process, m *outgoing) {
	if !c.forkPending() || c.fork.cut == "" {
		if c.forkPending() && c.fork.cut == "" {
			c.forkCutDone(p)
		}
		c.transmit(p, m)
		return
	}
	c.startRewind(p, rewindConversation(c.fork.cut, c.fork.lastSeen), rewindFailure,
		func() {
			c.forkCutDone(p)
			c.transmit(p, m)
		},
		func(reason locales.Msg) {
			if m.item != nil {
				c.r.Remove(m.item)
			}
			c.abandon(m, locales.M("forkFailed", "reason", reason))
		})
}

// forkPlan 是从一个对话分支时从它那里带走的：新对话先显示的条目、要剪的、原对话还没载入的更早历史，
// 和原对话当时显示的模型、用的思考强度和权限模式。
//
// 模型不带进启动参数：--fork-session 复制出的会话由 Claude Code 照原会话的记录接着用原来的模型，
// shownModel 只是 Claude Code 报来之前先显示的。思考强度 Claude Code 不恢复，effort 接着用；权限模式也一样。
type forkPlan struct {
	fullUsage     *usage.Tracker
	source        string
	cut           string
	forkMessageID string
	lastSeen      string
	items         []*transcript.Item
	cwd           string
	title         string
	harness       string

	earlier       int
	earlierAnchor string
	earlierFile   string
	todoSeed      []*transcript.Step
	hookSeen      map[string]bool // 原会话里已有的 hook 附加上下文：复制出的会话带着它们

	shownModel    string
	effort        string
	appliedEffort string
	ultracode     ultracode
	speed         speed
	mode          string
	agent         string
	extraDirs     []string
	sandbox       bool
	allowUser     bool
	options       Options // 发起分支的客户端给原对话的设置
}

var (
	errForkNoSession = locales.Err("errForkNoSession")
	errForkHere      = locales.Err("errForkHere")
)

// forkPlan 从条目 last 所在那一轮的末尾分支：那一轮之后的内容丢掉。
func (c *Conversation) forkPlan(client int, last string) (*forkPlan, error) {
	caps := c.def().Caps()
	switch {
	case !caps.Fork:
		return nil, locales.Err("errAgyNoRewind")
	case c.session == "":
		return nil, errForkNoSession
	case !c.canRewind():
		return nil, errNotNow
	}
	end, cut, forkMsgID, ok := branchEnd(c.r.Items, last, caps.Rewind, caps.ForkAtTurn)
	if !ok {
		return nil, errForkHere
	}
	shown := c.reportedModel
	if shown == "" && c.model != nil {
		shown = *c.model
	}
	appliedEffort := ""
	if c.effort == "" {
		appliedEffort = c.usage.AppliedEffort()
	}
	// Codex 的 thread/fork 复制整份记录，后续通知从父会话累计继续。
	var full *usage.Tracker
	if c.harness == sessionproto.HarnessCodex && end == len(c.r.Items) {
		full = usage.New()
		full.PrependHistory(c.usage)
	}
	return &forkPlan{
		fullUsage: full,
		source:    c.session, cut: cut, forkMessageID: forkMsgID, lastSeen: lastSeenUser(c.r.Items), items: copyItems(c.r.Items[:end]),
		cwd: c.cwd, title: c.displayTitle(), harness: c.harness,
		earlier: c.earlier, earlierAnchor: c.earlierAnchor, earlierFile: cmp.Or(c.earlierFile, c.file), todoSeed: c.todoSeed,
		hookSeen:   maps.Clone(c.hookSeen),
		shownModel: shown, effort: c.effort, appliedEffort: appliedEffort, ultracode: c.ultracode.forFork(), speed: c.speed.forFork(), mode: c.modes.user,
		agent: c.agent, extraDirs: slices.Clone(c.extraDirs), sandbox: c.sandbox, allowUser: c.allow.user,
		options: c.options[client],
	}, nil
}

// startFork 把 plan 摆进刚建的对话：先显示到那一轮为止的内容和一句说明，起进程时从原会话复制。
func (c *Conversation) startFork(plan *forkPlan) {
	if plan.fullUsage != nil {
		c.usage = plan.fullUsage
	}
	// 新内容的编号要和原对话带来的那些错开
	c.r = transcript.New("b" + newUUID()[:8] + "-")
	c.r.Items = plan.items
	c.r.AddNoticeMsg(locales.M("noticeForkStarted"), false)
	c.forkSource = plan.source
	c.fork = &forkState{cut: plan.cut, messageID: plan.forkMessageID, lastSeen: plan.lastSeen}
	// 接着原会话的记录：选默认模型时要明说 default（见 chooseModel）
	c.openedSession = plan.source
	c.earlier, c.earlierAnchor, c.earlierFile = plan.earlier, plan.earlierAnchor, plan.earlierFile
	c.todoSeed = plan.todoSeed
	c.hookSeen = plan.hookSeen
	c.reportedModel, c.effort, c.modes.user = plan.shownModel, plan.effort, plan.mode
	c.ultracode, c.speed = plan.ultracode, plan.speed
	if plan.effort == "" && plan.appliedEffort != "" {
		c.usage.SeedAppliedEffort(plan.appliedEffort)
	}
	c.agent, c.extraDirs, c.sandbox, c.allow.user = plan.agent, plan.extraDirs, plan.sandbox, plan.allowUser
	c.changed()
}

// branchEnd 找条目 last 所在那一轮的末尾（下一条用户消息的位置，没有下一轮时是列表长度）：
// - 第一条用户消息之前的内容不属于任何一轮；
// - 支持原地撤回（canRewind）时返回要剪掉的下一条用户消息的 uuid（cut）；
// - 支持按点分叉（canForkAtTurn）时返回本轮末尾的分叉锚点（forkMessageID，如 Antigravity 的 "step-<N>"）；
// - 两者都不支持时只能从最后一轮末尾分支。
func branchEnd(items []*transcript.Item, last string, canRewind, canForkAtTurn bool) (end int, cut, forkMessageID string, ok bool) {
	i := slices.IndexFunc(items, func(it *transcript.Item) bool { return it.ID == last })
	if i < 0 {
		return 0, "", "", false
	}
	start := -1
	for j := i; j >= 0; j-- {
		if isUser(items[j]) {
			start = j
			break
		}
	}
	if start < 0 {
		return 0, "", "", false
	}
	end = len(items)
	if next := slices.IndexFunc(items[i+1:], isUser); next >= 0 {
		end = i + 1 + next
	}
	cut, forkMessageID, ok = roundCut(items, start, end, canRewind, canForkAtTurn)
	if !ok {
		return 0, "", "", false
	}
	return end, cut, forkMessageID, true
}

// copyItems 深拷贝条目：分支和原对话各在自己的 goroutine 里改自己的那份。
func copyItems(items []*transcript.Item) []*transcript.Item {
	b, err := json.Marshal(items)
	if err != nil {
		panic(fmt.Sprintf("条目编不成 JSON：%v", err))
	}
	var out []*transcript.Item
	if err := json.Unmarshal(b, &out); err != nil {
		panic(fmt.Sprintf("条目解不回来：%v", err))
	}
	for i := range out {
		out[i].ForkAnchor = items[i].ForkAnchor
	}
	return out
}

// branchPrefix 认标题前的分支标记：两种语言的都认（forkTitle、forkTitleNumbered），从别的语言的分支再分支也不叠前缀。
var branchPrefix = regexp.MustCompile(`^(?:分支|Branch)(?: \d+)? · `)

// branchTitle 是分支的标题：原标题前加「分支 · 」，和 taken 里的重名时编号成「分支 2 · 」；从分支再分支不叠前缀
// （Claude Code 自己的 /branch 也是这样）。标记放在前面，是因为侧栏和标题栏都窄，长标题的尾巴会被省略号吃掉。
// 标题会存进会话记录，用发起分支的客户端的语言 lang 写。
func branchTitle(title string, taken []string, lang string) string {
	base := cmp.Or(strings.TrimSpace(branchPrefix.ReplaceAllString(strings.TrimSpace(title), "")), locales.M("convUntitled").In(lang))
	for n := 1; ; n++ {
		t := locales.M("forkTitle", "title", base).In(lang)
		if n > 1 {
			t = locales.M("forkTitleNumbered", "n", strconv.Itoa(n), "title", base).In(lang)
		}
		if !slices.Contains(taken, t) {
			return t
		}
	}
}

// fork：客户端 client 从 src 的条目 r.Last 所在那一轮之后分支。新对话由这个客户端以名字 r.As 拿着（和 conv.open 一样推整份），
// 原对话不动。标题避开这台主机上同一工作目录里已有的会话标题。
func (m *Manager) fork(client int, r request, src *Conversation) error {
	if r.As == "" {
		return errors.New("缺 as")
	}
	v, err := src.Call(func() (any, error) { return src.forkPlan(client, r.Last) })
	if err != nil {
		return err
	}
	plan := v.(*forkPlan)
	var taken []string
	if m.deps.Store.SessionTitles != nil {
		taken = m.deps.Store.SessionTitles(plan.cwd)
	}
	m.mu.Lock()
	m.seq++
	id := "c" + strconv.Itoa(m.seq)
	m.mu.Unlock()
	c := New(id, Spec{Cwd: plan.cwd, Title: branchTitle(plan.title, taken, m.deps.Coord.langOf(client)), Harness: plan.harness}, m.deps, m.send)
	if _, err := c.Call(func() (any, error) { c.startFork(plan); return nil, nil }); err != nil {
		return err
	}
	m.mu.Lock()
	if m.byName[client][r.As] != nil {
		m.mu.Unlock()
		c.close()
		return errors.New("这条连接已经有叫 " + r.As + " 的对话")
	}
	m.all[c] = true
	if m.byName[client] == nil {
		m.byName[client] = map[string]*Conversation{}
	}
	m.byName[client][r.As] = c
	m.mu.Unlock()
	opts := plan.options
	if r.Options != nil {
		opts = *r.Options
	}
	return c.Hold(client, r.As, opts)
}
