package chatpage

import (
	"cmp"
	"context"
	"slices"
	"strconv"
	"strings"

	clientlocales "github.com/dzshzx/Zeta/hub/locales"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/helper/usage"
	"github.com/dzshzx/Zeta/hub/chat"
	comp "github.com/dzshzx/Zeta/hub/composer"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	uiacct "github.com/dzshzx/Zeta/windows/internal/ui/accounts"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/ui"
)

// composer 是输入栏（照 ChatGPT、Codex 客户端）：一圈细边的大圆角面板，上面一排待发的附件，再是多行输入框（Enter 发送，
// Shift+Enter 换行；回答中发的进排队条；粘贴图片、文件收成附件），下面一排：左边添加附件和权限模式，右边模型、
// 思考强度、上下文用量的圆环、停止和发送。权限、模型、思考强度是写着当前值的文字胶囊。
func (a *Page) composer(c *ui.Context, p *chatPane) {
	k := widget.Of(c)
	ready := p.src.Conv != nil && p.src.CwdProblem == ""
	hint := composerHint(p.tool(), p.state.Busy)
	// 固定的 Key：上面的状态条、排队条随对话忙闲来去，输入栏不跟着它们的个数换身份，不然正在组字的输入法会被打断
	widget.Surface{Shape: widget.ShapeComposer, Fill: k.Field, Edge: k.Edge}.Paint(ui.Column(c.Key("composer"))).FillWidth().Padding(8, 10).Gap(2).
		Shadow(0, 2, 16, 0, composerShadow(k)).Children(func() {
		a.slashList(c, p)
		a.composerAttachments(c, p)
		_, winH := c.Size()
		_, natural := c.MeasureText(0, ui.Span{Text: "M", Size: composerFontSize})
		in := ui.TextAreaBase(c.Key("draft"), &p.draft).Placeholder(hint).PlaceholderColor(k.Tertiary).Label(locales.ComposerMessage()).FillWidth().
			Lines(composerMinLines, composerMaxLines(winH, natural)).Padding(5, 6).FontSize(composerFontSize).LineHeight(composerLeading).Disabled(!ready).
			TextRanges(p.marks.of(k, p.draft)...).
			OnPaste(func(string) bool { return a.paste(c, p) }).
			OnTextKey(func(tk ui.TextKey) bool {
				if a.slashKey(p, tk) {
					return true
				}
				if tk.Key != ui.KeyEnter || tk.Mods != 0 {
					return false // Shift+Enter 换行
				}
				if a.send(tk.Text()) {
					tk.SetText("")
				}
				return true
			})
		insertPending(in, p)
		slashInsert(c, in, p)
		a.composerToolbar(c, p, ready)
	})
}

func (a *Page) composerToolbar(c *ui.Context, p *chatPane, ready bool) {
	ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
		if ready {
			a.attachMenu(c)
		}
		if p.src.Conv != nil {
			a.modeMenu(c, p)
		}
		ui.Spacer(c)
		if p.src.Conv != nil {
			if p.canSwitchHarness() {
				a.harnessMenu(c, p)
				a.launchButton(c, p)
			}
			a.artifactsButton(c, p)
			ms, latest, older := a.modelMenu(c, p)
			a.effortMenu(c, p, ms, latest, older)
			a.hostLoadChip(c, p)
			a.usageButton(c, p)
		}
		if p.state.Busy {
			widget.StopButton(c, locales.CommonStop()).OnClick(func() {
				a.act(func(ctx context.Context, conv *chat.Conversation) error { return conv.Interrupt(ctx) })
			})
		}
		widget.SendButton(c, locales.ComposerSend(), ready && sendable(p, p.draft)).OnClick(func() {
			if a.send(p.draft) {
				p.draft = ""
			}
		})
	})
}

// insertPending 把选的常用指令放进输入框：空着就整个换上，有字就插在光标处（替换选中的字）。
func insertPending(in ui.Element, p *chatPane) {
	if p.insert == "" {
		return
	}
	if strings.TrimSpace(p.draft) == "" {
		p.draft = p.insert
	} else {
		start, end := in.TextSelection()
		in.ReplaceText(start, end, p.insert)
	}
	p.insert = ""
}

// sendable：复用 hub/composer.CanSend。
func sendable(p *chatPane, text string) bool {
	at := &p.att
	return comp.CanSend(true, at.uploading(), text, len(at.images), len(at.entries()))
}

// attachMenu 是左下角的「+」（同 Composer.kt 的 attachMenu）：图片、文件、文件夹、输入路径一组，常用指令单独一组。
func (a *Page) attachMenu(c *ui.Context) {
	widget.MenuButton(c.Key("attach"), func(t ui.Element) { widget.Chip(c, t, widget.IconAdd, locales.ComposerAddAttachment(), ui.Color{}) }, func(m *widget.Menu) {
		if m.Add(widget.Entry{Icon: widget.IconImage, Label: locales.ComposerAttachImages()}) {
			a.pickAttachments(true, false)
		}
		if m.Add(widget.Entry{Icon: widget.IconPaperclip, Label: locales.ComposerAttachFiles()}) {
			a.pickAttachments(false, false)
		}
		if m.Add(widget.Entry{Icon: widget.IconFolder, Label: locales.ComposerAttachFolder()}) {
			a.pickAttachments(false, true)
		}
		if m.Add(widget.Entry{Icon: widget.IconEdit, Label: locales.ComposerAttachPath()}) {
			a.openPathDialog()
		}
		m.Separator()
		if m.Add(widget.Entry{Icon: widget.IconFavorites, Label: locales.ComposerSavedPrompts()}) {
			a.prompts.open()
		}
	})
}

// composerAttachments 是输入框上方一排待发的附件（同 Composer.kt 的 ComposerAttachments）：文件（正在传的带进度，
// 没传成的注明）和图片缩略图（点一下看大图），各带移除键，放不下时横着滚。
func (a *Page) composerAttachments(c *ui.Context, p *chatPane) {
	at := &p.att
	if len(at.files) == 0 && len(at.images) == 0 && at.loading == 0 {
		return
	}
	ui.ScrollHorizontal(c.Key("attachments")).FillWidth().Children(func() {
		ui.Row(c).Padding(2, 4, 6, 4).Gap(8).AlignItems(ui.Center).Children(func() {
			for _, f := range at.files {
				fc, remove := c.Key("file/"+strconv.Itoa(f.id)), func() { a.removeFile(p, f.id) }
				if f.picture() {
					attachedPicture(fc, f, func() { a.viewPicture(p, f) }, remove)
				} else {
					attachedFile(fc, f, remove)
				}
			}
			for _, im := range at.images {
				attachedImage(c.Key("image/"+strconv.Itoa(im.id)), im, func() { a.viewDraftImage(p, im) }, func() { at.removeImage(im.id) })
			}
			for i := range at.loading {
				ui.Box(c.Key("loading/"+strconv.Itoa(i))).Size(64, 64).Radius(12).Background(widget.Of(c).Chip).Center().
					Children(func() { ui.Spinner(c).Size(18, 18) })
			}
		})
	})
}

// attachedFile 是一个待发文件的小标签：图标、名字（最宽 240），右边移除。没传成的把原因放在悬停提示里。
func attachedFile(c *ui.Context, f *draftFile, remove func()) {
	k := widget.Of(c)
	icon := widget.IconFile
	if f.folder {
		icon = widget.IconFolder
	}
	// 同 Compose 的 FileChip：输入栏底色上一层淡淡的灰，主题色的文件图标
	chip := widget.Surface{Shape: widget.Rounded(12, 2.5), Fill: k.Text.Alpha(0.055)}.Paint(ui.Row(c)).Height(36).MaxWidth(240).Padding(0, 4, 0, 10).
		Gap(6).AlignItems(ui.Center)
	if f.failed != "" {
		chip.Tooltip(f.failed)
	}
	chip.Children(func() {
		color := k.PrimaryText
		if f.failed != "" {
			color = k.Error
		}
		ui.Icon(c, icon).Size(16, 16).TextColor(color).Shrink(0)
		ui.Text(c, f.label()).FontSize(widget.SizeBodyM).TextColor(k.Text).SingleLine().Ellipsis("…").Shrink(1).MinWidth(0)
		widget.FlatButton(c, widget.IconClose, locales.CommonRemove(), 28, 14).OnClick(remove)
	})
}

// attachedImage 是一张待发的内联图（旧消息、草稿里存着的）的缩略图，点了看大图（view），右上角是移除键。
func attachedImage(c *ui.Context, im *draftImage, view, remove func()) {
	thumbTile(c, im.thumb, locales.ComposerImageAttachment(), "", nil, view, remove)
}

// attachedPicture 是一张要传到设备上的图片：缩略图（缩小图还没做好时是灰块），正在传、正在做缩小图时上面转圈，没传成时标红、原因放在悬停提示里。
// 缩略图有了以后点一下看大图（view）。
func attachedPicture(c *ui.Context, f *draftFile, view, remove func()) {
	var overlay func()
	switch {
	case f.failed != "":
		overlay = func() { ui.Icon(c, widget.IconClose).Size(18, 18).TextColor(widget.Of(c).Error) }
	case f.uploading() || f.encoding:
		overlay = func() { ui.Spinner(c).Size(18, 18) }
	}
	var thumb *ui.Bitmap
	if f.shrunk != nil {
		thumb = f.shrunk.thumb
	}
	thumbTile(c, thumb, f.label(), f.failed, overlay, view, remove)
}

// thumbTile 是输入栏里的一块缩略图（64，12 的圆角）：thumb 是 nil 时是灰块，overlay 不是 nil 时盖一层半透明画上它，右上角是移除键。
// 有缩略图时点它看大图（view）。
func thumbTile(c *ui.Context, thumb *ui.Bitmap, label, tooltip string, overlay func(), view, remove func()) {
	k := widget.Of(c)
	ui.Box(c).Size(64, 64).Shrink(0).Children(func() {
		box := ui.Box(c).Size(64, 64).Radius(12).Clip().Background(k.Chip).Label(label)
		if thumb != nil {
			box.Cursor(ui.CursorPointer).Role(ui.RoleButton).OnClick(view)
		}
		if tooltip != "" {
			box.Tooltip(tooltip)
		}
		box.Children(func() {
			if thumb != nil {
				ui.Image(c, thumb).Size(64, 64).Fit(ui.Cover)
			}
			if overlay != nil {
				ui.Box(c).Absolute().Top(0).Left(0).Size(64, 64).Center().Background(k.Chip.Alpha(0.7)).Children(overlay)
			}
		})
		x := ui.ButtonBase(c).Label(locales.CommonRemove()).Absolute().Top(3).Right(3).Size(20, 20).Radius(10).Center().Background(k.Mask).
			Cursor(ui.CursorPointer)
		x.Children(func() { ui.Icon(c, widget.IconClose).Size(13, 13).TextColor(ui.Hex("#FFFFFF")) })
		x.OnClick(remove)
	})
}

// send 处理裸设置命令，或发出输入框里的 text 和待发的附件：没东西可发、对话没打开或起不了进程时不发，返回 false（输入框不清）。
// 发出去的附件从输入栏拿掉；没发出去时原因显示在输入栏上方，字和附件放回输入栏。
func (a *Page) send(text string) bool {
	p := a.pane
	if p == nil || p.src.Conv == nil || p.src.CwdProblem != "" || !sendable(p, text) {
		return false
	}
	if p.acts.editing != nil {
		return a.submitEdit(p, text)
	}
	if cmd := settingsCommand(p, text); cmd != "" {
		return a.shell.OpenDeviceSettings(p.src.Backend, p.tool(), cmd == chat.PermissionsCommand, a.chatCwd(p))
	}
	m := coreapi.Message{Text: text, Images: p.att.pictures(), Files: p.att.entries()}
	p.att.clear()
	p.list.ScrollToEnd()
	p.failed = nil
	a.hub.RunChat(func(ctx context.Context, conv *chat.Conversation) error {
		return conv.Send(ctx, coreapi.Outgoing{Text: m.Text, Images: m.Images, Files: m.Files})
	}, func(err error) {
		p.failed = clientlocales.Wrap(err, locales.CommonSendFailed)
		p.putBack(m)
	})
	return true
}

func modeLabel(mode string) string {
	return comp.ModeLabel(mode, locales.ComposerModeUnset())
}

// modeMenu 是权限模式：用户在这个对话里选的，没选过时是进程此刻用的。模式清单按工具给（Claude Code 五种，Antigravity 四种）；
// Antigravity 对话分两组，「模式」下面隔一条线是「工具放行」的「本对话全部放行」。
func (a *Page) modeMenu(c *ui.Context, p *chatPane) {
	current := comp.EffectiveMode(p.state.Mode)
	icon, tint := modeIcon(widget.Of(c), current, p.state.AllowAll)
	agy := sessionproto.NormalizeHarness(p.tool()) == sessionproto.HarnessAgy
	widget.MenuButton(c.Key("mode"), func(t ui.Element) { widget.ToolPill(c, t, icon, modeLabel(current), tint) }, func(m *widget.Menu) {
		if agy {
			m.Heading(locales.ComposerAgyModeGroup())
		}
		for _, mode := range comp.ModeChoicesFor(p.tool()) {
			if m.Choice(mode.Name, mode.Value == current) {
				value := mode.Value
				a.act(func(ctx context.Context, conv *chat.Conversation) error { return conv.SetMode(ctx, &value) })
			}
		}
		if agy {
			m.Separator()
			m.Heading(locales.ComposerAgyToolGroup())
			if m.Check(allowAllEntry(p.state.AllowAll)) {
				on := p.state.AllowAll == nil || !p.state.AllowAll.On
				a.act(func(ctx context.Context, conv *chat.Conversation) error { return conv.SetAllowAll(ctx, on) })
			}
		}
	})
}

// allowAllEntry 是「本对话全部放行」那一项：开着打勾；设置里已是全部放行时打勾、灰着，副文字说明为什么关不掉。
// 状态还没到（nil）时按关着画。
func allowAllEntry(s *chat.AllowAll) widget.CheckEntry {
	e := widget.CheckEntry{Label: locales.ComposerAgyAllowAll(), Hint: locales.ComposerAgyAllowAllHint()}
	if s == nil {
		return e
	}
	e.On = s.On
	if s.Locked {
		e.Disabled, e.Hint = true, locales.ComposerAgyAllowAllLocked()
	}
	return e
}

// modeIcon 是权限模式按钮上的盾牌和颜色（同手机版 PermissionModeChip）：逐项确认和没指定时是灰色的 M，
// 计划模式青色的 P，自动接受编辑紫色的 E，自动判断蓝色的 A，完全放行红色的感叹号。Antigravity 对话开着本对话全部放行时
// 不论哪种模式都用完全放行的红色感叹号（按钮上的字仍是模式名）。
func modeIcon(k *widget.Colors, mode string, allowAll *chat.AllowAll) (*ui.SVG, ui.Color) {
	if allowAll != nil && allowAll.On {
		return widget.IconShieldBypass, k.Error
	}
	switch mode {
	case "auto":
		return widget.IconShieldAuto, k.Blue
	case "plan":
		return widget.IconShieldPlan, k.Cyan
	case "acceptEdits":
		return widget.IconShieldEdits, k.Purple
	case "bypassPermissions":
		return widget.IconShieldBypass, k.Error
	}
	return widget.IconShieldDefault, ui.Color{}
}

func composerHint(tool string, busy bool) string {
	if sessionproto.NormalizeHarness(tool) == sessionproto.HarnessAgy {
		if busy {
			return locales.ComposerAgyHintBusy()
		}
		return locales.ComposerAgyHint()
	}
	if busy {
		return locales.ComposerHintBusy()
	}
	return locales.ComposerHint()
}

// harnessMenu 在尚未开始的新对话输入栏中提供 Claude Code / Antigravity 工具切换。
func (a *Page) harnessMenu(c *ui.Context, p *chatPane) {
	cur := p.tool()
	widget.MenuButton(c.Key("harness"), func(t ui.Element) {
		widget.ToolPill(c, t, HarnessIcon(cur), HarnessDisplayName(cur), ui.Color{})
		t.Label(locales.ComposerHarness())
	}, func(m *widget.Menu) {
		for _, h := range []string{sessionproto.HarnessClaude, sessionproto.HarnessAgy} {
			if m.Choice(HarnessDisplayName(h), h == cur) && h != cur {
				a.setChatHarness(p, h)
			}
		}
	})
}

func (a *Page) setChatHarness(p *chatPane, h string) {
	h = sessionproto.NormalizeHarness(h)
	p.harness = nil
	p.src.Session.Harness = h
	a.act(func(ctx context.Context, conv *chat.Conversation) error { return conv.SetHarness(ctx, h) })
}

// modelMenu 按对话所在设备与工具列模型。中转只列具体 ID；Claude Code 的「默认」别名不代表中转默认值。
func (a *Page) modelMenu(c *ui.Context, p *chatPane) (*modelSource, []chat.ModelOption, []chat.ModelOption) {
	id := p.src.Backend
	s := a.modelSourceFor(id, p.tool(), a.hub.Remote(id), p.harness == nil)
	s.useConversation(p)
	latest, older := s.choices()
	available := s.available()
	harness := available && s.catalog.Relay == ""
	state := p.state
	if s != nil {
		state.ReportedModel = chat.EffectiveReportedModel(state, s.catalog)
	}
	chosen := ""
	if state.Model != nil {
		chosen = *state.Model
	}
	label := modelLabel(state, latest, older)
	key := "model/" + id
	if s != nil {
		key = s.key
	}
	widget.MenuButton(c.Key(key), func(t ui.Element) {
		widget.ToolPill(c, t, nil, label, ui.Color{})
		t.Disabled(!available || !harness && len(latest) == 0)
	}, func(m *widget.Menu) {
		if !available {
			return
		}
		if harness && m.Choice(locales.ComposerDefault(), chosen == "" || chosen == chat.DefaultModel) {
			a.act(func(ctx context.Context, conv *chat.Conversation) error { return conv.SetModel(ctx, nil) })
		}
		a.renderTopModels(m, latest, chosen)
		if len(older) == 0 {
			return
		}
		hint := ""
		for _, o := range older {
			if o.Value == chosen {
				hint = o.Name()
			}
		}
		m.Sub(locales.CommonMoreModels(), hint, func(m *widget.Menu) { a.modelChoices(m, older, chosen) })
	})
	return s, latest, older
}

func (a *Page) renderTopModels(m *widget.Menu, latest []chat.ModelOption, chosen string) {
	sub, flat := chat.SplitOrchestrators(latest, func(o chat.ModelOption) string { return o.Value })
	if len(sub) > 0 {
		hint := ""
		for _, o := range sub {
			if o.Value == chosen {
				hint = chat.OrchestratorPresetLabel(o.Name(), o.Value)
			}
		}
		m.Sub("Orchestrator", hint, func(sm *widget.Menu) {
			for _, o := range sub {
				if sm.Choice(chat.OrchestratorPresetLabel(o.Name(), o.Value), o.Value == chosen) {
					value := o.Value
					a.act(func(ctx context.Context, conv *chat.Conversation) error { return conv.SetModel(ctx, &value) })
				}
			}
		})
	}
	a.modelChoices(m, flat, chosen)
}

// modelChoices 把 models 列成模型菜单里的选项（「默认」不列，菜单自己有那一项），选了就换。
func (a *Page) modelChoices(m *widget.Menu, models []chat.ModelOption, chosen string) {
	for _, o := range models {
		if o.Value == chat.DefaultModel {
			continue
		}
		if m.Choice(o.Name(), o.Value == chosen) {
			value := o.Value
			a.act(func(ctx context.Context, conv *chat.Conversation) error { return conv.SetModel(ctx, &value) })
		}
	}
}

// modelLabel 是模型按钮上的字：选了的写它的名字；没选时是「默认」，Claude Code 报了实际用的模型时写在括号里；
// 实际用的不是「默认」现在指向的那个（照会话记录接着别的模型）时只写它的名字。
func modelLabel(s chat.State, groups ...[]chat.ModelOption) string {
	if s.Model != nil && *s.Model != "" && *s.Model != chat.DefaultModel {
		return chat.ModelName(*s.Model, groups...)
	}
	if s.ReportedModel != "" && !chat.IsDefaultTarget(s.ReportedModel, groups...) {
		return chat.ModelName(s.ReportedModel, groups...)
	}
	if s.ReportedModel != "" {
		return locales.ComposerModelDefault(chat.ModelName(s.ReportedModel, groups...))
	}
	return locales.ComposerDefault()
}

// effortLevels 是思考强度的几档（Claude Code 的 effort）。
var effortLevels = []struct {
	value string
	label func() string
}{
	{"low", locales.ClaudecfgEffortLow}, {"medium", locales.ClaudecfgEffortMedium}, {"high", locales.ClaudecfgEffortHigh},
	{"xhigh", locales.ClaudecfgEffortXHigh}, {"max", locales.ClaudecfgEffortMax},
}

func effortLabel(v string) string {
	for _, l := range effortLevels {
		if l.value == v {
			return l.label()
		}
	}
	return v
}

// effortMenu 是思考强度：「默认」（实际生效的写在括号里）和当前模型支持的档位；模型明确不支持思考强度时隐藏。
func (a *Page) effortMenu(c *ui.Context, p *chatPane, s *modelSource, latest, older []chat.ModelOption) {
	fallbackModel := ""
	if s != nil && s.ready {
		fallbackModel = s.catalog.Model
	}
	spec := chat.BuildEffortSpec(p.state, fallbackModel, latest, older)
	if !spec.Visible {
		return
	}
	chosen := spec.Chosen
	label := locales.ComposerEffortDefault()
	switch {
	case chosen != "":
		label = locales.ComposerEffortChosen(effortLabel(chosen))
	case spec.Applied != "":
		label = locales.ComposerEffortApplied(effortLabel(spec.Applied))
	}
	icon := widget.Gauge(spec.ActiveIndex, len(effortLevels))
	widget.MenuButton(c.Key("effort"), func(t ui.Element) { widget.ToolPill(c, t, icon, label, ui.Color{}) }, func(m *widget.Menu) {
		if m.Choice(locales.ComposerDefault(), chosen == "") {
			a.act(func(ctx context.Context, conv *chat.Conversation) error { return conv.SetEffort(ctx, nil) })
		}
		for _, l := range effortLevels {
			if !slices.Contains(spec.Levels, l.value) {
				continue
			}
			if m.Choice(l.label(), l.value == chosen) {
				value := l.value
				a.act(func(ctx context.Context, conv *chat.Conversation) error { return conv.SetEffort(ctx, &value) })
			}
		}
	})
}

// usageButton 是用量：按钮上是上下文用了多少，点开是这台的订阅额度（同手机版的用量弹框，打开时数不够新就问一次）、
// 上下文、本对话累计、各轮明细（usageTurns）和压缩上下文；弹出框限高，内容多了在里面滚动，右边给滚动条留出位置。
func (a *Page) usageButton(c *ui.Context, p *chatPane) {
	u := p.state.Usage
	label := locales.ComposerContext()
	var fraction float32
	if u.Fraction != nil {
		label = locales.ComposerContextPercent(int(*u.Fraction * 100))
		fraction = float32(*u.Fraction)
	}
	button := widget.Ring(c, ui.ButtonBase(c.Key("usage")), label, fraction, contextColor(widget.Of(c), u.Level)).OnClick(func() {
		p.usage = !p.usage
		if r := a.hub.Remote(p.src.Backend); p.usage && r != nil {
			r.QuotaFor(p.tool()).Refresh(false)
		}
	})
	ui.Popover(c.Key("usage-panel"), button, &p.usage, func() {
		_, winH := c.Size()
		ui.Column(c).Width(320).Padding(4).Gap(10).Children(func() {
			ui.Scroll(c.Key("usage-body")).FillWidth().MaxHeight(usagePanelHeight(winH)).Padding(0, widget.ScrollbarTrack, 0, 0).Label(locales.ComposerUsage()).Children(func() {
				ui.Column(c).FillWidth().Gap(10).Children(func() { a.usageDetails(c, p) })
			})
			widget.SmallButton(c, locales.ComposerCompact()).Disabled(!p.connected || p.state.Busy).OnClick(func() {
				p.usage = false
				a.act(func(ctx context.Context, conv *chat.Conversation) error { return conv.Compact(ctx) })
			})
		})
	})
}

// usagePanelHeight 是用量弹出框里能滚动的那一段最高多高：不超过 440，窗口矮时不超过窗口的一半，
// 额度、上下文、累计、各轮多了在里面滚动，「压缩上下文」留在底下不跟着滚走。
func usagePanelHeight(winH float32) float32 {
	return min(440, winH/2)
}

// contextColor 是上下文用量按程度的颜色：快满了红、该注意了黄、平时是主色。输入栏的圆环和用量弹出框里的进度条都用它。
func contextColor(k *widget.Colors, l usage.Level) ui.Color {
	switch l {
	case usage.LevelCritical:
		return k.Error
	case usage.LevelWarning:
		return k.Warning
	}
	return k.Primary
}

// usageDetails 是用量弹出框的内容。
func (a *Page) usageDetails(c *ui.Context, p *chatPane) {
	if r := a.hub.Remote(p.src.Backend); r != nil {
		if q := r.QuotaFor(p.tool()); q.Shown() { // 在用中转、还不知道时没有这一节
			uiacct.QuotaDetails(c, q)
			ui.Divider(c)
		}
	}
	u := p.state.Usage
	t := c.Theme()
	contextText := cmp.Or(comp.FormatContextSummary(u), "—")
	statRow(c, locales.ComposerContext(), contextText)
	if u.Fraction != nil {
		uiacct.UsageBar(c, min(max(*u.Fraction, 0), 1), contextColor(widget.Of(c), u.Level)).Label(locales.ComposerContextUsage())
	}
	var latest, older []chat.ModelOption
	if s := a.modelLists[modelListKey(p.src.Backend, p.tool())]; s != nil {
		latest, older = s.choices()
	}
	ui.Text(c, strings.Join(contextNotes(u, p.state.Models, latest, older), "\n")).FontSize(12).TextColor(t.TextMuted)
	ui.Divider(c)
	ui.Text(c, locales.ComposerTotals(len(u.Turns))).FontSize(13).Bold()
	statRow(c, locales.ComposerInput(), usage.FormatTokens(u.Total.Input))
	statRow(c, locales.ComposerCacheRead(), usage.FormatTokens(u.Total.CacheRead))
	statRow(c, locales.ComposerCacheWrite(), usage.FormatTokens(u.Total.CacheWrite))
	statRow(c, locales.ComposerOutput(), usage.FormatTokens(u.Total.Output))
	statRow(c, locales.ComposerCost(), comp.FormatCost(u.TotalCost, u.CostEstimated))
	if note := totalsNote(u, p.state.Earlier); note != "" {
		ui.Text(c, note).FontSize(12).TextColor(t.TextMuted)
	}
	if len(u.Turns) > 0 {
		ui.Divider(c)
		usageTurns(c, u.Turns)
	}
}

func statRow(c *ui.Context, label, value string) {
	t := c.Theme()
	ui.Row(c).Gap(12).Children(func() {
		ui.Text(c, label).FontSize(13).TextColor(t.TextMuted)
		ui.Spacer(c)
		ui.Text(c, value).FontSize(13)
	})
}

// contextNotes 是用量弹出框里上下文一节的说明，一句一行（同手机版 UsageControls.kt 的 ContextSection）：按程度说现在怎样、
// 数是估的还是实测的，自动压缩点和它占窗口的比例，压缩过几次，最后是「模型 · 思考强度」。
func contextNotes(u usage.Usage, modelLists ...[]chat.ModelOption) []string {
	off := u.AutoCompact != nil && !*u.AutoCompact
	var notes []string
	switch {
	case u.ContextTokens == nil:
		notes = append(notes, locales.ComposerContextNotYet())
	case off && u.Level == usage.LevelCritical:
		notes = append(notes, locales.ComposerContextFullOff())
	case off:
		notes = append(notes, locales.ComposerContextOff())
	case u.Level == usage.LevelCritical:
		notes = append(notes, locales.ComposerContextFull())
	case u.ContextEstimated:
		notes = append(notes, locales.ComposerContextEstimated())
	default:
		notes = append(notes, locales.ComposerContextMeasured())
	}
	if u.CompactAt != nil && !off {
		at := locales.ComposerCompactAt(usage.FormatTokens(*u.CompactAt))
		if u.CompactFraction != nil {
			at = locales.ComposerCompactAtPercent(usage.FormatTokens(*u.CompactAt), int(*u.CompactFraction*100))
		}
		notes = append(notes, at)
	}
	if u.Compactions > 0 {
		notes = append(notes, locales.ComposerCompactions(u.Compactions))
	}
	var meta []string
	if u.Model != "" {
		meta = append(meta, chat.ModelName(u.Model, modelLists...))
	}
	if u.AppliedEffort != "" {
		meta = append(meta, locales.ComposerEffortMeta(effortLabel(u.AppliedEffort)))
	}
	if len(meta) > 0 {
		notes = append(notes, strings.Join(meta, " · "))
	}
	return notes
}

// 输入框的行数：空着时就有 composerMinLines 行高（桌面上地方够，一行高的框看着像单行输入、长消息也不好写），
// 随内容长高，到 composerMaxLines 后在框里滚动。
const (
	composerMinLines = 3
	composerFontSize = widget.SizeBodyXL
	composerLeading  = 1.2
)

// composerMaxLines 是窗口高 winH（DIP）时输入框最多长到几行：窗口高度的三分之一放得下的行数，留三分之二给对话；
// 不少于手机版的 6 行（小窗口里也照手机的上限）。mygo 的 Lines 按空文本一行的高度算框高：字号乘 composerLeading，
// 但不低于正文字体本身的行高，所以两者取大的。natural 要量正文字体（Windows 上是 Segoe UI），所以量拉丁字母：
// 中文字会落到后备字体（微软雅黑等）上，比正文字体高，拿它算会比三分之一少出一两行。
func composerMaxLines(winH, natural float32) int {
	return max(6, int(winH/3/max(natural, composerFontSize*composerLeading)))
}
