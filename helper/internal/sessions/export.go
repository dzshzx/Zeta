package sessions

import (
	"cmp"
	"strings"

	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/dzshzx/Zeta/helper/internal/harness"
	"github.com/dzshzx/Zeta/helper/locales"
	"github.com/dzshzx/Zeta/helper/nextsuggest"
	"github.com/dzshzx/Zeta/helper/sessionstore"
)

// ExportSession 导出会话记录 path：标题和 Markdown。
func ExportSession(path, lang string) (markdown, title string, err error) {
	rec := harness.OpenRecord(path)
	s, _, err := rec.Summarize(nil)
	if err != nil {
		return "", "", err
	}
	s = cleanSummary(s)
	title = s.Title
	if title == "" && s.PreviewCode() != "" {
		title = locales.M("previewImage").In(lang)
	}
	if title == "" {
		title = fsutil.RunePrefix(s.Preview, 40)
	}
	if title == "" {
		title = locales.M("exportUntitled").In(lang)
	}
	title = fsutil.Squash(title)
	blocks, results, err := rec.ExportBlocks()
	if err != nil {
		return "", "", err
	}
	return RenderExport(title, blocks, results, lang), title, nil
}

func quoteBlock(lines []string) string {
	parts := strings.Split(strings.Join(lines, "\n\n"), "\n")
	for i, l := range parts {
		if l == "" {
			parts[i] = ">"
		} else {
			parts[i] = "> " + l
		}
	}
	return strings.Join(parts, "\n")
}

// RenderExport 把导出块写成 Markdown。
func RenderExport(title string, blocks []sessionstore.ExportBlock, results map[string]fsutil.Obj, lang string) string {
	parts := []string{"# " + title}
	answering := false
	for _, b := range blocks {
		switch b.Kind {
		case "user":
			parts = append(parts, renderUser(b, lang))
			answering = false
			continue
		case "peer":
			parts = append(parts, "## "+locales.M("exportPeer", "name", b.Name).In(lang)+"\n\n"+b.Text)
			answering = false
			continue
		case "notice":
			parts = append(parts, quoteBlock([]string{b.Notice.In(lang)}))
			answering = false
			continue
		}
		if b.Kind == "text" {
			clean, _ := nextsuggest.Strip(b.Text)
			if strings.TrimSpace(clean) == "" {
				continue
			}
			b.Text = clean
		}
		if !answering {
			parts = append(parts, "## "+locales.M("exportAssistant").In(lang))
			answering = true
		}
		switch b.Kind {
		case "text":
			parts = append(parts, b.Text)
		case "thinking":
			parts = append(parts, "<details>\n<summary>"+locales.M("exportThinking").In(lang)+"</summary>\n\n"+b.Text+"\n\n</details>")
		default:
			parts = append(parts, renderTool(b, results, lang))
		}
	}
	return strings.Join(parts, "\n\n") + "\n"
}

func renderUser(b sessionstore.ExportBlock, lang string) string {
	var filesList, body []string
	for _, l := range strings.Split(b.Text, "\n") {
		if p, ok := fsutil.AttachedPath(l); ok {
			filesList = append(filesList, p)
		} else {
			body = append(body, l)
		}
	}
	block := "## " + locales.M("exportUser").In(lang)
	if text := strings.TrimSpace(strings.Join(body, "\n")); text != "" {
		block += "\n\n" + text
	}
	for _, name := range filesList {
		block += "\n\n- " + name
	}
	if b.Images > 0 {
		block += "\n\n_" + locales.M("exportImages", "count", b.Images).In(lang) + "_"
	}
	return block
}

func renderTool(b sessionstore.ExportBlock, results map[string]fsutil.Obj, lang string) string {
	result, known := results[fsutil.ValueKey(b.ToolID)]
	status := locales.M("exportToolUnknown")
	switch {
	case known && fsutil.Truthy(result["is_error"]):
		status = locales.M("exportToolFailed")
	case known:
		status = locales.M("exportToolDone")
	}
	name := cmp.Or(b.Name, locales.M("exportToolNameless").In(lang))
	lines := []string{locales.M("exportTool", "name", name, "status", status).In(lang)}
	if b.Detail != "" {
		lines = append(lines, locales.M("exportToolInput", "detail", b.Detail).In(lang))
	}
	if known && fsutil.Truthy(result["is_error"]) {
		if text := errorText(result["content"]); fsutil.Squash(text) != "" {
			lines = append(lines, locales.M("exportToolResult", "detail", fsutil.OneLine(fsutil.AnsiEscape.ReplaceAllString(text, ""), 120)).In(lang))
		}
	}
	return quoteBlock(lines)
}

func errorText(content any) string {
	list, ok := content.([]any)
	if !ok {
		if !fsutil.Truthy(content) {
			return ""
		}
		return fsutil.PlainText(content)
	}
	var parts []string
	for _, b := range list {
		if m, ok := b.(fsutil.Obj); ok && m["type"] == "text" {
			parts = append(parts, fsutil.AsString(m["text"]))
		}
	}
	return strings.Join(parts, " ")
}
