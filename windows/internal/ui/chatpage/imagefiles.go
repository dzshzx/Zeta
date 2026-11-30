package chatpage

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/dzshzx/Zeta/hub/appversion"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/egoist/mygo"
)

// 聊天里、看大图里的图碰本机的几样（chatview.ImageFiles 的窗口实现）：另存为弹系统的保存对话框，打开、在文件夹中显示交给系统
// （都经聊天页的 System）；复制、保存、拖出去、交给默认应用打开的图先写进临时目录下 Zeta 自己的子目录，每张图（按缓存键）一个子目录，
// 文件名照 chatview 起的；写过的记在表里，这次运行里再要时直接用，不再取、不再写，同一张图同时要几次也只取、只写一次。
// 那些文件交出去以后别的程序还要读（聊天软件发送时、「照片」打开着），所以不在用完时删，而是每次启动后第一次写时清掉放了一天以上的。

// tempImageAge：临时目录里放了这么久的图片在下次启动后清掉。
const tempImageAge = 24 * time.Hour

// imageFiles 是聊天页给聊天列表的 chatview.ImageFiles。
type imageFiles struct {
	// dir 是临时图片的目录；sys 是碰系统的那几样（同 Page.sys）。
	dir string
	sys System

	mu sync.Mutex
	// temps 是这次运行里写过、正在写的临时文件（缓存键 → 那一次写）。
	temps map[string]*tempImage
	// sweep 清一次旧文件：这次运行第一次写时。
	sweep sync.Once
}

// tempImage 是一张图的一次写：写完（成不成）时关上 done，path、err 是结果。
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

func (f *imageFiles) Save(data []byte, name string) (string, error) {
	var filters []mygo.FileFilter
	if ext := strings.TrimPrefix(filepath.Ext(name), "."); ext != "" {
		filters = []mygo.FileFilter{{Name: strings.ToUpper(ext), Extensions: []string{ext}}}
	}
	return f.sys.SaveFile(locales.AppSaveImage(), name, filters, data)
}

// Temp 把缓存键为 key 的图写成临时目录里的 <缓存键的哈希>/<name>。这次运行里写过、文件还在时直接返回它；
// 正有别的在写同一张图时等那一次的结果；写坏了的下次再要时重写。
func (f *imageFiles) Temp(key, name string, data func() ([]byte, error)) (string, error) {
	f.sweep.Do(func() { sweepTempImages(f.dir, time.Now().Add(-tempImageAge)) })
	for {
		f.mu.Lock()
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

// forget 从表里拿掉 key 的那一次写 t（表里已经换成别的了就不动）。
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
	sum := sha256.Sum256([]byte(key))
	path := filepath.Join(f.dir, hex.EncodeToString(sum[:8]), name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", err
	}
	tmp := path + ".part"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return "", err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return "", err
	}
	return path, nil
}

func (f *imageFiles) Open(path string) error { return f.sys.OpenPath(path) }

func (f *imageFiles) Reveal(path string) { f.sys.Reveal(path) }

// sweepTempImages 删掉 dir 下修改时间早于 before 的子目录（每张图一个）。删不掉的（还被别的程序开着）留到下次。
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
