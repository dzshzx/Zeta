package conv

import (
	"cmp"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/dzshzx/Zeta/helper/locales"
	"github.com/dzshzx/Zeta/helper/transcript"
)

// noticeDetailMaxBytes 是 conv.notice_detail 懒加载压缩摘要 Markdown 的字节硬上限（64 KiB）。
const noticeDetailMaxBytes = 64 << 10

var errNoNoticeDetail = locales.Err("errNoNoticeDetail")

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
		clipped, trunc := clipNoticeSummary(summary, noticeDetailMaxBytes)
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

func compactionFromRaw(raw json.RawMessage, coveredTurns int, anchor string) *transcript.Compaction {
	var ev struct {
		UUID            string `json:"uuid"`
		CompactMetadata *struct {
			Trigger    string `json:"trigger"`
			PreTokens  *int64 `json:"pre_tokens"`
			PostTokens *int64 `json:"post_tokens"`
		} `json:"compact_metadata"`
	}
	_ = json.Unmarshal(raw, &ev)
	comp := &transcript.Compaction{
		CoveredTurns: coveredTurns,
		Anchor:       cmp.Or(anchor, ev.UUID),
	}
	if ev.CompactMetadata != nil {
		comp.Trigger = ev.CompactMetadata.Trigger
		comp.PreTokens = copyInt64Ptr(ev.CompactMetadata.PreTokens)
		comp.PostTokens = copyInt64Ptr(ev.CompactMetadata.PostTokens)
		comp.PostTokensExcludesSystem = ev.CompactMetadata.PostTokens != nil
	}
	return comp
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

func clipNoticeSummary(s string, maxBytes int) (string, bool) {
	if maxBytes <= 0 || len(s) <= maxBytes {
		return s, false
	}
	cut := maxBytes
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	res := s[:cut]
	if !utf8.ValidString(res) {
		res = strings.ToValidUTF8(res, "\uFFFD")
	}
	return res, true
}
