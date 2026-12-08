package chatpage

import (
	"crypto/rand"
	"encoding/hex"
	"strings"

	"github.com/dzshzx/Zeta/hub/settings"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/ui"
)

// 常用指令（同手机版 app/.../ui/chat/SavedPromptsUi.kt）：自己发过的消息右键「收藏为常用指令」存进来（msgactions.go 的 saveMessage）；
// 附件菜单里点开列表，点一条填进输入框（空着就整个换上，有字就插在光标处），
// 每条的「更多操作」里编辑、上移、下移、删除；「新建」时输入框里正好有字就先填上。清单存在设置里（settings.SavedPrompt）。

// promptsUI 是常用指令几个对话框的状态。
type promptsUI struct {
	listOpen bool
	editing  *promptDraft
	deleting *settings.SavedPrompt
}

// promptDraft 是正在新建（id 空着）或编辑的一条。
type promptDraft struct {
	open           bool
	id, name, text string
}

func (u *promptsUI) open() { u.listOpen = true }

// savedPrompts 画常用指令的几个对话框。
func (a *Page) savedPrompts(c *ui.Context, p *chatPane) {
	a.promptList(c, p)
	a.promptEditor(c)
	a.promptDelete(c)
}

func (a *Page) promptList(c *ui.Context, p *chatPane) {
	u := &a.prompts
	if !u.listOpen {
		return
	}
	list := a.hub.Prompts()
	summary := ""
	if len(list) == 0 {
		summary = locales.SavedPromptsEmpty()
	}
	widget.Dialog(c, &u.listOpen, func() {
		widget.DialogTitle(c, locales.SavedPromptsTitle(), summary)
		if len(list) > 0 {
			ui.Scroll(c.Key("body")).FillWidth().MaxHeight(420).Shrink(1).Children(func() {
				// 上下留 3 DIP 保护首末行按钮焦点环；左留 12（加 pick 12 对齐 24 标题基线）；
				// 右留 ScrollbarTrack+4（16），避开滚动条并使 16 DIP 图标右缘对齐 24 基线。
				ui.Column(c).FillWidth().Padding(3, widget.ScrollbarTrack+4, 3, widget.DialogPadding-12).Gap(4).Children(func() {
					for i, pr := range list {
						a.promptRow(c.Key("prompt/"+pr.ID), p, pr, i == 0, i == len(list)-1)
					}
				})
			})
		}
		widget.ButtonBar(c, func() {
			if widget.DialogButton(c, locales.CommonClose(), widget.Plain).Clicked() {
				u.listOpen = false
			}
			if widget.DialogButton(c, locales.CommonNew(), widget.Recommend).Disabled(len(list) >= settings.MaxPrompts).Clicked() {
				text := ""
				if strings.TrimSpace(p.draft) != "" {
					text = p.draft
				}
				u.listOpen, u.editing = false, &promptDraft{open: true, text: text}
			}
		})
	})
}

// promptRow 是列表里的一条：起了名字的是名字加两行内容，没起名字的直接是内容（两行），点了填进输入框；右边「更多操作」。
func (a *Page) promptRow(c *ui.Context, p *chatPane, pr settings.SavedPrompt, first, last bool) {
	k := widget.Of(c)
	u := &a.prompts
	ui.Row(c).FillWidth().Gap(4).AlignItems(ui.Center).Children(func() {
		pick := ui.ButtonBase(c).Label(pr.DisplayName()).Grow(1).MinWidth(0).Padding(8, 12).AlignItems(ui.Center).
			Cursor(ui.CursorPointer)
		var fill ui.Color
		switch {
		case pick.Pressed():
			fill = k.Press
		case pick.Hovered():
			fill = k.Hover
		}
		widget.Surface{Shape: widget.ShapeCard, Fill: fill}.Paint(pick)
		pick.OnClick(func() {
			u.listOpen = false
			p.insert = pr.Text
		})
		pick.Children(func() {
			title, lines := strings.TrimSpace(pr.Text), 2
			named := strings.TrimSpace(pr.Name) != ""
			if named {
				title, lines = strings.TrimSpace(pr.Name), 1
			}
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				ui.Text(c, title).FontSize(widget.SizeBodyM).LineHeight(1.38).FontWeight(widget.Medium).TextColor(k.Text).MaxLines(lines).Ellipsis("…")
				if named {
					ui.Text(c, strings.TrimSpace(pr.Text)).FontSize(widget.SizeBodyS).LineHeight(1.36).TextColor(k.Secondary).MaxLines(2).Ellipsis("…")
				}
			})
		})
		widget.MenuButton(c, func(t ui.Element) {
			widget.FlatButtonOf(c, t, widget.IconMore, locales.SavedPromptsMore(), widget.FlatMD, widget.FlatIconMD)
		}, func(m *widget.Menu) {
			a.promptActions(m, pr, first, last)
		})
	})
}

func (a *Page) promptActions(m *widget.Menu, pr settings.SavedPrompt, first, last bool) {
	u := &a.prompts
	if m.Add(widget.Entry{Icon: widget.IconEdit, Label: locales.CommonEdit()}) {
		u.listOpen, u.editing = false, &promptDraft{open: true, id: pr.ID, name: pr.Name, text: pr.Text}
	}
	if m.Add(widget.Entry{Icon: widget.IconArrowUp, Label: locales.SavedPromptsMoveUp(), Disabled: first}) {
		a.savePrompts(settings.MovePrompt(a.hub.Prompts(), pr.ID, -1))
	}
	if m.Add(widget.Entry{Icon: widget.IconArrowDown, Label: locales.SavedPromptsMoveDown(), Disabled: last}) {
		a.savePrompts(settings.MovePrompt(a.hub.Prompts(), pr.ID, 1))
	}
	m.Separator()
	if m.Add(widget.Entry{Icon: widget.IconDelete, Label: locales.CommonDelete(), Danger: true}) {
		chosen := pr
		u.listOpen, u.deleting = false, &chosen
	}
}

func (a *Page) promptEditor(c *ui.Context) {
	u := &a.prompts
	d := u.editing
	if d == nil {
		return
	}
	problem := settings.PromptProblem(a.hub.Prompts(), d.name, d.text, d.id)
	title := locales.SavedPromptsEditTitle()
	if d.id == "" {
		title = locales.SavedPromptsNewTitle()
	}
	widget.Dialog(c, &d.open, func() {
		widget.DialogTitle(c, title, "")
		ui.Column(c).FillWidth().Padding(0, widget.DialogPadding, 4, widget.DialogPadding).Gap(6).Children(func() {
			widget.LineInput(c.Key("name"), &d.name, 1).Placeholder(locales.SavedPromptsNamePlaceholder()).Label(locales.SavedPromptsName()).AutoFocus()
			widget.LineInput(c.Key("text"), &d.text, 8).Placeholder(locales.SavedPromptsText()).Label(locales.SavedPromptsText()).MinHeight(96)
			// 空着时不报错，「保存」变灰就够了
			if problem != "" && d.text != "" {
				widget.InlineError(c, problem)
			}
		})
		widget.ButtonBar(c, func() {
			if widget.DialogButton(c, locales.CommonCancel(), widget.Plain).Clicked() {
				d.open = false
			}
			if widget.DialogButton(c, locales.CommonSave(), widget.Recommend).Disabled(problem != "").Clicked() {
				a.saveDraft(d)
				d.open = false
			}
		})
	})
	if !d.open { // 存了、取消了都回到列表
		u.editing, u.listOpen = nil, true
	}
}

// saveDraft 存新建或编辑的这条：新建的放最前面。
func (a *Page) saveDraft(d *promptDraft) {
	list := a.hub.Prompts()
	if d.id == "" {
		a.savePrompts(settings.AddPrompt(list, newPromptID(), d.name, d.text))
		return
	}
	a.savePrompts(settings.UpdatePrompt(list, d.id, d.name, d.text))
}

func (a *Page) promptDelete(c *ui.Context) {
	u := &a.prompts
	pr := u.deleting
	if pr == nil {
		return
	}
	open := true
	if widget.Alert(c, &open, locales.SavedPromptsDeleteTitle(), locales.SavedPromptsDeleteMessage(pr.DisplayName()),
		widget.Action{Label: locales.CommonCancel()}, widget.Action{Label: locales.CommonDelete(), Style: widget.Destructive}) == 1 {
		a.savePrompts(settings.RemovePrompt(a.hub.Prompts(), pr.ID))
	}
	if !open {
		u.deleting, u.listOpen = nil, true
	}
}

// savePrompts 存清单，存不上时说一声。
func (a *Page) savePrompts(list []settings.SavedPrompt) {
	if err := a.hub.SetPrompts(list); err != nil {
		a.shell.Say(locales.SavedPromptsSaveFailed(), err.Error())
	}
}

// newPromptID 是新的一条的编号（Kotlin 版是 UUID；只要求同一份清单里不重复）。
func newPromptID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b) // crypto/rand 的 Read 不会失败
	return hex.EncodeToString(b)
}
