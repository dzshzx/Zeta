package conv

import (
	"cmp"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"time"

	"github.com/dzshzx/Zeta/helper/locales"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/helper/transcript"
)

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

// autoTitle 管理对话的自动标题：向支持该能力的工具发控制请求 generate_session_title（带 persist）起短标题，
// 写进会话记录并在应答里带回 title。首轮起名时，内容不到 10 个字或是纯斜杠命令会等下一轮再试，最多试 3 轮。
// 对支持长对话重评的工具（Caps.AutoTitleReeval），首次起名或载入已有自动标题后每经过 titleReevalTurns 轮正常完成对话，
// 带上 current_title 与首尾窗口上下文再次评估；用户手动改名或清空对话后停止重评。
type autoTitle struct {
	attempts   int
	pending    bool
	titled     bool
	turnsSince int
	lastDesc   string
}

const (
	titleAttempts       = 3
	titleReevalTurns    = 4
	titleMaxDescription = 1500 // 交给工具起标题的内容最多这么多字（Claude Code 也只看开头 2000 字）
	titleReevalHead     = 400  // 长对话重评时保留的开头字数，其余配额给最新对话
	titleMinDescription = 10   // 少于 10 个字不起标题
)

// describeParts 提取最近一次清空上下文之后的有效提问与回答片段。
func describeParts(items []*transcript.Item) []string {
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
	return parts
}

// describe 把本次会话的提问和回答交给工具起初始标题。带参数的命令只取任务正文。
func describe(items []*transcript.Item) string {
	text := []rune(strings.Join(describeParts(items), "\n\n"))
	if len(text) <= titleMaxDescription {
		return string(text)
	}
	return strings.TrimSpace(string(text[:titleMaxDescription]))
}

// describeWindow 为长对话重评拼接首尾窗口：超过上限时保留开头与最新段落，确保主题转移能被看到。
func describeWindow(items []*transcript.Item) string {
	text := []rune(strings.Join(describeParts(items), "\n\n"))
	if len(text) <= titleMaxDescription {
		return string(text)
	}
	const sep = "\n…\n"
	tailLen := titleMaxDescription - titleReevalHead - len([]rune(sep))
	head := strings.TrimSpace(string(text[:titleReevalHead]))
	tail := strings.TrimSpace(string(text[len(text)-tailLen:]))
	return head + sep + tail
}

// requestTitle：一轮正常结束后，请支持自动起名的工具起初始标题或在长对话中重评标题。
func (c *Conversation) requestTitle() {
	t, p := c.autoName, c.proc
	if t == nil || p == nil || t.pending {
		return
	}
	if c.userRenamed {
		c.autoName = nil
		return
	}
	if !c.launchOptions().AutoTitle {
		if !t.titled {
			c.autoName = nil
		}
		return
	}
	if t.titled {
		if !c.def().Caps().AutoTitleReeval {
			c.autoName = nil
			return
		}
		t.turnsSince++
		if t.turnsSince < titleReevalTurns {
			return
		}
		description := describeWindow(c.r.Items)
		if len([]rune(description)) < titleMinDescription || description == t.lastDesc {
			return
		}
		t.turnsSince = 0
		t.pending = true
		p.request(control("generate_session_title", "description", description, "persist", true, "current_title", c.title), func(r controlResponse) {
			if c.autoName != t {
				return
			}
			t.pending = false
			if !r.ok() || c.userRenamed {
				return
			}
			t.lastDesc = description
			var body struct {
				Title string `json:"title"`
			}
			if json.Unmarshal(r.Response, &body) == nil {
				if next := strings.TrimSpace(body.Title); next != "" && next != c.title {
					c.title = next
					c.changed()
				}
			}
		})
		return
	}
	if t.attempts >= titleAttempts {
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
			c.title = strings.TrimSpace(body.Title)
			if c.def().Caps().AutoTitleReeval {
				t.titled = true
				t.turnsSince = 0
				t.lastDesc = description
			} else {
				c.autoName = nil
			}
			c.changed()
		}
	})
}

var (
	errRenameNoSession = locales.Err("errRenameNoSession")
	errRenameNoFile    = locales.Err("errRenameNoFile")
	renameProcessWait  = 20 * time.Second
)

type renameProcessResult struct {
	err     error
	dropped bool
}

type renamePlan struct {
	written string
	session string
	pending <-chan renameProcessResult
}

// startRename 在对话 goroutine 上准备改名：
// 支持经子进程直接落盘的工具（RenameViaProcess，如 Codex）在进程存活时发 rename_session 并交由调用方在 loop 外等待应答，
// 避免双写索引且把子进程错误回传给调用方；其余情况直接写盘并同步通知进程内存态。
func (c *Conversation) startRename(title string) (renamePlan, error) {
	if c.session == "" {
		return renamePlan{}, errRenameNoSession
	}
	file := c.deps.Store.sessionFile(c.session)
	if file == "" || c.deps.Store.Rename == nil {
		return renamePlan{}, errRenameNoFile
	}
	if p := c.proc; p != nil && c.def().Caps().RenameViaProcess {
		clean := sessionproto.CleanTitle(title)
		if clean == "" {
			return renamePlan{}, errors.New("empty title")
		}
		ch := make(chan renameProcessResult, 1)
		p.requestOr(
			control("rename_session", "title", clean, "source", "host", "session_id", c.session),
			func(r controlResponse) {
				if r.ok() {
					ch <- renameProcessResult{}
					return
				}
				ch <- renameProcessResult{err: errors.New(cmp.Or(strings.TrimSpace(r.Error), "rename failed"))}
			},
			func() {
				ch <- renameProcessResult{dropped: true}
			},
		)
		return renamePlan{written: clean, session: c.session, pending: ch}, nil
	}
	written, err := c.renameDisk(title)
	if err != nil {
		return renamePlan{}, err
	}
	return renamePlan{written: written, session: c.session}, nil
}

func (c *Conversation) finishProcessRename(session, written string) {
	if c.session != session {
		return
	}
	c.title = written
	c.autoName = nil
	c.userRenamed = true
	c.changed()
}

// applyExternalTitle 在外部占用解锁重载时同步磁盘上的最新标题与预览；磁盘标题为空时不清空现有标题。
func (c *Conversation) applyExternalTitle(title string, custom bool, preview string) {
	if preview != "" && c.preview == "" {
		c.preview = preview
	}
	clean := strings.TrimSpace(title)
	if clean == "" {
		return
	}
	if clean != c.title {
		c.title = clean
	}
	if custom {
		c.userRenamed = true
		c.autoName = nil
	} else if !c.userRenamed && c.def().Caps().AutoTitleReeval {
		c.autoName = &autoTitle{titled: true}
	} else {
		c.autoName = nil
	}
}

// renameDisk 写会话记录落盘并更新对话标题；进程开着时另发 rename_session 同步进程内存态。
func (c *Conversation) renameDisk(title string) (string, error) {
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

func modelIDOfName(name string) string {
	m := modelName.FindStringSubmatch(name)
	if m == nil {
		return ""
	}
	return "claude-" + strings.ToLower(m[1]) + "-" + strings.ReplaceAll(m[2], ".", "-")
}
