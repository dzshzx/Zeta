package ui

import (
	"math"
	"slices"
	"strings"
	"testing"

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

func TestProjectFoldingAndVisibleOrder(t *testing.T) {
	f := newChatFixture(t)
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
	f.see(t, "修登录页", "Claude Code")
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
}
