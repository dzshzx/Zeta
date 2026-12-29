// Package attach 是输入栏收附件的规矩，同 app/ 的 Attachments、FileLimits：文件（含图片）原样传到主机上
// （client/hostlink 的 Upload），太大的不收。
package attach

import (
	"path"
	"path/filepath"
	"strings"

	"github.com/dzshzx/Zeta/helper/tasks"
	"github.com/dzshzx/Zeta/hub/locales"
)

const (
	// MaxImages 是输入栏里最多恢复几张旧草稿或旧消息里的独立内联图（同 ChatScreen.kt 的 MaxAttachments）。
	MaxImages = 4
	// MaxFiles 是一次最多收几个文件。
	MaxFiles = 20
	// MaxBytes 是一个文件（文件夹是打包后的总量）最大多少：再大传上去要多占一份同样大的空间，模型也读不完。
	MaxBytes = 200_000_000
	// NoteBytes：超过它，附件上注明大小。
	NoteBytes = 10_000_000
)

// imageExtensions 是当作图片文件的扩展名：选图对话框里列的，拖进来、选的文件里当图片收的，主机上的路径也按它认。
// 同核心（helper/transcript 的 imageSuffixes）和手机版。
var imageExtensions = []string{"png", "jpg", "jpeg", "gif", "webp", "bmp", "heic", "heif", "avif"}

// ImageExtensions 是系统选图对话框里列的扩展名。
func ImageExtensions() []string { return append([]string(nil), imageExtensions...) }

func IsImage(name string) bool {
	ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(name), "."))
	for _, e := range imageExtensions {
		if ext == e {
			return true
		}
	}
	return false
}

// FitWithin 把 w×h 等比缩到最长边不超过 edge，不放大；四舍五入，至少 1（同 Images.fitWithin）。
func FitWithin(w, h, edge int) (int, int) {
	longest := max(w, h)
	if longest <= edge || longest <= 0 {
		return w, h
	}
	scale := float64(edge) / float64(longest)
	return max(1, int(float64(w)*scale+0.5)), max(1, int(float64(h)*scale+0.5))
}

// Label 是附件上显示的名字：大文件后面注明大小。size 不知道时给 -1。
func Label(name string, size int64) string {
	if size >= NoteBytes {
		return name + " · " + FormatBytes(size)
	}
	return name
}

// EntryName 是附件说明（/路径，或 @路径、@文件夹/ 的引用）的显示名：路径的最后一段，根目录是 /（同 AttachedPaths.label）。
func EntryName(entry string) string {
	name := path.Base(strings.TrimRight(strings.TrimPrefix(entry, "@"), "/"))
	if name == "." || name == "/" {
		return "/"
	}
	return name
}

// TooLarge：size 超过了上限（不知道时给 -1，不算）。
func TooLarge(size int64) bool { return size > MaxBytes }

// TooLargeReason 是没收某个文件的原因；size 是 -1 时是传到一半才发现超过上限。
func TooLargeReason(name string, size int64) string {
	if size >= 0 {
		return locales.AttachTooLargeSized(name, FormatBytes(size), FormatBytes(MaxBytes))
	}
	return locales.AttachTooLarge(name, FormatBytes(MaxBytes))
}

// FormatBytes 是给人看的大小，按 1000 进位，三位有效数字（同 helper/tasks.FormatBytes）：999 B、1.5 KB、12.3 MB、200 MB。
func FormatBytes(n int64) string { return tasks.FormatBytes(n) }
