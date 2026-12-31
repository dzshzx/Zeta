package agystore

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/dzshzx/Zeta/helper/atomicfile"
	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/dzshzx/Zeta/helper/nextsuggest"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/helper/transcript"
)

// Summary 是 agy 会话的概要信息，对应 Zeta 列表里的一项。
type Summary struct {
	ID          string
	File        string
	Cwd         string
	Title       string
	Preview     string
	PreviewCode string
	Updated     int64
	Created     int64
	Replied     int64
	Archived    bool
	Pinned      bool
}

// ZetaMeta 是 Zeta 在 brain/<id>/.zeta_meta.json 里记下的补充元数据（当主机没装 sqlite3 或会话刚建时兜底 cwd、标题、模型与思考强度）。
type ZetaMeta struct {
	Cwd    string `json:"cwd,omitempty"`
	Title  string `json:"title,omitempty"`
	Parent string `json:"parent,omitempty"`
	Model  string `json:"model,omitempty"`
	Effort string `json:"effort,omitempty"`
}

var zetaMetaMu sync.Mutex

// UpdateZetaMeta 在会话的 brain 目录存在时持锁读取、修改并以原子替换写回补充元数据。
func UpdateZetaMeta(agyDir, id string, update func(*ZetaMeta)) {
	if !IsSessionID(id) || update == nil {
		return
	}
	zetaMetaMu.Lock()
	defer zetaMetaMu.Unlock()
	brain := filepath.Join(agyDir, "brain", id)
	if st, err := os.Stat(brain); err != nil || !st.IsDir() {
		return
	}
	cur := ReadZetaMeta(agyDir, id)
	update(&cur)
	b, err := json.Marshal(cur)
	if err != nil {
		return
	}
	_ = atomicfile.WriteDurable(filepath.Join(brain, ".zeta_meta.json"), b, 0o644)
}

// WriteZetaMeta 在会话的 brain 目录存在时以原子替换方式合并写入非空字段。
func WriteZetaMeta(agyDir, id string, meta ZetaMeta) {
	UpdateZetaMeta(agyDir, id, func(cur *ZetaMeta) {
		if meta.Cwd != "" {
			cur.Cwd = meta.Cwd
		}
		if meta.Title != "" {
			cur.Title = meta.Title
		}
		if meta.Parent != "" {
			cur.Parent = meta.Parent
		}
		if meta.Model != "" {
			cur.Model = meta.Model
		}
		if meta.Effort != "" {
			cur.Effort = meta.Effort
		}
	})
}

// ReadZetaMeta 读取 brain/<id>/.zeta_meta.json；不存在时返回零值。
func ReadZetaMeta(agyDir, id string) ZetaMeta {
	var m ZetaMeta
	if data, err := os.ReadFile(filepath.Join(agyDir, "brain", id, ".zeta_meta.json")); err == nil {
		_ = json.Unmarshal(data, &m)
	}
	return m
}

type sqliteBool bool

func (b *sqliteBool) UnmarshalJSON(data []byte) error {
	s := strings.TrimSpace(string(data))
	switch strings.ToLower(strings.Trim(s, `"`)) {
	case "1", "true":
		*b = true
	default:
		*b = false
	}
	return nil
}

type dbSummaryRow struct {
	ID                string     `json:"conversation_id"`
	Title             string     `json:"title"`
	Preview           string     `json:"preview"`
	StepCount         int        `json:"step_count"`
	LastModifiedTime  string     `json:"last_modified_time"`
	WorkspaceURIs     string     `json:"workspace_uris"`
	Status            string     `json:"status"`
	ParentID          string     `json:"parent_conversation_id"`
	SpawnerID         string     `json:"spawner_conversation_id"`
	NonTopLevel       sqliteBool `json:"non_top_level"`
	NotFullyIdle      sqliteBool `json:"not_fully_idle"`
	Killed            sqliteBool `json:"killed"`
	LastUserInputTime string     `json:"last_user_input_time"`
}

func isHiddenConversation(r dbSummaryRow) bool {
	return r.ParentID != "" || bool(r.NonTopLevel)
}

type dbCacheEntry struct {
	dbSize, dbMtime   int64
	walSize, walMtime int64
	rows              map[string]dbSummaryRow
	stamps            map[string]string
	children          map[string][]string
}

var dbCache struct {
	mu      sync.Mutex
	entries map[string]dbCacheEntry
}

func readDBRows(agyDir string) map[string]dbSummaryRow {
	return readDB(agyDir).rows
}

func readDBChildren(agyDir string) map[string][]string {
	return readDB(agyDir).children
}

// readDB 是共用摘要库现在的内容，按库与 -wal 的大小、修改时刻缓存；库不在时为零值。
func readDB(agyDir string) dbCacheEntry {
	dbPath := filepath.Join(agyDir, "conversation_summaries.db")
	dbSize, dbMtime, ok := statSig(dbPath)
	if !ok {
		return dbCacheEntry{}
	}
	walSize, walMtime, _ := statSig(dbPath + "-wal")
	dbCache.mu.Lock()
	if dbCache.entries == nil {
		dbCache.entries = map[string]dbCacheEntry{}
	}
	if c, hit := dbCache.entries[dbPath]; hit && c.dbSize == dbSize && c.dbMtime == dbMtime && c.walSize == walSize && c.walMtime == walMtime {
		dbCache.mu.Unlock()
		return c
	}
	dbCache.mu.Unlock()

	rows := querySQLiteSummaries(dbPath)
	stamps := make(map[string]string, len(rows))
	for id, r := range rows {
		b, _ := json.Marshal(r)
		stamps[id] = string(b)
	}
	e := dbCacheEntry{
		dbSize: dbSize, dbMtime: dbMtime, walSize: walSize, walMtime: walMtime,
		rows: rows, stamps: stamps, children: childrenMapFromRows(rows),
	}
	dbCache.mu.Lock()
	dbCache.entries[dbPath] = e
	dbCache.mu.Unlock()
	return e
}

// SummaryRowStamps 是共用摘要库里每个会话那一行的变化标记（会话号 → 标记，整行内容）。各会话的概要缓存用它判断
// 自己那一行变没变：别的会话在跑、摘要库跟着变时，没变的会话的标记不变。标记在查库时算好、和库的内容一起按库的 stat 缓存（readDB），
// 库没变时不再查也不再算。返回的表各处共用，只读。
func SummaryRowStamps(agyDir string) map[string]string {
	return readDB(agyDir).stamps
}

func invalidateDBCache(agyDir string) {
	dbCache.mu.Lock()
	delete(dbCache.entries, filepath.Join(agyDir, "conversation_summaries.db"))
	dbCache.mu.Unlock()
}

func statSig(path string) (int64, int64, bool) {
	fi, err := os.Stat(path)
	if err != nil {
		return 0, 0, false
	}
	return fi.Size(), fi.ModTime().UnixNano(), true
}

func querySQLiteSummaries(dbPath string) map[string]dbSummaryRow {
	const fullQuery = "SELECT conversation_id, COALESCE(title,'') AS title, COALESCE(preview,'') AS preview, " +
		"COALESCE(step_count,0) AS step_count, COALESCE(last_modified_time,'') AS last_modified_time, " +
		"COALESCE(workspace_uris,'') AS workspace_uris, COALESCE(status,'') AS status, " +
		"COALESCE(parent_conversation_id,'') AS parent_conversation_id, " +
		"COALESCE(spawner_conversation_id,'') AS spawner_conversation_id, COALESCE(non_top_level,0) AS non_top_level, " +
		"COALESCE(not_fully_idle,0) AS not_fully_idle, COALESCE(killed,0) AS killed, COALESCE(last_user_input_time,'') AS last_user_input_time " +
		"FROM conversation_summaries;"
	const baseQuery = "SELECT conversation_id, COALESCE(title,'') AS title, COALESCE(preview,'') AS preview, " +
		"COALESCE(step_count,0) AS step_count, COALESCE(last_modified_time,'') AS last_modified_time, " +
		"COALESCE(workspace_uris,'') AS workspace_uris, COALESCE(status,'') AS status, " +
		"COALESCE(parent_conversation_id,'') AS parent_conversation_id, " +
		"COALESCE(not_fully_idle,0) AS not_fully_idle, COALESCE(killed,0) AS killed, COALESCE(last_user_input_time,'') AS last_user_input_time " +
		"FROM conversation_summaries;"
	out, ok := fsutil.QuerySQLiteJSON(dbPath, fullQuery)
	if !ok {
		out, ok = fsutil.QuerySQLiteJSON(dbPath, baseQuery)
		if !ok {
			return nil
		}
	}
	if len(out) == 0 {
		return map[string]dbSummaryRow{}
	}
	var list []dbSummaryRow
	if json.Unmarshal(out, &list) != nil {
		return nil
	}
	byID := make(map[string]dbSummaryRow, len(list))
	for _, r := range list {
		if IsSessionID(r.ID) {
			byID[r.ID] = r
		}
	}
	return byID
}

// candidate 是一个顶层、非空且 transcript.jsonl 已写入磁盘的 agy 会话，mod 为该文件的修改时间。
type candidate struct {
	id  string
	mod time.Time
}

func listCandidates(agyDir string, rows map[string]dbSummaryRow) []candidate {
	seen := map[string]bool{}
	var out []candidate
	add := func(id string) {
		if fi, err := os.Stat(TranscriptPath(agyDir, id)); err == nil {
			seen[id] = true
			out = append(out, candidate{id: id, mod: fi.ModTime()})
		}
	}
	for id, r := range rows {
		if !isHiddenConversation(r) && r.StepCount > 0 {
			add(id)
		}
	}
	entries, _ := os.ReadDir(filepath.Join(agyDir, "brain"))
	for _, e := range entries {
		id := e.Name()
		if seen[id] || !IsSessionID(id) {
			continue
		}
		if r, inDB := rows[id]; inDB && (isHiddenConversation(r) || r.StepCount <= 0) {
			continue
		}
		if ReadZetaMeta(agyDir, id).Parent == "" {
			add(id)
		}
	}
	return out
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// ListedTranscriptFiles 返回按修改时间从新到旧排好序的顶层 agy transcript.jsonl 路径。
func ListedTranscriptFiles(agyDir string) []string {
	rows := readDBRows(agyDir)
	cands := listCandidates(agyDir, rows)
	type timed struct {
		path string
		ms   int64
	}
	list := make([]timed, 0, len(cands))
	for _, c := range cands {
		ms := c.mod.UnixMilli()
		if r, ok := rows[c.id]; ok {
			if dbMs := parseISOMillis(r.LastModifiedTime); dbMs > ms {
				ms = dbMs
			}
		}
		list = append(list, timed{TranscriptPath(agyDir, c.id), ms})
	}
	slices.SortStableFunc(list, func(a, b timed) int { return cmp.Compare(b.ms, a.ms) })
	paths := make([]string, len(list))
	for i, it := range list {
		paths[i] = it.path
	}
	return paths
}

// HasSessionData 判断 agyDir 下是否存在该会话的本地数据（brain、annotations 或 conversations）。
func HasSessionData(agyDir, id string) bool {
	if !IsSessionID(id) {
		return false
	}
	if lstatExists(filepath.Join(agyDir, "brain", id)) || lstatExists(AnnotationPath(agyDir, id)) {
		return true
	}
	base := filepath.Join(agyDir, "conversations", id)
	return lstatExists(base+".db") || lstatExists(base+".pb")
}

func lstatExists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

// ReadTitle 仅从标题源（annotations/*.pbtxt、conversation_summaries.db、.zeta_meta.json）读取 agy 会话标题，不读 transcript.jsonl。
func ReadTitle(agyDir, id string) string {
	if !IsSessionID(id) {
		return ""
	}
	if title := sessionproto.CleanTitle(ReadAnnotation(agyDir, id).Title); title != "" {
		return title
	}
	if row, ok := readDBRows(agyDir)[id]; ok {
		if title := sessionproto.CleanTitle(row.Title); title != "" {
			return title
		}
	}
	return sessionproto.CleanTitle(ReadZetaMeta(agyDir, id).Title)
}

const summarizeWindowBytes = 64 * 1024

// Summarize 读取一份 agy transcript.jsonl 的概要；一句用户输入都没有时 ok 为假。
func Summarize(agyDir, path string) (Summary, bool, error) {
	id, ok := SessionIDFromTranscript(agyDir, path)
	if !ok {
		return Summary{}, false, nil
	}
	fi, err := os.Stat(path)
	if err != nil {
		return Summary{}, false, err
	}
	head, tail, err := readHeadAndTail(path, summarizeWindowBytes)
	if err != nil {
		return Summary{}, false, err
	}
	preview, hasUserInput, created, headCwd, headReplied := scanHead(head)
	rows := readDBRows(agyDir)
	row, hasRow := rows[id]
	if hasRow && isHiddenConversation(row) {
		return Summary{}, false, nil
	}
	preview = cmp.Or(preview, sessionproto.PromptPreview(transcript.FormatShellPreview(row.Preview)))
	previewCode := ""
	if preview == "" {
		if !hasUserInput {
			return Summary{}, false, nil
		}
		previewCode = "previewImage"
	}
	var tailReplied int64
	if len(tail) > 0 {
		tailReplied = scanTailReply(tail)
	}
	replied := cmp.Or(tailReplied, headReplied)
	updated := fi.ModTime().UnixMilli()
	ann := ReadAnnotation(agyDir, id)
	zmeta := ReadZetaMeta(agyDir, id)
	if hasRow {
		if dbUpd := parseISOMillis(row.LastModifiedTime); dbUpd > updated {
			updated = dbUpd
		}
		if created == 0 {
			created = parseISOMillis(row.LastUserInputTime)
		}
	}
	created = cmp.Or(created, updated)
	title := cmp.Or(
		sessionproto.CleanTitle(ann.Title),
		sessionproto.CleanTitle(row.Title),
		sessionproto.CleanTitle(zmeta.Title),
	)
	cwd := cmp.Or(firstWorkspacePath(row.WorkspaceURIs), zmeta.Cwd, headCwd)
	return Summary{
		ID:          id,
		File:        path,
		Cwd:         cwd,
		Title:       title,
		Preview:     sessionproto.CleanTitle(preview),
		PreviewCode: previewCode,
		Updated:     updated,
		Created:     created,
		Replied:     replied,
		Archived:    ann.Archived,
		Pinned:      ann.Pinned,
	}, true, nil
}

func readHeadAndTail(path string, limit int64) (head, tail []byte, err error) {
	f, _, err := fsutil.OpenRegularFile(path)
	if err != nil {
		return nil, nil, err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return nil, nil, err
	}
	size := fi.Size()
	headLen := min(size, limit)
	head = make([]byte, headLen)
	n, err := io.ReadFull(f, head)
	if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
		return nil, nil, err
	}
	head = head[:n]
	if size <= limit {
		return head, nil, nil
	}
	start := size - limit
	tail = make([]byte, limit)
	tn, err := f.ReadAt(tail, start)
	if err != nil && err != io.EOF {
		return nil, nil, err
	}
	tail = tail[:tn]
	if idx := bytes.IndexByte(tail, '\n'); idx >= 0 {
		tail = tail[idx+1:]
	}
	return head, tail, nil
}

type headState struct {
	first        string
	preview      string
	hasUserInput bool
	created      int64
	cwd          string
	replied      int64
}

func scanHead(data []byte) (preview string, hasUserInput bool, created int64, cwd string, replied int64) {
	var hs headState
	for _, line := range bytes.Split(data, []byte{'\n'}) {
		line = bytes.TrimSpace(line)
		if len(line) == 0 || (hs.created != 0 && !headLineRelevant(line, hs.preview == "")) {
			continue
		}
		var st rawStep
		if json.Unmarshal(line, &st) == nil {
			hs.observe(st)
		}
	}
	return cmp.Or(hs.preview, hs.first), hs.hasUserInput, hs.created, hs.cwd, hs.replied
}

func headLineRelevant(line []byte, needPreview bool) bool {
	if bytes.Contains(line, []byte(`"PLANNER_RESPONSE"`)) {
		return true
	}
	return needPreview && bytes.Contains(line, []byte(`"USER_INPUT"`))
}

func (hs *headState) observe(st rawStep) {
	if hs.created == 0 {
		hs.created = parseISOMillis(st.CreatedAt)
	}
	if st.Type == "USER_INPUT" {
		hs.hasUserInput = true
		if hs.preview == "" {
			hs.observeUserInput(st.Content)
		}
	}
	if st.Type == "PLANNER_RESPONSE" && !isPlannerStepError(st.Status) && len(st.ToolCalls) == 0 && strings.TrimSpace(st.Content) != "" {
		if ms := parseISOMillis(st.CreatedAt); ms > 0 {
			hs.replied = ms
		}
	}
}

func (hs *headState) observeUserInput(content string) {
	if hs.cwd == "" {
		hs.cwd = ExtractWorkspaceFromContent(content)
	}
	raw := ExtractUserRequest(content)
	if _, body, ok := sessionproto.ParseZetaPeerEnvelope(raw); ok {
		raw = body
	}
	txt := sessionproto.PromptPreview(transcript.FormatShellPreview(raw))
	if txt == "" {
		return
	}
	if hs.first == "" {
		hs.first = txt
	}
	if sessionproto.PromptBody(txt) != "" {
		hs.preview = txt
	}
}

func scanTailReply(data []byte) int64 {
	var replied int64
	for _, line := range bytes.Split(data, []byte{'\n'}) {
		line = bytes.TrimSpace(line)
		if len(line) == 0 || !bytes.Contains(line, []byte(`"PLANNER_RESPONSE"`)) {
			continue
		}
		var st rawStep
		if json.Unmarshal(line, &st) == nil && st.Type == "PLANNER_RESPONSE" && !isPlannerStepError(st.Status) && len(st.ToolCalls) == 0 && strings.TrimSpace(st.Content) != "" {
			if ms := parseISOMillis(st.CreatedAt); ms > 0 {
				replied = ms
			}
		}
	}
	return replied
}

func firstWorkspacePath(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	var list []string
	if strings.HasPrefix(raw, "[") && json.Unmarshal([]byte(raw), &list) == nil && len(list) > 0 {
		return cleanWorkspaceItem(list[0])
	}
	first, _, _ := strings.Cut(raw, ",")
	return cleanWorkspaceItem(first)
}

func cleanWorkspaceItem(s string) string {
	return fsutil.LocalPath(strings.TrimSpace(strings.Trim(s, `"`)))
}

// Rename 给 agy 会话改名：写入 annotations/<id>.pbtxt 与 .zeta_meta.json，并在有 sqlite3 时同步更新 conversation_summaries.db（含全文检索表）。
func Rename(agyDir, id, cleanTitle string) error {
	if err := SetAnnotationTitle(agyDir, id, cleanTitle); err != nil {
		return err
	}
	WriteZetaMeta(agyDir, id, ZetaMeta{Title: cleanTitle})
	updateSQLiteTitle(agyDir, id, cleanTitle)
	invalidateDBCache(agyDir)
	return nil
}

// SessionRunStatus 按 conversation_summaries.db 里的 status、not_fully_idle 及后代子代理行返回 agy 会话的忙闲：
// 自身或未终止后代正在运行返回 StatusBusy；否则自身或未终止后代等待用户确认返回 StatusWaiting；
// 无记录或 sqlite3 不可用时返回 StatusUnknown，避免误报空闲。
func SessionRunStatus(agyDir, id string) string {
	db := readDB(agyDir)
	row, ok := db.rows[id]
	if !ok {
		return sessionproto.StatusUnknown
	}
	if isRowRunning(row) {
		return sessionproto.StatusBusy
	}
	desc := descendantRunStatus(id, db.rows, db.children)
	if desc == sessionproto.StatusBusy {
		return sessionproto.StatusBusy
	}
	if isRowWaiting(row) || desc == sessionproto.StatusWaiting {
		return sessionproto.StatusWaiting
	}
	return sessionproto.StatusIdle
}

func descendantRunStatus(rootID string, rows map[string]dbSummaryRow, children map[string][]string) string {
	direct := children[rootID]
	if len(direct) == 0 {
		return sessionproto.StatusIdle
	}
	waiting := false
	var queue []string
	inspect := func(cid string) bool {
		if row, ok := rows[cid]; ok && !bool(row.Killed) {
			if isRowRunning(row) {
				return true
			}
			if isRowWaiting(row) {
				waiting = true
			}
		}
		if len(children[cid]) > 0 {
			queue = append(queue, cid)
		}
		return false
	}
	for _, cid := range direct {
		if inspect(cid) {
			return sessionproto.StatusBusy
		}
	}
	if len(queue) > 0 {
		visited := make(map[string]bool, len(direct)+1)
		visited[rootID] = true
		for _, cid := range direct {
			visited[cid] = true
		}
		for head := 0; head < len(queue); head++ {
			for _, cid := range children[queue[head]] {
				if visited[cid] {
					continue
				}
				visited[cid] = true
				if inspect(cid) {
					return sessionproto.StatusBusy
				}
			}
		}
	}
	if waiting {
		return sessionproto.StatusWaiting
	}
	return sessionproto.StatusIdle
}

func updateSQLiteTitle(agyDir, id, title string) {
	escaped := fsutil.QuoteSQL(title)
	idEsc := fsutil.QuoteSQL(id)
	fsutil.ExecSQLite(filepath.Join(agyDir, "conversation_summaries.db"),
		"UPDATE conversation_summaries SET title = '"+escaped+"' WHERE conversation_id = '"+idEsc+"';\n"+
			"UPDATE conversations_fts SET title = '"+escaped+"' WHERE conversation_id = '"+idEsc+"';")
}

// Delete 删除一个 agy 会话的本地记录（brain/<id>、worktrees/<id>、conversations/<id>.db*、annotations/<id>.pbtxt、presence/<id>.lock 及摘要行），
// 并级联清理其所有子代理与派生工作协程子树。
func Delete(agyDir, id string) (hadBrain bool, err error) {
	if !IsSessionID(id) {
		return false, nil
	}
	rows := readDBRows(agyDir)
	childrenByParent := make(map[string][]string)
	for cid, row := range rows {
		if row.ParentID != "" && cid != row.ParentID {
			childrenByParent[row.ParentID] = append(childrenByParent[row.ParentID], cid)
		}
		if row.SpawnerID != "" && cid != row.SpawnerID && row.SpawnerID != row.ParentID {
			childrenByParent[row.SpawnerID] = append(childrenByParent[row.SpawnerID], cid)
		}
	}
	visited := map[string]bool{id: true}
	allIDs := []string{id}
	for i := 0; i < len(allIDs); i++ {
		for _, child := range childrenByParent[allIDs[i]] {
			if IsSessionID(child) && !visited[child] {
				visited[child] = true
				allIDs = append(allIDs, child)
			}
		}
	}
	for _, curID := range allIDs {
		brainDir := filepath.Join(agyDir, "brain", curID)
		zetaMetaMu.Lock()
		if st, statErr := os.Lstat(brainDir); statErr == nil && st.IsDir() {
			if curID == id {
				hadBrain = true
			}
			_ = os.RemoveAll(brainDir)
		}
		zetaMetaMu.Unlock()
		_ = removeWorktreeDirSafe(filepath.Join(agyDir, "worktrees", curID))
		pbtxtMu.Lock()
		_ = os.Remove(AnnotationPath(agyDir, curID))
		pbtxtMu.Unlock()
		_ = os.Remove(filepath.Join(agyDir, "presence", curID+".lock"))
		convBase := filepath.Join(agyDir, "conversations", curID)
		for _, suffix := range []string{".db", ".db-wal", ".db-shm", ".pb", ".lock"} {
			p := convBase + suffix
			if st, statErr := os.Lstat(p); statErr == nil && st.IsDir() {
				_ = os.RemoveAll(p)
			} else {
				_ = os.Remove(p)
			}
		}
	}
	deleteSQLiteSummaries(agyDir, allIDs)
	invalidateDBCache(agyDir)
	return hadBrain, nil
}

// removeWorktreeDirSafe 安全删除单个会话的 worktrees/<id> 目录（对齐 agy 1.6.7）：
// 会话级目录本身为符号链接/非目录时拒绝穿越并保留原样；子项为符号链接时仅解链不碰目标；
// 任意子项检查或删除失败时中止并保留 worktrees/<id> 目录。
func removeWorktreeDirSafe(dir string) error {
	st, err := os.Lstat(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	if st.Mode()&os.ModeSymlink != 0 || !st.IsDir() {
		return nil
	}
	if err := removeDirTreeNoFollow(dir); err != nil {
		return err
	}
	return os.Remove(dir)
}

func removeDirTreeNoFollow(dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		child := filepath.Join(dir, entry.Name())
		st, err := os.Lstat(child)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return err
		}
		if st.Mode()&os.ModeSymlink != 0 || !st.IsDir() {
			if err := os.Remove(child); err != nil && !os.IsNotExist(err) {
				return err
			}
			continue
		}
		if err := removeDirTreeNoFollow(child); err != nil {
			return err
		}
		if err := os.Remove(child); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return nil
}

// SubagentSessionIDs 返回 agyDir 下所有子代理会话的 id 集合。
func SubagentSessionIDs(agyDir string) map[string]bool {
	rows := readDBRows(agyDir)
	ids := make(map[string]bool)
	for id, row := range rows {
		if row.ParentID != "" {
			ids[id] = true
		}
	}
	return ids
}

func deleteSQLiteSummaries(agyDir string, ids []string) {
	if len(ids) == 0 {
		return
	}
	var b strings.Builder
	for _, id := range ids {
		idEsc := strings.ReplaceAll(id, "'", "''")
		b.WriteString("DELETE FROM conversation_summaries WHERE conversation_id = '" + idEsc + "';\n")
		b.WriteString("DELETE FROM conversations_fts WHERE conversation_id = '" + idEsc + "';\n")
		b.WriteString("DELETE FROM conversation_parents WHERE conversation_id = '" + idEsc + "';\n")
	}
	fsutil.ExecSQLite(filepath.Join(agyDir, "conversation_summaries.db"), b.String())
}

// SearchTranscript 在一份 agy transcript.jsonl 里按小写关键词 needle 搜索第一处用户或模型发言命中；
// 用 bufio.Reader 逐行读取（无单行长度上限）并响应 ctx 取消。
func SearchTranscript(ctx context.Context, path, needle string) (role, text string, ok bool) {
	f, _, err := fsutil.OpenRegularFile(path)
	if err != nil {
		return "", "", false
	}
	defer f.Close()
	br := bufio.NewReaderSize(f, 64*1024)
	for n := 0; ; n++ {
		if n%256 == 0 && ctx != nil && ctx.Err() != nil {
			return "", "", false
		}
		line, readErr := br.ReadBytes('\n')
		if len(line) > 0 {
			if r, txt, hit := matchTranscriptLine(line, needle); hit {
				return r, txt, true
			}
		}
		if readErr != nil {
			break
		}
	}
	return "", "", false
}

func matchTranscriptLine(line []byte, needle string) (role, text string, ok bool) {
	if !bytes.Contains(line, []byte(`"USER_INPUT"`)) && !bytes.Contains(line, []byte(`"PLANNER_RESPONSE"`)) {
		return "", "", false
	}
	var st rawStep
	if json.Unmarshal(line, &st) != nil {
		return "", "", false
	}
	switch st.Type {
	case "USER_INPUT":
		u := strings.TrimSpace(ExtractUserRequest(st.Content))
		if strings.HasPrefix(u, "<bash-stdout>") || strings.HasPrefix(u, "<bash-stderr>") {
			return "", "", false
		}
		if _, body, ok := sessionproto.ParseZetaPeerEnvelope(u); ok {
			u = body
		}
		u = transcript.FormatShellPreview(u)
		if u != "" && strings.Contains(strings.ToLower(u), needle) {
			return "user", u, true
		}
	case "PLANNER_RESPONSE":
		if isPlannerStepError(st.Status) {
			return "", "", false
		}
		raw, _ := nextsuggest.Strip(st.Content)
		c := strings.TrimSpace(raw)
		if c != "" && strings.Contains(strings.ToLower(c), needle) {
			return "assistant", c, true
		}
	}
	return "", "", false
}

// ThreadEvent 只接受主线显式输入与已完成、没有工具调用的模型回答。
func ThreadEvent(line []byte) sessionproto.ThreadEvent {
	var st rawStep
	if !fsutil.HasAny(line, `"USER_INPUT"`, `"PLANNER_RESPONSE"`) || json.Unmarshal(line, &st) != nil {
		return sessionproto.ThreadEvent{}
	}
	switch st.Type {
	case "USER_INPUT":
		if (st.Source == "" || st.Source == "USER_EXPLICIT") && (st.Status == "" || st.Status == "DONE") {
			text := ExtractUserRequest(st.Content)
			media := len(st.Media) > 0 || (st.Source == "USER_EXPLICIT" && text == "" && strings.Contains(st.Content, "<USER_REQUEST>"))
			ev := sessionproto.UserEvent(parseISOMillis(st.CreatedAt), text, media)
			ev.Step = st.StepIndex
			return ev
		}
	case "PLANNER_RESPONSE":
		if st.Status == "DONE" && len(st.ToolCalls) == 0 && strings.TrimSpace(st.Content) != "" && !isInternalWorkerModel(st.Model) {
			return sessionproto.ThreadEvent{At: parseISOMillis(st.CreatedAt), Step: st.StepIndex}
		}
	}
	return sessionproto.ThreadEvent{}
}
