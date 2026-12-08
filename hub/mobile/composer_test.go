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
	comp "github.com/dzshzx/Zeta/hub/composer"
	"github.com/dzshzx/Zeta/hub/hubtest"
	"github.com/dzshzx/Zeta/hub/settings"
)

// composerChat 在设置目录 dir 上起核心、加一台假设备、开一个新对话；answer 先看每个请求（返回 handled 为假时照默认答）。
// 答 config.models.read 一份没有中转的目录。返回核心、假设备、变化通道、对话名（conv）。
type composerChat struct {
	c       *Core
	d       *hubtest.Devices
	changed chan struct{}
	link    *hubtest.ChatLink
	mu      sync.Mutex
	conv    string
	calls   []hubtest.Call
	// recalled 是假核心里撤回放回输入框、还没取走的那条（JSON）：conv.take_recalled 取走一次后清空，并推 recalled 为空。
	recalled string
	// takeGate 不为空时，conv.take_recalled 取走那条以后等它关掉才答（测取到一半时又来一条）。
	takeGate chan struct{}
}

func openComposer(t *testing.T, dir string) *composerChat {
	t.Helper()
	return openComposerWith(t, dir, false)
}

// openAndroidComposer 同 openComposer，核心照 Android 的起法：草稿归界面管（Config.UIDrafts）。
func openAndroidComposer(t *testing.T, dir string) *composerChat {
	t.Helper()
	return openComposerWith(t, dir, true)
}

func openComposerWith(t *testing.T, dir string, uiDrafts bool) *composerChat {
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
	x.c.uiDrafts = uiDrafts
	// 收尾时停掉核心：定好的草稿存盘不再在测试结束、临时目录删掉以后才写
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
				gate := x.takeGate
				x.takeGate = nil
				x.mu.Unlock()
				l.Push(`{"type":"conv.state","conv":"` + call.Conv() + `","recalled":null}`)
				if gate != nil {
					<-gate
				}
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

// push 推一行 conv.state 的增量。
func (x *composerChat) push(t *testing.T, fields string) {
	t.Helper()
	x.mu.Lock()
	conv := x.conv
	x.mu.Unlock()
	x.link.Push(`{"type":"conv.state","conv":"` + conv + `",` + fields + `}`)
	x.c.Do(func() {})
}

// waitCall 等到发过方法 method 的请求，答最后一个。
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

// 新对话的草稿存盘，换一个核心（重开 App）再开新对话时放回来，rev 变了。
func TestComposerDraftSurvivesRestart(t *testing.T) {
	dir := t.TempDir()
	x := openComposer(t, dir)
	before := composerOf(t, x.c).Rev
	call[SlashView](t, x.c, "composer.draft", map[string]any{"text": "没写完的话", "caret": 5})
	call[map[string]bool](t, x.c, "composer.flush", nil)
	if _, err := os.Stat(filepath.Join(dir, "zeta_drafts.json")); err != nil {
		t.Fatal(err)
	}
	y := openComposer(t, dir)
	got := composerOf(t, y.c)
	if got.Text != "没写完的话" || got.Rev == before {
		t.Fatalf("恢复的草稿 %q rev %d", got.Text, got.Rev)
	}
}

// 传好了、还没发就移除的附件：设备上那份删掉。
func TestComposerRemoveDeletesUploaded(t *testing.T) {
	x := openComposer(t, t.TempDir())
	file := filepath.Join(t.TempDir(), "a.txt")
	if err := os.WriteFile(file, []byte("hello"), 0o600); err != nil {
		t.Fatal(err)
	}
	call[map[string]bool](t, x.c, "composer.attach", map[string]any{"files": []map[string]string{{"path": file}}})
	until(t, x.c, x.changed, func() bool { return !x.c.iosComp().att.Uploading() })
	got := composerOf(t, x.c)
	if len(got.Attachments) != 1 {
		t.Fatalf("附件 %+v", got.Attachments)
	}
	call[map[string]bool](t, x.c, "composer.remove", map[string]int{"id": got.Attachments[0].ID})
	if removed := x.d.WaitRemoved(1); len(removed) != 1 || !strings.HasSuffix(removed[0], "/a.txt") {
		t.Fatalf("删掉的 %v", removed)
	}
	if left := composerOf(t, x.c).Attachments; len(left) != 0 {
		t.Fatalf("输入栏里还有 %+v", left)
	}
}

// 选的文件传到设备上，图片另有缩略图；发消息时带上传好的路径，之后输入栏空了。
func TestComposerAttachAndSend(t *testing.T) {
	x := openComposer(t, t.TempDir())
	dir := t.TempDir()
	file := filepath.Join(dir, "a.txt")
	if err := os.WriteFile(file, []byte("hello"), 0o600); err != nil {
		t.Fatal(err)
	}
	call[map[string]bool](t, x.c, "composer.attach", map[string]any{"files": []map[string]string{
		{"path": file}, {"path": filepath.Join(dir, "missing.txt")}}})
	until(t, x.c, x.changed, func() bool { return !x.c.iosComp().att.Uploading() })
	got := composerOf(t, x.c)
	if len(got.Attachments) != 1 || got.Attachments[0].Name != "a.txt" || got.Attachments[0].Uploading || len(got.Problems) != 1 {
		t.Fatalf("附件 %+v，问题 %v", got.Attachments, got.Problems)
	}
	call[map[string]bool](t, x.c, "composer.problems", nil)
	sent := call[map[string]bool](t, x.c, "composer.send", map[string]string{"text": "看看"})
	if !sent["sent"] {
		t.Fatal("没发")
	}
	send := x.waitCall(t, "conv.send")
	files := send.Strs("files")
	if send.Str("text") != "看看" || len(files) != 1 || !strings.HasSuffix(files[0], "/a.txt") {
		t.Fatalf("发的 %s", send.JSON())
	}
	if got := composerOf(t, x.c); len(got.Attachments) != 0 || len(got.Problems) != 0 {
		t.Fatalf("发完还有 %+v", got)
	}
}

// 打 / 时让核心起进程、列核心报的命令和 Zeta 的两条设置命令；选了只换掉那个词。
func TestComposerSlash(t *testing.T) {
	x := openComposer(t, t.TempDir())
	x.push(t, `"commands":[{"name":"compact","description":"压缩"},{"name":"clear"}]`)
	got := call[SlashView](t, x.c, "composer.draft", map[string]any{"text": "先 /co", "caret": 5})
	if len(got.Commands) != 2 || got.Commands[0].Name != "compact" || got.Commands[1].Name != "config" {
		t.Fatalf("提示 %+v", got.Commands)
	}
	x.waitCall(t, "conv.prepare")
	done := call[Completed](t, x.c, "composer.complete", map[string]any{"text": "先 /co", "caret": 5, "name": "compact"})
	if done.Text != "先 /compact " || done.Caret != 11 {
		t.Fatalf("补全 %+v", done)
	}
	if got := call[SlashView](t, x.c, "composer.draft", map[string]any{"text": "a/co", "caret": 4}); len(got.Commands) != 0 {
		t.Fatalf("紧挨着字也提示了 %+v", got.Commands)
	}
}

func TestComposerCodexDollarSkill(t *testing.T) {
	x := openComposer(t, t.TempDir())
	x.push(t, `"harness":"codex","process":true,"commands":[{"name":"compact","description":"压缩"},{"name":"grill-me","description":"追问","kind":"skill"}]`)
	got := call[SlashView](t, x.c, "composer.draft", map[string]any{"text": "先 $gr", "caret": 5})
	if got.Trigger != "$" || len(got.Commands) != 1 || got.Commands[0].Name != "grill-me" {
		t.Fatalf("Codex $ 提示 %+v", got)
	}
	done := call[Completed](t, x.c, "composer.complete", map[string]any{"text": "先 $gr", "caret": 5, "name": "grill-me"})
	if done.Text != "先 $grill-me " || done.Caret != 12 {
		t.Fatalf("Codex $ 补全 %+v", done)
	}
}

// Android 模式（UIDrafts=true）：composer.suggest / composer.complete / composer.settings_command 走中枢共享逻辑且不改草稿。
func TestComposerUIDraftsSlashAndSettingsRoutes(t *testing.T) {
	x := openAndroidComposer(t, t.TempDir())
	x.push(t, `"commands":[{"name":"compact","description":"压缩"},{"name":"clear"}]`)
	convID := x.c.hub.ForegroundID()

	// 1. 进程未启动时打 /co：返回 typing=true、can_prepare=true、优先前缀匹配并追加 /config、/permissions。
	view := call[SlashView](t, x.c, "composer.suggest", map[string]any{
		"conv_id": convID, "text": "先 /co", "caret": 5, "allow_settings": true,
	})
	if !view.Typing || !view.CanPrepare || view.Trigger != "/" {
		t.Fatalf("UIDrafts suggest 元信息不对：%+v", view)
	}
	if len(view.Commands) != 2 || view.Commands[0].Name != "compact" || view.Commands[1].Name != "config" {
		t.Fatalf("UIDrafts suggest 列表不对：%+v", view.Commands)
	}

	// 越界光标不提示。
	oob := call[SlashView](t, x.c, "composer.suggest", map[string]any{
		"conv_id": convID, "text": "/c", "caret": 3, "allow_settings": true,
	})
	if oob.Typing || len(oob.Commands) != 0 {
		t.Fatalf("越界光标不应提示：%+v", oob)
	}

	// 2. 补全（含 emoji 代理对 UTF-16 光标）。
	done := call[Completed](t, x.c, "composer.complete", map[string]any{
		"conv_id": convID, "text": "😀 /co", "caret": 6, "name": "compact",
	})
	if done.Text != "😀 /compact " || done.Caret != 12 {
		t.Fatalf("UIDrafts complete 不对：%+v", done)
	}

	// 3. 设置命令判定（Claude 含 /permissions，编辑态不拦截）。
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

	// 4. 切 Codex 且进程存活：can_prepare=false，不支持 /permissions，支持 $ 仅提示技能。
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

	// 5. 前台已有 Codex 对话时，未绑定 conv_id 的外部对话传显式 harness/commands 不得串用前台会话。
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

// 单独发 /config、/permissions 不发给 Claude Code，答要打开的页；输入框的字清掉。
func TestComposerSettingsCommands(t *testing.T) {
	x := openComposer(t, t.TempDir())
	for text, want := range map[string]string{" /config ": "config", "/permissions": "permissions"} {
		call[SlashView](t, x.c, "composer.draft", map[string]any{"text": text, "caret": 0})
		got := call[Sent](t, x.c, "composer.send", map[string]string{"text": text})
		if !got.Sent || got.Open != want {
			t.Fatalf("%q：%+v", text, got)
		}
		if c := composerOf(t, x.c); c.Text != "" {
			t.Fatalf("字还在 %q", c.Text)
		}
	}
	if got := call[Sent](t, x.c, "composer.send", map[string]string{"text": "/config 看看"}); !got.Sent || got.Open != "" {
		t.Fatalf("带参数的照常发 %+v", got)
	}
	if send := x.waitCall(t, "conv.send"); send.Str("text") != "/config 看看" {
		t.Fatalf("发的 %s", send.JSON())
	}
}

// 单独发 /exit、/quit：已结束时不发消息、空闲时直接结束进程、进行中（回答/等确认/后台任务/协同成员）时返回本地化确认框文案。
func TestComposerExitCommand(t *testing.T) {
	x := openComposer(t, t.TempDir())
	// 1. 进程未运行：清空输入，不发 conv.send 也不发 conv.end
	if got := call[Sent](t, x.c, "composer.send", map[string]string{"text": "/exit"}); !got.Sent || got.Confirm != nil {
		t.Fatalf("未运行时 /exit：%+v", got)
	}
	if calls := x.sentMethods("conv.send", "conv.end"); len(calls) != 0 {
		t.Fatalf("未运行时不应发核心请求：%v", calls)
	}

	// 2. 空闲进程：直接结束（conv.end），不弹确认
	x.push(t, `"process":true,"busy":false`)
	until(t, x.c, x.changed, func() bool { return x.c.hub.Conv(x.c.hub.ForegroundID()).Conv.State().Process })
	if got := call[Sent](t, x.c, "composer.send", map[string]string{"text": " /quit \n"}); !got.Sent || got.Confirm != nil {
		t.Fatalf("空闲时 /quit：%+v", got)
	}
	x.waitCall(t, "conv.end")

	// 3. 回答中 / 协同成员工作中：返回确认信息，不直接发 conv.end
	beforeEnd := len(x.sentMethods("conv.end"))
	x.push(t, `"process":true,"busy":true`)
	until(t, x.c, x.changed, func() bool { return x.c.hub.Conv(x.c.hub.ForegroundID()).Conv.State().Busy })
	if got := call[Sent](t, x.c, "composer.send", map[string]string{"text": "/exit"}); !got.Sent || got.Confirm == nil || got.Confirm.Title == "" || got.Confirm.Summary == "" || got.Confirm.Button == "" {
		t.Fatalf("回答中 /exit 应返回确认信息：%+v", got)
	}
	x.push(t, `"process":true,"busy":false,"swarm":{"title":"协同","workingCount":1,"members":[]}`)
	until(t, x.c, x.changed, func() bool {
		st := x.c.hub.Conv(x.c.hub.ForegroundID()).Conv.State()
		return !st.Busy && st.Swarm != nil && st.Swarm.WorkingCount == 1
	})
	if got := call[Sent](t, x.c, "composer.send", map[string]string{"text": "/exit"}); !got.Sent || got.Confirm == nil || got.Confirm.Summary == "" {
		t.Fatalf("协同成员工作中 /exit 应返回确认信息：%+v", got)
	}
	if got := len(x.sentMethods("conv.end")); got != beforeEnd {
		t.Fatalf("确认前不应再发 conv.end：before=%d after=%d", beforeEnd, got)
	}

	// 4. 有未完成上传或待发附件时，/exit 不应绕过附件拦截直接结束
	x.push(t, `"process":true,"busy":false,"swarm":null`)
	until(t, x.c, x.changed, func() bool {
		st := x.c.hub.Conv(x.c.hub.ForegroundID()).Conv.State()
		return st.Process && !st.Busy && st.Swarm == nil
	})
	x.c.Do(func() {
		x.c.iosComp().att.Files = append(x.c.iosComp().att.Files, &comp.QueuedFile{Name: "up.txt"})
	})
	if got := call[Sent](t, x.c, "composer.send", map[string]string{"text": "/exit"}); got.Sent || got.Confirm != nil {
		t.Fatalf("附件上传中 /exit 应被拦住：%+v", got)
	}
	if got := len(x.sentMethods("conv.end")); got != beforeEnd {
		t.Fatalf("附件上传中不应发 conv.end：before=%d after=%d", beforeEnd, got)
	}
}

func (x *composerChat) sentMethods(methods ...string) []string {
	x.mu.Lock()
	defer x.mu.Unlock()
	var out []string
	for _, c := range x.calls {
		if slices.Contains(methods, c.Method) {
			out = append(out, c.Method)
		}
	}
	return out
}

// 模型菜单：Claude Code 报的清单分两层；选模型、思考强度、权限模式各发给核心。
func TestComposerModelsAndChoices(t *testing.T) {
	x := openComposer(t, t.TempDir())
	x.push(t, `"process":true,"models":[{"value":"default","displayName":"Default"},{"value":"opus","resolvedModel":"claude-opus-5-5"},`+
		`{"value":"claude-opus-4-6"}],"mode":{"user":"","process":"plan"}`)
	composerOf(t, x.c) // 头一次画输入栏时去读模型目录
	until(t, x.c, x.changed, func() bool {
		ch := x.c.hub.Conv(x.c.hub.ForegroundID())
		if ch == nil {
			return false
		}
		s := x.c.hub.CachedModelSource(ch.Backend, "")
		return s != nil && s.Ready()
	})
	got := composerOf(t, x.c)
	if !got.Model.Available || !got.Model.Harness || len(got.Model.Latest) != 1 || got.Model.Latest[0].Value != "opus" ||
		len(got.Model.Older) != 1 || got.Mode != "plan" || len(got.Modes) != 6 {
		t.Fatalf("模型 %+v 模式 %q", got.Model, got.Mode)
	}
	call[map[string]bool](t, x.c, "composer.model", map[string]any{"value": "opus"})
	if m := x.waitCall(t, "conv.model"); !strings.Contains(m.JSON(), `"value":"opus"`) {
		t.Fatalf("模型 %s", m.JSON())
	}
	call[map[string]bool](t, x.c, "composer.effort", map[string]any{"value": nil})
	x.waitCall(t, "conv.effort")
	call[map[string]bool](t, x.c, "composer.mode", map[string]any{"value": "auto"})
	x.waitCall(t, "conv.mode")
	if got.AllowAll != nil {
		t.Fatalf("Claude Code 对话不该有本对话全部放行：%+v", got.AllowAll)
	}
}

// Antigravity 对话：模式只有四种，另带本对话全部放行（开、锁定），切换只发 composer.set_allow_all；未选模式时按钮文案由中枢给。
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

// 排队的消息显示出来，能插话、撤回；用量写成给人看的。
func TestComposerQueueAndUsage(t *testing.T) {
	x := openComposer(t, t.TempDir())
	// 空对话不显示累计一节
	if empty := composerOf(t, x.c).Usage; empty.ShowTotals || empty.ShowCacheRead || empty.ShowCacheWrite || empty.CacheHitRate != "" {
		t.Fatalf("空对话用量标志异常：%+v", empty)
	}
	x.push(t, `"busy":true,"queued":[{"uuid":"q1","text":"再  看看","images":[],"files":["/h/a.txt"]}],`+
		`"usage":{"context_tokens":50000,"context_window":200000,"fraction":0.25,"level":"normal","turns":[{"tokens":{"input":10,"output":5,"cache_read":0,"cache_write":0},"duration_ms":3000}],"total":{"input":10,"output":5,"cache_read":0,"cache_write":0}}`)
	got := composerOf(t, x.c)
	if len(got.Queued) != 1 || got.Queued[0].Preview != "再 看看" || got.Queued[0].Extra != 1 {
		t.Fatalf("排队 %+v", got.Queued)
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
	// 有缓存读、无缓存写时显示缓存率与缓存读分项，同时覆盖 0-token 轮次 detail 为空与缓存读为 0 轮次不带括号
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
	if cached.Turns[0].Detail != "输入 27 · 缓存读 973 (97.3%) · 输出 10" {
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

// 用量里的自动压缩关闭状态和自动压缩点按工具的 Caps.AutoCompact 过滤：不支持自动压缩的工具（如 agy）不下发这两项。
func TestComposerUsageAutoCompactCapability(t *testing.T) {
	x := openComposer(t, t.TempDir())
	// Claude 支持自动压缩：关闭时标记 auto_compact_off 且不填压缩点；开启时填压缩点与比例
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
	// Antigravity 不支持自动压缩：无论 auto_compact 开关如何都不标记关闭、不填压缩点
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

// 点排队的消息撤回到输入框，Android 的输入框自己管字：核心推来 recalled 以后界面照常取状态，再经 chat.take_recalled
// 取到这一条。取状态不能顺手把它取走放进中枢输入栏，否则 Android 取到的是空的，这条从排队条消失、输入框里也没有。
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

// 输入框的字归中枢管的端（iOS）：看到 recalled 时请求 composer.take_recalled，这条的字和附件放回中枢输入栏，rev 变了。
func TestComposerTakeRecalledPutsBack(t *testing.T) {
	x := openComposer(t, t.TempDir())
	const msg = `{"uuid":"q1","text":"再看看","images":[],"files":["/h/a.txt"]}`
	x.mu.Lock()
	x.recalled = msg
	x.mu.Unlock()
	x.push(t, `"queued":[],"recalled":`+msg)
	before := composerOf(t, x.c)
	if before.Text != "" {
		t.Fatalf("没请求就放回了输入栏：%q", before.Text)
	}
	call[map[string]bool](t, x.c, "composer.take_recalled", nil)
	for {
		got := composerOf(t, x.c)
		if got.Text == "再看看" && got.Rev != before.Rev && len(got.Attachments) == 1 {
			return
		}
		<-x.changed
	}
}

// 取第一条撤回的还没答回来时又撤回了一条：界面为第二条发的请求碰上正在取、没取成，第一条答回来以后中枢接着把第二条也取进输入栏。
func TestComposerTakeRecalledPicksUpNextOne(t *testing.T) {
	x := openComposer(t, t.TempDir())
	const first = `{"uuid":"q1","text":"第一条","images":[],"files":[]}`
	const second = `{"uuid":"q2","text":"第二条","images":[],"files":[]}`
	gate := make(chan struct{})
	x.mu.Lock()
	x.recalled, x.takeGate = first, gate
	x.mu.Unlock()
	x.push(t, `"queued":[],"recalled":`+first)
	firstDone := make(chan string, 1)
	go func() { firstDone <- failure(x.c, "composer.take_recalled", "{}") }()
	x.waitCall(t, "conv.take_recalled")
	// 假核心取走第一条时推的「没有了」先到，第二条才不会被它盖掉
	until(t, x.c, x.changed, func() bool { return x.c.hub.Conv(x.c.hub.ForegroundID()).Conv.State().Recalled == nil })
	x.mu.Lock()
	x.recalled = second
	x.mu.Unlock()
	x.push(t, `"recalled":`+second)
	// 界面是在状态里看到第二条才请求的
	until(t, x.c, x.changed, func() bool {
		r := x.c.hub.Conv(x.c.hub.ForegroundID()).Conv.State().Recalled
		return r != nil && r.UUID == "q2"
	})
	call[map[string]bool](t, x.c, "composer.take_recalled", nil)
	close(gate)
	if why := <-firstDone; why != "" {
		t.Fatalf("first composer.take_recalled failed: %s", why)
	}
	for {
		if got := composerOf(t, x.c).Text; strings.Contains(got, "第一条") && strings.Contains(got, "第二条") {
			return
		}
		<-x.changed
	}
}

// 常用指令：加在最前面、同样内容的收藏不重复、能挪、能删。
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

// 会话行上的草稿：存着草稿的会话答一行预览；输入栏正跟着的那个、没存草稿的不标。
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

// UIDrafts=true 时，状态读路径不懒打开 zeta_drafts.json，也绝不挂载 iosComposer。
func TestUIDraftsStateReadDoesNotLazyOpenDraftBook(t *testing.T) {
	x := openAndroidComposer(t, t.TempDir())
	_ = fullState(t, x.c)
	var bookNil, iosNil bool
	x.c.Do(func() {
		bookNil = x.c.draftBook == nil
		iosNil = x.c.ios == nil
	})
	if !bookNil || !iosNil {
		t.Fatalf("UIDrafts=true 状态读后不应懒开草稿簿或挂载 iosComposer: bookNil=%v iosNil=%v", bookNil, iosNil)
	}
}

// 从一个有草稿的会话切到另一个有草稿的会话时，首份状态快照里会话列表的草稿标记应立即按新对话计算：
// 上一个会话标出草稿，当前打开的会话不标。
func TestSwitchSessionFirstSnapshotRowDraft(t *testing.T) {
	for _, tc := range []struct {
		name     string
		uiDrafts bool
	}{
		{name: "composer", uiDrafts: false},
		{name: "ui_drafts", uiDrafts: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			x := openComposerWith(t, t.TempDir(), tc.uiDrafts)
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
			fg2 := st2.ForegroundChat()
			if !tc.uiDrafts && (fg2 == nil || fg2.Composer.Value == nil || fg2.Composer.Value.Text != "草稿二") {
				t.Fatalf("切到 s2 后输入栏未恢复草稿：%+v", fg2)
			}
		})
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

// drafts.save 省略已保存图片的 data 时保留既有磁盘图片，新增图片写入磁盘，删掉某图 id 同步清理磁盘文件，rekey 后图片保留。
func TestDraftSaveOmitsExistingImageDataAndRekeyPreservesImages(t *testing.T) {
	dir := t.TempDir()
	x := openComposer(t, dir)
	img1 := base64.StdEncoding.EncodeToString([]byte("first-png"))
	img2 := base64.StdEncoding.EncodeToString([]byte("second-jpg"))

	// 1. 首次存图带 data
	call[DraftsReply](t, x.c, "drafts.save", map[string]any{
		"key":  drafts.NewKey,
		"text": "第一版",
		"images": []map[string]any{
			{"id": "img-1", "type": "image/png", "bytes": 9, "data": img1},
		},
		"at": 100,
	})
	assertDraftImageBytes(t, x.c, "img-1", "first-png")

	// 2. 二次修改文字 + 新增 img-2，对已保存的 img-1 省略 data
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

	// 3. rekey 后两张磁盘图片继续保留
	rekeyed := call[DraftsReply](t, x.c, "drafts.rekey", map[string]string{"from": drafts.NewKey, "to": "s-rekey"})
	if len(rekeyed.Drafts) != 1 || rekeyed.Drafts[0].Key != "s-rekey" || len(rekeyed.Drafts[0].Images) != 2 {
		t.Fatalf("rekey 返回异常：%+v", rekeyed.Drafts)
	}
	assertDraftImageBytes(t, x.c, "img-1", "first-png")
	assertDraftImageBytes(t, x.c, "img-2", "second-jpg")

	// 4. 删掉 img-1（仅保留 img-2 且省略 data）：img-1 磁盘文件清理，img-2 完好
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
	c := New(s, hub.Ports{Conn: base, Files: pd, Local: base}, nil)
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

// Android 的输入框自己管字（UIDrafts）：存着草稿的对话重开以后，界面把草稿清空，中枢再算状态不能照存着的字把草稿写回来。
func TestClearedDraftStaysClearedAfterState(t *testing.T) {
	dir := t.TempDir()
	x := openAndroidComposer(t, dir)
	call[DraftsReply](t, x.c, "drafts.save", map[string]any{"key": drafts.NewKey, "text": "写了一半", "at": 100})
	// 重开 App，再开新对话：存着的那条在
	y := openAndroidComposer(t, dir)
	if got := call[DraftsReply](t, y.c, "drafts.list", nil); len(got.Drafts) != 1 || got.Drafts[0].Text != "写了一半" {
		t.Fatalf("重开后的草稿：%+v", got.Drafts)
	}
	_ = fullState(t, y.c)
	if got := call[DraftsReply](t, y.c, "drafts.save", map[string]any{"key": drafts.NewKey, "text": "", "at": 200}); len(got.Drafts) != 0 {
		t.Fatalf("清空后还有草稿：%+v", got.Drafts)
	}
	_ = fullState(t, y.c)
	call[map[string]bool](t, y.c, "composer.flush", nil)
	if got := call[DraftsReply](t, y.c, "drafts.list", nil); len(got.Drafts) != 0 {
		t.Fatalf("取过状态后草稿又回来了：%+v", got.Drafts)
	}
}

// Android 的新对话发出第一句前存了带图的草稿（UIDrafts）：拿到会话号时中枢不动它（图片不在中枢的输入栏里），
// 界面经 drafts.rekey 整条挪到会话号下，图片不丢。
func TestDraftFromUIKeepsImagesWhenConversationGetsSession(t *testing.T) {
	x := openAndroidComposer(t, t.TempDir())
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
	call[map[string]bool](t, x.c, "composer.flush", nil)
	got := call[DraftsReply](t, x.c, "drafts.list", nil)
	if len(got.Drafts) != 1 || got.Drafts[0].Key != "s1" || got.Drafts[0].Text != "带图的草稿" || len(got.Drafts[0].Images) != 1 || got.Drafts[0].Images[0].ID != "img-1" {
		t.Fatalf("改记后的草稿：%+v", got.Drafts)
	}
	assertDraftImageBytes(t, x.c, "img-1", "abc")
}

// iOS 的输入框归中枢的输入栏管：新对话拿到会话号时，草稿照输入栏手里的（这里是存盘恢复的字和图）改记到会话号下，图不丢。
func TestComposerDraftMovesToSession(t *testing.T) {
	dir := t.TempDir()
	// 先用界面管草稿的核心放一条带图的新对话草稿，再起 iOS 的核心从存盘恢复它
	x := openAndroidComposer(t, dir)
	call[DraftsReply](t, x.c, "drafts.save", map[string]any{
		"key": drafts.NewKey, "text": "带图的草稿", "at": 100,
		"images": []map[string]any{{"id": "img-1", "type": "image/png", "bytes": 3, "data": base64.StdEncoding.EncodeToString([]byte("abc"))}},
	})
	y := openComposer(t, dir)
	if got := composerOf(t, y.c); got.Text != "带图的草稿" || len(got.Attachments) != 1 {
		t.Fatalf("恢复的输入栏：%q %+v", got.Text, got.Attachments)
	}
	y.push(t, `"session":"s1"`)
	until(t, y.c, y.changed, func() bool {
		_, ok := y.c.drafts().Record("s1")
		return ok
	})
	call[map[string]bool](t, y.c, "composer.flush", nil)
	got := call[DraftsReply](t, y.c, "drafts.list", nil)
	if len(got.Drafts) != 1 || got.Drafts[0].Key != "s1" || got.Drafts[0].Text != "带图的草稿" || len(got.Drafts[0].Images) != 1 || got.Drafts[0].Images[0].ID != "img-1" {
		t.Fatalf("改记后的草稿：%+v", got.Drafts)
	}
	assertDraftImageBytes(t, y.c, "img-1", "abc")
}

// Core.Close() 后滞后到达的草稿与附件路由必须返回错误而非空指针 panic。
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
	}
	for _, tc := range cases {
		var gotErr error
		raw, _ := json.Marshal(tc.params)
		c.CallValueWith(tc.method, raw, func(_ any, err error) { gotErr = err })
		if gotErr == nil {
			t.Errorf("%s 在 Core.Close() 后应返回错误", tc.method)
		}
	}
}

// composer.send 失败时：仍在原对话则回填当前输入栏并推进 rev 且直接返错；
// 若发送途中已切走对话，则回写原对话的 DraftBook 草稿键，绝不污染新对话的输入栏。
func TestComposerSendAndTakeRecalledPutBackGuardsOwnership(t *testing.T) {
	t.Run("send_fail_same_conv_puts_back_and_returns_error", testComposerSendFailSameConv)
	t.Run("send_fail_after_switch_writes_original_draft_without_polluting_new_conv", testComposerSendFailAfterSwitch)
	t.Run("take_recalled_after_switch_writes_original_draft", testComposerTakeRecalledAfterSwitch)
}

func testComposerSendFailSameConv(t *testing.T) {
	x := openComposer(t, t.TempDir())
	x.link.OnCall(func(req hubtest.Call) (json.RawMessage, error) {
		if req.Method == "conv.send" {
			return nil, errors.New("send rejected")
		}
		return nil, nil
	})
	beforeRev := composerOf(t, x.c).Rev
	why := failure(x.c, "composer.send", `{"text":"未发出正文"}`)
	if !strings.Contains(why, "send rejected") {
		t.Fatalf("composer.send error = %q, want send rejected", why)
	}
	got := composerOf(t, x.c)
	if got.Text != "未发出正文" || got.Rev <= beforeRev {
		t.Fatalf("expected text put back with bumped rev: got=%+v beforeRev=%d", got, beforeRev)
	}
}

func openTwoComposerSessions(t *testing.T, s1, s2 string) (*composerChat, string) {
	t.Helper()
	x := openComposer(t, t.TempDir())
	id := fullState(t, x.c).Devices[0].ID
	x.d.Push(id, hostlink.SessionsUpdate{
		Full: true,
		Upsert: []hostlink.Session{
			{ID: s1, Title: "原会话", Updated: 2},
			{ID: s2, Title: "新会话", Updated: 1},
		},
	})
	x.c.Do(func() {})
	switchComposerSession(t, x, id, s1)
	return x, id
}

func switchComposerSession(t *testing.T, x *composerChat, backendID, sessionID string) {
	t.Helper()
	call[OpenReply](t, x.c, "open", map[string]string{"backend": backendID, "id": sessionID})
	until(t, x.c, x.changed, func() bool {
		ch := x.c.hub.Conv(x.c.hub.ForegroundID())
		return ch != nil && ch.Session.ID == sessionID && ch.Conv != nil
	})
}

func draftTextOf(x *composerChat, key string) (string, bool) {
	var text string
	var ok bool
	x.c.Do(func() {
		rec, found := x.c.drafts().Record(key)
		text, ok = rec.Text, found
	})
	return text, ok
}

func testComposerSendFailAfterSwitch(t *testing.T) {
	x, id := openTwoComposerSessions(t, "s-orig", "s-next")

	sendEntered := make(chan struct{})
	releaseSend := make(chan struct{})
	x.link.OnCall(func(req hubtest.Call) (json.RawMessage, error) {
		switch req.Method {
		case "conv.open":
			for _, line := range hubtest.Recorded("open", req.Conv()) {
				x.link.Push(line)
			}
		case "conv.send":
			close(sendEntered)
			<-releaseSend
			return nil, errors.New("link dropped")
		}
		return nil, nil
	})

	errCh := make(chan string, 1)
	go func() { errCh <- failure(x.c, "composer.send", `{"text":"属于原会话的话"}`) }()
	<-sendEntered

	switchComposerSession(t, x, id, "s-next")
	call[SlashView](t, x.c, "composer.draft", map[string]any{"text": "新会话草稿", "caret": 5})

	close(releaseSend)
	if why := <-errCh; !strings.Contains(why, "link dropped") {
		t.Fatalf("composer.send error = %q, want link dropped", why)
	}
	if cur := composerOf(t, x.c); cur.Text != "新会话草稿" {
		t.Fatalf("new conv composer polluted: %q", cur.Text)
	}
	if origDraft, ok := draftTextOf(x, "s-orig"); !ok || origDraft != "属于原会话的话" {
		t.Fatalf("original draft = %q (found=%v), want 属于原会话的话", origDraft, ok)
	}
}

func testComposerTakeRecalledAfterSwitch(t *testing.T) {
	x, id := openTwoComposerSessions(t, "s-r1", "s-r2")

	const msg = `{"uuid":"q-rec","text":"撤回给原对话","images":[],"files":[]}`
	gate := make(chan struct{})
	x.mu.Lock()
	x.recalled, x.takeGate = msg, gate
	x.mu.Unlock()
	x.push(t, `"recalled":`+msg)

	doneCh := make(chan string, 1)
	go func() { doneCh <- failure(x.c, "composer.take_recalled", "{}") }()
	x.waitCall(t, "conv.take_recalled")

	switchComposerSession(t, x, id, "s-r2")
	call[SlashView](t, x.c, "composer.draft", map[string]any{"text": "新页输入", "caret": 4})

	close(gate)
	if why := <-doneCh; why != "" {
		t.Fatalf("composer.take_recalled failed: %s", why)
	}
	if cur := composerOf(t, x.c); cur.Text != "新页输入" {
		t.Fatalf("new conv composer polluted by take_recalled: %q", cur.Text)
	}
	if origDraft, ok := draftTextOf(x, "s-r1"); !ok || origDraft != "撤回给原对话" {
		t.Fatalf("original draft = %q (found=%v), want 撤回给原对话", origDraft, ok)
	}
}

func TestComposerSendDuringWaitReadySwitchDoesNotStealNewConvInput(t *testing.T) {
	x, id := openTwoComposerSessions(t, "s-w1", "s-w2")
	// 切回 s-w2 再重新打开 s-w1，并卡住 s-w1 的 conv.open 让 composer.send 停在 WaitReady。
	switchComposerSession(t, x, id, "s-w2")

	openAEntered := make(chan struct{})
	releaseOpenA := make(chan struct{})
	sentToA := false
	var mu sync.Mutex
	x.link.OnCall(func(req hubtest.Call) (json.RawMessage, error) {
		switch req.Method {
		case "conv.open":
			if req.Params["session"] == "s-w1" {
				close(openAEntered)
				<-releaseOpenA
			}
			for _, line := range hubtest.Recorded("open", req.Conv()) {
				x.link.Push(line)
			}
		case "conv.send":
			mu.Lock()
			sentToA = true
			mu.Unlock()
		}
		return nil, nil
	})

	convA := call[OpenReply](t, x.c, "open", map[string]string{"backend": id, "id": "s-w1"}).ConvID
	<-openAEntered
	// 标记 convA 为 keepAlive，使切走后 convA 仍会在后台完成打开并以 err==nil 唤醒 WaitReady。
	x.c.Do(func() { _ = x.c.hub.MarkKeepAlive(convA, nil) })

	sendDone := make(chan Sent, 1)
	sendErr := make(chan error, 1)
	go func() {
		var got Sent
		x.c.CallValueWith("composer.send", []byte(`{"conv_id":"`+convA+`","text":"旧对话发送"}`), func(v any, err error) {
			if err != nil {
				sendErr <- err
				return
			}
			got = v.(Sent)
			sendDone <- got
		})
	}()
	// 确保 composer.send 已进入 WaitReady。
	x.c.Do(func() {})

	// 在 convA 尚在打开途中切到 s-w2 并在新对话输入框打字。
	switchComposerSession(t, x, id, "s-w2")
	call[SlashView](t, x.c, "composer.draft", map[string]any{"text": "新对话草稿", "caret": 5})

	close(releaseOpenA)
	select {
	case err := <-sendErr:
		t.Fatalf("unexpected error: %v", err)
	case got := <-sendDone:
		if got.Sent {
			t.Fatalf("composer.send should abort without sending after switching conv: %+v", got)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for composer.send")
	}

	mu.Lock()
	didSend := sentToA
	mu.Unlock()
	if didSend {
		t.Fatal("must not call conv.send after foreground switched away")
	}
	if cur := composerOf(t, x.c); cur.Text != "新对话草稿" {
		t.Fatalf("new conv input stolen/cleared: got %q, want 新对话草稿", cur.Text)
	}
}

func TestTakeRecalledDuringWaitReadySwitchDoesNotLockNewConv(t *testing.T) {
	x, id := openTwoComposerSessions(t, "s-t1", "s-t2")
	switchComposerSession(t, x, id, "s-t2")

	openAEntered := make(chan struct{})
	releaseOpenA := make(chan struct{})
	var takeCount int
	var mu sync.Mutex
	const recA = `{"uuid":"q-a","text":"A撤回","images":[],"files":[]}`
	x.link.OnCall(func(req hubtest.Call) (json.RawMessage, error) {
		switch req.Method {
		case "conv.open":
			if req.Params["session"] == "s-t1" {
				close(openAEntered)
				<-releaseOpenA
				for _, line := range hubtest.Recorded("open", req.Conv()) {
					x.link.Push(line)
				}
				x.link.Push(`{"type":"conv.state","conv":"` + req.Conv() + `","recalled":` + recA + `}`)
				return nil, nil
			}
			for _, line := range hubtest.Recorded("open", req.Conv()) {
				x.link.Push(line)
			}
		case "conv.take_recalled":
			mu.Lock()
			takeCount++
			mu.Unlock()
			return json.RawMessage(`{"message":` + recA + `}`), nil
		}
		return nil, nil
	})

	convA := call[OpenReply](t, x.c, "open", map[string]string{"backend": id, "id": "s-t1"}).ConvID
	<-openAEntered
	x.c.Do(func() { _ = x.c.hub.MarkKeepAlive(convA, nil) })

	doneCh := make(chan string, 1)
	go func() { doneCh <- failure(x.c, "composer.take_recalled", `{"conv_id":"`+convA+`"}`) }()
	x.c.Do(func() {})

	switchComposerSession(t, x, id, "s-t2")
	close(releaseOpenA)
	if why := <-doneCh; why != "" {
		t.Fatalf("composer.take_recalled returned error: %s", why)
	}

	mu.Lock()
	gotTake := takeCount
	mu.Unlock()
	if gotTake != 0 {
		t.Fatalf("expected 0 conv.take_recalled after switch, got %d", gotTake)
	}
	var taking bool
	x.c.Do(func() { taking = x.c.iosComp().taking })
	if taking {
		t.Fatal("new conv composer.taking must remain false after switched take_recalled")
	}
}

// 同一张图两次放回同一条草稿：草稿里只记一条，不出现两条同 ID 的图。
func TestPutBackToDraftDedupsImages(t *testing.T) {
	c, _ := newCore(t)
	img := coreapi.Image{MediaType: "image/png", Data: []byte("同一张图")}
	msg := coreapi.Message{Text: "看图", Images: []coreapi.Image{img}, Files: []string{"/w/a.txt"}}
	var rec drafts.Draft
	c.Do(func() {
		m := &iosComposer{core: c}
		m.putBackToDraft("k1", msg)
		m.putBackToDraft("k1", msg)
		rec, _ = c.drafts().Record("k1")
	})
	if len(rec.Images) != 1 || len(rec.Files) != 1 {
		t.Fatalf("放回两次后的草稿：图 %+v，文件 %+v", rec.Images, rec.Files)
	}
}

// 关掉的对话的模型来源标记不留在核心里：再开一个对话、算它的输入栏时，旧对话的那条已经删了。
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
