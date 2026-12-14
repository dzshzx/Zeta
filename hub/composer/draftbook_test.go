package composer

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/client/drafts"
	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/client/sshlink"
	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/hub/hubtest"
	"github.com/dzshzx/Zeta/hub/settings"
)

func openTestDraftStore(t *testing.T) (*settings.Drafts, string) {
	t.Helper()
	dir := t.TempDir()
	store, err := settings.OpenDrafts(dir)
	if err != nil {
		t.Fatal(err)
	}
	return store, dir
}

func TestDraftBookDebouncePollAndAutoTimer(t *testing.T) {
	t.Run("poll", func(t *testing.T) {
		store, _ := openTestDraftStore(t)
		b := NewDraftBook(DraftBookOptions{Store: store, Delay: time.Second})
		now := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
		b.Track("s1", "你", nil, nil, now)
		if wait := b.PollSave(now); wait != time.Second {
			t.Fatalf("首次 PollSave 应等 1s，实际 %v", wait)
		}
		now = now.Add(400 * time.Millisecond)
		b.Track("s1", "你好", nil, nil, now)
		if wait := b.PollSave(now); wait != time.Second {
			t.Fatalf("改字后 PollSave 应重新等 1s，实际 %v", wait)
		}
		if len(store.Load()) != 0 {
			t.Fatal("防抖未到期不应写盘")
		}
		now = now.Add(time.Second)
		if wait := b.PollSave(now); wait != 0 {
			t.Fatalf("到期后 PollSave 应立即写盘并返回 0，实际 %v", wait)
		}
		b.Wait()
		saved := store.Load()
		if len(saved) != 1 || saved[0].Key != "s1" || saved[0].Text != "你好" {
			t.Fatalf("到期落盘内容不对：%+v", saved)
		}
	})

	t.Run("auto_timer", func(t *testing.T) {
		store, _ := openTestDraftStore(t)
		var timers []func()
		b := NewDraftBook(DraftBookOptions{
			Store:     store,
			Delay:     time.Second,
			AutoTimer: true,
		})
		b.after = func(_ time.Duration, fn func()) { timers = append(timers, fn) }
		now := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
		b.Track("s1", "一", nil, nil, now)
		b.Track("s1", "一二", nil, nil, now)
		if len(timers) != 1 {
			t.Fatalf("连续修改应只挂一个定时器，实际 %d 个", len(timers))
		}
		if len(store.Load()) != 0 {
			t.Fatal("定时器未触发前不应写盘")
		}
		b.FlushSync()
		if saved := store.Load(); len(saved) != 1 || saved[0].Text != "一二" {
			t.Fatalf("FlushSync 内容不对：%+v", saved)
		}
		b.Track("s1", "一二三", nil, nil, now)
		if len(timers) != 2 {
			t.Fatalf("新一轮修改应挂第二个定时器，实际 %d 个", len(timers))
		}
		timers[0]()
		if saved := store.Load(); len(saved) != 1 || saved[0].Text != "一二" {
			t.Fatalf("旧定时器不应把新草稿提前落盘：%+v", saved)
		}
		timers[1]()
		b.Wait()
		if saved := store.Load(); len(saved) != 1 || saved[0].Text != "一二三" {
			t.Fatalf("新定时器触发后应落盘：%+v", saved)
		}
	})
}

func TestDraftBookInPlaceEntryDroppedGuardAndBackendSwitch(t *testing.T) {
	store, _ := openTestDraftStore(t)
	b := NewDraftBook(DraftBookOptions{Store: store, Delay: time.Second})
	now := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)

	var at Attachments
	pending := &QueuedFile{ID: at.NextID(), Name: "report.pdf", Size: 1024}
	at.Files = append(at.Files, pending)
	b.Track("s1", "", at.Images, at.Files, now)
	if _, ok := b.Record("s1"); ok {
		t.Fatal("上传中的附件不应提前记进草稿")
	}
	pending.Entry = "/home/box/.cache/zeta/files/u1/report.pdf"
	b.Track("s1", "", at.Images, at.Files, now)
	rec, ok := b.Record("s1")
	if !ok || len(rec.Files) != 1 || rec.Files[0].Entry != pending.Entry {
		t.Fatalf("原地填充 Entry 后未更新草稿：ok=%v rec=%+v", ok, rec)
	}

	if wait := b.Forget([]string{"s1"}); wait != nil {
		wait()
	}
	b.Track("s1", "旧字", at.Images, at.Files, now)
	b.Leave("s1", "dev-a", DraftSnapshot{Text: "旧字", Att: at.Snapshot()}, now)
	b.FlushSync()
	if len(store.Load()) != 0 {
		t.Fatalf("已删除会话离开时被写回：%+v", store.Load())
	}

	var atNew Attachments
	atNew.AddImage(coreapi.Image{MediaType: "image/png", Data: []byte("imgdata")}, "", nil)
	atNew.EntryFile("/home/dev-a/a.txt", "a.txt")
	b.Enter(drafts.NewKey, "dev-a", &Attachments{}, RestoreOptions{})
	b.Leave(drafts.NewKey, "dev-a", DraftSnapshot{Text: "跨设备草稿", Att: atNew.Snapshot()}, now)

	var atOther Attachments
	text, restored := b.Enter(drafts.NewKey, "dev-b", &atOther, RestoreOptions{})
	if !restored || text != "跨设备草稿" || len(atOther.Images) != 1 || len(atOther.Files) != 0 {
		t.Fatalf("换设备进入草稿恢复不对：restored=%v text=%q imgs=%d files=%d", restored, text, len(atOther.Images), len(atOther.Files))
	}
}

func TestDraftBookImageCoalescingAndFailedWritePreservesPending(t *testing.T) {
	t.Run("coalesce_extra_images", func(t *testing.T) {
		store, _ := openTestDraftStore(t)
		b := NewDraftBook(DraftBookOptions{Store: store})
		rec := drafts.Draft{Key: "s1", Text: "字", Images: []drafts.Image{{ID: "img-1", Type: "image/jpeg", Bytes: 3}}}
		b.records["s1"] = rec
		b.scheduleSave(map[string][]byte{"img-1": []byte("abc")})
		b.scheduleSave(nil)
		b.writeQueued()
		if data, err := store.Image("img-1"); err != nil || string(data) != "abc" {
			t.Fatalf("图片未落盘：%q %v", data, err)
		}
		if len(b.pending) != 0 {
			t.Fatalf("写盘成功后 pending 应已清空：%v", b.pending)
		}
	})

	t.Run("keep_pending_on_failure", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.Mkdir(filepath.Join(dir, "zeta_drafts.json"), 0o700); err != nil {
			t.Fatal(err)
		}
		store, err := settings.OpenDrafts(dir)
		if err == nil {
			t.Fatal("草稿文件位置是目录却未报错")
		}
		b := NewDraftBook(DraftBookOptions{Store: store})
		b.SaveRecord(drafts.Draft{Key: "s1", Images: []drafts.Image{{ID: "img-1", Bytes: 3}}}, map[string][]byte{"img-1": []byte("abc")})
		b.Wait()
		if string(b.pending["img-1"].data) != "abc" {
			t.Fatalf("写盘失败后 pending 不应清空：%v", b.pending)
		}
	})
}

func TestDraftBookSaveRecordAndRekey(t *testing.T) {
	store, dir := openTestDraftStore(t)
	b := NewDraftBook(DraftBookOptions{Store: store})

	if wait := b.SaveRecord(drafts.Draft{
		Key:    drafts.NewKey,
		Text:   "带图草稿",
		Images: []drafts.Image{{ID: "img-1", Type: "image/png", Bytes: 3}},
		At:     100,
	}, map[string][]byte{"img-1": []byte("abc")}); wait != nil {
		wait()
	}
	if _, ok := b.Record(drafts.NewKey); !ok {
		t.Fatal("SaveRecord 后应能读到 NewKey 草稿")
	}

	if wait := b.Rekey(drafts.NewKey, "s1"); wait != nil {
		wait()
	}
	if _, ok := b.Record(drafts.NewKey); ok {
		t.Fatal("Rekey 后不应保留旧键 NewKey")
	}
	if preview, ok := b.RowPreview("s1"); !ok || preview != "带图草稿" {
		t.Fatalf("Rekey 后应显示 s1 预览：ok=%v preview=%q", ok, preview)
	}
	if data, err := store.Image("img-1"); err != nil || string(data) != "abc" {
		t.Fatalf("Rekey 后图片丢失：%q %v", data, err)
	}

	b.Enter("s1", "", &Attachments{}, RestoreOptions{})
	if _, ok := b.RowPreview("s1"); ok {
		t.Fatal("活跃会话 s1 不应显示行尾草稿预览")
	}
	b.Enter("s2", "", &Attachments{}, RestoreOptions{})
	if preview, ok := b.RowPreview("s1"); !ok || preview != "带图草稿" {
		t.Fatalf("切离 s1 后应恢复显示预览：ok=%v preview=%q", ok, preview)
	}
	b.Wait()

	if wait := b.SaveRecord(drafts.Draft{Key: "s1"}, nil); wait != nil {
		wait()
	}
	if _, err := os.Stat(filepath.Join(dir, "drafts", "img-1")); !os.IsNotExist(err) {
		t.Fatalf("清空草稿后图片文件应已删除：%v", err)
	}
}

func TestDraftBookAsyncRestoreAndStaleCallback(t *testing.T) {
	store, _ := openTestDraftStore(t)
	d := hubtest.NewDevices()
	d.Paths = map[string]hostlink.PathKind{
		"/home/box/.cache/zeta/files/a/keep.pdf": hostlink.PathFile,
	}
	h := sshlink.Host{ID: "box", Home: "/home/box"}

	var pendingPosts []func()
	b := NewDraftBook(DraftBookOptions{
		Store: store,
		Runner: Runner{
			Run:  func(fn func()) { fn() },
			Post: func(fn func()) { pendingPosts = append(pendingPosts, fn) },
		},
	})
	if wait := b.SaveRecord(drafts.Draft{
		Key:    "s1",
		Text:   "看看",
		Images: []drafts.Image{{ID: "img-1", Type: "image/png", Bytes: 3}},
		Files: []drafts.File{
			{Entry: "/home/box/.cache/zeta/files/a/keep.pdf", Label: "keep.pdf"},
			{Entry: "/home/box/.cache/zeta/files/b/gone.txt", Label: "gone.txt"},
			{Entry: "@/home/box/src/", Label: "src"},
		},
		At: 100,
	}, map[string][]byte{"img-1": []byte("png")}); wait != nil {
		wait()
	}

	var at Attachments
	text, restored := b.Enter("s1", "box", &at, RestoreOptions{
		SyncImages: false,
		BuildThumb: func(im coreapi.Image) any { return "thumb:" + string(im.Data) },
		CheckPath:  func(p string) (hostlink.PathKind, error) { return d.CheckPath(h, p) },
	})
	if !restored || text != "看看" || at.Loading != 1 || len(pendingPosts) != 1 {
		t.Fatalf("异步恢复初始态不对：restored=%v text=%q loading=%d posts=%d", restored, text, at.Loading, len(pendingPosts))
	}
	pendingPosts[0]()
	pendingPosts = nil
	if at.Loading != 0 || len(at.Images) != 1 || at.Images[0].Thumb != "thumb:png" || !bytes.Equal(at.Images[0].Image.Data, []byte("png")) {
		t.Fatalf("恢复后图片不对：loading=%d imgs=%+v", at.Loading, at.Images)
	}
	if want := []string{"/home/box/.cache/zeta/files/a/keep.pdf", "@/home/box/src/"}; !slices.Equal(at.Entries(), want) {
		t.Fatalf("恢复后附件 = %v, want %v", at.Entries(), want)
	}

	var at2 Attachments
	b.Enter("s1", "box", &at2, RestoreOptions{
		SyncImages: false,
		CheckPath:  func(p string) (hostlink.PathKind, error) { return d.CheckPath(h, p) },
	})
	at2.Clear()
	pendingPosts[0]()
	pendingPosts = nil
	if at2.Loading != 0 || len(at2.Images) != 0 || len(at2.Files) != 0 {
		t.Fatalf("世代变化后晚到回调不应污染输入栏：loading=%d imgs=%d files=%d", at2.Loading, len(at2.Images), len(at2.Files))
	}

	valid := true
	var at3 Attachments
	b.Enter("s1", "box", &at3, RestoreOptions{
		SyncImages: false,
		StillValid: func() bool { return valid },
	})
	valid = false
	pendingPosts[0]()
	if at3.Loading != 0 || len(at3.Images) != 0 {
		t.Fatalf("StillValid=false 后晚到回调不应污染输入栏：loading=%d imgs=%d", at3.Loading, len(at3.Images))
	}
}

func TestDraftBookConcurrentForgetPreviewAndBackgroundWrites(t *testing.T) {
	store, _ := openTestDraftStore(t)
	loop := hubtest.NewLoop(t)
	b := NewDraftBook(DraftBookOptions{
		Store:     store,
		Runner:    loopRunner(loop),
		Delay:     5 * time.Millisecond,
		AutoTimer: true,
	})

	loop.Do(func() {
		for i := range 20 {
			id := fmt.Sprintf("s-%02d", i)
			b.SaveRecord(drafts.Draft{Key: id, Text: "草稿 " + id, At: int64(i + 1)}, nil)
		}
	})
	b.Wait()

	var wg sync.WaitGroup
	loop.Do(func() {
		for i := range 10 {
			id := fmt.Sprintf("s-%02d", i)
			if wait := b.Forget([]string{id}); wait != nil {
				wg.Go(wait)
			}
			b.RowPreview(id)
		}
		b.Track("s-19", "草稿 s-19 已更新", nil, nil, time.Now())
	})
	wg.Wait()
	loop.Do(func() { b.FlushSync() })

	saved := store.Load()
	if len(saved) != 10 {
		t.Fatalf("删掉 10 条后盘上应剩 10 条，实际 %d", len(saved))
	}
	var updated bool
	for _, r := range saved {
		if strings.HasPrefix(r.Key, "s-0") {
			t.Fatalf("已删草稿残留：%q", r.Key)
		}
		if r.Key == "s-19" && r.Text == "草稿 s-19 已更新" {
			updated = true
		}
	}
	if !updated {
		t.Fatal("s-19 的最新修改未落盘")
	}
}

func TestDraftBookAsyncRestoreKeepsImagesDuringEditAndLeave(t *testing.T) {
	store, _ := openTestDraftStore(t)
	if err := store.Save([]drafts.Draft{{
		Key:    "s1",
		Text:   "原文",
		At:     100,
		Images: []drafts.Image{{ID: "img-1", Type: "image/png", Bytes: 9}},
	}}, func(id string) []byte {
		if id == "img-1" {
			return []byte("png-bytes")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	var jobs []func()
	var posts []func()
	b := NewDraftBook(DraftBookOptions{
		Store: store,
		Runner: Runner{
			Run:  func(fn func()) { jobs = append(jobs, fn) },
			Post: func(fn func()) { posts = append(posts, fn) },
		},
	})

	var att Attachments
	text, restored := b.Enter("s1", "local", &att, RestoreOptions{SyncImages: false})
	if !restored || text != "原文" || att.Loading != 1 || len(att.Images) != 0 {
		t.Fatalf("Enter 初始状态不对：restored=%v text=%q loading=%d imgs=%d", restored, text, att.Loading, len(att.Images))
	}
	b.Track("s1", "改过的正文", att.Images, att.Files, time.Unix(200, 0))
	b.Leave("s1", "local", DraftSnapshot{Text: "改过的正文", Att: att.Snapshot()}, time.Unix(201, 0))
	att.BumpGen()
	for len(jobs) > 0 {
		j := jobs[0]
		jobs = jobs[1:]
		j()
	}
	for len(posts) > 0 {
		p := posts[0]
		posts = posts[1:]
		p()
	}
	rec, ok := b.Record("s1")
	if !ok || rec.Text != "改过的正文" || len(rec.Images) != 1 || rec.Images[0].ID != "img-1" {
		t.Fatalf("离开后草稿图片丢失：ok=%v rec=%+v", ok, rec)
	}

	var att2 Attachments
	text2, restored2 := b.Enter("s1", "local", &att2, RestoreOptions{SyncImages: false})
	if !restored2 || text2 != "改过的正文" {
		t.Fatalf("二次 Enter 状态不对：restored=%v text=%q", restored2, text2)
	}
	for len(jobs) > 0 {
		j := jobs[0]
		jobs = jobs[1:]
		j()
	}
	for len(posts) > 0 {
		p := posts[0]
		posts = posts[1:]
		p()
	}
	if len(att2.Images) != 1 || att2.Images[0].ContentHash() != "img-1" {
		t.Fatalf("异步恢复后应含 1 张图，实际 %d", len(att2.Images))
	}
	b.Track("s1", text2, att2.Images, att2.Files, time.Unix(300, 0))
	if b.Dirty() {
		t.Fatal("异步回填图片完成后内容未变，不应误标脏")
	}
}

func TestDraftBookKeepsEditorOnlyInMemory(t *testing.T) {
	store, _ := openTestDraftStore(t)
	now := time.Now()
	b := NewDraftBook(DraftBookOptions{Store: store})
	const text = "**请检查**\n\n  保留缩进"
	b.Enter("s1", "desktop", &Attachments{}, RestoreOptions{})
	b.Leave("s1", "desktop", DraftSnapshot{Text: text, Editor: 42}, now)
	b.FlushSync()
	var editor any
	opts := RestoreOptions{RestoreEditor: func(s DraftSnapshot) { editor = s.Editor }}
	if got, ok := b.Enter("s1", "desktop", &Attachments{}, opts); !ok || got != text || editor != 42 {
		t.Fatalf("内存中的草稿为 %q，编辑器状态为 %v", got, editor)
	}
	b = NewDraftBook(DraftBookOptions{Store: store})
	editor = nil
	if got, ok := b.Enter("s1", "desktop", &Attachments{}, opts); !ok || got != text || editor != nil {
		t.Fatalf("重新打开草稿后得到 %q，编辑器状态为 %v", got, editor)
	}
}

func TestDraftBookUpdatesOnlyInactiveOwner(t *testing.T) {
	store, _ := openTestDraftStore(t)
	now := time.Now()
	b := NewDraftBook(DraftBookOptions{Store: store})
	b.Enter("s1", "first", &Attachments{}, RestoreOptions{})
	b.Leave("s1", "first", DraftSnapshot{Text: "先写好的"}, now)
	b.Enter("s2", "first", &Attachments{}, RestoreOptions{})
	b.Track("s2", "还在编辑", nil, nil, now)
	skip := func(s DraftSnapshot) DraftSnapshot { t.Fatal("更新了其他设备或当前对话"); return s }
	b.UpdateInactive("s1", "other", now, skip)
	b.UpdateInactive("s2", "first", now, skip)
	b.UpdateInactive("s1", "first", now, func(s DraftSnapshot) DraftSnapshot {
		s.Text = MergePutBackText("补回", s.Text)
		return s
	})
	b.FlushSync()
	restored := NewDraftBook(DraftBookOptions{Store: store})
	for key, want := range map[string]string{"s1": "补回\n先写好的", "s2": "还在编辑"} {
		if got, ok := restored.Record(key); !ok || got.Text != want {
			t.Fatalf("%s 重读为 %q，想要 %q", key, got.Text, want)
		}
	}
}
