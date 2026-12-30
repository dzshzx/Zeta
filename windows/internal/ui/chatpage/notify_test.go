package chatpage

import (
	"reflect"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/helper/prompt"
	"github.com/dzshzx/Zeta/helper/transcript"
	"github.com/dzshzx/Zeta/hub"
	"github.com/dzshzx/Zeta/hub/chat"
	"github.com/dzshzx/Zeta/windows/internal/locales"
)

func TestNotifications(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.listSample()
	f.push(`"session":"s9","title":"开着的对话","busy":true`)
	f.devices.PushActivity(f.id, map[string]hostlink.Activity{"s1": {State: "answering"}, "s9": {State: "answering"}})
	f.tt.Frame()

	f.push(`"prompts":[{"kind":"permission","request_id":"p0","tool_name":"Bash","input":{"command":"ls"},"notice":""}]`)
	f.push(`"prompts":[]`)
	f.win.front = false
	f.push(`"prompts":[{"kind":"permission","request_id":"p1","tool_name":"Bash","input":{"command":"ls"},"notice":""}]`)
	f.push(`"busy":true,"prompts":[{"kind":"permission","request_id":"p1","tool_name":"Bash","input":{"command":"ls"},"notice":""}]`)
	if len(f.win.notes) != 1 || !strings.HasPrefix(f.win.notes[0], "开着的对话：需要你确认：") {
		t.Fatalf("开着的对话的确认：%q", f.win.notes)
	}

	// 别的会话：开始等回应、答完了一轮；开着的 s9 的忙闲不经这里提醒
	f.devices.PushActivity(f.id, map[string]hostlink.Activity{"s1": {State: "waiting"}, "s9": {State: "waiting"}})
	f.tt.Frame()
	f.devices.PushActivity(f.id, map[string]hostlink.Activity{"s1": {State: "idle", TurnEnd: 5}, "s9": {State: "idle", TurnEnd: 5}})
	f.tt.Frame()
	// 新冒出来的会话第一次见，不提醒
	f.devices.PushActivity(f.id, map[string]hostlink.Activity{"s1": {State: "idle", TurnEnd: 5}, "s2": {State: "waiting"}})
	f.tt.Frame()
	want := []string{"改 README 的构建命令：需要你回应", "改 README 的构建命令：这一轮结束了"}
	if got := f.win.notes[1:]; !reflect.DeepEqual(got, want) {
		t.Fatalf("别的会话：%q", got)
	}

	// 点通知打开 s1
	f.win.opens[len(f.win.opens)-1]()
	f.tt.Frame()
	if c := f.hub.Conv(f.hub.ForegroundID()); c == nil || c.Session.ID != "s1" || c.Session.File == "" {
		t.Fatalf("点通知后：%+v", c)
	}

	// 回到前台：别的会话答完也不发
	f.win.front = true
	f.devices.PushActivity(f.id, map[string]hostlink.Activity{"s1": {State: "idle", TurnEnd: 5}, "s2": {State: "idle", TurnEnd: 9}})
	f.tt.Frame()
	if len(f.win.notes) != 3 {
		t.Fatalf("前台：%q", f.win.notes)
	}
}

func TestWaitingNotificationsWithdrawn(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.listSample()
	f.push(`"session":"s9","title":"开着的对话","busy":true`)
	idle := hostlink.Activity{State: "idle"}
	f.devices.PushActivity(f.id, map[string]hostlink.Activity{"s1": idle, "s2": idle, "s9": {State: "answering"}})
	f.tt.Frame()
	activity := func(a map[string]hostlink.Activity) {
		t.Helper()
		f.devices.PushActivity(f.id, a)
		f.tt.Frame()
	}
	withdrawn := func(step string, want ...string) {
		t.Helper()
		if !reflect.DeepEqual(f.win.withdrawn, want) {
			t.Fatalf("%s：撤了 %q，要 %q", step, f.win.withdrawn, want)
		}
		f.win.withdrawn = nil
	}
	s1, s2, s9 := noteID(f.id, "s1"), noteID(f.id, "s2"), noteID(f.id, "s9")
	permission := func(id string) string {
		return `"prompts":[{"kind":"permission","request_id":"` + id + `","tool_name":"Bash","input":{"command":"ls"},"notice":""}]`
	}

	// 开着的对话：别处答了，窗口回到了前台也撤
	f.win.front = false
	f.push(permission("p1"))
	f.win.front = true
	f.push(`"prompts":[]`)
	withdrawn("开着的对话答了", s9)
	f.push(permission("p2"))
	f.push(`"prompts":[]`)
	withdrawn("前台来的请求")
	// 一个答了接着来下一个：撤掉旧的、发新的
	f.win.front = false
	f.push(permission("p3"))
	f.push(permission("p4"))
	withdrawn("换了请求", s9)
	if got := len(f.win.notes); got != 3 { // p1、p3、p4
		t.Fatalf("开着的对话的通知：%q", f.win.notes)
	}

	// 别的会话：开始等、不等了（别处答了）
	activity(map[string]hostlink.Activity{"s1": {State: "waiting"}, "s2": idle, "s9": {State: "waiting"}})
	activity(map[string]hostlink.Activity{"s1": {State: "answering"}, "s2": idle, "s9": {State: "waiting"}})
	withdrawn("别的会话答了", s1)
	// 等着时核心放手了（对话结束）
	activity(map[string]hostlink.Activity{"s1": {State: "answering"}, "s2": {State: "waiting"}, "s9": {State: "waiting"}})
	activity(map[string]hostlink.Activity{"s1": {State: "answering"}, "s9": {State: "waiting"}})
	withdrawn("别的会话结束", s2)
	// 答完了一轮：通知换掉等回应的那条，不另撤；之后再报不等了也不撤（那条已经不是等回应的了）
	activity(map[string]hostlink.Activity{"s1": {State: "waiting"}, "s9": {State: "waiting"}})
	activity(map[string]hostlink.Activity{"s1": {State: "idle", TurnEnd: 5}, "s9": {State: "waiting"}})
	withdrawn("答完了一轮")
	if last := f.win.notes[len(f.win.notes)-1]; last != "改 README 的构建命令：这一轮结束了" {
		t.Fatalf("答完了一轮的通知：%q", last)
	}
	// 窗口在前台时答完了一轮：不发通知，等回应的那条撤掉
	activity(map[string]hostlink.Activity{"s1": {State: "waiting", TurnEnd: 5}, "s9": {State: "waiting"}})
	f.win.front = true
	activity(map[string]hostlink.Activity{"s1": {State: "idle", TurnEnd: 9}, "s9": {State: "waiting"}})
	withdrawn("前台答完了一轮", s1)

	f.click(t, "修登录页")
	if c := f.hub.Conv(f.hub.ForegroundID()); c == nil || c.Session.ID != "s2" {
		t.Fatalf("换对话：%+v", c)
	}
	withdrawn("换对话")
	activity(map[string]hostlink.Activity{"s1": {State: "idle", TurnEnd: 9}, "s9": {State: "answering"}})
	withdrawn("原来的对话答了", s9)
}

func TestWaitingText(t *testing.T) {
	for _, c := range []struct {
		pr   prompt.Prompt
		want string
	}{
		{prompt.Prompt{Kind: prompt.KindElicitation, Server: "github", URL: "https://example.com"}, "github 需要你在网页上操作"},
		{prompt.Prompt{Kind: prompt.KindElicitation, Server: "github"}, "github 需要你填写"},
		{prompt.Prompt{Kind: prompt.KindPermission, Questions: []prompt.Question{{Question: " 用哪种数据库？ "}}}, "需要你回答：用哪种数据库？"},
		{prompt.Prompt{Kind: prompt.KindPermission, Questions: []prompt.Question{{Question: "一"}, {Question: "二"}}}, "需要你回答"},
		{prompt.Prompt{Kind: prompt.KindPermission, IsPlan: true}, "需要你确认计划"},
	} {
		if got := waitingText(c.pr); got != c.want {
			t.Errorf("%+v：%q，要 %q", c.pr, got, c.want)
		}
	}
	if got := waitingText(prompt.Prompt{Kind: prompt.KindPermission, ToolName: "Bash", Input: []byte(`{"command":"ls"}`),
		Look: transcript.Look{Icon: transcript.IconTerminal, Title: "ls"}}); got != locales.NotifyApprove("ls") {
		t.Errorf("工具：%q", got)
	}
}

func TestFinishedNotificationPreview(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.listSample()
	f.push(`"session":"s9","title":"开着的对话","busy":true`)
	f.devices.PushActivity(f.id, map[string]hostlink.Activity{"s1": {State: "answering"}, "s9": {State: "answering"}})
	f.tt.Frame()
	f.win.front = false

	// 1. 后台会话：带 TurnPreview 时直接展示回复开头
	f.devices.PushActivity(f.id, map[string]hostlink.Activity{
		"s1": {State: "idle", TurnEnd: 10, TurnOutcome: chat.OutcomeDone, TurnPreview: "已把通知正文改成对话回复开头"},
		"s9": {State: "answering"},
	})
	f.tt.Frame()
	// 2. 后台会话：失败且无预览时回退结局短语
	f.devices.PushActivity(f.id, map[string]hostlink.Activity{
		"s1": {State: "idle", TurnEnd: 20, TurnOutcome: chat.OutcomeFailed},
		"s9": {State: "answering"},
	})
	f.tt.Frame()
	// 3. 后台会话：手动叫停不发完成提醒
	f.devices.PushActivity(f.id, map[string]hostlink.Activity{
		"s1": {State: "idle", TurnEnd: 30, TurnOutcome: chat.OutcomeStopped},
		"s9": {State: "answering"},
	})
	f.tt.Frame()

	// 4. 当前打开的会话：优先用 conv.turn.preview
	f.link().Push(`{"type":"conv.turn","conv":"w1","phase":"finished","outcome":"done","code":"turnDone","text":"已完成","preview":"直接展示了这一轮的回复开头"}`)
	f.tt.Frame()
	// 5. 当前打开的会话：核心没给预览时显示结局
	f.link().Push(`{"type":"conv.items","conv":"w1","full":true,"items":[{"kind":"user","id":"u1","text":"hi"},{"kind":"answer","id":"a1","text":"### 结论\n- 一切正常"}]}`)
	f.link().Push(`{"type":"conv.turn","conv":"w1","phase":"finished","outcome":"done","code":"turnDone","text":"已完成"}`)
	f.tt.Frame()
	// 6. 当前打开的会话：手动叫停不发完成提醒
	f.link().Push(`{"type":"conv.turn","conv":"w1","phase":"finished","outcome":"stopped","code":"turnStopped","text":"已停止"}`)
	f.tt.Frame()

	want := []string{
		"改 README 的构建命令：已把通知正文改成对话回复开头",
		"改 README 的构建命令：发生错误",
		"开着的对话：直接展示了这一轮的回复开头",
		"开着的对话：已完成",
	}
	if !reflect.DeepEqual(f.win.notes, want) {
		t.Fatalf("通知正文：%q，要 %q", f.win.notes, want)
	}
}

func TestWaitingTextPeerHold(t *testing.T) {
	pr := prompt.NewPeerHold(prompt.PeerHoldParams{
		RequestID:  "peer:h-notify",
		From:       "Codex 助手",
		Harness:    "codex",
		Cause:      "permission-mismatch",
		Preview:    "请核对接口",
		CanDeliver: true,
	})
	got := waitingText(*pr)
	if !strings.Contains(got, "Codex 助手") {
		t.Fatalf("KindPeerHold 托盘通知应包含发信对话名，got=%q", got)
	}
}

func TestNotificationQuickActions(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.listSample()
	f.push(`"session":"s9","title":"开着的对话","busy":true`)
	f.win.front = false
	s9 := noteID(f.id, "s9")
	permission := func(id string) string {
		return `"prompts":[{"kind":"permission","request_id":"` + id + `","tool_name":"Bash","input":{"command":"ls"},"notice":""}]`
	}

	// 1. 普通工具权限审批：通知携带「允许」「拒绝」按钮，点「允许」直调回复并立即撤回通知；重复点击安全忽略
	f.push(permission("p1"))
	if len(f.win.sentNotes) != 1 {
		t.Fatalf("发出通知数 = %d，要 1", len(f.win.sentNotes))
	}
	n1 := f.win.sentNotes[0]
	if n1.RequestID != "p1" || len(n1.Actions) != 2 {
		t.Fatalf("工具权限通知应带 2 个按钮且含 requestID：%+v", n1)
	}
	if n1.Actions[0].ID != NotifyActionApprove || n1.Actions[0].Label != locales.PromptAllow() ||
		n1.Actions[1].ID != NotifyActionDeny || n1.Actions[1].Label != locales.PromptDeny() {
		t.Fatalf("按钮定义不符合预期：%+v", n1.Actions)
	}

	n1.Actions[0].OnClick()
	n1.Actions[0].OnClick() // 重复点击应因 sending 状态被安全拦截
	f.tt.Frame()
	if got := f.sent("conv.answer"); len(got) != 1 || !strings.Contains(got[0], `"request_id":"p1"`) || !strings.Contains(got[0], `"kind":"allow"`) {
		t.Fatalf("点允许后的应答：%v", got)
	}
	if !reflect.DeepEqual(f.win.withdrawn, []string{s9}) {
		t.Fatalf("点允许后应立即撤回通知，got=%q", f.win.withdrawn)
	}
	f.win.withdrawn = nil

	// 2. 点「拒绝」：直调 deny 回复并自动撤回
	f.push(permission("p2"))
	n2 := f.win.sentNotes[len(f.win.sentNotes)-1]
	n2.Actions[1].OnClick()
	f.tt.Frame()
	if got := f.sent("conv.answer"); len(got) != 1 || !strings.Contains(got[0], `"request_id":"p2"`) || !strings.Contains(got[0], `"kind":"deny"`) {
		t.Fatalf("点拒绝后的应答：%v", got)
	}
	if !reflect.DeepEqual(f.win.withdrawn, []string{s9}) {
		t.Fatalf("点拒绝后应立即撤回通知，got=%q", f.win.withdrawn)
	}
	f.win.withdrawn = nil

	// 3. 另一端已处理（prompts 清空）后再点旧通知按钮：安全忽略，绝不发 conv.answer
	f.push(permission("p3"))
	n3 := f.win.sentNotes[len(f.win.sentNotes)-1]
	f.push(`"prompts":[]`)
	f.win.withdrawn = nil
	n3.Actions[0].OnClick()
	f.tt.Frame()
	if got := f.sent("conv.answer"); len(got) != 0 {
		t.Fatalf("已处理后点旧按钮不应再发应答：%v", got)
	}

	// 4. 新请求 p5 顶替 p4 后再点旧按钮 p4：安全忽略，且不得误撤 p5 的通知
	f.push(permission("p4"))
	n4 := f.win.sentNotes[len(f.win.sentNotes)-1]
	f.push(permission("p5"))
	f.win.withdrawn = nil
	n4.Actions[0].OnClick()
	f.tt.Frame()
	if got := f.sent("conv.answer"); len(got) != 0 {
		t.Fatalf("过时 p4 按钮不应错批 p5：%v", got)
	}
	if len(f.win.withdrawn) != 0 {
		t.Fatalf("过时 p4 按钮不应撤回 p5 的通知：%q", f.win.withdrawn)
	}

	// 5. 计划审批、提问、表单和跨对话扣留不提供快捷按钮（与手机版 AlertNotice 一致）
	nonQuick := []string{
		`"prompts":[{"kind":"permission","request_id":"plan1","tool_name":"ExitPlanMode","is_plan":true,"input":{"plan":"step 1"},"notice":""}]`,
		`"prompts":[{"kind":"permission","request_id":"q1","tool_name":"AskUserQuestion","questions":[{"question":"选哪个？","options":[{"label":"A"}]}],"notice":""}]`,
		`"prompts":[{"kind":"elicitation","request_id":"e1","server":"github","notice":""}]`,
		`"prompts":[{"kind":"peer_hold","request_id":"h1","peer_from":"Codex","peer_can_deliver":true,"notice":"Codex 发来消息"}]`,
	}
	for _, payload := range nonQuick {
		before := len(f.win.sentNotes)
		f.push(payload)
		if len(f.win.sentNotes) != before+1 {
			t.Fatalf("未发出通知：%s", payload)
		}
		if got := f.win.sentNotes[len(f.win.sentNotes)-1].Actions; len(got) != 0 {
			t.Fatalf("非工具审批通知不应带快捷按钮 (%s)：%+v", payload, got)
		}
	}
}

func TestAlertReadWithdrawsOnlyFinishedNote(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.listSample()
	f.push(`"session":"s9","title":"开着的对话","busy":true`)
	f.devices.PushActivity(f.id, map[string]hostlink.Activity{"s1": {State: "answering"}, "s2": {State: "answering"}, "s9": {State: "answering"}})
	// 先推全量 readstate 基线，避免补发历史完成通知；s2 已存在未读记录，后续转为待审批通知。
	f.devices.PushReadState(f.id, hostlink.ReadStateUpdate{
		Full: true,
		Entries: map[string]hostlink.ReadStateEntry{
			"s1": {TurnEnd: 100, SeenAt: 100},
			"s2": {TurnEnd: 150, SeenAt: 100, TurnOutcome: chat.OutcomeDone, TurnPreview: "旧完成摘要"},
			"s9": {TurnEnd: 100, SeenAt: 100},
		},
	})
	f.tt.Frame()
	f.win.front = false
	s1, s2, s9 := noteID(f.id, "s1"), noteID(f.id, "s2"), noteID(f.id, "s9")
	clearNotes := func() {
		f.win.notes = nil
		f.win.sentNotes = nil
		f.win.withdrawn = nil
	}

	// 1. 后台会话 s1 经 readstate 增量推进未读并弹出完成通知；另一端标已读后仅撤回 s1 的完成通知。
	f.devices.PushReadState(f.id, hostlink.ReadStateUpdate{
		Entries: map[string]hostlink.ReadStateEntry{
			"s1": {TurnEnd: 200, SeenAt: 100, TurnOutcome: chat.OutcomeDone, TurnPreview: "已完成重构"},
		},
	})
	f.tt.Frame()
	if got := f.win.notes; !reflect.DeepEqual(got, []string{"改 README 的构建命令：已完成重构"}) {
		t.Fatalf("s1 完成通知异常：%q", got)
	}
	// s2 此时弹出待审批通知（覆盖 s2 的未读态）。
	f.devices.PushActivity(f.id, map[string]hostlink.Activity{"s1": {State: "idle"}, "s2": {State: "waiting"}, "s9": {State: "answering"}})
	f.tt.Frame()
	clearNotes()

	// s1 变为已读 -> 撤回 s1 的完成通知。
	f.devices.PushReadState(f.id, hostlink.ReadStateUpdate{
		Entries: map[string]hostlink.ReadStateEntry{
			"s1": {TurnEnd: 200, SeenAt: 200, TurnOutcome: chat.OutcomeDone},
		},
	})
	f.tt.Frame()
	if !reflect.DeepEqual(f.win.withdrawn, []string{s1}) {
		t.Fatalf("AlertRead 应撤回 s1 完成通知，got=%q", f.win.withdrawn)
	}
	clearNotes()

	// s2 变为已读 -> 不得误撤 s2 当前活跃的待审批通知！
	f.devices.PushReadState(f.id, hostlink.ReadStateUpdate{
		Entries: map[string]hostlink.ReadStateEntry{
			"s2": {TurnEnd: 150, SeenAt: 150, TurnOutcome: chat.OutcomeDone},
		},
	})
	f.tt.Frame()
	if len(f.win.withdrawn) != 0 {
		t.Fatalf("AlertRead 不得撤回活跃的待审批通知 s2，got=%q", f.win.withdrawn)
	}
	// s2 的审批真正处理掉后（AlertSettled）仍可正常撤回。
	f.devices.PushActivity(f.id, map[string]hostlink.Activity{"s1": {State: "idle"}, "s2": {State: "answering"}, "s9": {State: "answering"}})
	f.tt.Frame()
	if !reflect.DeepEqual(f.win.withdrawn, []string{s2}) {
		t.Fatalf("AlertSettled 应撤回 s2 待审批通知，got=%q", f.win.withdrawn)
	}
	clearNotes()

	// 2. 前台窗格 s9 失焦完成一轮（paneAlerts 记入 finishedNotes），随后 AlertRead 到来（即便窗口已回到前台）也应撤回。
	f.link().Push(`{"type":"conv.turn","conv":"w1","phase":"finished","outcome":"done","code":"turnDone","text":"已完成","preview":"窗格完成通知","turn_end":200}`)
	f.tt.Frame()
	if got := f.win.notes; !reflect.DeepEqual(got, []string{"开着的对话：窗格完成通知"}) {
		t.Fatalf("s9 完成通知异常：%q", got)
	}
	f.win.front = true
	f.app.Alert(hub.Alert{Kind: hub.AlertRead, Session: hostlink.Session{Backend: f.id, ID: "s9"}})
	if !reflect.DeepEqual(f.win.withdrawn, []string{s9}) {
		t.Fatalf("回到前台后 AlertRead 仍应撤回 s9 完成通知，got=%q", f.win.withdrawn)
	}
	clearNotes()

	// 3. 同一会话：完成通知被待审批通知覆盖后，AlertRead 不得误撤新的待审批通知；
	//    反之待审批通知被完成通知覆盖后，AlertSettled 不得误撤完成通知，随后的 AlertRead 才撤回。
	f.win.front = false
	f.app.Alert(hub.Alert{Kind: hub.AlertFinished, Session: hostlink.Session{Backend: f.id, ID: "s1", Title: "改 README 的构建命令"}})
	f.app.Alert(hub.Alert{Kind: hub.AlertWaiting, Session: hostlink.Session{Backend: f.id, ID: "s1", Title: "改 README 的构建命令"}})
	f.app.Alert(hub.Alert{Kind: hub.AlertRead, Session: hostlink.Session{Backend: f.id, ID: "s1"}})
	if len(f.win.withdrawn) != 0 {
		t.Fatalf("完成通知被待审批覆盖后，AlertRead 不得误撤：%q", f.win.withdrawn)
	}
	f.app.Alert(hub.Alert{Kind: hub.AlertFinished, Session: hostlink.Session{Backend: f.id, ID: "s1", Title: "改 README 的构建命令"}})
	f.app.Alert(hub.Alert{Kind: hub.AlertSettled, Session: hostlink.Session{Backend: f.id, ID: "s1"}})
	if len(f.win.withdrawn) != 0 {
		t.Fatalf("待审批被完成通知覆盖后，AlertSettled 不得误撤：%q", f.win.withdrawn)
	}
	f.app.Alert(hub.Alert{Kind: hub.AlertRead, Session: hostlink.Session{Backend: f.id, ID: "s1"}})
	if !reflect.DeepEqual(f.win.withdrawn, []string{s1}) {
		t.Fatalf("AlertRead 应撤回覆盖后的完成通知：%q", f.win.withdrawn)
	}
}

func TestPaneAlertsSkipsAlreadyReadTurn(t *testing.T) {
	f := newChatFixture(t)
	f.newChat(t)
	f.listSample()
	f.push(`"session":"s9","title":"开着的对话","busy":true`)
	f.devices.PushReadState(f.id, hostlink.ReadStateUpdate{
		Full: true,
		Entries: map[string]hostlink.ReadStateEntry{
			"s9": {TurnEnd: 100, SeenAt: 100},
		},
	})
	f.tt.Frame()
	f.win.front = false

	// AlertRead（经 readstate 推进 SeenAt=200）先于延迟的 conv.turn(finished, turn_end=200) 到达。
	f.devices.PushReadState(f.id, hostlink.ReadStateUpdate{
		Entries: map[string]hostlink.ReadStateEntry{
			"s9": {TurnEnd: 200, SeenAt: 200, TurnOutcome: chat.OutcomeDone},
		},
	})
	f.tt.Frame()
	if !f.hub.IsTurnRead(f.id, "s9", 200) {
		t.Fatal("前置条件：s9 turn_end=200 应已标已读")
	}

	f.link().Push(`{"type":"conv.turn","conv":"w1","phase":"finished","outcome":"done","code":"turnDone","text":"已完成","preview":"迟到的已完成通知","turn_end":200}`)
	f.tt.Frame()
	if len(f.win.notes) != 0 {
		t.Fatalf("已读回合延迟到达的 conv.turn 不得复活完成通知：%q", f.win.notes)
	}

	// 未读新回合 turn_end=300 仍应正常弹出完成通知。
	f.link().Push(`{"type":"conv.turn","conv":"w1","phase":"finished","outcome":"done","code":"turnDone","text":"已完成","preview":"新的未读完成通知","turn_end":300}`)
	f.tt.Frame()
	want := []string{"开着的对话：新的未读完成通知"}
	if !reflect.DeepEqual(f.win.notes, want) {
		t.Fatalf("未读新回合通知异常：got=%q want=%q", f.win.notes, want)
	}
}

func (f *chatFixture) listSample() {
	f.devices.Push(f.id, hostlink.SessionsUpdate{Full: true, Upsert: []hostlink.Session{
		{ID: "s1", Harness: "agy", File: "/home/box/.gemini/antigravity-cli/conversations/s1.pb", Title: "改 README 的构建命令", Cwd: "/home/box/project", Updated: at(14)},
		{ID: "s2", Harness: "agy", File: "/home/box/.gemini/antigravity-cli/conversations/s2.pb", Title: "修登录页", Cwd: "/home/box/web", Updated: at(13)},
		{ID: "s3", Harness: "agy", File: "/home/box/.gemini/antigravity-cli/conversations/s3.pb", Title: "看看日志", Cwd: "/srv/logs", Updated: at(14) - 3*86400*1000},
	}})
	f.tt.Frame()
}
