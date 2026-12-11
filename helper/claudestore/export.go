package claudestore

import (
	"encoding/json"
	"strings"
	"unicode/utf8"

	"github.com/dzshzx/Zeta/helper/harnessdef"
	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/dzshzx/Zeta/helper/locales"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

// ExportBlock 是会话导出里的一块。工具调用的结果在后面几行，先记下调用，最后一起写。
type ExportBlock struct {
	Kind   string // user、peer、notice、text、thinking、tool
	Text   string
	Notice locales.Msg
	Images int
	ToolID any
	Name   string
	Detail string
}

type exportReader struct {
	blocks  []ExportBlock
	owners  []string
	results map[string]fsutil.Obj
	row     string
}

func (r *exportReader) add(b ExportBlock) {
	r.blocks = append(r.blocks, b)
	r.owners = append(r.owners, r.row)
}

// ExportBlocks 是 Claude Code 的会话记录 path 导出要的块和各工具调用的结果。
func ExportBlocks(path string) ([]ExportBlock, map[string]fsutil.Obj, error) {
	f, err := fsutil.OpenFile(path)
	if err != nil {
		return nil, nil, err
	}
	defer f.Close()
	r := &exportReader{results: map[string]fsutil.Obj{}}
	lr := fsutil.NewLineReader(f)
	for line, ok := lr.Next(); ok; line, ok = lr.Next() {
		if !fsutil.HasAny(line, `"type":"user"`, `"type":"assistant"`, `"local_command"`, `"queued_command"`, `"compact_boundary"`, `"rewound":true`) {
			continue
		}
		if cut, leaf, hasLeaf, ok := RewindCut(line); ok {
			keep := CutAt(r.owners, cut, leaf, hasLeaf)
			r.blocks, r.owners = r.blocks[:keep], r.owners[:keep]
			continue
		}
		if o, ok := fsutil.ParseObject(line); ok {
			r.row = fsutil.AsString(o["uuid"])
			r.record(o, line)
		}
	}
	return r.blocks, r.results, lr.Err
}

func (r *exportReader) record(o fsutil.Obj, line []byte) {
	if fsutil.Truthy(o["isSidechain"]) {
		return
	}
	kind := o["type"]
	content := fsutil.AsObj(o["message"])["content"]
	switch {
	case kind == "system":
		switch o["subtype"] {
		case "compact_boundary":
			r.add(ExportBlock{Kind: "notice", Notice: locales.M("noticeCompacted")})
		case "local_command":
			if text := CommandOutput(fsutil.AsString(o["content"])); text != "" {
				r.add(ExportBlock{Kind: "text", Text: text})
			}
		}
	case kind == "user" && HasToolResult(content):
		for _, b := range fsutil.AsList(content) {
			if m, ok := b.(fsutil.Obj); ok && m["type"] == "tool_result" {
				r.results[fsutil.ValueKey(m["tool_use_id"])] = m
			}
		}
	case kind == "user" && !fsutil.Truthy(o["isMeta"]) && !fsutil.Truthy(o["isCompactSummary"]):
		r.user(content, line)
	case kind == "attachment":
		if name, body, ok := PeerMessage(fsutil.AsObj(o["attachment"])); ok {
			if !fsutil.Truthy(o["isSidechain"]) && body != "" {
				r.add(ExportBlock{Kind: "peer", Name: name, Text: body})
			}
			return
		}
		if _, text := SpokenText(o, ""); text != "" {
			r.add(ExportBlock{Kind: "user", Text: text, Images: ImageCount(fsutil.AsObj(o["attachment"])["prompt"])})
		}
	case kind == "assistant":
		r.assistant(fsutil.AsList(content), line)
	}
}

func (r *exportReader) user(content any, line []byte) {
	if out := BashOutputExport(ShellText(content)); out != "" {
		r.add(ExportBlock{Kind: "text", Text: out})
		return
	}
	raw := UserText(content)
	if meta, body, ok := sessionproto.ParseZetaPeerEnvelope(raw); ok && body != "" {
		r.add(ExportBlock{Kind: "peer", Name: meta.Name, Text: body})
		return
	}
	if raw == "" && fsutil.Has(line, `"[Request interrupted`) {
		r.add(ExportBlock{Kind: "notice", Notice: locales.M("noticeStopped")})
		return
	}
	if images := ImageCount(content); raw != "" || images > 0 {
		r.add(ExportBlock{Kind: "user", Text: raw, Images: images})
	}
}

func (r *exportReader) assistant(content []any, line []byte) {
	var inputs []json.RawMessage
	for index, b := range content {
		m, ok := b.(fsutil.Obj)
		if !ok {
			continue
		}
		kind := fsutil.AsString(m["type"])
		switch {
		case kind == "text" && strings.TrimSpace(fsutil.AsString(m["text"])) != "":
			r.add(ExportBlock{Kind: "text", Text: strings.TrimSpace(fsutil.AsString(m["text"]))})
		case kind == "thinking" && strings.TrimSpace(fsutil.AsString(m["thinking"])) != "":
			r.add(ExportBlock{Kind: "thinking", Text: strings.TrimSpace(fsutil.AsString(m["thinking"]))})
		case kind == "tool_use" || kind == "server_tool_use":
			if inputs == nil {
				inputs = rawInputs(line)
			}
			name := fsutil.AsString(m["name"])
			var raw json.RawMessage
			if index < len(inputs) {
				raw = inputs[index]
			}
			r.add(ExportBlock{Kind: "tool", ToolID: m["id"], Name: name, Detail: ToolDetail(name, m["input"], raw)})
		case fsutil.Truthy(m["tool_use_id"]) && strings.HasSuffix(kind, "_tool_result"):
			r.results[fsutil.ValueKey(m["tool_use_id"])] = fsutil.Obj{}
		}
	}
}

func rawInputs(line []byte) []json.RawMessage {
	if !utf8.Valid(line) {
		line = fsutil.FixUTF8(line)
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

// ToolDetail 是工具调用的一行摘要：工具表里认得的工具取 SummaryKeys，别的把参数写成一行 JSON。
func ToolDetail(name string, input any, raw json.RawMessage) string {
	data, ok := input.(fsutil.Obj)
	if !ok {
		return ""
	}
	t, _ := harnessdef.ToolNamed(name)
	for _, key := range t.SummaryKeys() {
		if v := data[key]; fsutil.Truthy(v) {
			text := strings.TrimSpace(fsutil.PlainText(v))
			first, _, multi := strings.Cut(text, "\n")
			if multi {
				first += " …"
			}
			return fsutil.OneLine(first, 120)
		}
	}
	if len(data) == 0 {
		return ""
	}
	text, ok := fsutil.SpacedJSON(raw)
	if !ok {
		text, _ = fsutil.SpacedJSON([]byte(fsutil.CompactJSON(data)))
	}
	return fsutil.OneLine(text, 120)
}
