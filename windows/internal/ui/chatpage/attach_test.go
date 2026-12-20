package chatpage

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/hub/attach"
	comp "github.com/dzshzx/Zeta/hub/composer"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest"
	"github.com/dzshzx/Zeta/windows/internal/ui/uitest/tester"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

func init() { pathCheckDelay = 0 } // 测试里输入路径不用等

func picture(w, h int, from, to color.NRGBA) []byte {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			t := float64(x+y) / float64(w+h)
			mix := func(a, b uint8) uint8 { return uint8(float64(a)*(1-t) + float64(b)*t) }
			img.Set(x, y, color.NRGBA{mix(from.R, to.R), mix(from.G, to.G), mix(from.B, to.B), 255})
		}
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}

func localFiles(t *testing.T) map[string]string {
	t.Helper()
	dir := t.TempDir()
	files := map[string][]byte{
		"海边.png":       picture(320, 200, color.NRGBA{40, 120, 220, 255}, color.NRGBA{250, 210, 120, 255}),
		"截图.png":       picture(200, 300, color.NRGBA{60, 180, 120, 255}, color.NRGBA{20, 40, 80, 255}),
		"需求说明.pdf":     []byte("%PDF-1.7 假的"),
		"资料/README.md": []byte("# 资料"),
	}
	paths := map[string]string{}
	for name, data := range files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0o644); err != nil {
			t.Fatal(err)
		}
		paths[name] = path
	}
	paths["资料"] = filepath.Join(dir, "资料")
	return paths
}

// pickReturns 让附件菜单的系统对话框选中 paths（记下问的是什么）。
func (f *chatFixture) pickReturns(paths ...string) *[]string {
	var asked []string
	testSystem(f.app).PickFiles = func(title string, images, folder bool) []string {
		asked = append(asked, title)
		return paths
	}
	return &asked
}

func (f *chatFixture) clickNamed(t *testing.T, name string, n int) {
	t.Helper()
	uitest.ClickNamed(t, f.tt, name, n)
}

func (f *chatFixture) attach(t *testing.T, item string) {
	t.Helper()
	f.click(t, "添加附件")
	f.click(t, item)
}

func TestAttachingImagesFilesAndFolders(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	local := localFiles(t)

	asked := f.pickReturns(local["海边.png"], local["截图.png"])
	f.attach(t, "图片")
	if at := f.app.pane.att; len(at.Images) != 0 || len(at.Files) != 2 || (*asked)[0] != "选择图片" {
		t.Fatalf("选了两张图：内联图 %d 张、文件 %d 个（问的是 %v）", len(at.Images), len(at.Files), *asked)
	}
	for _, pic := range f.app.pane.att.Files {
		if !pic.Picture() || pic.Shrunk == nil || draftThumb(pic.Shrunk) == nil {
			t.Errorf("「%s」应是带缩小图和缩略图的图片：%+v", pic.Name, pic)
		}
	}
	f.pickReturns(local["需求说明.pdf"])
	f.attach(t, "文件")
	f.pickReturns(local["资料"])
	f.attach(t, "文件夹")
	f.see(t, "需求说明.pdf", "资料")
	if a, ok := f.tt.AccessByRole(ui.RoleButton, "发送"); !ok || a.Disabled {
		t.Fatal("有附件就能发")
	}

	f.click(t, "消息")
	f.tt.Type("看看这些")
	f.tt.Key(0, ui.KeyEnter)
	sent := f.sent("conv.send")
	if len(sent) != 1 {
		t.Fatalf("发出：%v", sent)
	}
	var m struct {
		Text   string
		Images []struct {
			MediaType string `json:"media_type"`
			Original  string
		}
		Files []string
	}
	if err := json.Unmarshal([]byte(sent[0]), &m); err != nil {
		t.Fatal(err)
	}
	if m.Text != "看看这些" || len(m.Images) != 2 || m.Images[0].MediaType != "image/jpeg" || m.Images[1].MediaType != "image/jpeg" {
		t.Errorf("文字和图：%+v", m)
	}
	want := []string{"/home/box/.cache/zeta/files/00000001/海边.png", "/home/box/.cache/zeta/files/00000002/截图.png",
		"/home/box/.cache/zeta/files/00000003/需求说明.pdf", "@/home/box/.cache/zeta/files/00000004/资料/"}
	if strings.Join(m.Files, "|") != strings.Join(want, "|") {
		t.Errorf("files = %v, want %v", m.Files, want)
	}
	if len(m.Images) == 2 && (m.Images[0].Original != want[0] || m.Images[1].Original != want[1]) {
		t.Errorf("缩小图的 original：%q、%q", m.Images[0].Original, m.Images[1].Original)
	}
	if up := f.devices.Uploaded(); len(up) != 4 || up[0].Local != local["海边.png"] || up[0].Limit != attach.MaxBytes || !up[3].Folder {
		t.Errorf("传上去的：%+v", up)
	}
	if at := f.app.pane.att; len(at.Images)+len(at.Files) != 0 {
		t.Errorf("发完输入栏里还有附件：%+v", at)
	}
	// 发出去的附件消息里要用，设备上那份不删
	if removed := f.devices.Removed(); len(removed) != 0 {
		t.Errorf("发出去的附件被删了：%v", removed)
	}
}

func TestDraftPictureOpensOriginalAndRemovalDeletesUpload(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	local := localFiles(t)
	f.pickReturns(local["海边.png"])
	f.attach(t, "图片")
	pic := f.app.pane.att.Files[0]
	original, err := os.ReadFile(local["海边.png"])
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var got []byte
	testSystem(f.app).Save = func(_, name string, _ []mygo.FileFilter, data []byte) (string, error) {
		mu.Lock()
		got = slices.Clone(data)
		mu.Unlock()
		return name, nil
	}
	f.click(t, fileText(pic).label)
	f.clickWhenEnabled(t, "保存")
	waitFor(t, f, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return got != nil
	})
	mu.Lock()
	saved := got
	mu.Unlock()
	if !bytes.Equal(saved, original) {
		t.Fatalf("看的不是本机原文件：%d 字节，原文件 %d 字节", len(saved), len(original))
	}
	f.tt.Key(0, ui.KeyEscape)
	f.tt.Advance(time.Second)
	f.tt.Frame()
	f.tt.Frame()
	f.clickButton(t, "移除", 0)
	if removed := f.devices.WaitRemoved(1); removed[0] != "/home/box/.cache/zeta/files/00000001/海边.png" {
		t.Fatalf("删掉的 %v", removed)
	}
	if n := len(f.app.pane.att.Files); n != 0 {
		t.Fatalf("输入栏里还有 %d 个", n)
	}
}

func TestUploadingFileHoldsSendAndCanBeRemoved(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	canceled := false
	up := &comp.QueuedFile{ID: 1, Name: "录像.zip", Size: 50_000_000, Sent: 20_000_000}
	up.SetCancel(func() { canceled = true })
	f.app.pane.att.Files = []*comp.QueuedFile{up}
	f.click(t, "消息")
	f.tt.Type("先别发")
	f.see(t, "正在上传 40% · 录像.zip · 50 MB")
	if a, _ := f.tt.AccessByRole(ui.RoleButton, "发送"); !a.Disabled {
		t.Error("还在传的时候不能发")
	}
	f.clickButton(t, "移除", 0)
	if !canceled || len(f.app.pane.att.Files) != 0 {
		t.Errorf("移除：取消了 %v，还剩 %d 个", canceled, len(f.app.pane.att.Files))
	}
}

func TestTooLargeOrUnreadableIsReported(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	big := filepath.Join(t.TempDir(), "整盘备份.img")
	if err := os.WriteFile(big, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(big, attach.MaxBytes+1); err != nil { // 稀疏文件，不真占地方
		t.Fatal(err)
	}
	bad := filepath.Join(t.TempDir(), "坏的.png")
	if err := os.WriteFile(bad, []byte("not a png"), 0o644); err != nil {
		t.Fatal(err)
	}
	f.pickReturns(big, bad)
	f.attach(t, "文件")
	f.see(t, "部分内容未能添加", "「整盘备份.img」大小为 200 MB，超过 200 MB 上限，未上传。")
	if up := f.devices.Uploaded(); len(up) != 1 || filepath.Base(up[0].Local) != "坏的.png" {
		t.Errorf("读不了的图当文件传，太大的不传：%+v", up)
	}
	if at := f.app.pane.att; len(at.Files) != 1 || at.Files[0].Picture() || at.Files[0].Shrunk != nil {
		t.Errorf("解不开的图只当文件，画成文件小标签：%+v", at.Files)
	}
	f.click(t, "好")
	f.notSee(t, "部分内容未能添加")
}

func TestPastingAnImageOrDroppingFiles(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.tt.SetClipboardData(transfer.New(transfer.NewItem(transfer.Bytes(transfer.PNG,
		picture(64, 64, color.NRGBA{200, 60, 60, 255}, color.NRGBA{255, 255, 255, 255})))))
	f.click(t, "消息")
	f.tt.Key(ui.Ctrl, ui.KeyV)
	if at := f.app.pane.att; len(at.Files) != 1 || at.Files[0].Shrunk == nil || len(at.Images) != 0 || f.app.pane.draft != "" {
		t.Fatalf("粘贴图片：文件 %d 个、内联图 %d 张，输入框 %q", len(at.Files), len(at.Images), f.app.pane.draft)
	}
	if up := f.devices.Uploaded(); len(up) != 1 || len(up[0].Data) == 0 || !strings.HasSuffix(up[0].Name, ".png") {
		t.Errorf("粘贴的图原样传上去：%+v", up)
	}
	f.tt.SetClipboard("一段字")
	f.tt.Key(ui.Ctrl, ui.KeyV)
	if f.app.pane.draft != "一段字" {
		t.Errorf("粘贴文字照常贴进输入框：%q", f.app.pane.draft)
	}
	local := localFiles(t)
	if !f.tt.DropFiles(ui.Point{X: 800, Y: 400}, local["需求说明.pdf"], local["海边.png"]) {
		t.Fatal("聊天页不收拖进来的文件")
	}
	f.tt.Frame()
	if at := f.app.pane.att; len(at.Files) != 3 || !at.Files[2].Picture() || at.Files[1].Picture() || len(f.devices.Uploaded()) != 3 {
		t.Errorf("拖进来：文件 %d 个，传了 %d 个", len(at.Files), len(f.devices.Uploaded()))
	}
}

func TestEnteringAPathOnTheDevice(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.devices.Paths = map[string]hostlink.PathKind{"/home/box/notes": hostlink.PathFolder, "/srv/a.md": hostlink.PathFile}
	f.attach(t, "输入路径")
	f.see(t, "引用「box」上的路径")
	for input, want := range map[string]string{
		"notes":    "请输入以 / 开头的绝对路径",
		"/w/\"x\"": "路径不能包含双引号或控制字符",
		"/nope":    "路径不存在：/nope",
	} {
		f.app.path.input = input
		tester.Refresh(f.tt)
		f.see(t, want, "不可用")
		if a, _ := f.tt.AccessByRole(ui.RoleButton, "引用"); !a.Disabled {
			t.Errorf("%q 也能引用", input)
		}
	}
	f.app.path.input = "~/notes/"
	tester.Refresh(f.tt)
	f.see(t, "文件夹")
	f.click(t, "引用")
	f.attach(t, "输入路径")
	f.app.path.input = "/srv/a.md"
	tester.Refresh(f.tt)
	f.see(t, "文件")
	f.click(t, "引用")
	if got := f.app.pane.att.Entries(); strings.Join(got, "|") != "@/home/box/notes/|@/srv/a.md" {
		t.Errorf("引用了 %v", got)
	}
	f.see(t, "notes", "a.md")
}

func TestPathDialogDebounceSkipsStaleRemoteCheck(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.devices.Paths = map[string]hostlink.PathKind{"/srv/old.md": hostlink.PathFile, "/srv/new.md": hostlink.PathFile}

	firstEntered := make(chan struct{})
	releaseFirst := make(chan struct{})
	origResolve := pathCheckResolve
	t.Cleanup(func() {
		pathCheckResolve = origResolve
	})
	var mu sync.Mutex
	var checked []string
	pathCheckResolve = func(check func(string) (hostlink.PathKind, error), path string) pathResult {
		mu.Lock()
		checked = append(checked, path)
		mu.Unlock()
		return origResolve(check, path)
	}

	var wg sync.WaitGroup
	var runs atomic.Int32
	postCh := make(chan func(), 4)
	f.app.run = func(fn func()) {
		if runs.Add(1) == 1 {
			wg.Go(func() {
				close(firstEntered)
				<-releaseFirst
				fn()
			})
			return
		}
		wg.Go(fn)
	}
	f.app.post = func(fn func()) {
		postCh <- fn
	}

	f.attach(t, "输入路径")
	f.app.path.input = "/srv/old.md"
	tester.Refresh(f.tt)
	<-firstEntered

	// 第一次防抖尚未跑完时输入新路径，第二次取消第一次并完成校验
	f.app.path.input = "/srv/new.md"
	tester.Refresh(f.tt)
	apply := <-postCh
	apply()

	// 放行第一次防抖，它应当发现 ctx 已取消而直接返回，不调用远端校验
	close(releaseFirst)
	wg.Wait()

	mu.Lock()
	gotChecked := slices.Clone(checked)
	mu.Unlock()
	if !slices.Equal(gotChecked, []string{"/srv/new.md"}) {
		t.Fatalf("远端校验调用记录 = %v，期望仅校验 [/srv/new.md]", gotChecked)
	}
	if f.app.path.result.path != "/srv/new.md" {
		t.Fatalf("最终校验结果 = %+v，期望 /srv/new.md", f.app.path.result)
	}
}

func TestSavedPrompts(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.attach(t, "常用指令")
	f.see(t, "暂无常用指令。点击「新建」添加，或在已发送的消息上右键选择「收藏为常用指令」。点击条目即可填入输入框，修改后再发送。")
	f.click(t, "新建")
	f.see(t, "新建常用指令")
	f.click(t, "内容")
	f.tt.Type("审查这次改动，列出风险")
	f.click(t, "保存")
	f.click(t, "新建")
	f.click(t, "名称")
	f.tt.Type("周报")
	f.click(t, "内容")
	f.tt.Type("把这周的提交整理成周报")
	f.click(t, "保存")
	if got := f.hub.Prompts(); len(got) != 2 || got[0].Name != "周报" || got[1].Name != "" {
		t.Fatalf("存下的：%+v", got)
	}
	f.see(t, "常用指令", "周报", "把这周的提交整理成周报", "审查这次改动，列出风险")

	f.click(t, "周报")
	if f.app.pane.draft != "把这周的提交整理成周报" {
		t.Errorf("输入框 = %q", f.app.pane.draft)
	}
	// 删掉一条
	f.attach(t, "常用指令")
	f.clickNamed(t, "更多操作", 1)
	f.click(t, "删除")
	f.see(t, "删除这条常用指令？", "「审查这次改动，列出风险」删除后无法恢复。")
	f.clickButton(t, "删除", 0)
	if got := f.hub.Prompts(); len(got) != 1 || got[0].Name != "周报" {
		t.Errorf("删除后：%+v", got)
	}
}

func TestQueuedPreviewCountsPictureFilesOnce(t *testing.T) {
	m := coreapi.Message{Text: "看看", Images: []coreapi.Image{{Original: "/f/1/a.png"}, {}}, Files: []string{"/f/1/a.png", "/f/2/b.pdf"}}
	if got := queuedPreview(m); got != "看看 +3" {
		t.Errorf("queuedPreview = %q", got)
	}
}

func TestFileChipsKeepVersionsAndFocus(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.tt.Type("保留草稿")
	one := &comp.QueuedFile{ID: 11, Name: "季度预算与各项费用核对记录-内部评审-20260514.xlsx", Size: 52000000, Sent: 13000000}
	two := &comp.QueuedFile{ID: 12, Name: "季度预算与各项费用核对记录-内部评审-20260515.xlsx", Failed: "连接中断"}
	f.app.pane.att.Files = []*comp.QueuedFile{one, two}
	tester.Refresh(f.tt)
	f.see(t, fileText(one).label, fileText(two).label, "正在上传 25% · 52 MB", "上传失败")
	var removed []string
	for _, row := range f.tt.AccessAll() {
		if row.Role == ui.RoleButton && row.Name == "移除" {
			removed = append(removed, row.Description)
		}
	}
	if len(removed) != 2 || !strings.Contains(removed[0], one.Name) || !strings.Contains(removed[1], two.Name) {
		t.Fatalf("移除按钮没有标明对应的附件 %q", removed)
	}
	if tip := fileText(two).tip; !strings.Contains(tip, two.Name) || !strings.Contains(tip, two.Failed) {
		t.Fatalf("附件提示缺少文件名或错误原因 %q", tip)
	}
	f.clickButton(t, "移除", 1)
	if !f.tt.Focused("消息") || len(f.app.pane.att.Files) != 1 || f.app.pane.att.Files[0] != one {
		t.Fatal("移除失败的附件后选错了文件，或输入框丢了焦点")
	}
	f.tt.Type("继续")
	if f.app.pane.draft != "保留草稿继续" {
		t.Fatalf("草稿内容 %q", f.app.pane.draft)
	}
	f.pickReturns(localFiles(t)["需求说明.pdf"])
	f.tt.Key(ui.Cmd, ui.KeyU)
	f.tt.Frame()
	if files := f.app.pane.att.Files; len(files) != 2 || files[1].Entry == "" || files[1].Failed != "" {
		t.Fatal("移除失败项后没有成功重新添加文件")
	}
}

func TestDraftFileNameKeepsSuffix(t *testing.T) {
	render := func(version string) []byte {
		name := "regional-sales-division-monthly-summary-candidate-" + version + ".xlsx"
		tt := tester.New(t, func() {
			ui.Current().SetTheme(widget.Theme(false))
			attachedFile(&comp.QueuedFile{Name: name, Entry: "/tmp/" + name}, func() {})
		}, 260, 64)
		tt.Frame()
		return tt.Image().Pix
	}
	if bytes.Equal(render("20260514"), render("20260515")) {
		t.Fatal("附件标签看不出版本号的变化")
	}
}

func TestComposerPictureGeometry(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.pushItems(`[{"kind":"answer","id":"a1","text":"这是一行回答"}]`)
	f.pickReturns(localFiles(t)["截图.png"])
	f.attach(t, "图片")
	for _, size := range []struct{ width, height, thumb float32 }{{1302, 767, 122}, {840, 450, 48}, {1302, 767, 122}} {
		f.tt.Resize(size.width, size.height)
		f.tt.Frame()
		pic, ok := f.tt.AccessByRole(ui.RoleButton, fileText(f.app.pane.att.Files[0]).label)
		send, ready := f.tt.AccessByRole(ui.RoleButton, "发送")
		input, found := f.tt.Find("消息")
		if !ok || !found || !ready || pic.Bounds.W != size.thumb || pic.Bounds.H != size.thumb || absDiff(input.X, pic.Bounds.X) > 1 || pic.Bounds.Y+pic.Bounds.H > input.Y || input.Y+input.H > send.Bounds.Y || send.Bounds.W != 28 || absDiff(size.height-send.Bounds.Center().Y, 36) > 1 {
			t.Fatalf("窗口 %v 的缩略图、输入框和发送按钮布局 %v %v %v", size, pic.Bounds, input, send.Bounds)
		}
	}
}
