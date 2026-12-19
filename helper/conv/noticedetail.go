package conv

import (
	"cmp"
	"errors"
	"slices"
	"strings"

	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/dzshzx/Zeta/helper/locales"
	"github.com/dzshzx/Zeta/helper/transcript"
	"github.com/dzshzx/Zeta/helper/usage"
)

// noticeDetailMaxBytes 是 conv.notice_detail 懒加载压缩摘要 Markdown 的字节硬上限（64 KiB）。
const noticeDetailMaxBytes = 64 << 10

// ErrNoNoticeDetail 是 conv.notice_detail 未找到对应压缩摘要条目时的错误码。
const ErrNoNoticeDetail = "errNoNoticeDetail"

var errNoNoticeDetail = locales.Err(ErrNoNoticeDetail)

type noticeDetailReply struct {
	Summary                  string `json:"summary,omitempty"`
	Available                bool   `json:"available"`
	Truncated                bool   `json:"truncated,omitempty"`
	Trigger                  string `json:"trigger,omitempty"`
	PreTokens                *int64 `json:"pre_tokens,omitempty"`
	PostTokens               *int64 `json:"post_tokens,omitempty"`
	PostTokensExcludesSystem bool   `json:"post_tokens_excludes_system,omitempty"`
	CoveredTurns             int    `json:"covered_turns,omitempty"`
}

type noticeDetailLookup struct {
	comp        transcript.Compaction
	session     string
	sessionFile string
}

// noticeDetail 答 conv.notice_detail：按对话 key 与 notice_id 懒加载上下文压缩摘要 Markdown（<=64 KiB）与统计元信息。
// 历史压缩记录若缺失锚点或无明文摘要，平滑降级返回 available=false 与已有统计元信息，绝不跨边界串台或修改上下文用量圆环。
func (m *Manager) noticeDetail(client int, r request) (any, error) {
	m.mu.Lock()
	c := m.byKeyLocked(r.Key)
	m.mu.Unlock()
	if c == nil {
		return nil, errGone
	}
	if strings.TrimSpace(r.NoticeID) == "" {
		return nil, errors.New("missing notice_id")
	}
	v, err := c.Call(func() (any, error) {
		return c.noticeDetailLookup(r.NoticeID)
	})
	if err != nil {
		return nil, err
	}
	info := v.(noticeDetailLookup)
	reply := noticeDetailReply{
		Trigger:                  info.comp.Trigger,
		PreTokens:                copyInt64Ptr(info.comp.PreTokens),
		PostTokens:               copyInt64Ptr(info.comp.PostTokens),
		PostTokensExcludesSystem: info.comp.PostTokensExcludesSystem,
		CoveredTurns:             info.comp.CoveredTurns,
	}
	if summary := strings.TrimSpace(info.comp.Summary); summary != "" {
		clipped, trunc := fsutil.ClipBytesUTF8(summary, noticeDetailMaxBytes)
		reply.Summary = clipped
		reply.Available = true
		reply.Truncated = trunc
		return reply, nil
	}
	if (info.comp.Anchor != "" || info.comp.SummaryAnchor != "") && c.deps.Store.CompactionSummary != nil {
		file := cmp.Or(info.sessionFile, c.deps.Store.sessionFile(info.session))
		if file != "" {
			if summary, ok, trunc, rerr := c.deps.Store.CompactionSummary(file, info.comp.Anchor, info.comp.SummaryAnchor, noticeDetailMaxBytes); rerr == nil && ok {
				reply.Summary = summary
				reply.Available = true
				reply.Truncated = trunc
			}
		}
	}
	return reply, nil
}

func (c *Conversation) noticeDetailLookup(noticeID string) (noticeDetailLookup, error) {
	for _, it := range slices.Backward(c.r.Items) {
		if it.Kind == transcript.KindNotice && it.ID == noticeID && it.Compaction != nil && !it.Error {
			return noticeDetailLookup{
				comp:        *it.Compaction,
				session:     c.session,
				sessionFile: cmp.Or(c.file, c.earlierFile),
			}, nil
		}
	}
	return noticeDetailLookup{}, errNoNoticeDetail
}

func compactionFromMeta(meta usage.CompactMetadata, coveredTurns int, anchor string) *transcript.Compaction {
	return &transcript.Compaction{
		Trigger:                  meta.Trigger,
		PreTokens:                copyInt64Ptr(meta.PreTokens),
		PostTokens:               copyInt64Ptr(meta.PostTokens),
		PostTokensExcludesSystem: meta.PostTokens != nil,
		CoveredTurns:             coveredTurns,
		Anchor:                   anchor,
	}
}

func (c *Conversation) turnsSinceLastCompaction() int {
	n := 0
	for i := len(c.r.Items) - 1; i >= 0; i-- {
		it := c.r.Items[i]
		if it.Kind == transcript.KindNotice && it.Compaction != nil {
			break
		}
		if it.Kind == transcript.KindUser {
			n++
		}
	}
	return n
}

func copyInt64Ptr(p *int64) *int64 {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}
