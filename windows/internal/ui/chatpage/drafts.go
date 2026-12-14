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

// 改写提交后编辑框会清空，随后输入的是下一条消息。切走和关窗都要保留它和编辑前的草稿。
func (p *chatPane) draftView() (text string, images []*comp.InlineImage, files []*comp.QueuedFile) {
	e := p.acts.editing
	if e == nil {
		return p.draft, p.att.Images, p.att.Files
	}
	saved := e.saved
	text, images, files = saved.Text, saved.Att.Images, saved.Att.Files
	if e.submitting {
		text = comp.MergePutBackText(text, p.draft)
		if len(p.att.Images) > 0 {
			images = slices.Concat(images, p.att.Images)
		}
		if len(p.att.Files) > 0 {
			files = slices.Concat(files, p.att.Files)
		}
	}
	return text, images, files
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
	snap := p.snapshot()
	if e := p.acts.editing; e != nil && e.submitting {
		snap.Text, snap.Att.Images, snap.Att.Files = p.draftView()
		switch {
		case snap.Text == e.saved.Text:
			snap.Editor = e.saved.Editor
		case snap.Text != p.draft:
			// 两段都有正文时，把光标留在后写的那一段，并保留折叠标签。
			snap.Editor = joinedEditor(e.saved.Editor, snap.Editor, snap.Text)
		}
	}
	a.draftBook().Leave(draftKey(p), p.src.Backend, snap, a.now())
}

func joinedEditor(before, after any, text string) any {
	prev, ok := before.(savedEditor)
	next, hasNext := after.(savedEditor)
	if !ok || !hasNext {
		return nil
	}
	prefix := prev.text.Append("\n", richtext.Attributes{})
	next.text = prefix.Insert(prefix.Len(), next.text)
	if promptText(next.text) != text {
		// 相邻列表和代码块可能合并，遇到这种情况按保存的原文重新排版。
		return nil
	}
	next.anchor += prefix.Len()
	next.caret += prefix.Len()
	return next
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
	text, images, files := p.draftView()
	a.draftBook().Track(draftKey(p), text, images, files, a.now())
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
		s.Text = comp.MergePutBackText(m.Text, s.Text)
		s.Att = att.Snapshot()
		body := restoreDraftText(s.Text)
		s.Editor = savedEditor{text: body, anchor: body.Len(), caret: body.Len(), sendError: failure}
		return s
	}
	p := a.pane
	if p == nil || p != from && (key == "" || draftKey(p) != key || p.src.Backend != backend) {
		a.draftBook().UpdateInactive(key, backend, a.now(), merge)
		return
	}
	if editing := p.acts.editing; editing != nil && editing != rewrite {
		editing.saved = merge(editing.saved)
		return
	}
	p.failed = failure
	p.putBack(m)
}
