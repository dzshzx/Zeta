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
	Text string      `json:"text"`
	Diff *items.Diff `json:"diff,omitempty"`
}

// ToolDetailCaller 是按需从设备核心拉取工具详情（conv.tool_detail）的调用函数。
// 须在 Hub 主线程构造（绑定 bulkCall 连接与 conv），之后可在后台 goroutine 并发安全调用。
type ToolDetailCaller func(ctx context.Context, stepID, subagentID, promptID, lang string) (ToolDetailResult, error)

// ToolDetailCaller 返回对会话 conv 调用 conv.tool_detail 的线程安全函数；conv 为空时返回 nil。
// 尚未拿到核心标识时用已收到的完整参数计算详情。
func (h *Hub) ToolDetailCaller(backend string, conv *chat.Conversation) ToolDetailCaller {
	if conv == nil {
		return nil
	}
	core := h.bulkCall(backend)
	return func(ctx context.Context, stepID, subagentID, promptID, lang string) (ToolDetailResult, error) {
		key := conv.Key()
		if key != "" {
			raw, err := core.ConvToolDetail(ctx, key, stepID, subagentID, promptID, lang)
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
			return ToolDetailResult{Text: raw.Text, Diff: diff}, nil
		}
		if res, ok := fallbackToolDetail(conv, stepID, subagentID, promptID, lang); ok {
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

func cloneItemDiff(d *items.Diff) *items.Diff {
	if d == nil {
		return nil
	}
	cp := *d
	cp.Hunks = slices.Clone(d.Hunks)
	return &cp
}

func fallbackToolDetail(conv *chat.Conversation, stepID, subagentID, promptID, lang string) (ToolDetailResult, bool) {
	if promptID != "" {
		text, ok := fallbackPromptDetail(conv, promptID, lang)
		return ToolDetailResult{Text: text}, ok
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
				var text string
				if len(s.Input) > 0 {
					text = transcript.PresentToolMap(s.Name, s.Input, lang).StepDetail(s.Name)
				}
				if s.Result != "" && s.ResultCode == "" && s.Status != items.ToolRunning {
					if text != "" {
						text += "\n\n"
					}
					text += s.Result
				}
				var diff *items.Diff
				if s.Diff != nil && !s.Diff.Deferred {
					diff = cloneItemDiff(s.Diff)
				}
				if text == "" && diff == nil {
					return ToolDetailResult{}, false
				}
				return ToolDetailResult{Text: text, Diff: diff}, true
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
