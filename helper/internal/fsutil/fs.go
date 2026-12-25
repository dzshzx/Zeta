package fsutil

import (
	"errors"
	"io"
	"io/fs"
	"math"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"syscall"

	"github.com/dzshzx/Zeta/helper/atomicfile"
)

// SessionIDPattern 匹配合法的安全会话号格式（8–128 位字母/数字/下划线/连字符，首字符为字母或数字，
// 明禁 /、\、..、:、空白与空字节，跨 Go/Kotlin 双端统一）。
var SessionIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{7,127}$`)

// IsSessionID 判断 s 是否符合会话号格式。
func IsSessionID(s string) bool { return SessionIDPattern.MatchString(s) }

// AllOf 判断 items 中是否每一项都满足 ok。
func AllOf(items []string, ok func(string) bool) bool {
	for _, s := range items {
		if !ok(s) {
			return false
		}
	}
	return true
}

// IsDigits：非空、全是 ASCII 数字。
func IsDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// JoinPath 接上一段路径：后一段是绝对路径时取它，前一段以斜杠结尾时不再加斜杠。不做别的规整，
// 输出里的路径和调用方给的写法一致。
func JoinPath(a, b string) string {
	if strings.HasPrefix(b, "/") {
		return b
	}
	if a == "" || strings.HasSuffix(a, "/") {
		return a + b
	}
	return a + "/" + b
}

func BaseName(p string) string { return p[strings.LastIndexByte(p, '/')+1:] }

// DirName：最后一个斜杠之前的部分，去掉末尾多余的斜杠（全是斜杠时保留）。
func DirName(p string) string {
	head := p[:strings.LastIndexByte(p, '/')+1]
	if head != "" && strings.Trim(head, "/") != "" {
		head = strings.TrimRight(head, "/")
	}
	return head
}

// NormPath 按字面规整路径（不看符号链接）。POSIX 规定开头恰好两个斜杠的含义由实现决定，原样保留。
func NormPath(p string) string {
	c := path.Clean(p)
	if strings.HasPrefix(p, "//") && !strings.HasPrefix(p, "///") {
		if c == "/" {
			return "//"
		}
		return "/" + c
	}
	return c
}

// RealPath 求真实路径：逐段解开符号链接；不存在的部分、读不了的链接和链接成环的地方按字面接上，不报错。
// 安全检查（会话记录在不在存储根目录里、要删的东西是不是在预期的那一层）都靠它。
func RealPath(name string) string {
	r := resolver{seen: map[string]resolvedLink{}}
	if strings.HasPrefix(name, "/") {
		r.path = "/"
	} else if wd, err := os.Getwd(); err == nil {
		r.path = wd
	} else {
		r.path = "/"
	}
	r.push(strings.Split(strings.TrimRight(name, "/"), "/"))
	for r.count > 0 {
		r.step()
	}
	return r.path
}

type resolvedLink struct {
	path string
	done bool
}

type resolver struct {
	path  string
	stack []resolverItem
	count int
	seen  map[string]resolvedLink
}

type resolverItem struct {
	part   string
	marker bool
}

func (r *resolver) push(parts []string) {
	for i := len(parts) - 1; i >= 0; i-- {
		r.stack = append(r.stack, resolverItem{part: parts[i]})
	}
	r.count += len(parts)
}

func (r *resolver) pop() resolverItem {
	it := r.stack[len(r.stack)-1]
	r.stack = r.stack[:len(r.stack)-1]
	return it
}

func (r *resolver) step() {
	it := r.pop()
	if it.marker {
		r.seen[r.pop().part] = resolvedLink{path: r.path, done: true}
		return
	}
	r.count--
	switch it.part {
	case "", ".":
		return
	case "..":
		r.path = r.path[:strings.LastIndexByte(r.path, '/')]
		if r.path == "" {
			r.path = "/"
		}
		return
	}
	next := r.path + "/" + it.part
	if r.path == "/" {
		next = "/" + it.part
	}
	fi, err := os.Lstat(next)
	if err != nil || fi.Mode()&fs.ModeSymlink == 0 {
		r.path = next
		return
	}
	if link, ok := r.seen[next]; ok {
		r.path = next
		if link.done {
			r.path = link.path
		}
		return
	}
	target, err := os.Readlink(next)
	if err != nil {
		r.path = next
		return
	}
	if strings.HasPrefix(target, "/") {
		r.path = "/"
	}
	r.seen[next] = resolvedLink{}
	r.stack = append(r.stack, resolverItem{part: next}, resolverItem{marker: true})
	r.push(strings.Split(target, "/"))
}

func Lexists(p string) bool {
	_, err := os.Lstat(p)
	return err == nil
}

// IsDirFollow：是目录（跟着符号链接看）。
func IsDirFollow(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && fi.IsDir()
}

// IsRealDir：是目录本身，不是指向目录的符号链接。
func IsRealDir(p string) bool {
	fi, err := os.Lstat(p)
	return err == nil && fi.IsDir()
}

func IsLink(p string) bool {
	fi, err := os.Lstat(p)
	return err == nil && fi.Mode()&fs.ModeSymlink != 0
}

// ReadNames 按目录本身的顺序列出名字（不排序）；出错时给出已读到的部分和错误。
func ReadNames(dir string) ([]string, error) {
	f, err := os.Open(dir)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return f.Readdirnames(-1)
}

// Children 是目录里的全部名字，按字典序；读不了的目录当作空的。
func Children(dir string) []string {
	names, err := ReadNames(dir)
	if err != nil {
		return nil
	}
	sort.Strings(names)
	return names
}

// GlobNames 列目录里不以点开头、合 match 的名字，按目录本身的顺序（同 shell 通配）；dirsOnly 时只要目录（跟着链接看）。
func GlobNames(dir string, dirsOnly bool, match func(string) bool) []string {
	names, _ := ReadNames(dir)
	var out []string
	for _, n := range names {
		if strings.HasPrefix(n, ".") || (match != nil && !match(n)) {
			continue
		}
		if dirsOnly && !IsDirFollow(JoinPath(dir, n)) {
			continue
		}
		out = append(out, n)
	}
	return out
}

// MtimeOf 是修改时刻（秒，浮点）。浮点的算法定死（整秒加纳秒乘 1e-9），排序和换算成毫秒时与按 stat 浮点时间写的口径一致。
func MtimeOf(fi fs.FileInfo) float64 {
	t := fi.ModTime()
	return float64(t.Unix()) + float64(float64(t.Nanosecond())*1e-9)
}

// MtimeFollow 是 path 指向的东西的修改时刻；取不到时为 0。
func MtimeFollow(p string) float64 {
	fi, err := os.Stat(p)
	if err != nil {
		return 0
	}
	return MtimeOf(fi)
}

// SortNewestFirst 按修改时刻从新到旧排（时刻相同的保持原来的先后）。
func SortNewestFirst(paths []string) {
	times := make(map[string]float64, len(paths))
	for _, p := range paths {
		times[p] = MtimeFollow(p)
	}
	sort.SliceStable(paths, func(i, j int) bool { return times[paths[i]] > times[paths[j]] })
}

func Millis(seconds float64) int64 { return int64(seconds * 1000) }

// OpenFile 打开一个文件来读；是目录时也算打不开。
func OpenFile(p string) (*os.File, error) {
	f, err := os.Open(p)
	if err != nil {
		return nil, err
	}
	if fi, err := f.Stat(); err == nil && fi.IsDir() {
		f.Close()
		return nil, &fs.PathError{Op: "open", Path: p, Err: syscall.EISDIR}
	}
	return f, nil
}

// ReadUpTo 读满 n 字节，到文件末尾为止。
func ReadUpTo(f *os.File, n int) ([]byte, error) {
	buf := make([]byte, n)
	got, err := io.ReadFull(f, buf)
	if err == io.EOF || err == io.ErrUnexpectedEOF {
		err = nil
	}
	return buf[:got], err
}

// ErrPathOutsideBase 表示解析符号链接后的目标路径超出了限定根目录。
var ErrPathOutsideBase = errors.New("path outside base directory")

// IsSafePathSegment 判断 s 是否可安全用作单段路径名（禁止空串、"."、".."、"/"、"\" 及空字节）。
func IsSafePathSegment(s string) bool {
	if s == "" || s == "." || s == ".." {
		return false
	}
	return !strings.ContainsAny(s, "/\\\x00")
}

// ResolveContainedPath 解析 baseDir 与 target 的符号链接，确认 target 严格位于 baseDir 之内。
// 目录或目标不存在时返回底层 os.ErrNotExist 错误；路径与 baseDir 相同或越界时返回 ErrPathOutsideBase。
func ResolveContainedPath(baseDir, target string) (string, error) {
	realBase, err := filepath.EvalSymlinks(baseDir)
	if err != nil {
		return "", err
	}
	realTarget, err := filepath.EvalSymlinks(target)
	if err != nil {
		return "", err
	}
	rel, err := filepath.Rel(realBase, realTarget)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
		return "", ErrPathOutsideBase
	}
	return realTarget, nil
}

// SafeChild 判断 root 下名叫 name 的一项能不能删：只认 root 的直接下一层；它自己和 root 都不是符号链接；
// 种类和预期一致（dir 为真要真目录，否则要普通文件）；真实路径就是 root 的真实路径下的 name。能删返回真实路径。
func SafeChild(root, name string, dir bool) (string, bool) {
	if name == "" || name == "." || name == ".." || strings.ContainsAny(name, "/\x00") {
		return "", false
	}
	if IsLink(root) || !IsDirFollow(root) {
		return "", false
	}
	p := JoinPath(root, name)
	fi, err := os.Lstat(p)
	if err != nil {
		return "", false
	}
	mode := fi.Mode()
	if mode&fs.ModeSymlink != 0 || (dir && !mode.IsDir()) || (!dir && !mode.IsRegular()) {
		return "", false
	}
	real := RealPath(p)
	if real != JoinPath(RealPath(root), name) {
		return "", false
	}
	return real, true
}

// RemoveTree 删一个真目录和里面的一切，不跟进符号链接；能删多少删多少，不报错。
// p 本身是符号链接或不是目录时不动。
func RemoveTree(p string) {
	if !IsRealDir(p) {
		return
	}
	_ = os.RemoveAll(p)
}

// UnlinkFile 删一个文件（不删目录）。
func UnlinkFile(p string) error {
	if err := syscall.Unlink(p); err != nil {
		return &fs.PathError{Op: "unlink", Path: p, Err: err}
	}
	return nil
}

func IsNotExist(err error) bool { return errors.Is(err, fs.ErrNotExist) }

// WriteFileAtomic 写成 0644 的整份文件：读的一方看到的是旧的或新的整份，不会是写了一半的。
func WriteFileAtomic(path string, data []byte) error {
	return atomicfile.Write(path, data, 0o644)
}

// ReadText 读一个小文本文件，去掉首尾空白；读不了是空串。
func ReadText(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(DecodeString(data))
}

// FileStat 是文件或目录用于缓存失效判断的元数据快照。
type FileStat struct {
	Exists  bool
	Regular bool
	Size    int64
	MtimeNs int64
	Ino     uint64
}

// StatFromInfo 从 os.FileInfo 构造 FileStat。
func StatFromInfo(fi os.FileInfo) FileStat {
	return FileStat{
		Exists:  true,
		Regular: fi.Mode().IsRegular(),
		Size:    fi.Size(),
		MtimeNs: fi.ModTime().UnixNano(),
		Ino:     fileStatInode(fi),
	}
}

// StatFile 读取路径的文件元数据；不存在或不可访问时返回零值。
func StatFile(path string) FileStat {
	fi, err := os.Stat(path)
	if err != nil {
		return FileStat{}
	}
	return StatFromInfo(fi)
}

// StatDir 读取目录元数据；不存在或非目录时返回零值。
func StatDir(dir string) FileStat {
	fi, err := os.Stat(dir)
	if err != nil || !fi.IsDir() {
		return FileStat{}
	}
	return StatFromInfo(fi)
}

// OpenForScan 先以非阻塞方式打开再检查类型，避免把没有写端的管道当作记录而卡在打开操作上。
func OpenForScan(path string) (*os.File, os.FileInfo, error) {
	return openNonblocking(path, os.O_RDONLY, 0)
}

func openNonblocking(path string, flags int, mode os.FileMode) (*os.File, os.FileInfo, error) {
	f, err := os.OpenFile(path, flags|nonblock, mode)
	if err != nil {
		return nil, nil, err
	}
	fi, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return nil, nil, err
	}
	return f, fi, nil
}

// OpenRegularFile 打开普通文件并原子读取其元数据；非普通文件或出错时关闭句柄并返回错误。
func OpenRegularFile(path string) (*os.File, FileStat, error) {
	return openRegular(path, os.O_RDONLY, 0)
}

// OpenRegularAppend 非阻塞地打开普通文件追加内容，必要时创建私有文件。
func OpenRegularAppend(path string) (*os.File, error) {
	f, _, err := openRegular(path, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0600)
	return f, err
}

// ErrFileTooLarge 表示文件大小超出允许的读取上限。
var ErrFileTooLarge = errors.New("file too large")

// ReadRegularFile 只读取普通文件，不等待管道的另一端。
func ReadRegularFile(path string) ([]byte, error) {
	f, _, err := OpenRegularFile(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(f)
}

// ReadRegularFileLimit 以非阻塞方式只读取普通文件，并在文件超过 maxBytes 字节时拒绝读取并返回 ErrFileTooLarge。
func ReadRegularFileLimit(path string, maxBytes int64) ([]byte, error) {
	if maxBytes < 0 {
		return nil, os.ErrInvalid
	}
	f, st, err := OpenRegularFile(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if st.Size > maxBytes {
		return nil, ErrFileTooLarge
	}
	if maxBytes == math.MaxInt64 {
		return io.ReadAll(f)
	}
	data, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > maxBytes {
		return nil, ErrFileTooLarge
	}
	return data, nil
}

func openRegular(path string, flags int, mode os.FileMode) (*os.File, FileStat, error) {
	f, fi, err := openNonblocking(path, flags, mode)
	if err != nil {
		return nil, FileStat{}, err
	}
	st := StatFromInfo(fi)
	if !st.Regular {
		_ = f.Close()
		return nil, st, os.ErrInvalid
	}
	return f, st, nil
}

// LocalPath 把 file:// 地址换成本机路径，别的原样。
func LocalPath(s string) string {
	rest, ok := strings.CutPrefix(s, "file://")
	if !ok {
		return s
	}
	if u, err := url.Parse(s); err == nil && u.Path != "" {
		return u.Path
	}
	return rest
}
