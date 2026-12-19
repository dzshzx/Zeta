package hub

import (
	"bytes"
	"context"
	"encoding/json"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

const searchDelay = 300 * time.Millisecond

// SearchProgress 是对话内容搜到哪了。
type SearchProgress int

const (
	// SearchIdle：没在搜（关键词是空的）。
	SearchIdle SearchProgress = iota
	// SearchRunning：还在搜。
	SearchRunning
	// SearchDone：各台都搜完了。
	SearchDone
	// SearchPartial：有一台结果太多只列了一部分，或没搜成。
	SearchPartial
	// SearchFailed：都没搜成，只比对了标题。
	SearchFailed
)

type search struct {
	query    string
	listed   []string // 本次全文检索覆盖的设备，切换范围时重新查同一个词。
	hits     map[string]string
	extra    map[string]hostlink.Session
	progress SearchProgress
	cancel   context.CancelFunc
}

// Query 是侧栏搜索框里的字（去掉两头空白之前的）。
func (h *Hub) Query() string { return h.search.query }

// Searching：侧栏在搜（关键词不是空的），列表换成搜索结果。
func (h *Hub) Searching() bool { return h.needle() != "" }

func (h *Hub) needle() string { return strings.TrimSpace(h.search.query) }

// SearchProgress 是对话内容搜到哪了。
func (h *Hub) SearchProgress() SearchProgress { return h.search.progress }

// SetQuery 换搜索框里的字：关键词变了就停掉上一次，等 SearchDelay 没再变再去各台搜对话内容。
func (h *Hub) SetQuery(q string) {
	before := h.needle()
	h.search.query = q
	needle := h.needle()
	if needle == before {
		return
	}
	h.startSearch(h.Listed())
}

func (h *Hub) startSearch(listed []string) {
	if h.search.cancel != nil {
		h.search.cancel()
	}
	needle := h.needle()
	h.search = search{query: h.search.query, listed: listed, hits: map[string]string{}, extra: map[string]hostlink.Session{}}
	h.revs.Sessions++
	h.revs.Side++
	if needle == "" {
		h.search.progress = SearchIdle
		return
	}
	h.search.progress = SearchRunning
	ctx, cancel := context.WithCancel(context.Background())
	h.search.cancel = cancel
	conns := map[string]*chatConn{}
	for _, id := range listed {
		conns[id] = h.chatConn(id)
	}
	delay := h.SearchDelay
	h.run(func() { h.searchHosts(ctx, conns, needle, delay) })
}

const searchTimeout = 30 * time.Second

func (h *Hub) searchHosts(ctx context.Context, conns map[string]*chatConn, needle string, delay time.Duration) {
	select {
	case <-ctx.Done():
		return
	case <-time.After(delay):
	}
	posts := make(chan func())
	done := make(chan struct{})
	results := make(chan searchOutcome, len(conns))
	var wg sync.WaitGroup
	for id, conn := range conns {
		wg.Add(1)
		go func() {
			defer wg.Done()
			complete, err := conn.search(ctx, needle, func(session, snippet string, item *hostlink.Session) {
				key := Key(hostlink.Session{Backend: id, ID: session})
				select {
				case posts <- func() {
					if ctx.Err() == nil {
						h.search.hits[key] = snippet
						if item != nil {
							s := *item
							s.Backend = id
							s.Harness = sessionproto.NormalizeHarness(s.Harness)
							h.search.extra[key] = s
						}
						h.revs.Sessions++
					}
				}:
				case <-done:
				case <-ctx.Done():
				}
			})
			if _, replied := hostlink.ReplyCode(err); err != nil && !replied && ctx.Err() == nil {
				posts <- func() { h.dropDeadConn(id, conn) }
			}
			results <- searchOutcome{complete, err == nil}
		}()
	}
	go func() {
		wg.Wait()
		close(done)
	}()
	h.drainSearchPosts(posts, done)
	close(results)
	var outcomes []searchOutcome
	for o := range results {
		outcomes = append(outcomes, o)
	}
	progress := combined(outcomes)
	h.post(func() {
		if ctx.Err() == nil {
			h.search.progress = progress
			h.revs.Side++
		}
	})
}

func (h *Hub) drainSearchPosts(posts <-chan func(), done <-chan struct{}) {
	for {
		select {
		case f := <-posts:
			h.post(f)
		case <-done:
			return
		}
	}
}

type searchOutcome struct{ complete, ok bool }

func (c *chatConn) received(line []byte) {
	if bytes.Contains(line, []byte(`"quota.snapshot"`)) {
		var q struct {
			Type string `json:"type"`
			coreapi.QuotaState
		}
		if json.Unmarshal(line, &q) == nil && q.Type == "quota.snapshot" {
			if c.onQuota != nil {
				c.onQuota(q.QuotaState)
			}
			return
		}
	}
	if bytes.Contains(line, []byte(`"`+coreapi.LoginSavedPush+`"`)) {
		var l struct {
			Type string `json:"type"`
			coreapi.LoginSaved
		}
		if json.Unmarshal(line, &l) == nil && l.Type == coreapi.LoginSavedPush {
			if c.onLoginSaved != nil {
				c.onLoginSaved(l.LoginSaved)
			}
			return
		}
	}
	if bytes.Contains(line, []byte(`"phone.`)) {
		var ph struct {
			Type string `json:"type"`
		}
		if json.Unmarshal(line, &ph) == nil && isHostPhonePush(ph.Type) {
			if c.onPhonePush != nil {
				c.onPhonePush(ph.Type, line)
			}
			return
		}
	}
	var m struct {
		Type    string            `json:"type"`
		Search  int64             `json:"search"`
		ID      string            `json:"id"`
		Snippet string            `json:"snippet"`
		Item    *hostlink.Session `json:"item"`
	}
	if !bytes.Contains(line, []byte(`"sessions.match"`)) || json.Unmarshal(line, &m) != nil || m.Type != "sessions.match" {
		c.client.Handle(line)
		return
	}
	c.searchMu.Lock()
	hit := c.searchHit
	if m.Search != c.searchName {
		hit = nil
	}
	c.searchMu.Unlock()
	if hit != nil && m.ID != "" {
		hit(m.ID, m.Snippet, m.Item)
	}
}

func (c *chatConn) search(ctx context.Context, needle string, hit func(session, snippet string, item *hostlink.Session)) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, searchTimeout)
	defer cancel()
	c.searchMu.Lock()
	c.searchName++
	name := c.searchName
	c.searchHit = hit
	c.searchMu.Unlock()
	r, err := coreapi.New(c.link).SearchSessions(ctx, needle, name)
	c.searchMu.Lock()
	if c.searchName == name {
		c.searchHit = nil
	}
	c.searchMu.Unlock()
	return r.Complete, err
}

func combined(outcomes []searchOutcome) SearchProgress {
	if !slices.ContainsFunc(outcomes, func(o searchOutcome) bool { return o.ok }) {
		return SearchFailed
	}
	if slices.ContainsFunc(outcomes, func(o searchOutcome) bool { return !o.ok || !o.complete }) {
		return SearchPartial
	}
	return SearchDone
}

// Results 是搜索结果：列着的会话（连同 current，见 Groups）里内容找到的，标题或首句里有关键词的，以及最新 listLimit 个之外搜到的旧会话，
// 照所选的排序（Ordered 排序，置顶的不提前）；归档的也算。不在搜时是空。
func (h *Hub) Results(current hostlink.Session, now time.Time) []hostlink.Session {
	needle := strings.ToLower(h.needle())
	if needle == "" {
		return nil
	}
	listed := h.Listed()
	seen := map[string]bool{}
	var out []hostlink.Session
	for _, s := range h.Ordered(now, current) {
		key := Key(s)
		seen[key] = true
		_, hit := h.search.hits[key]
		if hit || strings.Contains(strings.ToLower(s.Title), needle) || strings.Contains(strings.ToLower(s.Preview), needle) {
			out = append(out, s)
		}
	}
	added := false
	for key, s := range h.search.extra {
		if seen[key] || !slices.Contains(listed, s.Backend) {
			continue
		}
		out = append(out, s)
		added = true
	}
	if added {
		slices.SortFunc(out, compareRank)
	}
	return out
}

// Snippet 是会话 s 的对话内容里命中处的片段；内容里没找到时是空。
func (h *Hub) Snippet(s hostlink.Session) string { return h.search.hits[Key(s)] }
