package mobile

import (
	"cmp"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/prompt"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/hub"
	"github.com/dzshzx/Zeta/hub/chat"
	"github.com/dzshzx/Zeta/hub/chat/items"
	"github.com/dzshzx/Zeta/hub/locales"
	"github.com/egoist/mygo/i18n"
)

// 聊天页的对话操作（同桌面版 msgactions.go、handoff.go、prompts.go 的 MCP 表单）和取图（hub/images.go）。
// 剪会话、重发都由核心做，结果经推送回来；这里只把请求交过去。

type (
	roundParams struct {
		ConvID string   `json:"conv_id,omitempty"`
		Target string   `json:"target"`
		Text   string   `json:"text"`
		Files  []string `json:"files"`
		// Images：改写时带回去的原消息里的图（界面经 image 取来的原始数据；Original 同 items.Image，是 Files 里那一项的缩小图）。
		Images []struct {
			Data     []byte `json:"data"`
			Original string `json:"original"`
		} `json:"images"`
		// Code：重新生成时先还原代码；Drop：还原代码后再删这一轮。
		Code bool `json:"code"`
		Drop bool `json:"drop"`
	}
	forkParams struct {
		ConvID string `json:"conv_id,omitempty"`
		Last   string `json:"last"`
	}
	handoverParams struct {
		ConvID string `json:"conv_id,omitempty"`
	}
	chatEndParams struct {
		ConvID    string `json:"conv_id,omitempty"`
		Confirmed bool   `json:"confirmed,omitempty"`
	}
	elicitParams struct {
		RequestID string              `json:"request_id"`
		Action    string              `json:"action"`
		Values    map[string][]string `json:"values"`
	}
	// imageParams 是 items.Image 的取法：kind 是 inline（key）、session（file、ref，要缩略图时另带 max_edge / min_edge）、
	// file（path，缺失时回退主对话或 subagent_id 子代理中最近一次 ReadFrom 同路径的图）、remote / linked（url）。
	imageParams struct {
		ConvID     string `json:"conv_id,omitempty"`
		SubagentID string `json:"subagent_id,omitempty"`
		Kind       string `json:"kind"`
		Key        string `json:"key"`
		File       string `json:"file"`
		Ref        string `json:"ref"`
		MaxEdge    int    `json:"max_edge"`
		MinEdge    int    `json:"min_edge"`
		URL        string `json:"url"`
		Path       string `json:"path"`
	}
	chatImageParam struct {
		MediaType string `json:"media_type"`
		Data      []byte `json:"data"`
		Original  string `json:"original,omitempty"`
	}
	chatSendParams struct {
		ConvID          string           `json:"conv_id,omitempty"`
		Text            string           `json:"text"`
		Images          []chatImageParam `json:"images,omitempty"`
		Files           []string         `json:"files,omitempty"`
		AttachmentCount int              `json:"attachment_count,omitempty"`
		Mode            string           `json:"mode,omitempty"`
		AllowAll        bool             `json:"allow_all,omitempty"`
		Rules           json.RawMessage  `json:"rules,omitempty"`
		Unattended      *hub.Unattended  `json:"unattended,omitempty"`
	}
)

// Elicited 是 elicit 的结果：表单有几项不对时 Problems 是键 → 原因，表单留着。
type Elicited struct {
	Problems map[string]string `json:"problems"`
}

// Picture 是 image 的结果：图片的原始字节（base64）。
type Picture struct {
	Data string `json:"data"`
}

// chatOpTimeout 是问核心一次（code_changes、elicit）最多等多久。
const chatOpTimeout = 60 * time.Second

func init() {
	blocking("rewrite", func(c *Core, p roundParams) (any, error) {
		return c.runConvBlocking(p.ConvID, chat.OpenTimeout, false, nil, func(ctx context.Context, conv *chat.Conversation) (any, error) {
			if err := c.hub.RewriteUser(ctx, conv, p.Target, coreapi.Outgoing{Text: p.Text, Images: p.pictures(), Files: p.Files}); err != nil {
				return nil, err
			}
			return ok, nil
		})
	})
	blocking("regenerate", func(c *Core, p roundParams) (any, error) {
		return c.runConvBlocking(p.ConvID, chat.OpenTimeout, false, nil, func(ctx context.Context, conv *chat.Conversation) (any, error) {
			if err := c.hub.RegenerateUser(ctx, conv, p.Target, p.Code); err != nil {
				return nil, err
			}
			return ok, nil
		})
	})
	inChat("drop", func(p roundParams) (convDo, error) {
		return func(ctx context.Context, conv *chat.Conversation) error {
			if p.Code {
				return conv.RestoreCode(ctx, p.Target, true)
			}
			return conv.Drop(ctx, p.Target)
		}, nil
	})
	inChat("restorecode", func(p roundParams) (convDo, error) {
		return func(ctx context.Context, conv *chat.Conversation) error {
			return conv.RestoreCode(ctx, p.Target, p.Drop)
		}, nil
	})
	convBlocking("codechanges", chatOpTimeout, func(ctx context.Context, conv *chat.Conversation, p roundParams) (any, error) {
		changes, err := conv.CodeChanges(ctx, p.Target)
		if err != nil {
			return nil, err
		}
		if changes == nil {
			return nil, nil
		}
		return changes, nil
	})
	blockingDeliver("fork", func(c *Core, p forkParams, deliver func(any, error)) {
		c.runFork(p, deliver)
	})
	onLoop("handover", func(c *Core, p handoverParams) (any, error) {
		c.hub.HandOver(p.ConvID)
		return ok, nil
	})
	convBlocking("elicit", chatOpTimeout, func(ctx context.Context, conv *chat.Conversation, p elicitParams) (any, error) {
		err := conv.Elicit(ctx, p.RequestID, prompt.ElicitAction(p.Action), p.Values)
		var form chat.FormError
		if errors.As(err, &form) {
			return Elicited{Problems: form}, nil
		}
		return Elicited{}, err
	})
	blocking("image", func(c *Core, p imageParams) (any, error) {
		return c.loadImage(p)
	})
	blocking("chat.send", func(c *Core, p chatSendParams) (any, error) {
		imgs := p.outgoingImages()
		var setup func(string)
		if p.Unattended != nil {
			u := p.Unattended
			setup = func(resolvedID string) {
				c.hub.MarkKeepAlive(resolvedID, u)
			}
		}
		interactive := p.Mode == "" && !p.AllowAll && len(p.Rules) == 0 && p.Unattended == nil
		if interactive && sessionproto.IsExitCommand(p.Text, max(len(imgs)+len(p.Files), p.AttachmentCount)) {
			return c.endChat(p.ConvID, false)
		}
		return c.runConvBlocking(p.ConvID, chat.OpenTimeout, false, setup, func(ctx context.Context, conv *chat.Conversation) (any, error) {
			msg := coreapi.Outgoing{
				Text:     p.Text,
				Images:   imgs,
				Files:    p.Files,
				Mode:     p.Mode,
				AllowAll: p.AllowAll,
				Rules:    p.Rules,
			}
			var err error
			if interactive {
				err = c.hub.SendUser(ctx, conv, msg)
			} else {
				err = conv.Send(ctx, msg)
			}
			if err != nil {
				return nil, err
			}
			return ActionReply{OK: true}, nil
		})
	})
	inChat("chat.prepare", func(none) (convDo, error) {
		return func(ctx context.Context, conv *chat.Conversation) error { return conv.Prepare(ctx) }, nil
	})
	blocking("chat.end", func(c *Core, p chatEndParams) (any, error) {
		return c.endChat(p.ConvID, p.Confirmed)
	})
	convBlocking("chat.take_recalled", chatOpTimeout, func(ctx context.Context, conv *chat.Conversation, _ none) (any, error) {
		return conv.TakeRecalled(ctx)
	})
}

func (c *Core) endChat(convID string, confirmed bool) (ActionReply, error) {
	ctx, cancel := context.WithTimeout(context.Background(), chat.OpenTimeout)
	defer cancel()

	type result struct {
		reply ActionReply
		err   error
	}
	resCh := make(chan result, 1)
	finish := func(reply ActionReply, err error) {
		select {
		case resCh <- result{reply: reply, err: err}:
		default:
		}
	}
	started := false
	panicked := c.wait(func() {
		started = true
		resolvedID := convID
		if resolvedID == "" {
			resolvedID = c.hub.ForegroundID()
		}
		c.hub.WaitReady(ctx, resolvedID, func(_ *chat.Conversation, err error) {
			if err != nil {
				finish(ActionReply{}, err)
				return
			}
			if confirm := c.hub.RequestEndChat(resolvedID, confirmed, i18n.Locale(), func(endErr error) {
				finish(ActionReply{OK: endErr == nil}, endErr)
			}); confirm != nil {
				finish(ActionReply{OK: false, Confirm: confirm}, nil)
			}
		})
	}, false)
	if panicked != nil {
		return ActionReply{}, fmt.Errorf("internal panic: %v", panicked)
	}
	if !started {
		return ActionReply{}, errClosed
	}

	select {
	case r := <-resCh:
		if r.err != nil {
			return ActionReply{}, r.err
		}
		return r.reply, nil
	case <-ctx.Done():
		return ActionReply{}, ctx.Err()
	case <-c.loopDone:
		select {
		case r := <-resCh:
			if r.err != nil {
				return ActionReply{}, r.err
			}
			return r.reply, nil
		default:
			return ActionReply{}, errClosed
		}
	}
}

func (c *Core) runFork(p forkParams, deliver func(any, error)) {
	ctx, cancel := context.WithTimeout(context.Background(), chat.OpenTimeout)
	defer cancel()

	done := make(chan struct{}, 1)
	finish := func(res any, err error) {
		deliver(res, err)
		select {
		case done <- struct{}{}:
		default:
		}
	}
	started := false
	panicked := c.wait(func() {
		started = true
		c.hub.Fork(ctx, p.ConvID, p.Last, func(convID string, err error) {
			// 在核心 goroutine 本次任务返回前同步写出应答，确保 reply 严格早于本批结束的 changed 通知
			if err != nil {
				finish(nil, err)
				return
			}
			finish(OpenReply{OK: true, ConvID: convID}, nil)
		})
	}, false)
	if panicked != nil {
		finish(nil, fmt.Errorf("internal panic: %v", panicked))
		return
	}
	if !started {
		finish(nil, errClosed)
		return
	}

	select {
	case <-done:
	case <-c.loopDone:
		select {
		case <-done:
		default:
			finish(nil, errClosed)
		}
	}
}

func (c *Core) loadImage(p imageParams) (any, error) {
	var data []byte
	var err error
	kind := items.ImageKind(p.Kind)
	switch kind {
	case items.Inline:
		load, cerr := c.chatConvLoader(p.ConvID, func(ch *hub.Chat) any {
			if ch.Conv == nil {
				return nil
			}
			return c.hub.InlineImageLoader(ch.Backend, ch.Conv)
		})
		if cerr != nil {
			return nil, cerr
		}
		data, err = load.(func(string) ([]byte, error))(p.Key)
	case items.Session:
		load, cerr := c.chatConvLoader(p.ConvID, func(ch *hub.Chat) any {
			return c.hub.ImageLoader(ch.Backend)
		})
		if cerr != nil {
			return nil, cerr
		}
		data, err = load.(func(string, string, int, int) ([]byte, error))(p.File, p.Ref, p.MaxEdge, p.MinEdge)
	default:
		load, cerr := c.chatConvLoader(p.ConvID, func(ch *hub.Chat) any {
			return c.hub.MarkdownImageLoader(ch.Backend, ch.Conv, p.SubagentID)
		})
		if cerr != nil {
			return nil, cerr
		}
		target := cmp.Or(p.URL, p.Path)
		if kind == items.File {
			target = cmp.Or(p.Path, p.URL)
		}
		data, err = load.(func(string) ([]byte, error))(target)
	}
	if err != nil {
		return nil, err
	}
	return Picture{Data: base64.StdEncoding.EncodeToString(data)}, nil
}

func (c *Core) chatConvLoader(convID string, build func(ch *hub.Chat) any) (any, error) {
	var load any
	c.Do(func() {
		id := convID
		if id == "" {
			id = c.hub.ForegroundID()
		}
		if ch := c.hub.Conv(id); ch != nil {
			load = build(ch)
		}
	})
	if load == nil {
		return nil, locales.Err(locales.MobileChatNotOpen)
	}
	return load, nil
}

// promptsSaid 把请求里核心按种类码写的字（「以后不再问」的说明、子代理的兜底叫法、通知的一句、工具确认的标题）换成界面语言说的。改的是副本。
func promptsSaid(list []prompt.Prompt, locale string) []prompt.Prompt {
	out := slices.Clone(list)
	for i := range out {
		p := &out[i]
		p.SuggestionLines = p.SuggestionLinesIn(locale)
		p.AgentLabel = p.AgentLabelIn(locale)
		p.Notice = p.NoticeIn(locale)
		p.Title = p.TitleIn(locale)
	}
	return out
}

// pictures 是要带上的图；认不出是图片的不带（同桌面版 reattach）。
func (p roundParams) pictures() []coreapi.Image {
	var out []coreapi.Image
	for _, im := range p.Images {
		if kind := http.DetectContentType(im.Data); strings.HasPrefix(kind, "image/") {
			out = append(out, coreapi.Image{MediaType: kind, Data: im.Data, Original: im.Original})
		}
	}
	return out
}

func (p chatSendParams) outgoingImages() []coreapi.Image {
	if len(p.Images) == 0 {
		return nil
	}
	out := make([]coreapi.Image, 0, len(p.Images))
	for _, im := range p.Images {
		if len(im.Data) == 0 {
			continue
		}
		kind := im.MediaType
		if kind == "" {
			kind = http.DetectContentType(im.Data)
		}
		out = append(out, coreapi.Image{MediaType: kind, Data: im.Data, Original: im.Original})
	}
	return out
}
