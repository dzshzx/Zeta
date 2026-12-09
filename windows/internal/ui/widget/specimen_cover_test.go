package widget_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"slices"
	"strings"
	"testing"
)

// specimenPending 是还没画进样板图（specimen_test.go）的零件。只许减不许加：补进样板后从这里删掉，
// 零件删了或改名也从这里删；列着的名字已进样板或已不存在时 TestSpecimenCoversWidgets 失败。
var specimenPending = []string{
	"Actions", "Alert", "Body", "ButtonBar", "ButtonBarWith", "Chip",
	"Choice", "ChoiceWithBadge", "CopyIconButton", "CopyItem", "Dialog", "DialogTitle",
	"DialogTitleWith", "DragStrip", "Dropdown", "EndInset", "FlatButtonOf", "FlatButtonTip",
	"FlatCopyButton", "FlatToggleButton", "FoldChevronProgress", "GroupWith", "Header", "HeaderWith",
	"IconButtonOf", "IconButtonTip", "InlineError", "InputDialog", "LineInput", "MarkLook",
	"MenuButton", "NavCount", "NavItem", "NavItemTip", "PageMessage", "Panel",
	"Pill", "Ring", "RingArc", "Spinner", "SpinnerColored", "TextArea",
	"TitleRow", "ToolPill", "Tooltip", "WideDialog",
}

// TestSpecimenCoversWidgets 核对 widget 包里每个导出的零件（第一个参数是 *ui.Context 的函数）都在样板图里画过。
func TestSpecimenCoversWidgets(t *testing.T) {
	src, err := os.ReadFile("specimen_test.go")
	if err != nil {
		t.Fatal(err)
	}
	specimen := string(src)
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	var widgets []string
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range f.Decls {
			if fn, ok := d.(*ast.FuncDecl); ok && fn.Recv == nil && fn.Name.IsExported() && takesContext(fn) {
				widgets = append(widgets, fn.Name.Name)
			}
		}
	}
	if len(widgets) == 0 {
		t.Fatal("没找到任何零件，解析的目录不对？")
	}
	for _, name := range widgets {
		drawn := strings.Contains(specimen, "widget."+name+"(")
		pending := slices.Contains(specimenPending, name)
		switch {
		case !drawn && !pending:
			t.Errorf("零件 %s 没画进样板图：补进 specimen_test.go 的 renderSpecimenPage", name)
		case drawn && pending:
			t.Errorf("零件 %s 已在样板图里，从 specimenPending 删掉", name)
		}
	}
	for _, name := range specimenPending {
		if !slices.Contains(widgets, name) {
			t.Errorf("specimenPending 里的 %s 已不是零件，从清单删掉", name)
		}
	}
}

func takesContext(fn *ast.FuncDecl) bool {
	ps := fn.Type.Params.List
	if len(ps) == 0 {
		return false
	}
	star, ok := ps[0].Type.(*ast.StarExpr)
	if !ok {
		return false
	}
	sel, ok := star.X.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	pkg, ok := sel.X.(*ast.Ident)
	return ok && pkg.Name == "ui" && sel.Sel.Name == "Context"
}
