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
	files = append(files, newestFiles(DiagFinished, cacheDir+"/stderr", ".log", DiagFinishedLimit)...)
	var debug []DiagFile
	for _, src := range debugSources {
		for _, f := range newestFiles(DiagDebug, src.Dir, src.Suffix, diagDebugLimit) {
			f.Harness = src.Harness
			debug = append(debug, f)
		}
	}
	sortNewest(debug)
	files = append(files, debug...)
	return DiagFilesReply{Files: files}
}

func diagRunningFiles(hostsDir string) []DiagFile {
	paths, _ := filepath.Glob(hostsDir + "/*/err.log")
	var out []DiagFile
	for _, p := range paths {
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

func isRealDir(dir string) bool {
	st, err := os.Lstat(dir)
	return err == nil && st.IsDir() && st.Mode()&os.ModeSymlink == 0
}

func newestFiles(kind, dir, suffix string, limit int) []DiagFile {
	if !isRealDir(dir) {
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
	if !strings.HasPrefix(path, "/") || filepath.Clean(path) != path {
		return false
	}
	child := func(dir string) bool {
		rest, ok := strings.CutPrefix(path, dir+"/")
		return ok && rest != "" && !strings.Contains(rest, "/")
	}
	if child(cacheDir + "/stderr") {
		return true
	}
	for _, src := range debugSources {
		if child(src.Dir) && strings.HasSuffix(path, src.Suffix) {
			return true
		}
	}
	rest, ok := strings.CutPrefix(path, hostsDir+"/")
	key, file, two := strings.Cut(rest, "/")
	return ok && two && key != "" && file == "err.log"
}

// ReadDiagTail 读取允许白名单内的诊断文件尾部，并按需脱敏。
func ReadDiagTail(path string, doRedact bool) (DiagTailReply, error) {
	text, size, truncated, err := tailFile(path, DiagTailBytes)
	if err != nil {
		return DiagTailReply{}, err
	}
	if doRedact {
		text = redact.Text(text)
	}
	return DiagTailReply{Text: text, Size: size, Truncated: truncated}, nil
}

func tailFile(path string, n int64) (text string, size int64, truncated bool, err error) {
	if !isRealDir(filepath.Dir(path)) {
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
