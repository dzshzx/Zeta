package mobile

import (
	"cmp"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/client/drafts"
	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/client/sshlink"
	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/hub"
	"github.com/dzshzx/Zeta/hub/hubtest"
	"github.com/dzshzx/Zeta/hub/settings"
)

type composerChat struct {
	c        *Core
	d        *hubtest.Devices
	changed  chan struct{}
	link     *hubtest.ChatLink
	mu       sync.Mutex
	conv     string
	calls    []hubtest.Call
	recalled string
}

func openComposer(t *testing.T, dir string) *composerChat {
	t.Helper()
	s, err := settings.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	d := hubtest.NewDevices()
	x := &composerChat{d: d, changed: make(chan struct{}, 1)}
	x.c = New(s, testPorts(d), func() {
		select {
		case x.changed <- struct{}{}:
		default:
		}
	})
	t.Cleanup(x.c.Close)
	x.c.Do(x.c.hub.Start)
	d.OnChat = func(l *hubtest.ChatLink) {
		l.Connect()
		l.OnCall(func(call hubtest.Call) (json.RawMessage, error) {
			x.mu.Lock()
			x.calls = append(x.calls, call)
			x.mu.Unlock()
			switch call.Method {
			case "conv.open":
				x.mu.Lock()
				x.conv = call.Conv()
				x.mu.Unlock()
				for _, line := range hubtest.Recorded("open", call.Conv()) {
					l.Push(line)
				}
			case "config.models.read":
				return json.RawMessage(`{"relay":"","model":"","models":[]}`), nil
			case "conv.take_recalled":
				x.mu.Lock()
				m := cmp.Or(x.recalled, "null")
				x.recalled = ""
				x.mu.Unlock()
				l.Push(`{"type":"conv.state","conv":"` + call.Conv() + `","recalled":null}`)
				return json.RawMessage(m), nil
			}
			return nil, nil
		})
	}
	p := call[Probed](t, x.c, "probe", map[string]string{"target": "me@box"})
	call[AddReply](t, x.c, "add", map[string]string{"token": p.Token})
	id := fullState(t, x.c).Devices[0].ID
	call[OpenReply](t, x.c, "new", map[string]string{"backend": id})
	until(t, x.c, x.changed, func() bool { ch := x.c.hub.Conv(x.c.hub.ForegroundID()); return ch != nil && ch.Conv != nil })
	x.link = d.Chat(id)
	return x
}

func (x *composerChat) push(t *testing.T, fields string) {
	t.Helper()
	x.mu.Lock()
	conv := x.conv
	x.mu.Unlock()
	x.link.Push(`{"type":"conv.state","conv":"` + conv + `",` + fields + `}`)
	x.c.Do(func() {})
}

func (x *composerChat) waitCall(t *testing.T, method string) hubtest.Call {
	t.Helper()
	var found hubtest.Call
	until(t, x.c, x.changed, func() bool {
		x.mu.Lock()
		defer x.mu.Unlock()
		for _, c := range x.calls {
			if c.Method == method {
				found = c
			}
		}
		return found.Method != ""
	})
	return found
}

func composerOf(t *testing.T, c *Core) *Composer {
	t.Helper()
	fg := fullState(t, c).ForegroundChat()
	if fg == nil || !fg.Composer.Set || fg.Composer.Value == nil {
		t.Fatalf("没有输入栏：%+v", fg)
	}
	return fg.Composer.Value
}

func TestComposerSlashAndSettingsRoutes(t *testing.T) {
	x := openComposer(t, t.TempDir())
	x.push(t, `"commands":[{"name":"compact","description":"压缩"},{"name":"clear"}]`)
	convID := x.c.hub.ForegroundID()

	view := call[SlashView](t, x.c, "composer.suggest", map[string]any{
		"conv_id": convID, "text": "先 /co", "caret": 5, "allow_settings": true,
	})
	if !view.Typing || !view.CanPrepare || view.Trigger != "/" {
		t.Fatalf("suggest 元信息不对：%+v", view)
	}
	if len(view.Commands) != 2 || view.Commands[0].Name != "compact" || view.Commands[1].Name != "config" {
		t.Fatalf("suggest 列表不对：%+v", view.Commands)
	}

	oob := call[SlashView](t, x.c, "composer.suggest", map[string]any{
		"conv_id": convID, "text": "/c", "caret": 3, "allow_settings": true,
	})
	if oob.Typing || len(oob.Commands) != 0 {
		t.Fatalf("越界光标不应提示：%+v", oob)
	}

	done := call[Completed](t, x.c, "composer.complete", map[string]any{
		"conv_id": convID, "text": "😀 /co", "caret": 6, "name": "compact",
	})
	if done.Text != "😀 /compact " || done.Caret != 12 {
		t.Fatalf("complete 不对：%+v", done)
	}

	for _, tc := range []struct {
		text    string
		editing bool
		want    string
	}{
		{" /config ", false, "config"},
		{"/permissions", false, "permissions"},
		{"/config", true, ""},
		{"/config foo", false, ""},
	} {
		got := call[SettingsCommandReply](t, x.c, "composer.settings_command", map[string]any{
			"conv_id": convID, "text": tc.text, "editing": tc.editing,
		})
		if got.Command != tc.want {
			t.Fatalf("settings_command(%q, editing=%v) = %q, want %q", tc.text, tc.editing, got.Command, tc.want)
		}
	}

	x.push(t, `"harness":"codex","process":true,"commands":[{"name":"compact","description":"压缩"},{"name":"grill-me","description":"追问","kind":"skill"}]`)
	codexPerm := call[SettingsCommandReply](t, x.c, "composer.settings_command", map[string]any{
		"conv_id": convID, "text": "/permissions",
	})
	if codexPerm.Command != "" {
		t.Fatalf("Codex 不应拦截 /permissions：%q", codexPerm.Command)
	}
	codexView := call[SlashView](t, x.c, "composer.suggest", map[string]any{
		"conv_id": convID, "text": "$gr", "caret": 3, "allow_settings": true,
	})
	if !codexView.Typing || codexView.CanPrepare || codexView.Trigger != "$" || len(codexView.Commands) != 1 || codexView.Commands[0].Name != "grill-me" {
		t.Fatalf("Codex $ suggest 不对：%+v", codexView)
	}

	unboundPerm := call[SettingsCommandReply](t, x.c, "composer.settings_command", map[string]any{
		"conv_id": "", "text": "/permissions", "harness": "claude",
	})
	if unboundPerm.Command != "permissions" {
		t.Fatalf("未绑定 Claude 对话传空 conv_id 被前台 Codex 覆盖：%q", unboundPerm.Command)
	}
	unboundSuggest := call[SlashView](t, x.c, "composer.suggest", map[string]any{
		"conv_id": "", "text": "$gr", "caret": 3, "allow_settings": true, "harness": "claude",
		"commands": []map[string]any{{"name": "grill-me", "kind": "skill"}},
	})
	if unboundSuggest.Typing || len(unboundSuggest.Commands) != 0 {
		t.Fatalf("未绑定 Claude 对话不应串用前台 Codex 触发 $：%+v", unboundSuggest)
	}
	unboundComplete := call[Completed](t, x.c, "composer.complete", map[string]any{
		"conv_id": "", "text": "先 $gr", "caret": 5, "name": "grill-me", "harness": "claude",
	})
	if unboundComplete.Text != "先 $gr" || unboundComplete.Caret != 5 {
		t.Fatalf("未绑定 Claude 对话不应按前台 Codex 补全 $：%+v", unboundComplete)
	}
}

func TestComposerModelsAndChoices(t *testing.T) {
	x := openComposer(t, t.TempDir())
	x.push(t, `"process":true,"models":[{"value":"default","displayName":"Default"},{"value":"opus","resolvedModel":"claude-opus-5-5"},`+
		`{"value":"claude-opus-4-6"}],"mode":{"user":"","process":"plan"}`)
	composerOf(t, x.c)
	until(t, x.c, x.changed, func() bool {
		ch := x.c.hub.Conv(x.c.hub.ForegroundID())
		if ch == nil {
			return false
		}
		s := x.c.hub.CachedModelSource(ch.Backend, "")
		return s != nil && s.Ready()
	})
	got := composerOf(t, x.c)
	if !got.Model.Available || len(got.Model.Latest) != 1 || got.Model.Latest[0].Value != "opus" ||
		len(got.Model.Older) != 1 || got.Mode != "plan" || len(got.Modes) != 6 {
		t.Fatalf("模型 %+v 模式 %q", got.Model, got.Mode)
	}
	call[map[string]bool](t, x.c, "composer.model", map[string]any{"value": "opus"})
	if m := x.waitCall(t, "conv.model"); !strings.Contains(m.JSON(), `"value":"opus"`) {
		t.Fatalf("模型 %s", m.JSON())
	}
	call[map[string]bool](t, x.c, "composer.effort", map[string]any{"value": nil})
	x.waitCall(t, "conv.effort")
	call[map[string]bool](t, x.c, "composer.ultracode", map[string]any{"on": true})
	if m := x.waitCall(t, "conv.ultracode"); !strings.Contains(m.JSON(), `"on":true`) {
		t.Fatalf("Ultracode %s", m.JSON())
	}
	call[map[string]bool](t, x.c, "composer.mode", map[string]any{"value": "auto"})
	x.waitCall(t, "conv.mode")
	if got.AllowAll != nil {
		t.Fatalf("Claude Code 对话不该有本对话全部放行：%+v", got.AllowAll)
	}
}

func TestComposerAgyModesAndAllowAll(t *testing.T) {
	x := openComposer(t, t.TempDir())
	if got := composerOf(t, x.c); got.Mode != "" || got.ModeLabel != "默认权限" {
		t.Fatalf("Claude 未选模式时 Mode=%q ModeLabel=%q", got.Mode, got.ModeLabel)
	}
	x.push(t, `"harness":"agy","mode":{"user":"","process":""},"allow_all":{"on":false,"locked":false}`)
	if got := composerOf(t, x.c); got.Mode != "" || got.ModeLabel != "默认模式" {
		t.Fatalf("Antigravity 未选模式时 Mode=%q ModeLabel=%q", got.Mode, got.ModeLabel)
	}
	x.push(t, `"harness":"agy","mode":{"user":"plan","process":"plan"},"allow_all":{"on":true,"locked":false}`)
	got := composerOf(t, x.c)
	var modes []string
	for _, m := range got.Modes {
		modes = append(modes, m.Value)
	}
	if !slices.Equal(modes, []string{"default", "acceptEdits", "plan", "auto"}) || got.Mode != "plan" || got.ModeLabel != "计划模式" {
		t.Fatalf("模式 %v，选的 %q，文案 %q", modes, got.Mode, got.ModeLabel)
	}
	if got.AllowAll == nil || !got.AllowAll.On || got.AllowAll.Locked {
		t.Fatalf("本对话全部放行 %+v", got.AllowAll)
	}
	call[map[string]bool](t, x.c, "composer.set_allow_all", map[string]any{"allow_all": false})
	if m := x.waitCall(t, "conv.set_allow_all"); !strings.Contains(m.JSON(), `"allow_all":false`) {
		t.Fatalf("发给核心的 %s", m.JSON())
	}
	x.push(t, `"allow_all":{"on":true,"locked":true}`)
	if got := composerOf(t, x.c); got.AllowAll == nil || !got.AllowAll.On || !got.AllowAll.Locked {
		t.Fatalf("锁定后 %+v", got.AllowAll)
	}
}

// 逐项权限由中枢给出各项和选中的、算好选了以后的模式：手机只报键和值。
func TestComposerCodexPermissions(t *testing.T) {
	x := openComposer(t, t.TempDir())
	if got := composerOf(t, x.c).Permissions; got != nil {
		t.Fatalf("Claude 没有逐项权限：%+v", got)
	}
	x.push(t, `"harness":"codex","mode":{"user":"sandbox_mode=read-only","process":""}`)
	got := composerOf(t, x.c).Permissions
	if len(got) != 3 || got[0].Key != "approval_policy" || got[0].Name != "审批策略" || got[0].Value != "" || got[0].Label != "照设置" || len(got[0].Choices) != 2 {
		t.Fatalf("逐项权限 %+v", got)
	}
	if got[2].Value != "read-only" || got[2].Label != "只读" {
		t.Fatalf("沙箱 %+v", got[2])
	}
	call[map[string]bool](t, x.c, "composer.permission", map[string]any{"key": "approval_policy", "value": "never"})
	if m := x.waitCall(t, "conv.mode"); !strings.Contains(m.JSON(), `"value":"approval_policy=never,sandbox_mode=read-only"`) {
		t.Fatalf("发给核心的 %s", m.JSON())
	}
}

func TestComposerQueueAndUsage(t *testing.T) {
	x := openComposer(t, t.TempDir())
	if empty := composerOf(t, x.c).Usage; empty.ShowTotals || empty.ShowCacheRead || empty.ShowCacheWrite || empty.CacheHitRate != "" {
		t.Fatalf("空对话用量标志异常：%+v", empty)
	}
	x.push(t, `"busy":true,"queued":[{"uuid":"q1","text":"再  看看","images":[],"files":["/h/a.txt"],"wait_mode":"after_turn","can_cancel":false}],`+
		`"usage":{"context_tokens":50000,"context_window":200000,"fraction":0.25,"level":"normal","turns":[{"tokens":{"input":10,"output":5,"cache_read":0,"cache_write":0},"duration_ms":3000}],"total":{"input":10,"output":5,"cache_read":0,"cache_write":0}}`)
	fg := fullState(t, x.c).ForegroundChat()
	if fg == nil || fg.TurnActivity == nil || fg.TurnActivity.QueueNote != "等待整轮回复完成后发送" {
		t.Fatalf("after_turn turn_activity = %+v", fg)
	}
	if !fg.RawQueued.Set || len(fg.RawQueued.Value) != 1 ||
		fg.RawQueued.Value[0].WaitMode != "after_turn" ||
		fg.RawQueued.Value[0].CanCancel == nil || *fg.RawQueued.Value[0].CanCancel {
		t.Fatalf("raw_queued 未透传 wait_mode / can_cancel：%+v", fg.RawQueued)
	}
	got := fg.Composer.Value
	if len(got.Queued) != 1 || got.Queued[0].Preview != "再 看看" ||
		got.Queued[0].WaitMode != "after_turn" || got.Queued[0].CanCancel == nil || *got.Queued[0].CanCancel {
		t.Fatalf("排队 %+v", got.Queued)
	}
	rawQueuedJSON, err := json.Marshal(got.Queued)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(rawQueuedJSON), `"wait_mode":"after_turn"`) || !strings.Contains(string(rawQueuedJSON), `"can_cancel":false`) {
		t.Fatalf("composer.queued JSON 未保留 wait_mode/can_cancel：%s", rawQueuedJSON)
	}
	if got.Usage.Context == "" || len(got.Usage.Turns) != 1 || got.Usage.Turns[0].N != 1 || got.Usage.Turns[0].Duration == "" {
		t.Fatalf("用量 %+v", got.Usage)
	}
	if !got.Usage.ShowTotals || got.Usage.ShowCacheRead || got.Usage.ShowCacheWrite || got.Usage.CacheHitRate != "" {
		t.Fatalf("无缓存用量标志异常：%+v", got.Usage)
	}
	if got.Usage.Turns[0].Detail != "输入 10 · 输出 5" {
		t.Fatalf("无缓存单轮明细 = %q", got.Usage.Turns[0].Detail)
	}
	x.push(t, `"usage":{"context_tokens":50000,"context_window":200000,"fraction":0.25,"level":"normal",`+
		`"turns":[{"tokens":{"input":10,"output":5,"cache_read":0,"cache_write":0}},`+
		`{"tokens":{"input":0,"output":0,"cache_read":0,"cache_write":0}},`+
		`{"tokens":{"input":27,"output":10,"cache_read":973,"cache_write":0}}],`+
		`"total":{"input":37,"output":15,"cache_read":973,"cache_write":0}}`)
	cached := composerOf(t, x.c).Usage
	if !cached.ShowTotals || !cached.ShowCacheRead || cached.ShowCacheWrite || cached.CacheHitRate != "96.3%" {
		t.Fatalf("含缓存读用量标志异常：%+v", cached)
	}
	if len(cached.Turns) != 3 {
		t.Fatalf("turns = %d, want 3", len(cached.Turns))
	}
	if cached.Turns[0].Detail != "输入 27 · 缓存读 973（97.3%） · 输出 10" {
		t.Fatalf("最新轮明细 = %q", cached.Turns[0].Detail)
	}
	if cached.Turns[1].Detail != "" {
		t.Fatalf("0-token 轮明细应为空，得到 %q", cached.Turns[1].Detail)
	}
	if cached.Turns[2].Detail != "输入 10 · 缓存读 0 · 输出 5" {
		t.Fatalf("本轮无缓存读时明细 = %q", cached.Turns[2].Detail)
	}
	call[map[string]bool](t, x.c, "composer.steer", nil)
	x.waitCall(t, "conv.steer")
	call[map[string]bool](t, x.c, "composer.cancel", map[string]any{"uuid": "q1", "recall": true})
	if m := x.waitCall(t, "conv.cancel"); m.Str("uuid") != "q1" {
		t.Fatalf("撤回 %s", m.JSON())
	}
	call[map[string]bool](t, x.c, "composer.compact", nil)
	x.waitCall(t, "conv.compact")
}

func TestComposerUsageAutoCompactCapability(t *testing.T) {
	x := openComposer(t, t.TempDir())
	x.push(t, `"harness":"claude","usage":{"context_tokens":50000,"context_window":200000,"auto_compact":false,"compact_at":167000,"compact_fraction":0.835}`)
	got := composerOf(t, x.c).Usage
	if !got.AutoCompactOff || got.CompactAt != "" || got.CompactPercent != nil {
		t.Fatalf("Claude 关闭自动压缩时异常：%+v", got)
	}
	x.push(t, `"harness":"claude","usage":{"context_tokens":50000,"context_window":200000,"auto_compact":true,"compact_at":167000,"compact_fraction":0.835}`)
	got = composerOf(t, x.c).Usage
	if got.AutoCompactOff || got.CompactAt != "167K" || got.CompactPercent == nil || *got.CompactPercent != 83 {
		t.Fatalf("Claude 开启自动压缩时异常：%+v", got)
	}
	x.push(t, `"harness":"agy","usage":{"context_tokens":50000,"context_window":200000,"auto_compact":false,"compact_at":167000,"compact_fraction":0.835}`)
	got = composerOf(t, x.c).Usage
	if got.AutoCompactOff || got.CompactAt != "" || got.CompactPercent != nil {
		t.Fatalf("Antigravity auto_compact=false 时不应透出自动压缩字段：%+v", got)
	}
	x.push(t, `"harness":"agy","usage":{"context_tokens":50000,"context_window":200000,"auto_compact":true,"compact_at":167000,"compact_fraction":0.835}`)
	got = composerOf(t, x.c).Usage
	if got.AutoCompactOff || got.CompactAt != "" || got.CompactPercent != nil {
		t.Fatalf("Antigravity auto_compact=true 时不应透出自动压缩字段：%+v", got)
	}
}

func TestRecallTakenByChatTakeRecalled(t *testing.T) {
	x := openComposer(t, t.TempDir())
	const msg = `{"uuid":"q1","text":"再看看","images":[],"files":["/h/a.txt"]}`
	x.push(t, `"busy":true,"queued":[`+msg+`]`)
	call[map[string]bool](t, x.c, "composer.cancel", map[string]any{"uuid": "q1", "recall": true})
	x.waitCall(t, "conv.cancel")
	x.mu.Lock()
	x.recalled = msg
	x.mu.Unlock()
	x.push(t, `"queued":[],"recalled":`+msg)
	if fg := fullState(t, x.c).ForegroundChat(); fg == nil || fg.Recalled == nil {
		t.Fatalf("状态里没有撤回的那条：%+v", fg)
	}
	got := call[*coreapi.Message](t, x.c, "chat.take_recalled", nil)
	if got == nil || got.Text != "再看看" || !slices.Equal(got.Files, []string{"/h/a.txt"}) {
		t.Fatalf("chat.take_recalled 取到 %+v", got)
	}
}

func TestPrompts(t *testing.T) {
	c, _ := newCore(t)
	call[Prompts](t, c, "prompts.add", map[string]string{"text": "第一条"})
	got := call[Prompts](t, c, "prompts.add", map[string]any{"name": "二", "text": "第二条"})
	if len(got.List) != 2 || got.List[0].Title != "二" {
		t.Fatalf("清单 %+v", got.List)
	}
	raw, _ := json.Marshal(map[string]any{"text": " 第一条 ", "dedupe": true})
	if out := string(c.Call("prompts.add", raw)); !strings.Contains(out, "error") {
		t.Fatalf("重复的也加了 %s", out)
	}
	got = call[Prompts](t, c, "prompts.move", map[string]any{"id": got.List[0].ID, "delta": 1})
	if got.List[1].Name != "二" {
		t.Fatalf("挪了以后 %+v", got.List)
	}
	got = call[Prompts](t, c, "prompts.remove", map[string]any{"id": got.List[1].ID})
	if len(got.List) != 1 || !slices.ContainsFunc(got.List, func(p Prompt) bool { return p.Text == "第一条" }) {
		t.Fatalf("删了以后 %+v", got.List)
	}
}

func TestRowDraft(t *testing.T) {
	x := openComposer(t, t.TempDir())
	var w1, w2 func()
	x.c.Do(func() {
		b := x.c.drafts()
		w1 = b.SaveRecord(drafts.Draft{Key: "s1", Text: "改一下标题"}, nil)
		w2 = b.SaveRecord(drafts.Draft{Key: "s2", Text: "正在写的"}, nil)
	})
	if w1 != nil {
		w1()
	}
	if w2 != nil {
		w2()
	}
	var got1, got2, got3 string
	x.c.Do(func() {
		got1 = x.c.rowDraft("s1", "s2")
		got2 = x.c.rowDraft("s2", "s2")
		got3 = x.c.rowDraft("s3", "s2")
	})
	if !strings.Contains(got1, "改一下标题") || got2 != "" || got3 != "" {
		t.Fatalf("s1 %q，s2 %q，s3 %q", got1, got2, got3)
	}
}

func TestStateReadDoesNotLazyOpenDraftBook(t *testing.T) {
	x := openComposer(t, t.TempDir())
	_ = fullState(t, x.c)
	var bookNil bool
	x.c.Do(func() { bookNil = x.c.draftBook == nil })
	if !bookNil {
		t.Fatal("状态读后不应懒开草稿簿")
	}
}

func TestSwitchSessionFirstSnapshotRowDraft(t *testing.T) {
	x := openComposer(t, t.TempDir())
	id := fullState(t, x.c).Devices[0].ID
	x.d.Push(id, hostlink.SessionsUpdate{
		Full: true,
		Upsert: []hostlink.Session{
			{ID: "s1", Title: "一", Updated: 2},
			{ID: "s2", Title: "二", Updated: 1},
		},
	})
	x.c.Do(func() {})
	call[DraftsReply](t, x.c, "drafts.save", map[string]any{"key": "s1", "text": "草稿一", "at": 100})
	call[DraftsReply](t, x.c, "drafts.save", map[string]any{"key": "s2", "text": "草稿二", "at": 200})

	rowDraft := func(st State, sid string) string {
		for _, s := range st.Sessions {
			if s.ID == sid {
				return s.Draft
			}
		}
		t.Fatalf("会话列表缺少 %s：%+v", sid, st.Sessions)
		return ""
	}

	call[OpenReply](t, x.c, "open", map[string]string{"backend": id, "id": "s1"})
	until(t, x.c, x.changed, func() bool {
		ch := x.c.hub.Conv(x.c.hub.ForegroundID())
		return ch != nil && ch.Session.ID == "s1" && ch.Conv != nil
	})
	st1 := fullState(t, x.c)
	if got1, got2 := rowDraft(st1, "s1"), rowDraft(st1, "s2"); got1 != "" || got2 != "草稿二" {
		t.Fatalf("打开 s1 后首份快照草稿标记不对：s1=%q s2=%q", got1, got2)
	}

	call[OpenReply](t, x.c, "open", map[string]string{"backend": id, "id": "s2"})
	until(t, x.c, x.changed, func() bool {
		ch := x.c.hub.Conv(x.c.hub.ForegroundID())
		return ch != nil && ch.Session.ID == "s2" && ch.Conv != nil
	})
	st2 := fullState(t, x.c)
	if got1, got2 := rowDraft(st2, "s1"), rowDraft(st2, "s2"); got1 != "草稿一" || got2 != "" {
		t.Fatalf("切到 s2 后首份快照草稿标记不对：s1=%q s2=%q", got1, got2)
	}
}

func assertDraftImageBytes(t *testing.T, c *Core, id, want string) {
	t.Helper()
	got := call[DraftImageReply](t, c, "drafts.image", map[string]string{"id": id})
	raw, err := base64.StdEncoding.DecodeString(got.Data)
	if err != nil || string(raw) != want {
		t.Fatalf("drafts.image(%q) = %q (%v), want %q", id, raw, err, want)
	}
}

func TestDraftSaveOmitsExistingImageDataAndRekeyPreservesImages(t *testing.T) {
	dir := t.TempDir()
	x := openComposer(t, dir)
	img1 := base64.StdEncoding.EncodeToString([]byte("first-png"))
	img2 := base64.StdEncoding.EncodeToString([]byte("second-jpg"))

	call[DraftsReply](t, x.c, "drafts.save", map[string]any{
		"key":  drafts.NewKey,
		"text": "第一版",
		"images": []map[string]any{
			{"id": "img-1", "type": "image/png", "bytes": 9, "data": img1},
		},
		"at": 100,
	})
	assertDraftImageBytes(t, x.c, "img-1", "first-png")

	reply := call[DraftsReply](t, x.c, "drafts.save", map[string]any{
		"key":  drafts.NewKey,
		"text": "第二版",
		"images": []map[string]any{
			{"id": "img-1", "type": "image/png", "bytes": 9},
			{"id": "img-2", "type": "image/jpeg", "bytes": 10, "data": img2},
		},
		"at": 200,
	})
	if len(reply.Drafts) != 1 || len(reply.Drafts[0].Images) != 2 {
		t.Fatalf("增量存图返回异常：%+v", reply.Drafts)
	}
	assertDraftImageBytes(t, x.c, "img-1", "first-png")
	assertDraftImageBytes(t, x.c, "img-2", "second-jpg")

	rekeyed := call[DraftsReply](t, x.c, "drafts.rekey", map[string]string{"from": drafts.NewKey, "to": "s-rekey"})
	if len(rekeyed.Drafts) != 1 || rekeyed.Drafts[0].Key != "s-rekey" || len(rekeyed.Drafts[0].Images) != 2 {
		t.Fatalf("rekey 返回异常：%+v", rekeyed.Drafts)
	}
	assertDraftImageBytes(t, x.c, "img-1", "first-png")
	assertDraftImageBytes(t, x.c, "img-2", "second-jpg")

	call[DraftsReply](t, x.c, "drafts.save", map[string]any{
		"key":  "s-rekey",
		"text": "只留第二张",
		"images": []map[string]any{
			{"id": "img-2", "type": "image/jpeg", "bytes": 10},
		},
		"at": 300,
	})
	if _, err := os.Stat(filepath.Join(dir, "drafts", "img-1")); !os.IsNotExist(err) {
		t.Fatalf("删掉 img-1 后磁盘文件应已清理：%v", err)
	}
	assertDraftImageBytes(t, x.c, "img-2", "second-jpg")
}

type parallelCheckPathDevices struct {
	*hubtest.Devices
	mu       sync.Mutex
	inFlight int
	bothIn   chan struct{}
	once     sync.Once
	errPath  string
}

func (d *parallelCheckPathDevices) CheckPath(h sshlink.Host, path string) (hostlink.PathKind, error) {
	if path == "/a" || path == "/b" {
		d.mu.Lock()
		d.inFlight++
		if d.inFlight >= 2 {
			d.once.Do(func() { close(d.bothIn) })
		}
		d.mu.Unlock()
		select {
		case <-d.bothIn:
		case <-time.After(2 * time.Second):
			return hostlink.PathUnknown, errors.New("paths were not checked concurrently")
		}
	}
	if path == d.errPath {
		return hostlink.PathUnknown, errors.New("boom")
	}
	return d.Devices.CheckPath(h, path)
}

func TestComposerCheckPathsParallelPreservesOrder(t *testing.T) {
	s, err := settings.Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	base := hubtest.NewDevices()
	base.Paths = map[string]hostlink.PathKind{
		"/a": hostlink.PathFile,
		"/b": hostlink.PathFolder,
		"/c": hostlink.PathDenied,
	}
	pd := &parallelCheckPathDevices{
		Devices: base,
		bothIn:  make(chan struct{}),
		errPath: "/err",
	}
	c := New(s, hub.Ports{Conn: base, Files: pd}, nil)
	t.Cleanup(c.Close)
	c.Do(c.hub.Start)

	id := addBareDevice(t, c)
	single := call[ComposerCheckPathsReply](t, c, "composer.check_paths", map[string]any{
		"backend": id,
		"paths":   []string{"/c"},
	})
	if !slices.Equal(single.Kinds, []string{"denied"}) {
		t.Fatalf("single check_paths = %v, want [denied]", single.Kinds)
	}

	multi := call[ComposerCheckPathsReply](t, c, "composer.check_paths", map[string]any{
		"backend": id,
		"paths":   []string{"/a", "/b", "/missing", "/err", "/c"},
	})
	want := []string{"file", "folder", "missing", "unknown", "denied"}
	if !slices.Equal(multi.Kinds, want) {
		t.Fatalf("multi check_paths = %v, want %v", multi.Kinds, want)
	}
}

func TestClearedDraftStaysClearedAfterState(t *testing.T) {
	dir := t.TempDir()
	x := openComposer(t, dir)
	call[DraftsReply](t, x.c, "drafts.save", map[string]any{"key": drafts.NewKey, "text": "写了一半", "at": 100})
	y := openComposer(t, dir)
	if got := call[DraftsReply](t, y.c, "drafts.list", nil); len(got.Drafts) != 1 || got.Drafts[0].Text != "写了一半" {
		t.Fatalf("重开后的草稿：%+v", got.Drafts)
	}
	_ = fullState(t, y.c)
	if got := call[DraftsReply](t, y.c, "drafts.save", map[string]any{"key": drafts.NewKey, "text": "", "at": 200}); len(got.Drafts) != 0 {
		t.Fatalf("清空后还有草稿：%+v", got.Drafts)
	}
	_ = fullState(t, y.c)
	flushDrafts(y.c)
	if got := call[DraftsReply](t, y.c, "drafts.list", nil); len(got.Drafts) != 0 {
		t.Fatalf("取过状态后草稿又回来了：%+v", got.Drafts)
	}
}

func TestDraftFromUIKeepsImagesWhenConversationGetsSession(t *testing.T) {
	x := openComposer(t, t.TempDir())
	_ = fullState(t, x.c)
	call[DraftsReply](t, x.c, "drafts.save", map[string]any{
		"key": drafts.NewKey, "text": "带图的草稿", "at": 100,
		"images": []map[string]any{{"id": "img-1", "type": "image/png", "bytes": 3, "data": base64.StdEncoding.EncodeToString([]byte("abc"))}},
	})
	x.push(t, `"session":"s1"`)
	until(t, x.c, x.changed, func() bool {
		ch := x.c.hub.Conv(x.c.hub.ForegroundID())
		return ch != nil && ch.Conv != nil && ch.Conv.State().Session == "s1"
	})
	_ = fullState(t, x.c)
	if got := call[DraftsReply](t, x.c, "drafts.list", nil); len(got.Drafts) != 1 || got.Drafts[0].Key != drafts.NewKey || len(got.Drafts[0].Images) != 1 {
		t.Fatalf("拿到会话号后、界面改记之前的草稿：%+v", got.Drafts)
	}
	call[DraftsReply](t, x.c, "drafts.rekey", map[string]string{"from": drafts.NewKey, "to": "s1"})
	_ = fullState(t, x.c)
	flushDrafts(x.c)
	got := call[DraftsReply](t, x.c, "drafts.list", nil)
	if len(got.Drafts) != 1 || got.Drafts[0].Key != "s1" || got.Drafts[0].Text != "带图的草稿" || len(got.Drafts[0].Images) != 1 || got.Drafts[0].Images[0].ID != "img-1" {
		t.Fatalf("改记后的草稿：%+v", got.Drafts)
	}
	assertDraftImageBytes(t, x.c, "img-1", "abc")
}

func TestDraftsAndComposerRoutesReturnErrorAfterClose(t *testing.T) {
	c, _ := newCore(t)
	c.Close()
	cases := []struct {
		method string
		params any
	}{
		{"drafts.image", map[string]string{"id": "img1"}},
		{"drafts.save", map[string]any{"key": "s1", "text": "x"}},
		{"drafts.rekey", map[string]string{"from": "a", "to": "b"}},
		{"drafts.forget", map[string]any{"keys": []string{"s1"}}},
		{"composer.upload", map[string]any{"backend": "local", "local": "/tmp/a", "name": "a"}},
		{"composer.remove_upload", map[string]string{"backend": "local", "path": "/tmp/a"}},
		{"composer.check_paths", map[string]any{"backend": "local", "paths": []string{"/tmp/a"}}},
		{"core", map[string]any{"backend": "r-1", "method": "storage.report"}},
		{"device.setcwd", map[string]string{"id": "r-1", "cwd": "/tmp"}},
		{"bg.open_and_send", map[string]string{"backend": "r-1", "text": "x"}},
	}
	for _, tc := range cases {
		var gotErr error
		raw, _ := json.Marshal(tc.params)
		c.CallValueWith(tc.method, raw, func(_ any, err error) { gotErr = err })
		if gotErr == nil || strings.Contains(gotErr.Error(), "panic") {
			t.Errorf("%s 在 Core.Close() 后应返回错误，不能 panic：%v", tc.method, gotErr)
		}
	}
}

func TestModelTokensDropClosedConversations(t *testing.T) {
	x := openComposer(t, t.TempDir())
	var first string
	x.c.Do(func() { first = x.c.hub.ForegroundID() })
	composerOf(t, x.c)
	has := func(id string) bool {
		var ok bool
		x.c.Do(func() { _, ok = x.c.modelTokens[id] })
		return ok
	}
	if !has(first) {
		t.Fatalf("算过输入栏却没有 %s 的模型来源标记", first)
	}
	call[map[string]any](t, x.c, "close", nil)
	id := fullState(t, x.c).Devices[0].ID
	call[OpenReply](t, x.c, "new", map[string]string{"backend": id})
	var second string
	until(t, x.c, x.changed, func() bool {
		ch := x.c.hub.Conv(x.c.hub.ForegroundID())
		if ch == nil || ch.Conv == nil {
			return false
		}
		second = ch.ConvID
		return true
	})
	composerOf(t, x.c)
	if second == first || has(first) || !has(second) {
		t.Fatalf("关掉 %s、开了 %s 以后的模型来源标记：%v", first, second, x.c.modelTokens)
	}
}

func flushDrafts(c *Core) {
	var wait func()
	c.Do(func() {
		if c.draftBook != nil {
			wait = c.draftBook.FlushAsync(nil)
		}
	})
	if wait != nil {
		wait()
	}
}
