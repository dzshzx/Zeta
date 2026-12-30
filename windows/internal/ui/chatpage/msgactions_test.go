package chatpage

import (
	"bytes"
	"encoding/json"
	"errors"
	"image/color"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/hub/hubtest"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func openedForActions(t *testing.T) *chatFixture {
	t.Helper()
	f := newChatFixture(t)
	f.tt.Resize(1280, 1100) // 后面的用例要点到第一轮和最后一轮的操作。
	f.click(t, "修登录页")
	f.link().Took()
	return f
}

func (f *chatFixture) failOn(method, why string) { f.failWith(method, errors.New(why)) }

func (f *chatFixture) failWith(method string, err error) {
	l := f.link()
	l.OnCall(func(c hubtest.Call) (json.RawMessage, error) {
		if c.Method == method {
			return nil, err
		}
		if r := f.answers[c.Method]; r != "" {
			return json.RawMessage(r), nil
		}
		return nil, nil
	})
}

func TestRoundActionsUnderAnswers(t *testing.T) {
	f := openedForActions(t)
	// 已移除 Rewind（重新生成、删除这一轮、编辑、还原代码），仅保留分支与收藏为常用指令。
	if n := len(f.buttons("分支")); n == 0 {
		t.Fatalf("应存在分支按钮")
	}
	for _, b := range f.buttons("分支") {
		if b.Disabled {
			t.Fatal("空闲已连接时分支按钮不应变灰")
		}
	}
	f.push(`"busy":true`)
	for _, b := range f.buttons("分支") {
		if !b.Disabled {
			t.Fatal("忙时分支没变灰")
		}
	}
	// 用户消息的菜单：仅有复制、收藏为常用指令。
	if err := f.tt.RightClick("说慢点"); err != nil {
		t.Fatal(err)
	}
	if got := uitest.MenuItems(f.tt); !slices.Equal(got, []string{"复制", "收藏为常用指令"}) {
		t.Fatalf("菜单：%q", got)
	}
	f.tt.CloseMenu()
}

func TestForkFromAnAnswer(t *testing.T) {
	f := openedForActions(t)
	l := f.link()
	l.OnCall(func(c hubtest.Call) (json.RawMessage, error) {
		if c.Method == "conv.fork" {
			as := c.Str("as")
			l.Push(`{"type":"conv.state","conv":"` + as + `","full":true,"harness":"agy","key":"c2","title":"分支 · 新标题","cwd":"/home/zeta"}`)
			l.Push(`{"type":"conv.items","conv":"` + as + `","full":true,"items":[{"kind":"user","id":"u-1","text":"你好，介绍一下自己","uuid":"x1"},{"kind":"answer","id":"a1","text":"你好，我是 Antigravity 助手"}]}`)
		}
		return nil, nil
	})
	first := f.app.pane.list.Items()[0]
	f.clickButton(t, "分支", 0)
	got := l.Took()
	if first.RoundLast == "" || len(got) != 2 || got[0].Method != "conv.fork" || got[0].JSON() != `{"as":"w2","conv":"w1","last":"`+first.RoundLast+`"}` ||
		got[1].Method != "conv.close" {
		t.Fatalf("分支：%v", got)
	}
	f.see(t, "分支 · 新标题")
	f.notSee(t, "看看有什么文件")
	// 还没有会话号：新对话上没有分支键
	if n := len(f.buttons("分支")); n != 0 {
		t.Fatalf("新分支上有 %d 个分支键", n)
	}
}

// 点用户消息里的图看大图（盖住整个窗口，系统按钮换成深色底的画法），保存把原图交给保存对话框；换了对话时一起关上。
func TestViewAndSaveImage(t *testing.T) {
	f := openedForActions(t)
	shot := testImagePNG(t)
	f.devices.Handle("sessions.image", func(*hubtest.ChatLink, hubtest.Call) (json.RawMessage, error) {
		return hubtest.PNG(shot)
	})
	type saved struct {
		title, name string
		data        []byte
	}
	var got []saved
	testSystem(f.app).Save = func(title, name string, filters []mygo.FileFilter, data []byte) (string, error) {
		got = append(got, saved{title, name, data})
		return `C:\Users\me\Pictures\` + name, nil
	}
	f.link().Push(`{"type":"conv.items","conv":"w1","full":true,"items":[{"kind":"user","id":"u-1","uuid":"x1","text":"看这张图",
		"images":[{"kind":"session","file":"/s.jsonl","ref":"3.0"}]}]}`)
	f.tt.Frame()
	waitFor(t, f, func() bool { _, ok := f.tt.AccessNamed("图片"); return ok })
	f.click(t, "图片")
	f.tt.Advance(time.Second) // 放大出来的动画放完
	if f.app.viewer == nil {
		t.Fatal("没打开看大图")
	}
	if !slices.Equal(f.win.buttons, []bool{true}) {
		t.Fatalf("看大图时系统按钮没换成深色底的画法：%v", f.win.buttons)
	}
	f.clickWhenEnabled(t, "保存")
	waitFor(t, f, func() bool {
		return slices.ContainsFunc(f.tt.Texts(), func(s string) bool { return strings.HasPrefix(s, "已保存到 ") })
	})
	if len(got) != 1 || got[0].title != "保存图片" || !strings.HasPrefix(got[0].name, "Zeta_") || !bytes.Equal(got[0].data, shot) {
		t.Fatalf("保存：%+v", got)
	}
	// 存好了能在资源管理器里选中它；用默认应用打开的是写进临时目录、照同样规则起名的文件
	calls := testSystem(f.app)
	f.click(t, "在文件夹中显示")
	images := uitest.ImageBounds(f.tt)
	if len(images) == 0 {
		t.Fatal("没有找到打开的大图")
	}
	f.tt.RightClickAt(images[len(images)-1].Center())
	if err := uitest.ChooseMenuItem(f.tt, "用默认应用打开"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, f, func() bool { opened, _ := calls.Got(); return len(opened) == 1 })
	opened, revealed := calls.Got()
	if !slices.Equal(revealed, []string{`C:\Users\me\Pictures\` + got[0].name}) || !strings.HasPrefix(filepath.Base(opened[0]), "Zeta_") ||
		!strings.HasPrefix(opened[0], f.app.images.dir) {
		t.Fatalf("在文件夹中显示 %q，打开 %q", revealed, opened)
	}
	// 关上（缩回聊天里那张）以后系统按钮回到跟着主题
	f.tt.Key(0, ui.KeyEscape)
	f.tt.Advance(time.Second)
	f.tt.Frame()
	if f.app.viewer != nil || !slices.Equal(f.win.buttons, []bool{true, false}) {
		t.Fatalf("关上后：开着 %v，系统按钮 %v", f.app.viewer != nil, f.win.buttons)
	}
	f.click(t, "图片")
	f.hub.CloseChat()
	f.tt.Frame()
	if f.app.viewer != nil || !slices.Equal(f.win.buttons, []bool{true, false, true, false}) {
		t.Fatalf("换了对话：开着 %v，系统按钮 %v", f.app.viewer != nil, f.win.buttons)
	}
}

func waitFor(t *testing.T, f *chatFixture, done func() bool) {
	t.Helper()
	for range 500 {
		f.tt.Frame()
		if done() {
			return
		}
		sleepBriefly()
	}
	t.Fatalf("没等到；界面上：%q", f.tt.Texts())
}

func (f *chatFixture) clickWhenEnabled(t *testing.T, name string) {
	t.Helper()
	waitFor(t, f, func() bool {
		a, ok := f.tt.AccessByRole(ui.RoleButton, name)
		return ok && !a.Disabled
	})
	f.click(t, name)
}

func testImagePNG(t *testing.T) []byte {
	t.Helper()
	return picture(64, 48, color.NRGBA{R: 60, G: 120, B: 200, A: 255}, color.NRGBA{R: 220, G: 160, B: 90, A: 255})
}

func sleepBriefly() { time.Sleep(10 * time.Millisecond) }

// 回答里写的主机上的图（回答「样图出来了」后面跟着 ![说明](路径)）：经核心的 images.file 取，画在回答下面，
// 相对路径按对话的工作目录（conv.state 的 cwd）解析；点了看大图，保存的是原图。
func TestAnswerImagesFromTheHost(t *testing.T) {
	f := openedForActions(t)
	shot := testImagePNG(t)
	files := map[string][]byte{"/tmp/p/page-0.png": shot, "/home/box/web/out/page-4.png": shot}
	f.devices.Handle("images.file", func(_ *hubtest.ChatLink, c hubtest.Call) (json.RawMessage, error) {
		if data := files[c.Str("path")]; data != nil {
			return hubtest.PNG(data)
		}
		return nil, nil
	})
	var saved atomic.Pointer[[]byte]
	testSystem(f.app).Save = func(title, name string, filters []mygo.FileFilter, data []byte) (string, error) {
		cp := append([]byte(nil), data...)
		saved.Store(&cp)
		return `C:\Users\me\Pictures\` + name, nil
	}
	f.push(`"cwd":"/home/box/web"`)
	f.pushItems(`[{"kind":"answer","id":"a","text":"样图出来了：\n\n![区域汇总样图](/tmp/p/page-0.png)\n\n![蚌马区域样图](out/page-4.png)","answer_images":{"text":"样图出来了：","groups":[[{"kind":"file","path":"/tmp/p/page-0.png"},{"kind":"file","path":"/home/box/web/out/page-4.png"}]]}}]`)
	waitFor(t, f, func() bool { return len(uitest.ImageBounds(f.tt)) == 2 })
	f.notSee(t, "区域汇总样图", "图片无法显示")
	f.click(t, "图片")
	if f.app.viewer == nil {
		t.Fatal("没打开看大图")
	}
	f.clickWhenEnabled(t, "保存")
	waitFor(t, f, func() bool {
		got := saved.Load()
		return got != nil && bytes.Equal(*got, shot)
	})
}

func TestSaveMessageAsPrompt(t *testing.T) {
	f := openedForActions(t)
	if err := f.tt.RightClick("看看有什么文件"); err != nil {
		t.Fatal(err)
	}
	if err := uitest.ChooseMenuItem(f.tt, "收藏为常用指令"); err != nil {
		t.Fatal(err)
	}
	f.tt.Frame()
	if got := f.hub.Prompts(); len(got) != 1 || got[0].Text != "看看有什么文件" || got[0].Name != "" {
		t.Fatalf("存下的：%+v", got)
	}
	f.see(t, "已收藏，可在「+」菜单中查看")
	// 再收藏一次：不重复存
	_ = f.tt.RightClick("看看有什么文件")
	if err := uitest.ChooseMenuItem(f.tt, "收藏为常用指令"); err != nil {
		t.Fatal(err)
	}
	f.tt.Frame()
	f.see(t, "已在常用指令中")
	if got := f.hub.Prompts(); len(got) != 1 {
		t.Fatalf("重复存了：%+v", got)
	}
	f.attach(t, "常用指令")
	f.click(t, "看看有什么文件")
	if f.app.pane.draft != "看看有什么文件" {
		t.Errorf("输入框 = %q", f.app.pane.draft)
	}
}

type replyErr struct{ code, msg string }

func (e replyErr) Error() string { return e.msg }
func (e replyErr) Code() string  { return e.code }
