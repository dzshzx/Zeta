package chatpage

import (
	"cmp"
	"log"
	"slices"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/helper/coreapi"
	comp "github.com/dzshzx/Zeta/hub/composer"
	clientlocales "github.com/dzshzx/Zeta/hub/locales"
	"github.com/dzshzx/Zeta/hub/settings"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/richtext"
)

func (a *Page) draftBook() *comp.DraftBook {
	if a.drafts == nil {
		store, err := settings.OpenDrafts(a.hub.Settings().DraftsDir())
		if err != nil {
			log.Printf("zeta: 读草稿：%v", err)
		}
		a.drafts = comp.NewDraftBook(comp.DraftBookOptions{
			Store:  store,
			Runner: a.composerRunner(),
		})
	}
	return a.drafts
}

func draftKey(p *chatPane) string {
	return comp.DraftKey(p.src.Session.ID, p.state.Session, len(p.list.Items()))
}

// 改写时保留原草稿。提交后在输入框里写的是下一条消息，失败重试时它暂存在 next。
func (p *chatPane) draftToKeep(s comp.DraftSnapshot) comp.DraftSnapshot {
	e := p.acts.editing
	if e == nil {
		return s
	}
	if !e.submitting {
		if e.next == nil {
			return e.saved
		}
		s = *e.next
	}
	if len(e.saved.Att.Images) != 0 {
		s.Att.Images = slices.Concat(e.saved.Att.Images, s.Att.Images)
	}
	if len(e.saved.Att.Files) != 0 {
		s.Att.Files = slices.Concat(e.saved.Att.Files, s.Att.Files)
	}
	prependDraftText(&s, e.saved)
	return s
}

type sessionKey struct{ backend, session string }

// 阅读位置优先用从侧栏打开时的会话号。重新进入时设备可能还未返回会话状态。
func (p *chatPane) readingKey() sessionKey {
	return sessionKey{p.src.Backend, cmp.Or(p.src.Session.ID, p.state.Session)}
}

func (p *chatPane) questionKey() sessionKey {
	return sessionKey{p.src.Backend, cmp.Or(p.state.Session, p.src.Session.ID, p.convID)}
}

func (a *Page) keepQuestions(key sessionKey, f promptForm) {
	if f.id == "" {
		return
	}
	if a.questionDrafts == nil {
		a.questionDrafts = make(map[sessionKey]promptForm)
	}
	a.questionDrafts[key] = f
}

// richtext.Text 不会随文档继续编辑而改变。切换会话或暂时编辑已发消息时，只保存正文和选区，不带走撤销历史。
type savedEditor struct {
	text          richtext.Text
	anchor, caret int
	sendError     error
}

func editorAtEnd(text string) savedEditor {
	body := restoreDraftText(text)
	return savedEditor{text: body, anchor: body.Len(), caret: body.Len()}
}

func (p *chatPane) snapshot() comp.DraftSnapshot {
	p.syncDraft()
	snap := comp.DraftSnapshot{Text: p.draft, Att: p.att.Snapshot()}
	if p.draft != "" {
		anchor, caret := p.input.doc.Selection()
		snap.Editor = savedEditor{text: p.input.doc.Text(), anchor: anchor, caret: caret}
	}
	return snap
}

func (p *chatPane) restore(s comp.DraftSnapshot) {
	p.restoreEditor(s)
	p.att.RestoreSnapshot(s.Att)
}

func (p *chatPane) restoreEditor(s comp.DraftSnapshot) {
	p.draft = s.Text
	if v, ok := s.Editor.(savedEditor); ok {
		p.input.doc.SetText(v.text)
		p.input.doc.SetSelection(v.anchor, v.caret)
		p.input.source = s.Text
		if v.sendError != nil {
			p.failed = v.sendError
		}
	}
}

func (a *Page) leaveDraft(p *chatPane) {
	if p == nil {
		return
	}
	p.cancelEdit()
	a.keepQuestions(p.questionKey(), p.asyncForm)
	p.att.BumpGen()
	snap := p.draftToKeep(p.snapshot())
	a.draftBook().Leave(draftKey(p), p.src.Backend, snap, a.now())
}

// 两段都有正文时，把选区留在后写的那一段，并保留折叠标签。
func prependDraftText(s *comp.DraftSnapshot, before comp.DraftSnapshot) {
	if before.Text == "" {
		return
	}
	s.Text = comp.MergePutBackText(before.Text, s.Text)
	if s.Text == before.Text {
		s.Editor = before.Editor
		return
	}
	prev, ok := before.Editor.(savedEditor)
	next, hasNext := s.Editor.(savedEditor)
	s.Editor = nil
	if !ok || !hasNext {
		return
	}
	prefix := prev.text.Append("\n", richtext.Attributes{})
	next.text = prefix.Insert(prefix.Len(), next.text)
	if promptText(next.text) != s.Text {
		// 相邻列表和代码块可能合并，遇到这种情况按保存的原文重新排版。
		return
	}
	next.anchor += prefix.Len()
	next.caret += prefix.Len()
	s.Editor = next
}

func (a *Page) enterDraft(p *chatPane) {
	key := p.questionKey()
	p.asyncForm = a.questionDrafts[key]
	delete(a.questionDrafts, key)
	text, restored := a.draftBook().Enter(draftKey(p), p.src.Backend, &p.att, comp.RestoreOptions{
		RestoreEditor: p.restoreEditor,
		BuildThumb:    decodeDraftThumb,
		CheckPath:     a.hub.PathChecker(p.src.Backend),
		StillValid:    func() bool { return a.pane == p && p.acts.editing == nil },
	})
	if restored {
		p.draft = text
	}
}

func (a *Page) trackDraft(p *chatPane) {
	s := p.draftToKeep(comp.DraftSnapshot{
		Text: p.draft,
		Att:  comp.AttachmentSnapshot{Images: p.att.Images, Files: p.att.Files},
	})
	a.draftBook().Track(draftKey(p), s.Text, s.Att.Images, s.Att.Files, a.now())
}

// ForgetDrafts 清掉已删除会话 ids 在内存与盘上的草稿（删会话成功后的 gone 回调，hub.Delete 在主线程上调它）。
// 若盘上草稿有变化，排一次后台写盘并返回等待写完的函数；否则返回 nil。
func (a *Page) ForgetDrafts(ids []string) (wait func()) {
	if len(ids) == 0 {
		return nil
	}
	for key := range a.reading {
		if slices.Contains(ids, key.session) {
			delete(a.reading, key)
		}
	}
	for key := range a.questionDrafts {
		if slices.Contains(ids, key.session) {
			delete(a.questionDrafts, key)
		}
	}
	return a.draftBook().Forget(ids)
}

// SaveDraftsWhenDue 在草稿或附件变化后安排写盘。输入停下 DraftSaveDelay 后只唤醒一次。
func (a *Page) SaveDraftsWhenDue() {
	if a.drafts == nil {
		return
	}
	c := ui.Current()
	if wait := a.drafts.PollSave(c.Now()); wait > 0 && a.cancelDraftSave == nil {
		a.cancelDraftSave = c.After(wait, func() {
			a.cancelDraftSave = nil
			a.SaveDraftsWhenDue()
		})
	}
}

// SaveDrafts 马上把正显示的对话的草稿存盘，等写完才返回（关窗口时）。
func (a *Page) SaveDrafts() {
	b := a.drafts
	if b == nil {
		return
	}
	if a.pane != nil {
		a.trackDraft(a.pane)
	}
	b.FlushSync()
}

// RowDraft 是侧栏会话 s 没发出的草稿的一行预览（复用 hub/composer.DraftBook.RowPreview）。
func (a *Page) RowDraft(s hostlink.Session) (preview string, ok bool) {
	return a.draftBook().RowPreview(s.ID)
}

// 等待发送期间用户可能切走，也可能又打开同一会话或开始编辑另一条消息。
// 只向原会话补回内容，保留等待时写下的新草稿和已添加的附件。
func (a *Page) failedSend(from *chatPane, m coreapi.Message, rewrite *edit, err error) {
	failure := clientlocales.Wrap(err, locales.CommonSendFailed)
	key, backend := draftKey(from), from.src.Backend
	merge := func(s comp.DraftSnapshot) comp.DraftSnapshot {
		var att comp.Attachments
		att.RestoreSnapshot(s.Att)
		att.PutBack(m, decodeDraftThumb)
		s.Att = att.Snapshot()
		prependDraftText(&s, comp.DraftSnapshot{Text: m.Text, Editor: editorAtEnd(m.Text)})
		editor, ok := s.Editor.(savedEditor)
		if !ok {
			editor = editorAtEnd(s.Text)
		}
		editor.sendError = failure
		s.Editor = editor
		return s
	}
	p := a.pane
	if p == nil || p != from && (key == "" || draftKey(p) != key || p.src.Backend != backend) {
		a.draftBook().UpdateInactive(key, backend, a.now(), merge)
		return
	}
	if editing := p.acts.editing; editing != nil {
		if editing != rewrite {
			editing.saved = merge(editing.saved)
			return
		}
		next := p.snapshot()
		editing.next = &next
		p.restore(comp.DraftSnapshot{})
		p.failed = failure
		p.putBack(m)
		return
	}
	p.restore(merge(p.snapshot()))
}
