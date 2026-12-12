// Package codexitem 解析 Codex 一轮里的步骤（item），转成 Zeta 的工具步骤；实时通知与会话记录共用。
//
// 同一种步骤有两种写法：app-server 的 item/started、item/completed 通知是 ThreadItem（驼峰字段，命令已拼成一行），
// 会话记录的 item_completed 是 TurnItem（多为蛇形字段，命令是参数列表，改动按路径作键，路径写成 file:// 地址）。
// 定义见 openai/codex 的 codex-rs/app-server-protocol/src/protocol/v2/item.rs 与 codex-rs/protocol/src/items.rs。
package codexitem

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/dzshzx/Zeta/helper/internal/fsutil"
)

// Item 是一条步骤，Type 统一成 ThreadItem 的写法（如 commandExecution）；字段只在对应的类型里有值。
type Item struct {
	Type string
	ID   string

	// userMessage、agentMessage、plan、reasoning
	Text string

	// commandExecution：Command 已去掉 zsh -lc 一类的外壳。
	Command  string
	Actions  []Action
	Cwd      string
	ExitCode *int
	Output   string

	// 多种步骤共用
	Status string

	Changes []Change

	// mcpToolCall、dynamicToolCall、collabAgentToolCall；ErrorText 另有 imageGeneration
	Server      string
	Namespace   string
	Tool        string
	Arguments   map[string]any
	ResultText  string
	ResultMedia []Image
	ErrorText   string
	Success     *bool

	// webSearch
	Query     string
	WebAction WebAction
	Results   []WebResult

	// collabAgentToolCall；Prompt 另有 imageGeneration
	Prompt            string
	ReceiverThreadIDs []string
	AgentsStates      map[string]AgentState

	// subAgentActivity
	Kind          string
	AgentPath     string
	AgentThreadID string
	Model         string

	// imageGeneration
	RevisedPrompt string
	SavedPath     string
	ImageData     string

	// imageView
	Path string

	DurationMs int64

	// enteredReviewMode
	Review string
}

// Action 是 Codex 对命令的解读；用到的 Type 是 read 和 search。
type Action struct {
	Type  string
	Path  string
	Query string
}

// Change 是一个文件的改动。Kind 是 add、delete 或 update；add、delete 的 Diff 是整份内容，update 的是 unified diff。
type Change struct {
	Path   string
	MoveTo string
	Kind   string
	Diff   string
}

// WebAction 是联网搜索做的事：search、openPage、findInPage。
type WebAction struct {
	Type    string
	Query   string
	Queries []string
	URL     string
	Pattern string
}

// WebResult 是联网搜索的一条结果。
type WebResult struct {
	Title   string `json:"title"`
	URL     string `json:"url"`
	Snippet string `json:"snippet"`
}

// AgentState 是一个子代理的状态。
type AgentState struct {
	Status  string `json:"status"`
	Message string `json:"message"`
}

// fields 是一个 JSON 对象的各字段，逐个取：某个字段的格式变了只丢那一个，不丢整条步骤。
type fields map[string]json.RawMessage

func parseFields(raw json.RawMessage) fields {
	var f fields
	if json.Unmarshal(raw, &f) != nil {
		return nil
	}
	return f
}

// raw 取驼峰名 name 的字段，没有时取它的蛇形写法；null 当作没有。
func (f fields) raw(name string) json.RawMessage {
	for _, key := range []string{name, snake(name)} {
		if v := f[key]; len(v) > 0 && !bytes.Equal(v, []byte("null")) {
			return v
		}
	}
	return nil
}

// get 按类型 T 取字段，没有或类型对不上时是零值。
func get[T any](f fields, name string) T {
	var v, zero T
	if raw := f.raw(name); raw == nil || json.Unmarshal(raw, &v) != nil {
		return zero
	}
	return v
}

func snake(name string) string {
	var sb strings.Builder
	for _, r := range name {
		if unicode.IsUpper(r) {
			sb.WriteByte('_')
			r = unicode.ToLower(r)
		}
		sb.WriteRune(r)
	}
	return sb.String()
}

// camel 把 PascalCase 或 snake_case 的取值统一成驼峰：CommandExecution、open_page → commandExecution、openPage。
func camel(s string) string {
	parts := strings.Split(s, "_")
	for i, p := range parts {
		r, size := utf8.DecodeRuneInString(p)
		if i == 0 {
			r = unicode.ToLower(r)
		} else {
			r = unicode.ToUpper(r)
		}
		if size > 0 {
			parts[i] = string(r) + p[size:]
		}
	}
	return strings.Join(parts, "")
}

// extensionKinds 是记录里由扩展定义的步骤（type 为 Extension），按 kind 归回 ThreadItem 的类型。
var extensionKinds = map[string]string{
	"image_gen.generation": "imageGeneration",
	"clock.sleep":          "sleep",
	"web.search":           "webSearch",
}

func itemType(typ, kind string) string {
	if t := camel(typ); t != "extension" {
		return t
	}
	return extensionKinds[kind]
}

// ParseHead 只读出 Steps 用来定有几步的字段，不碰可能很大的输出与图片；只要步数时用它。
func ParseHead(raw json.RawMessage) Item {
	var head struct {
		ID      string          `json:"id"`
		Type    string          `json:"type"`
		Kind    string          `json:"kind"`
		Changes json.RawMessage `json:"changes"`
	}
	_ = json.Unmarshal(raw, &head)
	it := Item{ID: head.ID, Type: itemType(head.Type, head.Kind), Kind: head.Kind}
	if it.Type == "fileChange" {
		it.Changes = parseChanges(head.Changes)
	}
	return it
}

// Parse 解析一条步骤；不是 JSON 对象或没有类型时 ok 为 false。
func Parse(raw json.RawMessage) (it Item, ok bool) {
	f := parseFields(raw)
	if get[string](f, "type") == "" {
		return Item{}, false
	}
	it.Type = itemType(get[string](f, "type"), get[string](f, "kind"))
	it.ID = get[string](f, "id")
	it.Status = camel(get[string](f, "status"))
	switch it.Type {
	case "userMessage":
		it.Text = userText(f)
	case "agentMessage", "plan":
		it.Text = get[string](f, "text")
		if it.Text == "" {
			it.Text = contentText(f.raw("content"))
		}
	case "reasoning":
		it.Text = strings.Join(firstList(f, "summary", "summaryText"), "\n\n")
		if it.Text == "" {
			it.Text = strings.Join(firstList(f, "content", "rawContent"), "\n")
		}
	case "commandExecution":
		it.parseCommand(f)
	case "fileChange":
		it.Changes = parseChanges(f.raw("changes"))
	case "mcpToolCall", "dynamicToolCall":
		it.parseToolCall(f)
	case "webSearch":
		it.parseWebSearch(f)
	case "collabAgentToolCall":
		it.Tool = get[string](f, "tool")
		if p := get[string](f, "prompt"); !Encrypted(p) {
			it.Prompt = p
		}
		it.ReceiverThreadIDs = get[[]string](f, "receiverThreadIds")
		it.AgentsStates = get[map[string]AgentState](f, "agentsStates")
	case "subAgentActivity":
		it.Kind = get[string](f, "kind")
		it.AgentPath = get[string](f, "agentPath")
		it.AgentThreadID = get[string](f, "agentThreadId")
		it.Model = get[string](f, "model")
	case "imageGeneration":
		it.Prompt = get[string](f, "prompt")
		it.RevisedPrompt = get[string](f, "revisedPrompt")
		it.SavedPath = fsutil.LocalPath(get[string](f, "savedPath"))
		it.ImageData = get[string](f, "result")
		it.ErrorText = get[string](f, "failure")
	case "imageView":
		it.Path = fsutil.LocalPath(get[string](f, "path"))
	case "sleep":
		it.DurationMs = get[int64](f, "durationMs")
	case "enteredReviewMode":
		it.Review = get[string](f, "review")
		if it.Review == "" {
			it.Review = get[string](f, "userFacingHint")
		}
	}
	return it, true
}

func firstList(f fields, names ...string) []string {
	for _, name := range names {
		if v := get[[]string](f, name); len(v) > 0 {
			return v
		}
	}
	return nil
}

func (it *Item) parseCommand(f fields) {
	if argv := get[[]string](f, "command"); len(argv) > 0 {
		it.Command = CommandOf(argv)
	} else {
		it.Command = Unwrap(get[string](f, "command"))
	}
	it.Cwd = fsutil.LocalPath(get[string](f, "cwd"))
	it.Output = get[string](f, "aggregatedOutput")
	it.ExitCode = get[*int](f, "exitCode")
	actions := get[[]fields](f, "commandActions")
	if actions == nil {
		actions = get[[]fields](f, "parsedCmd")
	}
	for _, a := range actions {
		act := Action{Type: get[string](a, "type"), Path: fsutil.LocalPath(get[string](a, "path")), Query: get[string](a, "query")}
		it.Actions = append(it.Actions, act)
	}
}

// parseChanges 读文件改动：通知里是列表，kind 是 {"type":"update","move_path":…}；记录里是路径作键的对象，改动直接写在值里。
func parseChanges(raw json.RawMessage) []Change {
	var list []fields
	if json.Unmarshal(raw, &list) == nil {
		out := make([]Change, 0, len(list))
		for _, c := range list {
			kind := get[fields](c, "kind")
			ch := Change{Path: get[string](c, "path"), Kind: get[string](kind, "type"), MoveTo: get[string](kind, "movePath"), Diff: get[string](c, "diff")}
			if ch.Kind == "" {
				ch.Kind = get[string](c, "kind")
			}
			out = append(out, ch)
		}
		return out
	}
	var byPath map[string]fields
	if json.Unmarshal(raw, &byPath) != nil {
		return nil
	}
	out := make([]Change, 0, len(byPath))
	for path, c := range byPath {
		ch := Change{Path: path, Kind: get[string](c, "type"), MoveTo: get[string](c, "movePath"), Diff: get[string](c, "unifiedDiff")}
		if ch.Kind != "update" {
			ch.Diff = get[string](c, "content")
		}
		out = append(out, ch)
	}
	// 通知里按路径排好了，这里排成一样的
	slices.SortFunc(out, func(a, b Change) int { return strings.Compare(a.Path, b.Path) })
	return out
}

func (it *Item) parseToolCall(f fields) {
	it.Server = get[string](f, "server")
	it.Namespace = get[string](f, "namespace")
	it.Tool = get[string](f, "tool")
	it.Arguments = get[map[string]any](f, "arguments")
	it.Success = get[*bool](f, "success")
	it.ErrorText = get[string](f, "error")
	if it.ErrorText == "" {
		it.ErrorText = get[string](get[fields](f, "error"), "message")
	}
	content := f.raw("contentItems")
	if content == nil {
		result := get[fields](f, "result")
		content = result.raw("content")
		if len(get[[]json.RawMessage](result, "content")) == 0 {
			it.ResultText = string(result.raw("structuredContent"))
			return
		}
	}
	it.ResultText, it.ResultMedia = parseContent(content)
	if kept, ok := cutResultText(it.ResultText); ok {
		it.ResultText = kept
	}
}

// cutResultText 处理会话记录里截断过的大结果：Codex 把整个结果的 JSON 从中间截掉，当成一段文字存。
// 还完整的内容块里的文字照常取出，截断处往后的丢掉；不是这种文字时 ok 为 false。
func cutResultText(text string) (kept string, ok bool) {
	const head, mark = `{"content":`, " chars truncated…"
	if !strings.HasPrefix(text, head) || !strings.Contains(text, mark) {
		return "", false
	}
	dec := json.NewDecoder(strings.NewReader(text[len(head):]))
	if _, err := dec.Token(); err != nil {
		return "", false
	}
	var texts []string
	for dec.More() {
		var b json.RawMessage
		if dec.Decode(&b) != nil {
			break
		}
		if f := parseFields(b); get[string](f, "type") == "text" {
			t := get[string](f, "text")
			if i := strings.Index(t, mark); i >= 0 {
				// 从文字中间截的：标记后面接着的是结果末尾的残段，可能是图片数据
				texts = append(texts, t[:i+len(mark)])
				break
			}
			texts = append(texts, t)
		}
	}
	if len(texts) == 0 && !strings.Contains(text, `"type":"image"`) {
		return "", false
	}
	return strings.Join(texts, "\n"), true
}

// ParseOutput 读工具调用的输出：一段文字，或一组内容块。
func ParseOutput(raw json.RawMessage) (string, []Image) {
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return text, nil
	}
	if t := bytes.TrimSpace(raw); bytes.HasPrefix(t, []byte("[{")) || bytes.Equal(t, []byte("[]")) {
		return parseContent(raw)
	}
	return string(raw), nil
}

// parseContent 读工具返回的内容块：文字按行接起来，图片单独给，认不出的块原样写成 JSON。
func parseContent(raw json.RawMessage) (string, []Image) {
	var blocks []json.RawMessage
	if json.Unmarshal(raw, &blocks) != nil {
		return "", nil
	}
	var texts []string
	var images []Image
	for _, b := range blocks {
		f := parseFields(b)
		switch camel(get[string](f, "type")) {
		case "text", "inputText":
			texts = append(texts, get[string](f, "text"))
		case "image":
			images = append(images, Image{MediaType: get[string](f, "mimeType"), Data: get[string](f, "data")})
		case "inputImage":
			if img, ok := ParseDataURL(get[string](f, "imageUrl")); ok {
				images = append(images, img)
			}
		case "encryptedContent": // 只有模型能读
		default:
			texts = append(texts, string(b))
		}
	}
	return strings.Join(texts, "\n"), images
}

func (it *Item) parseWebSearch(f fields) {
	it.Query = get[string](f, "query")
	a := get[fields](f, "action")
	it.WebAction = WebAction{
		Type:    camel(get[string](a, "type")),
		Query:   get[string](a, "query"),
		Queries: get[[]string](a, "queries"),
		URL:     get[string](a, "url"),
		Pattern: get[string](a, "pattern"),
	}
	it.Results = get[[]WebResult](f, "results")
}

// userText 是用户消息里的文字；图片、选中的技能等各有自己的块，不算。
func userText(f fields) string {
	var texts []string
	for _, b := range get[[]fields](f, "content") {
		if t := strings.TrimSpace(get[string](b, "text")); get[string](b, "type") == "text" && t != "" {
			texts = append(texts, questionReply(t))
		}
	}
	return strings.Join(texts, "\n")
}

// questionReply 把对异步提问的回答（<send_user_message_question_reply> 里的 JSON）写成问题加回答，别的文字原样。
func questionReply(text string) string {
	const tag = "send_user_message_question_reply>"
	body, ok := strings.CutPrefix(text, "<"+tag)
	if !ok {
		return text
	}
	body, _, _ = strings.Cut(body, "</"+tag)
	var replies []struct{ Question, Answer string }
	if json.Unmarshal([]byte(body), &replies) != nil || len(replies) == 0 {
		return text
	}
	parts := make([]string, 0, len(replies))
	for _, r := range replies {
		parts = append(parts, "> "+strings.ReplaceAll(strings.TrimSpace(r.Question), "\n", "\n> ")+"\n\n"+r.Answer)
	}
	return strings.Join(parts, "\n\n")
}

// contentText 是消息内容块里的文字。
func contentText(raw json.RawMessage) string {
	text, _ := parseContent(raw)
	return text
}
