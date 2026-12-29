package agystore

import (
	"bufio"
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/dzshzx/Zeta/helper/conv"
	"github.com/dzshzx/Zeta/helper/harnesscfg/agyparse"
	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/helper/transcript"
)

const (
	transcriptRelPath = ".system_generated/logs/transcript.jsonl"
	maxClipRunes      = 32000
)

// Dir 返回家目录 home 下的 agy 数据根目录 ~/.gemini/antigravity-cli。
func Dir(home string) string {
	return agyparse.Dir(home)
}

// ConfigDir 返回家目录 home 下 agy 的全局定制目录 ~/.gemini/config（规则、技能、MCP 配置等）。
func ConfigDir(home string) string {
	return agyparse.ConfigDir(home)
}

// MCPConfigPath 是 agy 用户级 MCP 配置 mcp_config.json 的路径。
func MCPConfigPath(home string) string {
	return agyparse.MCPConfigPath(home)
}

// SettingsPath 是 agy 用户设置文件 settings.json 的路径。
func SettingsPath(agyDir string) string {
	return filepath.Join(agyDir, "settings.json")
}

// TranscriptPath 是 agy 会话 id 的会话记录路径。
func TranscriptPath(agyDir, id string) string {
	return filepath.Join(agyDir, "brain", id, transcriptRelPath)
}

// ParseTranscriptPath 从任意 agy transcript.jsonl 路径还原 agy 根目录和会话 id。
func ParseTranscriptPath(p string) (agyDir, id string, ok bool) {
	clean := filepath.Clean(p)
	suffix := string(filepath.Separator) + filepath.FromSlash(transcriptRelPath)
	rest, has := strings.CutSuffix(clean, suffix)
	if !has {
		return "", "", false
	}
	id = filepath.Base(rest)
	brainDir := filepath.Dir(rest)
	if filepath.Base(brainDir) != "brain" || !IsSessionID(id) {
		return "", "", false
	}
	return filepath.Dir(brainDir), id, true
}

// SessionIDFromTranscript 从 transcript.jsonl 的路径还原会话 id；不是 agyDir 下的会话记录路径时 ok 为假。
func SessionIDFromTranscript(agyDir, p string) (string, bool) {
	dir, id, ok := ParseTranscriptPath(p)
	if !ok || filepath.Clean(dir) != filepath.Clean(agyDir) {
		return "", false
	}
	return id, true
}

// IsSessionID 判断 id 是否是合法的会话标识。
func IsSessionID(id string) bool { return fsutil.IsSessionID(id) }

func toolCallID(stepIndex, idx int, tc rawTool) string {
	return toolCallIDFor("", stepIndex, idx, tc)
}

func toolCallIDFor(sessionID string, stepIndex, idx int, tc rawTool) string {
	if tc.ID != "" {
		return tc.ID
	}
	if sessionID != "" {
		return fmt.Sprintf("agy-%s-%d-%d", sessionID, stepIndex, idx)
	}
	return fmt.Sprintf("agy-%d-%d", stepIndex, idx)
}

// genericOutput 返回 GENERIC 步骤的工具输出文本；agy 1.5.20+ 写在 content 字段，旧版本写在 output 字段。
func (st rawStep) genericOutput() string {
	return cmp.Or(st.Output, st.Content)
}

// rawStep 是 agy transcript.jsonl 里的一行。
type rawStep struct {
	StepIndex          int       `json:"step_index"`
	Source             string    `json:"source"`
	Type               string    `json:"type"`
	Status             string    `json:"status"`
	CreatedAt          string    `json:"created_at"`
	Model              string    `json:"model"`
	Effort             string    `json:"effort"`
	Thinking           string    `json:"thinking"`
	Content            string    `json:"content"`
	Output             string    `json:"output"`
	InputTokens        int64     `json:"input_tokens"`
	CacheReadTokens    int64     `json:"cache_read_tokens"`
	CacheWriteTokens   int64     `json:"cache_write_tokens"`
	CacheWrite5mTokens int64     `json:"cache_write_5m_tokens"`
	CacheWrite1hTokens int64     `json:"cache_write_1h_tokens"`
	OutputTokens       int64     `json:"output_tokens"`
	ThoughtTokens      int64     `json:"thought_tokens"`
	ToolCallID         string    `json:"tool_call_id"`
	ToolCalls          []rawTool `json:"tool_calls"`
	TruncatedFields    []string  `json:"truncated_fields"`
	// Media 是这一步结果带的媒体文件（工具读到的图片），文件在会话的 logs/media 目录里。
	Media []rawMedia `json:"media"`
}

type rawTool struct {
	ID   string         `json:"id"`
	Name string         `json:"name"`
	Args map[string]any `json:"args"`
}

func (tc *rawTool) UnmarshalJSON(data []byte) error {
	var wire struct {
		ID   string          `json:"id"`
		Name string          `json:"name"`
		Args json.RawMessage `json:"args"`
	}
	if err := json.Unmarshal(data, &wire); err != nil {
		return err
	}
	tc.ID, tc.Name, tc.Args = wire.ID, wire.Name, nil
	if trimmed := bytes.TrimSpace(wire.Args); len(trimmed) > 0 && !bytes.Equal(trimmed, []byte("null")) {
		args, ok := fsutil.ParseObject(trimmed)
		if !ok {
			return json.Unmarshal(trimmed, &tc.Args)
		}
		tc.Args = args
	}
	return nil
}

// Timeline 是从 agy transcript.jsonl 转出的 Zeta 强类型历史事件序列。
type Timeline struct {
	Events []conv.HistoryEvent
	Owners []string
	Model  string
	Effort string
	steps  []rawStep
}

// ExtractUserRequest 从 agy 的 USER_INPUT.content 里取出用户真正输入的话（剥掉 <USER_REQUEST> 与附加元数据块）。
func ExtractUserRequest(content string) string {
	const openTag = "<USER_REQUEST>"
	const closeTag = "</USER_REQUEST>"
	if start := strings.Index(content, openTag); start >= 0 {
		rest := content[start+len(openTag):]
		if end := strings.LastIndex(rest, closeTag); end >= 0 {
			return strings.TrimSpace(rest[:end])
		}
		return strings.TrimSpace(rest)
	}
	for _, marker := range []string{"\n<ADDITIONAL_METADATA>", "\n<USER_SETTINGS_CHANGE>", "<ADDITIONAL_METADATA>"} {
		if idx := strings.Index(content, marker); idx >= 0 {
			content = content[:idx]
		}
	}
	return strings.TrimSpace(content)
}

// ExtractWorkspaceFromContent 从 agy 注入的 <user_information> 段落里兜底提取工作目录（无 SQLite 元数据时用）。
func ExtractWorkspaceFromContent(content string) string {
	const marker = "Command Working Directory:"
	idx := strings.Index(content, marker)
	if idx < 0 {
		return ""
	}
	rest := content[idx+len(marker):]
	line, _, _ := strings.Cut(rest, "\n")
	dir := strings.TrimSpace(line)
	if strings.HasPrefix(dir, "/") {
		return dir
	}
	return ""
}

// DecodeToolArgs 把 agy transcript.jsonl 里双层序列化的参数值（如 "\"/tmp/a.txt\""、"100"）还原成真实 JSON 值。
func DecodeToolArgs(args map[string]any) map[string]any {
	if len(args) == 0 {
		return map[string]any{}
	}
	out := make(map[string]any, len(args))
	for k, v := range args {
		out[k] = decodeArgValue(v)
	}
	return out
}

func decodeArgValue(v any) any {
	s, ok := v.(string)
	if !ok || s == "" {
		return v
	}
	dec := json.NewDecoder(strings.NewReader(s))
	dec.UseNumber()
	var parsed any
	if err := dec.Decode(&parsed); err != nil {
		return s
	}
	var trailing any
	if dec.Decode(&trailing) != io.EOF {
		return s
	}
	return parsed
}

func isPlannerStepError(status string) bool {
	return status == "ERROR" || status == "INVALID"
}

// ReadAssistantText 流式扫描 transcript.jsonl，仅提取 PLANNER_RESPONSE 的正文文本并以空行拼接。
func ReadAssistantText(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	var parts []string
	br := bufio.NewReaderSize(f, 64*1024)
	for {
		line, readErr := br.ReadBytes('\n')
		if bytes.Contains(line, []byte(`"PLANNER_RESPONSE"`)) {
			var probe struct {
				Type    string `json:"type"`
				Status  string `json:"status"`
				Content string `json:"content"`
			}
			if json.Unmarshal(line, &probe) == nil && probe.Type == "PLANNER_RESPONSE" && !isPlannerStepError(probe.Status) {
				if txt := strings.TrimSpace(clipString(probe.Content)); txt != "" {
					parts = append(parts, txt)
				}
			}
		}
		if readErr != nil {
			if readErr == io.EOF {
				break
			}
			return "", readErr
		}
	}
	return strings.Join(parts, "\n\n"), nil
}

// ReadTimeline 读取 transcript.jsonl 并转成与 Zeta history 一致的事件流。
func ReadTimeline(path string) (*Timeline, error) {
	steps, err := readSteps(path)
	if err != nil {
		return nil, err
	}
	hydrateFullSteps(path, steps)
	tb := &timelineBuilder{
		tl:          &Timeline{steps: steps},
		imagesByIdx: map[int][]SavedImage{},
		curUserIdx:  -1,
	}
	var home, cwd string
	if agyDir, sid, ok := ParseTranscriptPath(path); ok {
		tb.agyDir = agyDir
		tb.sessionID = sid
		zmeta := ReadZetaMeta(agyDir, sid)
		tb.tl.Model = zmeta.Model
		tb.tl.Effort = zmeta.Effort
		home, cwd = resolveSessionContext(agyDir, sid, steps)
		for _, img := range ReadUserImages(agyDir, sid) {
			tb.imagesByIdx[img.Turn] = append(tb.imagesByIdx[img.Turn], img)
		}
	} else {
		home, cwd = resolveSessionContext("", "", steps)
	}
	tb.mcp = &mcpNameResolver{home: home, cwd: cwd}
	for _, st := range steps {
		tb.apply(st)
	}
	return tb.tl, nil
}

type timelineBuilder struct {
	agyDir          string
	sessionID       string
	dbTelemetry     *convDBTelemetry
	dbTelemetryDone bool
	mcp             *mcpNameResolver
	tl              *Timeline
	imagesByIdx     map[int][]SavedImage
	userTurn        int
	curUserIdx      int
	pendingCalls    callQueue
	hookSeen        map[string]bool
}

// FormatStepID 将 transcript.jsonl 的非负 step_index 格式化为 ACP messageId（"step-<N>"）。
func FormatStepID(index int) string {
	return "step-" + strconv.Itoa(index)
}

// ParseStepID 解析 ACP messageId（"step-<N>"）对应的非负 step_index。
func ParseStepID(id string) (int, bool) {
	rest, ok := strings.CutPrefix(id, "step-")
	if !ok {
		return 0, false
	}
	n, err := strconv.Atoi(rest)
	if err != nil || n < 0 {
		return 0, false
	}
	return n, true
}

func (tb *timelineBuilder) apply(st rawStep) {
	owner := FormatStepID(st.StepIndex)
	switch st.Type {
	case "SYSTEM_MESSAGE":
		h, ok := parseHookStep(st)
		if !ok {
			return
		}
		if tb.hookSeen == nil {
			tb.hookSeen = make(map[string]bool)
		}
		key := conv.HookContextKey(st.Content)
		if !tb.hookSeen[key] {
			tb.hookSeen[key] = true
			tb.tl.add(h, owner)
		}
	case "USER_INPUT":
		tb.applyUserInput(st, owner)
	case "PLANNER_RESPONSE":
		tb.applyPlanner(st, owner)
	case "GENERIC":
		tb.applyGeneric(st, owner)
	case "CHECKPOINT":
		tb.tl.add(conv.HistoryEvent{
			Type:    "system",
			Subtype: "usage_compact_boundary",
			Raw:     json.RawMessage(`{"type":"system","subtype":"usage_compact_boundary"}`),
		}, owner)
	}
}

func (tb *timelineBuilder) bumpForkAnchor(owner string) {
	if tb.curUserIdx >= 0 && tb.curUserIdx < len(tb.tl.Events) {
		tb.tl.Events[tb.curUserIdx].ForkAnchor = owner
	}
}

func (tb *timelineBuilder) applyUserInput(st rawStep, owner string) {
	tb.hookSeen = nil
	tb.pendingCalls = nil
	turn := tb.userTurn
	tb.userTurn++
	text := ExtractUserRequest(st.Content)
	// 优先用 agy 写入 USER_INPUT.media 的 .user_uploaded/ 图（覆盖终端原生发图且天然绑定本步），
	// 缺失时回退到 Zeta 自存的 .zeta_images/，避免 Zeta 自发图重复显示两份。
	imgRefs := userUploadedImageRefs(st.Media)
	if len(imgRefs) == 0 {
		for _, img := range tb.imagesByIdx[turn] {
			imgRefs = append(imgRefs, "agy:"+img.File)
		}
	}
	if text == "" && len(imgRefs) == 0 {
		return
	}
	tb.curUserIdx = len(tb.tl.Events)
	tb.tl.add(userEvent(text, imgRefs, owner), owner)
}

func (tb *timelineBuilder) plannerTelemetry(stepIndex int) (convDBStepTelemetry, bool) {
	if !tb.dbTelemetryDone {
		tb.dbTelemetryDone = true
		tb.dbTelemetry, _ = readConvDBTelemetry(tb.agyDir, tb.sessionID)
	}
	return tb.dbTelemetry.Step(stepIndex)
}

func (tb *timelineBuilder) applyPlanner(st rawStep, owner string) {
	dbStep, hasDB := tb.plannerTelemetry(st.StepIndex)
	if hasDB {
		st = mergeConvDBStep(st, dbStep)
	}
	worker := isInternalWorkerModel(st.Model)
	if worker {
		st.Effort = ""
		if tb.tl.Model != "" {
			st.Model = tb.tl.Model
		}
	}
	tb.pendingCalls.push(tb.sessionID, st)
	ev, ok := plannerEventFor(st, tb.sessionID, tb.mcp, dbStep, hasDB)
	if !ok {
		return
	}
	if !worker && realModelName(st.Model) {
		tb.tl.Model = st.Model
	}
	tb.tl.add(ev, owner)
	tb.bumpForkAnchor(owner)
}

func (tb *timelineBuilder) applyGeneric(st rawStep, owner string) {
	if call, ok := tb.pendingCalls.pop(st); ok {
		out, imgs := resolveGenericToolMedia(tb.agyDir, tb.sessionID, st.Media, st.genericOutput())
		tb.tl.add(genericToolResultEvent(call.id, st.Status, out, imgs, parseISOMillis(st.CreatedAt)), owner)
		tb.bumpForkAnchor(owner)
	}
}

// queuedCall 是 PLANNER_RESPONSE 发起、尚未等到 GENERIC 结果的工具调用。
type queuedCall struct {
	id        string
	stepIndex int
	idx       int
	tool      rawTool
}

// altID 是不带会话 id 的调用标识，与 agy acp 流里透传的标识一致。
func (c queuedCall) altID() string {
	return toolCallID(c.stepIndex, c.idx, c.tool)
}

type callQueue []queuedCall

func (q *callQueue) push(sessionID string, st rawStep) {
	for i, tc := range st.ToolCalls {
		*q = append(*q, queuedCall{id: toolCallIDFor(sessionID, st.StepIndex, i, tc), stepIndex: st.StepIndex, idx: i, tool: tc})
	}
}

// pop 取出 GENERIC 步骤 st 对应的调用：只认 source 为 MODEL 的结果，优先按 tool_call_id 匹配，匹配不到取最早的待配对调用。
func (q *callQueue) pop(st rawStep) (queuedCall, bool) {
	return q.popFromWindow(st, false)
}

// 截掉开头后，未知标识可能对应窗口外的调用，不能拿队首补位。
func (q *callQueue) popFromWindow(st rawStep, skippedPrefix bool) (queuedCall, bool) {
	list := *q
	if st.Source != "MODEL" || len(list) == 0 {
		return queuedCall{}, false
	}
	i := 0
	if st.ToolCallID != "" {
		if j := slices.IndexFunc(list, func(c queuedCall) bool { return c.id == st.ToolCallID }); j >= 0 {
			i = j
		} else if skippedPrefix {
			return queuedCall{}, false
		}
	}
	call := list[i]
	*q = slices.Delete(list, i, i+1)
	return call, true
}

func (t *Timeline) add(ev conv.HistoryEvent, owner string) {
	t.Events = append(t.Events, ev)
	t.Owners = append(t.Owners, owner)
}

// parseHookStep 认 SessionStart hook 注入的那一步（injectSteps 的 systemMessage），读成 hook_context，照它在记录里的位置显示。
// agy 1.5.21 实测：source 是 SYSTEM_SDK，内容是固定的开场白加「The following system message was injected by a SessionStart hook:\n<原文>」。
// 别的 hook 注入的、source 为 SYSTEM 的系统消息（后台任务的结果等）里引到这句话的都不收。
func parseHookStep(st rawStep) (conv.HistoryEvent, bool) {
	const hookPrefix = "injected by a SessionStart hook:\n"
	if st.Source != "SYSTEM_SDK" {
		return conv.HistoryEvent{}, false
	}
	idx := strings.Index(st.Content, hookPrefix)
	if idx < 0 {
		return conv.HistoryEvent{}, false
	}
	body := st.Content[idx+len(hookPrefix):]
	body = strings.TrimSuffix(strings.TrimSpace(body), "</SYSTEM_MESSAGE>")
	body = strings.TrimSpace(body)
	if body == "" {
		return conv.HistoryEvent{}, false
	}
	return conv.HistoryEvent{
		Type:      "system",
		Subtype:   "hook_context",
		HookEvent: "SessionStart",
		Text:      clipString(body),
	}, true
}

func userEvent(text string, imgRefs []string, owner string) conv.HistoryEvent {
	var peerMeta sessionproto.PeerMeta
	var rawEnvelope string
	if meta, body, ok := sessionproto.ParseZetaPeerEnvelope(text); ok {
		peerMeta = meta
		rawEnvelope = text
		text = body
	}
	blocks := make([]transcript.Block, 0, len(imgRefs)+1)
	for _, ref := range imgRefs {
		blocks = append(blocks, transcript.Block{Type: "image", Ref: ref})
	}
	if text != "" || rawEnvelope != "" {
		blocks = append(blocks, transcript.Block{Type: "text", Text: clipString(text)})
	}
	return conv.HistoryEvent{
		Type:            "user",
		UUID:            owner,
		TurnID:          owner,
		Peer:            peerMeta.Name,
		PeerSession:     peerMeta.Session,
		PeerHarness:     peerMeta.Harness,
		PeerMsgID:       peerMeta.MsgID,
		PeerIsZeta:      peerMeta.IsZeta,
		RawPeerEnvelope: rawEnvelope,
		Message: &transcript.Message{
			Content: transcript.Content{Blocks: blocks},
		},
	}
}

// unpackMCPArguments 把 call_mcp_tool 参数里二次序列化的 JSON 对象字符串 Arguments 还原成对象，
// 与实时桥（agybridge.normalizeInputObj）保持同一嵌套结构。
func unpackMCPArguments(m map[string]any) {
	argStr, ok := m["Arguments"].(string)
	if !ok {
		return
	}
	trimmed := bytes.TrimSpace([]byte(argStr))
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return
	}
	if argObj, ok := fsutil.ParseObject(trimmed); ok && argObj != nil {
		m["Arguments"] = argObj
	}
}

func plannerMessageFor(st rawStep, sessionID string, mcp *mcpNameResolver) (transcript.Message, int64) {
	var blocks []transcript.Block
	if !isPlannerStepError(st.Status) {
		if strings.TrimSpace(st.Thinking) != "" {
			blocks = append(blocks, transcript.Block{Type: "thinking", Thinking: clipString(st.Thinking), Fold: true})
		}
		if strings.TrimSpace(st.Content) != "" {
			blocks = append(blocks, transcript.Block{Type: "text", Text: clipString(st.Content)})
		}
	}
	for i, tc := range st.ToolCalls {
		callID := toolCallIDFor(sessionID, st.StepIndex, i, tc)
		decoded := DecodeToolArgs(tc.Args)
		if tc.Name == "call_mcp_tool" {
			unpackMCPArguments(decoded)
		}
		name := mcp.normalize(tc.Name, decoded)
		clipped, wasClipped := clipMap(decoded)
		blocks = append(blocks, transcript.Block{
			Type:    "tool_use",
			ID:      callID,
			Name:    name,
			Input:   fsutil.MarshalRaw(clipped),
			Clipped: wasClipped,
		})
	}
	var ts int64
	if len(st.ToolCalls) > 0 {
		ts = parseISOMillis(st.CreatedAt)
	}
	return transcript.Message{
		ID:      fmt.Sprintf("agy-msg-%d", st.StepIndex),
		Model:   st.Model,
		Content: transcript.Content{Blocks: blocks},
	}, ts
}

func plannerEventFor(st rawStep, sessionID string, mcp *mcpNameResolver, dbStep convDBStepTelemetry, hasDB bool) (conv.HistoryEvent, bool) {
	msg, ts := plannerMessageFor(st, sessionID, mcp)
	usage, outTok := stepUsage(st)
	if len(msg.Content.Blocks) == 0 && usage == nil {
		return conv.HistoryEvent{}, false
	}
	effort := ""
	if !isInternalWorkerModel(st.Model) && realModelName(st.Model) {
		effort = strings.TrimSpace(st.Effort)
	}
	ev := conv.HistoryEvent{
		Type:      "assistant",
		Timestamp: ts,
		Message:   &msg,
		Effort:    effort,
	}
	if msg.Model != "" || usage != nil {
		raw := map[string]any{
			"type": "assistant",
			"message": map[string]any{
				"id":    msg.ID,
				"model": msg.Model,
				"usage": usage,
			},
		}
		if effort != "" {
			raw["effort"] = effort
		}
		stepTS := parseISOMillis(st.CreatedAt)
		if stepTS <= 0 && hasDB && dbStep.CreatedAtMs > 0 {
			stepTS = dbStep.CreatedAtMs
		}
		if stepTS > 0 {
			raw["timestamp_ms"] = stepTS
		}
		if hasDB {
			timing := map[string]any{}
			if dbStep.TTFTMs > 0 {
				timing["ttft_ms"] = dbStep.TTFTMs
				timing["ttft_steps"] = 1
			}
			if dbStep.DurationMs >= 500 && outTok > 0 {
				timing["decode_ms"] = dbStep.DurationMs
				timing["decode_tokens"] = outTok
			}
			if len(timing) > 0 {
				raw["timing"] = timing
			}
		}
		ev.Raw = fsutil.MarshalRaw(raw)
	}
	return ev, true
}

func homeFromAgyDir(agyDir string) string {
	clean := filepath.Clean(agyDir)
	if filepath.Base(clean) == "antigravity-cli" {
		parent := filepath.Dir(clean)
		if filepath.Base(parent) == ".gemini" {
			return filepath.Dir(parent)
		}
	}
	return ""
}

func resolveSessionContext(agyDir, sessionID string, steps []rawStep) (home, cwd string) {
	home = homeFromAgyDir(agyDir)
	var metaCwd, dbCwd, stepCwd string
	if agyDir != "" && IsSessionID(sessionID) {
		zmeta := ReadZetaMeta(agyDir, sessionID)
		metaCwd = zmeta.Cwd
		if metaCwd == "" {
			rows := readDBRows(agyDir)
			if row, ok := rows[sessionID]; ok {
				dbCwd = firstWorkspacePath(row.WorkspaceURIs)
			}
			if dbCwd == "" && IsSessionID(zmeta.Parent) {
				if pm := ReadZetaMeta(agyDir, zmeta.Parent); pm.Cwd != "" {
					metaCwd = pm.Cwd
				} else if prow, ok := rows[zmeta.Parent]; ok {
					dbCwd = firstWorkspacePath(prow.WorkspaceURIs)
				}
			}
		}
	}
	if metaCwd == "" && dbCwd == "" {
		for _, st := range steps {
			if st.Type == "USER_INPUT" {
				if d := ExtractWorkspaceFromContent(st.Content); d != "" {
					stepCwd = d
					break
				}
			}
		}
	}
	return home, cmp.Or(metaCwd, dbCwd, stepCwd)
}

// NormalizeMCPToolNameFor 在家目录 home 和工作区 cwd 的有效 MCP 配置范围（用户级、启用插件、工作区插件）内，
// 把 agy 的 MCP 工具名规范化为 Zeta 统一格式（mcp__<server>__<tool>）：mcp_<服务器>_<工具> 按配置的服务器名切（mcpnames.go）；
// 对不上已知服务器名的，恰好分得出两段才切，否则原样留着。
func NormalizeMCPToolNameFor(name, home, cwd string) string {
	return (&mcpNameResolver{home: home, cwd: cwd}).normalizeMCP(name)
}

// NormalizeToolNameFor 结合工具参数（如 call_mcp_tool 的 ServerName/ToolName），按家目录 home 与工作区 cwd 解析生效的插件和工作区 MCP 服务器名并规范化工具名。
func NormalizeToolNameFor(name string, args map[string]any, home, cwd string) string {
	return (&mcpNameResolver{home: home, cwd: cwd}).normalize(name, args)
}

// NormalizeUsage 按 agy 口径整理原始用量字段：input 已扣掉缓存读取，output 已包含思考 token（为 0 时回退用 thought），负数归零。
func NormalizeUsage(input, output, cacheRead, cacheWrite, thought int64) (inTok, outTok, cRead, cWrite int64) {
	inTok = max(int64(0), input)
	cRead = max(int64(0), cacheRead)
	cWrite = max(int64(0), cacheWrite)
	outTok = max(int64(0), output)
	if outTok == 0 {
		outTok = max(int64(0), thought)
	}
	return inTok, outTok, cRead, cWrite
}

func rawStepCacheWrite(st rawStep) int64 {
	cw := max(int64(0), st.CacheWriteTokens)
	if cw == 0 {
		cw = max(int64(0), st.CacheWrite5mTokens) + max(int64(0), st.CacheWrite1hTokens)
	}
	return cw
}

func isAliasOrMissingModel(model string) bool {
	m := strings.ToLower(strings.TrimSpace(model))
	return m == "" || m == "auto" || strings.HasSuffix(m, "-default") || isInternalWorkerModel(model)
}

func mergeConvDBStep(st rawStep, dbStep convDBStepTelemetry) rawStep {
	if st.InputTokens <= 0 && dbStep.InputTokens > 0 {
		st.InputTokens = dbStep.InputTokens
	}
	if st.OutputTokens <= 0 && dbStep.OutputTokens > 0 {
		st.OutputTokens = dbStep.OutputTokens
	}
	if st.CacheReadTokens <= 0 && dbStep.CacheReadTokens > 0 {
		st.CacheReadTokens = dbStep.CacheReadTokens
	}
	if st.ThoughtTokens <= 0 && dbStep.ThinkingTokens > 0 {
		st.ThoughtTokens = dbStep.ThinkingTokens
	}
	if isAliasOrMissingModel(st.Model) && realModelName(dbStep.ResponseModel) && !isInternalWorkerModel(dbStep.ResponseModel) {
		st.Model = dbStep.ResponseModel
	}
	return st
}

func stepUsage(st rawStep) (map[string]any, int64) {
	inTok, outTok, cacheRead, cacheWrite := NormalizeUsage(st.InputTokens, st.OutputTokens, st.CacheReadTokens, rawStepCacheWrite(st), st.ThoughtTokens)
	thought := max(int64(0), st.ThoughtTokens)
	if inTok <= 0 && outTok <= 0 && cacheRead <= 0 && cacheWrite <= 0 && thought <= 0 {
		return nil, 0
	}
	out := map[string]any{
		"input_tokens":                inTok,
		"output_tokens":               outTok,
		"cache_read_input_tokens":     cacheRead,
		"cache_creation_input_tokens": cacheWrite,
	}
	if thought > 0 {
		out["thought_tokens"] = thought
	}
	return out, outTok
}

func genericToolResultMessage(callID, status, output string, images []string) transcript.Message {
	isErr := status == "ERROR" || status == "FAILED" || status == "CANCELED" || status == "INVALID"
	clipped := clipString(output)
	content := transcript.Content{Text: clipped}
	if len(images) > 0 {
		blocks := make([]transcript.Block, 0, len(images)+1)
		if strings.TrimSpace(clipped) != "" {
			blocks = append(blocks, transcript.Block{Type: "text", Text: clipped})
		}
		for _, ref := range images {
			blocks = append(blocks, transcript.Block{Type: "image", Ref: ref})
		}
		content = transcript.Content{Blocks: blocks}
	}
	return transcript.Message{
		Content: transcript.Content{
			Blocks: []transcript.Block{{
				Type:      "tool_result",
				ToolUseID: callID,
				IsError:   isErr,
				Content:   content,
			}},
		},
	}
}

// genericToolResultEvent 是一步工具结果：文字 output，加上 images 各位置上的图（写法同 history 给会话记录里图片的位置）。
func genericToolResultEvent(callID, status, output string, images []string, ts int64) conv.HistoryEvent {
	msg := genericToolResultMessage(callID, status, output, images)
	return conv.HistoryEvent{
		Type:      "user",
		Timestamp: ts,
		Message:   &msg,
	}
}

func readFullStepsFor(transcriptPath string, need map[int]bool, window int64) map[int]rawStep {
	if transcriptPath == "" || len(need) == 0 {
		return nil
	}
	fullPath := filepath.Join(filepath.Dir(transcriptPath), "transcript_full.jsonl")
	fullSteps, err := readSelectedFullSteps(fullPath, need, window)
	if err != nil {
		return nil
	}
	return fullSteps
}

func hydrateFullSteps(transcriptPath string, steps []rawStep) {
	if transcriptPath == "" {
		return
	}
	need := map[int]bool{}
	for _, st := range steps {
		if len(st.TruncatedFields) > 0 {
			need[st.StepIndex] = true
		}
	}
	fullSteps := readFullStepsFor(transcriptPath, need, 0)
	if len(fullSteps) == 0 {
		return
	}
	for i := range steps {
		if len(steps[i].TruncatedFields) > 0 {
			if full, ok := fullSteps[steps[i].StepIndex]; ok {
				steps[i] = mergeFullStep(steps[i], full)
			}
		}
	}
}

func mergeFullStep(st, full rawStep) rawStep {
	if full.Output != "" {
		st.Output = full.Output
	}
	if full.Content != "" {
		st.Content = full.Content
	}
	if full.Thinking != "" {
		st.Thinking = full.Thinking
	}
	if len(full.ToolCalls) > 0 {
		st.ToolCalls = full.ToolCalls
	}
	if len(st.Media) == 0 && len(full.Media) > 0 {
		st.Media = full.Media
	}
	st.TruncatedFields = nil
	return st
}

// CountUserInputs 返回 transcript.jsonl 中的 USER_INPUT 步骤数，与 applyUserInput 的 userTurn 计数一致。
func CountUserInputs(path string) int {
	steps, err := readSteps(path)
	if err != nil {
		return 0
	}
	n := 0
	for _, st := range steps {
		if st.Type == "USER_INPUT" {
			n++
		}
	}
	return n
}

func readSteps(path string) ([]rawStep, error) {
	steps, _, err := readStepsTail(path, 0)
	return steps, err
}

func readStepsWithStat(path string) (fsutil.FileStat, []rawStep, error) {
	f, st, err := fsutil.OpenRegularFile(path)
	if err != nil {
		return st, nil, err
	}
	defer f.Close()
	steps, err := decodeSteps(bufio.NewReaderSize(f, 64*1024))
	return st, steps, err
}

func openTail(path string, window int64) (f *os.File, br *bufio.Reader, skippedPrefix bool, err error) {
	f, err = os.Open(path)
	if err != nil {
		return nil, nil, false, err
	}
	var start int64
	if window > 0 {
		if fi, err := f.Stat(); err == nil && fi.Size() > window {
			start = fi.Size() - window
		}
	}
	if start > 0 {
		if _, err := f.Seek(start, io.SeekStart); err != nil {
			f.Close()
			return nil, nil, false, err
		}
	}
	br = bufio.NewReaderSize(f, 64*1024)
	if start > 0 {
		if _, err := br.ReadBytes('\n'); err != nil && err != io.EOF {
			f.Close()
			return nil, nil, false, err
		}
	}
	return f, br, start > 0, nil
}

func readStepsTail(path string, window int64) (steps []rawStep, skippedPrefix bool, err error) {
	f, br, skippedPrefix, err := openTail(path, window)
	if err != nil {
		return nil, false, err
	}
	defer f.Close()
	steps, err = decodeSteps(br)
	if err != nil {
		return nil, false, err
	}
	return steps, skippedPrefix, nil
}

func decodeSteps(br *bufio.Reader) ([]rawStep, error) {
	var steps []rawStep
	for {
		line, err := br.ReadBytes('\n')
		if len(bytes.TrimSpace(line)) > 0 {
			var st rawStep
			if json.Unmarshal(line, &st) == nil {
				steps = append(steps, st)
			}
		}
		if err != nil {
			if err == io.EOF {
				break
			}
			return nil, err
		}
	}
	return steps, nil
}

func readSelectedFullSteps(path string, need map[int]bool, window int64) (map[int]rawStep, error) {
	f, br, _, err := openTail(path, window)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	out := make(map[int]rawStep, len(need))
	for len(out) < len(need) {
		line, err := br.ReadBytes('\n')
		if len(bytes.TrimSpace(line)) > 0 {
			var probe struct {
				StepIndex int `json:"step_index"`
			}
			if json.Unmarshal(line, &probe) == nil && need[probe.StepIndex] {
				var st rawStep
				if json.Unmarshal(line, &st) == nil {
					out[st.StepIndex] = st
				}
			}
		}
		if err != nil {
			break
		}
	}
	return out, nil
}

func clipString(s string) string {
	if !utf8.ValidString(s) {
		s = strings.ToValidUTF8(s, "\uFFFD")
	}
	if utf8.RuneCountInString(s) <= maxClipRunes {
		return s
	}
	n := 0
	for i := range s {
		if n == maxClipRunes {
			return s[:i] + "\n…"
		}
		n++
	}
	return s
}

func clipMap(m map[string]any) (map[string]any, bool) {
	out := make(map[string]any, len(m))
	clipped := false
	for k, v := range m {
		cv, c := clipAny(v)
		out[k] = cv
		clipped = clipped || c
	}
	return out, clipped
}

func clipAny(v any) (any, bool) {
	switch x := v.(type) {
	case string:
		c := clipString(x)
		return c, c != x
	case map[string]any:
		return clipMap(x)
	case []any:
		out := make([]any, len(x))
		clipped := false
		for i, item := range x {
			cv, c := clipAny(item)
			out[i] = cv
			clipped = clipped || c
		}
		return out, clipped
	default:
		return v, false
	}
}

func realModelName(m string) bool {
	return m != "" && !strings.HasPrefix(m, "<")
}

// isInternalWorkerModel 识别 Orchestrator 执行阶段的内部 worker ID（如 gemini-flash-worker-agy），
// 避免它们在回放历史时覆盖会话的 Orchestrator 模型。
func isInternalWorkerModel(m string) bool {
	s := strings.ToLower(strings.TrimSpace(m))
	return strings.HasSuffix(s, "-worker-agy") || strings.HasPrefix(s, "model_placeholder_")
}

var agyTimeLayouts = []string{
	time.RFC3339Nano,
	"2006-01-02 15:04:05.999999999Z07:00",
}

func parseAgyTime(s string) (time.Time, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}, false
	}
	for _, layout := range agyTimeLayouts {
		if t, err := time.Parse(layout, s); err == nil {
			if t.Year() <= 1971 {
				return time.Time{}, false
			}
			return t, true
		}
	}
	return time.Time{}, false
}

func parseISOMillis(s string) int64 {
	if t, ok := parseAgyTime(s); ok {
		return t.UnixMilli()
	}
	return 0
}
