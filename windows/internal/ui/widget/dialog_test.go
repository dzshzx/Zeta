package widget

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// 填一行字的对话框：还不能提交（ok 为假）时在框里按 Enter 不提交、不关；能提交时 Enter 提交并关上。
func TestInputDialogEnterSubmitsOnlyWhenOK(t *testing.T) {
	open, value, submitted := true, "", 0
	tt := ui.NewTester(func(ctx *ui.Context) {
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
