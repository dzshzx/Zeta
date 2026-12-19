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
	Full       bool            `json:"full"`
	Name       string          `json:"name"`
	Input      json.RawMessage `json:"input"`
}

type noticeDetailParams struct {
	ConvID   string `json:"conv_id"`
	NoticeID string `json:"notice_id"`
}

func init() {
	blocking("tool.detail", func(c *Core, p toolDetailParams) (any, error) {
		locale := i18n.Locale()
		if c != nil && p.ConvID != "" && (p.StepID != "" || p.PromptID != "") {
			rawCaller, err := c.chatConvLoader(p.ConvID, func(ch *hub.Chat) any {
				if ch.Conv == nil {
					return nil
				}
				return c.hub.ToolDetailFullCaller(ch.Backend, ch.Conv)
			})
			if err != nil {
				return nil, err
			}
			caller, _ := rawCaller.(hub.ToolDetailFullCaller)
			if caller == nil {
				return nil, locales.Err(locales.MobileChatNotOpen)
			}
			ctx, cancel := context.WithTimeout(context.Background(), toolDetailTimeout)
			defer cancel()
			res, err := caller(ctx, p.StepID, p.SubagentID, p.PromptID, locale, p.Full)
			if err != nil {
				return nil, err
			}
			return ToolDetailReply{
				Text:             res.Text,
				Head:             res.Head,
				Result:           res.Result,
				FileActivityView: res.FileActivityView,
				Diff:             res.Diff,
				Truncated:        res.Truncated,
				TotalLines:       res.TotalLines,
				TotalBytes:       res.TotalBytes,
				Degraded:         res.Degraded,
			}, nil
		}
		tool := transcript.PresentTool(p.Name, p.Input, locale)
		if p.StepID != "" {
			return ToolDetailReply{Text: tool.StepDetail(p.Name), Degraded: true}, nil
		}
		return ToolDetailReply{Text: tool.Detail, Degraded: true}, nil
	})

	blocking("notice.detail", func(c *Core, p noticeDetailParams) (any, error) {
		locale := i18n.Locale()
		if c == nil || p.ConvID == "" || p.NoticeID == "" {
			return nil, locales.Err(locales.MobileChatNotOpen)
		}
		rawCaller, err := c.chatConvLoader(p.ConvID, func(ch *hub.Chat) any {
			if ch.Conv == nil {
				return nil
			}
			return c.hub.NoticeDetailCaller(ch.Backend, ch.Conv)
		})
		if err != nil {
			return nil, err
		}
		caller, _ := rawCaller.(hub.NoticeDetailCaller)
		if caller == nil {
			return nil, locales.Err(locales.MobileChatNotOpen)
		}
		ctx, cancel := context.WithTimeout(context.Background(), toolDetailTimeout)
		defer cancel()
		res, err := caller(ctx, p.NoticeID, locale)
		if err != nil {
			return nil, err
		}
		return NoticeDetailReply{
			Summary:                  res.Summary,
			Available:                res.Available,
			Truncated:                res.Truncated,
			Trigger:                  res.Trigger,
			PreTokens:                res.PreTokens,
			PostTokens:               res.PostTokens,
			PostTokensExcludesSystem: res.PostTokensExcludesSystem,
			CoveredTurns:             res.CoveredTurns,
		}, nil
	})
}
