package codexstore

import (
	"bufio"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/dzshzx/Zeta/helper/internal/fsutil"
)

type indexEntry struct {
	ID         string `json:"id"`
	ThreadName string `json:"thread_name"`
	UpdatedAt  string `json:"updated_at"`
}

var (
	renameMu     sync.Mutex
	indexCacheMu sync.RWMutex
	indexFillMu  sync.Mutex
	indexCache   = map[string]cachedIndex{}
)

type cachedIndex struct {
	idx       fsutil.FileStat
	db        fsutil.FileStat
	wal       fsutil.FileStat
	idxTitles map[string]string
	dbTitles  map[string]string
	merged    map[string]string
}

func stateDBPath(codexDir string) string {
	return filepath.Join(codexDir, "state_5.sqlite")
}

// IndexPath 返回 session_index.jsonl 的路径。
func IndexPath(codexDir string) string {
	return filepath.Join(codexDir, "session_index.jsonl")
}

func indexSigs(codexDir string) (idx, db, wal fsutil.FileStat) {
	dbPath := stateDBPath(codexDir)
	return fsutil.StatFile(IndexPath(codexDir)), fsutil.StatFile(dbPath), fsutil.StatFile(dbPath + "-wal")
}

// IndexStamp 返回 session_index.jsonl 与 state_5.sqlite 的大小和修改时刻标记，供会话列表缓存失效判断。
func IndexStamp(codexDir string) string {
	idx, db, wal := indexSigs(codexDir)
	if !idx.Exists && !db.Exists {
		return ""
	}
	return fmt.Sprintf("%t:%d:%d|%t:%d:%d|%t:%d:%d",
		idx.Exists, idx.Size, idx.MtimeNs,
		db.Exists, db.Size, db.MtimeNs,
		wal.Exists, wal.Size, wal.MtimeNs)
}

func readSQLiteNames(dbPath string) (map[string]string, bool) {
	const query = "SELECT id, COALESCE(name,'') AS name FROM threads WHERE COALESCE(name,'') <> '';"
	out, ok := fsutil.QuerySQLiteJSON(dbPath, query)
	if !ok {
		return nil, false
	}
	if len(out) == 0 {
		return map[string]string{}, true
	}
	var rows []struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	if json.Unmarshal(out, &rows) != nil {
		return nil, false
	}
	names := make(map[string]string, len(rows))
	for _, r := range rows {
		if id, name := strings.TrimSpace(r.ID), strings.TrimSpace(r.Name); id != "" && name != "" {
			names[id] = name
		}
	}
	return names, true
}

func readIndexFile(idxPath string) (map[string]string, error) {
	f, _, err := fsutil.OpenRegularFile(idxPath)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	out := map[string]string{}
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 16*1024), 1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var e indexEntry
		if json.Unmarshal([]byte(line), &e) == nil && e.ID != "" {
			// 保留空串覆盖，确保后追加的空 thread_name 能清空前序记录或 SQLite 中的旧名。
			out[e.ID] = strings.TrimSpace(e.ThreadName)
		}
	}
	return out, sc.Err()
}

func updateSQLiteName(codexDir, id, title string) {
	escaped := fsutil.QuoteSQL(title)
	idEsc := fsutil.QuoteSQL(id)
	fsutil.ExecSQLite(stateDBPath(codexDir),
		"UPDATE threads SET name = '"+escaped+"' WHERE id = '"+idEsc+"';")
}

func invalidateIndexCache(codexDir string) {
	indexCacheMu.Lock()
	delete(indexCache, codexDir)
	indexCacheMu.Unlock()
}

// ReadIndex 读取 session_index.jsonl（并由 state_5.sqlite 的非空 threads.name 兜底），返回 sessionID → 最新线程名的映射。
// 两层来源按各自文件元数据独立缓存：任一层变化仅重算对应层再重建只读合并映射，调用方不得修改返回值。
func ReadIndex(codexDir string) map[string]string {
	idxSig, dbSig, walSig := indexSigs(codexDir)
	if !idxSig.Exists && !dbSig.Exists {
		invalidateIndexCache(codexDir)
		return map[string]string{}
	}
	indexCacheMu.RLock()
	if c, ok := indexCache[codexDir]; ok && c.idx == idxSig && c.db == dbSig && c.wal == walSig {
		indexCacheMu.RUnlock()
		return c.merged
	}
	indexCacheMu.RUnlock()

	indexFillMu.Lock()
	defer indexFillMu.Unlock()

	idxSig, dbSig, walSig = indexSigs(codexDir)
	if !idxSig.Exists && !dbSig.Exists {
		invalidateIndexCache(codexDir)
		return map[string]string{}
	}
	indexCacheMu.RLock()
	prev, hasPrev := indexCache[codexDir]
	indexCacheMu.RUnlock()
	if hasPrev && prev.idx == idxSig && prev.db == dbSig && prev.wal == walSig {
		return prev.merged
	}

	var (
		dbTitles  map[string]string
		cachedDB  = dbSig
		cachedWAL = walSig
	)
	switch {
	case !dbSig.Exists:
		dbTitles = nil
	case hasPrev && prev.db == dbSig && prev.wal == walSig:
		dbTitles = prev.dbTitles
	default:
		var ok bool
		dbTitles, ok = readSQLiteNames(stateDBPath(codexDir))
		if !ok {
			// 查询临时失败时不固化 (dbSig, walSig) 缓存键，避免永久锁死在失败结果上。
			cachedDB = fsutil.FileStat{}
			cachedWAL = fsutil.FileStat{}
		}
	}

	var idxTitles map[string]string
	var idxErr error
	switch {
	case !idxSig.Exists:
		idxTitles = nil
	case hasPrev && prev.idx == idxSig:
		idxTitles = prev.idxTitles
	default:
		idxTitles, idxErr = readIndexFile(IndexPath(codexDir))
	}

	merged := make(map[string]string, len(dbTitles)+len(idxTitles))
	maps.Copy(merged, dbTitles)
	maps.Copy(merged, idxTitles)
	for id, name := range merged {
		if name == "" {
			delete(merged, id)
		}
	}

	// 扫描失败时可以展示已读到的标题，但不能缓存不完整的索引。
	if idxErr != nil {
		return merged
	}
	indexCacheMu.Lock()
	indexCache[codexDir] = cachedIndex{
		idx:       idxSig,
		db:        cachedDB,
		wal:       cachedWAL,
		idxTitles: idxTitles,
		dbTitles:  dbTitles,
		merged:    merged,
	}
	indexCacheMu.Unlock()
	return merged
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
	f, err := fsutil.OpenRegularAppend(IndexPath(codexDir))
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

// Delete 删除 codexDir 下会话 id 对应的所有 rollout 记录文件，并回收 rollout-images 归属行。
func Delete(codexDir, id string) (bool, error) {
	files := RecordsNamed(codexDir, id)
	if len(files) == 0 {
		return false, nil
	}
	dbPath, hasImageDB := rolloutImageDBPath(codexDir)
	var threadIDs []string
	if hasImageDB {
		threadIDs = []string{id}
		seen := map[string]struct{}{id: {}}
		for _, p := range files {
			if tid, _, ok := readRolloutImageOwner(p); ok {
				if _, dup := seen[tid]; !dup {
					seen[tid] = struct{}{}
					threadIDs = append(threadIDs, tid)
				}
			}
		}
	}
	had := false
	for _, p := range files {
		subagentRecords.Delete(p)
		if err := os.Remove(p); err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return had, err
		}
		had = true
	}
	if had && hasImageDB {
		deleteRolloutImageOwners(dbPath, threadIDs)
	}
	return had, nil
}
