package files

import (
	"archive/tar"
	"archive/zip"
	"cmp"
	"compress/gzip"
	"context"
	"errors"
	"io"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

const (
	// MaxArchiveEntries 是 files.archive_ls 单次返回的最大条目数。
	MaxArchiveEntries = 5000
	// maxArchiveScanEntries 防止恶意超大目录头在排序前占用过多内存。
	maxArchiveScanEntries = 50000
	// maxTarListBytes 限制 files.archive_ls 扫描 tar / tar.gz 时的最大解压字节数（防 gzip bomb 空转 CPU）。
	maxTarListBytes int64 = 256 * 1024 * 1024
	// DefaultArchiveEntryLimit 是流式解压单个压缩包条目的默认字节上限（防 zip bomb）。
	DefaultArchiveEntryLimit int64 = 30 * 1024 * 1024
)

// ErrArchiveTooLarge 表示压缩包单条目解压后超过允许的字节上限（zip bomb 保护）。
var ErrArchiveTooLarge = errors.New("too_large")

// ArchiveErrorText 返回 archive-entry 写到标准错误的内容。
func ArchiveErrorText(err error) string {
	if errors.Is(err, ErrArchiveTooLarge) {
		return "too_large"
	}
	return AssetErrorText(err)
}

func isASCIIAlpha(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
}

func clampInt64(u uint64) int64 {
	if u > math.MaxInt64 {
		return math.MaxInt64
	}
	return int64(u)
}

func asciiLowerByte(c byte) byte {
	if c >= 'A' && c <= 'Z' {
		return c + ('a' - 'A')
	}
	return c
}

func compareASCIIFold(a, b string) int {
	n := min(len(a), len(b))
	for i := 0; i < n; i++ {
		if la, lb := asciiLowerByte(a[i]), asciiLowerByte(b[i]); la != lb {
			return cmp.Compare(la, lb)
		}
	}
	return cmp.Compare(len(a), len(b))
}

// cleanArchiveEntryPath 规整条目路径并拒绝越界的。没标 UTF-8 的名字按 GB18030 解（中文 Windows 打的包）；
// 列表与取条目都经过这里，两边名字才对得上。解码要在换反斜杠之前：GBK 的第二个字节可能就是反斜杠。
func cleanArchiveEntryPath(raw string) (clean string, isDir bool, ok bool) {
	if !utf8.ValidString(raw) {
		if s, ok := decodeGB18030([]byte(raw)); ok {
			raw = s
		} else {
			raw = displayName(raw)
		}
	}
	if raw == "" || strings.ContainsFunc(raw, unicode.IsControl) {
		return "", false, false
	}
	s := strings.ReplaceAll(raw, "\\", "/")
	// 拒绝根路径与 UNC 路径（/ 或 \ 开头）。
	if strings.HasPrefix(s, "/") {
		return "", false, false
	}
	isDir = strings.HasSuffix(s, "/")
	parts := strings.Split(s, "/")
	cleaned := make([]string, 0, len(parts))
	for _, seg := range parts {
		if seg == "" || seg == "." {
			continue
		}
		if seg == ".." {
			return "", false, false
		}
		cleaned = append(cleaned, seg)
	}
	if len(cleaned) == 0 {
		return "", false, false
	}
	// 拒绝 Windows 盘符绝对路径（如 C:\evil.txt、C:/evil.txt、./C:/evil.txt）。
	if first := cleaned[0]; len(first) >= 2 && isASCIIAlpha(first[0]) && first[1] == ':' {
		return "", false, false
	}
	return strings.Join(cleaned, "/"), isDir, true
}

func resolveArchiveFile(expandUser func(string) string, archivePath string) (absPath, format string, err error) {
	absPath, info, err := statAbs(expandUser, archivePath)
	if err != nil {
		return "", "", err
	}
	if !info.Mode().IsRegular() {
		return "", "", fsutil.NewCodedError("not_file", errors.New(absPath+" is not a regular file"))
	}
	head, err := readHead(absPath, 512)
	if err != nil {
		return "", "", fileProblem(err)
	}
	format, _ = sessionproto.ClassifyArchive(filepath.Base(absPath), head)
	if format == "" {
		return "", "", fsutil.NewCodedError("error", errors.New("unsupported archive format"))
	}
	return absPath, format, nil
}

// ListArchive 流式读取 .zip / .tar.gz / .tgz / .tar 压缩包目录头并返回排序后的目录树清单。
// 拒绝路径穿越（.. / 绝对路径 / 盘符路径）与符号链接条目，超过 MaxArchiveEntries 时截断并标明 Truncated；
// 读取 tar / tar.gz 流时响应 ctx 取消并限制解压扫描总量，到了上限只列已读到的部分（Truncated，Total 是已读到的条目数）。
func ListArchive(ctx context.Context, expandUser func(string) string, archivePath string) (sessionproto.ArchiveListing, error) {
	if err := ctx.Err(); err != nil {
		return sessionproto.ArchiveListing{}, err
	}
	absPath, format, err := resolveArchiveFile(expandUser, archivePath)
	if err != nil {
		return sessionproto.ArchiveListing{}, err
	}
	var entries []sessionproto.ArchiveEntry
	var total int
	partial := false
	if format == "zip" {
		entries, total, err = listZipArchive(absPath)
	} else {
		entries, total, err = listTarArchive(ctx, absPath, format == "tar.gz", maxTarListBytes)
		// 解压量到了上限：已经读到的照常列出，标明不全。
		if errors.Is(err, ErrArchiveTooLarge) && len(entries) > 0 {
			partial, err = true, nil
		}
	}
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return sessionproto.ArchiveListing{}, err
		}
		return sessionproto.ArchiveListing{}, fsutil.NewCodedError("error", err)
	}
	slices.SortFunc(entries, func(a, b sessionproto.ArchiveEntry) int {
		if a.Dir != b.Dir {
			if a.Dir {
				return -1
			}
			return 1
		}
		if c := compareASCIIFold(a.Path, b.Path); c != 0 {
			return c
		}
		return cmp.Compare(a.Path, b.Path)
	})
	truncated := partial || total > MaxArchiveEntries
	if len(entries) > MaxArchiveEntries {
		entries = entries[:MaxArchiveEntries]
	}
	for i := range entries {
		if !entries[i].Dir {
			entries[i].Kind, entries[i].Mime = sessionproto.ClassifyByExt(entries[i].Path)
		}
	}
	if entries == nil {
		entries = []sessionproto.ArchiveEntry{}
	}
	return sessionproto.ArchiveListing{
		Path:      absPath,
		Format:    format,
		Total:     total,
		Truncated: truncated,
		Entries:   entries,
	}, nil
}

// archiveCollector 收集压缩包条目：跳过非法与重复路径，超过扫描上限后只计数。
type archiveCollector struct {
	seen    map[string]bool
	entries []sessionproto.ArchiveEntry
	total   int
}

func (c *archiveCollector) add(rawName string, dir bool, size, compressed int64, mod time.Time) {
	clean, trailingDir, ok := cleanArchiveEntryPath(rawName)
	if !ok || c.seen[clean] {
		return
	}
	c.total++
	if len(c.entries) >= maxArchiveScanEntries {
		return
	}
	if c.seen == nil {
		c.seen = map[string]bool{}
	}
	c.seen[clean] = true
	item := sessionproto.ArchiveEntry{Path: clean, Dir: dir || trailingDir, Size: size, CompressedSize: compressed}
	if !mod.IsZero() {
		item.Mtime = mod.Unix()
	}
	c.entries = append(c.entries, item)
}

func listZipArchive(absPath string) ([]sessionproto.ArchiveEntry, int, error) {
	zr, err := zip.OpenReader(absPath)
	if err != nil {
		return nil, 0, err
	}
	defer zr.Close()
	var c archiveCollector
	for _, f := range zr.File {
		if f.Mode()&fs.ModeSymlink != 0 {
			continue
		}
		c.add(f.Name, f.FileInfo().IsDir(), clampInt64(f.UncompressedSize64), clampInt64(f.CompressedSize64), f.Modified)
	}
	return c.entries, c.total, nil
}

type boundedCtxReader struct {
	ctx       context.Context
	r         io.Reader
	remaining int64
}

func (b *boundedCtxReader) Read(p []byte) (int, error) {
	if err := b.ctx.Err(); err != nil {
		return 0, err
	}
	if b.remaining <= 0 {
		var probe [1]byte
		n, err := b.r.Read(probe[:])
		if n > 0 {
			return 0, ErrArchiveTooLarge
		}
		return 0, err
	}
	if int64(len(p)) > b.remaining {
		p = p[:b.remaining]
	}
	n, err := b.r.Read(p)
	b.remaining -= int64(n)
	return n, err
}

func openTarReader(ctx context.Context, absPath string, gzipped bool, scanLimit int64) (*tar.Reader, func(), error) {
	f, err := fsutil.OpenFile(absPath)
	if err != nil {
		return nil, nil, err
	}
	// 没压缩的 tar 直接交给 tar.Reader，它能跳读，不用把条目内容读一遍。
	var r io.Reader = f
	var gz *gzip.Reader
	if gzipped {
		gz, err = gzip.NewReader(f)
		if err != nil {
			_ = f.Close()
			return nil, nil, err
		}
		r = gz
	}
	if gzipped && scanLimit > 0 {
		r = &boundedCtxReader{ctx: ctx, r: r, remaining: scanLimit}
	}
	cleanup := func() {
		if gz != nil {
			_ = gz.Close()
		}
		_ = f.Close()
	}
	return tar.NewReader(r), cleanup, nil
}

func listTarArchive(ctx context.Context, absPath string, gzipped bool, scanLimit int64) ([]sessionproto.ArchiveEntry, int, error) {
	tr, closeTar, err := openTarReader(ctx, absPath, gzipped, scanLimit)
	if err != nil {
		return nil, 0, err
	}
	defer closeTar()
	var c archiveCollector
	for {
		if err := ctx.Err(); err != nil {
			return nil, 0, err
		}
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return c.entries, c.total, err
		}
		// 跳过符号链接、硬链接、设备节点、PAX 扩展头等非常规项。
		if hdr.Typeflag != tar.TypeDir && hdr.Typeflag != tar.TypeReg {
			continue
		}
		c.add(hdr.Name, hdr.Typeflag == tar.TypeDir, max(hdr.Size, 0), 0, hdr.ModTime)
	}
	return c.entries, c.total, nil
}

// WriteArchiveEntry 按需流式解压压缩包 archivePath 中的常规文件条目 entryPath 到 dst。
// 强制校验条目路径无穿越、拒绝目录与符号链接，并以 io.LimitReader(rc, limit+1) 防护 zip bomb。
func WriteArchiveEntry(dst io.Writer, expandUser func(string) string, archivePath, entryPath string, limit int64) error {
	want, isDir, ok := cleanArchiveEntryPath(entryPath)
	if !ok || isDir {
		return os.ErrInvalid
	}
	if limit <= 0 {
		limit = DefaultArchiveEntryLimit
	}
	absPath, format, err := resolveArchiveFile(expandUser, archivePath)
	if err != nil {
		return err
	}
	if format == "zip" {
		return writeZipEntry(dst, absPath, want, limit)
	}
	return writeTarEntry(dst, absPath, want, format == "tar.gz", limit)
}

func writeZipEntry(dst io.Writer, absPath, want string, limit int64) error {
	zr, err := zip.OpenReader(absPath)
	if err != nil {
		return err
	}
	defer zr.Close()
	for _, f := range zr.File {
		if f.Mode()&fs.ModeSymlink != 0 {
			continue
		}
		clean, trailingDir, ok := cleanArchiveEntryPath(f.Name)
		if !ok || trailingDir || f.FileInfo().IsDir() || clean != want {
			continue
		}
		if f.UncompressedSize64 > uint64(limit) {
			return ErrArchiveTooLarge
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		err = copyLimited(dst, rc, limit)
		_ = rc.Close()
		return err
	}
	return os.ErrNotExist
}

func tarEntryScanLimit(limit int64) int64 {
	if limit > (math.MaxInt64-maxTarListBytes)/4 {
		return math.MaxInt64
	}
	return max(limit*4, maxTarListBytes+limit)
}

func writeTarEntry(dst io.Writer, absPath, want string, gzipped bool, limit int64) error {
	return writeTarEntryLimited(dst, absPath, want, gzipped, limit, tarEntryScanLimit(limit))
}

func writeTarEntryLimited(dst io.Writer, absPath, want string, gzipped bool, limit, scanLimit int64) error {
	tr, closeTar, err := openTarReader(context.Background(), absPath, gzipped, scanLimit)
	if err != nil {
		return err
	}
	defer closeTar()
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return os.ErrNotExist
		}
		if err != nil {
			return err
		}
		if hdr.Typeflag != tar.TypeReg {
			continue
		}
		clean, trailingDir, ok := cleanArchiveEntryPath(hdr.Name)
		if !ok || trailingDir || clean != want {
			continue
		}
		if hdr.Size > limit {
			return ErrArchiveTooLarge
		}
		return copyLimited(dst, tr, limit)
	}
}

func copyLimited(dst io.Writer, src io.Reader, limit int64) error {
	readLimit := limit + 1
	if limit == math.MaxInt64 {
		readLimit = math.MaxInt64
	}
	n, err := io.Copy(dst, io.LimitReader(src, readLimit))
	if err != nil {
		return err
	}
	if n > limit {
		return ErrArchiveTooLarge
	}
	return nil
}
