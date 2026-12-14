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

const thumbSide = 128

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

func fileStatus(f *comp.QueuedFile) string {
	switch {
	case f.Failed != "":
		return locales.ComposerUploadFailed()
	case !f.Uploading():
		return ""
	case f.Percent() >= 0:
		return locales.ComposerUploadingPercent(f.Percent())
	default:
		return locales.ComposerUploading()
	}
}

func fileTooltip(f *comp.QueuedFile) string {
	label := fileLabel(f)
	if f.Failed != "" {
		label += "\n" + f.Failed
	}
	return label
}

func fileLabel(f *comp.QueuedFile) string {
	name := attach.Label(f.Name, f.Size)
	if status := fileStatus(f); status != "" {
		return status + " · " + name
	}
	return name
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

func (p *chatPane) snapshot() comp.DraftSnapshot {
	return comp.DraftSnapshot{
		Text: p.draft,
		Att:  p.att.Snapshot(),
	}
}

func (p *chatPane) restore(s comp.DraftSnapshot) {
	p.draft = s.Text
	p.att.RestoreSnapshot(s.Att)
}

func (a *Page) removeFile(p *chatPane, id int) {
	p.att.RemoveFile(id, a.composerRunner(), a.hub.UploadRemover(p.src.Backend))
}

const maxOriginalView = 32 << 20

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
	// SavePath 弹系统的保存对话框（标题 title、默认文件名 name、可选的类型 filters），只返回选好的本地路径，取消了为空。阻塞，在后台调用。
	SavePath(title, name string, filters []mygo.FileFilter) (path string, err error)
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

func (OSSystem) SavePath(title, name string, filters []mygo.FileFilter) (string, error) {
	return mygo.Dialog.Save(mygo.SaveDialogOptions{Title: title, DefaultPath: name, Filters: filters})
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

func (a *Page) addPaths(p *chatPane, paths []string) {
	p.att.AddPaths(paths, true, a.uploadOptions(p.src.Backend))
}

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

func (p *chatPane) putBack(m coreapi.Message) {
	if m.Text != "" {
		p.recall(m.Text)
	}
	p.att.PutBack(m, decodeDraftThumb)
}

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
				widget.Surface{Shape: widget.ShapeBlock, Fill: widget.Of(c).Chip}.Paint(ui.Box(c.Key("loading/"+strconv.Itoa(i)))).Size(64, 64).Center().
					Children(func() { widget.Spinner(c).Size(widget.SpinnerMD, widget.SpinnerMD) })
			}
		})
	})
}

func attachedFile(c *ui.Context, f *comp.QueuedFile, remove func()) {
	k := widget.Of(c)
	icon := widget.IconFolder
	if !f.Folder {
		icon = chatview.FileIcon(f.Name)
	}
	status := fileStatus(f)
	if f.Size >= attach.NoteBytes {
		if status != "" {
			status += " · "
		}
		status += attach.FormatBytes(f.Size)
	}
	chip := widget.Surface{Shape: widget.ShapeBlock, Fill: k.Tint}.Paint(ui.Row(c)).Height(36).MaxWidth(240).Padding(0, 4, 0, 10).
		Gap(6).AlignItems(ui.Center).Clip()
	if status != "" {
		chip.Height(48)
	}
	label := fileLabel(f)
	widget.Tooltip(c, chip, fileTooltip(f), 10)
	chip.Children(func() {
		ink, detail := k.PrimaryText, k.Secondary
		if f.Failed != "" {
			ink, detail = k.Error, k.Error
		}
		ui.Icon(c, icon).Size(16, 16).TextColor(ink).Shrink(0)
		ui.Column(c).MinWidth(0).Shrink(1).Children(func() {
			ui.Text(c, f.Name).Label(label).FontSize(widget.SizeBodyM).TextColor(k.Text).SingleLine().TruncateMiddle().MinWidth(0)
			if status != "" {
				ui.Text(c, status).FontSize(widget.SizeBodyXS).TextColor(detail).SingleLine()
			}
		})
		widget.FlatButtonTip(c, widget.IconClose, locales.CommonRemove(), widget.FlatSM, widget.FlatIconSM, 16).Description(label).KeepFocus().OnClick(remove)
	})
}

func attachedImage(c *ui.Context, im *comp.InlineImage, view, remove func()) {
	thumbTile(c, draftThumb(im), locales.ComposerImageAttachment(), "", nil, view, remove)
}

func attachedPicture(c *ui.Context, f *comp.QueuedFile, view, remove func()) {
	var overlay func()
	switch {
	case f.Failed != "":
		overlay = func() { ui.Icon(c, widget.IconClose).Size(18, 18).TextColor(widget.Of(c).Error) }
	case f.Uploading() || f.Encoding:
		overlay = func() { widget.Spinner(c).Size(widget.SpinnerMD, widget.SpinnerMD) }
	}
	thumbTile(c, draftThumb(f.Shrunk), fileLabel(f), fileTooltip(f), overlay, view, remove)
}

func thumbTile(c *ui.Context, thumb *ui.Bitmap, label, tooltip string, overlay func(), view, remove func()) {
	k := widget.Of(c)
	ui.Box(c).Size(64, 64).Shrink(0).Children(func() {
		box := widget.PaintImage(ui.Box(c).Size(64, 64).Label(label), widget.ShapeBlock, thumb, ui.Cover, 0.5, k.Chip)
		if thumb != nil {
			box.Cursor(ui.CursorPointer).Role(ui.RoleButton).OnClick(view)
		}
		if tooltip != "" {
			widget.Tooltip(c, box, tooltip, 10)
		}
		if overlay != nil {
			box.Children(func() {
				widget.Surface{Shape: widget.ShapeBlock, Fill: k.Mask}.Paint(ui.Box(c)).Absolute().Top(0).Left(0).Size(64, 64).Center().Children(overlay)
			})
		}
		x := ui.ButtonBase(c).Label(locales.CommonRemove()).Description(label).KeepFocus().Absolute().Top(3).Right(3).Size(20, 20).Radius(10).Center().Background(k.Mask).
			Cursor(ui.CursorPointer)
		x.Children(func() { ui.Icon(c, widget.IconClose).Size(13, 13).TextColor(k.OnDanger) })
		x.OnClick(remove)
	})
}
