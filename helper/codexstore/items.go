package codexstore

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/dzshzx/Zeta/helper/codexitem"
	"github.com/dzshzx/Zeta/helper/harnessdef"
	"github.com/dzshzx/Zeta/helper/transcript"
)

// 记录有两种写法，session_meta 的 history_mode 说明是哪一种：
//   - paginated：用户看得到的每一条（用户消息、回复、思考、步骤）都另存一条 event_msg 的 item_completed，和 app-server
//     实时给的一样，历史就按它们还原；response_item 是发给模型的原文，夹着注入的提示与包着多条命令的 exec 脚本。
//   - 没写：老版本 Codex，只有 response_item，见 consumeResponseItem。

// historyBase 是分叉出来的会话沿用的那段历史：会话 ThreadID 的记录里编号小于 End 的行。只有打开会话时还原它；
// 列表预览、搜索和执行树只看分叉之后的，分叉之前的归原会话，免得两个会话重复命中。
type historyBase struct {
	ThreadID string `json:"thread_id"`
	End      int    `json:"end_ordinal_exclusive"`
}

// ownLines 认出子代理记录开头那些从父会话带来的上下文：第一条 session_meta 之后、编号小于 from 的行，以及父会话的 session_meta。
type ownLines struct {
	started bool
	from    int
}

// inherited 报告 rl 是不是从父会话带来的；要按先后喂每一行。
func (o *ownLines) inherited(rl rolloutLine) bool {
	if rl.Type != "session_meta" {
		return rl.Ordinal < o.from
	}
	if o.started {
		return true
	}
	o.started = true
	var m sessionMetaPayload
	if json.Unmarshal(rl.Payload, &m) == nil {
		o.from = m.SubagentHistoryStart
	}
	return false
}

// skips 报告 rl 是不是该略过：从父会话带来的行只有 turn_context 有用，它给出接着用的模型与思考强度。
func (o *ownLines) skips(rl rolloutLine) bool {
	return o.inherited(rl) && rl.Type != "turn_context"
}

// pendingCall 是 response_item 里还没等到输出的一次工具调用。
type pendingCall struct {
	id, name string
	ts       int64
	input    map[string]any
	steps    int // 调用发出时已有的步骤条目数
}

// itemState 是按条目还原历史时的状态。
type itemState struct {
	on         bool // 这份记录按条目还原
	nested     bool // exec 脚本里跑的命令都另有条目
	userImages []transcript.Block
	review     reviewState
	calls      []pendingCall
	stepIDs    map[string]bool
	steps      int
	agentPaths map[string]string // 派子代理的调用 → 子代理的路径
}

// byItems 报告这份记录是不是按条目还原。
func (m sessionMetaPayload) byItems() bool { return m.HistoryMode == "paginated" }

// nestedItems 报告 exec 脚本里跑的命令是不是都另存了一条步骤：从 0.149 起如此。
func (m sessionMetaPayload) nestedItems() bool {
	var minor int
	_, err := fmt.Sscanf(m.CLIVersion, "0.%d.", &minor)
	return m.byItems() && (err != nil || minor >= 149)
}

// isSubagent 报告这是不是子代理一类的会话（子代理、审查、自动审批），它们不单独列出。
func (m sessionMetaPayload) isSubagent() bool {
	var src any
	_ = json.Unmarshal(m.Source, &src)
	_, _, sub, _ := parseUsageSource(src)
	return sub
}

// subagentRecords 记着看过的记录是不是子代理的：开头那行写好就不再变。
var subagentRecords sync.Map

// IsSubagentRecord 报告记录 path 是不是子代理一类的会话，只读开头一行；读不出来时当作不是。
func IsSubagentRecord(path string) bool {
	if v, ok := subagentRecords.Load(path); ok {
		return v.(bool)
	}
	raw, err := rolloutLineAt(path, 0)
	if err != nil {
		return false
	}
	var rl rolloutLine
	var m sessionMetaPayload
	if json.Unmarshal(raw, &rl) != nil || rl.Type != "session_meta" || json.Unmarshal(rl.Payload, &m) != nil {
		return false
	}
	sub := m.isSubagent()
	subagentRecords.Store(path, sub)
	return sub
}

// parseItemEvent 读一条 event_msg 的 payload，是 item_completed 时返回它的条目和开始的时刻（毫秒，没记时为 0）。
func parseItemEvent(payload json.RawMessage) (it codexitem.Item, startedAt int64, ok bool) {
	var ev struct {
		Type        string          `json:"type"`
		Item        json.RawMessage `json:"item"`
		StartedAtMs int64           `json:"started_at_ms"`
	}
	if json.Unmarshal(payload, &ev) != nil || ev.Type != "item_completed" {
		return codexitem.Item{}, 0, false
	}
	it, ok = codexitem.Parse(ev.Item)
	return it, ev.StartedAtMs, ok
}

// consumeItemCompleted 处理一条 item_completed。
func (b *timelineBuilder) consumeItemCompleted(ts int64, raw json.RawMessage) {
	it, startedAt, ok := parseItemEvent(raw)
	if !ok {
		return
	}
	role, text := b.items.review.message(it)
	switch it.Type {
	case "userMessage":
		images := b.items.userImages
		b.items.userImages = nil
		if role != "" {
			b.addUserMessage(ts, text, images)
		}
	case "agentMessage", "plan":
		b.addAssistantMessage(ts, text)
	case "reasoning":
		b.addThinking(ts, it.Text)
	case "collabAgentToolCall":
	case "subAgentActivity":
		// 派子代理、发消息、等待这几步由 response_item 的调用给出，那里有参数与结果
		if it.Kind == "started" {
			if b.items.agentPaths == nil {
				b.items.agentPaths = map[string]string{}
			}
			b.items.agentPaths[it.ID] = it.AgentPath
		}
	default:
		b.addSteps(cmp.Or(startedAt, ts), ts, it)
	}
}

// reviewState 记着是不是正在审查：这期间的用户消息是 Codex 写给审查代理的要求，不是用户说的。
type reviewState struct {
	on   bool
	turn bool // 审查自己的那一轮已经开始
}

// turnStarted 处理一条 task_started。进入审查后的第一轮是审查自己的，再开一轮说明审查中途断了（进程被杀），没有写退出。
func (r *reviewState) turnStarted() {
	if r.on && r.turn {
		*r = reviewState{}
	}
	r.turn = r.on
}

// message 按先后看每一条条目，it 是用户看得到的消息时给出角色与正文，别的都是空的。历史、列表预览与搜索都按它认消息；
// messageMarkers 是它和 turnStarted 要看的那几种行，逐行读时先按这个筛。
func (r *reviewState) message(it codexitem.Item) (role, text string) {
	switch it.Type {
	case "enteredReviewMode":
		*r = reviewState{on: true}
	case "exitedReviewMode":
		*r = reviewState{}
	case "userMessage":
		if !r.on {
			return "user", it.Text
		}
	case "agentMessage", "plan":
		return "assistant", it.Text
	}
	return "", ""
}

// read 读一条 event_msg 的 payload，返回同 message。
func (r *reviewState) read(payload json.RawMessage) (role, text string) {
	if it, _, ok := parseItemEvent(payload); ok {
		return r.message(it)
	}
	var ev eventMsgPayload
	if json.Unmarshal(payload, &ev) == nil && ev.Type == "task_started" {
		r.turnStarted()
	}
	return "", ""
}

var messageMarkers = []string{`"task_started"`, `"UserMessage"`, `"AgentMessage"`, `"Plan"`, `ReviewMode"`}

func (b *timelineBuilder) addSteps(started, done int64, it codexitem.Item) {
	steps := it.Steps()
	if len(steps) == 0 {
		return
	}
	b.items.steps++
	if b.items.stepIDs == nil {
		b.items.stepIDs = map[string]bool{}
	}
	b.items.stepIDs[it.ID] = true
	images := 0
	for _, s := range steps {
		b.addToolUse(started, s.ID, s.Tool, s.Input)
		content := b.resultContent(s.Result, s.Images, images)
		images += len(s.Images)
		var res *transcript.ToolUseResult
		if extra := s.ExtraJSON(); extra != nil {
			res = &transcript.ToolUseResult{}
			_ = json.Unmarshal(extra, res)
		}
		b.addToolResultContent(done, s.ID, s.IsErr, content, res)
	}
}

// resultContent 是工具结果的内容；images 的第一张是当前这一行里的第 first 张。
func (b *timelineBuilder) resultContent(text string, images []codexitem.Image, first int) transcript.Content {
	var blocks []transcript.Block
	for i, img := range images {
		if img.Usable() {
			blocks = append(blocks, b.imageBlock(first+i))
		}
	}
	if len(blocks) == 0 {
		return transcript.Content{Text: text}
	}
	if text != "" {
		blocks = append([]transcript.Block{{Type: "text", Text: text}}, blocks...)
	}
	return transcript.Content{Blocks: blocks}
}

// imageBlock 是当前这一行里第 index 张图的位置，界面要看时由 ReadSessionImage 取。
func (b *timelineBuilder) imageBlock(index int) transcript.Block {
	return transcript.Block{Type: "image", Ref: fmt.Sprintf("%s%d.%d", b.refPrefix, b.line-1, index)}
}

// consumeModelItem 处理 response_item 里条目没有的东西：用户消息带的图片数据，以及没有另存步骤的工具调用
// （派子代理、计划，和老版本没存条目的命令）。
func (b *timelineBuilder) consumeModelItem(ts int64, raw json.RawMessage) {
	var head struct {
		Type    string          `json:"type"`
		Role    string          `json:"role"`
		CallID  string          `json:"call_id"`
		Content json.RawMessage `json:"content"`
	}
	if json.Unmarshal(raw, &head) != nil {
		return
	}
	switch head.Type {
	case "message":
		if head.Role == "user" {
			b.items.userImages = nil
			for i := range codexitem.CountImages(head.Content) {
				b.items.userImages = append(b.items.userImages, b.imageBlock(i))
			}
		}
	case "function_call", "custom_tool_call":
		var ri responseItemPayload
		if json.Unmarshal(raw, &ri) != nil {
			return
		}
		c := pendingCall{
			id: cmp.Or(ri.CallID, ri.ID), name: ri.Name, ts: ts, steps: b.items.steps,
			input: decodeToolInputFor(ri.Name, ri.Arguments, ri.Input),
		}
		if onlyCall(c.name) {
			b.addCall(c)
		}
		b.items.calls = append(b.items.calls, c)
	case "function_call_output", "custom_tool_call_output":
		b.consumeCallOutput(ts, head.CallID, raw)
	}
}

// consumeCallOutput 处理调用 callID 的输出：已有步骤条目的不用看，大多数是这种，不解析它的内容。
func (b *timelineBuilder) consumeCallOutput(ts int64, callID string, raw json.RawMessage) {
	i := slices.IndexFunc(b.items.calls, func(c pendingCall) bool { return c.id == callID })
	if i < 0 {
		return
	}
	c := b.items.calls[i]
	b.items.calls = slices.Delete(b.items.calls, i, i+1)
	if !onlyCall(c.name) {
		if b.hasOwnStep(c) {
			return
		}
		b.addLoneCall(c)
	}
	var out struct {
		Output json.RawMessage `json:"output"`
	}
	_ = json.Unmarshal(raw, &out)
	text, images := codexitem.ParseOutput(out.Output)
	b.addCallOutput(ts, c.id, b.resultContent(cmp.Or(b.items.agentPaths[c.id], text), images, 0))
}

// onlyCall 报告工具 name 是不是从来没有另外的步骤条目：这些不用等输出就能显示。
func onlyCall(name string) bool {
	switch name {
	case "wait": // exec 脚本的等待，和旧版等子代理的 wait 同名
		return false
	case "update_plan", "request_user_input":
		return true
	}
	t, ok := harnessdef.ToolNamed(harnessdef.NormalizeCodexCollabToolName(name))
	return ok && (t.Kind == harnessdef.ToolSubagent || t.Kind == harnessdef.ToolManageSubagent)
}

// showPending 显示还没有输出的调用：正在跑的，或者中途被停下的。之后读到它的步骤或输出时编号相同，界面认得是同一次。
func (b *timelineBuilder) showPending() {
	calls := slices.Clone(b.items.calls)
	b.flushCalls()
	b.items.calls = calls
}

// flushCalls 把到记录末尾还没有输出的调用补成没有结果的步骤。
func (b *timelineBuilder) flushCalls() {
	for _, c := range b.items.calls {
		if !onlyCall(c.name) && !b.hasOwnStep(c) {
			b.addLoneCall(c)
		}
	}
	b.items.calls = nil
}

// addLoneCall 显示没有步骤条目的调用；只跑一条命令的 exec 脚本显示成那条命令。
func (b *timelineBuilder) addLoneCall(c pendingCall) {
	if script, _ := c.input["command"].(string); c.name == "exec" && len(execTool.FindAllStringIndex(script, 2)) == 1 {
		if command := scriptCommand(script); command != "" {
			c.name, c.input = "exec_command", map[string]any{"command": command}
		}
	}
	b.addCall(c)
}

// hasOwnStep 报告调用 c 做的事已经由步骤条目给出，不用再显示一遍。
func (b *timelineBuilder) hasOwnStep(c pendingCall) bool {
	if hiddenCall(c.name, b.items.nested) {
		return true
	}
	if c.name == "exec" || c.name == "wait" {
		return b.items.steps > c.steps
	}
	return b.items.stepIDs[c.id]
}

// hiddenCall 报告工具 name 的调用是不是从来不单独成一步；nested 见 nestedItems。历史与执行树的步数都按它。
func hiddenCall(name string, nested bool) bool {
	switch name {
	case "exec", "wait":
		return nested
	case "request_user_input_async", "send_user_message_async":
		return true // 问题本身是一条回复
	}
	return false
}

// dropEncrypted 去掉参数里的密文：派子代理、给子代理发消息时，Codex 记下的正文是加密的。
func dropEncrypted(in map[string]any) map[string]any {
	for k, v := range in {
		if s, ok := v.(string); ok && codexitem.Encrypted(s) {
			delete(in, k)
		}
	}
	return in
}

// ReadSessionImage 取回记录 path 里的一张图；position 是 imageBlock 给的「[会话 ID:]行号.序号」。
func ReadSessionImage(path, position string) (mediaType, data string, err error) {
	if id, rest, ok := strings.Cut(position, ":"); ok {
		codexDir, _, _ := ParseTranscriptPath(path)
		files := RecordsNamed(codexDir, id)
		if len(files) == 0 {
			return "", "", errors.New("no such session")
		}
		path, position = files[0], rest
	}
	lineText, indexText, _ := strings.Cut(position, ".")
	line, err1 := strconv.Atoi(lineText)
	index, err2 := strconv.Atoi(indexText)
	if err1 != nil || err2 != nil || line < 0 || index < 0 {
		return "", "", fmt.Errorf("bad position: %q", position)
	}
	raw, err := rolloutLineAt(path, line)
	if err != nil {
		return "", "", err
	}
	images, err := lineImages(raw)
	if err != nil {
		return "", "", err
	}
	if index >= len(images) {
		return "", "", errors.New("no such image")
	}
	mediaType, data, ok := images[index].Load()
	if !ok {
		return "", "", errors.New("image is gone")
	}
	return mediaType, data, nil
}

func rolloutLineAt(path string, number int) ([]byte, error) {
	rr, err := openRollout(path)
	if err != nil {
		return nil, err
	}
	defer rr.Close()
	for range number {
		if err := rr.skipLine(); err != nil {
			return nil, fmt.Errorf("no such line: %w", err)
		}
	}
	return rr.nextLine()
}

func lineImages(raw []byte) ([]codexitem.Image, error) {
	var rl rolloutLine
	if err := json.Unmarshal(raw, &rl); err != nil {
		return nil, err
	}
	var p struct {
		Content json.RawMessage `json:"content"`
		Output  json.RawMessage `json:"output"`
		Item    json.RawMessage `json:"item"`
	}
	if err := json.Unmarshal(rl.Payload, &p); err != nil {
		return nil, err
	}
	if rl.Type == "response_item" {
		_, images := codexitem.ParseOutput(json.RawMessage(cmp.Or(string(p.Content), string(p.Output))))
		return images, nil
	}
	it, _ := codexitem.Parse(p.Item)
	var out []codexitem.Image
	for _, s := range it.Steps() {
		out = append(out, s.Images...)
	}
	return out, nil
}

// consumeBase 先还原分叉之前的历史：分叉出来的会话只记自己新增的部分，前面的在原会话的记录里。
func (b *timelineBuilder) consumeBase(base historyBase) {
	depth := b.forkDepth + 1
	if depth > maxForkDepth {
		return
	}
	files := RecordsNamed(b.codexDir, base.ThreadID)
	if len(files) == 0 {
		return
	}
	rr, err := openRollout(files[0])
	if err != nil {
		return
	}
	defer rr.Close()
	own := *b
	b.line, b.refPrefix, b.items, b.forkDepth = 0, base.ThreadID+":", itemState{}, depth
	b.own = ownLines{}
	defer func() {
		b.line, b.refPrefix, b.items, b.forkDepth, b.own = own.line, own.refPrefix, own.items, own.forkDepth, own.own
		b.tl.openTurnID = "" // 分叉时原会话还在跑的那一轮不归这个会话
	}()
	for {
		raw, err := rr.nextLine()
		if err != nil {
			break
		}
		if !b.consumeRaw(raw, base.End) {
			break
		}
	}
	b.flushCalls()
}

// maxForkDepth 防止记录互相引用时停不下来。
const maxForkDepth = 32

// execCommand、execTool 认 exec 脚本里跑的命令、调用的工具。
var (
	execCommand = regexp.MustCompile("\\bcmd[\"']?\\s*:\\s*(?:\"((?:[^\"\\\\]|\\\\.)*)\"|'((?:[^'\\\\]|\\\\.)*)'|`((?:[^`\\\\]|\\\\.)*)`)")
	execTool    = regexp.MustCompile(`\btools\.(\w+)`)
	jsEscapes   = strings.NewReplacer(`\\`, `\`, `\n`, "\n", `\t`, "\t", `\"`, `"`, `\'`, "'", "\\`", "`", `\$`, "$")
)

// scriptCommand 是 exec 脚本 script 里跑的第一条命令，没有写成字面量的命令时为空。
func scriptCommand(script string) string {
	m := execCommand.FindStringSubmatch(script)
	if m == nil {
		return ""
	}
	return jsEscapes.Replace(m[1] + m[2] + m[3])
}

// scriptTool 是 exec 脚本 script 里调用的第一个工具，没有时为空。
func scriptTool(script string) string {
	if m := execTool.FindStringSubmatch(script); m != nil {
		return m[1]
	}
	return ""
}
