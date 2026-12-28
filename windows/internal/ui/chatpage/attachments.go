package chatpage

import (
	"cmp"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/hub/attach"
	"github.com/dzshzx/Zeta/hub/chat/items"
	comp "github.com/dzshzx/Zeta/hub/composer"
	"github.com/dzshzx/Zeta/hub/host"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/chatview"
	"github.com/dzshzx/Zeta/windows/internal/ui/viewstate"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

// 输入栏的附件：上传、缩图编码与待发队列复用 hub/composer.Attachments，
// 这里只保留桌面端的缩略图解码（*ui.Bitmap）、标签文案、看原图、剪贴板粘贴与系统对话框适配。

// 常规窗口中给图片留足预览空间。缩短窗口时优先保住输入区和发送按钮。
const thumbSide = 256

func draftThumbSize() style.Length {
	return style.Px(min(122, max(48, ui.Current().Size().Get().Height-420)))
}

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

func fileThumb(f *comp.QueuedFile) *ui.Bitmap {
	if f == nil {
		return nil
	}
	b, _ := f.Thumb.(*ui.Bitmap)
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

type attachmentText struct {
	label, detail, tip string
}

// 文件名已在卡片首行，副标题只放状态和大小。读屏和悬停提示使用完整说明。
func fileText(f *comp.QueuedFile) attachmentText {
	status := fileStatus(f)
	label := f.Name
	if status != "" {
		label = status + " · " + label
	}
	if f.Size >= attach.NoteBytes {
		size := attach.FormatBytes(f.Size)
		label += " · " + size
		if status != "" {
			status += " · "
		}
		status += size
	}
	tip := label
	if f.Failed != "" {
		tip += "\n" + f.Failed
	}
	return attachmentText{label: label, detail: status, tip: tip}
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

func (a *Page) removeFile(p *chatPane, id int) {
	p.att.RemoveFile(id, a.composerRunner(), a.hub.UploadRemover(p.src.Backend))
}

const maxOriginalView = 32 << 20

func (a *Page) viewPicture(p *chatPane, f *comp.QueuedFile) {
	if f == nil || f.Thumb == nil {
		return
	}
	// 收集输入栏全部待发图片（本机原图 + 恢复的独立内联图），使左右方向键可在整组待发图片间切换。
	var candidates []*comp.QueuedFile
	targetIdx := -1
	for _, cur := range p.att.Files {
		if cur.Thumb != nil && cur.HasOriginal() && cur.Size <= maxOriginalView {
			if cur.ID == f.ID {
				targetIdx = len(candidates)
			}
			candidates = append(candidates, cur)
		}
	}
	if targetIdx < 0 {
		if f.Entry != "" {
			path := strings.TrimPrefix(f.Entry, "@")
			a.openImages(p.list, []items.Image{{Kind: items.File, Path: path}}, 0)
		}
		return
	}
	standalone := slices.Clone(p.att.Images)
	a.async(func() func() {
		loaded := make([]items.Image, 0, len(candidates)+len(standalone))
		openAt := 0
		for i, cur := range candidates {
			data, _ := cur.OriginalBytes()
			if len(data) == 0 {
				continue
			}
			if i == targetIdx {
				openAt = len(loaded)
			}
			key := "draft-original:" + cmp.Or(cur.ThumbHash, strconv.Itoa(cur.ID))
			loaded = append(loaded, inlineImageItem(key, "", data))
		}
		for _, im := range standalone {
			loaded = append(loaded, inlineImageItem("draft:"+im.ContentHash(), "", im.Image.Data))
		}
		return func() {
			if len(loaded) > 0 {
				a.openImages(p.list, loaded, openAt)
			}
		}
	})
}

func (a *Page) viewDraftImage(p *chatPane, im *comp.InlineImage) {
	a.viewInline(p, "draft:"+im.ContentHash(), im.Image.Data)
}

// viewInline 用看大图打开手里的一张图 data，key 是它的缓存键。
func (a *Page) viewInline(p *chatPane, key string, data []byte) {
	a.openImages(p.list, []items.Image{inlineImageItem(key, "", data)}, 0)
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

func (a *Page) pasteImage(p *chatPane, data transfer.Data) bool {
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

func (a *Page) attachProblems(p *chatPane) {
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
	widget.AlertWithDismiss(&open, locales.ComposerProblemsTitle(), message, at.ClearProblems, widget.Action{Label: locales.CommonGotIt(), Style: widget.Recommend, Run: at.ClearProblems})
}

// composerAttachments 是输入框上方一排待发的附件（同 Composer.kt 的 ComposerAttachments）：文件（正在传的带进度，
// 没传成的注明）和图片缩略图（点一下看大图），各带移除键，放不下时横着滚。
func (a *Page) composerAttachments(p *chatPane) {
	at := &p.att
	ui.Show(viewstate.Bind(func() bool { return len(at.Files)+len(at.Images)+at.Loading > 0 }), func() {
		widget.ScrollStrip().Key("attachments").Children(func() {
			ui.Row().Style(style.Padding(2, 4, 1, 4), style.Gap(8), style.Align(style.Center)).Children(func() {
				type fileTile struct {
					file           *comp.QueuedFile
					thumb          any
					label, problem string
					picture, busy  bool
				}
				ui.For(viewstate.Bind(func() []fileTile {
					rows := make([]fileTile, len(at.Files))
					for i, f := range at.Files {
						rows[i] = fileTile{f, f.Thumb, fileText(f).label, f.Failed, f.Picture(), f.Uploading() || f.ThumbLoading}
					}
					return rows
				}), func(f fileTile) int { return f.file.ID }, func(row fileTile) {
					f := row.file
					remove := viewstate.Action(func() { a.removeFile(p, f.ID) })
					if row.picture {
						attachedPicture(f, viewstate.Action(func() { a.viewPicture(p, f) }), remove)
					} else {
						attachedFile(f, remove)
					}
				})
				ui.For(viewstate.Bind(func() []*comp.InlineImage { return at.Images }), func(im *comp.InlineImage) int { return im.ID }, func(im *comp.InlineImage) {
					attachedImage(im, viewstate.Action(func() { a.viewDraftImage(p, im) }), viewstate.Action(func() { at.RemoveImage(im.ID) }))
				})
				chatBranch(func() int { return at.Loading }, func() {
					for i := range at.Loading {
						widget.Surface{Shape: widget.ShapeRow, Fill: widget.Of().Chip}.Paint(ui.Box().Key("loading/"+strconv.Itoa(i))).Style(style.Width(draftThumbSize), style.Height(draftThumbSize), style.Align(style.Center), style.Justify(style.Center)).
							Children(func() { widget.Spinner().Style(style.Width(widget.SpinnerMD), style.Height(widget.SpinnerMD)) })
					}
				})
			})
		})
	})
}

func attachedFile(f *comp.QueuedFile, remove func()) {
	k := widget.Of()
	icon := widget.IconFolder
	if !f.Folder {
		icon = chatview.FileIcon(f.Name)
	}
	text := fileText(f)
	height := float32(36)
	if text.detail != "" {
		height = 48
	}
	chip := widget.FileChipSurface(k).Paint(ui.Row()).Style(style.Height(height), style.MaxWidth(240), style.Padding(0, 4, 0, 10), style.Gap(6), style.Align(style.Center), style.Overflow(style.Clip))
	widget.Tooltip(chip, text.tip, 10)
	chip.Children(func() {
		ink, detail := k.Secondary, k.Secondary
		if f.Failed != "" {
			ink, detail = k.Error, k.Error
		}
		widget.FileChipIcon(icon, ink)
		ui.Column().Style(style.MinWidth(0), style.Shrink(1)).Children(func() {
			widget.FileChipName(f.Name).Label(text.label)
			if text.detail != "" {
				ui.Text(text.detail).Style(style.FontSize(widget.SizeBodyXS), style.TextColor(detail), style.SingleLine(true))
			}
		})
		widget.FlatButtonTip(widget.IconClose, locales.CommonRemove(), widget.FlatSM, 16).Description(text.label).KeepFocus().OnClick(viewstate.Action(remove))
	})
}

func attachedImage(im *comp.InlineImage, view, remove func()) {
	thumbTile(draftThumb(im), locales.ComposerImageAttachment(), "", nil, view, remove)
}

func attachedPicture(f *comp.QueuedFile, view, remove func()) {
	var overlay func()
	switch {
	case f.Failed != "":
		overlay = func() {
			ui.Icon(widget.IconClose).Style(style.Width(18), style.Height(18), style.TextColor(widget.Of().Error))
		}
	case f.Uploading() || f.ThumbLoading:
		overlay = func() {
			widget.Spinner().Style(style.Width(widget.SpinnerMD), style.Height(widget.SpinnerMD))
		}
	}
	thumbTile(fileThumb(f), fileText(f).label, f.Failed, overlay, view, remove)
}

func thumbTile(thumb *ui.Bitmap, label, tooltip string, overlay func(), view, remove func()) {
	k := widget.Of()
	hover := ui.NewSignal(false)
	tile := ui.Box().Style(style.Width(draftThumbSize), style.Height(draftThumbSize), style.NoShrink(true)).OnHover(hover.Set)
	tile.Children(func() {
		box := widget.PaintImage(ui.Box().Style(style.Width(style.Fill), style.Height(style.Fill)).Label(label), widget.ShapeRow, thumb, ui.Cover, 0.5, k.Chip)
		widget.Surface{Shape: widget.ShapeRow, Edge: k.Divider}.Paint(box)
		if thumb != nil {
			box.Style(widget.PointerCursor()).Role(ui.RoleButton).OnClick(viewstate.Action(view))
		}
		if tooltip != "" {
			widget.Tooltip(box, tooltip, 10)
		}
		if overlay != nil {
			box.Children(func() {
				widget.Surface{Shape: widget.ShapeRow, Fill: k.Mask}.Paint(ui.Box()).Style(style.Position(style.Absolute), style.Top(0), style.Left(0), style.Width(style.Fill), style.Height(style.Fill), style.Align(style.Center), style.Justify(style.Center)).Children(overlay)
			})
		}
		x := ui.ButtonBase().Label(locales.CommonRemove()).Description(label).KeepFocus().Style(style.Position(style.Absolute), style.Top(4), style.Right(4), style.Opacity(func() float32 {
			if hover.Get() || tile.FocusWithin() {
				return 1
			}
			return 0
		}), style.Width(20), style.Height(20), style.Radius(10), style.Align(style.Center), style.Justify(style.Center), style.Background(k.Mask), widget.PointerCursor())
		x.Children(func() {
			ui.Icon(widget.IconClose).Style(style.Width(13), style.Height(13), style.TextColor(k.OnDanger))
		})
		x.OnClick(viewstate.Action(remove))
	})
}
