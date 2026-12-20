package chatpage

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/dzshzx/Zeta/helper/atomicfile"
	"github.com/dzshzx/Zeta/hub/appversion"
	"github.com/dzshzx/Zeta/windows/internal/locales"
)

// 聊天里、看大图里的图碰本机的几样（chatview.ImageFiles 的窗口实现）：另存为弹系统的保存对话框，打开、在文件夹中显示交给系统
// （都经聊天页的 System）；复制、保存、拖出去、交给默认应用打开的图先写进临时目录下 Zeta 自己的子目录，每张图（按缓存键）一个子目录，
// 文件名照 chatview 起的；写过的记在表里，这次运行里再要时直接用，不再取、不再写，同一张图同时要几次也只取、只写一次。
// 那些文件交出去以后别的程序还要读（聊天软件发送时、「照片」打开着），所以不在用完时删，而是每次启动后第一次写时清掉放了一天以上的。

const tempImageAge = 24 * time.Hour

var errImageFilesClosed = errors.New("image files closed")

type imageFiles struct {
	// dir 是临时图片的目录；sys 是碰系统的那几样（同 Page.sys）。
	dir string
	sys System

	mu     sync.Mutex
	closed bool
	ops    sync.WaitGroup
	// temps 是这次运行里写过、正在写的临时文件（缓存键 → 那一次写）。
	temps map[string]*tempImage
	// sweep 清一次旧文件：这次运行第一次写时。
	sweep sync.Once
}

type tempImage struct {
	done chan struct{}
	path string
	err  error
}

// newImageFiles 是临时目录在 dir、碰系统经 sys 的那份。
func newImageFiles(dir string, sys System) *imageFiles {
	return &imageFiles{dir: dir, sys: sys, temps: map[string]*tempImage{}}
}

// SystemTempImages 是临时图片在这台电脑上的目录：%TEMP%\<应用名>\images（正式版 Zeta，测试版 Zeta Dev）。
func SystemTempImages() string {
	return filepath.Join(os.TempDir(), appversion.Current().AppName(), "images")
}

// SystemTempFiles 是直接打开或媒体流式缓存使用的受管临时目录：%TEMP%\<应用名>\files。
func SystemTempFiles() string {
	return filepath.Join(os.TempDir(), appversion.Current().AppName(), "files")
}

func tempFilesDirFor(tempImages string) string {
	if strings.TrimSpace(tempImages) == "" {
		return SystemTempFiles()
	}
	clean := filepath.Clean(tempImages)
	if filepath.Base(clean) == "images" {
		return filepath.Join(filepath.Dir(clean), "files")
	}
	return filepath.Join(clean, "files")
}

func (f *imageFiles) beginOp() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.closed {
		return false
	}
	f.ops.Add(1)
	return true
}

func (f *imageFiles) close() {
	if f == nil {
		return
	}
	f.mu.Lock()
	f.closed = true
	f.mu.Unlock()
	f.ops.Wait()
}

// PrepareTempPath 为受管临时缓存目录准备目标路径并清理 24 小时前的过期目录。
func (f *imageFiles) PrepareTempPath(key, name string) (string, error) {
	if !f.beginOp() {
		return "", errImageFilesClosed
	}
	defer f.ops.Done()
	return f.prepareTempPath(key, name)
}

func (f *imageFiles) prepareTempPath(key, name string) (string, error) {
	f.sweep.Do(func() { sweepTempImages(f.dir, time.Now().Add(-tempImageAge)) })
	sum := sha256.Sum256([]byte(key))
	dst := filepath.Join(f.dir, hex.EncodeToString(sum[:8]), localFileName(name))
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return "", err
	}
	return dst, nil
}

func (f *imageFiles) Save(data []byte, name string) (string, error) {
	return f.sys.SaveFile(locales.AppSaveImage(), name, fileFiltersForName(name), data)
}

// Temp 把缓存键为 key 的图写成临时目录里的 <缓存键的哈希>/<name>。这次运行里写过、文件还在时直接返回它；
// 正有别的在写同一张图时等那一次的结果；写坏了的下次再要时重写。
func (f *imageFiles) Temp(key, name string, data func() ([]byte, error)) (string, error) {
	if !f.beginOp() {
		return "", errImageFilesClosed
	}
	defer f.ops.Done()
	f.sweep.Do(func() { sweepTempImages(f.dir, time.Now().Add(-tempImageAge)) })
	for {
		f.mu.Lock()
		if f.closed {
			f.mu.Unlock()
			return "", errImageFilesClosed
		}
		t := f.temps[key]
		if t == nil {
			t = &tempImage{done: make(chan struct{})}
			f.temps[key] = t
			f.mu.Unlock()
			t.path, t.err = f.write(key, name, data)
			close(t.done)
			if t.err != nil {
				f.forget(key, t)
			}
			return t.path, t.err
		}
		f.mu.Unlock()
		<-t.done
		if t.err != nil {
			return "", t.err
		}
		if _, err := os.Stat(t.path); err == nil {
			return t.path, nil
		}
		// 文件被删了（清理临时目录的、用户）：忘掉，重写
		f.forget(key, t)
	}
}

func (f *imageFiles) forget(key string, t *tempImage) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.temps[key] == t {
		delete(f.temps, key)
	}
}

// write 取图的数据写进 <缓存键的哈希>/<name>：先写 .part 再改名，别的程序拿到的总是写完的。
func (f *imageFiles) write(key, name string, data func() ([]byte, error)) (string, error) {
	b, err := data()
	if err != nil {
		return "", err
	}
	path, err := f.prepareTempPath(key, name)
	if err != nil {
		return "", err
	}
	if err := atomicfile.WriteAtomic(path, b); err != nil {
		return "", err
	}
	return path, nil
}

func (f *imageFiles) Open(path string) error { return f.sys.OpenPath(path) }

func (f *imageFiles) Reveal(path string) { f.sys.Reveal(path) }

func sweepTempImages(dir string, before time.Time) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		info, err := e.Info()
		if err != nil || !e.IsDir() || !info.ModTime().Before(before) {
			continue
		}
		_ = os.RemoveAll(filepath.Join(dir, e.Name()))
	}
}
