package codexstore

import (
	"bufio"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/klauspost/compress/zstd"
)

var (
	// rolloutNameRe 匹配 rollout-<timestamp>-<uuid>.jsonl 或 .jsonl.zst。
	rolloutNameRe = regexp.MustCompile(`^rollout-.+-([0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12})\.jsonl(?:\.zst)?$`)
	uuidPattern   = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
)

func homeDir(home string) string {
	if home == "" {
		return "/"
	}
	return home
}

// Dir 返回家目录 home 下的 Codex 数据根目录 ~/.codex。
func Dir(home string) string {
	return filepath.Join(homeDir(home), ".codex")
}

// IsSessionID 判断 id 是否是合法的 Codex 会话标识（UUID）。
func IsSessionID(id string) bool {
	return uuidPattern.MatchString(id)
}

// ParseTranscriptPath 从 Codex rollout 文件路径还原 codex 根目录与会话 id。
// 支持 <codexDir>/sessions/YYYY/MM/DD/rollout-...-<uuid>.jsonl[.zst] 以及
// <codexDir>/archived_sessions/rollout-...-<uuid>.jsonl[.zst]。
func ParseTranscriptPath(p string) (codexDir, id string, ok bool) {
	clean := filepath.Clean(p)
	base := filepath.Base(clean)
	m := rolloutNameRe.FindStringSubmatch(base)
	if m == nil {
		return "", "", false
	}
	id = m[1]
	dir := filepath.Dir(clean)
	if filepath.Base(dir) == "archived_sessions" {
		return filepath.Dir(dir), id, true
	}
	// sessions/YYYY/MM/DD
	day := filepath.Base(dir)
	monthDir := filepath.Dir(dir)
	month := filepath.Base(monthDir)
	yearDir := filepath.Dir(monthDir)
	year := filepath.Base(yearDir)
	sessionsDir := filepath.Dir(yearDir)
	if filepath.Base(sessionsDir) == "sessions" && len(year) == 4 && len(month) == 2 && len(day) == 2 {
		return filepath.Dir(sessionsDir), id, true
	}
	return "", "", false
}

// SessionIDFromTranscript 从 rollout 路径还原会话 id；不是 codexDir 下的会话记录时 ok 为假。
func SessionIDFromTranscript(codexDir, p string) (string, bool) {
	dir, id, ok := ParseTranscriptPath(p)
	if !ok || filepath.Clean(dir) != filepath.Clean(codexDir) {
		return "", false
	}
	return id, true
}

// ListedTranscriptFiles 列出 codexDir/sessions 下全部 rollout 会话记录路径（同时支持 .jsonl 和 .jsonl.zst）。
func ListedTranscriptFiles(codexDir string) []string {
	sessionsRoot := filepath.Join(codexDir, "sessions")
	var files []string
	walkRolloutDir(sessionsRoot, func(path string) {
		files = append(files, path)
	})
	return files
}

// RecordsNamed 查找 codexDir 下指定会话号 id 的 rollout 记录文件。
func RecordsNamed(codexDir, id string) []string {
	if !IsSessionID(id) {
		return nil
	}
	var out []string
	match := func(path string) {
		if _, gotID, ok := ParseTranscriptPath(path); ok && strings.EqualFold(gotID, id) {
			out = append(out, path)
		}
	}
	walkRolloutDir(filepath.Join(codexDir, "sessions"), match)
	walkRolloutDir(filepath.Join(codexDir, "archived_sessions"), match)
	return out
}

func walkRolloutDir(root string, fn func(path string)) {
	_ = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			return nil
		}
		if rolloutNameRe.MatchString(d.Name()) {
			fn(path)
		}
		return nil
	})
}

type watchDayDir struct {
	path  string
	mtime int64
}

func collectWatchDays(monthPath string) []watchDayDir {
	ds, err := os.ReadDir(monthPath)
	if err != nil {
		return nil
	}
	var days []watchDayDir
	for _, d := range ds {
		if !d.IsDir() || len(d.Name()) != 2 {
			continue
		}
		var mt int64
		if fi, err := d.Info(); err == nil {
			mt = fi.ModTime().UnixNano()
		}
		days = append(days, watchDayDir{path: filepath.Join(monthPath, d.Name()), mtime: mt})
	}
	return days
}

// WatchDirs 返回会话列表需要监听的目录：codexDir、sessions 以及最近的日期子目录（避免耗尽 inotify watch）。
func WatchDirs(codexDir string, maxDayDirs int) []string {
	sessionsRoot := filepath.Join(codexDir, "sessions")
	dirs := []string{codexDir, sessionsRoot}
	if maxDayDirs <= 0 {
		maxDayDirs = 32
	}
	years, err := os.ReadDir(sessionsRoot)
	if err != nil {
		return dirs
	}
	var days []watchDayDir
	for _, y := range years {
		if !y.IsDir() || len(y.Name()) != 4 {
			continue
		}
		yPath := filepath.Join(sessionsRoot, y.Name())
		dirs = append(dirs, yPath)
		months, err := os.ReadDir(yPath)
		if err != nil {
			continue
		}
		for _, m := range months {
			if !m.IsDir() || len(m.Name()) != 2 {
				continue
			}
			mPath := filepath.Join(yPath, m.Name())
			dirs = append(dirs, mPath)
			days = append(days, collectWatchDays(mPath)...)
		}
	}
	sort.Slice(days, func(i, j int) bool { return days[i].mtime > days[j].mtime })
	if len(days) > maxDayDirs {
		days = days[:maxDayDirs]
	}
	for _, d := range days {
		dirs = append(dirs, d.path)
	}
	return dirs
}

// rolloutReader 透明读取 .jsonl 或 .jsonl.zst 文件。
type rolloutReader struct {
	file *os.File
	dec  *zstd.Decoder
	r    *bufio.Reader
}

func openRollout(path string) (*rolloutReader, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	var src io.Reader = f
	var dec *zstd.Decoder
	if strings.HasSuffix(path, ".zst") {
		dec, err = zstd.NewReader(f)
		if err != nil {
			_ = f.Close()
			return nil, err
		}
		src = dec
	}
	return &rolloutReader{
		file: f,
		dec:  dec,
		r:    bufio.NewReaderSize(src, 64*1024),
	}, nil
}

func (rr *rolloutReader) nextLine() ([]byte, error) {
	line, err := rr.r.ReadBytes('\n')
	if err != nil && err != io.EOF {
		return nil, err
	}
	if len(line) == 0 && err == io.EOF {
		return nil, io.EOF
	}
	return line, nil
}

func (rr *rolloutReader) Close() error {
	if rr.dec != nil {
		rr.dec.Close()
	}
	return rr.file.Close()
}
