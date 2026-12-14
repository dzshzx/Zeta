package chatpage

import (
	"context"
	"strings"
	"sync"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/hub/chat"
	"github.com/dzshzx/Zeta/hub/chat/items"
	comp "github.com/dzshzx/Zeta/hub/composer"
	clientlocales "github.com/dzshzx/Zeta/hub/locales"
	"github.com/dzshzx/Zeta/hub/settings"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/chatview"
	"github.com/dzshzx/Zeta/windows/internal/ui/viewstate"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// 聊天页的消息操作（同手机版 MessageActions.kt）：
//   - 用户消息右键：复制、收藏为常用指令、编辑、还原代码，删除单独一组。编辑时原文和附件放回输入栏，被编辑的消息描边、之后的内容先藏起来，
//     发出后替换（conv.rewrite）；输入栏上方一条提示，× 取消编辑，输入栏放回开始编辑前的样子。
//   - 一轮最后一段回答下面：复制、重新生成、删除、分支；最后一轮还在进行时不出现，别的事在进行时（can_rewind 为假）变灰。
// 各轮能做什么（能不能编辑、分支，操作排挂在哪一项下面）由核心算好放在用户条目上，这里照着显示。
// 重新生成、删除、还原代码先确认；这条消息之后改过文件时（conv.code_changes），重新生成、删除可以同时还原代码，
// 还原代码可以同时删除这一轮。重新生成由核心照原消息重发（resend）。分支由中枢做（hub.Fork），聊天窗格换到新对话。
// 核心没做成时照它的提示显示在输入栏上方。

type msgActions struct {
	editing *edit // 正在编辑的那一轮
}

type edit struct {
	user          items.Item
	later         int
	saved         comp.DraftSnapshot
	next          *comp.DraftSnapshot // 改写失败时暂存等待期间输入的下一条，重试时不带上它
	loadingImages bool
	submitting    bool
}

func (e *edit) pending() bool { return e != nil && (e.loadingImages || e.submitting) }

type confirmKind int

const (
	confirmRegenerate confirmKind = iota
	confirmDrop
	confirmRestore
)

type confirm struct {
	kind  confirmKind
	user  items.Item
	later int
	open  bool
	// asked：核心答过了（changes 为 nil 是没有可还原的）；failed 是没问成的原因。
	asked   bool
	changes *coreapi.CodeChanges
	failed  string
	// code：重新生成、删除时同时还原代码；drop：还原代码时同时删除这一轮。
	code, drop bool
}

func (a *Page) syncMessageActions(p *chatPane) {
	p.list.Editing = ""
	if x := p.acts.editing; x != nil {
		p.list.Editing = x.user.ID
	}
}

func (a *Page) messageCallbacks(p *chatPane) {
	p.list.FormatPrompt = formattedDraft
	p.list.UserMenu = func(m *ui.Menu, user items.Item, later int) { a.userMenu(m, p, user, later) }
	p.list.Actions = func(user items.Item, later int) { a.roundActions(p, user, later) }
}

func (p *chatPane) canRewind() bool {
	return p.connected && p.state.CanRewind && p.acts.editing == nil
}

// userMenu 是用户消息右键菜单里「复制」后面的项：收藏为常用指令；编辑、还原代码、删除在 Claude Code 认得这条消息时才有。
// later 是它之后还有几轮。
func (a *Page) userMenu(m *ui.Menu, p *chatPane, it items.Item, later int) {
	c := ui.Current()
	m.Item(locales.MessageSaveAsPrompt()).OnClick(viewstate.Action(func() {
		c.Toast(a.saveMessage(it.Text))
	}))
	if !it.Rewindable {
		return
	}
	off := !p.canRewind()
	m.Item(locales.CommonEdit()).Disabled(off).OnClick(viewstate.Action(func() {
		a.beginEdit(p, it, later)
	}))
	m.Item(locales.MessageRestoreCode()).Disabled(off).OnClick(viewstate.Action(func() {
		a.ask(p, confirmRestore, it, later)
	}))
	m.Separator()
	m.Item(locales.CommonDelete()).Disabled(off).Danger().OnClick(viewstate.Action(func() {
		a.ask(p, confirmDrop, it, later)
	}))
}

// saveMessage 把自己发过的一条消息收藏为常用指令（同手机版 PromptsUi.saveMessage）：直接存、放最前面，不弹编辑框；
// 同样的内容存过就不再存。返回要告诉用户的一句（弹个 toast）。
func (a *Page) saveMessage(text string) string {
	list := a.hub.Prompts()
	if settings.HasSamePrompt(list, text) {
		return locales.MessagePromptExists()
	}
	if why := settings.PromptProblem(list, "", text, ""); why != "" {
		return why
	}
	if err := a.hub.SetPrompts(settings.AddPrompt(list, newPromptID(), "", text)); err != nil {
		return locales.MessagePromptSaveFailed(err.Error())
	}
	return locales.MessagePromptSaved()
}

func (a *Page) roundActions(p *chatPane, user items.Item, later int) {
	type availability struct{ show, enabled bool }
	ui.DynamicOn(viewstate.Bind(func() availability {
		return availability{later != 0 || !p.state.Busy && !p.state.Rewinding, p.canRewind()}
	}), func(state availability) {
		if !state.show {
			return
		}
		on := state.enabled
		if user.Rewindable {
			chatview.ActionButton(widget.IconRefresh, locales.MessageRegenerate(), on).OnClick(viewstate.Action(func() { a.ask(p, confirmRegenerate, user, later) }))
			chatview.ActionButton(widget.IconDelete, locales.MessageDeleteRound(), on).OnClick(viewstate.Action(func() { a.ask(p, confirmDrop, user, later) }))
		}
		if user.Forkable {
			chatview.ActionButton(widget.IconBranch, locales.MessageFork(), on).OnClick(viewstate.Action(func() {
				p.failed = nil
				a.hub.Fork(context.Background(), p.convID, user.RoundLast, func(_ string, err error) {
					if err != nil {
						p.fail(err)
					}
				})
			}))
		}
	})
}

func (a *Page) ask(p *chatPane, kind confirmKind, user items.Item, later int) {
	cf := &confirm{kind: kind, user: user, later: later, open: true, code: true}
	p.prepareModal()
	p.dialog.openConfirm(cf)
	done := func(changes *coreapi.CodeChanges, err error) {
		cf.asked, cf.changes = true, changes
		if err != nil {
			cf.failed = err.Error()
		}
	}
	a.hub.RunOnConvThen(p.convID, func(ctx context.Context, conv *chat.Conversation) func() {
		changes, err := conv.CodeChanges(ctx, user.ID)
		return func() { done(changes, err) }
	}, func(err error) { done(nil, err) })
}

func (a *Page) confirmed(cf *confirm) {
	target := cf.user.ID
	withCode := cf.changes != nil && cf.code
	switch cf.kind {
	case confirmRestore:
		drop := cf.drop
		a.act(func(ctx context.Context, conv *chat.Conversation) error {
			return conv.RestoreCode(ctx, target, drop)
		})
	case confirmDrop:
		a.act(func(ctx context.Context, conv *chat.Conversation) error {
			if withCode {
				return conv.RestoreCode(ctx, target, true)
			}
			return conv.Drop(ctx, target)
		})
	case confirmRegenerate:
		// 原样重发这一轮的提问：文字、图片和附件路径都由核心从那条消息取
		a.act(func(ctx context.Context, conv *chat.Conversation) error {
			return a.hub.RegenerateUser(ctx, conv, target, withCode)
		})
	}
}

// reattach 把消息里的图还原成能再发出去的附件（几张同时取，顺序照旧，图片文件的缩小图带着 Original），返回取回来的和
// 取不回来的张数。阻塞，在后台调用。
func reattach(list []items.Image, load func(file, ref string, maxEdge, minEdge int) ([]byte, error), loadInline func(key string) ([]byte, error)) ([]coreapi.Image, int) {
	got := make([]*coreapi.Image, len(list))
	var wg sync.WaitGroup
	for i, im := range list {
		wg.Go(func() {
			data, err := chatview.ImageBytes(im, load, loadInline)
			if kind := sessionproto.ImageMime(data); err == nil && kind != "" {
				got[i] = &coreapi.Image{MediaType: kind, Data: data, Original: im.Original}
			}
		})
	}
	wg.Wait()
	var out []coreapi.Image
	for _, im := range got {
		if im != nil {
			out = append(out, *im)
		}
	}
	return out, len(list) - len(out)
}

func (a *Page) beginEdit(p *chatPane, user items.Item, later int) {
	if !p.canRewind() {
		return
	}
	x := &p.acts
	x.editing = &edit{user: user, later: later, saved: p.snapshot()}
	p.restore(comp.DraftSnapshot{})
	p.putBack(coreapi.Message{Text: user.Text, Files: user.Files})
	if len(user.Images) == 0 {
		return
	}
	editing, load, loadInline := x.editing, a.hub.ImageLoader(p.src.Backend), p.list.LoadInlineImage
	editing.loadingImages = true
	a.async(func() func() {
		images, lost := reattach(user.Images, load, loadInline)
		return func() {
			if x.editing != editing {
				return
			}
			editing.loadingImages = false
			p.putBack(coreapi.Message{Images: images})
			if lost > 0 {
				p.failed = clientlocales.Err(locales.MessageImagesLost)
			}
		}
	})
}

func (p *chatPane) cancelEdit() {
	x := &p.acts
	if x.editing == nil || x.editing.submitting {
		return
	}
	saved := p.draftToKeep(comp.DraftSnapshot{})
	x.editing = nil
	p.att.CancelUploads()
	p.restore(saved)
}

// submitEdit 发出改好的消息（输入栏的 text 和附件）：剪掉被编辑的那条和之后的，再发它。现在还不能改（这一轮没结束之类）时
// 不发，返回 false，字留在输入栏。等发送成功再清理编辑态，失败时保持编辑态与编辑前暂存的草稿。
func (a *Page) submitEdit(p *chatPane, text string, clear func()) bool {
	editing := p.acts.editing
	if editing == nil || editing.pending() {
		return false
	}
	if !p.connected || !p.state.CanRewind {
		p.failed = clientlocales.Err(locales.MessageWaitRound)
		return false
	}
	target := editing.user.ID
	m := coreapi.Message{Text: text, Images: p.att.Pictures(), Files: p.att.Entries()}
	if clear != nil {
		clear()
	}
	p.att.Clear()
	if editing.next != nil {
		p.restore(*editing.next)
		editing.next = nil
	}
	editing.submitting = true
	p.list.ScrollToEnd()
	p.failed = nil
	done := func(err error) {
		if p.acts.editing != editing {
			return
		}
		editing.submitting = false
		if err != nil {
			a.failedSend(p, m, editing, err)
			return
		}
		p.acts.editing = nil
	}
	a.hub.RunOnConv(context.Background(), p.convID, func(ctx context.Context, conv *chat.Conversation) error {
		return a.hub.RewriteUser(ctx, conv, target, coreapi.Outgoing{Text: m.Text, Images: m.Images, Files: m.Files})
	}, done)
	return true
}

func (a *Page) editStrip(p *chatPane) {
	r := p.acts.editing
	if r == nil {
		return
	}
	ui.Show(viewstate.Bind(func() bool { return !p.find.open && !p.editorExpanded && !r.submitting }), func() {
		ui.Shortcut(0, ui.KeyEscape, viewstate.Action(p.cancelEdit))
	})
	k := widget.Of()
	ui.Row().Style(s.Width(s.Fill), s.MinHeight(widget.DockRowHeight), s.Padding(0, stripEdgeX, 0, stripContentX), s.Gap(6), s.Align(s.Center)).Children(func() {
		ui.Icon(widget.IconEdit).Style(s.Width(14), s.Height(14), s.TextColor(k.PrimaryText))
		ui.Text(locales.MessageEditing()).Style(s.FontSize(widget.SizeBodyS), s.FontWeight(s.Weight(widget.WeightLabel)), s.TextColor(k.PrimaryText))
		hint := locales.MessageEditHint()
		if r.later > 0 {
			hint = locales.MessageEditHintLater()
		}
		ui.Text(hint).Style(s.FontSize(widget.SizeBodyS), s.TextColor(k.Secondary), s.SingleLine(true), s.Ellipsis("…"), s.Grow(1), s.MinWidth(0), s.Margin(0, 0, 0, 2))
		widget.FlatButtonTip(widget.IconClose, locales.MessageCancelEdit(), widget.FlatSM, widget.FlatIconSM, 4).Disabled(viewstate.Bind(func() bool { return r.submitting })).OnClick(viewstate.Action(p.cancelEdit))
	})
}

func (a *Page) messageDialogs(p *chatPane) {
	cf := p.dialog.confirmState()
	if cf == nil {
		return
	}
	closeDialog := p.dialog.close
	widget.Dialog(&cf.open, func() {
		type details struct {
			asked, code, drop bool
			changes           *coreapi.CodeChanges
			failed            string
		}
		chatBranch(func() details { return details{cf.asked, cf.code, cf.drop, cf.changes, cf.failed} }, func() {
			title, summary, button := confirmTexts(cf)
			widget.DialogTitle(title, summary)
			if cf.kind == confirmRestore && cf.changes != nil {
				ui.Box().Style(s.Width(s.Fill), s.Padding(0, widget.DialogPadding, 8, widget.DialogPadding)).Children(func() {
					changedFiles(cf.changes, p.state.Cwd)
				})
			}
			switch {
			case cf.changes == nil:
			case cf.kind == confirmRestore:
				label := locales.MessageAlsoDropRound()
				if cf.later > 0 {
					label = locales.MessageAlsoDropLater()
				}
				widget.Choice(label, "", widget.MarkCheck, cf.drop).OnClick(viewstate.Action(func() { cf.drop = !cf.drop }))
			default:
				widget.Choice(locales.MessageAlsoRestoreCode(), "", widget.MarkCheck, cf.code).OnClick(viewstate.Action(func() { cf.code = !cf.code }))
			}
			widget.ButtonBar(func() {
				if cf.kind == confirmRestore && cf.asked && cf.changes == nil {
					widget.DialogButton(locales.CommonGotIt(), widget.Recommend).OnClick(viewstate.Action(closeDialog))
					return
				}
				widget.DialogButton(locales.CommonCancel(), widget.Plain).OnClick(viewstate.Action(closeDialog))
				style := widget.Destructive
				if cf.kind == confirmRegenerate {
					style = widget.Recommend
				}
				widget.DialogButton(button, style).Disabled(cf.kind == confirmRestore && cf.changes == nil).OnClick(viewstate.Action(func() {
					closeDialog()
					a.confirmed(cf)
				}))
			})
		})
	}, closeDialog)
}

func confirmTexts(cf *confirm) (title, summary, button string) {
	later := cf.later
	files := ""
	if ch := cf.changes; ch != nil {
		files = locales.MessageFilesChanged(len(ch.Files), ch.Insertions, ch.Deletions)
	}
	switch cf.kind {
	case confirmRegenerate:
		title, button = locales.MessageRegenerateTitle(), locales.MessageRegenerate()
		summary = locales.MessageRegenerateSummary()
		if later > 0 {
			summary = locales.MessageRegenerateSummaryLater(later)
		}
	case confirmDrop:
		title, button = locales.MessageDropTitle(), locales.CommonDelete()
		summary = locales.MessageDropSummary()
		if later > 0 {
			summary = locales.MessageDropSummaryLater(later)
		}
	case confirmRestore:
		title, button = locales.MessageRestoreTitle(), locales.MessageRestore()
		switch {
		case cf.failed != "":
			return title, locales.MessageRestoreCheckFailed(cf.failed), button
		case !cf.asked:
			return title, locales.MessageRestoreChecking(), button
		case cf.changes == nil:
			return title, locales.MessageRestoreNothing(), button
		}
		return title, locales.MessageRestoreSummary(files), button
	}
	if files != "" {
		summary += "\n" + files
	}
	return title, summary, button
}

func changedFiles(ch *coreapi.CodeChanges, cwd string) {
	k := widget.Of()
	const most = 6
	widget.Surface{Shape: widget.ShapeCard, Fill: k.DialogBlock, Edge: k.Divider}.Paint(ui.Column()).Style(s.Width(s.Fill), s.Margin(6, 0, 0, 0), s.Padding(8, 12), s.Gap(2)).Children(func() {
		for i, f := range ch.Files {
			if i == most {
				ui.Text(locales.MessageMoreFiles(len(ch.Files)-most)).Style(s.FontSize(widget.SizeBodyXS), s.TextColor(k.Secondary))
				break
			}
			if cwd != "" && strings.HasPrefix(f, strings.TrimSuffix(cwd, "/")+"/") {
				f = f[len(strings.TrimSuffix(cwd, "/"))+1:]
			}
			ui.Text(f).Key(i).Style(s.Font(widget.Mono), s.FontSize(widget.SizeBodyXS), s.TextColor(k.Text), s.SingleLine(true), s.Ellipsis("…"), s.Width(s.Fill))
		}
	})
}
