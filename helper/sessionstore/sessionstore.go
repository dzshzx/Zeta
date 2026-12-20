// Package sessionstore 提供与具体工具无关的会话存储中性类型与通用读取/导出辅助。
package sessionstore

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"strings"

	"github.com/dzshzx/Zeta/helper/harnessdef"
	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/dzshzx/Zeta/helper/locales"
)

// ImagePreview 是只发了图的那条消息在预览里的样子（源语言）。
var ImagePreview = locales.M("previewImage").String()

// LiteBytes：概要读记录的开头和结尾各最多这么多字节。
const LiteBytes = 64 * 1024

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

// ReplyMark 是记录前 Size 字节里最后一次回答完的时刻 At（毫秒，没有时是 0）。
// 会话列表的订阅拿上次读到的这个，文件只是变长了时只往回找到 Size 为止。
type ReplyMark struct {
	Size, At int64
}

// Summary 是会话记录的概要信息。
type Summary struct {
	ID          string
	File        string
	Cwd         any
	Title       string
	TitleCustom bool
	Preview     string
	Updated     int64
	Created     int64
	Replied     int64
}

// UsageBucket 按模型与速率档（"" 或 "fast"）分桶累计子代理用量，避免同一模型的普通与快速请求混算。
type UsageBucket struct {
	Model string
	Speed string
}

// ModelSwitch 是一次会话内切换模型的记录。
type ModelSwitch struct {
	At   int
	Name string
}

// SubagentRead 是一次增量读取子代理记录的结果。
type SubagentRead struct {
	Data       []byte
	NextOffset int64 // 下次从这里接着读
	Line       int64
	Full       bool
}

// RealModel 判断 model 是否为真实请求模型的名称（空串及 <synthetic> 等合成占位名返回假）。
func RealModel(model string) bool { return model != "" && !strings.HasPrefix(model, "<") }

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

// BashOutputExport 把 ! 命令的输出行（<bash-stdout>/<bash-stderr>）整理成代码块；不是输出行或没有内容时返回空串。
func BashOutputExport(text string) string {
	if !strings.HasPrefix(text, "<bash-stdout>") && !strings.HasPrefix(text, "<bash-stderr>") {
		return ""
	}
	extract := func(tag string) string {
		_, after, ok := strings.Cut(text, "<"+tag+">")
		if !ok {
			return ""
		}
		before, _, _ := strings.Cut(after, "</"+tag+">")
		return strings.TrimSpace(fsutil.AnsiEscape.ReplaceAllString(before, ""))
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

// ReadJSONLSubagentChunk 从普通 .jsonl 文件按字节偏移增量读取整行块。
func ReadJSONLSubagentChunk(path string, offset, line int64, chunk int) (SubagentRead, error) {
	f, err := fsutil.OpenFile(path)
	if err != nil {
		return SubagentRead{}, err
	}
	defer f.Close()
	return ReadSubagentChunk(f, offset, line, chunk)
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
	r := SubagentRead{NextOffset: offset, Line: line, Full: len(data) == chunk}
	end := bytes.LastIndexByte(data, '\n') + 1
	if end > 0 || !r.Full {
		r.Data, r.NextOffset = data[:end], offset+int64(end)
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
			r.NextOffset, r.Line = offset+skip+int64(i)+1, line+1
			return r, nil
		}
		skip += int64(len(piece))
	}
}
