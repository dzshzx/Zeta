package mobile

import (
	"cmp"
	"encoding/json"
	"fmt"

	"github.com/dzshzx/Zeta/helper/prompt"
	"github.com/dzshzx/Zeta/hub"
	"github.com/egoist/mygo/i18n"
)

// BackgroundInfo 是 bg.open_and_send 与 bg.list 返回的后台活跃对话快照。
type BackgroundInfo struct {
	ConvID     string          `json:"conv_id"`
	Backend    string          `json:"backend"`
	SessionID  string          `json:"session_id,omitempty"`
	Key        string          `json:"key,omitempty"`
	Title      string          `json:"title,omitempty"`
	Cwd        string          `json:"cwd,omitempty"`
	Harness    string          `json:"harness,omitempty"`
	Busy       bool            `json:"busy"`
	Prompts    []prompt.Prompt `json:"prompts"`
	Unattended *hub.Unattended `json:"unattended,omitempty"`
}

type (
	bgIDParams struct {
		ConvID string `json:"conv_id"`
	}
	bgSendParams struct {
		ConvID     string          `json:"conv_id"`
		Text       string          `json:"text"`
		Mode       string          `json:"mode,omitempty"`
		Rules      json.RawMessage `json:"rules,omitempty"`
		Unattended *hub.Unattended `json:"unattended,omitempty"`
	}
	bgReplyPromptParams struct {
		ConvID    string          `json:"conv_id"`
		RequestID string          `json:"request_id"`
		Reply     json.RawMessage `json:"reply"`
	}
)

func init() {
	blocking("bg.open_and_send", func(c *Core, p hub.BackgroundOpenSpec) (any, error) {
		type result struct {
			convID string
			err    error
		}
		done := make(chan result, 1)
		c.Do(func() {
			c.hub.OpenBackground(p, func(convID string, err error) {
				done <- result{convID: convID, err: err}
			})
		})
		r := <-done
		if r.err != nil {
			return nil, r.err
		}
		var info BackgroundInfo
		c.Do(func() { info = c.backgroundInfo(r.convID) })
		return info, nil
	})

	blocking("bg.send", func(c *Core, p bgSendParams) (any, error) {
		done := make(chan error, 1)
		c.Do(func() {
			c.hub.BackgroundSend(p.ConvID, p.Text, p.Mode, p.Rules, p.Unattended, func(err error) {
				done <- err
			})
		})
		if err := <-done; err != nil {
			return nil, err
		}
		return ok, nil
	})

	reading("bg.list", func(c *Core, _ none) (any, error) {
		sessions := c.hub.BackgroundSessions()
		out := make([]BackgroundInfo, 0, len(sessions))
		for _, bg := range sessions {
			out = append(out, c.bgInfoFrom(bg))
		}
		return out, nil
	})

	blocking("bg.stop", func(c *Core, p bgIDParams) (any, error) {
		done := make(chan error, 1)
		c.Do(func() {
			c.hub.BackgroundStop(p.ConvID, func(err error) { done <- err })
		})
		if err := <-done; err != nil {
			return nil, err
		}
		return ok, nil
	})

	blocking("bg.leave", func(c *Core, p bgIDParams) (any, error) {
		done := make(chan error, 1)
		c.Do(func() {
			c.hub.BackgroundLeave(p.ConvID, func(err error) { done <- err })
		})
		if err := <-done; err != nil {
			return nil, err
		}
		return ok, nil
	})

	blocking("bg.reply_prompt", func(c *Core, p bgReplyPromptParams) (any, error) {
		var r prompt.Reply
		if err := json.Unmarshal(p.Reply, &r); err != nil {
			return nil, fmt.Errorf("bad reply: %w", err)
		}
		done := make(chan error, 1)
		c.Do(func() {
			c.hub.BackgroundReplyPrompt(p.ConvID, p.RequestID, r, func(err error) { done <- err })
		})
		if err := <-done; err != nil {
			return nil, err
		}
		return ok, nil
	})
}

func (c *Core) backgroundInfo(convID string) BackgroundInfo {
	if bg, ok := c.hub.BackgroundSession(convID); ok {
		return c.bgInfoFrom(bg)
	}
	if conv, backend, ok := c.hub.FindConv(convID); ok {
		st := conv.State()
		prompts := []prompt.Prompt{}
		if st.Prompts != nil {
			prompts = promptsSaid(st.Prompts, i18n.Locale())
		}
		return BackgroundInfo{
			ConvID:    convID,
			Backend:   backend,
			SessionID: conv.Session(),
			Key:       st.Key,
			Title:     st.Title,
			Cwd:       st.Cwd,
			Harness:   st.Harness,
			Busy:      conv.Busy(),
			Prompts:   prompts,
		}
	}
	return BackgroundInfo{ConvID: convID, Prompts: []prompt.Prompt{}}
}

func (c *Core) bgInfoFrom(bg *hub.BackgroundSession) BackgroundInfo {
	info := BackgroundInfo{
		ConvID:     bg.ConvID,
		Backend:    bg.Backend,
		SessionID:  bg.Session.ID,
		Title:      bg.Session.Title,
		Cwd:        bg.Session.Cwd,
		Harness:    bg.Session.Harness,
		Prompts:    []prompt.Prompt{},
		Unattended: bg.Unattended,
	}
	if bg.Conv != nil {
		st := bg.Conv.State()
		info.SessionID = cmp.Or(st.Session, bg.Conv.Session(), info.SessionID)
		info.Key = st.Key
		info.Title = cmp.Or(st.Title, info.Title)
		info.Cwd = cmp.Or(st.Cwd, info.Cwd)
		info.Harness = cmp.Or(st.Harness, info.Harness)
		info.Busy = bg.Conv.Busy()
		if st.Prompts != nil {
			info.Prompts = promptsSaid(st.Prompts, i18n.Locale())
		}
	}
	return info
}
