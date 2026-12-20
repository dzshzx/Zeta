//go:build !windows

package conv

import (
	"bufio"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/bridgeproto"
	"github.com/dzshzx/Zeta/helper/host"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

func buildE2EBinaries(t *testing.T) (helperBin, fakeAgyBin, fakeCodexBin string) {
	t.Helper()
	repoRoot, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"go.mod", "go.sum"} {
		if _, err := os.ReadFile(filepath.Join(repoRoot, f)); err != nil {
			t.Fatal(err)
		}
	}
	walkTestInputTree(t, filepath.Join(repoRoot, "helper"))
	walkTestInputTree(t, filepath.Join(repoRoot, "tools", "fake-agy"))
	binDir := t.TempDir()
	helperBin = filepath.Join(binDir, "zeta-helper")
	fakeAgyBin = filepath.Join(binDir, "fake-agy")
	fakeCodexBin = filepath.Join(binDir, "codex")

	build := func(out, pkg string) {
		t.Helper()
		cmd := exec.Command("go", "build", "-o", out, pkg)
		cmd.Dir = repoRoot
		if res, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("go build %s failed: %v\n%s", pkg, err, res)
		}
	}
	build(helperBin, "./helper")
	build(fakeAgyBin, "./tools/fake-agy")

	// Build a minimal zero-external-dependency Go fake codex app-server for B.1 handover tests.
	fakeCodexSrcDir := t.TempDir()
	fakeCodexMain := filepath.Join(fakeCodexSrcDir, "main.go")
	if err := os.WriteFile(fakeCodexMain, []byte(fakeCodexAppServerSource), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("go", "build", "-o", fakeCodexBin, fakeCodexMain)
	cmd.Dir = fakeCodexSrcDir
	if res, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("go build fake codex failed: %v\n%s", err, res)
	}
	return helperBin, fakeAgyBin, fakeCodexBin
}

type e2eRecorder struct {
	mu    sync.Mutex
	state map[string]any
	items []map[string]any
	turns []map[string]any
	msgs  []map[string]any
}

func newE2ERecorder() *e2eRecorder {
	return &e2eRecorder{state: map[string]any{}}
}

func (r *e2eRecorder) send(_ int, msg any) {
	b, err := json.Marshal(msg)
	if err != nil {
		return
	}
	var m map[string]any
	if json.Unmarshal(b, &m) != nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.msgs = append(r.msgs, m)
	switch m["type"] {
	case "conv.state":
		for k, v := range m {
			r.state[k] = v
		}
	case "conv.items":
		full, _ := m["full"].(bool)
		rawItems, _ := m["items"].([]any)
		add := make([]map[string]any, 0, len(rawItems))
		for _, it := range rawItems {
			if im, ok := it.(map[string]any); ok {
				add = append(add, im)
			}
		}
		if full {
			r.items = add
		} else {
			at := int(numOf(m["at"]))
			rem := int(numOf(m["remove"]))
			if at > len(r.items) {
				at = len(r.items)
			}
			end := min(at+rem, len(r.items))
			next := make([]map[string]any, 0, len(r.items)-(end-at)+len(add))
			next = append(next, r.items[:at]...)
			next = append(next, add...)
			next = append(next, r.items[end:]...)
			r.items = next
		}
	case "conv.turn":
		if m["phase"] == "finished" {
			r.turns = append(r.turns, m)
		}
	}
}

func numOf(v any) float64 {
	if f, ok := v.(float64); ok {
		return f
	}
	return 0
}

func (r *e2eRecorder) snapshot() (map[string]any, []map[string]any, []map[string]any) {
	r.mu.Lock()
	defer r.mu.Unlock()
	st := make(map[string]any, len(r.state))
	for k, v := range r.state {
		st[k] = v
	}
	return st, slices.Clone(r.items), slices.Clone(r.turns)
}

func newE2EConvManager(hm *host.Manager, homeDir string, rec *e2eRecorder) *Manager {
	return NewManager(Deps{
		Host: HostRuntime{
			Start: func(opts host.StartOptions) (Link, error) {
				return hm.Start(opts)
			},
			Attach: func(key string, from int) (Link, error) {
				return hm.Attach(key, from)
			},
			UpdateMeta: func(key string, patch host.MetaPatch) error {
				_, err := hm.UpdateMeta(key, patch)
				return err
			},
			OutputPath: func(key string) string {
				return filepath.Join(host.HostDir(hm.Home, hm.Name, key), host.OutputFile)
			},
		},
		Store: SessionStore{
			Home:     homeDir,
			Commands: NewCommandStore(filepath.Join(homeDir, "commands.json")),
		},
		PublishDelay: 10 * time.Millisecond,
	}, rec.send)
}

func verifyOutJSONLProtocolV2(t *testing.T, outPath, wantHarness string) int {
	t.Helper()
	f, err := os.Open(outPath)
	if err != nil {
		t.Fatalf("open out.jsonl %s: %v", outPath, err)
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	lines := 0
	for sc.Scan() {
		raw := strings.TrimSpace(sc.Text())
		if raw == "" {
			continue
		}
		lines++
		frame, _, err := bridgeproto.DecodeLenient([]byte(raw))
		if err != nil {
			t.Fatalf("out.jsonl line %d is not valid bridgeproto v2: %v\nline=%s", lines, err, raw)
		}
		if frame.BusProtocol != bridgeproto.ProtocolVersion {
			t.Fatalf("out.jsonl line %d bus_protocol=%d, want %d", lines, frame.BusProtocol, bridgeproto.ProtocolVersion)
		}
		if frame.Harness != wantHarness {
			t.Fatalf("out.jsonl line %d harness=%q, want %q", lines, frame.Harness, wantHarness)
		}
	}
	if err := sc.Err(); err != nil {
		t.Fatalf("scan out.jsonl: %v", err)
	}
	if lines == 0 {
		t.Fatalf("out.jsonl %s is empty", outPath)
	}
	return lines
}

func hostedFromSnapshots(snaps []host.Snapshot) []Hosted {
	out := make([]Hosted, 0, len(snaps))
	for _, s := range snaps {
		out = append(out, Hosted{
			Key:        s.Key,
			Cwd:        s.Meta.Cwd,
			Title:      s.Meta.Title,
			Harness:    s.Meta.Harness,
			Session:    s.Meta.Session,
			Mode:       s.Mode,
			UserMode:   s.Meta.UserMode,
			UserEffort: s.Meta.UserEffort,
			AllowAll:   s.Meta.AllowAll,
			Lines:      s.Lines,
			Busy:       s.Busy,
			Pending:    s.Pending,
			Tasks:      s.Tasks,
			TaskEvents: s.TaskEvents,
		})
	}
	return out
}

func TestE2EBridgeProtoV2All7CapabilitiesAndHandover(t *testing.T) {
	if testing.Short() {
		t.Skip("e2e v2 bus tests run only in full gate")
	}
	helperBin, fakeAgyBin, fakeCodexBin := buildE2EBinaries(t)

	t.Run("all_7_agy_native_capabilities_zero_loss", func(t *testing.T) {
		homeDir := t.TempDir()
		workDir := t.TempDir()
		hm := &host.Manager{
			Home:           homeDir,
			Name:           "zeta-e2e",
			HelperBin:      helperBin,
			SkipLoginShell: true,
		}
		rec := newE2ERecorder()
		m := newE2EConvManager(hm, homeDir, rec)
		defer func() {
			m.Release()
			for _, s := range hm.List() {
				_ = hm.Stop(s.Key, true)
			}
		}()

		openArgs := map[string]any{
			"conv":    "a",
			"cwd":     workDir,
			"harness": sessionproto.HarnessAgy,
			"options": map[string]any{
				"env": map[string]string{
					"ZETA_AGY_BIN": fakeAgyBin,
					"HOME":         homeDir,
				},
			},
		}
		if _, err := m.Request(1, "conv.open", raw(openArgs)); err != nil {
			t.Fatalf("conv.open failed: %v", err)
		}
		if _, err := m.Request(1, "conv.send", raw(map[string]any{"conv": "a", "text": "@scenario:all7"})); err != nil {
			t.Fatalf("conv.send failed: %v", err)
		}

		// Capability 5: wait for dynamic multi-option permission prompt with locations[] and answer using explicit option_id.
		var permPrompt map[string]any
		waitFor(t, "dynamic multi-option permission prompt", func() bool {
			st, _, _ := rec.snapshot()
			ps, _ := st["prompts"].([]any)
			for _, p := range ps {
				pm, _ := p.(map[string]any)
				if pm["kind"] == "permission" {
					permPrompt = pm
					return true
				}
			}
			return false
		})
		opts, _ := permPrompt["options"].([]any)
		if len(opts) != 5 {
			t.Fatalf("capability 5: expected 5 dynamic permission options, got %d: %#v", len(opts), permPrompt)
		}
		locs, _ := permPrompt["locations"].([]any)
		if len(locs) == 0 {
			t.Fatalf("capability 5: expected permission locations[], got %#v", permPrompt)
		}
		permReqID, _ := permPrompt["request_id"].(string)
		if _, err := m.Request(1, "conv.answer", raw(map[string]any{
			"conv":       "a",
			"request_id": permReqID,
			"reply": map[string]any{
				"kind":      "select_option",
				"option_id": "allow_once",
			},
		})); err != nil {
			t.Fatalf("conv.answer select_option failed: %v", err)
		}

		// Capability 6: wait for structured JSON-Schema elicitation prompt and submit values.
		var elicitPrompt map[string]any
		waitFor(t, "structured elicitation prompt", func() bool {
			st, _, _ := rec.snapshot()
			ps, _ := st["prompts"].([]any)
			for _, p := range ps {
				pm, _ := p.(map[string]any)
				if pm["kind"] == "elicitation" {
					elicitPrompt = pm
					return true
				}
			}
			return false
		})
		if elicitPrompt["requested_schema"] == nil {
			t.Fatalf("capability 6: missing requested_schema: %#v", elicitPrompt)
		}
		fields, _ := elicitPrompt["fields"].([]any)
		if len(fields) < 2 {
			t.Fatalf("capability 6: expected parsed schema fields, got %#v", elicitPrompt)
		}
		elicitReqID, _ := elicitPrompt["request_id"].(string)
		if _, err := m.Request(1, "conv.elicit", raw(map[string]any{
			"conv":       "a",
			"request_id": elicitReqID,
			"action":     "accept",
			"values": map[string][]string{
				"env":    {"staging"},
				"dryRun": {"true"},
			},
		})); err != nil {
			t.Fatalf("conv.elicit failed: %v", err)
		}

		// Wait for Turn 1 completion.
		waitFor(t, "all7 turn completion", func() bool {
			st, _, turns := rec.snapshot()
			return len(turns) >= 1 && st["busy"] == false
		})

		st, items, turns := rec.snapshot()

		// Capability 1: dynamic configOptions[] + native mode preserved + conv.set_config_option RPC works.
		cfgOpts, _ := st["config_options"].([]any)
		if len(cfgOpts) < 3 {
			t.Fatalf("capability 1: expected >=3 config_options, got %#v", st["config_options"])
		}
		var sawCustomPolicy bool
		for _, co := range cfgOpts {
			cm, _ := co.(map[string]any)
			if cm["id"] == "review_policy" && cm["current_value"] == "strict" {
				sawCustomPolicy = true
			}
		}
		if !sawCustomPolicy {
			t.Fatalf("capability 1: missing custom configOption review_policy=strict in %#v", cfgOpts)
		}
		modeMap, _ := st["mode"].(map[string]any)
		if modeMap["native"] == "" || modeMap["native"] == nil {
			t.Fatalf("capability 1: mode.native missing in %#v", modeMap)
		}
		if _, err := m.Request(1, "conv.set_config_option", raw(map[string]any{
			"conv":      "a",
			"config_id": "review_policy",
			"value":     "relaxed",
		})); err != nil {
			t.Fatalf("capability 1: conv.set_config_option failed: %v", err)
		}
		waitFor(t, "config option updated to relaxed", func() bool {
			st2, _, _ := rec.snapshot()
			for _, co := range st2["config_options"].([]any) {
				cm, _ := co.(map[string]any)
				if cm["id"] == "review_policy" && cm["current_value"] == "relaxed" {
					return true
				}
			}
			return false
		})

		// Capability 2: independent ThoughtTokens & stop_reason preserved.
		usageMap, _ := st["usage"].(map[string]any)
		if numOf(usageMap["total_thought_tokens"]) != 480 {
			t.Fatalf("capability 2: expected total_thought_tokens=480, got %#v", usageMap)
		}
		usageTurns, _ := usageMap["turns"].([]any)
		if len(usageTurns) == 0 || numOf(usageTurns[0].(map[string]any)["thought_tokens"]) != 480 {
			t.Fatalf("capability 2: expected turns[0].thought_tokens=480, got %#v", usageMap)
		}
		if st["stop_reason"] != "end_turn" || turns[0]["stop_reason"] != "end_turn" {
			t.Fatalf("capability 2: stop_reason state=%v turn=%v", st["stop_reason"], turns[0]["stop_reason"])
		}

		// Capability 3: rich tool step with locations[], multi-diff diffs[], and terminals[].
		var richStep map[string]any
		var sawSubagentCall bool
		for _, it := range items {
			if it["kind"] != "work" {
				continue
			}
			steps, _ := it["steps"].([]any)
			for _, s := range steps {
				sm, _ := s.(map[string]any)
				if sm["id"] == "call-rich-1" {
					richStep = sm
				}
				if sm["id"] == "call-sub-launch" {
					sawSubagentCall = true
				}
			}
		}
		if richStep == nil {
			t.Fatalf("capability 3: call-rich-1 step not found in items: %#v", items)
		}
		if stepLocs, _ := richStep["locations"].([]any); len(stepLocs) != 2 {
			t.Fatalf("capability 3: expected 2 locations[], got %#v", richStep["locations"])
		}
		if stepDiffs, _ := richStep["diffs"].([]any); len(stepDiffs) != 2 {
			t.Fatalf("capability 3: expected 2 diffs[], got %#v", richStep["diffs"])
		}
		if stepTerms, _ := richStep["terminals"].([]any); len(stepTerms) != 1 {
			t.Fatalf("capability 3: expected 1 terminal block, got %#v", richStep["terminals"])
		}

		// Capability 4: plan.priority & all 6 states preserved.
		todos, _ := st["todos"].([]any)
		if len(todos) != 6 {
			t.Fatalf("capability 4: expected 6 plan todos, got %#v", todos)
		}
		gotStates := map[string]string{}
		for _, td := range todos {
			tm, _ := td.(map[string]any)
			s, _ := tm["status"].(string)
			p, _ := tm["priority"].(string)
			gotStates[s] = p
		}
		for _, wantState := range []string{"pending", "in_progress", "completed", "failed", "cancelled", "skipped"} {
			if gotStates[wantState] == "" {
				t.Fatalf("capability 4: missing status %q or priority in todos: %#v", wantState, todos)
			}
		}

		// Capability 7: subagent invoke_subagent step recorded.
		if !sawSubagentCall {
			t.Fatalf("capability 7: subagent launch step call-sub-launch not observed in items")
		}

		// Also verify thought_usage turn preserves custom stop_reason="max_tokens" and accumulates thought tokens.
		if _, err := m.Request(1, "conv.send", raw(map[string]any{"conv": "a", "text": "@scenario:thought_usage"})); err != nil {
			t.Fatalf("conv.send thought_usage failed: %v", err)
		}
		waitFor(t, "thought_usage turn completion", func() bool {
			st2, _, turns2 := rec.snapshot()
			return len(turns2) >= 2 && st2["busy"] == false
		})
		st2, _, turns2 := rec.snapshot()
		if st2["stop_reason"] != "max_tokens" || turns2[1]["stop_reason"] != "max_tokens" {
			t.Fatalf("capability 2 (max_tokens): state=%v turn=%v", st2["stop_reason"], turns2[1]["stop_reason"])
		}

		// Verify out.jsonl on disk is pure bridgeproto v2 with explicit harness="agy".
		snaps := hm.List()
		if len(snaps) != 1 {
			t.Fatalf("expected 1 running host-run daemon, got %d", len(snaps))
		}
		outPath := filepath.Join(host.HostDir(hm.Home, hm.Name, snaps[0].Key), host.OutputFile)
		verifyOutJSONLProtocolV2(t, outPath, sessionproto.HarnessAgy)
	})

	t.Run("agy_host_run_handover_adopt_and_resume", func(t *testing.T) {
		homeDir := t.TempDir()
		workDir := t.TempDir()
		hm := &host.Manager{
			Home:           homeDir,
			Name:           "zeta-ho-agy",
			HelperBin:      helperBin,
			SkipLoginShell: true,
		}
		defer func() {
			for _, s := range hm.List() {
				_ = hm.Stop(s.Key, true)
			}
		}()

		rec1 := newE2ERecorder()
		m1 := newE2EConvManager(hm, homeDir, rec1)
		if _, err := m1.Request(1, "conv.open", raw(map[string]any{
			"conv":    "a",
			"cwd":     workDir,
			"harness": sessionproto.HarnessAgy,
			"options": map[string]any{
				"env": map[string]string{
					"ZETA_AGY_BIN": fakeAgyBin,
					"HOME":         homeDir,
				},
			},
		})); err != nil {
			t.Fatal(err)
		}
		if _, err := m1.Request(1, "conv.send", raw(map[string]any{"conv": "a", "text": "hello before handover"})); err != nil {
			t.Fatal(err)
		}
		waitFor(t, "agy turn 1 before handover", func() bool {
			st, _, turns := rec1.snapshot()
			return len(turns) >= 1 && st["busy"] == false && st["session"] != "" && st["session"] != nil
		})
		st1, _, _ := rec1.snapshot()
		sessionID, _ := st1["session"].(string)

		// Simulate core handover/restart: release Manager 1 while host-run stays alive.
		m1.Release()

		snaps := hm.List()
		if len(snaps) != 1 || snaps[0].Meta.Session != sessionID || snaps[0].Meta.Harness != sessionproto.HarnessAgy {
			t.Fatalf("host-run should survive Release with session %q, got %+v", sessionID, snaps)
		}
		hostKey := snaps[0].Key
		outPath := filepath.Join(host.HostDir(hm.Home, hm.Name, hostKey), host.OutputFile)
		linesBefore := verifyOutJSONLProtocolV2(t, outPath, sessionproto.HarnessAgy)

		// Manager 2 opens the session and runs Turn 2: host.Manager.Start seamlessly rejoins the surviving idle host-run.
		rec2 := newE2ERecorder()
		m2 := newE2EConvManager(hm, homeDir, rec2)
		m2.Adopt(hostedFromSnapshots(snaps))

		if _, err := m2.Request(2, "conv.open", raw(map[string]any{
			"conv":    "b",
			"session": sessionID,
			"cwd":     workDir,
			"harness": sessionproto.HarnessAgy,
			"options": map[string]any{
				"env": map[string]string{
					"ZETA_AGY_BIN": fakeAgyBin,
					"HOME":         homeDir,
				},
			},
		})); err != nil {
			t.Fatal(err)
		}
		if _, err := m2.Request(2, "conv.send", raw(map[string]any{"conv": "b", "text": "hello after handover"})); err != nil {
			t.Fatal(err)
		}
		waitFor(t, "agy turn 2 after idle handover", func() bool {
			st, _, turns := rec2.snapshot()
			return len(turns) >= 1 && st["busy"] == false
		})
		snapsAfter := hm.List()
		if len(snapsAfter) != 1 || snapsAfter[0].Key != hostKey {
			t.Fatalf("expected same surviving host-run key %q, got %+v", hostKey, snapsAfter)
		}
		if linesAfter := verifyOutJSONLProtocolV2(t, outPath, sessionproto.HarnessAgy); linesAfter <= linesBefore {
			t.Fatalf("out.jsonl should grow across resumed turn: before=%d after=%d", linesBefore, linesAfter)
		}

		// Active handover: trigger a pending permission prompt, release Manager 2 mid-turn,
		// and verify Manager 3 immediately Adopt()s and recovers the pending prompt.
		if _, err := m2.Request(2, "conv.send", raw(map[string]any{"conv": "b", "text": "@scenario:permission"})); err != nil {
			t.Fatal(err)
		}
		waitFor(t, "pending permission before active handover", func() bool {
			st, _, _ := rec2.snapshot()
			ps, _ := st["prompts"].([]any)
			return len(ps) == 1
		})
		m2.Release()

		snapsActive := hm.List()
		if len(snapsActive) != 1 || !snapsActive[0].Active() || len(snapsActive[0].Pending) != 1 {
			t.Fatalf("expected active host-run with 1 pending prompt after Release, got %+v", snapsActive)
		}
		rec3 := newE2ERecorder()
		m3 := newE2EConvManager(hm, homeDir, rec3)
		defer m3.Release()
		m3.Adopt(hostedFromSnapshots(snapsActive))

		if _, err := m3.Request(3, "conv.open", raw(map[string]any{
			"conv":    "c",
			"session": sessionID,
			"cwd":     workDir,
			"harness": sessionproto.HarnessAgy,
		})); err != nil {
			t.Fatal(err)
		}
		var recoveredReqID string
		waitFor(t, "agy manager 3 adopted active process & pending prompt", func() bool {
			st, _, _ := rec3.snapshot()
			ps, _ := st["prompts"].([]any)
			if st["process"] == true && len(ps) == 1 {
				recoveredReqID, _ = ps[0].(map[string]any)["request_id"].(string)
				return recoveredReqID != ""
			}
			return false
		})
		if _, err := m3.Request(3, "conv.answer", raw(map[string]any{
			"conv":       "c",
			"request_id": recoveredReqID,
			"reply": map[string]any{
				"kind":      "select_option",
				"option_id": "allow_once",
			},
		})); err != nil {
			t.Fatalf("answer recovered prompt failed: %v", err)
		}
		waitFor(t, "agy turn 3 completed after active Adopt", func() bool {
			st, _, turns := rec3.snapshot()
			return len(turns) >= 1 && st["busy"] == false
		})
		if snapsFinal := hm.List(); len(snapsFinal) != 1 || snapsFinal[0].Key != hostKey {
			t.Fatalf("active Adopt should keep same host-run key %q, got %+v", hostKey, snapsFinal)
		}
	})

	t.Run("codex_host_run_handover_adopt_and_resume", func(t *testing.T) {
		homeDir := t.TempDir()
		workDir := t.TempDir()
		fakeBinDir := filepath.Dir(fakeCodexBin)
		hm := &host.Manager{
			Home:           homeDir,
			Name:           "zeta-ho-codex",
			HelperBin:      helperBin,
			SkipLoginShell: true,
		}
		defer func() {
			for _, s := range hm.List() {
				_ = hm.Stop(s.Key, true)
			}
		}()

		rec1 := newE2ERecorder()
		m1 := newE2EConvManager(hm, homeDir, rec1)
		if _, err := m1.Request(1, "conv.open", raw(map[string]any{
			"conv":    "a",
			"cwd":     workDir,
			"harness": sessionproto.HarnessCodex,
			"options": map[string]any{
				"env": map[string]string{
					"PATH": fakeBinDir + string(os.PathListSeparator) + os.Getenv("PATH"),
					"HOME": homeDir,
				},
			},
		})); err != nil {
			t.Fatal(err)
		}
		if _, err := m1.Request(1, "conv.send", raw(map[string]any{"conv": "a", "text": "codex turn 1"})); err != nil {
			t.Fatal(err)
		}
		waitFor(t, "codex turn 1 before handover", func() bool {
			st, _, turns := rec1.snapshot()
			return len(turns) >= 1 && st["busy"] == false && st["session"] != "" && st["session"] != nil
		})
		st1, _, _ := rec1.snapshot()
		sessionID, _ := st1["session"].(string)

		// Release Manager 1 while codexbridge host-run stays alive.
		m1.Release()

		snaps := hm.List()
		if len(snaps) != 1 || snaps[0].Meta.Session != sessionID || snaps[0].Meta.Harness != sessionproto.HarnessCodex {
			t.Fatalf("codex host-run should survive Release with session %q, got %+v", sessionID, snaps)
		}
		hostKey := snaps[0].Key
		outPath := filepath.Join(host.HostDir(hm.Home, hm.Name, hostKey), host.OutputFile)
		linesBefore := verifyOutJSONLProtocolV2(t, outPath, sessionproto.HarnessCodex)

		rec2 := newE2ERecorder()
		m2 := newE2EConvManager(hm, homeDir, rec2)
		defer m2.Release()
		m2.Adopt(hostedFromSnapshots(snaps))

		if _, err := m2.Request(2, "conv.open", raw(map[string]any{
			"conv":    "b",
			"session": sessionID,
			"cwd":     workDir,
			"harness": sessionproto.HarnessCodex,
			"options": map[string]any{
				"env": map[string]string{
					"PATH": fakeBinDir + string(os.PathListSeparator) + os.Getenv("PATH"),
					"HOME": homeDir,
				},
			},
		})); err != nil {
			t.Fatal(err)
		}
		if _, err := m2.Request(2, "conv.send", raw(map[string]any{"conv": "b", "text": "codex turn 2"})); err != nil {
			t.Fatal(err)
		}
		waitFor(t, "codex turn 2 after handover", func() bool {
			st, _, turns := rec2.snapshot()
			return len(turns) >= 1 && st["busy"] == false
		})
		snapsAfter := hm.List()
		if len(snapsAfter) != 1 || snapsAfter[0].Key != hostKey {
			t.Fatalf("expected same surviving codex host-run key %q, got %+v", hostKey, snapsAfter)
		}
		if linesAfter := verifyOutJSONLProtocolV2(t, outPath, sessionproto.HarnessCodex); linesAfter <= linesBefore {
			t.Fatalf("codex out.jsonl should grow across resumed turn: before=%d after=%d", linesBefore, linesAfter)
		}
	})
}

const fakeCodexAppServerSource = `package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"sync"
)

type rpcReq struct {
	ID     json.RawMessage ` + "`json:\"id\"`" + `
	Method string          ` + "`json:\"method\"`" + `
	Params json.RawMessage ` + "`json:\"params\"`" + `
}

func main() {
	var mu sync.Mutex
	out := bufio.NewWriter(os.Stdout)
	write := func(v any) {
		mu.Lock()
		defer mu.Unlock()
		b, _ := json.Marshal(v)
		_, _ = out.Write(b)
		_ = out.WriteByte('\n')
		_ = out.Flush()
	}
	reply := func(id json.RawMessage, result any) {
		write(map[string]any{"id": id, "result": result})
	}
	notify := func(method string, params any) {
		write(map[string]any{"method": method, "params": params})
	}

	sc := bufio.NewScanner(os.Stdin)
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	threadID := "019c8e12-0000-7000-8000-codexhandover"
	turnSeq := 0
	for sc.Scan() {
		var req rpcReq
		if json.Unmarshal(sc.Bytes(), &req) != nil || req.Method == "" {
			continue
		}
		switch req.Method {
		case "initialize":
			reply(req.ID, map[string]any{"userAgent": "codex-fake/1.0"})
		case "model/list":
			reply(req.ID, map[string]any{
				"data": []map[string]any{
					{"id": "gpt-5.4", "model": "gpt-5.4", "displayName": "GPT-5.4", "isDefault": true, "defaultReasoningEffort": "medium"},
				},
			})
		case "skills/list", "app/list", "config/read":
			reply(req.ID, map[string]any{"data": []any{}, "config": map[string]any{}})
		case "thread/start":
			reply(req.ID, map[string]any{"thread": map[string]any{"id": threadID}, "model": "gpt-5.4", "reasoningEffort": "medium"})
		case "thread/resume":
			reply(req.ID, map[string]any{"thread": map[string]any{"id": threadID}, "model": "gpt-5.4", "reasoningEffort": "medium"})
		case "turn/start":
			turnSeq++
			turnID := fmt.Sprintf("turn-%d", turnSeq)
			itemID := fmt.Sprintf("item-%d", turnSeq)
			reply(req.ID, map[string]any{"turn": map[string]any{"id": turnID}})
			notify("turn/started", map[string]any{"threadId": threadID, "turn": map[string]any{"id": turnID, "status": "inProgress"}})
			notify("item/started", map[string]any{"threadId": threadID, "turnId": turnID, "item": map[string]any{"type": "agentMessage", "id": itemID, "text": ""}})
			notify("item/agentMessage/delta", map[string]any{"threadId": threadID, "turnId": turnID, "itemId": itemID, "delta": fmt.Sprintf("codex reply %d", turnSeq)})
			notify("item/completed", map[string]any{"threadId": threadID, "turnId": turnID, "item": map[string]any{"type": "agentMessage", "id": itemID, "text": fmt.Sprintf("codex reply %d", turnSeq)}})
			notify("turn/completed", map[string]any{"threadId": threadID, "turn": map[string]any{"id": turnID, "status": "completed"}})
		default:
			if len(req.ID) > 0 {
				reply(req.ID, map[string]any{})
			}
		}
	}
}
`
