package codexstore

import (
	"bytes"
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

type historyBase struct {
	ThreadID string `json:"thread_id"`
	End      int    `json:"end_ordinal_exclusive"`
}

// ownLines 认出子代理记录开头那些从父会话带来的上下文：第一条 session_meta 之后、编号小于 from 的行，以及父会话的 session_meta。
type ownLines struct {
	started bool
	from    int
}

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

// skips 报告 rl 是不是该略过：从父会话带来的行只有 turn_context 与 thread_settings_applied 有用，用于还原继承的模型、思考强度与速度档。
func (o *ownLines) skips(rl rolloutLine) bool {
	if !o.inherited(rl) {
		return false
	}
	return rl.Type != "turn_context" && !(rl.Type == "event_msg" && bytes.Contains(rl.Payload, []byte(`"thread_settings_applied"`)))
}

type pendingCall struct {
	id, name string
	ts       int64
	input    map[string]any
	steps    int
	views    []pendingView
}

type pendingView struct {
	id     string
	result *transcript.Block // 子代理分段读取时，上段已经送出的结果不能原地修改
}

type itemState struct {
	on         bool
	nested     bool // exec 脚本里跑的命令都另有条目
	userImages []transcript.Block
	review     reviewState
	calls      []pendingCall
	stepIDs    map[string]bool
	steps      int
	agentPaths map[string]string
}

func (m sessionMetaPayload) byItems() bool { return m.HistoryMode == "paginated" }

// nestedItems 报告 exec 脚本里跑的命令是不是都另存了一条步骤：从 0.149 起如此。
func (m sessionMetaPayload) nestedItems() bool {
	var minor int
	_, err := fmt.Sscanf(m.CLIVersion, "0.%d.", &minor)
	return m.byItems() && (err != nil || minor >= 149)
}

// usageSource 解析来源：角色、派出它的线程、是不是子代理、是不是自动审查。
func (m sessionMetaPayload) usageSource() (role, parentID string, isSubagent, isGuardian bool) {
	var src any
	_ = json.Unmarshal(m.Source, &src)
	return parseUsageSource(src)
}

func (m sessionMetaPayload) isSubagent() bool {
	if m.ThreadSource == "subagent" || m.ThreadSource == "guardian_review" {
		return true
	}
	_, _, sub, _ := m.usageSource()
	return sub
}

func (m sessionMetaPayload) parentThreadID() string {
	_, parentID, _, _ := m.usageSource()
	return cmp.Or(m.ParentThreadID, parentID)
}

func (m sessionMetaPayload) isAutoReview() bool {
	if m.ThreadSource == "guardian_review" {
		return true
	}
	_, _, _, isGuardian := m.usageSource()
	return isGuardian
}

var subagentRecords sync.Map

func parseSessionMeta(raw []byte) (sessionMetaPayload, bool) {
	var rl rolloutLine
	var m sessionMetaPayload
	if json.Unmarshal(raw, &rl) != nil || rl.Type != "session_meta" || json.Unmarshal(rl.Payload, &m) != nil {
		return sessionMetaPayload{}, false
	}
	return m, true
}

func readSessionMeta(path string) (sessionMetaPayload, bool) {
	raw, err := rolloutLineAt(path, 0)
	if err != nil {
		return sessionMetaPayload{}, false
	}
	return parseSessionMeta(raw)
}

// IsSubagentRecord 报告记录 path 是不是子代理一类的会话，只读开头一行；读不出来时当作不是。
func IsSubagentRecord(path string) bool {
	if v, ok := subagentRecords.Load(path); ok {
		return v.(bool)
	}
	m, ok := readSessionMeta(path)
	if !ok {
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
	case "functionCallOutput":
		if role != "" {
			b.addUserMessage(ts, text, nil)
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
	turn bool
}

// turnStarted 处理一条 task_started。进入审查后的第一轮是审查自己的，再开一轮说明审查中途断了（进程被杀），没有写退出。
func (r *reviewState) turnStarted() {
	if r.on && r.turn {
		*r = reviewState{}
	}
	r.turn = r.on
}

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
	case "functionCallOutput":
		if !r.on {
			if prompt := it.DeliveredPromptText(); prompt != "" {
				return "user", prompt
			}
		}
	case "agentMessage", "plan":
		return "assistant", it.Text
	}
	return "", ""
}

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

var messageMarkers = []string{`"task_started"`, `"UserMessage"`, `"FunctionCallOutput"`, `"functionCallOutput"`, `"AgentMessage"`, `"Plan"`, `ReviewMode"`}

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
		switch {
		case s.Extra != nil:
			if extra := s.ToolUseResultJSON(); extra != nil {
				res = &transcript.ToolUseResult{}
				_ = json.Unmarshal(extra, res)
			}
		case s.ExitCode != nil:
			code := *s.ExitCode
			res = &transcript.ToolUseResult{ExitCode: &code}
		}
		result := b.addToolResultContent(done, s.ID, s.IsErr, content, res)
		if it.Type == "imageView" {
			b.trackView(result)
		}
	}
}

// ImageView 只记路径，查看时的原图在外层调用的输出里。并行调用归属不明时不猜。
func (b *timelineBuilder) trackView(result *transcript.Block) {
	var owner *pendingCall
	wrappers := 0
	for i := range b.items.calls {
		c := &b.items.calls[i]
		if c.id == result.ToolUseID {
			c.views = append(c.views, pendingView{result.ToolUseID, result})
			return
		}
		if c.name == "exec" || c.name == "wait" {
			owner = c
			wrappers++
		}
	}
	if wrappers == 1 {
		owner.views = append(owner.views, pendingView{result.ToolUseID, result})
	}
}

func (b *timelineBuilder) restoreViews(ts int64, views []pendingView, raw json.RawMessage) {
	var out struct {
		Output json.RawMessage `json:"output"`
	}
	if json.Unmarshal(raw, &out) != nil || codexitem.CountImages(out.Output) != len(views) {
		return
	}
	for i, view := range views {
		content := transcript.Content{Blocks: []transcript.Block{b.imageBlock(i)}}
		if view.result == nil {
			// 跨块补发 tool_result 不推进 seq，保证增量续读与连续从头解析的后续消息编号完全一致。
			seq := b.seq
			b.addToolResultContent(ts, view.id, false, content, nil)
			b.seq = seq
		} else {
			view.result.Content = content
		}
	}
}

func (b *timelineBuilder) messageImages(raw json.RawMessage) []transcript.Block {
	var images []transcript.Block
	for i := range codexitem.CountImages(raw) {
		images = append(images, b.imageBlock(i))
	}
	return images
}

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
			b.items.userImages = b.messageImages(head.Content)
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

func (b *timelineBuilder) consumeCallOutput(ts int64, callID string, raw json.RawMessage) {
	i := slices.IndexFunc(b.items.calls, func(c pendingCall) bool { return c.id == callID })
	if i < 0 {
		return
	}
	c := b.items.calls[i]
	b.items.calls = slices.Delete(b.items.calls, i, i+1)
	if !onlyCall(c.name) {
		if b.hasOwnStep(c) {
			if len(c.views) > 0 {
				b.restoreViews(ts, c.views, raw)
			}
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

func (b *timelineBuilder) showPending() {
	calls := slices.Clone(b.items.calls)
	b.flushCalls()
	b.items.calls = calls
}

func (b *timelineBuilder) flushCalls() {
	for _, c := range b.items.calls {
		if !onlyCall(c.name) && !b.hasOwnStep(c) {
			b.addLoneCall(c)
		}
	}
	b.items.calls = nil
}

func (b *timelineBuilder) addLoneCall(c pendingCall) {
	if script, _ := c.input["command"].(string); c.name == "exec" && len(execTool.FindAllStringIndex(script, 2)) == 1 {
		if command := scriptCommand(script); command != "" {
			c.name, c.input = "exec_command", map[string]any{"command": command}
		}
	}
	b.addCall(c)
}

func (b *timelineBuilder) hasOwnStep(c pendingCall) bool {
	if hiddenCall(c.name, b.items.nested) {
		return true
	}
	if c.name == "exec" || c.name == "wait" {
		return b.items.steps > c.steps
	}
	return b.items.stepIDs[c.id]
}

func hiddenCall(name string, nested bool) bool {
	switch name {
	case "exec", "wait":
		return nested
	case "request_user_input_async", "send_user_message_async":
		return true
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
	codexDir, _, _ := ParseTranscriptPath(path)
	if id, rest, ok := strings.Cut(position, ":"); ok {
		files := RecordsNamed(codexDir, id)
		if len(files) == 0 {
			return "", "", errors.New("no such session")
		}
		path, position = files[0], rest
		codexDir, _, _ = ParseTranscriptPath(path)
	}
	lineText, indexText, _ := strings.Cut(position, ".")
	line, err1 := strconv.Atoi(lineText)
	index, err2 := strconv.Atoi(indexText)
	if err1 != nil || err2 != nil || line < 0 || index < 0 {
		return "", "", fmt.Errorf("bad position: %q", position)
	}
	metaLine, raw, err := rolloutLineWithMeta(path, line)
	if err != nil {
		return "", "", err
	}
	images, err := lineImages(codexDir, metaLine, raw)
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

func rolloutLineWithMeta(path string, number int) (metaLine, targetLine []byte, err error) {
	rr, err := openRollout(path)
	if err != nil {
		return nil, nil, err
	}
	defer rr.Close()
	first, err := rr.nextLine()
	if err != nil {
		return nil, nil, err
	}
	if number == 0 {
		return first, first, nil
	}
	metaLine = bytes.Clone(first)
	for range number - 1 {
		if err := rr.skipLine(); err != nil {
			return nil, nil, fmt.Errorf("no such line: %w", err)
		}
	}
	targetLine, err = rr.nextLine()
	if err != nil {
		return nil, nil, fmt.Errorf("no such line: %w", err)
	}
	return metaLine, targetLine, nil
}

func lineImages(codexDir string, metaLine, raw []byte) ([]codexitem.Image, error) {
	var rl struct {
		Type    string            `json:"type"`
		Payload json.RawMessage   `json:"payload"`
		Images  []rolloutImageRef `json:"images"`
	}
	if err := json.Unmarshal(raw, &rl); err != nil {
		return nil, err
	}
	payload := rl.Payload
	if len(rl.Images) > 0 {
		payload = hydrateRolloutPayloadImages(codexDir, metaLine, payload, rl.Images)
	}
	var p struct {
		Content json.RawMessage `json:"content"`
		Output  json.RawMessage `json:"output"`
		Item    json.RawMessage `json:"item"`
	}
	if err := json.Unmarshal(payload, &p); err != nil {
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
	b.auth = rolloutAuthMeta{sessionID: base.ThreadID}
	defer func() {
		b.line, b.refPrefix, b.items, b.forkDepth, b.own, b.autoReview, b.auth = own.line, own.refPrefix, own.items, own.forkDepth, own.own, own.autoReview, own.auth
		b.tl.openTurnID = ""
		b.tl.Speed = ""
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

const maxForkDepth = 32

var (
	execCommand = regexp.MustCompile("\\bcmd[\"']?\\s*:\\s*(?:\"((?:[^\"\\\\]|\\\\.)*)\"|'((?:[^'\\\\]|\\\\.)*)'|`((?:[^`\\\\]|\\\\.)*)`)")
	execTool    = regexp.MustCompile(`\btools\.(\w+)`)
	jsEscapes   = strings.NewReplacer(`\\`, `\`, `\n`, "\n", `\t`, "\t", `\"`, `"`, `\'`, "'", "\\`", "`", `\$`, "$")
)

func scriptCommand(script string) string {
	m := execCommand.FindStringSubmatch(script)
	if m == nil {
		return ""
	}
	return jsEscapes.Replace(m[1] + m[2] + m[3])
}

func scriptTool(script string) string {
	if m := execTool.FindStringSubmatch(script); m != nil {
		return m[1]
	}
	return ""
}
