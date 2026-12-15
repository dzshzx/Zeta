package chatpage

import (
	"crypto/rand"
	"encoding/hex"
	"strings"

	"github.com/dzshzx/Zeta/hub/settings"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/viewstate"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// 常用指令（同手机版 app/.../ui/chat/SavedPromptsUi.kt）：自己发过的消息右键「收藏为常用指令」存进来（msgactions.go 的 saveMessage）；
// 附件菜单里点开列表，点一条填进输入框（空着就整个换上，有字就插在光标处），
// 每条的「更多操作」里编辑、上移、下移、删除；「新建」时输入框里正好有字就先填上。清单存在设置里（settings.SavedPrompt）。

type promptsUI struct {
	version  uint64
	listOpen bool
	editing  *promptDraft
	deleting *settings.SavedPrompt
}

type promptDraft struct {
	open           bool
	id, name, text string
}

// OpenPrompts 打开常用指令，选好后插入当前草稿。
func (a *Page) OpenPrompts() { a.prompts.open() }

func (u *promptsUI) open() { u.listOpen = true }

func (a *Page) savedPrompts(p *chatPane) {
	u := &a.prompts
	ui.Show(viewstate.Bind(func() bool { return u.listOpen }), func() { a.promptList(p) })
	chatBranch(func() *promptDraft { return u.editing }, a.promptEditor)
	chatBranch(func() *settings.SavedPrompt { return u.deleting }, a.promptDelete)
}

func (a *Page) promptList(p *chatPane) {
	u := &a.prompts
	if !u.listOpen {
		return
	}
	widget.Dialog(&u.listOpen, func() {
		chatBranch(func() uint64 { return u.version }, func() {
			list := a.hub.Prompts()
			summary := ""
			if len(list) == 0 {
				summary = locales.SavedPromptsEmpty()
			}
			widget.DialogTitle(locales.SavedPromptsTitle(), summary)
			if len(list) > 0 {
				widget.ScrollBody().Key("body").Style(s.MaxHeight(420)).Children(func() {
					// 上下留 3 DIP 保护首末行按钮焦点环；左留 12（加 pick 12 对齐 24 标题基线）；
					// 右留 ScrollbarGutter+4（16），避开滚动条并使 16 DIP 图标右缘对齐 24 基线。
					ui.Column().Style(s.Width(s.Fill), s.Padding(3, widget.ScrollbarGutter+4, 3, widget.DialogPadding-12), s.Gap(4)).Children(func() {
						for i, pr := range list {
							a.promptRow(p, pr, i == 0, i == len(list)-1)
						}
					})
				})
			}
			widget.ButtonBar(func() {
				widget.DialogButton(locales.CommonClose(), widget.Plain).OnClick(viewstate.Action(func() {
					u.listOpen = false
				}))
				widget.DialogButton(locales.CommonNew(), widget.Recommend).Disabled(len(list) >= settings.MaxPrompts).OnClick(viewstate.Action(func() {
					text := ""
					if strings.TrimSpace(p.draft) != "" {
						text = p.draft
					}
					u.listOpen, u.editing = false, &promptDraft{open: true, text: text}
				}))
			})
		})
	})
}

func (a *Page) promptRow(p *chatPane, pr settings.SavedPrompt, first, last bool) {
	k := widget.Of()
	u := &a.prompts
	ui.Row().Style(s.Width(s.Fill), s.Gap(4), s.Align(s.Center)).Children(func() {
		pick := widget.Surface{Shape: widget.ShapeCard}.PaintInteractive(
			ui.ButtonBase().Label(pr.DisplayName()).Style(s.Grow(1), s.MinWidth(0), s.Padding(8, 12), s.Align(s.Center)),
		)
		pick.OnClick(viewstate.Action(func() {
			u.listOpen = false
			p.insert = pr.Text
		}))
		pick.Children(func() {
			title, lines := strings.TrimSpace(pr.Text), 2
			named := strings.TrimSpace(pr.Name) != ""
			if named {
				title, lines = strings.TrimSpace(pr.Name), 1
			}
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
				ui.Text(title).Style(s.FontSize(widget.SizeBodyM), s.LineHeight(1.38), s.FontWeight(s.Weight(widget.WeightItemTitle)), s.TextColor(k.Text), s.MaxLines(lines), s.Ellipsis("…"))
				if named {
					ui.Text(strings.TrimSpace(pr.Text)).Style(s.FontSize(widget.SizeBodyS), s.LineHeight(1.36), s.TextColor(k.Secondary), s.MaxLines(2), s.Ellipsis("…"))
				}
			})
		})
		widget.MenuButton(func(t ui.Element) {
			widget.FlatButtonOf(t, widget.IconMore, locales.SavedPromptsMore(), widget.FlatMD, widget.FlatIconMD)
		}, func(m *widget.Menu) {
			a.promptActions(m, pr, first, last)
		})
	})
}

func (a *Page) promptActions(m *widget.Menu, pr settings.SavedPrompt, first, last bool) {
	u := &a.prompts
	m.Add(widget.Entry{Icon: widget.IconEdit, Label: locales.CommonEdit()}).OnClick(viewstate.Action(func() {
		u.listOpen, u.editing = false, &promptDraft{open: true, id: pr.ID, name: pr.Name, text: pr.Text}
	}))
	m.Add(widget.Entry{Icon: widget.IconArrowUp, Label: locales.SavedPromptsMoveUp(), Disabled: first}).OnClick(viewstate.Action(func() {
		a.savePrompts(settings.MovePrompt(a.hub.Prompts(), pr.ID, -1))
	}))
	m.Add(widget.Entry{Icon: widget.IconArrowDown, Label: locales.SavedPromptsMoveDown(), Disabled: last}).OnClick(viewstate.Action(func() {
		a.savePrompts(settings.MovePrompt(a.hub.Prompts(), pr.ID, 1))
	}))
	m.Separator()
	m.Add(widget.Entry{Icon: widget.IconDelete, Label: locales.CommonDelete(), Danger: true}).OnClick(viewstate.Action(func() {
		chosen := pr
		u.listOpen, u.deleting = false, &chosen
	}))
}

func (a *Page) promptEditor() {
	u := &a.prompts
	d := u.editing
	if d == nil {
		return
	}
	problem := func() string { return settings.PromptProblem(a.hub.Prompts(), d.name, d.text, d.id) }
	close := func() { u.editing, u.listOpen = nil, true }
	title := locales.SavedPromptsEditTitle()
	if d.id == "" {
		title = locales.SavedPromptsNewTitle()
	}
	widget.Dialog(&d.open, func() {
		widget.DialogTitle(title, "")
		ui.Column().Style(widget.ScrollBounds(), s.Padding(0, widget.DialogPadding, 4, widget.DialogPadding), s.Gap(6)).Children(func() {
			widget.LineInput(&d.name, 1, locales.SavedPromptsNamePlaceholder()).Label(locales.SavedPromptsName()).AutoFocus()
			widget.TextArea(&d.text, 4, 8).Placeholder(locales.SavedPromptsText()).Label(locales.SavedPromptsText()).Style(s.Width(s.Fill), s.Shrink(1))
			// 空着时不报错，「保存」变灰就够了
			chatBranch(problem, func() {
				if why := problem(); why != "" && d.text != "" {
					widget.InlineError(why)
				}
			})
		})
		widget.ButtonBar(func() {
			widget.DialogButton(locales.CommonCancel(), widget.Plain).OnClick(viewstate.Action(func() {
				close()
			}))
			widget.DialogButton(locales.CommonSave(), widget.Recommend).Disabled(viewstate.Bind(func() bool { return problem() != "" })).OnClick(viewstate.Action(func() {
				a.saveDraft(d)
				close()
			}))
		})
	}, close)
}

func (a *Page) saveDraft(d *promptDraft) {
	list := a.hub.Prompts()
	if d.id == "" {
		a.savePrompts(settings.AddPrompt(list, newPromptID(), d.name, d.text))
		return
	}
	a.savePrompts(settings.UpdatePrompt(list, d.id, d.name, d.text))
}

func (a *Page) promptDelete() {
	u := &a.prompts
	pr := u.deleting
	if pr == nil {
		return
	}
	open := true
	close := func() { u.deleting, u.listOpen = nil, true }
	widget.AlertWithDismiss(&open, locales.SavedPromptsDeleteTitle(), locales.SavedPromptsDeleteMessage(pr.DisplayName()), close,
		widget.Action{Label: locales.CommonCancel(), Run: close}, widget.Action{Label: locales.CommonDelete(), Style: widget.Destructive, Run: func() {
			a.savePrompts(settings.RemovePrompt(a.hub.Prompts(), pr.ID))
			close()
		}})

}

func (a *Page) savePrompts(list []settings.SavedPrompt) {
	a.prompts.version++
	if err := a.hub.SetPrompts(list); err != nil {
		a.shell.Say(locales.SavedPromptsSaveFailed(), err.Error())
	}
}

func newPromptID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b) // crypto/rand 的 Read 不会失败
	return hex.EncodeToString(b)
}
