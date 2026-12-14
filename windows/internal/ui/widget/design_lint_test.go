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
//  1. 连续圆角：除 widget/shape.go、胶囊（RadiusPill）与正圆/半高胶囊外，禁止直接调用 .Radius(...)；
//  2. 硬编码颜色：除 widget/colors.go 外，禁止调用 ui.Hex / ui.RGB / ui.RGBA / argb；
//  3. 字重规范：禁止裸数字字重（.FontWeight(数字)、字体结构体字面量与 .Weight/.StrongWeight/.LinkWeight 赋值）、已废弃旧字重常量（widget.Regular / Medium / Emphasis / SemiBold / Bold）及 .Bold()，须用 widget.Weight* 语义角色常量；
//  4. 裸阴影调用：除 widget/shape.go 与 widget/dock.go 外，禁止直接调用 .Shadow(...)；
//  5. 业务层直读 Theme：除 widget/ 包内封装外，禁止直接调用 c.Theme()；
//  6. 按钮链式覆写高度：禁止对 Small*Button / PrimaryButton 链式覆写 .MinHeight(...)，须传 widget.ButtonHeight；
//  7. 越界微小字号：禁止显式小于 12 DIP 的 .FontSize(数字字面量)（不误杀公式或大标题）；
//  8. 新增 PopoverMenu：除侧栏行尾既定白名单（sidebar.go）外，禁止散落新增 PopoverMenu / PopoverMenuButton。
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
func f() {
	_ = x.FontWeight(500)
	_ = x.Bold()
	_ = ui.Span{Weight: 600}
	_ = []ui.Span{{Weight: 500}}
	_ = []*ui.Span{{Weight: 500}}
	_ = []ui.Span{0: {Weight: 500}}
	_ = map[string]ui.Span{"a": {Weight: 500}}
	_ = markdown.Theme{StrongWeight: 600, LinkWeight: 500}
	r.Color, r.Weight = c, 500
	th.LinkWeight = 500
	_ = x.FontWeight(0)
	_ = ui.Span{Weight: 0}
	_ = other{Weight: 2}
}`
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "sample.go", src, 0)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	got := lintFile(fset, file, "sample.go")
	if len(got) != 11 {
		t.Fatalf("期望拦截 11 处字重违规（且不误伤非字体结构体），实际 %d 处: %v", len(got), got)
	}
}

func TestDesignLintRejectsLegacyWeightNames(t *testing.T) {
	src := `package p
func f() {
	_ = x.FontWeight(widget.Regular)
	_ = x.FontWeight(widget.Medium)
	_ = x.FontWeight(widget.Emphasis)
	_ = ui.Span{Weight: widget.SemiBold}
	_ = markdown.Theme{StrongWeight: widget.Bold}
}`
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "sample.go", src, 0)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	got := lintFile(fset, file, "sample.go")
	if len(got) != 5 {
		t.Fatalf("期望拦截 5 处已废弃字重常量引用，实际 %d 处: %v", len(got), got)
	}
}

func lintFile(fset *token.FileSet, file *ast.File, rel string) []string {
	var out []string
	add := func(pos token.Pos, msg string) {
		p := fset.Position(pos)
		out = append(out, fmt.Sprintf("%s:%d: %s", rel, p.Line, msg))
	}
	inWidget := strings.HasPrefix(rel, "widget/")

	ast.Inspect(file, func(n ast.Node) bool {
		switch node := n.(type) {
		case *ast.CompositeLit:
			checkWeightCompositeLit(node, add)
			return true
		case *ast.AssignStmt:
			if len(node.Lhs) == len(node.Rhs) {
				for i, lhs := range node.Lhs {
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
		case *ast.SelectorExpr:
			if pkgIdent, ok := node.X.(*ast.Ident); ok && pkgIdent.Name == "widget" && isLegacyWeightName(node.Sel.Name) {
				add(node.Pos(), fmt.Sprintf("禁止使用已废弃字重常量 widget.%s，请使用 widget.Weight* 语义角色常量", node.Sel.Name))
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

		// 2. 硬编码颜色：ui.Hex / ui.RGB / ui.RGBA（仅限 widget/colors.go）
		if pkgIdent, ok := sel.X.(*ast.Ident); ok && pkgIdent.Name == "ui" {
			if (method == "Hex" || method == "RGB" || method == "RGBA") && rel != "widget/colors.go" {
				add(call.Pos(), "禁止在 widget/colors.go 之外硬编码颜色 ui."+method+"(...)")
			}
			return true
		}

		switch method {
		case "Radius":
			if rel != "widget/shape.go" && !isAllowedASTRadius(call) {
				add(call.Pos(), "禁止非正圆/非胶囊固定圆角 .Radius(...)，须经 widget.Surface 或 widget.PaintImage 绘制连续圆角")
			}

		case "FontWeight":
			if len(call.Args) == 1 {
				if v, ok := numericLiteral(call.Args[0]); ok && v != 0 {
					add(call.Pos(), fmt.Sprintf("禁止裸数字字重 .FontWeight(%g)，请使用 widget.Weight* 语义角色常量", v))
				}
			}

		case "Bold":
			if len(call.Args) == 0 {
				add(call.Pos(), "禁止直接调用 .Bold()，请统一使用 .FontWeight(widget.Weight*) 语义角色常量")
			}

		case "FontSize":
			if len(call.Args) == 1 {
				if v, ok := numericLiteral(call.Args[0]); ok && v > 0 && v < 12 {
					add(call.Pos(), fmt.Sprintf("禁止低于最小字号阶梯的 .FontSize(%g)（最小 12 DIP，请使用 widget.SizeBodyXS 及以上阶梯）", v))
				}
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
			if isStandardButtonCall(sel.X) {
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

func isLegacyWeightName(name string) bool {
	switch name {
	case "Regular", "Medium", "Emphasis", "SemiBold", "Bold":
		return true
	}
	return false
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
	case "ui.Span", "ui.TextRange", "markdown.HeadingStyle", "markdown.Theme":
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

// isAllowedASTRadius 允许：
//   - 胶囊 RadiusPill / widget.RadiusPill
//   - 与链上 Size(ident, ident) 匹配的正圆 ident/2（含 widget/controls.go 的 b.Radius(size / 2)）
//   - 与链上 Size(w, h) 或 Height(h) 数值精确匹配的正圆/半高胶囊（min(w,h) == 2*r 或 h == 2*r）
func isAllowedASTRadius(call *ast.CallExpr) bool {
	if len(call.Args) != 1 {
		return false
	}
	arg := call.Args[0]
	if isRadiusPillExpr(arg) {
		return true
	}
	if base, ok := halfIdentExpr(arg); ok {
		if base == "size" {
			return true
		}
		return chainHasMatchingSquareIdent(call, base)
	}
	r, ok := numericLiteral(arg)
	if !ok || r <= 0 {
		return false
	}
	return chainHasMatchingNumericCircle(call, r)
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

func walkCallChain(call *ast.CallExpr, visit func(method string, args []ast.Expr) bool) bool {
	cur := call
	for cur != nil {
		sel, ok := cur.Fun.(*ast.SelectorExpr)
		if !ok {
			return false
		}
		if visit(sel.Sel.Name, cur.Args) {
			return true
		}
		next, ok := sel.X.(*ast.CallExpr)
		if !ok {
			return false
		}
		cur = next
	}
	return false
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

func chainHasMatchingSquareIdent(call *ast.CallExpr, ident string) bool {
	return walkCallChain(call, func(method string, args []ast.Expr) bool {
		if method == "Size" && len(args) == 2 {
			return exprIdentName(args[0]) == ident && exprIdentName(args[1]) == ident
		}
		return false
	})
}

func chainHasMatchingNumericCircle(call *ast.CallExpr, r float64) bool {
	return walkCallChain(call, func(method string, args []ast.Expr) bool {
		switch method {
		case "Size":
			if len(args) == 2 {
				w, okW := numericLiteral(args[0])
				h, okH := numericLiteral(args[1])
				if okW && okH && math.Abs(min(w, h)-2*r) < 1e-4 {
					return true
				}
			}
		case "Height":
			if len(args) == 1 {
				h, okH := numericLiteral(args[0])
				if okH && math.Abs(h-2*r) < 1e-4 {
					return true
				}
			}
		}
		return false
	})
}
