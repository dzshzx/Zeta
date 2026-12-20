//go:build !windows

package agybridge

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/bridgeproto"
	"github.com/dzshzx/Zeta/helper/host"
	"github.com/dzshzx/Zeta/helper/prompt"
	"github.com/dzshzx/Zeta/helper/tests/contract/fakeagy"
	"github.com/dzshzx/Zeta/helper/transcript"
	"github.com/dzshzx/Zeta/helper/usage"
)

func mustEncodeInFrame(t *testing.T, body bridgeproto.Body) []byte {
	t.Helper()
	b, err := bridgeproto.EncodeFrame(bridgeproto.Header{
		Harness:   bridgeproto.HarnessAgy,
		Direction: bridgeproto.DirIn,
	}, body)
	if err != nil {
		t.Fatalf("EncodeFrame(%s): %v", body.FrameKind(), err)
	}
	return b
}

func waitHostEvent(t *testing.T, ch <-chan host.Event) host.Event {
	t.Helper()
	select {
	case ev, ok := <-ch:
		if !ok {
			t.Fatal("host link event channel closed unexpectedly")
		}
		return ev
	case <-time.After(12 * time.Second):
		t.Fatal("timeout waiting for host event")
		return nil
	}
}

func setupE2EHostManager(t *testing.T) (*host.Manager, string, string) {
	t.Helper()
	home := t.TempDir()
	cwd := t.TempDir()
	const name = "zeta-e2e-agy"
	mgr := &host.Manager{
		Home:           home,
		Name:           name,
		SkipLoginShell: true,
	}
	t.Cleanup(func() {
		for _, snap := range mgr.List() {
			_ = mgr.Stop(snap.Key, true)
		}
	})
	return mgr, home, cwd
}

type all7Audit struct {
	sawCustomConfigStrict  bool
	sawCustomConfigRelaxed bool
	sawModeAcceptEdits     bool

	sawLiveThoughtUsage bool
	sawTurnThought480   bool
	sawModelThought480  bool
	sawStopEndTurn      bool
	sawStopMaxTokens    bool

	sawToolInProgress    bool
	sawToolTwoLocations  bool
	sawToolTwoDiffs      bool
	sawToolTerminalRun   bool
	sawToolTerminalExit0 bool

	sawPlan6WithPriority bool

	sawPerm5Options   bool
	sawPermLocation   bool
	sawPermAutoReview bool

	sawElicitSchema bool
	sawElicitEcho   bool

	sawSubagentTaskStarted bool
	sawSubagentToolRouted  bool
}

func auditFrames(t *testing.T, frames []decodedBusFrame) all7Audit {
	t.Helper()
	var a all7Audit
	for _, df := range frames {
		f, body := df.frame, df.body
		if f.BusProtocol != bridgeproto.ProtocolVersion || f.Harness != bridgeproto.HarnessAgy {
			t.Fatalf("invalid frame header: proto=%d harness=%q kind=%s", f.BusProtocol, f.Harness, f.Kind)
		}
		switch b := body.(type) {
		case bridgeproto.ConfigOptionsUpdatedBody:
			if b.Mode != nil && b.Mode.Native == "accept-edits" && b.Mode.Canonical == "acceptEdits" {
				a.sawModeAcceptEdits = true
			}
			for _, opt := range b.ConfigOptions {
				if opt.ID == "review_policy" {
					if opt.CurrentValue == "strict" {
						a.sawCustomConfigStrict = true
					}
					if opt.CurrentValue == "relaxed" {
						a.sawCustomConfigRelaxed = true
					}
				}
			}
		case bridgeproto.UsageUpdateBody:
			if b.TurnUsage != nil && b.TurnUsage.ThoughtTokens == 480 && b.TurnUsage.OutputIncludesThought && b.ContextUsed == 18500 {
				a.sawLiveThoughtUsage = true
			}
		case bridgeproto.TurnResultBody:
			if b.StopReason == bridgeproto.StopReasonEndTurn {
				a.sawStopEndTurn = true
			}
			if b.StopReason == bridgeproto.StopReasonMaxTokens && b.Outcome == bridgeproto.OutcomeMaxTokens {
				a.sawStopMaxTokens = true
			}
			if b.Usage != nil && b.Usage.ThoughtTokens == 480 && b.Usage.OutputIncludesThought {
				a.sawTurnThought480 = true
			}
			for _, mu := range b.ModelUsage {
				if mu.ThoughtTokens >= 480 && mu.OutputIncludesThought {
					a.sawModelThought480 = true
				}
			}
		case bridgeproto.ToolUpdateBody:
			if b.ToolCallID == "call-rich-1" && b.Status == bridgeproto.ToolInProgress {
				a.sawToolInProgress = true
				for _, tb := range b.Terminals {
					if tb.TerminalID == "term-rich-1" && tb.Running && strings.Contains(tb.Output, "RUN TestPkg") {
						a.sawToolTerminalRun = true
					}
				}
			}
		case bridgeproto.ToolResultBody:
			if b.ToolCallID == "call-rich-1" && b.Status == bridgeproto.ToolCompleted {
				if len(b.Locations) == 2 &&
					b.Locations[0].Path == "pkg/a.go" && b.Locations[0].Line != nil && *b.Locations[0].Line == 10 &&
					b.Locations[1].Path == "pkg/b.go" && b.Locations[1].Line != nil && *b.Locations[1].Line == 25 {
					a.sawToolTwoLocations = true
				}
				if len(b.Diffs) == 2 &&
					b.Diffs[0].Path == "pkg/a.go" && len(b.Diffs[0].Hunks) > 0 &&
					b.Diffs[1].Path == "pkg/b.go" && len(b.Diffs[1].Hunks) > 0 {
					a.sawToolTwoDiffs = true
				}
				for _, tb := range b.Terminals {
					if tb.TerminalID == "term-rich-1" && tb.ExitCode != nil && *tb.ExitCode == 0 && strings.Contains(tb.Output, "PASS") {
						a.sawToolTerminalExit0 = true
					}
				}
			}
			if f.ParentAgentID == "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa" && strings.HasSuffix(b.ToolCallID, "sub-read-1") {
				a.sawSubagentToolRouted = true
			}
		case bridgeproto.PlanUpdateBody:
			if len(b.Entries) == 6 {
				wantStatuses := []bridgeproto.PlanStatus{
					bridgeproto.PlanPending,
					bridgeproto.PlanInProgress,
					bridgeproto.PlanCompleted,
					bridgeproto.PlanFailed,
					bridgeproto.PlanCancelled,
					bridgeproto.PlanSkipped,
				}
				wantPriorities := []bridgeproto.PlanPriority{
					bridgeproto.PlanPriorityLow,
					bridgeproto.PlanPriorityHigh,
					bridgeproto.PlanPriorityMedium,
					bridgeproto.PlanPriorityHigh,
					bridgeproto.PlanPriorityMedium,
					bridgeproto.PlanPriorityLow,
				}
				gotStatuses := make([]bridgeproto.PlanStatus, 6)
				gotPriorities := make([]bridgeproto.PlanPriority, 6)
				for i, e := range b.Entries {
					gotStatuses[i] = e.Status
					gotPriorities[i] = e.Priority
				}
				if slices.Equal(gotStatuses, wantStatuses) && slices.Equal(gotPriorities, wantPriorities) {
					a.sawPlan6WithPriority = true
				}
			}
		case bridgeproto.PermissionRequestBody:
			if b.ToolCallID == "call-perm-1" {
				if len(b.Options) == 5 && b.Options[2].OptionID == "allow_prefix" {
					a.sawPerm5Options = true
				}
				if len(b.Locations) == 1 && b.Locations[0].Path == "scripts/run.sh" && b.Locations[0].Line != nil && *b.Locations[0].Line == 10 {
					a.sawPermLocation = true
				}
				if strings.Contains(b.DecisionReason, "requires explicit confirmation") {
					a.sawPermAutoReview = true
				}
			}
		case bridgeproto.ElicitationRequestBody:
			if b.ServerName == "deploy-mcp" && b.Mode == "form" &&
				strings.Contains(string(b.RequestedSchema), `"enum":["staging","prod"]`) &&
				strings.Contains(string(b.RequestedSchema), `"dryRun"`) {
				a.sawElicitSchema = true
			}
		case bridgeproto.ContentDeltaBody:
			if b.BlockKind == "text" && strings.Contains(b.Delta, `"env":"prod"`) {
				a.sawElicitEcho = true
			}
		case bridgeproto.TaskStartedBody:
			if b.TaskID == "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa" && b.TaskType == bridgeproto.TaskTypeLocalAgent {
				a.sawSubagentTaskStarted = true
			}
		}
	}
	return a
}

func assertAll7Audit(t *testing.T, label string, a all7Audit) {
	t.Helper()
	checks := []struct {
		name string
		ok   bool
	}{
		{"cap1.customConfigStrict", a.sawCustomConfigStrict},
		{"cap1.customConfigRelaxed", a.sawCustomConfigRelaxed},
		{"cap1.modeAcceptEdits", a.sawModeAcceptEdits},
		{"cap2.liveThoughtUsage", a.sawLiveThoughtUsage},
		{"cap2.turnThought480", a.sawTurnThought480},
		{"cap2.modelThought480", a.sawModelThought480},
		{"cap2.stopEndTurn", a.sawStopEndTurn},
		{"cap2.stopMaxTokens", a.sawStopMaxTokens},
		{"cap3.toolInProgress", a.sawToolInProgress},
		{"cap3.toolTwoLocations", a.sawToolTwoLocations},
		{"cap3.toolTwoDiffs", a.sawToolTwoDiffs},
		{"cap3.toolTerminalRun", a.sawToolTerminalRun},
		{"cap3.toolTerminalExit0", a.sawToolTerminalExit0},
		{"cap4.plan6WithPriority", a.sawPlan6WithPriority},
		{"cap5.perm5Options", a.sawPerm5Options},
		{"cap5.permLocation", a.sawPermLocation},
		{"cap5.permAutoReview", a.sawPermAutoReview},
		{"cap6.elicitSchema", a.sawElicitSchema},
		{"cap6.elicitEcho", a.sawElicitEcho},
		{"cap7.subagentTaskStarted", a.sawSubagentTaskStarted},
		{"cap7.subagentToolRouted", a.sawSubagentToolRouted},
	}
	for _, c := range checks {
		if !c.ok {
			t.Errorf("[%s] missing %s (audit=%+v)", label, c.name, a)
		}
	}
}

type decodedBusFrame struct {
	frame bridgeproto.Frame
	body  bridgeproto.Body
}

func TestE2EFakeAgyThroughHostAll7CapabilitiesZeroLoss(t *testing.T) {
	mgr, home, cwd := setupE2EHostManager(t)
	const key = "all7-e2e"

	link, err := mgr.Start(host.StartOptions{
		Key:     key,
		Cwd:     cwd,
		Title:   "All7 E2E",
		Harness: bridgeproto.HarnessAgy,
		Env: map[string]string{
			fakeagy.EnvReexec: "1",
			fakeagy.EnvTier:   "Google AI Ultra",
		},
	})
	if err != nil {
		t.Fatalf("host.Manager.Start: %v", err)
	}
	defer link.Leave()

	att, ok := waitHostEvent(t, link.Events()).(host.Attached)
	if !ok || att.BusProtocol != bridgeproto.ProtocolVersion || att.Key != key {
		t.Fatalf("unexpected Attached: %#v", att)
	}

	meta, err := host.ReadMeta(host.HostDir(home, mgr.Name, key))
	if err != nil || meta.BusProtocol != bridgeproto.ProtocolVersion || meta.Harness != bridgeproto.HarnessAgy {
		t.Fatalf("unexpected meta: %+v err=%v", meta, err)
	}

	// 1. initialize
	if err := link.Send(mustEncodeInFrame(t, bridgeproto.ControlRequestBody{
		RequestID: "init-all7",
		Action:    bridgeproto.ControlInitialize,
	})); err != nil {
		t.Fatalf("Send init: %v", err)
	}

	var liveFrames []decodedBusFrame
	readLine := func() (bridgeproto.Frame, bridgeproto.Body, []byte) {
		t.Helper()
		for {
			ev := waitHostEvent(t, link.Events())
			switch e := ev.(type) {
			case host.Line:
				f, body, decErr := bridgeproto.Decode(e.Data)
				if decErr != nil {
					t.Fatalf("Decode line %d (%s): %v", e.N, string(e.Data), decErr)
				}
				liveFrames = append(liveFrames, decodedBusFrame{frame: f, body: body})
				return f, body, e.Data
			case host.Exit:
				t.Fatalf("unexpected Exit: %+v", e)
			}
		}
	}

	for {
		_, body, _ := readLine()
		if cr, ok := body.(bridgeproto.ControlResponseBody); ok && cr.RequestID == "init-all7" {
			if !cr.OK {
				t.Fatalf("initialize failed: %s", cr.Error)
			}
			var initRes bridgeproto.InitializeResult
			if err := json.Unmarshal(cr.Result, &initRes); err != nil {
				t.Fatalf("unmarshal InitializeResult: %v", err)
			}
			if initRes.TierName != "Google AI Ultra" || len(initRes.ConfigOptions) == 0 {
				t.Fatalf("unexpected InitializeResult: %+v", initRes)
			}
			break
		}
	}

	// 2. Turn 1: @scenario:all7 (exercises all 7 AGY capabilities in one turn)
	if err := link.Send(mustEncodeInFrame(t, bridgeproto.UserPromptBody{
		CommandUUID: "u-all7",
		Blocks:      []bridgeproto.ContentBlock{{Type: "text", Text: "@scenario:all7"}},
	})); err != nil {
		t.Fatalf("Send all7: %v", err)
	}

	for {
		f, body, raw := readLine()
		switch body.(type) {
		case bridgeproto.PermissionRequestBody:
			// Verify prompt.Parse also decodes all 5 options cleanly!
			p := prompt.Parse(raw)
			if p == nil || len(p.Options) != 5 {
				t.Fatalf("prompt.Parse failed on multi-option permission: %+v", p)
			}
			resp, err := p.RespondBus(prompt.Reply{Kind: prompt.ReplySelectOption, OptionID: "allow_prefix"})
			if err != nil {
				t.Fatalf("RespondBus: %v", err)
			}
			if err := link.Send(mustEncodeInFrame(t, resp)); err != nil {
				t.Fatalf("Send perm resp: %v", err)
			}
		case bridgeproto.ElicitationRequestBody:
			p := prompt.Parse(raw)
			if p == nil || p.Kind != prompt.KindElicitation || len(p.RequestedSchema) == 0 {
				t.Fatalf("prompt.Parse failed on JSON-Schema elicitation: %+v", p)
			}
			resp, _, err := p.ElicitBus(prompt.ElicitAccept, map[string][]string{"env": {"prod"}, "dryRun": {"true"}}, "")
			if err != nil {
				t.Fatalf("ElicitBus: %v", err)
			}
			if err := link.Send(mustEncodeInFrame(t, resp)); err != nil {
				t.Fatalf("Send elicit resp: %v", err)
			}
		case bridgeproto.TurnResultBody:
			if f.SessionID != "" {
				goto turn1Done
			}
		}
	}
turn1Done:

	// 3. Dynamic custom configOption switch via ControlSetConfigOption (Cap 1)
	if err := link.Send(mustEncodeInFrame(t, bridgeproto.ControlRequestBody{
		RequestID: "cfg-custom",
		Action:    bridgeproto.ControlSetConfigOption,
		ConfigID:  "review_policy",
		Value:     "relaxed",
	})); err != nil {
		t.Fatalf("Send set_config_option: %v", err)
	}
	for {
		_, body, _ := readLine()
		if cr, ok := body.(bridgeproto.ControlResponseBody); ok && cr.RequestID == "cfg-custom" {
			if !cr.OK {
				t.Fatalf("set_config_option failed: %s", cr.Error)
			}
			break
		}
	}

	// 4. Subagent control query/list (Cap 7)
	if err := link.Send(mustEncodeInFrame(t, bridgeproto.ControlRequestBody{
		RequestID: "sub-list",
		Action:    bridgeproto.ControlSubagentControl,
		Subagent: &bridgeproto.SubagentControlRequest{
			SessionID: meta.Session,
			Operation: bridgeproto.SubagentOpList,
		},
	})); err != nil {
		t.Fatalf("Send subagent list: %v", err)
	}
	for {
		_, body, _ := readLine()
		if cr, ok := body.(bridgeproto.ControlResponseBody); ok && cr.RequestID == "sub-list" {
			if !cr.OK {
				t.Fatalf("subagent list failed: %s", cr.Error)
			}
			break
		}
	}

	// 5. Turn 2: @scenario:thought_usage (verifies native stop_reason=max_tokens)
	if err := link.Send(mustEncodeInFrame(t, bridgeproto.UserPromptBody{
		CommandUUID: "u-usage2",
		Blocks:      []bridgeproto.ContentBlock{{Type: "text", Text: "@scenario:thought_usage"}},
	})); err != nil {
		t.Fatalf("Send thought_usage: %v", err)
	}
	for {
		_, body, _ := readLine()
		if _, ok := body.(bridgeproto.TurnResultBody); ok {
			break
		}
	}

	// 6. Verify host.Snapshot reflects v2 bus_protocol & clean idle state
	snap, err := mgr.Snapshot(key)
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	if snap.BusProtocol != bridgeproto.ProtocolVersion || snap.Busy || len(snap.Pending) != 0 {
		t.Fatalf("unexpected final Snapshot: %+v", snap)
	}

	// 7. Read persisted out.jsonl BEFORE stop and audit BOTH live stream & disk replay for 0 field loss!
	outPath := filepath.Join(host.HostDir(home, mgr.Name, key), host.OutputFile)
	outBytes, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatalf("ReadFile out.jsonl: %v", err)
	}
	var diskFrames []decodedBusFrame
	stats, err := bridgeproto.ReplayLog(bytes.NewReader(outBytes), bridgeproto.ReplayOptions{}, func(f bridgeproto.Frame, body bridgeproto.Body) error {
		diskFrames = append(diskFrames, decodedBusFrame{frame: f, body: body})
		return nil
	})
	if err != nil {
		t.Fatalf("ReplayLog out.jsonl: %v", err)
	}
	if stats.Delivered != len(liveFrames) {
		t.Fatalf("out.jsonl frame count %d != live frame count %d", stats.Delivered, len(liveFrames))
	}

	assertAll7Audit(t, "live-stream", auditFrames(t, liveFrames))
	assertAll7Audit(t, "disk-out.jsonl", auditFrames(t, diskFrames))

	// 8. Feed persisted out.jsonl into transcript.Reducer & usage.Tracker to verify cross-package consumption!
	red := transcript.New("")
	meter := usage.New()
	for _, rawLine := range bytes.Split(bytes.TrimSpace(outBytes), []byte("\n")) {
		meter.Observe(rawLine)
		f, body, decErr := bridgeproto.Decode(rawLine)
		if decErr != nil {
			t.Fatalf("Decode: %v", decErr)
		}
		red.ApplyBusFrame(f, body, 1000)
	}
	uSnap := meter.Snapshot(nil)
	if uSnap.TotalThoughtTokens != 960 {
		t.Fatalf("usage.Tracker TotalThoughtTokens = %d, want 960", uSnap.TotalThoughtTokens)
	}
	var foundRichStep bool
	for _, it := range red.Items {
		for _, st := range it.Steps {
			if st.ID == "call-rich-1" {
				foundRichStep = true
				if len(st.Diffs) != 2 || len(st.Locations) != 2 || len(st.Terminals) != 1 {
					t.Fatalf("transcript rich step lost fields: diffs=%d locs=%d terms=%d", len(st.Diffs), len(st.Locations), len(st.Terminals))
				}
			}
		}
	}
	if !foundRichStep {
		t.Fatal("transcript.Reducer did not record call-rich-1")
	}

	if err := mgr.Stop(key, true); err != nil {
		t.Fatalf("mgr.Stop: %v", err)
	}
}

func TestE2EAgyHostDetachReattachAndCrashRecovery(t *testing.T) {
	mgr, home, cwd := setupE2EHostManager(t)
	const key = "agy-resume-e2e"

	link1, err := mgr.Start(host.StartOptions{
		Key:     key,
		Cwd:     cwd,
		Harness: bridgeproto.HarnessAgy,
		Env: map[string]string{
			fakeagy.EnvReexec: "1",
		},
	})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	att1, ok := waitHostEvent(t, link1.Events()).(host.Attached)
	if !ok || att1.BusProtocol != bridgeproto.ProtocolVersion {
		t.Fatalf("unexpected Attached1: %#v", att1)
	}

	// Turn 1 on link1
	if err := link1.Send(mustEncodeInFrame(t, bridgeproto.UserPromptBody{
		CommandUUID: "u-turn-1",
		Blocks:      []bridgeproto.ContentBlock{{Type: "text", Text: "@scenario:plan6"}},
	})); err != nil {
		t.Fatalf("Send turn1: %v", err)
	}
	lastN1 := 0
	var lastSeq1 uint64
	for {
		ev := waitHostEvent(t, link1.Events())
		line, ok := ev.(host.Line)
		if !ok {
			t.Fatalf("unexpected event on link1: %#v", ev)
		}
		lastN1 = line.N
		f, body, decErr := bridgeproto.Decode(line.Data)
		if decErr != nil {
			t.Fatalf("Decode turn1 line %d: %v", line.N, decErr)
		}
		lastSeq1 = f.Seq
		if _, done := body.(bridgeproto.TurnResultBody); done {
			break
		}
	}

	// Detach link1 while host-run keeps running in background
	link1.Leave()

	// Re-attach from lastN1+1 on link2
	link2, err := mgr.Attach(key, lastN1+1)
	if err != nil {
		t.Fatalf("Attach: %v", err)
	}
	defer link2.Leave()
	att2, ok := waitHostEvent(t, link2.Events()).(host.Attached)
	if !ok || att2.From != lastN1+1 || att2.BusProtocol != bridgeproto.ProtocolVersion {
		t.Fatalf("unexpected Attached2: %#v", att2)
	}

	// Turn 2 on link2
	if err := link2.Send(mustEncodeInFrame(t, bridgeproto.UserPromptBody{
		CommandUUID: "u-turn-2",
		Blocks:      []bridgeproto.ContentBlock{{Type: "text", Text: "@scenario:thought_usage"}},
	})); err != nil {
		t.Fatalf("Send turn2: %v", err)
	}
	turn2Count := 0
	for {
		ev := waitHostEvent(t, link2.Events())
		line, ok := ev.(host.Line)
		if !ok {
			t.Fatalf("unexpected event on link2: %#v", ev)
		}
		if line.N <= lastN1 {
			t.Fatalf("reattach delivered duplicate line %d <= %d", line.N, lastN1)
		}
		f, body, decErr := bridgeproto.Decode(line.Data)
		if decErr != nil {
			t.Fatalf("Decode turn2 line %d: %v", line.N, decErr)
		}
		if f.Seq <= lastSeq1 {
			t.Fatalf("reattach seq went backwards: %d <= %d", f.Seq, lastSeq1)
		}
		turn2Count++
		if tr, done := body.(bridgeproto.TurnResultBody); done {
			if tr.StopReason != bridgeproto.StopReasonMaxTokens {
				t.Fatalf("turn2 stop_reason = %q, want max_tokens", tr.StopReason)
			}
			break
		}
	}

	// Simulate crash-truncated trailing line on out.jsonl and verify ReplayLog crash-resume!
	outPath := filepath.Join(host.HostDir(home, mgr.Name, key), host.OutputFile)
	outBytes, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatalf("ReadFile out.jsonl: %v", err)
	}
	crashed := append(slices.Clone(outBytes), []byte(`{"bus_protocol":2,"harness":"agy","kind":"content_delta","pay`)...)
	var recovered []bridgeproto.Frame
	stats, err := bridgeproto.ReplayLog(bytes.NewReader(crashed), bridgeproto.ReplayOptions{
		AfterSeq:             lastSeq1,
		RecoverTruncatedTail: true,
	}, func(f bridgeproto.Frame, _ bridgeproto.Body) error {
		recovered = append(recovered, f)
		return nil
	})
	if err != nil {
		t.Fatalf("ReplayLog crash recovery failed: %v", err)
	}
	if !stats.TruncatedTail {
		t.Fatal("expected TruncatedTail=true")
	}
	if stats.Delivered != turn2Count || len(recovered) != turn2Count {
		t.Fatalf("crash recovery delivered %d frames, want %d (turn2Count)", stats.Delivered, turn2Count)
	}

	if err := mgr.Stop(key, true); err != nil {
		t.Fatalf("Stop: %v", err)
	}
}
