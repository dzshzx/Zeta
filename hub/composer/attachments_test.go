package composer

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/client/sshlink"
	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/hub/attach"
	"github.com/dzshzx/Zeta/hub/host"
	"github.com/dzshzx/Zeta/hub/hubtest"
)

func loopRunner(loop *hubtest.Loop) Runner {
	return Runner{Run: func(fn func()) { go fn() }, Post: loop.Post}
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

func TestAttachmentsUploadProgressCancelAndRemoteRemove(t *testing.T) {
	loop := hubtest.NewLoop(t)
	d := hubtest.NewDevices()
	h := sshlink.Host{ID: "box", Home: "/home/box"}
	var at Attachments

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
		at.RemoveFile(upID, loopRunner(loop), func(path string) { d.RemoveUploaded(h, path) })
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

	loop.Do(func() {
		at.UploadFile(host.Upload{Name: "huge.bin", Data: []byte("x")}, "huge.bin", 10, UploadOptions{
			Runner: loopRunner(loop),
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

	loop.Do(func() {
		at.UploadFile(host.Upload{Name: "err.txt", Data: []byte("x")}, "err.txt", 1, UploadOptions{
			Runner: loopRunner(loop),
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

	var uploadedID, entryID int
	loop.Do(func() {
		f := at.UploadFile(host.Upload{Name: "a.txt", Data: []byte("hello")}, "a.txt", 5, UploadOptions{
			Runner: loopRunner(loop),
			Upload: func(ctx context.Context, u host.Upload, progress func(int64)) (string, error) {
				return d.Upload(ctx, h, u, progress)
			},
		})
		uploadedID = f.ID
		entryID = at.EntryFile("/home/box/.cache/zeta/files/old/b.txt", "").ID
	})
	waitUploadIdle(loop, &at)
	loop.Do(func() {
		at.Remove(entryID, loopRunner(loop), func(path string) { d.RemoveUploaded(h, path) })
		at.Remove(uploadedID, loopRunner(loop), func(path string) { d.RemoveUploaded(h, path) })
	})
	removed := d.WaitRemoved(1)
	if len(removed) != 1 || !strings.HasSuffix(removed[0], "/a.txt") {
		t.Fatalf("远端删除清单不对：%v", removed)
	}
}

func waitUploadIdle(loop *hubtest.Loop, at *Attachments) {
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

func TestAttachmentsImageShrinkAndFolder(t *testing.T) {
	loop := hubtest.NewLoop(t)
	d := hubtest.NewDevices()
	h := sshlink.Host{ID: "box", Home: "/home/box"}
	_, img1, img2, badImg, subDir := makeAttachmentFixtures(t)

	var thumbCalls atomic.Int32
	var at Attachments
	opts := UploadOptions{
		Runner: loopRunner(loop),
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
			if !f.Picture() || f.Thumb == nil || f.ThumbHash == "" {
				t.Fatalf("图片 %s 应生成本地预览缩略图：%+v", f.Name, f)
			}
		}
		if at.Files[2].Picture() || at.Files[2].Thumb != nil || at.Files[2].Entry == "" {
			t.Fatalf("坏图应回退为普通已上传文件：%+v", at.Files[2])
		}
		if !at.Files[3].Folder || !strings.HasPrefix(at.Files[3].Entry, "@") || !strings.HasSuffix(at.Files[3].Entry, "/") {
			t.Fatalf("文件夹应生成 @…/ 引用：%+v", at.Files[3])
		}
		if pics := at.Pictures(); len(pics) != 0 {
			t.Fatalf("已上传图片不应再随消息生成内联副本，实际 Pictures=%+v", pics)
		}
	})
	if got := thumbCalls.Load(); got != 2 {
		t.Fatalf("BuildThumb 应被调用 2 次，实际 %d 次", got)
	}
}

func TestAttachmentsUploadConcurrencyThrottledToFour(t *testing.T) {
	loop := hubtest.NewLoop(t)
	var at Attachments
	var active, peak atomic.Int32
	gate := make(chan struct{})
	started := make(chan struct{}, 10)
	opts := UploadOptions{
		Runner: loopRunner(loop),
		Upload: func(_ context.Context, u host.Upload, _ func(int64)) (string, error) {
			cur := active.Add(1)
			for {
				old := peak.Load()
				if cur <= old || peak.CompareAndSwap(old, cur) {
					break
				}
			}
			started <- struct{}{}
			<-gate
			active.Add(-1)
			return "/remote/" + u.Name, nil
		},
	}
	loop.Do(func() {
		for i := range 10 {
			at.UploadFile(host.Upload{Name: filepath.Base(fmt.Sprintf("f-%d.txt", i)), Data: []byte("x")}, fmt.Sprintf("f-%d.txt", i), 1, opts)
		}
	})
	for range 4 {
		<-started
	}
	time.Sleep(30 * time.Millisecond)
	if got := active.Load(); got != 4 {
		close(gate)
		t.Fatalf("并发上传数应限制为 4，实际 %d", got)
	}
	close(gate)
	waitUploadIdle(loop, &at)
	if got := peak.Load(); got > 4 {
		t.Fatalf("峰值并发上传数超过 4：%d", got)
	}
}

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

func TestAttachmentsPutBackRestoresFilesAndStandaloneLegacyImages(t *testing.T) {
	img := func(r uint8, original string) coreapi.Image {
		return coreapi.Image{MediaType: "image/png", Data: makePNG(40, 30, color.NRGBA{r, 0, 0, 255}), Original: original}
	}
	c, own, a := img(30, "/f/2/c.jpg"), img(10, ""), img(20, "/f/1/a.png")
	buildThumb := func(im coreapi.Image) any { return len(im.Data) }

	var at Attachments
	at.PutBack(coreapi.Message{
		Images: []coreapi.Image{c, own, a},
		Files:  []string{"/f/1/a.png", "@/srv/b.png", "/f/2/c.jpg", "/f/3/d.pdf"},
	}, buildThumb)
	if len(at.Images) != 1 || !bytes.Equal(at.Images[0].Image.Data, own.Data) || at.Images[0].Thumb == nil {
		t.Fatalf("独立旧图不对：%+v", at.Images)
	}
	if !slices.Equal(at.Entries(), []string{"/f/1/a.png", "@/srv/b.png", "/f/2/c.jpg", "/f/3/d.pdf"}) {
		t.Fatalf("Entries 不对：%v", at.Entries())
	}
	if pics := at.Pictures(); len(pics) != 1 || !bytes.Equal(pics[0].Data, own.Data) {
		t.Fatalf("Pictures 只应含独立旧图：%+v", pics)
	}

	at.Clear()
	at.PutBack(coreapi.Message{Images: []coreapi.Image{a}}, buildThumb)
	if len(at.Files) != 1 || at.Files[0].Entry != "/f/1/a.png" || len(at.Images) != 0 {
		t.Fatalf("带 Original 的图应退回为文件路径条目：files=%+v images=%d", at.Files, len(at.Images))
	}

	at.Clear()
	at.Loading = attach.MaxImages - 1
	at.PutBack(coreapi.Message{Images: []coreapi.Image{own, own}}, nil)
	if len(at.Images) != 1 {
		t.Fatalf("Loading 占名额后只应放入 1 张图，实际 %d", len(at.Images))
	}
}
