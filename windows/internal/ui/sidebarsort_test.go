package ui

import (
	"cmp"
	"slices"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/egoist/mygo/ui"
)

// sortSample 推一份按 Rank 排好的会话列表：s1 > s2 > s3。
func (f *chatFixture) sortSample() {
	f.devices.Push(f.id, hostlink.SessionsUpdate{Full: true, Upsert: []hostlink.Session{
		{ID: "s1", Title: "修登录页", Cwd: "/home/box/web", Updated: at(14), Created: at(1), Replied: at(14), Rank: 400},
		{ID: "s2", Title: "看看日志", Cwd: "/srv/logs", Updated: at(13), Created: at(5), Replied: at(12), Rank: 300},
		{ID: "s3", Title: "部署脚本", Cwd: "/srv/deploy", Updated: at(12), Created: at(9), Replied: at(-14), Rank: 200},
	}})
	f.tt.Frame()
}

// rowBox 是标题为 title 的会话行在窗口里的框。
func (f *fixture) rowBox(t *testing.T, title string) ui.Rect {
	t.Helper()
	a, ok := f.tt.AccessByRole(ui.RoleButton, title)
	if !ok {
		t.Fatalf("没有「%s」这一行：%q", title, f.tt.Texts())
	}
	return a.Bounds
}

// rowOrder 是侧栏里 titles 这几行从上到下的先后。
func (f *fixture) rowOrder(t *testing.T, titles ...string) string {
	t.Helper()
	y := map[string]float32{}
	for _, title := range titles {
		y[title] = f.rowBox(t, title).Y
	}
	sorted := slices.Clone(titles)
	slices.SortFunc(sorted, func(a, b string) int { return cmp.Compare(y[a], y[b]) })
	return strings.Join(sorted, " ")
}

// drag 按住标题为 from 的那一行，拖到 to 那一行的上半（below 为假）或下半松开。
func (f *fixture) drag(t *testing.T, from, to string, below bool) {
	t.Helper()
	a, b := f.rowBox(t, from), f.rowBox(t, to)
	x, y := a.X+a.W/2, a.Y+a.H/2
	ty := b.Y + b.H/4
	if below {
		ty = b.Y + b.H*3/4
	}
	f.tt.Press(x, y)
	f.tt.Move(x, y+(ty-y)/3)
	f.tt.Move(x, ty)
	f.tt.Release(x, ty)
	f.tt.Frame()
}

// 侧栏固定使用全局手动排序：不显示排序菜单按钮，只分「置顶 / 对话」两组，常态直接拖拽改位置、跨组拖进或拖出置顶，多选时禁用拖拽。
func TestUnifiedManualSortDragsAndCrossGroupPins(t *testing.T) {
	f := newChatFixture(t)
	f.sortSample()
	f.tt.Move(120, 500)
	f.tt.Frame()
	if _, ok := f.tt.AccessByRole(ui.RoleMenuButton, "排序"); ok {
		t.Error("不再应有排序菜单按钮")
	}
	f.see(t, "对话")
	f.notSee(t, "今天", "更早")
	if got := f.rowOrder(t, "修登录页", "看看日志", "部署脚本"); got != "修登录页 看看日志 部署脚本" {
		t.Errorf("初始顺序：%s", got)
	}

	// 同组内拖到两行中间：取中点
	f.drag(t, "部署脚本", "修登录页", true)
	if got := f.devices.TakeCallStrings("sessions."); len(got) != 1 || !strings.HasSuffix(got[0], ` sessions.order {"rank":350,"session":"s3"}`) {
		t.Fatalf("发出 %q", got)
	}
	if got := f.rowOrder(t, "修登录页", "看看日志", "部署脚本"); got != "修登录页 部署脚本 看看日志" {
		t.Errorf("拖完：%s", got)
	}

	// 拖到最上面：比第一行大 1000
	f.drag(t, "看看日志", "修登录页", false)
	if got := f.devices.TakeCallStrings("sessions."); len(got) != 1 || !strings.HasSuffix(got[0], ` sessions.order {"rank":1400,"session":"s2"}`) {
		t.Errorf("拖到最上面：发出 %q", got)
	}

	// 按下不动就松开：打开它，不发 sessions.order
	b := f.rowBox(t, "部署脚本")
	f.tt.Press(b.X+b.W/2, b.Y+b.H/2)
	f.tt.Release(b.X+b.W/2, b.Y+b.H/2)
	f.tt.Frame()
	if c := f.hub.Conv(f.hub.ForegroundID()); c == nil || c.Session.ID != "s3" {
		t.Errorf("单击没打开：%+v", c)
	}
	if got := f.devices.TakeCalls("sessions."); len(got) != 0 {
		t.Errorf("单击发出 %q", got)
	}

	// 无置顶会话时，把普通会话拖到「对话」标题行上直接置顶
	hdr, ok := f.tt.Find("对话")
	if !ok {
		t.Fatal("找不到「对话」标题")
	}
	from := f.rowBox(t, "修登录页")
	f.tt.Press(from.X+from.W/2, from.Y+from.H/2)
	f.tt.Move(from.X+from.W/2, hdr.Y+hdr.H/2)
	f.tt.Release(from.X+from.W/2, hdr.Y+hdr.H/2)
	f.tt.Frame()
	if calls := f.devices.TakeCallStrings("sessions."); len(calls) != 1 || !strings.Contains(calls[0], `sessions.pin {"pinned":true,"session":"s1"}`) {
		t.Fatalf("拖到标题置顶发出 %q", calls)
	}
	f.see(t, "置顶")

	// 已有置顶时，跨组把普通对话拖进置顶行下方：一并置顶并排在其下方
	f.drag(t, "看看日志", "修登录页", true)
	if calls := f.devices.TakeCallStrings("sessions."); len(calls) != 2 ||
		!strings.Contains(calls[0], `sessions.pin {"pinned":true,"session":"s2"}`) ||
		!strings.Contains(calls[1], `sessions.order `) {
		t.Fatalf("跨组拖进置顶发出 %q", calls)
	}

	// 跨组把置顶对话拖回对话行上方：取消置顶并排到对话行上方
	f.drag(t, "修登录页", "部署脚本", false)
	if calls := f.devices.TakeCallStrings("sessions."); len(calls) != 2 ||
		!strings.Contains(calls[0], `sessions.pin {"pinned":false,"session":"s1"}`) ||
		!strings.Contains(calls[1], `sessions.order `) {
		t.Fatalf("跨组取消置顶发出 %q", calls)
	}

	// 多选时拖不动
	f.ctrlClick(t, "修登录页")
	if len(f.app.ops.selected) == 0 {
		t.Fatalf("多选未生效：%v", f.app.ops.selected)
	}
	f.drag(t, "修登录页", "部署脚本", true)
	if got := f.devices.TakeCalls("sessions."); len(got) != 0 {
		t.Errorf("多选时：发出 %q", got)
	}
}
