package files

import (
	"bytes"
	"errors"
	"io"
	"io/fs"
	"os"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"unicode/utf8"

	"github.com/dzshzx/Zeta/helper/internal/fsutil"
)

// 文件浏览（ls、read）和共享文件夹（mounts）。

const (
	MaxList      = 2000
	MaxRead      = 4 * 1024 * 1024
	PreviewBytes = 256 * 1024
	mountDir     = "/mnt/shared"

	accessRead  = 4
	accessWrite = 2
	accessExec  = 1
)

func pathError(err error) string {
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return "missing"
	case errors.Is(err, syscall.ENOTDIR):
		return "not_dir"
	case errors.Is(err, fs.ErrPermission):
		return "denied"
	}
	return "error"
}

func fileProblem(err error) error { return fsutil.NewCodedError(pathError(err), err) }

func problemCode(err error) string {
	var coded fsutil.CodedError
	if errors.As(err, &coded) {
		return coded.CodeStr
	}
	return "error"
}

func displayName(name string) string { return fsutil.DecodeString([]byte(name)) }

// Listing 是一个目录的列表（ls、核心的 files.ls）。
type Listing struct {
	Path      string   `json:"path"`
	Total     int      `json:"total"`
	Truncated bool     `json:"truncated"`
	Entries   []LsItem `json:"entries"`
}

// LsItem 是目录里的一项。
type LsItem struct {
	Name   string `json:"name"`
	Dir    bool   `json:"dir"`
	Kind   string `json:"kind"`
	Size   int64  `json:"size"`
	Mtime  int64  `json:"mtime"`
	Target string `json:"target,omitempty"`
	Broken bool   `json:"broken,omitempty"`
}

// CmdLs 列目录（ListPath）：第一行概要，之后一行一项；读不了时只有第一行，带 error。
func CmdLs(o *fsutil.Emitter, path string) {
	l, err := ListPath(path, false)
	if err != nil {
		o.Out(fsutil.Obj{"type": "zeta_ls", "path": fsutil.NormPath(path), "error": problemCode(err)})
		return
	}
	o.Out(fsutil.Obj{"type": "zeta_ls", "path": l.Path, "total": l.Total, "truncated": l.Truncated})
	for _, item := range l.Entries {
		o.Out(item)
	}
}

// ListPath 列目录。dirsOnly 为真时只保留目录（含指向目录的符号链接）。
func ListPath(path string, dirsOnly bool) (Listing, error) {
	path = fsutil.NormPath(path)
	entries, err := listDir(path)
	if err != nil {
		return Listing{}, fileProblem(err)
	}
	if dirsOnly {
		entries = slices.DeleteFunc(entries, func(e lsEntry) bool { return !e.dir })
	}
	sort.Slice(entries, func(i, j int) bool {
		a, b := entries[i], entries[j]
		if a.dir != b.dir {
			return a.dir
		}
		if la, lb := strings.ToLower(a.name), strings.ToLower(b.name); la != lb {
			return la < lb
		}
		return a.name < b.name
	})
	l := Listing{Path: path, Total: len(entries), Truncated: len(entries) > MaxList, Entries: []LsItem{}}
	for _, entry := range entries[:min(len(entries), MaxList)] {
		l.Entries = append(l.Entries, entry.describe(fsutil.JoinPath(path, entry.name)))
	}
	return l, nil
}

type lsEntry struct {
	name string
	dir  bool
	link bool
	file bool
}

func listDir(path string) ([]lsEntry, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	list, err := f.ReadDir(-1)
	if err != nil {
		return nil, err
	}
	entries := make([]lsEntry, 0, len(list))
	for _, d := range list {
		e := lsEntry{name: d.Name(), link: d.Type()&fs.ModeSymlink != 0, file: d.Type().IsRegular()}
		if e.link {
			e.dir = fsutil.IsDirFollow(fsutil.JoinPath(path, e.name))
		} else {
			e.dir = d.IsDir()
		}
		entries = append(entries, e)
	}
	return entries, nil
}

func (e lsEntry) describe(full string) LsItem {
	item := LsItem{Name: displayName(e.name), Dir: e.dir, Kind: "other"}
	info, err := os.Lstat(full)
	if err != nil {
		return item
	}
	switch {
	case e.link:
		item.Kind = "link"
		target, err := os.Readlink(full)
		if err != nil {
			return item
		}
		item.Target = displayName(target)
		if followed, err := os.Stat(full); err == nil {
			info = followed
		} else {
			item.Broken = true
		}
	case e.dir:
		item.Kind = "dir"
	case e.file:
		item.Kind = "file"
	}
	if info.Mode().IsRegular() {
		item.Size = info.Size()
	}
	item.Mtime = int64(fsutil.MtimeOf(info))
	return item
}

// Preview 是读一个文本文件开头的结果（read、核心的 files.read）。
type Preview struct {
	Size      int64  `json:"size"`
	Truncated bool   `json:"truncated"`
	Text      string `json:"text"`
	Binary    bool   `json:"binary,omitempty"`
}

type previewLine struct {
	Type string `json:"type"`
	Preview
}

// CmdRead 输出一行 ReadPreview 的结果；读不了时那一行只带 error。
func CmdRead(o *fsutil.Emitter, path string, limit int64) {
	p, err := ReadPreview(path, limit)
	if err != nil {
		o.Out(fsutil.Obj{"type": "zeta_read", "error": problemCode(err)})
		return
	}
	o.Out(previewLine{"zeta_read", p})
}

// ReadPreview 读一个文本文件的开头，最多 limit 字节（1 字节到 4 MB）。
func ReadPreview(path string, limit int64) (Preview, error) {
	limit = max(1, min(limit, MaxRead))
	info, err := os.Stat(path)
	if err != nil {
		return Preview{}, fileProblem(err)
	}
	if !info.Mode().IsRegular() {
		return Preview{}, fsutil.NewCodedError("not_file", errors.New(path+" is not a regular file"))
	}
	data, err := readHead(path, int(limit)+1)
	if err != nil {
		return Preview{}, fileProblem(err)
	}
	truncated := len(data) > int(limit)
	data = data[:min(len(data), int(limit))]
	text, ok := "", false
	if bytes.IndexByte(data, 0) < 0 {
		text, ok = decodeText(data, truncated), true
	}
	if ok && text != "" && oddChars(text)*20 > utf8.RuneCountInString(text) {
		ok = false
	}
	if !ok {
		return Preview{Size: info.Size(), Binary: true}, nil
	}
	return Preview{Size: info.Size(), Truncated: truncated, Text: text}, nil
}

func readHead(path string, n int) ([]byte, error) {
	f, err := fsutil.OpenFile(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	buf := make([]byte, n)
	got, err := io.ReadFull(f, buf)
	if err == io.EOF || err == io.ErrUnexpectedEOF {
		err = nil
	}
	return buf[:got], err
}

func oddChars(text string) int {
	odd := 0
	for _, c := range text {
		if c == utf8.RuneError || (c < ' ' && !strings.ContainsRune("\t\n\r\f\v\b\x1b", c)) {
			odd++
		}
	}
	return odd
}

func decodeText(data []byte, truncated bool) string {
	bad := fsutil.FirstInvalidUTF8(data)
	if bad < 0 {
		return string(data)
	}
	if truncated && bad >= len(data)-3 {
		return string(data[:bad])
	}
	if text, ok := decodeGB18030(data); ok {
		return text
	}
	return string(fsutil.FixUTF8(data))
}

var octalEscape = regexp.MustCompile(`\\([0-7]{3})`)

func mountPoints(mountinfo string) map[string]bool {
	points := map[string]bool{}
	data, err := os.ReadFile(mountinfo)
	if err != nil {
		return points
	}
	for _, line := range strings.Split(fsutil.DecodeString(data), "\n") {
		fields := strings.Split(line, " ")
		if len(fields) > 4 {
			points[octalEscape.ReplaceAllStringFunc(fields[4], func(m string) string {
				n, _ := strconv.ParseUint(m[1:], 8, 32)
				return string(rune(n))
			})] = true
		}
	}
	return points
}

// CmdMounts 输出共享文件夹各挂载点的挂载与读写状态。
func CmdMounts(o *fsutil.Emitter, names []string) {
	points := mountPoints("/proc/self/mountinfo")
	for _, name := range names {
		p := fsutil.JoinPath(mountDir, name)
		o.Out(fsutil.Obj{"name": name, "mounted": points[p], "read": syscall.Access(p, accessRead|accessExec) == nil, "write": syscall.Access(p, accessWrite) == nil})
	}
}
