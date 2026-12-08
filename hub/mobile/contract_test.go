package mobile

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/prompt"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/helper/tasks"
	"github.com/dzshzx/Zeta/helper/usage"
	"github.com/dzshzx/Zeta/hub"
	"github.com/dzshzx/Zeta/hub/chat"
	cfg "github.com/dzshzx/Zeta/hub/claudecfg"
)

func TestRegisteredMethodsIncludesCoreProtocol(t *testing.T) {
	methods := RegisteredMethods()
	if !slices.IsSorted(methods) {
		t.Fatalf("RegisteredMethods() must be sorted: %v", methods)
	}
	for _, mustHave := range []string{
		"state.delta",
		"probe", "add", "remove", "open", "new", "close", "list", "backend",
		"key", "key.load", "key.import", "key.delete",
		"device.add", "device.setkey", "device.setvia", "device.trust_hostkey", "device.clear_key", "device.check",
		"dirpicker.open", "dirpicker.go", "dirpicker.set", "dirpicker.confirm", "dirpicker.close", "device.checkcwd", "device.setcwd",
		"local.set_env", "local.clear_env", "local.config_hosts", "local.ensure_helper",
		"prefs", "prefs.set", "pins.list", "pins.import",
		"composer.draft", "composer.suggest", "composer.complete", "composer.settings_command", "composer.send",
		"core", "claudecfg.defaults", "claudecfg.effort", "claudecfg.local", "claudecfg.setlocal", "claudecfg.models",
		"watch", "swarm", "swarm.earlier", "agent_tree", "agent_tree.message",
	} {
		if !slices.Contains(methods, mustHave) {
			t.Fatalf("RegisteredMethods() missing %q", mustHave)
		}
	}
	for _, deleted := range []string{
		"devices.sync", "settings.sync", "bg.send", "bg.stop", "bg.reply_prompt",
		"bg.list", "bg.watch", "state", "state.snapshot", "resync",
		"device.listdir", "device.dirshortcuts", "device.checkdir",
		"claudecfg.agy.read", "claudecfg.agy.update",
		"sort",
	} {
		if slices.Contains(methods, deleted) {
			t.Fatalf("RegisteredMethods() must not contain deleted %s", deleted)
		}
	}
}

func TestJSONContractFixtures(t *testing.T) {
	fullState := State{
		Seq: 3,
		Devices: []Device{
			{
				ID: "dev-1", Name: "box", CustomName: "工作站", Hostname: "box-host",
				Target: "me@box", Home: "/home/me", DefaultCwd: "/home/me/work",
				Off: false, HostKey: "AAAAC3NzaC1lZDI1NTE5AAAA", Fingerprint: "SHA256:abc",
				Key: "zeta", DefaultHarness: "claude",
				Harnesses: &[]sessionproto.HarnessInfo{{
					Name:  "claude",
					Names: sessionproto.HarnessNames{Title: "Claude Code", Short: "Claude", CLI: "Claude Code", Command: "claude"},
					Files: sessionproto.HarnessFiles{Instructions: "CLAUDE.md", GlobalRules: "~/.claude/CLAUDE.md", MemoryIndex: "MEMORY.md", ConfigDir: "~/.claude",
						Settings: "~/.claude/settings.json", Agents: "~/.claude/agents", Skills: "~/.claude/skills"},
					Login:           sessionproto.LoginCodeWithState,
					Relay:           sessionproto.HarnessRelay{Protocol: "Anthropic Messages", KeyHint: "sk-…"},
					RuleExample:     "Bash(npm run test:*)",
					Caps:            sessionproto.HarnessCaps{MCPPanel: true, Effort: sessionproto.EffortFixed, EffortLevels: []string{"low", "high"}},
					PermissionModes: []string{"default", "plan"},
					DefaultMode:     "default",
					ModeUnset:       sessionproto.HarnessOption{Value: "", Label: "默认权限", LabelCode: "harnessModeUnsetPermissions"},
					SubagentModels:  []sessionproto.HarnessOption{{Value: "", Label: "默认", LabelCode: "harnessModelDefault"}, {Value: "opus", Label: "Opus"}},
					Tools:           []sessionproto.HarnessTool{{Name: "Read", Label: "读取文件", LabelCode: "harnessToolRead", Common: true}},
				}},
			},
		},
		Listed:  "dev-1",
		Backend: "dev-1",
		Sessions: []Session{
			{
				Backend: "dev-1", ID: "s1", Harness: "claude", Title: "修 Bug", Place: "proj",
				Updated: 1700000000000, Pinned: true, Activity: "answering", Tasks: 1,
			},
		},
		Problem:          "",
		ForegroundConvID: "c-1",
		Conversations: []Chat{{
			ConvID: "c-1", Backend: "dev-1", Session: "s1", Harness: "claude", Title: "修 Bug", Device: "box",
			Cwd: "/home/me/proj", Connected: true, Busy: true, Model: "claude-opus-4-6",
			Prompts: SomeSlice[prompt.Prompt](nil), Items: []chat.ItemsChange{},
			Tasks: SomeSlice[tasks.Task](nil), Todos: SomeSlice[Todo](nil),
			Artifacts: SomeSlice[coreapi.ArtifactInfo](nil), Swarm: SomeField[*ChatSwarm](nil), AgentTree: SomeField[*ChatAgentTree](nil),
			Process: true, CanEnd: true, Finished: []string{},
			Commands: SomeSlice[chat.Command](nil), RawUsage: SomeField[*usage.Usage](nil),
			RawQueued: SomeSlice([]coreapi.Message{{UUID: "q1", Text: "接着检查测试", Images: []coreapi.Image{}, Files: []string{}}}),
			Composer: SomeField(&Composer{
				Rev: 1, Ready: true, Attachments: []Attachment{}, Problems: []string{}, Process: true,
				Model: ModelMenu{
					Available: true, CanOpen: true, Harness: true, Chosen: "opus", ChosenName: "Opus 4.6", InUse: "Opus 4.6",
					Latest: []Choice{{Value: "opus", Name: "Opus 4.6"}}, Older: []Choice{},
				},
				Effort: "high", AppliedEffort: "high", EffortLevels: []string{"low", "medium", "high"},
				Mode: "default", ModeLabel: "默认", Modes: []Choice{{Value: "default", Name: "默认"}},
				Queued: []Queued{{UUID: "q1", Preview: "接着检查测试"}},
				Usage: UsageView{
					AppliedEffort: "high", ShowTotals: true, ShowCacheRead: true, ShowCacheWrite: true, CacheHitRate: "80.0%",
					Input: "10", CacheRead: "80", CacheWrite: "10", Output: "20", Cost: "$0.0100", TurnCount: 1,
					Turns: []TurnView{{
						N: 1, Duration: "3 秒", Cost: "$0.0100",
						Detail: "输入 10 · 缓存读 80 (80.0%) · 缓存写 10 · 输出 20",
					}},
				},
			}),
		}},
		Side: Side{
			Background: []BackgroundChat{}, Alerts: []Alert{},
		},
	}

	patchSessions := []Session{
		{Backend: "dev-1", ID: "s1", Harness: "claude", Title: "新标题", Place: "proj", Updated: 1700000001000},
	}
	emptyFullState := State{
		Seq: 5, Devices: []Device{}, Sessions: []Session{},
		ForegroundConvID: "", Conversations: []Chat{},
		Side: Side{Background: []BackgroundChat{}, Alerts: []Alert{}},
	}

	cases := []struct {
		file  string
		value any
		make  func() any
	}{
		{file: "state_full.json", value: fullState, make: func() any { return new(State) }},
		{file: "state_delta_empty.json", value: StateDelta{Seq: 3, BaseSeq: 3}, make: func() any { return new(StateDelta) }},
		{file: "state_delta_patch.json", value: StateDelta{Seq: 4, BaseSeq: 3, Sessions: &patchSessions}, make: func() any { return new(StateDelta) }},
		{file: "state_delta_full.json", value: StateDelta{Seq: 5, BaseSeq: 0, Full: true, State: &emptyFullState}, make: func() any { return new(StateDelta) }},
		{file: "state_android.json", value: androidState(), make: func() any { return new(State) }},
		{file: "state_delta_android.json", value: androidDelta(), make: func() any { return new(StateDelta) }},
		{file: "error_reply.json", value: ErrorReply{Error: "unknown method: nope"}, make: func() any { return new(ErrorReply) }},
		{file: "ok_reply.json", value: OKReply{OK: true}, make: func() any { return new(OKReply) }},
		{file: "action_confirm_reply.json", value: ActionReply{OK: false, Confirm: &hub.ActionConfirm{
			Title:   "结束这个对话？",
			Summary: "该对话仍在进行（正在回答、等待确认或有后台任务），结束将一并停止。对话记录会保留，之后可从历史对话中继续。",
			Button:  "结束",
		}}, make: func() any { return new(ActionReply) }},
		{file: "text_reply.json", value: TextReply{Text: "MIT License"}, make: func() any { return new(TextReply) }},
		{file: "path_reply.json", value: PathReply{Path: "/tmp/zeta-diag-20260615-120000.zip"}, make: func() any { return new(PathReply) }},
	}

	for _, tc := range cases {
		t.Run(tc.file, func(t *testing.T) {
			fixtureBytes, err := os.ReadFile(filepath.Join("testdata", tc.file))
			if err != nil {
				t.Fatalf("read fixture %s: %v", tc.file, err)
			}
			gotBytes, err := json.Marshal(tc.value)
			if err != nil {
				t.Fatalf("marshal %T: %v", tc.value, err)
			}
			var want, got any
			if err := json.Unmarshal(fixtureBytes, &want); err != nil {
				t.Fatalf("unmarshal fixture %s: %v", tc.file, err)
			}
			if err := json.Unmarshal(gotBytes, &got); err != nil {
				t.Fatalf("unmarshal got %s: %v", tc.file, err)
			}
			if !reflect.DeepEqual(want, got) {
				t.Fatalf("%s mismatch:\nwant: %s\ngot:  %s", tc.file, fixtureBytes, gotBytes)
			}

			dst := tc.make()
			dec := json.NewDecoder(bytes.NewReader(fixtureBytes))
			dec.DisallowUnknownFields()
			if err := dec.Decode(dst); err != nil {
				t.Fatalf("strict decode %s into %T: %v", tc.file, dst, err)
			}
		})
	}
}

// androidBackgroundChat 是 state_android.json 里统一 conversations 通道中的后台对话：会话号来自会话记录（model_from_session）。
func androidBackgroundChat() Chat {
	return Chat{
		ConvID: "c-8", Backend: "dev-2", Session: "s3", Harness: "agy", Title: "后台跑测试", Device: "pc", Cwd: "/home/me/notes",
		Connected: true, Busy: true,
		Prompts: SomeSlice[prompt.Prompt](nil), Items: []chat.ItemsChange{},
		Tasks: SomeSlice[tasks.Task](nil), Todos: SomeSlice[Todo](nil),
		Artifacts: SomeSlice[coreapi.ArtifactInfo](nil), Swarm: SomeField[*ChatSwarm](nil), AgentTree: SomeField[*ChatAgentTree](nil),
		Composer: SomeField[*Composer](nil), Commands: SomeSlice[chat.Command](nil),
		RawUsage: SomeField[*usage.Usage](nil), RawQueued: SomeSlice[coreapi.Message](nil),
		Finished: []string{}, ModelFromSession: true,
	}
}

// androidState 是 state_android.json：Android 解码器读的可选字段（零值省略，state_full.json 里不出现）都取非零值，
// HubStateFixturesTest 逐个断言，任一边改了字段名都会失败。
func androidState() State {
	contextTokens, contextWindow, compactAt, durationMs := int64(50000), int64(200000), int64(160000), int64(1200)
	cost, autoCompact := 0.5, true
	fraction, compactFraction := float32(0.25), float32(0.8)
	tokens := usage.Tokens{Input: 10, Output: 20, CacheRead: 30, CacheWrite: 40}
	notes := chat.Link{Harness: "agy", Session: "s2", Cwd: "/home/me/notes", Title: "整理笔记", Host: "pc-host"}.String()
	fg := Chat{
		ConvID: "c-7", Backend: "dev-2", Session: "s2", Harness: "agy", Title: "整理笔记", Device: "pc", Cwd: "/home/me/notes",
		Connected: true, Model: "gemini-3-pro",
		Prompts: SomeSlice[prompt.Prompt](nil), Items: []chat.ItemsChange{},
		Tasks: SomeSlice[tasks.Task](nil), Todos: SomeSlice[Todo](nil),
		Artifacts: SomeSlice[coreapi.ArtifactInfo](nil), Swarm: SomeField[*ChatSwarm](nil), AgentTree: SomeField[*ChatAgentTree](nil),
		Process: true, CanEnd: true, Finished: []string{},
		Composer: SomeField(&Composer{
			Rev: 2, Ready: true, Attachments: []Attachment{}, Problems: []string{}, Process: true,
			Model: ModelMenu{
				Available: true, CanOpen: true, Harness: true, InUse: "Gemini 3 Pro", InUseDefault: true,
				Orchestrators: []Choice{{Value: "gemini-3-pro", Name: "Gemini 3 Pro"}},
				Latest:        []Choice{{Value: "gemini-3-flash", Name: "Gemini 3 Flash"}}, Older: []Choice{},
			},
			EffortLevels: []string{}, Mode: "plan", ModeLabel: "计划",
			Modes: []Choice{{Value: "plan", Name: "计划"}, {Value: "default", Name: "默认"}},
			Agent: "reviewer", ExtraDirs: []string{"/home/me/lib"}, Sandbox: true, CanEditLaunch: true,
			Queued:   []Queued{{UUID: "q2", Preview: "再跑一遍", Images: 1}},
			Usage:    UsageView{Input: "0", CacheRead: "0", CacheWrite: "0", Output: "0", Cost: "—", Turns: []TurnView{}},
			AllowAll: &chat.AllowAll{On: true, Locked: true},
		}),
		SessionLink:    notes,
		Key:            "k-7",
		LoadingHistory: true,
		ChosenModel:    "gemini-3-pro",
		ConvMode:       &chat.Mode{User: "plan", Process: "default"},
		Commands:       SomeSlice([]chat.Command{{Name: "review", Description: "审查改动", ArgumentHint: "[文件]"}}),
		RawUsage: SomeField(&usage.Usage{
			ContextTokens: &contextTokens, ContextEstimated: true, ContextWindow: &contextWindow, Model: "gemini-3-pro",
			Turns:       []usage.Turn{{Tokens: tokens, CostUSD: &cost, DurationMs: &durationMs, CostEstimated: true}},
			Compactions: 1, AppliedEffort: "medium", AutoCompact: &autoCompact, CompactAt: &compactAt,
			Total: tokens, TotalCost: &cost, CostPartial: true, CostEstimated: true,
			Fraction: &fraction, CompactFraction: &compactFraction, Level: usage.LevelWarning,
		}),
		LastActivity: 1700000003000,
		RawQueued: SomeSlice([]coreapi.Message{{
			UUID: "q2", Text: "再跑一遍", Files: []string{"/home/me/a.png"},
			Images: []coreapi.Image{{MediaType: "image/png", Data: []byte("png"), Original: "/home/me/a.png"}},
		}}),
		Recalled: &coreapi.Message{UUID: "r1", Text: "撤回的那条", Images: []coreapi.Image{}, Files: []string{}},
	}
	return State{
		Seq: 7,
		Devices: []Device{
			{ID: "local", Name: "本机", CustomName: "手机 Debian", Home: "/home/zeta", DefaultCwd: "/workspace", DefaultHarness: "claude", NeedsDebian: true},
			{ID: "dev-2", Name: "pc", Hostname: "pc-host", Target: "me@pc", Home: "/home/me", Fingerprint: "SHA256:def", Via: "debian", DefaultHarness: "agy", NeedsDebian: true},
		},
		LocalName: "我的手机",
		Listed:    "",
		Backend:   "dev-2",
		Sessions: []Session{{
			Backend: "dev-2", ID: "s2", Harness: "agy", Title: "整理笔记", Place: "notes", Updated: 1700000002000,
			File: "/home/me/.gemini/antigravity/conversations/s2.pb", Cwd: "/home/me/notes",
			Preview: "[图片]", PreviewCode: "previewImage", SessionLink: notes,
		}},
		ForegroundConvID: "c-7",
		Conversations:    []Chat{fg, androidBackgroundChat()},
		Side: Side{
			Background:      []BackgroundChat{{Backend: "dev-2", ID: "s3", Title: "后台跑测试", Activity: "background", Tasks: 2, Harness: "agy"}},
			Alerts:          []Alert{},
			DraftsForgotten: []string{"s-old"},
		},
	}
}

// androidDelta 是 state_delta_android.json：增量里单独带的本机名、统一 conversations 补丁（省略未变大字段）与移除墓碑。
func androidDelta() StateDelta {
	localName := "新手机名"
	bg := Chat{
		ConvID: "c-8", Backend: "dev-2", Session: "s3", Harness: "agy", Title: "后台跑测试", Device: "pc", Cwd: "/home/me/notes",
		Connected: true, Busy: false, Items: []chat.ItemsChange{}, Finished: []string{}, ModelFromSession: true,
	}
	return StateDelta{
		Seq:            8,
		BaseSeq:        7,
		Cursor:         "eyJzIjo4fQ",
		LocalName:      &localName,
		Conversations:  []Chat{bg},
		RemovedConvIDs: []string{"c-9"},
	}
}

func TestPanicRecoveryKeepsCoreAlive(t *testing.T) {
	onLoop("test.panic.loop", func(*Core, none) (any, error) {
		panic("loop route boom")
	})
	blocking("test.panic.blocking", func(*Core, none) (any, error) {
		panic("blocking route boom")
	})
	t.Cleanup(func() {
		delete(routes, "test.panic.loop")
		delete(routes, "test.panic.blocking")
	})

	c, _ := newCore(t)
	// 1. onLoop 路由 panic：Core.Call 必须返回 error，且不带崩 loop
	if why := failure(c, "test.panic.loop", ""); !strings.Contains(why, "loop route boom") {
		t.Fatalf("expected panic error from onLoop, got %q", why)
	}
	// 2. blocking 路由 panic：Core.Call 必须返回 error
	if why := failure(c, "test.panic.blocking", ""); !strings.Contains(why, "blocking route boom") {
		t.Fatalf("expected panic error from blocking, got %q", why)
	}
	// 3. post 后台任务 panic：隔离在单次 job 内
	c.post(func() { panic("posted task boom") })
	c.Do(func() {})

	// 4. 后续正常请求照常工作
	call[OKReply](t, c, "search", map[string]string{"query": "probe"})
	st := fullState(t, c)
	if !st.Side.Searching || st.Seq == 0 {
		t.Fatalf("core did not recover cleanly: %+v", st)
	}
}

func TestSwarmContractCompatibility(t *testing.T) {
	// 旧端 / iOS 仅解码 SwarmState 的旧字段（title、members[{name, model, role, status}]），
	// 新字段全部为只加不改的可选字段，且 members 即使为空也必须是数组 [] 而非 null。
	raw, err := json.Marshal(coreapi.SwarmState{
		Title:             "发布",
		Members:           []coreapi.SwarmMember{{Name: "w1", Model: "sonnet", Role: "worker", Status: "working", ConversationID: "c1"}},
		WorkingCount:      1,
		AlertCount:        0,
		RemoteUnsupported: false,
		Backend:           "local",
	})
	if err != nil {
		t.Fatal(err)
	}
	var legacy struct {
		Title   string `json:"title"`
		Members []struct {
			Name   string `json:"name"`
			Model  string `json:"model"`
			Role   string `json:"role"`
			Status string `json:"status"`
		} `json:"members"`
	}
	if err := json.Unmarshal(raw, &legacy); err != nil {
		t.Fatalf("旧端结构解码失败：%v", err)
	}
	if legacy.Title != "发布" || len(legacy.Members) != 1 || legacy.Members[0].Name != "w1" || legacy.Members[0].Status != "working" {
		t.Fatalf("旧端解码内容不对：%+v", legacy)
	}

	// SwarmPage 与 SwarmEarlierReply 严格往返校验。
	reply := SwarmEarlierReply{
		Messages:    []chat.SwarmBoardMessage{{SwarmMessage: coreapi.SwarmMessage{Seq: 1, Agent: "coordinator", Text: "hi"}, Tokens: []chat.SwarmTextToken{{Kind: chat.SwarmTokenPlain, Text: "hi"}}}},
		Omitted:     0,
		Total:       1,
		BoardEpoch:  1,
		Located:     true,
		Found:       true,
		LocateSeq:   1,
		LocateIndex: 0,
		Board: SwarmPage{
			Watched:           true,
			Loaded:            true,
			Rev:               2,
			ID:                "sw-1",
			Title:             "发布",
			Subtitle:          "1 working",
			Head:              1,
			Total:             1,
			Channels:          []coreapi.SwarmChannel{},
			VisibleChannels:   []coreapi.SwarmChannel{},
			Alerts:            []SwarmAlertView{{SwarmAlert: coreapi.SwarmAlert{ID: "a1", Kind: "stuck", Member: "w1"}, Text: "w1 stuck"}},
			Members:           []SwarmMemberView{{SwarmBoardMember: coreapi.SwarmBoardMember{Name: "w1", Status: "working"}, StatusText: "Working", DisplayStatusText: "Working", RoleText: "Worker"}},
			ActiveMembers:     []SwarmMemberView{{SwarmBoardMember: coreapi.SwarmBoardMember{Name: "w1", Status: "working"}, StatusText: "Working", DisplayStatusText: "Working", RoleText: "Worker"}},
			TerminatedMembers: []SwarmMemberView{},
			Messages:          []chat.SwarmBoardMessage{{SwarmMessage: coreapi.SwarmMessage{Seq: 1, Agent: "coordinator", Text: "hi"}, Tokens: []chat.SwarmTextToken{{Kind: chat.SwarmTokenPlain, Text: "hi"}}}},
		},
	}
	encoded, err := json.Marshal(reply)
	if err != nil {
		t.Fatal(err)
	}
	var decoded SwarmEarlierReply
	dec := json.NewDecoder(bytes.NewReader(encoded))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&decoded); err != nil {
		t.Fatalf("SwarmEarlierReply 严格解码失败：%v", err)
	}
	if !reflect.DeepEqual(reply, decoded) {
		t.Fatalf("SwarmEarlierReply 往返不一致：\nwant: %+v\ngot:  %+v", reply, decoded)
	}

	// ConfigHostsReply 严格往返校验：空结果必须编成 JSON 数组 [] 而非 null。
	for _, sample := range []ConfigHostsReply{
		{Hosts: []string{}},
		{Hosts: []string{"dev-box", "prod-box"}},
	} {
		raw, err := json.Marshal(sample)
		if err != nil {
			t.Fatal(err)
		}
		if len(sample.Hosts) == 0 && string(raw) != `{"hosts":[]}` {
			t.Fatalf("empty ConfigHostsReply = %s, want {\"hosts\":[]}", raw)
		}
		var out ConfigHostsReply
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&out); err != nil {
			t.Fatalf("ConfigHostsReply 严格解码失败：%v", err)
		}
		if !reflect.DeepEqual(sample, out) {
			t.Fatalf("ConfigHostsReply 往返不一致：want=%+v got=%+v", sample, out)
		}
	}
}

// TestCoreForwardContract 锁住 "core" 透传允许方法白名单、slowMethods 超时表以及中枢 claudecfg.* 载荷形状。
func TestCoreForwardContract(t *testing.T) {
	// 1. 允许透传的方法前缀与精确方法清单。
	for _, allowed := range []string{
		"config.memory.read",
		"config.skills.import",
		"config.agents.list",
		"config.permissions.read",
		"config.mcp.addStdio",
		"config.agy.settings.read",
		"config.agy.settings.update",
		"config.plugins.install",
		"config.hooks.read",
		"config.sidecars.list",
		"system.cli",
		"system.cli_update",
		"system.cli_install",
		"diag.list",
		"storage.scan",
		"images.file",
		"sessions.image",
		"sessions.export",
		"sessions.lookup",
		"conv.image",
		"conv.tool_detail",
	} {
		if !forwardable(allowed) {
			t.Errorf("%q 必须允许经 core 透传", allowed)
		}
	}
	for _, blocked := range []string{
		"conv.send",
		"conv.open",
		"sessions.delete",
		"sessions.rename",
		"accounts.list",
		"accounts.switch",
		"quota.get",
	} {
		if forwardable(blocked) {
			t.Errorf("%q 不得绕过中枢经 core 透传", blocked)
		}
	}

	// 2. 慢操作超时表：所有慢配置与 CLI 维护方法必须大于默认 coreTimeout。
	for _, slowMethod := range []string{
		"config.skills.import",
		"config.mcp.status",
		"config.mcp.tools",
		"config.mcp.addHttp",
		"config.mcp.addStdio",
		"config.mcp.remove",
		"config.mcp.setToken",
		"config.plugins.install",
		"config.plugins.uninstall",
		"config.plugins.update",
		"sessions.export",
		"system.cli_update",
		"system.cli_install",
	} {
		d, ok := slowMethods[slowMethod]
		if !ok || d <= coreTimeout {
			t.Errorf("slowMethods[%q] = %v (ok=%v), 必须大于 coreTimeout (%v)", slowMethod, d, ok, coreTimeout)
		}
	}

	// 3. 中枢 claudecfg.models（含 orchestratorModels）与 claudecfg.defaults 严格往返校验。
	autoCompact := true
	modelsReply := modelChoices{
		Source: "harness",
		Models: []ModelChoice{{Value: "gemini-3-pro", Label: "Gemini 3 Pro", ID: "gemini-3-pro", EffortLevels: []string{"low", "high"}}},
		OrchestratorModels: []cfg.OrchestratorModel{{
			Value: "gemini-3-pro", Label: "Gemini 3 Pro", ID: "gemini-3-pro",
			EffortLevels: []string{"low", "high"}, DefaultEffort: "high",
		}},
	}
	rawModels, err := json.Marshal(modelsReply)
	if err != nil {
		t.Fatal(err)
	}
	var gotModels modelChoices
	dec := json.NewDecoder(bytes.NewReader(rawModels))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&gotModels); err != nil {
		t.Fatalf("modelChoices strict decode: %v", err)
	}
	if !reflect.DeepEqual(modelsReply, gotModels) {
		t.Fatalf("modelChoices mismatch: want=%+v got=%+v", modelsReply, gotModels)
	}

	defaultsReply := cfg.DeviceDefaults{
		Defaults: coreapi.Defaults{
			Model: "opus", PermissionMode: "default", Efforts: []coreapi.ModelEffort{},
			AutoCompactEnabled: &autoCompact,
		},
		Local: cfg.LocalSettings{
			AutoCompact: true, CompactPercent: 70, CompactPercents: cfg.CompactPercents, AutoTitle: true, Cwd: "/work",
		},
		Effort: cfg.EffortConfig{
			Mode: sessionproto.EffortFixed,
			Rows: []cfg.EffortRow{
				{Model: "claude-opus-5-5", Title: "Opus 5.5", Value: "high", Levels: []string{"low", "medium", "high"}},
				{Model: "", Value: "", Levels: []string{"low", "medium", "high"}},
			},
			DefaultLevels: []string{"low", "medium", "high"},
		},
	}
	rawDefaults, err := json.Marshal(defaultsReply)
	if err != nil {
		t.Fatal(err)
	}
	var gotDefaults cfg.DeviceDefaults
	dec2 := json.NewDecoder(bytes.NewReader(rawDefaults))
	dec2.DisallowUnknownFields()
	if err := dec2.Decode(&gotDefaults); err != nil {
		t.Fatalf("DeviceDefaults strict decode: %v", err)
	}
	if !reflect.DeepEqual(defaultsReply, gotDefaults) {
		t.Fatalf("DeviceDefaults mismatch: want=%+v got=%+v", defaultsReply, gotDefaults)
	}
}
