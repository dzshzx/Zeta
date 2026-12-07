package hub

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/dzshzx/Zeta/helper/prompt"
	"github.com/dzshzx/Zeta/helper/transcript"
	"github.com/dzshzx/Zeta/hub/chat"
	"github.com/dzshzx/Zeta/hub/chat/items"
)

const toolDetailTimeout = 15 * time.Second

// ToolDetailCaller 是按需从设备核心拉取工具详情（conv.tool_detail）的调用函数。
// 须在 Hub 主线程构造（绑定 bulkCall 连接与 conv），之后可在后台 goroutine 并发安全调用。
type ToolDetailCaller func(ctx context.Context, stepID, subagentID, promptID, lang string) (string, error)

// ToolDetailCaller 返回对会话 conv 调用 conv.tool_detail 的线程安全函数；conv 为空时返回 nil。
// 遇不支持 conv.tool_detail 的旧核心（unknown method）或尚未拿到核心 key 时，自动回退到本地保留的完整参数计算。
func (h *Hub) ToolDetailCaller(backend string, conv *chat.Conversation) ToolDetailCaller {
	if conv == nil {
		return nil
	}
	core := h.bulkCall(backend)
	return func(ctx context.Context, stepID, subagentID, promptID, lang string) (string, error) {
		key := conv.Key()
		if key != "" {
			text, err := core.ConvToolDetail(ctx, key, stepID, subagentID, promptID, lang)
			if err == nil {
				return text, nil
			}
			if !isUnknownMethodError(err) {
				return "", err
			}
			if text, ok := fallbackToolDetail(conv, stepID, subagentID, promptID, lang, true); ok {
				return text, nil
			}
			return "", err
		}
		if text, ok := fallbackToolDetail(conv, stepID, subagentID, promptID, lang, false); ok {
			return text, nil
		}
		return "", errors.New("conversation not open")
	}
}

// ToolDetailLoader 返回在后台按步骤编号与界面语言拉取工具详情的函数（供桌面端 chatview.Chat.LoadToolDetail 使用）。
func (h *Hub) ToolDetailLoader(backend string, conv *chat.Conversation, subagentID string) func(stepID, locale string) (string, error) {
	caller := h.ToolDetailCaller(backend, conv)
	if caller == nil {
		return nil
	}
	return func(stepID, locale string) (string, error) {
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
		return caller(ctx, "", "", promptID, locale)
	}
}

func isUnknownMethodError(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "unknown method") || strings.Contains(msg, "unsupported")
}

func fallbackToolDetail(conv *chat.Conversation, stepID, subagentID, promptID, lang string, oldCore bool) (string, bool) {
	if promptID != "" {
		return fallbackPromptDetail(conv, promptID, lang, oldCore)
	}
	if stepID == "" {
		return "", false
	}
	list := conv.Items()
	if subagentID != "" {
		sub, ok := conv.Subagent(subagentID)
		if !ok {
			return "", false
		}
		list = sub.Items
	}
	for _, it := range slices.Backward(list) {
		if it.Kind != items.Work {
			continue
		}
		for _, s := range slices.Backward(it.Steps) {
			if s.Kind == items.Tool && s.ID == stepID {
				if len(s.Input) > 0 {
					return transcript.PresentToolMap(s.Name, s.Input, lang).Detail, true
				}
				if oldCore && !s.HasDetail {
					return "", true
				}
				return "", false
			}
		}
	}
	if oldCore {
		return "", true
	}
	return "", false
}

func fallbackPromptDetail(conv *chat.Conversation, promptID, lang string, oldCore bool) (string, bool) {
	for _, p := range conv.State().Prompts {
		if p.Kind == prompt.KindPermission && p.RequestID == promptID {
			if len(p.Input) > 0 {
				return transcript.PresentTool(p.ToolName, p.Input, lang).Detail, true
			}
			if oldCore {
				return "", true
			}
			return "", false
		}
	}
	if oldCore {
		return "", true
	}
	return "", false
}
