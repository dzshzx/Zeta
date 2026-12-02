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
	"github.com/dzshzx/Zeta/hub/chat"
)

func TestRegisteredMethodsIncludesCoreProtocol(t *testing.T) {
	methods := RegisteredMethods()
	if !slices.IsSorted(methods) {
		t.Fatalf("RegisteredMethods() must be sorted: %v", methods)
	}
	for _, mustHave := range []string{
		"state", "state.snapshot", "state.delta", "resync",
		"probe", "add", "remove", "open", "new", "close", "list", "backend",
		"key", "key.load", "key.import", "key.delete",
		"device.add", "device.setkey", "device.setvia", "device.trust_hostkey", "device.clear_key", "device.check",
		"device.listdir", "device.dirshortcuts", "device.checkdir", "device.checkcwd", "device.setcwd",
		"local.set_env", "local.clear_env", "local.config_hosts",
		"prefs", "prefs.set", "pins.list", "pins.import",
		"composer.draft", "composer.complete", "composer.send",
		"core", "claudecfg.models", "claudecfg.agy.read", "claudecfg.agy.update",
		"watch", "swarm", "swarm.earlier",
	} {
		if !slices.Contains(methods, mustHave) {
			t.Fatalf("RegisteredMethods() missing %q", mustHave)
		}
	}
	for _, deleted := range []string{"devices.sync", "settings.sync"} {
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
		Problem: "",
		Chat: &Chat{
			Backend: "dev-1", Session: "s1", Harness: "claude", Title: "修 Bug", Device: "box",
			Cwd: "/home/me/proj", Connected: true, Busy: true, Model: "claude-opus-4-6",
			Prompts: []prompt.Prompt{}, Items: []chat.ItemsChange{}, Tasks: []tasks.Task{},
			Todos: []Todo{}, Artifacts: []coreapi.ArtifactInfo{}, Process: true, Finished: []string{},
			Composer: &Composer{
				Rev: 1, Ready: true, Attachments: []Attachment{}, Problems: []string{}, Process: true,
				Model: ModelMenu{
					Available: true, CanOpen: true, Harness: true, Chosen: "opus", ChosenName: "Opus 4.6", InUse: "Opus 4.6",
					Latest: []Choice{{Value: "opus", Name: "Opus 4.6"}}, Older: []Choice{},
				},
				Effort: "high", AppliedEffort: "high", EffortLevels: []string{"low", "medium", "high"},
				Mode: "default", ModeLabel: "默认", Modes: []Choice{{Value: "default", Name: "默认"}},
				Queued: []Queued{{UUID: "q1", Preview: "接着检查测试"}},
				Usage: UsageView{
					AppliedEffort: "high", Input: "0", CacheRead: "0", CacheWrite: "0", Output: "0",
					Cost: "—", Turns: []TurnView{},
				},
			},
		},
		Side: Side{
			Sort: "replied", Background: []BackgroundChat{}, Alerts: []Alert{},
		},
	}

	patchSessions := []Session{
		{Backend: "dev-1", ID: "s1", Harness: "claude", Title: "新标题", Place: "proj", Updated: 1700000001000},
	}
	emptyFullState := State{
		Seq: 5, Devices: []Device{}, Sessions: []Session{},
		Side: Side{Sort: "replied", Background: []BackgroundChat{}, Alerts: []Alert{}},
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
		{file: "error_reply.json", value: ErrorReply{Error: "unknown method: nope"}, make: func() any { return new(ErrorReply) }},
		{file: "ok_reply.json", value: OKReply{OK: true}, make: func() any { return new(OKReply) }},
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
	call[OKReply](t, c, "sort", map[string]string{"sort": "created"})
	st := call[State](t, c, "state", nil)
	if st.Side.Sort != "created" || st.Seq == 0 {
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
		Messages:    []coreapi.SwarmMessage{{Seq: 1, Agent: "coordinator", Text: "hi"}},
		Omitted:     0,
		Total:       1,
		BoardEpoch:  1,
		Located:     true,
		Found:       true,
		LocateSeq:   1,
		LocateIndex: 0,
		Board: SwarmPage{
			Watched:  true,
			Loaded:   true,
			Rev:      2,
			ID:       "sw-1",
			Title:    "发布",
			Head:     1,
			Total:    1,
			Channels: []coreapi.SwarmChannel{},
			Alerts:   []SwarmAlertView{{SwarmAlert: coreapi.SwarmAlert{ID: "a1", Kind: "stuck", Member: "w1"}, Text: "w1 stuck"}},
			Members:  []SwarmMemberView{{SwarmBoardMember: coreapi.SwarmBoardMember{Name: "w1", Status: "working"}, StatusText: "Working", RoleText: "Worker"}},
			Messages: []coreapi.SwarmMessage{{Seq: 1, Agent: "coordinator", Text: "hi"}},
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
