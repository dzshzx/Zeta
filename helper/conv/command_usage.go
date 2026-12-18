package conv

import (
	"cmp"
	"encoding/json"
	"errors"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/dzshzx/Zeta/helper/atomicfile"
	"github.com/dzshzx/Zeta/helper/harnessdef"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

const (
	commandUsageLimit       = 50
	commandUsageMaxBytes    = 1024 * 1024
	claudeConfigMaxBytes    = 32 * 1024 * 1024
	claudeDecayHalfLifeDays = 14.0
	codexLockTimeout        = 100 * time.Millisecond
	codexLockRetryInterval  = 10 * time.Millisecond
)

type rawCommandMeta struct {
	Name      string `json:"name"`
	Kind      string `json:"kind"`
	SkillPath string `json:"skillPath"`
}

type usageRecord struct {
	Name string `json:"name"`
	At   int64  `json:"at"`
}

type commandRank struct {
	score   float64
	recency int64
}

type usageLookup struct {
	codexDir string
	byName   map[string]commandRank
	bySkill  map[string]commandRank
}

type fileMeta struct {
	exists  bool
	modTime int64
	size    int64
}

type cachedFile[T any] struct {
	path string
	meta fileMeta
	gen  uint64
	val  T
}

type usageCache struct {
	mu         sync.Mutex
	writeMu    sync.Mutex
	local      cachedFile[map[string][]usageRecord]
	claude     cachedFile[map[string]claudeSkillUsageEntry]
	codexCmd   cachedFile[[]string]
	codexSkill cachedFile[[]string]
}

func (s *CommandStore) rankAndStripCommands(harness string, rawList json.RawMessage) json.RawMessage {
	if len(rawList) == 0 {
		return nil
	}
	var items []json.RawMessage
	if json.Unmarshal(rawList, &items) != nil {
		return rawList
	}
	if len(items) == 0 {
		return raw(nonNilSlice(items))
	}
	h := harnessdef.For(harness).Name()
	lookup := s.buildUsageLookup(h)
	type rankedItem struct {
		rank  commandRank
		clean json.RawMessage
	}
	ranked := make([]rankedItem, 0, len(items))
	for _, item := range items {
		var meta rawCommandMeta
		_ = json.Unmarshal(item, &meta)
		ranked = append(ranked, rankedItem{
			rank:  lookup.rankOf(h, meta),
			clean: stripInternalCommandFields(item),
		})
	}
	slices.SortStableFunc(ranked, func(a, b rankedItem) int {
		return cmp.Or(
			cmp.Compare(b.rank.score, a.rank.score),
			cmp.Compare(b.rank.recency, a.rank.recency),
		)
	})
	out := make([]json.RawMessage, len(ranked))
	for i, r := range ranked {
		out[i] = r.clean
	}
	return raw(nonNilSlice(out))
}

func (l usageLookup) rankOf(harness string, meta rawCommandMeta) commandRank {
	if harness == sessionproto.HarnessCodex && meta.Kind == "skill" && meta.SkillPath != "" {
		if r, ok := l.bySkill[codexSkillUsageKey(meta.SkillPath, l.codexDir)]; ok {
			return r
		}
	}
	if r, ok := l.byName[strings.ToLower(meta.Name)]; ok {
		return r
	}
	return commandRank{}
}

func (s *CommandStore) buildUsageLookup(harness string) usageLookup {
	l := usageLookup{
		byName:  map[string]commandRank{},
		bySkill: map[string]commandRank{},
	}
	if s == nil {
		return l
	}
	switch harness {
	case sessionproto.HarnessCodex:
		s.loadCodexUsage(&l)
	case sessionproto.HarnessClaude:
		s.loadClaudeUsage(&l)
	default:
		s.loadLocalUsage(harness, &l)
	}
	return l
}

func (s *CommandStore) homeDir() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.home
}

func (s *CommandStore) loadLocalUsage(harness string, l *usageLookup) {
	buckets, _ := loadCachedFile(&s.usage.mu, &s.usage.local, s.usagePath, commandUsageMaxBytes, parseUsageBuckets)
	mergeWindowRecords(l.byName, buckets[harness])
}

func (s *CommandStore) loadClaudeUsage(l *usageLookup) {
	s.loadLocalUsage(sessionproto.HarnessClaude, l)
	home := s.homeDir()
	if home == "" {
		return
	}
	native, _ := loadCachedFile(&s.usage.mu, &s.usage.claude, filepath.Join(home, ".claude.json"), claudeConfigMaxBytes, parseClaudeSkillUsage)
	nowMs := s.nowTime().UnixMilli()
	for name, entry := range native {
		if entry.UsageCount <= 0 {
			continue
		}
		ageDays := max(0.0, float64(nowMs-entry.LastUsedAt)/float64(24*time.Hour/time.Millisecond))
		score := max(0.01, float64(entry.UsageCount)*math.Pow(0.5, ageDays/claudeDecayHalfLifeDays))
		key := strings.ToLower(name)
		cur := l.byName[key]
		l.byName[key] = commandRank{
			score:   max(cur.score, score),
			recency: max(cur.recency, entry.LastUsedAt),
		}
	}
}

func (s *CommandStore) loadCodexUsage(l *usageLookup) {
	s.loadLocalUsage(sessionproto.HarnessCodex, l)
	home := s.homeDir()
	if home == "" {
		return
	}
	codexDir := filepath.Join(home, ".codex")
	l.codexDir = codexDir
	cmdList, cmdMeta := loadCachedFile(&s.usage.mu, &s.usage.codexCmd, filepath.Join(codexDir, "slash_command_usage.json"), commandUsageMaxBytes, parseCodexUsageArray)
	mergeCodexArray(l.byName, cmdList, cmdMeta.modTime/int64(time.Millisecond), strings.ToLower)

	skillList, skillMeta := loadCachedFile(&s.usage.mu, &s.usage.codexSkill, filepath.Join(codexDir, "mention_usage.json"), commandUsageMaxBytes, parseCodexUsageArray)
	mergeCodexArray(l.bySkill, skillList, skillMeta.modTime/int64(time.Millisecond), func(p string) string {
		return codexSkillUsageKey(p, codexDir)
	})
}

func statMeta(path string) fileMeta {
	info, err := os.Stat(path)
	if err != nil {
		return fileMeta{}
	}
	return fileMeta{exists: true, modTime: info.ModTime().UnixNano(), size: info.Size()}
}

func loadCachedFile[T any](mu *sync.Mutex, slot *cachedFile[T], path string, maxBytes int64, parse func(string, int64) T) (T, fileMeta) {
	var zero T
	if path == "" {
		return zero, fileMeta{}
	}
	meta := statMeta(path)
	mu.Lock()
	if slot.path == path && slot.meta == meta {
		val := slot.val
		mu.Unlock()
		return val, meta
	}
	gen := slot.gen
	mu.Unlock()

	var val T
	if meta.exists && meta.size > 0 && meta.size <= maxBytes {
		val = parse(path, maxBytes)
	}
	mu.Lock()
	if slot.gen == gen {
		slot.path, slot.meta, slot.val = path, meta, val
		mu.Unlock()
		return val, meta
	}
	curVal, curMeta := slot.val, slot.meta
	mu.Unlock()
	return curVal, curMeta
}

func storeCachedFile[T any](mu *sync.Mutex, slot *cachedFile[T], path string, val T) {
	meta := statMeta(path)
	mu.Lock()
	slot.gen++
	slot.path, slot.meta, slot.val = path, meta, val
	mu.Unlock()
}

func readBoundedJSON(path string, maxBytes int64, dst any) bool {
	info, err := os.Stat(path)
	if err != nil || info.Size() <= 0 || info.Size() > maxBytes {
		return false
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	return json.Unmarshal(data, dst) == nil
}

func mergeWindowRecords(dst map[string]commandRank, recs []usageRecord) {
	for i, rec := range recs {
		key := strings.ToLower(strings.TrimSpace(rec.Name))
		if key == "" {
			continue
		}
		cur := dst[key]
		cur.score++
		at := rec.At
		if at == 0 {
			at = int64(i + 1)
		}
		cur.recency = max(cur.recency, at)
		dst[key] = cur
	}
}

func mergeCodexArray(dst map[string]commandRank, entries []string, baseMs int64, normalize func(string) string) {
	n := len(entries)
	for i, rawEntry := range entries {
		key := normalize(rawEntry)
		if key == "" {
			continue
		}
		cur := dst[key]
		cur.score++
		recency := int64(i + 1)
		if baseMs > 0 {
			recency = baseMs - int64(n-1-i)
		}
		cur.recency = max(cur.recency, recency)
		dst[key] = cur
	}
}

type claudeSkillUsageEntry struct {
	UsageCount int   `json:"usageCount"`
	LastUsedAt int64 `json:"lastUsedAt"`
}

func parseClaudeSkillUsage(path string, maxBytes int64) map[string]claudeSkillUsageEntry {
	var doc struct {
		SkillUsage map[string]claudeSkillUsageEntry `json:"skillUsage"`
	}
	if !readBoundedJSON(path, maxBytes, &doc) {
		return nil
	}
	return doc.SkillUsage
}

func parseCodexUsageArray(path string, maxBytes int64) []string {
	var list []string
	if !readBoundedJSON(path, maxBytes, &list) {
		return nil
	}
	if len(list) > commandUsageLimit {
		list = list[len(list)-commandUsageLimit:]
	}
	return list
}

func readCodexUsageArray(path string) []string {
	return parseCodexUsageArray(path, commandUsageMaxBytes)
}

func parseUsageBuckets(path string, maxBytes int64) map[string][]usageRecord {
	var out map[string][]usageRecord
	if !readBoundedJSON(path, maxBytes, &out) || out == nil {
		return map[string][]usageRecord{}
	}
	return out
}

// codexSkillUsageKey 规范化 Codex 技能路径，对插件缓存路径忽略版本号以便跨版本沿用频次。
func codexSkillUsageKey(path, codexDir string) string {
	cleaned := filepath.Clean(strings.TrimSpace(path))
	if cleaned == "" || cleaned == "." {
		return ""
	}
	if codexDir != "" {
		cacheRoot := filepath.Join(codexDir, "plugins", "cache")
		if rel, err := filepath.Rel(cacheRoot, cleaned); err == nil && !strings.HasPrefix(rel, "..") {
			parts := strings.Split(filepath.ToSlash(rel), "/")
			if len(parts) >= 4 && parts[len(parts)-1] == "SKILL.md" {
				parts[2] = "*"
				return "plugin-skill://" + strings.Join(parts, "/")
			}
		}
	}
	return cleaned
}

// RecordFromMessage 从用户手发的消息正文里提取命中的有效命令或技能并按目标文件批量写盘；返回是否有命中记录。
func (s *CommandStore) RecordFromMessage(harness, text string, rawList json.RawMessage) bool {
	if s == nil || len(rawList) == 0 || strings.TrimSpace(text) == "" {
		return false
	}
	h := harnessdef.For(harness).Name()
	matched := matchUsedCommands(h, text, rawList)
	if len(matched) == 0 {
		return false
	}
	s.usage.writeMu.Lock()
	defer s.usage.writeMu.Unlock()

	nowMs := s.nowTime().UnixMilli()
	home := s.homeDir()
	var localFallback []rawCommandMeta
	if h == sessionproto.HarnessCodex && home != "" {
		localFallback = s.recordCodexBatchLocked(filepath.Join(home, ".codex"), matched)
	} else {
		localFallback = matched
	}
	if len(localFallback) > 0 {
		s.recordLocalBatchLocked(h, localFallback, nowMs)
	}
	return true
}

func (s *CommandStore) recordCodexBatchLocked(codexDir string, matched []rawCommandMeta) []rawCommandMeta {
	var skills, cmds []string
	var fallback []rawCommandMeta
	for _, m := range matched {
		if m.Kind == "skill" && m.SkillPath != "" {
			skills = append(skills, m.SkillPath)
		} else {
			cmds = append(cmds, strings.ToLower(m.Name))
		}
	}
	if len(skills) > 0 {
		path := filepath.Join(codexDir, "mention_usage.json")
		if updated, err := appendCodexUsageBatch(path, skills); err == nil {
			storeCachedFile(&s.usage.mu, &s.usage.codexSkill, path, updated)
		} else {
			for _, m := range matched {
				if m.Kind == "skill" && m.SkillPath != "" {
					fallback = append(fallback, m)
				}
			}
		}
	}
	if len(cmds) > 0 {
		path := filepath.Join(codexDir, "slash_command_usage.json")
		if updated, err := appendCodexUsageBatch(path, cmds); err == nil {
			storeCachedFile(&s.usage.mu, &s.usage.codexCmd, path, updated)
		} else {
			for _, m := range matched {
				if !(m.Kind == "skill" && m.SkillPath != "") {
					fallback = append(fallback, m)
				}
			}
		}
	}
	return fallback
}

func (s *CommandStore) recordLocalBatchLocked(harness string, items []rawCommandMeta, nowMs int64) {
	if s.usagePath == "" {
		return
	}
	buckets := parseUsageBuckets(s.usagePath, commandUsageMaxBytes)
	list := buckets[harness]
	for _, m := range items {
		list = append(list, usageRecord{Name: m.Name, At: nowMs})
	}
	if len(list) > commandUsageLimit {
		list = list[len(list)-commandUsageLimit:]
	}
	buckets[harness] = list
	if data, err := json.Marshal(buckets); err == nil && atomicfile.Write(s.usagePath, data, 0o600) == nil {
		storeCachedFile(&s.usage.mu, &s.usage.local, s.usagePath, buckets)
	}
}

func appendCodexUsageBatch(path string, entries []string) ([]string, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	lockPath := strings.TrimSuffix(path, filepath.Ext(path)) + ".lock"
	lockFile, err := os.OpenFile(lockPath, os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, err
	}
	defer lockFile.Close()
	if err := tryLockWithTimeout(lockFile, codexLockTimeout); err != nil {
		return nil, err
	}
	defer func() { _ = syscall.Flock(int(lockFile.Fd()), syscall.LOCK_UN) }()

	list := append(readCodexUsageArray(path), entries...)
	if len(list) > commandUsageLimit {
		list = list[len(list)-commandUsageLimit:]
	}
	data, err := json.Marshal(list)
	if err != nil {
		return nil, err
	}
	if len(data) > commandUsageMaxBytes {
		return nil, errors.New("codex usage exceeds max bytes")
	}
	if err := atomicfile.Write(path, data, 0o600); err != nil {
		return nil, err
	}
	return list, nil
}

func tryLockWithTimeout(f *os.File, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for {
		err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			return nil
		}
		if time.Now().After(deadline) {
			return err
		}
		time.Sleep(codexLockRetryInterval)
	}
}

func matchUsedCommands(harness, text string, rawList json.RawMessage) []rawCommandMeta {
	allowDollar := harnessdef.For(harness).Caps().DollarSkillTrigger
	tokens := sessionproto.ScanCommandTokens(text, allowDollar)
	if len(tokens) == 0 {
		return nil
	}
	var all []rawCommandMeta
	if json.Unmarshal(rawList, &all) != nil || len(all) == 0 {
		return nil
	}
	byName := make(map[string]rawCommandMeta, len(all))
	orderedNames := make([]string, 0, len(all))
	for _, c := range all {
		if c.Name == "" {
			continue
		}
		key := strings.ToLower(c.Name)
		if _, exists := byName[key]; !exists {
			orderedNames = append(orderedNames, key)
		}
		byName[key] = c
	}
	shortCounts := map[string]int{}
	shortCandidate := map[string]rawCommandMeta{}
	for _, fullKey := range orderedNames {
		i := strings.LastIndexByte(fullKey, ':')
		if i < 0 {
			continue
		}
		short := fullKey[i+1:]
		if short == "" {
			continue
		}
		if _, hasFull := byName[short]; hasFull {
			continue
		}
		shortCounts[short]++
		if shortCounts[short] == 1 {
			shortCandidate[short] = byName[fullKey]
		}
	}
	byShort := map[string]rawCommandMeta{}
	for short, n := range shortCounts {
		if n == 1 {
			byShort[short] = shortCandidate[short]
		}
	}
	seen := map[string]bool{}
	var out []rawCommandMeta
	for _, tok := range tokens {
		key := strings.ToLower(tok.Name)
		meta, ok := byName[key]
		if !ok {
			meta, ok = byShort[key]
		}
		if !ok {
			continue
		}
		if tok.Trigger == '$' && meta.Kind != "skill" {
			continue
		}
		seenKey := strings.ToLower(meta.Name)
		if seen[seenKey] {
			continue
		}
		seen[seenKey] = true
		out = append(out, meta)
	}
	return out
}

func stripInternalCommandFields(item json.RawMessage) json.RawMessage {
	if !strings.Contains(string(item), `"skillPath"`) {
		return item
	}
	var m map[string]any
	if json.Unmarshal(item, &m) != nil {
		return item
	}
	delete(m, "skillPath")
	b, err := json.Marshal(m)
	if err != nil {
		return item
	}
	return b
}
