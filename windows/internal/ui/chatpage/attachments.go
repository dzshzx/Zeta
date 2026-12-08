package chatpage

import (
	"encoding/base64"
	"os"
	"strconv"
	"strings"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/hub/attach"
	"github.com/dzshzx/Zeta/hub/chat/items"
	comp "github.com/dzshzx/Zeta/hub/composer"
	"github.com/dzshzx/Zeta/hub/host"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/chatview"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

// 输入栏的附件：上传、缩图编码与待发队列复用 hub/composer.Attachments，
// 这里只保留桌面端的缩略图解码（*ui.Bitmap）、标签文案、看原图、剪贴板粘贴与系统对话框适配。

// thumbSide 是输入栏缩略图解出来的最长边（像素）：缩略图画 64 DIP，留够 200% 缩放下的清晰度，不留整张图的像素。
const thumbSide = 128

// decodeDraftThumb 把图片字节解码为输入栏缩略图位图（解不开时返回 nil，画一块灰）。大图在后台调用。
func decodeDraftThumb(img coreapi.Image) any {
	thumb, _ := ui.DecodeBitmapScaled(img.Data, thumbSide)
	return thumb
}

func draftThumb(im *comp.InlineImage) *ui.Bitmap {
	if im == nil {
		return nil
	}
	b, _ := im.Thumb.(*ui.Bitmap)
	return b
}

// fileLabel 是附件上显示的字：正在传的带进度，没传成的注明。
func fileLabel(f *comp.QueuedFile) string {
	name := attach.Label(f.Name, f.Size)
	switch {
	case f.Failed != "":
		return locales.ComposerUploadFailed(name)
	case !f.Uploading():
		return name
	case f.Percent() >= 0:
		return locales.ComposerUploadingPercent(f.Percent(), name)
	}
	return locales.ComposerUploading(name)
}

func (a *Page) composerRunner() comp.Runner {
	return comp.Runner{
		Run:  func(fn func()) { a.run(fn) },
		Post: func(fn func()) { a.post(fn) },
	}
}

func (a *Page) uploadOptions(backend string) comp.UploadOptions {
	return comp.UploadOptions{
		Runner:           a.composerRunner(),
		Upload:           a.hub.Uploader(backend),
		BuildThumb:       decodeDraftThumb,
		TooMany:          locales.ComposerTooManyFiles,
		Unreadable:       locales.ComposerUnreadable,
		FolderUnreadable: locales.ComposerFolderUnreadable,
	}
}

// snapshot 收起输入栏现在的字和附件。正在读的图和还没说的问题不算：它们落回的是当时的输入栏。
func (p *chatPane) snapshot() comp.DraftSnapshot {
	return comp.DraftSnapshot{
		Text: p.draft,
		Att:  p.att.Snapshot(),
	}
}

// restore 把输入栏的字和附件换成 s（正在读的图、还没说的问题照旧）。
func (p *chatPane) restore(s comp.DraftSnapshot) {
	p.draft = s.Text
	p.att.RestoreSnapshot(s.Att)
}

// removeFile 是用户点了附件上的移除：从输入栏拿掉（在传的取消），这份草稿自己传好的那份在后台从设备上删掉。
func (a *Page) removeFile(p *chatPane, id int) {
	p.att.RemoveFile(id, a.composerRunner(), a.hub.UploadRemover(p.src.Backend))
}

// maxOriginalView：看大图时本机原文件整份读进内存（再经内联图交给看大图），超过这么大的不读，看缩小图。
const maxOriginalView = 32 << 20

// viewPicture 看输入栏里一张待发的图片文件：有本机原文件、粘贴来的原文时看原图（直接读本机，不经设备），
// 没有、读不了、太大时看缩小图。
func (a *Page) viewPicture(p *chatPane, f *comp.QueuedFile) {
	shrunk := f.Shrunk
	if shrunk == nil {
		return
	}
	if !f.HasOriginal() || f.Size > maxOriginalView {
		a.viewDraftImage(p, shrunk)
		return
	}
	a.async(func() func() {
		data, _ := f.OriginalBytes()
		return func() {
			if len(data) == 0 {
				a.viewDraftImage(p, shrunk)
				return
			}
			a.viewInline(p, "draft-original:"+shrunk.ContentHash(), data)
		}
	})
}

// viewDraftImage 看输入栏里一张内联图（放回的、草稿里存着的，或图片文件的缩小图）。
func (a *Page) viewDraftImage(p *chatPane, im *comp.InlineImage) {
	a.viewInline(p, "draft:"+im.ContentHash(), im.Image.Data)
}

// viewInline 用看大图打开手里的一张图 data，key 是它的缓存键。
func (a *Page) viewInline(p *chatPane, key string, data []byte) {
	a.openImages(p.list, []items.Image{{Kind: items.Inline, Key: key, Data: base64.StdEncoding.EncodeToString(data)}}, 0)
}

// System 是窗口碰这台电脑的系统的几样：选文件和保存的系统对话框、用默认应用打开、在资源管理器里选中。New 给的是真的
// （OSSystem），测试里换成假的（uitest.System），窗口、聊天页和聊天页给聊天列表的 imageFiles 都经同一个，换一处就都换了。
type System interface {
	// Pick 用系统的文件对话框选东西：images 时只列图片，folder 时选文件夹，都可以多选。取消了是空的。阻塞，在后台调用。
	Pick(title string, images, folder bool) []string
	// SaveFile 弹系统的保存对话框（标题 title、默认文件名 name、可选的类型 filters），把 data 写到选好的地方，
	// 返回存到哪，取消了是空的。阻塞，在后台调用。
	SaveFile(title, name string, filters []mygo.FileFilter, data []byte) (path string, err error)
	// OpenPath 用系统给这种文件的默认应用打开 path。
	OpenPath(path string) error
	// Reveal 在资源管理器里打开 path 所在的文件夹并选中它。
	Reveal(path string)
}

// OSSystem 是真的 System：mygo 的系统对话框和 Shell。
type OSSystem struct{}

func (OSSystem) Pick(title string, images, folder bool) []string {
	opts := mygo.OpenDialogOptions{Title: title, Multiple: true, Directory: folder}
	if images {
		opts.Filters = []mygo.FileFilter{{Name: locales.ComposerImagesFilter(), Extensions: attach.ImageExtensions()}}
	}
	paths, _ := mygo.Dialog.Open(opts)
	return paths
}

func (OSSystem) SaveFile(title, name string, filters []mygo.FileFilter, data []byte) (string, error) {
	path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{Title: title, DefaultPath: name, Filters: filters})
	if path == "" || err != nil {
		return "", err
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return "", err
	}
	return path, nil
}

func (OSSystem) OpenPath(path string) error { return mygo.Shell.OpenPath(path) }

func (OSSystem) Reveal(path string) { mygo.Shell.ShowItemInFolder(path) }

// pickAttachments 是附件菜单的「图片」「文件」「文件夹」：弹系统的对话框，选好的收进输入栏。「图片」只是对话框里只列图片。
func (a *Page) pickAttachments(images, folder bool) {
	p := a.pane
	if p == nil {
		return
	}
	title := locales.ComposerPickFiles()
	switch {
	case folder:
		title = locales.ComposerPickFolder()
	case images:
		title = locales.ComposerPickImages()
	}
	a.async(func() func() {
		paths := a.sys.Pick(title, images, folder)
		return func() { a.addPaths(p, paths) }
	})
}

// addPaths 收本机的这些路径（选的、拖进来的、粘贴的）：文件夹整个传上去，文件（图片也是）原样传上去。在主线程调用。
func (a *Page) addPaths(p *chatPane, paths []string) {
	p.att.AddPaths(paths, true, a.uploadOptions(p.src.Backend))
}

// paste 是输入框里的粘贴：剪贴板里有图或文件时收进输入栏，返回 true（不当文字贴）。
func (a *Page) paste(c *ui.Context, p *chatPane) bool {
	data := c.Services().ReadClipboardData(transfer.PNG, transfer.FileList)
	if paths, err := data.Files(); err == nil && len(paths) > 0 {
		a.addPaths(p, paths)
		return true
	}
	if png, err := data.Read(transfer.PNG); err == nil && len(png) > 0 {
		name := locales.ComposerPastedImageName(a.now().Format("20060102-150405"))
		p.att.UploadFile(host.Upload{Name: name, Data: png}, name, int64(len(png)), a.uploadOptions(p.src.Backend))
		return true
	}
	return false
}

// putBack 把撤回的、没发出去的一条放回输入栏：文字接在已有的前面，附件说明补上没有的，图补上放得下的。
func (p *chatPane) putBack(m coreapi.Message) {
	if m.Text != "" {
		p.recall(m.Text)
	}
	p.att.PutBack(m, decodeDraftThumb)
}

// attachProblems 告诉用户哪些没有加进来、为什么（同手机版的 IntakeProblemsDialog）。
func (a *Page) attachProblems(c *ui.Context, p *chatPane) {
	at := &p.att
	open := len(at.Problems) > 0
	if !open {
		return
	}
	lines := make([]string, len(at.Problems))
	for i, why := range at.Problems {
		lines[i] = locales.ComposerProblem(why)
	}
	message := strings.Join(lines, "\n")
	if at.TooLarge {
		message += "\n\n" + locales.ComposerTooLargeAdvice() // 跟在「太大没收」的说明后面
	}
	widget.Alert(c, &open, locales.ComposerProblemsTitle(), message, widget.Action{Label: locales.CommonGotIt(), Style: widget.Recommend})
	if !open {
		at.ClearProblems()
	}
}

// composerAttachments 是输入框上方一排待发的附件（同 Composer.kt 的 ComposerAttachments）：文件（正在传的带进度，
// 没传成的注明）和图片缩略图（点一下看大图），各带移除键，放不下时横着滚。
func (a *Page) composerAttachments(c *ui.Context, p *chatPane) {
	at := &p.att
	if len(at.Files) == 0 && len(at.Images) == 0 && at.Loading == 0 {
		return
	}
	ui.ScrollHorizontal(c.Key("attachments")).FillWidth().Children(func() {
		ui.Row(c).Padding(2, 4, 6, 4).Gap(8).AlignItems(ui.Center).Children(func() {
			for _, f := range at.Files {
				fc, remove := c.Key("file/"+strconv.Itoa(f.ID)), func() { a.removeFile(p, f.ID) }
				if f.Picture() {
					attachedPicture(fc, f, func() { a.viewPicture(p, f) }, remove)
				} else {
					attachedFile(fc, f, remove)
				}
			}
			for _, im := range at.Images {
				attachedImage(c.Key("image/"+strconv.Itoa(im.ID)), im, func() { a.viewDraftImage(p, im) }, func() { at.RemoveImage(im.ID) })
			}
			for i := range at.Loading {
				ui.Box(c.Key("loading/"+strconv.Itoa(i))).Size(64, 64).Radius(widget.RadiusLG).Background(widget.Of(c).Chip).Center().
					Children(func() { widget.Spinner(c).Size(widget.SpinnerMD, widget.SpinnerMD) })
			}
		})
	})
}

// attachedFile 是一个待发文件的小标签：图标、名字（最宽 240），右边移除。没传成的把原因放在悬停提示里。
func attachedFile(c *ui.Context, f *comp.QueuedFile, remove func()) {
	k := widget.Of(c)
	icon := widget.IconFolder
	if !f.Folder {
		icon = chatview.FileIcon(f.Name)
	}
	// 同 Compose 的 FileChip：输入栏底色上一层淡淡的灰，主题色的文件图标
	chip := widget.Surface{Shape: widget.Rounded(12, 2.5), Fill: k.Text.Alpha(0.055)}.Paint(ui.Row(c)).Height(36).MaxWidth(240).Padding(0, 4, 0, 10).
		Gap(6).AlignItems(ui.Center).Clip()
	if f.Failed != "" {
		widget.Tooltip(c, chip, f.Failed, 10)
	}
	chip.Children(func() {
		color := k.PrimaryText
		if f.Failed != "" {
			color = k.Error
		}
		ui.Icon(c, icon).Size(16, 16).TextColor(color).Shrink(0)
		ui.Text(c, fileLabel(f)).FontSize(widget.SizeBodyM).TextColor(k.Text).SingleLine().Ellipsis("…").Shrink(1).MinWidth(0)
		widget.FlatButtonTip(c, widget.IconClose, locales.CommonRemove(), widget.FlatSM, widget.FlatIconSM, 16).OnClick(remove)
	})
}

// attachedImage 是一张待发的内联图（旧消息、草稿里存着的）的缩略图，点了看大图（view），右上角是移除键。
func attachedImage(c *ui.Context, im *comp.InlineImage, view, remove func()) {
	thumbTile(c, draftThumb(im), locales.ComposerImageAttachment(), "", nil, view, remove)
}

// attachedPicture 是一张要传到设备上的图片：缩略图（缩小图还没做好时是灰块），正在传、正在做缩小图时上面转圈，没传成时标红、原因放在悬停提示里。
// 缩略图有了以后点一下看大图（view）。
func attachedPicture(c *ui.Context, f *comp.QueuedFile, view, remove func()) {
	var overlay func()
	switch {
	case f.Failed != "":
		overlay = func() { ui.Icon(c, widget.IconClose).Size(18, 18).TextColor(widget.Of(c).Error) }
	case f.Uploading() || f.Encoding:
		overlay = func() { widget.Spinner(c).Size(widget.SpinnerMD, widget.SpinnerMD) }
	}
	thumbTile(c, draftThumb(f.Shrunk), fileLabel(f), f.Failed, overlay, view, remove)
}

// thumbTile 是输入栏里的一块缩略图（64，12 的圆角）：thumb 是 nil 时是灰块，overlay 不是 nil 时盖一层半透明画上它，右上角是移除键。
// 有缩略图时点它看大图（view）。
func thumbTile(c *ui.Context, thumb *ui.Bitmap, label, tooltip string, overlay func(), view, remove func()) {
	k := widget.Of(c)
	ui.Box(c).Size(64, 64).Shrink(0).Children(func() {
		box := ui.Box(c).Size(64, 64).Radius(widget.RadiusLG).Clip().Background(k.Chip).Label(label)
		if thumb != nil {
			box.Cursor(ui.CursorPointer).Role(ui.RoleButton).OnClick(view)
		}
		if tooltip != "" {
			widget.Tooltip(c, box, tooltip, 10)
		}
		box.Children(func() {
			if thumb != nil {
				ui.Image(c, thumb).Size(64, 64).Fit(ui.Cover)
			}
			if overlay != nil {
				ui.Box(c).Absolute().Top(0).Left(0).Size(64, 64).Center().Background(k.Chip.Alpha(0.7)).Children(overlay)
			}
		})
		x := ui.ButtonBase(c).Label(locales.CommonRemove()).Absolute().Top(3).Right(3).Size(20, 20).Radius(10).Center().Background(k.Mask).
			Cursor(ui.CursorPointer)
		x.Children(func() { ui.Icon(c, widget.IconClose).Size(13, 13).TextColor(ui.Hex("#FFFFFF")) })
		x.OnClick(remove)
	})
}
