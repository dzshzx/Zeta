package mobile

// 输入栏（docs/ios.md「输入栏」）：草稿、附件、斜杠命令、模型与思考强度与权限模式、排队、用量与额度、常用指令。
// 有状态的草稿簿、附件上传与缩图字节队列复用 hub/composer；模型目录缓存复用 hub.Hub；
// 这里保留移动端核心桥的 JSON 投影与临时缩略图路径适配，画法在 Swift 的 Views/Composer。
//
// 输入框里的字归 Swift 管：每改一次经 composer.draft 交过来（不算变化），这边记下当草稿存盘、算斜杠命令的提示；
// 这边改了字（撤回的消息放回来、没发出去放回来、换了对话恢复草稿）时 rev 加一，界面见 rev 变了就换上 text。
// 光标都按 UTF-16 算（Swift 的 String.utf16，也是草稿存盘的单位）。

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/dzshzx/Zeta/client/drafts"
	"github.com/dzshzx/Zeta/client/sshlink"
	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/harnessdef"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/helper/tasks"
	"github.com/dzshzx/Zeta/helper/transcript"
	"github.com/dzshzx/Zeta/helper/usage"
	"github.com/dzshzx/Zeta/hub"
	"github.com/dzshzx/Zeta/hub/attach"
	"github.com/dzshzx/Zeta/hub/chat"
	comp "github.com/dzshzx/Zeta/hub/composer"
	"github.com/dzshzx/Zeta/hub/locales"
	"github.com/dzshzx/Zeta/hub/settings"
)

// comp 是聊天页的输入栏，第一次用时建（核心 goroutine 上）。
func (c *Core) comp() *composer {
	if c.composer == nil {
		c.composer = &composer{core: c}
	}
	return c.composer
}

// composer 是聊天页输入栏的状态，跟着聊天页里的对话走：换了对话时把这一份收进草稿，换上那个对话的。
type composer struct {
	core    *Core
	conv    *chat.Conversation // 现在跟着的对话
	backend string

	text string
	rev  int
	att  comp.Attachments

	typing bool   // 上一次光标前是「/…」（只在从不是变成是时让核心起进程）
	taking bool   // 正在取撤回的那条
	took   string // 取过的那条的 uuid

	book           *comp.DraftBook
	harnessBackend string
	harnessTool    string
	harness        *hub.ModelHarness
}

func (m *composer) runner() comp.Runner {
	c := m.core
	return comp.Runner{
		Run:  func(fn func()) { sshlink.Go("mobile.composer", fn) },
		Post: c.post,
	}
}

// thumbPath 把图写进临时目录，答路径给界面画缩略图（同一张只写一次）。写不成时为空，界面画灰块。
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

// setText 是这边改了输入框里的字：界面见 rev 变了就换上。
func (m *composer) setText(text string) {
	m.text = text
	m.rev++
}

// sync 让输入栏跟上聊天页里的对话：换了对话就收起上一个的草稿、换上这一个的。核心 goroutine 上调。
// 草稿归界面管时（Config.UIDrafts）不跟，只记下正打开的对话的草稿键：会话行不标它的草稿（rowDraft）。
func (m *composer) sync() *hub.Chat {
	ch := m.core.hub.Conv(m.core.hub.ForegroundID())
	var conv *chat.Conversation
	if ch != nil {
		conv = ch.Conv
	}
	if m.core.uiDrafts {
		if conv != m.conv {
			m.conv = conv
			m.backend = ""
			if ch != nil {
				m.backend = ch.Backend
			}
			m.harnessBackend, m.harnessTool, m.harness = "", "", nil
		}
		key := ""
		if conv != nil {
			key = draftKey(ch, conv.State())
		}
		m.drafts().SetActiveKey(key)
		return ch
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

// remove 从输入栏拿掉一个待发的：在传的取消，这份草稿自己传好的那份在后台从设备上删掉。
func (m *composer) remove(id int) {
	m.att.Remove(id, m.runner(), m.core.hub.UploadRemover(m.backend))
}

// ---- 附件（复用 hub/composer.Attachments）----

// pickedFile 是界面选好、写进 App 临时目录的一个文件：Path 的最后一段就是传上去的名字。
type pickedFile struct {
	Path string `json:"path"`
}

func (m *composer) addPaths(list []pickedFile) {
	paths := make([]string, len(list))
	for i, p := range list {
		paths[i] = p.Path
	}
	m.att.AddPaths(paths, false, comp.UploadOptions{
		Runner: m.runner(),
		Upload: m.core.hub.Uploader(m.backend),
	})
}

// putBack 同桌面版：撤回的、没发出去的一条放回输入栏，字接在已有的前面。
func (m *composer) putBack(msg coreapi.Message) {
	if msg.Text != "" {
		m.setText(comp.MergePutBackText(msg.Text, m.text))
	}
	m.att.PutBack(msg, nil)
}

// putBackToDraft 在异步发送/取撤回完成时用户已切走对话的情况下，将旧对话内容安全合并回原草稿键，绝不污染当前输入框。
func (m *composer) putBackToDraft(key string, msg coreapi.Message) {
	if m.core.uiDrafts || key == "" {
		return
	}
	b := m.drafts()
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
}

// takeRecalledBlocking 经统一按 conv_id 等待就绪的通道取走撤回的消息并放回输入栏；
// 回调中显式校验 m.conv == conv，切走对话后绝不把旧对话撤回内容写入新对话输入框，错误直接回传调用方。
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
		m := c.comp()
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
		m := c.comp()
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
	draftKey string
	msg      coreapi.Message
	sent     *Sent
}

// sendComposerBlocking 按 conv_id（空解析为 foregroundID）等待对话就绪后发送输入栏内容；
// 发起即递增 rev 清空输入栏，发送失败时显式校验 m.conv == origConv：仍在原对话则 putBack 并返错，
// 已切走则合并写回原对话草稿键，绝不污染新对话输入框。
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

	err = p.conv.Send(ctx, coreapi.Outgoing{Text: p.msg.Text, Images: p.msg.Images, Files: p.msg.Files})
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
		m := c.comp()
		m.sync()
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

func (c *Core) prepareComposerSend(ctx context.Context, m *composer, text string, conv *chat.Conversation, err error) (composerSendPrep, error) {
	if err != nil {
		return composerSendPrep{}, err
	}
	if ctx.Err() != nil {
		return composerSendPrep{}, ctx.Err()
	}
	ch := m.sync()
	// WaitReady 期间前台若已切走对话，m 及其输入栏/附件已属于新对话，不得盗用或清空新对话的输入栏。
	if ch == nil || ch.Conv != conv {
		return composerSendPrep{sent: &Sent{Sent: false}}, nil
	}
	if cmd := comp.ResolveSettingsCommand(text, false); cmd != "" {
		m.setText("") // 附件留着
		return composerSendPrep{sent: &Sent{Sent: true, Open: cmd}}, nil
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
		m := c.comp()
		if m.conv == conv {
			m.putBack(msg)
		} else {
			m.putBackToDraft(key, msg)
		}
	})
}

// ---- 草稿（复用 hub/composer.DraftBook）----

func (m *composer) drafts() *comp.DraftBook {
	if m.book == nil {
		store, err := settings.OpenDrafts(m.core.hub.Settings().DraftsDir())
		if err != nil {
			log.Printf("zeta: 读草稿：%v", err)
		}
		m.book = comp.NewDraftBook(comp.DraftBookOptions{
			Store:     store,
			Runner:    m.runner(),
			AutoTimer: true,
		})
	}
	return m.book
}

func draftKey(ch *hub.Chat, s chat.State) string {
	count := 0
	if ch.Session.ID == "" && s.Session == "" { // 只有两个会话号都没有时才看条目数：Items 会拷一份整段对话，每次 state 都要算键
		count = len(ch.Conv.Items())
	}
	return comp.DraftKey(ch.Session.ID, s.Session, count)
}

// leave 收起正跟着的对话的草稿，马上存盘。
func (m *composer) leave() {
	b := m.drafts()
	if m.conv != nil {
		b.Leave(b.ActiveKey(), m.backend, comp.DraftSnapshot{Text: m.text, Att: m.att.Snapshot()}, time.Now())
	} else if b.Dirty() {
		b.FlushAsync(nil)
	}
	m.conv, m.typing = nil, false
	m.att = comp.Attachments{}
	m.harnessBackend, m.harnessTool, m.harness = "", "", nil
	// 切走对话后清空输入栏的取回标记：在途取回完成若发现归属已变会写入原对话草稿本，不污染新对话
	m.taking, m.took = false, ""
	m.setText("")
}

// enter 换上对话 ch 的草稿：离开时收着的，没有时从存盘的那份恢复（传上去的文件在后台核对还在不在）。
func (m *composer) enter(ch *hub.Chat) {
	if ch == nil || ch.Conv == nil {
		return
	}
	b := m.drafts()
	m.conv, m.backend = ch.Conv, ch.Backend
	conv := m.conv
	text, restored := b.Enter(draftKey(ch, ch.Conv.State()), ch.Backend, &m.att, comp.RestoreOptions{
		SyncImages: true,
		CheckPath:  m.core.hub.PathChecker(ch.Backend),
		StillValid: func() bool { return m.conv == conv },
	})
	if restored {
		m.setText(text)
	}
}

func (m *composer) track(ch *hub.Chat, s chat.State) {
	if m.core.uiDrafts {
		return
	}
	m.drafts().Track(draftKey(ch, s), m.text, m.att.Images, m.att.Files, time.Now())
}

// save 把整份草稿交给后台写盘（核心 goroutine 上调），返回等它写完的办法。
func (m *composer) save() (wait func()) {
	return m.drafts().FlushAsync(nil)
}

// ---- 斜杠命令（复用 hub/composer 光标换算与补全规则）----

// Sent 是 composer.send 的结果：发出去了（字和附件从输入栏拿掉）；Open 不为空时没发，是要打开设置页 config 或 permissions。
type Sent struct {
	Sent bool   `json:"sent"`
	Open string `json:"open,omitempty"`
}

// SlashView 是输入框上方要提示的斜杠命令：没在打时 commands 为空。
type SlashView struct {
	Commands []chat.Command `json:"commands"`
}

// typed 记下输入框里的字、按光标算斜杠命令的提示；开始打 / 而对话没接着进程时让核心先起好（同桌面版 prepareForSlash）。
func (m *composer) typed(text string, caret int) SlashView {
	ch := m.sync()
	m.text = text
	out := SlashView{Commands: []chat.Command{}}
	if ch == nil || ch.Conv == nil {
		return out
	}
	s := ch.Conv.State()
	m.track(ch, s)
	_, cmds, typing := comp.SuggestCommands(text, comp.UTF16ToRunes(text, caret), s, true)
	shouldPrepare := comp.ShouldPrepareForSlash(m.typing, typing, true, locales.ErrorText(ch.CwdProblem), s)
	m.typing = typing
	if shouldPrepare {
		m.core.hub.RunOnConv(context.Background(), ch.ConvID, func(ctx context.Context, conv *chat.Conversation) error { return conv.Prepare(ctx) }, nil)
	}
	if typing {
		out.Commands = append(out.Commands, cmds...)
	}
	return out
}

// ---- 模型（复用 hub 模型缓存与 hub/chat 模型清单规则）----

// Choice 是菜单里的一项（复用 hub/composer.Choice）。
type Choice = comp.Choice

// ModelMenu 是模型按钮：Chosen 是这个对话选的（空是默认），InUse 是 Claude Code（或中转）报的在用的那个的名字，InUseDefault 是它就是「默认」现在指向的（为假时按钮只写 InUse）；
// Harness 时菜单最上面有「默认」；Latest 直接列，Older 收进「更多模型」。CanOpen 为假时按钮不能点（没有可用账号，或菜单里一项也没有）。
type ModelMenu struct {
	Available     bool     `json:"available"`
	CanOpen       bool     `json:"can_open"`
	Harness       bool     `json:"harness"`
	Chosen        string   `json:"chosen"`
	ChosenName    string   `json:"chosen_name"`
	InUse         string   `json:"in_use"`
	InUseDefault  bool     `json:"in_use_default"`
	Orchestrators []Choice `json:"orchestrators,omitempty"`
	Latest        []Choice `json:"latest"`
	Older         []Choice `json:"older"`
}

func (m *composer) modelMenu(backend string, s chat.State) (out ModelMenu, fallbackModel string, latest, older []chat.ModelOption) {
	out = ModelMenu{Latest: []Choice{}, Older: []Choice{}}
	r := m.core.hub.Remote(backend)
	if r == nil {
		return out, "", nil, nil
	}
	h := sessionproto.NormalizeHarness(s.Harness)
	if m.harnessBackend != backend || m.harnessTool != h {
		m.harnessBackend, m.harnessTool, m.harness = backend, h, nil
	}
	src := m.core.hub.ModelSourceFor(backend, h, r, m.harness == nil)
	src.ObserveConversation(&m.harness, h, s.Models)
	spec := src.BuildMenu(h, s)
	out.Available = spec.Available
	out.CanOpen = spec.CanOpen
	out.Harness = spec.Harness
	out.Chosen = spec.Chosen
	out.ChosenName = spec.ChosenName
	out.InUse = spec.InUse
	out.InUseDefault = spec.InUseIsDefault
	out.Orchestrators = toMenuChoices(spec.Orchestrators)
	out.Latest = toMenuChoices(spec.Latest)
	out.Older = toMenuChoices(spec.Older)
	return out, spec.FallbackModel, spec.LatestOptions, spec.OlderOptions
}

// modelLists 返回用于解析模型显示名的有序候选列表（对话已报清单与已缓存的设备目录/清单），不触发新的网络请求。
// 只能在核心 goroutine 上调用。
func (c *Core) modelLists(backend string, s chat.State) [][]chat.ModelOption {
	return c.hub.ModelLists(backend, s.Harness, s.Models)
}

// convModelLists 返回对话 conv 的模型候选列表（核心 goroutine 上调用）。
func (c *Core) convModelLists(conv *chat.Conversation) [][]chat.ModelOption {
	if conv == nil {
		return nil
	}
	var backend string
	for _, ch := range c.hub.Convs() {
		if ch.Conv == conv {
			backend = ch.Backend
			break
		}
	}
	return c.modelLists(backend, conv.State())
}

// convModelListsBlocking 供 blocking 路由安全读取对话的模型候选列表。
func (c *Core) convModelListsBlocking(conv *chat.Conversation) [][]chat.ModelOption {
	var lists [][]chat.ModelOption
	c.wait(func() { lists = c.convModelLists(conv) }, true)
	if len(lists) == 0 && conv != nil {
		if s := conv.State(); len(s.Models) > 0 {
			lists = [][]chat.ModelOption{s.Models}
		}
	}
	return lists
}

func toMenuChoices(list []chat.MenuChoice) []Choice {
	if list == nil {
		return nil
	}
	out := make([]Choice, len(list))
	for i, c := range list {
		out[i] = Choice{Value: c.Value, Name: c.Name}
	}
	return out
}

// ---- 用量与额度（同桌面版 composer.go 的 usageDetails、usageturns.go 和 accounts 的额度一节）----

// usageTurnsShown 同桌面版：各轮明细最多列最近这么多轮。
const usageTurnsShown = 50

// UsageView 是用量：数都按给人看的写好了，说明的句子由界面按这几个标记出字（同桌面版 contextNotes、totalsNote）。
type UsageView struct {
	Fraction *float32 `json:"fraction"`
	Level    string   `json:"level"`
	// Context 是「占用 / 窗口 · 百分比」，还没有时为空。
	Context          string `json:"context"`
	ContextKnown     bool   `json:"context_known"`
	ContextEstimated bool   `json:"context_estimated"`
	AutoCompactOff   bool   `json:"auto_compact_off"`
	CompactAt        string `json:"compact_at"`
	CompactPercent   *int   `json:"compact_percent"`
	Compactions      int    `json:"compactions"`
	Model            string `json:"model"`
	AppliedEffort    string `json:"applied_effort"`
	ShowTotals       bool   `json:"show_totals"`
	ShowCacheRead    bool   `json:"show_cache_read"`
	ShowCacheWrite   bool   `json:"show_cache_write"`
	CacheHitRate     string `json:"cache_hit_rate"`
	Input            string `json:"input"`
	CacheRead        string `json:"cache_read"`
	CacheWrite       string `json:"cache_write"`
	Output           string `json:"output"`
	Cost             string `json:"cost"`
	CostEstimated    bool   `json:"cost_estimated"`
	CostPartial      bool   `json:"cost_partial"`
	// Earlier：更早的记录没载入，累计没算上。
	Earlier   bool       `json:"earlier"`
	TurnCount int        `json:"turn_count"`
	Turns     []TurnView `json:"turns"`
}

// TurnView 是一轮：新的在前。
type TurnView struct {
	N          int    `json:"n"`
	Duration   string `json:"duration"`
	Cost       string `json:"cost"`
	Input      string `json:"input"`
	CacheRead  string `json:"cache_read"`
	CacheWrite string `json:"cache_write"`
	Output     string `json:"output"`
	Detail     string `json:"detail"`
}

func usageView(u usage.Usage, earlier int, supportsAutoCompact bool, locale string, modelLists ...[]chat.ModelOption) UsageView {
	f := usage.FormatTokens
	showCacheRead := u.Total.CacheRead > 0
	showCacheWrite := u.Total.CacheWrite > 0
	out := UsageView{Fraction: u.Fraction, Level: string(u.Level), Context: comp.FormatContextSummary(u), ContextKnown: u.ContextTokens != nil,
		ContextEstimated: u.ContextEstimated, AutoCompactOff: supportsAutoCompact && u.AutoCompact != nil && !*u.AutoCompact, Compactions: u.Compactions,
		AppliedEffort: u.AppliedEffort, ShowTotals: comp.ShowUsageTotals(u, earlier), ShowCacheRead: showCacheRead,
		ShowCacheWrite: showCacheWrite, CacheHitRate: usage.FormatCacheHitRate(u.Total), Input: f(u.Total.Input),
		CacheRead: f(u.Total.CacheRead), CacheWrite: f(u.Total.CacheWrite), Output: f(u.Total.Output),
		Cost: comp.FormatCost(u.TotalCost, u.CostEstimated), CostEstimated: u.CostEstimated,
		CostPartial: u.CostPartial, Earlier: earlier > 0, TurnCount: len(u.Turns), Turns: []TurnView{}}
	if u.Model != "" {
		out.Model = chat.ModelName(u.Model, modelLists...)
	}
	if supportsAutoCompact && u.CompactAt != nil && !out.AutoCompactOff {
		out.CompactAt = f(*u.CompactAt)
		if u.CompactFraction != nil {
			p := int(*u.CompactFraction * 100)
			out.CompactPercent = &p
		}
	}
	for i := len(u.Turns) - 1; i >= max(0, len(u.Turns)-usageTurnsShown); i-- {
		t := u.Turns[i]
		v := TurnView{N: i + 1, Cost: comp.FormatCost(t.CostUSD, t.CostEstimated), Input: f(t.Tokens.Input), CacheRead: f(t.Tokens.CacheRead),
			CacheWrite: f(t.Tokens.CacheWrite), Output: f(t.Tokens.Output), Detail: comp.FormatTurnDetail(locale, t.Tokens, showCacheRead, showCacheWrite)}
		if t.DurationMs != nil {
			v.Duration = tasks.FormatElapsedIn(locale, *t.DurationMs)
		}
		out.Turns = append(out.Turns, v)
	}
	return out
}

// ---- 交给界面的整份 ----

// Composer 是 state 里 chat.composer：输入栏要画的。
type Composer struct {
	// Text 是这边改过的输入框里的字，Rev 变了界面才换上（见文件开头）。
	Text string `json:"text"`
	Rev  int    `json:"rev"`
	// Ready：能发（对话打开了、工作目录进得去）。Uploading：还有在传的文件、在做的缩小图，传完才能发。
	Ready       bool         `json:"ready"`
	Uploading   bool         `json:"uploading"`
	Attachments []Attachment `json:"attachments"`
	Problems    []string     `json:"problems"`
	TooLarge    bool         `json:"too_large"`
	Process     bool         `json:"process"`
	Model       ModelMenu    `json:"model"`
	// Effort 是这个对话选的思考强度（空是默认），AppliedEffort 是工具报的实际生效的，EffortLevels 是当前模型支持的档位。
	Effort        string   `json:"effort"`
	AppliedEffort string   `json:"applied_effort"`
	EffortLevels  []string `json:"effort_levels"`
	// Mode 是权限模式：选过的，没选过时是进程此刻用的；ModeLabel 是权限模式按钮上显示的字（未选时按工具给）；
	// Modes 是可选的几种（Claude Code 五种、Antigravity 四种，字已按界面语言出好）。
	Mode          string     `json:"mode"`
	ModeLabel     string     `json:"mode_label"`
	Modes         []Choice   `json:"modes"`
	Agent         string     `json:"agent,omitempty"`
	ExtraDirs     []string   `json:"extra_dirs,omitempty"`
	Sandbox       bool       `json:"sandbox,omitempty"`
	CanEditLaunch bool       `json:"can_edit_launch,omitempty"`
	Queued        []Queued   `json:"queued"`
	Steering      bool       `json:"steering"`
	Usage         UsageView  `json:"usage"`
	Quota         *QuotaView `json:"quota"`

	// AllowAll 是 Antigravity 对话的「本对话全部放行」{on, locked}：开着时工具确认自动批准，和 Mode 任意搭配；locked 是设备设置里
	// 已是全部放行、关不掉。切换发 composer.set_allow_all。Claude Code 的对话没有这一项。
	AllowAll *chat.AllowAll `json:"allow_all,omitempty"`
}

// Attachment 是输入栏上方一个待发的：Picture 的画成缩略图（Thumb 是本机的图片文件，空是灰块），别的画成文件标签。
// Thumb 是这次选的原文件，撤回放回的、存盘恢复的是缩小图；点开看大图读的也是它。
type Attachment struct {
	ID        int    `json:"id"`
	Name      string `json:"name"`
	Icon      string `json:"icon,omitempty"`
	Picture   bool   `json:"picture"`
	Thumb     string `json:"thumb"`
	Uploading bool   `json:"uploading"`
	// Percent 是传了多少（0～99），不知道是 -1。
	Percent int    `json:"percent"`
	Failed  string `json:"failed"`
}

// Queued 是排队等发的一条：Preview 是正文的一行（空白并成一个空格），Extra 是另带的图和文件数。
type Queued struct {
	UUID    string `json:"uuid"`
	Preview string `json:"preview"`
	Images  int    `json:"images"`
	Extra   int    `json:"extra"`
}

func (m *composer) attachments() []Attachment {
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

func queued(list []comp.QueuedItem) []Queued {
	out := make([]Queued, 0, len(list))
	for _, x := range list {
		out = append(out, Queued{UUID: x.UUID, Preview: x.Preview, Images: x.Images, Extra: x.Extra})
	}
	return out
}

// fillComposer 给 state 的聊天页填上输入栏（state 里调，复用已同步的 ch）。
func (c *Core) fillComposer(out *Chat, ch *hub.Chat, locale string) {
	m := c.comp()
	if out == nil || ch == nil || ch.Conv == nil {
		return
	}
	s := ch.Conv.State()
	menu, fallbackModel, latest, older := m.modelMenu(ch.Backend, s)
	effort := chat.BuildEffortSpec(s, fallbackModel, latest, older)
	uploading := m.att.Uploading()
	proj := comp.Project(comp.ProjectionInput{
		HasConv:        true,
		Connected:      out.Connected,
		CwdProblem:     locales.ErrorText(ch.CwdProblem),
		Uploading:      uploading,
		Text:           m.text,
		ImageCount:     len(m.att.Images),
		FileEntryCount: len(m.att.Entries()),
		EmptySession:   ch.Session.ID == "",
		ConvCanSwitch:  ch.Conv.CanSwitchHarness(),
		Harness:        ch.Harness(),
		State:          s,
	})
	supportsAutoCompact := harnessdef.For(cmp.Or(s.Harness, ch.Harness())).Caps().AutoCompact
	v := &Composer{Text: m.text, Rev: m.rev, Ready: proj.Ready, Uploading: uploading, Attachments: m.attachments(),
		Problems: slices.Clone(m.att.Problems), TooLarge: m.att.TooLarge, Process: s.Process, Model: menu,
		Effort: effort.Chosen, AppliedEffort: effort.Applied, EffortLevels: effort.Levels,
		Mode: proj.EffectiveMode, ModeLabel: proj.ModeLabel, Modes: proj.Modes, AllowAll: proj.AllowAll, Queued: queued(proj.Queued), Steering: s.Steering,
		Usage: usageView(s.Usage, s.Earlier, supportsAutoCompact, locale, s.Models, latest, older)}
	if v.Problems == nil {
		v.Problems = []string{}
	}
	if s.Agent != nil {
		v.Agent = *s.Agent
	}
	v.ExtraDirs = slices.Clone(s.ExtraDirs)
	v.Sandbox = s.Sandbox
	v.CanEditLaunch = proj.CanEditLaunch // 两种工具都有启动项；沙箱只给 Antigravity，界面按 harness 显示
	// 在用中转、还不知道时没有额度一节（accounts.Quota.Shown）
	if r := c.hub.Remote(ch.Backend); r != nil {
		if q := r.QuotaFor(s.Harness); q.Shown() {
			v.Quota = quotaView(q, c.Now())
		}
	}
	out.Composer = v
}

// ---- 常用指令（同桌面版 savedprompts.go，存在设置里，见 settings.SavedPrompt）----

// Prompt 是常用指令的一条：Title 是显示的名字（没起名时取内容开头）。
type Prompt struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Text  string `json:"text"`
	Title string `json:"title"`
}

// Prompts 是方法 prompts 的结果：Full 时不能再加。
type Prompts struct {
	List []Prompt `json:"list"`
	Full bool     `json:"full"`
}

func (c *Core) prompts() Prompts {
	list := c.hub.Prompts()
	out := Prompts{List: []Prompt{}, Full: len(list) >= settings.MaxPrompts}
	for _, p := range list {
		out.List = append(out.List, Prompt{ID: p.ID, Name: p.Name, Text: p.Text, Title: p.DisplayName()})
	}
	return out
}

func (c *Core) setPrompts(list []settings.SavedPrompt) (any, error) {
	if err := c.hub.SetPrompts(list); err != nil {
		return nil, err
	}
	return c.prompts(), nil
}

// ---- 方法 ----

type (
	draftParams struct {
		Text  string `json:"text"`
		Caret int    `json:"caret"`
	}
	completeParams struct {
		Text  string `json:"text"`
		Caret int    `json:"caret"`
		Name  string `json:"name"`
	}
	attachParams struct {
		Files []pickedFile `json:"files"`
	}
	removeParams struct {
		ID int `json:"id"`
	}
	choiceParams struct {
		// Value 是选的；null 回到默认。
		Value *string `json:"value"`
	}
	harnessValueParams struct {
		Value string `json:"value"`
	}
	cancelParams struct {
		UUID   string `json:"uuid"`
		Recall bool   `json:"recall"`
	}
	forceParams struct {
		Force bool `json:"force"`
	}
	promptParams struct {
		ID    string `json:"id"`
		Name  string `json:"name"`
		Text  string `json:"text"`
		Delta int    `json:"delta"`
		// Dedupe：已经有同样内容的一条时不加，答出错（消息上的「收藏为常用指令」）。
		Dedupe bool `json:"dedupe"`
	}
	// Completed 是选了斜杠命令以后输入框里的字和光标（UTF-16）。
	Completed struct {
		Text  string `json:"text"`
		Caret int    `json:"caret"`
	}
)

func init() {
	reading("composer.draft", func(c *Core, p draftParams) (any, error) { return c.comp().typed(p.Text, p.Caret), nil })
	reading("composer.complete", func(_ *Core, p completeParams) (any, error) {
		text, caret := comp.CompleteUTF16(p.Text, p.Caret, p.Name)
		return Completed{Text: text, Caret: caret}, nil
	})
	blocking("composer.send", func(c *Core, p struct {
		ConvID string `json:"conv_id,omitempty"`
		Text   string `json:"text"`
	}) (any, error) {
		return c.sendComposerBlocking(p.ConvID, p.Text)
	})
	onLoop("composer.attach", func(c *Core, p attachParams) (any, error) {
		m := c.comp()
		if ch := m.sync(); ch == nil || ch.Conv == nil {
			return nil, locales.Err(locales.MobileChatNotOpen)
		}
		m.addPaths(p.Files)
		return ok, nil
	})
	onLoop("composer.remove", func(c *Core, p removeParams) (any, error) {
		c.comp().remove(p.ID)
		return ok, nil
	})
	onLoop("composer.problems", func(c *Core, _ none) (any, error) {
		c.comp().att.ClearProblems()
		return ok, nil
	})
	blocking("composer.flush", func(c *Core, _ none) (any, error) {
		var wait func()
		c.Do(func() {
			m := c.comp()
			m.sync()
			wait = m.save()
		})
		if wait != nil {
			wait()
		}
		return ok, nil
	})
	onLoop("composer.quota", func(c *Core, p forceParams) (any, error) {
		if ch := c.hub.Conv(c.hub.ForegroundID()); ch != nil {
			if r := c.hub.Remote(ch.Backend); r != nil {
				r.QuotaFor(ch.Harness()).Refresh(p.Force)
				c.accountsSeq++
			}
		}
		return ok, nil
	})
	inChat("composer.harness", func(p harnessValueParams) (convDo, error) {
		return func(ctx context.Context, conv *chat.Conversation) error { return conv.SetHarness(ctx, p.Value) }, nil
	})
	inChat("composer.set_agent", func(p harnessValueParams) (convDo, error) {
		return func(ctx context.Context, conv *chat.Conversation) error { return conv.SetAgent(ctx, p.Value) }, nil
	})
	inChat("composer.set_extra_dirs", func(p struct {
		Dirs []string `json:"dirs"`
	}) (convDo, error) {
		return func(ctx context.Context, conv *chat.Conversation) error { return conv.SetExtraDirs(ctx, p.Dirs) }, nil
	})
	inChat("composer.set_sandbox", func(p struct {
		Sandbox bool `json:"sandbox"`
	}) (convDo, error) {
		return func(ctx context.Context, conv *chat.Conversation) error { return conv.SetSandbox(ctx, p.Sandbox) }, nil
	})
	convBlocking("chat.artifact_read", coreTimeout, func(ctx context.Context, conv *chat.Conversation, p struct {
		Name string `json:"name"`
	}) (any, error) {
		return conv.ReadArtifact(ctx, p.Name)
	})
	inChat("composer.model", func(p choiceParams) (convDo, error) {
		return func(ctx context.Context, conv *chat.Conversation) error { return conv.SetModel(ctx, p.Value) }, nil
	})
	inChat("composer.effort", func(p choiceParams) (convDo, error) {
		return func(ctx context.Context, conv *chat.Conversation) error { return conv.SetEffort(ctx, p.Value) }, nil
	})
	inChat("composer.mode", func(p choiceParams) (convDo, error) {
		return func(ctx context.Context, conv *chat.Conversation) error { return conv.SetMode(ctx, p.Value) }, nil
	})
	inChat("composer.set_allow_all", func(p struct {
		AllowAll bool `json:"allow_all"`
	}) (convDo, error) {
		return func(ctx context.Context, conv *chat.Conversation) error { return conv.SetAllowAll(ctx, p.AllowAll) }, nil
	})
	inChat("composer.steer", func(none) (convDo, error) {
		return func(ctx context.Context, conv *chat.Conversation) error { return conv.Steer(ctx) }, nil
	})
	blocking("composer.take_recalled", func(c *Core, p struct {
		ConvID string `json:"conv_id,omitempty"`
	}) (any, error) {
		return c.takeRecalledBlocking(p.ConvID)
	})
	inChat("composer.cancel", func(p cancelParams) (convDo, error) {
		return func(ctx context.Context, conv *chat.Conversation) error { return conv.Cancel(ctx, p.UUID, p.Recall) }, nil
	})
	inChat("composer.compact", func(none) (convDo, error) {
		return func(ctx context.Context, conv *chat.Conversation) error { return conv.Compact(ctx) }, nil
	})

	reading("prompts", func(c *Core, _ none) (any, error) { return c.prompts(), nil })
	onLoop("prompts.add", func(c *Core, p promptParams) (any, error) {
		list := c.hub.Prompts()
		if problem := settings.PromptProblem(list, p.Name, p.Text, ""); problem != "" {
			return nil, errors.New(problem)
		}
		if p.Dedupe && settings.HasSamePrompt(list, p.Text) {
			return nil, locales.Err(locales.MobilePromptExists)
		}
		return c.setPrompts(settings.AddPrompt(list, newPromptID(), p.Name, p.Text))
	})
	onLoop("prompts.update", func(c *Core, p promptParams) (any, error) {
		list := c.hub.Prompts()
		if problem := settings.PromptProblem(list, p.Name, p.Text, p.ID); problem != "" {
			return nil, errors.New(problem)
		}
		return c.setPrompts(settings.UpdatePrompt(list, p.ID, p.Name, p.Text))
	})
	onLoop("prompts.remove", func(c *Core, p promptParams) (any, error) {
		return c.setPrompts(settings.RemovePrompt(c.hub.Prompts(), p.ID))
	})
	onLoop("prompts.move", func(c *Core, p promptParams) (any, error) {
		return c.setPrompts(settings.MovePrompt(c.hub.Prompts(), p.ID, p.Delta))
	})
}

// newPromptID 是新常用指令的编号（同桌面版）。
func newPromptID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b) // crypto/rand 的 Read 不会失败
	return hex.EncodeToString(b)
}

// rowDraft 是会话列表一行要标的草稿（复用 hub/composer.DraftBook.RowPreview）。
func (m *composer) rowDraft(id string) (string, bool) {
	return m.drafts().RowPreview(id)
}
