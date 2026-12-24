package codexstore

import (
	"bytes"
	"cmp"
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	_ "modernc.org/sqlite"
)

const (
	rolloutImagesDirName   = "rollout-images"
	rolloutImagesDBName    = "images_1.sqlite"
	maxRolloutImageBytes   = 64 * 1024 * 1024
	rolloutImageSQLTimeout = 2 * time.Second

	// Codex 0.180.0 外置图片时留在 JSONL 里的 120x24 "Image unavailable" 占位 PNG。
	codexUnavailableBase64  = "iVBORw0KGgoAAAANSUhEUgAAAHgAAAAYAQAAAAAZ6wQlAAAAiElEQVR42r2QKw7CQBiEv/2rScDVsSeAHoEbcBdM7QbB4zYcoQ5biaxAYBqWYEjIMojyPACMmsk3YjJOfMn4d749nJrYfHL37K/3K18Ox9s0SwGD0eVYMw1RPU0wIMczXxYZHWdHJIXNlazCgD4xOrxBlw+DwmtRt+dTBZJU6iUDyN/73I//uQNz3zV8D3vRdAAAAABJRU5ErkJggg=="
	codexUnavailableDataURL = "data:image/png;base64," + codexUnavailableBase64
)

type rolloutImageRef struct {
	Pointer string `json:"pointer"`
	Digest  string `json:"digest"`
	Prefix  string `json:"prefix"`
}

func rolloutImageDBPath(codexDir string) (string, bool) {
	if codexDir == "" {
		return "", false
	}
	dir := filepath.Join(codexDir, rolloutImagesDirName)
	dirInfo, err := os.Lstat(dir)
	if err != nil || !dirInfo.IsDir() || dirInfo.Mode()&os.ModeSymlink != 0 {
		return "", false
	}
	dbPath := filepath.Join(dir, rolloutImagesDBName)
	dbInfo, err := os.Lstat(dbPath)
	if err != nil || !dbInfo.Mode().IsRegular() {
		return "", false
	}
	return dbPath, true
}

func validRolloutImageDigest(s string) bool {
	if len(s) != 64 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return false
		}
	}
	return true
}

func validRolloutImagePrefix(prefix string) bool {
	if prefix == "" {
		return true
	}
	rest, ok := strings.CutPrefix(prefix, "data:image/")
	if !ok {
		return false
	}
	media, ok := strings.CutSuffix(rest, ";base64,")
	if !ok || media == "" {
		return false
	}
	isToken := func(s string) bool {
		if s == "" {
			return false
		}
		for i := 0; i < len(s); i++ {
			c := s[i]
			if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '.' || c == '+' || c == '-') {
				return false
			}
		}
		return true
	}
	parts := strings.Split(media, ";")
	if !isToken(parts[0]) {
		return false
	}
	for _, param := range parts[1:] {
		k, v, hasEq := strings.Cut(param, "=")
		if !hasEq || !isToken(k) || !isToken(v) {
			return false
		}
	}
	return true
}

func readRolloutImageOwner(path string) (threadID, sessionID string, ok bool) {
	raw, err := rolloutLineAt(path, 0)
	if err != nil {
		return "", "", false
	}
	var rl rolloutLine
	var m sessionMetaPayload
	if json.Unmarshal(raw, &rl) != nil || rl.Type != "session_meta" || json.Unmarshal(rl.Payload, &m) != nil {
		return "", "", false
	}
	threadID = strings.TrimSpace(m.ID)
	sessionID = cmp.Or(strings.TrimSpace(m.SessionID), threadID)
	return threadID, sessionID, threadID != "" && sessionID != ""
}

func openRolloutImageDBReadOnly(dbPath string) (*sql.DB, error) {
	dsn := fsutil.SQLiteFileURI(dbPath, "mode=ro&_pragma=busy_timeout(80)&_pragma=query_only(1)&_pragma=temp_store(MEMORY)")
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(0)
	return db, nil
}

func loadRolloutImageBlob(ctx context.Context, db *sql.DB, threadID, sessionID, digest string) ([]byte, bool) {
	if db == nil {
		return nil, false
	}
	const q = `SELECT CASE WHEN length(bytes) <= ? THEN bytes END
FROM image_owners JOIN images USING (digest)
WHERE thread_id = ? AND session_id = ? AND digest = ?`
	var data []byte
	if err := db.QueryRowContext(ctx, q, maxRolloutImageBytes, threadID, sessionID, digest).Scan(&data); err != nil || len(data) == 0 {
		return nil, false
	}
	return data, true
}

// hydrateRolloutLineImages 还原 Codex 0.180.0 rollout 行顶层 images 信封引用的外置图片；
// 仅重写当前值为官方不可用占位图的目标槽位，缺失或未授权时以空数据清空占位，不返回假图并保持同层图片序号对齐。
func hydrateRolloutLineImages(codexDir, rolloutPath string, raw []byte) []byte {
	if !bytes.Contains(raw, []byte(`"images"`)) {
		return raw
	}
	var env struct {
		Images []rolloutImageRef `json:"images"`
	}
	if json.Unmarshal(raw, &env) != nil || len(env.Images) == 0 {
		return raw
	}
	var doc any
	if json.Unmarshal(raw, &doc) != nil {
		return raw
	}

	threadID, sessionID, hasOwner := readRolloutImageOwner(rolloutPath)
	var db *sql.DB
	if hasOwner {
		if dbPath, ok := rolloutImageDBPath(codexDir); ok {
			if opened, err := openRolloutImageDBReadOnly(dbPath); err == nil {
				db = opened
				defer db.Close()
			}
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), rolloutImageSQLTimeout)
	defer cancel()
	cache := map[string][]byte{}
	changed := false

	for _, ref := range env.Images {
		if !strings.HasPrefix(ref.Pointer, "/payload/") ||
			!validRolloutImageDigest(ref.Digest) ||
			!validRolloutImagePrefix(ref.Prefix) {
			continue
		}
		wantPlaceholder := codexUnavailableDataURL
		if ref.Prefix == "" {
			wantPlaceholder = codexUnavailableBase64
		}
		var blob []byte
		found := false
		if hasOwner && db != nil {
			if cached, ok := cache[ref.Digest]; ok {
				blob, found = cached, len(cached) > 0
			} else {
				blob, found = loadRolloutImageBlob(ctx, db, threadID, sessionID, ref.Digest)
				cache[ref.Digest] = blob
			}
		}
		replacement := ref.Prefix
		if found {
			replacement = ref.Prefix + base64.StdEncoding.EncodeToString(blob)
		}
		if replaceJSONPointerPlaceholder(doc, ref.Pointer, wantPlaceholder, replacement) {
			changed = true
		}
	}
	if !changed {
		return raw
	}
	out, err := json.Marshal(doc)
	if err != nil {
		return raw
	}
	return out
}

func replaceJSONPointerPlaceholder(doc any, pointer, wantCurrent, replacement string) bool {
	if !strings.HasPrefix(pointer, "/") {
		return false
	}
	tokens := strings.Split(pointer[1:], "/")
	if len(tokens) == 0 {
		return false
	}
	for i := range tokens {
		tokens[i] = strings.ReplaceAll(strings.ReplaceAll(tokens[i], "~1", "/"), "~0", "~")
	}
	cur := doc
	for _, tok := range tokens[:len(tokens)-1] {
		switch node := cur.(type) {
		case map[string]any:
			next, ok := node[tok]
			if !ok {
				return false
			}
			cur = next
		case []any:
			idx, err := strconv.Atoi(tok)
			if err != nil || idx < 0 || idx >= len(node) {
				return false
			}
			cur = node[idx]
		default:
			return false
		}
	}
	last := tokens[len(tokens)-1]
	switch node := cur.(type) {
	case map[string]any:
		s, ok := node[last].(string)
		if !ok || s != wantCurrent {
			return false
		}
		node[last] = replacement
		return true
	case []any:
		idx, err := strconv.Atoi(last)
		if err != nil || idx < 0 || idx >= len(node) {
			return false
		}
		s, ok := node[idx].(string)
		if !ok || s != wantCurrent {
			return false
		}
		node[idx] = replacement
		return true
	default:
		return false
	}
}

func deleteRolloutImageOwners(codexDir, id string, extraSessionIDs []string) {
	dbPath, ok := rolloutImageDBPath(codexDir)
	if !ok {
		return
	}
	dsn := fsutil.SQLiteFileURI(dbPath, "_pragma=busy_timeout(200)&_pragma=foreign_keys(1)")
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(0)

	ctx, cancel := context.WithTimeout(context.Background(), rolloutImageSQLTimeout)
	defer cancel()
	_, _ = db.ExecContext(ctx, `DELETE FROM image_owners WHERE thread_id = ? OR session_id = ?`, id, id)
	for _, sid := range extraSessionIDs {
		if sid != "" && sid != id {
			_, _ = db.ExecContext(ctx, `DELETE FROM image_owners WHERE session_id = ?`, sid)
		}
	}
}
