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
	"github.com/dzshzx/Zeta/hub"
	"github.com/dzshzx/Zeta/hub/chat"
	"github.com/dzshzx/Zeta/hub/dirpicker"
	cfg "github.com/dzshzx/Zeta/hub/harnesscfg"
)

func TestRegisteredMethodsIncludesCoreProtocol(t *testing.T) {
	methods := RegisteredMethods()
	if !slices.IsSorted(methods) {
		t.Fatalf("RegisteredMethods() must be sorted: %v", methods)
	}
	for _, mustHave := range []string{
		"state.delta", "app.set_timezone",
		"hostkey.fetch", "probe", "add", "remove", "open", "new", "close", "list", "backend",
		"device.setkey", "device.trust_hostkey", "device.clear_key", "device.check",
		"dirpicker.open", "dirpicker.go", "dirpicker.set", "dirpicker.confirm", "dirpicker.close", "device.setcwd",
		"prefs", "prefs.set", "pins.list", "pins.import",
		"composer.suggest", "composer.complete", "composer.settings_command",
		"core", "sessions.lookup", "sessions.lookup_any", "harnesscfg.defaults", "harnesscfg.setdefaults", "harnesscfg.local", "harnesscfg.setlocal", "harnesscfg.models",
		"watch", "swarm", "swarm.earlier", "agent_tree", "agent_tree.message",
		"subagent.controls", "subagent.send",
		"files.ls", "files.stat", "files.read", "files.download", "files.archive_ls", "files.archive_entry",
	} {
		if !slices.Contains(methods, mustHave) {
			t.Fatalf("RegisteredMethods() missing %q", mustHave)
		}
	}
	for _, removed := range []string{
		"harnesscfg.assistant_effort",
		"speech.check", "speech.open", "speech.push", "speech.finish", "speech.cancel",
	} {
		if slices.Contains(methods, removed) {
			t.Fatalf("RegisteredMethods() should not contain removed method %q", removed)
		}
	}
}

func TestJSONContractFixtures(t *testing.T) {
	fullState := contractFullState()
	patchDelta := contractDeltaPatch()
	emptyFullState := State{
		Seq: 5, Devices: []Device{}, Sessions: []Session{},
		ForegroundConvID: "", Conversations: []Chat{},
		Side: Side{Background: []BackgroundChat{}},
	}

	cases := []struct {
		file  string
		value any
		make  func() any
	}{
		{file: "state_full.json", value: fullState, make: func() any { return new(State) }},
		{file: "state_delta_empty.json", value: StateDelta{Seq: 3, BaseSeq: 3}, make: func() any { return new(StateDelta) }},
		{file: "state_delta_patch.json", value: patchDelta, make: func() any { return new(StateDelta) }},
		{file: "state_delta_full.json", value: StateDelta{Seq: 5, BaseSeq: 0, Full: true, State: &emptyFullState}, make: func() any { return new(StateDelta) }},
		{file: "error_reply.json", value: ErrorReply{Error: "unknown method: nope"}, make: func() any { return new(ErrorReply) }},
		{file: "ok_reply.json", value: OKReply{OK: true}, make: func() any { return new(OKReply) }},
		{file: "action_confirm_reply.json", value: ActionReply{OK: false, Confirm: &hub.ActionConfirm{
			Title:   "结束这个对话？",
			Summary: "该对话仍在进行（正在回答、等待确认或有后台任务），结束将一并停止。对话记录会保留，之后可从历史对话中继续。",
			Button:  "结束",
		}}, make: func() any { return new(ActionReply) }},
		{file: "harnesscfg_models.json", value: contractHarnessCfgModels(), make: func() any { return new(modelChoices) }},
		{file: "harnesscfg_defaults.json", value: contractHarnessCfgDefaults(), make: func() any { return new(deviceDefaults) }},
		{file: "accounts.json", value: contractAccounts(), make: func() any { return new(Accounts) }},
		{file: "dirpicker.json", value: contractDirPicker(), make: func() any { return new(DirPickerSnapshot) }},
		{file: "system_harnesses.json", value: contractSystemHarnesses(), make: func() any { return new(sessionproto.HarnessesReply) }},
	}

	for _, tc := range cases {
		t.Run(tc.file, func(t *testing.T) {
			path := filepath.Join("testdata", tc.file)
			gotBytes, err := json.Marshal(tc.value)
			if err != nil {
				t.Fatalf("marshal %T: %v", tc.value, err)
			}
			if os.Getenv("UPDATE_GOLDEN") == "1" {
				var buf bytes.Buffer
				if err := json.Indent(&buf, gotBytes, "", "  "); err != nil {
					t.Fatalf("indent %s: %v", tc.file, err)
				}
				buf.WriteByte('\n')
				if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
					t.Fatalf("write fixture %s: %v", tc.file, err)
				}
			}
			fixtureBytes, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("read fixture %s: %v", tc.file, err)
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
			if tc.file == "state_full.json" {
				st := dst.(*State)
				if len(st.Devices) != 2 {
					t.Fatalf("state_full.json devices len = %d, want 2", len(st.Devices))
				}
				dev := st.Devices[1]
				if !dev.SettingsReady || dev.Settings.DefaultHarness != "agy" {
					t.Fatalf("state_full.json dev-2 SettingsReady/DefaultHarness 异常：%+v", dev)
				}
				if dev.Settings.ThinkingTranslateReasoningEffort != "none" {
					t.Fatalf("state_full.json ThinkingTranslateReasoningEffort = %q, want none", dev.Settings.ThinkingTranslateReasoningEffort)
				}
				if !dev.Settings.FastGUIEnabled || dev.Settings.FastGUIActiveID != "ep-primary" || dev.Settings.FastGUIMaxTurns != 60 || len(dev.Settings.FastGUIEndpoints) != 2 {
					t.Fatalf("state_full.json FastGUI 投影往返不匹配：%+v", dev.Settings)
				}
				wantPrimary := sessionproto.FastGUIEndpoint{
					ID:              "ep-primary",
					Name:            "主力视觉",
					BaseURL:         "https://vision.example.com/v1",
					Model:           "vision-pro",
					ReasoningEffort: "low",
					HasKey:          true,
					KeyRev:          2,
				}
				wantBackup := sessionproto.FastGUIEndpoint{
					ID:            "ep-backup",
					Name:          "本地备用",
					BaseURL:       "http://127.0.0.1:8000/v1",
					Model:         "local-vision",
					AllowFailover: true,
				}
				if dev.Settings.FastGUIEndpoints[0] != wantPrimary || dev.Settings.FastGUIEndpoints[1] != wantBackup {
					t.Fatalf("state_full.json FastGUIEndpoints 往返不匹配：got=%+v", dev.Settings.FastGUIEndpoints)
				}
			}
		})
	}
}

func contractBackgroundChat() Chat {
	return Chat{
		ConvID: "c-8", Backend: "dev-2", Session: "s3", Harness: "agy", Title: "后台跑测试", Cwd: "/home/me/notes",
		Connected: true, Busy: true,
		Prompts: SomeSlice[prompt.Prompt](nil), Items: []chat.ItemsChange{},
		Tasks: SomeSlice[tasks.Task](nil), Todos: SomeSlice[Todo](nil),
		Artifacts: SomeSlice[coreapi.ArtifactInfo](nil), Swarm: SomeField[*coreapi.SwarmState](nil), AgentTree: SomeField[*ChatAgentTree](nil),
		Composer: SomeField[*Composer](nil), ConfigOptions: SomeSlice[chat.ConfigOption](nil), Commands: SomeSlice[chat.Command](nil),
		RawQueued: SomeSlice[coreapi.Message](nil),
	}
}

func contractFullState() State {
	fraction := float32(0.25)
	notes := chat.Link{Harness: "agy", Session: "s2", Cwd: "/home/me/notes", Title: "整理笔记", Host: "pc-host"}.String()
	basicChat := Chat{
		ConvID: "c-1", Backend: "dev-1", Session: "s1", Harness: "agy", Title: "修 Bug",
		Cwd: "/home/me/proj", Connected: true, Busy: true, Model: "gemini-4-neon",
		Prompts: SomeSlice[prompt.Prompt](nil), Items: []chat.ItemsChange{},
		Tasks: SomeSlice[tasks.Task](nil), Todos: SomeSlice[Todo](nil),
		Artifacts: SomeSlice[coreapi.ArtifactInfo](nil), Swarm: SomeField[*coreapi.SwarmState](nil), AgentTree: SomeField[*ChatAgentTree](nil),
		Process: true, CanEnd: true,
		ConfigOptions: SomeSlice[chat.ConfigOption](nil),
		Commands:      SomeSlice[chat.Command](nil),
		RawQueued:     SomeSlice([]coreapi.Message{{UUID: "q1", Text: "接着检查测试", Images: []coreapi.Image{}, Files: []string{}}}),
		Composer: SomeField(&Composer{
			Model: ModelMenu{
				Available: true, CanOpen: true, Chosen: "gemini-4-neon", ChosenName: "Gemini 4 Neon",
				Latest: []Choice{{Value: "gemini-4-neon", Name: "Gemini 4 Neon"}}, Older: []Choice{},
			},
			Effort: "high", AppliedEffort: "high", EffortLevels: []string{"low", "medium", "high"},
			Speed: chat.SpeedSpec{Active: "priority", Choices: []chat.MenuChoice{{Value: "default", Name: "标准"}, {Value: "priority", Name: "Fast"}}},
			Mode:  "default", ModeLabel: "默认", Modes: []Choice{{Value: "default", Name: "默认"}},
			Queued: []Queued{{UUID: "q1", Preview: "接着检查测试"}},
			Usage: UsageView{
				Level: "normal", AppliedEffort: "high", ShowTotals: true, ShowCacheRead: true, ShowCacheWrite: true, CacheHitRate: "80.0%",
				Input: "10", CacheRead: "80", CacheWrite: "10", Output: "20", Cost: "$0.0100", TurnCount: 1,
				Turns: []TurnView{{
					N: 1, Duration: "3 秒", Cost: "$0.0100",
					Detail: "输入 10 · 缓存读 80（80.0%） · 缓存写 10 · 输出 20",
				}},
			},
		}),
	}
	richChat := Chat{
		ConvID: "c-7", Backend: "dev-2", Session: "s2", Harness: "agy", CanSwitchHarness: false, Title: "整理笔记", Cwd: "/home/me/notes",
		Connected: true, Model: "gemini-3-pro",
		Prompts: SomeSlice[prompt.Prompt](nil), Items: []chat.ItemsChange{},
		Tasks: SomeSlice[tasks.Task](nil), Todos: SomeSlice([]Todo{{Key: "t1", Content: "整理笔记", Status: "in_progress", Priority: "high"}}),
		Artifacts: SomeSlice[coreapi.ArtifactInfo](nil), Swarm: SomeField[*coreapi.SwarmState](nil), AgentTree: SomeField[*ChatAgentTree](nil),
		Process: true, CanEnd: true,
		ConfigOptions:  SomeSlice([]chat.ConfigOption{{ID: "mode", Name: "Mode", Category: "mode", CurrentValue: "plan", Options: []chat.ConfigOptionChoice{{Value: "plan", Name: "Plan"}}}}),
		StopReason:     "end_turn",
		NextSuggestion: "继续补全单测",
		Composer: SomeField(&Composer{
			Model: ModelMenu{
				Available: true, CanOpen: true, Chosen: "gemini-3-pro", ChosenName: "Gemini 3 Pro",
				Orchestrators: []Choice{{Value: "gemini-3-pro", Name: "Gemini 3 Pro"}},
				Latest:        []Choice{{Value: "gemini-3-flash", Name: "Gemini 3 Flash"}}, Older: []Choice{},
			},
			AppliedEffort: "medium", EffortLevels: []string{}, Mode: "plan", ModeLabel: "计划",
			Modes: []Choice{{Value: "plan", Name: "计划"}, {Value: "default", Name: "默认"}},
			Agent: "reviewer", ExtraDirs: []string{"/home/me/lib"}, Sandbox: true, CanEditLaunch: true,
			Queued: []Queued{{UUID: "q2", Preview: "再跑一遍"}},
			Usage: UsageView{
				Fraction: &fraction, Level: "warning", Context: "50K / 200K · 25.0%",
				ContextKnown: true, ContextEstimated: true, Compactions: 1,
				Model: "Gemini 3 Pro", AppliedEffort: "medium",
				ShowTotals: true, ShowCacheRead: true, ShowCacheWrite: true, CacheHitRate: "37.5%",
				Input: "10", CacheRead: "30", CacheWrite: "40", Output: "20",
				ThoughtTokens: "500", TotalThoughtTokens: 500,
				Cost: "≈$0.5000", CostPartial: true, Earlier: false, TurnCount: 1,
				Turns: []TurnView{{
					N: 1, Duration: "1 秒", ThoughtTokens: 500, Cost: "≈$0.5000",
					Detail: "输入 10 · 缓存读 30（37.5%） · 缓存写 40 · 输出 20",
				}},
			},
			AllowAll: &chat.AllowAll{On: true, Locked: true},
		}),
		SessionLink:    notes,
		Key:            "k-7",
		LoadingHistory: true,
		ChosenModel:    "gemini-3-pro",
		ConvMode:       &chat.Mode{User: "plan", Process: "default", Native: "plan"},
		Commands:       SomeSlice([]chat.Command{{Name: "review", Description: "审查改动", ArgumentHint: "[文件]"}}),
		LastActivity:   1700000003000,
		RawQueued: SomeSlice([]coreapi.Message{{
			UUID: "q2", Text: "再跑一遍", Files: []string{"/home/me/a.png"},
			Images: []coreapi.Image{{MediaType: "image/png", Data: []byte("png"), Original: "/home/me/a.png"}},
		}}),
		Recalled: &coreapi.Message{UUID: "r1", Text: "撤回的那条", Images: []coreapi.Image{}, Files: []string{}},
	}
	return State{
		Seq: 7,
		Devices: []Device{
			{
				ID: "dev-1", Name: "box", CustomName: "工作站", Hostname: "box-host",
				Target: "me@box", Home: "/home/me", DefaultCwd: "/home/me/work",
				Off: false, HostKey: "AAAAC3NzaC1lZDI1NTE5AAAA", Fingerprint: "SHA256:abc",
				Key:      "zeta",
				Settings: sessionproto.CoreSettings{DefaultHarness: "agy"},
				Harnesses: &[]sessionproto.HarnessInfo{{
					Name:  "agy",
					Names: sessionproto.HarnessNames{Title: "Antigravity", Short: "Antigravity", CLI: "Antigravity CLI", Command: "agy"},
					Files: sessionproto.HarnessFiles{Instructions: "AGENTS.md", GlobalRules: "~/.gemini/config/rules/AGENTS.md", ConfigDir: "~/.gemini",
						Settings: "~/.gemini/settings.json", Agents: "~/.gemini/agents", Skills: "~/.gemini/skills"},
					Login:                 sessionproto.LoginCodeOrURL,
					Relay:                 sessionproto.HarnessRelay{Protocol: "Gemini API", KeyHint: "AIza…", URLOptional: true},
					RuleExample:           "command(git status)",
					Caps:                  sessionproto.HarnessCaps{Sandbox: true, AllowAll: true, Effort: sessionproto.EffortPerModel},
					PermissionModeOptions: []sessionproto.HarnessOption{{Value: "default", Label: "默认"}, {Value: "plan", Label: "计划"}},
					DefaultMode:           "default",
					ModeUnset:             sessionproto.HarnessOption{Value: "", Label: "默认模式", LabelCode: "harnessModeUnset"},
					SubagentModels:        []sessionproto.HarnessOption{{Value: "", Label: "默认", LabelCode: "harnessModelDefault"}, {Value: "gemini-4-neon", Label: "Gemini 4 Neon"}},
					Tools:                 []sessionproto.HarnessTool{{Name: "read_file", Label: "读取文件", LabelCode: "harnessToolRead", Common: true}},
				}},
			},
			{
				ID: "dev-2", Name: "pc", Hostname: "pc-host", Target: "me@pc", Home: "/home/me",
				Fingerprint:   "SHA256:def",
				SettingsReady: true,
				Settings: sessionproto.CoreSettings{
					DefaultHarness:                   "agy",
					AutoTitle:                        true,
					NextSuggestion:                   true,
					IdleMinutes:                      15,
					ThinkingTranslateEnabled:         true,
					ThinkingTranslateBaseURL:         "https://api.example.com/v1",
					ThinkingTranslateModel:           "gpt-4o-mini",
					ThinkingTranslateReasoningEffort: "none",
					ThinkingTranslateHasKey:          true,
					ThinkingTranslateKeyRev:          2,
					FastGUIEnabled:                   true,
					FastGUIActiveID:                  "ep-primary",
					FastGUIEndpoints: []sessionproto.FastGUIEndpoint{
						{
							ID:              "ep-primary",
							Name:            "主力视觉",
							BaseURL:         "https://vision.example.com/v1",
							Model:           "vision-pro",
							ReasoningEffort: "low",
							HasKey:          true,
							KeyRev:          2,
						},
						{
							ID:            "ep-backup",
							Name:          "本地备用",
							BaseURL:       "http://127.0.0.1:8000/v1",
							Model:         "local-vision",
							AllowFailover: true,
						},
					},
					FastGUIMaxTurns: 60,
				},
			},
		},
		Listed:  "dev-1",
		Backend: "dev-1",
		Sessions: []Session{
			{
				Backend: "dev-1", ID: "s1", Harness: "agy", Title: "修 Bug", Place: "proj",
				Updated: 1700000000000, Pinned: true, CanEnd: true, Activity: "answering", Tasks: 1,
			},
			{
				Backend: "dev-2", ID: "s2", Harness: "agy", Title: "整理笔记", Place: "notes", Updated: 1700000002000, CanEnd: true,
				File: "/home/me/.gemini/antigravity/conversations/s2.pb", Cwd: "/home/me/notes",
				Preview: "[图片]", PreviewCode: "previewImage", SessionLink: notes,
			},
		},
		Problem:          "",
		ForegroundConvID: "c-7",
		Conversations:    []Chat{basicChat, richChat, contractBackgroundChat()},
		Side: Side{
			Background:      []BackgroundChat{{Backend: "dev-2", ID: "s3", Title: "后台跑测试", Activity: "background", Tasks: 2, Harness: "agy"}},
			DraftsForgotten: []string{"s-old"},
		},
	}
}

func contractDeltaPatch() StateDelta {
	patchSessions := []Session{
		{Backend: "dev-1", ID: "s1", Harness: "agy", Title: "新标题", Place: "proj", Updated: 1700000001000, CanEnd: true},
	}
	bg := Chat{
		ConvID: "c-8", Backend: "dev-2", Session: "s3", Harness: "agy", Title: "后台跑测试", Cwd: "/home/me/notes",
		Connected: true, Busy: false, Items: []chat.ItemsChange{},
	}
	return StateDelta{
		Seq:            8,
		BaseSeq:        7,
		Cursor:         "eyJzIjo4fQ",
		Sessions:       &patchSessions,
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
	if why := failure(c, "test.panic.loop", ""); !strings.Contains(why, "loop route boom") {
		t.Fatalf("expected panic error from onLoop, got %q", why)
	}
	if why := failure(c, "test.panic.blocking", ""); !strings.Contains(why, "blocking route boom") {
		t.Fatalf("expected panic error from blocking, got %q", why)
	}
	c.post(func() { panic("posted task boom") })
	c.Do(func() {})

	call[OKReply](t, c, "search", map[string]string{"query": "probe"})
	st := fullState(t, c)
	if !st.Side.Searching || st.Seq == 0 {
		t.Fatalf("core did not recover cleanly: %+v", st)
	}
}

func TestSwarmContract(t *testing.T) {
	reply := SwarmEarlierReply{
		Omitted:     0,
		Total:       1,
		BoardEpoch:  1,
		Located:     true,
		Found:       true,
		LocateSeq:   1,
		LocateIndex: 0,
		Board: SwarmPage{
			Watched:         true,
			Loaded:          true,
			Rev:             2,
			ID:              "sw-1",
			Title:           "发布",
			Subtitle:        "1 working",
			Head:            1,
			Total:           1,
			Channels:        []coreapi.SwarmChannel{},
			VisibleChannels: []coreapi.SwarmChannel{},
			Alerts:          []SwarmAlertView{{SwarmAlert: coreapi.SwarmAlert{ID: "a1", Kind: "stuck", Member: "w1"}, Text: "w1 stuck"}},
			Lineup:          chat.SwarmLineup{Groups: []chat.SwarmGroup{{Members: []chat.SwarmLineupMember{{SwarmCrewMember: chat.SwarmCrewMember{Name: "w1", Kind: "build", Working: true}, Task: "改接口"}}}}},
			Messages:        []chat.SwarmBoardMessage{{SwarmMessage: coreapi.SwarmMessage{Seq: 1, Agent: "coordinator", Text: "hi"}, Tokens: []chat.SwarmTextToken{{Kind: chat.SwarmTokenPlain, Text: "hi"}}}},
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
}

func TestCoreForwardContract(t *testing.T) {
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
		"system.translate_thinking",
		"system.test_thinking_translate",
		"system.save_fastgui_endpoint",
		"system.delete_fastgui_endpoint",
		"system.test_fastgui",
		"diag.list",
		"storage.scan",
		"images.file",
		"sessions.image",
		"sessions.export",
		"sessions.lookup",
		"conv.image",
	} {
		if !forwardable(allowed) {
			t.Errorf("%q 必须允许经 core 透传", allowed)
		}
	}
	for _, blocked := range []string{
		"conv.send",
		"conv.open",
		"conv.tool_detail",
		"conv.notice_detail",
		"conv.agent_tree_message",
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

	for _, slowMethod := range []string{
		"config.skills.import",
		"config.models.read",
		"config.agy.settings.read",
		"config.mcp.status",
		"config.mcp.tools",
		"config.mcp.addHttp",
		"config.mcp.addStdio",
		"config.mcp.remove",
		"config.mcp.setToken",
		"config.plugins.list",
		"config.plugins.setEnabled",
		"config.plugins.install",
		"config.plugins.uninstall",
		"config.plugins.update",
		"sessions.export",
		"system.cli_update",
		"system.cli_install",
	} {
		if d := coreCallTimeout(slowMethod); d <= coreTimeout {
			t.Errorf("coreCallTimeout(%q) = %v, 必须大于 coreTimeout (%v)", slowMethod, d, coreTimeout)
		}
	}
	if _, inSlow := slowMethods["system.test_fastgui"]; inSlow {
		t.Error("system.test_fastgui 不得进入 slowMethods")
	}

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
			Model: "gemini-4-neon", PermissionMode: "default", Efforts: []coreapi.ModelEffort{},
		},
		Local: cfg.LocalSettings{
			CompactWindows: cfg.CompactWindows, IdleChoices: cfg.IdleChoices,
			AutoTitle: true, NextSuggestion: true, Cwd: "/work",
		},
		Effort: cfg.EffortConfig{
			InlineValue: "high", InlineLevels: []string{"low", "medium", "high"},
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

func contractHarnessCfgModels() modelChoices {
	return modelChoices{
		Source: "harness",
		Models: []ModelChoice{
			{
				Value: "gemini-3-pro", Label: "Gemini 3 Pro", ID: "gemini-3-pro", IDName: "Gemini 3 Pro",
				Older: false, EffortLevels: []string{"low", "high"}, Orchestrator: false, Preset: "",
			},
			{
				Value: "gemini-pro-orchestrator-neon", Label: "Orchestrator (Neon)", ID: "gemini-pro-orchestrator-neon",
				IDName: "Orchestrator (Neon)", Older: true, EffortLevels: []string{}, Orchestrator: true, Preset: "neon",
			},
		},
		OrchestratorModels: []cfg.OrchestratorModel{{
			Value: "gemini-3-pro", Label: "Gemini 3 Pro", ID: "gemini-3-pro",
			EffortLevels: []string{"low", "medium", "high"}, DefaultEffort: "high",
		}},
		Speeds: []chat.MenuChoice{{Value: "default", Name: "标准"}, {Value: "priority", Name: "Fast"}},
		Effort: &cfg.EffortConfig{
			InlineValue: "high", InlineLevels: []string{"low", "high"},
		},
		Rev: 8,
	}
}

func contractHarnessCfgDefaults() deviceDefaults {
	return deviceDefaults{Rev: 7, DeviceDefaults: cfg.DeviceDefaults{
		Defaults: coreapi.Defaults{
			Model: "gemini-4-neon", PermissionMode: "default",
			Efforts:                    []coreapi.ModelEffort{},
			Effort:                     "medium",
			CompactWindow:              200_000,
			ToolPermission:             "proceed-in-sandbox",
			AutoCompactTokenLimit:      250_000,
			AutoCompactTokenLimitScope: "total",
			PermissionFields:           map[string]string{"sandbox_mode": "read-only"},
			Speed:                      "priority",
		},
		Local: cfg.LocalSettings{
			CompactWindows: cfg.CompactWindows, IdleChoices: cfg.IdleChoices,
			AutoTitle: true, NextSuggestion: true, Cwd: "/work",
		},
		Effort: cfg.EffortConfig{
			InlineValue:     "high",
			InlineLevels:    []string{"low", "medium", "high"},
			InlineClearable: true,
		},
	}}
}

func contractAccounts() Accounts {
	extraUsed := 0.35
	headline := WindowView{Label: "5 小时", Percent: "42%", Used: new(0.42), Severity: "normal", Reset: "2 小时后重置"}
	window := headline
	window.Percent = "已用 42%"
	return Accounts{
		Loaded: true,
		Accounts: []AccountRow{{
			Name: "work", Title: "工作号", Email: "me@example.com", Plan: "Max",
			Current: true, Expired: false, Organization: "Acme", DisplayName: "工作账号", Subscription: "max_5x",
		}},
		Relays: []coreapi.Relay{{
			Name: "gw", BaseURL: "https://relay.example.com", Model: "gemini-4-neon",
			HasKey: true, KeyEditable: true, Current: false,
		}},
		Blocker: "",
		Working: "",
		Problem: "",
		Login:   &LoginState{URL: "https://accounts.google.com/o/oauth2/v2/auth", Notice: "请粘贴授权码"},
		Relay:   "",
		Quota: &QuotaView{
			Plan: "Max", Unavailable: false, LoginEnded: false, Blocked: false, BlockedText: "",
			Windows: []WindowView{window},
			Extra: &ExtraView{
				Label:  "额外用量（本月）",
				Amount: "剩余 $13.00",
				Used:   &extraUsed,
				Detail: "已用 $7.00 / $20.00",
			},
			Footnote:   "刚刚更新",
			Refreshing: false,
			Headline:   &headline,
		},
		Reading: false,
		CurrentAccount: &AccountRow{
			Name: "work", Title: "工作号", Email: "me@example.com", Plan: "Max",
			Current: true, Organization: "Acme", DisplayName: "工作账号", Subscription: "max_5x",
		},
		Draft: nil,
	}
}

func contractDirPicker() DirPickerSnapshot {
	return DirPickerSnapshot{
		PickerID: "dp-1", StateSeq: 2, Stale: false, Closed: false,
		Path: "/home/me", Parent: "/home", Input: "/home/me", Status: "ready",
		Loading: false, Checking: false,
		Entries:         []dirpicker.Entry{{Name: "work", Target: "/mnt/work"}},
		Total:           1,
		Truncated:       false,
		ProblemKind:     "denied",
		Problem:         "无权限访问",
		Unreachable:     "设备离线",
		Shortcuts:       []dirpicker.Shortcut{{Kind: dirpicker.ShortcutHome, Path: "/home/me", Label: "家"}},
		CanConfirm:      true,
		Dirty:           false,
		DimList:         false,
		ShowHidden:      true,
		ConfirmOutcome:  dirConfirmAccept,
		ConfirmPath:     "/home/me",
		UncheckedReason: "离线待校验",
		Off:             false,
	}
}

func contractSystemHarnesses() sessionproto.HarnessesReply {
	return sessionproto.HarnessesReply{
		Harnesses: []sessionproto.HarnessInfo{{
			Name: sessionproto.HarnessAgy,
			Names: sessionproto.HarnessNames{
				Title: "Antigravity", Short: "Antigravity", CLI: "Antigravity CLI",
				Command: "agy", Provider: "Google",
			},
			Files: sessionproto.HarnessFiles{
				Instructions: "AGENTS.md", InstructionsAlt: "GEMINI.md",
				GlobalRules: "~/.gemini/config/rules/AGENTS.md", RulesDir: ".agents/rules",
				ConfigDir: "~/.gemini", Settings: "~/.gemini/settings.json",
				Agents: "~/.gemini/agents", Skills: "~/.gemini/skills",
				ReadonlySkills: []string{".agents/skills"},
				Hooks:          "~/.gemini/hooks.json", ProjectHooks: ".gemini/hooks.json", Sidecars: "~/.gemini/sidecars.json",
			},
			Login:       sessionproto.LoginCodeOrURL,
			Relay:       sessionproto.HarnessRelay{Protocol: "Gemini API", KeyHint: "AIza…", URLOptional: true},
			RuleExample: "command(git status)",
			Caps: sessionproto.HarnessCaps{
				Sandbox: true, AllowAll: true, AutoCompactLimit: true,
				ContextWindow: true, RuleFiles: true, SkillToggle: true,
				DollarSkillTrigger: true, ToolPermission: true, PermissionRules: true,
				SubagentEffort: true, AutoTitle: true, InProcessQuota: true, CatalogModels: true,
				Effort:           sessionproto.EffortPerModel,
				EffortStandalone: true, HookToggle: sessionproto.HookTogglePerEntry, Pages: []string{"agy_settings"},
			},
			PermissionModeOptions: []sessionproto.HarnessOption{{
				Value: "plan", Label: "规划模式", LabelCode: "permPlan",
				Description: "仅规划不修改", DescriptionCode: "permPlanDesc", Risk: sessionproto.RiskPlan,
			}},
			DefaultMode: "default",
			ModeUnset:   sessionproto.HarnessOption{Value: "", Label: "默认", LabelCode: "permDefault"},
			ToolPermissionOptions: []sessionproto.HarnessOption{{
				Value: "request-review", Label: "逐项确认", LabelCode: "toolPermReview",
			}},
			ArtifactReviewPolicies: []sessionproto.HarnessOption{{
				Value: "asks-for-review", Label: "每次请你审查", LabelCode: "harnessAgyReviewAsk",
			}},
			AutoCompactLimitScopes: []sessionproto.HarnessOption{{
				Value: "total", Label: "总上下文", LabelCode: "compactScopeTotal",
			}},
			PermissionFields: []sessionproto.HarnessField{{
				Key: "sandbox_mode", Label: "沙箱", LabelCode: "harnessCodexSandbox",
				Options: []sessionproto.HarnessOption{{Value: "read-only", Label: "只读", LabelCode: "harnessCodexSandboxReadOnly"}},
			}},
			FallbackModels: []sessionproto.HarnessOption{{Value: "gemini-3-pro", Label: "Gemini 3 Pro"}},
			ModelEfforts:   []sessionproto.HarnessModelEffort{{Match: "gemini-3", Levels: []string{"low", "high"}}},
			SubagentModels: []sessionproto.HarnessOption{{Value: "inherit", Label: "跟随主对话", LabelCode: "subagentInherit"}},
			Tools:          []sessionproto.HarnessTool{{Name: "run_command", Label: "运行命令", LabelCode: "toolRunCommand", Common: true}},
			HookEvents:     []string{"PreToolUse"},
		}},
	}
}
