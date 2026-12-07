package mobile

import (
	"context"
	"encoding/json"
	"time"

	"github.com/dzshzx/Zeta/helper/transcript"
	"github.com/dzshzx/Zeta/hub"
	"github.com/dzshzx/Zeta/hub/locales"
	"github.com/egoist/mygo/i18n"
)

const toolDetailTimeout = 15 * time.Second

// toolDetailParams 是 tool.detail 的参数：
// 优先按 conv_id + step_id/subagent_id/prompt_id 经核心 conv.tool_detail 懒加载；
// 无会话标识时兼容旧客户端/离线测试直接传 name + input 本地计算。
type toolDetailParams struct {
	ConvID     string          `json:"conv_id"`
	StepID     string          `json:"step_id"`
	SubagentID string          `json:"subagent_id"`
	PromptID   string          `json:"prompt_id"`
	Name       string          `json:"name"`
	Input      json.RawMessage `json:"input"`
}

// 工具调用展开后的详情（整份参数、Write 的整个文件、命令行、计划正文……）不随推送下发，界面展开或弹窗时经此路由按需取。
func init() {
	blocking("tool.detail", func(c *Core, p toolDetailParams) (any, error) {
		locale := i18n.Locale()
		if c != nil && p.ConvID != "" && (p.StepID != "" || p.PromptID != "") {
			rawCaller, err := c.chatConvLoader(p.ConvID, func(ch *hub.Chat) any {
				if ch.Conv == nil {
					return nil
				}
				return c.hub.ToolDetailCaller(ch.Backend, ch.Conv)
			})
			if err != nil {
				return nil, err
			}
			caller, _ := rawCaller.(hub.ToolDetailCaller)
			if caller == nil {
				return nil, locales.Err(locales.MobileChatNotOpen)
			}
			ctx, cancel := context.WithTimeout(context.Background(), toolDetailTimeout)
			defer cancel()
			text, err := caller(ctx, p.StepID, p.SubagentID, p.PromptID, locale)
			if err != nil {
				return nil, err
			}
			return TextReply{Text: text}, nil
		}
		return TextReply{Text: transcript.PresentTool(p.Name, p.Input, locale).Detail}, nil
	})
}
