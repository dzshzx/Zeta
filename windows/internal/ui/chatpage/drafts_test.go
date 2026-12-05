package chatpage

import (
	"bytes"
	"fmt"
	"image/color"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/dzshzx/Zeta/client/drafts"
	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/hub/attach"
	"github.com/dzshzx/Zeta/hub/chat/items"
	"github.com/dzshzx/Zeta/hub/settings"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/egoist/mygo/ui"
)

func TestDraftsFollowEachConversation(t *testing.T) {
	f := newChatFixture(t)
	f.click(t, "修登录页")
	f.click(t, "消息")
	f.tt.Type("登录页的按钮")
	// 切到新对话再回来：字还在；新对话有自己的一份
	f.newChat(t)
	if f.app.pane.draft != "" {
		t.Fatalf("新对话带着别人的草稿：%q", f.app.pane.draft)
	}
	f.click(t, "消息")
	f.tt.Type("新对话里没发的")
	f.click(t, "修登录页")
	if f.app.pane.draft != "登录页的按钮" {
		t.Fatalf("回来后输入框是 %q", f.app.pane.draft)
	}
	f.newChat(t)
	if f.app.pane.draft != "新对话里没发的" {
		t.Fatalf("再点新对话：%q", f.app.pane.draft)
	}
	// 发出去了就不再是草稿；拿到会话号以后下一个新对话从空的开始
	f.click(t, "消息")
	f.tt.Key(0, ui.KeyEnter)
	f.push(`"session":"s9"`)
	f.newChat(t)
	if f.app.pane.draft != "" {
		t.Fatalf("发出后的新对话：%q", f.app.pane.draft)
	}
	saved := drafts.Decode(draftsOnDisk(t, f))
	if len(saved) != 1 || saved[0].Key != "s1" || saved[0].Text != "登录页的按钮" {
		t.Fatalf("存盘的：%+v", saved)
	}
}

func TestDraftsSurviveRestart(t *testing.T) {
	f := newChatFixture(t)
	f.devices.Paths = map[string]hostlink.PathKind{"/home/box/.cache/zeta/files/a/报告.pdf": hostlink.PathFile}
	f.click(t, "修登录页")
	f.click(t, "消息")
	f.tt.Type("看看这些")
	jpeg := picture(40, 30, color.NRGBA{0x28, 0x78, 0xDC, 255}, color.NRGBA{0xFA, 0xD2, 0x78, 255})
	f.app.pane.att.images = append(f.app.pane.att.images, &draftImage{id: f.app.pane.att.id(), image: coreapi.Image{MediaType: "image/png", Data: jpeg}})
	for _, entry := range []string{"/home/box/.cache/zeta/files/a/报告.pdf", "/home/box/.cache/zeta/files/b/已清掉.txt", "@/home/box/web/src/"} {
		f.app.pane.att.files = append(f.app.pane.att.files, &draftFile{id: f.app.pane.att.id(), name: attach.EntryName(entry), size: -1, entry: entry})
	}
	f.tt.Frame()
	f.tt.Advance(draftSaveDelay)
	images, err := os.ReadDir(filepath.Join(f.hub.Settings().DraftsDir(), "drafts"))
	if err != nil || len(images) != 1 {
		t.Fatalf("图片文件：%v %v", images, err)
	}
	// 重开：内存里的没了，从存盘的恢复；传上去又被清掉的文件去掉，引用的不查
	f.newChat(t)
	f.app.drafts = nil
	f.click(t, "修登录页")
	p := f.app.pane
	if p.draft != "看看这些" || len(p.att.images) != 1 || p.att.images[0].thumb == nil || !bytes.Equal(p.att.images[0].image.Data, jpeg) {
		t.Fatalf("恢复的：%q，图 %d 张 %v", p.draft, len(p.att.images), len(p.att.images) > 0 && p.att.images[0].thumb != nil)
	}
	var entries []string
	for _, x := range p.att.files {
		entries = append(entries, x.entry)
	}
	if len(entries) != 2 || entries[0] != "/home/box/.cache/zeta/files/a/报告.pdf" || entries[1] != "@/home/box/web/src/" {
		t.Fatalf("恢复的附件：%v", entries)
	}
	f.see(t, "报告.pdf", "src")
	// 清空以后存着的那份和图片文件都删掉
	p.att.clear()
	p.draft = ""
	f.tt.Frame()
	f.tt.Advance(draftSaveDelay)
	if saved := drafts.Decode(draftsOnDisk(t, f)); len(saved) != 0 {
		t.Fatalf("清空后还存着：%+v", saved)
	}
	if images, _ := os.ReadDir(filepath.Join(f.hub.Settings().DraftsDir(), "drafts")); len(images) != 0 {
		t.Fatalf("图片文件没删：%v", images)
	}
}

// draftsOnDisk 是设置目录里存草稿的那一项。
func draftsOnDisk(t *testing.T, f *chatFixture) string {
	t.Helper()
	store, err := settings.Open(filepath.Join(f.hub.Settings().DraftsDir(), "zeta_drafts.json"))
	if err != nil {
		t.Fatal(err)
	}
	text, _ := store.String("drafts")
	return text
}

// 打字时不是每个字都存盘：停下约一秒才存一次；切到别的对话时马上存。
func TestDraftsSaveAfterTypingStops(t *testing.T) {
	f := newChatFixture(t)
	f.click(t, "修登录页")
	f.click(t, "消息")
	for _, r := range "登录页的按钮再大一点" {
		f.tt.Type(string(r))
		f.tt.Advance(draftSaveDelay / 5)
		if text := draftsOnDisk(t, f); text != "" {
			t.Fatalf("还在打字就存了：%s", text)
		}
	}
	f.tt.Advance(draftSaveDelay)
	if saved := drafts.Decode(draftsOnDisk(t, f)); len(saved) != 1 || saved[0].Text != "登录页的按钮再大一点" {
		t.Fatalf("停下以后存的：%+v", saved)
	}
	f.tt.Type("，颜色也换")
	f.newChat(t)
	if saved := drafts.Decode(draftsOnDisk(t, f)); len(saved) != 1 || saved[0].Text != "登录页的按钮再大一点，颜色也换" {
		t.Fatalf("切走时存的：%+v", saved)
	}
	// 关窗口时也马上存
	f.click(t, "消息")
	f.tt.Type("新对话里的")
	f.app.SaveDrafts()
	if saved := drafts.Decode(draftsOnDisk(t, f)); len(saved) != 2 {
		t.Fatalf("关窗口时存的：%+v", saved)
	}
}

// 编辑消息时存的草稿是开始编辑前输入栏里的，不是编辑中的字；切走时编辑作废，输入栏放回原样。
func TestDraftsIgnoreMessageBeingEdited(t *testing.T) {
	f := openedForActions(t)
	f.click(t, "消息")
	f.tt.Type("还没发的草稿")
	if err := f.tt.RightClick("看看有什么文件"); err != nil {
		t.Fatal(err)
	}
	if err := f.tt.ChooseMenuItem("编辑"); err != nil {
		t.Fatal(err)
	}
	f.tt.Frame()
	f.app.pane.draft = "看看有什么 Go 文件"
	f.tt.Frame()
	f.tt.Advance(draftSaveDelay)
	if saved := drafts.Decode(draftsOnDisk(t, f)); len(saved) != 1 || saved[0].Text != "还没发的草稿" {
		t.Fatalf("编辑时存的：%+v", saved)
	}
	f.newChat(t)
	f.click(t, "修登录页")
	if f.app.pane.draft != "还没发的草稿" || f.app.pane.acts.editing != nil {
		t.Fatalf("回来后输入栏：%q", f.app.pane.draft)
	}
}

// 侧栏行尾的「草稿」和悬停提示里草稿的开头照 RowDraft（侧栏怎么画在 ui 包的 TestSidebarMarksDrafts）：正开着的那个没有，
// 草稿删空了没有，重开 Zeta 后从存盘的那份照样有。
func TestRowDrafts(t *testing.T) {
	f := newChatFixture(t)
	marked := func() (bool, string) {
		t.Helper()
		preview, ok := f.app.RowDraft(f.hub.Sessions()[0])
		return ok, locales.SidebarDraftLine(preview)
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
	// 重开：从存盘的恢复，只有附件、没写名字的按路径取名
	f.app.drafts = nil
	f.tt.Frame()
	if on, _ := marked(); !on {
		t.Fatal("重开后没标")
	}
	f.app.draftBook().records["s1"] = drafts.Draft{Key: "s1", Files: []drafts.File{{Entry: "@/home/box/web/src/"}}}
	f.tt.Frame()
	if _, tip := marked(); !strings.HasSuffix(tip, "草稿：src") {
		t.Fatalf("只有附件时的提示 %q", tip)
	}
	// 回去把草稿删空：不再标
	f.click(t, "修登录页")
	f.app.pane.draft = ""
	f.app.pane.att.files = nil
	f.tt.Frame()
	f.newChat(t)
	if on, tip := marked(); on {
		t.Fatalf("删空后：标了 %v，提示 %q", on, tip)
	}
}

// ForgetDrafts 清掉已删会话在内存、盘上与图片目录的草稿，包括当前正开着的会话（切走时不写回去）。
func TestForgetDraftsClearsMemoryAndDisk(t *testing.T) {
	f := newChatFixture(t)
	f.click(t, "修登录页")
	f.click(t, "消息")
	f.tt.Type("待删除会话草稿")
	jpeg := picture(24, 24, color.NRGBA{0x28, 0x78, 0xDC, 255}, color.NRGBA{0xFA, 0xD2, 0x78, 255})
	f.app.pane.att.images = append(f.app.pane.att.images, &draftImage{id: f.app.pane.att.id(), image: coreapi.Image{MediaType: "image/png", Data: jpeg}})
	f.tt.Frame()
	f.tt.Advance(draftSaveDelay)

	wait := f.app.ForgetDrafts([]string{"s1"})
	if wait == nil {
		t.Fatal("已落盘草稿被删时应返回等待写盘的函数")
	}
	wait()
	// 模拟 hub.Delete 关掉当前对话后下一帧 Sync 调 leaveDraft：不该把已删草稿写回去
	f.hub.CloseChat()
	f.tt.Frame()
	f.app.SaveDrafts()

	if _, ok := f.app.RowDraft(f.hub.Sessions()[0]); ok {
		t.Fatal("已删会话的草稿预览不应残留")
	}
	if saved := drafts.Decode(draftsOnDisk(t, f)); len(saved) != 0 {
		t.Fatalf("盘上草稿应已清空：%+v", saved)
	}
	if images, _ := os.ReadDir(filepath.Join(f.hub.Settings().DraftsDir(), "drafts")); len(images) != 0 {
		t.Fatalf("盘上草稿图片应已清理：%v", images)
	}
}

// 草稿簿的内存状态只在主线程访问（ForgetDrafts 由 hub.Delete 在主线程上调），写盘和等待写完在后台：
// 主线程连着删、读预览、存盘，同时后台写盘循环和各次的 wait 在别的 goroutine 上跑，不应有数据竞争，盘上结果对得上。
func TestForgetDraftsWithBackgroundWrites(t *testing.T) {
	f := newChatFixture(t)
	f.app.run = func(fn func()) { go fn() }
	b := f.app.draftBook()
	for i := range 20 {
		id := fmt.Sprintf("s-%d", i)
		b.records[id] = drafts.Draft{Key: id, Text: "草稿 " + id, At: int64(i + 1)}
	}
	f.app.SaveDrafts()

	var wg sync.WaitGroup
	for i := range 10 {
		if wait := f.app.ForgetDrafts([]string{fmt.Sprintf("s-%d", i)}); wait != nil {
			wg.Go(wait) // 同 hub.Delete：wait 在后台等
		}
		f.app.RowDraft(hostlink.Session{ID: fmt.Sprintf("s-%d", i)})
	}
	wg.Wait()
	f.app.SaveDrafts()

	saved := drafts.Decode(draftsOnDisk(t, f))
	if len(saved) != 10 {
		t.Fatalf("删掉 10 条后盘上应剩 10 条，实际 %d", len(saved))
	}
	for _, r := range saved {
		if strings.HasPrefix(r.Key, "s-") && len(r.Key) == 3 {
			t.Fatalf("已删草稿残留：%q", r.Key)
		}
	}
}

// 附件开始上传时 entry 为空，传完后在原 *draftFile 上原地写入 entry；trackDraft 必须感知该变化并落盘。
func TestDraftTracksInPlaceFileUploadEntry(t *testing.T) {
	f := newChatFixture(t)
	f.click(t, "修登录页")
	pending := &draftFile{id: f.app.pane.att.id(), name: "report.pdf", size: 1024}
	f.app.pane.att.files = append(f.app.pane.att.files, pending)
	f.tt.Frame()
	f.tt.Advance(draftSaveDelay)
	if saved := drafts.Decode(draftsOnDisk(t, f)); len(saved) != 0 {
		t.Fatalf("上传中附件不应提前落盘：%+v", saved)
	}

	// 模拟上传完成：不替换切片也不换指针，仅原地填充 entry。
	pending.entry = "/home/box/.cache/zeta/files/u1/report.pdf"
	f.tt.Frame()
	f.tt.Advance(draftSaveDelay)
	saved := drafts.Decode(draftsOnDisk(t, f))
	if len(saved) != 1 || len(saved[0].Files) != 1 || saved[0].Files[0].Entry != pending.entry {
		t.Fatalf("上传完成后草稿未更新：%+v", saved)
	}
}

// 恢复草稿的后台读图回调晚到时，若中途已发送消息或进入编辑模式，不得将旧草稿图片混入当前输入栏，且 loading 计数应归零。
func TestRestoreDraftIgnoresStaleAsyncCallback(t *testing.T) {
	f := newChatFixture(t)
	f.click(t, "修登录页")
	f.click(t, "消息")
	f.tt.Type("带图草稿")
	jpeg := picture(24, 24, color.NRGBA{0x28, 0x78, 0xDC, 255}, color.NRGBA{0xFA, 0xD2, 0x78, 255})
	f.app.pane.att.images = append(f.app.pane.att.images, &draftImage{id: f.app.pane.att.id(), image: coreapi.Image{MediaType: "image/png", Data: jpeg}})
	f.tt.Frame()
	f.tt.Advance(draftSaveDelay)
	f.app.SaveDrafts()

	// 清空内存快照，强迫再次打开会话时走盘上 restoreDraft 异步读图
	f.newChat(t)
	delete(f.app.draftBook().live, "s1")
	delete(f.app.draftBook().liveOn, "s1")

	var pending []func()
	origPost := f.app.post
	f.app.post = func(fn func()) { pending = append(pending, fn) }
	t.Cleanup(func() { f.app.post = origPost })

	// 场景 1：中途发送消息后，晚到的 restoreDraft 回调不得污染输入栏
	f.click(t, "修登录页")
	if len(pending) == 0 || f.app.pane.att.loading != 1 {
		t.Fatalf("应已发起 restoreDraft 异步读图：pending=%d loading=%d", len(pending), f.app.pane.att.loading)
	}
	if !f.app.send("先发一条新消息") {
		t.Fatal("发送失败")
	}
	for _, fn := range pending {
		fn()
	}
	pending = nil
	if f.app.pane.att.loading != 0 {
		t.Fatalf("回调后 loading 应归零，实际 %d", f.app.pane.att.loading)
	}
	if len(f.app.pane.att.images) != 0 {
		t.Fatalf("已发送消息后，晚到的草稿图片不应混入输入栏：%d 张", len(f.app.pane.att.images))
	}

	// 场景 2：中途进入编辑模式后，晚到的 restoreDraft 回调同样不得混入输入栏
	f.app.post = origPost
	f.click(t, "消息")
	f.tt.Type("第二份带图草稿")
	f.app.pane.att.images = append(f.app.pane.att.images, &draftImage{id: f.app.pane.att.id(), image: coreapi.Image{MediaType: "image/png", Data: jpeg}})
	f.tt.Frame()
	f.tt.Advance(draftSaveDelay)
	f.app.SaveDrafts()
	f.newChat(t)
	delete(f.app.draftBook().live, "s1")
	delete(f.app.draftBook().liveOn, "s1")

	f.app.post = func(fn func()) { pending = append(pending, fn) }
	f.click(t, "修登录页")
	f.push(`"can_rewind":true`)
	f.app.beginEdit(f.app.pane, items.Item{ID: "u-2", Kind: items.User, Text: "编辑原文", Rewindable: true}, 1)
	for _, fn := range pending {
		fn()
	}
	if f.app.pane.att.loading != 0 {
		t.Fatalf("编辑态回调后 loading 应归零，实际 %d", f.app.pane.att.loading)
	}
	if len(f.app.pane.att.images) != 0 {
		t.Fatalf("进入编辑态后，晚到的草稿图片不应混入输入栏：%d 张", len(f.app.pane.att.images))
	}
}
