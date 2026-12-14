package chatpage

import (
	"crypto/rand"
	"net/url"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/richtext"
)

// 快捷键和右键菜单走同一条路。一次粘贴只改一次文档，撤销也只需一次。
func (a *Page) draftCommand(p *chatPane, svc ui.Clipboard, name string) bool {
	d := &p.input.doc
	switch name {
	case "paste", "pasteAndMatchStyle":
		a.pasteDraft(p, svc, name == "pasteAndMatchStyle")
	case "copy", "cut":
		start, end := selected(d)
		if start == end {
			return true
		}
		svc.SetData(copyDraft(d.Text(), start, end))
		if name == "cut" && !replaceEntireDraft(d, "") {
			d.InsertText("")
		}
	case "selectAll":
		return selectDraftCode(d)
	case "delete":
		return replaceEntireDraft(d, "")
	default:
		return false
	}
	return true
}

func selected(d *richtext.Document) (int, int) {
	a, b := d.Selection()
	return min(a, b), max(a, b)
}

// 全选删除或替换成纯文本后，清掉空末行继承的代码块或表格样式。
func replaceEntireDraft(d *richtext.Document, s string) bool {
	start, end := selected(d)
	if start != 0 || end == 0 || end != d.Text().Len() {
		return false
	}
	if s != "" {
		if _, _, code := selectedCode(d); code {
			return false
		}
	}
	d.Edit(func(e *richtext.Edit) {
		e.Replace(0, end, richtext.NewText(pasteLines(s)))
		n := e.Text().Len()
		e.FormatParagraphs(n, n, func(s *richtext.ParagraphStyle) { *s = richtext.ParagraphStyle{} })
		e.Select(n, n)
	})
	d.SetTypingAttributes(richtext.Attributes{})
	return true
}

// 两端没选全的段落不带项目符号、标题或表格样式。恰好选到下一行行首时只复制换行。
// 保留代码的行属性，让跨行选择的代码仍按纯代码复制。
func draftSelection(all richtext.Text, start, end int) richtext.Text {
	t := all
	if start != 0 || end != all.Len() {
		t = all.Slice(start, end)
	}
	clearStyle := func(s *richtext.ParagraphStyle) {
		if !s.CodeBlock {
			*s = richtext.ParagraphStyle{}
		}
	}
	if a, _ := all.ParagraphRange(start); start > a {
		t = t.FormatParagraphs(0, 0, clearStyle)
	}
	if a, b := all.ParagraphRange(end); end == a || end < b {
		t = t.FormatParagraphs(t.Len(), t.Len(), clearStyle)
	}
	return t
}

func copyDraft(all richtext.Text, start, end int) transfer.Data {
	t := draftSelection(all, start, end)
	// 只复制代码时，终端和代码编辑器应拿到选中的代码，不带围栏。
	code, table := true, true
	hasTable, folded := false, false
	for _, p := range t.Paragraphs() {
		code = code && p.Style.CodeBlock
		table = table && p.Style.Row != richtext.NoRow
		hasTable = hasTable || p.Style.Row != richtext.NoRow
		for _, r := range p.Runs {
			if r.Attributes.Attachment != nil {
				folded = true
				break
			}
		}
	}
	if folded {
		// 保持编辑器内的折叠状态，只在导出时还原正文。纯代码不能让 Markdown 序列化补上围栏。
		if code {
			t = t.FormatParagraphs(0, t.Len(), func(st *richtext.ParagraphStyle) { *st = richtext.ParagraphStyle{} })
		}
		return transfer.TextData(draftText(t, true))
	}
	var plain, markup string
	switch {
	case table:
		plain = t.String()
		markup = tableHTML(plain)
	case hasTable:
		// 混合内容的制表符留给纯文本目标，HTML 提供真实表格。
		plain, markup = t.String(), mixedTableHTML(t)
	case code:
		plain, markup = t.String(), t.HTML()
	default:
		plain, markup = draftText(t, true), t.HTML()
	}
	formats := []transfer.Representation{
		transfer.Bytes(transfer.Text, []byte(plain)),
		transfer.Bytes(transfer.HTML, []byte(markup)),
	}
	return transfer.New(transfer.NewItem(formats...))
}

const (
	maxClipboardHTML                 = 100000
	pasteLinkPrefix                  = "zeta-paste:"
	vscodeData       transfer.Format = "vscode-editor-data"
)

func clipString(data transfer.Data, format transfer.Format) string {
	b, _ := data.Read(format)
	return string(b)
}

// 只展开这次粘贴用得到的格式。VS Code 的语法着色不作为富文本插入。
func pasteFormats(data transfer.Data) (plain, md, html string) {
	plain = clipString(data, transfer.Text)
	if plain != "" {
		if _, err := data.Read(vscodeData); err == nil {
			return plain, "", ""
		}
	}
	md = clipString(data, transfer.Markdown)
	if md != "" && (plain == "" || md == plain || pasteLines(md) == pasteLines(plain)) {
		// 回答的原文同时提供纯文本和 Markdown。HTML 可能省去图片、空行和缩进。
		return md, md, ""
	}
	return plain, md, clipString(data, transfer.HTML)
}

type pasteClipboard interface {
	Text() string
	Formats() []transfer.Format
	Data(...transfer.Format) transfer.Data
}

func (a *Page) pasteDraft(p *chatPane, svc pasteClipboard, literal bool) {
	d := &p.input.doc
	if literal {
		pasteText(d, svc.Text())
		return
	}
	// Windows 读取一组格式时，损坏的 HTML 会使整组读取失败。文件单独取，图片只在没有可用正文时取。
	formats := svc.Formats()
	if slices.Contains(formats, transfer.FileList) {
		if paths, err := svc.Data(transfer.FileList).Files(); err == nil && len(paths) > 0 {
			a.addPaths(p, paths)
			return
		}
	}
	data := svc.Data(transfer.Text, transfer.HTML, transfer.Markdown, vscodeData)
	plain, md, html := pasteFormats(data)
	if len(data.Items()) == 0 {
		plain = svc.Text()
	}
	rich, image := readDraftHTML(html, plain)
	if image && slices.Contains(formats, transfer.PNG) && a.pasteImage(p, svc.Data(transfer.PNG)) {
		return
	}
	start, end := selected(d)
	if d.Text().ParagraphStyleAt(start).CodeBlock || d.TypingAttributes().Code {
		pasteText(d, plain)
		return
	}
	if foldPaste(d, plain) {
		return
	}
	if start < end && webAddress(plain) && linkableSelection(d.Text().Slice(start, end)) {
		d.SetLink(plain)
		d.SetSelection(end, end)
		return
	}
	if rich.Len() > 0 {
		insertFormatted(d, rich)
		return
	}
	if md != "" && len(md) <= maxClipboardHTML {
		insertFormatted(d, restoreDraftText(pasteLines(md)))
		return
	}
	if webAddress(plain) && start == end {
		insertRun(d, plain, richtext.Attributes{Link: plain})
		return
	}
	insertLiteral(d, plain)
}

// 粘贴的格式只覆盖新内容。接着打字时恢复原来的正文样式。
func insertFormatted(d *richtext.Document, text richtext.Text) {
	var typing richtext.Attributes
	if a, b := d.Selection(); a == b {
		typing = d.TypingAttributes()
	}
	d.Insert(text)
	d.SetTypingAttributes(typing)
}

func linkableSelection(t richtext.Text) bool {
	for _, p := range t.Paragraphs() {
		if p.Style.CodeBlock {
			return false
		}
		for _, r := range p.Runs {
			if r.Attributes.Attachment != nil {
				return false
			}
		}
	}
	return strings.TrimSpace(t.String()) != ""
}

func webAddress(s string) bool {
	if !strings.Contains(s, "://") || strings.IndexFunc(s, unicode.IsSpace) >= 0 {
		return false
	}
	u, err := url.Parse(s)
	return err == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Hostname() != ""
}

func pasteText(d *richtext.Document, s string) {
	if !foldPaste(d, s) {
		insertLiteral(d, s)
	}
}

func pasteLines(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n")
}

// mygo 覆盖选区时会继承首字的链接，删除后继续输入也一样。折叠标签的链接只供点击展开。
func clearPasteLink(d *richtext.Document) {
	if a := d.TypingAttributes(); strings.HasPrefix(a.Link, pasteLinkPrefix) {
		a.Link = ""
		d.SetTypingAttributes(a)
	}
}

func insertLiteral(d *richtext.Document, s string) {
	if s == "" {
		return
	}
	if !replaceEntireDraft(d, s) {
		clearPasteLink(d)
		d.InsertText(s)
	}
}

// 长日志只在输入框里占一个位置。正文留在本地，复制、存草稿和发送时都使用完整内容。
func foldPaste(d *richtext.Document, s string) bool {
	if !widget.LongText(s) {
		return false
	}
	s = pasteLines(s)
	name := locales.ComposerPastedText(utf8.RuneCountInString(s))
	box := widget.InlineFile(name)
	box.Data = s
	a := richtext.Attributes{Attachment: box, Link: pasteLinkPrefix + rand.Text()}
	insertRun(d, string(richtext.ObjectReplacement), a)
	return true
}

// 保留光标所在段落的样式，在标题、列表、代码块行首插入时也一样。
func insertRun(d *richtext.Document, s string, attrs richtext.Attributes) {
	a, b := selected(d)
	d.Edit(func(e *richtext.Edit) {
		e.ReplaceString(a, b, s, attrs)
		at := a + utf8.RuneCountInString(s)
		e.Select(at, at)
	})
}

func (in *draftEditor) expandPaste(link string) {
	t := in.doc.Text()
	for at, r := range t.Runs(0, t.Len()) {
		if r.Attributes.Link != link || r.Attributes.Attachment == nil {
			continue
		}
		s, ok := r.Attributes.Attachment.Data.(string)
		if !ok {
			continue
		}
		in.doc.Edit(func(e *richtext.Edit) {
			e.ReplaceString(at, at+1, s, richtext.Attributes{})
			end := at + utf8.RuneCountInString(s)
			e.Select(end, end)
		})
		return
	}
}
