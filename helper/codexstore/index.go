package codexstore

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"os/exec"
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

var (
	renameMu      sync.Mutex
	indexCacheMu  sync.RWMutex
	indexCache    = map[string]cachedIndex{}
	sqliteBinOnce sync.Once
	sqliteBinPath string
)

type fileSig struct {
	size      int64
	mtimeNano int64
	exists    bool
}

type cachedIndex struct {
	idx    fileSig
	db     fileSig
	wal    fileSig
	titles map[string]string
}

func sqlite3Path() string {
	sqliteBinOnce.Do(func() {
		if p, err := exec.LookPath("sqlite3"); err == nil {
			sqliteBinPath = p
		}
	})
	return sqliteBinPath
}

func statSig(path string) fileSig {
	fi, err := os.Stat(path)
	if err != nil {
		return fileSig{}
	}
	return fileSig{size: fi.Size(), mtimeNano: fi.ModTime().UnixNano(), exists: true}
}

func stateDBPath(codexDir string) string {
	return filepath.Join(codexDir, "state_5.sqlite")
}

// IndexPath 返回 session_index.jsonl 的路径。
func IndexPath(codexDir string) string {
	return filepath.Join(codexDir, "session_index.jsonl")
}

// IndexStamp 返回 session_index.jsonl 与 state_5.sqlite 的大小和修改时刻标记，供会话列表缓存失效判断。
func IndexStamp(codexDir string) string {
	idx := statSig(IndexPath(codexDir))
	db := statSig(stateDBPath(codexDir))
	wal := statSig(stateDBPath(codexDir) + "-wal")
	if !idx.exists && !db.exists {
		return ""
	}
	return fmt.Sprintf("%t:%d:%d|%t:%d:%d|%t:%d:%d",
		idx.exists, idx.size, idx.mtimeNano,
		db.exists, db.size, db.mtimeNano,
		wal.exists, wal.size, wal.mtimeNano)
}

func readSQLiteNames(dbPath string) map[string]string {
	sqliteBin := sqlite3Path()
	if sqliteBin == "" {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	const query = "SELECT id, COALESCE(name,'') AS name FROM threads WHERE COALESCE(name,'') <> '';"
	out, err := exec.CommandContext(ctx, sqliteBin, "-readonly", "-json", dbPath, query).Output()
	if err != nil {
		return nil
	}
	out = bytes.TrimSpace(out)
	if len(out) == 0 {
		return nil
	}
	var rows []struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	if json.Unmarshal(out, &rows) != nil {
		return nil
	}
	names := make(map[string]string, len(rows))
	for _, r := range rows {
		if id, name := strings.TrimSpace(r.ID), strings.TrimSpace(r.Name); id != "" && name != "" {
			names[id] = name
		}
	}
	return names
}

func updateSQLiteName(codexDir, id, title string) {
	dbPath := stateDBPath(codexDir)
	st, err := os.Stat(dbPath)
	if err != nil || st.IsDir() {
		return
	}
	sqliteBin := sqlite3Path()
	if sqliteBin == "" {
		return
	}
	escaped := strings.ReplaceAll(title, "'", "''")
	idEsc := strings.ReplaceAll(id, "'", "''")
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, sqliteBin, dbPath)
	cmd.Stdin = strings.NewReader(".bail off\nUPDATE threads SET name = '" + escaped + "' WHERE id = '" + idEsc + "';\n")
	_ = cmd.Run()
}

func invalidateIndexCache(codexDir string) {
	indexCacheMu.Lock()
	delete(indexCache, codexDir)
	indexCacheMu.Unlock()
}

// ReadIndex 读取 session_index.jsonl（并由 state_5.sqlite 的非空 threads.name 兜底），返回 sessionID → 最新线程名的映射。
// 按 (codexDir, index/db/wal stat) 缓存，返回的 map 为只读共享视图，调用方不得修改。
func ReadIndex(codexDir string) map[string]string {
	idxPath := IndexPath(codexDir)
	dbPath := stateDBPath(codexDir)
	idxSig := statSig(idxPath)
	dbSig := statSig(dbPath)
	walSig := statSig(dbPath + "-wal")
	if !idxSig.exists && !dbSig.exists {
		invalidateIndexCache(codexDir)
		return map[string]string{}
	}
	indexCacheMu.RLock()
	if c, ok := indexCache[codexDir]; ok && c.idx == idxSig && c.db == dbSig && c.wal == walSig {
		indexCacheMu.RUnlock()
		return c.titles
	}
	indexCacheMu.RUnlock()

	out := map[string]string{}
	if dbSig.exists {
		maps.Copy(out, readSQLiteNames(dbPath))
	}
	if idxSig.exists {
		if f, err := os.Open(idxPath); err == nil {
			sc := bufio.NewScanner(f)
			sc.Buffer(make([]byte, 0, 16*1024), 1024*1024)
			for sc.Scan() {
				line := strings.TrimSpace(sc.Text())
				if line == "" {
					continue
				}
				var e indexEntry
				if json.Unmarshal([]byte(line), &e) == nil && e.ID != "" {
					if name := strings.TrimSpace(e.ThreadName); name != "" {
						out[e.ID] = name
					}
				}
			}
			_ = f.Close()
		}
	}
	indexCacheMu.Lock()
	indexCache[codexDir] = cachedIndex{idx: idxSig, db: dbSig, wal: walSig, titles: out}
	indexCacheMu.Unlock()
	return out
}

// ReadTitle 读取会话 id 在 session_index.jsonl 或 state_5.sqlite 中的自定义标题，没有时为空串。
func ReadTitle(codexDir, id string) string {
	if id == "" {
		return ""
	}
	return ReadIndex(codexDir)[id]
}

// Rename 向 session_index.jsonl 追加一条改名记录，并在主机有 sqlite3 时同步更新 state_5.sqlite 的 threads.name。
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
	if cerr != nil {
		return cerr
	}
	updateSQLiteName(codexDir, id, title)
	invalidateIndexCache(codexDir)
	return nil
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
