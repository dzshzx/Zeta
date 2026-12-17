package codexstore

import (
	"bufio"
	"cmp"
	"context"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"

	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/klauspost/compress/zstd"
)

var (
	rolloutNameRe = regexp.MustCompile(`^rollout-.+-([0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12})\.jsonl(?:\.zst)?$`)
	uuidPattern   = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
)

// Dir 返回家目录 home 下的 Codex 数据根目录 ~/.codex。
func Dir(home string) string {
	return filepath.Join(cmp.Or(home, "/"), ".codex")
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
	walkRolloutDir(sessionsRoot, func(path string) bool {
		files = append(files, path)
		return true
	})
	return files
}

// RecordsNamed 查找 codexDir 下指定会话号 id 的 rollout 记录文件。
func RecordsNamed(codexDir, id string) []string {
	files := map[string][]string{id: nil}
	AppendRecordsNamed(context.Background(), codexDir, files)
	return files[id]
}

// AppendRecordsNamed 一次遍历正常和归档目录，按请求的会话号收集记录。
func AppendRecordsNamed(ctx context.Context, codexDir string, files map[string][]string) {
	walkNamedRecords(ctx, codexDir, files, false, func(id, path string) bool {
		files[id] = append(files[id], path)
		return true
	})
}

// HasRecordNamed 判断 codexDir 下是否存在会话号 id 的 rollout 记录文件，命中首条即停止遍历。
func HasRecordNamed(codexDir, id string) bool {
	found := false
	walkNamedRecords(context.Background(), codexDir, map[string][]string{id: nil}, false, func(_, _ string) bool {
		found = true
		return false
	})
	return found
}

// PinnedArchives 补齐原生归档目录中的置顶记录，常规目录有同号文件时也保留候选副本。
func PinnedArchives(ctx context.Context, codexDir string, pins map[string]bool) []string {
	ids := make(map[string][]string, len(pins))
	for id, pinned := range pins {
		if pinned {
			ids[id] = nil
		}
	}
	var out []string
	walkNamedRecords(ctx, codexDir, ids, true, func(_, path string) bool {
		out = append(out, path)
		return true
	})
	return out
}

func walkNamedRecords(ctx context.Context, codexDir string, files map[string][]string, archivedOnly bool, visit func(id, path string) bool) {
	aliases := make(map[string][]string, len(files))
	var single string
	for id := range files {
		if IsSessionID(id) {
			single = strings.ToLower(id)
			aliases[single] = append(aliases[single], id)
		}
	}
	if len(aliases) == 0 {
		return
	}
	stopped := false
	match := func(path string) bool {
		if ctx.Err() != nil {
			return false
		}
		if len(aliases) == 1 && !strings.Contains(strings.ToLower(filepath.Base(path)), single) {
			return true
		}
		if _, got, ok := ParseTranscriptPath(path); ok {
			for _, id := range aliases[strings.ToLower(got)] {
				if !visit(id, path) {
					stopped = true
					return false
				}
			}
		}
		return true
	}
	if !archivedOnly {
		walkRolloutDir(filepath.Join(codexDir, "sessions"), match)
	}
	if !stopped && ctx.Err() == nil {
		walkRolloutDir(filepath.Join(codexDir, "archived_sessions"), match)
	}
}

func walkRolloutDir(root string, fn func(path string) bool) {
	_ = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			return nil
		}
		if rolloutNameRe.MatchString(d.Name()) {
			if !fn(path) {
				return filepath.SkipAll
			}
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
	dirs := []string{codexDir, sessionsRoot, filepath.Join(codexDir, "archived_sessions"), filepath.Join(codexDir, "thread-writer-locks")}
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

var zstdDecoderPool = sync.Pool{
	New: func() any {
		dec, err := zstd.NewReader(nil, zstd.WithDecoderConcurrency(1))
		if err != nil {
			return nil
		}
		return dec
	},
}

type rolloutReader struct {
	file *os.File
	dec  *zstd.Decoder
	r    *bufio.Reader
}

func acquireZstdDecoder(r io.Reader) (*zstd.Decoder, error) {
	if pooled, ok := zstdDecoderPool.Get().(*zstd.Decoder); ok && pooled != nil {
		if err := pooled.Reset(r); err != nil {
			pooled.Close()
			return nil, err
		}
		return pooled, nil
	}
	return zstd.NewReader(r, zstd.WithDecoderConcurrency(1))
}

func releaseZstdDecoder(dec *zstd.Decoder) {
	if dec == nil {
		return
	}
	if dec.Reset(nil) == nil {
		zstdDecoderPool.Put(dec)
	} else {
		dec.Close()
	}
}

func readBufferedLine(br *bufio.Reader) ([]byte, error) {
	line, err := br.ReadBytes('\n')
	if err != nil && err != io.EOF {
		return nil, err
	}
	if len(line) == 0 && err == io.EOF {
		return nil, io.EOF
	}
	return line, nil
}

func openRollout(path string) (*rolloutReader, error) {
	f, _, err := fsutil.OpenRegularFile(path)
	if err != nil {
		return nil, err
	}
	var src io.Reader = f
	var dec *zstd.Decoder
	if strings.HasSuffix(path, ".zst") {
		dec, err = acquireZstdDecoder(f)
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
	return readBufferedLine(rr.r)
}

func (rr *rolloutReader) skipLine() error {
	for {
		if _, err := rr.r.ReadSlice('\n'); err != bufio.ErrBufferFull {
			return err
		}
	}
}

func (rr *rolloutReader) Close() error {
	releaseZstdDecoder(rr.dec)
	rr.dec = nil
	return rr.file.Close()
}
