package conv

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"
	"unicode"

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

// rankAndStripCommands 按引擎 harness 的使用记录稳定重排命令列表，并剥离仅核心使用的内部字段。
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
	type indexed struct {
		idx   int
		rank  commandRank
		clean json.RawMessage
	}
	ranked := make([]indexed, 0, len(items))
	for i, item := range items {
		var meta rawCommandMeta
		_ = json.Unmarshal(item, &meta)
		ranked = append(ranked, indexed{
			idx:   i,
			rank:  lookup.rankOf(h, meta),
			clean: stripInternalCommandFields(item),
		})
	}
	slices.SortStableFunc(ranked, func(a, b indexed) int {
		if a.rank.score != b.rank.score {
			if a.rank.score > b.rank.score {
				return -1
			}
			return 1
		}
		if a.rank.recency != b.rank.recency {
			if a.rank.recency > b.rank.recency {
				return -1
			}
			return 1
		}
		return a.idx - b.idx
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

func (s *CommandStore) loadLocalUsage(harness string, l *usageLookup) {
	buckets := s.readUsageBuckets()
	mergeWindowRecords(l.byName, buckets[harness])
}

func (s *CommandStore) loadClaudeUsage(l *usageLookup) {
	s.loadLocalUsage(sessionproto.HarnessClaude, l)
	if s.home == "" {
		return
	}
	native := readClaudeSkillUsage(filepath.Join(s.home, ".claude.json"))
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
	if s.home == "" {
		return
	}
	codexDir := filepath.Join(s.home, ".codex")
	l.codexDir = codexDir
	cmdList := readCodexUsageArray(filepath.Join(codexDir, "slash_command_usage.json"))
	mergeCodexArray(l.byName, cmdList, strings.ToLower)

	skillList := readCodexUsageArray(filepath.Join(codexDir, "mention_usage.json"))
	mergeCodexArray(l.bySkill, skillList, func(p string) string {
		return codexSkillUsageKey(p, codexDir)
	})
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

func mergeCodexArray(dst map[string]commandRank, entries []string, normalize func(string) string) {
	for i, rawEntry := range entries {
		key := normalize(rawEntry)
		if key == "" {
			continue
		}
		cur := dst[key]
		cur.score++
		cur.recency = max(cur.recency, int64(i+1))
		dst[key] = cur
	}
}

type claudeSkillUsageEntry struct {
	UsageCount int   `json:"usageCount"`
	LastUsedAt int64 `json:"lastUsedAt"`
}

func readClaudeSkillUsage(path string) map[string]claudeSkillUsageEntry {
	info, err := os.Stat(path)
	if err != nil || info.Size() <= 0 || info.Size() > claudeConfigMaxBytes {
		return nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var doc struct {
		SkillUsage map[string]claudeSkillUsageEntry `json:"skillUsage"`
	}
	if json.Unmarshal(data, &doc) != nil {
		return nil
	}
	return doc.SkillUsage
}

func readCodexUsageArray(path string) []string {
	info, err := os.Stat(path)
	if err != nil || info.Size() <= 0 || info.Size() > commandUsageMaxBytes {
		return nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var list []string
	if json.Unmarshal(data, &list) != nil {
		return nil
	}
	if len(list) > commandUsageLimit {
		list = list[len(list)-commandUsageLimit:]
	}
	return list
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

// RecordFromMessage 从用户手发的消息正文里提取命中的有效命令或技能并写入使用记录；返回是否有命中记录。
func (s *CommandStore) RecordFromMessage(harness, text string, rawList json.RawMessage) bool {
	if s == nil || len(rawList) == 0 || strings.TrimSpace(text) == "" {
		return false
	}
	h := harnessdef.For(harness).Name()
	matched := matchUsedCommands(h, text, rawList)
	if len(matched) == 0 {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	nowMs := s.nowTime().UnixMilli()
	for _, cmd := range matched {
		s.recordSingleLocked(h, cmd, nowMs)
	}
	return true
}

func (s *CommandStore) recordSingleLocked(harness string, cmd rawCommandMeta, nowMs int64) {
	if harness == sessionproto.HarnessCodex && s.home != "" {
		codexDir := filepath.Join(s.home, ".codex")
		if cmd.Kind == "skill" && cmd.SkillPath != "" {
			if appendCodexUsageFile(filepath.Join(codexDir, "mention_usage.json"), cmd.SkillPath) == nil {
				return
			}
		} else if appendCodexUsageFile(filepath.Join(codexDir, "slash_command_usage.json"), strings.ToLower(cmd.Name)) == nil {
			return
		}
	}
	if s.usagePath == "" {
		return
	}
	buckets := s.readUsageBuckets()
	list := append(buckets[harness], usageRecord{Name: cmd.Name, At: nowMs})
	if len(list) > commandUsageLimit {
		list = list[len(list)-commandUsageLimit:]
	}
	buckets[harness] = list
	if data, err := json.Marshal(buckets); err == nil {
		_ = atomicfile.Write(s.usagePath, data, 0o600)
	}
}

func (s *CommandStore) readUsageBuckets() map[string][]usageRecord {
	out := map[string][]usageRecord{}
	if s == nil || s.usagePath == "" {
		return out
	}
	info, err := os.Stat(s.usagePath)
	if err != nil || info.Size() <= 0 || info.Size() > commandUsageMaxBytes {
		return out
	}
	data, err := os.ReadFile(s.usagePath)
	if err != nil {
		return out
	}
	if json.Unmarshal(data, &out) != nil || out == nil {
		return map[string][]usageRecord{}
	}
	return out
}

func appendCodexUsageFile(path, entry string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	lockPath := strings.TrimSuffix(path, filepath.Ext(path)) + ".lock"
	lockFile, err := os.OpenFile(lockPath, os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer lockFile.Close()
	if err := tryLockWithTimeout(lockFile, codexLockTimeout); err != nil {
		return err
	}
	defer func() { _ = syscall.Flock(int(lockFile.Fd()), syscall.LOCK_UN) }()

	list := readCodexUsageArray(path)
	list = append(list, entry)
	if len(list) > commandUsageLimit {
		list = list[len(list)-commandUsageLimit:]
	}
	data, err := json.Marshal(list)
	if err != nil || len(data) > commandUsageMaxBytes {
		return err
	}
	return atomicfile.Write(path, data, 0o600)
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

type scannedToken struct {
	trigger rune
	name    string
}

// matchUsedCommands 从用户正文里找出命中的有效命令/技能，保持出现顺序并去重。
func matchUsedCommands(harness, text string, rawList json.RawMessage) []rawCommandMeta {
	var all []rawCommandMeta
	if json.Unmarshal(rawList, &all) != nil || len(all) == 0 {
		return nil
	}
	byName := make(map[string]rawCommandMeta, len(all))
	for _, c := range all {
		if c.Name != "" {
			byName[strings.ToLower(c.Name)] = c
		}
	}
	allowDollar := harness == sessionproto.HarnessCodex
	tokens := scanCommandTokens(text, allowDollar)
	seen := map[string]bool{}
	var out []rawCommandMeta
	for _, tok := range tokens {
		key := strings.ToLower(tok.name)
		meta, ok := byName[key]
		if !ok || seen[key] {
			continue
		}
		if tok.trigger == '$' && meta.Kind != "skill" {
			continue
		}
		seen[key] = true
		out = append(out, meta)
	}
	return out
}

// scanCommandTokens 扫描正文中位于开头或空白后的 /name（以及 allowDollar 时的 $name）；后紧跟 '/' 时视为路径跳过。
func scanCommandTokens(text string, allowDollar bool) []scannedToken {
	r := []rune(text)
	var out []scannedToken
	for i := 0; i < len(r); i++ {
		if r[i] != '/' && (!allowDollar || r[i] != '$') {
			continue
		}
		if i > 0 && !unicode.IsSpace(r[i-1]) {
			continue
		}
		j := i + 1
		for j < len(r) && isCommandNameRune(r[j]) {
			j++
		}
		if j == i+1 {
			continue
		}
		if j < len(r) && r[j] == '/' {
			continue
		}
		out = append(out, scannedToken{trigger: r[i], name: string(r[i+1 : j])})
		i = j - 1
	}
	return out
}

func isCommandNameRune(c rune) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.ContainsRune("-_:.", c)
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
