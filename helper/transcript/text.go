package transcript

import (
	"encoding/json"
	"path"
	"strconv"

	"github.com/dzshzx/Zeta/helper/locales"
	"strings"
	"unicode"
)

// ApplyShellAt 处理用户在输入栏执行的命令（!）：
// 支持两条独立用户消息（<bash-input>命令</bash-input> 与 <bash-stdout>…</bash-stdout>…），
// 也支持同一条用户消息里紧接着出现两者的合并形态（Antigravity / Codex 磁盘记录）。
// 这里画成单独一组里的一个命令步骤。at 是这条消息的时刻（Unix 毫秒，0 表示未知）。不是这两种时返回 false。
func (r *Reducer) ApplyShellAt(text string, at int64) bool {
	text = strings.TrimSpace(text)
	switch {
	case strings.HasPrefix(text, "<bash-input>"):
		command, tail, _ := cutTagged(text, "bash-input")
		first, _, _ := strings.Cut(strings.ReplaceAll(command, "\r", "\n"), "\n")
		input, _ := json.Marshal(map[string]string{"command": command, "description": "! " + first})
		id := r.nextID("sh")
		s := &Step{Kind: StepTool, ID: id, Name: "run_command", Status: ToolRunning, Input: input, StartedAt: max(at, 0)}
		s.derive()
		it := &Item{Kind: KindWork, ID: "w:" + id, Steps: []*Step{s}}
		r.Items = append(r.Items, it)
		ref := &stepRef{it, s}
		if rest := strings.TrimSpace(tail); strings.HasPrefix(rest, "<bash-stdout>") || strings.HasPrefix(rest, "<bash-stderr>") {
			r.shell = nil
			finishShell(ref, rest, at)
		} else {
			r.shell = ref
		}
	case strings.HasPrefix(text, "<bash-stdout>"), strings.HasPrefix(text, "<bash-stderr>"):
		if ref := r.shell; ref != nil {
			r.shell = nil
			finishShell(ref, text, at)
		}
	default:
		return false
	}
	return true
}

// SplitShellInput 拆分以 <bash-input>…</bash-input> 开头的用户文本，返回去掉首尾空白后的命令原文与紧随其后的剩余文本（常见为输出标记）。
func SplitShellInput(text string) (command, rest string, ok bool) {
	after, found := strings.CutPrefix(strings.TrimSpace(text), "<bash-input>")
	if !found {
		return "", "", false
	}
	inner, tail, _ := strings.Cut(after, "</bash-input>")
	return strings.TrimSpace(inner), strings.TrimSpace(tail), true
}

// FormatShellPreview 把以 <bash-input> 开头的用户文本转成 "! <命令>" 供会话列表预览，不是命令时原样返回。
func FormatShellPreview(text string) string {
	if cmd, _, ok := SplitShellInput(text); ok {
		return "! " + cmd
	}
	return text
}

func finishShell(ref *stepRef, text string, at int64) {
	var parts []string
	for _, tag := range []string{"bash-stdout", "bash-stderr"} {
		if out, _ := tagged(text, tag); strings.TrimRightFunc(out, unicode.IsSpace) != "" {
			parts = append(parts, strings.TrimRightFunc(out, unicode.IsSpace))
		}
	}
	output := strings.Join(parts, "\n")
	status := ToolSuccess
	var said locales.Msg
	raw, _ := tagged(text, "bash-exit-code")
	code, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 32)
	failed := err == nil && code != 0
	switch {
	case failed && output == "":
		said = locales.M("stepShellNoOutputExit", "code", strconv.FormatInt(code, 10))
	case failed:
		said = locales.M("stepShellExit", "output", output, "code", strconv.FormatInt(code, 10))
	case output == "":
		said = locales.M("stepShellNoOutput")
	}
	var exitCode *int
	if failed {
		status = ToolFailed
		c := int(code)
		exitCode = &c
	}
	if at > 0 && ref.step.StartedAt > 0 {
		ref.step.EndedAt = at
	}
	ref.step.Status, ref.step.Result, ref.step.ResultCode, ref.step.ResultArgs, ref.step.exitCode = status, output, "", nil, exitCode
	if said.Key != "" {
		ref.step.setResult(said)
	}
	ref.step.deriveResult()
	touchStep(ref.item, ref.step)
}

func tagged(text, tag string) (string, bool) {
	inner, _, ok := cutTagged(text, tag)
	return inner, ok
}

func cutTagged(text, tag string) (inner, rest string, ok bool) {
	_, after, found := strings.Cut(text, "<"+tag+">")
	if !found {
		return "", "", false
	}
	before, tail, _ := strings.Cut(after, "</"+tag+">")
	return before, tail, true
}

const (
	filePrefix   = "[Attached file: "
	folderPrefix = "[Attached folder: "
)

// WithAttachedFiles 是发给 CLI 的消息文字：files 写成开头的附件行，空一行再接 text。
// 复制进来的文件写 [Attached file: 路径]；引用的文件写 [Attached file: @路径]；文件夹写 [Attached folder: 路径]。
func WithAttachedFiles(text string, files []string) string {
	if len(files) == 0 {
		return text
	}
	headers := make([]string, len(files))
	for i, f := range files {
		ref, isRef := strings.CutPrefix(f, "@")
		switch {
		case !isRef:
			headers[i] = filePrefix + f + "]"
		case strings.HasSuffix(ref, "/"):
			dir := strings.TrimSuffix(ref, "/")
			if dir == "" {
				dir = "/"
			}
			headers[i] = folderPrefix + dir + "]"
		default:
			headers[i] = filePrefix + "@" + ref + "]"
		}
	}
	out := strings.Join(headers, "\n")
	if text != "" {
		out += "\n\n" + text
	}
	return out
}

func splitAttachedFiles(text string) ([]string, string) {
	if !strings.HasPrefix(text, "[Attached ") {
		return nil, text
	}
	lines := strings.Split(text, "\n")
	var files []string
	for len(lines) > 0 {
		f, ok := attachedHeader(lines[0])
		if !ok {
			break
		}
		files = append(files, f)
		lines[0] = ""
		lines = lines[1:]
	}
	return files, strings.TrimSpace(strings.Join(lines, "\n"))
}

func attachedHeader(line string) (string, bool) {
	body, ok := strings.CutSuffix(line, "]")
	if !ok {
		return "", false
	}
	folder := false
	if rest, ok := strings.CutPrefix(body, folderPrefix); ok {
		body, folder = rest, true
	} else if rest, ok := strings.CutPrefix(body, filePrefix); ok {
		body = rest
	} else {
		return "", false
	}
	if quoted, ok := strings.CutPrefix(body, `@"`); ok && len(quoted) > 1 && strings.HasSuffix(quoted, `"`) {
		p := strings.TrimSuffix(quoted, `"`)
		if strings.HasPrefix(p, "/") {
			if folder {
				return "@" + strings.TrimRight(p, "/") + "/", true
			}
			return "@" + p, true
		}
	}
	if folder {
		if !strings.HasPrefix(body, "/") {
			return "", false
		}
		return "@" + strings.TrimRight(body, "/") + "/", true
	}
	if ref, ok := strings.CutPrefix(body, "@"); ok {
		if strings.HasPrefix(ref, "/") {
			return "@" + ref, true
		}
		return "", false
	}
	if body == "" {
		return "", false
	}
	return body, true
}

var imageSuffixes = map[string]bool{".png": true, ".jpg": true, ".jpeg": true, ".webp": true, ".gif": true, ".bmp": true, ".heic": true, ".heif": true, ".avif": true}

// IsImageFile：附件说明 entry 是传到主机上的图片文件（@ 开头的引用路径不算）。
func IsImageFile(entry string) bool {
	return !strings.HasPrefix(entry, "@") && hasImageSuffix(entry)
}

func hasImageSuffix(name string) bool {
	return imageSuffixes[strings.ToLower(path.Ext(name))]
}

func isHeicOrAvif(name string) bool {
	switch strings.ToLower(path.Ext(name)) {
	case ".heic", ".heif", ".avif":
		return true
	}
	return false
}

// PairOriginals 给会话记录里的一条用户消息补上图和原文件的对应（Image.Original）：
// 图与图片文件数相等或多于图片文件时，按末尾同序对上；不足时不改原切片。
func PairOriginals(images []Image, files []string) {
	var originals []string
	for _, f := range files {
		if IsImageFile(f) {
			originals = append(originals, f)
		}
	}
	own := len(images) - len(originals)
	if len(originals) == 0 || own < 0 {
		return
	}
	for i, f := range originals {
		images[own+i].Original = f
	}
}

// ReconcileUserImages 在会话历史回放时对齐用户消息的图片项与上传的图片文件路径：
//   - 记录里已有等量/更多会话图时按末尾同序补 Original；
//   - 部分图片未被引擎内联（如 Codex 跳过 .heic/.avif 或超大文件）或全为纯路径发图时，
//     按原文件顺序补齐 Kind="file" 图片项，保证气泡缩略图与看大图全组可翻且不与文件卡片重复。
func ReconcileUserImages(images []Image, files []string) []Image {
	var originals []string
	for _, f := range files {
		if IsImageFile(f) {
			originals = append(originals, f)
		}
	}
	if len(originals) == 0 {
		return images
	}
	if len(images) >= len(originals) {
		out := append([]Image(nil), images...)
		PairOriginals(out, files)
		return out
	}
	if len(images) == 0 {
		out := make([]Image, len(originals))
		for i, f := range originals {
			out[i] = Image{Kind: "file", Path: f, Original: f}
		}
		return out
	}
	var decodable []string
	for _, f := range originals {
		if !isHeicOrAvif(f) {
			decodable = append(decodable, f)
		}
	}
	if len(decodable) > 0 && len(images) >= len(decodable) {
		own := len(images) - len(decodable)
		out := make([]Image, 0, own+len(originals))
		out = append(out, images[:own]...)
		idx := own
		for _, f := range originals {
			if isHeicOrAvif(f) {
				out = append(out, Image{Kind: "file", Path: f, Original: f})
			} else {
				im := images[idx]
				im.Original = f
				out = append(out, im)
				idx++
			}
		}
		return out
	}
	out := make([]Image, 0, len(originals))
	for i, f := range originals {
		if i < len(images) {
			im := images[i]
			im.Original = f
			out = append(out, im)
		} else {
			out = append(out, Image{Kind: "file", Path: f, Original: f})
		}
	}
	return out
}
