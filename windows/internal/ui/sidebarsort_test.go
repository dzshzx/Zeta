package ui

import (
	"cmp"
	"image"
	"math"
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

// darkBarBounds 在 img 的 [y0, y1) 与 [0, maxX) 范围内找浅底上的深色插入横线像素包围盒。
func darkBarBounds(img *image.RGBA, maxX, y0, y1 int) (rect image.Rectangle, ok bool) {
	b := img.Bounds()
	xMax := min(maxX, b.Max.X)
	yStart, yEnd := max(y0, b.Min.Y), min(y1, b.Max.Y)
	for y := yStart; y < yEnd; y++ {
		for x := b.Min.X; x < xMax; x++ {
			c := img.RGBAAt(x, y)
			// 浅色主题下侧栏底色极亮，插入横线为正文深色（R/G/B 均低于 100）。
			if c.R < 100 && c.G < 100 && c.B < 100 {
				if !ok {
					rect = image.Rect(x, y, x+1, y+1)
					ok = true
				} else {
					rect = rect.Union(image.Rect(x, y, x+1, y+1))
				}
			}
		}
	}
	return rect, ok
}

// 几何回归：无置顶会话时拖到「对话」首项标题行上沿，横线贴 Top(0) 完整渲染（不被滚动视口裁切），
// 且水平起止范围与 sessionRow 拖拽横线完全一致（均为 [14, W-14]）。
func TestSidebarSortDropLineGeometry(t *testing.T) {
	f := newChatFixture(t)
	f.sortSample()
	f.tt.Move(400, 500)
	f.tt.Frame()

	hdr, ok := f.tt.Find("对话")
	if !ok {
		t.Fatal("找不到「对话」标题")
	}
	firstRow := f.rowBox(t, "修登录页")
	secondRow := f.rowBox(t, "看看日志")
	thirdRow := f.rowBox(t, "部署脚本")
	// 侧栏宽度由会话行 Margin(0.5, 10) 反推：row.X == 10, sidebarW == row.X + row.W + 10。
	sidebarW := int(math.Round(float64(firstRow.X + firstRow.W + 10)))

	// 1. 拖到无置顶时的首项「对话」标题行上沿，按住不放截帧检查横线像素。
	f.tt.Press(firstRow.X+firstRow.W/2, firstRow.Y+firstRow.H/2)
	f.tt.Move(firstRow.X+firstRow.W/2, firstRow.Y+firstRow.H/2-12)
	f.tt.Move(firstRow.X+firstRow.W/2, hdr.Y+hdr.H/2)
	f.tt.Frame()

	// 标题行顶部有 6 DIP 内边距，横线画在 Top(0) 处（hdr.Y - 6 附近），扫描 [hdr.Y-8, hdr.Y-1)。
	hdrLine, found := darkBarBounds(f.tt.Image(), sidebarW, int(hdr.Y)-8, int(hdr.Y)-1)
	if !found {
		t.Fatalf("拖到「对话」标题行时未绘制上沿插入横线（hdr=%v）", hdr)
	}
	if hdrLine.Dy() < 2 {
		t.Errorf("首项标题行上沿横线被裁切：高度 = %dpx，期望 2px（rect=%v）", hdrLine.Dy(), hdrLine)
	}
	f.tt.CancelPress()
	f.tt.Frame()

	// 2. 拖到「看看日志」上半边，取得 sessionRow 插入横线的水平范围作对照。
	f.tt.Press(thirdRow.X+thirdRow.W/2, thirdRow.Y+thirdRow.H/2)
	f.tt.Move(thirdRow.X+thirdRow.W/2, thirdRow.Y+thirdRow.H/2-12)
	f.tt.Move(secondRow.X+secondRow.W/2, secondRow.Y+secondRow.H/4)
	f.tt.Frame()

	rowLine, found := darkBarBounds(f.tt.Image(), sidebarW, int(secondRow.Y)-4, int(secondRow.Y)+2)
	if !found {
		t.Fatalf("拖到会话行上沿时未绘制插入横线（row=%v）", secondRow)
	}
	f.tt.CancelPress()

	if math.Abs(float64(hdrLine.Min.X-rowLine.Min.X)) > 1 || math.Abs(float64(hdrLine.Max.X-rowLine.Max.X)) > 1 {
		t.Errorf("标题行横线水平范围 [%d, %d) 与会话行横线 [%d, %d) 不一致",
			hdrLine.Min.X, hdrLine.Max.X, rowLine.Min.X, rowLine.Max.X)
	}
	if math.Abs(float64(hdrLine.Min.X-14)) > 1 || math.Abs(float64(hdrLine.Max.X-(sidebarW-14))) > 1 {
		t.Errorf("标题行横线水平范围 = [%d, %d)，期望 [14, %d)", hdrLine.Min.X, hdrLine.Max.X, sidebarW-14)
	}
}
