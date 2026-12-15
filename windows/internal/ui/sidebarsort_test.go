package ui

import (
	"cmp"
	"fmt"
	"image"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/hub"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest/tester"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func newFlatChatFixture(t *testing.T) *chatFixture {
	t.Helper()
	f := newChatFixture(t)
	if err := f.hub.Settings().SetGroupSessionsByProject(false); err != nil {
		t.Fatal(err)
	}
	tester.Refresh(f.tt)
	return f
}

func (f *chatFixture) sortSample() {
	f.devices.Push(f.id, hostlink.SessionsUpdate{Full: true, Upsert: []hostlink.Session{
		{ID: "s1", Title: "修登录页", Cwd: "/home/box/web", Updated: at(14), Created: at(1), Replied: at(14), Rank: 400},
		{ID: "s2", Title: "看看日志", Cwd: "/srv/logs", Updated: at(13), Created: at(5), Replied: at(12), Rank: 300},
		{ID: "s3", Title: "部署脚本", Cwd: "/srv/deploy", Updated: at(12), Created: at(9), Replied: at(-14), Rank: 200},
	}})
	tester.Refresh(f.tt)
}

func (f *fixture) rowBox(t *testing.T, title string) ui.Rect {
	t.Helper()
	a, ok := f.tt.AccessByRole(ui.RoleButton, title)
	if !ok {
		t.Fatalf("没有「%s」这一行：%q", title, f.tt.Texts())
	}
	return a.Bounds
}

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

func (f *fixture) drag(t *testing.T, from, to string, below bool) {
	t.Helper()
	// 在上一轮重排的位移动画结束后定位下一次按下、松开的行。
	f.tt.Advance(350 * time.Millisecond)
	a, b := f.rowBox(t, from), f.rowBox(t, to)
	x, y := a.X+a.W/2, a.Y+a.H/2
	ty := b.Y + b.H/4
	if below {
		ty = b.Y + b.H*3/4
	}
	f.tt.Press(ui.Point{X: x, Y: y}, 0)
	f.tt.MoveTo(ui.Point{X: x, Y: y + (ty-y)/3})
	f.tt.MoveTo(ui.Point{X: x, Y: ty})
	f.tt.Release(ui.Point{X: x, Y: ty})
	// 无障碍框给的是屏幕上的位置，拨动测试时钟让列表行就位后再量。
	f.tt.Advance(350 * time.Millisecond)
}

func TestUnifiedManualSortDragsAndCrossGroupPins(t *testing.T) {
	f := newFlatChatFixture(t)
	f.sortSample()
	f.tt.MoveTo(ui.Point{X: 120, Y: 500})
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

	// 拖到最上面，在第一行与下一毫秒之间取中点
	f.drag(t, "看看日志", "修登录页", false)
	if got := f.devices.TakeCallStrings("sessions."); len(got) != 1 || !strings.HasSuffix(got[0], ` sessions.order {"rank":400.5,"session":"s2"}`) {
		t.Errorf("拖到最上面：发出 %q", got)
	}

	if got := f.rowOrder(t, "修登录页", "看看日志", "部署脚本"); got != "看看日志 修登录页 部署脚本" {
		t.Fatalf("拖到首位后顺序不对：%s", got)
	}
	// 按下不动就松开：打开它，不发 sessions.order
	b := f.rowBox(t, "部署脚本")
	f.tt.Press(b.Center(), 0)
	f.tt.Release(b.Center())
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
	f.tt.Press(from.Center(), 0)
	f.tt.MoveTo(ui.Point{X: from.X + from.W/2, Y: hdr.Y + hdr.H/2})
	f.tt.Release(ui.Point{X: from.X + from.W/2, Y: hdr.Y + hdr.H/2})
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

func hasDarkHorizontalBar(img *image.RGBA, x0, x1, y0, y1 int) bool {
	b := img.Bounds()
	xs, xe := max(x0, b.Min.X), min(x1, b.Max.X)
	ys, ye := max(y0, b.Min.Y), min(y1, b.Max.Y)
	for y := ys; y < ye; y++ {
		run := 0
		for x := xs; x < xe; x++ {
			c := img.RGBAAt(x, y)
			if c.R < 80 && c.G < 80 && c.B < 80 {
				run++
				if run >= 40 {
					return true
				}
			} else {
				run = 0
			}
		}
	}
	return false
}

// 回归：拖动期间实时让位预览、浮起跟随、不画黑条插入线，取消（CancelPress/Esc）后完整还原且不提交。
func TestSidebarSortPreviewKeysFollowMoves(t *testing.T) {
	s := sidebarSort{
		sourcePinned: []hostlink.Session{{ID: "p"}},
		sourceChats:  []hostlink.Session{{ID: "a"}, {ID: "b"}, {ID: "c"}},
	}
	if !s.startActive(s.sourceChats[0], false, ui.Rect{}) {
		t.Fatal("没有开始拖动")
	}
	frame := s.previewChats
	for _, move := range []struct {
		pinned bool
		index  int
	}{{false, 2}, {true, 1}, {false, 1}} {
		if !s.moveActiveTo(move.pinned, move.index) {
			t.Fatal("预览没有移动")
		}
		for _, pinned := range []bool{true, false} {
			group, keys := s.preview(pinned)
			if len(*group) != len(*keys) {
				t.Fatal("预览行数不符")
			}
			for i, item := range *group {
				if (*keys)[i] != hub.Key(item) {
					t.Fatalf("预览第 %d 行与拖动命中位置不一致", i)
				}
			}
		}
	}
	if frame[0].ID != "a" || frame[1].ID != "b" || frame[2].ID != "c" {
		t.Fatal("拖动改写了上一帧正在使用的预览")
	}
}

func TestSidebarSortLiveReorderPreviewAndCancel(t *testing.T) {
	f := newFlatChatFixture(t)
	f.sortSample()
	f.tt.MoveTo(ui.Point{X: 400, Y: 500})
	f.tt.Frame()

	firstRow := f.rowBox(t, "修登录页")
	secondRow := f.rowBox(t, "看看日志")
	thirdRow := f.rowBox(t, "部署脚本")

	// 1. 按住「部署脚本」拖到「修登录页」下半边不松手：列表应立即让位为 修登录页 / 部署脚本 / 看看日志，且未发 RPC。
	f.tt.Press(thirdRow.Center(), 0)
	f.tt.MoveTo(ui.Point{X: thirdRow.X + thirdRow.W/2, Y: secondRow.Y + secondRow.H/4})
	f.tt.MoveTo(ui.Point{X: thirdRow.X + thirdRow.W/2, Y: firstRow.Y + firstRow.H*3/4})
	f.tt.Frame()

	if !f.app.sort.dragging() {
		t.Fatal("拖动过阈值后应处于拖拽态")
	}
	f.tt.Advance(350 * time.Millisecond)
	if got := f.rowOrder(t, "修登录页", "看看日志", "部署脚本"); got != "修登录页 部署脚本 看看日志" {
		t.Errorf("拖动中未实时让位：%s", got)
	}
	if got := f.devices.TakeCalls("sessions."); len(got) != 0 {
		t.Errorf("松手前不应提交排序：%v", got)
	}
	// 行间缝隙不再出现旧的黑色插入横线。
	gapY := int(firstRow.Y + firstRow.H)
	if hasDarkHorizontalBar(f.tt.Image(), int(firstRow.X)+4, int(firstRow.X+firstRow.W)-4, gapY-1, gapY+4) {
		t.Error("拖动中行间缝隙仍画出了旧版黑色横线")
	}

	// 2. 继续往上拖到「对话」标题行上方不松手：实时预览出现「置顶」分组，且浮起卡片留在「置顶」标题下方不遮挡。
	hdr, ok := f.tt.Find("对话")
	if !ok {
		t.Fatal("找不到「对话」标题")
	}
	f.tt.MoveTo(ui.Point{X: thirdRow.X + thirdRow.W/2, Y: hdr.Y + hdr.H/3})
	f.tt.Advance(350 * time.Millisecond)
	f.tt.Frame()
	f.see(t, "置顶")
	if pinHdr, ok := f.tt.Find("置顶"); ok {
		overlayTop := f.app.sort.listRect.Y + f.app.sort.floatingTopY()
		if overlayTop < pinHdr.Y+pinHdr.H {
			t.Errorf("浮起卡片顶边 %.1f 盖住了「置顶」标题底边 %.1f", overlayTop, pinHdr.Y+pinHdr.H)
		}
	}

	// 3. 取消按下（或按 Esc）：立刻还原为原顺序与无置顶状态，且不发任何 RPC。
	f.tt.CancelPress()
	f.tt.Advance(350 * time.Millisecond)
	if f.app.sort.dragging() {
		t.Error("取消按下后应退出拖拽态")
	}
	f.notSee(t, "置顶")
	if got := f.rowOrder(t, "修登录页", "看看日志", "部署脚本"); got != "修登录页 看看日志 部署脚本" {
		t.Errorf("取消拖动后顺序未还原：%s", got)
	}
	if got := f.devices.TakeCalls("sessions."); len(got) != 0 {
		t.Errorf("取消拖动不应发出 RPC：%v", got)
	}
}

// 回归：拖动时鼠标移到侧栏外或落在两行缝隙之间，依然按连续纵坐标精准定位；拖回原位松手不误打开会话。
func TestSidebarSortGapOffAxisAndNoClickAfterDrag(t *testing.T) {
	f := newFlatChatFixture(t)
	f.sortSample()
	f.tt.Frame()

	firstRow := f.rowBox(t, "修登录页")
	secondRow := f.rowBox(t, "看看日志")
	thirdRow := f.rowBox(t, "部署脚本")

	// 鼠标横坐标偏到侧栏外的聊天区（x=450），纵坐标落在第一行与第二行之间的缝隙中点。
	gapMidY := (firstRow.Y + firstRow.H + secondRow.Y) / 2
	f.tt.Press(thirdRow.Center(), 0)
	f.tt.MoveTo(ui.Point{X: 450, Y: secondRow.Y + secondRow.H/2})
	f.tt.MoveTo(ui.Point{X: 450, Y: gapMidY})
	f.tt.Release(ui.Point{X: 450, Y: gapMidY})
	f.tt.Frame()

	if got := f.devices.TakeCallStrings("sessions."); len(got) != 1 || !strings.HasSuffix(got[0], ` sessions.order {"rank":350,"session":"s3"}`) {
		t.Fatalf("越界横坐标 + 缝隙落点提交异常：%q", got)
	}

	// 拖出阈值后再拖回原位松手：既不发排序也不误单击打开会话。
	r := f.rowBox(t, "看看日志")
	cx, cy := r.X+r.W/2, r.Y+r.H/2
	f.tt.Press(ui.Point{X: cx, Y: cy}, 0)
	f.tt.MoveTo(ui.Point{X: cx, Y: cy - 12})
	f.tt.MoveTo(ui.Point{X: cx, Y: cy})
	f.tt.Release(ui.Point{X: cx, Y: cy})
	f.tt.Frame()
	if got := f.devices.TakeCalls("sessions."); len(got) != 0 {
		t.Errorf("拖回原位松手不应提交排序：%v", got)
	}
	if c := f.hub.Conv(f.hub.ForegroundID()); c != nil && c.Session.ID == "s2" {
		t.Errorf("拖动后松手误触发了单击打开会话：%v", c.Session.ID)
	}
}

// 回归：长列表拖动到边缘后指针保持静止时，仍应随时间推进持续自动滚动（不被 layoutList 覆写停滞）。
func TestSidebarSortEdgeAutoScroll(t *testing.T) {
	f := newFlatChatFixture(t)
	var list []hostlink.Session
	for i := range 30 {
		id := fmt.Sprintf("s%02d", i)
		list = append(list, hostlink.Session{
			ID:      id,
			File:    "/home/box/.claude/projects/-w/" + id + ".jsonl",
			Title:   fmt.Sprintf("长会话 %02d", i),
			Cwd:     "/srv/work",
			Updated: at(14) - int64(i)*60_000,
			Rank:    float64((30 - i) * 100),
		})
	}
	f.devices.Push(f.id, hostlink.SessionsUpdate{Full: true, Upsert: list})
	tester.Refresh(f.tt)
	f.tt.Frame()

	first := f.rowBox(t, "长会话 00")
	listBottom := f.app.sort.listRect.Y + f.app.sort.listRect.H
	if listBottom <= first.Y+first.H {
		t.Fatalf("列表高度异常：%v", f.app.sort.listRect)
	}
	f.tt.Press(first.Center(), 0)
	f.tt.MoveTo(ui.Point{X: first.X + first.W/2, Y: first.Y + first.H/2 + 16})
	f.tt.MoveTo(ui.Point{X: first.X + first.W/2, Y: listBottom - 10})
	f.tt.Frame()
	yAfterMove := f.app.sort.scroll.Y()
	for range 6 {
		f.tt.Advance(20 * time.Millisecond)
		f.tt.Frame()
	}
	if f.app.sort.scroll.Y() <= yAfterMove+10 {
		t.Fatalf("指针静止在底边缘时未持续自动滚动（move后=%.2f, 推进6帧后=%.2f, maxY=%.2f）",
			yAfterMove, f.app.sort.scroll.Y(), f.app.sort.scroll.MaxY())
	}
	f.tt.Release(ui.Point{X: first.X + first.W/2, Y: listBottom - 10})
	f.tt.Frame()
	if got := f.devices.TakeCallStrings("sessions."); len(got) == 0 {
		t.Error("边缘滚动后松手未提交重排")
	}
}

// 回归：按 Esc 取消拖动后，未松开左键继续移动不会重新起拖，松手时也不误打开会话，随后再次单击正常打开。
func TestSidebarSortEscapeBlocksReDragAndClick(t *testing.T) {
	f := newFlatChatFixture(t)
	f.sortSample()
	f.tt.Frame()

	firstRow := f.rowBox(t, "修登录页")
	thirdRow := f.rowBox(t, "部署脚本")
	cx, cy := thirdRow.X+thirdRow.W/2, thirdRow.Y+thirdRow.H/2

	f.tt.Press(ui.Point{X: cx, Y: cy}, 0)
	f.tt.MoveTo(ui.Point{X: cx, Y: firstRow.Y + firstRow.H*3/4})
	f.tt.Frame()
	if !f.app.sort.dragging() {
		t.Fatal("应已进入拖拽态")
	}

	// 按 Esc 取消拖拽：立即退出并还原顺序。
	f.tt.Key(0, ui.KeyEscape)
	f.tt.Frame()
	if f.app.sort.dragging() {
		t.Fatal("按 Esc 后应立即退出拖拽态")
	}
	if got := f.rowOrder(t, "修登录页", "看看日志", "部署脚本"); got != "修登录页 看看日志 部署脚本" {
		t.Errorf("按 Esc 后顺序未还原：%s", got)
	}

	// 未松开左键继续移动，不应重新起拖。
	f.tt.MoveTo(ui.Point{X: cx, Y: cy - 20})
	f.tt.MoveTo(ui.Point{X: cx, Y: cy})
	f.tt.Frame()
	if f.app.sort.dragging() {
		t.Fatal("按 Esc 后未松开左键继续移动不应重新起拖")
	}

	// 在原行内松开左键，不应提交排序也不应误单击打开会话。
	f.tt.Release(ui.Point{X: cx, Y: cy})
	f.tt.Frame()
	if got := f.devices.TakeCalls("sessions."); len(got) != 0 {
		t.Errorf("按 Esc 取消后松手不应发出 RPC：%v", got)
	}
	if c := f.hub.Conv(f.hub.ForegroundID()); c != nil && c.Session.ID == "s3" {
		t.Errorf("按 Esc 取消后松手误触发了单击打开会话：%v", c.Session.ID)
	}

	// 再次正常单击该行，应可正常打开会话。
	f.tt.Press(ui.Point{X: cx, Y: cy}, 0)
	f.tt.Release(ui.Point{X: cx, Y: cy})
	f.tt.Frame()
	if c := f.hub.Conv(f.hub.ForegroundID()); c == nil || c.Session.ID != "s3" {
		t.Errorf("按 Esc 取消流程结束后再单击未打开会话：%+v", c)
	}
}

// 回归：拖回原位并在行外停顿松手，被拖行立刻恢复可见，不卡在 Opacity(0) 透明隐身。
func TestSidebarSortOffRowReleaseRestoresVisibility(t *testing.T) {
	f := newFlatChatFixture(t)
	f.sortSample()
	f.tt.Frame()

	r := f.rowBox(t, "看看日志")
	cx, cy := r.X+r.W/2, r.Y+r.H/2
	f.tt.Press(ui.Point{X: cx, Y: cy}, 0)
	f.tt.MoveTo(ui.Point{X: 450, Y: cy - 20})
	f.tt.MoveTo(ui.Point{X: 450, Y: cy})
	f.tt.Frame()
	// 停顿一帧后在行外松手（dragX=0, dragY=0 且不在原行边界内）。
	f.tt.Release(ui.Point{X: 450, Y: cy})
	if ink := f.darkestInk(t, "看看日志"); ink >= 180 {
		t.Errorf("拖回原位在行外松手后，原行未恢复可见（最深像素亮度=%d，期望 <180）", ink)
	}
}

// 回归：仅有 1 条置顶会话时向下拖过「对话」标题，能稳稳取消置顶并落到普通对话第 0 位，不跳过首位。
func TestSidebarSortSinglePinnedUnpinLandsAtTop(t *testing.T) {
	f := newFlatChatFixture(t)
	f.devices.Push(f.id, hostlink.SessionsUpdate{Full: true, Upsert: []hostlink.Session{
		{ID: "p1", Title: "重点对话", Cwd: "/srv/p1", Updated: at(14), Rank: 500, Pinned: true},
		{ID: "c1", Title: "普通第一", Cwd: "/srv/c1", Updated: at(13), Rank: 400},
		{ID: "c2", Title: "普通第二", Cwd: "/srv/c2", Updated: at(12), Rank: 300},
	}})
	tester.Refresh(f.tt)
	f.tt.Frame()

	pinRow := f.rowBox(t, "重点对话")
	hdr, ok := f.tt.Find("对话")
	if !ok {
		t.Fatal("找不到「对话」标题")
	}
	cx := pinRow.X + pinRow.W/2
	f.tt.Press(ui.Point{X: cx, Y: pinRow.Y + pinRow.H/2}, 0)
	f.tt.MoveTo(ui.Point{X: cx, Y: hdr.Y + hdr.H/2})
	f.tt.MoveTo(ui.Point{X: cx, Y: hdr.Y + hdr.H/2 + 4})
	f.tt.Release(ui.Point{X: cx, Y: hdr.Y + hdr.H/2 + 4})
	f.tt.Frame()

	if got := f.rowOrder(t, "重点对话", "普通第一", "普通第二"); got != "重点对话 普通第一 普通第二" {
		t.Errorf("单置顶取消置顶未落在普通对话首位：%s", got)
	}
	f.notSee(t, "置顶")
}

// 回归：存在顶部 Problem 横幅且列表向下滚出横幅后，拖动会话依然按缓存的横幅高度精准定位。
func TestSidebarSortScrolledPastProblemBanner(t *testing.T) {
	f := newFlatChatFixture(t)
	f.devices.Fail(f.id, "连接暂时中断")
	var list []hostlink.Session
	for i := range 25 {
		id := fmt.Sprintf("s%02d", i)
		list = append(list, hostlink.Session{
			ID:      id,
			File:    "/home/box/.claude/projects/-w/" + id + ".jsonl",
			Title:   fmt.Sprintf("横幅会话 %02d", i),
			Cwd:     "/srv/work",
			Updated: at(14) - int64(i)*60_000,
			Rank:    float64((25 - i) * 100),
		})
	}
	f.devices.Push(f.id, hostlink.SessionsUpdate{Full: true, Upsert: list})
	tester.Refresh(f.tt)
	f.tt.Frame()

	// 向下滚动超过 6 行，使顶部 Problem 横幅彻底滚出虚拟列表视口与 overscan。
	f.app.sideList.ScrollTo(10, style.Start)
	f.tt.Frame()
	f.tt.Frame()
	if f.tt.HasText("连接暂时中断") {
		t.Fatal("测试前置失败：Problem 横幅仍在视口内")
	}

	f.drag(t, "横幅会话 12", "横幅会话 10", true)
	if got := f.rowOrder(t, "横幅会话 10", "横幅会话 12", "横幅会话 11"); got != "横幅会话 10 横幅会话 12 横幅会话 11" {
		t.Errorf("横幅滚出视口后拖动落点错位：%s", got)
	}
}
