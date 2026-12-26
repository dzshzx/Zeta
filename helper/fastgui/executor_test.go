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
	"sync/atomic"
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
		if strings.Contains(p, "务必先调用 release_gui") {
			t.Fatalf("DefaultSystemPrompt(%q) must no longer require calling release_gui", mode)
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

	// Default lean GUI filter: 12 tools (release_gui hidden by default for auto-release).
	lean := FilterTools(all, false, nil)
	if len(lean) != 12 {
		t.Fatalf("lean tool count = %d, want 12", len(lean))
	}
	for _, td := range lean {
		if td.Name == "shell" || td.Name == "screen_record" || td.Name == "release_gui" {
			t.Fatalf("default lean filter must exclude %s", td.Name)
		}
	}

	// Custom AllowTools hides release_gui by default, and retains it only when IncludeReleaseGUI=true.
	customDefault := FilterTools(all, false, []string{"open_app", "tap", "shell"})
	for _, td := range customDefault {
		if td.Name == "release_gui" {
			t.Fatalf("custom AllowTools must hide release_gui by default")
		}
	}
	customWithRelease := FilterToolsWithOptions(all, FilterOptions{AllowTools: []string{"open_app", "tap", "shell"}, IncludeReleaseGUI: true})
	hasRelease := false
	for _, td := range customWithRelease {
		if td.Name == "release_gui" {
			hasRelease = true
		}
	}
	if !hasRelease {
		t.Fatalf("custom AllowTools with IncludeReleaseGUI=true must retain release_gui")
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
			// On last turn (MaxTurns=2), call screen -> executor MUST release_gui automatically and run 1 extra tool_choice="none" synthesis turn!
			_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"tool_calls","message":{"role":"assistant","content":"","tool_calls":[
				{"id":"call_3","type":"function","function":{"name":"screen","arguments":"{}"}}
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
	if len(recorded) != 3 || recorded[0].name != "screen" || recorded[1].name != "screen" || recorded[2].name != "release_gui" {
		t.Fatalf("recorded MCP calls = %+v, want [screen screen release_gui]", recorded)
	}
	if recorded[0].args["observe_mode"] != "fast_vision" || recorded[0].args["image_max_edge"] != 1056 {
		t.Fatalf("unexpected screen args: %+v", recorded[0].args)
	}
	if recorded[2].args["close_background"] != false {
		t.Fatalf("unexpected auto release_gui args: %+v", recorded[2].args)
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
	// Budget remaining == 1 reminder should be present before turn 2 (guiding final reply, no release_gui)!
	foundWrapup := false
	for _, p := range m2[5].Parts {
		if strings.Contains(p.Text, "最后 1 轮") && !strings.Contains(p.Text, "release_gui") {
			foundWrapup = true
		}
	}
	if !foundWrapup {
		t.Fatalf("expected remaining==1 wrap-up reminder without release_gui before turn 2: %+v", m2[5].Parts)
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
	if err != nil {
		t.Fatalf("expected graceful degradation (err == nil) when synthesis fails with ctx alive, got %v", err)
	}
	if res.Status != StatusMaxTurns {
		t.Fatalf("Status = %q, want %q", res.Status, StatusMaxTurns)
	}
	if len(res.Warnings) == 0 {
		t.Fatalf("expected redacted synthesis failure warning in res.Warnings")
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

func TestExecutor_TurnFromContextAndInternalCleanupFlag(t *testing.T) {
	if TurnFromContext(context.Background()) != 0 {
		t.Fatalf("empty context must return turn 0")
	}
	if IsInternalCleanup(context.Background()) {
		t.Fatalf("empty context must return IsInternalCleanup=false")
	}

	turn := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		turn++
		w.Header().Set("Content-Type", "application/json")
		switch turn {
		case 1:
			_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"tool_calls","message":{"role":"assistant","content":"","tool_calls":[
				{"id":"c1","type":"function","function":{"name":"open_app","arguments":"{\"app\":\"Settings\"}"}}
			]}}]}`))
		case 2:
			_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"tool_calls","message":{"role":"assistant","content":"","tool_calls":[
				{"id":"c2","type":"function","function":{"name":"screen","arguments":"{}"}}
			]}}]}`))
		default:
			_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"stop","message":{"role":"assistant","content":"all done"}}]}`))
		}
	}))
	defer srv.Close()

	type callMeta struct {
		name      string
		turn      int
		isCleanup bool
	}
	var metas []callMeta
	caller := &fakeMCPCaller{
		tools: sampleAllTools(),
		handler: func(ctx context.Context, name string, args map[string]any) (ToolResult, error) {
			metas = append(metas, callMeta{
				name:      name,
				turn:      TurnFromContext(ctx),
				isCleanup: IsInternalCleanup(ctx),
			})
			return ToolResult{Blocks: []ContentBlock{{Type: "text", Text: "[0] Page"}}}, nil
		},
	}

	client, _ := NewClient(ClientConfig{BaseURL: srv.URL, APIKey: "k", Model: "m"})
	exec := NewExecutor(client, caller, Config{MaxTurns: 5})
	res, err := exec.Run(context.Background(), "go")
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.Status != StatusCompleted || res.LastObservation != "" {
		t.Fatalf("expected StatusCompleted with empty LastObservation, got %+v", res)
	}
	if len(metas) != 3 {
		t.Fatalf("metas = %+v, want 3 calls (open_app, screen, defer release_gui)", metas)
	}
	if metas[0] != (callMeta{name: "open_app", turn: 1, isCleanup: false}) {
		t.Fatalf("meta[0] = %+v", metas[0])
	}
	if metas[1] != (callMeta{name: "screen", turn: 2, isCleanup: false}) {
		t.Fatalf("meta[1] = %+v", metas[1])
	}
	if metas[2] != (callMeta{name: "release_gui", turn: 0, isCleanup: true}) {
		t.Fatalf("meta[2] = %+v, want internal cleanup release_gui", metas[2])
	}
}

func TestExecutor_DefaultKeepReasoningFollowsReasoningEffort(t *testing.T) {
	runWithEffort := func(effort string, override *bool) string {
		t.Helper()
		turn := 0
		var seenReasoningOnTurn2 string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			turn++
			var body struct {
				Messages []Message `json:"messages"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			if turn == 2 {
				for _, m := range body.Messages {
					if m.Role == RoleAssistant {
						seenReasoningOnTurn2 = m.ReasoningContent
					}
				}
			}
			w.Header().Set("Content-Type", "application/json")
			if turn == 1 {
				_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"tool_calls","message":{"role":"assistant","content":"","reasoning_content":"remembered-cot","tool_calls":[
					{"id":"c1","type":"function","function":{"name":"find_apps","arguments":"{}"}}
				]}}]}`))
				return
			}
			_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"stop","message":{"role":"assistant","content":"ok"}}]}`))
		}))
		defer srv.Close()

		client, err := NewClient(ClientConfig{
			BaseURL:         srv.URL,
			Model:           "m",
			ReasoningEffort: effort,
		})
		if err != nil {
			t.Fatalf("NewClient: %v", err)
		}
		exec := NewExecutor(client, &fakeMCPCaller{tools: sampleAllTools()}, Config{
			MaxTurns:      3,
			KeepReasoning: override,
		})
		if _, err := exec.Run(context.Background(), "task"); err != nil {
			t.Fatalf("Run: %v", err)
		}
		return seenReasoningOnTurn2
	}

	if got := runWithEffort("low", nil); got != "remembered-cot" {
		t.Fatalf("effort=low default KeepReasoning must retain reasoning_content, got %q", got)
	}
	if got := runWithEffort("", nil); got != "remembered-cot" {
		t.Fatalf("effort=\"\" default KeepReasoning must retain reasoning_content, got %q", got)
	}
	if got := runWithEffort("none", nil); got != "" {
		t.Fatalf("effort=none default KeepReasoning must NOT retain reasoning_content, got %q", got)
	}
	off := false
	if got := runWithEffort("low", &off); got != "" {
		t.Fatalf("explicit KeepReasoning=false must override effort=low, got %q", got)
	}
	on := true
	if got := runWithEffort("none", &on); got != "remembered-cot" {
		t.Fatalf("explicit KeepReasoning=true must override effort=none, got %q", got)
	}
}

func TestExecutor_FinalTurnLengthEmptyBreaksToMaxTurnsSynthesisAndReleasesFirst(t *testing.T) {
	var events []string
	var mu sync.Mutex
	record := func(ev string) {
		mu.Lock()
		events = append(events, ev)
		mu.Unlock()
	}

	turn := 0
	var synthSawTools int
	var synthToolChoice any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Tools      []any `json:"tools"`
			ToolChoice any   `json:"tool_choice"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		turn++
		w.Header().Set("Content-Type", "application/json")
		switch turn {
		case 1:
			record("model_turn_1")
			_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"tool_calls","message":{"role":"assistant","content":"已查到价格 99","tool_calls":[
				{"id":"c1","type":"function","function":{"name":"screen","arguments":"{}"}}
			]}}]}`))
		case 2:
			record("model_turn_2_length_empty")
			// Final turn (MaxTurns=2) truncated to empty -> MUST break to synthesis, NEVER return empty completed!
			_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"length","message":{"role":"assistant","content":"","reasoning_content":"cut off"}}]}`))
		case 3:
			record("model_synthesis")
			synthSawTools = len(body.Tools)
			synthToolChoice = body.ToolChoice
			_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"stop","message":{"role":"assistant","content":"最终汇报：价格 99 元"}}]}`))
		default:
			http.Error(w, "unexpected turn", http.StatusInternalServerError)
		}
	}))
	defer srv.Close()

	caller := &fakeMCPCaller{
		tools: sampleAllTools(),
		handler: func(ctx context.Context, name string, args map[string]any) (ToolResult, error) {
			record("tool_" + name)
			if name == "screen" {
				return ToolResult{Blocks: []ContentBlock{{Type: "text", Text: "[0] TextView 价格 99 元"}}}, nil
			}
			return ToolResult{Blocks: []ContentBlock{{Type: "text", Text: "released"}}}, nil
		},
	}

	client, _ := NewClient(ClientConfig{BaseURL: srv.URL, Model: "m"})
	exec := NewExecutor(client, caller, Config{MaxTurns: 2, EndpointName: "ep-main"})
	res, err := exec.Run(context.Background(), "check price")
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.Status != StatusMaxTurns || !res.HitMaxTurns {
		t.Fatalf("expected StatusMaxTurns + HitMaxTurns, got %+v", res)
	}
	if res.Reply != "最终汇报：价格 99 元" {
		t.Fatalf("Reply = %q, want synthesis reply", res.Reply)
	}
	if !res.ReleasedGUI {
		t.Fatalf("expected ReleasedGUI=true")
	}
	if res.LastObservation != "[0] TextView 价格 99 元" {
		t.Fatalf("LastObservation = %q", res.LastObservation)
	}
	if res.EndpointName != "ep-main" {
		t.Fatalf("EndpointName = %q, want ep-main", res.EndpointName)
	}
	if synthSawTools == 0 || synthToolChoice != "none" {
		t.Fatalf("synthesis must keep Tools (got %d) and set tool_choice=none (got %v) for KV cache", synthSawTools, synthToolChoice)
	}
	// Crucial invariant: release_gui MUST run BEFORE model_synthesis!
	gotOrder := strings.Join(events, " -> ")
	wantOrder := "model_turn_1 -> tool_screen -> model_turn_2_length_empty -> tool_release_gui -> model_synthesis"
	if gotOrder != wantOrder {
		t.Fatalf("event order = %q, want %q", gotOrder, wantOrder)
	}
}

func TestExecutor_MaxTurnsSynthesisEmptyDegradesGracefully(t *testing.T) {
	turn := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		turn++
		w.Header().Set("Content-Type", "application/json")
		if turn == 1 {
			_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"tool_calls","message":{"role":"assistant","content":"阶段记录：A=12","tool_calls":[
				{"id":"c1","type":"function","function":{"name":"screen","arguments":"{}"}}
			]}}]}`))
			return
		}
		// Synthesis returns empty content
		_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"stop","message":{"role":"assistant","content":"   "}}]}`))
	}))
	defer srv.Close()

	caller := &fakeMCPCaller{
		tools: sampleAllTools(),
		handler: func(ctx context.Context, name string, args map[string]any) (ToolResult, error) {
			if name == "screen" {
				return ToolResult{Blocks: []ContentBlock{{Type: "text", Text: "[0] TextView A=12"}}}, nil
			}
			return ToolResult{Blocks: []ContentBlock{{Type: "text", Text: "ok"}}}, nil
		},
	}

	client, _ := NewClient(ClientConfig{BaseURL: srv.URL, Model: "m"})
	exec := NewExecutor(client, caller, Config{MaxTurns: 1})
	res, err := exec.Run(context.Background(), "read A")
	if err != nil {
		t.Fatalf("expected err == nil on graceful degradation, got %v", err)
	}
	if res.Status != StatusMaxTurns {
		t.Fatalf("Status = %q, want max_turns", res.Status)
	}
	if res.Reply != "阶段记录：A=12" {
		t.Fatalf("Reply = %q, want preserved lastTurnContent", res.Reply)
	}
	if res.LastObservation != "[0] TextView A=12" {
		t.Fatalf("LastObservation = %q", res.LastObservation)
	}
	if len(res.Warnings) == 0 {
		t.Fatalf("expected warning on empty synthesis degradation")
	}
}

func TestExecutor_HardEarlyStop_ANRGraceAndReset(t *testing.T) {
	// Turn 1: ANR (streak=1)
	// Turn 2: no ANR (streak resets to 0!)
	// Turn 3: ANR (streak=1)
	// Turn 4: ANR (streak=2)
	// Turn 5: ANR (streak=3 -> triggers blocked! releases screen first, then runs BlockedSynthesisPrompt!)
	turn := 0
	var synthSawBlockedPrompt bool
	var events []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Messages   []Message `json:"messages"`
			ToolChoice any       `json:"tool_choice"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		turn++
		w.Header().Set("Content-Type", "application/json")
		if body.ToolChoice == "none" {
			events = append(events, "synthesis")
			last := body.Messages[len(body.Messages)-1]
			raw, _ := json.Marshal(last)
			synthSawBlockedPrompt = strings.Contains(string(raw), "持续异常")
			_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"stop","message":{"role":"assistant","content":"应用持续 ANR 已中止"}}]}`))
			return
		}
		events = append(events, "turn")
		_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"tool_calls","message":{"role":"assistant","content":"","tool_calls":[
			{"id":"c1","type":"function","function":{"name":"screen","arguments":"{}"}}
		]}}]}`))
	}))
	defer srv.Close()

	screenCall := 0
	caller := &fakeMCPCaller{
		tools: sampleAllTools(),
		handler: func(ctx context.Context, name string, args map[string]any) (ToolResult, error) {
			if name == "release_gui" {
				events = append(events, "release_gui")
				return ToolResult{Blocks: []ContentBlock{{Type: "text", Text: "released"}}}, nil
			}
			screenCall++
			if screenCall == 2 {
				return ToolResult{Blocks: []ContentBlock{{Type: "text", Text: "[0] TextView 正常页面"}}}, nil
			}
			return ToolResult{Blocks: []ContentBlock{{Type: "text", Text: "[0] TextView App 无响应\n[1] Button 等待 id=android:id/aerr_wait"}}}, nil
		},
	}

	client, _ := NewClient(ClientConfig{BaseURL: srv.URL, Model: "m"})
	exec := NewExecutor(client, caller, Config{MaxTurns: 10})
	res, err := exec.Run(context.Background(), "open app")
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.Status != StatusBlocked {
		t.Fatalf("Status = %q, want blocked", res.Status)
	}
	if res.HitMaxTurns {
		t.Fatalf("HitMaxTurns should be false for blocked early-stop")
	}
	// 5 tool turns + 1 synthesis turn = 6
	if res.Turns != 6 {
		t.Fatalf("Turns = %d, want 6 (5 turns with reset on turn 2 + 1 synthesis)", res.Turns)
	}
	if !synthSawBlockedPrompt {
		t.Fatalf("synthesis turn must receive BlockedSynthesisPrompt")
	}
	if res.Reply != "应用持续 ANR 已中止" || !res.ReleasedGUI {
		t.Fatalf("unexpected res: %+v", res)
	}
	if n := len(events); n < 2 || events[n-2] != "release_gui" || events[n-1] != "synthesis" {
		t.Fatalf("release_gui must precede synthesis, events=%v", events)
	}
}

func TestExecutor_HardEarlyStop_BlackScreenStallAndTreeChangedReset(t *testing.T) {
	blackRaw := encodeTestPNG(t, makeRectImage(400, 800, color.RGBA{0, 0, 0, 255}))
	blackB64 := base64.StdEncoding.EncodeToString(blackRaw)

	t.Run("2nd black frame alert + 2 consecutive stall turns triggers blocked", func(t *testing.T) {
		turn := 0
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var body struct {
				ToolChoice any `json:"tool_choice"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			turn++
			w.Header().Set("Content-Type", "application/json")
			if body.ToolChoice == "none" {
				_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"stop","message":{"role":"assistant","content":"页面防截屏且无有效控件树"}}]}`))
				return
			}
			_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"tool_calls","message":{"role":"assistant","content":"","tool_calls":[
				{"id":"c1","type":"function","function":{"name":"screen","arguments":"{\"observe_mode\":\"fast_vision\"}"}}
			]}}]}`))
		}))
		defer srv.Close()

		caller := &fakeMCPCaller{
			tools: sampleAllTools(),
			handler: func(ctx context.Context, name string, args map[string]any) (ToolResult, error) {
				if name == "release_gui" {
					return ToolResult{Blocks: []ContentBlock{{Type: "text", Text: "released"}}}, nil
				}
				return ToolResult{Blocks: []ContentBlock{
					{Type: "text", Text: "main image_size=400x800"},
					{Type: "image", MimeType: "image/png", Data: blackB64},
				}}, nil
			},
		}

		client, _ := NewClient(ClientConfig{BaseURL: srv.URL, Model: "m"})
		exec := NewExecutor(client, caller, Config{MaxTurns: 10})
		res, err := exec.Run(context.Background(), "read protected page")
		if err != nil {
			t.Fatalf("Run: %v", err)
		}
		if res.Status != StatusBlocked {
			t.Fatalf("Status = %q, want blocked", res.Status)
		}
		// Turn 1: black #1; Turn 2: black #2 (alert); Turn 3: stall #1; Turn 4: stall #2 -> blocked -> Turn 5: synthesis!
		if res.Turns != 5 {
			t.Fatalf("Turns = %d, want 5 (4 turns + 1 synthesis)", res.Turns)
		}
	})

	t.Run("valid changing tree even alongside black screenshot resets stall countdown", func(t *testing.T) {
		turn := 0
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			turn++
			w.Header().Set("Content-Type", "application/json")
			if turn <= 5 {
				_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"tool_calls","message":{"role":"assistant","content":"","tool_calls":[
					{"id":"c1","type":"function","function":{"name":"tap","arguments":"{\"node\":0}"}}
				]}}]}`))
				return
			}
			_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"stop","message":{"role":"assistant","content":"通过控件树完成"}}]}`))
		}))
		defer srv.Close()

		callN := 0
		caller := &fakeMCPCaller{
			tools: sampleAllTools(),
			handler: func(ctx context.Context, name string, args map[string]any) (ToolResult, error) {
				if name == "release_gui" {
					return ToolResult{Blocks: []ContentBlock{{Type: "text", Text: "ok"}}}, nil
				}
				callN++
				if callN <= 3 {
					// Turns 1..3: black frames without tree (Turn 2 fires GuardBlackScreen, Turn 3 stall=1)
					return ToolResult{Blocks: []ContentBlock{
						{Type: "text", Text: "main image_size=400x800"},
						{Type: "image", MimeType: "image/png", Data: blackB64},
					}}, nil
				}
				// Turns 4..5: STILL black screenshot, BUT valid changing control tree -> MUST reset stall and NOT block!
				return ToolResult{Blocks: []ContentBlock{
					{Type: "text", Text: "[0] TextView Step " + string(rune('A'+callN))},
					{Type: "image", MimeType: "image/png", Data: blackB64},
				}}, nil
			},
		}

		client, _ := NewClient(ClientConfig{BaseURL: srv.URL, Model: "m"})
		exec := NewExecutor(client, caller, Config{MaxTurns: 8})
		res, err := exec.Run(context.Background(), "use tree")
		if err != nil {
			t.Fatalf("Run: %v", err)
		}
		if res.Status != StatusCompleted || res.Reply != "通过控件树完成" {
			t.Fatalf("valid changing tree must reset black-screen block, got %+v", res)
		}
	})

	t.Run("soft anomalies never trigger blocked early-stop", func(t *testing.T) {
		turn := 0
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var body struct {
				ToolChoice any `json:"tool_choice"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			turn++
			w.Header().Set("Content-Type", "application/json")
			if body.ToolChoice == "none" {
				_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"stop","message":{"role":"assistant","content":"hit max turns"}}]}`))
				return
			}
			_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"tool_calls","message":{"role":"assistant","content":"","tool_calls":[
				{"id":"c1","type":"function","function":{"name":"wait","arguments":"{\"duration_ms\":10}"}}
			]}}]}`))
		}))
		defer srv.Close()

		caller := &fakeMCPCaller{tools: sampleAllTools()}
		client, _ := NewClient(ClientConfig{BaseURL: srv.URL, Model: "m"})
		exec := NewExecutor(client, caller, Config{MaxTurns: 4})
		res, err := exec.Run(context.Background(), "wait loop")
		if err != nil {
			t.Fatalf("Run: %v", err)
		}
		if res.Status != StatusMaxTurns {
			t.Fatalf("3 guard-alert turns (<4) must hit max_turns, NOT blocked, got %+v", res)
		}
		if len(res.GuardTriggers) == 0 {
			t.Fatalf("expected soft GuardWaitLoop alert recorded")
		}
	})
}

func TestExecutor_ShowToUserEarlyStopAndDisplayMainPrompt(t *testing.T) {
	if !strings.Contains(DefaultSystemPrompt(DisplayMain), "request_user_action") {
		t.Fatalf("DisplayMain system prompt must guide calling request_user_action")
	}

	var modelCalls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		modelCalls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"tool_calls","message":{"role":"assistant","content":"需要用户完成短信验证","tool_calls":[
			{"id":"c1","type":"function","function":{"name":"show_to_user","arguments":"{\"reason\":\"请输入验证码\"}"}},
			{"id":"c2","type":"function","function":{"name":"tap","arguments":"{\"node\":1}"}}
		]}}]}`))
	}))
	defer srv.Close()

	caller := &fakeMCPCaller{
		tools: sampleAllTools(),
		handler: func(ctx context.Context, name string, args map[string]any) (ToolResult, error) {
			if name == "tap" {
				t.Errorf("remaining tool calls after show_to_user MUST be truncated")
			}
			if name == "show_to_user" {
				return ToolResult{Blocks: []ContentBlock{{Type: "text", Text: "已将应用切到主屏"}}}, nil
			}
			return ToolResult{Blocks: []ContentBlock{{Type: "text", Text: "released"}}}, nil
		},
	}

	client, _ := NewClient(ClientConfig{BaseURL: srv.URL, Model: "m"})
	exec := NewExecutor(client, caller, Config{MaxTurns: 5, SkipReleaseOnSuccess: true})
	res, err := exec.Run(context.Background(), "login")
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.Status != StatusNeedsUser {
		t.Fatalf("Status = %q, want needs_user", res.Status)
	}
	if modelCalls.Load() != 1 {
		t.Fatalf("show_to_user MUST NOT run a synthesis turn, modelCalls=%d", modelCalls.Load())
	}
	if !res.ReleasedGUI {
		t.Fatalf("show_to_user must still release_gui(close_background: false) even with SkipReleaseOnSuccess")
	}
	if !strings.Contains(res.Reply, "请输入验证码") {
		t.Fatalf("deterministic Reply missing reason: %q", res.Reply)
	}
	if res.LastObservation == "" {
		t.Fatalf("non-completed status must populate LastObservation")
	}
	calls := caller.recordedCalls()
	if len(calls) != 2 || calls[0].name != "show_to_user" || calls[1].name != "release_gui" {
		t.Fatalf("recorded calls = %+v, want [show_to_user release_gui]", calls)
	}
	if calls[1].args["close_background"] != false {
		t.Fatalf("release_gui args = %+v, want close_background=false", calls[1].args)
	}
}

func TestExecutor_SkipReleaseOnSuccessClosedLoop(t *testing.T) {
	p := DefaultSystemPromptFor(DisplayAuto, true)
	if !strings.Contains(p, "严禁在 run_steps 内夹带 release_gui") {
		t.Fatalf("SkipReleaseOnSuccess prompt item 7 must forbid release_gui: %q", p)
	}
	if strings.Contains(BudgetWrapUpNoteFor(1, DefaultMaxTurns), "立刻调用 release_gui") {
		t.Fatalf("wrap-up note must not ask to call release_gui: %q", BudgetWrapUpNoteFor(1, DefaultMaxTurns))
	}

	t.Run("blocks direct and run_steps release_gui and skips release on completed", func(t *testing.T) {
		turn := 0
		var sawReleaseInTools bool
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var body struct {
				Tools []OpenAITool `json:"tools"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			for _, td := range body.Tools {
				if td.Function.Name == "release_gui" {
					sawReleaseInTools = true
				}
			}
			turn++
			w.Header().Set("Content-Type", "application/json")
			switch turn {
			case 1:
				_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"tool_calls","message":{"role":"assistant","content":"","tool_calls":[
					{"id":"c1","type":"function","function":{"name":"open_app","arguments":"{\"app\":\"Settings\"}"}}
				]}}]}`))
			case 2:
				// Attempt direct release_gui AND run_steps smuggling release_gui via action alias!
				_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"tool_calls","message":{"role":"assistant","content":"","tool_calls":[
					{"id":"c2","type":"function","function":{"name":"release_gui","arguments":"{}"}},
					{"id":"c3","type":"function","function":{"name":"run_steps","arguments":"{\"steps\":[{\"op\":\"tap\",\"node\":1},{\"action\":\" RELEASE_GUI \"}]}"}}
				]}}]}`))
			default:
				_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"stop","message":{"role":"assistant","content":"已留在设置页"}}]}`))
			}
		}))
		defer srv.Close()

		caller := &fakeMCPCaller{
			tools: sampleAllTools(),
			handler: func(ctx context.Context, name string, args map[string]any) (ToolResult, error) {
				if name == "release_gui" || name == "run_steps" {
					t.Errorf("tool %q must be blocked when SkipReleaseOnSuccess=true", name)
				}
				return ToolResult{Blocks: []ContentBlock{{Type: "text", Text: "[0] Settings"}}}, nil
			},
		}

		client, _ := NewClient(ClientConfig{BaseURL: srv.URL, Model: "m"})
		exec := NewExecutor(client, caller, Config{MaxTurns: 5, SkipReleaseOnSuccess: true})
		res, err := exec.Run(context.Background(), "open settings and keep open")
		if err != nil {
			t.Fatalf("Run: %v", err)
		}
		if sawReleaseInTools {
			t.Fatalf("release_gui must be excluded from model tool schema when SkipReleaseOnSuccess=true")
		}
		if res.Status != StatusCompleted || res.ReleasedGUI {
			t.Fatalf("expected StatusCompleted and ReleasedGUI=false, got %+v", res)
		}
		if res.ToolErrors != 2 {
			t.Fatalf("expected 2 blocked tool calls (direct release_gui + run_steps release_gui), got %d", res.ToolErrors)
		}
	})

	t.Run("abnormal exit still invokes trusted internal cleanup release_gui", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"tool_calls","message":{"role":"assistant","content":"","tool_calls":[
				{"id":"c1","type":"function","function":{"name":"open_app","arguments":"{\"app\":\"Settings\"}"}}
			]}}]}`))
		}))
		defer srv.Close()

		var cleanupCalled, cleanupFlag bool
		caller := &fakeMCPCaller{
			tools: sampleAllTools(),
			handler: func(callCtx context.Context, name string, args map[string]any) (ToolResult, error) {
				if name == "open_app" {
					cancel()
					return ToolResult{}, context.Canceled
				}
				if name == "release_gui" {
					cleanupCalled = true
					cleanupFlag = IsInternalCleanup(callCtx)
					return ToolResult{Blocks: []ContentBlock{{Type: "text", Text: "ok"}}}, nil
				}
				return ToolResult{}, nil
			},
		}

		client, _ := NewClient(ClientConfig{BaseURL: srv.URL, Model: "m"})
		exec := NewExecutor(client, caller, Config{MaxTurns: 5, SkipReleaseOnSuccess: true})
		res, err := exec.Run(ctx, "cancel mid-flight")
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("expected context.Canceled, got %v", err)
		}
		if !cleanupCalled || !cleanupFlag || !res.ReleasedGUI || res.Status != StatusCancelled {
			t.Fatalf("expected trusted internal cleanup on abnormal exit, called=%v flag=%v res=%+v", cleanupCalled, cleanupFlag, res)
		}
	})
}

func TestFilterTools_ExtraToolsUnionAndHardExcludesRunGUITask(t *testing.T) {
	all := append(sampleAllTools(), ToolDef{Name: "run_gui_task", Description: "recursive"})

	// ExtraTools unions with DefaultGUITools (12 + shell + clock = 14, release_gui hidden by default) and hard-excludes run_gui_task.
	withExtra := FilterToolsWithOptions(all, FilterOptions{
		ExtraTools: []string{"shell", "clock", "run_gui_task"},
	})
	if len(withExtra) != 14 {
		t.Fatalf("withExtra len = %d, want 14", len(withExtra))
	}
	names := make(map[string]bool, len(withExtra))
	for _, td := range withExtra {
		names[td.Name] = true
	}
	if !names["shell"] || !names["clock"] || !names["screen"] {
		t.Fatalf("missing expected tools in union: %+v", names)
	}
	if names["release_gui"] {
		t.Fatalf("release_gui MUST be hidden by default")
	}
	if names["run_gui_task"] {
		t.Fatalf("run_gui_task MUST be hard-excluded")
	}

	// Even AllowAll=true and explicit AllowTools=["run_gui_task"] MUST exclude run_gui_task!
	for _, list := range [][]ToolDef{
		FilterTools(all, true, nil),
		FilterTools(all, false, []string{"run_gui_task", "screen"}),
		FilterToolsWithOptions(all, FilterOptions{AllowAll: true, SkipReleaseOnSuccess: true}),
	} {
		for _, td := range list {
			if td.Name == "run_gui_task" {
				t.Fatalf("run_gui_task leaked through FilterTools")
			}
		}
	}

	// Runtime allowedTools ALSO blocks run_gui_task even if model hallucinates it with AllowAllTools=true.
	turn := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		turn++
		w.Header().Set("Content-Type", "application/json")
		if turn == 1 {
			_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"tool_calls","message":{"role":"assistant","content":"","tool_calls":[
				{"id":"c1","type":"function","function":{"name":"run_gui_task","arguments":"{\"task\":\"recurse\"}"}}
			]}}]}`))
			return
		}
		_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"stop","message":{"role":"assistant","content":"no recursion"}}]}`))
	}))
	defer srv.Close()

	caller := &fakeMCPCaller{
		tools: all,
		handler: func(ctx context.Context, name string, args map[string]any) (ToolResult, error) {
			if name == "run_gui_task" {
				t.Errorf("run_gui_task MUST NEVER execute via MCPCaller.CallTool")
			}
			return ToolResult{Blocks: []ContentBlock{{Type: "text", Text: "ok"}}}, nil
		},
	}
	client, _ := NewClient(ClientConfig{BaseURL: srv.URL, Model: "m"})
	exec := NewExecutor(client, caller, Config{MaxTurns: 3, AllowAllTools: true})
	res, err := exec.Run(context.Background(), "try recurse")
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.ToolErrors != 1 || res.Status != StatusCompleted {
		t.Fatalf("expected 1 blocked run_gui_task error and completed status, got %+v", res)
	}
}

func TestExecutor_StructuredErrorAndLastObservationTruncation(t *testing.T) {
	longObs := strings.Repeat("界面观测数据", 400) // 2400 runes -> must truncate to 1500 runes
	turn := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		turn++
		if turn == 1 {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"tool_calls","message":{"role":"assistant","content":"","tool_calls":[
				{"id":"c1","type":"function","function":{"name":"screen","arguments":"{}"}}
			]}}]}`))
			return
		}
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":{"code":"invalid_api_key","message":"bad key sk-secret-abcdef1234567890"}}`))
	}))
	defer srv.Close()

	caller := &fakeMCPCaller{
		tools: sampleAllTools(),
		handler: func(ctx context.Context, name string, args map[string]any) (ToolResult, error) {
			if name == "screen" {
				return ToolResult{Blocks: []ContentBlock{{Type: "text", Text: longObs}}}, nil
			}
			return ToolResult{Blocks: []ContentBlock{{Type: "text", Text: "ok"}}}, nil
		},
	}

	client, _ := NewClient(ClientConfig{
		BaseURL:      srv.URL,
		APIKey:       "sk-secret-abcdef1234567890",
		Model:        "m",
		MaxRetries:   -1,
		RetryBackoff: time.Millisecond,
	})
	exec := NewExecutor(client, caller, Config{
		MaxTurns:     5,
		EndpointName: "端点A",
		StandbyCount: 1,
	})
	res, err := exec.Run(context.Background(), "fail on turn 2")
	if err == nil {
		t.Fatalf("expected error on 401")
	}
	if res.Status != StatusError {
		t.Fatalf("Status = %q, want error", res.Status)
	}
	if res.Error == "" || res.Error != err.Error() {
		t.Fatalf("res.Error (%q) must match returned redacted error (%q)", res.Error, err.Error())
	}
	if strings.Contains(res.Error, "sk-secret-abcdef1234567890") {
		t.Fatalf("secret leaked in res.Error: %q", res.Error)
	}
	if !strings.Contains(res.Error, "端点A") || !strings.Contains(res.Error, "主机设置 → 手机快速操作") || !strings.Contains(res.Error, "切换") {
		t.Fatalf("expected manual switch guidance in res.Error: %q", res.Error)
	}
	if !res.ReleasedGUI {
		t.Fatalf("defer release_gui must run on error")
	}
	if gotRunes := len([]rune(res.LastObservation)); gotRunes != 1500 {
		t.Fatalf("LastObservation rune length = %d, want 1500", gotRunes)
	}
}

func TestExecutor_BlackScreenResetsOnNonBlackAndOpenApp_NotOnFailedOpenAppOrErrorTree(t *testing.T) {
	blackRaw := encodeTestPNG(t, makeRectImage(400, 800, color.RGBA{0, 0, 0, 255}))
	blackB64 := base64.StdEncoding.EncodeToString(blackRaw)
	normalImg := makeRectImage(400, 800, color.RGBA{30, 30, 35, 255})
	for y := 200; y < 500; y++ {
		for x := 60; x < 340; x++ {
			normalImg.SetRGBA(x, y, color.RGBA{230, 235, 240, 255})
		}
	}
	normalB64 := base64.StdEncoding.EncodeToString(encodeTestPNG(t, normalImg))

	t.Run("successful open_app resets black screen stall countdown", func(t *testing.T) {
		turn := 0
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			turn++
			w.Header().Set("Content-Type", "application/json")
			switch turn {
			case 1, 2, 3:
				_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"tool_calls","message":{"role":"assistant","content":"","tool_calls":[
					{"id":"c1","type":"function","function":{"name":"screen","arguments":"{\"observe_mode\":\"fast_vision\"}"}}
				]}}]}`))
			case 4:
				_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"tool_calls","message":{"role":"assistant","content":"","tool_calls":[
					{"id":"c1","type":"function","function":{"name":"open_app","arguments":"{\"app\":\"FallbackApp\"}"}}
				]}}]}`))
			default:
				_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"stop","message":{"role":"assistant","content":"switched app ok"}}]}`))
			}
		}))
		defer srv.Close()

		caller := &fakeMCPCaller{
			tools: sampleAllTools(),
			handler: func(ctx context.Context, name string, args map[string]any) (ToolResult, error) {
				if name == "screen" {
					return ToolResult{Blocks: []ContentBlock{
						{Type: "text", Text: "main"},
						{Type: "image", MimeType: "image/png", Data: blackB64},
					}}, nil
				}
				return ToolResult{Blocks: []ContentBlock{{Type: "text", Text: "opened"}}}, nil
			},
		}
		client, _ := NewClient(ClientConfig{BaseURL: srv.URL, Model: "m"})
		exec := NewExecutor(client, caller, Config{MaxTurns: 8})
		res, err := exec.Run(context.Background(), "switch")
		if err != nil || res.Status != StatusCompleted || res.Reply != "switched app ok" {
			t.Fatalf("expected successful open_app to reset black-screen block, got res=%+v err=%v", res, err)
		}
	})

	t.Run("failed open_app and error tree do not reset black screen countdown", func(t *testing.T) {
		turn := 0
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var body struct {
				ToolChoice any `json:"tool_choice"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			turn++
			w.Header().Set("Content-Type", "application/json")
			if body.ToolChoice == "none" {
				_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"stop","message":{"role":"assistant","content":"blocked after failed recovery"}}]}`))
				return
			}
			switch turn {
			case 1, 2:
				_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"tool_calls","message":{"role":"assistant","content":"","tool_calls":[
					{"id":"c1","type":"function","function":{"name":"screen","arguments":"{\"observe_mode\":\"fast_vision\"}"}}
				]}}]}`))
			case 3:
				_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"tool_calls","message":{"role":"assistant","content":"","tool_calls":[
					{"id":"c1","type":"function","function":{"name":"open_app","arguments":"{\"app\":\"Missing\"}"}}
				]}}]}`))
			default:
				_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"tool_calls","message":{"role":"assistant","content":"","tool_calls":[
					{"id":"c1","type":"function","function":{"name":"screen","arguments":"{\"observe_mode\":\"tree\"}"}}
				]}}]}`))
			}
		}))
		defer srv.Close()

		caller := &fakeMCPCaller{
			tools: sampleAllTools(),
			handler: func(ctx context.Context, name string, args map[string]any) (ToolResult, error) {
				if name == "release_gui" {
					return ToolResult{Blocks: []ContentBlock{{Type: "text", Text: "ok"}}}, nil
				}
				if name == "open_app" {
					return ToolResult{IsError: true, Blocks: []ContentBlock{{Type: "text", Text: "app not found"}}}, nil
				}
				if args["observe_mode"] == "tree" {
					// IsError=true tree MUST NOT reset black-screen stall!
					return ToolResult{IsError: true, Blocks: []ContentBlock{{Type: "text", Text: "[0] error tree"}}}, nil
				}
				return ToolResult{Blocks: []ContentBlock{
					{Type: "text", Text: "main"},
					{Type: "image", MimeType: "image/png", Data: blackB64},
				}}, nil
			},
		}
		client, _ := NewClient(ClientConfig{BaseURL: srv.URL, Model: "m"})
		exec := NewExecutor(client, caller, Config{MaxTurns: 8})
		res, err := exec.Run(context.Background(), "fail recover")
		if err != nil || res.Status != StatusBlocked || res.Turns != 5 {
			t.Fatalf("expected StatusBlocked after 4 turns + 1 synthesis, got res=%+v err=%v", res, err)
		}
	})

	t.Run("non-black frame resets black screen countdown", func(t *testing.T) {
		turn := 0
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			turn++
			w.Header().Set("Content-Type", "application/json")
			if turn <= 4 {
				_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"tool_calls","message":{"role":"assistant","content":"","tool_calls":[
					{"id":"c1","type":"function","function":{"name":"screen","arguments":"{\"observe_mode\":\"fast_vision\"}"}}
				]}}]}`))
				return
			}
			_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"stop","message":{"role":"assistant","content":"recovered visually"}}]}`))
		}))
		defer srv.Close()

		calls := 0
		caller := &fakeMCPCaller{
			tools: sampleAllTools(),
			handler: func(ctx context.Context, name string, args map[string]any) (ToolResult, error) {
				if name == "release_gui" {
					return ToolResult{Blocks: []ContentBlock{{Type: "text", Text: "ok"}}}, nil
				}
				calls++
				img := blackB64
				if calls == 4 {
					img = normalB64
				}
				return ToolResult{Blocks: []ContentBlock{
					{Type: "text", Text: "main"},
					{Type: "image", MimeType: "image/png", Data: img},
				}}, nil
			},
		}
		client, _ := NewClient(ClientConfig{BaseURL: srv.URL, Model: "m"})
		exec := NewExecutor(client, caller, Config{MaxTurns: 8})
		res, err := exec.Run(context.Background(), "visual recover")
		if err != nil || res.Status != StatusCompleted || res.Reply != "recovered visually" {
			t.Fatalf("expected non-black frame to reset black-screen block, got res=%+v err=%v", res, err)
		}
	})
}

func TestExecutor_ShowToUserErrorContinuesAndLastTurnContentPreservedAcrossEmptyTurn(t *testing.T) {
	turn := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			ToolChoice any `json:"tool_choice"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		turn++
		w.Header().Set("Content-Type", "application/json")
		if body.ToolChoice == "none" {
			// Synthesis returns empty -> must preserve turn 1's non-empty assistant memo!
			_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"stop","message":{"role":"assistant","content":""}}]}`))
			return
		}
		switch turn {
		case 1:
			_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"tool_calls","message":{"role":"assistant","content":"关键记录：余额 500 元","tool_calls":[
				{"id":"c1","type":"function","function":{"name":"show_to_user","arguments":"{\"reason\":\"try\"}"}}
			]}}]}`))
		default:
			_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"tool_calls","message":{"role":"assistant","content":"","tool_calls":[
				{"id":"c2","type":"function","function":{"name":"screen","arguments":"{}"}}
			]}}]}`))
		}
	}))
	defer srv.Close()

	caller := &fakeMCPCaller{
		tools: sampleAllTools(),
		handler: func(ctx context.Context, name string, args map[string]any) (ToolResult, error) {
			if name == "show_to_user" {
				// Error on show_to_user MUST NOT trigger early-stop!
				return ToolResult{IsError: true, Blocks: []ContentBlock{{Type: "text", Text: "already on main"}}}, nil
			}
			if name == "screen" {
				return ToolResult{Blocks: []ContentBlock{{Type: "text", Text: "[0] TextView 余额 500 元"}}}, nil
			}
			return ToolResult{Blocks: []ContentBlock{{Type: "text", Text: "ok"}}}, nil
		},
	}
	client, _ := NewClient(ClientConfig{BaseURL: srv.URL, Model: "m"})
	exec := NewExecutor(client, caller, Config{MaxTurns: 2, SkipReleaseOnSuccess: true})
	res, err := exec.Run(context.Background(), "check balance")
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.Status != StatusMaxTurns {
		t.Fatalf("expected show_to_user error to continue until StatusMaxTurns, got %+v", res)
	}
	if !res.ReleasedGUI {
		t.Fatalf("SkipReleaseOnSuccess must still release GUI on max_turns via internal cleanup")
	}
	if res.Reply != "关键记录：余额 500 元" {
		t.Fatalf("expected lastTurnContent preserved across empty turn 2, got %q", res.Reply)
	}
}

func TestExecutor_HardEarlyStop_BlackScreenAlternatingWithStaticTreeAndErrorTap(t *testing.T) {
	blackRaw := encodeTestPNG(t, makeRectImage(400, 800, color.RGBA{0, 0, 0, 255}))
	blackB64 := base64.StdEncoding.EncodeToString(blackRaw)
	const staticTree = "[0] TextView Static Page"

	turn := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			ToolChoice any `json:"tool_choice"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		turn++
		w.Header().Set("Content-Type", "application/json")
		if body.ToolChoice == "none" {
			_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"stop","message":{"role":"assistant","content":"blocked despite alternating static tree and error tap"}}]}`))
			return
		}
		switch turn {
		case 1, 3, 6:
			_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"tool_calls","message":{"role":"assistant","content":"","tool_calls":[
				{"id":"c1","type":"function","function":{"name":"screen","arguments":"{\"observe_mode\":\"tree\"}"}}
			]}}]}`))
		case 5:
			_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"tool_calls","message":{"role":"assistant","content":"","tool_calls":[
				{"id":"c1","type":"function","function":{"name":"tap","arguments":"{\"node\":9}"}}
			]}}]}`))
		default:
			_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"tool_calls","message":{"role":"assistant","content":"","tool_calls":[
				{"id":"c1","type":"function","function":{"name":"screen","arguments":"{\"observe_mode\":\"fast_vision\"}"}}
			]}}]}`))
		}
	}))
	defer srv.Close()

	caller := &fakeMCPCaller{
		tools: sampleAllTools(),
		handler: func(ctx context.Context, name string, args map[string]any) (ToolResult, error) {
			if name == "release_gui" {
				return ToolResult{Blocks: []ContentBlock{{Type: "text", Text: "released"}}}, nil
			}
			if name == "tap" {
				return ToolResult{IsError: true, Blocks: []ContentBlock{{Type: "text", Text: "error: stale node"}}}, nil
			}
			if args["observe_mode"] == "tree" {
				return ToolResult{Blocks: []ContentBlock{{Type: "text", Text: staticTree}}}, nil
			}
			return ToolResult{Blocks: []ContentBlock{
				{Type: "text", Text: "main image_size=400x800"},
				{Type: "image", MimeType: "image/png", Data: blackB64},
			}}, nil
		},
	}

	client, _ := NewClient(ClientConfig{BaseURL: srv.URL, Model: "m"})
	exec := NewExecutor(client, caller, Config{MaxTurns: 10})
	res, err := exec.Run(context.Background(), "stuck on static tree and black screen")
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.Status != StatusBlocked {
		t.Fatalf("Status = %q, want blocked", res.Status)
	}
	// Turn 1: static tree T; Turn 2: black #1; Turn 3: static tree T; Turn 4: black #2 (armed);
	// Turn 5: error tap (stall=1); Turn 6: static tree T (stall=2 -> blocked); Turn 7: synthesis.
	if res.Turns != 7 {
		t.Fatalf("Turns = %d, want 7 (6 turns + 1 synthesis)", res.Turns)
	}
}

func TestExecutor_BlackScreenResetOnRunStepsOpenApp(t *testing.T) {
	blackRaw := encodeTestPNG(t, makeRectImage(400, 800, color.RGBA{0, 0, 0, 255}))
	blackB64 := base64.StdEncoding.EncodeToString(blackRaw)

	cases := []struct {
		name string
		step string
	}{
		{name: "op open_app", step: `{"op":"open_app","app":"FallbackApp"}`},
		{name: "action OPEN_APP", step: `{"action":" OPEN_APP ","app":"FallbackApp"}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			turn := 0
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				turn++
				w.Header().Set("Content-Type", "application/json")
				switch turn {
				case 1, 2, 3:
					_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"tool_calls","message":{"role":"assistant","content":"","tool_calls":[
						{"id":"c1","type":"function","function":{"name":"screen","arguments":"{\"observe_mode\":\"fast_vision\"}"}}
					]}}]}`))
				case 4:
					argsJSON, _ := json.Marshal(map[string]any{"steps": []json.RawMessage{json.RawMessage(tc.step)}})
					payload, _ := json.Marshal(map[string]any{
						"choices": []any{map[string]any{
							"finish_reason": "tool_calls",
							"message": map[string]any{
								"role":    "assistant",
								"content": "",
								"tool_calls": []any{map[string]any{
									"id":   "c1",
									"type": "function",
									"function": map[string]any{
										"name":      "run_steps",
										"arguments": string(argsJSON),
									},
								}},
							},
						}},
					})
					_, _ = w.Write(payload)
				default:
					_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"stop","message":{"role":"assistant","content":"switched via run_steps"}}]}`))
				}
			}))
			defer srv.Close()

			caller := &fakeMCPCaller{
				tools: sampleAllTools(),
				handler: func(ctx context.Context, name string, args map[string]any) (ToolResult, error) {
					if name == "screen" {
						return ToolResult{Blocks: []ContentBlock{
							{Type: "text", Text: "main"},
							{Type: "image", MimeType: "image/png", Data: blackB64},
						}}, nil
					}
					return ToolResult{Blocks: []ContentBlock{{Type: "text", Text: "steps completed"}}}, nil
				},
			}
			client, _ := NewClient(ClientConfig{BaseURL: srv.URL, Model: "m"})
			exec := NewExecutor(client, caller, Config{MaxTurns: 8})
			res, err := exec.Run(context.Background(), "switch app with run_steps")
			if err != nil || res.Status != StatusCompleted || res.Reply != "switched via run_steps" {
				t.Fatalf("expected run_steps(%s) to reset black-screen block, got res=%+v err=%v", tc.name, res, err)
			}
		})
	}
}

func TestV2Upgrade_AutoReleaseDisplayModeProtocolAndFinalScreenshot(t *testing.T) {
	t.Run("default hides release_gui and auto-releases on completion", func(t *testing.T) {
		var sawReleaseInSchema bool
		turn := 0
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var body struct {
				Tools []OpenAITool `json:"tools"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			for _, td := range body.Tools {
				if td.Function.Name == "release_gui" {
					sawReleaseInSchema = true
				}
			}
			turn++
			w.Header().Set("Content-Type", "application/json")
			if turn == 1 {
				_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"tool_calls","message":{"role":"assistant","content":"","tool_calls":[
					{"id":"c1","type":"function","function":{"name":"open_app","arguments":"{\"app\":\"Settings\"}"}}
				]}}]}`))
				return
			}
			_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"stop","message":{"role":"assistant","content":"完成任务"}}]}`))
		}))
		defer srv.Close()

		caller := &fakeMCPCaller{tools: sampleAllTools()}
		client, _ := NewClient(ClientConfig{BaseURL: srv.URL, Model: "m"})
		res, err := NewExecutor(client, caller, Config{MaxTurns: 5}).Run(context.Background(), "open settings")
		if err != nil {
			t.Fatalf("Run: %v", err)
		}
		if sawReleaseInSchema {
			t.Fatal("release_gui must be hidden from model schema by default")
		}
		if res.Status != StatusCompleted || !res.ReleasedGUI {
			t.Fatalf("expected StatusCompleted with auto ReleasedGUI=true, got %+v", res)
		}
	})

	t.Run("BudgetWrapUpNoteFor skips remaining==3 on short budget and omits release_gui", func(t *testing.T) {
		if note := BudgetWrapUpNoteFor(3, 6); note != "" {
			t.Fatalf("short budget (<8) must not emit wrap-up note at remaining==3, got %q", note)
		}
		if note := BudgetWrapUpNoteFor(3, 8); note == "" || strings.Contains(note, "release_gui") {
			t.Fatalf("maxTurns>=8 remaining==3 note unexpected: %q", note)
		}
		if note := BudgetWrapUpNoteFor(1, 5); note == "" || strings.Contains(note, "release_gui") {
			t.Fatalf("remaining==1 note must guide final answer without release_gui, got %q", note)
		}
	})

	t.Run("DisplayAuto blocks display=main and treats already-on-main show_to_user error as StatusNeedsUser", func(t *testing.T) {
		turn := 0
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			turn++
			w.Header().Set("Content-Type", "application/json")
			switch turn {
			case 1:
				_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"tool_calls","message":{"role":"assistant","content":"","tool_calls":[
					{"id":"c1","type":"function","function":{"name":"open_app","arguments":"{\"app\":\"X\",\"display\":\"main\"}"}},
					{"id":"c2","type":"function","function":{"name":"run_steps","arguments":"{\"steps\":[{\"op\":\"open_app\",\"app\":\"X\",\"display\":\"main\"}]}"}}
				]}}]}`))
			default:
				_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"tool_calls","message":{"role":"assistant","content":"需要扫码","tool_calls":[
					{"id":"c3","type":"function","function":{"name":"show_to_user","arguments":"{\"reason\":\"请扫码登录\"}"}}
				]}}]}`))
			}
		}))
		defer srv.Close()

		caller := &fakeMCPCaller{
			tools: sampleAllTools(),
			handler: func(ctx context.Context, name string, args map[string]any) (ToolResult, error) {
				if name == "open_app" || name == "run_steps" {
					t.Errorf("DisplayAuto must block display=main before calling MCP tool %s", name)
				}
				if name == "show_to_user" {
					return ToolResult{IsError: true, Blocks: []ContentBlock{{Type: "text", Text: "现在没有后台屏幕，应用已在主屏"}}}, nil
				}
				return ToolResult{Blocks: []ContentBlock{{Type: "text", Text: "ok"}}}, nil
			},
		}
		client, _ := NewClient(ClientConfig{BaseURL: srv.URL, Model: "m"})
		res, err := NewExecutor(client, caller, Config{DisplayMode: DisplayAuto, MaxTurns: 5}).Run(context.Background(), "auto test")
		if err != nil {
			t.Fatalf("Run: %v", err)
		}
		if res.Status != StatusNeedsUser || !strings.Contains(res.Reply, "请扫码登录") {
			t.Fatalf("expected StatusNeedsUser fallback on already-on-main error, got %+v", res)
		}
		if res.ToolErrors < 2 {
			t.Fatalf("expected blocked display=main tool errors, got %d", res.ToolErrors)
		}
		if res.FinalScreenshot != nil {
			t.Fatal("StatusNeedsUser MUST NEVER include FinalScreenshot")
		}
	})

	t.Run("DisplayMain injects display=main, hides show_to_user, and handles local request_user_action", func(t *testing.T) {
		var sawShowToUser, sawRequestUser bool
		turn := 0
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var body struct {
				Tools []OpenAITool `json:"tools"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			for _, td := range body.Tools {
				if td.Function.Name == "show_to_user" {
					sawShowToUser = true
				}
				if td.Function.Name == "request_user_action" {
					sawRequestUser = true
				}
			}
			turn++
			w.Header().Set("Content-Type", "application/json")
			switch turn {
			case 1:
				_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"tool_calls","message":{"role":"assistant","content":"","tool_calls":[
					{"id":"","type":"function","function":{"name":"open_app","arguments":"{\"app\":\"Settings\"}"}}
				]}}]}`))
			default:
				_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"tool_calls","message":{"role":"assistant","content":"","tool_calls":[
					{"id":"c2","type":"function","function":{"name":"request_user_action","arguments":"{\"reason\":\"请输入支付密码\"}"}}
				]}}]}`))
			}
		}))
		defer srv.Close()

		var openDisplay string
		caller := &fakeMCPCaller{
			tools: sampleAllTools(),
			handler: func(ctx context.Context, name string, args map[string]any) (ToolResult, error) {
				if name == "request_user_action" {
					t.Errorf("request_user_action MUST be intercepted locally without MCP RPC")
				}
				if name == "open_app" {
					openDisplay, _ = args["display"].(string)
				}
				return ToolResult{Blocks: []ContentBlock{{Type: "text", Text: "opened"}}}, nil
			},
		}
		client, _ := NewClient(ClientConfig{BaseURL: srv.URL, Model: "m"})
		res, err := NewExecutor(client, caller, Config{DisplayMode: DisplayMain, MaxTurns: 5}).Run(context.Background(), "main test")
		if err != nil {
			t.Fatalf("Run: %v", err)
		}
		if sawShowToUser || !sawRequestUser {
			t.Fatalf("DisplayMain schema wrong: show_to_user=%v request_user_action=%v", sawShowToUser, sawRequestUser)
		}
		if openDisplay != "main" {
			t.Fatalf("DisplayMain must inject display=main, got %q", openDisplay)
		}
		if res.Status != StatusNeedsUser || !strings.Contains(res.Reply, "请输入支付密码") || !res.ReleasedGUI {
			t.Fatalf("request_user_action unexpected result: %+v", res)
		}
	})

	t.Run("synthesizes empty tool_call_id, warns on length truncation, invokes OnPhase, and attaches safe FinalScreenshot", func(t *testing.T) {
		normalImg := makeRectImage(200, 400, color.RGBA{30, 30, 35, 255})
		for y := 80; y < 260; y++ {
			for x := 30; x < 170; x++ {
				normalImg.SetRGBA(x, y, color.RGBA{220, 200, 180, 255})
			}
		}
		safeB64 := base64.StdEncoding.EncodeToString(encodeTestPNG(t, normalImg))
		blackB64 := base64.StdEncoding.EncodeToString(encodeTestPNG(t, makeRectImage(200, 400, color.RGBA{0, 0, 0, 255})))

		var req2Msgs []Message
		turn := 0
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var body struct {
				Messages []Message `json:"messages"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			turn++
			if turn == 2 {
				req2Msgs = body.Messages
			}
			w.Header().Set("Content-Type", "application/json")
			switch turn {
			case 1:
				_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"tool_calls","message":{"role":"assistant","content":"","tool_calls":[
					{"id":"","type":"function","function":{"name":"screen","arguments":"{}"}}
				]}}]}`))
			case 2:
				_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"tool_calls","message":{"role":"assistant","content":"","tool_calls":[
					{"id":"c-black","type":"function","function":{"name":"screen","arguments":"{}"}}
				]}}]}`))
			case 3:
				_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"tool_calls","message":{"role":"assistant","content":"","tool_calls":[
					{"id":"c-pwd","type":"function","function":{"name":"screen","arguments":"{}"}}
				]}}]}`))
			default:
				_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"length","message":{"role":"assistant","content":"部分截断结果"}}]}`))
			}
		}))
		defer srv.Close()

		screenN := 0
		caller := &fakeMCPCaller{
			tools: sampleAllTools(),
			handler: func(ctx context.Context, name string, args map[string]any) (ToolResult, error) {
				if name != "screen" {
					return ToolResult{Blocks: []ContentBlock{{Type: "text", Text: "ok"}}}, nil
				}
				screenN++
				switch screenN {
				case 1:
					return ToolResult{Blocks: []ContentBlock{
						{Type: "text", Text: "main image_size=200x400"},
						{Type: "image", MimeType: "image/png", Data: safeB64},
					}}, nil
				case 2:
					return ToolResult{Blocks: []ContentBlock{
						{Type: "text", Text: "main black"},
						{Type: "image", MimeType: "image/png", Data: blackB64},
					}}, nil
				default:
					return ToolResult{Blocks: []ContentBlock{
						{Type: "text", Text: "[0] EditText 请输入密码 password"},
						{Type: "image", MimeType: "image/png", Data: safeB64},
					}}, nil
				}
			},
		}

		var phases []string
		client, _ := NewClient(ClientConfig{BaseURL: srv.URL, Model: "m"})
		res, err := NewExecutor(client, caller, Config{
			MaxTurns:              5,
			ReturnFinalScreenshot: true,
			OnPhase: func(turn, maxTurns int, phase, detail string) {
				phases = append(phases, phase+":"+detail)
			},
		}).Run(context.Background(), "final screenshot")
		if err != nil {
			t.Fatalf("Run: %v", err)
		}
		if len(req2Msgs) < 4 || req2Msgs[2].ToolCalls[0].ID == "" || req2Msgs[3].ToolCallID != req2Msgs[2].ToolCalls[0].ID {
			t.Fatalf("empty tool_call_id must be synthesized consistently: %+v", req2Msgs)
		}
		if len(res.Warnings) == 0 || !strings.Contains(res.Warnings[0], "截断") {
			t.Fatalf("finish_reason=length non-empty reply must record truncation warning: %+v", res.Warnings)
		}
		if res.FinalScreenshot == nil || res.FinalScreenshot.Data != safeB64 {
			t.Fatalf("expected last non-blank non-password FinalScreenshot, got %+v", res.FinalScreenshot)
		}
		if len(phases) == 0 || phases[0] != "thinking:" || !strings.Contains(strings.Join(phases, ","), "tool:screen") {
			t.Fatalf("OnPhase callbacks unexpected: %v", phases)
		}
	})

	t.Run("FinalScreenshot handles safe and blank frames with and without LoopGuard", func(t *testing.T) {
		normalImg := makeRectImage(200, 400, color.RGBA{30, 30, 35, 255})
		for y := 80; y < 260; y++ {
			for x := 30; x < 170; x++ {
				normalImg.SetRGBA(x, y, color.RGBA{220, 200, 180, 255})
			}
		}
		safeB64 := base64.StdEncoding.EncodeToString(encodeTestPNG(t, normalImg))
		blackB64 := base64.StdEncoding.EncodeToString(encodeTestPNG(t, makeRectImage(200, 400, color.RGBA{0, 0, 0, 255})))
		whiteB64 := base64.StdEncoding.EncodeToString(encodeTestPNG(t, makeRectImage(200, 400, color.RGBA{255, 255, 255, 255})))

		for _, tc := range []struct {
			name             string
			disableLoopGuard bool
			frames           []struct {
				text string
				b64  string
			}
			wantB64 string
		}{
			{
				name:             "guard enabled keeps safe frame over black white and password",
				disableLoopGuard: false,
				frames: []struct {
					text string
					b64  string
				}{
					{"[0] TextView A", safeB64},
					{"[0] TextView B", blackB64},
					{"[0] TextView C", whiteB64},
					{"[0] EditText 请输入密码", safeB64},
				},
				wantB64: safeB64,
			},
			{
				name:             "guard disabled keeps safe frame over black white and password",
				disableLoopGuard: true,
				frames: []struct {
					text string
					b64  string
				}{
					{"[0] TextView A", safeB64},
					{"[0] TextView B", blackB64},
					{"[0] TextView C", whiteB64},
					{"[0] EditText 请输入密码", safeB64},
				},
				wantB64: safeB64,
			},
			{
				name:             "guard enabled returns nil when only blank frames seen",
				disableLoopGuard: false,
				frames: []struct {
					text string
					b64  string
				}{
					{"[0] TextView A", blackB64},
					{"[0] TextView B", whiteB64},
				},
				wantB64: "",
			},
			{
				name:             "guard disabled returns nil when only blank frames seen",
				disableLoopGuard: true,
				frames: []struct {
					text string
					b64  string
				}{
					{"[0] TextView A", blackB64},
					{"[0] TextView B", whiteB64},
				},
				wantB64: "",
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				turn := 0
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					turn++
					w.Header().Set("Content-Type", "application/json")
					if turn <= len(tc.frames) {
						_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"tool_calls","message":{"role":"assistant","content":"","tool_calls":[
							{"id":"c1","type":"function","function":{"name":"screen","arguments":"{}"}}
						]}}]}`))
						return
					}
					_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"stop","message":{"role":"assistant","content":"done"}}]}`))
				}))
				defer srv.Close()

				screenN := 0
				caller := &fakeMCPCaller{
					tools: sampleAllTools(),
					handler: func(ctx context.Context, name string, args map[string]any) (ToolResult, error) {
						if name != "screen" {
							return ToolResult{Blocks: []ContentBlock{{Type: "text", Text: "ok"}}}, nil
						}
						f := tc.frames[screenN]
						screenN++
						return ToolResult{Blocks: []ContentBlock{
							{Type: "text", Text: f.text},
							{Type: "image", MimeType: "image/png", Data: f.b64},
						}}, nil
					},
				}

				client, _ := NewClient(ClientConfig{BaseURL: srv.URL, Model: "m"})
				res, err := NewExecutor(client, caller, Config{
					MaxTurns:              len(tc.frames) + 2,
					DisableLoopGuard:      tc.disableLoopGuard,
					ReturnFinalScreenshot: true,
				}).Run(context.Background(), "final screenshot guard matrix")
				if err != nil {
					t.Fatalf("Run: %v", err)
				}
				if tc.wantB64 == "" {
					if res.FinalScreenshot != nil {
						t.Fatalf("expected nil FinalScreenshot, got %+v", res.FinalScreenshot)
					}
					return
				}
				if res.FinalScreenshot == nil || res.FinalScreenshot.Data != tc.wantB64 {
					t.Fatalf("expected FinalScreenshot data match, got %+v", res.FinalScreenshot)
				}
			})
		}
	})

	t.Run("ComputeToolTimeout supports run_steps conditional wait up to 15s and match/id poll budget", func(t *testing.T) {
		got := ComputeToolTimeout("run_steps", map[string]any{
			"steps": []any{
				map[string]any{"op": "wait", "match": "完成", "timeout_ms": 15000},
				map[string]any{"op": "tap", "match": "确定"},
				map[string]any{"op": "type_text", "id": "com.x:id/input", "text": "abc"},
				map[string]any{"op": "wait", "timeout_ms": 12000},
			},
		}, 10*time.Second, 90*time.Second)
		// 15000 + 500 + 500 + 12000 + 550 + 10000 = 38550ms
		if got < 38*time.Second || got > 90*time.Second {
			t.Fatalf("ComputeToolTimeout(run_steps conditional wait + poll) = %v, want ~38.55s", got)
		}
	})
}
