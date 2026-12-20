package fakeagy_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/bridgeproto"
	"github.com/dzshzx/Zeta/helper/tests/contract/fakeagy"
)

func TestMain(m *testing.M) {
	fakeagy.MaybeRun()
	os.Exit(m.Run())
}

func isolatedEnv(t *testing.T) (home, tmpDir string) {
	t.Helper()
	home = t.TempDir()
	tmpDir = t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("TMPDIR", tmpDir)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, ".local", "share"))
	t.Setenv("XDG_STATE_HOME", filepath.Join(home, ".local", "state"))
	return home, tmpDir
}

// testRPCClient 是跨平台的轻量纯 Go JSON-RPC 2.0 测试客户端，避免跨平台单测依赖 Linux 专有 syscall。
type testRPCClient struct {
	w        io.Writer
	r        io.Reader
	onNotify func(method string, params json.RawMessage)
	onReq    func(id json.RawMessage, method string, params json.RawMessage)

	writeMu sync.Mutex
	mu      sync.Mutex
	nextID  int64
	pending map[string]chan testRPCResp
	done    chan struct{}
}

type testRPCResp struct {
	result json.RawMessage
	err    error
}

func newTestRPCClient(w io.Writer, r io.Reader, onNotify func(string, json.RawMessage), onReq func(json.RawMessage, string, json.RawMessage)) *testRPCClient {
	c := &testRPCClient{
		w:        w,
		r:        r,
		onNotify: onNotify,
		onReq:    onReq,
		pending:  map[string]chan testRPCResp{},
		done:     make(chan struct{}),
	}
	go c.readLoop()
	return c
}

func (c *testRPCClient) readLoop() {
	defer close(c.done)
	br := bufio.NewReaderSize(c.r, 256*1024)
	for {
		line, err := br.ReadBytes('\n')
		trimmed := bytes.TrimSpace(line)
		if len(trimmed) > 0 {
			var msg struct {
				ID     json.RawMessage `json:"id"`
				Method string          `json:"method"`
				Params json.RawMessage `json:"params"`
				Result json.RawMessage `json:"result"`
				Error  *struct {
					Message string `json:"message"`
				} `json:"error"`
			}
			if json.Unmarshal(trimmed, &msg) == nil {
				switch {
				case msg.Method != "" && len(msg.ID) > 0:
					if c.onReq != nil {
						go c.onReq(msg.ID, msg.Method, msg.Params)
					}
				case msg.Method != "":
					if c.onNotify != nil {
						c.onNotify(msg.Method, msg.Params)
					}
				case len(msg.ID) > 0:
					key := string(bytes.TrimSpace(msg.ID))
					c.mu.Lock()
					ch, ok := c.pending[key]
					if ok {
						delete(c.pending, key)
					}
					c.mu.Unlock()
					if ok {
						if msg.Error != nil {
							ch <- testRPCResp{err: errors.New(msg.Error.Message)}
						} else {
							ch <- testRPCResp{result: msg.Result}
						}
					}
				}
			}
		}
		if err != nil {
			c.mu.Lock()
			for k, ch := range c.pending {
				delete(c.pending, k)
				ch <- testRPCResp{err: io.EOF}
			}
			c.mu.Unlock()
			return
		}
	}
}

func (c *testRPCClient) writeJSON(v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	_, err = c.w.Write(append(b, '\n'))
	return err
}

func (c *testRPCClient) Call(method string, params any) (json.RawMessage, error) {
	c.mu.Lock()
	c.nextID++
	id := c.nextID
	key := strconv.FormatInt(id, 10)
	ch := make(chan testRPCResp, 1)
	c.pending[key] = ch
	c.mu.Unlock()

	if err := c.writeJSON(map[string]any{
		"jsonrpc": "2.0",
		"id":      id,
		"method":  method,
		"params":  params,
	}); err != nil {
		c.mu.Lock()
		delete(c.pending, key)
		c.mu.Unlock()
		return nil, err
	}
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	select {
	case resp := <-ch:
		return resp.result, resp.err
	case <-timer.C:
		return nil, errors.New("rpc timeout: " + method)
	}
}

func (c *testRPCClient) Notify(method string, params any) error {
	return c.writeJSON(map[string]any{
		"jsonrpc": "2.0",
		"method":  method,
		"params":  params,
	})
}

func (c *testRPCClient) Reply(id json.RawMessage, result any) error {
	return c.writeJSON(map[string]any{
		"jsonrpc": "2.0",
		"id":      id,
		"result":  result,
	})
}

func TestFakeAgyMCPMode(t *testing.T) {
	home, _ := isolatedEnv(t)
	cfgPath := fakeagy.MCPConfigPath(home)

	for i, name := range []string{"first", "second"} {
		if i > 0 && runtime.GOOS != "windows" {
			if err := os.Chmod(cfgPath, 0o644); err != nil {
				t.Fatalf("chmod 0644: %v", err)
			}
		}
		var out, errBuf bytes.Buffer
		code := fakeagy.RunCLI([]string{"mcp", "add", name, "--", "echo", "ok"}, strings.NewReader(""), &out, &errBuf)
		if code != 0 {
			t.Fatalf("mcp add %s exited %d: %s", name, code, errBuf.String())
		}
		info, err := os.Stat(cfgPath)
		if err != nil {
			t.Fatalf("stat %s: %v", cfgPath, err)
		}
		if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
			t.Fatalf("MCP config perm = %o, want 0600", info.Mode().Perm())
		}
	}

	var listOut, listErr bytes.Buffer
	if code := fakeagy.RunCLI([]string{"mcp", "list"}, strings.NewReader(""), &listOut, &listErr); code != 0 {
		t.Fatalf("mcp list exited %d: %s", code, listErr.String())
	}
	if !strings.Contains(listOut.String(), "first: echo ok") || !strings.Contains(listOut.String(), "second: echo ok") {
		t.Fatalf("unexpected mcp list output:\n%s", listOut.String())
	}

	var rmOut, rmErr bytes.Buffer
	if code := fakeagy.RunCLI([]string{"mcp", "remove", "first"}, strings.NewReader(""), &rmOut, &rmErr); code != 0 {
		t.Fatalf("mcp remove exited %d: %s", code, rmErr.String())
	}
	raw, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatalf("read mcp config: %v", err)
	}
	if strings.Contains(string(raw), `"first"`) || !strings.Contains(string(raw), `"second"`) {
		t.Fatalf("unexpected mcp config after remove:\n%s", raw)
	}
}

func TestFakeAgyACPHandshakeAndSessionLifecycle(t *testing.T) {
	home, _ := isolatedEnv(t)
	cliToSrvR, cliToSrvW := io.Pipe()
	srvToCliR, srvToCliW := io.Pipe()

	srv := fakeagy.NewServer(fakeagy.Config{
		Version:  "1.5.35",
		TierName: "Google AI Ultra",
		Home:     home,
		Cwd:      home,
	}, cliToSrvR, srvToCliW)

	ctx, cancel := context.WithCancel(context.Background())
	srvDone := make(chan error, 1)
	go func() {
		srvDone <- srv.Serve(ctx)
		_ = srvToCliW.Close()
	}()
	t.Cleanup(func() {
		cancel()
		_ = cliToSrvW.Close()
		_ = cliToSrvR.Close()
		_ = srvToCliR.Close()
		<-srvDone
	})

	client := newTestRPCClient(cliToSrvW, srvToCliR, nil, nil)

	// 1. initialize
	initRaw, err := client.Call("initialize", map[string]any{
		"protocolVersion": 1,
		"clientInfo":      map[string]any{"name": "Zeta", "version": "test"},
	})
	if err != nil {
		t.Fatalf("initialize: %v", err)
	}
	var initRes struct {
		ProtocolVersion   int `json:"protocolVersion"`
		AgentCapabilities struct {
			LoadSession bool `json:"loadSession"`
			Meta        struct {
				Antigravity struct {
					TurnUsage    bool `json:"turnUsage"`
					SystemPrompt struct {
						Append bool `json:"append"`
					} `json:"systemPrompt"`
				} `json:"antigravity"`
			} `json:"_meta"`
		} `json:"agentCapabilities"`
		AgentInfo struct {
			Name    string `json:"name"`
			Version string `json:"version"`
		} `json:"agentInfo"`
		AuthMethods []struct {
			ID string `json:"id"`
		} `json:"authMethods"`
	}
	if err := json.Unmarshal(initRaw, &initRes); err != nil {
		t.Fatalf("unmarshal initialize: %v", err)
	}
	if initRes.ProtocolVersion != 1 || initRes.AgentInfo.Version != "1.5.35" ||
		!initRes.AgentCapabilities.LoadSession || !initRes.AgentCapabilities.Meta.Antigravity.TurnUsage ||
		!initRes.AgentCapabilities.Meta.Antigravity.SystemPrompt.Append || len(initRes.AuthMethods) == 0 {
		t.Fatalf("unexpected initialize response: %s", initRaw)
	}

	// 2. session/new
	newRaw, err := client.Call("session/new", map[string]any{"cwd": home, "mcpServers": []any{}})
	if err != nil {
		t.Fatalf("session/new: %v", err)
	}
	var sessRes struct {
		SessionID     string                    `json:"sessionId"`
		ConfigOptions []fakeagy.ACPConfigOption `json:"configOptions"`
		Meta          struct {
			Antigravity struct {
				Tier struct {
					Name string `json:"name"`
				} `json:"tier"`
			} `json:"antigravity"`
		} `json:"_meta"`
	}
	if err := json.Unmarshal(newRaw, &sessRes); err != nil || sessRes.SessionID == "" {
		t.Fatalf("session/new response invalid: %v (%s)", err, newRaw)
	}
	if sessRes.Meta.Antigravity.Tier.Name != "Google AI Ultra" {
		t.Fatalf("tier name = %q, want Google AI Ultra", sessRes.Meta.Antigravity.Tier.Name)
	}
	if len(sessRes.ConfigOptions) < 3 {
		t.Fatalf("expected >= 3 configOptions, got %d", len(sessRes.ConfigOptions))
	}

	// 3. session/set_config_option（既有项 + 动态自定义项）
	setRaw, err := client.Call("session/set_config_option", map[string]any{
		"sessionId": sessRes.SessionID,
		"configId":  "mode",
		"value":     "accept-edits",
	})
	if err != nil {
		t.Fatalf("set mode: %v", err)
	}
	if !strings.Contains(string(setRaw), `"currentValue":"accept-edits"`) {
		t.Fatalf("mode not updated: %s", setRaw)
	}
	if _, err := client.Call("session/set_config_option", map[string]any{
		"sessionId": sessRes.SessionID,
		"configId":  "custom_knob",
		"value":     "enabled",
	}); err != nil {
		t.Fatalf("set custom_knob: %v", err)
	}

	// 4. session/fork（带 _meta.jetbrains.air.fork.messageId）
	forkRaw, err := client.Call("session/fork", map[string]any{
		"sessionId": sessRes.SessionID,
		"cwd":       home,
		"_meta": map[string]any{
			"jetbrains": map[string]any{
				"air": map[string]any{
					"fork": map[string]any{"messageId": "step-3"},
				},
			},
		},
	})
	if err != nil {
		t.Fatalf("session/fork: %v", err)
	}
	var forkRes struct {
		SessionID string `json:"sessionId"`
	}
	if err := json.Unmarshal(forkRaw, &forkRes); err != nil || forkRes.SessionID == "" || forkRes.SessionID == sessRes.SessionID {
		t.Fatalf("session/fork should allocate new sessionId, got %s (orig %s)", forkRes.SessionID, sessRes.SessionID)
	}

	// 5. session/close
	if _, err := client.Call("session/close", map[string]any{"sessionId": forkRes.SessionID}); err != nil {
		t.Fatalf("session/close: %v", err)
	}
}

func TestFakeAgyAllSevenCapabilitiesAndBridgeProtoRoundTrip(t *testing.T) {
	home, _ := isolatedEnv(t)
	cliToSrvR, cliToSrvW := io.Pipe()
	srvToCliR, srvToCliW := io.Pipe()

	srv := fakeagy.NewServer(fakeagy.Config{
		Home: home,
		Cwd:  home,
	}, cliToSrvR, srvToCliW)

	ctx, cancel := context.WithCancel(context.Background())
	srvDone := make(chan error, 1)
	go func() {
		srvDone <- srv.Serve(ctx)
		_ = srvToCliW.Close()
	}()
	t.Cleanup(func() {
		cancel()
		_ = cliToSrvW.Close()
		_ = cliToSrvR.Close()
		_ = srvToCliR.Close()
		<-srvDone
	})

	var (
		busBuf    bytes.Buffer
		busWriter *bridgeproto.StreamWriter
		client    *testRPCClient
		mu        sync.Mutex
		seen      = map[string]bool{}
	)
	var err error
	busWriter, err = bridgeproto.NewStreamWriter(&busBuf, bridgeproto.HarnessAgy, bridgeproto.DirOut)
	if err != nil {
		t.Fatal(err)
	}

	client = newTestRPCClient(cliToSrvW, srvToCliR,
		func(method string, params json.RawMessage) {
			if method != "session/update" {
				return
			}
			var env struct {
				SessionID string          `json:"sessionId"`
				Update    json.RawMessage `json:"update"`
			}
			if json.Unmarshal(params, &env) != nil {
				return
			}
			var hdr struct {
				SessionUpdate string `json:"sessionUpdate"`
			}
			_ = json.Unmarshal(env.Update, &hdr)
			mu.Lock()
			seen[hdr.SessionUpdate] = true
			mu.Unlock()

			// 将关键 ACP 事件翻译进 bridgeproto v2 总线，验证零丢字段往返。
			switch hdr.SessionUpdate {
			case "config_option_update":
				var cu struct {
					ConfigOptions []fakeagy.ACPConfigOption `json:"configOptions"`
				}
				if json.Unmarshal(env.Update, &cu) == nil {
					opts := make([]bridgeproto.ConfigOption, 0, len(cu.ConfigOptions))
					for _, o := range cu.ConfigOptions {
						co := bridgeproto.ConfigOption{ID: o.ID, Category: o.Category, Name: o.Name, CurrentValue: o.CurrentValue}
						for _, ch := range o.Options {
							co.Options = append(co.Options, bridgeproto.ConfigOptionChoice{Value: ch.Value, Name: ch.Name})
						}
						opts = append(opts, co)
					}
					_, _ = busWriter.Write(bridgeproto.Header{SessionID: env.SessionID}, bridgeproto.ConfigOptionsUpdatedBody{ConfigOptions: opts})
				}
			case "plan":
				var pu struct {
					Entries []fakeagy.ACPPlanEntry `json:"entries"`
				}
				if json.Unmarshal(env.Update, &pu) == nil {
					entries := make([]bridgeproto.PlanEntry, 0, len(pu.Entries))
					for _, e := range pu.Entries {
						entries = append(entries, bridgeproto.PlanEntry{
							Content:  e.Content,
							Status:   bridgeproto.NormalizePlanStatus(e.Status),
							Priority: bridgeproto.PlanPriority(e.Priority),
						})
					}
					_, _ = busWriter.Write(bridgeproto.Header{SessionID: env.SessionID}, bridgeproto.PlanUpdateBody{Entries: entries})
				}
			case "tool_call_update":
				var tu struct {
					ToolCallID string                 `json:"toolCallId"`
					Name       string                 `json:"name"`
					Status     string                 `json:"status"`
					Locations  []fakeagy.ACPLocation  `json:"locations"`
					Content    []fakeagy.ACPToolBlock `json:"content"`
				}
				if json.Unmarshal(env.Update, &tu) == nil {
					locs := make([]bridgeproto.ToolLocation, 0, len(tu.Locations))
					for _, l := range tu.Locations {
						locs = append(locs, bridgeproto.ToolLocation{Path: l.Path, Line: l.Line})
					}
					var diffs []bridgeproto.ToolDiff
					var terms []bridgeproto.ToolTerminalBlock
					for _, blk := range tu.Content {
						switch blk.Type {
						case "diff":
							diffs = append(diffs, bridgeproto.ToolDiff{Path: blk.Path, OldText: blk.OldText, NewText: blk.NewText})
						case "terminal":
							terms = append(terms, bridgeproto.ToolTerminalBlock{
								TerminalID: blk.TerminalID, Command: blk.Command, Output: blk.Output, ExitCode: blk.ExitCode,
							})
						}
					}
					parentAgent := ""
					if sub, _, ok := strings.Cut(tu.ToolCallID, ":"); ok && len(sub) == 36 {
						parentAgent = sub
					}
					if tu.Status == "in_progress" {
						_, _ = busWriter.Write(
							bridgeproto.Header{SessionID: env.SessionID, ParentAgentID: parentAgent},
							bridgeproto.ToolUpdateBody{ToolCallID: tu.ToolCallID, Name: tu.Name, Status: bridgeproto.ToolInProgress, Locations: locs, Diffs: diffs, Terminals: terms},
						)
					} else if tu.Status == "completed" || tu.Status == "failed" {
						_, _ = busWriter.Write(
							bridgeproto.Header{SessionID: env.SessionID, ParentAgentID: parentAgent},
							bridgeproto.ToolResultBody{ToolCallID: tu.ToolCallID, Name: tu.Name, Status: bridgeproto.ToolStatus(tu.Status), Locations: locs, Diffs: diffs, Terminals: terms},
						)
					}
				}
			case "usage_update":
				var uu struct {
					Used int64 `json:"used"`
					Size int64 `json:"size"`
					Meta struct {
						Antigravity struct {
							TurnUsage *fakeagy.ACPUsage `json:"turnUsage"`
						} `json:"antigravity"`
					} `json:"_meta"`
				}
				if json.Unmarshal(env.Update, &uu) == nil && uu.Meta.Antigravity.TurnUsage != nil {
					tu := uu.Meta.Antigravity.TurnUsage
					_, _ = busWriter.Write(bridgeproto.Header{SessionID: env.SessionID}, bridgeproto.UsageUpdateBody{
						ContextUsed:   uu.Used,
						ContextWindow: uu.Size,
						TurnUsage: &bridgeproto.TokenUsage{
							InputTokens:           tu.InputTokens,
							OutputTokens:          tu.OutputTokens,
							ThoughtTokens:         tu.ThoughtTokens,
							CacheReadTokens:       tu.CachedReadTokens,
							CacheWriteTokens:      tu.CachedWriteTokens,
							TotalTokens:           tu.TotalTokens,
							OutputIncludesThought: true,
						},
					})
				}
			}
		},
		func(id json.RawMessage, method string, params json.RawMessage) {
			mu.Lock()
			seen["req:"+method] = true
			mu.Unlock()
			switch method {
			case "session/request_permission":
				var p struct {
					SessionID string                  `json:"sessionId"`
					Options   []fakeagy.ACPPermOption `json:"options"`
				}
				_ = json.Unmarshal(params, &p)
				opts := make([]bridgeproto.PermissionOption, 0, len(p.Options))
				for _, o := range p.Options {
					opts = append(opts, bridgeproto.PermissionOption{OptionID: o.OptionID, Name: o.Name, Kind: bridgeproto.PermissionOptionKind(o.Kind)})
				}
				_, _ = busWriter.Write(bridgeproto.Header{SessionID: p.SessionID}, bridgeproto.PermissionRequestBody{
					RequestID: "perm-all7", ToolName: "run_command", Options: opts,
				})
				_ = client.Reply(id, map[string]any{
					"outcome": map[string]any{"outcome": "selected", "optionId": "allow_prefix"},
				})
			case "elicitation/create":
				var p struct {
					ServerName      string          `json:"serverName"`
					Message         string          `json:"message"`
					Mode            string          `json:"mode"`
					RequestedSchema json.RawMessage `json:"requestedSchema"`
				}
				_ = json.Unmarshal(params, &p)
				_, _ = busWriter.Write(bridgeproto.Header{SessionID: "all7"}, bridgeproto.ElicitationRequestBody{
					RequestID: "elicit-all7", ServerName: p.ServerName, Message: p.Message, Mode: p.Mode, RequestedSchema: p.RequestedSchema,
				})
				_ = client.Reply(id, map[string]any{
					"action":  "accept",
					"content": map[string]any{"env": "staging", "dryRun": true},
				})
			}
		},
	)

	if _, err := client.Call("initialize", map[string]any{"protocolVersion": 1}); err != nil {
		t.Fatalf("initialize: %v", err)
	}
	newRaw, err := client.Call("session/new", map[string]any{"cwd": home, "mcpServers": []any{}})
	if err != nil {
		t.Fatalf("session/new: %v", err)
	}
	var sess struct {
		SessionID string `json:"sessionId"`
	}
	_ = json.Unmarshal(newRaw, &sess)

	promptRaw, err := client.Call("session/prompt", map[string]any{
		"sessionId": sess.SessionID,
		"prompt":    []map[string]any{{"type": "text", "text": "@scenario:all7"}},
	})
	if err != nil {
		t.Fatalf("session/prompt all7: %v", err)
	}
	var pr struct {
		StopReason string            `json:"stopReason"`
		Usage      *fakeagy.ACPUsage `json:"usage"`
	}
	if err := json.Unmarshal(promptRaw, &pr); err != nil || pr.StopReason != "end_turn" || pr.Usage == nil || pr.Usage.ThoughtTokens != 480 {
		t.Fatalf("unexpected prompt result: %s", promptRaw)
	}

	wantSeen := []string{
		"config_option_update",
		"plan",
		"agent_thought_chunk",
		"agent_message_chunk",
		"tool_call",
		"tool_call_update",
		"usage_update",
		"session_info_update",
		"req:session/request_permission",
		"req:elicitation/create",
	}
	mu.Lock()
	for _, k := range wantSeen {
		if !seen[k] {
			t.Errorf("missing expected ACP event/request %q", k)
		}
	}
	mu.Unlock()

	var (
		gotConfig, gotPlan6, gotInProgress, gotMultiDiffTerm, gotUsageThought, gotMultiPerm, gotElicit, gotSubagent bool
	)
	if _, err := bridgeproto.ReplayLog(bytes.NewReader(busBuf.Bytes()), bridgeproto.ReplayOptions{}, func(f bridgeproto.Frame, body bridgeproto.Body) error {
		switch b := body.(type) {
		case bridgeproto.ConfigOptionsUpdatedBody:
			if len(b.ConfigOptions) == 3 {
				gotConfig = true
			}
		case bridgeproto.PlanUpdateBody:
			if len(b.Entries) == 6 && b.Entries[3].Status == bridgeproto.PlanFailed && b.Entries[4].Status == bridgeproto.PlanCancelled && b.Entries[5].Status == bridgeproto.PlanSkipped && b.Entries[1].Priority == bridgeproto.PlanPriorityHigh {
				gotPlan6 = true
			}
		case bridgeproto.ToolUpdateBody:
			if b.Status == bridgeproto.ToolInProgress && len(b.Terminals) == 1 && len(b.Locations) == 2 {
				gotInProgress = true
			}
		case bridgeproto.ToolResultBody:
			if len(b.Diffs) == 2 && len(b.Terminals) == 1 && b.Terminals[0].ExitCode != nil && *b.Terminals[0].ExitCode == 0 {
				gotMultiDiffTerm = true
			}
			if f.ParentAgentID != "" {
				gotSubagent = true
			}
		case bridgeproto.UsageUpdateBody:
			if b.TurnUsage != nil && b.TurnUsage.ThoughtTokens == 480 {
				gotUsageThought = true
			}
		case bridgeproto.PermissionRequestBody:
			if len(b.Options) == 5 {
				gotMultiPerm = true
			}
		case bridgeproto.ElicitationRequestBody:
			if b.ServerName == "deploy-mcp" && bytes.Contains(b.RequestedSchema, []byte(`"staging"`)) {
				gotElicit = true
			}
		}
		return nil
	}); err != nil {
		t.Fatalf("bridgeproto ReplayLog: %v", err)
	}
	if !gotConfig || !gotPlan6 || !gotInProgress || !gotMultiDiffTerm || !gotUsageThought || !gotMultiPerm || !gotElicit || !gotSubagent {
		t.Fatalf("missing capability in bridgeproto replay: cfg=%v plan6=%v inprog=%v diffTerm=%v thought=%v perm=%v elicit=%v sub=%v",
			gotConfig, gotPlan6, gotInProgress, gotMultiDiffTerm, gotUsageThought, gotMultiPerm, gotElicit, gotSubagent)
	}

	replies := srv.RecordedReplies()
	if len(replies) != 2 {
		t.Fatalf("expected 2 reverse replies recorded on server, got %d", len(replies))
	}
}

func TestFakeAgyCancelMidTurnAndWaitMark(t *testing.T) {
	home, _ := isolatedEnv(t)
	scenarioPath := filepath.Join(home, "scenario.jsonl")
	if err := fakeagy.WriteScenarioFile(scenarioPath, []fakeagy.Turn{
		{
			Steps: []fakeagy.Step{
				{Text: "before-wait"},
				{WaitMark: "go-now", WaitMs: 5000},
				{Text: "after-wait"},
			},
		},
		{
			Steps: []fakeagy.Step{
				{PauseMs: 5000},
				{Text: "never-reached"},
			},
		},
	}); err != nil {
		t.Fatalf("WriteScenarioFile: %v", err)
	}

	cliToSrvR, cliToSrvW := io.Pipe()
	srvToCliR, srvToCliW := io.Pipe()
	srv := fakeagy.NewServer(fakeagy.Config{
		Home:         home,
		Cwd:          home,
		ScenarioPath: scenarioPath,
	}, cliToSrvR, srvToCliW)

	ctx, cancel := context.WithCancel(context.Background())
	srvDone := make(chan error, 1)
	go func() {
		srvDone <- srv.Serve(ctx)
		_ = srvToCliW.Close()
	}()
	t.Cleanup(func() {
		cancel()
		_ = cliToSrvW.Close()
		_ = cliToSrvR.Close()
		_ = srvToCliR.Close()
		<-srvDone
	})

	beforeCh := make(chan struct{}, 1)
	client := newTestRPCClient(cliToSrvW, srvToCliR,
		func(method string, params json.RawMessage) {
			if strings.Contains(string(params), "before-wait") {
				select {
				case beforeCh <- struct{}{}:
				default:
				}
			}
		},
		nil,
	)

	_, _ = client.Call("initialize", map[string]any{"protocolVersion": 1})
	newRaw, err := client.Call("session/new", map[string]any{"cwd": home, "mcpServers": []any{}})
	if err != nil {
		t.Fatal(err)
	}
	var sess struct {
		SessionID string `json:"sessionId"`
	}
	_ = json.Unmarshal(newRaw, &sess)

	// Turn 1: 等待标记文件放行。
	turn1Done := make(chan json.RawMessage, 1)
	go func() {
		raw, _ := client.Call("session/prompt", map[string]any{
			"sessionId": sess.SessionID,
			"prompt":    []map[string]any{{"type": "text", "text": "t1"}},
		})
		turn1Done <- raw
	}()
	<-beforeCh
	markPath := filepath.Join(filepath.Dir(scenarioPath), "marks", "go-now")
	if err := os.MkdirAll(filepath.Dir(markPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(markPath, []byte("ok"), 0o644); err != nil {
		t.Fatal(err)
	}
	if raw := <-turn1Done; !strings.Contains(string(raw), `"end_turn"`) {
		t.Fatalf("turn 1 should complete after waitMark, got %s", raw)
	}

	// Turn 2: session/cancel 取消暂停中的轮次。
	turn2Done := make(chan json.RawMessage, 1)
	go func() {
		raw, _ := client.Call("session/prompt", map[string]any{
			"sessionId": sess.SessionID,
			"prompt":    []map[string]any{{"type": "text", "text": "t2"}},
		})
		turn2Done <- raw
	}()
	time.Sleep(30 * time.Millisecond)
	if err := client.Notify("session/cancel", map[string]any{"sessionId": sess.SessionID}); err != nil {
		t.Fatalf("session/cancel: %v", err)
	}
	select {
	case raw := <-turn2Done:
		if !strings.Contains(string(raw), `"cancelled"`) {
			t.Fatalf("expected stopReason cancelled, got %s", raw)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for cancelled prompt")
	}
}

func TestFakeAgyExitStepWithOpenStdin(t *testing.T) {
	home, _ := isolatedEnv(t)
	exit42 := 42
	scenarioPath := filepath.Join(home, "exit-scenario.jsonl")
	if err := fakeagy.WriteScenarioFile(scenarioPath, []fakeagy.Turn{
		{
			Steps: []fakeagy.Step{
				{Text: "about-to-crash"},
				{ExitCode: &exit42},
			},
		},
	}); err != nil {
		t.Fatalf("WriteScenarioFile: %v", err)
	}
	t.Setenv(fakeagy.EnvScenario, scenarioPath)

	cliToSrvR, cliToSrvW := io.Pipe()
	srvToCliR, srvToCliW := io.Pipe()
	var stderrBuf bytes.Buffer

	cliExitCh := make(chan int, 1)
	go func() {
		cliExitCh <- fakeagy.RunCLI([]string{"acp", "--process-per-session"}, cliToSrvR, srvToCliW, &stderrBuf)
		_ = srvToCliW.Close()
	}()
	t.Cleanup(func() {
		_ = cliToSrvW.Close()
		_ = cliToSrvR.Close()
		_ = srvToCliR.Close()
	})

	client := newTestRPCClient(cliToSrvW, srvToCliR, nil, nil)
	if _, err := client.Call("initialize", map[string]any{"protocolVersion": 1}); err != nil {
		t.Fatalf("initialize: %v", err)
	}
	newRaw, err := client.Call("session/new", map[string]any{"cwd": home, "mcpServers": []any{}})
	if err != nil {
		t.Fatalf("session/new: %v", err)
	}
	var sess struct {
		SessionID string `json:"sessionId"`
	}
	_ = json.Unmarshal(newRaw, &sess)

	// 故意保持 stdin（cliToSrvW）打开，验证 step.ExitCode 会立即结束 RunCLI 并返回指定退出码。
	go func() {
		_, _ = client.Call("session/prompt", map[string]any{
			"sessionId": sess.SessionID,
			"prompt":    []map[string]any{{"type": "text", "text": "crash now"}},
		})
	}()

	select {
	case code := <-cliExitCh:
		if code != 42 {
			t.Fatalf("RunCLI exit code = %d, want 42 (stderr=%s)", code, stderrBuf.String())
		}
	case <-time.After(3 * time.Second):
		t.Fatalf("RunCLI hung on step.ExitCode while stdin stayed open (stderr=%s)", stderrBuf.String())
	}
}

func TestFakeAgyOverlappingPromptCancelPreservesActiveTurn(t *testing.T) {
	home, _ := isolatedEnv(t)
	cliToSrvR, cliToSrvW := io.Pipe()
	srvToCliR, srvToCliW := io.Pipe()

	srv := fakeagy.NewServer(fakeagy.Config{
		Home: home,
		Cwd:  home,
		Turns: []fakeagy.Turn{
			{Steps: []fakeagy.Step{{Text: "turn1-started"}, {PauseMs: 5000}}},
			{Steps: []fakeagy.Step{{Text: "turn2-started"}, {PauseMs: 5000}}},
		},
	}, cliToSrvR, srvToCliW)

	ctx, cancel := context.WithCancel(context.Background())
	srvDone := make(chan error, 1)
	go func() {
		srvDone <- srv.Serve(ctx)
		_ = srvToCliW.Close()
	}()
	t.Cleanup(func() {
		cancel()
		_ = cliToSrvW.Close()
		_ = cliToSrvR.Close()
		_ = srvToCliR.Close()
		<-srvDone
	})

	t1Started := make(chan struct{}, 1)
	t2Started := make(chan struct{}, 1)
	client := newTestRPCClient(cliToSrvW, srvToCliR, func(method string, params json.RawMessage) {
		s := string(params)
		if strings.Contains(s, "turn1-started") {
			select {
			case t1Started <- struct{}{}:
			default:
			}
		}
		if strings.Contains(s, "turn2-started") {
			select {
			case t2Started <- struct{}{}:
			default:
			}
		}
	}, nil)

	if _, err := client.Call("initialize", map[string]any{"protocolVersion": 1}); err != nil {
		t.Fatal(err)
	}
	newRaw, err := client.Call("session/new", map[string]any{"cwd": home, "mcpServers": []any{}})
	if err != nil {
		t.Fatal(err)
	}
	var sess struct {
		SessionID string `json:"sessionId"`
	}
	_ = json.Unmarshal(newRaw, &sess)

	// 1. 发起第 1 轮并等其进入 pause。
	turn1Done := make(chan json.RawMessage, 1)
	go func() {
		raw, _ := client.Call("session/prompt", map[string]any{
			"sessionId": sess.SessionID,
			"prompt":    []map[string]any{{"type": "text", "text": "t1"}},
		})
		turn1Done <- raw
	}()
	<-t1Started

	// 2. 重叠发起第 2 轮，应自动取消第 1 轮；等第 1 轮返回且第 2 轮进入 pause（确保第 1 轮 defer 已执行）。
	turn2Done := make(chan json.RawMessage, 1)
	go func() {
		raw, _ := client.Call("session/prompt", map[string]any{
			"sessionId": sess.SessionID,
			"prompt":    []map[string]any{{"type": "text", "text": "t2"}},
		})
		turn2Done <- raw
	}()
	select {
	case raw := <-turn1Done:
		if !strings.Contains(string(raw), `"cancelled"`) {
			t.Fatalf("turn 1 should be cancelled by overlapping prompt, got %s", raw)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for turn 1 cancellation")
	}
	<-t2Started

	// 3. 发送 session/cancel，必须仍能取消第 2 轮（验证第 1 轮 defer 未误清第 2 轮 activeCancel）。
	if err := client.Notify("session/cancel", map[string]any{"sessionId": sess.SessionID}); err != nil {
		t.Fatalf("session/cancel: %v", err)
	}
	select {
	case raw := <-turn2Done:
		if !strings.Contains(string(raw), `"cancelled"`) {
			t.Fatalf("turn 2 should be cancelled by session/cancel, got %s", raw)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for turn 2 cancellation: activeCancel was clobbered")
	}
}
