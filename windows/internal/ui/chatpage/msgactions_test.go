package chatpage

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"image/color"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/hub/chat/items"
	"github.com/dzshzx/Zeta/hub/hubtest"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest/tester"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func openedForActions(t *testing.T) *chatFixture {
	t.Helper()
	f := newChatFixture(t)
	f.tt.Resize(1280, 1100) // 后面的用例要点到第一轮和最后一轮的操作。
	f.click(t, "修登录页")
	f.push(`"can_rewind":true`)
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
	// 五轮里四轮以回答结尾挂着操作排，最后一轮只有「已停止」，从用户消息的菜单操作
	if n := len(f.buttons("重新生成")); n != 4 {
		t.Fatalf("重新生成：%d 个", n)
	}
	for _, name := range []string{"重新生成", "删除这一轮", "分支"} {
		for _, b := range f.buttons(name) {
			if b.Disabled {
				t.Fatalf("%s 是灰的", name)
			}
		}
	}
	f.push(`"can_rewind":false`)
	for _, b := range f.buttons("分支") {
		if !b.Disabled {
			t.Fatal("不能改时分支没变灰")
		}
	}
	// 用户消息的菜单：复制、收藏为常用指令、编辑、还原代码、删除；不能改时后三项灰着
	if err := f.tt.RightClick("说慢点"); err != nil {
		t.Fatal(err)
	}
	if got := uitest.MenuItems(f.tt); !slices.Equal(got, []string{"复制", "收藏为常用指令", "编辑", "还原代码", "-", "删除"}) {
		t.Fatalf("菜单：%q", got)
	}
	if err := uitest.ChooseMenuItem(f.tt, "编辑"); err == nil && f.app.pane.acts.editing != nil {
		t.Fatal("不能改时开始了编辑")
	}
	f.tt.CloseMenu()
}

func TestEscapeAfterFindWhileEditing(t *testing.T) {
	f := openedForActions(t)
	f.tt.Key(ui.Cmd, ui.KeyF)
	uitest.Menu(t, f.tt, "说慢点", "编辑")
	f.see(t, "编辑消息")
	f.tt.Key(0, ui.KeyEscape)
	f.see(t, "编辑消息")
	f.tt.Key(0, ui.KeyEscape)
	f.notSee(t, "编辑消息")
}

func TestEditAndResend(t *testing.T) {
	f := openedForActions(t)
	f.click(t, "消息")
	f.tt.Type("还没发的草稿")
	if err := f.tt.RightClick("看看有什么文件"); err != nil {
		t.Fatal(err)
	}
	if err := uitest.ChooseMenuItem(f.tt, "编辑"); err != nil {
		t.Fatal(err)
	}
	f.tt.Frame()
	if f.app.pane.draft != "看看有什么文件" {
		t.Fatalf("输入栏：%q", f.app.pane.draft)
	}
	f.see(t, "编辑消息", "发送后将替换这条消息及之后的内容")
	f.notSee(t, "说慢点", "有一个 a.txt")
	// 编辑时操作排都灰着
	for _, b := range f.buttons("重新生成") {
		if !b.Disabled {
			t.Fatal("编辑时重新生成没变灰")
		}
	}
	f.click(t, "取消编辑")
	if f.app.pane.draft != "还没发的草稿" || !f.shows("说慢点") || f.shows("编辑消息") {
		t.Fatalf("取消编辑后：输入栏 %q", f.app.pane.draft)
	}

	// 编辑态按 Esc 也能取消；弹出确认卡片时隐藏 editStrip
	_ = f.tt.RightClick("看看有什么文件")
	_ = uitest.ChooseMenuItem(f.tt, "编辑")
	f.tt.Frame()
	f.see(t, "编辑消息")
	f.push(`"prompts":[{"id":"p1","kind":"tool","tool":"Bash","input":{"command":"ls"}}]`)
	f.notSee(t, "编辑消息")
	f.push(`"prompts":[]`)
	f.see(t, "编辑消息")
	f.tt.Key(0, ui.KeyEscape)
	f.tt.Frame()
	if f.app.pane.draft != "还没发的草稿" || f.shows("编辑消息") {
		t.Fatalf("Esc 取消编辑后：输入栏 %q", f.app.pane.draft)
	}

	_ = f.tt.RightClick("看看有什么文件")
	_ = uitest.ChooseMenuItem(f.tt, "编辑")
	f.tt.Frame()
	f.app.pane.draft = "看看有什么 Go 文件"
	tester.Refresh(f.tt)
	f.click(t, "发送")
	if got := f.sent("conv.rewrite"); len(got) != 1 || got[0] != `{"conv":"w1","target":"u-2","text":"看看有什么 Go 文件"}` {
		t.Fatalf("改写：%v", got)
	}
	if f.app.pane.draft != "" || f.shows("编辑消息") {
		t.Fatalf("发出后：输入栏 %q", f.app.pane.draft)
	}

	// 这一轮还在进行时不发，字留着；核心拒绝时照它的话说、字放回输入栏
	_ = f.tt.RightClick("说慢点")
	_ = uitest.ChooseMenuItem(f.tt, "编辑")
	f.tt.Frame()
	f.push(`"can_rewind":false`)
	f.click(t, "发送")
	if f.sent("conv.rewrite") != nil || f.app.pane.draft != "说慢点" {
		t.Fatalf("不能改时发出去了：%q", f.app.pane.draft)
	}
	f.see(t, "请等待当前回复结束后再发送")
	f.push(`"can_rewind":true`)
	f.failOn("conv.rewrite", "现在不能改：等这一轮结束、回应完等着的请求再试")
	f.click(t, "发送")
	f.see(t, "发送失败：现在不能改：等这一轮结束、回应完等着的请求再试")
}

func TestEditSubmitFailureKeepsEditingStateAndDraft(t *testing.T) {
	f := openedForActions(t)
	f.click(t, "消息")
	f.tt.Type("还没发的原草稿")
	if err := f.tt.RightClick("看看有什么文件"); err != nil {
		t.Fatal(err)
	}
	if err := uitest.ChooseMenuItem(f.tt, "编辑"); err != nil {
		t.Fatal(err)
	}
	f.tt.Frame()
	f.app.pane.draft = "改后的提问"
	tester.Refresh(f.tt)

	f.failOn("conv.rewrite", "网络暂时中断")
	f.click(t, "发送")
	f.see(t, "发送失败：网络暂时中断", "编辑消息")
	if f.app.pane.acts.editing == nil {
		t.Fatal("提交失败后丢失了编辑态")
	}
	if f.app.pane.draft != "改后的提问" {
		t.Fatalf("提交失败后输入栏 = %q，期望回填改后的提问", f.app.pane.draft)
	}

	f.click(t, "取消编辑")
	if f.app.pane.draft != "还没发的原草稿" || f.app.pane.acts.editing != nil {
		t.Fatalf("取消编辑后未还原原草稿：draft=%q editing=%v", f.app.pane.draft, f.app.pane.acts.editing)
	}

	// 再次进入编辑，先失败再重试成功：第二次发送仍应走 conv.rewrite 而非 conv.send
	if err := f.tt.RightClick("看看有什么文件"); err != nil {
		t.Fatal(err)
	}
	if err := uitest.ChooseMenuItem(f.tt, "编辑"); err != nil {
		t.Fatal(err)
	}
	f.tt.Frame()
	f.app.pane.draft = "重试后的提问"
	tester.Refresh(f.tt)
	f.failOn("conv.rewrite", "临时失败")
	f.click(t, "发送")
	f.link().Took()
	if f.app.pane.acts.editing == nil {
		t.Fatal("失败后应保持编辑态")
	}

	f.failWith("conv.rewrite", nil)
	f.click(t, "发送")
	if got := f.sent("conv.rewrite"); len(got) != 1 || got[0] != `{"conv":"w1","target":"u-2","text":"重试后的提问"}` {
		t.Fatalf("重试应走 conv.rewrite：%v", got)
	}
	if got := f.sent("conv.send"); len(got) != 0 {
		t.Fatalf("重试不应变成发新消息 conv.send：%v", got)
	}
	if f.app.pane.acts.editing != nil {
		t.Fatal("重试成功后未清理编辑态")
	}
}

func TestEditWaitsForImages(t *testing.T) {
	for _, cancel := range []bool{false, true} {
		name := "取回后发送"
		if cancel {
			name = "取回前取消"
		}
		t.Run(name, func(t *testing.T) {
			f := openedForActions(t)
			a, p := f.app, f.app.pane
			var deliver func()
			post := a.post
			a.post = func(fn func()) { deliver = fn }
			a.beginEdit(p, items.Item{ID: "u-1", Kind: items.User, Text: "有图的提问", Images: []items.Image{{Kind: items.Inline, Data: base64.StdEncoding.EncodeToString(testImagePNG(t))}}}, 0)
			a.post = post
			tester.Refresh(f.tt)
			if deliver == nil {
				t.Fatal("没有发起图片读取")
			}
			if sendable(p, p.draft) {
				t.Error("取图期间发送按钮仍可用")
			}
			if a.submitEdit(p, p.draft, nil) {
				t.Fatal("图片尚未取回就提交了改写")
			}
			if cancel {
				p.cancelEdit()
			}
			post(deliver)
			tester.Refresh(f.tt)
			if cancel {
				if len(p.att.Images) != 0 || p.draft != "" {
					t.Fatal("取消编辑后旧图片进入了新草稿")
				}
				return
			}
			if !sendable(p, p.draft) || len(p.att.Images) != 1 {
				t.Fatal("取回图片后不能带图发送")
			}
			f.click(t, "发送")
			if sent := f.sent("conv.rewrite"); len(sent) != 1 || !strings.Contains(sent[0], `"media_type":"image/png"`) {
				t.Fatal("改写没有带上图片")
			}
		})
	}
}

func TestEditBringsBackImages(t *testing.T) {
	f := openedForActions(t)
	shot := testImagePNG(t)
	f.devices.Handle("sessions.image", func(*hubtest.ChatLink, hubtest.Call) (json.RawMessage, error) {
		return hubtest.PNG(shot)
	})
	f.link().Push(`{"type":"conv.items","conv":"w1","full":true,"items":[{"kind":"user","id":"u-1","uuid":"x1","rewindable":true,"text":"看这张图",
		"images":[{"kind":"session","file":"/s.jsonl","ref":"3.0"}]},{"kind":"answer","id":"a1","text":"是一张渐变图"}]}`)
	f.tt.Frame()
	_ = f.tt.RightClick("看这张图")
	if err := uitest.ChooseMenuItem(f.tt, "编辑"); err != nil {
		t.Fatal(err)
	}
	f.tt.Frame()
	if n := len(f.app.pane.att.Images); n != 1 {
		t.Fatalf("输入栏里 %d 张图", n)
	}
	f.click(t, "发送")
	got := f.link().Took()
	i := slices.IndexFunc(got, func(c hubtest.Call) bool { return c.Method == "conv.rewrite" })
	if i < 0 || !strings.Contains(got[i].JSON(), `"media_type":"image/png"`) || got[i].Str("target") != "u-1" {
		t.Fatalf("改写：%v", got)
	}
}

// 重新生成：先问会改到的文件，勾着「同时还原代码」时经 conv.restore_code，否则 conv.rewrite；都只带 resend，原消息由核心取。
func TestRegenerate(t *testing.T) {
	f := openedForActions(t)
	f.answers["conv.code_changes"] = `{"files":["/home/zeta/a.go"],"insertions":3,"deletions":1}`
	f.clickButton(t, "重新生成", 0)
	f.see(t, "重新生成回复？", "将删除之后 4 轮对话，并从这条消息重新生成。\n该消息之后修改了 1 个文件（+3 −1）。", "同时还原代码")
	if got := f.sent("conv.code_changes"); len(got) != 1 || got[0] != `{"conv":"w1","target":"u-1"}` {
		t.Fatalf("问改动：%v", got)
	}
	f.clickButton(t, "重新生成", 0) // 对话框里的：开着对话框时后面的都不算
	if got := f.sent("conv.restore_code"); len(got) != 1 || got[0] != `{"conv":"w1","resend":true,"target":"u-1"}` {
		t.Fatalf("重新生成：%v", got)
	}
	f.notSee(t, "重新生成回复？")

	f.clickButton(t, "重新生成", 1)
	f.click(t, "同时还原代码")
	f.clickButton(t, "重新生成", 0)
	if got := f.sent("conv.rewrite"); len(got) != 1 || got[0] != `{"conv":"w1","resend":true,"target":"u-2"}` {
		t.Fatalf("重新生成：%v", got)
	}
}

func TestDropRound(t *testing.T) {
	f := openedForActions(t)
	f.clickButton(t, "删除这一轮", 2)
	f.see(t, "删除这一轮对话？", "这条消息及之后 2 轮对话将被删除。")
	f.notSee(t, "同时还原代码")
	f.click(t, "删除")
	if got := f.sent("conv.drop"); len(got) != 1 || got[0] != `{"conv":"w1","target":"u-3"}` {
		t.Fatalf("删除：%v", got)
	}
	f.clickButton(t, "删除这一轮", 0)
	f.click(t, "取消")
	if got := f.sent("conv.drop"); got != nil {
		t.Fatalf("取消后发了：%v", got)
	}
	f.failOn("conv.drop", "现在不能改：等这一轮结束、回应完等着的请求再试")
	_ = f.tt.RightClick("先说重点")
	if err := uitest.ChooseMenuItem(f.tt, "删除"); err != nil {
		t.Fatal(err)
	}
	f.tt.Frame()
	f.click(t, "删除")
	f.see(t, "现在不能改：等这一轮结束、回应完等着的请求再试")
}

func TestRestoreCode(t *testing.T) {
	f := openedForActions(t)
	f.answers["conv.code_changes"] = `{"files":["/home/zeta/web/login.go","/etc/hosts"],"insertions":12,"deletions":4}`
	_ = f.tt.RightClick("说慢点")
	if err := uitest.ChooseMenuItem(f.tt, "还原代码"); err != nil {
		t.Fatal(err)
	}
	f.tt.Frame()
	f.see(t, "还原代码？", "将文件还原至该消息之前的状态，对话记录保持不变。该消息之后修改了 2 个文件（+12 −4）。", "web/login.go", "/etc/hosts",
		"同时删除这一轮及之后的对话")
	f.click(t, "同时删除这一轮及之后的对话")
	f.click(t, "还原")
	if got := f.sent("conv.restore_code"); len(got) != 1 || got[0] != `{"conv":"w1","drop":true,"target":"u-3"}` {
		t.Fatalf("还原：%v", got)
	}

	f.answers["conv.code_changes"] = `null`
	_ = f.tt.RightClick("说慢点")
	_ = uitest.ChooseMenuItem(f.tt, "还原代码")
	f.tt.Frame()
	f.see(t, "该消息之后没有可还原的文件改动。")
	if len(f.buttons("还原")) != 0 {
		t.Fatal("没有改动时还能点还原")
	}
	f.click(t, "好")
	if got := f.sent("conv.restore_code"); got != nil {
		t.Fatalf("没有改动时发了：%v", got)
	}
}

func TestForkFromAnAnswer(t *testing.T) {
	f := openedForActions(t)
	l := f.link()
	l.OnCall(func(c hubtest.Call) (json.RawMessage, error) {
		if c.Method == "conv.fork" {
			as := c.Str("as")
			l.Push(`{"type":"conv.state","conv":"` + as + `","full":true,"key":"c2","title":"分支 · 假 Claude 起的标题","cwd":"/home/zeta","can_rewind":true}`)
			l.Push(`{"type":"conv.items","conv":"` + as + `","full":true,"items":[{"kind":"user","id":"u-1","text":"你好，介绍一下自己","uuid":"x1"},{"kind":"answer","id":"a1","text":"你好，我是按剧本回话的假 Claude"}]}`)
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
	f.see(t, "分支 · 假 Claude 起的标题")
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

func TestReattach(t *testing.T) {
	shot := testImagePNG(t)
	list := []items.Image{
		{Kind: items.Session, File: "/s.jsonl", Ref: "1"},
		{Kind: items.Session, File: "/s.jsonl", Ref: "gone"},
		{Kind: items.Inline, Data: base64.StdEncoding.EncodeToString([]byte("不是图"))},
		{Kind: items.Inline, Data: base64.StdEncoding.EncodeToString(shot)},
		{Kind: items.Inline, Key: "t1:0"}, // 只带 key：经 loadInline 取
	}
	load := func(file, ref string, maxEdge, minEdge int) ([]byte, error) {
		if ref == "gone" {
			return nil, errors.New("没有")
		}
		return shot, nil
	}
	inline := func(key string) ([]byte, error) { return shot, nil }
	got, lost := reattach(list, load, inline)
	if lost != 2 || len(got) != 3 || got[0].MediaType != "image/png" || !bytes.Equal(got[1].Data, shot) || !bytes.Equal(got[2].Data, shot) {
		t.Fatalf("取回 %d 张，丢了 %d 张", len(got), lost)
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

// 回答里写的主机上的图（Claude 回答「样图出来了」后面跟着 ![说明](路径)）：经核心的 images.file 取，画在回答下面，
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
	var saved []byte
	testSystem(f.app).Save = func(title, name string, filters []mygo.FileFilter, data []byte) (string, error) {
		saved = data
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
	waitFor(t, f, func() bool { return bytes.Equal(saved, shot) })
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
