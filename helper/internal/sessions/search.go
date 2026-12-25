package sessions

import (
	"cmp"
	"context"
	"errors"
	"os"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/dzshzx/Zeta/helper/internal/harness"
	"github.com/dzshzx/Zeta/helper/nextsuggest"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/helper/sessionstore"
	"github.com/dzshzx/Zeta/helper/transcript"
)

// SearchMatch 是一个会话里的第一处命中。
type SearchMatch struct {
	ID      string     `json:"id"`
	Role    string     `json:"role"`
	Snippet string     `json:"snippet"`
	Item    fsutil.Obj `json:"item,omitempty"`
}

// SearchDone 是一次搜索的汇总。
type SearchDone struct {
	Scanned  int  `json:"scanned"`
	Total    int  `json:"total"`
	Matched  int  `json:"matched"`
	Complete bool `json:"complete"`
}

type cachedSummary struct {
	size      int64
	mtime     int64
	metaStamp string
	s         harness.Summary
	ok        bool
	hasReply  bool
}

// SummaryCache 缓存旧会话记录的标题和预览概要。
type SummaryCache struct {
	mu      sync.RWMutex
	entries map[string]cachedSummary
}

func NewSummaryCache() *SummaryCache {
	return &SummaryCache{entries: map[string]cachedSummary{}}
}

type SessionFileMeta struct {
	fsutil.FileStat
	Path     string
	MtimeSec float64
	record   harness.Record
}

func (c *SummaryCache) get(f SessionFileMeta, dbRows map[string]map[string]string) (harness.Summary, bool) {
	if !f.Exists {
		return harness.Summary{}, false
	}
	size, mtime := f.Size, f.MtimeNs
	stamp := f.record.MetaStamp(dbRows)
	if c != nil {
		c.mu.RLock()
		e, ok := c.entries[f.Path]
		c.mu.RUnlock()
		if ok && e.size == size && e.mtime == mtime && e.metaStamp == stamp {
			return e.s, e.ok
		}
	}
	s, ok, err := f.record.Summarize(nil)
	if err != nil {
		return harness.Summary{}, false
	}
	s = cleanSummary(s)
	if c != nil {
		c.mu.Lock()
		c.entries[f.Path] = cachedSummary{
			size:      size,
			mtime:     mtime,
			metaStamp: stamp,
			s:         s,
			ok:        ok,
			hasReply:  s.FullReply || s.Replied > 0,
		}
		c.mu.Unlock()
	}
	return s, ok
}

func (c *SummaryCache) ensureReply(f SessionFileMeta, sum harness.Summary) harness.Summary {
	if sum.FullReply || sum.Replied > 0 || !f.Exists {
		return sum
	}
	size, mtime := f.Size, f.MtimeNs
	if c != nil {
		c.mu.RLock()
		e, ok := c.entries[f.Path]
		c.mu.RUnlock()
		if ok && e.size == size && e.mtime == mtime && e.hasReply {
			return e.s
		}
	}
	full, ok, err := f.record.Summarize(&sessionstore.ReplyMark{})
	if err != nil || !ok {
		return sum
	}
	full = cleanSummary(full)
	if c != nil {
		c.mu.Lock()
		c.entries[f.Path] = cachedSummary{
			size:     size,
			mtime:    mtime,
			s:        full,
			ok:       true,
			hasReply: true,
		}
		c.mu.Unlock()
	}
	return full
}

func (c *SummaryCache) pruneMissing(files []SessionFileMeta) {
	if c == nil {
		return
	}
	c.mu.RLock()
	excess := len(c.entries) > len(files)+64
	c.mu.RUnlock()
	if !excess {
		return
	}
	keep := make(map[string]bool, len(files))
	for _, f := range files {
		keep[f.Path] = true
	}
	c.mu.Lock()
	for p := range c.entries {
		if !keep[p] {
			delete(c.entries, p)
		}
	}
	c.mu.Unlock()
}

func SortedSessionFiles(paths []string) []SessionFileMeta {
	return sortedSessionFiles(context.Background(), paths)
}
func sortedSessionFiles(ctx context.Context, paths []string) []SessionFileMeta {
	items := make([]SessionFileMeta, len(paths))
	for i, p := range paths {
		if ctx.Err() != nil {
			return nil
		}
		item := SessionFileMeta{Path: p, record: harness.OpenRecord(p)}
		if fi, err := os.Stat(p); err == nil {
			item.FileStat = fsutil.StatFromInfo(fi)
			item.MtimeSec = fsutil.MtimeOf(fi)
		}
		items[i] = item
	}
	sort.SliceStable(items, func(i, j int) bool { return items[i].MtimeSec > items[j].MtimeSec })
	return items
}

func sessionFiles(ctx context.Context, e *harness.Env) []SessionFileMeta {
	if ctx.Err() != nil {
		return nil
	}
	paths := e.SessionFiles()
	// 原生 Codex 归档目录不在常规枚举中，置顶项仍须保留。
	missing := PinnedSessions(e)
	paths = append(paths, e.PinnedArchives(ctx, missing)...)
	for _, path := range paths {
		if ctx.Err() != nil {
			return nil
		}
		if len(missing) == 0 {
			break
		}
		delete(missing, harness.SessionIDOfPath(path))
	}
	var ids []string
	for id := range missing {
		if fsutil.IsSessionID(id) {
			ids = append(ids, id)
		}
	}
	found := e.SessionFilesByID(ctx, ids)
	for _, id := range ids {
		paths = append(paths, found[id]...)
	}
	return validCopies(ctx, sortedSessionFiles(ctx, paths))
}

// 同号副本按文件修改时间依次尝试。仅有多份时才需提前读概要，
// 避免刚创建的空文件或不完整副本遮住较早的有效记录。
func validCopies(ctx context.Context, items []SessionFileMeta) []SessionFileMeta {
	counts := make(map[string]int, len(items))
	for _, f := range items {
		counts[f.record.SessionID()]++
	}
	out := items[:0]
	for _, f := range items {
		if ctx.Err() != nil {
			return nil
		}
		id := f.record.SessionID()
		if counts[id] == 0 || !fsutil.IsSessionID(id) {
			continue
		}
		if counts[id] > 1 && !harness.ValidCopy(f.record, f.FileStat) {
			continue
		}
		delete(counts, id)
		out = append(out, f)
	}
	return out
}

func cleanSummary(s harness.Summary) harness.Summary {
	if strings.Contains(s.Title, nextsuggest.MarkerPrefix) {
		s.Title, _ = nextsuggest.Strip(s.Title)
	}
	if strings.Contains(s.Preview, nextsuggest.MarkerPrefix) {
		s.Preview, _ = nextsuggest.Strip(s.Preview)
	}
	return s
}

func matchSummary(sum harness.Summary, needle string) (role, snip string, ok bool) {
	sum = cleanSummary(sum)
	if sum.Title != "" && strings.Contains(strings.ToLower(sum.Title), needle) {
		return "title", "", true
	}
	if sum.Preview != "" {
		lower := strings.ToLower(sum.Preview)
		if at := strings.Index(lower, needle); at >= 0 {
			return "user", fsutil.Snippet(sum.Preview, utf8.RuneCountInString(lower[:at]), fsutil.RuneLen(needle)), true
		}
	}
	return "", "", false
}

func searchOlderSessions(ctx context.Context, e *harness.Env, cache *SummaryCache, marks SessionMarks, older, allFiles []SessionFileMeta, needle string, done *SearchDone, found func(SearchMatch)) {
	dbRows := map[string]map[string]string{}
	for _, f := range older {
		if ctx.Err() != nil || done.Matched >= e.SearchLimit {
			done.Complete = false
			break
		}
		done.Scanned++
		sum, ok := cache.get(f, dbRows)
		if !ok {
			continue
		}
		role, snip, matchedSummary := matchSummary(sum, needle)
		if !matchedSummary {
			continue
		}
		sum = cache.ensureReply(f, sum)
		done.Matched++
		found(SearchMatch{
			ID:      cmp.Or(sum.ID, f.record.SessionID()),
			Role:    role,
			Snippet: snip,
			Item:    SummaryItem(sum, marks),
		})
	}
	cache.pruneMissing(allFiles)
}

// SearchSessions 在当前侧栏会话正文与更早会话概要中搜索关键词。
func SearchSessions(parent context.Context, e *harness.Env, cache *SummaryCache, query, lang string, found func(SearchMatch)) (SearchDone, error) {
	needle := strings.ToLower(strings.TrimSpace(query))
	if needle == "" {
		return SearchDone{}, errors.New("empty query")
	}
	ctx, cancel := context.WithTimeout(parent, e.SearchTime)
	defer cancel()
	files := sessionFiles(ctx, e)
	paths, marks, _ := workingSet(ctx, e, files, nil)
	if ctx.Err() != nil {
		return SearchDone{Total: len(files), Complete: false}, nil
	}
	listed := map[string]bool{}
	for _, p := range paths {
		listed[p] = true
	}
	var top, older []SessionFileMeta
	for _, f := range files {
		if listed[f.Path] {
			top = append(top, f)
		} else {
			older = append(older, f)
		}
	}
	done := SearchDone{Total: len(files), Complete: true}
	if len(older) == 0 {
		searchRecent(ctx, e, top, needle, lang, &done, found)
		return done, nil
	}
	// 列表和两段搜索共用一个截止时刻。最近会话最多分到剩余时间的一半。
	deadline, _ := ctx.Deadline()
	recent, cancelRecent := context.WithTimeout(ctx, time.Until(deadline)/2)
	defer cancelRecent()

	// 读文件或发送命中可能卡在不能取消的调用里。到分界点就独立搜旧标题，
	// 只暂存至多 SearchLimit 条，仍由原协程按最近会话优先的顺序发送。
	var pending []SearchMatch
	var earlier SearchDone
	finished := make(chan struct{})
	stop := context.AfterFunc(recent, func() {
		defer close(finished)
		searchOlderSessions(ctx, e, cache, marks, older, files, needle, &earlier, func(m SearchMatch) { pending = append(pending, m) })
	})
	searchRecent(recent, e, top, needle, lang, &done, found)
	if stop() {
		searchOlderSessions(ctx, e, cache, marks, older, files, needle, &done, found)
		return done, nil
	}
	<-finished
	done.Scanned += earlier.Scanned
	done.Complete = false
	for _, m := range pending {
		if parent.Err() != nil || done.Matched >= e.SearchLimit {
			break
		}
		done.Matched++
		found(m)
	}
	return done, nil
}

func searchRecent(topCtx context.Context, e *harness.Env, top []SessionFileMeta, needle, lang string, done *SearchDone, found func(SearchMatch)) {
	quoted := fsutil.AppendQuoted(nil, needle)
	q := harness.SearchQuery{Ctx: topCtx, Needle: needle, Escaped: string(quoted[1 : len(quoted)-1]), Lang: lang}
	for _, f := range top {
		if topCtx.Err() != nil || done.Matched >= e.SearchLimit {
			done.Complete = false
			break
		}
		done.Scanned++
		if role, snip, ok := f.record.Search(q); ok {
			if role == "assistant" {
				role, snip, ok = searchCleanRecord(topCtx, f.record, needle, snip)
			}
			if ok {
				done.Matched++
				found(SearchMatch{ID: f.record.SessionID(), Role: role, Snippet: snip})
			}
		}
	}
	if topCtx.Err() != nil {
		done.Complete = false
	}
}

func searchCleanRecord(ctx context.Context, rec harness.Record, needle, fallbackSnip string) (string, string, bool) {
	if ctx != nil && ctx.Err() != nil {
		return "", "", false
	}
	tl, err := rec.ReadTimeline()
	if err != nil {
		clean, _ := nextsuggest.Strip(fallbackSnip)
		if clean != "" && strings.Contains(strings.ToLower(clean), needle) {
			return "assistant", clean, true
		}
		return "", "", false
	}
	for i, ev := range tl.Events {
		if i&255 == 0 && ctx != nil && ctx.Err() != nil {
			return "", "", false
		}
		if ev.Message == nil {
			continue
		}
		switch ev.Type {
		case "user":
			text := searchableUserText(ev.Message)
			if text == "" {
				continue
			}
			lower := strings.ToLower(text)
			if at := strings.Index(lower, needle); at >= 0 {
				return "user", fsutil.Snippet(text, utf8.RuneCountInString(lower[:at]), fsutil.RuneLen(needle)), true
			}
		case "assistant":
			for _, b := range ev.Message.Content.Blocks {
				if b.Type != "text" || b.Text == "" {
					continue
				}
				clean, _ := nextsuggest.Strip(b.Text)
				if clean == "" {
					continue
				}
				lower := strings.ToLower(clean)
				if at := strings.Index(lower, needle); at >= 0 {
					return "assistant", fsutil.Snippet(clean, utf8.RuneCountInString(lower[:at]), fsutil.RuneLen(needle)), true
				}
			}
			if len(ev.Message.Content.Blocks) == 0 && ev.Message.Content.Text != "" {
				clean, _ := nextsuggest.Strip(ev.Message.Content.Text)
				if clean != "" {
					lower := strings.ToLower(clean)
					if at := strings.Index(lower, needle); at >= 0 {
						return "assistant", fsutil.Snippet(clean, utf8.RuneCountInString(lower[:at]), fsutil.RuneLen(needle)), true
					}
				}
			}
		}
	}
	return "", "", false
}

func searchableUserText(m *transcript.Message) string {
	var text string
	if len(m.Content.Blocks) == 0 {
		text = strings.TrimSpace(m.Content.Text)
	} else {
		var parts []string
		for _, b := range m.Content.Blocks {
			if b.Type == "text" && b.Text != "" {
				parts = append(parts, b.Text)
			}
		}
		text = strings.TrimSpace(strings.Join(parts, "\n"))
	}
	if text == "" || strings.HasPrefix(text, "<bash-stdout>") || strings.HasPrefix(text, "<bash-stderr>") {
		return ""
	}
	if _, body, ok := sessionproto.ParseZetaPeerEnvelope(text); ok {
		text = body
	}
	return transcript.FormatShellPreview(text)
}
