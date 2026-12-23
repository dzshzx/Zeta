package ui

import (
	"encoding/json"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/hub"
	"github.com/dzshzx/Zeta/hub/hubtest"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest/tester"
	"github.com/egoist/mygo/ui"
)

func TestSidebarSearch(t *testing.T) {
	f := newChatFixture(t)
	f.devices.Push(f.id, hostlink.SessionsUpdate{Upsert: []hostlink.Session{
		{ID: "s2", File: "/home/box/.gemini/antigravity-cli/brain/s2.jsonl", Title: "看看日志", Cwd: "/srv/logs", Updated: at(10)},
		{ID: "s3", File: "/home/box/.gemini/antigravity-cli/brain/s3.jsonl", Title: "部署脚本", Cwd: "/srv/deploy", Updated: at(5), Archived: true},
	}})
	f.devices.Handle("sessions.search", func(l *hubtest.ChatLink, c hubtest.Call) (json.RawMessage, error) {
		if strings.Contains(strings.ToLower("…部署前先跑登录的测试…"), strings.ToLower(c.Str("query"))) {
			l.PushMatch(c.Params["search"], "s3", "…部署前先跑登录的测试…")
			return json.RawMessage(`{"scanned":1,"total":1,"matched":1,"complete":true}`), nil
		}
		return json.RawMessage(`{"scanned":1,"total":1,"matched":0,"complete":true}`), nil
	})
	f.app.query = "登录"
	tester.Refresh(f.tt)
	f.tt.Frame()
	f.see(t, "搜索结果", "修登录页", "部署脚本", "…部署前先跑登录的测试…")
	f.notSee(t, "看看日志")
	if _, ok := f.tt.Find("对话"); ok {
		t.Errorf("搜索结果下不应显示「对话」分组标题：%q", f.tt.Texts())
	}
	if got := f.devices.TakeCalls("sessions.search"); len(got) != 1 || got[0].Host != f.id || got[0].Str("query") != "登录" {
		t.Errorf("searched %v", got)
	}
	f.app.query = "没有这个词"
	tester.Refresh(f.tt)
	f.tt.Frame()
	f.see(t, "没有匹配的对话")
	f.clickButton(t, "清除", 0)
	f.tt.Frame()
	f.rowBox(t, "对话")
	f.see(t, "看看日志")
	f.notSee(t, "搜索结果")
	// 点开一个结果：搜索框清空
	f.app.query = "日志"
	tester.Refresh(f.tt)
	f.tt.Frame()
	f.click(t, "看看日志")
	f.tt.Frame()
	if f.app.query != "" || f.hub.Searching() {
		t.Errorf("query after opening %q", f.app.query)
	}
}

func TestCurrentSessionCard(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.notSee(t, "回答中")
	f.push(`"session":"s9","title":"改 README","busy":true`)
	f.tt.Frame()
	if _, ok := f.tt.AccessByRole(ui.RoleButton, "改 README"); !ok {
		t.Fatalf("current session not listed: %q", f.tt.Texts())
	}
	f.see(t, "回答中")
	f.push(`"prompts":[{"kind":"permission","request_id":"p1","tool_name":"Bash","input":{"command":"ls"},"notice":""}]`)
	f.see(t, "等你确认")
	f.notSee(t, "回答中")
	// 别的会话由核心报：s1 在别处等确认
	f.devices.PushActivity(f.id, map[string]hostlink.Activity{"s1": {State: "waiting"}, "s9": {State: "answering"}})
	tester.Refresh(f.tt)
	f.see(t, "等你确认")
}

func (f *chatFixture) listSample() {
	f.devices.Push(f.id, hostlink.SessionsUpdate{Full: true, Upsert: []hostlink.Session{
		{ID: "s1", File: "/home/box/.gemini/antigravity-cli/brain/s1.jsonl", Title: "改 README 的构建命令", Cwd: "/home/box/project", Updated: at(14)},
		{ID: "s2", File: "/home/box/.gemini/antigravity-cli/brain/s2.jsonl", Title: "修登录页", Cwd: "/home/box/web", Updated: at(13)},
		{ID: "s3", File: "/home/box/.gemini/antigravity-cli/brain/s3.jsonl", Title: "看看日志", Cwd: "/srv/logs", Updated: at(14) - 3*86400*1000},
	}})
	tester.Refresh(f.tt)
}

func TestEndedSessionsKeepTitleInk(t *testing.T) {
	f := newChatFixture(t)
	f.devices.Push(f.id, hostlink.SessionsUpdate{Upsert: []hostlink.Session{
		{ID: "s2", File: "/home/box/.gemini/antigravity-cli/brain/s2.jsonl", Title: "跑完的对话", Cwd: "/srv/done", Updated: at(12), Ended: true},
		{ID: "s3", File: "/home/box/.gemini/antigravity-cli/brain/s3.jsonl", Title: "还开着的对话", Cwd: "/srv/live", Updated: at(11)},
	}})
	tester.Refresh(f.tt)
	ended := func(title string) bool {
		t.Helper()
		a, ok := f.tt.AccessByRole(ui.RoleButton, title)
		if !ok {
			t.Fatalf("no row %q in %q", title, f.tt.Texts())
		}
		return strings.HasSuffix(a.Description, "已结束")
	}
	for _, c := range []struct {
		title string
		ended bool
	}{{"跑完的对话", true}, {"还开着的对话", false}, {"修登录页", false}} {
		if got := ended(c.title); got != c.ended {
			t.Errorf("%s: ended %v, want %v", c.title, got, c.ended)
		}
	}
	// 标题字最深处一样深（正文色）
	if e, l := f.darkestInk(t, "跑完的对话"), f.darkestInk(t, "还开着的对话"); e != l {
		t.Errorf("darkest ink: ended %d, live %d", e, l)
	}
	// 进程又起来了（live 为真推来）：读屏不再说已结束
	f.devices.Push(f.id, hostlink.SessionsUpdate{Upsert: []hostlink.Session{
		{ID: "s2", File: "/home/box/.gemini/antigravity-cli/brain/s2.jsonl", Title: "跑完的对话", Cwd: "/srv/done", Updated: at(12)},
	}})
	tester.Refresh(f.tt)
	if ended("跑完的对话") {
		t.Error("revived row still described as ended")
	}
}

func TestSidebarActiveVsEndedIconContrast(t *testing.T) {
	for _, dark := range []bool{false, true} {
		name := "light"
		if dark {
			name = "dark"
		}
		t.Run(name, func(t *testing.T) {
			f := newChatFixture(t)
			d := dark
			if err := f.hub.Settings().SetDark(&d); err != nil {
				t.Fatalf("set dark=%v: %v", dark, err)
			}
			f.devices.Push(f.id, hostlink.SessionsUpdate{Full: true, Upsert: []hostlink.Session{
				{ID: "live", Harness: sessionproto.HarnessAgy, Title: "活跃对话图标", Cwd: "/srv/live", Updated: at(14)},
				{ID: "ended", Harness: sessionproto.HarnessAgy, Title: "已结束对话图标", Cwd: "/srv/done", Updated: at(13), Ended: true},
			}})
			tester.Refresh(f.tt)
			f.tt.MoveTo(ui.Point{X: 500, Y: 500})
			f.tt.Frame()

			iconPeakLuma := func(title string) int {
				t.Helper()
				row, ok := f.tt.AccessByRole(ui.RoleButton, title)
				if !ok {
					t.Fatalf("找不到会话行 %q", title)
				}
				img := f.tt.Image()
				x0 := int(row.Bounds.X) + 8
				x1 := x0 + int(sessionHarnessIconSize)
				y0 := int(row.Bounds.Y)
				y1 := int(row.Bounds.Y + row.Bounds.H)
				peak := 255
				if dark {
					peak = 0
				}
				for y := y0; y < y1; y++ {
					for x := x0; x < x1; x++ {
						c := img.RGBAAt(x, y)
						l := (int(c.R)*299 + int(c.G)*587 + int(c.B)*114) / 1000
						if (!dark && l < peak) || (dark && l > peak) {
							peak = l
						}
					}
				}
				return peak
			}

			liveLuma := iconPeakLuma("活跃对话图标")
			endedLuma := iconPeakLuma("已结束对话图标")
			gap := endedLuma - liveLuma
			if dark {
				gap = liveLuma - endedLuma
			}
			if gap < 100 {
				t.Fatalf("[%s] 活跃与非活跃会话图标亮度差不足：live=%d ended=%d gap=%d (要求 >= 100)", name, liveLuma, endedLuma, gap)
			}
		})
	}
}

func (f *fixture) darkestInk(t *testing.T, text string) int {
	t.Helper()
	r, ok := f.tt.Find(text)
	if !ok {
		t.Fatalf("no %q in %q", text, f.tt.Texts())
	}
	img := f.tt.Image()
	// Find 给的是窗口的 DIP；测试器的像素比是 1，和画面的像素一一对应
	darkest := 255
	for y := int(r.Y); y < int(r.Y+r.H); y++ {
		for x := int(r.X); x < int(r.X+r.W); x++ {
			c := img.RGBAAt(x, y)
			if l := (int(c.R)*299 + int(c.G)*587 + int(c.B)*114) / 1000; l < darkest {
				darkest = l
			}
		}
	}
	return darkest
}

// 行尾「…」只在悬停时出现；点开它的菜单后鼠标移到菜单上、或移出行和菜单，菜单都还开着（按钮不随悬停消失，
// 不然 mygo 连菜单一起收掉）；Esc 关掉后不再记着这一行；菜单开着时这一行被搜索滤掉，再出现时菜单不自己弹开。
func TestRowMoreMenuStaysOpenOffRow(t *testing.T) {
	f := newChatFixture(t)
	f.devices.Push(f.id, hostlink.SessionsUpdate{Upsert: []hostlink.Session{
		{ID: "s4", File: "/home/box/.gemini/antigravity-cli/brain/s4.jsonl", Title: "别的对话", Cwd: "/w", Updated: at(13)},
	}})
	tester.Refresh(f.tt)
	r, ok := f.tt.Find("别的对话")
	if !ok {
		t.Fatalf("没有这一行：%q", f.tt.Texts())
	}
	open := func() {
		f.tt.MoveTo(r.Center())
		f.tt.Frame()
		f.click(t, "对话操作")
		f.tt.Frame()
	}
	open()
	// 模拟菜单开着时设备刷新另一条会话。仍要能直接选原菜单中的操作。
	f.devices.Push(f.id, hostlink.SessionsUpdate{Upsert: []hostlink.Session{
		{ID: "s2", Title: "登录页已修改", Cwd: "/home/box/web", Updated: at(13)},
	}})
	tester.Refresh(f.tt)
	item, ok := f.tt.Find("重命名")
	if !ok {
		t.Fatalf("菜单没打开：%q", f.tt.Texts())
	}
	for _, p := range []struct {
		where string
		x, y  float32
	}{
		{"菜单上", item.X + item.W/2, item.Y + item.H/2},
		{"行和菜单之外", item.X + item.W/2, r.Y - 40},
	} {
		f.tt.MoveTo(ui.Point{X: p.x, Y: p.y})
		f.tt.Frame()
		if len(uitest.MenuItems(f.tt)) == 0 {
			t.Fatalf("鼠标移到%s，菜单没了", p.where)
		}
	}
	f.tt.Key(0, ui.KeyEscape)
	f.tt.Frame()
	if len(uitest.MenuItems(f.tt)) != 0 {
		t.Fatalf("Esc 后菜单仍然打开：%q", uitest.MenuItems(f.tt))
	}
	open()
	f.tt.MoveTo(ui.Point{X: 1, Y: 1})
	f.app.query = "没有这个词"
	tester.Refresh(f.tt)
	f.tt.Frame()
	f.app.query = ""
	tester.Refresh(f.tt)
	f.tt.Frame()
	if len(uitest.MenuItems(f.tt)) != 0 {
		t.Fatalf("行滤掉再出现，菜单自己弹开了：%q", uitest.MenuItems(f.tt))
	}
}

func TestRowHoverCard(t *testing.T) {
	f := newChatFixture(t)
	f.devices.Push(f.id, hostlink.SessionsUpdate{Upsert: []hostlink.Session{
		{ID: "s4", File: "/home/box/.gemini/antigravity-cli/brain/s4.jsonl", Title: "终端里的对话", Cwd: "/srv/term", Updated: at(13), External: true},
	}})
	f.devices.PushActivity(f.id, map[string]hostlink.Activity{"s4": {State: "waiting"}})
	tester.Refresh(f.tt)
	if !f.tt.HasText("term · 别处运行中") {
		t.Fatalf("行内副标题缺少目录与别处运行中：%q", f.tt.Texts())
	}
	// 悬停前卡片尚未弹出：仅存在于悬停卡片里的相对时间与独立目录行均不可见
	if f.tt.HasText("2 小时前") || f.shows("term") {
		t.Fatalf("没悬停就弹出了悬停卡片：%q", f.tt.Texts())
	}
	r, ok := f.tt.Find("终端里的对话")
	if !ok {
		t.Fatalf("没有这一行：%q", f.tt.Texts())
	}
	f.tt.MoveTo(r.Center())
	f.tt.Advance(700 * time.Millisecond)
	f.tt.Frame()
	for _, want := range []string{"2 小时前", "term", "别处运行中", "等你确认"} {
		if !f.tt.HasText(want) {
			t.Errorf("卡片里没有 %q：%q", want, f.tt.Texts())
		}
	}
	if !f.shows("term") {
		t.Errorf("悬停后卡片里没有独立的目录行：%q", f.tt.Texts())
	}
}

func TestAgo(t *testing.T) {
	now := time.Date(2026, 11, 23, 12, 0, 0, 0, time.Local)
	for _, c := range []struct {
		d    time.Duration
		want string
	}{
		{20 * time.Second, "刚刚"},
		{5 * time.Minute, "5 分钟前"},
		{3 * time.Hour, "3 小时前"},
		{2 * 24 * time.Hour, "2 天前"},
		{15 * 24 * time.Hour, "2 周前"},
		{60 * 24 * time.Hour, "9月24日"},
		{400 * 24 * time.Hour, "2025年10月19日"},
	} {
		if got := ago(now.Add(-c.d), now); got != c.want {
			t.Errorf("%v 前：%q，要 %q", c.d, got, c.want)
		}
	}
}

func TestSidebarMarksDrafts(t *testing.T) {
	f := newChatFixture(t)
	marked := func() (bool, string) {
		t.Helper()
		row, ok := f.tt.AccessByRole(ui.RoleButton, "修登录页")
		if !ok {
			t.Fatalf("没有这一行：%q", f.tt.Texts())
		}
		return f.tt.HasText("[草稿] 登录页的按钮"), row.Description
	}
	f.click(t, "修登录页")
	f.click(t, "消息")
	f.tt.Type("登录页的按钮\n  再大一点")
	if on, _ := marked(); on {
		t.Fatalf("正开着的会话不标草稿：%q", f.tt.Texts())
	}
	f.newChat(t)
	if on, tip := marked(); !on || !strings.HasSuffix(tip, "草稿：登录页的按钮") {
		t.Fatalf("切走后：标了 %v，提示 %q", on, tip)
	}
}

func TestEndedSessionDescriptionKeepsPlaceAndDraft(t *testing.T) {
	f := newChatFixture(t)
	f.devices.Push(f.id, hostlink.SessionsUpdate{Upsert: []hostlink.Session{
		{ID: "s2", File: "/home/box/.gemini/antigravity-cli/brain/s2.jsonl", Title: "已结束带草稿", Cwd: "/srv/done", Updated: at(12), Ended: true},
	}})
	tester.Refresh(f.tt)
	f.click(t, "已结束带草稿")
	f.click(t, "消息")
	f.tt.Type("还没发出的内容")
	f.newChat(t)

	row, ok := f.tt.AccessByRole(ui.RoleButton, "已结束带草稿")
	if !ok {
		t.Fatalf("没有这一行：%q", f.tt.Texts())
	}
	for _, want := range []string{"done", "草稿：还没发出的内容", "已结束"} {
		if !strings.Contains(row.Description, want) {
			t.Errorf("已结束会话描述缺少 %q：%q", want, row.Description)
		}
	}
}

func TestSidebarTrailingSlotNoJumpAndWaitingPreserved(t *testing.T) {
	f := newChatFixture(t)
	f.devices.Push(f.id, hostlink.SessionsUpdate{Full: true, Upsert: []hostlink.Session{
		{ID: "s1", File: "/home/box/.gemini/antigravity-cli/brain/s1.jsonl", Title: "一个足够长会被截断的标题用于测试行尾零横跳效果", Cwd: "/home/box/project", Updated: at(14)},
		{ID: "s2", File: "/home/box/.gemini/antigravity-cli/brain/s2.jsonl", Title: "待确认的会话", Cwd: "/home/box/web", Updated: at(13)},
	}})
	f.devices.PushActivity(f.id, map[string]hostlink.Activity{
		"s1": {State: "answering"},
		"s2": {State: "waiting"},
	})
	tester.Refresh(f.tt)

	titleBox, ok := f.tt.Find("一个足够长会被截断的标题用于测试行尾零横跳效果")
	if !ok {
		t.Fatalf("找不到标题：%q", f.tt.Texts())
	}
	ansBox, ok := f.tt.Find("回答中")
	if !ok {
		t.Fatalf("默认态应显示回答中状态标")
	}
	baseRight := titleBox.X + titleBox.W
	baseSlotCenterX := ansBox.X + ansBox.W/2

	f.tt.MoveTo(titleBox.Center())
	f.tt.Frame()
	moreBox, ok := f.tt.Find("对话操作")
	if !ok {
		t.Fatalf("悬停非待确认行时尾槽应原地切为对话操作按钮")
	}
	titleHover, _ := f.tt.Find("一个足够长会被截断的标题用于测试行尾零横跳效果")
	if diff := (titleHover.X + titleHover.W) - baseRight; diff < -0.5 || diff > 0.5 {
		t.Fatalf("悬停导致标题宽度跳动：baseRight=%.2f hoverRight=%.2f", baseRight, titleHover.X+titleHover.W)
	}
	moreCenterX := moreBox.X + moreBox.W/2
	if diff := moreCenterX - baseSlotCenterX; diff < -1 || diff > 1 {
		t.Fatalf("悬停导致行尾槽位横跳：statusCenterX=%.2f moreCenterX=%.2f", baseSlotCenterX, moreCenterX)
	}

	waitRow, ok := f.tt.Find("待确认的会话")
	if !ok {
		t.Fatalf("找不到待确认行")
	}
	f.tt.MoveTo(waitRow.Center())
	f.tt.Frame()
	if _, ok := f.tt.Find("等你确认"); !ok {
		t.Fatalf("悬停待确认行时不应遮挡「等你确认」状态标")
	}
	if _, ok := f.tt.Find("对话操作"); ok {
		t.Fatalf("悬停待确认行时不应替换为「对话操作」按钮")
	}

	f.tt.MoveTo(ui.Point{X: 1275, Y: 5})
	f.tt.Frame()
	reachedMore := false
	for range 20 {
		f.tt.Key(0, ui.KeyTab)
		f.tt.Frame()
		if _, ok := f.tt.Find("对话操作"); ok {
			// 再按一次 Tab，焦点进入操作键后该按钮仍应保持存在
			f.tt.Key(0, ui.KeyTab)
			f.tt.Frame()
			if _, still := f.tt.Find("对话操作"); still {
				reachedMore = true
				break
			}
		}
	}
	if !reachedMore {
		t.Fatalf("键盘 Tab 导航应能切出并聚焦到行尾「对话操作」按钮")
	}

	f.ctrlClick(t, "一个足够长会被截断的标题用于测试行尾零横跳效果")
	titleSel, _ := f.tt.Find("一个足够长会被截断的标题用于测试行尾零横跳效果")
	if diff := (titleSel.X + titleSel.W) - baseRight; diff < -0.5 || diff > 0.5 {
		t.Fatalf("多选态导致标题宽度跳动：baseRight=%.2f selRight=%.2f", baseRight, titleSel.X+titleSel.W)
	}
}

func TestSidebarHarnessIconGeometry(t *testing.T) {
	f := newChatFixture(t)
	f.devices.Push(f.id, hostlink.SessionsUpdate{Full: true, Upsert: []hostlink.Session{
		{ID: "s1", Harness: sessionproto.HarnessAgy, Title: "工具图标几何", Cwd: "/home/box/project", Updated: at(14)},
	}})
	tester.Refresh(f.tt)

	row, ok := f.tt.AccessByRole(ui.RoleButton, "工具图标几何")
	if !ok {
		t.Fatalf("找不到会话行：%q", f.tt.Texts())
	}
	icon, ok := f.tt.Find("Antigravity")
	if !ok {
		t.Fatalf("找不到会话行工具图标")
	}
	if row.Bounds.H > 36 || f.tt.HasText("project") || !strings.Contains(row.Description, "project") {
		t.Fatalf("普通会话应以单行显示并保留目录说明：%+v", row)
	}
	const wantIconSize float32 = 18
	if icon.W != wantIconSize || icon.H != wantIconSize {
		t.Fatalf("工具图标槽位应为 %.0f×%.0f，实际 %.1f×%.1f", wantIconSize, wantIconSize, icon.W, icon.H)
	}
	if gap := icon.X - row.Bounds.X; gap < 7.5 || gap > 8.5 {
		t.Fatalf("工具标识应在会话行左侧留出 8 DIP，实际 %.2f", gap)
	}
	rowCenterY := row.Bounds.Y + row.Bounds.H/2
	iconCenterY := icon.Y + icon.H/2
	if diff := iconCenterY - rowCenterY; diff < -1 || diff > 1 {
		t.Fatalf("工具图标未与会话行垂直居中：iconCenterY=%.2f rowCenterY=%.2f", iconCenterY, rowCenterY)
	}
}

func TestSearchResultKeyboardNavigation(t *testing.T) {
	f := newChatFixture(t)
	f.devices.Push(f.id, hostlink.SessionsUpdate{Full: true, Upsert: []hostlink.Session{
		{ID: "s1", Title: "索引更新", Updated: at(13)},
		{ID: "s2", Title: "索引耗时", Updated: at(12)},
		{ID: "s3", Title: "索引格式", Updated: at(11)},
	}})
	f.tt.Frame()
	f.tt.Key(ui.Cmd, ui.KeyK)
	f.tt.Type("索引")
	f.tt.Frame()
	selected := func(name string) {
		t.Helper()
		row, ok := uitest.Option(f.tt, name)
		if !ok || !row.Selected || row.Bounds.H < 40 || !f.tt.Focused("搜索对话") {
			t.Fatalf("候选项 %q 尚未选中，焦点或选择有误 %+v，搜索状态 %+v", name, row, f.app.layout)
		}
	}
	selected("索引更新")
	f.tt.Key(0, ui.KeyUp)
	selected("索引格式")
	f.tt.Key(0, ui.KeyDown)
	f.tt.Key(0, ui.KeyDown)
	selected("索引耗时")
	// 其他结果陆续排到前面，键盘选中的会话仍要留在可见区域。
	var more []hostlink.Session
	for i := range 20 {
		more = append(more, hostlink.Session{ID: fmt.Sprintf("extra-%d", i), Title: "索引计划", Updated: at(14) - int64(i)*60000})
	}
	f.devices.Push(f.id, hostlink.SessionsUpdate{Upsert: more})
	f.tt.Frame()
	selected("索引耗时")
	f.tt.Key(0, ui.KeyEnter)
	f.tt.Frame()
	if f.opened() != "s2" || f.app.query != "" || f.hub.Searching() || f.app.layout.searchOpen {
		t.Fatalf("回车后会话 %q，查询 %q，布局 %+v", f.opened(), f.app.query, f.app.layout)
	}
}

func TestSearchDoesNotOpenStaleResults(t *testing.T) {
	f := newChatFixture(t)
	f.tt.Key(ui.Cmd, ui.KeyK)
	f.tt.Type("登录")
	f.tt.Compose("ye", 2)
	f.tt.Key(0, ui.KeyEnter)
	if f.hub.ForegroundID() != "" || !f.hub.Searching() {
		t.Fatal("输入法组字时误开了搜索结果")
	}
	f.tt.Type("页")
	f.tt.Type("不存在")
	f.tt.Key(0, ui.KeyEnter)
	if f.hub.ForegroundID() != "" || !f.hub.Searching() {
		t.Fatal("空结果回车打开了之前的候选项或结束搜索")
	}
	f.tt.Key(0, ui.KeyEscape)
	f.notSee(t, "搜索结果", "没有匹配的对话")
	f.see(t, "修登录页")
}

func TestSearchScrollAndReplace(t *testing.T) {
	f := newChatFixture(t)
	var rows []hostlink.Session
	for i := range 40 {
		id := fmt.Sprintf("item-%02d", i)
		rows = append(rows, hostlink.Session{ID: id, Title: fmt.Sprintf("文档 %02d", i), Updated: at(14) - int64(i)*60000})
	}
	f.devices.Push(f.id, hostlink.SessionsUpdate{Full: true, Upsert: rows})
	f.tt.Resize(800, 520)
	f.tt.Key(ui.Cmd, ui.KeyK)
	f.tt.Type("文档")
	f.tt.Key(0, ui.KeyUp)
	f.tt.Frame()
	row, ok := uitest.Option(f.tt, "文档 39")
	if !ok || !row.Selected || row.Bounds.H < 40 {
		t.Fatalf("没有滚到最后一条候选项 %+v", row)
	}
	f.tt.Key(ui.Cmd, ui.KeyK)
	f.tt.Type("档 01")
	f.tt.Frame()
	if f.app.query != "档 01" {
		t.Fatalf("再次搜索没有选中原关键词，当前查询 %q", f.app.query)
	}
	f.tt.Key(0, ui.KeyEnter)
	if f.opened() != "item-01" {
		t.Fatalf("更换查询后打开了 %q", f.opened())
	}
}

func TestSidebarFoldFiltersSelectionAndRevealsResult(t *testing.T) {
	f := newChatFixture(t)
	f.devices.Push(f.id, hostlink.SessionsUpdate{Full: true, Upsert: []hostlink.Session{
		{ID: "s1", Pinned: true, Title: "修登录页", Harness: "codex", Updated: at(13)},
		{ID: "s2", Title: "查索引", Harness: "agy", Updated: at(12)},
	}})
	f.tt.Frame()
	f.click(t, "置顶")
	f.tt.Frame()
	f.notSee(t, "修登录页")
	if rows := f.app.visible(); len(rows) != 1 || rows[0].ID != "s2" {
		t.Fatalf("全选仍会包括收起组中的会话 %v", rows)
	}
	f.tt.Key(ui.Cmd, ui.KeyK)
	f.tt.Type("登录")
	f.tt.Key(0, ui.KeyEnter)
	f.reportSession("s1")
	if id := f.opened(); id != "s1" || len(f.app.visible()) != 2 {
		var ids []string
		for _, x := range f.app.visible() {
			ids = append(ids, x.ID)
		}
		t.Fatalf("从搜索打开置顶会话后未展开所在组，当前 %q，分组 %v，可见 %v", id, f.app.layout.folded, ids)
	}
	f.see(t, "修登录页", "查索引")
}

func TestSearchPanelOpeningSessionSkipsOldQuery(t *testing.T) {
	f := newChatFixture(t)
	var old atomic.Int32
	f.devices.Handle("sessions.search", func(l *hubtest.ChatLink, c hubtest.Call) (json.RawMessage, error) {
		if c.Str("query") == "上一次" {
			old.Add(1)
		}
		return json.RawMessage(`{"scanned":1,"total":1,"matched":0,"complete":true}`), nil
	})
	f.app.query = "上一次"
	f.tt.Frame()
	f.tt.Key(ui.Cmd, ui.KeyK)
	f.tt.Type("登录")
	f.tt.Frame()
	f.tt.Key(0, ui.KeyEnter)
	f.tt.Frame()
	if f.opened() != "s1" || old.Load() != 1 || f.hub.Searching() {
		t.Fatalf("打开 %q，原词查询了 %d 次，当前词 %q", f.opened(), old.Load(), f.hub.Query())
	}
}

func TestSearchRecentKeepsStableFirstFive(t *testing.T) {
	g := hub.Groups{
		Pinned: []hostlink.Session{{ID: "旧", Updated: 1}, {ID: "先置顶", Updated: 6}},
		Chats:  []hostlink.Session{{ID: "平时", Updated: 6}, {ID: "后来", Updated: 7}, {ID: "甲", Updated: 5}, {ID: "乙", Updated: 5}, {ID: "丙", Updated: 5}, {ID: "最新", Updated: 10}},
	}
	full, short := recentSessions(g, false), recentSessions(g, true)
	if len(full) != 8 || len(short) != 5 || g.Pinned[0].ID != "旧" {
		t.Fatalf("没有保留完整记录和原顺序，完整 %d，短列表 %d", len(full), len(short))
	}
	for i, want := range []string{"最新", "后来", "先置顶", "平时", "甲"} {
		if short[i].ID != want || full[i].ID != want {
			t.Fatalf("第 %d 项短列表 %q，完整列表 %q，想要 %q", i, short[i].ID, full[i].ID, want)
		}
	}
}

func TestSidebarMultiSelectDistinguishesCurrentAndChecked(t *testing.T) {
	f := newChatFixture(t)
	f.devices.Push(f.id, hostlink.SessionsUpdate{Full: true, Upsert: []hostlink.Session{
		{ID: "s1", Title: "当前打开会话", Harness: "agy", Updated: at(13)},
		{ID: "s2", Title: "批量勾选会话", Harness: "agy", Updated: at(12)},
		{ID: "s3", Title: "未勾选普通会话", Harness: "agy", Updated: at(11)},
	}})
	f.tt.Frame()
	f.click(t, "当前打开会话")
	f.reportSession("s1")
	// 通过 Ctrl+点击另一行进入多选，同时勾选当前会话与另一条会话，校验二者背景色有明显区分。
	f.ctrlClick(t, "批量勾选会话")
	f.tt.MoveTo(ui.Point{X: 1, Y: 1})
	f.tt.Frame()
	if !f.app.ops.selecting() {
		t.Fatal("Ctrl+点击后未进入多选态")
	}
	a1, ok1 := f.tt.AccessByRole(ui.RoleButton, "当前打开会话")
	a2, ok2 := f.tt.AccessByRole(ui.RoleButton, "批量勾选会话")
	a3, ok3 := f.tt.AccessByRole(ui.RoleButton, "未勾选普通会话")
	if !ok1 || !ok2 || !ok3 {
		t.Fatalf("缺少行：a1=%v a2=%v a3=%v", ok1, ok2, ok3)
	}
	// 取每行水平中点偏上 3px 处的纯底色像素（避开圆角、边框、文字与图标）。
	img := f.tt.Image()
	bgOf := func(r ui.Rect) [3]uint8 {
		c := img.RGBAAt(int(r.X+r.W/2), int(r.Y)+3)
		return [3]uint8{c.R, c.G, c.B}
	}
	c1, c2, c3 := bgOf(a1.Bounds), bgOf(a2.Bounds), bgOf(a3.Bounds)
	if c1 == c2 {
		t.Fatalf("多选态下当前打开行底色 %v (%v) 不应与普通已勾选行底色 %v (%v) 完全相同（未勾选=%v, selected=%v, fg=%q）", c1, a1.Bounds, c2, a2.Bounds, c3, f.app.ops.selected, f.hub.ForegroundID())
	}
	if c2 == c3 {
		t.Fatalf("多选态下普通已勾选行底色 %v 应与未勾选行底色 %v 区分（当前=%v）", c2, c3, c1)
	}
}
