package hub

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/dzshzx/Zeta/helper/prompt"
	"github.com/dzshzx/Zeta/helper/transcript"
	"github.com/dzshzx/Zeta/hub/chat"
	"github.com/dzshzx/Zeta/hub/chat/items"
)

const toolDetailTimeout = 15 * time.Second

// ToolDetailResult 是 conv.tool_detail 返回的结构化展开详情（文本与按需取回的完整 Diff）。
type ToolDetailResult struct {
	Text string `json:"text"`
	// Head 是 Text 里排在结果前面的那段（命令、参数），没接结果时为空。
	Head string `json:"head,omitempty"`
	// Result 是纯工具输出正文，不与 Head 混拼。
	Result           string                  `json:"result,omitempty"`
	FileActivityView *items.FileActivityView `json:"file_activity_view,omitempty"`
	Diff             *items.Diff             `json:"diff,omitempty"`
	Truncated        bool                    `json:"truncated,omitempty"`
	TotalLines       int                     `json:"total_lines,omitempty"`
	TotalBytes       int                     `json:"total_bytes,omitempty"`
	Degraded         bool                    `json:"degraded,omitempty"`
}

// NoticeDetailResult 是 conv.notice_detail 返回的压缩摘要 Markdown 与统计元信息。
type NoticeDetailResult struct {
	Summary                  string `json:"summary,omitempty"`
	Available                bool   `json:"available"`
	Truncated                bool   `json:"truncated,omitempty"`
	Trigger                  string `json:"trigger,omitempty"`
	PreTokens                *int64 `json:"pre_tokens,omitempty"`
	PostTokens               *int64 `json:"post_tokens,omitempty"`
	PostTokensExcludesSystem bool   `json:"post_tokens_excludes_system,omitempty"`
	CoveredTurns             int    `json:"covered_turns,omitempty"`
}

// ToolDetailCaller 是按需从设备核心拉取工具详情（conv.tool_detail）的调用函数。
// 须在 Hub 主线程构造（绑定 bulkCall 连接与 conv），之后可在后台 goroutine 并发安全调用。
type ToolDetailCaller func(ctx context.Context, stepID, subagentID, promptID, lang string) (ToolDetailResult, error)

// ToolDetailFullCaller 支持显式传入 full=true 触发 256 KiB / 2000 行原始 JSONL 回读。
type ToolDetailFullCaller func(ctx context.Context, stepID, subagentID, promptID, lang string, full bool) (ToolDetailResult, error)

// NoticeDetailCaller 是按需从设备核心拉取压缩摘要详情（conv.notice_detail）的调用函数。
type NoticeDetailCaller func(ctx context.Context, noticeID, lang string) (NoticeDetailResult, error)

// ToolDetailCaller 返回对会话 conv 调用 conv.tool_detail(full=false) 的线程安全函数；conv 为空时返回 nil。
func (h *Hub) ToolDetailCaller(backend string, conv *chat.Conversation) ToolDetailCaller {
	fullCaller := h.ToolDetailFullCaller(backend, conv)
	if fullCaller == nil {
		return nil
	}
	return func(ctx context.Context, stepID, subagentID, promptID, lang string) (ToolDetailResult, error) {
		return fullCaller(ctx, stepID, subagentID, promptID, lang, false)
	}
}

// ToolDetailFullCaller 返回支持 full 参数的 conv.tool_detail 线程安全调用函数；conv 为空时返回 nil。
// 尚未拿到核心标识时用已收到的完整参数计算详情。
func (h *Hub) ToolDetailFullCaller(backend string, conv *chat.Conversation) ToolDetailFullCaller {
	if conv == nil {
		return nil
	}
	core := h.bulkCall(backend)
	return func(ctx context.Context, stepID, subagentID, promptID, lang string, full bool) (ToolDetailResult, error) {
		key := conv.Key()
		if key != "" {
			raw, err := core.ConvToolDetailFull(ctx, key, stepID, subagentID, promptID, lang, full)
			if err != nil {
				return ToolDetailResult{}, err
			}
			var diff *items.Diff
			trimmedDiff := bytes.TrimSpace(raw.Diff)
			if len(trimmedDiff) > 0 && !bytes.Equal(trimmedDiff, []byte("null")) {
				var parsed items.Diff
				if err := json.Unmarshal(trimmedDiff, &parsed); err != nil {
					return ToolDetailResult{}, err
				}
				diff = &parsed
			}
			var view *items.FileActivityView
			trimmedView := bytes.TrimSpace(raw.FileActivityView)
			if len(trimmedView) > 0 && !bytes.Equal(trimmedView, []byte("null")) {
				var parsed items.FileActivityView
				if err := json.Unmarshal(trimmedView, &parsed); err != nil {
					return ToolDetailResult{}, err
				}
				view = &parsed
			}
			return ToolDetailResult{
				Text:             raw.Text,
				Head:             raw.Head,
				Result:           raw.Result,
				FileActivityView: view,
				Diff:             diff,
				Truncated:        raw.Truncated,
				TotalLines:       raw.TotalLines,
				TotalBytes:       raw.TotalBytes,
			}, nil
		}
		if res, ok := fallbackToolDetail(conv, stepID, subagentID, promptID, lang, full); ok {
			return res, nil
		}
		return ToolDetailResult{}, errors.New("conversation not open")
	}
}

// ToolDetailLoader 返回在后台按步骤编号与界面语言拉取工具详情的函数（供桌面端 chatview.Chat.LoadToolDetail 使用）。
func (h *Hub) ToolDetailLoader(backend string, conv *chat.Conversation, subagentID string) func(stepID, locale string) (ToolDetailResult, error) {
	caller := h.ToolDetailCaller(backend, conv)
	if caller == nil {
		return nil
	}
	return func(stepID, locale string) (ToolDetailResult, error) {
		ctx, cancel := context.WithTimeout(context.Background(), toolDetailTimeout)
		defer cancel()
		return caller(ctx, stepID, subagentID, "", locale)
	}
}

// ToolDetailFullLoader 返回支持 full 参数的后台拉取工具详情函数（供桌面端 L3 全量检视使用）。
func (h *Hub) ToolDetailFullLoader(backend string, conv *chat.Conversation, subagentID string) func(stepID, locale string, full bool) (ToolDetailResult, error) {
	caller := h.ToolDetailFullCaller(backend, conv)
	if caller == nil {
		return nil
	}
	return func(stepID, locale string, full bool) (ToolDetailResult, error) {
		ctx, cancel := context.WithTimeout(context.Background(), toolDetailTimeout)
		defer cancel()
		return caller(ctx, stepID, subagentID, "", locale, full)
	}
}

// NoticeDetailCaller 返回对会话 conv 调用 conv.notice_detail 的线程安全函数；conv 为空时返回 nil。
func (h *Hub) NoticeDetailCaller(backend string, conv *chat.Conversation) NoticeDetailCaller {
	if conv == nil {
		return nil
	}
	core := h.bulkCall(backend)
	return func(ctx context.Context, noticeID, lang string) (NoticeDetailResult, error) {
		key := conv.Key()
		if key == "" {
			return NoticeDetailResult{}, errors.New("conversation not open")
		}
		raw, err := core.ConvNoticeDetail(ctx, key, noticeID, lang)
		if err != nil {
			return NoticeDetailResult{}, err
		}
		return NoticeDetailResult{
			Summary:                  raw.Summary,
			Available:                raw.Available,
			Truncated:                raw.Truncated,
			Trigger:                  raw.Trigger,
			PreTokens:                raw.PreTokens,
			PostTokens:               raw.PostTokens,
			PostTokensExcludesSystem: raw.PostTokensExcludesSystem,
			CoveredTurns:             raw.CoveredTurns,
		}, nil
	}
}

// NoticeDetailLoader 返回在后台按提示编号与界面语言拉取压缩摘要详情的函数（供桌面端压缩详情弹窗使用）。
func (h *Hub) NoticeDetailLoader(backend string, conv *chat.Conversation) func(noticeID, locale string) (NoticeDetailResult, error) {
	caller := h.NoticeDetailCaller(backend, conv)
	if caller == nil {
		return nil
	}
	return func(noticeID, locale string) (NoticeDetailResult, error) {
		ctx, cancel := context.WithTimeout(context.Background(), toolDetailTimeout)
		defer cancel()
		return caller(ctx, noticeID, locale)
	}
}

// PromptDetailLoader 返回在后台按请求编号与界面语言拉取确认/计划详情的函数（供桌面端确认卡片使用）。
func (h *Hub) PromptDetailLoader(backend string, conv *chat.Conversation) func(promptID, locale string) (string, error) {
	caller := h.ToolDetailCaller(backend, conv)
	if caller == nil {
		return nil
	}
	return func(promptID, locale string) (string, error) {
		ctx, cancel := context.WithTimeout(context.Background(), toolDetailTimeout)
		defer cancel()
		res, err := caller(ctx, "", "", promptID, locale)
		return res.Text, err
	}
}

func fallbackToolDetail(conv *chat.Conversation, stepID, subagentID, promptID, lang string, full bool) (ToolDetailResult, bool) {
	if promptID != "" {
		text, ok := fallbackPromptDetail(conv, promptID, lang)
		return ToolDetailResult{Text: text, Degraded: ok}, ok
	}
	if stepID == "" {
		return ToolDetailResult{}, false
	}
	list := conv.Items()
	if subagentID != "" {
		sub, ok := conv.Subagent(subagentID)
		if !ok {
			return ToolDetailResult{}, false
		}
		list = sub.Items
	}
	for _, it := range slices.Backward(list) {
		if it.Kind != items.Work {
			continue
		}
		for _, s := range slices.Backward(it.Steps) {
			if s.Kind == items.Tool && s.ID == stepID {
				var text, head, result string
				var view *items.FileActivityView
				if s.HasInput() {
					text = transcript.PresentTool(s.Name, s.Input, lang).StepDetail(s.Name)
				}
				if s.Result != "" && s.ResultCode == "" && s.Status != items.ToolRunning {
					result = s.Result
					if head = text; text != "" {
						text += "\n\n"
					}
					text += s.Result
				}
				if s.FileActivity != nil && s.Status != items.ToolFailed && s.Status != items.ToolRunning && s.ResultCode == "" {
					view = items.ParseFileActivityView(s.FileActivity.Kind, result, s.FileActivity.StartLine, !full)
				}
				var diff *items.Diff
				if s.Diff != nil && !s.Diff.Deferred {
					diff = s.Diff.Clone()
				}
				if text == "" && diff == nil && view == nil {
					return ToolDetailResult{}, false
				}
				return ToolDetailResult{Text: text, Head: head, Result: result, FileActivityView: view, Diff: diff, Degraded: true}, true
			}
		}
	}
	return ToolDetailResult{}, false
}

func fallbackPromptDetail(conv *chat.Conversation, promptID, lang string) (string, bool) {
	for _, p := range conv.State().Prompts {
		if p.Kind == prompt.KindPermission && p.RequestID == promptID {
			if len(p.Input) > 0 {
				return transcript.PresentTool(p.ToolName, p.Input, lang).Detail, true
			}
			break
		}
	}
	return "", false
}
