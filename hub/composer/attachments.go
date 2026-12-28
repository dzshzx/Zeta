package composer

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/dzshzx/Zeta/client/drafts"
	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/hub/attach"
	"github.com/dzshzx/Zeta/hub/host"
	"github.com/dzshzx/Zeta/hub/locales"
	_ "golang.org/x/image/bmp"
	_ "golang.org/x/image/webp"
)

// Runner 注入后台任务与回主循环调度，沿用 hub.Hub 注入风格。
type Runner struct {
	Run  func(func())
	Post func(func())
}

func (r Runner) run(fn func()) {
	if r.Run != nil {
		r.Run(fn)
		return
	}
	fn()
}

func (r Runner) post(fn func()) {
	if r.Post != nil {
		r.Post(fn)
		return
	}
	fn()
}

var (
	thumbSlots  = make(chan struct{}, 2)
	uploadSlots = make(chan struct{}, 4)
)

// InlineImage 是输入栏里随消息内联发送的一张图片：单独的（撤回、编辑、草稿恢复），或图片文件的缩小图。
type InlineImage struct {
	ID    int
	Image coreapi.Image
	// Thumb 供各端缓存平台侧缩略图（如桌面端的 *ui.Bitmap），由调用方在 BuildThumb 中生成。
	Thumb any
	hash  string
}

// NewInlineImage 构造一张内联图片，hash 为空时按需惰性计算，buildThumb 非空时生成平台缩略图。
func NewInlineImage(img coreapi.Image, hash string, buildThumb func(coreapi.Image) any) *InlineImage {
	var thumb any
	if buildThumb != nil {
		thumb = buildThumb(img)
	}
	return &InlineImage{Image: img, Thumb: thumb, hash: hash}
}

// ContentHash 返回图片内容的 128-bit 十六进制摘要（草稿存储文件名）。
func (im *InlineImage) ContentHash() string {
	if im.hash == "" {
		im.hash = ContentHash(im.Image.Data)
	}
	return im.hash
}

// QueuedFile 是输入栏里一个待发的文件或文件夹：正在上传、传好（Entry 不为空）或失败。
type QueuedFile struct {
	ID           int
	Name         string
	Size         int64 // 未知时为 -1
	Folder       bool
	Local        string // 本机原文件路径（如有）
	Data         []byte // 内存上传的原始字节（如粘贴图片）
	Entry        string // 传好后的主机路径（/…）或引用（@…）
	Uploaded     string // 本次草稿自行上传到设备的路径（未发送即移除时通知设备删除）
	Failed       string
	Sent         int64
	ThumbLoading bool
	Thumb        any
	ThumbHash    string
	cancel       context.CancelFunc
}

func (f *QueuedFile) Uploading() bool { return f.Entry == "" && f.Failed == "" }

// Picture 报告该附件是否作为图片缩略图展示（正在解码本地缩略图或已有缩略图）。
func (f *QueuedFile) Picture() bool { return f.ThumbLoading || f.Thumb != nil }

// Percent 返回上传进度（0～99），未知或非上传中时返回 -1。
func (f *QueuedFile) Percent() int {
	if f.Uploading() && f.Size > 0 {
		return int(min(f.Sent*100/f.Size, 99))
	}
	return -1
}

// HasOriginal 报告该附件是否有可直接读取的本机原图或原始字节。
func (f *QueuedFile) HasOriginal() bool {
	return !f.Folder && (f.Local != "" || len(f.Data) > 0)
}

// OriginalBytes 读取该附件的本机原文件或粘贴时的原始字节；无原始来源或文件夹返回 nil, nil。
func (f *QueuedFile) OriginalBytes() ([]byte, error) {
	if f.Folder {
		return nil, nil
	}
	if f.Local != "" {
		return os.ReadFile(f.Local)
	}
	if len(f.Data) > 0 {
		return f.Data, nil
	}
	return nil, nil
}

// Cancel 取消该文件正在进行的上传（如有）。
func (f *QueuedFile) Cancel() {
	if f.cancel != nil {
		f.cancel()
	}
}

func (f *QueuedFile) SetCancel(cancel context.CancelFunc) {
	f.cancel = cancel
}

// UploadOptions 封装附件上传与缩图编码的端侧回调与文案格式。
type UploadOptions struct {
	Runner           Runner
	Upload           func(context.Context, host.Upload, func(int64)) (string, error)
	BuildThumb       func(coreapi.Image) any
	FormatError      func(error) string
	TooMany          func(limit, extra int) string
	Unreadable       func(name string) string
	FolderUnreadable func(name string) string
}

func (o UploadOptions) formatErr(err error) string {
	if o.FormatError != nil {
		return o.FormatError(err)
	}
	return locales.ErrorText(err)
}

// AttachmentSnapshot 是输入栏附件状态的可恢复快照（不含 Loading 与 Problems）。
type AttachmentSnapshot struct {
	Images []*InlineImage
	Files  []*QueuedFile
	next   int
}

// Attachments 管理单个对话输入栏的待发文件、内联图片、缩图编码与上传队列。
// 所有状态读写均在主循环执行，上传与缩图编码经 Runner 调度到后台并回主循环保存状态。
type Attachments struct {
	Images   []*InlineImage
	Files    []*QueuedFile
	Loading  int // 正在从盘上异步恢复的图片张数（计入图片名额上限）
	Problems []string
	TooLarge bool

	next int
	gen  int
}

func (at *Attachments) NextID() int {
	at.next++
	return at.next
}

func (at *Attachments) Gen() int { return at.gen }

func (at *Attachments) BumpGen() int {
	at.gen++
	return at.gen
}

// Report 记录一条附件未收进来的原因。
func (at *Attachments) Report(why string, tooLarge bool) {
	at.Problems = append(at.Problems, why)
	at.TooLarge = at.TooLarge || tooLarge
}

func (at *Attachments) ClearProblems() {
	at.Problems, at.TooLarge = nil, false
}

// RoomForImages 返回还能再放几张独立内联图片。
func (at *Attachments) RoomForImages() int {
	return attach.MaxImages - len(at.Images) - at.Loading
}

// Uploading 报告是否还有上传中文件或解码中缩略图。
func (at *Attachments) Uploading() bool {
	return slices.ContainsFunc(at.Files, func(f *QueuedFile) bool { return f.Uploading() || f.ThumbLoading })
}

// Entries 返回已传好或引用的附件路径列表。
func (at *Attachments) Entries() []string {
	var out []string
	for _, f := range at.Files {
		if f.Entry != "" {
			out = append(out, f.Entry)
		}
	}
	return out
}

// Pictures 返回随消息内联发送的独立旧图片列表（已上传文件不再重复附带 1568px 缩小图）。
func (at *Attachments) Pictures() []coreapi.Image {
	var out []coreapi.Image
	for _, im := range at.Images {
		out = append(out, im.Image)
	}
	return out
}

// Clear 清空所有待发图片与文件（保留未消费的 Problems）并递增世代号。
func (at *Attachments) Clear() {
	at.Images, at.Files = nil, nil
	at.gen++
}

// Snapshot 拍一份可原样恢复的附件快照。
func (at *Attachments) Snapshot() AttachmentSnapshot {
	return AttachmentSnapshot{
		Images: slices.Clone(at.Images),
		Files:  slices.Clone(at.Files),
		next:   at.next,
	}
}

// RestoreSnapshot 将待发图片与文件替换为快照 s，并递增世代号。
func (at *Attachments) RestoreSnapshot(s AttachmentSnapshot) {
	at.Images = slices.Clone(s.Images)
	at.Files = slices.Clone(s.Files)
	at.next = max(at.next, s.next)
	at.gen++
}

func (at *Attachments) RemoveImage(id int) {
	at.Images = slices.DeleteFunc(at.Images, func(im *InlineImage) bool { return im.ID == id })
}

// RemoveFile 从输入栏移除编号为 id 的文件（上传中则取消）；若是本次自行上传好的，在后台调用 removeUpload 删除远端临时文件。
func (at *Attachments) RemoveFile(id int, runner Runner, removeUpload func(string)) *QueuedFile {
	var removed *QueuedFile
	at.Files = slices.DeleteFunc(at.Files, func(f *QueuedFile) bool {
		if f.ID != id {
			return false
		}
		f.Cancel()
		removed = f
		return true
	})
	if removed != nil && removed.Uploaded != "" && removeUpload != nil {
		path := removed.Uploaded
		runner.run(func() { removeUpload(path) })
	}
	return removed
}

// Remove 同时按编号移除独立图片或文件。
func (at *Attachments) Remove(id int, runner Runner, removeUpload func(string)) {
	at.RemoveImage(id)
	at.RemoveFile(id, runner, removeUpload)
}

func (at *Attachments) CancelUploads() {
	for _, f := range at.Files {
		f.Cancel()
	}
}

func (at *Attachments) RemoveWhereFiles(gone func(*QueuedFile) bool) {
	at.Files = slices.DeleteFunc(at.Files, gone)
}

// AddImage 向输入栏追加一张独立内联图片并分配编号。
func (at *Attachments) AddImage(img coreapi.Image, hash string, thumb any) *InlineImage {
	im := &InlineImage{ID: at.NextID(), Image: img, Thumb: thumb, hash: hash}
	at.Images = append(at.Images, im)
	return im
}

// EntryFile 查找路径为 entry 的文件；不存在时追加一条已就绪的文件或文件夹条目。
func (at *Attachments) EntryFile(entry, name string) *QueuedFile {
	if i := slices.IndexFunc(at.Files, func(f *QueuedFile) bool { return f.Entry == entry }); i >= 0 {
		return at.Files[i]
	}
	f := &QueuedFile{
		ID:     at.NextID(),
		Name:   cmp.Or(name, attach.EntryName(entry)),
		Size:   -1,
		Folder: strings.HasPrefix(entry, "@") && strings.HasSuffix(entry, "/"),
		Entry:  entry,
	}
	at.Files = append(at.Files, f)
	return f
}

// PutBack 把撤回、发送失败或编辑中的消息附件放回输入栏：
// 文件路径统一恢复进 Files，无原文件路径的历史独立图片在名额允许内追加。
func (at *Attachments) PutBack(msg coreapi.Message, buildThumb func(coreapi.Image) any) {
	for _, entry := range msg.Files {
		at.EntryFile(entry, "")
	}
	for _, img := range msg.Images {
		if img.Original != "" {
			at.EntryFile(img.Original, "")
			continue
		}
		if at.RoomForImages() <= 0 {
			continue
		}
		var thumb any
		if buildThumb != nil {
			thumb = buildThumb(img)
		}
		at.AddImage(img, "", thumb)
	}
}

// AddPaths 收进一批本机路径：超出上限时截断并记问题，文件夹按 allowFolders 决定是否上传。
func (at *Attachments) AddPaths(paths []string, allowFolders bool, opts UploadOptions) {
	if len(paths) > attach.MaxFiles {
		why := locales.MobileAttachTooMany(attach.MaxFiles, len(paths)-attach.MaxFiles)
		if opts.TooMany != nil {
			why = opts.TooMany(attach.MaxFiles, len(paths)-attach.MaxFiles)
		}
		at.Report(why, false)
		paths = paths[:attach.MaxFiles]
	}
	for _, local := range paths {
		name := filepath.Base(local)
		st, err := os.Stat(local)
		switch {
		case err != nil || (!allowFolders && st.IsDir()):
			why := locales.MobileAttachUnreadable(name)
			if opts.Unreadable != nil {
				why = opts.Unreadable(name)
			}
			at.Report(why, false)
		case st.IsDir():
			at.UploadFolder(local, opts)
		default:
			at.UploadFile(host.Upload{Local: local}, name, st.Size(), opts)
		}
	}
}

// UploadFolder 计算文件夹体积并上传，传好后记为文件夹引用（@路径/）。
func (at *Attachments) UploadFolder(local string, opts UploadOptions) *QueuedFile {
	name := filepath.Base(local)
	size, err := hostlink.FolderSize(local)
	switch {
	case err != nil:
		why := locales.MobileAttachUnreadable(name)
		if opts.FolderUnreadable != nil {
			why = opts.FolderUnreadable(name)
		}
		at.Report(why, false)
		return nil
	case attach.TooLarge(size):
		at.Report(attach.TooLargeReason(name, size), true)
		return nil
	default:
		f := &QueuedFile{Name: name, Size: size, Folder: true}
		at.startUpload(host.Upload{Local: local, Folder: true}, f, opts)
		return f
	}
}

// UploadFile 上传单个文件（经 uploadSlots 限 4 路并发）；图片文件同时在后台直接解码本地预览缩略图，不生成 1568px 内联副本，解不开时回退为普通文件。
func (at *Attachments) UploadFile(u host.Upload, name string, size int64, opts UploadOptions) *QueuedFile {
	if attach.TooLarge(size) {
		at.Report(attach.TooLargeReason(name, size), true)
		return nil
	}
	wantThumb := attach.IsImage(name) && opts.BuildThumb != nil
	f := &QueuedFile{
		Name:         name,
		Size:         size,
		Local:        u.Local,
		Data:         u.Data,
		ThumbLoading: wantThumb,
	}
	at.startUpload(u, f, opts)
	if !wantThumb {
		return f
	}
	buildThumb := opts.BuildThumb
	runner := opts.Runner
	runner.run(func() {
		thumb, hash := loadUploadThumb(u, name, buildThumb)
		runner.post(func() {
			f.ThumbLoading = false
			if thumb != nil {
				f.Thumb = thumb
				f.ThumbHash = hash
			}
		})
	})
	return f
}

const maxThumbSourceBytes = 32 << 20

func loadUploadThumb(u host.Upload, name string, buildThumb func(coreapi.Image) any) (any, string) {
	thumbSlots <- struct{}{}
	defer func() { <-thumbSlots }()
	data := u.Data
	if u.Local != "" {
		fi, err := os.Stat(u.Local)
		if err != nil || fi.Size() > maxThumbSourceBytes {
			return nil, ""
		}
		if data, err = os.ReadFile(u.Local); err != nil {
			return nil, ""
		}
	}
	if len(data) == 0 || len(data) > maxThumbSourceBytes {
		return nil, ""
	}
	if _, _, err := image.DecodeConfig(bytes.NewReader(data)); err != nil {
		return nil, ""
	}
	mime := cmp.Or(sessionproto.ImageMimeByExt(name), "image/png")
	thumb := buildThumb(coreapi.Image{MediaType: mime, Data: data})
	if thumb == nil {
		return nil, ""
	}
	return thumb, ContentHash(data)
}

func (at *Attachments) startUpload(u host.Upload, f *QueuedFile, opts UploadOptions) {
	u.Limit = attach.MaxBytes
	ctx, cancel := context.WithCancel(context.Background())
	f.ID, f.cancel = at.NextID(), cancel
	at.Files = append(at.Files, f)
	upload := opts.Upload
	runner := opts.Runner
	size := f.Size
	runner.run(func() {
		select {
		case uploadSlots <- struct{}{}:
		case <-ctx.Done():
			runner.post(func() { at.finishUpload(f, "", ctx.Err(), opts) })
			return
		}
		defer func() { <-uploadSlots }()
		if err := ctx.Err(); err != nil {
			runner.post(func() { at.finishUpload(f, "", err, opts) })
			return
		}
		shown := int64(-1)
		path, err := upload(ctx, u, func(n int64) {
			if size > 0 && n*100/size != shown {
				shown = n * 100 / size
				runner.post(func() { f.Sent = n })
			}
		})
		runner.post(func() { at.finishUpload(f, path, err, opts) })
	})
}

func (at *Attachments) finishUpload(f *QueuedFile, path string, err error, opts UploadOptions) {
	f.Cancel()
	switch {
	case errors.Is(err, context.Canceled):
	case errors.Is(err, hostlink.ErrTooLarge):
		at.RemoveFile(f.ID, opts.Runner, nil)
		at.Report(attach.TooLargeReason(f.Name, -1), true)
	case err != nil:
		f.Failed = opts.formatErr(err)
	case f.Folder:
		f.Entry, f.Uploaded = hostlink.Reference(path, true), path
	default:
		f.Entry, f.Uploaded = path, path
	}
}

// AttachmentsSignature 计算文字与附件列表的草稿变更签名。
func AttachmentsSignature(text string, images []*InlineImage, files []*QueuedFile) string {
	imageHashes := make([]string, 0, len(images))
	for _, im := range images {
		imageHashes = append(imageHashes, im.ContentHash())
	}
	fileEntries := make([]string, 0, len(files))
	for _, f := range files {
		if f.Entry != "" {
			fileEntries = append(fileEntries, f.Entry)
		}
	}
	return DraftSignature(text, imageHashes, fileEntries)
}

// BuildAttachmentsDraft 构造一份待保存的草稿记录（仅包含已上传或引用的文件）。
func BuildAttachmentsDraft(key, text string, at time.Time, images []*InlineImage, files []*QueuedFile) drafts.Draft {
	var imgs []drafts.Image
	for _, im := range images {
		imgs = append(imgs, drafts.Image{ID: im.ContentHash(), Type: im.Image.MediaType, Bytes: int64(len(im.Image.Data))})
	}
	var fs []drafts.File
	for _, f := range files {
		if f.Entry != "" {
			fs = append(fs, drafts.File{Entry: f.Entry, Label: f.Name})
		}
	}
	return BuildDraftRecord(key, text, at, imgs, fs)
}
