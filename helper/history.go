package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"

	"github.com/dzshzx/Zeta/helper/conv"
	"github.com/dzshzx/Zeta/helper/transcript"
)

var errReadArgs = errors.New("读会话记录的参数不对")

// 历史
//
// 打开对话时先载入最近的一段（maxEvents 条），往上翻到顶附近时界面再要前面的一页（historyPage 条）；
// 对话内查找时一次要走剩下的全部（all），整份记录只读一遍。
// 每次都从头读整份记录：剪切记号可能在后面任何地方，要照它去掉被剪的部分，才知道当前这条线上第几条是什么。
// 剪切只去掉某条用户消息之后的内容，新内容只接在后面，所以已经交给界面的那段之前的部分不会变；
// 界面要前一页时报上它手里最前面那段从第几条开始、前一条是哪一行（uuid），对不上（比如在终端里剪到了更早的地方）就不给。
// 一页的开头尽量落在一轮的开头（用户亲手发的消息或压缩提示），不能把工具调用和它的结果分到两页：结果要回填到调用那一步上。

const (
	maxEvents     = 800  // 打开对话时先载入最近这么多条（子代理查看页也是）
	historyPage   = 1500 // 往上翻时一次再载入这么多条（每次都要从头读整份记录，页大几乎不多花时间）
	maxPatchLines = 2000 // 改文件结果里的对比超过这么多行就不带，界面改用参数里的新旧内容自己比
)

var usageKeys = []string{"input_tokens", "output_tokens", "cache_read_input_tokens", "cache_creation_input_tokens", "cache_creation", "speed"}

// rewindCut 认 Claude Code 剪会话（改写、删除之前的消息，stream-json 的 rewind_conversation 或终端里的 /rewind）时
// 追加的记号：一行 last-prompt，explicit 且 rewound。被剪掉的内容还留在文件里，只是不在当前这条线上了。
// 返回被剪掉的第一条消息的 uuid、剪完后最后一条消息的 uuid（剪光了时 hasLeaf 为假）；不是这种行时 ok 为假。
func rewindCut(line []byte) (cut, leaf string, hasLeaf, ok bool) {
	if !has(line, `"rewound":true`) || !has(line, `"last-prompt"`) {
		return "", "", false, false
	}
	o, parsed := parseObject(line)
	if !parsed || o["type"] != "last-prompt" || o["explicit"] != true || o["rewound"] != true {
		return "", "", false, false
	}
	return asString(o["cutUuid"]), asString(o["leafUuid"]), o["leafUuid"] != nil, true
}

func isRewind(line []byte) bool {
	_, _, _, ok := rewindCut(line)
	return ok
}

// cutAt 照剪切记号算出前面保留几项（owners 是每一项出自哪一行的 uuid）：从被剪的那条消息起都去掉；
// 找不到它时保留到剪完后的最后一条消息；剪光了一项不留。
func cutAt(owners []string, cut, leaf string, hasLeaf bool) int {
	if cut != "" {
		for i, o := range owners {
			if o == cut {
				return i
			}
		}
	}
	if !hasLeaf {
		return 0
	}
	for i := len(owners) - 1; i >= 0; i-- {
		if owners[i] == leaf {
			return i + 1
		}
	}
	return len(owners)
}

// timeline 是当前这条线上要显示的强类型消息，和每一项出自哪一行（uuid），遇到剪切记号时据此去掉被剪的部分。
type timeline struct {
	events []conv.HistoryEvent
	owners []string
	// 终端里 /model 换模型的各次，按先后；at 是换的时候前面已有几项，被剪掉的部分里的不留
	switches []modelSwitch
	// agy / codex 会话从元数据恢复的模型与思考强度兜底值
	metaModel  string
	metaEffort string
	// 最后一次压缩之后记录里有过的各段 hook 附加上下文的指纹（conv.HookContextKey），见 historyReader.hookContext
	hookSeen []string
	// 可选的子代理用量读取器（如 agy / codex 复用 ReadTimeline 已读解的父记录步骤）
	usages func(*env) subagentUsages
}

// modelSwitch 是终端里的一次 /model：换成了 name（Claude Code 打出来的显示名，比如 Fable 5.2）。
type modelSwitch struct {
	at   int
	name string
}

func (t *timeline) add(e conv.HistoryEvent, owner string) {
	t.events = append(t.events, e)
	t.owners = append(t.owners, owner)
}

func (t *timeline) cut(cut, leaf string, hasLeaf bool) {
	keep := cutAt(t.owners, cut, leaf, hasLeaf)
	t.events, t.owners = t.events[:keep], t.owners[:keep]
	for len(t.switches) > 0 && t.switches[len(t.switches)-1].at > keep {
		t.switches = t.switches[:len(t.switches)-1]
	}
}

// switchedModel 是最后一次真实回答之后终端里 /model 换成的模型（显示名）；之后已经有回答（模型以回答的为准）或没换过时是空串。
// Claude Code 接着会话时不认这次切换（helper/tests/contract/resume），界面据此在起进程时指定模型。
func (t *timeline) switchedModel() string {
	if len(t.switches) == 0 {
		return ""
	}
	last := t.switches[len(t.switches)-1]
	if _, _, answered := lastAnswer(t.events[last.at:]); answered {
		return ""
	}
	return last.name
}

// historyReader 把 Claude Code 会话记录直接读成强类型的 conv.HistoryEvent。
type historyReader struct {
	timeline
	compacted bool          // 刚读到压缩提示，后面紧跟的 /compact 命令不再显示
	hooks     []pendingHook // 还没接上的 hook 附加上下文，见 hookContext

	path       string            // 会话记录，找在子代理里跑的命令的记录用
	prompt     string            // 最近一条主线上用户消息的 promptId（没有时为空）
	command    string            // 同一条消息是斜杠命令时的命令名
	forked     map[string]string // 在子代理里跑的命令：promptId → 子代理 id，用到时才读（forkedAgents）
	seenAgents map[string]bool   // 已在时间线上挂了入口的子代理 id（含 forkedCommand 与 tool_use_result.agentId）
}

// readClaudeEvents 把 Claude Code 的会话记录 path 读成要显示的事件。
func readClaudeEvents(path string) (*timeline, error) {
	f, err := openFile(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	r := &historyReader{path: path}
	lr := newLineReader(f)
	for number := 0; ; number++ {
		line, ok := lr.next()
		if !ok {
			break
		}
		if !hasAny(line, `"type":"user"`, `"type":"assistant"`, `"local_command"`, `"queued_command"`, `"rewound":true`, `"compact_boundary"`, `"hook_additional_context"`, `"turn_duration"`) {
			continue
		}
		if cut, leaf, hasLeaf, ok := rewindCut(line); ok {
			r.cut(cut, leaf, hasLeaf)
			continue
		}
		if o, ok := parseObject(line); ok {
			r.record(o, number)
		}
	}
	if lr.err != nil {
		return nil, lr.err
	}
	r.flushHooks() // 一条用户消息都没有的会话：hook 信息照样显示
	r.appendOrphanSubagents()
	return &r.timeline, nil
}

func (r *historyReader) record(o obj, number int) {
	kind := o["type"]
	row := asString(o["uuid"])
	if kind == "system" {
		r.system(o, row)
		return
	}
	if kind == "attachment" {
		// 回答进行中插进来的消息：记成 queued_command 附件，不是普通的 user 条目
		attachment := asObj(o["attachment"])
		if attachment["type"] == "hook_additional_context" && !truthy(o["isSidechain"]) {
			r.hookContext(attachment, row)
			return
		}
		if attachment["type"] != "queued_command" || truthy(o["isSidechain"]) {
			return
		}
		if name, body, ok := peerMessage(attachment); ok {
			// 另一个会话发来的：正文不带外壳，peer 写明发信会话，Zeta 画成单独的样子
			r.add(conv.HistoryEvent{
				Type: "user",
				Peer: name,
				Message: &transcript.Message{
					Content: transcript.Content{Blocks: []transcript.Block{{Type: "text", Text: body}}},
				},
			}, row)
			return
		}
		r.user(o, attachment["prompt"], number, row)
		return
	}
	if (kind != "user" && kind != "assistant") || truthy(o["isSidechain"]) || truthy(o["isMeta"]) {
		return
	}
	message := asObj(o["message"])
	content := message["content"]
	if kind == "user" {
		r.user(o, content, number, row)
		return
	}
	blocks := assistantBlocks(content)
	usage := pickUsage(message["usage"])
	if len(blocks) == 0 && usage == nil {
		return
	}
	msgID := asString(message["id"])
	model := asString(message["model"])
	ev := conv.HistoryEvent{
		Type:   "assistant",
		Effort: asString(o["effort"]),
		Message: &transcript.Message{
			ID:      msgID,
			Model:   model,
			Content: transcript.Content{Blocks: blocks},
		},
	}
	if hasToolUseBlock(blocks) {
		ev.Timestamp = timestampMillis(o)
	}
	if model != "" || usage != nil {
		ev.Raw = marshalRaw(obj{
			"type": "assistant",
			"message": obj{
				"id":    message["id"],
				"model": message["model"],
				"usage": usage,
			},
		})
	}
	r.add(ev, row)
}

// pendingHook 是一条等着接上的 hook 信息和它出自哪一行（uuid）。
type pendingHook struct {
	row   string
	event conv.HistoryEvent
}

// hookContext 记下 SessionStart hook 带来的附加上下文。记录里它写在触发它的那条用户消息前面，
// 终端里却显示在那条消息之后、第一次工具调用之上，所以先攒着，等下一条用户消息进来再接在它后面（flushHooks）。
// 别的 hook（PreToolUse、PostToolBatch 等）每轮都有、量大，不是会话开头的信息，不收。
//
// 各段的指纹另记进 hookSeen：对话接着这个会话起进程时，hook 再给其中的一段 Claude Code 不会再写，对话据此也不再显示。
// 压缩之前的 Claude Code 已经看不到，会重新写，所以读到压缩标记就清空；被剪掉的那几轮里有过的照样算
// （Claude Code 比的是文件里的，不只是当前这条线上的），所以不跟着剪切去掉。
func (r *historyReader) hookContext(attachment obj, row string) {
	if attachment["hookEvent"] != "SessionStart" {
		return
	}
	var parts []string
	for _, p := range asList(attachment["content"]) {
		if s, ok := p.(string); ok {
			parts = append(parts, s)
			r.hookSeen = append(r.hookSeen, conv.HookContextKey(s))
		}
	}
	text := strings.TrimSpace(strings.Join(parts, "\n"))
	if text == "" {
		return
	}
	r.hooks = append(r.hooks, pendingHook{
		row: row,
		event: conv.HistoryEvent{
			Type:      "system",
			Subtype:   "hook_context",
			HookEvent: "SessionStart",
			Text:      clipText(text),
		},
	})
}

// flushHooks 把攒着的 hook 信息接到刚加的用户消息后面。
func (r *historyReader) flushHooks() {
	for _, h := range r.hooks {
		r.add(h.event, h.row)
	}
	r.hooks = nil
}

func (r *historyReader) system(o obj, row string) {
	switch o["subtype"] {
	case "compact_boundary":
		// 压缩：界面显示一条提示，用量统计据此把上下文占用换成压缩后的大小
		meta := asObj(o["compactMetadata"])
		r.add(conv.HistoryEvent{
			Type:    "system",
			Subtype: "compact_boundary",
			Raw: marshalRaw(obj{
				"type":    "system",
				"subtype": "compact_boundary",
				"compact_metadata": obj{
					"trigger":     meta["trigger"],
					"pre_tokens":  meta["preTokens"],
					"post_tokens": meta["postTokens"],
				},
			}),
		}, row)
		r.compacted = true
		r.hookSeen = nil
	case "local_command":
		r.forkedCommand(row)
		// 斜杠命令的输出（/context、/usage 等），当作一段回答显示
		if text := commandOutput(asString(o["content"])); text != "" {
			r.add(conv.HistoryEvent{
				Type: "assistant",
				Message: &transcript.Message{
					ID:      asString(o["uuid"]),
					Content: transcript.Content{Blocks: []transcript.Block{{Type: "text", Text: clipText(text)}}},
				},
			}, row)
		}
	case "turn_duration":
		if ms := toInt64(o["durationMs"]); ms > 0 {
			r.add(conv.HistoryEvent{
				Type:    "system",
				Subtype: "turn_duration",
				Raw: marshalRaw(obj{
					"type":        "system",
					"subtype":     "turn_duration",
					"duration_ms": ms,
				}),
			}, row)
		}
	}
}

// forkedCommand：刚读到的命令输出是用户直接输入、在子代理里跑的命令（/code-review 这类）的结果时，在它前面补出技能那一步
// 和带子代理 id 的结果（见 transcript.ForkedCommandCall），载入历史后那一步同样点得进子代理查看页。
// 记录里这种命令没有调用，命令和子代理只靠同一个 promptId 连着：子代理记录第一条的 promptId 就是输入命令的那条用户消息的。
func (r *historyReader) forkedCommand(row string) {
	if r.command == "" || r.prompt == "" {
		return
	}
	agent := r.forkedAgents()[r.prompt]
	if agent == "" {
		return
	}
	delete(r.forked, r.prompt)
	r.markSeenAgent(agent)
	callMsg := transcript.ForkedCommandCall(agent, r.command)
	resMsg, resOpts := transcript.ForkedCommandResult(agent, false)
	r.add(conv.HistoryEvent{Type: "assistant", Message: &callMsg}, row)
	r.add(conv.HistoryEvent{Type: "user", Message: &resMsg, ToolUseResult: resOpts.Result}, row)
}

func (r *historyReader) markSeenAgent(agent string) {
	if agent == "" {
		return
	}
	if r.seenAgents == nil {
		r.seenAgents = map[string]bool{}
	}
	r.seenAgents[agent] = true
}

// appendOrphanSubagents 把会话目录里没有 toolUseId、又没挂到任何已有步骤上的子代理（如 workflow-subagent）
// 补成 Agent 步骤和带 agentId 的结果，让用户在聊天历史里能直接点进子代理查看页。
func (r *historyReader) appendOrphanSubagents() {
	if r.path == "" {
		return
	}
	session := realPath(strings.TrimSuffix(r.path, ".jsonl"))
	dir := joinPath(session, "subagents")
	if !isDirFollow(dir) || !strings.HasPrefix(realPath(dir), session+"/") {
		return
	}
	_ = eachSubagent(dir, func(agent, _ string, meta obj) bool {
		if meta["toolUseId"] != nil || r.seenAgents[agent] {
			return true
		}
		agentType := asString(meta["agentType"])
		if agentType != "workflow-subagent" && !truthy(meta["parentAgentId"]) {
			return true
		}
		id := "zeta-subagent-" + agent
		input := obj{}
		if desc := asString(meta["description"]); desc != "" {
			input["description"] = desc
		}
		if agentType != "" {
			input["subagent_type"] = agentType
		}
		r.add(conv.HistoryEvent{
			Type: "assistant",
			Message: &transcript.Message{
				ID: id,
				Content: transcript.Content{
					Blocks: []transcript.Block{{
						Type:  "tool_use",
						ID:    id,
						Name:  "Agent",
						Input: marshalRaw(input),
					}},
				},
			},
		}, "")
		r.add(conv.HistoryEvent{
			Type: "user",
			Message: &transcript.Message{
				Content: transcript.Content{
					Blocks: []transcript.Block{{
						Type:      "tool_result",
						ToolUseID: id,
					}},
				},
			},
			ToolUseResult: &transcript.ToolUseResult{AgentID: agent},
		}, "")
		return true
	})
}

// forkedAgents 是这个会话里不是 Agent 一类工具发起的子代理（meta 里没有 toolUseId）：第一条记录的 promptId → 子代理 id。
// 第一次用到时读一遍 subagents 目录，之后用记下的。
func (r *historyReader) forkedAgents() map[string]string {
	if r.forked != nil {
		return r.forked
	}
	r.forked = map[string]string{}
	// 同 claudeSubagentUsages：只认真实路径在会话目录里的 subagents
	session := realPath(strings.TrimSuffix(r.path, ".jsonl"))
	dir := joinPath(session, "subagents")
	if !isDirFollow(dir) || !strings.HasPrefix(realPath(dir), session+"/") {
		return r.forked
	}
	_ = eachSubagent(dir, func(agent, path string, meta obj) bool {
		if meta["toolUseId"] == nil {
			if prompt := firstPromptID(path); prompt != "" {
				r.forked[prompt] = agent
			}
		}
		return true
	})
	return r.forked
}

// firstPromptID 是记录 path 前几行里第一个带 promptId 的值（跳过 launched 等元数据行），读不到时为空。
func firstPromptID(path string) string {
	f, err := openFile(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	lr := newLineReader(f)
	for range 8 {
		line, ok := lr.next()
		if !ok {
			break
		}
		if o, ok := parseObject(line); ok {
			if p := asString(o["promptId"]); p != "" {
				return p
			}
		}
	}
	return ""
}

func commandOutput(content string) string {
	var parts []string
	for _, m := range commandOut.FindAllStringSubmatch(content, -1) {
		parts = append(parts, strings.TrimSpace(m[1]))
	}
	return strings.TrimSpace(ansiEscape.ReplaceAllString(strings.Join(parts, "\n"), ""))
}

func (r *historyReader) user(o obj, content any, number int, row string) {
	if hasToolResult(content) {
		ev := toolResultEvent(o, asList(content), number)
		if ev.ToolUseResult != nil && ev.ToolUseResult.AgentID != "" {
			r.markSeenAgent(ev.ToolUseResult.AgentID)
		}
		r.add(ev, row)
		return
	}
	if truthy(o["isCompactSummary"]) {
		return
	}
	if m := modelSet.FindStringSubmatch(commandOutput(rawUserText(content))); m != nil {
		r.switches = append(r.switches, modelSwitch{len(r.events), m[1]})
		return
	}
	if shell := shellText(content); shell != "" {
		r.add(conv.HistoryEvent{
			Type:      "user",
			Timestamp: timestampMillis(o),
			Message: &transcript.Message{
				Content: transcript.Content{Blocks: []transcript.Block{{Type: "text", Text: clipText(shell)}}},
			},
		}, row)
		return
	}
	text := userText(content)
	// 记录里 /compact 命令写在压缩提示之后，那条提示已经说明了，不再显示一遍命令
	if r.compacted && text != "" && strings.SplitN(text, " ", 2)[0] == "/compact" {
		r.compacted = false
		return
	}
	if text != "" {
		r.compacted = false
		if o["type"] == "user" { // 排队插进来的附件行不算：命令和 promptId 要出自同一条
			r.prompt = asString(o["promptId"])
			r.command, _ = transcript.ForkedCommandName(text)
		}
	}
	blocks := imageRefs(content, number)
	blocks = append(blocks, documentRefs(content)...)
	if text != "" {
		blocks = append(blocks, transcript.Block{Type: "text", Text: text})
	}
	if len(blocks) == 0 {
		return
	}
	ev := conv.HistoryEvent{
		Type: "user",
		Message: &transcript.Message{
			Content: transcript.Content{Blocks: blocks},
		},
	}
	// 改写、分支时要用它告诉 Claude Code 剪哪条（插话并进来的附件行不算一轮的开头，不给）
	if o["type"] == "user" && row != "" {
		ev.UUID = row
	}
	r.add(ev, row)
	r.flushHooks()
}

// assistantBlocks 是回答里要显示的块（文字、思考、工具调用及服务端工具调用/结果），长字符串截断，去掉签名。
func assistantBlocks(content any) []transcript.Block {
	var blocks []transcript.Block
	for _, raw := range asList(content) {
		m, ok := raw.(obj)
		if !ok {
			continue
		}
		if b, ok := parseAssistantBlock(m); ok {
			blocks = append(blocks, b)
		}
	}
	return blocks
}

func parseAssistantBlock(m obj) (transcript.Block, bool) {
	kind := asString(m["type"])
	switch {
	case kind == "redacted_thinking":
		return transcript.Block{Type: "redacted_thinking"}, true
	case kind == "text":
		return transcript.Block{Type: "text", Text: clipText(asString(m["text"]))}, true
	case kind == "thinking":
		return transcript.Block{Type: "thinking", Thinking: clipText(asString(m["thinking"])), Fold: truthy(m["fold"])}, true
	case kind == "tool_use" || kind == "server_tool_use":
		clippedIn := clip(m["input"])
		return transcript.Block{
			Type:    kind,
			ID:      asString(m["id"]),
			Name:    asString(m["name"]),
			Input:   marshalRaw(clippedIn),
			Clipped: !reflect.DeepEqual(clippedIn, m["input"]),
		}, true
	case truthy(m["tool_use_id"]) && strings.HasSuffix(kind, "_tool_result"):
		c := clip(m).(obj)
		delete(c, "signature")
		var b transcript.Block
		if raw := marshalRaw(c); len(raw) > 0 && json.Unmarshal(raw, &b) == nil && b.Type != "" {
			return b, true
		}
		return transcript.Block{}, false
	default:
		return transcript.Block{}, false
	}
}

func pickUsage(v any) obj {
	usage, ok := v.(obj)
	if !ok {
		return nil
	}
	out := obj{}
	for _, k := range usageKeys {
		if x, ok := usage[k]; ok {
			out[k] = x
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// imageRefs 是用户消息里的图片：本体不回传（一张就是几百 KB），只给出它在记录里的位置，界面要看时再用 image 命令取。
func imageRefs(content any, number int) []transcript.Block {
	var blocks []transcript.Block
	for index, b := range asList(content) {
		if m, ok := b.(obj); ok && m["type"] == "image" {
			blocks = append(blocks, transcript.Block{Type: "image", Ref: fmt.Sprintf("%d.%d", number, index)})
		}
	}
	return blocks
}

// toolResultEvent 是一行工具结果：每个结果块的内容（图片换成位置），改文件工具还带上对比。
func toolResultEvent(o obj, content []any, number int) conv.HistoryEvent {
	var blocks []transcript.Block
	for index, b := range content {
		m, ok := b.(obj)
		if !ok || m["type"] != "tool_result" {
			continue
		}
		blocks = append(blocks, transcript.Block{
			Type:      "tool_result",
			ToolUseID: asString(m["tool_use_id"]),
			IsError:   truthy(m["is_error"]),
			Content:   resultContent(m["content"], fmt.Sprintf("%d.%d", number, index)),
		})
	}
	return conv.HistoryEvent{
		Type:          "user",
		Timestamp:     timestampMillis(o),
		Message:       &transcript.Message{Content: transcript.Content{Blocks: blocks}},
		ToolUseResult: editToolUseResult(o["toolUseResult"]),
	}
}

// documentRefs 是用户消息里的文档块（如 PDF），转为简短提示文本以免整块静默丢失。
func documentRefs(content any) []transcript.Block {
	var blocks []transcript.Block
	for _, b := range asList(content) {
		if m, ok := b.(obj); ok && m["type"] == "document" {
			blocks = append(blocks, transcript.Block{Type: "text", Text: documentLabel(m)})
		}
	}
	return blocks
}

func documentLabel(m obj) string {
	if title := strings.TrimSpace(asString(m["title"])); title != "" {
		return "[Document: " + title + "]"
	}
	if src, ok := m["source"].(obj); ok {
		if mt := strings.TrimSpace(asString(src["media_type"])); mt != "" {
			return "[Document: " + mt + "]"
		}
	}
	return "[Document]"
}

func hasToolUseBlock(blocks []transcript.Block) bool {
	for _, b := range blocks {
		if b.Type == "tool_use" || b.Type == "server_tool_use" {
			return true
		}
	}
	return false
}

func timestampMillis(src obj) int64 {
	if ts, ok := epochMillis(src["timestamp"]); ok && ts > 0 {
		return ts
	}
	return 0
}

func resultContent(content any, position string) transcript.Content {
	list, ok := content.([]any)
	if !ok {
		if s, ok := content.(string); ok {
			return transcript.Content{Text: clipText(s)}
		}
		return transcript.Content{}
	}
	var blocks []transcript.Block
	for index, b := range list {
		m, ok := b.(obj)
		if !ok {
			continue
		}
		switch m["type"] {
		case "image":
			blocks = append(blocks, transcript.Block{Type: "image", Ref: fmt.Sprintf("%s.%d", position, index)})
		case "text":
			blocks = append(blocks, transcript.Block{Type: "text", Text: clipText(asString(m["text"]))})
		case "tool_reference":
			if name := asString(m["tool_name"]); name != "" {
				blocks = append(blocks, transcript.Block{Type: "tool_reference", ToolName: name})
			}
		case "document":
			blocks = append(blocks, transcript.Block{Type: "text", Text: documentLabel(m)})
		}
	}
	return transcript.Content{Blocks: blocks}
}

// editToolUseResult 提取工具结果里界面要用的结构化改文件对比或子代理 ID。
func editToolUseResult(result any) *transcript.ToolUseResult {
	m, ok := result.(obj)
	if !ok {
		return nil
	}
	if patch, ok := m["structuredPatch"].([]any); ok {
		lines := 0
		for _, h := range patch {
			if hunk, ok := h.(obj); ok {
				lines += sizeOf(hunk["lines"])
			}
		}
		if lines <= maxPatchLines {
			out := &transcript.ToolUseResult{Type: asString(m["type"])}
			for _, h := range asList(clip(patch)) {
				if raw := marshalRaw(h); len(raw) > 0 {
					out.StructuredPatch = append(out.StructuredPatch, raw)
				}
			}
			return out
		}
	}
	if agent := asString(m["agentId"]); agent != "" {
		// 这次调用起了子代理（Agent 一类的工具、在子代理里跑的技能）：带上它的 id，那一步才点得进子代理查看页
		return &transcript.ToolUseResult{AgentID: agent}
	}
	return nil
}

func readHistory(e *env, req conv.HistoryRequest) (conv.HistoryResult, error) {
	if !e.insideRoot(req.File) {
		return conv.HistoryResult{}, errReadArgs
	}
	rec := openRecord(req.File)
	t, err := rec.readTimeline()
	if err != nil {
		return conv.HistoryResult{}, err
	}
	n := len(t.events)
	var start, end int
	switch {
	case !req.Paging:
		end = n
		start = pageStart(pageStarts(t.events), end, maxEvents)
	case req.End <= 0 || req.End > n || (req.Anchor != "" && t.owners[req.End-1] != req.Anchor):
		// 记录在界面载入的那段之前被改过：这一页给不出来，界面要重新打开对话
		return conv.HistoryResult{Stale: true}, nil
	case req.Rest:
		end = req.End
	default:
		end = req.End
		start = pageStart(pageStarts(t.events), end, historyPage)
	}
	res := conv.HistoryResult{
		Skipped:       start,
		TodoSeed:      todoSeed(t.events[:start]),
		SwitchedModel: t.switchedModel(),
		HookSeen:      t.hookSeen,
	}
	if start > 0 {
		res.Anchor = t.owners[start-1]
	}
	// 模型和思考强度按整个对话（剪切之后的全部消息）算，不只是这一页
	if model, effort, ok := lastAnswer(t.events); ok {
		res.Model = model
		res.Effort = effort
		if res.Effort == "" {
			res.Effort = t.metaEffort
		}
	} else {
		res.Model = t.metaModel
		res.Effort = t.metaEffort
	}
	subagents := historySubagents(e, t, rec, t.events[start:end], end == n)
	if end == n {
		res.UsageBaseline = subagents.baseline()
	}
	events := make([]conv.HistoryEvent, 0, end-start)
	for _, ev := range t.events[start:end] {
		events = append(events, ev)
		for _, call := range subagents.subagentCalls(ev) {
			if u := subagents.event(call); u != nil {
				events = append(events, *u)
			}
		}
	}
	if end == n {
		if u := subagents.unmatchedEvent(); u != nil {
			events = append(events, *u)
		}
	}
	res.Events = events
	return res, nil
}

func historySubagents(e *env, t *timeline, rec record, page []conv.HistoryEvent, atEnd bool) subagentUsages {
	if !atEnd && !pageHasToolUse(page) {
		return subagentUsages{(*claudeSubagents)(nil)}
	}
	if t.usages != nil {
		return t.usages(e)
	}
	return rec.subagentUsages(e)
}

func pageHasToolUse(page []conv.HistoryEvent) bool {
	for _, ev := range page {
		if ev.Type != "assistant" || ev.Message == nil {
			continue
		}
		for _, b := range ev.Message.Content.Blocks {
			if b.Type == "tool_use" {
				return true
			}
		}
	}
	return false
}

// pageBounds 记着每个位置能不能当一页的开头：turn 是一轮的开头（用户亲手发的消息或压缩提示）且不拆开工具调用；
// safe 是那里切开后，没有哪次工具调用在前一页、结果在后一页。第 0 条两样都算。
type pageBounds struct {
	turn, safe []bool
}

func pageStarts(events []conv.HistoryEvent) pageBounds {
	calls := map[string]int{}           // 还没等到结果的工具调用在第几条
	spans := make([]int, len(events)+1) // 差分：从这里切开会拆开几对
	turn := make([]bool, len(events))
	for i, e := range events {
		results := recordEventToolSpans(e, i, calls, spans)
		turn[i] = (e.Type == "system" && e.Subtype != "turn_duration") || (e.Type == "user" && results == 0)
	}
	b := pageBounds{turn: make([]bool, len(events)), safe: make([]bool, len(events))}
	depth := 0
	for i := range events {
		depth += spans[i]
		b.safe[i] = i == 0 || depth == 0
		b.turn[i] = i == 0 || (turn[i] && b.safe[i])
	}
	return b
}

func recordEventToolSpans(e conv.HistoryEvent, idx int, calls map[string]int, spans []int) int {
	if e.Message == nil {
		return 0
	}
	results := 0
	for _, b := range e.Message.Content.Blocks {
		switch {
		case e.Type == "assistant" && (b.Type == "tool_use" || b.Type == "server_tool_use") && b.ID != "":
			calls[b.ID] = idx
		case b.Type == "tool_result" || (b.ToolUseID != "" && strings.HasSuffix(b.Type, "_tool_result")):
			if b.Type == "tool_result" {
				results++
			}
			if start, ok := calls[b.ToolUseID]; ok {
				delete(calls, b.ToolUseID)
				spans[start+1]++
				spans[idx+1]--
			}
		}
	}
	return results
}

// pageStart 是 [end] 之前的一页从哪开始：载入 size 条左右，开头取离那里最近的一轮的开头，没有就取不拆开工具调用的地方
// （一样近时取前面的）。剩下的不到半页时一起载完。
func pageStart(b pageBounds, end, size int) int {
	target := end - size
	if target <= size/2 {
		return 0
	}
	lo, hi := target-size/2, min(end-1, target+size/2)
	for _, good := range [][]bool{b.turn, b.safe} {
		best := -1
		for i := lo; i <= hi; i++ {
			if good[i] && (best < 0 || abs(i-target) < abs(best-target)) {
				best = i
			}
		}
		if best >= 0 {
			return best
		}
	}
	return target
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

// lastAnswer 是主线上（剪切之后、不含子代理）最后一次真实回答用的模型和思考强度：重新打开对话时思考强度照它恢复，
// 模型在 Claude Code 报来之前先显示它。斜杠命令的输出没有模型；Claude Code 合成的回答（出错提示等）模型是 <synthetic>，都跳过。
func lastAnswer(events []conv.HistoryEvent) (model, effort string, ok bool) {
	for i := len(events) - 1; i >= 0; i-- {
		e := events[i]
		if e.Type != "assistant" || e.Message == nil {
			continue
		}
		if realModel(e.Message.Model) {
			return e.Message.Model, e.Effort, true
		}
	}
	return "", "", false
}

// todoSeed 从没载入的那部分历史里挑出清单工具调用及对应结果，直接归约成任务清单可接续的工具步骤。
func todoSeed(skipped []conv.HistoryEvent) []*transcript.Step {
	var seed conv.TodoSeedReducer
	for _, e := range skipped {
		if (e.Type != "assistant" && e.Type != "user") || e.Message == nil {
			continue
		}
		msgID := e.Message.ID
		for _, b := range e.Message.Content.Blocks {
			switch {
			case e.Type == "assistant" && b.Type == "tool_use":
				in := b.Input
				seed.AddToolUse(msgID, b.ID, b.Name, func() json.RawMessage { return in })
			case e.Type == "user" && b.Type == "tool_result":
				ct := b.Content
				seed.AddToolResult(b.ToolUseID, b.IsError, func() transcript.Content { return ct })
			}
		}
	}
	return seed.Steps()
}

func marshalRaw(v any) json.RawMessage {
	if v == nil {
		return nil
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if enc.Encode(v) != nil {
		return nil
	}
	return bytes.TrimSuffix(buf.Bytes(), []byte("\n"))
}

func toInt64(v any) int64 {
	switch n := v.(type) {
	case int64:
		return n
	case int:
		return int64(n)
	case float64:
		return int64(n)
	case json.Number:
		i, _ := n.Int64()
		return i
	}
	return 0
}

// realModel：model 是真的请求了模型的回答用的模型。斜杠命令的输出没有模型，Claude Code 合成的回答（出错提示等）是 <synthetic>。
func realModel(model string) bool { return model != "" && !strings.HasPrefix(model, "<") }
