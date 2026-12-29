package ui

import (
	"encoding/json"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/client/drafts"
	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/hub/hubtest"
	"github.com/dzshzx/Zeta/hub/settings"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest/tester"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func newOpsFixture(t *testing.T) *chatFixture {
	t.Helper()
	f := newChatFixture(t)
	f.devices.Push(f.id, hostlink.SessionsUpdate{Full: true, Upsert: []hostlink.Session{
		{ID: "s1", File: "/home/box/.gemini/antigravity-cli/brain/s1/transcript.jsonl", Title: "修登录页", Cwd: "/home/box/web", Harness: "agy", Updated: at(14)},
		{ID: "s2", File: "/home/box/.gemini/antigravity-cli/brain/s2/transcript.jsonl", Title: "看看日志", Cwd: "/srv/logs", Harness: "agy", Updated: at(10)},
		{ID: "s3", File: "/home/box/.gemini/antigravity-cli/brain/s3/transcript.jsonl", Title: "部署脚本", Cwd: "/srv/deploy", Harness: "agy", Updated: at(14) - 30*3600*1000, Ended: true},
	}})
	tester.Refresh(f.tt)
	return f
}

func TestSessionMenu(t *testing.T) {
	f := newOpsFixture(t)
	if err := f.tt.RightClick("看看日志"); err != nil {
		t.Fatal(err)
	}
	if got, want := uitest.MenuItems(f.tt), []string{"置顶", "重命名", "导出", "复制对话链接", "选择", "归档", "结束对话", "-", "删除"}; !reflect.DeepEqual(got, want) {
		t.Errorf("菜单 %q", got)
	}
	uitest.CloseMenu(f.tt)

	// 复制对话链接：会话号、工作目录、主机名、标题放进剪贴板
	f.menu(t, "看看日志", "复制对话链接")
	if got, want := f.tt.Clipboard(), "Antigravity conversation s2 | cwd: /srv/logs | host: box | title: 看看日志"; got != want {
		t.Errorf("剪贴板 %q，要的是 %q", got, want)
	}

	// 重命名：框里是原来的标题，改了确定
	f.devices.Handle("sessions.rename", hubtest.RenameReply)
	f.menu(t, "看看日志", "重命名")
	if f.app.ops.renaming.draft != "看看日志" {
		t.Fatalf("草稿 %q", f.app.ops.renaming.draft)
	}
	f.app.ops.renaming.draft = "  查 nginx   日志 "
	tester.Refresh(f.tt)
	f.click(t, "确定")
	f.see(t, "查 nginx 日志") // 核心答的：空白压过
	if got := f.devices.TakeCallStrings("sessions."); len(got) != 1 || !strings.Contains(got[0], `sessions.rename {"session":"s2","title":"  查 nginx   日志 "}`) {
		t.Errorf("发出 %q", got)
	}

	// 已结束的归档不问，直接归档；取消归档回来
	f.menu(t, "部署脚本", "归档")
	f.notSee(t, "部署脚本", "归档并结束这个对话？")
	f.click(t, "已归档 · 1")
	f.menu(t, "部署脚本", "取消归档")
	f.see(t, "部署脚本")
	if got := f.devices.TakeCallStrings("sessions."); len(got) != 2 || !strings.Contains(got[0], `sessions.archive {"archived":true,"session":"s3"}`) {
		t.Errorf("发出 %q", got)
	}

	// 进程空闲的归档：直接结束进程并归档，不弹确认框；主列表里不见了，底部出现归档入口，点进去能取消归档
	f.menu(t, "查 nginx 日志", "归档")
	f.notSee(t, "查 nginx 日志", "归档并结束这个对话？")
	if got := f.devices.TakeCallStrings("sessions."); len(got) != 2 || !strings.Contains(got[0], `sessions.end {"session":"s2"}`) ||
		!strings.Contains(got[1], `sessions.archive {"archived":true,"session":"s2"}`) {
		t.Errorf("发出 %q", got)
	}
	f.click(t, "已归档 · 1")
	f.see(t, "已归档 · 1", "查 nginx 日志")
	f.notSee(t, "部署脚本")
	f.menu(t, "查 nginx 日志", "取消归档")
	f.see(t, "部署脚本", "查 nginx 日志") // 没有归档的了：回到全部对话
	if got := f.devices.TakeCallStrings("sessions."); len(got) != 1 || !strings.Contains(got[0], `"archived":false`) {
		t.Errorf("发出 %q", got)
	}

	// 正在进行的归档：先弹确认框，取消不动，确认后先结束再归档
	f.devices.PushActivity(f.id, map[string]hostlink.Activity{"s1": {State: "answering"}})
	tester.Refresh(f.tt)
	f.menu(t, "修登录页", "归档")
	f.see(t, "归档并结束这个对话？", "该对话仍在进行（正在回答、等待确认或有后台任务），结束将一并停止。对话记录会保留，之后可从历史对话中继续。")
	f.clickNamed(t, "取消", 0)
	f.tt.Frame()
	f.see(t, "修登录页")
	f.menu(t, "修登录页", "归档")
	f.clickNamed(t, "归档", 0)
	f.tt.Frame()
	f.notSee(t, "修登录页")
	if got := f.devices.TakeCallStrings("sessions."); len(got) != 2 || !strings.Contains(got[0], `sessions.end {"session":"s1"}`) ||
		!strings.Contains(got[1], `sessions.archive {"archived":true,"session":"s1"}`) {
		t.Errorf("发出 %q", got)
	}
}

func TestDeleteAsksFirst(t *testing.T) {
	f := newOpsFixture(t)
	f.menu(t, "部署脚本", "删除")
	f.see(t, "删除这个对话？", "部署脚本\n对话记录文件会被一并删除，无法恢复。")
	f.click(t, "取消")
	f.tt.Frame()
	if f.shows("删除这个对话？") || len(f.devices.TakeCalls("sessions.")) != 0 {
		t.Fatal("取消了还删")
	}
	f.menu(t, "部署脚本", "删除")
	f.clickNamed(t, "删除", 0)
	f.tt.Frame()
	f.notSee(t, "部署脚本")
	if got := f.devices.TakeCallStrings("sessions."); len(got) != 1 || !strings.Contains(got[0], `sessions.delete {"session":"s3"}`) {
		t.Errorf("发出 %q", got)
	}

	// 正在进行的也不置灰，交给核心：它说正在进行的没删，放回列表，说一声
	f.devices.PushActivity(f.id, map[string]hostlink.Activity{"s1": {State: "answering"}})
	f.devices.Handle("sessions.delete", func(_ *hubtest.ChatLink, c hubtest.Call) (json.RawMessage, error) {
		if c.Str("session") == "s1" {
			return nil, hubtest.Refuse("对话正在进行，结束后再删", sessionproto.CodeActive)
		}
		return json.RawMessage(`{}`), nil
	})
	f.menu(t, "修登录页", "删除")
	f.clickNamed(t, "删除", 0)
	f.tt.Frame()
	f.see(t, "该对话正在进行中", "对话正在进行，请结束后再删除")
	if got := f.devices.TakeCallStrings("sessions."); len(got) != 1 || !strings.Contains(got[0], `sessions.delete {"session":"s1"}`) {
		t.Errorf("发出 %q", got)
	}
	f.click(t, "好")
	f.see(t, "修登录页")
}

func TestMultiSelect(t *testing.T) {
	f := newOpsFixture(t)
	f.devices.PushActivity(f.id, map[string]hostlink.Activity{"s1": {State: "waiting"}})
	// Ctrl+点击加选，不打开
	f.ctrlClick(t, "看看日志")
	f.ctrlClick(t, "部署脚本")
	if f.hub.Conv(f.hub.ForegroundID()) != nil {
		t.Error("Ctrl+点击打开了对话")
	}
	if n := len(f.app.chosen()); n != 2 {
		t.Fatalf("选中 %d 个", n)
	}
	// Shift+点击从上次点的那个选到这个
	f.clickRowWith(t, ui.Shift, "修登录页")
	f.tt.Frame()
	if n := len(f.app.chosen()); n != 3 {
		t.Fatalf("Shift+点击以后选中 %d 个", n)
	}
	// 在选中的行上右键是对这几个一起
	if err := f.tt.RightClick("看看日志"); err != nil {
		t.Fatal(err)
	}
	if got, want := uitest.MenuItems(f.tt), []string{"全选", "-", "归档 3 个对话", "导出 3 个对话", "结束 2 个对话", "-", "删除 3 个对话"}; !reflect.DeepEqual(got, want) {
		t.Errorf("菜单 %q", got)
	}
	// 删除：这边不筛，都交给核心；它说正在进行的（等确认的 s1）没删，说一声，其余照删
	f.devices.Handle("sessions.delete", func(_ *hubtest.ChatLink, c hubtest.Call) (json.RawMessage, error) {
		if c.Str("session") == "s1" {
			return nil, hubtest.Refuse("对话正在进行，结束后再删", sessionproto.CodeActive)
		}
		return json.RawMessage(`{}`), nil
	})
	if err := uitest.ChooseMenuItem(f.tt, "删除 3 个对话"); err != nil {
		t.Fatal(err)
	}
	f.tt.Frame()
	f.see(t, "删除 3 个对话？")
	f.clickNamed(t, "删除", 0) // 对话框开着时只有它的按钮
	f.tt.Frame()
	got := f.devices.TakeCallStrings("sessions.")
	slices.Sort(got) // 几个一起发，先后不定
	if len(got) != 3 || !strings.Contains(got[0], `"s1"`) || !strings.Contains(got[1], `"s2"`) || !strings.Contains(got[2], `"s3"`) {
		t.Errorf("发出 %q", got)
	}
	f.see(t, "该对话正在进行中", "1 项操作失败：对话正在进行，请结束后再删除")
	f.click(t, "好")
	f.see(t, "修登录页")
	f.notSee(t, "看看日志", "部署脚本")
	if len(f.app.ops.selected) != 0 {
		t.Errorf("删完还选着 %v", f.app.ops.selected)
	}

	f.devices.Handle("sessions.delete", nil)
	// Delete 键问删不删选中的；Esc 取消选择
	f.ctrlClick(t, "修登录页")
	f.tt.Key(0, ui.KeyDelete)
	f.tt.Frame()
	f.see(t, "删除 1 个对话？")
	f.clickNamed(t, "取消", 0)
	f.tt.Key(0, ui.KeyEscape)
	f.tt.Frame()
	if len(f.app.ops.selected) != 0 {
		t.Errorf("Esc 以后还选着 %v", f.app.ops.selected)
	}
	// 只选一个时右键是这一个的菜单；修登录页正在等确认，归档先弹窗
	f.ctrlClick(t, "修登录页")
	f.menu(t, "修登录页", "归档")
	f.see(t, "归档并结束这个对话？")
	f.clickNamed(t, "归档", 0)
	f.tt.Frame()
	f.notSee(t, "修登录页")
	if got := f.devices.TakeCallStrings("sessions."); len(got) != 2 || !strings.Contains(got[0], `sessions.end {"session":"s1"}`) || !strings.Contains(got[1], `sessions.archive {"archived":true,"session":"s1"}`) {
		t.Errorf("发出 %q", got)
	}
}

func (f *chatFixture) ctrlClick(t *testing.T, row string) {
	t.Helper()
	f.clickRowWith(t, ui.Cmd, row)
	f.tt.Frame()
}

func TestSelectAll(t *testing.T) {
	f := newOpsFixture(t)
	f.newChat(t)
	f.click(t, "消息")
	f.tt.Type("还没想好")
	f.tt.Key(ui.Cmd, ui.KeyA)
	f.tt.Frame()
	if len(f.app.ops.selected) != 0 {
		t.Fatalf("在输入框里按 Ctrl+A 选了会话：%v", f.app.ops.selected)
	}

	f.ctrlClick(t, "看看日志")
	if err := f.tt.RightClick("看看日志"); err != nil {
		t.Fatal(err)
	}
	if got := uitest.MenuItems(f.tt); len(got) < 2 || got[0] != "全选" || got[1] != "-" {
		t.Errorf("只选了一个时的菜单 %q", got)
	}
	if err := uitest.ChooseMenuItem(f.tt, "全选"); err != nil {
		t.Fatal(err)
	}
	f.tt.Frame()
	if n := len(f.app.chosen()); n != 3 {
		t.Fatalf("菜单里全选以后选中 %d 个", n)
	}
	if err := f.tt.RightClick("看看日志"); err != nil {
		t.Fatal(err)
	}
	if got, want := uitest.MenuItems(f.tt), []string{"全选", "-", "归档 3 个对话", "导出 3 个对话", "结束 2 个对话", "-", "删除 3 个对话"}; !reflect.DeepEqual(got, want) {
		t.Errorf("全选以后的菜单 %q", got)
	}
	if err := uitest.ChooseMenuItem(f.tt, "全选"); err == nil {
		t.Error("都选上了「全选」还能点")
	}
	uitest.CloseMenu(f.tt)

	// Ctrl+A：先 Esc 取消，Ctrl+点一行（焦点到了列表上），再 Ctrl+A
	f.tt.Key(0, ui.KeyEscape)
	f.tt.Frame()
	f.ctrlClick(t, "部署脚本")
	f.tt.Key(ui.Cmd, ui.KeyA)
	f.tt.Frame()
	if n := len(f.app.chosen()); n != 3 {
		t.Fatalf("Ctrl+A 以后选中 %d 个", n)
	}

	// 搜索时只选搜索结果
	f.tt.Key(0, ui.KeyEscape)
	f.ctrlClick(t, "修登录页")
	f.app.query = "日志"
	tester.Refresh(f.tt)
	f.ctrlClick(t, "看看日志")
	f.tt.Key(ui.Cmd, ui.KeyA)
	f.tt.Frame()
	if got := f.app.chosen(); len(got) != 1 || got[0].ID != "s2" {
		t.Fatalf("搜索时 Ctrl+A 选中 %+v", got)
	}
}

func TestExportSavesWhereTheUserChose(t *testing.T) {
	f := newOpsFixture(t)
	f.devices.Handle("sessions.export", hubtest.ExportReply)
	var asked []string
	var data []byte
	testSystem(f.app).Save = func(title, name string, filters []mygo.FileFilter, content []byte) (string, error) {
		if title != "导出对话" || len(filters) != 1 || filters[0].Extensions[0] != "md" {
			t.Errorf("保存框 %q、%+v", title, filters)
		}
		asked, data = append(asked, name), content
		return "out.md", nil
	}
	f.menu(t, "部署脚本", "导出")
	if string(data) != "# 对话 s3\n\n正文\n" {
		t.Fatalf("存下 %q", data)
	}
	if len(asked) != 1 || asked[0] != "Zeta-对话 s3-20261122-1500.md" {
		t.Errorf("建议的文件名 %q", asked)
	}
	// 几个一起导出：存好后取消选择；取消保存时什么都不做
	f.ctrlClick(t, "部署脚本")
	f.ctrlClick(t, "修登录页")
	f.menu(t, "部署脚本", "导出 2 个对话")
	f.tt.Frame()
	if len(asked) != 2 || asked[1] != "Zeta-2个对话-20261122-1500.md" || len(f.app.ops.selected) != 0 {
		t.Errorf("导出几个：%q，还选着 %v", asked, f.app.ops.selected)
	}
	testSystem(f.app).Save = func(string, string, []mygo.FileFilter, []byte) (string, error) { return "", nil }
	f.menu(t, "部署脚本", "导出")
	f.notSee(t, "导出没成功")
}

func TestEndConversation(t *testing.T) {
	f := newOpsFixture(t)
	if err := f.tt.RightClick("部署脚本"); err != nil {
		t.Fatal(err)
	}
	if slices.Contains(uitest.MenuItems(f.tt), "结束对话") {
		t.Errorf("已结束的会话菜单里有结束对话：%q", uitest.MenuItems(f.tt))
	}
	uitest.CloseMenu(f.tt)

	// 空闲会话直接结束，不弹确认框
	f.menu(t, "看看日志", "结束对话")
	f.notSee(t, "结束这个对话？")
	if got := f.devices.TakeCallStrings("sessions."); len(got) != 1 || !strings.Contains(got[0], `sessions.end {"session":"s2"}`) {
		t.Fatalf("发出 %q", got)
	}
	if !f.ended("s2") {
		t.Error("结束了没标成已结束")
	}

	// 还在回答的：先问，取消不结束，确认后结束
	f.devices.PushActivity(f.id, map[string]hostlink.Activity{"s1": {State: "answering"}})
	tester.Refresh(f.tt)
	f.menu(t, "修登录页", "结束对话")
	f.see(t, "结束这个对话？", "该对话仍在进行（正在回答、等待确认或有后台任务），结束将一并停止。对话记录会保留，之后可从历史对话中继续。")
	f.clickNamed(t, "取消", 0)
	f.tt.Frame()
	if got := f.devices.TakeCalls("sessions."); len(got) != 0 {
		t.Fatalf("取消了还发 %q", got)
	}
	f.menu(t, "修登录页", "结束对话")
	f.clickNamed(t, "结束", 0)
	f.tt.Frame()
	if got := f.devices.TakeCallStrings("sessions."); len(got) != 1 || !strings.Contains(got[0], `sessions.end {"session":"s1"}`) {
		t.Fatalf("发出 %q", got)
	}

	// 别处运行的：说明换成停掉那边的进程，经 sessions.end_elsewhere
	f.devices.Push(f.id, hostlink.SessionsUpdate{Upsert: []hostlink.Session{
		{ID: "s4", File: "/home/box/.gemini/antigravity-cli/brain/s4/transcript.jsonl", Title: "终端里开着的", Cwd: "/w", Harness: "agy", Updated: at(15), External: true},
	}})
	tester.Refresh(f.tt)
	f.menu(t, "终端里开着的", "结束对话")
	f.see(t, "该对话正在别处运行，结束将停止对方进程及当前操作。对话记录会保留，之后可从历史对话中继续。")
	f.clickNamed(t, "结束", 0)
	f.tt.Frame()
	if got := f.devices.TakeCallStrings("sessions."); len(got) != 1 || !strings.Contains(got[0], `sessions.end_elsewhere {"session":"s4"}`) {
		t.Fatalf("发出 %q", got)
	}
}

func TestEndSelectedConversations(t *testing.T) {
	f := newOpsFixture(t)
	f.devices.PushActivity(f.id, map[string]hostlink.Activity{"s1": {State: "waiting"}})
	f.ctrlClick(t, "修登录页")
	f.ctrlClick(t, "看看日志")
	f.ctrlClick(t, "部署脚本")
	f.menu(t, "看看日志", "结束 2 个对话")
	f.see(t, "结束 2 个对话？", "其中包含正在进行（正在回答、等待确认或有后台任务）或在别处运行的对话，结束将一并停止。对话记录会保留，之后可从历史对话中继续。")
	f.clickNamed(t, "结束", 0)
	f.tt.Frame()
	got := f.devices.TakeCallStrings("sessions.")
	slices.Sort(got)
	if len(got) != 2 || !strings.Contains(got[0], `sessions.end {"session":"s1"}`) || !strings.Contains(got[1], `sessions.end {"session":"s2"}`) {
		t.Fatalf("发出 %q", got)
	}
	if len(f.app.ops.selected) != 0 {
		t.Errorf("结束了还选着 %v", f.app.ops.selected)
	}

	// 选中的都结束了：批量菜单里不再有这一项
	f.ctrlClick(t, "看看日志")
	f.ctrlClick(t, "部署脚本")
	if err := f.tt.RightClick("看看日志"); err != nil {
		t.Fatal(err)
	}
	if slices.ContainsFunc(uitest.MenuItems(f.tt), func(s string) bool { return strings.HasPrefix(s, "结束") }) {
		t.Errorf("都结束了还有：%q", uitest.MenuItems(f.tt))
	}
}

func (f *chatFixture) ended(id string) bool {
	for _, s := range f.hub.Sessions() {
		if s.ID == id {
			return s.Ended
		}
	}
	return false
}

func TestEndSelectedIdleConversationsSkipsConfirm(t *testing.T) {
	f := newOpsFixture(t)
	f.ctrlClick(t, "修登录页")
	f.ctrlClick(t, "看看日志")
	f.menu(t, "看看日志", "结束 2 个对话")
	f.notSee(t, "结束 2 个对话？")
	got := f.devices.TakeCallStrings("sessions.")
	slices.Sort(got)
	if len(got) != 2 || !strings.Contains(got[0], `sessions.end {"session":"s1"}`) || !strings.Contains(got[1], `sessions.end {"session":"s2"}`) {
		t.Fatalf("全空闲批量结束应直接发出：%q", got)
	}
}

func TestSearchMultiSelectActsOnBeyondLimitHit(t *testing.T) {
	f := newOpsFixture(t)
	older := hostlink.Session{ID: "old-1", File: "/home/box/.gemini/antigravity-cli/brain/old-1/transcript.jsonl", Title: "早期配置", Cwd: "/w", Harness: "agy", Updated: at(1), Created: at(1), Replied: at(1), Ended: true}
	f.devices.Handle("sessions.search", func(l *hubtest.ChatLink, c hubtest.Call) (json.RawMessage, error) {
		l.PushMatchItem(c.Params["search"], "old-1", "早期配置命中", &older)
		return json.RawMessage(`{"scanned":1,"total":1,"matched":1,"complete":true}`), nil
	})
	f.app.query = "早期配置"
	tester.Refresh(f.tt)
	f.tt.Frame()
	f.devices.TakeCalls("sessions.search")
	f.see(t, "早期配置")
	f.ctrlClick(t, "早期配置")
	f.menu(t, "早期配置", "归档")
	if got := f.devices.TakeCallStrings("sessions."); len(got) != 1 || !strings.Contains(got[0], `sessions.archive {"archived":true,"session":"old-1"}`) {
		t.Fatalf("archive call = %q", got)
	}
	if s, ok := f.hub.Session(f.id, "old-1"); !ok || !s.Archived {
		t.Fatalf("archived state = %+v, ok=%v", s, ok)
	}

	f.ctrlClick(t, "早期配置")
	f.menu(t, "早期配置", "删除")
	f.clickNamed(t, "删除", 0)
	f.tt.Frame()
	// Texts() 包含搜索输入框当前文本，不能用 notSee 判断结果项已删。
	f.see(t, "没有匹配的对话")
	for _, a := range f.tt.AccessAll() {
		if a.Name == "早期配置" {
			t.Fatalf("删除后仍存在 %q 结果项：%+v", "早期配置", a)
		}
	}
	if got := f.devices.TakeCallStrings("sessions."); len(got) != 1 || !strings.Contains(got[0], `sessions.delete {"session":"old-1"}`) {
		t.Fatalf("delete call = %q", got)
	}
}

func diskDraftKeys(t *testing.T, f *chatFixture) []string {
	t.Helper()
	store, err := settings.Open(filepath.Join(f.hub.Settings().DraftsDir(), "zeta_drafts.json"))
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := store.String("drafts")
	var keys []string
	for _, r := range drafts.Decode(raw) {
		keys = append(keys, r.Key)
	}
	slices.Sort(keys)
	return keys
}

func TestDeleteSessionForgetsDraftAndPreservesActiveDraft(t *testing.T) {
	f := newOpsFixture(t)
	// 假 serve 打开会话时推回该会话自身的 ID 与标题（匹配真实 zeta-helper）
	titles := map[string]string{"s1": "修登录页", "s2": "看看日志", "s3": "部署脚本"}
	f.devices.OnChat = func(l *hubtest.ChatLink) {
		l.Connect()
		l.OnCall(func(c hubtest.Call) (json.RawMessage, error) {
			switch c.Method {
			case "conv.open":
				sid := c.Str("session")
				l.PushAll(hubtest.OpenRecorded(c))
				if sid != "" {
					l.Push(`{"type":"conv.state","conv":"` + c.Conv() + `","title":"` + titles[sid] + `"}`)
				}
			case "config.models.read":
				return json.RawMessage(`{}`), nil
			}
			return nil, nil
		})
	}
	for _, item := range []struct{ row, text string }{
		{"修登录页", "进行中草稿"},
		{"看看日志", "普通草稿"},
		{"部署脚本", "正开着要删的草稿"},
	} {
		f.click(t, item.row)
		f.click(t, "消息")
		f.tt.Type(item.text)
	}
	f.app.SaveDrafts()
	if got := diskDraftKeys(t, f); !slices.Equal(got, []string{"s1", "s2", "s3"}) {
		t.Fatalf("初始盘上草稿 %v", got)
	}

	// 1. 删除当前正开着的 s3：内存与盘上草稿一并清空，下一帧也不写回
	f.menu(t, "部署脚本", "删除")
	f.clickNamed(t, "删除", 0)
	f.tt.Frame()
	f.app.SaveDrafts()
	if preview, ok := f.app.chat.RowDraft(hostlink.Session{ID: "s3"}); ok {
		t.Fatalf("已删会话 s3 不应残留内存草稿：%q", preview)
	}
	if got := diskDraftKeys(t, f); !slices.Equal(got, []string{"s1", "s2"}) {
		t.Fatalf("删 s3 后盘上草稿 %v", got)
	}

	// 2. 批量删 s1（核心答 ErrActive）与 s2（成功）：s2 草稿清掉，s1 草稿留在内存与盘上
	f.devices.Handle("sessions.delete", func(_ *hubtest.ChatLink, c hubtest.Call) (json.RawMessage, error) {
		if c.Str("session") == "s1" {
			return nil, hubtest.Refuse("对话正在进行，结束后再删", sessionproto.CodeActive)
		}
		return json.RawMessage(`{}`), nil
	})
	f.ctrlClick(t, "修登录页")
	f.ctrlClick(t, "看看日志")
	f.menu(t, "看看日志", "删除 2 个对话")
	f.clickNamed(t, "删除", 0)
	f.tt.Frame()
	f.click(t, "好")
	f.app.SaveDrafts()

	if _, ok := f.app.chat.RowDraft(hostlink.Session{ID: "s2"}); ok {
		t.Fatal("已删会话 s2 不应残留内存草稿")
	}
	if preview, ok := f.app.chat.RowDraft(hostlink.Session{ID: "s1"}); !ok || preview != "进行中草稿" {
		t.Fatalf("ErrActive 的 s1 草稿应保留：ok=%v preview=%q", ok, preview)
	}
	if got := diskDraftKeys(t, f); !slices.Equal(got, []string{"s1"}) {
		t.Fatalf("批删后盘上应只剩 s1：%v", got)
	}
}

func TestUnarchiveLastSessionDoesNotFlashEmpty(t *testing.T) {
	f := newOpsFixture(t)
	f.menu(t, "部署脚本", "归档")
	f.click(t, "已归档 · 1")
	f.see(t, "部署脚本")
	f.notSee(t, "修登录页")

	// 取消最后一个归档，不额外补帧：当帧就应显示全部对话而非空提示
	if err := f.tt.RightClick("部署脚本"); err != nil {
		t.Fatal(err)
	}
	if err := uitest.ChooseMenuItem(f.tt, "取消归档"); err != nil {
		t.Fatal(err)
	}
	f.tt.Frame()
	if f.app.ops.archived {
		t.Fatal("归档清空后 ops.archived 应已复位为 false")
	}
	f.see(t, "修登录页", "部署脚本")
	f.notSee(t, "暂无归档对话")
}

func TestExplicitMultiSelectAndExitGuards(t *testing.T) {
	f := newOpsFixture(t)
	// 右键「选择」进入显式多选态并默认选中该项，再普通单击另一行切换勾选而不打开对话
	f.menu(t, "看看日志", "选择")
	if !f.app.ops.selecting() || len(f.app.chosen()) != 1 {
		t.Fatalf("右键选择后状态不对：selecting=%v chosen=%d", f.app.ops.selecting(), len(f.app.chosen()))
	}
	f.see(t, "已选 1 个")
	f.click(t, "部署脚本")
	if f.hub.Conv(f.hub.ForegroundID()) != nil {
		t.Fatal("多选态单击会话不应打开对话")
	}
	if len(f.app.chosen()) != 2 {
		t.Fatalf("单击加选后应选中 2 个，实际 %d", len(f.app.chosen()))
	}
	f.click(t, "全选")
	if len(f.app.chosen()) != 3 {
		t.Fatalf("点顶栏全选后应选中 3 个，实际 %d", len(f.app.chosen()))
	}
	f.click(t, "全不选")
	if !f.app.ops.selecting() || len(f.app.chosen()) != 0 {
		t.Fatalf("点全不选后应留在 0 选中的多选态：selecting=%v chosen=%d", f.app.ops.selecting(), len(f.app.chosen()))
	}
	f.see(t, "选择对话")
	// selectRange 传入不在可见列表的 key 不崩溃
	f.app.selectRange("missing-key")
	// 收起侧栏自动退出多选
	f.app.toggleSidebar()
	tester.Refresh(f.tt)
	if f.app.ops.selecting() {
		t.Fatal("收起侧栏后未退出多选")
	}
	f.app.toggleSidebar()
	tester.Refresh(f.tt)

	// 多选态仅选 1 项时经单条右键归档，完成后退出多选而不停留在 0 选中状态
	f.menu(t, "部署脚本", "选择")
	f.menu(t, "部署脚本", "归档")
	if f.app.ops.selecting() {
		t.Fatal("多选态单条归档最后选中项后未退出多选")
	}

	// 搜索态进入多选后通过 openSession（快捷键切换）打开会话：退出多选且同步清空 hub.Query
	f.app.query = "日志"
	f.app.layout.searchOpen = true
	tester.Refresh(f.tt)
	f.menu(t, "看看日志", "选择")
	if !f.hub.Searching() || !f.app.ops.selecting() {
		t.Fatalf("预期处于搜索多选态：searching=%v selecting=%v", f.hub.Searching(), f.app.ops.selecting())
	}
	f.app.openSession(f.app.visible()[0])
	tester.Refresh(f.tt)
	if f.app.ops.selecting() || f.hub.Searching() {
		t.Fatalf("openSession 后应退出多选并清空搜索：selecting=%v searching=%v query=%q", f.app.ops.selecting(), f.hub.Searching(), f.hub.Query())
	}
}

func (f *fixture) clickRowWith(t *testing.T, mods ui.Modifiers, title string) {
	t.Helper()
	r := f.rowBox(t, title)
	p := r.Center()
	f.tt.Press(p, mods)
	f.tt.Release(p)
}

func TestSessionMenuShortcutTargets(t *testing.T) {
	f := newOpsFixture(t)
	f.click(t, "修登录页")
	for _, title := range []string{"修登录页", "看看日志"} {
		if err := f.tt.RightClick(title); err != nil {
			t.Fatal(err)
		}
		f.tt.Frame()
		for _, key := range []string{"Ctrl+Alt+P", "Ctrl+Alt+R", "Ctrl+Alt+L", "Ctrl+Shift+A"} {
			if shown := slices.Contains(f.tt.Texts(), key); shown != (title == "修登录页") {
				t.Errorf("%s 菜单里 %s 的显示状态为 %t", title, key, shown)
			}
		}
		uitest.CloseMenu(f.tt)
	}
	f.tt.Resize(496, 700)
	f.tt.Frame()
	f.tt.Key(ui.Cmd, ui.KeyB)
	if err := f.tt.RightClick("修登录页"); err != nil {
		t.Fatal(err)
	}
	f.tt.Frame()
	if slices.Contains(f.tt.Texts(), "Ctrl+Alt+L") || !slices.Contains(uitest.MenuItems(f.tt), "复制对话链接") {
		t.Fatal("窄窗中仍提示了隐藏对话的快捷键或丢失行操作")
	}
}

func TestArchiveCanReturnAfterZoom(t *testing.T) {
	f := newOpsFixture(t)
	f.menu(t, "部署脚本", "归档")
	f.click(t, "已归档 · 1")
	f.tt.Resize(960, 720)
	f.app.setZoom(200)
	tester.Refresh(f.tt)
	f.click(t, locales.LayoutShowSidebar())
	f.click(t, locales.SessionBackToAll())
	f.see(t, "修登录页")
	f.click(t, locales.SidebarZetaMenu())
	f.clickMenuItem(t, locales.SessionArchive())
	f.see(t, "部署脚本", locales.SessionBackToAll())
}

func TestPinUnlistedNewChat(t *testing.T) {
	f := newOpsFixture(t)
	f.newChat(t)
	f.devices.TakeCalls("sessions.")

	const newSID = "09bcfb16-001c-4fa7-914e-cd4d77baecff"
	f.push(`"full":true,"session":"` + newSID + `","harness":"agy","title":"分析 Zeta 运行日志警告","cwd":"/home/box/web","busy":true`)

	f.see(t, "分析 Zeta 运行日志警告")
	f.menu(t, "分析 Zeta 运行日志警告", "置顶")
	f.notSee(t, "置顶失败", "bad session id")
	f.see(t, locales.SidebarGroupPinned())
	if got := f.devices.TakeCallStrings("sessions."); !slices.Equal(got, []string{
		f.id + ` sessions.pin {"pinned":true,"session":"` + newSID + `"}`,
	}) {
		t.Fatalf("置顶新对话发出的请求 = %v", got)
	}
	if !f.hub.Pinned(f.app.currentSession()) {
		t.Fatalf("置顶后当前会话未处于置顶态：%+v", f.app.currentSession())
	}
}
