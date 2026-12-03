package conv

import (
	"bytes"
	"encoding/json"
	"slices"

	"github.com/dzshzx/Zeta/helper/locales"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/helper/transcript"
	"github.com/dzshzx/Zeta/helper/usage"
)

// historyUsageBaseline 是历史载入时刻落盘主会话与子会话的全量基线，用于避免实时轮询与历史重复计算。
type historyUsageBaseline struct {
	Main     usage.APITokens            `json:"main"`
	Children map[string]usage.APITokens `json:"children"`
}

// historyHeader 是读出的历史（Deps.History）的第一行。
type historyHeader struct {
	Type          string                `json:"type"`
	Stale         bool                  `json:"stale"`
	Skipped       int                   `json:"skipped"`
	Anchor        string                `json:"anchor"`
	TodoSeed      json.RawMessage       `json:"todo_seed"`
	Model         string                `json:"model"`
	Effort        json.RawMessage       `json:"effort"`
	SwitchedModel string                `json:"switched_model"`
	HookSeen      []string              `json:"hook_seen"`
	UsageBaseline *historyUsageBaseline `json:"usage_baseline"`
}

// historyLine 是读出的历史里的一条消息。
type historyLine struct {
	Type          string                    `json:"type"`
	Subtype       string                    `json:"subtype"`
	HookEvent     string                    `json:"hook_event"`
	Text          string                    `json:"text"`
	UUID          string                    `json:"uuid"`
	Peer          string                    `json:"peer"`
	Timestamp     int64                     `json:"timestamp"`
	Message       *transcript.Message       `json:"message"`
	ToolUseResult *transcript.ToolUseResult `json:"tool_use_result"`
}

// historyRead 是读出来的一段历史。
type historyRead struct {
	header  historyHeader
	reducer *transcript.Reducer
	lines   [][]byte // 原样的各行，用量从里面数
}

// readHistory 把读出的历史归并成条目（编号以 prefix 开头）。keepRunningTools：载入后还要接着跟读进程，最后那几步其实还在跑。
func readHistory(out []byte, file, prefix string, keepRunningTools bool) historyRead {
	r := transcript.New(prefix)
	var read historyRead
	for line := range bytes.Lines(out) {
		var h historyLine
		if json.Unmarshal(line, &h) != nil {
			continue
		}
		if h.Type == "zeta_history" {
			_ = json.Unmarshal(line, &read.header)
			continue
		}
		read.lines = append(read.lines, bytes.Clone(line))
		switch {
		case h.Type == "system" && h.Subtype == "compact_boundary":
			r.AddNoticeMsg(usage.CompactNotice(line), false)
		case h.Type == "system" && h.Subtype == "hook_context":
			addHookContext(r, h.HookEvent, h.Text)
		case h.Type == "assistant" && h.Message != nil:
			r.ApplyAssistantAt(*h.Message, true, h.Timestamp)
		case h.Type == "user" && h.Message != nil:
			r.ApplyUser(*h.Message, true, transcript.UserOptions{SessionFile: file, UUID: h.UUID, Peer: h.Peer, Result: h.ToolUseResult, At: h.Timestamp})
		}
	}
	r.FinishTurn(keepRunningTools)
	read.reducer = r
	return read
}

// usage 是这段历史的用量。
func (read historyRead) usage() *usage.Tracker {
	t := usage.New()
	for _, line := range read.lines {
		t.ObserveHistory(line)
	}
	t.FinishHistory()
	return t
}

// loadHistory 在后台读会话记录（最近的一段），读完排回对话的 goroutine 接到列表前面。
func (c *Conversation) loadHistory(file string) {
	out, err := c.deps.History(file)
	c.do(func() {
		attach := c.attachAfterHistory
		c.attachAfterHistory = nil
		// 载入后还要接着跟读进程时，最后那几步其实还在跑
		read := readHistory(out, file, "h", c.busy && (c.proc != nil || attach != nil))
		// 载入期间用户已经发了新消息的话，新内容接在历史后面
		read.reducer.Items = append(read.reducer.Items, c.r.Items...)
		read.reducer.KeepToolsOf(c.r)
		c.r = read.reducer
		c.takeHistory(read, file, c.session == c.openedSession)
		c.loadingHistory = false
		// 载入期间已经开始的那一轮：hook 的附加上下文等到现在才知道哪些是记录里有过的
		if c.proc != nil && c.proc.hookDue {
			c.showHookContext(c.proc)
		}
		if err != nil {
			c.r.AddNoticeMsg(locales.M("noticeHistoryFailed", "reason", locales.ErrArg(err)), true)
		} else {
			// 接回还在跑的进程时模型以进程报的为准，终端里换的那次已经过去了
			switched := read.header.SwitchedModel
			if attach != nil {
				switched = ""
			}
			c.restoreModel(read.header.Model, switched)
			c.restoreEffort(read.header.Effort)
		}
		if attach != nil {
			c.attach(attach)
		}
		c.refreshSwarm()
		c.syncLiveUsagePoll()
		c.changed()
	})
}

// takeHistory 记下读出的历史 read（在会话记录 file 里）的用量、更早历史的位置、任务清单和已有的 hook 附加上下文；
// withBaseline：读的就是这个对话现在的会话，记下它带的落盘用量基线。
func (c *Conversation) takeHistory(read historyRead, file string, withBaseline bool) {
	c.usage.PrependHistory(read.usage())
	if b := read.header.UsageBaseline; b != nil && withBaseline {
		children := make(map[string]usage.Tokens, len(b.Children))
		for m, v := range b.Children {
			children[m] = usage.Tokens(v)
		}
		c.usage.SetExternalBaseline(usage.Tokens(b.Main), children)
	}
	c.earlier, c.earlierAnchor, c.earlierFile = read.header.Skipped, read.header.Anchor, file
	c.setTodoSeed(read.header.TodoSeed)
	c.seenHookContext(read.header.HookSeen...)
}

// reloadHistory：锁着期间别处（终端里）在会话记录里又写了几轮，解开时照重读的最新一段 fresh 换掉整个列表，
// 连同用量、任务清单、更早历史的位置、模型和思考强度，同重新打开对话。锁着时没有自己的进程，列表里只有记录里也有的
// （和几句灰色提示），整个换掉不丢东西；客户端收到的是一次整段替换的 conv.items。读不出来时留着现在的列表、说一句。
func (c *Conversation) reloadHistory(fresh *freshRecord) {
	if fresh.err != nil {
		c.r.AddNoticeMsg(locales.M("noticeHistoryFailed", "reason", locales.ErrArg(fresh.err)), true)
		return
	}
	read := readHistory(fresh.out, fresh.file, "h", false)
	c.r = read.reducer
	c.usage = usage.New()
	c.takeHistory(read, fresh.file, true)
	c.restoreModel(read.header.Model, read.header.SwitchedModel)
	c.restoreEffort(read.header.Effort)
	c.refreshSwarm()
	c.syncLiveUsagePoll()
}

// restoreModel：载入历史后照会话记录定模型。answered 是最后一次真实回答用的，Claude Code 接着会话时自己恢复它，这里只是先显示；
// switched 是那之后终端里 /model 换成的（显示名），认得出是哪个模型就记下、起进程时指定它（Claude Code 接着会话时不认这次切换）。
func (c *Conversation) restoreModel(answered, switched string) {
	c.switchedInTerminal = modelIDOfName(switched)
	if c.reportedModel == "" {
		c.reportedModel = answered
		if c.switchedInTerminal != "" {
			c.reportedModel = c.switchedInTerminal
		}
	}
}

// restoreEffort：思考强度照这个对话主线上最后一次真实回答用的恢复，只改这个对话。进程已经起来了（定时任务不等历史载完就发出消息）不改。
func (c *Conversation) restoreEffort(recorded json.RawMessage) {
	var level string
	if c.proc != nil || json.Unmarshal(recorded, &level) != nil {
		return
	}
	if slices.Contains(sessionproto.EffortLevels, level) {
		c.effort = level
	}
}
