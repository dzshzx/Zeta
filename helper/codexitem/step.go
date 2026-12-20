package codexitem

import (
	"cmp"
	"encoding/json"
	"maps"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/dzshzx/Zeta/helper/bridgekit"
	"github.com/dzshzx/Zeta/helper/bridgeproto"
	"github.com/dzshzx/Zeta/helper/harnessdef"
	"github.com/dzshzx/Zeta/helper/internal/fsutil"
)

// Step 是一条步骤对应的一次工具调用与结果。工具名与参数键见 harnessdef 的 Codex 工具表。
type Step struct {
	ID    string
	Tool  string
	Input map[string]any
	// Pending：参数还不知道（联网搜索开始时不带搜索词，生成图片开始时不带提示词），等做完再给。
	Pending bool

	Result   string
	IsErr    bool
	ExitCode *int
	Images   []Image
	// Extra 是 tool_use_result（改动的对比），没有时为 nil。
	Extra map[string]any
}

// Steps 是 it 对应的工具调用；不按工具显示的类型（文字、思考等）是空的。
// 一次改多个文件时每个文件一条，第一条沿用 it.ID（确认请求按它对应），其余的编号后面加序号。
func (it Item) Steps() []Step {
	failed := it.Status == "failed" || it.Status == "declined"
	s := Step{ID: it.ID, IsErr: failed}
	switch it.Type {
	case "commandExecution":
		it.commandStep(&s)
	case "fileChange":
		return it.changeSteps(failed)
	case "mcpToolCall":
		s.Tool = QualifiedTool(it.Server, it.Tool, "mcp_tool")
		it.toolCallStep(&s)
	case "dynamicToolCall":
		s.Tool = QualifiedTool(it.Namespace, it.Tool, "dynamic_tool")
		it.toolCallStep(&s)
	case "webSearch":
		it.webStep(&s)
	case "collabAgentToolCall":
		it.collabStep(&s)
	case "subAgentActivity":
		if !it.activityStep(&s) {
			return nil
		}
	case "imageGeneration":
		it.imageGenStep(&s)
	case "imageView":
		s.Tool, s.Input = "view_image", map[string]any{"path": it.Path}
		s.Images = []Image{{Path: it.Path}}
	case "sleep":
		d := strconv.FormatFloat(float64(it.DurationMs)/1000, 'f', -1, 64) + "s"
		s.Tool, s.Input, s.Result = "sleep", map[string]any{"duration": d}, d
	case "enteredReviewMode":
		// 审查结论（exitedReviewMode）随后会作为普通回复再发一遍，不另成一步
		s.Tool, s.Input = "review_mode", map[string]any{"review": it.Review}
	default:
		return nil
	}
	return []Step{s}
}

func (it Item) commandStep(s *Step) {
	s.Tool, s.Input = "exec_command", map[string]any{"command": it.Command}
	if it.Cwd != "" {
		s.Input["cwd"] = it.Cwd
	}
	if len(it.Actions) == 1 {
		switch a := it.Actions[0]; {
		case a.Type == "read" && a.Path != "":
			s.Input["read_path"] = fsutil.NormPath(fsutil.JoinPath(it.Cwd, a.Path))
		case a.Type == "search" && a.Query != "":
			s.Input["search_query"] = a.Query
		case a.Type == "listFiles" || a.Type == "list_files":
			p := a.Path
			if p == "" {
				p = it.Cwd
			} else {
				p = fsutil.NormPath(fsutil.JoinPath(it.Cwd, p))
			}
			if p != "" {
				s.Input["list_path"] = p
			}
		}
	}
	s.Result = it.Output
	if it.ExitCode != nil && *it.ExitCode != 0 {
		code := *it.ExitCode
		s.ExitCode = &code
		s.IsErr = true
	}
}

func (it Item) changeSteps(failed bool) []Step {
	out := make([]Step, 0, len(it.Changes))
	for i, c := range it.Changes {
		s := Step{ID: it.ID, IsErr: failed, Result: c.Path}
		if i > 0 {
			s.ID = it.ID + "#" + strconv.Itoa(i+1)
		}
		switch {
		case c.Kind == "add":
			s.Tool, s.Input = "file_add", map[string]any{"path": c.Path, "content": c.Diff}
			s.Extra = map[string]any{"type": "create", "structuredPatch": []any{}}
		case c.Kind == "delete":
			s.Tool, s.Input = "file_delete", map[string]any{"path": c.Path, "content": c.Diff}
		case c.MoveTo != "":
			s.Tool, s.Input = "file_move", map[string]any{"path": c.MoveTo, "from": c.Path}
			s.Extra = bridgekit.WrapStructuredPatch(false, parseHunks(c.Diff))
		default:
			s.Tool, s.Input = "file_change", map[string]any{"path": c.Path}
			s.Extra = bridgekit.WrapStructuredPatch(false, parseHunks(c.Diff))
		}
		if failed {
			s.Extra = nil // 没改成，原本要改什么写在结果里
			if c.Kind == "update" && c.Diff != "" {
				s.Result += "\n" + c.Diff
			}
		}
		out = append(out, s)
	}
	return out
}

// QualifiedTool 是服务器 server 的工具 tool 的调用名 mcp__服务器__工具；缺一样时用工具名，都没有时用 fallback。
func QualifiedTool(server, tool, fallback string) string {
	if server != "" && tool != "" {
		return "mcp__" + server + "__" + tool
	}
	return cmp.Or(tool, fallback)
}

func (it Item) toolCallStep(s *Step) {
	s.Input, s.Result, s.Images = it.Arguments, it.ResultText, it.ResultMedia
	if it.ErrorText != "" {
		s.Result, s.IsErr = it.ErrorText, true
	}
	if it.Success != nil && !*it.Success {
		s.IsErr = true
	}
}

func (it Item) webStep(s *Step) {
	a := it.WebAction
	s.Pending = a.Type == "" && it.Query == ""
	switch a.Type {
	case "openPage":
		s.Tool = "_fetch"
		u := cmp.Or(a.URL, it.Query)
		if a.URL == "" && len(it.Results) > 0 {
			u = cmp.Or(it.Results[0].URL, u)
		}
		s.Input = map[string]any{"url": u}
	case "findInPage":
		s.Tool, s.Input = "web_search", map[string]any{"query": cmp.Or(a.Pattern, it.Query)}
		if a.URL != "" {
			s.Input["url"] = a.URL
		}
	default:
		s.Tool = "web_search"
		s.Input = map[string]any{"query": cmp.Or(a.Query, strings.Join(a.Queries, " | "), it.Query)}
	}
	blocks := make([]string, 0, len(it.Results))
	for _, r := range it.Results {
		blocks = append(blocks, strings.Join(slices.DeleteFunc([]string{r.Title, r.URL, r.Snippet}, func(s string) bool { return s == "" }), "\n"))
	}
	s.Result = strings.Join(blocks, "\n\n")
}

func (it Item) collabStep(s *Step) {
	s.Tool = cmp.Or(harnessdef.NormalizeCodexCollabToolName(it.Tool), "spawn_agent")
	s.Input = map[string]any{}
	if it.Prompt != "" {
		s.Input["prompt"], s.Input["message"] = it.Prompt, it.Prompt
	}
	if len(it.ReceiverThreadIDs) > 0 {
		s.Input["target"], s.Input["id"] = it.ReceiverThreadIDs[0], it.ReceiverThreadIDs[0]
	}
	if s.Tool == "spawn_agent" {
		s.Input["description"] = cmp.Or(it.Tool, "subagent")
	}
	lines := make([]string, 0, len(it.AgentsStates))
	for _, id := range slices.Sorted(maps.Keys(it.AgentsStates)) {
		st := it.AgentsStates[id]
		lines = append(lines, strings.TrimSpace(id+" "+st.Status+"\n"+st.Message))
	}
	s.Result = cmp.Or(strings.Join(lines, "\n"), strings.Join(it.ReceiverThreadIDs, ", "))
}

// activityStep 是派出子代理、给子代理发消息、中断子代理这三步：新版 Codex 只发这一种步骤，不另发工具调用。
func (it Item) activityStep(s *Step) bool {
	switch it.Kind {
	case "started":
		s.Tool, s.Input, s.Result = "spawn_agent", map[string]any{"task_name": it.AgentName()}, it.AgentPath
		if it.Model != "" {
			s.Input["model"] = it.Model
		}
	case "interacted":
		s.Tool, s.Input = "send_message", map[string]any{"target": it.AgentPath}
	case "interrupted":
		s.Tool, s.Input = "interrupt_agent", map[string]any{"target": it.AgentPath}
	default:
		return false
	}
	return true
}

// AgentName 是子代理的名字：路径的最后一段，没有路径时用它的模型。
func (it Item) AgentName() string {
	if it.AgentPath == "" {
		return it.Model
	}
	return path.Base(it.AgentPath)
}

// Encrypted 报告 s 是不是密文：派子代理、给子代理发消息时，Codex 给的正文可能是加密的，只有模型能读。
func Encrypted(s string) bool {
	return len(s) > 80 && strings.HasPrefix(s, "gAAAA") && !strings.ContainsAny(s, " \n")
}

// PlanStep 是计划里的一步。
type PlanStep struct {
	Step   string `json:"step"`
	Status string `json:"status"`
}

// DefaultPlanResultText 是 update_plan 未附带说明时的默认回执文本。
const DefaultPlanResultText = "plan updated"

// PlanInput 是 update_plan 的参数，按 Zeta 各工具通用的写法：steps 的每一项是 title 与 status。
func PlanInput(plan []PlanStep) map[string]any {
	steps := make([]any, 0, len(plan))
	for _, p := range plan {
		steps = append(steps, map[string]any{
			"title":  p.Step,
			"status": string(bridgeproto.NormalizePlanStatus(p.Status)),
		})
	}
	return map[string]any{"steps": steps}
}

// NormalizePlanInput 构造 update_plan 的规范参数，含裁剪后的 explanation。
func NormalizePlanInput(plan []PlanStep, explanation string) map[string]any {
	input := PlanInput(plan)
	if exp := strings.TrimSpace(explanation); exp != "" {
		input["explanation"] = exp
	}
	return input
}

// PlanResultText 统一 update_plan 的结果回执口径：
// raw 为空或等于默认回执（忽略大小写）时，优先返回裁剪后的 explanation，否则回落 DefaultPlanResultText。
func PlanResultText(raw, explanation string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || strings.EqualFold(trimmed, DefaultPlanResultText) {
		return cmp.Or(strings.TrimSpace(explanation), DefaultPlanResultText)
	}
	return raw
}

func (it Item) imageGenStep(s *Step) {
	s.Tool, s.Input = "image_generation", map[string]any{}
	for key, v := range map[string]string{"prompt": it.Prompt, "revisedPrompt": it.RevisedPrompt, "savedPath": it.SavedPath} {
		if v != "" {
			s.Input[key] = v
		}
	}
	if it.ErrorText != "" {
		s.Result, s.IsErr = it.ErrorText, true
		return
	}
	// 画的内容由模型改写过，画完才给
	s.Pending = it.SavedPath == "" && it.RevisedPrompt == "" && it.ImageData == ""
	// 保存路径和提示词已随参数交给步骤，结果只需附图。
	img := Image{MediaType: "image/png", Data: it.ImageData}
	if !img.Usable() {
		img = Image{Path: it.SavedPath}
	}
	s.Images = []Image{img}
}

var hunkHeader = regexp.MustCompile(`^@@ -(\d+)(?:,(\d+))? \+(\d+)(?:,(\d+))? @@`)

// parseHunks 把 unified diff 拆成一段段对比；段外的行（改名时 Codex 附在末尾的「Moved to: …」）不算。
func parseHunks(diff string) []bridgekit.PatchHunk {
	var out []bridgekit.PatchHunk
	for _, line := range strings.Split(strings.ReplaceAll(diff, "\r\n", "\n"), "\n") {
		if m := hunkHeader.FindStringSubmatch(line); m != nil {
			out = append(out, bridgekit.PatchHunk{OldStart: atoi(m[1]), OldLines: hunkCount(m[2]), NewStart: atoi(m[3]), NewLines: hunkCount(m[4])})
			continue
		}
		if len(out) > 0 && line != "" && strings.IndexByte(" +-", line[0]) >= 0 {
			cur := &out[len(out)-1]
			cur.Lines = append(cur.Lines, line)
		}
	}
	return out
}

func atoi(s string) int {
	n, _ := strconv.Atoi(s)
	return n
}

func hunkCount(s string) int {
	if s == "" {
		return 1
	}
	return atoi(s)
}

// ToolUseResultMap 合并 Extra 与 ExitCode（键名 "exitCode"），都没有时返回 nil。
func (s Step) ToolUseResultMap() map[string]any {
	if s.Extra == nil && s.ExitCode == nil {
		return nil
	}
	if s.ExitCode == nil {
		return maps.Clone(s.Extra)
	}
	out := make(map[string]any, len(s.Extra)+1)
	maps.Copy(out, s.Extra)
	out["exitCode"] = *s.ExitCode
	return out
}

// ToolUseResultJSON 是 ToolUseResultMap 的 JSON，没有时为 nil。
func (s Step) ToolUseResultJSON() json.RawMessage {
	if s.Extra == nil && s.ExitCode == nil {
		return nil
	}
	v := s.Extra
	if s.ExitCode != nil {
		v = s.ToolUseResultMap()
	}
	b, err := json.Marshal(v)
	if err != nil {
		return nil
	}
	return b
}
