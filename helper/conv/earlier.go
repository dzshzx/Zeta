package conv

import (
	"maps"
	"strconv"

	"github.com/dzshzx/Zeta/helper/locales"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

// 长对话往上翻时载入更早的记录（conv.earlier）。打开对话时只载入最近的一段，客户端翻到顶附近时再要那之前的一页，接到列表前面。
// 读历史（Deps.Store.History）每次从头读整份记录（照剪切记号去掉被剪的部分）再按条数切页；剪切只去掉已载入那段里某条用户消息之后的内容，
// 新内容只接在后面，所以还没载入的那段不会变；Codex 做完的步骤会放回开始的地方，那段可能多出几条，读历史时按 earlierAnchor 现在的位置认。要页时报上 earlierAnchor 给它核对，对不上（比如在终端里剪到了更早的地方）它就不给（stale），
// 客户端只能重新打开对话。

var (
	errNoEarlier    = locales.Err("errNoEarlier")
	errEarlierBusy  = locales.Err("errEarlierBusy")
	errEarlierStale = codedError{sessionproto.CodeHistoryChanged, locales.Err("errEarlierStale")}
)

// codedError 是带代号的出错：应答里另带 code（见 core.Client.Reply），客户端按代号认，不按原文；err 是给人看的那句。
type codedError struct {
	code string
	err  *locales.Error
}

func (e codedError) Error() string { return e.err.Error() }
func (e codedError) Code() string  { return e.code }
func (e codedError) Unwrap() error { return e.err }

// loadEarlier 开始载入更早的一页（rest 时一次载完剩下的全部，对话内查找用），返回的 channel 在接上（或没接上）后给出结果。
// 同一时间只有一个请求在读，所以读出来的正是现在没载入的那段。在对话的 goroutine 上调用。
func (c *Conversation) loadEarlier(rest bool) (<-chan error, error) {
	switch {
	case c.earlier == 0:
		return nil, errNoEarlier
	case c.earlierLoading || c.loadingHistory:
		return nil, errEarlierBusy
	}
	c.earlierLoading = true
	c.changed()
	file, skipped, anchor := c.earlierFile, c.earlier, c.earlierAnchor
	req := HistoryRequest{File: file, Cwd: c.cwd, Paging: true, End: skipped, Anchor: anchor, Rest: rest}
	done := make(chan error, 1)
	go func() {
		res, err := c.deps.Store.History(req)
		c.do(func() {
			done <- c.applyEarlier(res, err, file, skipped, anchor)
		})
	}()
	return done, nil
}

// applyEarlier 把读出来的一页接到列表最前面。各页的条目编号按页的位置错开（每页的位置都不同）。
// file、skipped、anchor 是要页时没载入的那段；读的期间列表整个换过（解开时重读了历史，见 reloadHistory）、对不上了就不接，
// 客户端照新推的 earlier 再要。
func (c *Conversation) applyEarlier(res HistoryResult, err error, file string, skipped int, anchor string) error {
	c.earlierLoading = false
	defer c.changed()
	if file != c.earlierFile || skipped != c.earlier || anchor != c.earlierAnchor {
		return nil
	}
	if err != nil {
		return locales.Err("errEarlierReadFailed", "detail", err.Error())
	}
	if res.Stale {
		return errEarlierStale
	}
	read := readHistoryWithLedger(res, file, c.session, "p"+strconv.Itoa(skipped)+"-", false, c.deps.Store.PeerLedger)
	stamps := applyHistoryAnswerImages(read.reducer.Items, c.cwd, c.deps.Store.Home, res.FileVersions)
	if c.answerImages == nil {
		c.answerImages = stamps
	} else {
		maps.Copy(c.answerImages, stamps)
	}
	c.mergeHistoryConversationLinks(read.reducer.Items, res.SessionExists)
	// 先按旧状态结算一次惰性失效，避免已被 rewind/reload/权威工具淘汰的 livePlan 在重锚后复活。
	_ = c.todos()
	c.r.Items = append(read.reducer.Items, c.r.Items...)
	if c.fork != nil {
		c.fork.baseItems += len(read.reducer.Items)
	}
	c.earlier, c.earlierAnchor = res.Skipped, res.Anchor
	c.epochGen++
	c.todoSeed = res.TodoSeed
	c.reanchorLivePlanAfterEarlier()
	if !res.UsageAlreadyCounted {
		c.usage.PrependHistory(read.usage())
		c.usage.SetIncomplete(res.Skipped > 0)
	}
	return nil
}
