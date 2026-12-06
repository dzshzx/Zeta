package main

import (
	"cmp"
	"encoding/json"
	"strings"
	"unicode/utf8"

	"github.com/dzshzx/Zeta/helper/conv"
	"github.com/dzshzx/Zeta/helper/harnessdef"
	"github.com/dzshzx/Zeta/helper/locales"
	"github.com/dzshzx/Zeta/helper/transcript"
)

// 导出：照 Eta 的会话导出，标题，然后按顺序是用户和助手的话；工具调用只留一行摘要，思考过程折叠起来，图片只记张数。

// exportBlock 是导出里的一块。工具调用的结果在后面几行，先记下调用，最后一起写。
type exportBlock struct {
	kind   string // user、peer（另一个会话发来的，name 是发信会话）、notice、text、thinking、tool
	text   string
	notice locales.Msg // notice：核心自己写的那句，导出时按请求的语言出字
	images int
	toolID any
	name   string
	detail string
}

// exportSession 导出会话记录 path：标题和 Markdown。核心自己写的字用语言 lang（发起导出的客户端的语言）。
func exportSession(path, lang string) (markdown, title string, err error) {
	rec := openRecord(path)
	s, _, err := rec.summarize(nil)
	if err != nil {
		return "", "", err
	}
	title = s.title
	if title == "" && s.previewCode() != "" {
		title = locales.M("previewImage").In(lang)
	}
	if title == "" {
		title = runePrefix(s.preview, 40)
	}
	if title == "" {
		title = locales.M("exportUntitled").In(lang)
	}
	title = squash(title)
	blocks, results, err := rec.exportBlocks()
	if err != nil {
		return "", "", err
	}
	return renderExport(title, blocks, results, lang), title, nil
}

// exportReader 攒下导出要的块；results 是各工具调用的结果（按调用的 id）。
type exportReader struct {
	blocks  []exportBlock
	owners  []string // 每一块出自哪一行（uuid），遇到剪切记号时据此去掉被剪的部分
	results map[string]obj
	row     string
}

func (r *exportReader) add(b exportBlock) {
	r.blocks = append(r.blocks, b)
	r.owners = append(r.owners, r.row)
}

// exportClaudeBlocks 是 Claude Code 的会话记录 path 导出要的块和各工具调用的结果。
func exportClaudeBlocks(path string) ([]exportBlock, map[string]obj, error) {
	f, err := openFile(path)
	if err != nil {
		return nil, nil, err
	}
	defer f.Close()
	r := &exportReader{results: map[string]obj{}}
	lr := newLineReader(f)
	for line, ok := lr.next(); ok; line, ok = lr.next() {
		if !hasAny(line, `"type":"user"`, `"type":"assistant"`, `"local_command"`, `"queued_command"`, `"compact_boundary"`, `"rewound":true`) {
			continue
		}
		if cut, leaf, hasLeaf, ok := rewindCut(line); ok {
			keep := cutAt(r.owners, cut, leaf, hasLeaf)
			r.blocks, r.owners = r.blocks[:keep], r.owners[:keep]
			continue
		}
		if o, ok := parseObject(line); ok {
			r.row = asString(o["uuid"])
			r.record(o, line)
		}
	}
	return r.blocks, r.results, lr.err
}

// exportTimelineBlocks 将强类型 conv.HistoryEvent 列表直接转为导出块和工具结果映射（Agy / Codex 共用）。
func exportTimelineBlocks(events []conv.HistoryEvent) ([]exportBlock, map[string]obj) {
	r := &exportReader{results: map[string]obj{}}
	for _, ev := range events {
		r.row = ev.UUID
		r.historyEvent(ev)
	}
	return r.blocks, r.results
}

func (r *exportReader) historyEvent(ev conv.HistoryEvent) {
	switch ev.Type {
	case "system":
		if ev.Subtype == "compact_boundary" {
			r.add(exportBlock{kind: "notice", notice: locales.M("noticeCompacted")})
		}
	case "user":
		r.historyUser(ev)
	case "assistant":
		r.historyAssistant(ev)
	}
}

func (r *exportReader) historyUser(ev conv.HistoryEvent) {
	if ev.Message == nil {
		return
	}
	hasResult := false
	for _, b := range ev.Message.Content.Blocks {
		if b.Type == "tool_result" {
			hasResult = true
			r.results[b.ToolUseID] = obj{
				"is_error": b.IsError,
				"content":  b.Content.Flatten(),
			}
		}
	}
	if hasResult {
		return
	}
	if ev.Peer != "" {
		if body := strings.TrimSpace(ev.Message.Content.Flatten()); body != "" {
			r.add(exportBlock{kind: "peer", name: ev.Peer, text: body})
		}
		return
	}
	images := 0
	for _, b := range ev.Message.Content.Blocks {
		if b.Type == "image" {
			images++
		}
	}
	text := strings.TrimSpace(ev.Message.Content.Flatten())
	if text != "" || images > 0 {
		r.add(exportBlock{kind: "user", text: text, images: images})
	}
}

func (r *exportReader) historyAssistant(ev conv.HistoryEvent) {
	if ev.Message == nil {
		return
	}
	for _, b := range ev.Message.Content.Blocks {
		switch {
		case b.Type == "text" && strings.TrimSpace(b.Text) != "":
			r.add(exportBlock{kind: "text", text: strings.TrimSpace(b.Text)})
		case b.Type == "thinking" && strings.TrimSpace(b.Thinking) != "":
			r.add(exportBlock{kind: "thinking", text: strings.TrimSpace(b.Thinking)})
		case b.Type == "tool_use" || b.Type == "server_tool_use":
			r.add(exportBlock{kind: "tool", toolID: b.ID, name: b.Name, detail: toolDetailFromBlock(b)})
		case b.ToolUseID != "" && strings.HasSuffix(b.Type, "_tool_result"):
			r.results[b.ToolUseID] = obj{}
		}
	}
}

func toolDetailFromBlock(b transcript.Block) string {
	if len(b.Input) == 0 {
		return ""
	}
	var data obj
	if parsed, ok := parseObject(b.Input); ok {
		data = parsed
	}
	return toolDetail(b.Name, data, b.Input)
}

func (r *exportReader) record(o obj, line []byte) {
	if truthy(o["isSidechain"]) {
		return
	}
	kind := o["type"]
	content := asObj(o["message"])["content"]
	switch {
	case kind == "system":
		switch o["subtype"] {
		case "compact_boundary":
			r.add(exportBlock{kind: "notice", notice: locales.M("noticeCompacted")})
		case "local_command":
			if text := commandOutput(asString(o["content"])); text != "" {
				r.add(exportBlock{kind: "text", text: text})
			}
		}
	case kind == "user" && hasToolResult(content):
		for _, b := range asList(content) {
			if m, ok := b.(obj); ok && m["type"] == "tool_result" {
				r.results[valueKey(m["tool_use_id"])] = m
			}
		}
	case kind == "user" && !truthy(o["isMeta"]) && !truthy(o["isCompactSummary"]):
		r.user(content, line)
	case kind == "attachment":
		if name, body, ok := peerMessage(asObj(o["attachment"])); ok {
			if !truthy(o["isSidechain"]) && body != "" {
				r.add(exportBlock{kind: "peer", name: name, text: body})
			}
			return
		}
		if _, text := spokenText(o, ""); text != "" { // 另一个会话发来的在上面，这里没有核心加的字
			r.add(exportBlock{kind: "user", text: text, images: imageCount(asObj(o["attachment"])["prompt"])})
		}
	case kind == "assistant":
		r.assistant(asList(content), line)
	}
}

func (r *exportReader) user(content any, line []byte) {
	if out := bashOutputExport(shellText(content)); out != "" {
		r.add(exportBlock{kind: "text", text: out})
		return
	}
	raw := userText(content)
	if raw == "" && has(line, `"[Request interrupted`) {
		r.add(exportBlock{kind: "notice", notice: locales.M("noticeStopped")})
		return
	}
	if images := imageCount(content); raw != "" || images > 0 {
		r.add(exportBlock{kind: "user", text: raw, images: images})
	}
}

// bashOutputExport 把 ! 命令的输出行（<bash-stdout>/<bash-stderr>）整理成代码块；不是输出行或没有内容时返回空串。
func bashOutputExport(text string) string {
	if !strings.HasPrefix(text, "<bash-stdout>") && !strings.HasPrefix(text, "<bash-stderr>") {
		return ""
	}
	extract := func(tag string) string {
		_, after, ok := strings.Cut(text, "<"+tag+">")
		if !ok {
			return ""
		}
		before, _, _ := strings.Cut(after, "</"+tag+">")
		return strings.TrimSpace(ansiEscape.ReplaceAllString(before, ""))
	}
	var parts []string
	for _, tag := range []string{"bash-stdout", "bash-stderr"} {
		if s := extract(tag); s != "" {
			parts = append(parts, s)
		}
	}
	if code := extract("bash-exit-code"); code != "" && code != "0" {
		parts = append(parts, "exit code "+code)
	}
	if len(parts) == 0 {
		return ""
	}
	return "```\n" + strings.Join(parts, "\n") + "\n```"
}

func (r *exportReader) assistant(content []any, line []byte) {
	var inputs []json.RawMessage // 工具参数的原文（保留键序），要时才取
	for index, b := range content {
		m, ok := b.(obj)
		if !ok {
			continue
		}
		kind := asString(m["type"])
		switch {
		case kind == "text" && strings.TrimSpace(asString(m["text"])) != "":
			r.add(exportBlock{kind: "text", text: strings.TrimSpace(asString(m["text"]))})
		case kind == "thinking" && strings.TrimSpace(asString(m["thinking"])) != "":
			r.add(exportBlock{kind: "thinking", text: strings.TrimSpace(asString(m["thinking"]))})
		case kind == "tool_use" || kind == "server_tool_use":
			if inputs == nil {
				inputs = rawInputs(line)
			}
			name := asString(m["name"]) // 空的导出时写「工具」
			var raw json.RawMessage
			if index < len(inputs) {
				raw = inputs[index]
			}
			r.add(exportBlock{kind: "tool", toolID: m["id"], name: name, detail: toolDetail(asString(m["name"]), m["input"], raw)})
		case truthy(m["tool_use_id"]) && strings.HasSuffix(kind, "_tool_result"):
			r.results[valueKey(m["tool_use_id"])] = obj{} // 服务端工具（advisor、网页搜索）的结果跟在同一条消息里
		}
	}
}

// rawInputs 是一行回答里各块 input 参数的原文，下标同消息内容。
func rawInputs(line []byte) []json.RawMessage {
	if !utf8.Valid(line) {
		line = fixUTF8(line)
	}
	var top, message map[string]json.RawMessage
	var content []json.RawMessage
	if json.Unmarshal(line, &top) != nil || json.Unmarshal(top["message"], &message) != nil ||
		json.Unmarshal(message["content"], &content) != nil {
		return []json.RawMessage{}
	}
	inputs := make([]json.RawMessage, len(content))
	for i, c := range content {
		var block map[string]json.RawMessage
		if json.Unmarshal(c, &block) == nil {
			inputs[i] = block["input"]
		}
	}
	return inputs
}

// toolDetail 是工具调用的一行摘要，照 Eta 导出里的「参数」：两种工具的表里认得的工具取命令、路径、关键词之类
// （harnessdef.Tool 的 SummaryKeys，多行只取第一行），别的把参数写成一行 JSON。
func toolDetail(name string, input any, raw json.RawMessage) string {
	data, ok := input.(obj)
	if !ok {
		return ""
	}
	t, _ := harnessdef.ToolNamed(name)
	for _, key := range t.SummaryKeys() {
		if v := data[key]; truthy(v) {
			text := strings.TrimSpace(plainText(v))
			first, _, multi := strings.Cut(text, "\n")
			if multi {
				first += " …"
			}
			return oneLine(first, 120)
		}
	}
	if len(data) == 0 {
		return ""
	}
	text, ok := spacedJSON(raw)
	if !ok {
		text, _ = spacedJSON([]byte(compactJSON(data)))
	}
	return oneLine(text, 120)
}

func quoteBlock(lines []string) string {
	parts := strings.Split(strings.Join(lines, "\n\n"), "\n")
	for i, l := range parts {
		if l == "" {
			parts[i] = ">"
		} else {
			parts[i] = "> " + l
		}
	}
	return strings.Join(parts, "\n")
}

// renderExport 把块写成 Markdown；导出里核心自己写的字（标题、状态）用语言 lang。
func renderExport(title string, blocks []exportBlock, results map[string]obj, lang string) string {
	parts := []string{"# " + title}
	answering := false
	for _, b := range blocks {
		switch b.kind {
		case "user":
			parts = append(parts, renderUser(b, lang))
			answering = false
			continue
		case "peer":
			parts = append(parts, "## "+locales.M("exportPeer", "name", b.name).In(lang)+"\n\n"+b.text)
			answering = false
			continue
		case "notice":
			parts = append(parts, quoteBlock([]string{b.notice.In(lang)}))
			answering = false
			continue
		}
		// 一轮回答里的文字、思考和工具调用归在同一个“助手”标题下
		if !answering {
			parts = append(parts, "## "+locales.M("exportAssistant").In(lang))
			answering = true
		}
		switch b.kind {
		case "text":
			parts = append(parts, b.text)
		case "thinking":
			parts = append(parts, "<details>\n<summary>"+locales.M("exportThinking").In(lang)+"</summary>\n\n"+b.text+"\n\n</details>")
		default:
			parts = append(parts, renderTool(b, results, lang))
		}
	}
	return strings.Join(parts, "\n\n") + "\n"
}

func renderUser(b exportBlock, lang string) string {
	var files, body []string
	for _, l := range strings.Split(b.text, "\n") {
		if p, ok := attachedPath(l); ok {
			files = append(files, p)
		} else {
			body = append(body, l)
		}
	}
	block := "## " + locales.M("exportUser").In(lang)
	if text := strings.TrimSpace(strings.Join(body, "\n")); text != "" {
		block += "\n\n" + text
	}
	for _, name := range files {
		block += "\n\n- " + name
	}
	if b.images > 0 {
		// 图片本体太大，只记张数
		block += "\n\n_" + locales.M("exportImages", "count", b.images).In(lang) + "_"
	}
	return block
}

func renderTool(b exportBlock, results map[string]obj, lang string) string {
	result, known := results[valueKey(b.toolID)]
	status := locales.M("exportToolUnknown")
	switch {
	case known && truthy(result["is_error"]):
		status = locales.M("exportToolFailed")
	case known:
		status = locales.M("exportToolDone")
	}
	name := cmp.Or(b.name, locales.M("exportToolNameless").In(lang))
	lines := []string{locales.M("exportTool", "name", name, "status", status).In(lang)}
	if b.detail != "" {
		lines = append(lines, locales.M("exportToolInput", "detail", b.detail).In(lang))
	}
	if known && truthy(result["is_error"]) {
		if text := errorText(result["content"]); squash(text) != "" {
			lines = append(lines, locales.M("exportToolResult", "detail", oneLine(ansiEscape.ReplaceAllString(text, ""), 120)).In(lang))
		}
	}
	return quoteBlock(lines)
}

// errorText 是出错的工具结果的文字：内容是块数组时把文字块用空格连起来。
func errorText(content any) string {
	list, ok := content.([]any)
	if !ok {
		if !truthy(content) {
			return ""
		}
		return plainText(content)
	}
	var parts []string
	for _, b := range list {
		if m, ok := b.(obj); ok && m["type"] == "text" {
			parts = append(parts, asString(m["text"]))
		}
	}
	return strings.Join(parts, " ")
}
