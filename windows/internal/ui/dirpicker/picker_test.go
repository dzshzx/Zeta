package dirpicker

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"testing"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/hub"
	hubpicker "github.com/dzshzx/Zeta/hub/dirpicker"
	"github.com/dzshzx/Zeta/hub/hubtest"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest/hubfix"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest/tester"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func stubDirListings(d *hubtest.Devices, listings map[string]coreapi.Listing, errs map[string]error) {
	d.Handle("files.ls", func(_ *hubtest.ChatLink, c hubtest.Call) (json.RawMessage, error) {
		p := c.Str("path")
		if err := errs[p]; err != nil {
			return nil, err
		}
		if err := errs[""]; err != nil {
			return nil, err
		}
		if l, ok := listings[p]; ok {
			dirsOnly, _ := c.Params["dirs_only"].(bool)
			return hubtest.ListingReply(p, l, dirsOnly)
		}
		return nil, hubtest.Refuse("no such directory", coreapi.FileMissing)
	})
}

type pickerFixture struct {
	devices  *hubtest.Devices
	hub      *hub.Hub
	hostID   string
	dlg      Dialog
	tt       *ui.Tester
	accepted []string
	askSaved [][2]string
}

func newPickerFixture(t *testing.T) *pickerFixture {
	t.Helper()
	d, h := hubfix.Hub(t)
	h.Start()
	x := hubfix.AddHosts(t, h, d, "box")[0]
	h.ApplyCoreSettings(x.ID, sessionproto.CoreSettings{
		DefaultHarness: sessionproto.HarnessAgy,
		AutoTitle:      true,
		DefaultCwd:     "/home/box/work",
		IdleMinutes:    10,
	})
	f := &pickerFixture{devices: d, hub: h, hostID: x.ID}
	f.tt = tester.New(t, func() {
		ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill))
		f.dlg.View()
	}, 900, 720)
	return f
}

func (f *pickerFixture) open(mode hubpicker.Mode, current string) {
	f.dlg.Open(Options{
		Hub:      f.hub,
		HostID:   f.hostID,
		Title:    func() string { return "工作目录" },
		Summary:  func() string { return "「box」上的目录" },
		Mode:     mode,
		Current:  current,
		Async:    func(work func() func()) { work()() },
		OnAccept: func(p string) { f.accepted = append(f.accepted, p) },
		OnAskSave: func(p, why string) {
			f.askSaved = append(f.askSaved, [2]string{p, why})
		},
	})
	tester.Refresh(f.tt)
}

func (f *pickerFixture) typePath(t *testing.T, p string) {
	t.Helper()
	uitest.ClickRole(t, f.tt, ui.RoleTextField, "目录路径")
	f.tt.Key(ui.Cmd, ui.KeyA)
	f.tt.Type(p)
	f.tt.Frame()
}

func TestBrowseShortcutsAndHiddenToggle(t *testing.T) {
	f := newPickerFixture(t)
	f.devices.Push(f.hostID, hostlink.SessionsUpdate{Full: true, Upsert: []hostlink.Session{
		{ID: "s1", Title: "1", Cwd: "/home/box/work", Updated: 900}, // 与默认目录重复，不列
		{ID: "s2", Title: "2", Cwd: "/srv/a/app", Updated: 800},     // 重名：a/app
		{ID: "s3", Title: "3", Cwd: "/srv/b/app", Updated: 700},     // 重名：b/app
		{ID: "s4", Title: "4", Cwd: "/opt/zeta", Updated: 600},
	}})
	stubDirListings(f.devices, map[string]coreapi.Listing{
		"/home/box/work": {
			Path: "/home/box/work",
			Entries: []coreapi.DirEntry{
				{Name: ".git", Dir: true},
				{Name: "Zeta", Dir: true},
				{Name: "notes", Dir: true, Target: "/mnt/data/notes"},
			},
		},
		"/home/box/work/Zeta": {
			Path:    "/home/box/work/Zeta",
			Entries: []coreapi.DirEntry{{Name: "windows", Dir: true}},
		},
		"/": {
			Path:    "/",
			Entries: []coreapi.DirEntry{{Name: "home", Dir: true}, {Name: "srv", Dir: true}},
		},
	}, nil)

	f.open(hubpicker.ModeNewChat, "/home/box/work")
	uitest.See(t, f.tt, "默认目录", "主目录", "根目录", "a/app", "b/app", "zeta", "Zeta", "notes", "→ /mnt/data/notes")
	uitest.NotSee(t, f.tt, ".git")

	// 打开「显示隐藏文件夹」：不重新发请求，立即露出 .git
	uitest.Press(t, f.tt, "显示隐藏文件夹")
	uitest.See(t, f.tt, ".git")

	// 单击文件夹直接进入
	uitest.Click(t, f.tt, "Zeta")
	uitest.See(t, f.tt, "windows")
	if f.dlg.State().Path != "/home/box/work/Zeta" {
		t.Fatalf("path = %q", f.dlg.State().Path)
	}

	// 点左上角「上级目录」回到 /home/box/work
	uitest.Press(t, f.tt, "上级目录")
	if f.dlg.State().Path != "/home/box/work" {
		t.Fatalf("after up: %q", f.dlg.State().Path)
	}

	// 点「根目录」快捷入口：到 / 后不显示「上级目录」按钮
	uitest.Click(t, f.tt, "根目录")
	if f.dlg.State().Path != "/" {
		t.Fatalf("after root: %q", f.dlg.State().Path)
	}
	if _, ok := f.tt.AccessByRole(ui.RoleButton, "上级目录"); ok {
		t.Fatal("根目录 / 不应显示上级目录按钮")
	}

	// 关闭后重新打开：「显示隐藏文件夹」恢复默认关
	f.dlg.Close()
	f.open(hubpicker.ModeNewChat, "/home/box/work")
	uitest.NotSee(t, f.tt, ".git")
}

func TestFiveStatesAndConfirm(t *testing.T) {
	f := newPickerFixture(t)
	listings := map[string]coreapi.Listing{
		"/home/box/work": {
			Path:      "/home/box/work",
			Entries:   []coreapi.DirEntry{{Name: "alpha", Dir: true}},
			Total:     2500,
			Truncated: true,
		},
		"/home/box": {
			Path:    "/home/box",
			Entries: []coreapi.DirEntry{{Name: "work", Dir: true}},
		},
	}
	stubDirListings(f.devices, listings, nil)

	// 1. 超过 2000 项截断态：末尾提示行 + 按钮可用
	f.open(hubpicker.ModeDefaultCwd, "/home/box/work")
	uitest.See(t, f.tt, "alpha", "仅显示前 2000 个文件夹，可直接输入路径")
	if a, _ := f.tt.AccessByRole(ui.RoleButton, "使用此目录"); a.Disabled {
		t.Fatal("截断态「使用此目录」应可用")
	}

	// 2. 输入未提交态：「前往」出现、按钮置灰、DimList 为真
	f.typePath(t, "/srv/typing")
	uitest.See(t, f.tt, "前往")
	if !f.dlg.State().DimList() {
		t.Fatal("输入中列表应变淡")
	}
	if a, _ := f.tt.AccessByRole(ui.RoleButton, "使用此目录"); !a.Disabled {
		t.Fatal("输入中「使用此目录」应置灰")
	}

	// 3. 进不去态（不存在/无权限）：列表位置红字写原因、按钮置灰、上级目录可点
	stubDirListings(f.devices, listings, map[string]error{"/home/box/secret": hubtest.Refuse("denied", coreapi.FileDenied)})
	f.typePath(t, "/home/box/secret")
	uitest.Click(t, f.tt, "前往")
	uitest.See(t, f.tt, "无权限访问「box」上的 /home/box/secret")
	if a, _ := f.tt.AccessByRole(ui.RoleButton, "使用此目录"); !a.Disabled {
		t.Fatal("进不去时「使用此目录」应置灰")
	}
	uitest.Press(t, f.tt, "上级目录")
	if f.dlg.State().Path != "/home/box" {
		t.Fatalf("进不去时点上级应退回 /home/box，实得 %q", f.dlg.State().Path)
	}

	// 4. 连不上态：原因 + 重试 + 提示，按钮仍可用；点重试恢复正常
	f.devices.FailMethod("files.ls", context.DeadlineExceeded)
	uitest.Click(t, f.tt, "默认目录")
	uitest.See(t, f.tt, "「box」无响应（超时）", "重试", "无法浏览时仍可直接输入路径")
	if a, _ := f.tt.AccessByRole(ui.RoleButton, "使用此目录"); a.Disabled {
		t.Fatal("连不上时「使用此目录」应可用")
	}
	stubDirListings(f.devices, listings, nil)
	uitest.Click(t, f.tt, "重试")
	uitest.See(t, f.tt, "alpha")

	// 5. 正常选定确认
	uitest.Click(t, f.tt, "使用此目录")
	if f.dlg.IsOpen() || len(f.accepted) != 1 || f.accepted[0] != "/home/box/work" {
		t.Fatalf("确认后：open=%v accepted=%v", f.dlg.IsOpen(), f.accepted)
	}
}

func TestStaleCallbackDroppedAfterDialogZeroReset(t *testing.T) {
	f := newPickerFixture(t)
	stubDirListings(f.devices, map[string]coreapi.Listing{
		"/home/box/a": {Path: "/home/box/a", Entries: []coreapi.DirEntry{{Name: "from-a", Dir: true}}},
		"/home/box/b": {Path: "/home/box/b", Entries: []coreapi.DirEntry{{Name: "from-b", Dir: true}}},
	}, nil)
	var pending []func()
	async := func(work func() func()) {
		done := work()
		pending = append(pending, done)
	}
	f.dlg.Open(Options{
		Hub: f.hub, HostID: f.hostID, Mode: hubpicker.ModeNewChat, Current: "/home/box/a",
		Async: async, OnAccept: func(p string) { f.accepted = append(f.accepted, p) },
	})
	staleLoad := pending[0]
	pending = nil

	// 模拟外层结构体被整块值重建（Dialog.gen 归零），再立刻打开另一个目录（gen 重新变为 1）
	f.dlg = Dialog{}
	f.dlg.Open(Options{
		Hub: f.hub, HostID: f.hostID, Mode: hubpicker.ModeNewChat, Current: "/home/box/b",
		Async: async, OnAccept: func(p string) { f.accepted = append(f.accepted, p) },
	})
	// 旧回调先到也不应污染新打开的 state
	staleLoad()
	if !f.dlg.State().Loading || len(f.dlg.State().Entries) != 0 {
		t.Fatalf("归零重建后的旧列目录回调应被丢弃，实得 loading=%v entries=%+v", f.dlg.State().Loading, f.dlg.State().Entries)
	}
	pending[0]()
	if f.dlg.State().Path != "/home/box/b" || len(f.dlg.State().Entries) != 1 || f.dlg.State().Entries[0].Name != "from-b" {
		t.Fatalf("新回调应正常生效，实得 path=%q entries=%+v", f.dlg.State().Path, f.dlg.State().Entries)
	}
}

func TestPathBarEnterSubmitsLoad(t *testing.T) {
	f := newPickerFixture(t)
	stubDirListings(f.devices, map[string]coreapi.Listing{
		"/home/box/work": {Path: "/home/box/work", Entries: []coreapi.DirEntry{{Name: "initial", Dir: true}}},
		"/srv/entered":   {Path: "/srv/entered", Entries: []coreapi.DirEntry{{Name: "loaded-by-enter", Dir: true}}},
	}, nil)
	f.open(hubpicker.ModeNewChat, "/home/box/work")
	// 打开弹窗后自动聚焦路径输入框，直接全选输入并 Enter 前往
	f.tt.Key(ui.Cmd, ui.KeyA)
	f.tt.Type("/srv/entered")
	f.tt.Frame()
	f.tt.Key(0, ui.KeyEnter)
	f.tt.Frame()
	if f.dlg.State().Path != "/srv/entered" {
		t.Fatalf("路径栏按 Enter 应加载 /srv/entered，实得 %q", f.dlg.State().Path)
	}
	uitest.See(t, f.tt, "loaded-by-enter")
	// 提交同一目录的另一种写法时，输入框也应换回规整后的路径。
	f.typePath(t, "/srv/entered/./")
	f.tt.Key(0, ui.KeyEnter)
	if got := f.tt.TextInputState().Text; got != "/srv/entered" {
		t.Fatalf("提交后路径栏显示 %q", got)
	}
	// 路径已加载且未修改时，再按 Enter 确认选定
	f.tt.Key(0, ui.KeyEnter)
	f.tt.Frame()
	if f.dlg.IsOpen() || len(f.accepted) != 1 || f.accepted[0] != "/srv/entered" {
		t.Fatalf("确认后：open=%v accepted=%v", f.dlg.IsOpen(), f.accepted)
	}
}

// 几何回归：上级目录键与路径输入框同为 34 DIP 并垂直居中对齐；快捷芯片左缘对齐且留出 10 DIP 间距；无快捷目录时路径栏与列表卡片保留 10 DIP 间距。
func TestDirPickerGeometryAlignment(t *testing.T) {
	f := newPickerFixture(t)
	stubDirListings(f.devices, map[string]coreapi.Listing{
		"/home/box/work": {
			Path:    "/home/box/work",
			Entries: []coreapi.DirEntry{{Name: "Zeta", Dir: true}},
		},
	}, nil)

	f.open(hubpicker.ModeNewChat, "/home/box/work")

	up, ok := f.tt.AccessByRole(ui.RoleButton, "上级目录")
	if !ok {
		t.Fatalf("未找到上级目录按钮：%q", f.tt.Texts())
	}
	if math.Abs(float64(up.Bounds.H-widget.ControlLG)) > 0.5 {
		t.Errorf("上级目录按钮高度 = %.1f，应为 %.0f（与 InputWithEnd 等高）", up.Bounds.H, widget.ControlLG)
	}
	in, ok := f.tt.AccessByRole(ui.RoleTextField, "目录路径")
	if !ok {
		t.Fatalf("未找到目录路径输入框：%q", f.tt.Texts())
	}
	upCenter := up.Bounds.Y + up.Bounds.H/2
	inCenter := in.Bounds.Y + in.Bounds.H/2
	if math.Abs(float64(upCenter-inCenter)) > 1 {
		t.Errorf("上级目录按钮中心 %.1f 与路径输入框中心 %.1f 未对齐", upCenter, inCenter)
	}

	chip, ok := f.tt.AccessByRole(ui.RoleButton, "默认目录")
	if !ok {
		t.Fatalf("未找到默认目录快捷入口：%q", f.tt.Texts())
	}
	if math.Abs(float64(chip.Bounds.X-up.Bounds.X)) > 1 {
		t.Errorf("快捷入口左缘 %.1f 与上级目录按钮左缘 %.1f 未对齐", chip.Bounds.X, up.Bounds.X)
	}
	if gap := chip.Bounds.Y - (up.Bounds.Y + up.Bounds.H); math.Abs(float64(gap-10)) > 1 {
		t.Errorf("快捷入口距路径栏间距 = %.1f，应为 10", gap)
	}

	// 清空快捷入口：路径栏底边到列表首行顶边应包含 10 DIP 外间距 + 6 DIP 列表上内边距（>= 15 DIP），不能 0 DIP 粘连。
	f.dlg.State().Shortcuts = nil
	tester.Refresh(f.tt)
	up, _ = f.tt.AccessByRole(ui.RoleButton, "上级目录")
	row, ok := f.tt.AccessByRole(ui.RoleButton, "Zeta")
	if !ok {
		t.Fatalf("未找到目录行 Zeta：%q", f.tt.Texts())
	}
	if gap := row.Bounds.Y - (up.Bounds.Y + up.Bounds.H); gap < 15 {
		t.Errorf("无快捷目录时路径栏与列表首行间距过小：gap=%.1f（期望 >= 15，含 10 DIP 外间距与 6 DIP 列表内边距）", gap)
	}
}

func TestDirPickerCompactWindowKeepsFooterVisible(t *testing.T) {
	f := newPickerFixture(t)
	stubDirListings(f.devices, map[string]coreapi.Listing{
		"/home/box/work": {
			Path:    "/home/box/work",
			Entries: []coreapi.DirEntry{{Name: "Zeta", Dir: true}},
		},
	}, nil)
	f.tt.SetTitleBar(uitest.WindowTitleBar)
	for i, size := range []ui.Size{{Width: 500, Height: 460}, {Width: 480, Height: 320}, {Width: 360, Height: 240}} {
		f.tt.Resize(size.Width, size.Height)
		f.open(hubpicker.ModeNewChat, "/home/box/work")
		dialog, ok := f.tt.AccessByRole(ui.RoleDialog, "")
		if !ok || dialog.Bounds.Y < uitest.WindowTitleBar.Bottom || dialog.Bounds.Y+dialog.Bounds.H > size.Height {
			t.Fatalf("窗口 %v，弹窗 %v 未避开标题栏或底边", size, dialog.Bounds)
		}
		_, button := f.tt.AccessByRole(ui.RoleButton, "使用此目录")
		r, ok := f.tt.Find("使用此目录")
		if !ok || !button || r.Empty() || r.X+r.W > dialog.Bounds.X+dialog.Bounds.W || r.Y+r.H > dialog.Bounds.Y+dialog.Bounds.H {
			t.Fatalf("窗口 %v，确认按钮 %v 越出弹窗 %v", size, r, dialog.Bounds)
		}
		if row, ok := f.tt.Find("Zeta"); !ok || row.Y+row.H/2 >= r.Y {
			t.Fatalf("窗口 %v，首行 %v 被操作栏遮住", size, row)
		}
		f.tt.ClickAt(r.Center())
		f.tt.Frame()
		if len(f.accepted) != i+1 || f.accepted[i] != "/home/box/work" {
			t.Fatalf("窗口 %v 无法确认目录：%v", size, f.accepted)
		}
	}
}

func TestCompactPickerCanRetryTimeout(t *testing.T) {
	f := newPickerFixture(t)
	f.tt.SetTitleBar(uitest.WindowTitleBar)
	f.tt.Resize(360, 240)
	f.devices.FailMethod("files.ls", context.DeadlineExceeded)
	f.open(hubpicker.ModeNewChat, "/home/box/work")
	uitest.See(t, f.tt, "「box」无响应（超时）")
	stubDirListings(f.devices, map[string]coreapi.Listing{
		"/home/box/work": {Path: "/home/box/work", Entries: []coreapi.DirEntry{{Name: "Zeta", Dir: true}}},
	}, nil)
	area, ok := f.tt.AccessByRole(ui.RoleScroll, "工作目录")
	if !ok || area.Bounds.Empty() {
		t.Fatal("离线说明没有可滚动区域")
	}
	f.tt.Scroll(area.Bounds.Center(), 0, 1000)
	retry, ok := f.tt.Find("重试")
	if !ok || retry.Empty() || retry.Y < area.Bounds.Y || retry.Y+retry.H > area.Bounds.Y+area.Bounds.H {
		t.Fatalf("重试按钮 %v 在滚动区 %v 外", retry, area.Bounds)
	}
	f.tt.ClickAt(retry.Center())
	f.tt.Frame()
	uitest.See(t, f.tt, "Zeta")
}

func TestDirPickerHiddenToggleAtTopKeepsHiddenEntriesInView(t *testing.T) {
	f := newPickerFixture(t)
	entries := make([]coreapi.DirEntry, 0, 32)
	entries = append(entries,
		coreapi.DirEntry{Name: ".alpha", Dir: true},
		coreapi.DirEntry{Name: ".git", Dir: true},
	)
	for i := range 30 {
		entries = append(entries, coreapi.DirEntry{Name: fmt.Sprintf("dir-%02d", i), Dir: true})
	}
	stubDirListings(f.devices, map[string]coreapi.Listing{
		"/home/box/work": {Path: "/home/box/work", Entries: entries},
	}, nil)

	f.open(hubpicker.ModeNewChat, "/home/box/work")
	uitest.NotSee(t, f.tt, ".alpha", ".git")
	if _, ok := f.tt.AccessByRole(ui.RoleButton, "dir-29"); ok {
		t.Fatal("目录列表未形成可滚动溢出：打开时 dir-29 已在树中")
	}
	dlg, ok := f.tt.AccessByRole(ui.RoleDialog, "")
	if !ok || dlg.Bounds.Empty() {
		t.Fatalf("未找到目录选择器对话框：%v", f.tt.Texts())
	}
	first, ok := f.tt.AccessByRole(ui.RoleButton, "dir-00")
	if !ok || first.Bounds.Empty() {
		t.Fatalf("未找到首行 dir-00：%v", f.tt.Texts())
	}
	viewport := ui.Rect{
		X: dlg.Bounds.X + widget.DialogPadding,
		Y: first.Bounds.Y - 6,
		W: dlg.Bounds.W - 2*widget.DialogPadding,
		H: listBoxHeight,
	}
	for _, a := range f.tt.AccessAll() {
		if (a.Role == ui.RoleList || a.Role == ui.RoleScroll) && !a.Bounds.Empty() && a.Bounds.Contains(first.Bounds.Center()) {
			viewport = a.Bounds
			break
		}
	}
	if first.UnclippedBounds.Intersect(viewport) != first.UnclippedBounds {
		t.Fatalf("切换前 dir-00(%v) 不在目录列表视口 %v 内", first.UnclippedBounds, viewport)
	}

	uitest.Press(t, f.tt, "显示隐藏文件夹")

	inView := func(name string) ui.Rect {
		t.Helper()
		a, ok := f.tt.AccessByRole(ui.RoleButton, name)
		if !ok {
			t.Errorf("显示隐藏文件夹后未找到目录行 %q（视口 %v）", name, viewport)
			return ui.Rect{}
		}
		if a.Bounds.Empty() || a.UnclippedBounds.Empty() || a.UnclippedBounds.Intersect(viewport) != a.UnclippedBounds {
			t.Errorf("目录行 %q 未完整落在目录列表视口 %v 内（Bounds=%v, UnclippedBounds=%v）", name, viewport, a.Bounds, a.UnclippedBounds)
			return a.UnclippedBounds
		}
		return a.UnclippedBounds
	}
	alpha := inView(".alpha")
	git := inView(".git")
	dir00 := inView("dir-00")
	if !alpha.Empty() && !git.Empty() && !dir00.Empty() && !(alpha.Y < git.Y && git.Y < dir00.Y) {
		t.Errorf("目录行纵坐标顺序错误：.alpha=%v .git=%v dir-00=%v", alpha, git, dir00)
	}
}
