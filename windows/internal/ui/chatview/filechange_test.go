package chatview

import (
	"slices"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/hub/chat/items"
)

func step(t *testing.T, js string) items.Step {
	t.Helper()
	list := decodeItems(t, `[{"kind":"work","id":"w","steps":[`+js+`]}]`)
	return list[0].Steps[0]
}

// lineKinds 把各段对比写成一串记号，方便比较：+ 加、- 删、空格没变，段与段之间是 |。
func lineKinds(hunks []items.Hunk) string {
	var b strings.Builder
	for k, h := range hunks {
		if k > 0 {
			b.WriteByte('|')
		}
		for _, l := range h.Lines {
			b.WriteByte(map[items.LineKind]byte{items.Added: '+', items.Removed: '-', items.Context: ' '}[l.Kind])
		}
	}
	return b.String()
}

// 改文件的那一步照核心下发的 patch 画：改法、行号算不算数、截断、全部替换都看 patch 上的标记，不看工具名。
func TestChangeOfPatch(t *testing.T) {
	s := step(t, `{"kind":"tool","id":"e","name":"tool","status":"success",
		"patch":{"path":"/w/a.go","numbered":true,"hunks":[{"lines":[{"kind":"context","text":"a","old":10,"new":10},{"kind":"removed","text":"x","old":11},{"kind":"added","text":"y","new":11}]}]}}`)
	f := changeOf(s)
	if f == nil || f.path != "/w/a.go" || !f.numbered || f.kind != editChange || f.label() != "" || lineKinds(f.hunks) != " -+" {
		t.Fatalf("带真实行号的改动：%+v", f)
	}
	added, removed, total := f.counts()
	if added != 1 || removed != 1 || total != 3 {
		t.Errorf("增删 %d %d 共 %d", added, removed, total)
	}
	h := toPatch(f.hunks).Hunks[0]
	if h.OldStart != 10 || h.OldLines != 2 || h.NewStart != 10 || h.NewLines != 2 || !slices.Equal(h.Lines, []string{" a", "-x", "+y"}) {
		t.Errorf("补丁：%+v", h)
	}
	if startsAtTop(f.hunks[0]) {
		t.Error("从第 10 行起的一段当成了从头起")
	}

	edit := changeOf(step(t, `{"kind":"tool","id":"e","name":"tool","status":"success",
		"patch":{"path":"/w/b.go","truncated":true,"replace_all":true,"hunks":[{"lines":[{"kind":"removed","text":"x","old":1},{"kind":"added","text":"y","new":1}]}]}}`))
	if edit == nil || edit.numbered || !edit.truncated || !edit.replaceAll || edit.label() != "全部替换" {
		t.Errorf("按新旧字符串对比的改动：%+v", edit)
	}
	over := changeOf(step(t, `{"kind":"tool","id":"w","name":"tool","status":"success",
		"patch":{"path":"/w/a.go","overwrite":true,"numbered":true,"hunks":[{"lines":[{"kind":"removed","text":"x","old":1},{"kind":"added","text":"y","new":1}]}]}}`))
	if over == nil || over.kind != overwriteChange || over.label() != "整份重写" {
		t.Errorf("整份重写：%+v", over)
	}
}

func TestChangeOfNewFile(t *testing.T) {
	f := changeOf(step(t, `{"kind":"tool","id":"w","name":"tool","status":"running",
		"patch":{"path":"/w/new.txt","created":true,"numbered":true,"hunks":[{"lines":[{"kind":"added","text":"一","new":1},{"kind":"added","text":"二","new":2}]}]}}`))
	if f == nil || f.kind != createChange || !f.numbered || f.label() != "新文件" || lineKinds(f.hunks) != "++" {
		t.Fatalf("新建：%+v", f)
	}
	if !startsAtTop(f.hunks[0]) || sideText(f.hunks[0], items.Removed) != "一\n二\n" || sideText(f.hunks[0], items.Added) != "" {
		t.Error("新建文件的两边文字不对")
	}
	empty := changeOf(step(t, `{"kind":"tool","id":"w","name":"tool","status":"success","patch":{"path":"/w/e.txt","created":true,"hunks":[]}}`))
	if empty == nil || len(empty.hunks) != 0 {
		t.Errorf("空文件：%+v", empty)
	}
}

// 核心没给 patch 的（不改文件的、没改成的）不画成对比，参数里写得像改文件也一样。
func TestChangeOfNotDrawn(t *testing.T) {
	s := step(t, `{"kind":"tool","id":"e","name":"Edit","status":"failed","input":{"file_path":"/a","old_string":"x","new_string":"y"},"result":"找不到"}`)
	if f := changeOf(s); f != nil {
		t.Errorf("没有 patch 也画成了对比：%+v", f)
	}
}

func TestTakeLines(t *testing.T) {
	hunks := []items.Hunk{{Lines: make([]items.Line, 5)}, {Lines: make([]items.Line, 5)}}
	got := takeLines(hunks, 7)
	if len(got) != 2 || len(got[0].Lines) != 5 || len(got[1].Lines) != 2 {
		t.Errorf("取 7 行：%+v", got)
	}
	if len(takeLines(hunks, 5)) != 1 || len(takeLines(hunks, 100)) != 2 {
		t.Error("取整段时多取或少取了")
	}
}

func TestDisplayLineAndHunkStart(t *testing.T) {
	long := strings.Repeat("字", maxLineRunes+10)
	if got := displayLine(long); !strings.HasSuffix(got, " …") || len([]rune(got)) != maxLineRunes+2 {
		t.Errorf("长行没截断：%d 字", len([]rune(got)))
	}
	if displayLine("a\r") != "a" {
		t.Error("回车没去掉")
	}
	if hunkStart("@@ -12,7 +14,8 @@") != 14 || hunkStart("不是标题") != 0 {
		t.Error("读不出分隔条的起始行")
	}
}
