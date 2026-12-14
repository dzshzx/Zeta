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
	"github.com/dzshzx/Zeta/windows/internal/ui/viewstate"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/style"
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

func (p *Page) memoryPage() {
	m := p.memory.data
	h := p.harness()
	title, instFooter, secondTitle, secondFooter := memoryHeaders(h)
	pageTitle(title, p.back, nil)
	body("memory", func() {
		widget.Group(locales.ClaudecfgMemoryInstructions(), instFooter, func(l *widget.List) {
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
		widget.Group(secondTitle, secondFooter, func(l *widget.List) {
			if m == nil {
				loadingRow(l, locales.CommonLoading())
				return
			}
			p.autoMemoryRows(l, *m, h)
		})
		if m != nil && (m.Index != nil || h.Caps.RuleFiles) {
			p.memoryFiles(*m, h)
		}
	})
}

func (p *Page) autoMemoryRows(l *widget.List, m coreapi.Memory, h sessionproto.HarnessInfo) {
	if h.Caps.AutoMemory {
		p.autoMemoryToggle(l, m)
		p.autoDreamToggle(l, m)
	}
	p.memoryProjectRow(l, m)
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

func (p *Page) autoMemoryToggle(l *widget.List, m coreapi.Memory) {
	on := m.AutoMemory && !m.ForcedOff
	summary := ""
	if m.ForcedOff {
		summary = locales.ClaudecfgAutoMemoryForcedOff()
	}
	l.SwitchRow("auto-memory", locales.ClaudecfgAutoMemoryEnable(), summary, &on, m.ForcedOff || p.memory.working).OnChange(viewstate.Action(func() {
		p.runMemoryToggle(func(ctx context.Context) error { return p.opts.Core.SetAutoMemory(ctx, on) })
	}))
}

func (p *Page) autoDreamToggle(l *widget.List, m coreapi.Memory) {
	on := m.AutoDream
	l.SwitchRow("auto-dream", locales.ClaudecfgAutoDreamEnable(), locales.ClaudecfgAutoDreamSummary(), &on, p.memory.working).OnChange(viewstate.Action(func() {
		p.runMemoryToggle(func(ctx context.Context) error { return p.opts.Core.SetAutoDream(ctx, on) })
	}))
}

func (p *Page) memoryProjectRow(l *widget.List, m coreapi.Memory) {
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
			choice("project", locales.ClaudecfgMemoryProject(), labels, selected, false, func(i int) {
				p.memory.project = m.Projects[i].Key
				p.reloadMemory()
			})
		})
	}
}

func (p *Page) memoryFiles(m coreapi.Memory, h sessionproto.HarnessInfo) {
	groupTitle := locales.ClaudecfgMemoryFiles(len(m.Files))
	if h.Caps.RuleFiles {
		groupTitle = locales.ClaudecfgRulesFiles(len(m.Files))
	}
	widget.Group(groupTitle, "", func(l *widget.List) {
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
			ui.Column().Key(f.Path).Children(func() {
				entry(l, f.Path, name, clipLine(summary, 90), typeLabel(f.Type), true, func() {
					p.openDocument(document{path: f.Path, title: name, file: f.FileName, deletable: true})
				})
			})
		}
	})
}

type document struct {
	path, title, file, placeholder string
	deletable                      bool // 一条记忆：可以删
}

type documentState struct {
	doc      document
	loading  bool
	saved    string // 读到或存下的内容
	sha      string // 写回时比对的版本；原来不存在时是空串
	draft    string
	saving   bool
	conflict bool // 正问着：文件在编辑期间被改过了，覆盖不覆盖
	leaving  bool // 正问着：放弃未保存的更改吗
	deleting bool
	preview  bool // 在看排好的样子（预览），不是在编辑；有内容的打开时先预览
	copiedAt time.Time
	md       *chatview.Document
	scope    *async.Scope // 这次打开的作用域：离开再打开就换一个新的
	readSlot *async.Slot
}

func (p *Page) openDocument(d document) {
	sc := p.push(viewDocument)
	md := chatview.NewDocument()
	md.WrapLines = p.wrapLines
	md.SetWrapLines = p.setWrapLines
	p.doc = documentState{doc: d, loading: true, md: md, scope: sc, readSlot: sc.Slot()}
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
func (p *Page) documentPage() {
	s := &p.doc
	k := widget.Of()
	pageTitle(s.doc.title, p.leaveDocument, func() { p.documentTitleActions() })
	ui.Column().Style(style.Grow(1), style.MinHeight(0), style.Width(style.Fill), style.MaxWidth(widget.PageWidth), style.AlignSelf(style.Center), style.Padding(8, 16, 16, 16), style.Gap(8)).
		Children(func() {
			p.documentHeaderRow()
			if s.loading {
				// 外层 Column 已有 16 DIP 左右留白，直接用无外边距 Card 避免 widget.Group 叠加 16 DIP 导致加载态窄 32 DIP。
				widget.Card(func(l *widget.List) {
					loadingRow(l, locales.CommonLoading())
				}).Key("loading").
					Style(style.Width(style.Fill))
				return
			}
			if s.preview {
				ui.DynamicOn(viewstate.Bind(func() string { return s.draft }), p.documentPreview)
			} else {
				// 正文在一张白卡片里，占满剩下的高
				editor := widget.TextArea(&s.draft, 0, 0).Placeholder(s.doc.placeholder).Key("document").Label(s.doc.file).
					Disabled(s.saving).Style(style.Grow(1), style.Width(style.Fill), style.Padding(14, 16), style.FontSize(widget.SizeBodyL), style.LineHeight(1.55), style.PlaceholderColor(k.Tertiary), style.TextColor(k.Text)).FocusRing(false)
				if !p.wrapLines() {
					editor.Style(style.NoWrap(true))
				}
				widget.CardSurface(k).Paint(editor)
			}
			ui.Show(viewstate.Bind(func() bool { return s.draft != s.saved || s.saving }), func() {
				ui.DynamicOn(viewstate.Bind(func() bool { return int64(len(s.draft)) > coreapi.MaxMemoryFile }), func(over bool) { p.saveBar(over) })
			})
		})
	p.documentDialogs()
}

func (p *Page) documentTitleActions() {
	s := &p.doc
	wrapped := p.wrapLines()
	wrapLabel := locales.ChatWrapLines()
	if wrapped {
		wrapLabel = locales.ChatUnwrapLines()
	}
	widget.ToggleIconButton(widget.IconWrapText, wrapLabel, wrapped).Disabled(s.loading).OnClick(viewstate.Action(func() {
		p.setWrapLines(!wrapped)
	}))
	widget.CopyIconButton(&s.copiedAt, locales.ChatCopyAll(), func() string { return s.draft }, true).
		Disabled(viewstate.Bind(func() bool { return s.loading || s.draft == "" }))
	ui.Show(viewstate.Bind(func() bool { return s.doc.deletable }), func() {
		widget.SmallDangerButton(locales.CommonDelete(), widget.ButtonHeight(widget.ControlMD)).Disabled(s.loading || s.saving).OnClick(viewstate.Action(func() { s.deleting = true }))
	})
}

func (p *Page) documentHeaderRow() {
	s := &p.doc
	k := widget.Of()
	info := viewstate.Bind(func() string {
		size := int64(len(s.draft))
		text := s.doc.file + " · " + sizeText(size) + " / " + sizeLimitText(coreapi.MaxMemoryFile)
		if size > coreapi.MaxMemoryFile {
			text += " · " + locales.ClaudecfgDocumentOverLimit()
		}
		return text
	})
	ui.Row().Style(style.Width(style.Fill), style.Padding(0, 0, 0, 16), style.Align(style.Center)).Children(func() {
		ui.Text(info).Style(style.FontSize(widget.SizeBodyXS), style.TextColor(k.Secondary), style.Grow(1))
		if !s.loading {
			mode := 1
			if s.preview {
				mode = 0
			}
			widget.Segmented("document-mode", locales.ClaudecfgDocumentMode(), &mode, locales.ClaudecfgDocumentPreview(),
				locales.CommonEdit()).OnChange(viewstate.Action(func() {
				s.preview = mode == 0
			}))
		}
	})
}

func (p *Page) documentPreview(draft string) {
	s := &p.doc
	k := widget.Of()
	body := stripFrontmatter(draft)
	if strings.TrimSpace(body) == "" {
		empty := ui.ButtonBase().Key("empty").Label(locales.ClaudecfgDocumentEmptyEdit()).Style(style.Grow(1), style.Width(style.Fill), style.Cursor(style.CursorText), style.Padding(24))
		widget.CardSurface(k).Paint(empty)
		empty.OnClick(viewstate.Action(func() { s.preview = false }))
		empty.Children(func() {
			ui.Column().Style(style.Grow(1), style.Align(style.Center), style.Justify(style.Center), style.Gap(6)).Children(func() {
				ui.Text(locales.ClaudecfgDocumentEmpty()).Style(style.FontSize(widget.SizeBodyXL), style.FontWeight(style.Weight(widget.WeightSectionTitle)), style.TextColor(k.Text))
				ui.Text(s.doc.placeholder).Style(style.FontSize(widget.SizeBodyM), style.TextColor(k.Secondary))
			})
		})
		return
	}
	box := ui.ScrollView().Key("preview").Style(style.Grow(1), style.MinHeight(0), style.Width(style.Fill))
	widget.CardSurface(k).Paint(box)
	box.Children(func() {
		ui.Column().Style(style.Width(style.Fill), style.Padding(14, 16)).Children(func() { s.md.View(body).Style(style.Width(style.Fill)) })
	})
}

func (p *Page) saveBar(over bool) {
	s := &p.doc
	k := widget.Of()
	ui.Row().Style(style.Gap(8), style.Padding(4, 0, 0, 16), style.Align(style.Center)).Children(func() {
		if over {
			ui.Box().Style(style.Grow(1), style.MinWidth(0)).Children(func() {
				widget.InlineError(locales.ClaudecfgDocumentTooLarge())
			})
		} else {
			ui.Text(locales.ClaudecfgDocumentUnsaved()).Style(style.FontSize(widget.SizeBodyXS), style.TextColor(k.Secondary))
			ui.Spacer()
		}
		widget.SmallButton(locales.ClaudecfgDiscard()).Disabled(s.saving).OnClick(viewstate.Action(func() { s.draft = s.saved }))
		label := locales.CommonSave()
		if s.saving {
			label = locales.ClaudecfgSaving()
		}
		widget.SmallPrimaryButton(label).Disabled(s.saving || over).OnClick(viewstate.Action(func() { p.saveDocument(false) }))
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

func (p *Page) documentDialogs() {
	s := &p.doc
	confirm(&s.conflict, locales.ClaudecfgConflictTitle(), locales.ClaudecfgConflictMessage(),
		widget.Destructive, locales.CommonCancel(), locales.CommonSaveAnyway(), func() {
			p.saveDocument(true)
		})
	confirm(&s.leaving, locales.ClaudecfgDiscardTitle(), "", widget.Destructive, locales.CommonCancel(), locales.ClaudecfgDiscard(), func() {
		p.back()
	})

	message := locales.ClaudecfgMemoryDeleteMessage(s.doc.file)
	confirm(&s.deleting, locales.ClaudecfgMemoryDeleteTitle(), message, widget.Destructive, locales.CommonCancel(), locales.CommonDelete(), func() {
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
	})
}
