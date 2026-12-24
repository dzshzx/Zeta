package codexstore

import (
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
	if !fsutil.IsRealDir(dir) {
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

func ownerFromSessionMeta(m sessionMetaPayload) (threadID, sessionID string, ok bool) {
	threadID = strings.TrimSpace(m.ID)
	sessionID = cmp.Or(strings.TrimSpace(m.SessionID), threadID)
	return threadID, sessionID, threadID != "" && sessionID != ""
}

func readRolloutImageOwner(path string) (threadID, sessionID string, ok bool) {
	m, ok := readSessionMeta(path)
	if !ok {
		return "", "", false
	}
	return ownerFromSessionMeta(m)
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

type jsonSlot struct {
	m map[string]any
	k string
	a []any
	i int
}

func (s jsonSlot) set(v string) {
	if s.m != nil {
		s.m[s.k] = v
	} else {
		s.a[s.i] = v
	}
}

type pendingImageHydration struct {
	ref  rolloutImageRef
	slot jsonSlot
}

// hydrateRolloutPayloadImages 还原 Codex 0.180.0 rollout 行顶层 images 信封引用的外置图片；
// 先确认存在命中官方占位图的合法槽位，再按需解析归属并查 SQLite，缺失或未授权时以空数据清空占位以保持同层图片序号对齐。
func hydrateRolloutPayloadImages(codexDir string, metaLine []byte, payload json.RawMessage, refs []rolloutImageRef) json.RawMessage {
	type validRef struct {
		ref     rolloutImageRef
		subPtr  string
		wantVal string
	}
	var valid []validRef
	for _, ref := range refs {
		subPtr, ok := strings.CutPrefix(ref.Pointer, "/payload")
		if !ok || !strings.HasPrefix(subPtr, "/") ||
			!validRolloutImageDigest(ref.Digest) ||
			!validRolloutImagePrefix(ref.Prefix) {
			continue
		}
		want := codexUnavailableDataURL
		if ref.Prefix == "" {
			want = codexUnavailableBase64
		}
		valid = append(valid, validRef{ref: ref, subPtr: subPtr, wantVal: want})
	}
	if len(valid) == 0 {
		return payload
	}

	var doc any
	if json.Unmarshal(payload, &doc) != nil {
		return payload
	}

	seenPtr := make(map[string]struct{}, len(valid))
	var pending []pendingImageHydration
	for _, vr := range valid {
		if _, dup := seenPtr[vr.subPtr]; dup {
			continue
		}
		if slot, ok := lookupJSONPointerPlaceholder(doc, vr.subPtr, vr.wantVal); ok {
			seenPtr[vr.subPtr] = struct{}{}
			pending = append(pending, pendingImageHydration{ref: vr.ref, slot: slot})
		}
	}
	if len(pending) == 0 {
		return payload
	}

	var threadID, sessionID string
	var hasOwner bool
	if m, ok := parseSessionMeta(metaLine); ok {
		threadID, sessionID, hasOwner = ownerFromSessionMeta(m)
	}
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
	cache := make(map[string]string, len(pending))

	for _, item := range pending {
		replacement := item.ref.Prefix
		if hasOwner && db != nil {
			b64, cached := cache[item.ref.Digest]
			if !cached {
				if blob, found := loadRolloutImageBlob(ctx, db, threadID, sessionID, item.ref.Digest); found {
					b64 = base64.StdEncoding.EncodeToString(blob)
				}
				cache[item.ref.Digest] = b64
			}
			if b64 != "" {
				replacement = item.ref.Prefix + b64
			}
		}
		item.slot.set(replacement)
	}

	out, err := json.Marshal(doc)
	if err != nil {
		return payload
	}
	return out
}

func lookupJSONPointerPlaceholder(doc any, pointer, wantCurrent string) (jsonSlot, bool) {
	if !strings.HasPrefix(pointer, "/") {
		return jsonSlot{}, false
	}
	tokens := strings.Split(pointer[1:], "/")
	cur := doc
	for i, rawTok := range tokens {
		tok := strings.ReplaceAll(strings.ReplaceAll(rawTok, "~1", "/"), "~0", "~")
		last := i == len(tokens)-1
		switch node := cur.(type) {
		case map[string]any:
			val, ok := node[tok]
			if !ok {
				return jsonSlot{}, false
			}
			if last {
				s, ok := val.(string)
				if !ok || s != wantCurrent {
					return jsonSlot{}, false
				}
				return jsonSlot{m: node, k: tok}, true
			}
			cur = val
		case []any:
			idx, ok := parseJSONPointerIndex(tok, len(node))
			if !ok {
				return jsonSlot{}, false
			}
			if last {
				s, ok := node[idx].(string)
				if !ok || s != wantCurrent {
					return jsonSlot{}, false
				}
				return jsonSlot{a: node, i: idx}, true
			}
			cur = node[idx]
		default:
			return jsonSlot{}, false
		}
	}
	return jsonSlot{}, false
}

// parseJSONPointerIndex 严格按 RFC 6901 §4 解析数组下标，拒绝前导零与正负号（如 "00"、"01"、"+0"、"-0"）。
func parseJSONPointerIndex(tok string, length int) (int, bool) {
	if tok == "" || (len(tok) > 1 && tok[0] == '0') {
		return 0, false
	}
	for i := 0; i < len(tok); i++ {
		if tok[i] < '0' || tok[i] > '9' {
			return 0, false
		}
	}
	idx, err := strconv.Atoi(tok)
	if err != nil || idx < 0 || idx >= length {
		return 0, false
	}
	return idx, true
}

func deleteRolloutImageOwners(dbPath string, threadIDs []string) {
	if len(threadIDs) == 0 {
		return
	}
	dsn := fsutil.SQLiteFileURI(dbPath, "mode=rw&_pragma=busy_timeout(1500)&_pragma=foreign_keys(1)")
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(0)

	ctx, cancel := context.WithTimeout(context.Background(), rolloutImageSQLTimeout)
	defer cancel()
	for _, tid := range threadIDs {
		if tid != "" {
			_, _ = db.ExecContext(ctx, `DELETE FROM image_owners WHERE thread_id = ?`, tid)
		}
	}
}
