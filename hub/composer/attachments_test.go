package composer

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/png"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/client/sshlink"
	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/hub/attach"
	"github.com/dzshzx/Zeta/hub/host"
	"github.com/dzshzx/Zeta/hub/hubtest"
)

type testLoop struct {
	mu     sync.Mutex
	closed bool
	ch     chan func()
	done   chan struct{}
}

func newTestLoop(t *testing.T) *testLoop {
	t.Helper()
	l := &testLoop{ch: make(chan func(), 128), done: make(chan struct{})}
	go func() {
		defer close(l.done)
		for fn := range l.ch {
			fn()
		}
	}()
	t.Cleanup(func() {
		l.mu.Lock()
		l.closed = true
		close(l.ch)
		l.mu.Unlock()
		<-l.done
	})
	return l
}

func (l *testLoop) Post(fn func()) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed {
		return
	}
	l.ch <- fn
}

func (l *testLoop) Do(fn func()) {
	ch := make(chan struct{})
	l.Post(func() {
		fn()
		close(ch)
	})
	<-ch
}

func (l *testLoop) Runner() Runner {
	return Runner{
		Run:  func(fn func()) { go fn() },
		Post: l.Post,
	}
}

func makePNG(w, h int, c color.NRGBA) []byte {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.Set(x, y, c)
		}
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}

// 上传进度按百分之一回报、超限自动移出并记原因、失败记在文件上、移除未发送文件时取消在途上传并删除已传的远端文件（放回的不删）。
func TestAttachmentsUploadProgressCancelAndRemoteRemove(t *testing.T) {
	loop := newTestLoop(t)
	d := hubtest.NewDevices()
	h := sshlink.Host{ID: "box", Home: "/home/box"}
	var at Attachments

	// 1. 进度回报与中途取消
	started := make(chan struct{})
	canceledCh := make(chan struct{})
	var progressPosts atomic.Int32
	runner := Runner{
		Run: func(fn func()) { go fn() },
		Post: func(fn func()) {
			progressPosts.Add(1)
			loop.Post(fn)
		},
	}
	var upID int
	loop.Do(func() {
		f := at.UploadFile(host.Upload{Name: "big.bin", Data: []byte("1234567890")}, "big.bin", 1000, UploadOptions{
			Runner: runner,
			Upload: func(ctx context.Context, _ host.Upload, progress func(int64)) (string, error) {
				// 同一百分比内连续报两次只应 post 一次
				progress(10)
				progress(15)
				progress(500)
				close(started)
				<-ctx.Done()
				close(canceledCh)
				return "", ctx.Err()
			},
		})
		upID = f.ID
	})
	<-started
	var pct int
	loop.Do(func() {
		pct = at.Files[0].Percent()
		at.RemoveFile(upID, loop.Runner(), func(path string) { d.RemoveUploaded(h, path) })
	})
	<-canceledCh
	if pct != 50 {
		t.Fatalf("Percent = %d, want 50", pct)
	}
	loop.Do(func() {
		if len(at.Files) != 0 || len(at.Problems) != 0 {
			t.Fatalf("取消移除后应无残留文件和报错：files=%+v problems=%v", at.Files, at.Problems)
		}
	})
	if removed := d.Removed(); len(removed) != 0 {
		t.Fatalf("未上传完即取消不应调用远端删除：%v", removed)
	}

	// 2. 服务端报 ErrTooLarge：自动移出并记 TooLarge
	loop.Do(func() {
		at.UploadFile(host.Upload{Name: "huge.bin", Data: []byte("x")}, "huge.bin", 10, UploadOptions{
			Runner: loop.Runner(),
			Upload: func(context.Context, host.Upload, func(int64)) (string, error) {
				return "", hostlink.ErrTooLarge
			},
		})
	})
	waitUploadIdle(loop, &at)
	loop.Do(func() {
		if len(at.Files) != 0 || !at.TooLarge || len(at.Problems) != 1 {
			t.Fatalf("ErrTooLarge 处理不对：files=%d tooLarge=%v problems=%v", len(at.Files), at.TooLarge, at.Problems)
		}
		at.ClearProblems()
	})

	// 3. 普通上传失败：留在列表并记 Failed，不再处于 Uploading
	loop.Do(func() {
		at.UploadFile(host.Upload{Name: "err.txt", Data: []byte("x")}, "err.txt", 1, UploadOptions{
			Runner: loop.Runner(),
			Upload: func(context.Context, host.Upload, func(int64)) (string, error) {
				return "", errors.New("network down")
			},
		})
	})
	waitUploadIdle(loop, &at)
	loop.Do(func() {
		if len(at.Files) != 1 || at.Files[0].Uploading() || at.Files[0].Failed != "network down" {
			t.Fatalf("上传失败状态不对：%+v", at.Files)
		}
		at.Clear()
	})

	// 4. 正常上传后移除：通知远端删除；EntryFile（恢复/放回的）移除时不通知远端删除
	var uploadedID, entryID int
	loop.Do(func() {
		f := at.UploadFile(host.Upload{Name: "a.txt", Data: []byte("hello")}, "a.txt", 5, UploadOptions{
			Runner: loop.Runner(),
			Upload: func(ctx context.Context, u host.Upload, progress func(int64)) (string, error) {
				return d.Upload(ctx, h, u, progress)
			},
		})
		uploadedID = f.ID
		entryID = at.EntryFile("/home/box/.cache/zeta/files/old/b.txt", "").ID
	})
	waitUploadIdle(loop, &at)
	loop.Do(func() {
		at.Remove(entryID, loop.Runner(), func(path string) { d.RemoveUploaded(h, path) })
		at.Remove(uploadedID, loop.Runner(), func(path string) { d.RemoveUploaded(h, path) })
	})
	removed := d.WaitRemoved(1)
	if len(removed) != 1 || !strings.HasSuffix(removed[0], "/a.txt") {
		t.Fatalf("远端删除清单不对：%v", removed)
	}
}

func waitUploadIdle(loop *testLoop, at *Attachments) {
	for {
		var uploading bool
		loop.Do(func() { uploading = at.Uploading() })
		if !uploading {
			return
		}
	}
}

func makeAttachmentFixtures(t *testing.T) (dir, img1, img2, badImg, subDir string) {
	t.Helper()
	dir = t.TempDir()
	img1 = filepath.Join(dir, "one.png")
	img2 = filepath.Join(dir, "two.png")
	badImg = filepath.Join(dir, "bad.png")
	subDir = filepath.Join(dir, "docs")
	for path, data := range map[string][]byte{
		img1:                          makePNG(40, 30, color.NRGBA{40, 120, 220, 255}),
		img2:                          makePNG(30, 40, color.NRGBA{200, 80, 60, 255}),
		badImg:                        []byte("not a png"),
		filepath.Join(subDir, "a.md"): []byte("# hi"),
	} {
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir, img1, img2, badImg, subDir
}

// 并发上传多张图片、坏图与文件夹：正常图生成缩小图并触发 BuildThumb，坏图回退为普通文件，文件夹生成 @路径/ 引用。
func TestAttachmentsImageShrinkAndFolder(t *testing.T) {
	loop := newTestLoop(t)
	d := hubtest.NewDevices()
	h := sshlink.Host{ID: "box", Home: "/home/box"}
	_, img1, img2, badImg, subDir := makeAttachmentFixtures(t)

	var thumbCalls atomic.Int32
	var at Attachments
	opts := UploadOptions{
		Runner: loop.Runner(),
		Upload: func(ctx context.Context, u host.Upload, p func(int64)) (string, error) {
			return d.Upload(ctx, h, u, p)
		},
		BuildThumb: func(img coreapi.Image) any {
			thumbCalls.Add(1)
			return "thumb:" + ContentHash(img.Data)
		},
	}

	loop.Do(func() {
		at.AddPaths([]string{img1, img2, badImg, subDir}, true, opts)
	})
	waitUploadIdle(loop, &at)

	loop.Do(func() {
		if len(at.Files) != 4 || len(at.Problems) != 0 {
			t.Fatalf("AddPaths 结果不对：files=%d problems=%v", len(at.Files), at.Problems)
		}
		for _, idx := range []int{0, 1} {
			f := at.Files[idx]
			if !f.Picture() || f.Shrunk == nil || f.Shrunk.Thumb == nil {
				t.Fatalf("图片 %s 应生成缩小图和缩略图：%+v", f.Name, f)
			}
		}
		if at.Files[2].Picture() || at.Files[2].Shrunk != nil || at.Files[2].Entry == "" {
			t.Fatalf("坏图应回退为普通已上传文件：%+v", at.Files[2])
		}
		if !at.Files[3].Folder || !strings.HasPrefix(at.Files[3].Entry, "@") || !strings.HasSuffix(at.Files[3].Entry, "/") {
			t.Fatalf("文件夹应生成 @…/ 引用：%+v", at.Files[3])
		}
		pics := at.Pictures()
		if len(pics) != 2 || pics[0].Original != at.Files[0].Entry || pics[1].Original != at.Files[1].Entry {
			t.Fatalf("Pictures Original 不对：%+v", pics)
		}
	})
	if got := thumbCalls.Load(); got != 2 {
		t.Fatalf("BuildThumb 应被调用 2 次，实际 %d 次", got)
	}
}

// AddPaths 校验：不可读路径报错、禁止文件夹时目录报错、超出 MaxFiles 截断并报告问题。
func TestAttachmentsAddPathsValidation(t *testing.T) {
	dir, _, _, _, subDir := makeAttachmentFixtures(t)
	missing := filepath.Join(dir, "missing.txt")
	var at Attachments

	at.AddPaths([]string{missing}, true, UploadOptions{})
	if len(at.Files) != 0 || len(at.Problems) != 1 {
		t.Fatalf("缺失文件应报 1 条问题：files=%d problems=%v", len(at.Files), at.Problems)
	}

	at.ClearProblems()
	at.AddPaths([]string{subDir}, false, UploadOptions{})
	if len(at.Files) != 0 || len(at.Problems) != 1 {
		t.Fatalf("禁止文件夹时应报错：%v", at.Problems)
	}

	at.ClearProblems()
	many := make([]string, attach.MaxFiles+2)
	for i := range many {
		many[i] = missing
	}
	at.AddPaths(many, false, UploadOptions{})
	if len(at.Problems) != attach.MaxFiles+1 {
		t.Fatalf("超限截断后问题条数 = %d, want %d", len(at.Problems), attach.MaxFiles+1)
	}
}

// PutBack 按 Original 把缩小图挂回对应文件（顺序无关，缺文件时补上），独立图受 RoomForImages（含 Loading）限制。
func TestAttachmentsPutBackPairingAndImageLimit(t *testing.T) {
	jpg := func(r uint8, original string) coreapi.Image {
		im, err := attach.EncodeImage(makePNG(40, 30, color.NRGBA{r, 0, 0, 255}))
		if err != nil {
			t.Fatal(err)
		}
		im.Original = original
		return im
	}
	c, own, a := jpg(30, "/f/2/c.jpg"), jpg(10, ""), jpg(20, "/f/1/a.png")
	buildThumb := func(im coreapi.Image) any { return len(im.Data) }

	var at Attachments
	at.PutBack(coreapi.Message{
		Images: []coreapi.Image{c, own, a},
		Files:  []string{"/f/1/a.png", "@/srv/b.png", "/f/2/c.jpg", "/f/3/d.pdf"},
	}, buildThumb)
	if len(at.Images) != 1 || !bytes.Equal(at.Images[0].Image.Data, own.Data) || at.Images[0].Thumb == nil {
		t.Fatalf("独立图不对：%+v", at.Images)
	}
	got := map[string][]byte{}
	for _, x := range at.Files {
		if x.Shrunk != nil {
			got[x.Entry] = x.Shrunk.Image.Data
			if !x.Picture() || x.Shrunk.Thumb == nil {
				t.Errorf("%s 应有缩略图", x.Entry)
			}
		}
	}
	if len(got) != 2 || !bytes.Equal(got["/f/1/a.png"], a.Data) || !bytes.Equal(got["/f/2/c.jpg"], c.Data) {
		t.Fatalf("挂回的缩小图：%v", slices.Collect(maps.Keys(got)))
	}
	originals := map[string]string{}
	for _, im := range at.Pictures() {
		originals[im.Original] = string(im.Data)
	}
	if len(originals) != 3 || originals[""] != string(own.Data) || originals["/f/1/a.png"] != string(a.Data) || originals["/f/2/c.jpg"] != string(c.Data) {
		t.Fatalf("Pictures 不对：%v", slices.Collect(maps.Keys(originals)))
	}

	// 两阶段 PutBack（先文件后图片）与无匹配文件时的兜底
	at.Clear()
	at.PutBack(coreapi.Message{Files: []string{"/f/1/a.png", "/f/2/c.jpg"}}, buildThumb)
	at.PutBack(coreapi.Message{Images: []coreapi.Image{c}}, buildThumb)
	if len(at.Images) != 0 || at.Files[0].Shrunk != nil || at.Files[1].Shrunk == nil {
		t.Fatalf("两阶段 PutBack 结果不对：images=%d files=%+v", len(at.Images), at.Files)
	}
	at.Clear()
	at.PutBack(coreapi.Message{Images: []coreapi.Image{a}}, buildThumb)
	if len(at.Files) != 1 || at.Files[0].Entry != "/f/1/a.png" || at.Files[0].Shrunk == nil || len(at.Images) != 0 {
		t.Fatalf("无匹配文件兜底不对：files=%+v images=%d", at.Files, len(at.Images))
	}

	// Loading 占用名额时独立图不超过 MaxImages
	at.Clear()
	at.Loading = attach.MaxImages - 1
	at.PutBack(coreapi.Message{Images: []coreapi.Image{own, own}}, nil)
	if len(at.Images) != 1 {
		t.Fatalf("Loading 占名额后只应放入 1 张图，实际 %d", len(at.Images))
	}
}
