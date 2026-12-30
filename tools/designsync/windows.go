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
	out.Colors = extractGoColors(fset, cf, cRel)
	if len(out.Colors) == 0 {
		return out, fmt.Errorf("%s: 未提取到 Colors 字段", cRel)
	}

	tf, tRel, err := parse("theme.go")
	if err != nil {
		return out, err
	}
	out.FontSizes, out.FontWeights, out.Sans, out.Mono = extractGoTheme(fset, tf, tRel)
	if len(out.FontSizes) == 0 || len(out.FontWeights) == 0 || out.Sans == "" || out.Mono == "" {
		return out, fmt.Errorf("%s: 主题常量提取不完整 (sizes=%d weights=%d sans=%q mono=%q)", tRel, len(out.FontSizes), len(out.FontWeights), out.Sans, out.Mono)
	}

	sf, sRel, err := parse("shape.go")
	if err != nil {
		return out, err
	}
	out.Radii = extractGoConstDims(fset, sf, sRel, "Radius")
	if len(out.Radii) == 0 {
		return out, fmt.Errorf("%s: 未提取到 Radius* 常量", sRel)
	}

	stf, stRel, err := parse("status.go")
	if err != nil {
		return out, err
	}
	out.StatusDots = extractGoConstDims(fset, stf, stRel, "StatusDot")
	if len(out.StatusDots) == 0 {
		return out, fmt.Errorf("%s: 未提取到 StatusDot* 常量", stRel)
	}
	return out, nil
}

func evalGoColor(e ast.Expr) string {
	call, ok := e.(*ast.CallExpr)
	if !ok {
		return ""
	}
	switch fn := call.Fun.(type) {
	case *ast.Ident:
		if fn.Name == "argb" && len(call.Args) == 1 {
			if lit, ok := call.Args[0].(*ast.BasicLit); ok && lit.Kind == token.INT {
				v, err := strconv.ParseUint(lit.Value, 0, 32)
				if err == nil {
					a := uint8(v >> 24)
					r := uint8(v >> 16)
					g := uint8(v >> 8)
					b := uint8(v)
					if a == 255 {
						return fmt.Sprintf("#%02X%02X%02X", r, g, b)
					}
					return fmt.Sprintf("#%02X%02X%02X%02X", r, g, b, a)
				}
			}
		}
	case *ast.SelectorExpr:
		switch fn.Sel.Name {
		case "Hex":
			if len(call.Args) == 1 {
				if s, err := strconv.Unquote(basicStr(call.Args[0])); err == nil {
					return strings.ToUpper(s)
				}
			}
		case "RGBA":
			if len(call.Args) == 4 {
				r, ok1 := parseInt(call.Args[0])
				g, ok2 := parseInt(call.Args[1])
				b, ok3 := parseInt(call.Args[2])
				a, ok4 := parseFloat(call.Args[3])
				if ok1 && ok2 && ok3 && ok4 {
					ab := uint8(math.Round(a * 255))
					if ab == 255 {
						return fmt.Sprintf("#%02X%02X%02X", r, g, b)
					}
					return fmt.Sprintf("#%02X%02X%02X%02X", r, g, b, ab)
				}
			}
		case "Alpha":
			if len(call.Args) == 1 {
				baseHex := evalGoColor(fn.X)
				a, ok := parseFloat(call.Args[0])
				if len(baseHex) == 7 && ok {
					return fmt.Sprintf("%s%02X", baseHex, uint8(math.Round(a*255)))
				}
			}
		}
	}
	return ""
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
	v, err := strconv.Atoi(lit.Value)
	return v, err == nil
}

func parseFloat(e ast.Expr) (float64, bool) {
	lit, ok := e.(*ast.BasicLit)
	if !ok || (lit.Kind != token.FLOAT && lit.Kind != token.INT) {
		return 0, false
	}
	v, err := strconv.ParseFloat(lit.Value, 64)
	return v, err == nil
}

func extractGoColors(fset *token.FileSet, f *ast.File, rel string) []ColorPair {
	maps := map[string]map[string]string{"light": {}, "dark": {}}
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
			unary, ok := vs.Values[0].(*ast.UnaryExpr)
			if !ok {
				continue
			}
			comp, ok := unary.X.(*ast.CompositeLit)
			if !ok {
				continue
			}
			for _, elt := range comp.Elts {
				kv, ok := elt.(*ast.KeyValueExpr)
				if !ok {
					continue
				}
				k := kv.Key.(*ast.Ident).Name
				if k == "Dark" {
					continue
				}
				hex := evalGoColor(kv.Value)
				if hex == "" {
					continue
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
	return out
}

func extractGoTheme(fset *token.FileSet, f *ast.File, rel string) (sizes, weights []IntToken, sans, mono string) {
	priv := map[string]int{}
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
				if i >= len(vs.Values) {
					continue
				}
				val := vs.Values[i]
				switch {
				case name.Name == "Sans":
					sans, _ = strconv.Unquote(basicStr(val))
				case name.Name == "Mono":
					mono, _ = strconv.Unquote(basicStr(val))
				case strings.HasPrefix(name.Name, "Size"):
					if v, ok := parseInt(val); ok {
						sizes = append(sizes, IntToken{Name: name.Name, Value: v, File: rel, Line: fset.Position(name.Pos()).Line})
					}
				case strings.HasPrefix(name.Name, "weight"):
					if v, ok := parseInt(val); ok {
						priv[name.Name] = v
					}
				case strings.HasPrefix(name.Name, "Weight"):
					if id, ok := val.(*ast.Ident); ok {
						if v, found := priv[id.Name]; found {
							weights = append(weights, IntToken{Name: name.Name, Value: v, File: rel, Line: fset.Position(name.Pos()).Line})
						}
					}
				}
			}
		}
	}
	return
}

func extractGoConstDims(fset *token.FileSet, f *ast.File, rel, prefix string) []DimToken {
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
				if !strings.HasPrefix(name.Name, prefix) || i >= len(vs.Values) {
					continue
				}
				if lit, ok := vs.Values[i].(*ast.BasicLit); ok && (lit.Kind == token.INT || lit.Kind == token.FLOAT) {
					out = append(out, DimToken{Name: name.Name, Value: lit.Value, Unit: "dip", File: rel, Line: fset.Position(name.Pos()).Line})
				}
			}
		}
	}
	return out
}
