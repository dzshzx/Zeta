package mobile

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/hub/hubtest"
	"github.com/dzshzx/Zeta/hub/settings"
	"golang.org/x/crypto/ssh"
)

type noopKeyStore struct{}

func (noopKeyStore) OwnSigner() (ssh.Signer, error)            { return nil, os.ErrNotExist }
func (noopKeyStore) ImportedSigner(string) (ssh.Signer, error) { return nil, os.ErrNotExist }
func (noopKeyStore) ImportedIDs() ([]string, error)            { return nil, nil }
func (noopKeyStore) DropKey(string)                            {}

func TestStartRunsMigrateV2AndExposesReadOnlyArchivedAutomations(t *testing.T) {
	dir := t.TempDir()
	fixture, err := os.ReadFile(filepath.Join("..", "settings", "testdata", "upgrade-v0.7.35", "files", "hub", "zeta.json"))
	if err != nil {
		t.Fatalf("read v0.7.35 fixture: %v", err)
	}
	var doc map[string]any
	if err := json.Unmarshal(fixture, &doc); err != nil {
		t.Fatalf("unmarshal v0.7.35 fixture: %v", err)
	}
	doc["scheduledTasks"] = map[string]any{
		"t": "s",
		"v": `[{"id":"sched-1","name":"daily check","enabled":true,"harness":"claude"}]`,
	}
	doc["notifyRules"] = map[string]any{
		"t": "s",
		"v": `[{"id":"rule-1","name":"alert","enabled":true}]`,
	}
	patched, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	cfgPath := filepath.Join(dir, "zeta.json")
	if err := os.WriteFile(cfgPath, patched, 0o600); err != nil {
		t.Fatal(err)
	}

	d := hubtest.NewDevices()
	c, err := Start(Config{
		Dir:      dir,
		KeyStore: noopKeyStore{},
		Ports:    testPorts(d),
	})
	if err != nil {
		t.Fatalf("Start on v1 fixture: %v", err)
	}
	t.Cleanup(c.Close)

	if _, err := os.Stat(settings.PreV2BackupPath(cfgPath)); err != nil {
		t.Fatalf("expected immutable .pre-v2.bak after Start: %v", err)
	}

	archived := call[ArchivedAutomationsReply](t, c, "settings.archived_automations", nil)
	if len(archived.ScheduledTasks) == 0 || len(archived.NotifyRules) == 0 {
		t.Fatalf("expected archived v1 automations, got %+v", archived)
	}
	for _, task := range archived.ScheduledTasks {
		if task.Enabled || !task.Archived {
			t.Fatalf("archived scheduled task must be disabled & archived: %+v", task)
		}
	}
	for _, rule := range archived.NotifyRules {
		if rule.Enabled || !rule.Archived {
			t.Fatalf("archived notify rule must be disabled & archived: %+v", rule)
		}
	}
}

func TestStartFailsClosedOnCorruptOrFutureSchemaSettings(t *testing.T) {
	for _, tc := range []struct {
		name    string
		content string
		wantErr error
	}{
		{name: "corrupt_json", content: "{bad", wantErr: settings.ErrCorruptSettings},
		{name: "future_schema_v99", content: `{"schemaVersion":{"t":"i","v":99}}`, wantErr: settings.ErrUnsupportedSchema},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			cfgPath := filepath.Join(dir, "zeta.json")
			if err := os.WriteFile(cfgPath, []byte(tc.content), 0o600); err != nil {
				t.Fatal(err)
			}
			d := hubtest.NewDevices()
			c, err := Start(Config{
				Dir:      dir,
				KeyStore: noopKeyStore{},
				Ports:    testPorts(d),
			})
			if err == nil || !errors.Is(err, tc.wantErr) {
				if c != nil {
					c.Close()
				}
				t.Fatalf("Start(%s) err = %v, want %v", tc.name, err, tc.wantErr)
			}
			after, rerr := os.ReadFile(cfgPath)
			if rerr != nil || string(after) != tc.content {
				t.Fatalf("Start(%s) modified original file: %q (err=%v)", tc.name, after, rerr)
			}
		})
	}
}

func TestMobileAGYAll7NativeCapabilitiesAndOptionIDAnswer(t *testing.T) {
	c, _, l, changed := openChat(t, nil)
	l.Push(`{"type":"conv.state","conv":"w1","harness":"agy","process":true,"stop_reason":"end_turn",` +
		`"mode":{"user":"plan","process":"plan","shown":"plan","native":"plan"},` +
		`"config_options":[{"id":"mode","name":"Mode","category":"mode","current_value":"plan","options":[{"value":"plan","name":"Plan","description":"Read-only planning"}]}],` +
		`"usage":{"total":{"input":120,"output":40,"cache_read":0,"cache_write":0,"total":160},"total_thought_tokens":750,"turns":[{"turn_id":"u-1","tokens":{"input":120,"output":40},"thought_tokens":750}]},` +
		`"todos":[{"key":"t1","content":"Review","status":"failed","priority":"high"},{"key":"t2","content":"Skip","status":"skipped","priority":"low"}],` +
		`"prompts":[{"kind":"permission","request_id":"perm-1","tool_name":"run_command","options":[{"option_id":"allow_once","name":"Allow once","kind":"allow_once"},{"option_id":"reject_always","name":"Reject always","kind":"reject_always"}],"locations":[{"path":"/w/a.go","line":42}]},` +
		`{"kind":"elicitation","request_id":"elicit-1","server":"mcp-srv","message":"Need env","requested_schema":{"type":"object","properties":{"env":{"type":"string"}}}}],` +
		`"tasks":[{"id":"bg-1","kind":"bash","label":"go test","running":true}]}`)
	l.Push(`{"type":"conv.items","conv":"w1","full":true,"items":[{"kind":"work","id":"w-1","steps":[` +
		`{"kind":"thinking","id":"th-1","text":"plan","thought_tokens":750},` +
		`{"kind":"tool","id":"tl-1","name":"run_command","status":"in_progress","locations":[{"path":"/w/a.go","line":42}],"terminals":[{"terminal_id":"term-1","command":"go test","output":"ok","running":true}],"diffs":[{"path":"/w/a.go","added":1,"removed":0}]}]}]}`)

	until(t, c, changed, func() bool {
		ch := c.hub.Conv(c.hub.ForegroundID())
		return ch != nil && ch.Conv != nil && ch.Conv.State().StopReason == "end_turn" && len(ch.Conv.Items()) == 1
	})

	raw := c.Call("state.delta", []byte(`{"since":0}`))
	var d StateDelta
	if err := json.Unmarshal(raw, &d); err != nil || !d.Full || d.State == nil {
		t.Fatalf("state.delta: %v (%s)", err, raw)
	}
	fg := d.State.ForegroundChat()
	if fg == nil {
		t.Fatal("missing foreground chat")
	}
	// 1. config_options & conv_mode.native
	if !fg.ConfigOptions.Set || len(fg.ConfigOptions.Value) != 1 || fg.ConfigOptions.Value[0].ID != "mode" || fg.ConvMode == nil || fg.ConvMode.Native != "plan" {
		t.Fatalf("capability 1 lost: config_options=%+v conv_mode=%+v", fg.ConfigOptions, fg.ConvMode)
	}
	// 2. thought_tokens & stop_reason
	if fg.StopReason != "end_turn" || !fg.Composer.Set || fg.Composer.Value == nil ||
		fg.Composer.Value.Usage.TotalThoughtTokens != 750 || fg.Composer.Value.Usage.ThoughtTokens != "750" ||
		len(fg.Composer.Value.Usage.Turns) != 1 || fg.Composer.Value.Usage.Turns[0].ThoughtTokens != 750 {
		t.Fatalf("capability 2 lost: stop_reason=%q usage=%+v", fg.StopReason, fg.Composer.Value.Usage)
	}
	// 3. tool terminals / locations / diffs / in_progress
	if len(fg.Items) != 1 || len(fg.Items[0].Items) != 1 || len(fg.Items[0].Items[0].Steps) != 2 {
		t.Fatalf("capability 3 items missing: %+v", fg.Items)
	}
	thStep, tlStep := fg.Items[0].Items[0].Steps[0], fg.Items[0].Items[0].Steps[1]
	if thStep.ThoughtTokens != 750 || tlStep.Status != "in_progress" || len(tlStep.Locations) != 1 || len(tlStep.Terminals) != 1 || len(tlStep.Diffs) != 1 {
		t.Fatalf("capability 3 fields lost: th=%+v tl=%+v", thStep, tlStep)
	}
	// 4. plan.priority + 6 states
	if !fg.Todos.Set || len(fg.Todos.Value) != 2 || fg.Todos.Value[0].Priority != "high" || fg.Todos.Value[0].Status != "failed" || fg.Todos.Value[1].Status != "skipped" {
		t.Fatalf("capability 4 lost: %+v", fg.Todos)
	}
	// 5 & 6. dynamic multi-option permission + structured elicitation schema
	if !fg.Prompts.Set || len(fg.Prompts.Value) != 2 || len(fg.Prompts.Value[0].Options) != 2 || fg.Prompts.Value[0].Options[0].OptionID != "allow_once" ||
		len(fg.Prompts.Value[0].Locations) != 1 || len(fg.Prompts.Value[1].RequestedSchema) == 0 {
		t.Fatalf("capability 5/6 lost: %+v", fg.Prompts)
	}
	// 7. background tasks
	if !fg.Tasks.Set || len(fg.Tasks.Value) != 1 || fg.Tasks.Value[0].ID != "bg-1" {
		t.Fatalf("capability 7 lost: %+v", fg.Tasks)
	}

	// Verify answer RPC forwards option_id cleanly.
	call[OKReply](t, c, "answer", map[string]any{
		"request_id": "perm-1",
		"reply":      map[string]any{"kind": "allow", "option_id": "allow_once"},
	})
	ans := tookCall(t, c, changed, l, "conv.answer")
	if !strings.Contains(ans.JSON(), `"option_id":"allow_once"`) {
		t.Fatalf("answer did not forward option_id: %s", ans.JSON())
	}
}
