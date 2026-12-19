package transcript

import (
	"bytes"
	"encoding/json"
)

// Message 是 assistant、user 事件里（和会话记录里）的一条消息。
type Message struct {
	ID string `json:"id"`
	// Model 是回答用的模型（assistant 才有）
	Model   string  `json:"model"`
	Content Content `json:"content"`
}

// Content 是消息或工具结果的内容。Claude Code 有时写成一个字符串，有时写成若干块。
type Content struct {
	Text   string  // 写成字符串时
	Blocks []Block // 写成若干块时；不是对象、没有 type 的块丢掉
}

// UnmarshalJSON 认字符串、数组和单个块对象，别的（null、数字）当作没有内容。一块解不出来只丢这一块，不连累整条消息。
func (c *Content) UnmarshalJSON(data []byte) error {
	*c = Content{}
	trimmed := bytes.TrimSpace(data)
	switch {
	case bytes.HasPrefix(trimmed, []byte(`"`)):
		return json.Unmarshal(trimmed, &c.Text)
	case bytes.HasPrefix(trimmed, []byte(`[`)):
		var raw []json.RawMessage
		if err := json.Unmarshal(trimmed, &raw); err != nil {
			return err
		}
		for _, r := range raw {
			var b Block
			if json.Unmarshal(r, &b) == nil && b.Type != "" {
				c.Blocks = append(c.Blocks, b)
			}
		}
	case bytes.HasPrefix(trimmed, []byte(`{`)):
		var b Block
		if json.Unmarshal(trimmed, &b) == nil && b.Type != "" {
			c.Blocks = []Block{b}
		}
	}
	return nil
}

// Flatten 是内容的文字：字符串本身，或各块的文字/引用名用换行连起来。
func (c Content) Flatten() string {
	if c.Blocks == nil {
		return c.Text
	}
	var buf bytes.Buffer
	n := 0
	appendLine := func(s string) {
		if n > 0 {
			buf.WriteByte('\n')
		}
		buf.WriteString(s)
		n++
	}
	for _, b := range c.Blocks {
		switch {
		case b.Type == "text":
			appendLine(b.Text)
		case b.Type == "tool_reference":
			if b.ToolName != "" {
				appendLine(b.ToolName)
			}
		case b.Text != "":
			appendLine(b.Text)
		case b.Title != "" && b.URL != "":
			appendLine(b.Title + " (" + b.URL + ")")
		case b.Title != "":
			appendLine(b.Title)
		case b.URL != "":
			appendLine(b.URL)
		case b.ErrorCode != "":
			appendLine(b.ErrorCode)
		}
	}
	return buf.String()
}

// Block 是内容里的一块：text、thinking、tool_use、tool_result、image 等，各类型只用到自己那几项。
type Block struct {
	Type      string          `json:"type"`
	Text      string          `json:"text"`
	Thinking  string          `json:"thinking"`
	Fold      bool            `json:"fold,omitempty"` // 桥接器的折叠标记。缺省时思考也留在工作组里
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Input     json.RawMessage `json:"input"`
	Clipped   bool            `json:"clipped"` // tool_use：核心读历史时截断过参数里的长字符串
	ToolUseID string          `json:"tool_use_id"`
	ToolName  string          `json:"tool_name"`
	Title     string          `json:"title"`
	URL       string          `json:"url"`
	ErrorCode string          `json:"error_code"`
	IsError   bool            `json:"is_error"`
	Content   Content         `json:"content"`
	Source    struct {
		Data string `json:"data"`
	} `json:"source"`
	// Ref 是会话记录里图片的位置：核心读历史时把图片的数据换成它，界面要看时再去取
	Ref string `json:"ref"`
}

func (b Block) input() json.RawMessage {
	if bytes.HasPrefix(bytes.TrimSpace(b.Input), []byte("{")) {
		return b.Input
	}
	return nil
}

// StreamEvent 是 stream_event 里的那个事件（Messages API 的流式事件）。
type StreamEvent struct {
	Type         string   `json:"type"`
	Message      *Message `json:"message"`       // message_start
	Index        *int     `json:"index"`         // content_block_*
	ContentBlock *Block   `json:"content_block"` // content_block_start
	Delta        *struct {
		Type     string `json:"type"`
		Text     string `json:"text"`
		Thinking string `json:"thinking"`
	} `json:"delta"` // content_block_delta
}

// ToolUseResultFile 是 Claude Code Read 工具在 tool_use_result.file 里给的文件行号统计（截断前提取）。
type ToolUseResultFile struct {
	FilePath   string `json:"filePath,omitempty"`
	NumLines   int    `json:"numLines,omitempty"`
	StartLine  int    `json:"startLine,omitempty"`
	TotalLines int    `json:"totalLines,omitempty"`
}

// ToolUseResult 是 user 事件上的 tool_use_result 里归约要用的部分：改文件的工具在这里给出结构化的改动，
// 文件工具（Read/Grep/Glob）给出截断前的富计数。Claude Code 在工具出错时把它写成一个字符串，那时什么也没有。
type ToolUseResult struct {
	Type            string             `json:"type"`
	StructuredPatch []json.RawMessage  `json:"structuredPatch"` // 一段一项，解不出的段跳过
	AgentID         string             `json:"agentId"`         // 这次调用起的子代理（Agent 一类的工具、在子代理里跑的技能）
	ExitCode        *int               `json:"exitCode,omitempty"`
	File            *ToolUseResultFile `json:"file,omitempty"`
	Mode            string             `json:"mode,omitempty"`
	NumFiles        int                `json:"numFiles,omitempty"`
	NumLines        int                `json:"numLines,omitempty"`
	NumMatches      int                `json:"numMatches,omitempty"`
	Filenames       []string           `json:"filenames,omitempty"`
	Truncated       bool               `json:"truncated,omitempty"`
	AppliedLimit    int                `json:"appliedLimit,omitempty"`
}

// UnmarshalJSON 只认对象，别的当作没有。
func (r *ToolUseResult) UnmarshalJSON(data []byte) error {
	*r = ToolUseResult{}
	if !bytes.HasPrefix(data, []byte("{")) {
		return nil
	}
	type plain ToolUseResult
	if json.Unmarshal(data, (*plain)(r)) != nil {
		*r = ToolUseResult{}
	}
	return nil
}

type patchHunk struct {
	OldStart *int     `json:"oldStart"`
	NewStart *int     `json:"newStart"`
	Lines    []string `json:"lines"`
}
