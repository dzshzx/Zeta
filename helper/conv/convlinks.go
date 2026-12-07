package conv

import (
	"maps"

	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/helper/transcript"
)

type convLinkStamp struct {
	text string
}

func convLinkBaseText(it *transcript.Item) (string, bool) {
	if it.Streaming {
		return "", false
	}
	switch it.Kind {
	case transcript.KindAnswer:
		if it.AnswerImages != nil {
			return it.AnswerImages.Text, true
		}
		return it.Text, true
	case transcript.KindThought:
		return it.Text, true
	default:
		return "", false
	}
}

func rewriteLinksWithMap(base string, exists map[string]bool) (string, []sessionproto.ConversationLink) {
	rewritten, links := sessionproto.RewriteConversationLinks(base, func(id string) bool {
		return exists[id]
	})
	if len(links) == 0 || rewritten == base {
		return "", links
	}
	return rewritten, links
}

func statSessionExists(ids []string, sessionFileFn func(string) string) map[string]bool {
	exists := make(map[string]bool, len(ids))
	if sessionFileFn == nil {
		return exists
	}
	for _, id := range ids {
		exists[id] = sessionFileFn(id) != ""
	}
	return exists
}

// applyHistoryConversationLinks 对从会话记录归约出的已定稿回答与思考套用读历史时预采集的会话存在性映射。
// sessionExists 为 nil（未在 I/O 边界预采集）时返回 nil，交由主循环异步核对。
func applyHistoryConversationLinks(items []*transcript.Item, sessionExists map[string]bool) map[*transcript.Item]convLinkStamp {
	if sessionExists == nil {
		return nil
	}
	stamps := make(map[*transcript.Item]convLinkStamp, len(items))
	for _, it := range items {
		base, ok := convLinkBaseText(it)
		if !ok {
			continue
		}
		stamps[it] = convLinkStamp{text: base}
		if rendered, links := rewriteLinksWithMap(base, sessionExists); len(links) > 0 {
			it.SetConversationLinks(rendered, links)
		}
	}
	return stamps
}

func (c *Conversation) mergeHistoryConversationLinks(items []*transcript.Item, sessionExists map[string]bool) {
	if linkStamps := applyHistoryConversationLinks(items, sessionExists); linkStamps != nil {
		if c.convLinks == nil {
			c.convLinks = linkStamps
		} else {
			maps.Copy(c.convLinks, linkStamps)
		}
	}
}

// syncConversationLinks 在每次 flush 时检查新定稿且正文含 conversation:// 链接的回答与思考条目，
// 异步在主机上核对目标会话是否存在，并回写 RenderedText 与 ConversationLinks。
func (c *Conversation) syncConversationLinks() {
	if c.convLinks == nil {
		c.convLinks = map[*transcript.Item]convLinkStamp{}
	}
	if len(c.convLinks) > len(c.r.Items)*2+16 {
		kept := make(map[*transcript.Item]convLinkStamp, len(c.r.Items))
		for _, it := range c.r.Items {
			if st, ok := c.convLinks[it]; ok {
				kept[it] = st
			}
		}
		c.convLinks = kept
	}
	for _, it := range c.r.Items {
		c.syncConvLinkItem(it)
	}
}

func (c *Conversation) syncConvLinkItem(it *transcript.Item) {
	base, ok := convLinkBaseText(it)
	if !ok {
		return
	}
	if st, seen := c.convLinks[it]; seen && st.text == base {
		return
	}
	c.convLinks[it] = convLinkStamp{text: base}
	ids := sessionproto.ExtractConversationLinkIDs(base)
	if len(ids) == 0 {
		it.SetConversationLinks("", nil)
		return
	}
	if c.deps.Store.SessionFile == nil {
		rendered, links := rewriteLinksWithMap(base, nil)
		it.SetConversationLinks(rendered, links)
		return
	}
	c.statConversationLinksAsync(it, base, ids)
}

func (c *Conversation) statConversationLinksAsync(it *transcript.Item, origBase string, ids []string) {
	sessionFileFn := c.deps.Store.sessionFile
	c.bg.Add(1)
	go func() {
		defer c.bg.Done()
		exists := statSessionExists(ids, sessionFileFn)
		c.do(func() {
			curBase, ok := convLinkBaseText(it)
			if !ok || curBase != origBase {
				return
			}
			rendered, links := rewriteLinksWithMap(curBase, exists)
			if it.SetConversationLinks(rendered, links) {
				c.changed()
			}
		})
	}()
}
