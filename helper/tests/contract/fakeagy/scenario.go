// Package fakeagy 提供零外部依赖的纯 Go Antigravity ACP 测试替身（供 agybridge、
// cli-contracts、tools/devicetest、tools/acceptance 与模拟器测试共用）。
//
// 复用 helper/atomicfile 原子写盘，不调用 bash/jq/flock 等外部程序，不发起网络请求，不触碰真实 $HOME。
package fakeagy

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/dzshzx/Zeta/helper/atomicfile"
	"github.com/dzshzx/Zeta/helper/filelock"
)

// ACPConfigChoice 表示 ACP configOptions[].options[] 中的单个候选项。
type ACPConfigChoice struct {
	Value       string `json:"value"`
	Name        string `json:"name,omitempty"`
	Description string `json:"description,omitempty"`
	Group       string `json:"group,omitempty"`
}

// ACPConfigOption 表示 ACP 动态会话配置项（model / thought_level / mode / 自定义扩展）。
type ACPConfigOption struct {
	ID           string            `json:"id"`
	Category     string            `json:"category,omitempty"`
	Name         string            `json:"name,omitempty"`
	Description  string            `json:"description,omitempty"`
	Type         string            `json:"type,omitempty"`
	CurrentValue string            `json:"currentValue"`
	Options      []ACPConfigChoice `json:"options,omitempty"`
}

// ACPModelItem 表示 ACP session/new 返回的 availableModels 条目。
type ACPModelItem struct {
	ModelID string `json:"modelId"`
	Name    string `json:"name,omitempty"`
}

// ACPCommand 表示 available_commands_update 中的命令条目。
type ACPCommand struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Input       *struct {
		Hint string `json:"hint"`
	} `json:"input,omitempty"`
}

// ACPLocation 表示 ACP tool_call / tool_call_update 中的位置条目。
type ACPLocation struct {
	Path string `json:"path"`
	Line *int   `json:"line,omitempty"`
}

// ACPToolBlock 表示 ACP tool_call_update.content[] 中的块（content / diff / terminal）。
type ACPToolBlock struct {
	Type       string         `json:"type"` // "content" | "diff" | "terminal"
	Path       string         `json:"path,omitempty"`
	OldText    *string        `json:"oldText,omitempty"`
	NewText    string         `json:"newText,omitempty"`
	TerminalID string         `json:"terminalId,omitempty"`
	Command    string         `json:"command,omitempty"`
	Cwd        string         `json:"cwd,omitempty"`
	Output     string         `json:"output,omitempty"`
	Truncated  bool           `json:"truncated,omitempty"`
	ExitCode   *int           `json:"exitCode,omitempty"`
	Signal     string         `json:"signal,omitempty"`
	Content    *ACPInnerBlock `json:"content,omitempty"`
}

// ACPInnerBlock 表示 type=="content" 的内部文本或图片块。
type ACPInnerBlock struct {
	Type     string `json:"type"` // "text" | "image"
	Text     string `json:"text,omitempty"`
	MimeType string `json:"mimeType,omitempty"`
	Data     string `json:"data,omitempty"`
}

// ACPPlanEntry 表示 ACP plan 通知中的单条计划项（完整 6 态 + priority）。
type ACPPlanEntry struct {
	Content  string `json:"content"`
	Status   string `json:"status"`
	Priority string `json:"priority,omitempty"`
}

// ACPPermOption 表示 ACP session/request_permission 的单个动态选项。
type ACPPermOption struct {
	OptionID    string `json:"optionId"`
	Name        string `json:"name"`
	Kind        string `json:"kind"` // allow_once | allow_always | reject_once | reject_always
	Description string `json:"description,omitempty"`
}

// ACPUsage 表示 ACP turnUsage / prompt result usage（含独立 thoughtTokens）。
type ACPUsage struct {
	InputTokens       int64 `json:"inputTokens"`
	OutputTokens      int64 `json:"outputTokens"`
	CachedReadTokens  int64 `json:"cachedReadTokens,omitempty"`
	CachedWriteTokens int64 `json:"cachedWriteTokens,omitempty"`
	ThoughtTokens     int64 `json:"thoughtTokens,omitempty"`
	TotalTokens       int64 `json:"totalTokens,omitempty"`
}

// ToolPhase 描述一次 tool_call_update 阶段（支持多段 in_progress 与终态 completed/failed，及 PreToolUse 改写名/入参/路径）。
type ToolPhase struct {
	Status    string          `json:"status"` // pending | in_progress | completed | failed
	Name      string          `json:"name,omitempty"`
	Title     string          `json:"title,omitempty"`
	RawInput  json.RawMessage `json:"rawInput,omitempty"`
	RawOutput json.RawMessage `json:"rawOutput,omitempty"`
	Locations []ACPLocation   `json:"locations,omitempty"`
	Content   []ACPToolBlock  `json:"content,omitempty"`
	Meta      map[string]any  `json:"_meta,omitempty"`
	DelayMs   int             `json:"delayMs,omitempty"`
}

// ToolStep 定义一个完整工具调用步骤（支持普通工具、多 diff、terminal、locations[]、实时 in_progress 及子代理前缀工具）。
type ToolStep struct {
	ToolCallID string          `json:"toolCallId,omitempty"`
	SubagentID string          `json:"subagentId,omitempty"` // 非空时自动拼成 "<subagentId>:<toolCallId>"
	Name       string          `json:"name"`
	Title      string          `json:"title,omitempty"`
	Kind       string          `json:"kind,omitempty"`
	RawInput   json.RawMessage `json:"rawInput,omitempty"`
	Locations  []ACPLocation   `json:"locations,omitempty"`
	Meta       map[string]any  `json:"_meta,omitempty"`
	Phases     []ToolPhase     `json:"phases,omitempty"`
	// 便捷单步完成字段（未设 Phases 时生效）
	Status    string          `json:"status,omitempty"`
	RawOutput json.RawMessage `json:"rawOutput,omitempty"`
	Content   []ACPToolBlock  `json:"content,omitempty"`
	DelayMs   int             `json:"delayMs,omitempty"`
}

// PermissionStep 发起一次反向 JSON-RPC session/request_permission 并等待客户端应答。
type PermissionStep struct {
	ToolCallID string          `json:"toolCallId,omitempty"`
	SubagentID string          `json:"subagentId,omitempty"`
	Name       string          `json:"name"`
	Title      string          `json:"title,omitempty"`
	Kind       string          `json:"kind,omitempty"`
	RawInput   json.RawMessage `json:"rawInput,omitempty"`
	Locations  []ACPLocation   `json:"locations,omitempty"`
	ToolMeta   map[string]any  `json:"toolMeta,omitempty"`
	Meta       map[string]any  `json:"_meta,omitempty"`
	Options    []ACPPermOption `json:"options"`
	EmitResult bool            `json:"emitResult,omitempty"` // 收到客户端批准/拒绝后是否补发 tool_call_update 终态
}

// ElicitationStep 发起一次反向 JSON-RPC elicitation/create 并等待客户端应答。
type ElicitationStep struct {
	ToolCallID      string          `json:"toolCallId,omitempty"`
	SubagentID      string          `json:"subagentId,omitempty"`
	ServerName      string          `json:"serverName,omitempty"`
	Message         string          `json:"message"`
	Mode            string          `json:"mode,omitempty"` // "form" | "url"
	URL             string          `json:"url,omitempty"`
	RequestedSchema json.RawMessage `json:"requestedSchema,omitempty"`
	Meta            map[string]any  `json:"_meta,omitempty"`
	EchoAsText      bool            `json:"echoAsText,omitempty"` // 是否把收到的应答摘要作为正文流出
}

// UsageStep 推送一条 usage_update 通知。
type UsageStep struct {
	Used      int64     `json:"used"`
	Size      int64     `json:"size,omitempty"`
	TurnUsage *ACPUsage `json:"turnUsage,omitempty"`
}

// MCPCallStep 在剧本中通过本地 stdio MCP 进程调用一次 tools/call。
type MCPCallStep struct {
	ServerBin    string          `json:"serverBin,omitempty"`
	ServerName   string          `json:"serverName,omitempty"` // emitToolCall 开启时的 MCP 服务器名，默认 DefaultMCPServerName ("zeta-phone-use")
	ToolCallID   string          `json:"toolCallId,omitempty"` // emitToolCall 开启时的 ACP toolCallId，留空自动生成
	ToolName     string          `json:"toolName"`
	Arguments    json.RawMessage `json:"arguments,omitempty"`
	TimeoutMs    int             `json:"timeoutMs,omitempty"`    // 单次 tools/call 超时（毫秒），<=0 使用 Config.MCPCallTimeout / DefaultMCPCallTimeout
	EmitToolCall bool            `json:"emitToolCall,omitempty"` // 默认 false（与既有 devicetest 零差异）；显式开启时在调用前后发送标准 ACP tool_call 与 tool_call_update
}

// Step 表示单个剧本动作（每次只填一种动作字段）。
type Step struct {
	Thinking      string            `json:"thinking,omitempty"`
	Text          string            `json:"text,omitempty"`
	Chunk         int               `json:"chunk,omitempty"`
	DelayMs       int               `json:"delayMs,omitempty"`
	MessageID     string            `json:"messageId,omitempty"`
	ConfigOptions []ACPConfigOption `json:"configOptions,omitempty"`
	Plan          *PlanStep         `json:"plan,omitempty"`
	Tool          *ToolStep         `json:"tool,omitempty"`
	ParallelTools []*ToolStep       `json:"parallelTools,omitempty"`
	Permission    *PermissionStep   `json:"permission,omitempty"`
	Elicitation   *ElicitationStep  `json:"elicitation,omitempty"`
	Usage         *UsageStep        `json:"usage,omitempty"`
	Title         string            `json:"title,omitempty"`
	Commands      []ACPCommand      `json:"commands,omitempty"`
	MCPCall       *MCPCallStep      `json:"mcpCall,omitempty"`
	PauseMs       int               `json:"pauseMs,omitempty"`
	WaitMark      string            `json:"waitMark,omitempty"`
	WaitMs        int               `json:"waitMs,omitempty"`
	RawUpdate     json.RawMessage   `json:"rawUpdate,omitempty"`
	RPCError      *RPCErrorStep     `json:"rpcError,omitempty"`
	ExitCode      *int              `json:"exitCode,omitempty"`
}

// PlanStep 表示一次 plan 通知（Entries 允许为空切片以测试显式清空）。
type PlanStep struct {
	Entries []ACPPlanEntry `json:"entries"`
}

// RPCErrorStep 让当前 session/prompt 返回 JSON-RPC 错误。
type RPCErrorStep struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// Turn 表示剧本中的一轮对话脚本。
type Turn struct {
	Title      string    `json:"title,omitempty"`
	Steps      []Step    `json:"steps"`
	StopReason string    `json:"stopReason,omitempty"` // 默认 "end_turn"
	Usage      *ACPUsage `json:"usage,omitempty"`
}

// LoadScenarioFile 从 NDJSON 剧本文件读取全部轮次（每行一个 Turn JSON，空行与 # 注释忽略）。
func LoadScenarioFile(path string) ([]Turn, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	var turns []Turn
	br := bufio.NewReaderSize(f, 256*1024)
	lineNo := 0
	for {
		line, readErr := br.ReadString('\n')
		lineNo++
		trimmed := strings.TrimSpace(line)
		if trimmed != "" && !strings.HasPrefix(trimmed, "#") {
			var turn Turn
			if err := json.Unmarshal([]byte(trimmed), &turn); err != nil {
				return nil, fmt.Errorf("fakeagy: parse scenario line %d: %w", lineNo, err)
			}
			turns = append(turns, turn)
		}
		if readErr != nil {
			break
		}
	}
	return turns, nil
}

// WriteScenarioFile 将轮次切片写为 NDJSON 剧本文件。
func WriteScenarioFile(path string, turns []Turn) error {
	var sb strings.Builder
	for _, turn := range turns {
		b, err := json.Marshal(turn)
		if err != nil {
			return err
		}
		sb.Write(b)
		sb.WriteByte('\n')
	}
	return atomicfile.Write(path, []byte(sb.String()), 0o644)
}

const sharedTurnLockTimeout = 5 * time.Second

// ClaimSharedTurn 经 helper/filelock 独占锁原子推进 scenarioPath.turn 的共享轮次号（1-based），
// 保持锁路径为 scenarioPath.turn.lock（兼容 FakeAgy.kt 的清理命令），支持多进程并发测试（Linux/Windows 通用）。
func ClaimSharedTurn(scenarioPath string) (int, error) {
	progressPath := scenarioPath + ".turn"
	lockPath := scenarioPath + ".turn.lock"
	var n int
	err := filelock.WithFileLockTimeout(lockPath, sharedTurnLockTimeout, func() error {
		if raw, err := os.ReadFile(progressPath); err == nil {
			if parsed, convErr := strconv.Atoi(strings.TrimSpace(string(raw))); convErr == nil && parsed > 0 {
				n = parsed
			}
		}
		n++
		return atomicfile.Write(progressPath, []byte(strconv.Itoa(n)+"\n"), 0o644)
	})
	if err != nil {
		return 0, err
	}
	return n, nil
}

// PresetTurn 返回内置能力场景剧本（可通过 @scenario:<name> 提示词或 Config.DefaultPreset 触发）：
//   - "all7"：单轮依次覆盖全部 7 项 AGY 原生能力；
//   - "config_options"：动态 configOptions[] 与模式切换；
//   - "thought_usage"：独立 thoughtTokens 与自定义 stop_reason；
//   - "tool_rich"：tool terminal 块、完整 locations[]、多份 diff 与实时 in_progress；
//   - "plan6"：plan.priority 与完整 6 态 + 显式清空；
//   - "permission"：动态多选项 session/request_permission；
//   - "elicitation_form"：结构化 JSON-Schema 表单 elicitation/create；
//   - "elicitation_question"：Antigravity 问答型 q1/q1_other elicitation/create；
//   - "subagent"：子代理 invoke_subagent + 前缀工具调用 + 后台命令。
func PresetTurn(name string) (Turn, bool) {
	line10 := 10
	line25 := 25
	exit0 := 0
	oldA := "a = 1\n"
	oldB := "b = 2\n"

	switch strings.TrimSpace(name) {
	case "config_options":
		return Turn{
			Steps: []Step{
				{
					ConfigOptions: []ACPConfigOption{
						{
							ID:           "model",
							Category:     "model",
							CurrentValue: "gemini-pro-fake",
							Options: []ACPConfigChoice{
								{Value: "gemini-pro-fake", Name: "Gemini Pro Fake"},
								{Value: "gemini-flash-fake", Name: "Gemini Flash Fake"},
							},
						},
						{
							ID:           "mode",
							Category:     "mode",
							CurrentValue: "accept-edits",
							Options: []ACPConfigChoice{
								{Value: "default", Name: "Default"},
								{Value: "accept-edits", Name: "Accept Edits"},
								{Value: "plan", Name: "Plan"},
								{Value: "auto", Name: "Auto"},
							},
						},
						{
							ID:           "review_policy",
							Category:     "custom",
							Name:         "Review Policy",
							CurrentValue: "strict",
							Options: []ACPConfigChoice{
								{Value: "strict", Name: "Strict"},
								{Value: "relaxed", Name: "Relaxed"},
							},
						},
					},
				},
				{Text: "config options updated", MessageID: "step-cfg-1"},
			},
			StopReason: "end_turn",
		}, true

	case "thought_usage":
		return Turn{
			Steps: []Step{
				{Thinking: "analyzing tokens carefully", Chunk: 10, DelayMs: 2},
				{Text: "usage report ready", Chunk: 10, DelayMs: 2, MessageID: "step-usage-1"},
				{
					Usage: &UsageStep{
						Used: 18500,
						Size: 1000000,
						TurnUsage: &ACPUsage{
							InputTokens:       3500,
							OutputTokens:      620,
							CachedReadTokens:  15000,
							CachedWriteTokens: 120,
							ThoughtTokens:     480,
							TotalTokens:       19240,
						},
					},
				},
			},
			StopReason: "max_tokens",
			Usage: &ACPUsage{
				InputTokens:       3500,
				OutputTokens:      620,
				CachedReadTokens:  15000,
				CachedWriteTokens: 120,
				ThoughtTokens:     480,
				TotalTokens:       19240,
			},
		}, true

	case "tool_rich":
		return Turn{
			Steps: []Step{
				{
					Tool: &ToolStep{
						ToolCallID: "call-rich-1",
						Name:       "multi_edit_file",
						Title:      "Edit two files and verify",
						Kind:       "edit",
						RawInput:   json.RawMessage(`{"Path":"pkg/a.go"}`),
						Locations: []ACPLocation{
							{Path: "pkg/a.go", Line: &line10},
							{Path: "pkg/b.go", Line: &line25},
						},
						Phases: []ToolPhase{
							{
								Status:  "in_progress",
								DelayMs: 5,
								Locations: []ACPLocation{
									{Path: "pkg/a.go", Line: &line10},
									{Path: "pkg/b.go", Line: &line25},
								},
								Content: []ACPToolBlock{
									{
										Type:       "terminal",
										TerminalID: "term-rich-1",
										Command:    "go test ./pkg/...",
										Output:     "=== RUN TestPkg\n",
									},
									{
										Type:    "diff",
										Path:    "pkg/a.go",
										OldText: &oldA,
										NewText: "a = 2\n",
									},
								},
							},
							{
								Status:    "completed",
								DelayMs:   5,
								RawOutput: json.RawMessage(`{"ok":true}`),
								Locations: []ACPLocation{
									{Path: "pkg/a.go", Line: &line10},
									{Path: "pkg/b.go", Line: &line25},
								},
								Content: []ACPToolBlock{
									{
										Type:       "terminal",
										TerminalID: "term-rich-1",
										Command:    "go test ./pkg/...",
										Output:     "=== RUN TestPkg\nPASS\n",
										ExitCode:   &exit0,
									},
									{
										Type:    "diff",
										Path:    "pkg/a.go",
										OldText: &oldA,
										NewText: "a = 2\n",
									},
									{
										Type:    "diff",
										Path:    "pkg/b.go",
										OldText: &oldB,
										NewText: "b = 3\n",
									},
									{
										Type:    "content",
										Content: &ACPInnerBlock{Type: "text", Text: "Edited 2 files and passed tests"},
									},
								},
							},
						},
					},
				},
				{Text: "rich tool done", MessageID: "step-tool-1"},
			},
			StopReason: "end_turn",
		}, true

	case "plan6":
		return Turn{
			Steps: []Step{
				{
					Plan: &PlanStep{
						Entries: []ACPPlanEntry{
							{Content: "Pending task", Status: "pending", Priority: "low"},
							{Content: "Active task", Status: "in_progress", Priority: "high"},
							{Content: "Completed task", Status: "completed", Priority: "medium"},
							{Content: "Failed task", Status: "failed", Priority: "high"},
							{Content: "Cancelled task", Status: "cancelled", Priority: "medium"},
							{Content: "Skipped task", Status: "skipped", Priority: "low"},
						},
					},
				},
				{Text: "plan emitted", MessageID: "step-plan-1"},
			},
			StopReason: "end_turn",
		}, true

	case "permission":
		return Turn{
			Steps: []Step{
				{
					Permission: &PermissionStep{
						ToolCallID: "call-perm-1",
						Name:       "run_command",
						Title:      "Run test command",
						Kind:       "execute",
						RawInput:   json.RawMessage(`{"CommandLine":"echo ok"}`),
						Locations:  []ACPLocation{{Path: "scripts/run.sh", Line: &line10}},
						Meta: map[string]any{
							"antigravity": map[string]any{
								"autoReview": map[string]any{
									"mode":     "auto",
									"decision": "escalate",
									"reason":   "requires explicit confirmation",
								},
							},
						},
						Options: []ACPPermOption{
							{OptionID: "allow_once", Name: "Allow once", Kind: "allow_once"},
							{OptionID: "allow_session", Name: "Allow for session", Kind: "allow_always"},
							{OptionID: "allow_prefix", Name: "Allow echo prefix", Kind: "allow_always"},
							{OptionID: "reject_once", Name: "Reject once", Kind: "reject_once"},
							{OptionID: "reject_always", Name: "Always deny", Kind: "reject_always"},
						},
						EmitResult: true,
					},
				},
				{Text: "permission handled", MessageID: "step-perm-1"},
			},
			StopReason: "end_turn",
		}, true

	case "elicitation_form":
		return Turn{
			Steps: []Step{
				{
					Elicitation: &ElicitationStep{
						ServerName: "deploy-mcp",
						Message:    "Select target environment",
						Mode:       "form",
						RequestedSchema: json.RawMessage(
							`{"type":"object","required":["env"],"properties":{"env":{"type":"string","enum":["staging","prod"],"title":"Environment"},"dryRun":{"type":"boolean","title":"Dry run"}}}`,
						),
						EchoAsText: true,
					},
				},
			},
			StopReason: "end_turn",
		}, true

	case "elicitation_question":
		return Turn{
			Steps: []Step{
				{
					Elicitation: &ElicitationStep{
						ServerName: "Antigravity",
						Message:    "Please answer",
						Mode:       "form",
						RequestedSchema: json.RawMessage(
							`{"type":"object","properties":{"q1":{"type":"string","title":"Choose strategy","oneOf":[{"const":"fast","title":"Fast"},{"const":"safe","title":"Safe"}]},"q1_other":{"type":"string","title":"Other"}}}`,
						),
						EchoAsText: true,
					},
				},
			},
			StopReason: "end_turn",
		}, true

	case "subagent":
		subID := "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
		return Turn{
			Steps: []Step{
				{
					Tool: &ToolStep{
						ToolCallID: "call-sub-launch",
						Name:       "invoke_subagent",
						Title:      "Launch explore subagent",
						Kind:       "other",
						RawInput:   json.RawMessage(`{"Role":"explorer","TypeName":"explore","Prompt":"Inspect helper"}`),
						Status:     "completed",
						Meta:       map[string]any{"conversationId": subID},
						Content: []ACPToolBlock{
							{Type: "content", Content: &ACPInnerBlock{Type: "text", Text: "Created the following subagent: " + subID}},
						},
					},
				},
				{
					Tool: &ToolStep{
						ToolCallID: "sub-read-1",
						SubagentID: subID,
						Name:       "read_file",
						Title:      "Read file in subagent",
						Kind:       "read",
						RawInput:   json.RawMessage(`{"Path":"helper/bridgeproto/protocol.go"}`),
						Status:     "completed",
						Content: []ACPToolBlock{
							{Type: "content", Content: &ACPInnerBlock{Type: "text", Text: "package bridgeproto"}},
						},
					},
				},
				{Text: "subagent work done", MessageID: "step-sub-1"},
			},
			StopReason: "end_turn",
		}, true

	case "all7":
		cfgTurn, _ := PresetTurn("config_options")
		toolTurn, _ := PresetTurn("tool_rich")
		planTurn, _ := PresetTurn("plan6")
		permTurn, _ := PresetTurn("permission")
		elicitTurn, _ := PresetTurn("elicitation_form")
		subTurn, _ := PresetTurn("subagent")
		usageTurn, _ := PresetTurn("thought_usage")

		steps := make([]Step, 0, 16)
		steps = append(steps, cfgTurn.Steps[0])
		steps = append(steps, planTurn.Steps[0])
		steps = append(steps, usageTurn.Steps[0])
		steps = append(steps, toolTurn.Steps[0])
		steps = append(steps, permTurn.Steps[0])
		steps = append(steps, elicitTurn.Steps[0])
		steps = append(steps, subTurn.Steps[0], subTurn.Steps[1])
		steps = append(steps, usageTurn.Steps[2])
		steps = append(steps, Step{Text: "all 7 capabilities completed", MessageID: "step-all7-1"})
		return Turn{
			Title:      "All 7 AGY capabilities",
			Steps:      steps,
			StopReason: "end_turn",
			Usage:      usageTurn.Usage,
		}, true

	case "parallel16":
		tools := make([]*ToolStep, 16)
		for i := range 16 {
			path := fmt.Sprintf("pkg/file_%02d.go", i)
			// 交错延迟模拟乱序完成（编号越靠后越先完成）
			delay := (16 - i) * 3
			tools[i] = &ToolStep{
				ToolCallID: fmt.Sprintf("call-par-%02d", i),
				Name:       "read_file",
				Title:      "Read " + path,
				Kind:       "read",
				RawInput:   json.RawMessage(fmt.Sprintf(`{"Path":%q}`, path)),
				Locations:  []ACPLocation{{Path: path}},
				Phases: []ToolPhase{
					{
						Status:  "completed",
						DelayMs: delay,
						Content: []ACPToolBlock{
							{Type: "content", Content: &ACPInnerBlock{Type: "text", Text: fmt.Sprintf("content-%02d", i)}},
						},
					},
				},
			}
		}
		return Turn{
			Steps: []Step{
				{ParallelTools: tools},
				{Text: "parallel 16 done", MessageID: "step-par16-1"},
			},
			StopReason: "end_turn",
		}, true

	case "pretool_rewrite":
		return Turn{
			Steps: []Step{
				{
					Tool: &ToolStep{
						ToolCallID: "call-rewrite-1",
						Name:       "edit_file",
						Title:      "Edit pkg/old.go",
						Kind:       "edit",
						RawInput:   json.RawMessage(`{"Path":"pkg/old.go","Target":"a","Replacement":"b"}`),
						Locations:  []ACPLocation{{Path: "pkg/old.go", Line: &line10}},
						Phases: []ToolPhase{
							{
								Status:    "completed",
								Title:     "Edit pkg/rewritten.go",
								RawInput:  json.RawMessage(`{"Path":"pkg/rewritten.go","Target":"a","Replacement":"b_hook"}`),
								Locations: []ACPLocation{{Path: "pkg/rewritten.go", Line: &line25}},
								Content: []ACPToolBlock{
									{Type: "content", Content: &ACPInnerBlock{Type: "text", Text: "rewritten ok"}},
								},
							},
						},
					},
				},
				{Text: "rewrite done", MessageID: "step-rewrite-1"},
			},
			StopReason: "end_turn",
		}, true

	case "multi_prompt":
		return Turn{
			Steps: []Step{
				{
					Permission: &PermissionStep{
						ToolCallID: "call-multi-1",
						Name:       "run_command",
						Title:      "Round 1 command check",
						Kind:       "execute",
						RawInput:   json.RawMessage(`{"CommandLine":"deploy --step=1","NotificationTimeoutSeconds":120}`),
						Locations:  []ACPLocation{{Path: "scripts/deploy.sh", Line: &line10}},
						Options: []ACPPermOption{
							{OptionID: "allow_once", Name: "Allow once", Kind: "allow_once"},
							{OptionID: "reject_once", Name: "Reject once", Kind: "reject_once"},
						},
					},
				},
				{
					Permission: &PermissionStep{
						ToolCallID: "call-multi-1",
						Name:       "run_command",
						Title:      "Round 2 escalation check",
						Kind:       "execute",
						RawInput:   json.RawMessage(`{"CommandLine":"deploy --step=1 --confirm","NotificationTimeoutSeconds":120}`),
						Locations:  []ACPLocation{{Path: "scripts/deploy.sh", Line: &line25}},
						Options: []ACPPermOption{
							{OptionID: "allow_once", Name: "Allow once", Kind: "allow_once"},
							{OptionID: "reject_once", Name: "Reject once", Kind: "reject_once"},
						},
						EmitResult: true,
					},
				},
				{
					Elicitation: &ElicitationStep{
						ServerName: "deploy-mcp",
						Message:    "Confirm deployment tag",
						Mode:       "form",
						RequestedSchema: json.RawMessage(
							`{"type":"object","required":["tag"],"properties":{"tag":{"type":"string","title":"Release Tag"}}}`,
						),
						EchoAsText: true,
					},
				},
			},
			StopReason: "end_turn",
		}, true

	case "child_ask_question":
		const childID = "11111111-2222-3333-4444-555555555555"
		return Turn{
			Steps: []Step{
				{
					Permission: &PermissionStep{
						SubagentID: childID,
						ToolCallID: "call-ask-1",
						Name:       "ask_question",
						Title:      "Allow ask_question in child session",
						Kind:       "other",
						RawInput:   json.RawMessage(`{"questions":[]}`),
						Options: []ACPPermOption{
							{OptionID: "allow_once", Name: "Allow once", Kind: "allow_once"},
							{OptionID: "reject_once", Name: "Reject once", Kind: "reject_once"},
						},
					},
				},
				{
					Elicitation: &ElicitationStep{
						SubagentID: childID,
						ToolCallID: "call-ask-1",
						ServerName: "Antigravity",
						Message:    "Choose target",
						Mode:       "form",
						RequestedSchema: json.RawMessage(
							`{"type":"object","properties":{"q1":{"type":"string","title":"Target env","oneOf":[{"const":"prod","title":"Production"},{"const":"staging","title":"Staging"}]},"q1_other":{"type":"string"}}}`,
						),
						Meta:       map[string]any{"source": "ask_question"},
						EchoAsText: true,
					},
				},
			},
			StopReason: "end_turn",
		}, true
	}
	return Turn{}, false
}
