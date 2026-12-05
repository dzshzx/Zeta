package chatpage

import (
	"context"
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/hub/attach"
	"github.com/dzshzx/Zeta/hub/chat/items"
	comp "github.com/dzshzx/Zeta/hub/composer"
	"github.com/dzshzx/Zeta/hub/host"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

// 输入栏的附件（同手机版的 IntakeSink、ComposerAttachments）：文件、文件夹和图片都把原文件传到对话所在的设备上
// （~/.cache/zeta/files/…），消息里带那边的路径；图片另做一张缩小图（attach.EncodeImage）随消息内联发给模型看，
// 输入栏里一张图只显示一个缩略图。「输入路径」引用设备上本来就有的。images 是旧消息、草稿里存着的内联图放回来时用的。
// 收不了的（太大、读不了、太多）攒在 problems 里，弹框说一次。

// draftImage 是输入栏里一张内联图：单独的（撤回、编辑的旧消息和草稿里存着的，放在 attachments.images），
// 或图片文件的缩小图（draftFile.shrunk）。
type draftImage struct {
	id    int
	image coreapi.Image
	thumb *ui.Bitmap // 解不开时是 nil，画一块灰
	// hash 是内容的编号（草稿里存图的文件名），见 contentHash。
	hash string
}

// thumbSide 是输入栏缩略图解出来的最长边（像素）：缩略图画 64 DIP，留够 200% 缩放下的清晰度，不留整张图的像素。
const thumbSide = 128

// newDraftImage 是要放进输入栏的一张图，缩略图从它解（解不开时 thumb 是 nil）。解图耗时，大图在后台调用。
func newDraftImage(img coreapi.Image) *draftImage {
	thumb, _ := ui.DecodeBitmapScaled(img.Data, thumbSide)
	return &draftImage{image: img, thumb: thumb}
}

// contentHash 复用 hub/composer.ContentHash。
func (d *draftImage) contentHash() string {
	if d.hash == "" {
		d.hash = comp.ContentHash(d.image.Data)
	}
	return d.hash
}

// draftFile 是输入栏里一个待发的文件或文件夹：正在传、传好了（entry 是消息里带的附件说明）或没传成。
type draftFile struct {
	id     int
	name   string
	size   int64 // 不知道是 -1
	folder bool
	entry  string // 传好了的主机路径（/…）或引用（@…）
	// uploaded 是这份草稿自己传到设备上的路径（撤回放回的、草稿里恢复的、输入的路径没有）：没发就移除时把那边的删掉。
	uploaded string
	// original 读这次选的本机原文件、粘贴来的原文：输入栏点开看大图时用。放回的、草稿里恢复的和文件夹没有。
	original func() ([]byte, error)
	failed   string // 没传成的原因
	sent     int64  // 已传的字节数
	// encoding 时缩小图还在做（做好才能发）；shrunk 是做好的缩小图（随消息内联发，带着输入栏的缩略图）。
	// 做不成时两样都空，只当文件。
	encoding bool
	shrunk   *draftImage
	cancel   context.CancelFunc
}

func (f *draftFile) uploading() bool { return f.entry == "" && f.failed == "" }

// picture：是张图片，输入栏里画成缩略图。
func (f *draftFile) picture() bool { return f.encoding || f.shrunk != nil }

// label 是附件上显示的字：正在传的带进度，没传成的注明。
func (f *draftFile) label() string {
	name := attach.Label(f.name, f.size)
	switch {
	case f.failed != "":
		return locales.ComposerUploadFailed(name)
	case !f.uploading():
		return name
	case f.size > 0:
		return locales.ComposerUploadingPercent(int(min(f.sent*100/f.size, 99)), name)
	}
	return locales.ComposerUploading(name)
}

// attachments 是一个对话输入栏里的图和文件，加上没收进来的原因。
type attachments struct {
	images   []*draftImage
	files    []*draftFile
	loading  int // 正在读、正在编码的图（占着名额）
	next     int
	gen      int // 附件世代号：清空、恢复快照或离开对话时递增，屏蔽晚到的异步恢复回调
	problems []string
	tooLarge bool // problems 里有因为太大没收的
}

func (at *attachments) id() int { at.next++; return at.next }

func (at *attachments) report(why string, tooLarge bool) {
	at.problems = append(at.problems, why)
	at.tooLarge = at.tooLarge || tooLarge
}

// roomForImages：还能再放几张图。
func (at *attachments) roomForImages() int { return attach.MaxImages - len(at.images) - at.loading }

// uploading：还有在传的文件、在做的缩小图（都好了才能发）。
func (at *attachments) uploading() bool {
	for _, f := range at.files {
		if f.uploading() || f.encoding {
			return true
		}
	}
	return false
}

// entries 是要随消息带上的附件说明（传好了的）。
func (at *attachments) entries() []string {
	var out []string
	for _, f := range at.files {
		if f.entry != "" {
			out = append(out, f.entry)
		}
	}
	return out
}

// pictures 是要随消息内联发的图：放回来的单独的图，和传好了的图片文件的缩小图（Original 是它的附件说明，
// 排序由核心做）。
func (at *attachments) pictures() []coreapi.Image {
	var out []coreapi.Image
	for _, im := range at.images {
		out = append(out, im.image)
	}
	for _, f := range at.files {
		if f.entry != "" && f.shrunk != nil {
			img := f.shrunk.image
			img.Original = f.entry
			out = append(out, img)
		}
	}
	return out
}

// composerSnapshot 是输入栏里的字和附件（图、文件），收起来以后能原样放回：离开对话时收着的草稿，开始编辑消息前输入栏里的。
type composerSnapshot struct {
	text string
	att  attachments
}

// snapshot 收起输入栏现在的字和附件。正在读的图和还没说的问题不算：它们落回的是当时的输入栏。
func (p *chatPane) snapshot() composerSnapshot {
	return composerSnapshot{
		text: p.draft,
		att: attachments{
			images: slices.Clone(p.att.images),
			files:  slices.Clone(p.att.files),
			next:   p.att.next,
		},
	}
}

// restore 把输入栏的字和附件换成 s（正在读的图、还没说的问题照旧）。附件的编号接着 s 的往后排，不和放回来的重号。
func (p *chatPane) restore(s composerSnapshot) {
	p.draft = s.text
	p.att.images, p.att.files = slices.Clone(s.att.images), slices.Clone(s.att.files)
	p.att.next = max(p.att.next, s.att.next)
	p.att.gen++
}

// clear 发出去以后清掉图和文件（没收进来的说明留着）。
func (at *attachments) clear() {
	at.images, at.files = nil, nil
	at.gen++
}

func (at *attachments) removeImage(id int) {
	at.images = removeWhere(at.images, func(im *draftImage) bool { return im.id == id })
}

// removeFile 是用户点了附件上的移除：从输入栏拿掉（在传的取消），这份草稿自己传好的那份在后台从设备上删掉。
func (a *Page) removeFile(p *chatPane, id int) {
	if f := p.att.removeFile(id); f != nil && f.uploaded != "" {
		remove, path := a.hub.UploadRemover(p.src.Backend), f.uploaded
		a.run(func() { remove(path) })
	}
}

// maxOriginalView：看大图时本机原文件整份读进内存（再经内联图交给看大图），超过这么大的不读，看缩小图。
const maxOriginalView = 32 << 20

// viewPicture 看输入栏里一张待发的图片文件：有本机原文件、粘贴来的原文时看原图（直接读本机，不经设备），
// 没有、读不了、太大时看缩小图。
func (a *Page) viewPicture(p *chatPane, f *draftFile) {
	shrunk := f.shrunk
	if shrunk == nil {
		return
	}
	read := f.original
	if read == nil || f.size > maxOriginalView {
		a.viewDraftImage(p, shrunk)
		return
	}
	a.async(func() func() {
		data, _ := read()
		return func() {
			if len(data) == 0 {
				a.viewDraftImage(p, shrunk)
				return
			}
			a.viewInline(p, "draft-original:"+shrunk.contentHash(), data)
		}
	})
}

// viewDraftImage 看输入栏里一张内联图（放回的、草稿里存着的，或图片文件的缩小图）。
func (a *Page) viewDraftImage(p *chatPane, im *draftImage) {
	a.viewInline(p, "draft:"+im.contentHash(), im.image.Data)
}

// viewInline 用看大图打开手里的一张图 data，key 是它的缓存键。
func (a *Page) viewInline(p *chatPane, key string, data []byte) {
	a.openImages(p.list, []items.Image{{Kind: items.Inline, Key: key, Data: base64.StdEncoding.EncodeToString(data)}}, 0)
}

// removeFile 从输入栏拿掉 id 那个文件（在传的取消），返回它；没有这个时是 nil。
func (at *attachments) removeFile(id int) (removed *draftFile) {
	at.files = removeWhere(at.files, func(f *draftFile) bool {
		if f.id != id {
			return false
		}
		if f.cancel != nil {
			f.cancel()
		}
		removed = f
		return true
	})
	return removed
}

func removeWhere[T any](list []T, gone func(T) bool) []T {
	var out []T
	for _, x := range list {
		if !gone(x) {
			out = append(out, x)
		}
	}
	return out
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
	at := &p.att
	if len(paths) > attach.MaxFiles {
		at.report(locales.ComposerTooManyFiles(attach.MaxFiles, len(paths)-attach.MaxFiles), false)
		paths = paths[:attach.MaxFiles]
	}
	for _, local := range paths {
		st, err := os.Stat(local)
		switch {
		case err != nil:
			at.report(locales.ComposerUnreadable(filepath.Base(local)), false)
		case st.IsDir():
			a.uploadFolder(p, local)
		default:
			a.uploadFile(p, host.Upload{Local: local}, filepath.Base(local), st.Size())
		}
	}
}

// uploadFile 把一个文件传到对话所在的设备上；太大的不传。图片另在后台做一张缩小图（attach.EncodeImage）随消息内联发给模型看，
// 输入栏的缩略图也从它解；做不成（不是认得的图）就只当文件。
func (a *Page) uploadFile(p *chatPane, u host.Upload, name string, size int64) {
	if attach.TooLarge(size) {
		p.att.report(attach.TooLargeReason(name, size), true)
		return
	}
	f := &draftFile{name: name, size: size, encoding: attach.IsImage(name)}
	a.startUpload(p, u, f)
	if !f.encoding {
		return
	}
	a.async(func() func() {
		im, err := shrunkImage(u)
		return func() {
			f.encoding = false
			if err == nil {
				f.shrunk = im
			}
		}
	})
}

// encodeSlots 限制同时做缩小图的个数：一次选很多张大图时不同时整张解码，占住几倍的内存。
var encodeSlots = make(chan struct{}, 2)

// shrunkImage 是要传的图片的缩小图：读本机的原文件或粘贴的数据（编码和解缩略图都耗时，在后台调用）。
func shrunkImage(u host.Upload) (*draftImage, error) {
	encodeSlots <- struct{}{}
	defer func() { <-encodeSlots }()
	data := u.Data
	if u.Local != "" {
		var err error
		if data, err = os.ReadFile(u.Local); err != nil {
			return nil, err
		}
	}
	img, err := attach.EncodeImage(data)
	if err != nil {
		return nil, err
	}
	return newDraftImage(img), nil
}

// uploadFolder 把本机的文件夹整个传上去，传好后当文件夹引用（@路径/）。
func (a *Page) uploadFolder(p *chatPane, local string) {
	name := filepath.Base(local)
	size, err := hostlink.FolderSize(local)
	switch {
	case err != nil:
		p.att.report(locales.ComposerFolderUnreadable(name), false)
	case attach.TooLarge(size):
		p.att.report(attach.TooLargeReason(name, size), true)
	default:
		a.startUpload(p, host.Upload{Local: local, Folder: true}, &draftFile{name: name, size: size, folder: true})
	}
}

// startUpload 在后台传 u，进度和结果记在 f 上（在主线程改）；点了附件上的移除就取消。
func (a *Page) startUpload(p *chatPane, u host.Upload, f *draftFile) {
	u.Limit = attach.MaxBytes
	ctx, cancel := context.WithCancel(context.Background())
	f.id, f.cancel = p.att.id(), cancel
	switch {
	case u.Folder:
	case u.Local != "":
		f.original = func() ([]byte, error) { return os.ReadFile(u.Local) }
	default:
		f.original = func() ([]byte, error) { return u.Data, nil }
	}
	p.att.files = append(p.att.files, f)
	upload := a.hub.Uploader(p.src.Backend)
	a.run(func() {
		shown := int64(-1)
		path, err := upload(ctx, u, func(n int64) {
			// 进度按百分之一报回主线程，免得大文件每一块都重画一次
			if f.size > 0 && n*100/f.size != shown {
				shown = n * 100 / f.size
				a.post(func() { f.sent = n })
			}
		})
		a.post(func() { a.uploaded(p, f, path, err) })
	})
}

// uploaded 记下传的结果。被移除（取消）的已经不在输入栏里，什么也不做。
func (a *Page) uploaded(p *chatPane, f *draftFile, path string, err error) {
	f.cancel()
	switch {
	case errors.Is(err, context.Canceled):
	case errors.Is(err, hostlink.ErrTooLarge):
		p.att.removeFile(f.id)
		p.att.report(attach.TooLargeReason(f.name, -1), true)
	case err != nil:
		f.failed = err.Error()
	case f.folder:
		f.entry, f.uploaded = hostlink.Reference(path, true), path
	default:
		f.entry, f.uploaded = path, path
	}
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
		a.uploadFile(p, host.Upload{Name: name, Data: png}, name, int64(len(png)))
		return true
	}
	return false
}

// putBack 把撤回的、没发出去的一条放回输入栏：文字接在已有的前面，附件说明补上没有的，图补上放得下的。
// 带 Original 的图是那个图片文件的缩小图，挂回文件上（文件不在输入栏里时先加上），不另放一份。
func (p *chatPane) putBack(m coreapi.Message) {
	at := &p.att
	if m.Text != "" {
		p.recall(m.Text)
	}
	for _, entry := range m.Files {
		at.entryFile(entry)
	}
	for _, img := range m.Images {
		if img.Original != "" {
			if f := at.entryFile(img.Original); f.shrunk == nil {
				f.shrunk = newDraftImage(img)
			}
			continue
		}
		if at.roomForImages() <= 0 {
			continue
		}
		im := newDraftImage(img)
		im.id = at.id()
		at.images = append(at.images, im)
	}
}

// entryFile 是输入栏里附件说明为 entry 的文件，没有时加上一个。
func (at *attachments) entryFile(entry string) *draftFile {
	for _, f := range at.files {
		if f.entry == entry {
			return f
		}
	}
	f := at.newEntryFile(entry, "")
	at.files = append(at.files, f)
	return f
}

// newEntryFile 是一个已经在设备上的附件（传好了的路径或引用）：name 是小标签上的名字，空着时按路径取。
func (at *attachments) newEntryFile(entry, name string) *draftFile {
	if name == "" {
		name = attach.EntryName(entry)
	}
	return &draftFile{id: at.id(), name: name, size: -1, folder: strings.HasPrefix(entry, "@") && strings.HasSuffix(entry, "/"), entry: entry}
}

// attachProblems 告诉用户哪些没有加进来、为什么（同手机版的 IntakeProblemsDialog）。
func (a *Page) attachProblems(c *ui.Context, p *chatPane) {
	at := &p.att
	open := len(at.problems) > 0
	if !open {
		return
	}
	lines := make([]string, len(at.problems))
	for i, why := range at.problems {
		lines[i] = locales.ComposerProblem(why)
	}
	message := strings.Join(lines, "\n")
	if at.tooLarge {
		message += "\n\n" + locales.ComposerTooLargeAdvice() // 跟在「太大没收」的说明后面
	}
	widget.Alert(c, &open, locales.ComposerProblemsTitle(), message, widget.Action{Label: locales.CommonGotIt(), Style: widget.Recommend})
	if !open {
		at.problems, at.tooLarge = nil, false
	}
}
