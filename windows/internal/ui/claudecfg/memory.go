package claudecfg

import (
	"cmp"
	"context"
	"errors"
	"strings"
	"time"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/async"
	"github.com/dzshzx/Zeta/windows/internal/ui/chatview"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/ui"
)

// 记忆：一是用户写给工具、所有项目通用的指令（工具描述的 files.global_rules，如 ~/.claude/CLAUDE.md），每次对话都载入；
// 二是工具描述里有自动记忆的（caps.auto_memory）它自己记的，每个项目一个目录，每条一个文件，files.memory_index 是索引；
// 记忆页列规则文件的（caps.rule_files）第二组换成工作区与规则文件（files.instructions、files.instructions_alt、files.rules_dir）。

type memoryState struct {
	data    *coreapi.Memory
	project string // 选着的项目，空是默认工作目录所在的
	load    loadState
	working bool
}

func (p *Page) openMemory() {
	p.memory = memoryState{project: p.memory.project}
	p.memory.load.bind(p.topScope())
	p.reloadMemory()
}

func (p *Page) reloadMemory() {
	project := p.memory.project
	p.memory.load.goLoad(func(ctx context.Context) func() {
		m, err := p.opts.Core.Memory(ctx, p.opts.Cwd, project)
		return func() {
			if err != nil {
				p.memory.load.fail(p, locales.ClaudecfgMemoryLoadFailed(), err)
				return
			}
			p.memory.data = &m
			p.memory.load.succeed()
		}
	})
}

// typeLabel 是记忆的类型。
func typeLabel(t string) string {
	switch t {
	case "user":
		return locales.ClaudecfgMemoryTypeUser()
	case "feedback":
		return locales.ClaudecfgMemoryTypeFeedback()
	case "project":
		return locales.ClaudecfgMemoryTypeProject()
	case "reference":
		return locales.ClaudecfgMemoryTypeReference()
	}
	return t
}

func fileLabel(path, def string) string {
	path = strings.TrimRight(path, "/")
	if i := strings.LastIndexByte(path, '/'); i >= 0 && path[i+1:] != "" {
		return path[i+1:]
	}
	return def
}

// memoryTitle 是记忆页的标题，也是设备页上进这一页的那一行：工具描述里记忆页列规则文件（caps.rule_files）的叫「规则与指令」，
// 否则叫「记忆」。
func memoryTitle(h sessionproto.HarnessInfo) string {
	if h.Caps.RuleFiles {
		return locales.ClaudecfgRules()
	}
	return locales.ClaudecfgMemory()
}

// memoryHeaders 是记忆页的标题和两组的说明、第二组的标题：用户指令那一组说所有项目通用的指令文件（files.global_rules）；
// 列规则文件（caps.rule_files）的第二组是工作区与规则文件，否则是自动记忆。说明里要用的文件描述里没有时不显示那句。
func memoryHeaders(h sessionproto.HarnessInfo) (title, instFooter, secondTitle, secondFooter string) {
	if h.Files.GlobalRules != "" {
		instFooter = locales.ClaudecfgMemoryInstructionsFooter(h.Files.GlobalRules, h.Names.Short)
	}
	if h.Caps.RuleFiles {
		return memoryTitle(h), instFooter, locales.ClaudecfgWorkspaceRules(), workspaceRulesFooter(h.Files)
	}
	return memoryTitle(h), instFooter, locales.ClaudecfgAutoMemory(), locales.ClaudecfgAutoMemoryFooter(h.Names.Short)
}

// workspaceRulesFooter 是工作区与规则文件那一组的说明：工作区里的指令文件（也认的另一个名字跟在后面）和放规则文件的目录；
// 描述里没有规则目录时为空。
func workspaceRulesFooter(f sessionproto.HarnessFiles) string {
	if f.RulesDir == "" {
		return ""
	}
	files := f.Instructions
	if f.InstructionsAlt != "" {
		files = locales.ClaudecfgFileOrAlt(f.Instructions, f.InstructionsAlt)
	}
	return locales.ClaudecfgWorkspaceRulesFooter(files, f.RulesDir)
}

func (p *Page) memoryPage(c *ui.Context) {
	m := p.memory.data
	h := p.harness()
	title, instFooter, secondTitle, secondFooter := memoryHeaders(h)
	pageTitle(c, title, p.back, nil)
	body(c, "memory", func() {
		widget.Group(c, locales.ClaudecfgMemoryInstructions(), instFooter, func(l *widget.List) {
			if p.memory.load.render(l, locales.ClaudecfgMemoryLoadFailed(), p.reloadMemory) || m == nil {
				return
			}
			summary := locales.ClaudecfgMemoryInstructionsMissing()
			if m.Instructions.Exists {
				summary = sizeText(m.Instructions.Size)
			}
			docFile := fileLabel(m.Instructions.Path, h.Files.Instructions)
			entry(l, docFile, docFile, summary, "", true, func() {
				p.openDocument(document{path: m.Instructions.Path, title: locales.ClaudecfgMemoryInstructions(), file: docFile,
					placeholder: locales.ClaudecfgMemoryInstructionsPlaceholder()})
			})
		})
		if p.memory.load.hasError() {
			return
		}
		widget.Group(c, secondTitle, secondFooter, func(l *widget.List) {
			if m == nil {
				loadingRow(l, locales.CommonLoading())
				return
			}
			p.autoMemoryRows(l, *m, h)
		})
		if m != nil && (m.Index != nil || h.Caps.RuleFiles) {
			p.memoryFiles(c, *m, h)
		}
	})
}

func (p *Page) autoMemoryRows(l *widget.List, m coreapi.Memory, h sessionproto.HarnessInfo) {
	c := l.Context()
	if h.Caps.AutoMemory {
		p.autoMemoryToggle(c, l, m)
		p.autoDreamToggle(c, l, m)
	}
	p.memoryProjectRow(c, l, m)
	if idx := m.Index; idx != nil {
		idxName := fileLabel(idx.Path, cmp.Or(h.Files.MemoryIndex, h.Files.Instructions))
		summary, value := locales.ClaudecfgMemoryIndexMissing(), ""
		if idx.Exists {
			summary, value = locales.ClaudecfgMemoryIndex(), sizeText(idx.Size)
		}
		entry(l, idxName, idxName, summary, value, true, func() {
			p.openDocument(document{path: idx.Path, title: idxName, file: idxName, placeholder: locales.ClaudecfgMemoryIndexPlaceholder()})
		})
	}
}

func (p *Page) runMemoryToggle(op func(context.Context) error) {
	p.memory.working = true
	p.async(func(ctx context.Context) func() {
		err := op(ctx)
		return func() {
			p.memory.working = false
			if err != nil {
				p.failed(locales.ClaudecfgChangeFailed(), err)
			}
			p.reloadMemory()
		}
	})
}

func (p *Page) autoMemoryToggle(c *ui.Context, l *widget.List, m coreapi.Memory) {
	on := m.AutoMemory && !m.ForcedOff
	summary := ""
	if m.ForcedOff {
		summary = locales.ClaudecfgAutoMemoryForcedOff()
	}
	if l.SwitchRow("auto-memory", locales.ClaudecfgAutoMemoryEnable(), summary, &on, m.ForcedOff || p.memory.working) {
		p.runMemoryToggle(func(ctx context.Context) error { return p.opts.Core.SetAutoMemory(ctx, on) })
	}
}

func (p *Page) autoDreamToggle(c *ui.Context, l *widget.List, m coreapi.Memory) {
	on := m.AutoDream
	if l.SwitchRow("auto-dream", locales.ClaudecfgAutoDreamEnable(), locales.ClaudecfgAutoDreamSummary(), &on, p.memory.working) {
		p.runMemoryToggle(func(ctx context.Context) error { return p.opts.Core.SetAutoDream(ctx, on) })
	}
}

func (p *Page) memoryProjectRow(c *ui.Context, l *widget.List, m coreapi.Memory) {
	switch {
	case m.CustomDir != "":
		l.Row(widget.Row{Title: locales.ClaudecfgMemoryDir(), Summary: m.CustomDir, Value: locales.ClaudecfgMemoryDirShared()})
	case len(m.Projects) > 0:
		var labels []string
		selected := 0
		for i, pr := range m.Projects {
			label := pr.Label
			if pr.Default {
				label = locales.ClaudecfgMemoryDefaultProject(label)
			}
			labels = append(labels, label)
			if pr.Key == m.Selected {
				selected = i
			}
		}
		item(l, locales.ClaudecfgMemoryProject(), "", func() {
			choice(c, "project", locales.ClaudecfgMemoryProject(), labels, selected, false, func(i int) {
				p.memory.project = m.Projects[i].Key
				p.reloadMemory()
			})
		})
	}
}

func (p *Page) memoryFiles(c *ui.Context, m coreapi.Memory, h sessionproto.HarnessInfo) {
	groupTitle := locales.ClaudecfgMemoryFiles(len(m.Files))
	if h.Caps.RuleFiles {
		groupTitle = locales.ClaudecfgRulesFiles(len(m.Files))
	}
	widget.Group(c, groupTitle, "", func(l *widget.List) {
		if len(m.Files) == 0 {
			emptyRow(l, locales.ClaudecfgMemoryFilesEmpty(), locales.ClaudecfgMemoryFilesEmptyHint())
		}
		for _, f := range m.Files {
			name := f.Name
			if name == "" {
				name = f.FileName
			}
			summary := f.Description
			if summary == "" {
				summary = f.FileName
			}
			ui.Column(c.Key(f.Path)).Children(func() {
				entry(l, f.Path, name, clipLine(summary, 90), typeLabel(f.Type), true, func() {
					p.openDocument(document{path: f.Path, title: name, file: f.FileName, deletable: true})
				})
			})
		}
	})
}

// ---------- 文档编辑 ----------

// document 是要编辑的一个文件。
type document struct {
	path, title, file, placeholder string
	deletable                      bool // 一条记忆：可以删
}

type documentState struct {
	doc             document
	loading         bool
	saved           string // 读到或存下的内容
	sha             string // 写回时比对的版本；原来不存在时是空串
	draft           string
	saving          bool
	conflict        bool // 正问着：文件在编辑期间被改过了，覆盖不覆盖
	leaving         bool // 正问着：放弃未保存的更改吗
	deleting        bool
	preview         bool // 在看排好的样子（预览），不是在编辑；有内容的打开时先预览
	wrapPreviewCode bool // 预览模式：代码块是否自动折行（默认 false）
	noWrapEdit      bool // 编辑模式：输入框是否关闭折行（默认 false，即默认折行）
	copiedAt        time.Time
	md              *chatview.Document
	scope           *async.Scope // 这次打开的作用域：离开再打开就换一个新的
	readSlot        *async.Slot
}

func (p *Page) openDocument(d document) {
	sc := p.push(viewDocument)
	p.doc = documentState{doc: d, loading: true, md: chatview.NewDocument(), scope: sc, readSlot: sc.Slot()}
	p.doc.readSlot.GoTimeout(timeout, func(ctx context.Context) func() {
		got, err := p.opts.Core.ReadMemoryFile(ctx, d.path)
		return func() {
			p.doc.loading = false
			if err != nil {
				p.backScope(sc)
				p.failed(locales.ClaudecfgReadFailed(), err)
				return
			}
			p.doc.saved, p.doc.draft = got.Content, got.Content
			p.doc.preview = strings.TrimSpace(got.Content) != ""
			if got.Exists {
				p.doc.sha = got.SHA
			}
		}
	})
}

func (p *Page) saveDocument(force bool) {
	s := &p.doc
	s.saving = true
	path, content, sha, stay := s.doc.path, s.draft, s.sha, s.scope
	p.async(func(ctx context.Context) func() {
		newSHA, err := p.opts.Core.WriteMemoryFile(ctx, path, content, sha, force)
		return func() {
			if err == nil {
				p.reloadMemory()
			}
			if !stay.Alive() { // 存的时候已经离开了这份文件，现在的页面是另一次打开的
				return
			}
			s.saving = false
			switch {
			case errors.Is(err, coreapi.ErrConflict):
				s.conflict = true
			case err != nil:
				p.failed(locales.ClaudecfgSaveError(), err)
			default:
				s.saved, s.sha = content, newSHA
			}
		}
	})
}

func (p *Page) leaveDocument() {
	s := &p.doc
	if !s.loading && s.draft != s.saved {
		s.leaving = true
		return
	}
	p.back()
}

// documentPage 是整页的文件编辑（同手机版的 DocumentEditorScreen）：上面一行文件名和大小，右边「预览 / 编辑」切换；中间是正文，
// 预览时照聊天里回答的样子排（去掉开头的 --- 前言块），编辑时是输入框；有改动时底下是保存、放弃。保存时文件在编辑期间被改过
// （多半是 Claude 改的）先问一声。
func (p *Page) documentPage(c *ui.Context) {
	s := &p.doc
	k := widget.Of(c)
	dirty := !s.loading && s.draft != s.saved
	pageTitle(c, s.doc.title, p.leaveDocument, func() { p.documentTitleActions(c) })
	ui.Column(c).Grow(1).MinHeight(0).FillWidth().MaxWidth(widget.PageWidth).AlignSelf(ui.Center).Padding(8, 16, 16, 16).Gap(8).
		Children(func() {
			size := int64(len(s.draft))
			over := size > coreapi.MaxMemoryFile
			p.documentHeaderRow(c, size, over)
			if s.loading {
				// 外层 Column 已有 16 DIP 左右留白，直接画卡片避免 widget.Group 再叠加 16 DIP 外边距导致加载态窄 32 DIP。
				card := widget.CardSurface(k).Paint(ui.Column(c.Key("loading"))).FillWidth().Clip().Padding(4, 0)
				card.Children(func() {
					ui.Row(c).FillWidth().MinHeight(44).Padding(8, 16).Gap(12).AlignItems(ui.Center).Children(func() {
						ui.Text(c, locales.CommonLoading()).FontSize(widget.SizeBodyM).TextColor(k.Text).Grow(1)
						widget.Spinner(c).Size(widget.SpinnerSM, widget.SpinnerSM).Label(locales.CommonLoading())
					})
				})
				return
			}
			if s.preview {
				p.documentPreview(c)
			} else {
				// 正文在一张白卡片里，占满剩下的高
				editor := ui.TextAreaBase(c.Key("document"), &s.draft).Placeholder(s.doc.placeholder).Label(s.doc.file).
					Disabled(s.saving).Grow(1).FillWidth().Padding(14, 16).FontSize(widget.SizeBodyL).LineHeight(1.55).
					PlaceholderColor(k.Tertiary).TextColor(k.Text).FocusRing(false)
				if s.noWrapEdit {
					editor.NoWrap()
				}
				widget.CardSurface(k).Paint(editor)
			}
			if dirty || s.saving {
				p.saveBar(c, over)
			}
		})
	p.documentDialogs(c)
}

func (p *Page) documentTitleActions(c *ui.Context) {
	s := &p.doc
	wrapped := !s.noWrapEdit
	if s.preview {
		wrapped = s.wrapPreviewCode
	}
	wrapLabel := locales.ChatWrapLines()
	if wrapped {
		wrapLabel = locales.ChatUnwrapLines()
	}
	if widget.ToggleIconButton(c, widget.IconWrapText, wrapLabel, wrapped).Disabled(s.loading).Clicked() {
		if s.preview {
			s.wrapPreviewCode = !s.wrapPreviewCode
		} else {
			s.noWrapEdit = !s.noWrapEdit
		}
	}
	widget.CopyIconButton(c, &s.copiedAt, locales.ChatCopyAll(), s.draft, !s.loading && s.draft != "")
	if s.doc.deletable {
		widget.SmallDangerButton(c, locales.CommonDelete()).MinHeight(widget.ControlMD).Disabled(s.loading || s.saving).OnClick(func() { s.deleting = true })
	}
}

func (p *Page) documentHeaderRow(c *ui.Context, size int64, over bool) {
	s := &p.doc
	k := widget.Of(c)
	info := s.doc.file + " · " + sizeText(size) + " / 1 MiB"
	if over {
		info += " · " + locales.ClaudecfgDocumentOverLimit()
	}
	ui.Row(c).FillWidth().Padding(0, 0, 0, 16).AlignItems(ui.Center).Children(func() {
		ui.Text(c, info).FontSize(widget.SizeBodyXS).TextColor(k.Secondary).Grow(1)
		if !s.loading {
			mode := 1
			if s.preview {
				mode = 0
			}
			if widget.Segmented(c, "document-mode", locales.ClaudecfgDocumentMode(), &mode, locales.ClaudecfgDocumentPreview(),
				locales.CommonEdit()) {
				s.preview = mode == 0
			}
		}
	})
}

// documentPreview 是预览：正文照聊天里回答的样子排在一张白卡片里，能滚动；没有内容时说一句，点一下去编辑。
func (p *Page) documentPreview(c *ui.Context) {
	s := &p.doc
	k := widget.Of(c)
	body := stripFrontmatter(s.draft)
	if strings.TrimSpace(body) == "" {
		empty := ui.ButtonBase(c.Key("empty")).Label(locales.ClaudecfgDocumentEmptyEdit()).Grow(1).FillWidth().Cursor(ui.CursorText).Padding(24)
		widget.CardSurface(k).Paint(empty)
		empty.OnClick(func() { s.preview = false })
		empty.Children(func() {
			ui.Column(c).Grow(1).Center().Gap(6).Children(func() {
				ui.Text(c, locales.ClaudecfgDocumentEmpty()).FontSize(widget.SizeBodyXL).FontWeight(widget.Medium).TextColor(k.Text)
				ui.Text(c, s.doc.placeholder).FontSize(widget.SizeBodyM).TextColor(k.Secondary)
			})
		})
		return
	}
	box := ui.Scroll(c.Key("preview")).Grow(1).MinHeight(0).FillWidth()
	widget.CardSurface(k).Paint(box)
	box.Children(func() {
		ui.Column(c).FillWidth().Padding(14, 16).Children(func() { s.md.ViewWithCodeWrap(c, body, s.wrapPreviewCode).FillWidth() })
	})
}

// saveBar 是有改动时底下那一行：说明（超过上限时行首红警示图标提示），放弃、保存。
func (p *Page) saveBar(c *ui.Context, over bool) {
	s := &p.doc
	k := widget.Of(c)
	ui.Row(c).Gap(8).Padding(4, 0, 0, 16).AlignItems(ui.Center).Children(func() {
		if over {
			ui.Box(c).Grow(1).MinWidth(0).Children(func() {
				widget.InlineError(c, locales.ClaudecfgDocumentTooLarge())
			})
		} else {
			ui.Text(c, locales.ClaudecfgDocumentUnsaved()).FontSize(widget.SizeBodyXS).TextColor(k.Secondary)
			ui.Spacer(c)
		}
		widget.SmallButton(c, locales.ClaudecfgDiscard()).Disabled(s.saving).OnClick(func() { s.draft = s.saved })
		label := locales.CommonSave()
		if s.saving {
			label = locales.ClaudecfgSaving()
		}
		widget.SmallPrimaryButton(c, label).Disabled(s.saving || over).OnClick(func() { p.saveDocument(false) })
	})
}

// stripFrontmatter 去掉正文开头的 --- 前言块（记忆文件的 name、description、type）：预览时不显示，Markdown 会把它排成分隔线和标题
// （同手机版的 stripFrontmatter）。没有收尾的 --- 时原样。
func stripFrontmatter(text string) string {
	if !strings.HasPrefix(text, "---") {
		return text
	}
	lines := strings.Split(text, "\n")
	if strings.TrimSpace(lines[0]) != "---" {
		return text
	}
	for i := 1; i < len(lines); i++ {
		if strings.TrimSpace(lines[i]) == "---" {
			return strings.TrimLeft(strings.Join(lines[i+1:], "\n"), "\n")
		}
	}
	return text
}

func (p *Page) documentDialogs(c *ui.Context) {
	s := &p.doc
	if alert(c, &s.conflict, locales.ClaudecfgConflictTitle(), locales.ClaudecfgConflictMessage(),
		widget.Destructive, locales.CommonCancel(), locales.CommonSaveAnyway()) == 1 {
		p.saveDocument(true)
	}
	if alert(c, &s.leaving, locales.ClaudecfgDiscardTitle(), "", widget.Destructive, locales.CommonCancel(), locales.ClaudecfgDiscard()) == 1 {
		p.back()
	}
	message := locales.ClaudecfgMemoryDeleteMessage(s.doc.file)
	if alert(c, &s.deleting, locales.ClaudecfgMemoryDeleteTitle(), message, widget.Destructive, locales.CommonCancel(), locales.CommonDelete()) == 1 {
		path, stay := s.doc.path, s.scope
		s.saving = true
		p.async(func(ctx context.Context) func() {
			err := p.opts.Core.DeleteMemory(ctx, path)
			return func() {
				if stay.Alive() {
					p.doc.saving = false
				}
				if err != nil {
					p.failed(locales.ClaudecfgDeleteFailed(), err)
				} else {
					p.backScope(stay)
				}
				p.reloadMemory()
			}
		})
	}
}
