package widget

import (
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/windows/internal/ui/uitest/tester"
	"github.com/egoist/mygo/ui"
)

// 对话框开着时按 Enter 点的是带焦点的那个按钮：有推荐的就是推荐的，没有就是第一个危险操作的；点了以后关上。
func TestAlertEnterClicksTheFocusedAction(t *testing.T) {
	for _, c := range []struct {
		name    string
		actions []Action
		want    int
	}{
		{"危险操作", []Action{{"取消", Plain}, {"删除", Destructive}}, 1},
		{"推荐的优先", []Action{{"保存", Recommend}, {"取消", Plain}, {"删除", Destructive}}, 0},
		{"两个危险操作取第一个", []Action{{"取消", Plain}, {"删除", Destructive}, {"全部删除", Destructive}}, 1},
	} {
		t.Run(c.name, func(t *testing.T) {
			open, chosen := true, -1
			tt := tester.New(func(ctx *ui.Context) {
				if i := Alert(ctx, &open, "确认", "", c.actions...); i >= 0 {
					chosen = i
				}
			}, 800, 600)
			tt.Frame()
			tt.Key(0, ui.KeyEnter)
			tt.Frame()
			if chosen != c.want || open {
				t.Errorf("按 Enter 点了第 %d 个（要第 %d 个），还开着 %v", chosen, c.want, open)
			}
		})
	}
}

// 填一行字的对话框：还不能提交（ok 为假）时在框里按 Enter 不提交、不关；能提交时 Enter 提交并关上。
func TestInputDialogEnterSubmitsOnlyWhenOK(t *testing.T) {
	open, value, submitted := true, "", 0
	tt := tester.New(func(ctx *ui.Context) {
		if InputDialog(ctx, &open, "改名", "", &value, "名字", "确定", value != "") {
			submitted++
		}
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

// 很长的说明在内容区内滚动，底部操作按钮仍保持在可视区域内并可点击。
func TestAlertLongMessageKeepsButtonsVisible(t *testing.T) {
	open, chosen := true, -1
	longMsg := strings.Repeat("这是一段用于验证弹窗内容滚动的长说明文本。\n", 80)
	tt := tester.New(func(ctx *ui.Context) {
		if i := Alert(ctx, &open, "长内容提示", longMsg, Action{"取消", Plain}, Action{"确定", Recommend}); i >= 0 {
			chosen = i
		}
	}, 600, 400)
	tt.Frame()
	r, ok := tt.Find("确定")
	if !ok {
		t.Fatalf("未找到底部按钮「确定」：%q", tt.Texts())
	}
	if r.H <= 0 || r.Y+r.H > 400 {
		t.Fatalf("按钮「确定」超出可视区：rect=%+v", r)
	}
	tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
	tt.Frame()
	if chosen != 1 || open {
		t.Errorf("点击「确定」后 chosen=%d open=%v，应为 1 / false", chosen, open)
	}
}
