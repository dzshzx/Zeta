package claudestore

import (
	"regexp"
	"strings"

	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/dzshzx/Zeta/helper/locales"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

const space = `[\t-\r \x{85}\pZ]`

var (
	commandName = regexp.MustCompile(`(?s)<command-name>` + space + `*(.*?)` + space + `*</command-name>`)
	commandArgs = regexp.MustCompile(`(?s)<command-args>` + space + `*(.*?)` + space + `*</command-args>`)
	commandOut  = regexp.MustCompile(`(?s)<local-command-(?:stdout|stderr)>(.*?)</local-command-(?:stdout|stderr)>`)
	// 终端里 /model 的输出（2.1.330）：Set model to `Fable 5.2` for this session only
	ModelSet    = regexp.MustCompile("^Set model to `([^`]+)`")
	bashInput   = regexp.MustCompile(`(?s)<bash-input>(.*?)</bash-input>`)
	peerWrapper = regexp.MustCompile(`(?s)^\s*<cross-session-message[^>]*>(.*?)</cross-session-message>\s*$`)
)

// injectedPrefixes 开头的用户消息是系统注入的，不是用户亲手输入的。
var injectedPrefixes = []string{"<local-command", "<system-reminder>", "<task-notification>", "Caveat:", "[Request interrupted", "<bash-stdout>", "<bash-stderr>", "<pasted_content"}

// RewindCut 认 Claude Code 剪会话（改写、删除之前的消息，stream-json 的 rewind_conversation 或终端里的 /rewind）时
// 追加的记号：一行 last-prompt，explicit 且 rewound。被剪掉的内容还留在文件里，只是不在当前这条线上了。
// 返回被剪掉的第一条消息的 uuid、剪完后最后一条消息的 uuid（剪光了时 hasLeaf 为假）；不是这种行时 ok 为假。
func RewindCut(line []byte) (cut, leaf string, hasLeaf, ok bool) {
	if !fsutil.Has(line, `"rewound":true`) || !fsutil.Has(line, `"last-prompt"`) {
		return "", "", false, false
	}
	o, parsed := fsutil.ParseObject(line)
	if !parsed || o["type"] != "last-prompt" || o["explicit"] != true || o["rewound"] != true {
		return "", "", false, false
	}
	return fsutil.AsString(o["cutUuid"]), fsutil.AsString(o["leafUuid"]), o["leafUuid"] != nil, true
}

func IsRewind(line []byte) bool {
	_, _, _, ok := RewindCut(line)
	return ok
}

// CutAt 照剪切记号算出前面保留几项（owners 是每一项出自哪一行的 uuid）：从被剪的那条消息起都去掉；
// 找不到它时保留到剪完后的最后一条消息；剪光了一项不留。
func CutAt(owners []string, cut, leaf string, hasLeaf bool) int {
	if cut != "" {
		for i, o := range owners {
			if o == cut {
				return i
			}
		}
	}
	if !hasLeaf {
		return 0
	}
	for i := len(owners) - 1; i >= 0; i-- {
		if owners[i] == leaf {
			return i + 1
		}
	}
	return len(owners)
}

// CommandOutput 提取 <local-command-stdout>/<local-command-stderr> 内容并去除 ANSI 转义。
func CommandOutput(content string) string {
	var parts []string
	for _, m := range commandOut.FindAllStringSubmatch(content, -1) {
		parts = append(parts, strings.TrimSpace(m[1]))
	}
	return strings.TrimSpace(fsutil.AnsiEscape.ReplaceAllString(strings.Join(parts, "\n"), ""))
}

// UserText 是用户亲手输入的文字（斜杠命令还原成 /名字 参数，! 命令还原成 ! 命令）；工具结果、系统注入的内容、! 命令的输出是空串。
func UserText(content any) string {
	text := RawUserText(content)
	if strings.HasPrefix(text, "<bash-input>") {
		if m := bashInput.FindStringSubmatch(text); m != nil {
			return "! " + strings.TrimSpace(m[1])
		}
		return ""
	}
	// 斜杠命令：内置命令以 <command-name> 开头，技能命令（/simplify 这类）以 <command-message> 开头（2.1.332）
	if strings.HasPrefix(text, "<command-name>") || strings.HasPrefix(text, "<command-message>") {
		name := commandName.FindStringSubmatch(text)
		if name == nil {
			return ""
		}
		command := name[1]
		if !strings.HasPrefix(command, "/") {
			command = "/" + command
		}
		args := ""
		if m := commandArgs.FindStringSubmatch(text); m != nil {
			args = m[1]
		}
		return strings.TrimSpace(command + " " + args)
	}
	for _, p := range injectedPrefixes {
		if strings.HasPrefix(text, p) {
			return ""
		}
	}
	return text
}

// 子代理交回的内容由执行树展示。只认带来源的附件，用户粘贴相同文字仍按普通输入处理。
func agentHandback(attachment fsutil.Obj) bool {
	origin := fsutil.AsObj(attachment["origin"])
	return origin["kind"] == "peer" && (fsutil.Truthy(origin["handback"]) ||
		strings.HasPrefix(strings.TrimSpace(fsutil.AsString(attachment["prompt"])), "<agent-message"))
}

// PeerMessage 是另一个 Claude Code 会话发来的跨会话消息：Claude Code 把它记成 queued_command 附件。
// 仅识别跨会话消息（origin.from 以 uds: 开头或外壳为 <cross-session-message>），
// 子代理交回的消息（origin.kind == "peer" 但带 handback 或 <agent-message> 外壳）不归入此类。
func PeerMessage(attachment fsutil.Obj) (name, body string, ok bool) {
	origin := fsutil.AsObj(attachment["origin"])
	if attachment["type"] != "queued_command" || origin["kind"] != "peer" {
		return "", "", false
	}
	from := fsutil.AsString(origin["from"])
	prompt := fsutil.AsString(attachment["prompt"])
	isCrossSession := strings.HasPrefix(from, "uds:") || peerWrapper.MatchString(prompt)
	if !isCrossSession || agentHandback(attachment) {
		return "", "", false
	}
	return extractPeerBody(origin, prompt)
}

// AgentPeerMessage 识别子代理记录（agent-*.jsonl）里由协调者或同级代理发来的 peer 附件消息。
func AgentPeerMessage(attachment fsutil.Obj) (name, body string, ok bool) {
	origin := fsutil.AsObj(attachment["origin"])
	if attachment["type"] != "queued_command" || origin["kind"] != "peer" {
		return "", "", false
	}
	return extractPeerBody(origin, fsutil.AsString(attachment["prompt"]))
}

func extractPeerBody(origin fsutil.Obj, prompt string) (name, body string, ok bool) {
	body = fsutil.AsString(origin["body"])
	if body == "" {
		body = prompt
		if m := peerWrapper.FindStringSubmatch(body); m != nil {
			body = m[1]
		}
	}
	return fsutil.AsString(origin["name"]), strings.TrimSpace(body), true
}

// RawUserText 是用户消息里的文字块连起来、去掉首尾空白，不做别的处理。
func RawUserText(content any) string {
	var text string
	switch c := content.(type) {
	case string:
		text = c
	case []any:
		var parts []string
		for _, b := range c {
			if m, ok := b.(fsutil.Obj); ok && m["type"] == "text" {
				parts = append(parts, fsutil.AsString(m["text"]))
			}
		}
		text = strings.Join(parts, "\n")
	}
	return strings.TrimSpace(text)
}

// ShellText 是 ! 命令的那两行（<bash-input>…、<bash-stdout>…），原样交给 Zeta 画成命令步骤；别的是空串。
func ShellText(content any) string {
	text := RawUserText(content)
	if strings.HasPrefix(text, "<bash-input>") || strings.HasPrefix(text, "<bash-stdout>") || strings.HasPrefix(text, "<bash-stderr>") {
		return text
	}
	return ""
}

// ImageCount 是消息内容里的图片块数。
func ImageCount(content any) int {
	n := 0
	for _, b := range fsutil.AsList(content) {
		if m, ok := b.(fsutil.Obj); ok && m["type"] == "image" {
			n++
		}
	}
	return n
}

// HasToolResult：内容是数组且其中有工具结果块。
func HasToolResult(content any) bool {
	for _, b := range fsutil.AsList(content) {
		if m, ok := b.(fsutil.Obj); ok && m["type"] == "tool_result" {
			return true
		}
	}
	return false
}

// RealModel：model 是真的请求了模型的回答用的模型。斜杠命令的输出没有模型，Claude Code 合成的回答（出错提示等）是 <synthetic>。
func RealModel(model string) bool { return model != "" && !strings.HasPrefix(model, "<") }

// SpokenText 是一条记录里用户或 Claude 亲口说的话和说话的角色；工具调用、工具结果、系统注入的内容的文字是空串。
func SpokenText(o fsutil.Obj, lang string) (role, text string) {
	if fsutil.Truthy(o["isSidechain"]) || fsutil.Truthy(o["isMeta"]) {
		return "", ""
	}
	content := fsutil.AsObj(o["message"])["content"]
	switch o["type"] {
	case "attachment":
		attachment := fsutil.AsObj(o["attachment"])
		if attachment["type"] != "queued_command" || agentHandback(attachment) || !fsutil.Truthy(attachment["prompt"]) {
			return "", ""
		}
		if name, body, ok := PeerMessage(attachment); ok {
			return "user", locales.M("searchPeerMessage", "name", name, "body", body).In(lang)
		}
		return "user", UserText(attachment["prompt"])
	case "user":
		if fsutil.Truthy(o["isCompactSummary"]) || HasToolResult(content) {
			return "", ""
		}
		raw := UserText(content)
		if meta, body, ok := sessionproto.ParseZetaPeerEnvelope(raw); ok {
			return "user", locales.M("searchPeerMessage", "name", meta.Name, "body", body).In(lang)
		}
		return "user", raw
	case "assistant":
		list, ok := content.([]any)
		if !ok {
			return "", ""
		}
		var parts []string
		for _, b := range list {
			if m, ok := b.(fsutil.Obj); ok && m["type"] == "text" {
				parts = append(parts, fsutil.AsString(m["text"]))
			}
		}
		return "assistant", strings.TrimSpace(strings.Join(parts, "\n"))
	}
	return "", ""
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
