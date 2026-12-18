package hub

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"

	"github.com/dzshzx/Zeta/client/sshlink"
	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/hub/locales"
)

// MaxPreviewFileBytes 是应用内直接预览文件（PDF / HTML / SVG 等）的单文件字节上限（30 MiB，与图片一致）。
// 超过上限时由界面提示用户确认下载到本地。
const MaxPreviewFileBytes int64 = 30 * 1024 * 1024

// FileClient 是针对单台设备 backend 的只读文件探测、预览与流式下载句柄。
// 由主线程调用 Hub.FileClient 获取，拿到后可在任意后台 goroutine 安全调用。
type FileClient struct {
	document string
	core     *coreapi.Client
	files    Files
	host     sshlink.Host
	ok       bool
}

// FileClient 返回设备 backend 的文件探测、文本预览与流式下载句柄（在主线程上调用）。
func (h *Hub) FileClient(backend string) FileClient {
	x, ok := h.Host(backend)
	return FileClient{
		core:  h.bulkCall(backend),
		files: h.files,
		host:  x,
		ok:    ok,
	}
}

// ListDir 列出主机目录内的文件和子目录，保留核心的排序和截断提示。
func (f FileClient) ListDir(ctx context.Context, path string) (coreapi.Listing, error) {
	if !f.ok || f.core == nil {
		return coreapi.Listing{}, locales.Err(locales.MobileDeviceGone)
	}
	return f.core.ListDir(ctx, path, false)
}

// Stat 查看主机上路径 path 的元信息与预览种类（files.stat）。
func (f FileClient) Stat(ctx context.Context, path string) (coreapi.FileStat, error) {
	if !f.ok || f.core == nil {
		return coreapi.FileStat{}, locales.Err(locales.MobileDeviceGone)
	}
	return f.core.StatFile(ctx, path)
}

// ReadText 读主机上文本文件 path 的开头内容（files.read）；maxBytes <= 0 时用核心默认值。
func (f FileClient) ReadText(ctx context.Context, path string, maxBytes int64) (coreapi.FilePreview, error) {
	if !f.ok || f.core == nil {
		return coreapi.FilePreview{}, locales.Err(locales.MobileDeviceGone)
	}
	return f.core.ReadFile(ctx, path, maxBytes)
}

// ListArchive 列出主机上压缩包 path 的目录树（files.archive_ls）。
func (f FileClient) ListArchive(ctx context.Context, path string) (coreapi.ArchiveListing, error) {
	if !f.ok || f.core == nil {
		return coreapi.ArchiveListing{}, locales.Err(locales.MobileDeviceGone)
	}
	return f.core.ListArchive(ctx, path)
}

// HTMLAssets 返回受文档所在目录约束的下载句柄。
func (f FileClient) HTMLAssets(document string) FileClient {
	f.document = document
	if document == "" {
		f.ok = false
	}
	return f
}

// Download 把主机上的普通文件 remotePath 流式写入 dst；limit > 0 时限制最大字节数。
func (f FileClient) Download(ctx context.Context, remotePath string, dst io.Writer, limit int64, progress func(int64)) (int64, error) {
	if !f.ok || f.files == nil {
		return 0, locales.Err(locales.MobileDeviceGone)
	}
	return f.files.Download(ctx, f.host, remotePath, f.document, dst, limit, progress)
}

// ReadBytes 把主机上的普通文件 remotePath 完整读入内存；limit <= 0 时默认按 MaxPreviewFileBytes 上限保护。
func (f FileClient) ReadBytes(ctx context.Context, remotePath string, limit int64) ([]byte, error) {
	if limit <= 0 {
		limit = MaxPreviewFileBytes
	}
	return readAll(func(w io.Writer) (int64, error) { return f.Download(ctx, remotePath, w, limit, nil) })
}

// readAll 把 download 写出的内容收进内存；空内容是非 nil 的空切片。
func readAll(download func(io.Writer) (int64, error)) ([]byte, error) {
	buf := bytes.NewBuffer([]byte{})
	if _, err := download(buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// WriteFileAtomic 把 write 写出的内容原子写入 localPath：先写同目录的临时文件再改名，失败时清掉临时文件。
func WriteFileAtomic(localPath string, write func(io.Writer) (int64, error)) (int64, error) {
	dir := filepath.Dir(localPath)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return 0, err
	}
	tmp, err := os.CreateTemp(dir, ".zeta-dl-*.part")
	if err != nil {
		return 0, err
	}
	tmpName := tmp.Name()
	keep := false
	defer func() {
		if !keep {
			_ = os.Remove(tmpName)
		}
	}()
	n, err := write(tmp)
	if err != nil {
		_ = tmp.Close()
		return n, err
	}
	if err := tmp.Close(); err != nil {
		return n, err
	}
	if err := os.Rename(tmpName, localPath); err != nil {
		return n, err
	}
	keep = true
	return n, nil
}

// DownloadTo 把主机上的普通文件 remotePath 流式原子写入本机 localPath（先写临时文件再改名，失败自动清理）。
// limit <= 0 表示不限制大小（用于用户主动确认的任意文件下载）。
func (f FileClient) DownloadTo(ctx context.Context, remotePath, localPath string, limit int64, progress func(int64)) (int64, error) {
	if !f.ok || f.files == nil {
		return 0, locales.Err(locales.MobileDeviceGone)
	}
	return WriteFileAtomic(localPath, func(w io.Writer) (int64, error) {
		return f.Download(ctx, remotePath, w, limit, progress)
	})
}

// DownloadArchiveEntry 把主机上压缩包 archive 内的条目 entry 流式解压写入 dst；limit <= 0 时默认按 MaxPreviewFileBytes 上限保护。
func (f FileClient) DownloadArchiveEntry(ctx context.Context, archive, entry string, dst io.Writer, limit int64, progress func(int64)) (int64, error) {
	if !f.ok || f.files == nil {
		return 0, locales.Err(locales.MobileDeviceGone)
	}
	if limit <= 0 {
		limit = MaxPreviewFileBytes
	}
	return f.files.DownloadArchiveEntry(ctx, f.host, archive, entry, dst, limit, progress)
}

// ReadArchiveEntry 把主机上压缩包 archive 内的条目 entry 解压读入内存；limit <= 0 时默认按 MaxPreviewFileBytes 上限保护。
func (f FileClient) ReadArchiveEntry(ctx context.Context, archive, entry string, limit int64) ([]byte, error) {
	return readAll(func(w io.Writer) (int64, error) { return f.DownloadArchiveEntry(ctx, archive, entry, w, limit, nil) })
}

// DownloadArchiveEntryTo 把主机上压缩包 archive 内的条目 entry 流式原子写入本机 localPath。
func (f FileClient) DownloadArchiveEntryTo(ctx context.Context, archive, entry, localPath string, limit int64, progress func(int64)) (int64, error) {
	if !f.ok || f.files == nil {
		return 0, locales.Err(locales.MobileDeviceGone)
	}
	return WriteFileAtomic(localPath, func(w io.Writer) (int64, error) {
		return f.DownloadArchiveEntry(ctx, archive, entry, w, limit, progress)
	})
}
