package mobile

// iOS 专属输入栏草稿与附件状态机（仅在 !Config.UIDrafts 时挂载）。
// 输入框里的字归 Swift 管：每改一次经 composer.draft 交过来，这边记下当草稿存盘、算斜杠命令提示；
// 这边改了字（撤回放回、没发出去放回、换对话恢复草稿）时 rev 加一，界面见 rev 变了就换上 text。
// sync 仅由焦点切换、改号（conv_rekey）及输入栏写操作触发，绝不在状态读路径中运行。

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/dzshzx/Zeta/client/drafts"
	"github.com/dzshzx/Zeta/client/sshlink"
	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/helper/transcript"
	"github.com/dzshzx/Zeta/hub"
	"github.com/dzshzx/Zeta/hub/attach"
	"github.com/dzshzx/Zeta/hub/chat"
	comp "github.com/dzshzx/Zeta/hub/composer"
	"github.com/dzshzx/Zeta/hub/locales"
)

type iosComposer struct {
	core    *Core
	conv    *chat.Conversation
	backend string

	text     string
	rev      int
	draftRev uint64
	att      comp.Attachments

	typing bool
	taking bool
	took   string
}

func (c *Core) iosComp() *iosComposer {
	if c.uiDrafts {
		return nil
	}
	if c.ios == nil {
		c.ios = &iosComposer{core: c}
	}
	return c.ios
}

func (c *Core) iosDraftRev() uint64 {
	if c.uiDrafts || c.ios == nil {
		return 0
	}
	return c.ios.draftRev
}

func (c *Core) syncIOSComposer() {
	if m := c.iosComp(); m != nil {
		m.sync()
	}
}

func (m *iosComposer) runner() comp.Runner {
	c := m.core
	return comp.Runner{
		Run: func(fn func()) { sshlink.Go("mobile.composer", fn) },
		Post: func(fn func()) {
			c.post(func() {
				fn()
				m.draftRev++
			})
		},
	}
}

func thumbPath(im *comp.InlineImage) string {
	dir := filepath.Join(os.TempDir(), "zeta-composer")
	file := filepath.Join(dir, im.ContentHash())
	if _, err := os.Stat(file); err == nil {
		return file
	}
	if os.MkdirAll(dir, 0o700) != nil || os.WriteFile(file, im.Image.Data, 0o600) != nil {
		return ""
	}
	return file
}

func (m *iosComposer) setText(text string) {
	m.text = text
	m.rev++
	m.draftRev++
}

func (m *iosComposer) sync() *hub.Chat {
	ch := m.core.hub.Conv(m.core.hub.ForegroundID())
	var conv *chat.Conversation
	if ch != nil {
		conv = ch.Conv
	}
	if conv != m.conv {
		m.leave()
		m.enter(ch)
	}
	if conv != nil {
		m.track(ch, conv.State())
	}
	return ch
}

func (m *iosComposer) remove(id int) {
	m.att.Remove(id, m.runner(), m.core.hub.UploadRemover(m.backend))
	m.draftRev++
}

type pickedFile struct {
	Path string `json:"path"`
}

func (m *iosComposer) addPaths(list []pickedFile) {
	paths := make([]string, len(list))
	for i, p := range list {
		paths[i] = p.Path
	}
	m.att.AddPaths(paths, false, comp.UploadOptions{
		Runner: m.runner(),
		Upload: m.core.hub.Uploader(m.backend),
	})
	m.draftRev++
}

func (m *iosComposer) putBack(msg coreapi.Message) {
	if msg.Text != "" {
		m.setText(comp.MergePutBackText(msg.Text, m.text))
	}
	m.att.PutBack(msg, nil)
	m.draftRev++
}

func (m *iosComposer) putBackToDraft(key string, msg coreapi.Message) {
	if key == "" {
		return
	}
	b := m.core.drafts()
	rec, _ := b.Record(key)
	rec.Key = key
	if msg.Text != "" {
		rec.Text = comp.MergePutBackText(msg.Text, rec.Text)
	}
	for _, f := range msg.Files {
		if !slices.ContainsFunc(rec.Files, func(x drafts.File) bool { return x.Entry == f }) {
			rec.Files = append(rec.Files, drafts.File{Entry: f})
		}
	}
	var extra map[string][]byte
	if len(msg.Images) > 0 {
		var tmp comp.Attachments
		tmp.PutBack(coreapi.Message{Images: msg.Images}, nil)
		extra = map[string][]byte{}
		for _, im := range tmp.Images {
			h := im.ContentHash()
			if slices.ContainsFunc(rec.Images, func(x drafts.Image) bool { return x.ID == h }) {
				continue
			}
			rec.Images = append(rec.Images, drafts.Image{
				ID:    h,
				Type:  im.Image.MediaType,
				Bytes: int64(len(im.Image.Data)),
			})
			extra[h] = im.Image.Data
		}
	}
	rec.At = time.Now().UnixMilli()
	b.SaveRecord(rec, extra)
	m.core.draftsRowRev++
}

func (m *iosComposer) leave() {
	b := m.core.drafts()
	if m.conv != nil {
		key := b.ActiveKey()
		_, hadBefore := b.Record(key)
		b.Leave(key, m.backend, comp.DraftSnapshot{Text: m.text, Att: m.att.Snapshot()}, time.Now())
		_, hasAfter := b.Record(key)
		if hadBefore || hasAfter {
			m.core.draftsRowRev++
		}
	} else if b.Dirty() {
		b.FlushAsync(nil)
	}
	m.conv, m.typing = nil, false
	m.att = comp.Attachments{}
	m.taking, m.took = false, ""
	m.setText("")
}

func (m *iosComposer) enter(ch *hub.Chat) {
	if ch == nil || ch.Conv == nil {
		return
	}
	b := m.core.drafts()
	m.conv, m.backend = ch.Conv, ch.Backend
	conv := m.conv
	text, restored := b.Enter(draftKey(ch, ch.Conv.State()), ch.Backend, &m.att, comp.RestoreOptions{
		SyncImages: true,
		CheckPath:  m.core.hub.PathChecker(ch.Backend),
		StillValid: func() bool { return m.conv == conv },
	})
	if restored {
		m.core.draftsRowRev++
		m.setText(text)
	} else {
		m.draftRev++
	}
}

func (m *iosComposer) track(ch *hub.Chat, s chat.State) {
	b := m.core.drafts()
	prevKey := b.ActiveKey()
	nextKey := draftKey(ch, s)
	b.Track(nextKey, m.text, m.att.Images, m.att.Files, time.Now())
	if nextKey != prevKey {
		_, hasPrev := b.Record(prevKey)
		_, hasNext := b.Record(nextKey)
		if hasPrev || hasNext {
			m.core.draftsRowRev++
		}
	}
}

func (m *iosComposer) save() (wait func()) {
	return m.core.drafts().FlushAsync(nil)
}

func (m *iosComposer) typed(text string, caret int) SlashView {
	ch := m.sync()
	if m.text != text {
		m.text = text
		m.draftRev++
	}
	out := SlashView{Commands: []chat.Command{}}
	if ch == nil || ch.Conv == nil {
		return out
	}
	s := ch.Conv.State()
	m.track(ch, s)
	slash, cmds, typing := comp.SuggestCommands(text, comp.UTF16ToRunes(text, caret), s, true)
	shouldPrepare := comp.ShouldPrepareForSlash(m.typing, typing, true, locales.ErrorText(ch.CwdProblem), s)
	m.typing = typing
	if shouldPrepare {
		m.core.hub.RunOnConv(context.Background(), ch.ConvID, func(ctx context.Context, conv *chat.Conversation) error { return conv.Prepare(ctx) }, nil)
	}
	if typing {
		out.Trigger = string(slash.TriggerChar())
		out.Commands = append(out.Commands, cmds...)
	}
	return out
}

func (m *iosComposer) attachments() []Attachment {
	out := []Attachment{}
	for _, f := range m.att.Files {
		a := Attachment{ID: f.ID, Name: attach.Label(f.Name, f.Size), Picture: f.Picture(), Uploading: f.Uploading(),
			Percent: f.Percent(), Failed: f.Failed}
		if a.Picture {
			a.Thumb = f.Local
			if a.Thumb == "" && f.Shrunk != nil {
				a.Thumb = thumbPath(f.Shrunk)
			}
		} else if strings.HasPrefix(f.Entry, "@") && strings.HasSuffix(f.Entry, "/") {
			a.Icon = "folder"
		} else {
			a.Icon = string(transcript.FileIcon(f.Name))
		}
		out = append(out, a)
	}
	for _, im := range m.att.Images {
		out = append(out, Attachment{ID: im.ID, Picture: true, Thumb: thumbPath(im), Percent: -1})
	}
	return out
}

func (c *Core) takeRecalledBlocking(convID string) (any, error) {
	ctx, cancel := context.WithTimeout(context.Background(), chat.OpenTimeout)
	defer cancel()

	for {
		res, err := c.runConvBlocking(convID, chat.OpenTimeout, false, nil, func(_ context.Context, conv *chat.Conversation) (any, error) {
			return conv, nil
		})
		if err != nil {
			return nil, err
		}
		origConv := res.(*chat.Conversation)
		origDraftKey, shouldRun, err := c.beginTakeRecalled(origConv)
		if err != nil {
			return nil, err
		}
		if !shouldRun {
			return ok, nil
		}

		msg, terr := origConv.TakeRecalled(ctx)
		hasMore, err := c.finishTakeRecalled(origConv, origDraftKey, msg)
		if err != nil {
			return nil, err
		}
		if terr != nil {
			return nil, terr
		}
		if !hasMore {
			return ok, nil
		}
	}
}

func (c *Core) beginTakeRecalled(origConv *chat.Conversation) (draftKeyOut string, shouldRun bool, err error) {
	if !c.doOK(func() {
		m := c.iosComp()
		if m == nil {
			return
		}
		ch := m.sync()
		if ch == nil || ch.Conv != origConv {
			return
		}
		r := origConv.State().Recalled
		if r == nil || m.taking || r.UUID == m.took {
			return
		}
		m.taking, m.took = true, r.UUID
		shouldRun = true
		draftKeyOut = draftKey(ch, origConv.State())
	}) {
		return "", false, errClosed
	}
	return draftKeyOut, shouldRun, nil
}

func (c *Core) finishTakeRecalled(origConv *chat.Conversation, origDraftKey string, msg *coreapi.Message) (hasMore bool, err error) {
	if !c.doOK(func() {
		m := c.iosComp()
		if m == nil {
			return
		}
		if m.conv == origConv {
			m.taking = false
			if msg != nil {
				m.putBack(*msg)
			}
			if r := origConv.State().Recalled; r != nil && r.UUID != m.took {
				hasMore = true
			}
		} else if msg != nil {
			m.putBackToDraft(origDraftKey, *msg)
		}
	}) {
		return false, errClosed
	}
	return hasMore, nil
}

type composerSendPrep struct {
	conv     *chat.Conversation
	endConv  *chat.Conversation
	draftKey string
	msg      coreapi.Message
	sent     *Sent
}

func (c *Core) sendComposerBlocking(convID, text string) (any, error) {
	ctx, cancel := context.WithTimeout(context.Background(), chat.OpenTimeout)
	defer cancel()

	p, err := c.waitComposerSendPrep(ctx, convID, text)
	if err != nil {
		return nil, err
	}
	if p.sent != nil {
		return *p.sent, nil
	}
	if p.endConv != nil {
		if err := p.endConv.End(ctx); err != nil {
			return nil, err
		}
		return Sent{Sent: true}, nil
	}

	err = c.hub.SendUser(ctx, p.conv, coreapi.Outgoing{Text: p.msg.Text, Images: p.msg.Images, Files: p.msg.Files})
	if err != nil {
		c.revertComposerSend(p.conv, p.draftKey, p.msg)
		return nil, err
	}
	return Sent{Sent: true}, nil
}

func (c *Core) waitComposerSendPrep(ctx context.Context, convID, text string) (composerSendPrep, error) {
	type result struct {
		p   composerSendPrep
		err error
	}
	resCh := make(chan result, 1)
	sendPrep := func(p composerSendPrep, err error) {
		select {
		case resCh <- result{p: p, err: err}:
		default:
		}
	}

	started := false
	panicked := c.wait(func() {
		started = true
		m := c.iosComp()
		if m != nil {
			m.sync()
		}
		resolvedID := convID
		if resolvedID == "" {
			resolvedID = c.hub.ForegroundID()
		}
		c.hub.WaitReady(ctx, resolvedID, func(conv *chat.Conversation, err error) {
			p, perr := c.prepareComposerSend(ctx, m, text, conv, err)
			sendPrep(p, perr)
		})
	}, false)
	if panicked != nil {
		return composerSendPrep{}, errors.New("internal panic")
	}
	if !started {
		return composerSendPrep{}, errClosed
	}

	select {
	case r := <-resCh:
		return r.p, r.err
	case <-c.loopDone:
		select {
		case r := <-resCh:
			return r.p, r.err
		default:
			return composerSendPrep{}, errClosed
		}
	}
}

func (c *Core) prepareComposerSend(ctx context.Context, m *iosComposer, text string, conv *chat.Conversation, err error) (composerSendPrep, error) {
	if err != nil {
		return composerSendPrep{}, err
	}
	if ctx.Err() != nil {
		return composerSendPrep{}, ctx.Err()
	}
	if m == nil {
		return composerSendPrep{sent: &Sent{Sent: false}}, nil
	}
	ch := m.sync()
	if ch == nil || ch.Conv != conv {
		return composerSendPrep{sent: &Sent{Sent: false}}, nil
	}
	if cmd := comp.ResolveSettingsCommandFor(ch.Harness(), text, false); cmd != "" {
		m.setText("")
		return composerSendPrep{sent: &Sent{Sent: true, Open: cmd}}, nil
	}
	if ch.CwdProblem == nil && !m.att.Uploading() && sessionproto.IsExitCommand(text, 0) &&
		len(m.att.Images) == 0 && len(m.att.Files) == 0 {
		m.setText("")
		st := conv.State()
		if !st.CanEnd() {
			return composerSendPrep{sent: &Sent{Sent: true}}, nil
		}
		if st.EndNeedsConfirm() {
			return composerSendPrep{sent: &Sent{Sent: true, ConfirmEnd: true}}, nil
		}
		return composerSendPrep{endConv: conv}, nil
	}
	ready := ch.CwdProblem == nil
	msg := coreapi.Message{Text: text, Images: m.att.Pictures(), Files: m.att.Entries()}
	if !comp.CanSend(ready, m.att.Uploading(), text, len(msg.Images), len(msg.Files)) {
		return composerSendPrep{sent: &Sent{Sent: false}}, nil
	}
	key := draftKey(ch, conv.State())
	m.att.Clear()
	m.setText("")
	return composerSendPrep{conv: conv, draftKey: key, msg: msg}, nil
}

func (c *Core) revertComposerSend(conv *chat.Conversation, key string, msg coreapi.Message) {
	c.doOK(func() {
		m := c.iosComp()
		if m == nil {
			return
		}
		if m.conv == conv {
			m.putBack(msg)
		} else {
			m.putBackToDraft(key, msg)
		}
	})
}

type (
	draftParams struct {
		Text  string `json:"text"`
		Caret int    `json:"caret"`
	}
	attachParams struct {
		Files []pickedFile `json:"files"`
	}
	removeParams struct {
		ID int `json:"id"`
	}
)

func init() {
	reading("composer.draft", func(c *Core, p draftParams) (any, error) {
		if m := c.iosComp(); m != nil {
			return m.typed(p.Text, p.Caret), nil
		}
		return SlashView{Commands: []chat.Command{}}, nil
	})
	blocking("composer.send", func(c *Core, p struct {
		ConvID string `json:"conv_id,omitempty"`
		Text   string `json:"text"`
	}) (any, error) {
		return c.sendComposerBlocking(p.ConvID, p.Text)
	})
	onLoop("composer.attach", func(c *Core, p attachParams) (any, error) {
		m := c.iosComp()
		if m == nil {
			return nil, locales.Err(locales.MobileChatNotOpen)
		}
		if ch := m.sync(); ch == nil || ch.Conv == nil {
			return nil, locales.Err(locales.MobileChatNotOpen)
		}
		m.addPaths(p.Files)
		return ok, nil
	})
	onLoop("composer.remove", func(c *Core, p removeParams) (any, error) {
		if m := c.iosComp(); m != nil {
			m.remove(p.ID)
		}
		return ok, nil
	})
	onLoop("composer.problems", func(c *Core, _ none) (any, error) {
		if m := c.iosComp(); m != nil {
			m.att.ClearProblems()
			m.draftRev++
		}
		return ok, nil
	})
	blocking("composer.flush", func(c *Core, _ none) (any, error) {
		var wait func()
		c.Do(func() {
			if m := c.iosComp(); m != nil {
				m.sync()
				wait = m.save()
			} else if c.draftBook != nil {
				wait = c.draftBook.FlushAsync(nil)
			}
		})
		if wait != nil {
			wait()
		}
		return ok, nil
	})
	blocking("composer.take_recalled", func(c *Core, p struct {
		ConvID string `json:"conv_id,omitempty"`
	}) (any, error) {
		return c.takeRecalledBlocking(p.ConvID)
	})
}
