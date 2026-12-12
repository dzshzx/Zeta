package claudestore

import (
	"bytes"
	"io"
	"os"
	"sort"
	"strings"

	"github.com/dzshzx/Zeta/helper/conv"
	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/dzshzx/Zeta/helper/transcript"
)

// SubagentFound 是定位到的 Claude Code 子代理记录文件与元信息。
type SubagentFound struct {
	Path string
	Meta conv.SubagentMeta
}

// SubagentRead 是一次增量读取子代理记录的结果。
type SubagentRead struct {
	Data       []byte
	Offset     int64
	NextOffset int64
	Line       int64
	Full       bool
	Reset      bool
}

func subagentDirsWithProjects(projectsDir string, sessions, projects []string) []string {
	root := fsutil.RealPath(projectsDir) + "/"
	var dirs []string
	for _, session := range sessions {
		for _, project := range projects {
			p := fsutil.JoinPath(fsutil.JoinPath(fsutil.JoinPath(projectsDir, project), session), "subagents")
			if !fsutil.Lexists(p) {
				continue
			}
			if real := fsutil.RealPath(p); strings.HasPrefix(real, root) && fsutil.IsDirFollow(real) {
				dirs = append(dirs, real)
			}
		}
	}
	return dirs
}

// subagentDirs 是各会话放子代理记录的目录：subagents 本身，和它底下工作流每次运行的目录。
func subagentDirs(projectsDir string, sessions []string) []string {
	if len(sessions) == 0 {
		return nil
	}
	var dirs []string
	for _, dir := range subagentDirsWithProjects(projectsDir, sessions, fsutil.GlobNames(projectsDir, true, nil)) {
		dirs = append(dirs, agentRecordDirs(dir)...)
	}
	return dirs
}

func findSubagentFile(projectsDir, toolUse, hint string, sessions []string) (SubagentFound, bool, error) {
	dirs := subagentDirs(projectsDir, sessions)
	// 先在各目录里按文件名直接找：一个会话能有上百个子代理，逐个读 meta 太慢
	for _, dir := range dirs {
		if hint != "" && fsutil.IsSafePathSegment(hint) {
			p := fsutil.JoinPath(dir, "agent-"+hint+".jsonl")
			if strings.HasPrefix(fsutil.RealPath(p), dir+"/") && fsutil.IsRegularFollow(p) {
				meta := fsutil.ReadJSONObject(strings.TrimSuffix(p, ".jsonl") + ".meta.json")
				if id := meta["toolUseId"]; id == nil || id == toolUse || toolUse == "" || toolUse == hint {
					return SubagentFound{Path: p, Meta: BuildSubagentMeta(hint, meta)}, true, nil
				}
			}
		}
		if toolUse != "" && toolUse != hint && fsutil.IsSafePathSegment(toolUse) {
			p := fsutil.JoinPath(dir, "agent-"+toolUse+".jsonl")
			if strings.HasPrefix(fsutil.RealPath(p), dir+"/") && fsutil.IsRegularFollow(p) {
				meta := fsutil.ReadJSONObject(strings.TrimSuffix(p, ".jsonl") + ".meta.json")
				return SubagentFound{Path: p, Meta: BuildSubagentMeta(toolUse, meta)}, true, nil
			}
		}
	}
	for _, dir := range dirs {
		var (
			found SubagentFound
			ok    bool
		)
		err := EachSubagent(dir, func(a, p string, m fsutil.Obj) bool {
			if m["toolUseId"] != toolUse && (toolUse == "" || a != toolUse) {
				return true
			}
			found, ok = SubagentFound{Path: p, Meta: BuildSubagentMeta(a, m)}, true
			return false
		})
		if err != nil || ok {
			return found, ok, err
		}
	}
	return SubagentFound{}, false, nil
}

// EachSubagent 按 agent id 的次序把 subagents 目录 dir 里有 meta、也有记录文件的子代理交给 fn。
func EachSubagent(dir string, fn func(agent, path string, meta fsutil.Obj) bool) error {
	names, err := fsutil.ReadNames(dir)
	if err != nil {
		return err
	}
	sort.Strings(names)
	for _, name := range names {
		if !strings.HasPrefix(name, "agent-") || !strings.HasSuffix(name, ".meta.json") || len(name) < 16 {
			continue
		}
		meta := fsutil.ReadJSONObject(fsutil.JoinPath(dir, name))
		if len(meta) == 0 {
			continue
		}
		agent := name[len("agent-") : len(name)-len(".meta.json")]
		if p := fsutil.JoinPath(dir, "agent-"+agent+".jsonl"); fsutil.IsRegularFollow(p) && !fn(agent, p, meta) {
			return nil
		}
	}
	return nil
}

// BuildSubagentMeta 从 agent-<id>.meta.json 构造 SubagentMeta。
func BuildSubagentMeta(agent string, meta fsutil.Obj) conv.SubagentMeta {
	m := conv.SubagentMeta{
		AgentID:     agent,
		AgentType:   fsutil.AsString(meta["agentType"]),
		Description: fsutil.AsString(meta["description"]),
		Model:       fsutil.AsString(meta["model"]),
		Effort:      fsutil.AsString(meta["effort"]),
		Finished:    fsutil.Truthy(meta["finished"]),
		Stopped:     fsutil.Truthy(meta["stoppedByUser"]),
	}
	if shape, ok := meta["requestShape"].(string); ok {
		bg := shape == "background"
		m.Background = &bg
	}
	return m
}

// SubagentChunkEvents 把 Claude Code 子代理记录里读到的整行直接转成强类型事件，返回事件和读完后的行号。
func SubagentChunkEvents(data []byte, line int64) ([]conv.SubagentEvent, int64) {
	var events []conv.SubagentEvent
	needPrompt := line == 0
	for len(data) > 0 {
		i := bytes.IndexByte(data, '\n')
		raw := data[:i]
		data = data[i+1:]
		number := line
		line++
		if !fsutil.HasAny(raw, `"type":"user"`, `"type":"assistant"`, `"queued_command"`, `"compact_boundary"`) {
			continue
		}
		if o, ok := fsutil.ParseObject(raw); ok {
			if ev, ok := subagentEvent(o, number, needPrompt); ok {
				if ev.Prompt {
					needPrompt = false
				}
				events = append(events, ev)
			}
		}
	}
	return events, line
}

func subagentEvent(o fsutil.Obj, number int64, markPrompt bool) (conv.SubagentEvent, bool) {
	kind := o["type"]
	if kind == "system" {
		if o["subtype"] == "compact_boundary" {
			return conv.SubagentEvent{Type: "system"}, true
		}
		return conv.SubagentEvent{}, false
	}
	if kind == "attachment" {
		attachment := fsutil.AsObj(o["attachment"])
		if attachment["type"] != "queued_command" {
			return conv.SubagentEvent{}, false
		}
		if _, body, ok := AgentPeerMessage(attachment); ok {
			if body == "" {
				return conv.SubagentEvent{}, false
			}
			return conv.SubagentEvent{
				Type: "user",
				Message: transcript.Message{
					Content: transcript.Content{Blocks: []transcript.Block{{Type: "text", Text: fsutil.ClipText(body)}}},
				},
			}, true
		}
		return subagentUserEvent(attachment["prompt"], number, false)
	}
	if (kind != "user" && kind != "assistant") || fsutil.Truthy(o["isMeta"]) {
		return conv.SubagentEvent{}, false
	}
	message := fsutil.AsObj(o["message"])
	content := message["content"]
	if kind == "assistant" {
		blocks := assistantBlocks(content)
		if len(blocks) == 0 {
			return conv.SubagentEvent{}, false
		}
		ev := conv.SubagentEvent{
			Type: "assistant",
			Message: transcript.Message{
				ID:      fsutil.AsString(message["id"]),
				Content: transcript.Content{Blocks: blocks},
			},
		}
		if hasToolUseBlock(blocks) {
			ev.Timestamp = timestampMillis(o)
		}
		if model := fsutil.AsString(message["model"]); RealModel(model) {
			ev.Message.Model = model
			if effort := fsutil.AsString(o["effort"]); effort != "" {
				ev.Effort = effort
			}
		}
		return ev, true
	}
	if HasToolResult(content) {
		he := toolResultEvent(o, fsutil.AsList(content), int(number))
		ev := conv.SubagentEvent{
			Type:          he.Type,
			Timestamp:     he.Timestamp,
			ToolUseResult: he.ToolUseResult,
		}
		if he.Message != nil {
			ev.Message = *he.Message
		}
		return ev, true
	}
	if fsutil.Truthy(o["isCompactSummary"]) {
		return conv.SubagentEvent{}, false
	}
	return subagentUserEvent(content, number, markPrompt)
}

func subagentUserEvent(content any, number int64, markPrompt bool) (conv.SubagentEvent, bool) {
	text := workflowTaskText(UserText(content))
	blocks := imageRefs(content, int(number))
	blocks = append(blocks, documentRefs(content)...)
	if text != "" {
		blocks = append(blocks, transcript.Block{Type: "text", Text: fsutil.ClipText(text)})
	}
	if len(blocks) == 0 {
		return conv.SubagentEvent{}, false
	}
	return conv.SubagentEvent{
		Type:   "user",
		Prompt: markPrompt,
		Message: transcript.Message{
			Content: transcript.Content{Blocks: blocks},
		},
	}, true
}

// workflowTaskText 去掉工作流交给子代理的消息外面那层说明：第一行是 Claude Code 写给模型的（「[Workflow harness — …] …」），
// 正文从第二行起、每行缩进两格。转述用户原话的那条（user request）给用户看是多余的，整条去掉，返回空；别的消息原样返回。
func workflowTaskText(text string) string {
	head, body, ok := strings.Cut(text, "\n")
	if !ok || !strings.HasPrefix(head, "[Workflow harness — ") {
		return text
	}
	if strings.HasPrefix(head, "[Workflow harness — user request]") {
		return ""
	}
	lines := strings.Split(body, "\n")
	for i, l := range lines {
		lines[i] = strings.TrimPrefix(l, "  ")
	}
	return strings.Join(lines, "\n")
}

// ReadJSONLSubagentChunk 从普通 .jsonl 文件按字节偏移增量读取整行块。
func ReadJSONLSubagentChunk(path string, offset, line int64, chunk int) (SubagentRead, error) {
	f, err := fsutil.OpenFile(path)
	if err != nil {
		return SubagentRead{}, err
	}
	defer f.Close()
	r, err := ReadSubagentChunk(f, offset, line, chunk)
	if err != nil {
		return SubagentRead{}, err
	}
	r.NextOffset = r.Offset + int64(len(r.Data))
	return r, nil
}

// ReadSubagentChunk 从 offset（第 line 行）起读最多 chunk 字节，只交出写完了的整行，半行留给下次。
func ReadSubagentChunk(f *os.File, offset, line int64, chunk int) (SubagentRead, error) {
	if _, err := f.Seek(offset, io.SeekStart); err != nil {
		return SubagentRead{}, err
	}
	data, err := fsutil.ReadUpTo(f, chunk)
	if err != nil {
		return SubagentRead{}, err
	}
	r := SubagentRead{Offset: offset, Line: line, Full: len(data) == chunk}
	end := bytes.LastIndexByte(data, '\n') + 1
	if end > 0 || !r.Full {
		r.Data = data[:end]
		return r, nil
	}
	skip := int64(len(data))
	for {
		piece, err := fsutil.ReadUpTo(f, chunk)
		if err != nil {
			return SubagentRead{}, err
		}
		if len(piece) == 0 {
			return r, nil
		}
		if i := bytes.IndexByte(piece, '\n'); i >= 0 {
			r.Offset, r.Line = offset+skip+int64(i)+1, line+1
			return r, nil
		}
		skip += int64(len(piece))
	}
}
