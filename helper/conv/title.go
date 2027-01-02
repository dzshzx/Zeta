package conv

import (
	"cmp"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/dzshzx/Zeta/helper/bridgeproto"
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
type autoTitle struct {
	attempts int
	pending  bool
}

const (
	titleAttempts       = 3
	titleMaxDescription = 1500 // 交给工具起标题的内容最多这么多字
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

// describe 把本次会话的提问和回答交给工具起初始标题。带参数的命令只取任务正文。
func describe(items []*transcript.Item) string {
	s, _ := collectPrefix(items, lastClearIndex(items), titleMaxDescription)
	return s
}

// requestTitle：一轮正常结束后，请支持自动起名的工具起初始标题。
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
		c.autoName = nil
		return
	}
	if t.attempts >= titleAttempts {
		c.autoName = nil
		return
	}
	description := describe(c.r.Items)
	if utf8.RuneCountInString(description) < titleMinDescription {
		return
	}
	t.attempts++
	c.sendTitleGen(t, p, description)
}

func (c *Conversation) sendTitleGen(t *autoTitle, p *process, description string) {
	t.pending = true
	p.requestOr(bridgeproto.ControlRequestBody{
		Action:      bridgeproto.ControlGenerateSessionTitle,
		Description: description,
		Persist:     true,
	}, func(r bridgeproto.ControlResponseBody) {
		if c.autoName != t {
			return
		}
		t.pending = false
		if !r.OK {
			c.autoName = nil
			return
		}
		if c.userRenamed {
			c.autoName = nil
			return
		}
		var body bridgeproto.SessionTitleResult
		if len(r.Result) == 0 || bridgeproto.DecodeControlResult(r, &body) != nil {
			return
		}
		next := strings.TrimSpace(body.Title)
		if next == "" {
			return
		}
		c.title = next
		c.autoName = nil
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
	c.autoName = nil
	c.title = title
	c.changed()
}

// applyLoadedTitle 在首次历史载入完成时恢复标题与预览。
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
		c.autoName = nil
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
	}
	c.autoName = nil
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
			bridgeproto.ControlRequestBody{
				Action:          bridgeproto.ControlRenameSession,
				Title:           clean,
				TargetSessionID: c.session,
			},
			func(r bridgeproto.ControlResponseBody) {
				if r.OK {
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
		p.request(bridgeproto.ControlRequestBody{
			Action:          bridgeproto.ControlRenameSession,
			Title:           written,
			TargetSessionID: c.session,
		}, nil)
	}
	c.applyUserTitle(written)
	return written, nil
}

func (c *Conversation) autoTitleEnabled() bool {
	return c.deps.coreSettings().AutoTitle
}
