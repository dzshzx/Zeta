package widget

import (
	"bytes"
	"image"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest/tester"
	"github.com/dzshzx/Zeta/windows/internal/ui/viewstate"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func cropRGBA(img *image.RGBA, r ui.Rect) []byte {
	b := image.Rect(int(r.X)+1, int(r.Y)+1, int(r.X+r.W)-1, int(r.Y+r.H)-1).Intersect(img.Bounds())
	if b.Empty() {
		return nil
	}
	out := make([]byte, 0, b.Dx()*b.Dy()*4)
	for y := b.Min.Y; y < b.Max.Y; y++ {
		off := img.PixOffset(b.Min.X, y)
		out = append(out, img.Pix[off:off+b.Dx()*4]...)
	}
	return out
}

func assertDisabledControl(t *testing.T, tt *ui.Tester, name string, box ui.Rect, clicks *int) {
	t.Helper()
	tt.MoveTo(ui.Point{X: 1, Y: 1})
	base := cropRGBA(tt.Image(), box)
	if len(base) == 0 {
		t.Fatalf("%s 裁剪区域为空：%v", name, box)
	}

	center := box.Center()
	tt.MoveTo(center)
	if got := tt.Cursor(); got != s.CursorDefault {
		t.Errorf("%s 禁用态悬停光标 = %v，应为 %v", name, got, s.CursorDefault)
	}
	if hovered := cropRGBA(tt.Image(), box); !bytes.Equal(base, hovered) {
		t.Errorf("%s 禁用态悬停时渲染像素发生变化（不应触发悬停高亮）", name)
	}

	tt.PressButton(center, 0, 1)
	if pressed := cropRGBA(tt.Image(), box); !bytes.Equal(base, pressed) {
		t.Errorf("%s 禁用态按下时渲染像素发生变化（不应触发按下高亮）", name)
	}
	tt.ReleaseButton(center, 0)

	before := *clicks
	tt.ClickAt(center)
	if *clicks != before {
		t.Errorf("%s 禁用态点击仍触发了回调（点击次数 %d -> %d）", name, before, *clicks)
	}
}

func TestDisabledControlsCursorHoverAndClick(t *testing.T) {
	var copiedAt time.Time
	swVal := false
	segVal := 0
	clicks := 0
	hit := func() { clicks++ }

	tt := tester.New(t, func() {
		k := Of()
		ui.Row().Style(s.Width(s.Fill), s.Padding(12), s.Gap(16)).Children(func() {
			ui.Column().Style(s.Width(320), s.Gap(6), s.Align(s.Start)).Children(func() {
				PrimaryButton("主按钮").Disabled(true).OnClick(hit)
				SmallPrimaryButton("小主按钮").Disabled(true).OnClick(hit)
				SmallButton("次按钮").Disabled(true).OnClick(hit)
				SmallDangerButton("危险按钮").Disabled(true).OnClick(hit)
				DialogButton("对话框按钮", Recommend).Disabled(true).OnClick(hit)
				TextButton("文字按钮").Disabled(true).OnClick(hit)
				CopyButton(&copiedAt, "复制按钮", "abc").Disabled(true)
				FilterChip("筛选未选", false).Disabled(true).OnClick(hit)
				FilterChip("筛选已选", true).Disabled(true).OnClick(hit)
				FloatingButton(IconArrowDown, "回到底部").Disabled(true).OnClick(hit)
				Choice("单选选项", "说明", MarkRadio, false).Disabled(true).OnClick(hit)
				NavItem(IconFolder, "导航行", "", false).Disabled(true).OnClick(hit)
				NavItem(IconFolder, "选中导航行", "⌘N", true).Disabled(true).OnClick(hit)
				SidebarAction(ui.ButtonBase(), IconPlus, "侧栏动作").Disabled(true).OnClick(hit)
			})
			ui.Column().Style(s.Width(320), s.Gap(8), s.Align(s.Start)).Children(func() {
				ui.Row().Style(s.Gap(6)).Children(func() {
					IconButton(IconClose, "图标按钮").Disabled(true).OnClick(hit)
					ToggleIconButton(IconWrapText, "开关图标", true).Disabled(true).OnClick(hit)
					FlatButton(IconMore, "圆钮", FlatMD).Disabled(true).OnClick(hit)
					FlatToggleButton(IconWrapText, "圆开关", FlatToolbar, true).Disabled(true).OnClick(hit)
					CopyIconButton(&copiedAt, "复制图标", func() string { return "abc" }).Disabled(true)
					FlatCopyButton(&copiedAt, "圆复制", func() string { return "abc" }, FlatSM).Disabled(true)
					SendButton("发送").Disabled(true).OnClick(hit)
					StopButton("停止").Disabled(true).OnClick(hit)
					BarIcon(ui.ButtonBase(), IconPlus, "工具栏图标").Disabled(true).OnClick(hit)
				})
				BarChoice(ui.ButtonBase(), "模型选择", "Claude", func(c s.Color) {
					ui.Icon(IconOK).Style(s.Width(BarIconSize), s.Height(BarIconSize), barInk(c))
				}).Disabled(true).OnClick(hit)
				Switch(&swVal).Label("开关控件").Disabled(true).OnChange(hit)
				SelectMenu("sel", "选择器", []string{"甲", "乙"}, 0, true, func(int) { clicks++ })
				Segmented("seg", "分段切换", &segVal, "甲段", "乙段").Disabled(true).OnChange(hit)
				ui.Box().Disabled(true).Style(s.Width(s.Fill)).Children(func() {
					TabBar(0, []TabItem{{Key: "t1", Label: "页签一"}, {Key: "t2", Label: "页签二"}}, func(int) { clicks++ })
				})
				// 验证颜色对比不会把纯白底误判：背景保持 k.BG。
				_ = k
			})
		})
	}, 720, 720)
	tt.Frame()

	for _, name := range []string{
		"主按钮", "小主按钮", "次按钮", "危险按钮", "对话框按钮", "文字按钮",
		"复制按钮", "筛选未选", "筛选已选", "回到底部", "单选选项", "导航行", "选中导航行", "侧栏动作",
		"图标按钮", "开关图标", "圆钮", "圆开关", "复制图标", "圆复制", "发送", "停止",
		"工具栏图标", "模型选择", "开关控件", "选择器", "甲段", "乙段", "页签一", "页签二",
	} {
		box, ok := tt.Find(name)
		if !ok {
			if a, found := tt.AccessNamed(name); found {
				box, ok = a.Bounds, true
			}
		}
		if !ok {
			t.Fatalf("未找到控件 %q：%q", name, tt.Texts())
		}
		assertDisabledControl(t, tt, name, box, &clicks)
	}
}

func TestSendButtonReactiveDisabledStyle(t *testing.T) {
	ready := ui.NewSignal(false)
	clicks := 0

	tt := tester.New(t, func() {
		ui.Box().Style(s.Padding(24)).Children(func() {
			SendButton("发送消息").Disabled(func() bool { return !ready.Get() }).OnClick(func() { clicks++ })
		})
	}, 160, 120)
	tt.Frame()

	box, ok := tt.Find("发送消息")
	if !ok {
		t.Fatal("未找到发送消息按钮")
	}
	assertDisabledControl(t, tt, "发送消息(禁用)", box, &clicks)
	disabledImg := cropRGBA(tt.Image(), box)

	ready.Set(true)
	tt.Frame()
	enabledImg := cropRGBA(tt.Image(), box)
	if bytes.Equal(disabledImg, enabledImg) {
		t.Fatal("发送按钮启用后外观应由浅灰切换为可发送主色")
	}
	tt.MoveTo(ui.Point{X: 1, Y: 1})
	tt.MoveTo(box.Center())
	if got := tt.Cursor(); got != s.CursorPointer {
		t.Errorf("启用后悬停发送按钮光标 = %v，应为 %v", got, s.CursorPointer)
	}
	tt.ClickAt(box.Center())
	if clicks != 1 {
		t.Errorf("启用后点击发送按钮应触发 1 次，实际 %d", clicks)
	}

	ready.Set(false)
	tt.Frame()
	assertDisabledControl(t, tt, "发送消息(再次禁用)", box, &clicks)
}

func TestDisabledMenuItemsCursorAndFocusHighlight(t *testing.T) {
	dynDisabled := ui.NewSignal(false)
	clicks := 0
	hit := func() { clicks++ }

	tt := tester.New(t, func() {
		ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(20)).Children(func() {
			MenuButton(func(tr ui.Element) {
				tr.Label("展开菜单").Style(s.Width(90), s.Height(32))
			}, func(m *Menu) {
				m.Add(Entry{Label: "Entry禁用", Disabled: true}).OnClick(hit)
				m.Item("Item链式禁用").Disabled(true).OnClick(hit)
				m.Choice("Choice链式禁用", true).Disabled(true).OnClick(hit)
				m.Pick(IconFolder, "Pick链式禁用", false).Disabled(true).OnClick(hit)
				m.Toggle(IconBolt, "Toggle链式禁用", true).Disabled(true).OnClick(hit)
				m.Check(CheckEntry{Label: "Check禁用", Hint: "副说明", On: true, Disabled: true}).OnClick(hit)
				m.Item("动态禁用项").Disabled(dynDisabled.Get).OnClick(hit)
			})
		})
	}, 360, 420)
	tt.Frame()

	if err := tt.Click("展开菜单"); err != nil {
		t.Fatalf("展开菜单失败：%v", err)
	}
	tt.Frame()

	for _, name := range []string{
		"Entry禁用", "Item链式禁用", "Choice链式禁用", "Pick链式禁用", "Toggle链式禁用", "Check禁用",
	} {
		box, ok := tt.Find(name)
		if !ok {
			t.Fatalf("未找到菜单项 %q：%q", name, tt.Texts())
		}
		assertDisabledControl(t, tt, name, box, &clicks)
	}

	dynBox, ok := tt.Find("动态禁用项")
	if !ok {
		t.Fatal("未找到动态禁用项")
	}
	tt.MoveTo(ui.Point{X: 1, Y: 1})
	idleDyn := cropRGBA(tt.Image(), dynBox)
	tt.MoveTo(dynBox.Center())
	if got := tt.Cursor(); got != s.CursorPointer {
		t.Errorf("启用态菜单项光标 = %v，应为 %v", got, s.CursorPointer)
	}
	hoveredDyn := cropRGBA(tt.Image(), dynBox)
	if bytes.Equal(idleDyn, hoveredDyn) {
		t.Error("启用态悬停菜单项应出现高亮底色")
	}

	// 动态切换为禁用后：当前即便曾获焦点，材质拦截立即去掉高亮；重新悬停也不呈现手型光标或悬停/按下高亮。
	dynDisabled.Set(true)
	tt.Frame()
	if got := cropRGBA(tt.Image(), dynBox); bytes.Equal(hoveredDyn, got) {
		t.Error("动态禁用菜单项后不应继续保留焦点/悬停高亮底色")
	}
	assertDisabledControl(t, tt, "动态禁用项", dynBox, &clicks)
}

func TestDisabledInputsAndListRowCursor(t *testing.T) {
	v1, v2, v3, v4, pw := "a", "b", "c", "d", "secret"
	showPw := false
	clicks := 0

	tt := tester.New(t, func() {
		ui.Column().Style(s.Width(s.Fill), s.Padding(16), s.Gap(10)).Children(func() {
			Input(&v1).Label("单行输入").Disabled(true)
			TextArea(&v2, 2, 3).Label("多行输入").Disabled(true)
			SearchField(&v3, "搜索输入", nil).Disabled(true)
			InputWithEnd("end-in", &v4, "占位", "尾插槽输入", false, nil).Disabled(true)
			PasswordInput("pw-in", &pw, &showPw, "密码输入", "请输入", true)
			Card(func(l *List) {
				l.Row(Row{
					Title:    "禁用列表行",
					Summary:  "禁用行副标题",
					Disabled: true,
					OnClick:  func() { clicks++ },
					End: func() {
						SmallButton("行内子按钮").OnClick(func() { clicks++ })
					},
				})
			})
		})
	}, 460, 520)
	tt.Frame()

	for _, name := range []string{"单行输入", "多行输入", "搜索输入", "尾插槽输入", "密码输入"} {
		a, ok := tt.AccessNamed(name)
		if !ok {
			t.Fatalf("未找到输入框 %q", name)
		}
		tt.MoveTo(a.Bounds.Center())
		if got := tt.Cursor(); got != s.CursorDefault {
			t.Errorf("%s 禁用态光标 = %v，应为 %v", name, got, s.CursorDefault)
		}
		tt.ClickAt(a.Bounds.Center())
		if tt.Focused(name) {
			t.Errorf("%s 禁用态点击后不应获得焦点", name)
		}
	}

	showBtn, ok := tt.Find(locales.AccountsRelayShowKey())
	if !ok {
		t.Fatal("未找到密码显隐按钮")
	}
	assertDisabledControl(t, tt, "密码显隐按钮", showBtn, &clicks)

	for _, rowPart := range []string{"禁用列表行", "禁用行副标题", "行内子按钮"} {
		box, ok := tt.Find(rowPart)
		if !ok {
			t.Fatalf("未找到禁用列表行元素 %q", rowPart)
		}
		assertDisabledControl(t, tt, rowPart, box, &clicks)
	}
}

func TestDisabledParentContainerCascadesCursorAndHover(t *testing.T) {
	groupDisabled := ui.NewSignal(true)
	clicks := 0

	tt := tester.New(t, func() {
		ui.Column().Disabled(viewstate.Bind(groupDisabled.Get)).Style(s.Padding(16), s.Gap(10), s.Align(s.Start)).Children(func() {
			SmallButton("组内按钮").OnClick(func() { clicks++ })
			TabBar(0, []TabItem{{Key: "a", Label: "组内页签"}}, func(int) { clicks++ })
			var val = "hi"
			Input(&val).Label("组内输入框")
		})
	}, 360, 240)
	tt.Frame()

	for _, name := range []string{"组内按钮", "组内页签"} {
		box, ok := tt.Find(name)
		if !ok {
			t.Fatalf("未找到 %q", name)
		}
		assertDisabledControl(t, tt, name, box, &clicks)
	}

	inAcc, ok := tt.AccessByRole(ui.RoleTextField, "组内输入框")
	if !ok {
		t.Fatal("未找到组内输入框")
	}
	tt.MoveTo(inAcc.Bounds.Center())
	if got := tt.Cursor(); got != s.CursorDefault {
		t.Errorf("禁用容器内输入框光标 = %v，应为 %v", got, s.CursorDefault)
	}

	groupDisabled.Set(false)
	tt.Frame()
	tabBox, _ := tt.Find("组内页签")
	tt.MoveTo(tabBox.Center())
	if got := tt.Cursor(); got != s.CursorPointer {
		t.Errorf("恢复启用后页签光标 = %v，应为 %v", got, s.CursorPointer)
	}
	tt.MoveTo(inAcc.Bounds.Center())
	if got := tt.Cursor(); got != s.CursorText {
		t.Errorf("恢复启用后输入框光标 = %v，应为 %v", got, s.CursorText)
	}
}

func TestDisabledGuardedSurfacePreservesWrapperOnAttach(t *testing.T) {
	var el ui.Element
	tt := tester.New(t, func() {
		el = ui.Box().Style(s.Width(80), s.Height(30))
		fill := disabledGuardedSurface{surface: Surface{Shape: ShapePopup.Inner(4), Fill: Of().Hover}}
		attached := fill.AttachMaterial(el)
		if _, ok := attached.(disabledGuardedSurface); !ok {
			t.Fatalf("AttachMaterial 解包丢失了 disabledGuardedSurface，实际 %T", attached)
		}
		el.Material(fill).Disabled(true)
	}, 160, 80)
	tt.Frame()
	if el == (ui.Element{}) {
		t.Fatal("未创建测试元素")
	}
}
