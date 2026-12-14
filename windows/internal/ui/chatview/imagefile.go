package chatview

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"time"

	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/hub/chat/items"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/viewstate"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

// 一张图能做的事：复制、另存为、用默认应用打开、存过的在文件夹中显示。聊天里的图右键、看大图的右键和底栏、Ctrl+C、Ctrl+S 都走这里。
// 图要载入了、按内容认得出类型（sessionproto.ImageMime）才能做；文件名照 sessionproto.ImageFileName。
// 碰本机文件和系统的几样交给调用方给的 ImageFiles。复制、另存为、打开和拖出去（viewerdrag.go）都先经 ImageFiles.Temp 拿到这张图的
// 本地文件再用，四件事共用一份，主机上的图只经网络取一次。

// ImageFiles 是图片碰本机文件和系统的几样，由调用方给（窗口给系统的，测试给假的）。Save、Temp、Open 阻塞，在后台 goroutine 上调；
// Reveal 在界面线程上调。
type ImageFiles interface {
	// Save 弹系统的保存对话框（默认文件名 name），把 data 写到选好的地方；返回存到哪，取消了是空的。
	Save(data []byte, name string) (path string, err error)
	// Temp 把缓存键为 key 的图以文件名 name 写进 Zeta 自己的临时目录，返回路径：复制、保存读的，拖出去、交给默认应用打开的都是它。
	// data 取它的原始数据；同一张图写过了直接返回那个文件，不再取；同一张图同时来几次只取、只写一次。
	Temp(key, name string, data func() ([]byte, error)) (path string, err error)
	// Open 用系统给这种文件的默认应用打开 path。
	Open(path string) error
	// Reveal 在文件管理器里打开 path 所在的文件夹并选中它。
	Reveal(path string)
}

func imageRef(im items.Image) string {
	if im.Path != "" {
		return im.Path
	}
	switch im.Kind {
	case items.File:
		return im.Path
	case items.Remote, items.Linked:
		return im.URL
	}
	return ""
}

func pngOf(data []byte) ([]byte, error) {
	if sessionproto.ImageMime(data) == "image/png" {
		return data, nil
	}
	if sessionproto.IsSVG(data) {
		return svgToPNG(data)
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func svgToPNG(data []byte) ([]byte, error) {
	s, err := ui.ParseSVG(data)
	if err != nil {
		return nil, err
	}
	sw, sh := s.Size()
	if sw <= 0 || sh <= 0 {
		return nil, errors.New(locales.ChatImageUnavailable())
	}
	scale := 1.0
	longest := max(float64(sw), float64(sh))
	if longest < 512 {
		scale = min(4.0, 512.0/longest)
	} else if longest > 2048 {
		scale = 2048.0 / longest
	}
	w := max(1, int(math.Round(float64(sw)*scale)))
	h := max(1, int(math.Round(float64(sh)*scale)))
	rgba := s.WithDark(false).Image(w, h, color.Black)
	var buf bytes.Buffer
	if err := png.Encode(&buf, rgba); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// outcome 是一件事做完的结果：要告诉用户的一句（成功了也可能是空的），复制时转好的 PNG（剪贴板要在界面线程上写），
// 保存成功时存到哪。
type outcome struct {
	note  string
	clip  []byte
	saved string
}

// task 的状态由完成回调在界面线程上更新，切换图片后后台操作仍会交付给原窗口。
type task struct {
	inViewer    bool
	done        bool
	note, saved string
}

type imageAction int

const (
	actCopy imageAction = iota
	actSave
	actOpen
)

// export 是把图 im（认出的类型 mime）交出去时用的文件名，和取它原始数据的办法（阻塞，在后台调）。
// 复制、保存、打开（start）和拖出去（Viewer.prepare）都照它交给 ImageFiles.Temp。
func (ch *Chat) export(im items.Image, mime string) (name string, fetch func() ([]byte, error)) {
	return exportName(im, mime), ch.fetcher(im)
}

func exportName(im items.Image, mime string) string {
	if mime == "image/svg+xml" {
		mime = "image/svg"
	}
	return sessionproto.ImageFileName(imageRef(im), mime, time.Now())
}

// start 在后台对图 im（缓存键 key，认出的类型 mime）做 act，做完让窗口重画。Files 没给时保存、打开什么也不做（调用方不给这两项）。
func (ch *Chat) start(im items.Image, key, mime string, act imageAction) *task {
	files := ch.Files
	name, fetch := ch.export(im, mime)
	return ch.runTask(key, act, func() (outcome, error) { return act.do(files, key, name, fetch) })
}

func (ch *Chat) startFetched(im items.Image, key string, act imageAction) *task {
	files, fetch := ch.Files, ch.fetcher(im)
	return ch.runTask(key, act, func() (outcome, error) {
		data, err := fetch()
		if err != nil {
			return outcome{}, err
		}
		mime := sessionproto.ImageOrSVGMime(data)
		if mime == "" {
			return outcome{}, errors.New(locales.ChatImageUnavailable())
		}
		return act.do(files, key, exportName(im, mime), func() ([]byte, error) { return data, nil })
	})
}

// runTask 在后台跑 work（对缓存键 key 的图做 act），把结果（出错时是 act 的失败提示）记进任务，再让窗口重画。
func (ch *Chat) runTask(key string, act imageAction, work func() (outcome, error)) *task {
	c := ui.Current()
	files, savedPaths := ch.Files, ch.saved
	s := new(task)
	go func() {
		out, err := work()
		if err != nil {
			out = outcome{note: act.failure(err.Error())}
		}
		c.Post(func() {
			s.done, s.note, s.saved = true, out.note, out.saved
			if out.clip != nil {
				c.Clipboard().SetData(transfer.New(transfer.NewItem(transfer.Bytes(transfer.PNG, out.clip))))
			}
			if out.saved != "" {
				savedPaths[key] = out.saved
			}
			if !s.inViewer {
				out.notify(c, files)
			}
			viewstate.Refresh()
		})
	}()
	return s
}

// do 做这件事（在后台）：先经 files.Temp 拿到这张图的本地文件（name 是文件名，fetch 取原始数据），打开的交给默认应用，
// 复制、保存的读它。没给 files 时（只有复制会走到这里）直接取。
func (act imageAction) do(files ImageFiles, key, name string, fetch func() ([]byte, error)) (outcome, error) {
	read := fetch
	if files != nil {
		path, err := files.Temp(key, name, fetch)
		if err != nil {
			return outcome{}, err
		}
		if act == actOpen {
			return outcome{}, files.Open(path)
		}
		read = func() ([]byte, error) { return os.ReadFile(path) }
	}
	data, err := read()
	if err != nil {
		return outcome{}, err
	}
	if act == actSave {
		saved, err := files.Save(data, name)
		if saved == "" || err != nil {
			return outcome{}, err
		}
		return outcome{note: locales.ChatImageSaved(saved), saved: saved}, nil
	}
	clip, err := pngOf(data)
	if err != nil {
		return outcome{}, err
	}
	return outcome{note: locales.ChatImageCopied(), clip: clip}, nil
}

func (act imageAction) failure(err string) string {
	switch act {
	case actSave:
		return locales.ChatImageSaveFailed(err)
	case actOpen:
		return locales.ChatImageOpenFailed(err)
	}
	return locales.ChatImageCopyFailed(err)
}

// hasImageMenuFor：缓存键为 key 的图右键有菜单（imageMenu 里至少有一项）。看大图里据此决定挂不挂右键菜单。在界面线程上调。
func (ch *Chat) hasImageMenuFor(im items.Image, key string) bool {
	return ch.exportableImage(im) != "" || ch.revealable(key) != ""
}

// revealable 是缓存键为 key 的图这次存到过的地方（能在文件夹中显示），没存过或没给 Files 时为空。
func (ch *Chat) revealable(key string) string {
	if ch.Files == nil {
		return ""
	}
	return ch.saved[key]
}

// imageMenu 是一张图（缓存键 key）的右键菜单：复制图片、另存为…、用默认应用打开，这张图这次存到过本机时再加「在文件夹中显示」。
// 图要载入了、认得出类型（ready）才有导出项；canCopy 控制是否支持复制为位图；busy 时（看大图里上一件还没做完）它们是灰的。keys 时在项后面写上看大图里的快捷键。选了的交给 act。
// 挂不挂菜单由调用方定。
func (ch *Chat) imageMenu(m *ui.Menu, key string, ready, canCopy, busy, keys bool, act func(imageAction)) {
	if ready {
		copyItem := m.Item(locales.ChatImageCopy()).Disabled(busy || !canCopy)
		save := m.Item(locales.ChatImageSaveAs()).Disabled(busy || ch.Files == nil)
		if keys {
			copyItem.Shortcut(ui.Cmd, ui.KeyC)
			save.Shortcut(ui.Cmd, ui.KeyS)
		}
		copyItem.OnClick(func() { act(actCopy) })
		save.OnClick(func() { act(actSave) })
		m.Item(locales.ChatImageOpen()).Disabled(busy || ch.Files == nil).OnClick(func() {
			act(actOpen)
		})
	}
	if saved := ch.revealable(key); saved != "" {
		m.Separator()
		m.Item(locales.ChatShowInFolder()).OnClick(func() {
			ch.Files.Reveal(saved)
		})
	}
}

// notify 显示聊天图片右键操作的结果，保存成功时可直接定位文件。
func (out outcome) notify(c *ui.Context, files ImageFiles) {
	switch {
	case out.saved != "" && files != nil:
		c.AddToast(ui.Toast{Title: out.note, Action: locales.ChatShowInFolder(), OnAction: func() { files.Reveal(out.saved) }})
	case out.note != "":
		c.Toast(out.note)
	}
}
