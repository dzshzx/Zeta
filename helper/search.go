package main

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

	"github.com/dzshzx/Zeta/helper/agystore"
	"github.com/dzshzx/Zeta/helper/locales"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

// searchTime、searchLimit 是一次搜索最多找多久、最多几个命中（env 里同名两项的取值）。
const (
	searchTime  = 10 * time.Second
	searchLimit = 80
)

// searchCheckEvery：一份记录里每读这么多行看一次搜索是不是该停了。
const searchCheckEvery = 256

// spokenText 是一条记录里用户或 Claude 亲口说的话和说话的角色；工具调用、工具结果、系统注入的内容的文字是空串。
func spokenText(o obj, lang string) (role, text string) {
	if truthy(o["isSidechain"]) || truthy(o["isMeta"]) {
		return "", ""
	}
	content := asObj(o["message"])["content"]
	switch o["type"] {
	case "attachment":
		attachment := asObj(o["attachment"])
		if attachment["type"] != "queued_command" || !truthy(attachment["prompt"]) {
			return "", ""
		}
		if name, body, ok := peerMessage(attachment); ok {
			return "user", locales.M("searchPeerMessage", "name", name, "body", body).In(lang) // 片段里也认得出是别的会话发来的
		}
		return "user", userText(attachment["prompt"])
	case "user":
		if truthy(o["isCompactSummary"]) || hasToolResult(content) {
			return "", ""
		}
		return "user", userText(content)
	case "assistant":
		list, ok := content.([]any)
		if !ok {
			return "", ""
		}
		var parts []string
		for _, b := range list {
			if m, ok := b.(obj); ok && m["type"] == "text" {
				parts = append(parts, asString(m["text"]))
			}
		}
		return "assistant", strings.TrimSpace(strings.Join(parts, "\n"))
	}
	return "", ""
}

// snippet 是命中处的摘要：前面留一点、后面多留些，折成一行，侧栏里两行放得下。at、length 按字符数。
func snippet(text string, at, length int) string {
	r := []rune(text)
	start := max(0, at-20)
	end := min(len(r), at+length+70)
	body := squash(string(r[start:end]))
	if start > 0 {
		body = "…" + body
	}
	if end < len(r) {
		body += "…"
	}
	return body
}

// searcher 在一份份记录里找关键词。
type searcher struct {
	ctx     context.Context // 取消或到了时限就不再往下读
	needle  string          // 小写的关键词
	escaped string          // 关键词在 JSON 字符串里的样子：记录里的字符串是转义过的，按行粗筛时用它比
	lang    string          // 片段里核心自己加的字（来自会话、附件）用这个语言写，是发起搜索的客户端的语言
}

// searchMatch 是一个会话里的第一处命中。超过最新 listLimit 个的旧会话命中时带上列表项 item，供客户端补进侧栏。
type searchMatch struct {
	ID      string `json:"id"`
	Role    string `json:"role"`
	Snippet string `json:"snippet"`
	Item    obj    `json:"item,omitempty"`
}

// searchDone 是一次搜索的汇总：看了几份、一共几份、命中几个；Complete 为假是到了时限、个数，或被取消。
type searchDone struct {
	Scanned  int  `json:"scanned"`
	Total    int  `json:"total"`
	Matched  int  `json:"matched"`
	Complete bool `json:"complete"`
}

type cachedSummary struct {
	size      int64
	mtime     int64
	metaStamp string
	s         summary
	ok        bool
	hasReply  bool
}

// summaryCache 缓存旧会话记录的标题和预览概要，避免连续输入搜索词时重复读大量文件；文件大小、修改时刻或 agy 元数据变了就失效。
type summaryCache struct {
	mu      sync.RWMutex
	entries map[string]cachedSummary
}

func newSummaryCache() *summaryCache {
	return &summaryCache{entries: map[string]cachedSummary{}}
}

type sessionFileMeta struct {
	path      string
	size      int64
	mtimeNano int64
	mtimeSec  float64
	statOK    bool
}

func (c *summaryCache) get(f sessionFileMeta, dbStamps map[string]string) (summary, bool) {
	if !f.statOK {
		return summary{}, false
	}
	size, mtime := f.size, f.mtimeNano
	stamp := agyMetaStamp(f.path, dbStamps)
	if c != nil {
		c.mu.RLock()
		e, ok := c.entries[f.path]
		c.mu.RUnlock()
		if ok && e.size == size && e.mtime == mtime && e.metaStamp == stamp {
			return e.s, e.ok
		}
	}
	s, ok, err := summarize(f.path)
	if err != nil {
		return summary{}, false
	}
	if c != nil {
		c.mu.Lock()
		c.entries[f.path] = cachedSummary{
			size:      size,
			mtime:     mtime,
			metaStamp: stamp,
			s:         s,
			ok:        ok,
			hasReply:  s.harness == sessionproto.HarnessAgy || s.replied > 0,
		}
		c.mu.Unlock()
	}
	return s, ok
}

// ensureReply 在旧会话命中需要下发 item 时补齐准确的最新回答时间 replied（Claude 概要默认只看头尾，长记录会缺）。
func (c *summaryCache) ensureReply(f sessionFileMeta, sum summary) summary {
	if sum.harness == sessionproto.HarnessAgy || sum.replied > 0 || !f.statOK {
		return sum
	}
	size, mtime := f.size, f.mtimeNano
	if c != nil {
		c.mu.RLock()
		e, ok := c.entries[f.path]
		c.mu.RUnlock()
		if ok && e.size == size && e.mtime == mtime && e.hasReply {
			return e.s
		}
	}
	full, ok, err := summarizeAfter(f.path, replyMark{})
	if err != nil || !ok {
		return sum
	}
	if c != nil {
		c.mu.Lock()
		c.entries[f.path] = cachedSummary{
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

func (c *summaryCache) pruneMissing(files []sessionFileMeta) {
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
		keep[f.path] = true
	}
	c.mu.Lock()
	for p := range c.entries {
		if !keep[p] {
			delete(c.entries, p)
		}
	}
	c.mu.Unlock()
}

func deduplicateSessionFiles(paths []string) []sessionFileMeta {
	items := make([]sessionFileMeta, len(paths))
	for i, p := range paths {
		item := sessionFileMeta{path: p}
		if fi, err := os.Stat(p); err == nil {
			item.size = fi.Size()
			item.mtimeNano = fi.ModTime().UnixNano()
			item.mtimeSec = mtimeOf(fi)
			item.statOK = true
		}
		items[i] = item
	}
	sort.SliceStable(items, func(i, j int) bool { return items[i].mtimeSec > items[j].mtimeSec })
	seen := make(map[string]bool, len(items))
	out := make([]sessionFileMeta, 0, len(items))
	for _, item := range items {
		id := sessionIDOfPath(item.path)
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

func matchSummary(sum summary, needle string) (role, snip string, ok bool) {
	if sum.title != "" && strings.Contains(strings.ToLower(sum.title), needle) {
		return "title", "", true
	}
	if sum.preview != "" {
		lower := strings.ToLower(sum.preview)
		if at := strings.Index(lower, needle); at >= 0 {
			return "user", snippet(sum.preview, utf8.RuneCountInString(lower[:at]), runeLen(needle)), true
		}
	}
	return "", "", false
}

func searchOlderSessions(ctx context.Context, e *env, older, allFiles []sessionFileMeta, needle string, scanned *int, matched *int, found func(searchMatch)) bool {
	budget := e.searchTime / 2
	if budget == 0 {
		budget = e.searchTime
	}
	olderCtx, cancel := context.WithTimeout(ctx, budget)
	defer cancel()
	dbStamps := map[string]string{}
	var marks sessionMarks
	hasMarks := false
	complete := true
	for _, f := range older {
		if olderCtx.Err() != nil || *matched >= e.searchLimit {
			complete = false
			break
		}
		*scanned++
		sum, ok := e.summaries.get(f, dbStamps)
		if !ok {
			continue
		}
		role, snip, matchedSummary := matchSummary(sum, needle)
		if !matchedSummary {
			continue
		}
		sum = e.summaries.ensureReply(f, sum)
		if !hasMarks {
			marks = e.sessionMarks()
			hasMarks = true
		}
		*matched++
		found(searchMatch{
			ID:      cmp.Or(sum.id, sessionIDOfPath(f.path)),
			Role:    role,
			Snippet: snip,
			Item:    sum.item(marks),
		})
	}
	e.summaries.pruneMissing(allFiles)
	return complete
}

// searchSessions 先按最新排序并对同会话去重：最新 listLimit 个会话找正文里用户和助手说的话（每个会话取第一处命中；不读概要，避免阻塞管道），
// 之外的旧会话扫标题与首句预览（先用有限时间窗跑旧会话，以免前 listLimit 个里的超大记录饿死旧标题命中，并带上列表项 item）。
// 限时限量（e.searchTime、e.searchLimit），ctx 取消时也停。核心的 sessions.search 用它。
func searchSessions(ctx context.Context, e *env, query, lang string, found func(searchMatch)) (searchDone, error) {
	needle := strings.ToLower(strings.TrimSpace(query))
	if needle == "" {
		return searchDone{}, errors.New("empty query")
	}
	ctx, cancel := context.WithTimeout(ctx, e.searchTime)
	defer cancel()
	quoted := appendQuoted(nil, needle)
	s := searcher{ctx: ctx, needle: needle, escaped: string(quoted[1 : len(quoted)-1]), lang: lang}
	files := deduplicateSessionFiles(e.sessionFiles())
	topCount := min(len(files), listLimit)
	top, older := files[:topCount], files[topCount:]
	done := searchDone{Total: len(files), Complete: true}
	if len(older) > 0 {
		if !searchOlderSessions(ctx, e, older, files, needle, &done.Scanned, &done.Matched, found) {
			done.Complete = false
		}
	}
	for _, f := range top {
		if ctx.Err() != nil || done.Matched >= e.searchLimit {
			done.Complete = false
			break
		}
		done.Scanned++
		if role, snip, ok := s.file(f.path); ok {
			done.Matched++
			found(searchMatch{ID: sessionIDOfPath(f.path), Role: role, Snippet: snip})
		}
	}
	if ctx.Err() != nil {
		// 最后一份读到一半停下的
		done.Complete = false
	}
	return done, nil
}

// file 在一份记录里找第一处命中；搜索该停时不再往下读，当没找到。
func (s searcher) file(path string) (role, snip string, found bool) {
	if _, _, ok := agyDirFromTranscript(path); ok {
		return s.agyFile(path)
	}
	f, err := openFile(path)
	if err != nil {
		return "", "", false
	}
	defer f.Close()
	lr := newLineReader(f)
	n := 0
	for line, ok := lr.next(); ok; line, ok = lr.next() {
		if n++; n%searchCheckEvery == 0 && s.ctx.Err() != nil {
			return "", "", false
		}
		if role, snip, found := s.line(line); found {
			return role, snip, true
		}
	}
	return "", "", false
}

func (s searcher) agyFile(path string) (role, snip string, found bool) {
	role, text, ok := agystore.SearchTranscript(s.ctx, path, s.needle)
	if !ok || text == "" {
		return "", "", false
	}
	lower := strings.ToLower(text)
	at := max(0, strings.Index(lower, s.needle))
	return role, snippet(text, utf8.RuneCountInString(lower[:at]), runeLen(s.needle)), true
}

func (s searcher) line(line []byte) (role, snip string, found bool) {
	switch {
	case has(line, `"type":"user"`):
		if has(line, `"tool_result"`) {
			return "", "", false
		}
	case has(line, `"type":"assistant"`):
		if !has(line, `"type":"text"`) {
			return "", "", false
		}
	case !has(line, `"queued_command"`):
		return "", "", false
	}
	if !strings.Contains(strings.ToLower(decodeString(line)), s.escaped) {
		return "", "", false
	}
	o, ok := parseObject(line)
	if !ok {
		return "", "", false
	}
	role, text := spokenText(o, s.lang)
	if strings.Contains(text, "[Attached ") {
		// 附件行只留文件名，摘要里不出现一长串路径
		lines := strings.Split(text, "\n")
		for i, l := range lines {
			if name, ok := attachedName(l); ok {
				lines[i] = locales.M("searchAttachment", "name", name).In(s.lang)
			}
		}
		text = strings.Join(lines, "\n")
	}
	if text == "" {
		return "", "", false
	}
	// strings.ToLower 逐字符一对一地换，小写后的第几个字符就是原文的第几个字符
	lower := strings.ToLower(text)
	at := strings.Index(lower, s.needle)
	if at < 0 {
		return "", "", false // 只是命中了路径、id 之类的字段
	}
	return role, snippet(text, utf8.RuneCountInString(lower[:at]), runeLen(s.needle)), true
}
