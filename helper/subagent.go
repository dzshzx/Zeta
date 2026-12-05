package main

import (
	"bytes"
	"io"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/dzshzx/Zeta/helper/agystore"
	"github.com/dzshzx/Zeta/helper/conv"
)

// 子代理
//
// Claude Code 把每个子代理的记录写在 <项目>/<会话 id>/subagents/agent-<id>.jsonl，旁边的 agent-<id>.meta.json 记着
// 发起它的 Agent 调用（toolUseId）、类型、说明、模型，做完时加 finished，被停时加 stoppedByUser（2.1.328，ClaudeSubagentContractTest 固定）。

const subagentChunk = 4 * 1024 * 1024 // 一次最多读这么多字节，余下的下次接着读

// subagentDirs 是这些会话的 subagents 目录（真实路径在 ~/.claude/projects 里的）。
func (e *env) subagentDirs(sessions []string) []string {
	root := realPath(e.root) + "/"
	var dirs []string
	for _, session := range sessions {
		for _, project := range globNames(e.root, true, nil) {
			p := joinPath(joinPath(joinPath(e.root, project), session), "subagents")
			if !lexists(p) {
				continue
			}
			if real := realPath(p); strings.HasPrefix(real, root) && isDirFollow(real) {
				dirs = append(dirs, real)
			}
		}
	}
	return dirs
}

// findSubagent 找发起子代理的 Agent 调用 toolUse 对应的记录，返回 agent id、记录文件、meta。
// hint 是已经知道的 agent id，有它就不用逐个翻 meta。
func (e *env) findSubagent(toolUse, hint string, sessions []string) (agent, path string, meta obj, found bool, err error) {
	for _, dir := range e.subagentDirs(sessions) {
		if hint != "" && !strings.ContainsAny(hint, "/\\") && hint != "." && hint != ".." {
			p := joinPath(dir, "agent-"+hint+".jsonl")
			if strings.HasPrefix(realPath(p), dir+"/") && isRegularFollow(p) {
				meta := readJSONObject(strings.TrimSuffix(p, ".jsonl") + ".meta.json")
				if id := meta["toolUseId"]; id == nil || id == toolUse {
					return hint, p, orObj(meta), true, nil
				}
			}
		}
		err := eachSubagent(dir, func(a, p string, m obj) bool {
			if m["toolUseId"] != toolUse {
				return true
			}
			agent, path, meta, found = a, p, m, true
			return false
		})
		if err != nil || found {
			return agent, path, meta, found, err
		}
	}
	if f, ok := agystore.FindSubagent(e.agy, toolUse, hint, sessions); ok {
		return f.AgentID, f.Path, f.Meta, true, nil
	}
	return "", "", nil, false, nil
}

// eachSubagent 按 agent id 的次序把 subagents 目录 dir 里有 meta、也有记录文件的子代理交给 fn（agent id、记录文件、meta），
// fn 返回 false 时停下。
func eachSubagent(dir string, fn func(agent, path string, meta obj) bool) error {
	names, err := readNames(dir)
	if err != nil {
		return err
	}
	sort.Strings(names)
	for _, name := range names {
		if !strings.HasPrefix(name, "agent-") || !strings.HasSuffix(name, ".meta.json") || len(name) < 16 {
			continue
		}
		meta := readJSONObject(joinPath(dir, name))
		if len(meta) == 0 {
			continue
		}
		agent := name[len("agent-") : len(name)-len(".meta.json")]
		if p := joinPath(dir, "agent-"+agent+".jsonl"); isRegularFollow(p) && !fn(agent, p, meta) {
			return nil
		}
	}
	return nil
}

func orObj(m obj) obj {
	if m == nil {
		return obj{}
	}
	return m
}

// subagentEvent 把子代理记录里的一行转成和 history 一样格式的事件；不显示的行是 nil。number 是行号（图片的位置要用）。
func subagentEvent(o obj, number int64, markPrompt bool) obj {
	kind := o["type"]
	if kind == "system" {
		if o["subtype"] == "compact_boundary" {
			meta := asObj(o["compactMetadata"])
			return obj{
				"type":    "system",
				"subtype": "compact_boundary",
				"compact_metadata": obj{
					"trigger":     meta["trigger"],
					"pre_tokens":  meta["preTokens"],
					"post_tokens": meta["postTokens"],
				},
			}
		}
		return nil
	}
	if kind == "attachment" {
		attachment := asObj(o["attachment"])
		if attachment["type"] != "queued_command" {
			return nil
		}
		if name, body, ok := peerMessage(attachment); ok {
			if body == "" {
				return nil
			}
			return obj{"type": "user", "peer": name, "message": obj{"content": []any{obj{"type": "text", "text": clipText(body)}}}}
		}
		return subagentUserEvent(attachment["prompt"], number, false)
	}
	if (kind != "user" && kind != "assistant") || truthy(o["isMeta"]) {
		return nil
	}
	message := asObj(o["message"])
	content := message["content"]
	if kind == "assistant" {
		blocks := assistantBlocks(content)
		if len(blocks) == 0 {
			return nil
		}
		m := obj{"id": message["id"], "content": blocks}
		e := obj{"type": "assistant", "message": m}
		if hasToolUse(blocks) {
			copyTimestamp(e, o)
		}
		// 这次回答实际用的模型和思考强度，写法同主记录（meta 里的是派它时指定的，可能是 sonnet 这样的别名，或者没有）
		if model := asString(message["model"]); realModel(model) {
			m["model"] = model
			if effort := asString(o["effort"]); effort != "" {
				e["effort"] = effort
			}
		}
		return e
	}
	if hasToolResult(content) {
		return toolResultEvent(o, asList(content), int(number))
	}
	if truthy(o["isCompactSummary"]) {
		return nil
	}
	// 交给它的指令（首条用户消息），以及之后续派给它的消息
	return subagentUserEvent(content, number, markPrompt)
}

func subagentUserEvent(content any, number int64, markPrompt bool) obj {
	text := userText(content)
	blocks := imageRefs(content, int(number))
	blocks = append(blocks, documentRefs(content)...)
	if text != "" {
		blocks = append(blocks, obj{"type": "text", "text": clipText(text)})
	}
	if len(blocks) == 0 {
		return nil
	}
	e := obj{"type": "user", "message": obj{"content": blocks}}
	if markPrompt {
		e["prompt"] = true
	}
	return e
}

// subagentRead 是一次增量读的结果：读到的整行、读完后的位置，读满了没有。
type subagentRead struct {
	data         []byte // 只含写完了的整行
	offset, line int64
	full         bool
}

// readSubagentChunk 从 offset（第 line 行）起读最多 chunk 字节，只交出写完了的整行，半行留给下次。
// 一行比一次能读的还长（大块工具结果）时跳过这一行，下次从它后面接着读；这一行还没写完就原地不动。
func readSubagentChunk(f *os.File, offset, line int64, chunk int) (subagentRead, error) {
	if _, err := f.Seek(offset, io.SeekStart); err != nil {
		return subagentRead{}, err
	}
	data, err := readUpTo(f, chunk)
	if err != nil {
		return subagentRead{}, err
	}
	r := subagentRead{offset: offset, line: line, full: len(data) == chunk}
	end := bytes.LastIndexByte(data, '\n') + 1
	if end > 0 || !r.full {
		r.data = data[:end]
		return r, nil
	}
	skip := int64(len(data))
	for {
		piece, err := readUpTo(f, chunk)
		if err != nil {
			return subagentRead{}, err
		}
		if len(piece) == 0 {
			return r, nil // 这一行还没写完
		}
		if i := bytes.IndexByte(piece, '\n'); i >= 0 {
			r.offset, r.line = offset+skip+int64(i)+1, line+1
			return r, nil
		}
		skip += int64(len(piece))
	}
}

// readUpTo 读满 n 字节，到文件末尾为止。
func readUpTo(f *os.File, n int) ([]byte, error) {
	buf := make([]byte, n)
	got, err := io.ReadFull(f, buf)
	if err == io.EOF || err == io.ErrUnexpectedEOF {
		err = nil
	}
	return buf[:got], err
}

// readSubagent 是子代理查看页的一次增量读：找不到记录时 Missing 为 true；否则返回元数据、读到的位置与强类型事件。
func readSubagent(e *env, req conv.SubagentRequest, chunk int) (conv.SubagentResult, error) {
	if req.Offset < 0 || req.Line < 0 || req.ToolUse == "" || len(req.Sessions) == 0 || !allOf(req.Sessions, isSessionID) {
		return conv.SubagentResult{}, errReadArgs
	}
	agent, path, meta, found, err := e.findSubagent(req.ToolUse, req.AgentID, req.Sessions)
	if err != nil {
		return conv.SubagentResult{}, err
	}
	if !found {
		return conv.SubagentResult{Missing: true}, nil
	}
	fi, err := os.Stat(path)
	if err != nil {
		return conv.SubagentResult{}, err
	}
	offset, line := req.Offset, req.Line
	reset := offset > fi.Size() // 记录只追加，变短了就是换了文件：从头读
	if reset {
		offset, line = 0, 0
	}
	f, err := openFile(path)
	if err != nil {
		return conv.SubagentResult{}, err
	}
	read, err := readSubagentChunk(f, offset, line, chunk)
	f.Close()
	if err != nil {
		return conv.SubagentResult{}, err
	}
	rawEvents, next := openRecord(path).subagentEvents(read.data, read.line)
	skipped := max(0, len(rawEvents)-maxEvents)
	events := make([]conv.SubagentEvent, 0, len(rawEvents)-skipped)
	for _, ev := range rawEvents[skipped:] {
		events = append(events, toSubagentEvent(ev))
	}
	return conv.SubagentResult{
		File:    path,
		Meta:    buildSubagentMeta(agent, meta),
		Offset:  read.offset + int64(len(read.data)),
		Line:    next,
		More:    read.full,
		Skipped: skipped,
		Reset:   reset,
		IdleMs:  idleMillis(path),
		Events:  events,
	}, nil
}

func buildSubagentMeta(agent string, meta obj) conv.SubagentMeta {
	m := conv.SubagentMeta{
		AgentID:     agent,
		AgentType:   asString(meta["agentType"]),
		Description: asString(meta["description"]),
		Model:       asString(meta["model"]),
		Effort:      asString(meta["effort"]),
		Finished:    truthy(meta["finished"]),
		Stopped:     truthy(meta["stoppedByUser"]),
	}
	if shape, ok := meta["requestShape"].(string); ok {
		bg := shape == "background"
		m.Background = &bg
	}
	return m
}

func toSubagentEvent(ev obj) conv.SubagentEvent {
	out := conv.SubagentEvent{
		Type:          asString(ev["type"]),
		Prompt:        truthy(ev["prompt"]),
		Effort:        asString(ev["effort"]),
		Timestamp:     toInt64(ev["timestamp"]),
		ToolUseResult: toToolUseResult(ev["tool_use_result"]),
	}
	if m, ok := ev["message"].(obj); ok {
		out.Message = *toMessage(m)
	}
	return out
}

// claudeSubagentEvents 把 Claude Code 子代理记录里读到的整行转成事件，返回事件和读完后的行号。
func claudeSubagentEvents(data []byte, line int64) ([]obj, int64) {
	var events []obj
	needPrompt := line == 0
	for len(data) > 0 {
		i := bytes.IndexByte(data, '\n')
		raw := data[:i]
		data = data[i+1:]
		number := line
		line++
		if !hasAny(raw, `"type":"user"`, `"type":"assistant"`, `"queued_command"`, `"compact_boundary"`) {
			continue
		}
		if o, ok := parseObject(raw); ok {
			if ev := subagentEvent(o, number, needPrompt); ev != nil {
				if truthy(ev["prompt"]) {
					needPrompt = false
				}
				events = append(events, ev)
			}
		}
	}
	return events, line
}

// idleMillis 是记录和 meta 多久都没动了。结局（meta 的 finished、输出流的 task_notification）可能先于最后几行写下，
// 界面据此判断收齐了没有（子代理等一个很久的回答时记录早就不动了，结束时 meta 才刚写）。
func idleMillis(path string) int64 {
	newest := 0.0
	for _, p := range []string{path, strings.TrimSuffix(path, ".jsonl") + ".meta.json"} {
		if fi, err := os.Stat(p); err == nil {
			newest = max(newest, mtimeOf(fi))
		}
	}
	now := float64(time.Now().UnixNano()) / 1e9
	return max(0, millis(now-newest))
}
