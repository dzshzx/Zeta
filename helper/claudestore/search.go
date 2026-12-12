package claudestore

import (
	"bytes"
	"context"
	"os"
	"strings"
	"unicode/utf8"

	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/dzshzx/Zeta/helper/locales"
)

const searchCheckEvery = 256

type searchHit struct {
	pos  int
	role string
	snip string
}

// lineUUID 从一行 JSON 里快速取顶层 "uuid":"..." 的值（用于 RewindCut 对齐）；没有时返回空串。
func lineUUID(line []byte) string {
	const prefix = `"uuid":"`
	i := bytes.Index(line, []byte(prefix))
	if i < 0 {
		return ""
	}
	rest := line[i+len(prefix):]
	end := bytes.IndexByte(rest, '"')
	if end <= 0 {
		return ""
	}
	return string(rest[:end])
}

// SearchTranscript 在 Claude Code 会话记录 path 中按关键词 needle（小写）搜索第一处未剪切的命中。
// escaped 为 needle 在 JSON 字符串里的转义形式（用于快速粗筛）；为空时自动计算。
func SearchTranscript(ctx context.Context, path, needle, escaped, lang string) (role, snip string, found bool) {
	if escaped == "" && needle != "" {
		quoted := fsutil.AppendQuoted(nil, needle)
		escaped = string(quoted[1 : len(quoted)-1])
	}
	f, fi, err := fsutil.OpenForScan(path)
	if err != nil {
		return "", "", false
	}
	defer f.Close()
	if !fi.Mode().IsRegular() {
		if fi.Mode()&os.ModeNamedPipe == 0 || ctx == nil {
			return "", "", false
		}
		// 流式记录的写端可能一直没有下一行，取消时主动唤醒读取。
		stop := context.AfterFunc(ctx, func() { _ = f.Close() })
		defer stop()
	}
	lr := fsutil.NewLineReader(f)
	var owners []string
	var hit *searchHit
	n := 0
	for line, ok := lr.Next(); ok; line, ok = lr.Next() {
		if n++; n%searchCheckEvery == 0 && ctx.Err() != nil {
			return "", "", false
		}
		if cut, leaf, hasLeaf, ok := RewindCut(line); ok {
			keep := CutAt(owners, cut, leaf, hasLeaf)
			owners = owners[:keep]
			if hit != nil && hit.pos >= keep {
				hit = nil
			}
			continue
		}
		if !fsutil.HasAny(line, `"type":"user"`, `"type":"assistant"`, `"queued_command"`, `"compact_boundary"`, `"local_command"`) {
			continue
		}
		pos := len(owners)
		owners = append(owners, lineUUID(line))
		if hit == nil {
			if r, sn, ok := searchLine(line, needle, escaped, lang); ok {
				hit = &searchHit{pos: pos, role: r, snip: sn}
			}
		}
	}
	if hit != nil {
		return hit.role, hit.snip, true
	}
	return "", "", false
}

func searchLine(line []byte, needle, escaped, lang string) (role, snip string, found bool) {
	switch {
	case fsutil.Has(line, `"type":"user"`):
	case fsutil.Has(line, `"type":"assistant"`):
		if !fsutil.Has(line, `"type":"text"`) {
			return "", "", false
		}
	case !fsutil.Has(line, `"queued_command"`):
		return "", "", false
	}
	if !strings.Contains(strings.ToLower(fsutil.DecodeString(line)), escaped) {
		return "", "", false
	}
	o, ok := fsutil.ParseObject(line)
	if !ok {
		return "", "", false
	}
	role, text := SpokenText(o, lang)
	if strings.Contains(text, "[Attached ") {
		lines := strings.Split(text, "\n")
		for i, l := range lines {
			if name, ok := fsutil.AttachedName(l); ok {
				lines[i] = locales.M("searchAttachment", "name", name).In(lang)
			}
		}
		text = strings.Join(lines, "\n")
	}
	if text == "" {
		return "", "", false
	}
	lower := strings.ToLower(text)
	at := strings.Index(lower, needle)
	if at < 0 {
		return "", "", false
	}
	return role, fsutil.Snippet(text, utf8.RuneCountInString(lower[:at]), fsutil.RuneLen(needle)), true
}
