package coreapi

import (
	"context"

	"github.com/dzshzx/Zeta/helper/sessionproto"
)

// WatchReadState 订阅主机权威的会话已读水位推送（readstate.watch），立即收到一份全量 readstate.update。
func (cl *Client) WatchReadState(ctx context.Context) error {
	return call(ctx, cl.c, "readstate.watch", nil)
}

// UnwatchReadState 退订会话已读水位推送（readstate.unwatch）。
func (cl *Client) UnwatchReadState(ctx context.Context) error {
	return call(ctx, cl.c, "readstate.unwatch", nil)
}

// MarkSessionRead 将会话 session 的已读水位推进至 upTo（由主机钳制到已知 TurnEnd 并单调取大）。
func (cl *Client) MarkSessionRead(ctx context.Context, session string, upTo int64) (sessionproto.ReadStateEntry, error) {
	return get[sessionproto.ReadStateEntry](ctx, cl.c, "readstate.mark_read", params{
		"session": session,
		"up_to":   upTo,
	})
}
