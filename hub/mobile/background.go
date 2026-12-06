package mobile

import (
	"cmp"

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

type bgLeaveParams struct {
	ConvID string `json:"conv_id"`
	Force  bool   `json:"force,omitempty"`
}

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

	reading("bg.list", func(c *Core, _ none) (any, error) {
		convs := c.hub.Convs()
		out := make([]BackgroundInfo, 0, len(convs))
		for _, ch := range convs {
			if ch.Foreground || ch.Conv == nil {
				continue
			}
			out = append(out, c.bgInfoFrom(ch))
		}
		return out, nil
	})

	blocking("bg.leave", func(c *Core, p bgLeaveParams) (any, error) {
		return c.await(func(done func(error)) {
			c.hub.Leave(p.ConvID, p.Force, done)
		})
	})
}

func (c *Core) backgroundInfo(convID string) BackgroundInfo {
	if ch := c.hub.Conv(convID); ch != nil {
		return c.bgInfoFrom(ch)
	}
	return BackgroundInfo{ConvID: convID, Prompts: []prompt.Prompt{}}
}

func (c *Core) bgInfoFrom(ch *hub.Chat) BackgroundInfo {
	info := BackgroundInfo{
		ConvID:     ch.ConvID,
		Backend:    ch.Backend,
		SessionID:  ch.Session.ID,
		Title:      ch.Session.Title,
		Cwd:        ch.Session.Cwd,
		Harness:    ch.Session.Harness,
		Prompts:    []prompt.Prompt{},
		Unattended: ch.Unattended,
	}
	if ch.Conv != nil {
		st := ch.Conv.State()
		info.SessionID = cmp.Or(st.Session, ch.Conv.Session(), info.SessionID)
		info.Key = st.Key
		info.Title = cmp.Or(st.Title, info.Title)
		info.Cwd = cmp.Or(st.Cwd, info.Cwd)
		info.Harness = cmp.Or(st.Harness, info.Harness)
		info.Busy = ch.Conv.Busy()
		if st.Prompts != nil {
			info.Prompts = promptsSaid(st.Prompts, i18n.Locale())
		}
	}
	return info
}
