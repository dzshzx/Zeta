package chatpage

import (
	"encoding/csv"
	"path"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	csvMinColWidth  float32 = 84
	csvMaxColWidth  float32 = 320
	csvRowHeight    float32 = 32
	csvHeaderHeight float32 = 36
	csvSampleRows           = 200
	// 一行的格子全部要画，列再多就排不动了：超过时不给表格视图，只看源码。
	csvMaxColumns = 256
)

type csvRowItem struct {
	index int
	cells []string
}

// csvTable 保存解析后的 CSV/TSV 表头、数据行及列宽，供固定表头双向滚动原生表格视图复用。
type csvTable struct {
	headers    []string
	rows       []csvRowItem
	colWidths  []float32
	totalWidth float32
	scrollX    *ui.ScrollState
}

// parseCSVTable 解析出表格；列数超过 csvMaxColumns 时返回 nil。
func parseCSVTable(name, text string) *csvTable {
	trimmed := strings.TrimPrefix(text, "\uFEFF")
	r := csv.NewReader(strings.NewReader(trimmed))
	if strings.EqualFold(path.Ext(strings.TrimSpace(name)), ".tsv") {
		r.Comma = '\t'
	}
	r.LazyQuotes = true
	r.FieldsPerRecord = -1

	// LazyQuotes 且不限列数时，读字符串不会出错。
	all, _ := r.ReadAll()
	maxCols := 0
	for _, rec := range all {
		maxCols = max(maxCols, len(rec))
	}
	if maxCols > csvMaxColumns {
		return nil
	}
	return buildCSVTable(all, maxCols)
}

func cleanOneLineCell(text string) string {
	if !strings.ContainsAny(text, "\r\n") {
		return text
	}
	return strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", " "), "\n", " ")
}

func buildCSVTable(all [][]string, maxCols int) *csvTable {
	t := &csvTable{scrollX: ui.NewScrollState()}
	if len(all) == 0 || maxCols == 0 {
		return t
	}
	t.colWidths = make([]float32, maxCols)
	for c := range maxCols {
		var h string
		if c < len(all[0]) {
			h = all[0][c]
		}
		w := estimateCellWidth(h)
		limit := min(len(all)-1, csvSampleRows)
		for i := range limit {
			if cells := all[i+1]; c < len(cells) {
				w = max(w, estimateCellWidth(cells[c]))
			}
		}
		t.colWidths[c] = min(max(w, csvMinColWidth), csvMaxColWidth)
		t.totalWidth += t.colWidths[c]
	}
	t.headers = make([]string, maxCols)
	for i, h := range all[0] {
		t.headers[i] = cleanOneLineCell(h)
	}
	t.rows = make([]csvRowItem, 0, max(0, len(all)-1))
	for i := 1; i < len(all); i++ {
		raw := all[i]
		cells := make([]string, len(raw))
		for j, v := range raw {
			cells[j] = cleanOneLineCell(v)
		}
		t.rows = append(t.rows, csvRowItem{index: i, cells: cells})
	}
	return t
}

func estimateCellWidth(cell string) float32 {
	var units float32
	for _, r := range cell {
		if r == '\n' || r == '\r' {
			break
		}
		if utf8.RuneLen(r) >= 3 {
			units += 13.5
		} else {
			units += 7.8
		}
	}
	return units + 28
}

func renderCSVTable(t *csvTable, footer string) {
	k := widget.Of()
	if t == nil || len(t.headers) == 0 {
		ui.Box().Style(style.Grow(1), style.MinHeight(0), style.Width(style.Fill)).Children(func() {
			widget.PageMessage(locales.PreviewTableEmpty(), "", "", nil)
		})
		return
	}
	ui.Column().Style(style.Grow(1), style.MinHeight(0), style.Width(style.Fill)).Children(func() {
		widget.ScrollRow().Key("csv-scroll-x").TrackScroll(t.scrollX).
			Style(style.Grow(1), style.MinHeight(0), style.Width(style.Fill)).
			Children(func() {
				ui.Column().Role(ui.RoleTable).Style(style.Width(t.totalWidth), style.MinWidth(style.Percent(100)), style.Height(style.Fill), style.MinHeight(0)).Children(func() {
					// 固定表头：随横向滚动与数据列对齐，纵向滚动时始终吸顶。
					ui.Row().Role(ui.RoleRow).Style(
						style.Width(t.totalWidth),
						style.Height(csvHeaderHeight),
						style.NoShrink(true),
						style.Background(k.NestedBlock),
						style.BorderWidth(0, 0, 1, 0),
						style.BorderColor(k.Divider),
					).Children(func() {
						for i, h := range t.headers {
							csvCell(h, t.colWidths[i], i > 0, true)
						}
					})
					if len(t.rows) == 0 {
						ui.Row().Style(style.Width(t.totalWidth), style.Padding(20, 14), style.Justify(style.Center)).Children(func() {
							ui.Text(locales.PreviewTableEmpty()).Style(style.FontSize(widget.SizeBodyS), style.TextColor(k.Secondary))
						})
						return
					}
					ui.List(t.rows, func(r csvRowItem) string { return strconv.Itoa(r.index) }, func(r csvRowItem, _ ui.ListRow) {
						bg := k.Window
						if r.index%2 == 0 {
							bg = k.Tint
						}
						ui.Row().Role(ui.RoleRow).Style(
							style.Width(t.totalWidth),
							style.Height(csvRowHeight),
							style.Background(bg),
							style.BorderWidth(0, 0, 1, 0),
							style.BorderColor(k.Divider),
						).Children(func() {
							for i, v := range r.cells {
								csvCell(v, t.colWidths[i], i > 0, false)
							}
						})
					}).RowHeight(csvRowHeight).Label(locales.PreviewModeTable()).Style(style.Width(t.totalWidth), style.Grow(1), style.MinHeight(0))
				})
			})
		if footer != "" {
			widget.Footnote(footer).Style(style.Padding(6, 14), style.NoShrink(true))
		}
	})
}

func csvCell(text string, width float32, leftBorder, header bool) {
	k := widget.Of()
	role := ui.RoleCell
	if header {
		role = ui.RoleColumnHeader
	}
	cell := ui.Row().Role(role).Style(
		style.Width(width),
		style.Height(style.Fill),
		style.NoShrink(true),
		style.Align(style.Center),
		style.Padding(0, 12),
		style.Overflow(style.Clip),
	)
	if leftBorder {
		cell.Style(style.BorderWidth(0, 0, 0, 1), style.BorderColor(k.Divider))
	}
	cell.Children(func() {
		txt := ui.Text(text).Style(style.FontSize(widget.SizeBodyS), style.TextColor(k.Text), style.MaxLines(1), style.Ellipsis("…"), style.MinWidth(0), style.Grow(1))
		if header {
			txt.Style(style.FontWeight(style.Weight(widget.WeightItemTitle)))
		} else {
			txt.Selectable()
		}
	})
}
