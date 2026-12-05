package host

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

const (
	exitStderrMaxBytes    = 2000
	archiveStderrMaxBytes = 64 * 1024
	maxStderrArchives     = 20
)

// readStderrTail 读取 err.log 末尾最多 maxBytes 字节，裁掉开头不完整的 UTF-8 字节并返回合法文本。
func readStderrTail(path string, maxBytes int64) string {
	raw, err := readFileTail(path, maxBytes)
	if err != nil || len(raw) == 0 {
		return ""
	}
	return utf8Text(raw)
}

// readFileTail 读取文件末尾最多 maxBytes 字节。
func readFileTail(path string, maxBytes int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return nil, err
	}
	size := fi.Size()
	if size == 0 {
		return nil, nil
	}
	if size > maxBytes {
		if _, err := f.Seek(size-maxBytes, io.SeekStart); err != nil {
			return nil, err
		}
	}
	return io.ReadAll(f)
}

// archiveStderr 在进程退出时把非空 err.log 的最后 64 KB 转存到 cacheDir/stderr/，仅保留最近 20 份。
func archiveStderr(cacheDir, key, harness string, exitCode int, errLogPath string, now time.Time) error {
	tailBytes, err := readFileTail(errLogPath, archiveStderrMaxBytes)
	if err != nil || len(tailBytes) == 0 {
		return nil
	}
	stderrDir := filepath.Join(cacheDir, "stderr")
	if err := os.MkdirAll(stderrDir, 0o755); err != nil {
		return err
	}
	header := fmt.Sprintf("# zeta: %s 退出码 %d，%s\n", harness, exitCode, now.Format("2006-01-02 15:04:05 -0700"))
	tmpPath := filepath.Join(stderrDir, "."+key+".part")
	finalName := fmt.Sprintf("%s-%s.log", now.Format("20060102-150405"), key)
	finalPath := filepath.Join(stderrDir, finalName)

	data := make([]byte, 0, len(header)+len(tailBytes))
	data = append(data, header...)
	data = append(data, tailBytes...)
	if err := os.WriteFile(tmpPath, data, 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, finalPath); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	pruneStderrArchives(stderrDir, maxStderrArchives)
	return nil
}

// pruneStderrArchives 按修改时间降序只保留最新的 keep 份日志，删掉其余文件。
func pruneStderrArchives(dir string, keep int) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	type item struct {
		name string
		mod  time.Time
	}
	var files []item
	for _, e := range entries {
		if e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		fi, err := e.Info()
		if err != nil {
			continue
		}
		files = append(files, item{name: e.Name(), mod: fi.ModTime()})
	}
	if len(files) <= keep {
		return
	}
	slices.SortFunc(files, func(a, b item) int {
		if a.mod.After(b.mod) {
			return -1
		}
		if a.mod.Before(b.mod) {
			return 1
		}
		return strings.Compare(b.name, a.name)
	})
	for _, f := range files[keep:] {
		_ = os.Remove(filepath.Join(dir, f.name))
	}
}
