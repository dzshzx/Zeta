package hub

import (
	"cmp"
	"context"
	"slices"
	"sync/atomic"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/hub/chat"
	"github.com/dzshzx/Zeta/hub/locales"
)

type forkingConv struct {
	chat       *Chat
	srcChat    *Chat
	convID     string
	conv       atomic.Pointer[chat.Conversation]
	abandoned  bool
	srcHandled bool
	waiters    []func(conv *chat.Conversation, err error)
}

func (h *Hub) findForkingForChat(c *Chat) *forkingConv {
	for _, fk := range h.forking {
		if !fk.abandoned && fk.chat == c {
			return fk
		}
	}
	return nil
}

func (h *Hub) removeForking(fk *forkingConv) {
	h.forking = slices.DeleteFunc(h.forking, func(item *forkingConv) bool { return item == fk })
}

func (h *Hub) detachChatForking(ch *Chat, reason string) {
	for _, fk := range h.forking {
		if fk.abandoned || fk.chat != ch {
			continue
		}
		fk.abandoned = true
		if reason != "closed" && fk.srcChat != nil && fk.srcChat.Conv != nil {
			fk.srcHandled = true
			h.endConv(fk.srcChat.Backend, fk.srcChat.Conv, reason)
		}
		if len(fk.waiters) > 0 {
			waiters := fk.waiters
			fk.waiters = nil
			werr := locales.Err(locales.MobileChatNotOpen)
			for _, w := range waiters {
				w(nil, werr)
			}
		}
	}
}

// Fork 从聊天窗格里对话的条目 last 所在那一轮之后分支（conv.fork）：主线程立即切到预分配编号的 Opening 占位对话，
// 完成后新对话由这个客户端拿着、原对话在成功后才放开（conv.close）；没分成时把原对话放回聊天窗格并把原因交给 failed。
func (h *Hub) Fork(last string, failed func(err error)) {
	c := h.chat
	if c == nil || c.Conv == nil {
		return
	}
	src := c.Conv
	convID := h.allocConvID(c.Backend)
	cwd := cmp.Or(src.State().Cwd, c.Session.Cwd)
	harness := sessionproto.NormalizeHarness(cmp.Or(src.State().Harness, c.Harness()))
	next := &Chat{
		Backend: c.Backend,
		Session: hostlink.Session{Cwd: cwd, Backend: c.Backend, Harness: harness},
		Opening: true,
		convID:  convID,
	}
	fk := &forkingConv{
		chat:    next,
		srcChat: c,
		convID:  convID,
	}
	h.chat = next
	h.forking = append(h.forking, fk)

	h.background(chat.OpenTimeout, func(ctx context.Context) func() {
		fork, err := src.ForkWith(ctx, chat.ForkSpec{
			Last: last,
			BeforeFork: func(f *chat.Conversation) {
				h.bindConv(c.Backend, convID, f, "", nil)
				fk.conv.Store(f)
			},
		})
		return func() {
			h.finishFork(fk, fork, err, failed)
		}
	})
}

func (h *Hub) finishFork(fk *forkingConv, fork *chat.Conversation, err error, failed func(err error)) {
	h.removeForking(fk)
	if fk.abandoned || h.chat != fk.chat {
		if fork != nil {
			h.unbindConv(fork)
			h.closeConv(fork)
		} else if created := fk.conv.Load(); created != nil {
			h.unbindConv(created)
		}
		if !fk.srcHandled && fk.srcChat != nil && fk.srcChat.Conv != nil {
			h.leaveSrcChat(fk.srcChat)
		}
		werr := locales.Err(locales.MobileChatNotOpen)
		if err != nil {
			werr = err
		}
		for _, w := range fk.waiters {
			w(nil, werr)
		}
		return
	}

	if err != nil {
		if created := fk.conv.Load(); created != nil {
			h.unbindConv(created)
		}
		h.chat = fk.srcChat
		if failed != nil {
			failed(err)
		}
		for _, w := range fk.waiters {
			w(nil, err)
		}
		return
	}

	h.leaveSrcChat(fk.srcChat)
	cwd := cmp.Or(fork.State().Cwd, fk.chat.Session.Cwd)
	harness := fk.chat.Harness()
	if fh := fork.State().Harness; fh != "" {
		harness = sessionproto.NormalizeHarness(fh)
	}
	fk.chat.Session.Cwd = cwd
	fk.chat.Session.Harness = harness
	fk.chat.Opening = false
	fk.chat.Conv = fork
	fk.chat.key = fork.Key()
	for _, w := range fk.waiters {
		w(fork, nil)
	}
}

func (h *Hub) leaveSrcChat(c *Chat) {
	if c == nil || c.Conv == nil {
		return
	}
	if h.trackRunning && isConvActive(c.Conv) {
		h.parkChat(c)
		return
	}
	h.endConv(c.Backend, c.Conv, "closed")
}
