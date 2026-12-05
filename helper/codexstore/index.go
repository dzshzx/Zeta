package codexstore

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type indexEntry struct {
	ID         string `json:"id"`
	ThreadName string `json:"thread_name"`
	UpdatedAt  string `json:"updated_at"`
}

var renameMu sync.Mutex

// IndexPath 返回 session_index.jsonl 的路径。
func IndexPath(codexDir string) string {
	return filepath.Join(codexDir, "session_index.jsonl")
}

// IndexStamp 返回 session_index.jsonl 的大小与修改时刻标记，供会话列表缓存失效判断。
func IndexStamp(codexDir string) string {
	fi, err := os.Stat(IndexPath(codexDir))
	if err != nil {
		return ""
	}
	return fmt.Sprintf("%d:%d", fi.Size(), fi.ModTime().UnixNano())
}

// ReadIndex 读取 session_index.jsonl，返回 sessionID → 最新 thread_name 的映射。
func ReadIndex(codexDir string) map[string]string {
	out := map[string]string{}
	f, err := os.Open(IndexPath(codexDir))
	if err != nil {
		return out
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 16*1024), 1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var e indexEntry
		if json.Unmarshal([]byte(line), &e) == nil && e.ID != "" {
			out[e.ID] = strings.TrimSpace(e.ThreadName)
		}
	}
	return out
}

// ReadTitle 读取会话 id 在 session_index.jsonl 中的自定义标题，没有时为空串。
func ReadTitle(codexDir, id string) string {
	if id == "" {
		return ""
	}
	return ReadIndex(codexDir)[id]
}

// Rename 向 session_index.jsonl 追加一条改名记录。
func Rename(codexDir, id, title string) error {
	if !IsSessionID(id) {
		return fmt.Errorf("invalid codex session id: %q", id)
	}
	renameMu.Lock()
	defer renameMu.Unlock()
	if err := os.MkdirAll(codexDir, 0o755); err != nil {
		return err
	}
	b, err := json.Marshal(indexEntry{
		ID:         id,
		ThreadName: title,
		UpdatedAt:  time.Now().UTC().Format(time.RFC3339Nano),
	})
	if err != nil {
		return err
	}
	b = append(b, '\n')
	f, err := os.OpenFile(IndexPath(codexDir), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	_, werr := f.Write(b)
	cerr := f.Close()
	if werr != nil {
		return werr
	}
	return cerr
}

// Delete 删除 codexDir 下会话 id 对应的所有 rollout 记录文件。
func Delete(codexDir, id string) (bool, error) {
	files := RecordsNamed(codexDir, id)
	if len(files) == 0 {
		return false, nil
	}
	had := false
	for _, p := range files {
		if err := os.Remove(p); err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return had, err
		}
		had = true
	}
	return had, nil
}
