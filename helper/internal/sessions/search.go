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

	"github.com/dzshzx/Zeta/helper/claudestore"
	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/dzshzx/Zeta/helper/internal/harness"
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
	Path      string
	Size      int64
	MtimeNano int64
	MtimeSec  float64
	StatOK    bool
}

func (c *SummaryCache) get(f SessionFileMeta, dbRows map[string]map[string]string) (harness.Summary, bool) {
	if !f.StatOK {
		return harness.Summary{}, false
	}
	size, mtime := f.Size, f.MtimeNano
	stamp := harness.RecordMetaStamp(f.Path, dbRows)
	if c != nil {
		c.mu.RLock()
		e, ok := c.entries[f.Path]
		c.mu.RUnlock()
		if ok && e.size == size && e.mtime == mtime && e.metaStamp == stamp {
			return e.s, e.ok
		}
	}
	s, ok, err := harness.Summarize(f.Path)
	if err != nil {
		return harness.Summary{}, false
	}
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
	if sum.FullReply || sum.Replied > 0 || !f.StatOK {
		return sum
	}
	size, mtime := f.Size, f.MtimeNano
	if c != nil {
		c.mu.RLock()
		e, ok := c.entries[f.Path]
		c.mu.RUnlock()
		if ok && e.size == size && e.mtime == mtime && e.hasReply {
			return e.s
		}
	}
	full, ok, err := harness.SummarizeAfter(f.Path, claudestore.ReplyMark{})
	if err != nil || !ok {
		return sum
	}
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
	items := make([]SessionFileMeta, len(paths))
	for i, p := range paths {
		item := SessionFileMeta{Path: p}
		if fi, err := os.Stat(p); err == nil {
			item.Size = fi.Size()
			item.MtimeNano = fi.ModTime().UnixNano()
			item.MtimeSec = fsutil.MtimeOf(fi)
			item.StatOK = true
		}
		items[i] = item
	}
	sort.SliceStable(items, func(i, j int) bool { return items[i].MtimeSec > items[j].MtimeSec })
	return items
}

func DeduplicateSessionFiles(items []SessionFileMeta) []SessionFileMeta {
	seen := make(map[string]bool, len(items))
	out := make([]SessionFileMeta, 0, len(items))
	for _, item := range items {
		id := harness.SessionIDOfPath(item.Path)
		if id != "" {
			if seen[id] {
				continue
			}
			seen[id] = true
		}
		out = append(out, item)
	}
	return out
}

func matchSummary(sum harness.Summary, needle string) (role, snip string, ok bool) {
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

func searchOlderSessions(ctx context.Context, e *harness.Env, cache *SummaryCache, older, allFiles []SessionFileMeta, needle string, scanned *int, matched *int, found func(SearchMatch)) bool {
	dbRows := map[string]map[string]string{}
	var marks SessionMarks
	hasMarks := false
	complete := true
	for _, f := range older {
		if ctx.Err() != nil || *matched >= e.SearchLimit {
			complete = false
			break
		}
		*scanned++
		sum, ok := cache.get(f, dbRows)
		if !ok {
			continue
		}
		role, snip, matchedSummary := matchSummary(sum, needle)
		if !matchedSummary {
			continue
		}
		sum = cache.ensureReply(f, sum)
		if !hasMarks {
			marks = ReadSessionMarks(e)
			hasMarks = true
		}
		*matched++
		found(SearchMatch{
			ID:      cmp.Or(sum.ID, harness.SessionIDOfPath(f.Path)),
			Role:    role,
			Snippet: snip,
			Item:    SummaryItem(sum, marks),
		})
	}
	cache.pruneMissing(allFiles)
	return complete
}

// SearchSessions 在当前侧栏会话正文与更早会话概要中搜索关键词。
func SearchSessions(parent context.Context, e *harness.Env, cache *SummaryCache, query, lang string, found func(SearchMatch)) (SearchDone, error) {
	needle := strings.ToLower(strings.TrimSpace(query))
	if needle == "" {
		return SearchDone{}, errors.New("empty query")
	}
	ctx, cancel := context.WithTimeout(parent, e.SearchTime)
	defer cancel()
	sorted := SortedSessionFiles(e.SessionFiles())
	paths := make([]string, len(sorted))
	for i, f := range sorted {
		paths[i] = f.Path
	}
	listed := map[string]bool{}
	for _, p := range ListedFrom(e, paths, PinnedSessions(e)) {
		listed[harness.SessionIDOfPath(p)] = true
	}
	files := DeduplicateSessionFiles(sorted)
	var top, older []SessionFileMeta
	for _, f := range files {
		if listed[harness.SessionIDOfPath(f.Path)] {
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
		searchOlderSessions(ctx, e, cache, older, files, needle, &earlier.Scanned, &earlier.Matched, func(m SearchMatch) { pending = append(pending, m) })
	})
	searchRecent(recent, e, top, needle, lang, &done, found)
	if stop() {
		if !searchOlderSessions(ctx, e, cache, older, files, needle, &done.Scanned, &done.Matched, found) {
			done.Complete = false
		}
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
		if role, snip, ok := harness.OpenRecord(f.Path).Search(q); ok {
			done.Matched++
			found(SearchMatch{ID: harness.SessionIDOfPath(f.Path), Role: role, Snippet: snip})
		}
	}
	if topCtx.Err() != nil {
		done.Complete = false
	}
}
