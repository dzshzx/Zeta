package ui

import (
	"math"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/hub"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest/tester"
	"github.com/egoist/mygo/ui"
)

func TestProjectGroupsUseHostAndWholePath(t *testing.T) {
	chats := []hostlink.Session{
		{Backend: "dev", Cwd: "/one/repo"},
		{Backend: "dev", Cwd: "/two/repo"},
		{Backend: "test", Cwd: "/one/repo"},
		{Backend: "dev", Cwd: "/one/repo/"},
		{Backend: "dev", Cwd: "/"},
		{Backend: "dev"},
	}
	groups := groupProjects(chats)
	if len(groups) != 5 || !slices.Equal(groups[0].indices, []int{0, 3}) || groups[3].key.title() != "/" || groups[4].key.title() != locales.SidebarOtherChats() {
		t.Fatalf("项目识别有误：%+v", groups)
	}
	keys := make(map[string]bool)
	for _, g := range groups {
		key := g.key.rowKey()
		if keys[key] {
			t.Fatalf("同名项目行的键冲突：%q", key)
		}
		keys[key] = true
	}
}

// 同一项目的两个对话中间可以夹着其他目录的对话。切换显示方式不应修改手动排序或置顶。
func TestDefaultSessionOrderAcrossProjects(t *testing.T) {
	f := newChatFixture(t)
	f.devices.Push(f.id, hostlink.SessionsUpdate{Full: true, Upsert: []hostlink.Session{
		{ID: "s1", Title: "修登录页", Cwd: "/src/web", Rank: 400, Updated: at(10)},
		{ID: "s2", Title: "排查日志", Cwd: "/srv/tools", Rank: 300, Updated: at(12)},
		{ID: "s3", Title: "写前端测试", Cwd: "/src/web", Rank: 200, Updated: at(14)},
		{ID: "s4", Title: "整理手册", Cwd: "/src/docs", Rank: 100, Updated: at(13)},
		{ID: "pin", Title: "发布清单", Cwd: "/src/docs", Rank: 50, Updated: at(9), Pinned: true},
	}})
	tester.Refresh(f.tt)
	check := func(want string) {
		t.Helper()
		f.tt.Advance(350 * time.Millisecond)
		titles := []string{"修登录页", "排查日志", "写前端测试", "整理手册", "发布清单"}
		if got := f.rowOrder(t, titles...); got != want {
			t.Fatalf("左栏显示顺序 %q，期望 %q", got, want)
		}
		var visible []string
		for _, s := range f.app.visible() {
			visible = append(visible, s.Title)
		}
		if got := strings.Join(visible, " "); got != want {
			t.Fatalf("键盘导航顺序 %q，期望 %q", got, want)
		}
	}
	check("发布清单 修登录页 排查日志 写前端测试 整理手册")
	f.drag(t, "整理手册", "修登录页", true)
	if calls := f.devices.TakeCallStrings("sessions."); len(calls) != 1 || !strings.Contains(calls[0], `sessions.order {"rank":350,"session":"s4"}`) {
		t.Fatalf("跨项目拖动没有保存位置：%q", calls)
	}
	const manual = "发布清单 修登录页 整理手册 排查日志 写前端测试"
	check(manual)
	f.click(t, locales.SidebarViewOptions())
	f.clickMenuItem(t, locales.SidebarProjectView())
	check("发布清单 修登录页 写前端测试 整理手册 排查日志")
	f.click(t, locales.SidebarViewOptions())
	f.clickMenuItem(t, locales.SidebarChatView())
	check(manual)
	if calls := f.devices.TakeCallStrings("sessions."); len(calls) > 0 {
		t.Fatalf("切换视图改写了顺序或置顶：%q", calls)
	}
	f.tt.Key(ui.Cmd, ui.Key3)
	f.tt.Frame()
	if got := f.opened(); got != "s4" {
		t.Fatalf("Ctrl+3 打开了 %q，期望整理手册", got)
	}
}

func TestProjectFoldingAndVisibleOrder(t *testing.T) {
	f := newChatFixture(t)
	f.click(t, locales.SidebarViewOptions())
	f.clickMenuItem(t, locales.SidebarProjectView())
	f.devices.Push(f.id, hostlink.SessionsUpdate{Full: true, Upsert: []hostlink.Session{
		{ID: "a", Title: "核对启动参数", Cwd: "/home/box/web", Updated: at(15)},
		{ID: "b", Title: "排查日志", Cwd: "/srv/tools", Updated: at(14)},
		{ID: "c", Title: "整理缓存", Cwd: "/home/box/web/", Updated: at(13)},
		{ID: "d", Title: "常用设置", Cwd: "/srv/tools", Updated: at(12), Pinned: true},
	}})
	tester.Refresh(f.tt)
	f.see(t, "置顶", "项目", "web", "tools", "核对启动参数", "排查日志", "整理缓存", "常用设置")
	check := func(want string) {
		t.Helper()
		var ids []string
		for _, session := range f.app.visible() {
			ids = append(ids, session.ID)
		}
		if got := strings.Join(ids, ","); got != want {
			t.Fatalf("可见列表顺序 %s，要 %s", got, want)
		}
	}
	check("d,a,c,b")
	if got := f.rowOrder(t, "核对启动参数", "排查日志", "整理缓存", "常用设置"); got != "常用设置 核对启动参数 整理缓存 排查日志" {
		t.Errorf("实际项目顺序 %s", got)
	}
	row := f.rowBox(t, "核对启动参数")
	next := f.rowBox(t, "整理缓存")
	if math.Abs(float64(next.Y-row.Y-31)) > 1 || math.Abs(float64(row.X-7)) > 1 {
		t.Errorf("项目下的紧凑行距或缩进不正确：%v %v", row, next)
	}
	f.click(t, "web")
	f.notSee(t, "核对启动参数", "整理缓存")
	check("d,b")
	f.ctrlClick(t, "排查日志")
	f.tt.Key(ui.Cmd, ui.KeyA)
	f.tt.Frame()
	if got := len(f.app.chosen()); got != 2 {
		t.Fatalf("不能全选折叠项目：%d", got)
	}
	f.tt.Key(0, ui.KeyEscape)
	f.tt.Frame()
	f.tt.Key(ui.Cmd, ui.KeyK)
	f.tt.Type("启动参数")
	f.tt.Key(0, ui.KeyEnter)
	f.reportSession("a")
	check("d,a,c,b")
	f.see(t, "核对启动参数", "整理缓存")
}

func TestProjectViewMenuAndLiveStatus(t *testing.T) {
	f := newChatFixture(t)
	f.click(t, locales.SidebarViewOptions())
	f.clickMenuItem(t, locales.SidebarProjectView())
	f.devices.PushActivity(f.id, map[string]hostlink.Activity{"s1": {State: "answering"}})
	tester.Refresh(f.tt)
	check := func(want string) {
		t.Helper()
		row, ok := f.tt.AccessByRole(ui.RoleButton, "web")
		if !ok || !strings.Contains(row.Description, "/home/box/web") || !strings.Contains(row.Description, want) {
			t.Fatalf("项目标题缺少目录或项目状态：%+v", row)
		}
	}
	check("回答中")
	f.click(t, "web")
	f.devices.PushActivity(f.id, map[string]hostlink.Activity{"s1": {State: "waiting"}})
	tester.Refresh(f.tt)
	check("等你确认")
	f.notSee(t, "修登录页")
	f.click(t, "侧栏显示方式")
	f.clickMenuItem(t, "对话列表")
	f.see(t, "修登录页", "Antigravity")
	if !f.app.canDrag() || f.hub.Settings().GroupSessionsByProject() {
		t.Fatal("切换到平铺模式没有生效")
	}
	f.click(t, "侧栏显示方式")
	f.clickMenuItem(t, "按项目分组")
	f.notSee(t, "修登录页")
	f.click(t, "web")
	f.see(t, "修登录页")
	for _, r := range f.app.sideRows() {
		if r.session.ID != "" && (r.movable || !r.inProject) {
			t.Fatalf("项目行不应改动全局排序：%+v", r)
		}
		if r.key == groupHeaderKey(hub.GroupChats) && r.text != "项目" {
			t.Errorf("项目标题：%q", r.text)
		}
	}
	// 单设备时项目行不再重复显示设备名；新增第二台设备后再展示设备名以区分来源。
	headingHas := func(want string) bool {
		texts := f.tt.Texts()
		start, end := slices.Index(texts, "web"), slices.Index(texts, "修登录页")
		return start >= 0 && end > start && slices.Contains(texts[start:end], want)
	}
	if headingHas("box") {
		t.Fatalf("单设备下项目标题行不应重复显示设备名：%q", f.tt.Texts())
	}
	f.withHosts(t, "lab")
	tester.Refresh(f.tt)
	if !headingHas("box") {
		t.Fatalf("多设备下项目标题行应显示设备名 box：%q", f.tt.Texts())
	}
}
