package chatpage

import (
	"encoding/csv"
	"io"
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

func parseCSVTable(name, text string) *csvTable {
	trimmed := strings.TrimPrefix(text, "\uFEFF")
	r := csv.NewReader(strings.NewReader(trimmed))
	if strings.EqualFold(path.Ext(strings.TrimSpace(name)), ".tsv") {
		r.Comma = '\t'
	}
	r.LazyQuotes = true
	r.FieldsPerRecord = -1

	var all [][]string
	maxCols := 0
	for {
		rec, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			// 解析异常时回退按行切分，确保页面可展示。
			return fallbackCSVTable(name, trimmed)
		}
		if len(rec) > maxCols {
			maxCols = len(rec)
		}
		all = append(all, rec)
	}
	return buildCSVTable(all, maxCols)
}

func fallbackCSVTable(name, text string) *csvTable {
	sep := ","
	if strings.EqualFold(path.Ext(strings.TrimSpace(name)), ".tsv") {
		sep = "\t"
	}
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	var all [][]string
	maxCols := 0
	for _, line := range lines {
		if line == "" && len(all) > 0 {
			continue
		}
		rec := strings.Split(line, sep)
		if len(rec) > maxCols {
			maxCols = len(rec)
		}
		all = append(all, rec)
	}
	return buildCSVTable(all, maxCols)
}

func buildCSVTable(all [][]string, maxCols int) *csvTable {
	t := &csvTable{scrollX: ui.NewScrollState()}
	if len(all) == 0 || maxCols == 0 {
		return t
	}
	padRow := func(rec []string) []string {
		if len(rec) == maxCols {
			return rec
		}
		out := make([]string, maxCols)
		copy(out, rec)
		return out
	}
	t.headers = padRow(all[0])
	t.rows = make([]csvRowItem, 0, max(0, len(all)-1))
	for i := 1; i < len(all); i++ {
		t.rows = append(t.rows, csvRowItem{index: i, cells: padRow(all[i])})
	}
	t.colWidths = make([]float32, maxCols)
	for c := range maxCols {
		w := estimateCellWidth(t.headers[c])
		limit := min(len(t.rows), csvSampleRows)
		for i := range limit {
			w = max(w, estimateCellWidth(t.rows[i].cells[c]))
		}
		t.colWidths[c] = min(max(w, csvMinColWidth), csvMaxColWidth)
		t.totalWidth += t.colWidths[c]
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
	if t.scrollX == nil {
		t.scrollX = ui.NewScrollState()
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
		oneLine := strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", " "), "\n", " ")
		txt := ui.Text(oneLine).Style(style.FontSize(widget.SizeBodyS), style.TextColor(k.Text), style.MaxLines(1), style.Ellipsis("…"), style.MinWidth(0), style.Grow(1))
		if header {
			txt.Style(style.FontWeight(style.Weight(widget.WeightItemTitle)))
		} else {
			txt.Selectable()
		}
	})
}
