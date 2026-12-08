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
		s := &Step{Kind: StepTool, ID: id, Name: "Bash", Status: ToolRunning, Input: input, StartedAt: max(at, 0)}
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
	switch failed := err == nil && code != 0; {
	case failed && output == "":
		said = locales.M("stepShellNoOutputExit", "code", strconv.FormatInt(code, 10))
	case failed:
		said = locales.M("stepShellExit", "output", output, "code", strconv.FormatInt(code, 10))
	case output == "":
		said = locales.M("stepShellNoOutput")
	}
	if err == nil && code != 0 {
		status = ToolFailed
	}
	if at > 0 && ref.step.StartedAt > 0 {
		ref.step.EndedAt = at
	}
	ref.step.Status, ref.step.Result, ref.step.ResultCode, ref.step.ResultArgs = status, output, "", nil
	if said.Key != "" {
		ref.step.setResult(said)
	}
	touchStep(ref.item, ref.step)
}

// tagged 是 <tag> 之后到 </tag> 之前的文字（没有 </tag> 就到结尾）；没有 <tag> 时 ok 为假。
func tagged(text, tag string) (string, bool) {
	inner, _, ok := cutTagged(text, tag)
	return inner, ok
}

// cutTagged 取 <tag> 与 </tag> 之间的文字，以及 </tag> 之后的剩余部分；没有 </tag> 时剩余为空串。
func cutTagged(text, tag string) (inner, rest string, ok bool) {
	_, after, found := strings.Cut(text, "<"+tag+">")
	if !found {
		return "", "", false
	}
	before, tail, _ := strings.Cut(after, "</"+tag+">")
	return before, tail, true
}

// 附件行：客户端把复制进来的文件、引用的路径写在消息开头，一行一个（见 WithAttachedFiles）。
const (
	filePrefix   = "[Attached file: "
	folderPrefix = "[Attached folder: "
)

// WithAttachedFiles 是发给 Claude Code 的消息文字：files 写成开头的附件行，空一行再接 text。
// 复制进来的文件写它的路径；引用的路径以 @ 开头（文件夹以 / 结尾），写成 @"路径"，Claude Code 照它读文件或列目录。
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
			headers[i] = folderPrefix + `@"` + dir + `"]`
		default:
			headers[i] = filePrefix + `@"` + ref + `"]`
		}
	}
	out := strings.Join(headers, "\n")
	if text != "" {
		out += "\n\n" + text
	}
	return out
}

// splitAttachedFiles 把消息开头的附件行拆出来：返回附件和其余的文字。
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
		lines = lines[1:]
	}
	return files, strings.TrimSpace(strings.Join(lines, "\n"))
}

// attachedHeader 读一行附件行：复制进来的文件是它的路径，引用的是 @路径（文件夹以 / 结尾）。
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
		path := strings.TrimSuffix(quoted, `"`)
		if strings.HasPrefix(path, "/") {
			if folder {
				return "@" + strings.TrimRight(path, "/") + "/", true
			}
			return "@" + path, true
		}
	}
	if folder || body == "" {
		return "", false
	}
	return body, true
}

// imageSuffixes 是当作图片文件的扩展名（同客户端认图片的那份）。
var imageSuffixes = map[string]bool{".png": true, ".jpg": true, ".jpeg": true, ".webp": true, ".gif": true, ".bmp": true, ".heic": true, ".avif": true}

// IsImageFile：附件说明 entry 是复制进来的图片文件（引用的路径不算：客户端只给复制进来的图片做缩小图）。
func IsImageFile(entry string) bool {
	return !strings.HasPrefix(entry, "@") && hasImageSuffix(entry)
}

// hasImageSuffix：文件名 name 的扩展名是图片的。
func hasImageSuffix(name string) bool {
	return imageSuffixes[strings.ToLower(path.Ext(name))]
}

// PairOriginals 给会话记录里的一条用户消息补上图和原文件的对应（Image.Original）：发的时候核心把图片文件的缩小图
// 排在别的图后面、和附件行同序（见 conv 的 orderImages），所以末尾那几张就是。图比图片文件少时对不上，不补。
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
