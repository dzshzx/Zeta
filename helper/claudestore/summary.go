package claudestore

import (
	"bytes"
	"cmp"
	"io"
	"os"
	"strings"

	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/dzshzx/Zeta/helper/lastline"
	"github.com/dzshzx/Zeta/helper/locales"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

// ImagePreview 是只发了图的那条消息在预览里的样子（源语言）。
var ImagePreview = locales.M("previewImage").String()

// ReplyMark 是记录前 Size 字节里最后一次回答完的时刻 At（毫秒，没有时是 0）。
// 会话列表的订阅拿上次读到的这个，文件只是变长了时只往回找到 Size 为止。
type ReplyMark struct {
	Size, At int64
}

// Summary 是 Claude Code 会话记录的概要。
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

// LiteBytes：概要读记录的开头和结尾各最多这么多字节。
const LiteBytes = 64 * 1024

type summaryScan struct {
	custom, ai, agent string
	first, prompt     string
	cwd               any
	created           int64
	replied           int64
	settled           bool
}

// Summarize 读 Claude Code 会话记录的头尾得出概要；known 不为 nil 时再定下最新回答时间 Replied。
func Summarize(path string, known *ReplyMark) (Summary, bool, error) {
	f, fi, err := fsutil.OpenForScan(path)
	if err != nil {
		return Summary{}, false, err
	}
	defer f.Close()
	if !fi.Mode().IsRegular() {
		return Summary{}, false, nil
	}
	var s summaryScan
	read, err := s.head(f)
	if err != nil {
		return Summary{}, false, err
	}
	headReply := s.replied
	s.replied = 0
	tailStart, err := s.tail(f, read, fi.Size())
	if err != nil {
		return Summary{}, false, err
	}
	if known != nil {
		if err := s.findReply(f, read, tailStart, headReply, *known, fi.Size()); err != nil {
			return Summary{}, false, err
		}
	}
	if s.first == "" {
		return Summary{}, false, nil
	}
	title := cmp.Or(s.custom, s.ai, s.agent)
	preview := s.prompt
	if preview == "" {
		preview = s.first
	}
	updated := fsutil.Millis(fsutil.MtimeOf(fi))
	created := cmp.Or(s.created, updated)
	return Summary{
		ID:          SessionID(path),
		File:        path,
		Cwd:         fsutil.OrValue(s.cwd, ""),
		Title:       title,
		TitleCustom: s.custom != "",
		Preview:     sessionproto.CleanTitle(preview),
		Updated:     updated,
		Created:     created,
		Replied:     s.replied,
	}, true, nil
}

func (s *summaryScan) head(f *os.File) (int64, error) {
	lr := fsutil.NewLineReaderSize(f, LiteBytes)
	var read int64
	for line, ok := lr.Next(); ok; line, ok = lr.Next() {
		s.line(line)
		read += int64(len(line))
		if s.prompt != "" {
			break
		}
		if s.first != "" && read >= LiteBytes {
			s.settled = true
			break
		}
	}
	return read, lr.Err
}

func (s *summaryScan) tail(f *os.File, from, size int64) (int64, error) {
	start := max(from, size-LiteBytes)
	if start >= size {
		return size, nil
	}
	cut := start > from
	if cut {
		start--
	}
	buf := make([]byte, size-start)
	n, err := f.ReadAt(buf, start)
	if err != nil && err != io.EOF {
		return size, err
	}
	buf = buf[:n]
	if cut {
		i := bytes.IndexByte(buf, '\n')
		if i < 0 {
			return size, nil
		}
		buf = buf[i+1:]
		start += int64(i) + 1
	}
	lr := fsutil.NewLineReaderSize(bytes.NewReader(buf), LiteBytes)
	for line, ok := lr.Next(); ok; line, ok = lr.Next() {
		s.line(line)
	}
	return start, lr.Err
}

func (s *summaryScan) findReply(f *os.File, read, tailStart, headReply int64, known ReplyMark, size int64) error {
	if s.replied > 0 {
		return nil
	}
	lo, before := read, headReply
	if known.Size > read && known.Size <= size {
		lo, before = known.Size, known.At
	}
	if lo < tailStart {
		at, err := LastReplyIn(f, lo, tailStart)
		if err != nil {
			return err
		}
		s.replied = at
	}
	if s.replied == 0 {
		s.replied = before
	}
	return nil
}

func (s *summaryScan) line(line []byte) {
	if s.created == 0 && fsutil.Has(line, `"timestamp":"`) {
		if o, ok := fsutil.ParseObject(line); ok {
			s.created = entryTime(o)
		}
	}
	if at, ok := IsReply(line); ok {
		s.replied = at
		return
	}
	switch {
	case fsutil.HasAny(line, `"ai-title"`, `"custom-title"`, `"agent-name"`):
		s.title(line)
	case fsutil.Has(line, `"leafUuid":null`) && IsRewind(line):
		s.first, s.prompt, s.settled = "", "", false
	case s.prompt == "" && !s.settled && fsutil.Has(line, `"type":"user"`):
		s.user(line)
	case s.cwd == nil && fsutil.Has(line, `"cwd"`):
		if o, ok := fsutil.ParseObject(line); ok {
			s.cwd = o["cwd"]
		}
	}
}

func (s *summaryScan) title(line []byte) {
	o, ok := fsutil.ParseObject(line)
	if !ok {
		return
	}
	switch o["type"] {
	case "custom-title":
		if t := fsutil.AsString(o["customTitle"]); t != "" {
			s.custom = t
		}
	case "ai-title":
		if t := fsutil.AsString(o["aiTitle"]); t != "" {
			s.ai = t
		}
	case "agent-name":
		if t := fsutil.AsString(o["agentName"]); t != "" {
			s.agent = t
		}
	}
}

func (s *summaryScan) user(line []byte) {
	o, ok := fsutil.ParseObject(line)
	if !ok || o["type"] != "user" || fsutil.Truthy(o["isSidechain"]) || fsutil.Truthy(o["isMeta"]) {
		return
	}
	if !fsutil.Truthy(s.cwd) {
		s.cwd = o["cwd"]
	}
	content := fsutil.AsObj(o["message"])["content"]
	text := UserText(content)
	if _, body, ok := sessionproto.ParseZetaPeerEnvelope(text); ok {
		text = body
	}
	if text == "" && ImageCount(content) > 0 {
		text = ImagePreview
	}
	if text == "" {
		return
	}
	text = sessionproto.PromptPreview(text)
	if s.first == "" {
		s.first = text
	}
	if sessionproto.PromptBody(text) != "" {
		s.prompt = text
	}
}

// IsReply：这一行是主线上一轮回答完的那条 assistant 消息（stop_reason 不是 tool_use、pause_turn），返回它的时刻（毫秒）。
func IsReply(line []byte) (int64, bool) {
	if !fsutil.Has(line, `"stop_reason":"`) || !fsutil.Has(line, `"type":"assistant"`) ||
		fsutil.Has(line, `"stop_reason":"tool_use"`) || fsutil.Has(line, `"stop_reason":"pause_turn"`) || fsutil.Has(line, `"isSidechain":true`) {
		return 0, false
	}
	o, ok := fsutil.ParseObject(line)
	if !ok || o["type"] != "assistant" || fsutil.Truthy(o["isSidechain"]) {
		return 0, false
	}
	switch fsutil.AsString(fsutil.AsObj(o["message"])["stop_reason"]) {
	case "", "tool_use", "pause_turn":
		return 0, false
	}
	at := entryTime(o)
	return at, at > 0
}

func entryTime(o fsutil.Obj) int64 {
	ms, _ := fsutil.EpochMillis(o["timestamp"])
	return ms
}

// LastReplyIn 往回找 [lo, hi) 里最后一次回答完的时刻，没有时是 0。
func LastReplyIn(f io.ReaderAt, lo, hi int64) (int64, error) {
	var at int64
	_, err := lastline.Find(f, lo, hi, func(line []byte) bool {
		t, ok := IsReply(line)
		at = t
		return ok
	})
	return at, err
}

// ReadTitleInfo 读取 Claude Code 会话记录中的最新标题及其是否来自用户手动改名（custom-title），跳过尚未写完的半行。
func ReadTitleInfo(path string) (title string, custom bool) {
	f, err := fsutil.OpenFile(path)
	if err != nil {
		return "", false
	}
	defer f.Close()
	var s summaryScan
	lr := fsutil.NewLineReader(f)
	for line, ok := lr.Next(); ok && line[len(line)-1] == '\n'; line, ok = lr.Next() {
		if fsutil.Has(line, `-title"`) && fsutil.ValidUTF8(line) {
			s.title(line)
		}
	}
	return cmp.Or(s.custom, s.ai), s.custom != ""
}

// ReadTitle 读取 Claude Code 会话记录中的最新标题（custom-title 优先于 ai-title），跳过尚未写完的半行。
func ReadTitle(path string) string {
	title, _ := ReadTitleInfo(path)
	return title
}

// ThreadEvent 单独判断能否触发续聊。Replied 还包含被长度限制截断的回答。
func ThreadEvent(line []byte) sessionproto.ThreadEvent {
	if !fsutil.HasAny(line, `"user"`, `"assistant"`) {
		return sessionproto.ThreadEvent{}
	}
	o, ok := fsutil.ParseObject(line)
	if !ok || o["isMeta"] == true || o["isSidechain"] == true || o["isCompactSummary"] == true {
		return sessionproto.ThreadEvent{}
	}
	m := fsutil.AsObj(o["message"])
	content := m["content"]
	switch o["type"] {
	case "user":
		if !HasToolResult(content) {
			return sessionproto.UserEvent(entryTime(o), UserText(content), ImageCount(content) > 0)
		}
	case "assistant":
		if m["stop_reason"] == "end_turn" && !strings.HasPrefix(fsutil.AsString(m["model"]), "<") && o["isApiErrorMessage"] != true {
			_, text := SpokenText(o, "")
			if text != "" || strings.TrimSpace(fsutil.AsString(content)) != "" {
				return sessionproto.ThreadEvent{At: entryTime(o)}
			}
		}
	}
	return sessionproto.ThreadEvent{}
}
