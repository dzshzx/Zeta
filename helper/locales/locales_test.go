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

// keyUse 是代码里一处 locales.M、locales.Err：键直接写成字符串时 key 是它，否则 literal 为假。
type keyUse struct {
	file, fn, key string
	literal       bool
}

// keyUses 列出文件 p 里的 locales.M、locales.Err 调用。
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

// localesCall：call 是 locales.M 或 locales.Err 时返回函数名，否则为空。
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

// coreGoFiles 是核心里除了文字表包和 testdata 的 Go 文件。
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

// 核心代码里 locales.M、locales.Err 的键直接写成字符串、在文字表里：拼出来的键查不出写错。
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

// 按语言出字：英文、源语言，没有的语言退回源语言；参数代进去。
func TestMsgIn(t *testing.T) {
	m := M("noticeStopped")
	if m.In("en") != "Stopped" || m.String() != "已停止" || m.In("de") != "已停止" {
		t.Errorf("%q %q %q", m.In("en"), m.String(), m.In("de"))
	}
	if e := Err("noticeSteered"); e.Error() != "已打断，先处理插话" || e.Code() != "noticeSteered" {
		t.Errorf("%q %q", e.Error(), e.Code())
	}
}

// 核心推来的话：认识的种类码按语言出字；文字表里没有的（核心比出字的这一方新）和没有种类码的用附带的原文，In 照旧给键名。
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

// 嵌在参数里的话（核心自己的 Msg，或客户端从 JSON 解回来的 {code, args}）有不认识的种类码时，整句用附带的原文；
// 都认识时照常按语言出字。
func TestMsgInOrNested(t *testing.T) {
	const text = "未发送：新核心的原因"
	newer := M("noticeNotSent", "reason", M("reasonFromNewerCore"))
	decoded := M("noticeNotSent", "reason", map[string]any{"code": "reasonFromNewerCore"})
	if got := newer.InOr("en", text); got != text {
		t.Errorf("嵌着不认识的种类码：%q", got)
	}
	if got := decoded.InOr("en", text); got != text {
		t.Errorf("解回来的嵌着不认识的种类码：%q", got)
	}
	known := M("noticeNotSent", "reason", M("noticeStopped"))
	if got := known.InOr("en", text); got != known.In("en") || got == text {
		t.Errorf("嵌着认识的种类码：%q", got)
	}
}

// List 连几项：经 JSON 推给客户端、解回来后按语言出字一样；分隔与 listSeparator 一致；不认 listJoin 的旧客户端整句用原文。
func TestList(t *testing.T) {
	m := M("noticeWritesLostTargets", "reason", "EIO", "targets", List(M("noticeWritesLostTranscript"), "plans", M("noticeWritesLostGlobalConfig")))
	raw, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	var decoded Msg
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	for _, lang := range []string{"", "en"} {
		sep := M("listSeparator").In(lang)
		if got, want := M("listJoin", "head", "a", "tail", "b").In(lang), "a"+sep+"b"; got != want {
			t.Errorf("%q：listJoin 出 %q，与 listSeparator 不一致（想要 %q）", lang, got, want)
		}
		targets := M("noticeWritesLostTranscript").In(lang) + sep + "plans" + sep + M("noticeWritesLostGlobalConfig").In(lang)
		want := M("noticeWritesLostTargets", "reason", "EIO", "targets", targets).In(lang)
		if got := m.In(lang); got != want {
			t.Errorf("%q：核心出字 %q，想要 %q", lang, got, want)
		}
		if got := decoded.InOr(lang, "?"); got != want {
			t.Errorf("%q：经 JSON 后出字 %q，想要 %q", lang, got, want)
		}
	}
	if got := List(); got != "" {
		t.Errorf("没有项时 %v，想要空串", got)
	}
	if got := List("only"); got != "only" {
		t.Errorf("一项时 %v，想要原样", got)
	}
	// 旧客户端：文字表里没有 listJoin（这里用改了码的样子模拟），整句退回原文
	old := M("noticeWritesLostTargets", "reason", "EIO", "targets", map[string]any{"code": "listJoinFromNewerCore"})
	if got := old.InOr("en", "原文"); got != "原文" {
		t.Errorf("不认得拼接的码时应退回原文：%q", got)
	}
}
