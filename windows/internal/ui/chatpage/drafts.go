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

// draftBook 取窗口的草稿簿，头一次用时从设置目录读出来。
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

// draftKey 是窗格 p 的草稿记在哪（复用 hub/composer.DraftKey）。
func draftKey(p *chatPane) string {
	return comp.DraftKey(p.src.Session.ID, p.state.Session, len(p.list.Items()))
}

// draftView 返回输入栏里算作草稿的只读视图（不做切片克隆）：编辑消息时是开始编辑前的，编辑中的字不当草稿。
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

// leaveDraft 在聊天窗格离开对话 p 之前收起它的草稿（正在编辑的消息不要了，输入栏放回编辑前的样子），有没存的改动马上存盘。
func (a *Page) leaveDraft(p *chatPane) {
	if p == nil {
		return
	}
	p.cancelEdit()
	a.keepQuestions(p.questionKey(), p.asyncForm)
	p.att.BumpGen()
	a.draftBook().Leave(draftKey(p), p.src.Backend, p.snapshot(), a.now())
}

// enterDraft 把对话 p 的草稿放回它的输入栏（窗格刚建好、还是空的时候调）。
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

// trackDraft 每一帧看一眼正显示的对话 p 的草稿：记的地方换了（新对话拿到了会话号）就挪过去，样子变了就记下、等着存盘。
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

// SaveDraftsWhenDue 在每一帧末尾看草稿该不该存盘：样子变了以后停下 hub/composer.DraftSaveDelay 才存，还没到时到点再画一帧。
func (a *Page) SaveDraftsWhenDue(c *ui.Context) {
	b := a.drafts
	if b == nil {
		return
	}
	if wait := b.PollSave(c.Now()); wait > 0 {
		c.After(wait)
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
