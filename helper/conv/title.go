package conv

import (
	"cmp"
	"encoding/json"
	"regexp"
	"strings"

	"github.com/dzshzx/Zeta/helper/locales"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/helper/transcript"
)

// displayTitle 在工具还没有给出标题时显示首句。预览不参与改名，也不传入启动参数。
func (c *Conversation) displayTitle() string {
	return cmp.Or(c.title, c.preview)
}

func (c *Conversation) initTitle(text string, m Message, client int) {
	c.awaitingFirst = false
	if c.displayTitle() != "" {
		return
	}
	c.preview = placeholderTitle(text, m, c.deps.Coord.langOf(client))
	if c.def().Caps().AutoTitle {
		c.autoName = &autoTitle{}
	}
}

// autoTitle 是新对话的自动标题，用 Claude Code 自己的标题功能：控制请求 generate_session_title 带 persist 时，
// 它用自己的快速小模型照它的提示词起一个短标题，追加一行 ai-title 到会话记录，并在应答里带回 title。
// 已经有自定义标题（改过名、分支）时直接返回那个。给它的内容不到 10 个字、或是斜杠命令时它返回空：等下一轮内容多了再试，最多试 3 轮。
//
// 只给 Zeta 里新开的对话起，手动改名、收到工具标题或清空对话时撤销。
type autoTitle struct {
	attempts int
	pending  bool
}

const (
	titleAttempts       = 3
	titleMaxDescription = 1500 // 交给 Claude Code 的内容最多这么多字（它自己也只看开头 2000 字）
	titleMinDescription = 10   // 少于 10 个字 Claude Code 不起标题
)

// describe 把本次会话的提问和回答交给 Claude Code。带参数的命令只取任务正文。
func describe(items []*transcript.Item) string {
	var parts []string
	for _, it := range items {
		var text string
		switch it.Kind {
		case transcript.KindNotice:
			if it.Code == "noticeContextCleared" {
				parts = nil
			}
		case transcript.KindUser:
			text = sessionproto.PromptBody(sessionproto.PromptPreview(it.Text))
		case transcript.KindAnswer:
			text = strings.TrimSpace(it.Text)
		}
		if text != "" {
			parts = append(parts, text)
		}
	}
	text := []rune(strings.Join(parts, "\n\n"))
	if len(text) <= titleMaxDescription {
		return string(text)
	}
	return strings.TrimSpace(string(text[:titleMaxDescription]))
}

// requestTitle：一轮正常结束后，新对话请 Claude Code 起标题。
func (c *Conversation) requestTitle() {
	t, p := c.autoName, c.proc
	if t == nil || p == nil || t.pending {
		return
	}
	if !c.launchOptions().AutoTitle || t.attempts >= titleAttempts {
		c.autoName = nil
		return
	}
	description := describe(c.r.Items)
	if len([]rune(description)) < titleMinDescription {
		return
	}
	t.attempts++
	t.pending = true
	p.request(control("generate_session_title", "description", description, "persist", true), func(r controlResponse) {
		// 已经换会话或改过名的，不接收上一次的应答。
		if c.autoName != t {
			return
		}
		t.pending = false
		if !r.ok() {
			c.autoName = nil
			return
		}
		var body struct {
			Title string `json:"title"`
		}
		if json.Unmarshal(r.Response, &body) == nil && strings.TrimSpace(body.Title) != "" {
			c.autoName = nil
			c.title = strings.TrimSpace(body.Title)
			c.changed()
		}
	})
}

var (
	errRenameNoSession = locales.Err("errRenameNoSession")
	errRenameNoFile    = locales.Err("errRenameNoFile")
)

// rename 是用户给这个对话改名（sessions.rename）：往会话记录里追加一行 custom-title，
// 写成了才换标题，返回实际写下的标题。这是用户起的名字，之后不再自动起标题。还没有会话号的（新对话没发过消息、分支还没发出第一条）
// 没有会话记录可写，答出错，同 Kotlin 版只在会话列表里改名。
//
// 进程开着时另请 Claude Code 自己也改名（rename_session）：它把名字记在内存里，之后补写会话记录的元数据、
// 起标题的应答都用它记着的那个，不跟着改就可能把旧名字又写回去。
func (c *Conversation) rename(title string) (string, error) {
	if c.session == "" {
		return "", errRenameNoSession
	}
	file := c.deps.Store.sessionFile(c.session)
	if file == "" || c.deps.Store.Rename == nil {
		return "", errRenameNoFile
	}
	written, err := c.deps.Store.Rename(file, title)
	if err != nil {
		return "", err
	}
	c.title = written
	c.autoName = nil
	c.userRenamed = true
	if p := c.proc; p != nil {
		p.request(control("rename_session", "title", written, "source", "host", "session_id", c.session), nil)
	}
	c.changed()
	return written, nil
}

func (c *Conversation) autoTitleEnabled() bool {
	if o, ok := c.options[c.starter]; ok {
		return o.AutoTitle
	}
	for _, o := range c.options {
		if !o.AutoTitle {
			return false
		}
	}
	return true
}

var modelName = regexp.MustCompile(`^([A-Z][a-z]+) (\d+(?:\.\d{1,2})*)$`)

// modelIDOfName 把人看的模型名（Opus 5.5）换成完整的模型 ID（claude-opus-5-5）；认不出时为空。
func modelIDOfName(name string) string {
	m := modelName.FindStringSubmatch(name)
	if m == nil {
		return ""
	}
	return "claude-" + strings.ToLower(m[1]) + "-" + strings.ReplaceAll(m[2], ".", "-")
}
