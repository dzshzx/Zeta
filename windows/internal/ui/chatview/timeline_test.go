package chatview

import (
	"fmt"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/hub/chat/items"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest"
)

func readStep(k int) string {
	return fmt.Sprintf(`{"kind":"tool","id":"r%d","name":"Read","status":"success","act":"read","icon":"file","title":"读取 f%d.go","path":"/w/pkg/f%d.go","result":"内容 %d"}`, k, k, k, k)
}

// unmerged 去掉各步的操作类别，时间轴就一步一行，给只看单步的测试用。
func unmerged(list []items.Item) []items.Item {
	for _, it := range list {
		for k := range it.Steps {
			it.Steps[k].Act = ""
		}
	}
	return list
}

func timelineItems(t *testing.T, steps ...string) []items.Item {
	t.Helper()
	return decodeItems(t, `[{"kind":"work","id":"w","steps":[`+strings.Join(steps, ",")+`]}]`)
}

func TestTimelineMergesSameActs(t *testing.T) {
	ch := New()
	fail := `{"kind":"tool","id":"c1","name":"Bash","status":"failed","act":"run","icon":"terminal","title":"跑测试","hint":"go test ./...","result":"红了"}`
	ch.SetItems(timelineItems(t, readStep(1), readStep(2), readStep(3), readStep(4), readStep(5), fail))
	tt := newTester(t, ch, 900, 1200, false)
	tt.Frame()
	uitest.Click(t, tt, "调用 6 个工具 · 1 个失败")
	if !tt.HasText("读取 5 个文件") || tt.HasText("读取 f1.go") {
		t.Fatalf("相邻的读取该并成一行：%q", tt.Texts())
	}
	if !tt.HasText("跑测试") || !tt.HasText("go test ./...") || !tt.HasText("失败") {
		t.Errorf("失败的一步该单独成行，带命令和状态：%q", tt.Texts())
	}
	uitest.Click(t, tt, "读取 5 个文件")
	if !tt.HasText("f3.go") || tt.HasText("f4.go") {
		t.Errorf("点开先列前 3 项：%q", tt.Texts())
	}
	uitest.Click(t, tt, "另外 2 项")
	if !tt.HasText("f5.go") {
		t.Errorf("「另外」没列出其余项：%q", tt.Texts())
	}
	uitest.Click(t, tt, "f2.go")
	if !tt.HasText("内容 2") {
		t.Errorf("合并行里的一项点不开：%q", tt.Texts())
	}
}

func TestExpandedStepStaysOpenWhenMerged(t *testing.T) {
	ch := New()
	running := strings.Replace(readStep(2), `"status":"success"`, `"status":"running"`, 1)
	ch.SetItems(timelineItems(t, readStep(1)))
	tt := newTester(t, ch, 900, 1200, false)
	tt.Frame()
	uitest.Click(t, tt, "读取 f1.go")
	if !tt.HasText("内容 1") {
		t.Fatalf("单步点不开：%q", tt.Texts())
	}
	// 第二步仍在跑时就和第一步并组，正看着的第一步与合并行都应保持展开。
	ch.SetItems(timelineItems(t, readStep(1), running))
	tt.Frame()
	if !tt.HasText("读取 2 个文件") || !tt.HasText("内容 1") {
		t.Fatalf("看着的一步并进合并行后不该收起：%q", tt.Texts())
	}
	uitest.Click(t, tt, "f2.go")
	ch.SetItems(timelineItems(t, readStep(1), readStep(2)))
	tt.Frame()
	if !tt.HasText("读取 2 个文件") || !tt.HasText("内容 2") {
		t.Fatalf("运行中展开的子步做完后不该收起：%q", tt.Texts())
	}
	uitest.Click(t, tt, "读取 2 个文件")
	if tt.HasText("内容 2") || tt.HasText("f1.go") {
		t.Errorf("合并行收不起来：%q", tt.Texts())
	}
}
