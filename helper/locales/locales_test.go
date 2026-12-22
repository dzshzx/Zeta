package locales

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func catalogKeys(t *testing.T, file string) map[string]bool {
	t.Helper()
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	keys := map[string]bool{}
	for k := range m {
		if !strings.HasPrefix(k, "@") {
			keys[k] = true
		}
	}
	return keys
}

type keyUse struct {
	file, fn, key string
	literal       bool
}

func keyUses(p string) ([]keyUse, error) {
	f, err := parser.ParseFile(token.NewFileSet(), p, nil, 0)
	if err != nil {
		return nil, err
	}
	var uses []keyUse
	ast.Inspect(f, func(n ast.Node) bool {
		if call, ok := n.(*ast.CallExpr); ok {
			if fn := localesCall(call); fn != "" {
				uses = append(uses, keyUseOf(p, fn, call.Args[0]))
			}
		}
		return true
	})
	return uses, nil
}

func localesCall(call *ast.CallExpr) string {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || (sel.Sel.Name != "M" && sel.Sel.Name != "Err") {
		return ""
	}
	if x, ok := sel.X.(*ast.Ident); !ok || x.Name != "locales" {
		return ""
	}
	return sel.Sel.Name
}

func keyUseOf(file, fn string, arg ast.Expr) keyUse {
	lit, ok := arg.(*ast.BasicLit)
	if !ok || lit.Kind != token.STRING {
		return keyUse{file: file, fn: fn}
	}
	key, _ := strconv.Unquote(lit.Value)
	return keyUse{file: file, fn: fn, key: key, literal: true}
}

func coreGoFiles() ([]string, error) {
	var files []string
	err := filepath.WalkDir("..", func(p string, d fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return err
		case d.IsDir() && (d.Name() == "testdata" || d.Name() == "locales" && p != ".."):
			return filepath.SkipDir
		case !d.IsDir() && strings.HasSuffix(p, ".go"):
			files = append(files, p)
		}
		return nil
	})
	return files, err
}

func TestKeysUsedExist(t *testing.T) {
	keys := catalogKeys(t, "zh-Hans.json")
	files, err := coreGoFiles()
	if err != nil {
		t.Fatal(err)
	}
	used := 0
	for _, p := range files {
		uses, err := keyUses(p)
		if err != nil {
			t.Fatal(err)
		}
		for _, u := range uses {
			used++
			switch {
			case !u.literal:
				t.Errorf("%s：locales.%s 的键要直接写成字符串", u.file, u.fn)
			case !keys[u.key]:
				t.Errorf("%s：文字表里没有 %q", u.file, u.key)
			}
		}
	}
	if used == 0 {
		t.Fatal("一处 locales.M、locales.Err 也没找到：扫描的目录不对")
	}
}

func TestMsgIn(t *testing.T) {
	m := M("noticeStopped")
	if m.In("en") != "Stopped" || m.String() != "已停止" || m.In("de") != "已停止" {
		t.Errorf("%q %q %q", m.In("en"), m.String(), m.In("de"))
	}
	if e := Err("noticeSteered"); e.Error() != "已打断，先处理插话" || e.Code() != "noticeSteered" {
		t.Errorf("%q %q", e.Error(), e.Code())
	}
}

func TestMsgInOr(t *testing.T) {
	if got := M("noticeStopped").InOr("en", "已停止"); got != "Stopped" {
		t.Errorf("认识的种类码：%q", got)
	}
	unknown := M("noticeFromNewerCore", "n", 1)
	if got := unknown.InOr("en", "新核心的话"); got != "新核心的话" {
		t.Errorf("不认识的种类码：%q", got)
	}
	if got := unknown.In("en"); got != "noticeFromNewerCore" {
		t.Errorf("In 对不认识的种类码给键名：%q", got)
	}
	if got := (Msg{}).InOr("en", "Claude Code 的原文"); got != "Claude Code 的原文" {
		t.Errorf("没有种类码：%q", got)
	}
}

func TestMsgInOrNested(t *testing.T) {
	const text = "启动失败：新核心的原因"
	newer := M("noticeStartFailed", "reason", M("reasonFromNewerCore"))
	decoded := M("noticeStartFailed", "reason", map[string]any{"code": "reasonFromNewerCore"})
	if got := newer.InOr("en", text); got != text {
		t.Errorf("嵌着不认识的种类码：%q", got)
	}
	if got := decoded.InOr("en", text); got != text {
		t.Errorf("解回来的嵌着不认识的种类码：%q", got)
	}
	known := M("noticeStartFailed", "reason", M("noticeStopped"))
	if got := known.InOr("en", text); got != known.In("en") || got == text {
		t.Errorf("嵌着认识的种类码：%q", got)
	}
}

func TestList(t *testing.T) {
	for _, lang := range []string{"", "en"} {
		sep := M("listSeparator").In(lang)
		if got, want := M("listJoin", "head", "a", "tail", "b").In(lang), "a"+sep+"b"; got != want {
			t.Errorf("%q：listJoin 出 %q，与 listSeparator 不一致（想要 %q）", lang, got, want)
		}
	}
	if got := List(); got != "" {
		t.Errorf("没有项时 %v，想要空串", got)
	}
	if got := List("only"); got != "only" {
		t.Errorf("一项时 %v，想要原样", got)
	}
	old := M("noticeWritesLostTargets", "reason", "EIO", "targets", map[string]any{"code": "listJoinFromNewerCore"})
	if got := old.InOr("en", "原文"); got != "原文" {
		t.Errorf("不认得拼接的码时应退回原文：%q", got)
	}
}

func TestMsgCloneAndEqualEdgeCases(t *testing.T) {
	nested := M("noticeStopped")
	orig := M(
		"noticeStartFailed",
		"reason", &nested,
		"arr", []any{map[string]any{"k": "v"}, "x"},
		"count", uint32(7),
		"nilPtr", (*Msg)(nil),
	)
	cp := orig.Clone()
	if !orig.Equal(cp) {
		t.Fatal("Clone 后的对象应与原对象 Equal")
	}
	// 修改原对象的 []any 内部 map 不得污染克隆体
	orig.Args["arr"].([]any)[0].(map[string]any)["k"] = "mutated"
	if orig.Equal(cp) {
		t.Fatal("修改原对象嵌套 []any 内 map 后不应与克隆体 Equal")
	}

	// JSON 往返后（*Msg -> map[string]any，uint32 -> float64，(*Msg)(nil) -> nil，[]Msg -> []any）仍应双向对称判等
	roundTripSrc := M(
		"noticeStartFailed",
		"reason", &nested,
		"items", []Msg{M("noticeStopped")},
		"n", int64(42),
		"nilPtr", (*Msg)(nil),
	)
	raw, err := json.Marshal(roundTripSrc)
	if err != nil {
		t.Fatal(err)
	}
	var decodedMsg Msg
	if err := json.Unmarshal(raw, &decodedMsg); err != nil {
		t.Fatal(err)
	}
	if !roundTripSrc.Equal(&decodedMsg) || !decodedMsg.Equal(&roundTripSrc) {
		t.Fatalf("JSON 往返后应双向 Equal: src=%+v decoded=%+v", roundTripSrc, decodedMsg)
	}

	// 大整数（> 1<<53）与 float64 比较不得因浮点舍入误判相等
	bigIntMsg := M("noticeStopped", "big", int64((1<<53)+1))
	bigFloatMsg := M("noticeStopped", "big", float64(1<<53))
	if bigIntMsg.Equal(&bigFloatMsg) || bigFloatMsg.Equal(&bigIntMsg) {
		t.Fatal("相差 1 的 2^53+1 与 float64(2^53) 不得因精度丢失误判相等")
	}

	// 含多余键的 map[string]any 不得误判等于 Msg（保证等价关系传递性）
	msgOnly := M("noticeStartFailed", "reason", M("noticeStopped"))
	withExtra := M("noticeStartFailed", "reason", map[string]any{"code": "noticeStopped", "extra": 1})
	if msgOnly.Equal(&withExtra) || withExtra.Equal(&msgOnly) {
		t.Fatal("带多余键的 map 不应与 Msg 误判相等")
	}
}
