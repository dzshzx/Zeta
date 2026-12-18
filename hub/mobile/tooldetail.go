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

type toolDetailParams struct {
	ConvID     string          `json:"conv_id"`
	StepID     string          `json:"step_id"`
	SubagentID string          `json:"subagent_id"`
	PromptID   string          `json:"prompt_id"`
	Name       string          `json:"name"`
	Input      json.RawMessage `json:"input"`
}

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
			res, err := caller(ctx, p.StepID, p.SubagentID, p.PromptID, locale)
			if err != nil {
				return nil, err
			}
			return ToolDetailReply{Text: res.Text, Head: res.Head, Diff: res.Diff}, nil
		}
		tool := transcript.PresentTool(p.Name, p.Input, locale)
		if p.StepID != "" {
			return ToolDetailReply{Text: tool.StepDetail(p.Name)}, nil
		}
		return ToolDetailReply{Text: tool.Detail}, nil
	})
}
