package chat

import (
	"maps"
	"slices"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/hub/chat/items"
)

// SyncCursor 记录客户端侧已持有的 conv.items 权威版本游标。
type SyncCursor struct {
	Epoch      string
	Count      int
	Digest     string
	PrevDigest string
	Earlier    int
}

// Snapshot 是供跨会话切回立即预渲染（SWR）与后续条件校验复用的不可变会话快照。
type Snapshot struct {
	State  State
	Items  []items.Item
	Cursor SyncCursor
}

func clonePtr[T any](p *T) *T {
	if p == nil {
		return nil
	}
	cp := *p
	return &cp
}

func sanitizeSeedState(s State) State {
	return State{
		Session:       s.Session,
		Title:         s.Title,
		Preview:       s.Preview,
		Cwd:           s.Cwd,
		Harness:       s.Harness,
		Earlier:       s.Earlier,
		Todos:         slices.Clone(s.Todos),
		Usage:         s.Usage,
		Model:         clonePtr(s.Model),
		ReportedModel: s.ReportedModel,
		Effort:        clonePtr(s.Effort),
		Mode:          s.Mode,
		AllowAll:      clonePtr(s.AllowAll),
		Ultracode:     clonePtr(s.Ultracode),
		Speed:         clonePtr(s.Speed),
		Agent:         clonePtr(s.Agent),
		ExtraDirs:     slices.Clone(s.ExtraDirs),
		Sandbox:       s.Sandbox,
		Artifacts:     slices.Clone(s.Artifacts),
		Commands:      slices.Clone(s.Commands),
		Models:        slices.Clone(s.Models),
		CanRewind:     s.CanRewind,
		Key:           s.Key,
	}
}

func cloneItems(src []items.Item) []items.Item {
	if len(src) == 0 {
		return nil
	}
	out := make([]items.Item, len(src))
	for i, it := range src {
		it.Images = slices.Clone(it.Images)
		it.Files = slices.Clone(it.Files)
		it.Args = maps.Clone(it.Args)
		it.ConversationLinks = slices.Clone(it.ConversationLinks)
		if it.AnswerImages != nil {
			ai := *it.AnswerImages
			if len(ai.Groups) > 0 {
				groups := make([][]items.Image, len(ai.Groups))
				for gi, g := range ai.Groups {
					groups[gi] = slices.Clone(g)
				}
				ai.Groups = groups
			}
			it.AnswerImages = &ai
		}
		if len(it.Steps) > 0 {
			steps := make([]items.Step, len(it.Steps))
			for j, st := range it.Steps {
				st.Seconds = clonePtr(st.Seconds)
				st.Input = maps.Clone(st.Input)
				st.Images = slices.Clone(st.Images)
				if st.Diff != nil {
					df := *st.Diff
					if len(df.Hunks) > 0 {
						hunks := make([]items.Hunk, len(df.Hunks))
						for hi, hk := range df.Hunks {
							hk.Lines = slices.Clone(hk.Lines)
							hunks[hi] = hk
						}
						df.Hunks = hunks
					}
					st.Diff = &df
				}
				steps[j] = st
			}
			it.Steps = steps
		}
		out[i] = it
	}
	return out
}

// Snapshot 返回可供跨对话切换 SWR 缓存使用的不可变快照；未曾成功打开、仍在载入历史、条目为空或游标未就绪时返回 false。
func (c *Conversation) Snapshot() (Snapshot, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.opened || c.state.LoadingHistory || len(c.items) == 0 || c.syncCursor.Epoch == "" || c.syncCursor.Count != len(c.items) {
		return Snapshot{}, false
	}
	it := cloneItems(c.items)
	cur := c.syncCursor
	cur.Earlier = c.state.Earlier
	cur.Count = len(it)
	return Snapshot{
		State:  sanitizeSeedState(c.state),
		Items:  it,
		Cursor: cur,
	}, true
}

// Seeded 报告该对话是否带着跨切换 SWR 预填快照创建。
func (c *Conversation) Seeded() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.seeded
}

// Opened 报告该对话是否至少完成过一次 conv.open（或收到并建立过核心同步状态）。
func (c *Conversation) Opened() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.opened
}

// SyncCursor 返回当前记录的核心条目同步游标副本。
func (c *Conversation) SyncCursor() SyncCursor {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.syncCursor
}

func (c *Conversation) syncHintLocked() *coreapi.SyncHint {
	if c.syncCursor.Epoch == "" || c.syncCursor.Count != len(c.items) {
		return nil
	}
	return &coreapi.SyncHint{
		Epoch:      c.syncCursor.Epoch,
		Count:      c.syncCursor.Count,
		Digest:     c.syncCursor.Digest,
		PrevDigest: c.syncCursor.PrevDigest,
		Earlier:    c.syncCursor.Earlier,
	}
}
