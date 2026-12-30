package designsync

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"math"
	"path/filepath"
	"strconv"
	"strings"
)

// ExtractWindows 通过 go/ast 从 windows/internal/ui/widget 提取桌面端设计令牌。
func ExtractWindows(repoRoot string) (WindowsTokens, error) {
	base := "windows/internal/ui/widget"
	fset := token.NewFileSet()
	parse := func(name string) (*ast.File, string, error) {
		rel := base + "/" + name
		f, err := parser.ParseFile(fset, filepath.Join(repoRoot, filepath.FromSlash(rel)), nil, 0)
		return f, rel, err
	}

	var out WindowsTokens
	cf, cRel, err := parse("colors.go")
	if err != nil {
		return out, err
	}
	out.Colors, err = extractGoColors(fset, cf, cRel)
	if err != nil {
		return out, err
	}
	if len(out.Colors) == 0 {
		return out, fmt.Errorf("%s: 未提取到 Colors 字段", cRel)
	}

	tf, tRel, err := parse("theme.go")
	if err != nil {
		return out, err
	}
	out.FontSizes, out.FontWeights, out.Sans, out.Mono, err = extractGoTheme(fset, tf, tRel)
	if err != nil {
		return out, err
	}
	if len(out.FontSizes) == 0 || len(out.FontWeights) == 0 || out.Sans == "" || out.Mono == "" {
		return out, fmt.Errorf("%s: 主题常量提取不完整 (sizes=%d weights=%d sans=%q mono=%q)", tRel, len(out.FontSizes), len(out.FontWeights), out.Sans, out.Mono)
	}

	sf, sRel, err := parse("shape.go")
	if err != nil {
		return out, err
	}
	out.Radii, err = extractGoConstDims(fset, sf, sRel, "Radius")
	if err != nil {
		return out, err
	}
	if len(out.Radii) == 0 {
		return out, fmt.Errorf("%s: 未提取到 Radius* 常量", sRel)
	}

	stf, stRel, err := parse("status.go")
	if err != nil {
		return out, err
	}
	out.StatusDots, err = extractGoConstDims(fset, stf, stRel, "StatusDot")
	if err != nil {
		return out, err
	}
	if len(out.StatusDots) == 0 {
		return out, fmt.Errorf("%s: 未提取到 StatusDot* 常量", stRel)
	}
	return out, nil
}

type rgbaColor struct {
	r, g, b int
	a       float64
}

func evalGoColor(e ast.Expr) (string, error) {
	c, err := evalGoColorRGBA(e)
	if err != nil {
		return "", err
	}
	ab := uint8(math.Round(c.a * 255))
	if ab == 255 {
		return fmt.Sprintf("#%02X%02X%02X", c.r, c.g, c.b), nil
	}
	return fmt.Sprintf("#%02X%02X%02X%02X", c.r, c.g, c.b, ab), nil
}

func evalGoColorRGBA(e ast.Expr) (rgbaColor, error) {
	call, ok := e.(*ast.CallExpr)
	if !ok {
		return rgbaColor{}, fmt.Errorf("不支持的颜色表达式类型 %T", e)
	}
	switch fn := call.Fun.(type) {
	case *ast.Ident:
		if fn.Name == "argb" && len(call.Args) == 1 {
			lit, ok := call.Args[0].(*ast.BasicLit)
			if !ok || lit.Kind != token.INT {
				return rgbaColor{}, fmt.Errorf("argb 参数必须为整数字面量")
			}
			v, err := strconv.ParseUint(lit.Value, 0, 32)
			if err != nil {
				return rgbaColor{}, fmt.Errorf("argb 解析失败: %w", err)
			}
			return rgbaColor{
				r: int(uint8(v >> 16)),
				g: int(uint8(v >> 8)),
				b: int(uint8(v)),
				a: float64(uint8(v>>24)) / 255.0,
			}, nil
		}
	case *ast.SelectorExpr:
		switch fn.Sel.Name {
		case "Hex":
			if len(call.Args) != 1 {
				return rgbaColor{}, fmt.Errorf("style.Hex 需要 1 个参数")
			}
			raw := basicStr(call.Args[0])
			if raw == "" {
				return rgbaColor{}, fmt.Errorf("style.Hex 参数必须为字符串字面量")
			}
			s, err := strconv.Unquote(raw)
			if err != nil {
				return rgbaColor{}, fmt.Errorf("style.Hex 字符串解析失败: %w", err)
			}
			return parseCSSHex(s)
		case "RGB":
			if len(call.Args) != 3 {
				return rgbaColor{}, fmt.Errorf("RGB 需要 3 个参数")
			}
			r, ok1 := parseInt(call.Args[0])
			g, ok2 := parseInt(call.Args[1])
			b, ok3 := parseInt(call.Args[2])
			if !ok1 || !ok2 || !ok3 {
				return rgbaColor{}, fmt.Errorf("RGB 参数必须为整数字面量")
			}
			if !validByte(r) || !validByte(g) || !validByte(b) {
				return rgbaColor{}, fmt.Errorf("RGB 分量越界 (%d,%d,%d)", r, g, b)
			}
			return rgbaColor{r: r, g: g, b: b, a: 1}, nil
		case "RGBA":
			if len(call.Args) != 4 {
				return rgbaColor{}, fmt.Errorf("RGBA 需要 4 个参数")
			}
			r, ok1 := parseInt(call.Args[0])
			g, ok2 := parseInt(call.Args[1])
			b, ok3 := parseInt(call.Args[2])
			a, ok4 := parseFloat(call.Args[3])
			if !ok1 || !ok2 || !ok3 || !ok4 {
				return rgbaColor{}, fmt.Errorf("RGBA 参数必须为数值字面量")
			}
			if !validByte(r) || !validByte(g) || !validByte(b) || a < 0 || a > 1 {
				return rgbaColor{}, fmt.Errorf("RGBA 分量越界 (%d,%d,%d,%v)", r, g, b, a)
			}
			return rgbaColor{r: r, g: g, b: b, a: a}, nil
		case "Alpha":
			if len(call.Args) != 1 {
				return rgbaColor{}, fmt.Errorf("style.Alpha 需要 1 个参数")
			}
			base, err := evalGoColorRGBA(fn.X)
			if err != nil {
				return rgbaColor{}, err
			}
			a, ok := parseFloat(call.Args[0])
			if !ok || a < 0 || a > 1 {
				return rgbaColor{}, fmt.Errorf("style.Alpha 参数无效或越界")
			}
			base.a *= a
			return base, nil
		}
	}
	return rgbaColor{}, fmt.Errorf("不支持的颜色调用表达式")
}

func validByte(v int) bool { return v >= 0 && v <= 255 }

func parseCSSHex(s string) (rgbaColor, error) {
	h := strings.TrimPrefix(strings.TrimSpace(s), "#")
	if len(h) != 6 && len(h) != 8 {
		return rgbaColor{}, fmt.Errorf("非法十六进制颜色 %q", s)
	}
	r, err1 := strconv.ParseUint(h[0:2], 16, 8)
	g, err2 := strconv.ParseUint(h[2:4], 16, 8)
	b, err3 := strconv.ParseUint(h[4:6], 16, 8)
	if err1 != nil || err2 != nil || err3 != nil {
		return rgbaColor{}, fmt.Errorf("非法十六进制颜色 %q", s)
	}
	a := 1.0
	if len(h) == 8 {
		av, err := strconv.ParseUint(h[6:8], 16, 8)
		if err != nil {
			return rgbaColor{}, fmt.Errorf("非法十六进制颜色 %q", s)
		}
		a = float64(av) / 255.0
	}
	return rgbaColor{r: int(r), g: int(g), b: int(b), a: a}, nil
}

func basicStr(e ast.Expr) string {
	if lit, ok := e.(*ast.BasicLit); ok && lit.Kind == token.STRING {
		return lit.Value
	}
	return ""
}

func parseInt(e ast.Expr) (int, bool) {
	lit, ok := e.(*ast.BasicLit)
	if !ok || lit.Kind != token.INT {
		return 0, false
	}
	v, err := strconv.ParseInt(lit.Value, 0, 64)
	return int(v), err == nil
}

func parseFloat(e ast.Expr) (float64, bool) {
	lit, ok := e.(*ast.BasicLit)
	if !ok {
		return 0, false
	}
	if lit.Kind == token.INT {
		v, err := strconv.ParseInt(lit.Value, 0, 64)
		return float64(v), err == nil
	}
	if lit.Kind != token.FLOAT {
		return 0, false
	}
	v, err := strconv.ParseFloat(lit.Value, 64)
	return v, err == nil
}

func extractGoColors(fset *token.FileSet, f *ast.File, rel string) ([]ColorPair, error) {
	maps := map[string]map[string]string{"light": {}, "dark": {}}
	foundModes := map[string]bool{}
	lines := map[string]int{}
	var order []string
	seen := map[string]bool{}
	for _, decl := range f.Decls {
		gd, ok := decl.(*ast.GenDecl)
		if !ok || gd.Tok != token.VAR {
			continue
		}
		for _, spec := range gd.Specs {
			vs, ok := spec.(*ast.ValueSpec)
			if !ok || len(vs.Names) != 1 || len(vs.Values) != 1 {
				continue
			}
			mode := vs.Names[0].Name
			if mode != "light" && mode != "dark" {
				continue
			}
			foundModes[mode] = true
			unary, ok := vs.Values[0].(*ast.UnaryExpr)
			if !ok {
				return nil, fmt.Errorf("%s:%d: %s 必须为 &Colors{...} 复合字面量", rel, fset.Position(vs.Pos()).Line, mode)
			}
			comp, ok := unary.X.(*ast.CompositeLit)
			if !ok {
				return nil, fmt.Errorf("%s:%d: %s 必须为 &Colors{...} 复合字面量", rel, fset.Position(vs.Pos()).Line, mode)
			}
			for _, elt := range comp.Elts {
				kv, ok := elt.(*ast.KeyValueExpr)
				if !ok {
					return nil, fmt.Errorf("%s:%d: %s 包含非键值对字段", rel, fset.Position(elt.Pos()).Line, mode)
				}
				keyIdent, ok := kv.Key.(*ast.Ident)
				if !ok {
					return nil, fmt.Errorf("%s:%d: %s 包含非标识符键", rel, fset.Position(kv.Pos()).Line, mode)
				}
				k := keyIdent.Name
				if k == "Dark" {
					continue
				}
				hex, err := evalGoColor(kv.Value)
				if err != nil {
					return nil, fmt.Errorf("%s:%d: %s.%s 颜色求值失败: %w", rel, fset.Position(kv.Pos()).Line, mode, k, err)
				}
				maps[mode][k] = hex
				if !seen[k] {
					seen[k] = true
					order = append(order, k)
					lines[k] = fset.Position(kv.Pos()).Line
				}
			}
		}
	}
	if !foundModes["light"] || !foundModes["dark"] {
		return nil, fmt.Errorf("%s: 缺少 light 或 dark 配色表（light=%v dark=%v）", rel, foundModes["light"], foundModes["dark"])
	}
	for _, k := range order {
		_, inLight := maps["light"][k]
		_, inDark := maps["dark"][k]
		if inLight && !inDark {
			return nil, fmt.Errorf("%s: 颜色字段 %q 仅存在于 light，缺少 dark 定义", rel, k)
		}
		// DarkDiff* 为深色差异/语法高亮专用槽位，其余字段必须在 light/dark 中成对出现。
		if !inLight && inDark && !strings.HasPrefix(k, "DarkDiff") {
			return nil, fmt.Errorf("%s: 颜色字段 %q 仅存在于 dark，缺少 light 定义", rel, k)
		}
	}
	out := make([]ColorPair, 0, len(order))
	for _, k := range order {
		out = append(out, ColorPair{
			Name:   k,
			Light:  maps["light"][k],
			Dark:   maps["dark"][k],
			Source: "windows",
			File:   rel,
			Line:   lines[k],
		})
	}
	return out, nil
}

func extractGoTheme(fset *token.FileSet, f *ast.File, rel string) (sizes, weights []IntToken, sans, mono string, err error) {
	priv := map[string]int{}
	type pendingWeight struct {
		name  string
		ident string
		line  int
	}
	var pending []pendingWeight
	for _, decl := range f.Decls {
		gd, ok := decl.(*ast.GenDecl)
		if !ok || gd.Tok != token.CONST {
			continue
		}
		for _, spec := range gd.Specs {
			vs, ok := spec.(*ast.ValueSpec)
			if !ok {
				continue
			}
			for i, name := range vs.Names {
				line := fset.Position(name.Pos()).Line
				hasVal := i < len(vs.Values)
				var val ast.Expr
				if hasVal {
					val = vs.Values[i]
				}
				switch {
				case name.Name == "Sans":
					if !hasVal {
						return nil, nil, "", "", fmt.Errorf("%s:%d: Sans 缺少字符串字面量", rel, line)
					}
					u, uErr := strconv.Unquote(basicStr(val))
					if uErr != nil {
						return nil, nil, "", "", fmt.Errorf("%s:%d: Sans 无法解析字符串字面量: %w", rel, line, uErr)
					}
					sans = u
				case name.Name == "Mono":
					if !hasVal {
						return nil, nil, "", "", fmt.Errorf("%s:%d: Mono 缺少字符串字面量", rel, line)
					}
					u, uErr := strconv.Unquote(basicStr(val))
					if uErr != nil {
						return nil, nil, "", "", fmt.Errorf("%s:%d: Mono 无法解析字符串字面量: %w", rel, line, uErr)
					}
					mono = u
				case strings.HasPrefix(name.Name, "Size"):
					if !hasVal {
						return nil, nil, "", "", fmt.Errorf("%s:%d: %s 缺少整数字面量", rel, line, name.Name)
					}
					v, ok := parseInt(val)
					if !ok {
						return nil, nil, "", "", fmt.Errorf("%s:%d: %s 必须为整数字面量", rel, line, name.Name)
					}
					sizes = append(sizes, IntToken{Name: name.Name, Value: v, File: rel, Line: line})
				case strings.HasPrefix(name.Name, "weight"):
					if !hasVal {
						return nil, nil, "", "", fmt.Errorf("%s:%d: %s 缺少整数字面量", rel, line, name.Name)
					}
					v, ok := parseInt(val)
					if !ok {
						return nil, nil, "", "", fmt.Errorf("%s:%d: %s 必须为整数字面量", rel, line, name.Name)
					}
					priv[name.Name] = v
				case strings.HasPrefix(name.Name, "Weight"):
					if !hasVal {
						return nil, nil, "", "", fmt.Errorf("%s:%d: %s 缺少字重引用", rel, line, name.Name)
					}
					id, ok := val.(*ast.Ident)
					if !ok {
						return nil, nil, "", "", fmt.Errorf("%s:%d: %s 必须引用 weight* 常量", rel, line, name.Name)
					}
					pending = append(pending, pendingWeight{name: name.Name, ident: id.Name, line: line})
				}
			}
		}
	}
	for _, pw := range pending {
		v, found := priv[pw.ident]
		if !found {
			return nil, nil, "", "", fmt.Errorf("%s:%d: %s 引用了未知字重常量 %q", rel, pw.line, pw.name, pw.ident)
		}
		weights = append(weights, IntToken{Name: pw.name, Value: v, File: rel, Line: pw.line})
	}
	return sizes, weights, sans, mono, nil
}

func extractGoConstDims(fset *token.FileSet, f *ast.File, rel, prefix string) ([]DimToken, error) {
	var out []DimToken
	for _, decl := range f.Decls {
		gd, ok := decl.(*ast.GenDecl)
		if !ok || gd.Tok != token.CONST {
			continue
		}
		for _, spec := range gd.Specs {
			vs, ok := spec.(*ast.ValueSpec)
			if !ok {
				continue
			}
			for i, name := range vs.Names {
				if !strings.HasPrefix(name.Name, prefix) {
					continue
				}
				line := fset.Position(name.Pos()).Line
				if i >= len(vs.Values) {
					return nil, fmt.Errorf("%s:%d: %s 缺少数值字面量", rel, line, name.Name)
				}
				lit, ok := vs.Values[i].(*ast.BasicLit)
				if !ok || (lit.Kind != token.INT && lit.Kind != token.FLOAT) {
					return nil, fmt.Errorf("%s:%d: %s 必须为数值字面量", rel, line, name.Name)
				}
				var formatted string
				if lit.Kind == token.INT {
					v, err := strconv.ParseInt(lit.Value, 0, 64)
					if err != nil {
						return nil, fmt.Errorf("%s:%d: %s 整数解析失败: %w", rel, line, name.Name, err)
					}
					formatted = strconv.FormatInt(v, 10)
				} else {
					v, err := strconv.ParseFloat(lit.Value, 64)
					if err != nil {
						return nil, fmt.Errorf("%s:%d: %s 浮点解析失败: %w", rel, line, name.Name, err)
					}
					formatted = strconv.FormatFloat(v, 'f', -1, 64)
				}
				out = append(out, DimToken{Name: name.Name, Value: formatted, Unit: "dip", File: rel, Line: line})
			}
		}
	}
	return out, nil
}
