package fakeagy

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// DefaultVersion 是 fakeagy 默认通告的 Antigravity CLI 版本（满足 agybridge >= 1.6.2 门槛）。
const DefaultVersion = "1.6.2"

// Config 控制 fakeagy ACP 服务器的初始能力、模型、配置项与剧本来源。
type Config struct {
	Version          string
	TierName         string
	Home             string
	Cwd              string
	ScenarioPath     string
	Turns            []Turn
	DefaultPreset    string
	ConfigOptions    []ACPConfigOption
	AvailableModels  []ACPModelItem
	Commands         []ACPCommand
	DefaultMCPBin    string
	MCPCallTimeout   time.Duration // 单次 mcpCall 默认超时；<=0 使用 DefaultMCPCallTimeout
	EmitMCPToolCall  bool          // 默认 false；显式开启时所有 mcpCall 发送标准 ACP tool_call / tool_call_update
	OnProcessExitReq func(code int)
}

// RecordedReply 记录客户端对反向 JSON-RPC 请求（permission / elicitation）的应答，便于测试断言。
type RecordedReply struct {
	Method string
	Result json.RawMessage
	Error  string
}

type rpcEnvelope struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type pendingReverse struct {
	ch chan rpcEnvelope
}

// Server 是一个零外部依赖的纯 Go ACP JSON-RPC 2.0 服务端，可在进程内通过 io.Pipe 驱动，
// 也可通过 RunCLI 作为独立可执行程序被 agybridge / devicetest / acceptance 调用。
type Server struct {
	cfg     Config
	in      io.Reader
	out     io.Writer
	writeMu sync.Mutex

	mu            sync.Mutex
	sessionID     string
	sessionClosed bool
	configOptions []ACPConfigOption
	models        []ACPModelItem
	commands      []ACPCommand
	turnIndex     int
	nextRevID     int64
	pendingRev    map[string]*pendingReverse
	activeCancel  context.CancelFunc
	activeTurnGen uint64
	turnWG        sync.WaitGroup

	// 观测字段，供测试核验客户端发来的握手、分叉参数与反向应答。
	LastInitParams   json.RawMessage
	LastOpenMethod   string
	LastOpenParams   json.RawMessage
	LastPromptParams json.RawMessage
	Replies          []RecordedReply
	ExitCode         int
}

// NewServer 创建 ACP 测试替身服务端。
func NewServer(cfg Config, in io.Reader, out io.Writer) *Server {
	s := &Server{
		cfg:        cfg,
		in:         in,
		out:        out,
		pendingRev: map[string]*pendingReverse{},
	}
	s.configOptions = defaultConfigOptions(cfg.ConfigOptions)
	s.models = defaultModels(cfg.AvailableModels)
	s.commands = defaultCommands(cfg.Commands)
	return s
}

func defaultConfigOptions(custom []ACPConfigOption) []ACPConfigOption {
	if len(custom) > 0 {
		return slices.Clone(custom)
	}
	return []ACPConfigOption{
		{
			ID:           "model",
			Category:     "model",
			Name:         "Model",
			Type:         "select",
			CurrentValue: "gemini-pro-fake",
			Options: []ACPConfigChoice{
				{Value: "gemini-pro-fake", Name: "Gemini Pro Fake", Description: "Default fake model"},
				{Value: "gemini-flash-fake", Name: "Gemini Flash Fake", Description: "Fast fake model"},
			},
		},
		{
			ID:           "thought_level",
			Category:     "thought_level",
			Name:         "Thinking",
			Type:         "select",
			CurrentValue: "medium",
			Options: []ACPConfigChoice{
				{Value: "low", Name: "Low"},
				{Value: "medium", Name: "Medium"},
				{Value: "high", Name: "High"},
			},
		},
		{
			ID:           "mode",
			Category:     "mode",
			Name:         "Permission Mode",
			Type:         "select",
			CurrentValue: "default",
			Options: []ACPConfigChoice{
				{Value: "default", Name: "Default"},
				{Value: "accept-edits", Name: "Accept Edits"},
				{Value: "plan", Name: "Plan"},
				{Value: "auto", Name: "Auto"},
			},
		},
	}
}

func defaultModels(custom []ACPModelItem) []ACPModelItem {
	if len(custom) > 0 {
		return slices.Clone(custom)
	}
	return []ACPModelItem{
		{ModelID: "gemini-pro-fake-low", Name: "Gemini Pro Fake (Low)"},
		{ModelID: "gemini-pro-fake-medium", Name: "Gemini Pro Fake (Medium)"},
		{ModelID: "gemini-pro-fake-high", Name: "Gemini Pro Fake (High)"},
		{ModelID: "gemini-flash-fake", Name: "Gemini Flash Fake"},
	}
}

func defaultCommands(custom []ACPCommand) []ACPCommand {
	if len(custom) > 0 {
		return slices.Clone(custom)
	}
	return []ACPCommand{
		{Name: "compact", Description: "Compact conversation context"},
		{Name: "boost", Description: "Boost multi-agent execution"},
		{Name: "clear", Description: "Clear conversation"},
	}
}

// Serve 阻塞读取 stdin 的 JSON-RPC 2.0 帧直到输入结束或 ctx 取消。
func (s *Server) Serve(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	serveCtx, cancelServe := context.WithCancel(ctx)
	defer func() {
		cancelServe()
		s.cancelActiveTurn()
		s.failAllPendingReverse()
		s.turnWG.Wait()
	}()

	type readResult struct {
		line []byte
		err  error
	}
	lines := make(chan readResult)
	go func() {
		defer close(lines)
		br := bufio.NewReaderSize(s.in, 256*1024)
		for {
			line, err := br.ReadBytes('\n')
			trimmed := bytes.TrimSpace(line)
			var cp []byte
			if len(trimmed) > 0 {
				cp = append([]byte(nil), trimmed...)
			}
			select {
			case lines <- readResult{line: cp, err: err}:
			case <-serveCtx.Done():
				return
			}
			if err != nil {
				return
			}
		}
	}()

	for {
		select {
		case <-serveCtx.Done():
			return serveCtx.Err()
		case item, ok := <-lines:
			if !ok {
				return nil
			}
			if len(item.line) > 0 {
				s.handleLine(serveCtx, item.line)
			}
			if item.err != nil {
				if errors.Is(item.err, io.EOF) {
					return nil
				}
				return item.err
			}
		}
	}
}

// RecordedReplies 返回客户端对反向请求的应答快照（并发安全）。
func (s *Server) RecordedReplies() []RecordedReply {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.Replies)
}

// ConfigOptionsSnapshot 返回当前服务端生效的 configOptions 快照。
func (s *Server) ConfigOptionsSnapshot() []ACPConfigOption {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.configOptions)
}

func (s *Server) handleLine(ctx context.Context, line []byte) {
	var msg rpcEnvelope
	if json.Unmarshal(line, &msg) != nil {
		return
	}
	// 客户端对服务端反向请求的应答（没有 method，有 id）。
	if msg.Method == "" && len(msg.ID) > 0 {
		s.deliverReverseReply(msg)
		return
	}
	switch msg.Method {
	case "initialize":
		s.handleInitialize(msg)
	case "session/new", "session/resume", "session/fork":
		s.handleSessionOpen(msg)
	case "session/set_config_option":
		s.handleSetConfigOption(msg)
	case "session/prompt":
		s.turnWG.Add(1)
		go func() {
			defer s.turnWG.Done()
			s.handlePrompt(ctx, msg)
		}()
	case "session/cancel":
		s.cancelActiveTurn()
	case "session/close":
		s.handleSessionClose(msg)
	default:
		if len(msg.ID) > 0 {
			s.replyError(msg.ID, -32601, "Method not found: "+msg.Method)
		}
	}
}

func (s *Server) handleInitialize(msg rpcEnvelope) {
	s.mu.Lock()
	s.LastInitParams = append(json.RawMessage(nil), msg.Params...)
	ver := cmp.Or(strings.TrimSpace(s.cfg.Version), DefaultVersion)
	s.mu.Unlock()

	s.replyResult(msg.ID, map[string]any{
		"protocolVersion": 1,
		"agentInfo": map[string]any{
			"name":    "Antigravity ACP Server",
			"version": ver,
		},
		"agentCapabilities": map[string]any{
			"loadSession": true,
			"_meta": map[string]any{
				"antigravity": map[string]any{
					"turnUsage": true,
					"systemPrompt": map[string]any{
						"append": true,
					},
				},
			},
		},
		"authMethods": []map[string]any{
			{"id": "google", "name": "Google"},
		},
	})
}

func (s *Server) handleSessionOpen(msg rpcEnvelope) {
	var params struct {
		SessionID string `json:"sessionId"`
		Cwd       string `json:"cwd"`
	}
	_ = json.Unmarshal(msg.Params, &params)

	s.mu.Lock()
	s.LastOpenMethod = msg.Method
	s.LastOpenParams = append(json.RawMessage(nil), msg.Params...)
	switch msg.Method {
	case "session/resume":
		s.sessionID = cmp.Or(params.SessionID, newUUIDv4())
	case "session/fork":
		s.sessionID = newUUIDv4()
	default:
		s.sessionID = newUUIDv4()
	}
	s.sessionClosed = false
	sid := s.sessionID
	opts := slices.Clone(s.configOptions)
	models := slices.Clone(s.models)
	cmds := slices.Clone(s.commands)
	curModel := s.currentConfigValueLocked("model")
	tier := strings.TrimSpace(s.cfg.TierName)
	s.mu.Unlock()

	res := map[string]any{
		"sessionId":     sid,
		"configOptions": opts,
		"models": map[string]any{
			"currentModelId":  curModel,
			"availableModels": models,
		},
	}
	if tier != "" {
		res["_meta"] = map[string]any{
			"antigravity": map[string]any{
				"tier": map[string]any{"name": tier},
			},
		}
	}
	s.replyResult(msg.ID, res)
	if len(cmds) > 0 {
		s.emitUpdate(sid, map[string]any{
			"sessionUpdate":     "available_commands_update",
			"availableCommands": cmds,
		})
	}
}

func (s *Server) handleSetConfigOption(msg rpcEnvelope) {
	var params struct {
		SessionID string `json:"sessionId"`
		ConfigID  string `json:"configId"`
		Value     string `json:"value"`
	}
	if json.Unmarshal(msg.Params, &params) != nil || params.ConfigID == "" {
		s.replyError(msg.ID, -32602, "Invalid params")
		return
	}

	s.mu.Lock()
	updated := false
	for i := range s.configOptions {
		if s.configOptions[i].ID == params.ConfigID {
			s.configOptions[i].CurrentValue = params.Value
			updated = true
			break
		}
	}
	if !updated {
		// 支持动态未知 configId（保持无损往返）。
		s.configOptions = append(s.configOptions, ACPConfigOption{
			ID:           params.ConfigID,
			Category:     "custom",
			CurrentValue: params.Value,
		})
	}
	opts := slices.Clone(s.configOptions)
	s.mu.Unlock()

	s.replyResult(msg.ID, map[string]any{"configOptions": opts})
}

func (s *Server) handleSessionClose(msg rpcEnvelope) {
	s.cancelActiveTurn()
	s.mu.Lock()
	s.sessionClosed = true
	s.mu.Unlock()
	s.replyResult(msg.ID, map[string]any{})
}

func (s *Server) handlePrompt(parentCtx context.Context, msg rpcEnvelope) {
	var params struct {
		SessionID string `json:"sessionId"`
		Prompt    []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"prompt"`
	}
	_ = json.Unmarshal(msg.Params, &params)

	var promptParts []string
	for _, blk := range params.Prompt {
		if blk.Type == "text" && blk.Text != "" {
			promptParts = append(promptParts, blk.Text)
		}
	}
	promptText := strings.Join(promptParts, "\n")

	turnCtx, cancelTurn := context.WithCancel(parentCtx)
	s.mu.Lock()
	s.LastPromptParams = append(json.RawMessage(nil), msg.Params...)
	if s.activeCancel != nil {
		s.activeCancel()
	}
	s.activeTurnGen++
	myGen := s.activeTurnGen
	s.activeCancel = cancelTurn
	sid := cmp.Or(params.SessionID, s.sessionID)
	s.mu.Unlock()
	defer func() {
		cancelTurn()
		s.mu.Lock()
		if s.activeTurnGen == myGen {
			s.activeCancel = nil
		}
		s.mu.Unlock()
	}()

	turn, err := s.nextTurn(promptText)
	if err != nil {
		s.replyError(msg.ID, -32000, err.Error())
		return
	}

	if turn.Title != "" {
		s.emitUpdate(sid, map[string]any{
			"sessionUpdate": "session_info_update",
			"title":         turn.Title,
		})
	}

	for _, step := range turn.Steps {
		if turnCtx.Err() != nil {
			s.replyResult(msg.ID, map[string]any{"stopReason": "cancelled"})
			return
		}
		if step.ExitCode != nil {
			s.mu.Lock()
			s.ExitCode = *step.ExitCode
			cb := s.cfg.OnProcessExitReq
			s.mu.Unlock()
			if cb != nil {
				cb(*step.ExitCode)
			}
			return
		}
		if step.RPCError != nil {
			code := step.RPCError.Code
			if code == 0 {
				code = -32000
			}
			s.replyError(msg.ID, code, cmp.Or(step.RPCError.Message, "fakeagy scripted error"))
			return
		}
		if err := s.execStep(turnCtx, sid, step); err != nil {
			if errors.Is(err, context.Canceled) {
				s.replyResult(msg.ID, map[string]any{"stopReason": "cancelled"})
				return
			}
			s.replyError(msg.ID, -32000, err.Error())
			return
		}
	}

	if turnCtx.Err() != nil {
		s.replyResult(msg.ID, map[string]any{"stopReason": "cancelled"})
		return
	}

	res := map[string]any{
		"stopReason": cmp.Or(turn.StopReason, "end_turn"),
	}
	if turn.Usage != nil {
		res["usage"] = turn.Usage
	}
	s.replyResult(msg.ID, res)
}

func (s *Server) nextTurn(promptText string) (Turn, error) {
	// 1. 允许提示词中通过 @scenario:<preset> 显式触发内置能力场景。
	for line := range strings.SplitSeq(promptText, "\n") {
		if rest, ok := strings.CutPrefix(strings.TrimSpace(line), "@scenario:"); ok {
			if preset, found := PresetTurn(strings.TrimSpace(rest)); found {
				return preset, nil
			}
		}
	}

	// 2. 进程内显式配置的 Turns。
	s.mu.Lock()
	if len(s.cfg.Turns) > 0 {
		idx := s.turnIndex
		s.turnIndex++
		if idx < len(s.cfg.Turns) {
			t := s.cfg.Turns[idx]
			s.mu.Unlock()
			return t, nil
		}
		s.mu.Unlock()
		return Turn{}, fmt.Errorf("fakeagy: no turn #%d in configured scenario", idx+1)
	}
	scenarioPath := s.cfg.ScenarioPath
	defaultPreset := s.cfg.DefaultPreset
	s.mu.Unlock()

	// 3. 文件剧本（多进程共享进度）。
	if scenarioPath != "" {
		turns, err := LoadScenarioFile(scenarioPath)
		if err != nil {
			return Turn{}, err
		}
		turnNo, err := ClaimSharedTurn(scenarioPath)
		if err != nil {
			return Turn{}, err
		}
		if turnNo < 1 || turnNo > len(turns) {
			return Turn{}, fmt.Errorf("fakeagy: scenario %s has no turn #%d", scenarioPath, turnNo)
		}
		return turns[turnNo-1], nil
	}

	// 4. 默认 preset。
	if defaultPreset != "" {
		if preset, ok := PresetTurn(defaultPreset); ok {
			return preset, nil
		}
	}

	// 5. 默认回声回复，保证零配置即可完成基本握手与对话流。
	reply := "echo: " + strings.TrimSpace(promptText)
	return Turn{
		Steps: []Step{
			{Text: reply, MessageID: "step-echo-1"},
		},
		StopReason: "end_turn",
		Usage: &ACPUsage{
			InputTokens:   100,
			OutputTokens:  20,
			ThoughtTokens: 5,
			TotalTokens:   120,
		},
	}, nil
}

func (s *Server) execStep(ctx context.Context, sid string, step Step) error {
	if len(step.RawUpdate) > 0 {
		s.emitRawUpdate(sid, step.RawUpdate)
		return nil
	}
	if len(step.ConfigOptions) > 0 {
		s.mu.Lock()
		s.configOptions = slices.Clone(step.ConfigOptions)
		opts := slices.Clone(s.configOptions)
		s.mu.Unlock()
		s.emitUpdate(sid, map[string]any{
			"sessionUpdate": "config_option_update",
			"configOptions": opts,
		})
	}
	if len(step.Commands) > 0 {
		s.mu.Lock()
		s.commands = slices.Clone(step.Commands)
		s.mu.Unlock()
		s.emitUpdate(sid, map[string]any{
			"sessionUpdate":     "available_commands_update",
			"availableCommands": step.Commands,
		})
	}
	if step.Title != "" {
		s.emitUpdate(sid, map[string]any{
			"sessionUpdate": "session_info_update",
			"title":         step.Title,
		})
	}
	if step.Plan != nil {
		entries := step.Plan.Entries
		if entries == nil {
			entries = []ACPPlanEntry{}
		}
		s.emitUpdate(sid, map[string]any{
			"sessionUpdate": "plan",
			"entries":       entries,
		})
	}
	if step.Thinking != "" {
		if err := s.emitChunks(ctx, sid, "agent_thought_chunk", step.Thinking, step.Chunk, step.DelayMs, step.MessageID); err != nil {
			return err
		}
	}
	if step.Text != "" {
		if err := s.emitChunks(ctx, sid, "agent_message_chunk", step.Text, step.Chunk, step.DelayMs, step.MessageID); err != nil {
			return err
		}
	}
	if step.Tool != nil {
		if err := s.execToolStep(ctx, sid, step.Tool); err != nil {
			return err
		}
	}
	if len(step.ParallelTools) > 0 {
		if err := s.execParallelToolSteps(ctx, sid, step.ParallelTools); err != nil {
			return err
		}
	}
	if step.Permission != nil {
		if err := s.execPermissionStep(ctx, sid, step.Permission); err != nil {
			return err
		}
	}
	if step.Elicitation != nil {
		if err := s.execElicitationStep(ctx, sid, step.Elicitation); err != nil {
			return err
		}
	}
	if step.MCPCall != nil {
		if err := s.execMCPCallStep(ctx, sid, step.MCPCall); err != nil {
			return err
		}
	}
	if step.Usage != nil {
		u := map[string]any{
			"sessionUpdate": "usage_update",
			"used":          step.Usage.Used,
		}
		if step.Usage.Size > 0 {
			u["size"] = step.Usage.Size
		}
		if step.Usage.TurnUsage != nil {
			u["_meta"] = map[string]any{
				"antigravity": map[string]any{
					"turnUsage": step.Usage.TurnUsage,
				},
			}
		}
		s.emitUpdate(sid, u)
	}
	if step.PauseMs > 0 {
		if err := sleepCtx(ctx, time.Duration(step.PauseMs)*time.Millisecond); err != nil {
			return err
		}
	}
	if step.WaitMark != "" {
		if err := s.waitForMark(ctx, step.WaitMark, step.WaitMs); err != nil {
			return err
		}
	}
	return nil
}

func (s *Server) execMCPCallStep(ctx context.Context, sid string, mc *MCPCallStep) error {
	bin := cmp.Or(mc.ServerBin, s.cfg.DefaultMCPBin)
	timeout := s.mcpCallTimeout(mc)
	emitToolCall := mc.EmitToolCall || s.cfg.EmitMCPToolCall
	args := normalizeMCPArguments(mc.Arguments)

	var callID string
	if emitToolCall {
		callID = cmp.Or(strings.TrimSpace(mc.ToolCallID), "call-mcp-"+newUUIDv4()[:8])
		serverName := cmp.Or(strings.TrimSpace(mc.ServerName), DefaultMCPServerName)
		s.emitUpdate(sid, map[string]any{
			"sessionUpdate": "tool_call",
			"toolCallId":    callID,
			"name":          "call_mcp_tool",
			"title":         mc.ToolName,
			"kind":          "other",
			"status":        "in_progress",
			"rawInput": map[string]any{
				"ServerName": serverName,
				"ToolName":   mc.ToolName,
				"Arguments":  args,
			},
		})
	}

	res, err := callStdioMCPTool(ctx, bin, mc.ToolName, args, timeout)
	if err != nil {
		if emitToolCall {
			status := "failed"
			if errors.Is(err, context.Canceled) {
				status = "cancelled"
			}
			s.emitUpdate(sid, map[string]any{
				"sessionUpdate": "tool_call_update",
				"toolCallId":    callID,
				"name":          "call_mcp_tool",
				"title":         mc.ToolName,
				"kind":          "other",
				"status":        status,
				"content": []ACPToolBlock{
					{Type: "content", Content: &ACPInnerBlock{Type: "text", Text: err.Error()}},
				},
			})
		}
		return err
	}

	if !emitToolCall {
		s.emitUpdate(sid, map[string]any{
			"sessionUpdate": "agent_message_chunk",
			"content":       map[string]any{"type": "text", "text": string(res)},
		})
		return nil
	}

	status, blocks := mcpResultToToolUpdate(res)
	upd := map[string]any{
		"sessionUpdate": "tool_call_update",
		"toolCallId":    callID,
		"name":          "call_mcp_tool",
		"title":         mc.ToolName,
		"kind":          "other",
		"status":        status,
	}
	if trimmed := bytes.TrimSpace(res); len(trimmed) > 0 {
		upd["rawOutput"] = json.RawMessage(trimmed)
	}
	if len(blocks) > 0 {
		upd["content"] = blocks
	}
	s.emitUpdate(sid, upd)
	return nil
}

func (s *Server) mcpCallTimeout(mc *MCPCallStep) time.Duration {
	if mc.TimeoutMs > 0 {
		return time.Duration(mc.TimeoutMs) * time.Millisecond
	}
	if s.cfg.MCPCallTimeout > 0 {
		return s.cfg.MCPCallTimeout
	}
	return DefaultMCPCallTimeout
}

func (s *Server) emitChunks(ctx context.Context, sid, updateKind, full string, chunkSize, delayMs int, messageID string) error {
	runes := []rune(full)
	if chunkSize <= 0 || chunkSize >= len(runes) {
		u := map[string]any{
			"sessionUpdate": updateKind,
			"content":       map[string]any{"type": "text", "text": full},
		}
		if messageID != "" {
			u["messageId"] = messageID
		}
		s.emitUpdate(sid, u)
		return nil
	}
	for i := 0; i < len(runes); i += chunkSize {
		if delayMs > 0 {
			if err := sleepCtx(ctx, time.Duration(delayMs)*time.Millisecond); err != nil {
				return err
			}
		} else if ctx.Err() != nil {
			return ctx.Err()
		}
		end := min(i+chunkSize, len(runes))
		u := map[string]any{
			"sessionUpdate": updateKind,
			"content":       map[string]any{"type": "text", "text": string(runes[i:end])},
		}
		if messageID != "" {
			u["messageId"] = messageID
		}
		s.emitUpdate(sid, u)
	}
	return nil
}

func (s *Server) execParallelToolSteps(ctx context.Context, sid string, tools []*ToolStep) error {
	var wg sync.WaitGroup
	errCh := make(chan error, len(tools))
	for _, ts := range tools {
		if ts == nil {
			continue
		}
		wg.Add(1)
		go func(tool *ToolStep) {
			defer wg.Done()
			if err := s.execToolStep(ctx, sid, tool); err != nil {
				errCh <- err
			}
		}(ts)
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		if err != nil {
			return err
		}
	}
	return nil
}

func qualifySubagentCallID(subagentID, callID string) string {
	if subagentID != "" && callID != "" && !strings.Contains(callID, ":") {
		return subagentID + ":" + callID
	}
	return callID
}

func (s *Server) execToolStep(ctx context.Context, sid string, ts *ToolStep) error {
	callID := qualifySubagentCallID(ts.SubagentID, cmp.Or(ts.ToolCallID, "call-"+newUUIDv4()[:8]))
	start := map[string]any{
		"sessionUpdate": "tool_call",
		"toolCallId":    callID,
		"name":          ts.Name,
		"status":        "pending",
	}
	if ts.Title != "" {
		start["title"] = ts.Title
	}
	if ts.Kind != "" {
		start["kind"] = ts.Kind
	}
	if len(ts.RawInput) > 0 {
		start["rawInput"] = ts.RawInput
	}
	if len(ts.Locations) > 0 {
		start["locations"] = ts.Locations
	}
	if len(ts.Meta) > 0 {
		start["_meta"] = ts.Meta
	}
	s.emitUpdate(sid, start)

	phases := ts.Phases
	if len(phases) == 0 {
		phases = []ToolPhase{{
			Status:    cmp.Or(ts.Status, "completed"),
			Title:     ts.Title,
			RawInput:  ts.RawInput,
			RawOutput: ts.RawOutput,
			Locations: ts.Locations,
			Content:   ts.Content,
			Meta:      ts.Meta,
			DelayMs:   ts.DelayMs,
		}}
	}
	for _, ph := range phases {
		if ph.DelayMs > 0 {
			if err := sleepCtx(ctx, time.Duration(ph.DelayMs)*time.Millisecond); err != nil {
				return err
			}
		} else if ctx.Err() != nil {
			return ctx.Err()
		}
		upd := map[string]any{
			"sessionUpdate": "tool_call_update",
			"toolCallId":    callID,
			"name":          cmp.Or(ph.Name, ts.Name),
			"status":        cmp.Or(ph.Status, "completed"),
		}
		if title := cmp.Or(ph.Title, ts.Title); title != "" {
			upd["title"] = title
		}
		if ts.Kind != "" {
			upd["kind"] = ts.Kind
		}
		if len(ph.RawInput) > 0 {
			upd["rawInput"] = ph.RawInput
		}
		if len(ph.RawOutput) > 0 {
			upd["rawOutput"] = ph.RawOutput
		}
		if len(ph.Locations) > 0 {
			upd["locations"] = ph.Locations
		}
		if len(ph.Content) > 0 {
			upd["content"] = ph.Content
		}
		if len(ph.Meta) > 0 {
			upd["_meta"] = ph.Meta
		} else if len(ts.Meta) > 0 {
			upd["_meta"] = ts.Meta
		}
		s.emitUpdate(sid, upd)
	}
	return nil
}

func (s *Server) execPermissionStep(ctx context.Context, sid string, ps *PermissionStep) error {
	callID := qualifySubagentCallID(ps.SubagentID, cmp.Or(ps.ToolCallID, "call-perm-"+newUUIDv4()[:8]))
	tc := map[string]any{
		"toolCallId": callID,
		"name":       ps.Name,
		"status":     "pending",
	}
	if ps.Title != "" {
		tc["title"] = ps.Title
	}
	if ps.Kind != "" {
		tc["kind"] = ps.Kind
	}
	if len(ps.RawInput) > 0 {
		tc["rawInput"] = ps.RawInput
	}
	if len(ps.Locations) > 0 {
		tc["locations"] = ps.Locations
	}
	if len(ps.ToolMeta) > 0 {
		tc["_meta"] = ps.ToolMeta
	}

	params := map[string]any{
		"sessionId": sid,
		"toolCall":  tc,
		"options":   ps.Options,
	}
	if len(ps.Meta) > 0 {
		params["_meta"] = ps.Meta
	}
	resp, err := s.callReverse(ctx, "session/request_permission", params)
	if err != nil {
		return err
	}
	if ps.EmitResult {
		status := "completed"
		text := "permission granted"
		var parsed struct {
			Outcome struct {
				Outcome  string `json:"outcome"`
				OptionID string `json:"optionId"`
			} `json:"outcome"`
		}
		if json.Unmarshal(resp.Result, &parsed) == nil {
			if parsed.Outcome.Outcome == "cancelled" || strings.HasPrefix(parsed.Outcome.OptionID, "reject") {
				status = "failed"
				text = "permission rejected: " + cmp.Or(parsed.Outcome.OptionID, parsed.Outcome.Outcome)
			} else if parsed.Outcome.OptionID != "" {
				text = "selected: " + parsed.Outcome.OptionID
			}
		}
		s.emitUpdate(sid, map[string]any{
			"sessionUpdate": "tool_call_update",
			"toolCallId":    callID,
			"name":          ps.Name,
			"status":        status,
			"content": []ACPToolBlock{
				{Type: "content", Content: &ACPInnerBlock{Type: "text", Text: text}},
			},
		})
	}
	return nil
}

func (s *Server) execElicitationStep(ctx context.Context, sid string, es *ElicitationStep) error {
	params := map[string]any{
		"sessionId":  sid,
		"serverName": cmp.Or(es.ServerName, "Antigravity"),
		"message":    es.Message,
		"mode":       cmp.Or(es.Mode, "form"),
	}
	if callID := qualifySubagentCallID(es.SubagentID, es.ToolCallID); callID != "" {
		params["toolCallId"] = callID
	}
	if es.URL != "" {
		params["url"] = es.URL
	}
	if len(es.RequestedSchema) > 0 {
		params["requestedSchema"] = es.RequestedSchema
	}
	if len(es.Meta) > 0 {
		params["_meta"] = es.Meta
	}
	resp, err := s.callReverse(ctx, "elicitation/create", params)
	if err != nil {
		return err
	}
	if es.EchoAsText {
		s.emitUpdate(sid, map[string]any{
			"sessionUpdate": "agent_message_chunk",
			"content":       map[string]any{"type": "text", "text": "elicitation=" + string(resp.Result)},
		})
	}
	return nil
}

func (s *Server) callReverse(ctx context.Context, method string, params any) (rpcEnvelope, error) {
	s.mu.Lock()
	s.nextRevID++
	idNum := s.nextRevID
	idKey := strconv.FormatInt(idNum, 10)
	pr := &pendingReverse{ch: make(chan rpcEnvelope, 1)}
	s.pendingRev[idKey] = pr
	s.mu.Unlock()

	defer func() {
		s.mu.Lock()
		delete(s.pendingRev, idKey)
		s.mu.Unlock()
	}()

	s.writeJSON(map[string]any{
		"jsonrpc": "2.0",
		"id":      idNum,
		"method":  method,
		"params":  params,
	})

	select {
	case <-ctx.Done():
		return rpcEnvelope{}, ctx.Err()
	case resp, ok := <-pr.ch:
		if !ok {
			return rpcEnvelope{}, context.Canceled
		}
		rec := RecordedReply{Method: method, Result: append(json.RawMessage(nil), resp.Result...)}
		if resp.Error != nil {
			rec.Error = resp.Error.Message
		}
		s.mu.Lock()
		s.Replies = append(s.Replies, rec)
		s.mu.Unlock()
		return resp, nil
	}
}

func (s *Server) deliverReverseReply(msg rpcEnvelope) {
	key := canonicalIDKey(msg.ID)
	s.mu.Lock()
	pr, ok := s.pendingRev[key]
	if ok {
		delete(s.pendingRev, key)
	}
	s.mu.Unlock()
	if ok {
		select {
		case pr.ch <- msg:
		default:
		}
	}
}

func (s *Server) failAllPendingReverse() {
	s.mu.Lock()
	all := s.pendingRev
	s.pendingRev = map[string]*pendingReverse{}
	s.mu.Unlock()
	for _, pr := range all {
		close(pr.ch)
	}
}

func (s *Server) cancelActiveTurn() {
	s.mu.Lock()
	cancel := s.activeCancel
	s.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (s *Server) waitForMark(ctx context.Context, markName string, timeoutMs int) error {
	baseDir := filepath.Dir(s.cfg.ScenarioPath)
	if baseDir == "" || baseDir == "." {
		baseDir = cmp.Or(s.cfg.Home, os.TempDir())
	}
	markPath := filepath.Join(baseDir, "marks", markName)
	if timeoutMs <= 0 {
		timeoutMs = 30000
	}
	deadline := time.Now().Add(time.Duration(timeoutMs) * time.Millisecond)
	for {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if _, err := os.Stat(markPath); err == nil {
			_ = os.Remove(markPath)
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("fakeagy: wait mark %q timed out", markName)
		}
		if err := sleepCtx(ctx, 20*time.Millisecond); err != nil {
			return err
		}
	}
}

func (s *Server) currentConfigValueLocked(id string) string {
	for _, opt := range s.configOptions {
		if opt.ID == id {
			return opt.CurrentValue
		}
	}
	return ""
}

func (s *Server) emitUpdate(sid string, update map[string]any) {
	s.writeJSON(map[string]any{
		"jsonrpc": "2.0",
		"method":  "session/update",
		"params": map[string]any{
			"sessionId": sid,
			"update":    update,
		},
	})
}

func (s *Server) emitRawUpdate(sid string, update json.RawMessage) {
	s.writeJSON(map[string]any{
		"jsonrpc": "2.0",
		"method":  "session/update",
		"params": map[string]any{
			"sessionId": sid,
			"update":    update,
		},
	})
}

func (s *Server) replyResult(id json.RawMessage, result any) {
	s.writeJSON(map[string]any{
		"jsonrpc": "2.0",
		"id":      id,
		"result":  result,
	})
}

func (s *Server) replyError(id json.RawMessage, code int, message string) {
	s.writeJSON(map[string]any{
		"jsonrpc": "2.0",
		"id":      id,
		"error":   rpcError{Code: code, Message: message},
	})
}

func (s *Server) writeJSON(v any) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return
	}
	s.writeMu.Lock()
	_, _ = s.out.Write(buf.Bytes())
	s.writeMu.Unlock()
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

func canonicalIDKey(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	return string(bytes.TrimSpace(raw))
}

func newUUIDv4() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x",
		b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}
