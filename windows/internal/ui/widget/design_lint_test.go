package widget_test

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"math"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// TestDesignLint 经 go/ast 静态守门 windows/internal/ui 下全部非测试代码（不因 testing.Short() 跳过），
// 锁死以下可静态精准判定的界面规范红线：
//  1. 连续圆角：除 widget/shape.go、胶囊（RadiusPill）与正圆/半高胶囊外，禁止直接设置 style.Radius(...)；
//  2. 硬编码颜色：除 widget/colors.go 外，禁止调用 style.Hex / style.RGB / style.RGBA / argb；
//  3. 字重规范：禁止裸数字字重（.FontWeight(数字)、字体结构体字面量与 .Weight/.StrongWeight/.LinkWeight 赋值）及 style.Bold，须用 widget.Weight* 语义角色常量；
//  4. 裸阴影调用：除 widget/shape.go 与 widget/dock.go 外，禁止直接调用 .Shadow(...)；
//  5. 业务层直读 Theme：除 widget/ 包内封装外，禁止直接调用 c.Theme()；
//  6. 按钮链式覆写高度：禁止对 Small*Button / PrimaryButton 设置 style.MinHeight(...)，须传 widget.ButtonHeight；
//  7. 越界微小字号：禁止显式小于 12 DIP 的 .FontSize(数字字面量)（不误杀公式或大标题）；
//  8. 新增 PopoverMenu：除侧栏行尾既定白名单（sidebar.go）外，禁止散落新增 PopoverMenu / PopoverMenuButton；
//  9. 滚动视图和滑块样式由 widget 统一提供；
//
// 10. 交互光标与禁用态退回：禁止业务层直接设置 style.Cursor(CursorPointer / CursorText)，且声明交互光标时同组样式须带 Disabled(Cursor(CursorDefault))；
// 11. 字号阶梯：除 widget/ 外禁止裸数字字面量 .FontSize(数字)，须使用 widget.Size* 常量；
// 12. NestedBlock 禁描边：禁止 Surface{Fill: k.nestedBlock, Edge: ...}、Background(k.nestedBlock) 配非仅底边 BorderWidth（放行 TableHeaderAttrs 的底边分隔线），以及 NestedBlockSurface(...).Paint(...).Style(...) 追加非零 BorderWidth。
// （注：buttonFeedback 封装已下沉为 Go 编译期保证，不再需要 AST 规则。）
func TestDesignLint(t *testing.T) {
	uiRoot := filepath.Clean("..")
	fset := token.NewFileSet()
	var violations []string
	filesChecked := 0

	err := filepath.WalkDir(uiRoot, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		name := d.Name()
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			return nil
		}
		rel, err := filepath.Rel(uiRoot, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if strings.HasPrefix(rel, "uitest/") {
			return nil
		}
		file, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			return err
		}
		filesChecked++
		violations = append(violations, lintFile(fset, file, rel)...)
		return nil
	})
	if err != nil {
		t.Fatalf("遍历 %s 失败：%v", uiRoot, err)
	}
	if filesChecked < 50 {
		t.Fatalf("仅扫描到 %d 个源码文件，路径配置可能异常", filesChecked)
	}
	if len(violations) > 0 {
		t.Fatalf("发现 %d 处界面规范违规：\n%s", len(violations), strings.Join(violations, "\n"))
	}
}

func TestDesignLintRejectsNumericWeights(t *testing.T) {
	src := `package p
import s "github.com/egoist/mygo/style"
func f() {
	_ = s.FontWeight(500)
	_ = s.FontWeight(s.Bold)
	_ = s.FontWeight(s.Weight(600))
	_ = ui.TextRange{Weight: 600}
	_ = []ui.TextRange{{Weight: 500}}
	_ = []*ui.TextRange{{Weight: 500}}
	_ = []ui.TextRange{0: {Weight: 500}}
	_ = map[string]ui.TextRange{"a": {Weight: 500}}
	_ = markdown.Theme{StrongWeight: 600, LinkWeight: 500}
	r.Color, r.Weight = c, 500
	th.LinkWeight = 500
	_ = s.FontWeight(0)
	_ = ui.TextRange{Weight: 0}
	_ = other{Weight: 2}
}`
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "sample.go", src, 0)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	got := lintFile(fset, file, "sample.go")
	if len(got) != 12 {
		t.Fatalf("期望拦截 12 处字重违规（且不误伤非字体结构体），实际 %d 处: %v", len(got), got)
	}
}

// uiReference 识别界面包的限定名、别名和点导入。排除本地声明和选择器右侧的同名字段。
func uiReference(n ast.Node, pkg string) string {
	var ref ast.Expr
	switch x := n.(type) {
	case *ast.CallExpr:
		ref = x.Fun
	case *ast.CompositeLit:
		ref = x.Type
	case *ast.ValueSpec:
		ref = x.Type
	}
	switch x := ref.(type) {
	case *ast.SelectorExpr:
		if id, ok := x.X.(*ast.Ident); ok && id.Obj == nil && id.Name == pkg {
			return x.Sel.Name
		}
	case *ast.Ident:
		if pkg == "." && x.Obj == nil {
			return x.Name
		}
	}
	return ""
}

func lintFile(fset *token.FileSet, file *ast.File, rel string) []string {
	var out []string
	add := func(pos token.Pos, msg string) {
		p := fset.Position(pos)
		out = append(out, fmt.Sprintf("%s:%d: %s", rel, p.Line, msg))
	}
	inWidget := strings.HasPrefix(rel, "widget/")
	stylePkg, uiPkg := "", ""
	for _, imp := range file.Imports {
		switch imp.Path.Value {
		case `"github.com/egoist/mygo/style"`:
			stylePkg = "style"
			if imp.Name != nil {
				stylePkg = imp.Name.Name
			}
		case `"github.com/egoist/mygo/ui"`:
			uiPkg = "ui"
			if imp.Name != nil {
				uiPkg = imp.Name.Name
			}
		}
	}

	var seenStyle map[*ast.CallExpr]bool
	var nestedBlockVars map[string]bool
	ast.PreorderStack(file, nil, func(n ast.Node, stack []ast.Node) bool {
		if !inWidget && uiPkg != "" {
			// 只检查 mygo/ui 的构造器与样式类型，不依赖其他对象的方法名。
			switch uiReference(n, uiPkg) {
			case "ScrollView":
				add(n.Pos(), "滚动区域请使用 widget.ScrollBody / ScrollPage / ScrollRow")
			case "ScrollbarStyle":
				add(n.Pos(), "滑块外观请在 widget.Theme 统一设置")
			}
		}
		switch node := n.(type) {
		case *ast.FuncDecl:
			nestedBlockVars = nil
			return true
		case *ast.CompositeLit:
			checkWeightCompositeLit(node, add)
			checkNestedBlockSurface(node, stylePkg, add)
			return true
		case *ast.AssignStmt:
			if len(node.Lhs) == len(node.Rhs) {
				for i, lhs := range node.Lhs {
					if id, ok := lhs.(*ast.Ident); ok && id.Name != "_" {
						if isNestedBlockSurfaceCall(node.Rhs[i]) {
							if nestedBlockVars == nil {
								nestedBlockVars = make(map[string]bool)
							}
							nestedBlockVars[id.Name] = true
						} else if nestedBlockVars != nil {
							delete(nestedBlockVars, id.Name)
						}
					}
					sel, ok := lhs.(*ast.SelectorExpr)
					if !ok || !isFontWeightField(sel.Sel.Name) {
						continue
					}
					if v, ok := numericLiteral(node.Rhs[i]); ok && v != 0 {
						add(node.Rhs[i].Pos(), fmt.Sprintf("禁止裸数字字重赋值 .%s = %g，请使用 widget.Weight* 语义角色常量", sel.Sel.Name, v))
					}
				}
			}
			return true
		}
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}

		// 1. 裸 argb(...) 调用（仅限 widget/colors.go）
		if id, ok := call.Fun.(*ast.Ident); ok && id.Name == "argb" && rel != "widget/colors.go" {
			add(call.Pos(), "禁止在 widget/colors.go 之外使用 argb(...) 硬编码颜色")
			return true
		}

		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		method := sel.Sel.Name

		// 样式包常以 s 或 style 引入，按 import 的实际名字识别。
		if pkg, ok := sel.X.(*ast.Ident); ok && pkg.Obj == nil && pkg.Name == stylePkg {
			if (method == "Hex" || method == "RGB" || method == "RGBA") && rel != "widget/colors.go" {
				add(call.Pos(), "禁止在 widget/colors.go 之外硬编码颜色 style."+method+"(...)")
			}
			if method == "Cursor" && len(call.Args) == 1 && mentionsCursorShape(call.Args[0], stylePkg, "CursorPointer", "CursorText") {
				if !inWidget && isCursorShape(call.Args[0], stylePkg, "CursorPointer", "CursorText") {
					add(call.Pos(), "禁止业务层直接设置 "+exprIdentName(call.Args[0])+"，请使用 widget.PointerCursor / widget.TextCursor / widget.RowFeedback / widget.Surface.PaintInteractive")
				} else if group := enclosingAttrs(stack); group == nil || !hasDisabledDefaultCursor(group, stylePkg) {
					add(call.Pos(), "设置 CursorPointer / CursorText 时同组样式必须包含 style.Disabled(style.Cursor(style.CursorDefault))")
				}
			}
		}

		switch method {
		case "Radius":
			if rel != "widget/shape.go" && !isAllowedASTRadius(call, stack) {
				add(call.Pos(), "禁止非正圆/非胶囊固定圆角 .Radius(...)，须经 widget.Surface 或 widget.PaintImage 绘制连续圆角")
			}

		case "FontWeight":
			if len(call.Args) == 1 {
				arg := call.Args[0]
				// 显式写成 style.Weight(600) 的字重与直接写 600 等价。
				if cast, ok := arg.(*ast.CallExpr); ok && len(cast.Args) == 1 && exprIdentName(cast.Fun) == "Weight" {
					arg = cast.Args[0]
				}
				if v, ok := numericLiteral(arg); ok && v != 0 {
					add(call.Pos(), fmt.Sprintf("禁止裸数字字重 .FontWeight(%g)，请使用 widget.Weight* 语义角色常量", v))
				} else if exprIdentName(arg) == "Bold" {
					add(call.Pos(), "请使用 widget.Weight* 语义角色常量设置加粗字重")
				}
			}

		case "FontSize":
			if len(call.Args) == 1 {
				if v, ok := numericLiteral(call.Args[0]); ok {
					if v > 0 && v < 12 {
						add(call.Pos(), fmt.Sprintf("禁止低于最小字号阶梯的 .FontSize(%g)（最小 12 DIP，请使用 widget.SizeBodyXS 及以上阶梯）", v))
					} else if !inWidget {
						add(call.Pos(), fmt.Sprintf("禁止业务层使用裸数字 .FontSize(%g)，请使用 widget.Size* 字号常量", v))
					}
				}
			}

		case "Style", "Of":
			if (method == "Style" || (stylePkg != "" && uiReference(call, stylePkg) == "Of")) && !seenStyle[call] {
				if seenStyle == nil {
					seenStyle = make(map[*ast.CallExpr]bool)
				}
				checkNestedBlockStyle(call, stylePkg, nestedBlockVars, seenStyle, add)
			}

		case "Shadow":
			if x, ok := sel.X.(*ast.Ident); ok && x.Name == "widget" {
				return true
			}
			if rel != "widget/shape.go" && rel != "widget/dock.go" {
				add(call.Pos(), "禁止直接调用 .Shadow(...)，请使用 widget.Shadow / DialogShadow / DockShadow / ControlShadow / TooltipShadow")
			}

		case "Theme":
			if !inWidget && len(call.Args) == 0 {
				if x, ok := sel.X.(*ast.Ident); ok && x.Name != "widget" {
					add(call.Pos(), "禁止业务层直接调用 .Theme()，请使用 widget.Of / SystemDark / MarkdownBaseTheme / EditorTheme")
				}
			}

		case "MinHeight":
			group := enclosingAttrs(stack)
			if group != nil && isStandardButtonCall(group.Fun.(*ast.SelectorExpr).X) {
				add(call.Pos(), "禁止对标准按钮链式覆写 .MinHeight(...)，请传入 widget.ButtonHeight(...)")
			}

		case "PopoverMenu", "PopoverMenuButton":
			if rel != "sidebar.go" {
				add(call.Pos(), "禁止散落新增 ."+method+"(...)，请统一使用 .ContextMenu(...)（窗口已启用 PopoverMenus）或 widget.MenuButton")
			}
		}

		return true
	})

	return out
}

func isFontWeightField(name string) bool {
	return name == "Weight" || name == "StrongWeight" || name == "LinkWeight"
}

func unwrapTypeExpr(expr ast.Expr) ast.Expr {
	for {
		switch t := expr.(type) {
		case *ast.StarExpr:
			expr = t.X
		case *ast.ParenExpr:
			expr = t.X
		default:
			return expr
		}
	}
}

func isFontWeightStruct(expr ast.Expr) bool {
	sel, ok := unwrapTypeExpr(expr).(*ast.SelectorExpr)
	if !ok {
		return false
	}
	pkg, ok := sel.X.(*ast.Ident)
	if !ok {
		return false
	}
	switch pkg.Name + "." + sel.Sel.Name {
	case "ui.TextRange", "markdown.HeadingStyle", "markdown.Theme":
		return true
	}
	return false
}

func checkWeightCompositeLit(cl *ast.CompositeLit, add func(token.Pos, string)) {
	checkFields := func(lit *ast.CompositeLit) {
		for _, elt := range lit.Elts {
			kv, ok := elt.(*ast.KeyValueExpr)
			if !ok {
				continue
			}
			k, ok := kv.Key.(*ast.Ident)
			if !ok || !isFontWeightField(k.Name) {
				continue
			}
			if v, ok := numericLiteral(kv.Value); ok && v != 0 {
				add(kv.Pos(), fmt.Sprintf("禁止裸数字字重 %s: %g，请使用 widget.Weight* 语义角色常量", k.Name, v))
			}
		}
	}
	if isFontWeightStruct(cl.Type) {
		checkFields(cl)
		return
	}
	var elemType ast.Expr
	switch ct := cl.Type.(type) {
	case *ast.ArrayType:
		elemType = ct.Elt
	case *ast.MapType:
		elemType = ct.Value
	}
	if elemType == nil || !isFontWeightStruct(elemType) {
		return
	}
	for _, elt := range cl.Elts {
		if kv, ok := elt.(*ast.KeyValueExpr); ok {
			elt = kv.Value
		}
		if sub, ok := elt.(*ast.CompositeLit); ok && sub.Type == nil {
			checkFields(sub)
		}
	}
}

func isStandardButtonCall(expr ast.Expr) bool {
	call, ok := expr.(*ast.CallExpr)
	if !ok {
		return false
	}
	var name string
	switch fn := call.Fun.(type) {
	case *ast.Ident:
		name = fn.Name
	case *ast.SelectorExpr:
		name = fn.Sel.Name
	}
	switch name {
	case "PrimaryButton", "SmallPrimaryButton", "SmallButton", "SmallDangerButton":
		return true
	}
	// 沿着方法链向上找（如 SmallButton(...).Disabled(...).MinHeight(...)）
	if sel, ok := call.Fun.(*ast.SelectorExpr); ok {
		return isStandardButtonCall(sel.X)
	}
	return false
}

func numericLiteral(expr ast.Expr) (float64, bool) {
	lit, ok := expr.(*ast.BasicLit)
	if !ok || (lit.Kind != token.INT && lit.Kind != token.FLOAT) {
		return 0, false
	}
	v, err := strconv.ParseFloat(lit.Value, 64)
	if err != nil {
		return 0, false
	}
	return v, true
}

// enclosingAttrs 找到设置此属性的最近一组样式。
func enclosingAttrs(stack []ast.Node) *ast.CallExpr {
	for i := len(stack) - 1; i >= 0; i-- {
		call, ok := stack[i].(*ast.CallExpr)
		if !ok {
			continue
		}
		if sel, ok := call.Fun.(*ast.SelectorExpr); ok && (sel.Sel.Name == "Style" || sel.Sel.Name == "Of") {
			return call
		}
	}
	return nil
}

// isAllowedASTRadius 允许语义胶囊、等于短边一半的圆角和半高胶囊。
// 1.0 的宽、高和圆角通常是同一次 Style 调用中并排的属性。
func isAllowedASTRadius(call *ast.CallExpr, stack []ast.Node) bool {
	if len(call.Args) != 1 {
		return false
	}
	radius := call.Args[0]
	if isRadiusPillExpr(radius) {
		return true
	}
	name, isHalf := halfIdentExpr(radius)
	if isHalf && name == "size" {
		return true
	}
	group := enclosingAttrs(stack)
	if group == nil {
		return false
	}
	var width, height ast.Expr
	eachStyleCall(group, func(name string, attr *ast.CallExpr) {
		if len(attr.Args) != 1 {
			return
		}
		switch name {
		case "Width":
			width = attr.Args[0]
		case "Height":
			height = attr.Args[0]
		}
	})
	if isHalf {
		return exprIdentName(width) == name && exprIdentName(height) == name
	}
	r, ok := numericLiteral(radius)
	h, hasHeight := numericLiteral(height)
	if !ok || r <= 0 || !hasHeight {
		return false
	}
	if w, ok := numericLiteral(width); ok {
		h = min(h, w)
	}
	return math.Abs(h-2*r) < 1e-4
}

func isRadiusPillExpr(expr ast.Expr) bool {
	switch e := expr.(type) {
	case *ast.Ident:
		return e.Name == "RadiusPill"
	case *ast.SelectorExpr:
		return e.Sel.Name == "RadiusPill"
	}
	return false
}

func halfIdentExpr(expr ast.Expr) (string, bool) {
	bin, ok := expr.(*ast.BinaryExpr)
	if !ok || bin.Op != token.QUO {
		return "", false
	}
	denom, ok := numericLiteral(bin.Y)
	if !ok || math.Abs(denom-2) > 1e-6 {
		return "", false
	}
	switch lhs := bin.X.(type) {
	case *ast.Ident:
		return lhs.Name, true
	case *ast.SelectorExpr:
		return lhs.Sel.Name, true
	}
	return "", false
}

func exprIdentName(expr ast.Expr) string {
	switch e := expr.(type) {
	case *ast.Ident:
		return e.Name
	case *ast.SelectorExpr:
		return e.Sel.Name
	}
	return ""
}

func TestDesignLintRejectsLocalScrollStyle(t *testing.T) {
	const src = `package p
import gui "github.com/egoist/mygo/ui"
func f() {
	gui.ScrollView().ScrollbarStyle(gui.ScrollbarStyle{})
	widget.ScrollBody()
}`
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "sample.go", src, 0)
	if err != nil {
		t.Fatal(err)
	}
	if got := lintFile(fset, file, "page/sample.go"); len(got) != 2 {
		t.Fatalf("应拦截直接创建滚动区和局部覆写样式：%v", got)
	}
	if got := lintFile(fset, file, "widget/scroll.go"); len(got) != 0 {
		t.Fatalf("不应拦截公共滚动组件：%v", got)
	}
}

func TestDesignLintScrollNames(t *testing.T) {
	const src = `package p
import . "github.com/egoist/mygo/ui"
type other struct{}
func (other) ScrollbarStyle(n int) {}
func f() {
	ScrollView()
	other{}.ScrollbarStyle(1)
}`
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "sample.go", src, 0)
	if err != nil {
		t.Fatal(err)
	}
	if got := lintFile(fset, file, "page/sample.go"); len(got) != 1 || !strings.Contains(got[0], "ScrollBody") {
		t.Fatalf("应识别点导入的 ScrollView 且放行其他类型的同名方法：%v", got)
	}
}

func isCursorShape(expr ast.Expr, stylePkg string, names ...string) bool {
	var name string
	switch e := expr.(type) {
	case *ast.SelectorExpr:
		if id, ok := e.X.(*ast.Ident); ok && id.Obj == nil && id.Name == stylePkg {
			name = e.Sel.Name
		}
	case *ast.Ident:
		if stylePkg == "." && e.Obj == nil {
			name = e.Name
		}
	}
	for _, want := range names {
		if name == want {
			return true
		}
	}
	return false
}

func mentionsCursorShape(expr ast.Expr, stylePkg string, names ...string) bool {
	found := false
	ast.Inspect(expr, func(n ast.Node) bool {
		if found {
			return false
		}
		if e, ok := n.(ast.Expr); ok && isCursorShape(e, stylePkg, names...) {
			found = true
			return false
		}
		return true
	})
	return found
}

func hasDisabledDefaultCursor(group *ast.CallExpr, stylePkg string) bool {
	isStyleCall := func(c *ast.CallExpr, method string) bool {
		return uiReference(c, stylePkg) == method
	}
	for _, arg := range group.Args {
		dis, ok := arg.(*ast.CallExpr)
		if !ok || !isStyleCall(dis, "Disabled") {
			continue
		}
		for _, da := range dis.Args {
			cur, ok := da.(*ast.CallExpr)
			if ok && isStyleCall(cur, "Cursor") && len(cur.Args) == 1 && isCursorShape(cur.Args[0], stylePkg, "CursorDefault") {
				return true
			}
		}
	}
	return false
}

func TestDesignLintCursorDisabledRule(t *testing.T) {
	const src = `package p
import s "github.com/egoist/mygo/style"
func f() {
	b.Style(s.Cursor(s.CursorPointer))
	b.Style(s.Cursor(s.CursorText))
	b.Style(s.Cursor(s.CursorPointer), s.Disabled(s.Cursor(s.CursorDefault)))
	b.Style(s.Cursor(bindFn()), s.Disabled(s.Cursor(s.CursorDefault)))
}
func bindFn() s.CursorShape { return s.CursorPointer }`
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "sample.go", src, 0)
	if err != nil {
		t.Fatal(err)
	}
	if got := lintFile(fset, file, "page/sample.go"); len(got) != 3 {
		t.Fatalf("业务层应拦截 3 处直接设置的 CursorPointer/CursorText：%v", got)
	}
	if got := lintFile(fset, file, "widget/sample.go"); len(got) != 2 {
		t.Fatalf("widget 层应拦截 2 处缺 Disabled(CursorDefault) 的 CursorPointer/CursorText：%v", got)
	}
}

func eachStyleCall(call *ast.CallExpr, fn func(name string, attr *ast.CallExpr)) {
	for _, arg := range call.Args {
		attr, ok := arg.(*ast.CallExpr)
		if !ok {
			continue
		}
		fn(exprIdentName(attr.Fun), attr)
	}
}

func isStylePkgRef(expr ast.Expr, stylePkg, name string) bool {
	if stylePkg == "" {
		return false
	}
	sel, ok := expr.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != name {
		return false
	}
	pkg, ok := sel.X.(*ast.Ident)
	return ok && pkg.Obj == nil && pkg.Name == stylePkg
}

func isZeroColorExpr(expr ast.Expr, stylePkg string) bool {
	if isStylePkgRef(expr, stylePkg, "Transparent") {
		return true
	}
	cl, ok := expr.(*ast.CompositeLit)
	if !ok || !isStylePkgRef(cl.Type, stylePkg, "Color") {
		return false
	}
	if len(cl.Elts) == 0 {
		return true
	}
	allZero := true
	for _, elt := range cl.Elts {
		switch e := elt.(type) {
		case *ast.KeyValueExpr:
			k, ok := e.Key.(*ast.Ident)
			v, vok := numericLiteral(e.Value)
			if ok && vok && k.Name == "A" && v == 0 {
				return true
			}
			if !ok || !vok || v != 0 {
				allZero = false
			}
		default:
			if v, vok := numericLiteral(e); !vok || v != 0 {
				allZero = false
			}
		}
	}
	return allZero
}

func checkNestedBlockSurface(cl *ast.CompositeLit, stylePkg string, add func(token.Pos, string)) {
	if exprIdentName(cl.Type) != "Surface" {
		return
	}
	hasNestedFill, hasEdge := false, false
	for _, elt := range cl.Elts {
		kv, ok := elt.(*ast.KeyValueExpr)
		if !ok {
			continue
		}
		k, ok := kv.Key.(*ast.Ident)
		if !ok {
			continue
		}
		switch k.Name {
		case "Fill":
			if exprIdentName(kv.Value) == "nestedBlock" {
				hasNestedFill = true
			}
		case "Edge":
			if !isZeroColorExpr(kv.Value, stylePkg) {
				hasEdge = true
			}
		}
	}
	if hasNestedFill && hasEdge {
		add(cl.Pos(), "禁止 Surface{Fill: k.nestedBlock} 叠加 Edge 描边，请改用 NestedBlockSurface")
	}
}

func isZeroBorderWidth(call *ast.CallExpr) bool {
	if len(call.Args) == 0 {
		return false
	}
	for _, arg := range call.Args {
		v, ok := numericLiteral(arg)
		if !ok || v != 0 {
			return false
		}
	}
	return true
}

func isBottomOnlyBorderWidth(call *ast.CallExpr) bool {
	if len(call.Args) != 4 {
		return false
	}
	top, ok0 := numericLiteral(call.Args[0])
	right, ok1 := numericLiteral(call.Args[1])
	bottom, ok2 := numericLiteral(call.Args[2])
	left, ok3 := numericLiteral(call.Args[3])
	return ok0 && ok1 && ok2 && ok3 && top == 0 && right == 0 && left == 0 && bottom > 0
}

func isNestedBlockSurfaceCall(expr ast.Expr) bool {
	call, ok := expr.(*ast.CallExpr)
	return ok && exprIdentName(call.Fun) == "NestedBlockSurface"
}

func isNestedBlockSurfaceReceiver(expr ast.Expr, nestedVars map[string]bool) bool {
	if isNestedBlockSurfaceCall(expr) {
		return true
	}
	id, ok := expr.(*ast.Ident)
	return ok && nestedVars[id.Name]
}

// checkNestedBlockStyle 从链尾 .Style(...) 或 style.Of(...) 一次走完整条调用链并标记已扫节点，
// 封堵同包 Background(k.nestedBlock) 配非底边边框与 NestedBlockSurface 链式追加非零边框。
func checkNestedBlockStyle(call *ast.CallExpr, stylePkg string, nestedVars map[string]bool, seen map[*ast.CallExpr]bool, add func(token.Pos, string)) {
	hasNestedBG, hasNestedSurface := false, false
	var badBorderPos, nonZeroBorderPos token.Pos
	for cur := call; cur != nil; {
		sel, ok := cur.Fun.(*ast.SelectorExpr)
		if !ok {
			break
		}
		method := sel.Sel.Name
		if method == "Style" || (stylePkg != "" && uiReference(cur, stylePkg) == "Of") {
			seen[cur] = true
			eachStyleCall(cur, func(name string, attr *ast.CallExpr) {
				if stylePkg == "" || uiReference(attr, stylePkg) != name {
					return
				}
				switch name {
				case "Background":
					if len(attr.Args) == 1 && exprIdentName(attr.Args[0]) == "nestedBlock" {
						hasNestedBG = true
					}
				case "BorderWidth":
					if !isZeroBorderWidth(attr) {
						if !nonZeroBorderPos.IsValid() {
							nonZeroBorderPos = attr.Pos()
						}
						if !isBottomOnlyBorderWidth(attr) && !badBorderPos.IsValid() {
							badBorderPos = attr.Pos()
						}
					}
				}
			})
		} else if method == "Paint" && isNestedBlockSurfaceReceiver(sel.X, nestedVars) {
			hasNestedSurface = true
		}
		next, ok := sel.X.(*ast.CallExpr)
		if !ok {
			break
		}
		cur = next
	}
	if hasNestedSurface && nonZeroBorderPos.IsValid() {
		add(nonZeroBorderPos, "禁止对 NestedBlockSurface 追加非零 BorderWidth 描边")
	} else if hasNestedBG && badBorderPos.IsValid() {
		add(badBorderPos, "禁止 Background(k.nestedBlock) 叠加非底边 BorderWidth，仅放行表头底边 BorderWidth(0, 0, n, 0)")
	}
}

func TestDesignLintNewRules(t *testing.T) {
	const src = `package p
import s "github.com/egoist/mygo/style"
func f() {
	el.Style(s.FontSize(17))
	el.Style(s.FontSize(widget.SizeHeadlineXS))
}`
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "sample.go", src, 0)
	if err != nil {
		t.Fatal(err)
	}
	got := lintFile(fset, file, "page/sample.go")
	if len(got) != 1 || !strings.Contains(got[0], ".FontSize(17)") {
		t.Fatalf("业务层应仅拦截 1 处裸数字 FontSize(17)，实际 %d 处: %v", len(got), got)
	}
	if wgot := lintFile(fset, file, "widget/sample.go"); len(wgot) != 0 {
		t.Fatalf("widget 层应放行 FontSize(17)，实际 %d 处: %v", len(wgot), wgot)
	}
}

func TestDesignLintRejectsNestedBlockBorders(t *testing.T) {
	fset := token.NewFileSet()
	parse := func(name, src string) *ast.File {
		t.Helper()
		file, err := parser.ParseFile(fset, name, src, 0)
		if err != nil {
			t.Fatalf("parse %s: %v", name, err)
		}
		return file
	}

	const widgetSrc = `package widget
import s "github.com/egoist/mygo/style"
func f() {
	_ = Surface{Fill: k.nestedBlock, Edge: k.Border}
	_ = s.Of(s.Background(k.nestedBlock), s.BorderWidth(1))
	el.Style(s.Background(k.nestedBlock), s.BorderWidth(1, 0, 1, 0))
	_ = s.Of(s.Background(k.nestedBlock), s.BorderWidth(0, 0, 1, 0), s.BorderColor(k.Divider))
	_ = BorderlessSurface{Shape: shape, Fill: k.nestedBlock}
	_ = Surface{Fill: k.Card, Edge: k.Border}
}`
	wgot := lintFile(fset, parse("widget/sample.go", widgetSrc), "widget/sample.go")
	if len(wgot) != 3 {
		t.Fatalf("widget 层应拦截 3 处 nestedBlock 描边绕过，实际 %d 处: %v", len(wgot), wgot)
	}
	for i, wantLine := range []string{":4:", ":5:", ":6:"} {
		if !strings.Contains(wgot[i], wantLine) {
			t.Fatalf("widget 层第 %d 条违规应定位在 %s，实际: %s", i+1, wantLine, wgot[i])
		}
	}

	const pageSrc = `package chatpage
import s "github.com/egoist/mygo/style"
func f() {
	widget.NestedBlockSurface(k, widget.ShapeCard).Paint(el).Style(s.BorderWidth(1))
	widget.NestedBlockSurface(k, widget.ShapeCard).Paint(el).Style(s.Padding(8)).Style(s.BorderWidth(1, 1, 1, 1))
	nb := widget.NestedBlockSurface(k, widget.ShapeCard)
	nb.Paint(el).Style(s.BorderWidth(2))
	widget.NestedBlockSurface(k, widget.ShapeCard).Paint(el).Style(s.Padding(8))
	widget.NestedBlockSurface(k, widget.ShapeCard).Paint(el).Style(s.BorderWidth(0))
}`
	pgot := lintFile(fset, parse("chatpage/sample.go", pageSrc), "chatpage/sample.go")
	if len(pgot) != 3 {
		t.Fatalf("业务层应拦截 3 处 NestedBlockSurface 描边绕过，实际 %d 处: %v", len(pgot), pgot)
	}
	for i, wantLine := range []string{":4:", ":5:", ":7:"} {
		if !strings.Contains(pgot[i], wantLine) {
			t.Fatalf("业务层第 %d 条违规应定位在 %s，实际: %s", i+1, wantLine, pgot[i])
		}
	}
}
