package chatview

import (
	"log"

	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

// 从看大图把图拖出去（到资源管理器、聊天软件、别的程序）：给的是一个图片文件，写在 Zeta 自己的临时目录里
// （ImageFiles.Temp：同一张图这次运行里写过了直接用那个文件，复制、保存、打开用的也是它）。图成为当前这张、载入了，就在后台拿这个文件；
// 在看大图里载入的图载入时已经写好了（Chat.keepLoaded），不再取。
// 拖出去的数据一直挂在图上，因为能不能拖在按下的那一刻定；开始拖时给数据的函数在界面线程上调、要马上返回
// （transfer.Lazy 也这样要求，没有不阻塞的延后办法），所以文件还没写好时不等，这一下拖不出去。
// 没放大时按住图拖是拖出去；放大后拖动是平移，不拖出去。

// dragFile 是拖出去用的一个临时文件：后台写完（成不成）时关上 done，写成了 path 是它的路径。
type dragFile struct {
	done chan struct{}
	path string
}

// ready 是写好的路径，还没写完或没写成时为空。不阻塞。
func (d *dragFile) ready() string {
	select {
	case <-d.done:
		return d.path
	default:
		return ""
	}
}

// dragOut 让看大图里当前这张已载入的图 pic 能拖出去：在后台准备临时文件；没放大时挂上拖出去的数据。
// 认不出类型的图不能拖出去。
func (v *Viewer) dragOut(c *ui.Context, pic ui.Element, s shot) {
	if v.from.Files == nil || s.mime == "" || v.motion.closing {
		return
	}
	d := v.prepare(c, s)
	if v.zoom.zoomed() {
		return
	}
	pic.DragDataFrom(func() transfer.Data {
		v.offered = dragData(d.ready())
		return v.offered
	}, transfer.DragOptions{Done: func(r transfer.Result) {
		if r.Err != nil {
			log.Printf("chat: 拖出图片：%v", r.Err)
		}
	}})
}

// prepare 返回 s 那张图拖出去用的临时文件，还没开始准备的在后台开始写。在界面线程上调。
func (v *Viewer) prepare(c *ui.Context, s shot) *dragFile {
	if d := v.outs[s.key]; d != nil {
		return d
	}
	d := &dragFile{done: make(chan struct{})}
	v.outs[s.key] = d
	files, services := v.from.Files, c.Services()
	name, fetch := v.from.export(s.im, s.mime)
	go func() {
		path, err := files.Temp(s.key, name, fetch)
		if err != nil {
			log.Printf("chat: 拖出去用的图片文件没写成：%v", err)
		}
		d.path = path
		close(d.done)
		services.Invalidate()
	}()
	return d
}

// dragData 是拖出去给的数据：文件 path；path 为空（文件还没准备好）时什么都不给，这一下拖不出去。
func dragData(path string) transfer.Data {
	if path == "" {
		return transfer.Data{}
	}
	data, err := transfer.FileData(path)
	if err != nil {
		log.Printf("chat: 拖出图片：%v", err)
	}
	return data
}
