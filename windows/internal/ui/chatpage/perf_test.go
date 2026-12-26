package chatpage

import (
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/tasks"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest/tester"
	"github.com/dzshzx/Zeta/windows/internal/ui/viewstate"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
)

func TestTaskListLocalClockDoesNotRefreshViewstate(t *testing.T) {
	cur := time.UnixMilli(100_000)
	a := &Page{now: func() time.Time { return cur }}
	p := &chatPane{}
	list := []tasks.Task{
		{ID: "t1", Kind: tasks.KindCommand, Description: "运行长命令", State: tasks.StateRunning, StartedAt: 88_000},
	}

	var readRev func() uint64
	tt := tester.New(t, func() {
		viewstate.Mount(func() {
			readRev = viewstate.Changes()
			widget.Group("tasks", "", func(l *widget.List) {
				a.taskRows(l, p, list)
			})
		})
	}, 600, 400)
	tt.Frame()
	if !tt.HasText("12 秒") {
		t.Fatalf("初始应显示 12 秒，实际文字：%q", tt.Texts())
	}

	before := readRev()
	cur = cur.Add(2 * time.Second)
	tt.Advance(2 * time.Second)
	if !tt.HasText("14 秒") {
		t.Fatalf("推进 2 秒后应更新为 14 秒，实际文字：%q", tt.Texts())
	}
	if after := readRev(); after != before {
		t.Fatalf("运行中任务列表的局部时钟不应触发全局 viewstate.Refresh：before=%d after=%d", before, after)
	}
}

func TestInspectorTaskLocalClockDoesNotRefreshViewstate(t *testing.T) {
	cur := time.UnixMilli(100_000)
	a := &Page{now: func() time.Time { return cur }}
	p := &chatPane{}
	task := tasks.Task{ID: "t1", Kind: tasks.KindCommand, Description: "后台构建", State: tasks.StateRunning, StartedAt: 95_000}

	var readRev func() uint64
	tt := tester.New(t, func() {
		viewstate.Mount(func() {
			readRev = viewstate.Changes()
			a.inspectorTaskItem(p, task)
		})
	}, 600, 400)
	tt.Frame()
	if !tt.HasText("5 秒") {
		t.Fatalf("初始应显示 5 秒，实际文字：%q", tt.Texts())
	}

	before := readRev()
	cur = cur.Add(2 * time.Second)
	tt.Advance(2 * time.Second)
	if !tt.HasText("7 秒") {
		t.Fatalf("推进 2 秒后应更新为 7 秒，实际文字：%q", tt.Texts())
	}
	if after := readRev(); after != before {
		t.Fatalf("右侧栏运行任务的局部时钟不应触发全局 viewstate.Refresh：before=%d after=%d", before, after)
	}
}

func TestCSVTablePreCleansOneLineAndHandlesRaggedHeader(t *testing.T) {
	tbl := parseCSVTable("data.csv", "\"col\r\none\"\na,b,c\n\"line1\nline2\",d,e")
	if tbl == nil {
		t.Fatal("期望成功解析 CSV")
	}
	if tbl.headers[0] != "col one" || tbl.headers[2] != "" {
		t.Fatalf("表头应预先清洗换行且容忍短表头：%#v", tbl.headers)
	}
	if tbl.rows[1].cells[0] != "line1 line2" {
		t.Fatalf("单元格应预先清洗换行：%#v", tbl.rows[1].cells)
	}
}
