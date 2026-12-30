package conv

import (
	"cmp"
	"maps"
	"slices"

	"github.com/dzshzx/Zeta/helper/locales"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/helper/transcript"
	"github.com/dzshzx/Zeta/helper/usage"
)

// HistoryRequest 是读一段会话历史的请求（Deps.Store.History）。
// Paging 为 false 时读最新的一段；为 true 时读第 End 条之前的一页（Rest 为 true 时一次读完剩下的全部），
// Anchor 非空时核对第 End-1 条的来源行标识，对不上则结果带 Stale: true。
type HistoryRequest struct {
	NeedTitle bool // 只拿会话号打开时，客户端可能还没读到列表
	File      string
	Cwd       string
	Paging    bool
	End       int
	Anchor    string
	Rest      bool
}

// HistoryUsageBaseline 是历史载入时刻磁盘主会话与子会话的全量基线，用于避免实时轮询与历史重复计算。
type HistoryUsageBaseline struct {
	Main         usage.Tokens
	MainThought  int64
	Children     map[string]usage.Tokens
	ChildThought int64
}

// SessionHistoryUsage 是历史回放时按子会话统计出的用量及主会话基线（agy 与 Codex 共用）。
// ByCall 按调用标识、Unmatched 与 ChildModels 按模型名归集；每个 [3]int64 依次为未缓存输入、输出、缓存读取。
type SessionHistoryUsage struct {
	ByCall         map[string]map[string][3]int64
	Unmatched      map[string][3]int64
	MainTotal      [3]int64
	MainCacheWrite int64
	MainThought    int64
	ChildModels    map[string][3]int64
	ChildThought   int64
}

// SubagentUsageModel 是子代理历史用量里单个模型的 token 计数。
type SubagentUsageModel = usage.SubagentUsageModel

// HistoryEvent 是读出的历史里的一条事件（user、assistant、system 或 subagent_usage）。
// 展示、归约与用量统计均走强类型字段，不再携带伪造的流式 JSON 字节。
type HistoryEvent struct {
	Type            string
	Subtype         string
	HookEvent       string
	Text            string
	UUID            string
	TurnID          string
	ForkAnchor      string
	Peer            string
	PeerSession     string
	PeerHarness     string
	PeerMsgID       string
	PeerIsZeta      bool
	RawPeerEnvelope string
	Effort          string
	Timestamp       int64
	Message         *transcript.Message
	ToolUseResult   *transcript.ToolUseResult
	// ToolUseID、Models 用于 subagent_usage 事件。
	ToolUseID string
	Models    []SubagentUsageModel
	// Usage 是 assistant 历史步骤的强类型用量与计时信息。
	Usage *usage.HistoryStep
	// DurationMs 是 turn_duration 系统事件的轮次耗时（毫秒）。
	DurationMs int64
	// Compaction 是 compact_boundary 携带的轻量压缩元信息（不含摘要正文）。
	Compaction *transcript.Compaction
}

// HistoryResult 是 Deps.Store.History 读出的一段历史及其表头信息。
type HistoryResult struct {
	Cwd                 string // 客户端未提供工作目录时，从会话记录恢复的绝对路径。
	Title               string
	TitleCustom         bool // Title 来自用户手动改名（custom-title），自动重评不得覆盖
	Preview             string
	Stale               bool
	Skipped             int
	Anchor              string
	TodoSeed            []*transcript.Step
	Model               string
	Effort              string // 历史记录中最后一次真实回答实际使用的思考强度（含工具默认）
	Speed               string // 历史记录中最后的速度档（Codex 的 service_tier）；没有时为空
	SwitchedModel       string
	HookSeen            []string
	UsageBaseline       *HistoryUsageBaseline
	FullUsage           *usage.Tracker // 首次加载时按整份记录统计的用量。
	UsageAlreadyCounted bool           // 这一页已在首次加载时计入。
	Events              []HistoryEvent
	SuggestionsStripped bool // 调用方（如 sessions.ReadHistory）已对 Events 执行过建议注释剥离
	// FileVersions 是读历史时在 I/O 边界为回答内本地 Markdown 图片采集好的版本表（路径 → 版本串）；
	// 非 nil 表示已在读历史时完成采集，无需在主对话再重复 Stat。
	FileVersions map[string]string
	// SessionExists 是读历史时在 I/O 边界核对过的 conversation:// 会话存在性表（会话 ID → 是否存在）；
	// 非 nil 表示已在读历史时完成采集，无需在主对话再重复查盘。
	SessionExists map[string]bool
}

type historyRead struct {
	res     HistoryResult
	reducer *transcript.Reducer
	userIDs map[int]string
}

func readHistory(res HistoryResult, file, prefix string, keepRunningTools bool) historyRead {
	return readHistoryWithLedger(res, file, "", prefix, keepRunningTools, nil)
}

func readHistoryWithLedger(res HistoryResult, file, sessionID, prefix string, keepRunningTools bool, ledger *PeerLedger) historyRead {
	r := transcript.New(prefix)
	var userIDs map[int]string
	for i, ev := range res.Events {
		switch {
		case ev.Type == "system" && ev.Subtype == "compact_boundary":
			comp := ev.Compaction
			var notice locales.Msg
			if comp != nil {
				notice = usage.CompactNoticeMeta(comp.Trigger, comp.PreTokens)
			} else {
				notice = usage.CompactNoticeMeta("", nil)
				comp = &transcript.Compaction{Anchor: ev.UUID}
			}
			r.AddCompactionNotice(notice, comp)
		case ev.Type == "system" && ev.Subtype == "hook_context":
			r.AddHookContext(ev.HookEvent, ev.Text)
		case ev.Type == "assistant" && ev.Message != nil:
			msg := *ev.Message
			if !res.SuggestionsStripped {
				msg, _ = StripHistoryAssistantMessage(msg)
			}
			r.ApplyAssistantAt(msg, true, ev.Timestamp)
		case ev.Type == "user" && ev.Message != nil:
			prev := len(r.Items)
			msg, opts := resolvePeerHistoryEvent(ev, file, sessionID, ledger)
			r.ApplyUser(msg, true, opts)
			if res.FullUsage == nil {
				for j := prev; j < len(r.Items); j++ {
					if isUser(r.Items[j]) {
						if userIDs == nil {
							userIDs = map[int]string{}
						}
						userIDs[i] = cmp.Or(r.Items[j].TurnID, r.Items[j].ID)
						break
					}
				}
			}
		}
	}
	r.FinishTurn(keepRunningTools)
	return historyRead{res: res, reducer: r, userIDs: userIDs}
}

func resolvePeerHistoryEvent(ev HistoryEvent, file, sessionID string, ledger *PeerLedger) (transcript.Message, transcript.UserOptions) {
	msg := *ev.Message
	opts := transcript.UserOptions{
		SessionFile: file,
		UUID:        ev.UUID,
		TurnID:      ev.TurnID,
		ForkAnchor:  ev.ForkAnchor,
		Peer:        ev.Peer,
		PeerSession: ev.PeerSession,
		PeerHarness: ev.PeerHarness,
		Result:      ev.ToolUseResult,
		At:          ev.Timestamp,
	}
	if ev.PeerIsZeta {
		entry, ok := ledger.Lookup(ev.PeerMsgID)
		if !ok || !peerEntryMatchesTarget(entry, sessionID) {
			// 未在投递台账登记或目标会话号不符的 Zeta 同形信封一律按普通用户文本还原，不渲染成「来自对话」卡片。
			opts.Peer, opts.PeerSession, opts.PeerHarness = "", "", ""
			if ev.RawPeerEnvelope != "" {
				msg = restoreRawEnvelopeText(msg, ev.RawPeerEnvelope)
			}
			return msg, opts
		}
		// 强制以可信台账元数据覆盖信封文本中的发信属性，防止复制已知 msg-id 冒充来源名或会话号。
		opts.Peer = cmp.Or(entry.FromName, opts.Peer)
		opts.PeerSession = entry.FromSession
		opts.PeerHarness = cmp.Or(entry.FromHarness, opts.PeerHarness)
		return msg, opts
	}
	if opts.Peer != "" && opts.PeerSession == "" && ev.PeerMsgID != "" {
		if entry, ok := ledger.Lookup(ev.PeerMsgID); ok && entry.FromSession != "" && peerEntryMatchesTarget(entry, sessionID) {
			opts.PeerSession = entry.FromSession
		}
	}
	return msg, opts
}

func peerEntryMatchesTarget(entry PeerLedgerEntry, sessionID string) bool {
	return entry.ToSession == "" || sessionID == "" || entry.ToSession == sessionID
}

func restoreRawEnvelopeText(msg transcript.Message, raw string) transcript.Message {
	blocks := slices.Clone(msg.Content.Blocks)
	replaced := false
	for i := range blocks {
		if blocks[i].Type == "text" {
			blocks[i].Text = raw
			replaced = true
			break
		}
	}
	if !replaced {
		blocks = append(blocks, transcript.Block{Type: "text", Text: raw})
	}
	msg.Content.Blocks = blocks
	return msg
}

// ApplyHistoryEventUsage 把一条历史事件的用量语义直接写入强类型 usage.Tracker（不经过 JSON 往返）。
func ApplyHistoryEventUsage(t *usage.Tracker, ev HistoryEvent) {
	switch ev.Type {
	case "user":
		if ev.Message != nil && hasUserVisibleContent(ev.Message) {
			t.BeginHistoryTurn(cmp.Or(ev.TurnID, ev.UUID))
		}
	case "assistant":
		if ev.Usage != nil {
			step := *ev.Usage
			if step.MessageID == "" && ev.Message != nil {
				step.MessageID = ev.Message.ID
			}
			if step.Model == "" && ev.Message != nil {
				step.Model = ev.Message.Model
			}
			if step.Effort == "" {
				step.Effort = ev.Effort
			}
			t.RecordHistoryStep(step)
		}
	case "subagent_usage":
		if len(ev.Models) > 0 {
			t.RecordHistorySubagent(ev.ToolUseID, ev.Models)
		}
	case "system":
		switch ev.Subtype {
		case "compact_boundary":
			var post *int64
			if ev.Compaction != nil {
				post = ev.Compaction.PostTokens
			}
			t.RecordHistoryCompact(post)
		case "usage_compact_boundary":
			t.RecordHistoryUsageCompact()
		case "turn_duration":
			if ev.DurationMs > 0 {
				t.RecordHistoryTurnDuration(ev.DurationMs)
			}
		}
	}
}

func (read historyRead) usage() *usage.Tracker {
	if read.res.FullUsage != nil {
		return read.res.FullUsage
	}
	t := usage.New()
	for i, ev := range read.res.Events {
		if id := read.userIDs[i]; id != "" {
			t.BeginHistoryTurn(id)
			continue
		}
		if ev.Type == "user" {
			if ev.Message != nil && hasUserVisibleContent(ev.Message) {
				t.BeginHistoryTurn("")
			}
			continue
		}
		ApplyHistoryEventUsage(t, ev)
	}
	t.FinishHistory()
	return t
}

func hasUserVisibleContent(m *transcript.Message) bool {
	if m.Content.Blocks == nil {
		return m.Content.Text != ""
	}
	for _, b := range m.Content.Blocks {
		if b.Type == "text" || b.Type == "image" {
			return true
		}
	}
	return false
}

func (c *Conversation) loadHistory(file string, needTitle bool) {
	res, err := c.deps.Store.History(HistoryRequest{File: file, Cwd: c.cwd, NeedTitle: needTitle})
	c.do(func() {
		attach := c.attachAfterHistory
		c.attachAfterHistory = nil
		if err == nil && needTitle && c.session == c.openedSession {
			c.applyLoadedTitle(res.Title, res.TitleCustom, res.Preview)
		}
		if c.session == c.openedSession {
			c.restoreHistoryCwd(res.Cwd)
		}
		// 载入后还要接着跟读进程时，最后那几步其实还在跑
		read := readHistoryWithLedger(res, file, c.session, "h", c.busy && (c.proc != nil || attach != nil), c.deps.Store.PeerLedger)
		stamps := applyHistoryAnswerImages(read.reducer.Items, c.cwd, c.deps.Store.Home, res.FileVersions)
		if c.answerImages == nil {
			c.answerImages = stamps
		} else {
			maps.Copy(c.answerImages, stamps)
		}
		c.mergeHistoryConversationLinks(read.reducer.Items, res.SessionExists)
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
			switched := read.res.SwitchedModel
			if attach != nil {
				switched = ""
			}
			c.restoreModel(read.res.Model, switched)
			c.restoreSpeed(read.res.Speed)
			if attach == nil {
				c.restoreEffort(read.res.Effort)
			} else if c.effort == "" && !c.effortTouched && c.model == nil && sessionproto.ValidEffort(c.harness, read.res.Effort) {
				c.usage.SeedAppliedEffort(read.res.Effort)
			}
		}
		if attach != nil {
			c.attach(attach)
		}
		c.finishWaitingSends(nil)
		c.drainQueuedPeers()
		c.swarm.refresh()
		c.agentTree.refreshAsync()
		c.syncLiveUsagePoll()
		c.changed()
	})
}

// takeHistory 记下读出的历史 read（在会话记录 file 里）的用量、更早历史的位置、任务清单和已有的 hook 附加上下文；
// withBaseline：读的就是这个对话现在的会话，若历史未带全量账本但引擎提供磁盘账本时异步补拉。
func (c *Conversation) takeHistory(read historyRead, file string, withBaseline bool) {
	c.usage.PrependHistory(read.usage())
	c.usage.SetIncomplete(read.res.FullUsage == nil && read.res.Skipped > 0)
	c.earlier, c.earlierAnchor, c.earlierFile = read.res.Skipped, read.res.Anchor, file
	c.todoSeed = read.res.TodoSeed
	c.seenHookContext(read.res.HookSeen...)
	if withBaseline && read.res.FullUsage == nil && c.tool().LiveUsage != nil && c.session != "" {
		c.refreshLiveUsage()
	}
}

func (c *Conversation) restoreHistoryCwd(cwd string) {
	if c.cwd == "" && cwd != "" {
		c.cwd = cwd
		c.setCommands(c.deps.Store.Commands.recallRawFor(c.harness, cwd))
	}
}

// reloadHistory：锁着期间别处（终端里）在会话记录里又写了几轮，解开时照重读的最新一段 fresh 换掉整个列表，
// 连同用量、任务清单、更早历史的位置、模型和思考强度，同重新打开对话。锁着时没有自己的进程，列表里只有记录里也有的
// （和几句灰色提示），整个换掉不丢东西；客户端收到的是一次整段替换的 conv.items。读不出来时留着现在的列表、说一句。
func (c *Conversation) reloadHistory(fresh *freshRecord) {
	if fresh.err != nil {
		c.r.AddNoticeMsg(locales.M("noticeHistoryFailed", "reason", locales.ErrArg(fresh.err)), true)
		return
	}
	c.restoreHistoryCwd(fresh.res.Cwd)
	c.applyExternalTitle(fresh.res.Title, fresh.res.TitleCustom, fresh.res.Preview)
	read := readHistoryWithLedger(fresh.res, fresh.file, c.session, "h", false, c.deps.Store.PeerLedger)
	c.answerImages = applyHistoryAnswerImages(read.reducer.Items, c.cwd, c.deps.Store.Home, fresh.res.FileVersions)
	c.convLinks = c.applyHistoryConversationLinks(read.reducer.Items, fresh.res.SessionExists)
	c.r = read.reducer
	c.epochGen++
	c.usage = c.newUsageTracker()
	c.takeHistory(read, fresh.file, true)
	c.restoreModel(read.res.Model, read.res.SwitchedModel)
	// 锁定期间终端等外部进程已改写记录，清除此前 Zeta 侧缓存的显式思考强度覆盖，以新历史记录的实际档位作为默认预览
	c.effort = ""
	c.effortTouched = false
	c.saveSessionEffort()
	c.restoreEffort(read.res.Effort)
	c.speed = speed{}
	c.restoreSpeed(read.res.Speed)
	c.clearNextSuggestion()
	c.swarm.refresh()
	c.agentTree.refreshAsync()
	c.syncLiveUsagePoll()
}

// restoreModel：载入历史后照会话记录定模型。answered 是最后一次真实回答用的，CLI 接着会话时自己恢复它，这里只是先显示；
// switched 是那之后终端里 /model 换成的（显示名），认得出是哪个模型就记下、起进程时指定它（CLI 接着会话时不认这次切换）。
func (c *Conversation) restoreModel(answered, switched string) {
	c.switchedInTerminal = modelIDOfName(switched)
	if c.model != nil {
		return
	}
	if c.reportedModel == "" {
		c.reportedModel = answered
		if c.switchedInTerminal != "" {
			c.reportedModel = c.switchedInTerminal
		}
	}
}

// restoreEffort：载入历史后区分显式覆盖与工具默认档位。
// EffortStore 存在显式覆盖时恢复为本对话 c.effort；否则仅在未主动切模型时将历史实际运行的 recorded 档位作为默认生效预览写入
// usage.appliedEffort，保持 c.effort 为空，避免重开历史会话或接回空闲托管进程时把默认档位固化为显式覆盖。进程已启动或用户已调整时不改。
func (c *Conversation) restoreEffort(recorded string) {
	if c.proc != nil || c.effort != "" || c.effortTouched {
		return
	}
	if explicit := c.deps.Store.Efforts.Get(c.session); sessionproto.ValidEffort(c.harness, explicit) {
		c.effort = explicit
		return
	}
	if c.model == nil && sessionproto.ValidEffort(c.harness, recorded) {
		c.usage.SeedAppliedEffort(recorded)
	}
}
