package fastgui

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"image/color"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

type fakeMCPCall struct {
	name string
	args map[string]any
}

type fakeMCPCaller struct {
	mu      sync.Mutex
	tools   []ToolDef
	calls   []fakeMCPCall
	handler func(ctx context.Context, name string, args map[string]any) (ToolResult, error)
}

func (f *fakeMCPCaller) ListTools(ctx context.Context) ([]ToolDef, error) {
	return f.tools, nil
}

func (f *fakeMCPCaller) CallTool(ctx context.Context, name string, args map[string]any) (ToolResult, error) {
	cp := make(map[string]any, len(args))
	for k, v := range args {
		cp[k] = v
	}
	f.mu.Lock()
	f.calls = append(f.calls, fakeMCPCall{name: name, args: cp})
	f.mu.Unlock()
	if f.handler != nil {
		return f.handler(ctx, name, cp)
	}
	return ToolResult{Blocks: []ContentBlock{{Type: "text", Text: "ok"}}}, nil
}

func (f *fakeMCPCaller) recordedCalls() []fakeMCPCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]fakeMCPCall, len(f.calls))
	copy(out, f.calls)
	return out
}

func sampleAllTools() []ToolDef {
	names := []string{
		"run_steps", "screen", "open_app", "find_apps", "tap", "long_press",
		"swipe", "scroll", "type_text", "press_key", "wait", "show_to_user",
		"release_gui", "shell", "screen_record", "clock", "device_info",
	}
	out := make([]ToolDef, 0, len(names))
	for _, n := range names {
		out = append(out, ToolDef{
			Name:        n,
			Description: "desc " + n,
			InputSchema: map[string]any{"type": "object", "properties": map[string]any{}},
		})
	}
	return out
}

func TestDefaultSystemPrompt_NoCheatingOrOverfittingAndDisplayModes(t *testing.T) {
	banned := []string{
		"com.android.", "com.google.", "com.xiaomi.", "com.alibaba.", "com.ss.android.",
		"com.dzshzx.", "smartmijia", "dingtalk", "SukiSU", "万象城", "李华", "强商",
	}
	for _, mode := range []DisplayMode{DisplayAuto, DisplayMain} {
		p := DefaultSystemPrompt(mode)
		for _, tok := range banned {
			if strings.Contains(p, tok) {
				t.Fatalf("DefaultSystemPrompt(%q) contains banned token %q", mode, tok)
			}
		}
		if !strings.Contains(p, "release_gui") {
			t.Fatalf("DefaultSystemPrompt(%q) missing release_gui guidance", mode)
		}
	}
	if strings.Contains(DefaultSystemPrompt(DisplayAuto), `display: "main"`) {
		t.Fatalf("DisplayAuto prompt must NOT force foreground display: \"main\"")
	}
	if !strings.Contains(DefaultSystemPrompt(DisplayMain), `display: "main"`) {
		t.Fatalf("DisplayMain prompt must instruct display: \"main\"")
	}
}

func TestFilterToolsAndEnforceMaxImageEdgeAndTimeouts(t *testing.T) {
	all := sampleAllTools()

	// Default lean GUI filter: 13 tools, excludes shell/screen_record/clock/device_info.
	lean := FilterTools(all, false, nil)
	if len(lean) != 13 {
		t.Fatalf("lean tool count = %d, want 13", len(lean))
	}
	for _, td := range lean {
		if td.Name == "shell" || td.Name == "screen_record" {
			t.Fatalf("default lean filter must exclude %s", td.Name)
		}
	}

	// Custom AllowTools with a GUI tool auto-retains release_gui even if omitted.
	custom := FilterTools(all, false, []string{"open_app", "tap", "shell"})
	hasRelease := false
	for _, td := range custom {
		if td.Name == "release_gui" {
			hasRelease = true
		}
	}
	if !hasRelease {
		t.Fatalf("custom AllowTools containing GUI tools must auto-retain release_gui")
	}

	// EnforceMaxImageEdge does not mutate caller map and clamps edge to 1056.
	orig := map[string]any{"x": 100, "image_max_edge": 2048}
	patched := EnforceMaxImageEdge("tap", orig, 1056)
	if orig["image_max_edge"] != 2048 {
		t.Fatalf("EnforceMaxImageEdge mutated original map")
	}
	if patched["image_max_edge"] != 1056 {
		t.Fatalf("patched image_max_edge = %v, want 1056", patched["image_max_edge"])
	}

	// Dynamic timeout scales up for long wait tool calls and caps at maxTimeout.
	if got := ComputeToolTimeout("tap", nil, 30*time.Second, 90*time.Second); got != 30*time.Second {
		t.Fatalf("tap timeout = %v, want 30s", got)
	}
	if got := ComputeToolTimeout("wait", map[string]any{"duration_ms": 45000}, 30*time.Second, 90*time.Second); got != 55*time.Second {
		t.Fatalf("wait(45s) timeout = %v, want 55s", got)
	}
	if got := ComputeToolTimeout("wait", map[string]any{"duration_ms": 200000}, 30*time.Second, 90*time.Second); got != 90*time.Second {
		t.Fatalf("wait(200s) timeout = %v, want cap 90s", got)
	}
}

func TestExecutor_MultiTurnOrderingMalformedArgsSynthesisAndCleanup(t *testing.T) {
	imgBytes := encodeTestJPEG(t, makeRectImage(200, 400, color.RGBA{120, 140, 160, 255}))
	imgB64 := base64.StdEncoding.EncodeToString(imgBytes)

	var mu sync.Mutex
	var reqMessages [][]Message
	turn := 0

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Messages   []Message `json:"messages"`
			ToolChoice any       `json:"tool_choice"`
			Tools      []any     `json:"tools"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		mu.Lock()
		turn++
		cur := turn
		reqMessages = append(reqMessages, body.Messages)
		mu.Unlock()

		w.Header().Set("Content-Type", "application/json")
		switch cur {
		case 1:
			// Emit 2 tool calls: one valid screen(fast_vision) and one malformed JSON args tap (must NOT call MCP!).
			_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"tool_calls","message":{"role":"assistant","content":"","tool_calls":[
				{"id":"call_1","type":"function","function":{"name":"screen","arguments":"{\"observe_mode\":\"fast_vision\"}"}},
				{"id":"call_2","type":"function","function":{"name":"tap","arguments":"{\"x\":100"}}
			]}}]}`))
		case 2:
			// On last turn (MaxTurns=2), call release_gui -> executor MUST run 1 extra tool_choice="none" synthesis turn!
			_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"tool_calls","message":{"role":"assistant","content":"","tool_calls":[
				{"id":"call_3","type":"function","function":{"name":"release_gui","arguments":"{}"}}
			]}}]}`))
		case 3:
			if body.ToolChoice != "none" && len(body.Tools) != 0 {
				http.Error(w, "synthesis turn must forbid tool calls", http.StatusBadRequest)
				return
			}
			_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"stop","message":{"role":"assistant","content":"最终汇总：已完成核验"}}]}`))
		default:
			http.Error(w, "unexpected turn", http.StatusInternalServerError)
		}
	}))
	defer srv.Close()

	caller := &fakeMCPCaller{
		tools: sampleAllTools(),
		handler: func(ctx context.Context, name string, args map[string]any) (ToolResult, error) {
			if name == "tap" {
				t.Errorf("malformed JSON tool call MUST NOT invoke MCPCaller.CallTool!")
			}
			if name == "screen" {
				if args["image_max_edge"] != 1056 {
					t.Errorf("expected image_max_edge=1056, got %v", args["image_max_edge"])
				}
				return ToolResult{Blocks: []ContentBlock{
					{Type: "text", Text: "main image_size=200x400"},
					{Type: "image", MimeType: "image/jpeg", Data: imgB64},
				}}, nil
			}
			return ToolResult{Blocks: []ContentBlock{{Type: "text", Text: "released"}}}, nil
		},
	}

	client, err := NewClient(ClientConfig{BaseURL: srv.URL, APIKey: "k", Model: "m"})
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	exec := NewExecutor(client, caller, Config{MaxTurns: 2, MaxImageEdge: 1056})
	res, err := exec.Run(context.Background(), "check screen")
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.Reply != "最终汇总：已完成核验" {
		t.Fatalf("Reply = %q, want synthesis reply", res.Reply)
	}
	if !res.ReleasedGUI {
		t.Fatalf("expected ReleasedGUI=true")
	}
	if res.ToolErrors != 1 {
		t.Fatalf("ToolErrors = %d, want 1 (malformed JSON args)", res.ToolErrors)
	}
	recorded := caller.recordedCalls()
	if len(recorded) != 2 || recorded[0].name != "screen" || recorded[1].name != "release_gui" {
		t.Fatalf("recorded MCP calls = %+v, want [screen release_gui]", recorded)
	}
	if recorded[0].args["observe_mode"] != "fast_vision" || recorded[0].args["image_max_edge"] != 1056 {
		t.Fatalf("unexpected screen args: %+v", recorded[0].args)
	}
	if len(recorded[1].args) != 0 {
		t.Fatalf("unexpected release_gui args: %+v", recorded[1].args)
	}

	// Verify turn 2 request message ordering: assistant -> tool(call_1) -> tool(call_2) -> user(image + budget note)!
	mu.Lock()
	m2 := reqMessages[1]
	mu.Unlock()
	// Expected: [system, user(task), assistant, tool(call_1), tool(call_2), user(image+wrapup)]
	if len(m2) != 6 {
		t.Fatalf("turn 2 messages len = %d, want 6", len(m2))
	}
	if m2[3].Role != RoleTool || m2[4].Role != RoleTool || m2[5].Role != RoleUser {
		t.Fatalf("bad message order after multi-tool call: %s, %s, %s", m2[3].Role, m2[4].Role, m2[5].Role)
	}
	// Budget remaining == 1 reminder should be present before turn 2!
	foundWrapup := false
	for _, p := range m2[5].Parts {
		if strings.Contains(p.Text, "release_gui") {
			foundWrapup = true
		}
	}
	if !foundWrapup {
		t.Fatalf("expected remaining==1 wrap-up reminder before turn 2")
	}
}

func TestExecutor_DeferReleaseUsesWithoutCancelOnContextCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"tool_calls","message":{"role":"assistant","content":"","tool_calls":[
			{"id":"c1","type":"function","function":{"name":"open_app","arguments":"{\"app\":\"Settings\"}"}}
		]}}]}`))
	}))
	defer srv.Close()

	var releaseCtxErr error
	var releaseCalled bool
	caller := &fakeMCPCaller{
		tools: sampleAllTools(),
		handler: func(callCtx context.Context, name string, args map[string]any) (ToolResult, error) {
			if name == "open_app" {
				// Cancel parent context mid-flight!
				cancel()
				return ToolResult{}, context.Canceled
			}
			if name == "release_gui" {
				releaseCalled = true
				releaseCtxErr = callCtx.Err()
				return ToolResult{Blocks: []ContentBlock{{Type: "text", Text: "released"}}}, nil
			}
			return ToolResult{}, nil
		},
	}

	client, _ := NewClient(ClientConfig{BaseURL: srv.URL, APIKey: "k", Model: "m"})
	exec := NewExecutor(client, caller, Config{MaxTurns: 5, ReleaseTimeout: 2 * time.Second})
	res, err := exec.Run(ctx, "open settings")
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
	if !releaseCalled {
		t.Fatalf("defer MUST call release_gui even when parent ctx was canceled")
	}
	if releaseCtxErr != nil {
		t.Fatalf("release_gui context was already canceled (%v); must use context.WithoutCancel!", releaseCtxErr)
	}
	if !res.ReleasedGUI {
		t.Fatalf("expected res.ReleasedGUI=true after fallback defer release")
	}
}

func TestExecutor_ConsecutiveBridgeTimeoutsCircuitBreak(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"tool_calls","message":{"role":"assistant","content":"","tool_calls":[
			{"id":"c1","type":"function","function":{"name":"screen","arguments":"{}"}}
		]}}]}`))
	}))
	defer srv.Close()

	caller := &fakeMCPCaller{
		tools: sampleAllTools(),
		handler: func(callCtx context.Context, name string, args map[string]any) (ToolResult, error) {
			if name == "release_gui" {
				return ToolResult{Blocks: []ContentBlock{{Type: "text", Text: "ok"}}}, nil
			}
			<-callCtx.Done()
			return ToolResult{}, callCtx.Err()
		},
	}

	client, _ := NewClient(ClientConfig{BaseURL: srv.URL, APIKey: "k", Model: "m"})
	exec := NewExecutor(client, caller, Config{
		MaxTurns:               10,
		ToolTimeout:            40 * time.Millisecond,
		MaxToolTimeout:         100 * time.Millisecond,
		MaxConsecutiveTimeouts: 2,
		ReleaseTimeout:         200 * time.Millisecond,
	})
	_, err := exec.Run(context.Background(), "look")
	if !errors.Is(err, ErrBridgeTimeout) {
		t.Fatalf("expected ErrBridgeTimeout after 2 consecutive MCP timeouts, got %v", err)
	}
}

func TestExecutor_EmptyLengthReplyRecoversOnNextTurn(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.Header().Set("Content-Type", "application/json")
		if calls == 1 {
			_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"length","message":{"role":"assistant","content":"","reasoning_content":"long thought"}}]}`))
			return
		}
		_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"stop","message":{"role":"assistant","content":"recovered summary"}}]}`))
	}))
	defer srv.Close()

	caller := &fakeMCPCaller{tools: sampleAllTools()}
	client, _ := NewClient(ClientConfig{BaseURL: srv.URL, APIKey: "k", Model: "m"})
	exec := NewExecutor(client, caller, Config{MaxTurns: 4})
	res, err := exec.Run(context.Background(), "summarize")
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.Reply != "recovered summary" || res.Turns != 2 {
		t.Fatalf("got Reply=%q Turns=%d, want recovered summary / 2", res.Reply, res.Turns)
	}
}

func TestExecutor_P1EdgeGuards_NullArgsLengthEmptyArgsReEngageAndActionAlias(t *testing.T) {
	// 1. parseToolArgs rejects "null" instead of silently returning {}
	if _, err := parseToolArgs("null"); err == nil {
		t.Fatalf("expected parseToolArgs(\"null\") to fail")
	}
	// 2. looksLikeControlTree rejects 0-node empty shell that only has coordinate_contract
	if looksLikeControlTree("主屏 1220x2656\ncoordinate_contract: prefer node/match/id\n（没有读到控件）") {
		t.Fatalf("0-node shell with coordinate_contract must not be treated as valid control tree")
	}
	// 3. stepOp normalizes case/whitespace and legacy "action" alias for both release_gui and wait timeout
	if !runStepsEndsWithRelease("run_steps", map[string]any{
		"steps": []any{map[string]any{"action": " RELEASE_GUI "}},
	}) {
		t.Fatalf("expected runStepsEndsWithRelease to recognize action=RELEASE_GUI")
	}
	if got := ComputeToolTimeout("run_steps", map[string]any{
		"steps": []any{
			map[string]any{"action": " WAIT ", "duration_ms": 3000},
			map[string]any{"action": "wait", "duration_ms": 3000},
			map[string]any{"action": "wait", "duration_ms": 3000},
			map[string]any{"action": "wait", "duration_ms": 3000},
			map[string]any{"action": "wait", "duration_ms": 3000},
			map[string]any{"action": "wait", "duration_ms": 3000},
		},
	}, 30*time.Second, 90*time.Second); got != 30*time.Second {
		t.Fatalf("run_steps action=WAIT timeout = %v, want 30s", got)
	}

	// 4. Empty arguments with finish_reason="length" must NOT call MCP; and re-engaging GUI after release_gui
	// followed by a failed bridge/defer release must report ReleasedGUI=false.
	turn := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		turn++
		w.Header().Set("Content-Type", "application/json")
		switch turn {
		case 1:
			// Truncated empty args on length + release_gui + subsequent tap that fails with broken bridge
			_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"length","message":{"role":"assistant","content":"","tool_calls":[
				{"id":"c1","type":"function","function":{"name":"tap","arguments":""}},
				{"id":"c2","type":"function","function":{"name":"release_gui","arguments":"{}"}},
				{"id":"c3","type":"function","function":{"name":"screen","arguments":"{}"}}
			]}}]}`))
		default:
			w.WriteHeader(http.StatusInternalServerError)
		}
	}))
	defer srv.Close()

	caller := &fakeMCPCaller{
		tools: sampleAllTools(),
		handler: func(ctx context.Context, name string, args map[string]any) (ToolResult, error) {
			if name == "tap" {
				t.Errorf("empty arguments truncated by finish_reason=length must NOT invoke tap")
			}
			if name == "screen" {
				return ToolResult{Blocks: []ContentBlock{{Type: "text", Text: "ok"}}}, nil
			}
			if name == "release_gui" {
				// First release_gui succeeds; fallback defer release_gui fails simulating dead bridge.
				if len(args) == 0 {
					return ToolResult{Blocks: []ContentBlock{{Type: "text", Text: "released"}}}, nil
				}
				return ToolResult{}, errors.New("bridge gone")
			}
			return ToolResult{}, nil
		},
	}

	client, _ := NewClient(ClientConfig{BaseURL: srv.URL, APIKey: "k", Model: "m", RetryBackoff: time.Millisecond})
	exec := NewExecutor(client, caller, Config{MaxTurns: 3, ReleaseTimeout: 200 * time.Millisecond})
	res, err := exec.Run(context.Background(), "edge check")
	if err == nil {
		t.Fatalf("expected error from turn 2 500")
	}
	if res.ReleasedGUI {
		t.Fatalf("res.ReleasedGUI must be false after re-engaging GUI and failing defer release")
	}
}

func TestExecutor_RuntimeAllowlistBlocksDisallowedTool(t *testing.T) {
	turn := 0
	var seenToolMsg string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		turn++
		var body struct {
			Messages []Message `json:"messages"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		if turn == 2 {
			seenToolMsg = body.Messages[len(body.Messages)-1].Content
		}
		w.Header().Set("Content-Type", "application/json")
		if turn == 1 {
			_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"tool_calls","message":{"role":"assistant","content":"","tool_calls":[
				{"id":"c1","type":"function","function":{"name":"shell","arguments":"{\"cmd\":\"id\"}"}}
			]}}]}`))
			return
		}
		_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"stop","message":{"role":"assistant","content":"done"}}]}`))
	}))
	defer srv.Close()

	caller := &fakeMCPCaller{
		tools: sampleAllTools(),
		handler: func(ctx context.Context, name string, args map[string]any) (ToolResult, error) {
			t.Errorf("disallowed tool %q must NOT invoke MCPCaller.CallTool", name)
			return ToolResult{}, nil
		},
	}
	client, _ := NewClient(ClientConfig{BaseURL: srv.URL, APIKey: "k", Model: "m"})
	exec := NewExecutor(client, caller, Config{MaxTurns: 3})
	res, err := exec.Run(context.Background(), "try shell")
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.ToolErrors != 1 {
		t.Fatalf("ToolErrors = %d, want 1", res.ToolErrors)
	}
	if !strings.Contains(seenToolMsg, `tool "shell" is not allowed`) {
		t.Fatalf("unexpected tool rejection message: %q", seenToolMsg)
	}
	if len(res.Steps) == 0 || !res.Steps[0].IsError || res.Steps[0].ToolName != "shell" {
		t.Fatalf("expected error step for blocked shell tool, got %+v", res.Steps)
	}
}

func TestExecutor_SameTurnMultipleGUIMutationsBlockedExceptRelease(t *testing.T) {
	turn := 0
	var secondToolMsg string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		turn++
		var body struct {
			Messages []Message `json:"messages"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		if turn == 2 {
			for _, m := range body.Messages {
				if m.ToolCallID == "c2" {
					secondToolMsg = m.Content
				}
			}
		}
		w.Header().Set("Content-Type", "application/json")
		if turn == 1 {
			_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"tool_calls","message":{"role":"assistant","content":"","tool_calls":[
				{"id":"c1","type":"function","function":{"name":"tap","arguments":"{\"node\":1}"}},
				{"id":"c2","type":"function","function":{"name":"tap","arguments":"{\"node\":2}"}},
				{"id":"c3","type":"function","function":{"name":"release_gui","arguments":"{}"}}
			]}}]}`))
			return
		}
		_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"stop","message":{"role":"assistant","content":"ok"}}]}`))
	}))
	defer srv.Close()

	caller := &fakeMCPCaller{tools: sampleAllTools()}
	client, _ := NewClient(ClientConfig{BaseURL: srv.URL, APIKey: "k", Model: "m"})
	exec := NewExecutor(client, caller, Config{MaxTurns: 3})
	res, err := exec.Run(context.Background(), "multi gui")
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	recorded := caller.recordedCalls()
	if len(recorded) != 2 || recorded[0].name != "tap" || recorded[1].name != "release_gui" {
		t.Fatalf("recorded = %+v, want [tap release_gui]", recorded)
	}
	if !res.ReleasedGUI {
		t.Fatalf("expected release_gui to still succeed in same turn")
	}
	if !strings.Contains(secondToolMsg, "前序工具调用已更新屏幕画面") {
		t.Fatalf("expected stale-snapshot warning, got %q", secondToolMsg)
	}
	if len(res.Steps) < 2 || !res.Steps[1].IsError {
		t.Fatalf("expected blocked 2nd tap step to have IsError=true: %+v", res.Steps)
	}
}

func TestExecutor_LooksLikeControlTreeStrictAndIsErrorGated(t *testing.T) {
	if looksLikeControlTree("steps[0] failed: missing node\nsteps[1] skipped") {
		t.Fatalf("steps[0]/steps[1] error text must not match control tree")
	}
	if !looksLikeControlTree("header\n  [0] TextView Hello") {
		t.Fatalf("indented [0] line should match control tree")
	}
	if !looksLikeControlTree("[1]") {
		t.Fatalf("exact [1] line should match control tree")
	}
}

func TestExecutor_AppendUserTextAndEmptyLengthEmitsStep(t *testing.T) {
	msgs := []Message{{Role: RoleUser, Content: "first"}}
	appendUserText(&msgs, "second")
	if len(msgs) != 1 || msgs[0].Content != "first\n\nsecond" {
		t.Fatalf("expected merged user content, got %+v", msgs)
	}
	msgs = []Message{{Role: RoleUser, Parts: []ContentPart{{Type: "text", Text: "img"}}}}
	appendUserText(&msgs, "synth")
	if len(msgs) != 1 || len(msgs[0].Parts) != 2 || msgs[0].Parts[1].Text != "synth" {
		t.Fatalf("expected merged user parts, got %+v", msgs)
	}

	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		var body struct {
			Messages []Message `json:"messages"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		for i := 1; i < len(body.Messages); i++ {
			if body.Messages[i].Role == RoleUser && body.Messages[i-1].Role == RoleUser {
				t.Errorf("consecutive role:user messages at %d and %d", i-1, i)
			}
		}
		w.Header().Set("Content-Type", "application/json")
		if calls == 1 {
			_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"length","message":{"role":"assistant","content":""}}]}`))
			return
		}
		_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"stop","message":{"role":"assistant","content":"ok"}}]}`))
	}))
	defer srv.Close()

	caller := &fakeMCPCaller{tools: sampleAllTools()}
	client, _ := NewClient(ClientConfig{BaseURL: srv.URL, APIKey: "k", Model: "m"})
	exec := NewExecutor(client, caller, Config{MaxTurns: 3})
	res, err := exec.Run(context.Background(), "task")
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(res.Steps) != 2 {
		t.Fatalf("expected 2 emitted steps (including length recovery), got %d", len(res.Steps))
	}
}

func TestExecutor_SynthesisTurnTracksStepAndHandlesError(t *testing.T) {
	turn := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		turn++
		if turn == 1 {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"tool_calls","message":{"role":"assistant","content":"","tool_calls":[
				{"id":"c1","type":"function","function":{"name":"release_gui","arguments":"{}"}}
			]}}]}`))
			return
		}
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte("bad request"))
	}))
	defer srv.Close()

	caller := &fakeMCPCaller{tools: sampleAllTools()}
	client, _ := NewClient(ClientConfig{BaseURL: srv.URL, APIKey: "k", Model: "m", MaxRetries: -1})
	exec := NewExecutor(client, caller, Config{MaxTurns: 1})
	res, err := exec.Run(context.Background(), "task")
	if err == nil {
		t.Fatalf("expected synthesis error when no fallback reply exists")
	}
	if res.Turns != 2 {
		t.Fatalf("Turns = %d, want 2", res.Turns)
	}
	if len(res.Steps) != 2 || !res.Steps[1].IsError || res.Steps[1].Turn != 2 {
		t.Fatalf("expected error StepEvent for synthesis turn, got %+v", res.Steps)
	}
}

func TestExecutor_DeferStopsActiveScreenRecordBeforeRelease(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	turn := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		turn++
		w.Header().Set("Content-Type", "application/json")
		if turn == 1 {
			_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"tool_calls","message":{"role":"assistant","content":"","tool_calls":[
				{"id":"c1","type":"function","function":{"name":"screen_record","arguments":"{\"action\":\"start\"}"}}
			]}}]}`))
			return
		}
		cancel()
		_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"stop","message":{"role":"assistant","content":"never"}}]}`))
	}))
	defer srv.Close()

	caller := &fakeMCPCaller{tools: sampleAllTools()}
	client, _ := NewClient(ClientConfig{BaseURL: srv.URL, APIKey: "k", Model: "m"})
	exec := NewExecutor(client, caller, Config{MaxTurns: 4, AllowAllTools: true})
	res, err := exec.Run(ctx, "record")
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
	recorded := caller.recordedCalls()
	if len(recorded) != 3 {
		t.Fatalf("recorded = %+v, want [screen_record(start), screen_record(stop), release_gui]", recorded)
	}
	if recorded[1].name != "screen_record" || recorded[1].args["action"] != "stop" {
		t.Fatalf("expected screen_record stop before release_gui, got %+v", recorded[1])
	}
	if recorded[2].name != "release_gui" || !res.ReleasedGUI {
		t.Fatalf("expected release_gui after stop, got %+v released=%v", recorded[2], res.ReleasedGUI)
	}
}

func TestParseToolArgs_PreservesInt64AndRejectsTrailingData(t *testing.T) {
	args, err := parseToolArgs(`{"id":9007199254740993}`)
	if err != nil {
		t.Fatalf("parseToolArgs: %v", err)
	}
	num, ok := args["id"].(json.Number)
	if !ok || num.String() != "9007199254740993" {
		t.Fatalf("expected json.Number(9007199254740993), got %T %v", args["id"], args["id"])
	}
	if _, err := parseToolArgs(`{"a":1}{"b":2}`); err == nil {
		t.Fatalf("expected trailing JSON data to fail")
	}
}

func TestComputeToolTimeoutAndAsIntAndDeepCopy(t *testing.T) {
	if v, ok := asInt(json.Number("1056")); !ok || v != 1056 {
		t.Fatalf("asInt json.Number = (%d, %v), want (1056, true)", v, ok)
	}
	if v, ok := asInt(int32(42)); !ok || v != 42 {
		t.Fatalf("asInt int32 = (%d, %v), want (42, true)", v, ok)
	}
	if _, ok := asInt(1e20); ok {
		t.Fatalf("asInt(1e20) should be rejected")
	}
	if _, ok := asInt(json.Number("1e20")); ok {
		t.Fatalf("asInt(json.Number(1e20)) should be rejected")
	}
	// Overflow-safe wait clamping
	if got := ComputeToolTimeout("wait", map[string]any{"duration_ms": float64(1e20)}, 30*time.Second, 90*time.Second); got != 90*time.Second {
		t.Fatalf("wait(1e20) = %v, want 90s", got)
	}
	if got := ComputeToolTimeout("wait", map[string]any{"duration_ms": json.Number("9223372036854775807")}, 30*time.Second, 90*time.Second); got != 90*time.Second {
		t.Fatalf("wait(maxInt64) = %v, want 90s", got)
	}
	if got := ComputeToolTimeout("wait", map[string]any{"duration_ms": 50000}, 5*time.Second, 8*time.Second); got != 5*time.Second {
		t.Fatalf("wait with maxTimeout<=10s = %v, want baseTimeout 5s", got)
	}
	// run_steps full budget: open_app(2000)+inter(350) + swipe(dur=400,hold=500,land=300)+inter(350) + long_press(1200)+inter(100) + wait(1000) + settle(550) + base(10000) = 16750ms
	got := ComputeToolTimeout("run_steps", map[string]any{
		"step_delay_ms": 100,
		"steps": []any{
			map[string]any{"op": "open_app"},
			map[string]any{"op": "swipe", "duration_ms": 400, "hold_ms": 500},
			map[string]any{"op": "long_press", "duration_ms": 1200},
			map[string]any{"op": "wait", "duration_ms": 1000},
		},
	}, 10*time.Second, 90*time.Second)
	// wait: inter after open_app uses stepDelayMs(100) not 350!
	// 2000 + 100 + (400+500+300) + 350 + 1200 + 100 + 1000 + 550 + 10000 = 16500ms
	if got != 16500*time.Millisecond {
		t.Fatalf("run_steps budget = %v, want 16.5s", got)
	}

	// deepCopyValue isolates arbitrary map/slice types.
	orig := map[string]any{
		"labels": map[string]string{"a": "1"},
		"nums":   []int{1, 2, 3},
	}
	cp := deepCopyValue(orig).(map[string]any)
	cp["labels"].(map[string]string)["a"] = "changed"
	cp["nums"].([]int)[0] = 99
	if orig["labels"].(map[string]string)["a"] != "1" || orig["nums"].([]int)[0] != 1 {
		t.Fatalf("deepCopyValue leaked shared mutable reference: orig=%+v cp=%+v", orig, cp)
	}

	// Message.UnmarshalJSON null idempotence & atomic write.
	msg := Message{Role: RoleAssistant, Content: "keep"}
	if err := json.Unmarshal([]byte("null"), &msg); err != nil {
		t.Fatalf("Unmarshal null: %v", err)
	}
	if msg.Role != RoleAssistant || msg.Content != "keep" {
		t.Fatalf("null Unmarshal mutated Message: %+v", msg)
	}
	if err := json.Unmarshal([]byte(`{"role":"user","content":123}`), &msg); err == nil {
		t.Fatalf("expected error on numeric content")
	}
	if msg.Role != RoleAssistant || msg.Content != "keep" {
		t.Fatalf("failed Unmarshal partially overwrote Message: %+v", msg)
	}
}
