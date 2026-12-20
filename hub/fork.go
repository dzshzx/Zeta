package hub

import (
	"cmp"
	"context"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/hub/chat"
)

// Fork 从编号为 srcConvID（空则解析为 ForegroundID）的对话在条目 last 所在轮次之后分支（conv.fork）：
// 不做抢先占位，等待远端 conv.fork 成功后再切焦点（若源对话当时在前台且等待期间焦点代次未变），
// 失败时原对话保持不动并直接将错误交给 done。若等待期间用户切至其他对话或源对话释放，则作废本次分支并立即 conv.close 防止孤立分支泄漏。
// ctx 无 deadline 时默认补上 chat.OpenTimeout（30s）。主线程上调用。
func (h *Hub) Fork(ctx context.Context, srcConvID, last string, done func(convID string, err error)) {
	var cancel context.CancelFunc
	if ctx == nil {
		ctx, cancel = context.WithTimeout(context.Background(), chat.OpenTimeout)
	} else if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		ctx, cancel = context.WithTimeout(ctx, chat.OpenTimeout)
	}
	finish := func(convID string, err error) {
		if cancel != nil {
			cancel()
		}
		if done != nil {
			done(convID, err)
		}
	}

	resolvedSrcID := h.convs.resolveID(srcConvID)
	if resolvedSrcID == "" {
		finish("", chatNotOpenErr())
		return
	}

	h.WaitReady(ctx, resolvedSrcID, func(srcConv *chat.Conversation, err error) {
		if err != nil {
			finish("", err)
			return
		}
		if ctx.Err() != nil {
			finish("", ctx.Err())
			return
		}
		srcEntry := h.convs.get(resolvedSrcID)
		if srcEntry == nil || srcEntry.conv != srcConv {
			finish("", chatNotOpenErr())
			return
		}

		backend := srcEntry.backend
		wantFocus := h.convs.foregroundID == resolvedSrcID
		startGen := h.convs.focusGen
		newConvID := h.convs.allocID(backend)
		cwd := cmp.Or(srcConv.State().Cwd, srcEntry.session.Cwd)
		harness := cmp.Or(srcConv.State().Harness, srcEntry.harness())
		if parsed, err := sessionproto.ParseHarness(harness); err == nil {
			harness = parsed
		}
		pendingEntry := &convEntry{
			id:      newConvID,
			backend: backend,
			session: hostlink.Session{Cwd: cwd, Backend: backend, Harness: harness},
			status:  convReady,
		}
		h.convs.addForking(backend)

		var createdConv *chat.Conversation
		h.run(func() {
			fork, ferr := srcConv.ForkWith(ctx, chat.ForkSpec{
				Last: last,
				BeforeFork: func(f *chat.Conversation) {
					createdConv = f
					h.convs.bindConv(f, pendingEntry)
				},
			})
			h.post(func() {
				h.convs.doneForking(backend)
				h.finishFork(resolvedSrcID, srcConv, wantFocus, startGen, pendingEntry, createdConv, fork, ferr, finish)
			})
		})
	})
}

func (h *Hub) finishFork(
	srcID string,
	srcConv *chat.Conversation,
	wantFocus bool,
	startGen uint64,
	entry *convEntry,
	createdConv *chat.Conversation,
	fork *chat.Conversation,
	err error,
	finish func(convID string, err error),
) {
	if err != nil {
		if createdConv != nil {
			h.convs.unbindConv(createdConv)
		}
		h.reconcileAllHosts()
		finish("", err)
		return
	}

	curSrc := h.convs.get(srcID)
	srcGone := curSrc == nil || curSrc.conv != srcConv
	focusMoved := wantFocus && (h.convs.foregroundID != srcID || h.convs.focusGen != startGen)
	if srcGone || focusMoved {
		h.convs.unbindConv(fork)
		h.closeConv(fork, nil)
		h.reconcileAllHosts()
		finish("", chatNotOpenErr())
		return
	}

	st := fork.State()
	entry.conv = fork
	entry.session.Cwd = cmp.Or(st.Cwd, entry.session.Cwd)
	if parsed, err := sessionproto.ParseHarness(st.Harness); err == nil {
		entry.session.Harness = parsed
	}
	entry.key = cmp.Or(fork.Key(), st.Key, entry.key)
	h.convs.add(entry)
	h.convs.bindConv(fork, entry)

	if wantFocus {
		h.Focus(entry.id)
	}
	h.syncOneConvAway(fork)
	finish(entry.id, nil)
}
