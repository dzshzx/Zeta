package widget

import (
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/windows/internal/ui/uitest/tester"
	"github.com/dzshzx/Zeta/windows/internal/ui/viewstate"
	"github.com/egoist/mygo/ui"
)

func TestAlertEnterClicksTheFocusedAction(t *testing.T) {
	for _, c := range []struct {
		name    string
		actions []Action
		want    int
	}{
		{"危险操作", []Action{{Label: "取消", Style: Plain}, {Label: "删除", Style: Destructive}}, 1},
		{"推荐的优先", []Action{{Label: "保存", Style: Recommend}, {Label: "取消", Style: Plain}, {Label: "删除", Style: Destructive}}, 0},
		{"两个危险操作取第一个", []Action{{Label: "取消", Style: Plain}, {Label: "删除", Style: Destructive}, {Label: "全部删除", Style: Destructive}}, 1},
	} {
		t.Run(c.name, func(t *testing.T) {
			open, chosen := true, -1
			for i := range c.actions {
				c.actions[i].Run = func() { chosen = i }
			}
			tt := tester.New(t, func() { Alert(&open, "确认", "", c.actions...) }, 800, 600)
			tt.Frame()
			tt.Key(0, ui.KeyEnter)
			tt.Frame()
			if chosen != c.want || open {
				t.Errorf("按 Enter 点了第 %d 个（要第 %d 个），还开着 %v", chosen, c.want, open)
			}
		})
	}
}

func TestInputDialogEnterSubmitsOnlyWhenOK(t *testing.T) {
	open, value, submitted := true, "", 0
	tt := tester.New(t, func() {
		InputDialog(&open, "改名", "", &value, "名字", "确定", func() bool { return value != "" }, func() { submitted++ })
	}, 800, 600)
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if submitted != 0 || !open {
		t.Fatalf("空着按 Enter：提交了 %d 次，开着 %v", submitted, open)
	}
	tt.Type("新名字")
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if submitted != 1 || open || value != "新名字" {
		t.Errorf("填好按 Enter：提交了 %d 次，开着 %v，值 %q", submitted, open, value)
	}
}

func TestAlertLongMessageKeepsButtonsVisible(t *testing.T) {
	open, chosen := true, -1
	longMsg := strings.Repeat("这是一段用于验证弹窗内容滚动的长说明文本。\n", 80)
	tt := tester.New(t, func() {
		Alert(&open, "长内容提示", longMsg, Action{Label: "取消"}, Action{Label: "确定", Style: Recommend, Run: func() { chosen = 1 }})
	}, 600, 400)
	tt.Frame()
	r, ok := tt.Find("确定")
	if !ok {
		t.Fatalf("未找到底部按钮「确定」：%q", tt.Texts())
	}
	if r.H <= 0 || r.Y+r.H > 400 {
		t.Fatalf("按钮「确定」超出可视区：rect=%+v", r)
	}
	tt.ClickAt(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
	tt.Frame()
	if chosen != 1 || open {
		t.Errorf("点击「确定」后 chosen=%d open=%v，应为 1 / false", chosen, open)
	}
}

func TestAlertDismissesAndReopensFromModel(t *testing.T) {
	open := false
	var dismissed, confirmed int
	tt := tester.New(t, func() {
		ui.Button("打开").OnClick(viewstate.Action(func() { open = true }))
		AlertWithDismiss(&open, "确认", "", func() { dismissed++ }, Action{
			Label: "确定", Style: Recommend, Run: func() { confirmed++ },
		})
	}, 600, 400)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	click("打开")
	tt.Key(0, ui.KeyEscape)
	if open || dismissed != 1 || confirmed != 0 {
		t.Fatalf("Esc 后还有偏差：open=%v dismissed=%d confirmed=%d", open, dismissed, confirmed)
	}
	click("打开")
	click("确定")
	if open || dismissed != 1 || confirmed != 1 {
		t.Fatalf("再打开并确定后还有偏差：open=%v dismissed=%d confirmed=%d", open, dismissed, confirmed)
	}
}
