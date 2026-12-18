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

func TestDiffDrawn(t *testing.T) {
	p := step(t, `{"kind":"tool","id":"e","name":"tool","status":"success",
		"diff":{"path":"/w/a.go","numbered":true,"hunks":[{"lines":[{"kind":"context","text":"a","old":10,"new":10},{"kind":"removed","text":"x","old":11},{"kind":"added","text":"y","new":11}]}]}}`).Diff
	if p == nil || diffLabel(p) != "" || lineKinds(p.Hunks) != " -+" {
		t.Fatalf("带真实行号的改动：%+v", p)
	}
	added, removed, total := p.Counts()
	if added != 1 || removed != 1 || total != 3 {
		t.Errorf("增删 %d %d 共 %d", added, removed, total)
	}
	h := toPatch(p.Hunks).Hunks[0]
	if h.OldStart != 10 || h.OldLines != 2 || h.NewStart != 10 || h.NewLines != 2 || !slices.Equal(h.Lines, []string{" a", "-x", "+y"}) {
		t.Errorf("补丁：%+v", h)
	}
	if startsAtTop(p.Hunks[0]) {
		t.Error("从第 10 行起的一段当成了从头起")
	}

	edit := step(t, `{"kind":"tool","id":"e","name":"tool","status":"success",
		"diff":{"path":"/w/b.go","truncated":true,"replace_all":true,"hunks":[{"lines":[{"kind":"removed","text":"x","old":1},{"kind":"added","text":"y","new":1}]}]}}`).Diff
	if edit == nil || diffLabel(edit) != "全部替换" {
		t.Errorf("按新旧字符串对比的改动：%+v", edit)
	}
	over := step(t, `{"kind":"tool","id":"w","name":"tool","status":"success",
		"diff":{"path":"/w/a.go","overwrite":true,"numbered":true,"hunks":[{"lines":[{"kind":"removed","text":"x","old":1},{"kind":"added","text":"y","new":1}]}]}}`).Diff
	if over == nil || diffLabel(over) != "整份重写" {
		t.Errorf("整份重写：%+v", over)
	}
}

func TestDiffNewFile(t *testing.T) {
	p := step(t, `{"kind":"tool","id":"w","name":"tool","status":"running",
		"diff":{"path":"/w/new.txt","created":true,"numbered":true,"hunks":[{"lines":[{"kind":"added","text":"一","new":1},{"kind":"added","text":"二","new":2}]}]}}`).Diff
	if p == nil || diffLabel(p) != "新文件" || lineKinds(p.Hunks) != "++" {
		t.Fatalf("新建：%+v", p)
	}
	if !startsAtTop(p.Hunks[0]) || sideText(p.Hunks[0], items.Removed) != "一\n二\n" || sideText(p.Hunks[0], items.Added) != "" {
		t.Error("新建文件的两边文字不对")
	}
	empty := step(t, `{"kind":"tool","id":"w","name":"tool","status":"success","diff":{"path":"/w/e.txt","created":true,"hunks":[]}}`).Diff
	if _, _, total := empty.Counts(); total != 0 || diffLabel(empty) != "新文件" {
		t.Errorf("空文件：%+v", empty)
	}
}

func TestNoDiffNotDrawn(t *testing.T) {
	s := step(t, `{"kind":"tool","id":"e","name":"Edit","status":"failed","input":{"file_path":"/a","old_string":"x","new_string":"y"},"result":"找不到"}`)
	if v := New().changeView(s); v != nil {
		t.Errorf("没有 diff 也画成了对比：%+v", v)
	}
	onlyPatch := step(t, `{"kind":"tool","id":"p","name":"Edit","status":"success","input":{"file_path":"/a"},
		"patch":{"hunks":[{"lines":[{"kind":"removed","text":"x","old":3},{"kind":"added","text":"y","new":3}]}]}}`)
	if v := New().changeView(onlyPatch); v != nil {
		t.Errorf("只有 patch 也画成了对比：%+v", v)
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
	at, ok := hunkRange("@@ -12,7 +14,8 @@")
	if _, bad := hunkRange("不是标题"); !ok || bad || at != [4]int{12, 7, 14, 8} {
		t.Error("读不出分隔条的起始行")
	}
}

func TestDiffCountsUsesDeferredPrecomputedTotals(t *testing.T) {
	d := step(t, `{"kind":"tool","id":"d1","name":"Edit","status":"success","has_detail":true,"diff":{"path":"/w/big.go","numbered":true,"added":17,"removed":9,"line_count":26,"deferred":true,"hunks":null}}`).Diff
	added, removed, total := d.Counts()
	if added != 17 || removed != 9 || total != 26 {
		t.Fatalf("deferred diffCounts = (%d,%d,%d), want (17,9,26)", added, removed, total)
	}
}
