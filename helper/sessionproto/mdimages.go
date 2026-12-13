package sessionproto

import (
	"encoding/base64"
	"hash/fnv"
	"regexp"
	"strconv"
	"strings"
)

// MaxAnswerImages 是一段 Markdown 回答里最多直接拆出来显示的图片张数，超出的原样留在正文里。
const MaxAnswerImages = 12

// AnswerImage.Kind 的取值：内嵌 data:、主机本地文件、网络网址。
const (
	AnswerImageInline = "inline"
	AnswerImageFile   = "file"
	AnswerImageRemote = "remote"
)

// AnswerImage 是从 Markdown 正文拆出的一张图片引用。
type AnswerImage struct {
	Kind string `json:"kind"` // inline、file、remote
	Key  string `json:"key,omitempty"`
	Data string `json:"data,omitempty"`
	Path string `json:"path,omitempty"`
	URL  string `json:"url,omitempty"`
	// Version 是 file 种类图片的文件版本（修改时刻纳秒与大小的 base36 拼接，由 I/O 边界 Stat 填入）；
	// 文件被覆写后版本随之变化，客户端将其纳入缓存键即可自动刷新。
	Version string `json:"version,omitempty"`
}

// MarkdownImages 是从一段 Markdown 正文拆出的结果：去掉已提取图片语法后的展示正文，以及按原文空行/正文分段后的图片组。
type MarkdownImages struct {
	Text   string          `json:"text"`
	Groups [][]AnswerImage `json:"groups,omitempty"`
}

// FilePaths 返回已拆出图片里全部不重复的主机文件路径（按出现顺序）。
func (m *MarkdownImages) FilePaths() []string {
	if m == nil {
		return nil
	}
	var out []string
	seen := map[string]bool{}
	for _, g := range m.Groups {
		for _, im := range g {
			if im.Kind == AnswerImageFile && im.Path != "" && !seen[im.Path] {
				seen[im.Path] = true
				out = append(out, im.Path)
			}
		}
	}
	return out
}

// ApplyVersions 把 versions[path] 写入各 file 图片的 Version 字段，返回是否有任意字段发生变化。
func (m *MarkdownImages) ApplyVersions(versions map[string]string) bool {
	if m == nil || len(versions) == 0 {
		return false
	}
	changed := false
	for gi := range m.Groups {
		for ii := range m.Groups[gi] {
			im := &m.Groups[gi][ii]
			if im.Kind != AnswerImageFile {
				continue
			}
			if v, ok := versions[im.Path]; ok && v != im.Version {
				im.Version = v
				changed = true
			}
		}
	}
	return changed
}

// Clone 返回深拷贝，避免异步回写或快照读取之间共享切片。
func (m *MarkdownImages) Clone() *MarkdownImages {
	if m == nil {
		return nil
	}
	out := &MarkdownImages{Text: m.Text}
	if len(m.Groups) > 0 {
		out.Groups = make([][]AnswerImage, len(m.Groups))
		for i, g := range m.Groups {
			cp := make([]AnswerImage, len(g))
			copy(cp, g)
			out.Groups[i] = cp
		}
	}
	return out
}

// FormatFileVersion 把文件修改时刻（Unix 纳秒）与字节大小编成紧凑版本串，与产物图片版本格式一致。
func FormatFileVersion(mtimeNano, size int64) string {
	return strconv.FormatInt(mtimeNano, 36) + "-" + strconv.FormatInt(size, 36)
}

var (
	markdownImageRe = regexp.MustCompile(`!\[[^\]]*]\(\s*<?([^)\s>]+)>?(?:\s+["'][^"']*["'])?\s*\)`)
	codeFenceRe     = regexp.MustCompile("(?s)```.*?(```|$)|(?m:^ {0,3}~~~).*?(?m:^ {0,3}~~~+[ \\t]*$|\\z)")
)

// SplitMarkdownImages 找出 Markdown 正文 text 中引用的图片并从展示正文中拿掉：
// 跳过围栏代码块、最多提取 MaxAnswerImages 张不重复图片，按原文中的空白/正文间隔分组；
// 相对路径按 cwd 解析（cwd 为空时不认相对路径），~/ 按 home 展开（home 为空时保留 ~/）。
// 正文里没有可展示图片时返回 nil。纯内存计算，零文件 I/O。
func SplitMarkdownImages(text, cwd, home string) *MarkdownImages {
	if !strings.Contains(text, "![") {
		return nil
	}
	fences := codeFenceRe.FindAllStringIndex(text, -1)
	inFence := func(at int) bool {
		for _, f := range fences {
			if at >= f[0] && at < f[1] {
				return true
			}
		}
		return false
	}
	seen := map[string]bool{}
	var groups [][]AnswerImage
	lastEnd, open := -1, false
	var shown strings.Builder
	at := 0
	for _, m := range markdownImageRe.FindAllStringSubmatchIndex(text, -1) {
		start, end := m[0], m[1]
		if inFence(start) {
			continue
		}
		im, key, ok := parseMarkdownImageTarget(text[m[2]:m[3]], cwd, home)
		if !ok {
			continue
		}
		fresh := !seen[key]
		if fresh && len(seen) >= MaxAnswerImages {
			continue
		}
		if lastEnd < 0 || strings.TrimSpace(text[lastEnd:start]) != "" {
			open = false
		}
		if fresh {
			if open {
				groups[len(groups)-1] = append(groups[len(groups)-1], im)
			} else {
				groups = append(groups, []AnswerImage{im})
			}
			seen[key] = true
			open = true
		}
		lastEnd = end
		shown.WriteString(text[at:start])
		at = end
	}
	if len(groups) == 0 {
		return nil
	}
	shown.WriteString(text[at:])
	return &MarkdownImages{
		Text:   strings.TrimRight(shown.String(), " \t\r\n"),
		Groups: groups,
	}
}

func parseMarkdownImageTarget(target, cwd, home string) (AnswerImage, string, bool) {
	switch {
	case strings.HasPrefix(target, "data:image/") && strings.Contains(target, ";base64,"):
		data := target[strings.Index(target, ";base64,")+len(";base64,"):]
		if _, err := base64.StdEncoding.DecodeString(data); err != nil {
			return AnswerImage{}, "", false
		}
		h := fnv.New64a()
		h.Write([]byte(target))
		key := "d:" + strconv.FormatUint(h.Sum64(), 16) + ":" + strconv.Itoa(len(target))
		return AnswerImage{Kind: AnswerImageInline, Key: key, Data: data}, "inline:" + key, true
	case strings.HasPrefix(target, "https://") || strings.HasPrefix(target, "http://"):
		return AnswerImage{Kind: AnswerImageRemote, URL: target}, "remote:" + target, true
	case strings.Contains(target, "://") && !strings.HasPrefix(target, "file://"):
		return AnswerImage{}, "", false
	}
	p := ResolveMarkdownImagePath(target, cwd, home)
	if p == "" {
		return AnswerImage{}, "", false
	}
	return AnswerImage{Kind: AnswerImageFile, Path: p}, "file:" + p, true
}

// ResolveMarkdownImagePath 把 Markdown 图片目标（file:// 或本地路径）按 cwd 与 home 规整为主机路径，
// 并按扩展名校验是否为支持的图片格式；无法解析或不是图片扩展名时返回空串。
func ResolveMarkdownImagePath(target, cwd, home string) string {
	raw := strings.ReplaceAll(strings.TrimPrefix(target, "file://"), "%20", " ")
	p := raw
	switch {
	case strings.HasPrefix(raw, "/"):
	case strings.HasPrefix(raw, "~/"):
		if home != "" {
			p = strings.TrimRight(home, "/") + raw[1:]
		}
	case cwd == "":
		return ""
	default:
		p = strings.TrimRight(cwd, "/") + "/" + strings.TrimPrefix(raw, "./")
	}
	if ImageMimeByExt(p) == "" {
		return ""
	}
	return p
}
