package mobile

import (
	"context"
	"errors"
	"strings"

	"github.com/dzshzx/Zeta/helper/tasks"
	"github.com/dzshzx/Zeta/hub/chat"
	"github.com/dzshzx/Zeta/hub/chat/items"
	"github.com/egoist/mygo/i18n"
)

// 聊天页里对话的后台任务、子代理和任务清单（同桌面版 taskpages.go、subagent.go、todostrip.go）：任务和清单跟着 state.delta 交，
// 任务的输出、子代理的记录、协同工作板、执行树看板和工作流页要先 watch 看着，核心推来后经
// task_output_rev、subagent_rev、swarm_board_rev、agent_tree_board_rev、workflow_rev 各自通知界面按需取，不看了再 watch 关掉。

// Todo 是任务清单的一项，字已按界面语言出好；Status 是 pending、in_progress、completed、failed、cancelled、skipped。
type Todo struct {
	Key        string `json:"key"`
	Content    string `json:"content"`
	ActiveForm string `json:"active_form"`
	Status     string `json:"status"`
	Priority   string `json:"priority,omitempty"`
}

type (
	taskParams struct {
		Task string `json:"task"`
	}
	watchParams struct {
		// Kind 是 output（后台命令的输出，ID 是任务）、subagent（ID 是发起它的 tool_use_id 或执行树节点 ID）、
		// workflow（工作流页，ID 是运行）、swarm（协同工作板看板，ID 可空）或 agent_tree（多代理执行树看板，ID 可空）。
		// 5 类变化各自记在 task_output_rev、subagent_rev、swarm_board_rev、agent_tree_board_rev、workflow_rev。
		Kind string `json:"kind"`
		ID   string `json:"id"`
		On   bool   `json:"on"`
	}
	agentParams struct {
		ToolUseID string `json:"tool_use_id"`
	}
	subagentControlParams struct {
		SubagentID string `json:"subagent_id"`
	}
	subagentSendParams struct {
		SubagentID string `json:"subagent_id"`
		Text       string `json:"text"`
	}
)

// TaskOutput 是 taskoutput 答的：Got 为假是还没推来（或没在看着）；Text 已去掉终端转义。
type TaskOutput struct {
	Got        bool   `json:"got"`
	Text       string `json:"text"`
	TotalBytes int64  `json:"total_bytes"`
	Truncated  bool   `json:"truncated"`
	Error      string `json:"error"`
}

// SubagentPage 是 subagent 答的：chat.Subagent 的字段，条目整份（Rev 没变时界面不用换）。
// SwarmStatusText 是协同工作板成员在看板上的状态按界面语言出好的字（同看板上的说法），不是成员时为空。
// ModelName 是由中枢统一解析好的模型显示名（查不到时同原 model ID）；ModelText 是顶栏摘要用的「模型名（及未内嵌时的思考强度）」。
type SubagentPage struct {
	chat.Subagent
	Items           []items.Item `json:"items"`
	Rev             int          `json:"rev"`
	Watched         bool         `json:"watched"`
	SwarmStatusText string       `json:"swarmStatusText,omitempty"`
	ModelName       string       `json:"modelName,omitempty"`
	ModelText       string       `json:"modelText,omitempty"`
}

func init() {
	inChat("stoptask", func(p taskParams) (func(ctx context.Context, conv *chat.Conversation) error, error) {
		return func(ctx context.Context, conv *chat.Conversation) error { return conv.StopTask(ctx, p.Task) }, nil
	})
	inChat("watch", func(p watchParams) (func(ctx context.Context, conv *chat.Conversation) error, error) {
		var target chat.Target
		switch p.Kind {
		case "output":
			target = chat.OutputTarget(p.ID)
		case "subagent":
			target = chat.SubagentTarget(p.ID)
		case "workflow":
			target = chat.WorkflowTarget(p.ID)
		case "swarm":
			target = chat.SwarmTarget()
		case "agent_tree":
			target = chat.AgentTreeTarget()
		default:
			return nil, errUnknown
		}
		return func(ctx context.Context, conv *chat.Conversation) error { return conv.Watch(ctx, target, p.On) }, nil
	})
	convReading("taskoutput", func(_ *Core, conv *chat.Conversation, p taskParams) (any, error) {
		out, got := conv.TaskOutput(p.Task)
		return TaskOutput{Got: got, Text: strings.TrimRight(tasks.PlainTerminalText(out.Text), " \t\r\n"), TotalBytes: out.TotalBytes,
			Truncated: out.Truncated, Error: out.ErrorIn(i18n.Locale())}, nil
	})
	convReading("subagent", func(c *Core, conv *chat.Conversation, p agentParams) (any, error) {
		s, watched := conv.Subagent(p.ToolUseID)
		list := s.Items
		if list == nil {
			list = []items.Item{}
		}
		lang := i18n.Locale()
		var modelName, modelText string
		if s.Meta != nil && (strings.TrimSpace(s.Meta.Model) != "" || strings.TrimSpace(s.Meta.Effort) != "") {
			lists := c.convModelListsForHarness(conv, conv.State(), s.Harness)
			modelName, _ = chat.SubagentModelParts(s.Harness, s.Meta.Model, s.Meta.Effort, lists...)
			modelText = chat.SubagentModelText(s.Harness, s.Meta.Model, s.Meta.Effort, lang, lists...)
		}
		return SubagentPage{Subagent: s.In(lang), Items: said(list, lang), Rev: s.Rev, Watched: watched,
			SwarmStatusText: chat.SwarmStatusText(s.SwarmStatus, lang), ModelName: modelName, ModelText: modelText}, nil
	})
	convBlocking("subagent.controls", chatOpTimeout, func(ctx context.Context, conv *chat.Conversation, p subagentControlParams) (any, error) {
		id := strings.TrimSpace(p.SubagentID)
		if id == "" {
			return nil, errors.New("subagent_id is required")
		}
		return conv.SubagentControls(ctx, id)
	})
	convBlocking("subagent.send", chatOpTimeout, func(ctx context.Context, conv *chat.Conversation, p subagentSendParams) (any, error) {
		id := strings.TrimSpace(p.SubagentID)
		text := strings.TrimSpace(p.Text)
		if id == "" || text == "" {
			return nil, errors.New("subagent_id and text are required")
		}
		return ok, conv.SendSubagent(ctx, id, text)
	})
}
