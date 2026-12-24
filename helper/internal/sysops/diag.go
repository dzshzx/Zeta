package sysops

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/dzshzx/Zeta/helper/host"
	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/dzshzx/Zeta/helper/redact"
)

const (
	DiagTailBytes     = 64 * 1024
	DiagFinishedLimit = 20
	diagDebugLimit    = 30
	diagTitleBytes    = 200
)

const (
	DiagRunning  = "running"
	DiagFinished = "finished"
	DiagDebug    = "debug"
)

// DebugLogSource 描述一种工具在主机上的调试日志目录与后缀。
type DebugLogSource struct {
	Harness string
	Root    string // 可信基准目录（如主机家目录），用于逐级校验中间父目录非符号链接
	Dir     string
	Suffix  string
}

// DiagFile 是一个可读的诊断日志文件。
type DiagFile struct {
	Kind     string `json:"kind"`
	Harness  string `json:"harness,omitempty"`
	Path     string `json:"path"`
	Size     int64  `json:"size"`
	Modified int64  `json:"modified"`
	Title    string `json:"title,omitempty"`
}

type DiagFilesReply struct {
	Files []DiagFile `json:"files"`
}

type DiagTailReply struct {
	Text      string `json:"text"`
	Size      int64  `json:"size"`
	Truncated bool   `json:"truncated"`
}

// ListDiagFiles 汇总在跑托管日志、已结束日志及各工具调试日志。
func ListDiagFiles(hostsDir, cacheDir string, debugSources []DebugLogSource) DiagFilesReply {
	files := diagRunningFiles(hostsDir)
	files = append(files, newestFiles(DiagFinished, cacheDir, cacheDir+"/stderr", ".log", DiagFinishedLimit)...)
	var debug []DiagFile
	for _, src := range debugSources {
		for _, f := range newestFiles(DiagDebug, src.Root, src.Dir, src.Suffix, diagDebugLimit) {
			f.Harness = src.Harness
			debug = append(debug, f)
		}
	}
	sortNewest(debug)
	files = append(files, debug...)
	return DiagFilesReply{Files: files}
}

func diagRunningFiles(hostsDir string) []DiagFile {
	if !fsutil.IsRealDir(hostsDir) {
		return nil
	}
	paths, _ := filepath.Glob(hostsDir + "/*/err.log")
	var out []DiagFile
	for _, p := range paths {
		if !isSafeRealDir(hostsDir, filepath.Dir(p)) {
			continue
		}
		f, ok := regularFile(DiagRunning, p)
		if !ok {
			continue
		}
		f.Title = runningTitle(filepath.Dir(p))
		out = append(out, f)
	}
	sortNewest(out)
	return out
}

func runningTitle(dir string) string {
	meta, err := host.ReadMeta(dir)
	if err != nil || meta.Title == "" {
		return ""
	}
	raw := meta.Title
	if len(raw) > diagTitleBytes {
		raw = raw[:diagTitleBytes]
	}
	t := strings.Map(func(r rune) rune {
		if r == '\n' || r == '\r' || r == '\t' {
			return ' '
		}
		return r
	}, strings.ToValidUTF8(raw, "\uFFFD"))
	return strings.TrimSpace(t)
}

// isSafeRealDir 验证 dir 本身及（提供 root 时）从 root 到 dir 之间的每一级目录均是真实目录而非符号链接，
// 防止父目录（如 ~/.codex/log）为软链时经由其下真实子目录（如 tui/）绕过检查。
func isSafeRealDir(root, dir string) bool {
	if !fsutil.IsRealDir(dir) {
		return false
	}
	if root == "" {
		return true
	}
	cleanRoot := filepath.Clean(root)
	cleanDir := filepath.Clean(dir)
	if !fsutil.IsRealDir(cleanRoot) {
		return false
	}
	rel, err := filepath.Rel(cleanRoot, cleanDir)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return false
	}
	if rel == "." {
		return true
	}
	cur := cleanRoot
	for _, seg := range strings.Split(rel, string(filepath.Separator)) {
		cur = filepath.Join(cur, seg)
		if !fsutil.IsRealDir(cur) {
			return false
		}
	}
	return true
}

func newestFiles(kind, root, dir, suffix string, limit int) []DiagFile {
	if !isSafeRealDir(root, dir) {
		return nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []DiagFile
	for _, en := range entries {
		if !strings.HasSuffix(en.Name(), suffix) {
			continue
		}
		if f, ok := regularFile(kind, dir+"/"+en.Name()); ok {
			out = append(out, f)
		}
	}
	sortNewest(out)
	if len(out) > limit {
		out = out[:limit]
	}
	return out
}

func regularFile(kind, path string) (DiagFile, bool) {
	st, err := os.Lstat(path)
	if err != nil || !st.Mode().IsRegular() {
		return DiagFile{}, false
	}
	return DiagFile{Kind: kind, Path: path, Size: st.Size(), Modified: st.ModTime().UnixMilli()}, true
}

func sortNewest(files []DiagFile) {
	slices.SortStableFunc(files, func(a, b DiagFile) int {
		switch {
		case a.Modified > b.Modified:
			return -1
		case a.Modified < b.Modified:
			return 1
		}
		return strings.Compare(a.Path, b.Path)
	})
}

// DiagReadable 判断 path 是否在允许诊断读取的白名单位置内。
func DiagReadable(hostsDir, cacheDir string, debugSources []DebugLogSource, path string) bool {
	_, ok := DiagReadableRoot(hostsDir, cacheDir, debugSources, path)
	return ok
}

// DiagReadableRoot 判断 path 是否在白名单位置内，并返回其所属可信基准目录供读尾逐级防符号链接校验。
func DiagReadableRoot(hostsDir, cacheDir string, debugSources []DebugLogSource, path string) (string, bool) {
	if !strings.HasPrefix(path, "/") || filepath.Clean(path) != path {
		return "", false
	}
	child := func(dir string) bool {
		rest, ok := strings.CutPrefix(path, dir+"/")
		return ok && rest != "" && !strings.Contains(rest, "/")
	}
	if child(cacheDir + "/stderr") {
		return cacheDir, true
	}
	for _, src := range debugSources {
		if child(src.Dir) && strings.HasSuffix(path, src.Suffix) {
			return src.Root, true
		}
	}
	rest, ok := strings.CutPrefix(path, hostsDir+"/")
	key, file, two := strings.Cut(rest, "/")
	if ok && two && key != "" && file == "err.log" {
		return hostsDir, true
	}
	return "", false
}

// ReadDiagTail 读取允许白名单内的诊断文件尾部，并按需脱敏。
func ReadDiagTail(path string, doRedact bool) (DiagTailReply, error) {
	return ReadDiagTailInRoot("", path, doRedact)
}

// ReadDiagTailInRoot 读取诊断文件尾部，并在给定 root 时逐级校验从 root 到文件所在目录均不含符号链接。
func ReadDiagTailInRoot(root, path string, doRedact bool) (DiagTailReply, error) {
	text, size, truncated, err := tailFile(root, path, DiagTailBytes)
	if err != nil {
		return DiagTailReply{}, err
	}
	if doRedact {
		text = redact.Text(text)
	}
	return DiagTailReply{Text: text, Size: size, Truncated: truncated}, nil
}

func tailFile(root, path string, n int64) (text string, size int64, truncated bool, err error) {
	if !isSafeRealDir(root, filepath.Dir(path)) {
		return "", 0, false, errors.New("日志目录不是普通目录")
	}
	st, err := os.Lstat(path)
	if err != nil {
		return "", 0, false, err
	}
	if !st.Mode().IsRegular() {
		return "", 0, false, errors.New("不是普通文件")
	}
	fh, err := os.Open(path)
	if err != nil {
		return "", 0, false, err
	}
	defer fh.Close()
	size = st.Size()
	start := max(size-n, 0)
	b, err := io.ReadAll(io.NewSectionReader(fh, start, size-start))
	if err != nil {
		return "", 0, false, err
	}
	if start > 0 {
		for i := 0; i < utf8.UTFMax-1 && len(b) > 0 && !utf8.RuneStart(b[0]); i++ {
			b = b[1:]
		}
	}
	return strings.ToValidUTF8(string(b), "\uFFFD"), size, start > 0, nil
}
