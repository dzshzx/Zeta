package conv

import (
	"cmp"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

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

func lastClearIndex(items []*transcript.Item) int {
	for i := len(items) - 1; i >= 0; i-- {
		if items[i].Kind == transcript.KindNotice && items[i].Code == "noticeContextCleared" {
			return i + 1
		}
	}
	return 0
}

func describeItemText(it *transcript.Item) string {
	switch it.Kind {
	case transcript.KindUser:
		return sessionproto.PromptBody(sessionproto.PromptPreview(it.Text))
	case transcript.KindAnswer:
		return strings.TrimSpace(it.Text)
	default:
		return ""
	}
}

func runePrefix(s string, limit int) string {
	if limit <= 0 {
		return ""
	}
	n := 0
	for i := range s {
		if n == limit {
			return s[:i]
		}
		n++
	}
	return s
}

func runeSuffix(s string, limit int) string {
	if limit <= 0 {
		return ""
	}
	total := utf8.RuneCountInString(s)
	if total <= limit {
		return s
	}
	skip := total - limit
	n := 0
	for i := range s {
		if n == skip {
			return s[i:]
		}
		n++
	}
	return ""
}

// collectPrefix 从 items[start:] 正向拼接有效正文，最多收集 limit 个 rune；truncated 表示是否超出 limit。
func collectPrefix(items []*transcript.Item, start, limit int) (string, bool) {
	var b strings.Builder
	count := 0
	for i := start; i < len(items); i++ {
		text := describeItemText(items[i])
		if text == "" {
			continue
		}
		if count > 0 {
			if count+2 > limit {
				return strings.TrimSpace(b.String()), true
			}
			b.WriteString("\n\n")
			count += 2
		}
		rc := utf8.RuneCountInString(text)
		if count+rc > limit {
			b.WriteString(runePrefix(text, limit-count))
			return strings.TrimSpace(b.String()), true
		}
		b.WriteString(text)
		count += rc
	}
	return strings.TrimSpace(b.String()), false
}

// collectSuffix 从 items[start:] 末尾逆序提取最多 limit 个 rune 的最新正文。
func collectSuffix(items []*transcript.Item, start, limit int) string {
	var chunks []string
	count := 0
	for i := len(items) - 1; i >= start && count < limit; i-- {
		text := describeItemText(items[i])
		if text == "" {
			continue
		}
		if count > 0 {
			if count+2 >= limit {
				break
			}
			chunks = append(chunks, "\n\n")
			count += 2
		}
		rc := utf8.RuneCountInString(text)
		if count+rc > limit {
			chunks = append(chunks, runeSuffix(text, limit-count))
			break
		}
		chunks = append(chunks, text)
		count += rc
	}
	slices.Reverse(chunks)
	return strings.TrimSpace(strings.Join(chunks, ""))
}

// describe 把本次会话的提问和回答交给工具起初始标题。带参数的命令只取任务正文。
func describe(items []*transcript.Item) string {
	s, _ := collectPrefix(items, lastClearIndex(items), titleMaxDescription)
	return s
}

// describeWindow 为长对话重评拼接首尾窗口：超过上限时保留开头与最新段落，确保主题转移能被看到。
func describeWindow(items []*transcript.Item) string {
	start := lastClearIndex(items)
	full, truncated := collectPrefix(items, start, titleMaxDescription)
	if !truncated {
		return full
	}
	const sep = "\n…\n"
	tailLen := titleMaxDescription - titleReevalHead - len([]rune(sep))
	head := strings.TrimSpace(runePrefix(full, titleReevalHead))
	tail := collectSuffix(items, start, tailLen)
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
	if len(c.options) == 0 || !c.autoTitleEnabled() {
		if !t.titled {
			c.autoName = nil
		}
		return
	}
	reeval := t.titled
	if reeval {
		if !c.def().Caps().AutoTitleReeval {
			c.autoName = nil
			return
		}
		t.turnsSince++
		if t.turnsSince < titleReevalTurns {
			return
		}
	} else if t.attempts >= titleAttempts {
		c.autoName = nil
		return
	}
	description := describe(c.r.Items)
	if reeval {
		description = describeWindow(c.r.Items)
		if description == t.lastDesc {
			return
		}
	}
	if utf8.RuneCountInString(description) < titleMinDescription {
		return
	}
	if reeval {
		t.turnsSince = 0
	} else {
		t.attempts++
	}
	c.sendTitleGen(t, p, description, reeval)
}

func (c *Conversation) sendTitleGen(t *autoTitle, p *process, description string, reeval bool) {
	t.pending = true
	fields := []any{"description", description, "persist", true}
	if reeval {
		fields = append(fields, "current_title", c.title)
	}
	p.requestOr(control("generate_session_title", fields...), func(r controlResponse) {
		if c.autoName != t {
			return
		}
		t.pending = false
		if !r.ok() {
			if !reeval {
				c.autoName = nil
			}
			return
		}
		if c.userRenamed {
			c.autoName = nil
			return
		}
		var body struct {
			Title string `json:"title"`
		}
		if json.Unmarshal(r.Response, &body) != nil {
			return
		}
		next := strings.TrimSpace(body.Title)
		if reeval {
			t.lastDesc = description
			if next != "" && next != c.title {
				c.title = next
				c.changed()
			}
			return
		}
		if next == "" {
			return
		}
		c.title = next
		if c.def().Caps().AutoTitleReeval {
			t.titled = true
			t.turnsSince = 0
			t.lastDesc = description
		} else {
			c.autoName = nil
		}
		c.changed()
	}, func() {
		if c.autoName == t {
			t.pending = false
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

func (c *Conversation) renameTarget() (string, error) {
	if c.session == "" {
		return "", errRenameNoSession
	}
	file := c.deps.Store.sessionFile(c.session)
	if file == "" || c.deps.Store.Rename == nil {
		return "", errRenameNoFile
	}
	return file, nil
}

// applyUserTitle 统一提交用户手动改名后的标题状态并推送变更。
func (c *Conversation) applyUserTitle(written string) {
	c.title = written
	c.autoName = nil
	c.userRenamed = true
	c.changed()
}

// applyProcessTitle 统一收口底层进程推送的 session_title_changed。
func (c *Conversation) applyProcessTitle(title string) {
	if c.def().Caps().AutoTitleReeval {
		c.autoName = &autoTitle{titled: true}
	} else {
		c.autoName = nil
	}
	c.title = title
	c.changed()
}

// applyLoadedTitle 在首次历史载入完成时恢复标题、预览与自动重评资格。
func (c *Conversation) applyLoadedTitle(title string, custom bool, preview string) {
	clean := strings.TrimSpace(title)
	if c.title == "" {
		c.title, c.preview = clean, cmp.Or(preview, c.preview)
	}
	if custom {
		c.userRenamed = true
		c.autoName = nil
		return
	}
	if clean != "" {
		if !c.userRenamed && c.def().Caps().AutoTitleReeval {
			c.autoName = &autoTitle{titled: true}
		} else {
			c.autoName = nil
		}
	}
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
	c.title = clean
	if custom {
		c.userRenamed = true
		c.autoName = nil
	} else if !c.userRenamed && c.def().Caps().AutoTitleReeval {
		c.autoName = &autoTitle{titled: true}
	} else {
		c.autoName = nil
	}
}

// startRename 在对话 goroutine 上准备改名：
// 支持经子进程直接落盘的工具（RenameViaProcess，如 Codex）在进程存活时发 rename_session 并交由调用方在 loop 外等待应答，
// 避免双写索引且把子进程错误回传给调用方；其余情况直接写盘并同步通知进程内存态。
func (c *Conversation) startRename(title string) (renamePlan, error) {
	file, err := c.renameTarget()
	if err != nil {
		return renamePlan{}, err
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
	written, err := c.renameDiskAt(file, title)
	if err != nil {
		return renamePlan{}, err
	}
	return renamePlan{written: written, session: c.session}, nil
}

func (c *Conversation) finishProcessRename(session, written string) {
	if c.session != session {
		return
	}
	c.applyUserTitle(written)
}

// renameDisk 写会话记录落盘并更新对话标题；进程开着时另发 rename_session 同步进程内存态。
func (c *Conversation) renameDisk(title string) (string, error) {
	file, err := c.renameTarget()
	if err != nil {
		return "", err
	}
	return c.renameDiskAt(file, title)
}

func (c *Conversation) renameDiskAt(file, title string) (string, error) {
	written, err := c.deps.Store.Rename(file, title)
	if err != nil {
		return "", err
	}
	if p := c.proc; p != nil {
		p.request(control("rename_session", "title", written, "source", "host", "session_id", c.session), nil)
	}
	c.applyUserTitle(written)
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
