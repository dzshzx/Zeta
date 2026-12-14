package chatpage

import (
	"cmp"
	"log"
	"slices"

	"github.com/dzshzx/Zeta/client/hostlink"
	comp "github.com/dzshzx/Zeta/hub/composer"
	"github.com/dzshzx/Zeta/hub/settings"
	"github.com/egoist/mygo/ui"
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

func (p *chatPane) draftView() (text string, images []*comp.InlineImage, files []*comp.QueuedFile) {
	if e := p.acts.editing; e != nil {
		return e.saved.Text, e.saved.Att.Images, e.saved.Att.Files
	}
	return p.draft, p.att.Images, p.att.Files
}

type questionDraftKey struct{ backend, session string }

func (p *chatPane) questionKey() questionDraftKey {
	return questionDraftKey{p.src.Backend, cmp.Or(p.state.Session, p.src.Session.ID, p.convID)}
}

func (a *Page) keepQuestions(key questionDraftKey, f promptForm) {
	if f.id == "" {
		return
	}
	if a.questionDrafts == nil {
		a.questionDrafts = make(map[questionDraftKey]promptForm)
	}
	a.questionDrafts[key] = f
}

func (a *Page) leaveDraft(p *chatPane) {
	if p == nil {
		return
	}
	p.cancelEdit()
	a.keepQuestions(p.questionKey(), p.asyncForm)
	p.att.BumpGen()
	a.draftBook().Leave(draftKey(p), p.src.Backend, p.snapshot(), a.now())
}

func (a *Page) enterDraft(p *chatPane) {
	key := p.questionKey()
	p.asyncForm = a.questionDrafts[key]
	delete(a.questionDrafts, key)
	text, restored := a.draftBook().Enter(draftKey(p), p.src.Backend, &p.att, comp.RestoreOptions{
		BuildThumb: decodeDraftThumb,
		CheckPath:  a.hub.PathChecker(p.src.Backend),
		StillValid: func() bool { return a.pane == p && p.acts.editing == nil },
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
