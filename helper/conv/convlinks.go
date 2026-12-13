package conv

import (
	"maps"

	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/helper/transcript"
)

type convLinkStamp struct {
	text, cwd, home string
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

func (base convLinkStamp) rewrite(exists map[string]bool) (string, []sessionproto.ConversationLink) {
	files := sessionproto.RewriteMarkdownFileLinks(base.text, base.cwd, base.home)
	rewritten, links := sessionproto.RewriteConversationLinks(files, func(id string) bool {
		return exists[id]
	})
	if rewritten == base.text {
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
func (c *Conversation) applyHistoryConversationLinks(items []*transcript.Item, sessionExists map[string]bool) map[*transcript.Item]convLinkStamp {
	if sessionExists == nil {
		return nil
	}
	stamps := make(map[*transcript.Item]convLinkStamp, len(items))
	for _, it := range items {
		base, ok := convLinkBaseText(it)
		if !ok {
			continue
		}
		stamp := convLinkStamp{text: base, cwd: c.cwd, home: c.deps.Store.Home}
		stamps[it] = stamp
		it.SetConversationLinks(stamp.rewrite(sessionExists))
	}
	return stamps
}

func (c *Conversation) mergeHistoryConversationLinks(items []*transcript.Item, sessionExists map[string]bool) {
	if linkStamps := c.applyHistoryConversationLinks(items, sessionExists); linkStamps != nil {
		if c.convLinks == nil {
			c.convLinks = linkStamps
		} else {
			maps.Copy(c.convLinks, linkStamps)
		}
	}
}

// syncConversationLinks 在回答和思考定稿后解析文件链接，异步核对引用的会话是否存在。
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
	stamp := convLinkStamp{text: base, cwd: c.cwd, home: c.deps.Store.Home}
	if st, seen := c.convLinks[it]; seen && st == stamp {
		return
	}
	c.convLinks[it] = stamp
	ids := sessionproto.ExtractConversationLinkIDs(base)
	if len(ids) == 0 || c.deps.Store.SessionFile == nil {
		it.SetConversationLinks(stamp.rewrite(nil))
		return
	}
	c.statConversationLinksAsync(it, stamp, ids)
}

func (c *Conversation) statConversationLinksAsync(it *transcript.Item, stamp convLinkStamp, ids []string) {
	sessionFileFn := c.deps.Store.sessionFile
	c.bg.Add(1)
	go func() {
		defer c.bg.Done()
		exists := statSessionExists(ids, sessionFileFn)
		c.do(func() {
			curBase, ok := convLinkBaseText(it)
			if !ok || curBase != stamp.text || c.convLinks[it] != stamp {
				return
			}
			if it.SetConversationLinks(stamp.rewrite(exists)) {
				c.changed()
			}
		})
	}()
}
