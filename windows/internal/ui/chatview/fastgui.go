package chatview

import (
	"strings"

	"github.com/dzshzx/Zeta/helper/transcript"
	"github.com/dzshzx/Zeta/hub/chat/items"
)

// StandbyEndpoint 是 run_gui_task 失败摘要中解析出的备用视觉模型端点信息。
type StandbyEndpoint struct {
	ID   string
	Name string
}

// ParseGUITaskStandby 复用核心 transcript.ParseRunGUITaskStandby 解析备用视觉模型端点。
// 仅当结果头部存在非空 standby_endpoint_id 行时返回 ok=true；名称缺失时回退为 ID。
func ParseGUITaskStandby(text string) (StandbyEndpoint, bool) {
	id, name, ok := transcript.ParseRunGUITaskStandby(text)
	if !ok {
		return StandbyEndpoint{}, false
	}
	return StandbyEndpoint{ID: id, Name: name}, true
}

// guiTaskStandby 优先读取核心在 Look 中预解析的备用端点字段（LeanSteps 剥离 Result 后仍有效），为空时回退解析 Result。
func guiTaskStandby(s items.Step) (StandbyEndpoint, bool) {
	if id := strings.TrimSpace(s.GuiStandbyID); id != "" {
		name := strings.TrimSpace(s.GuiStandbyName)
		if name == "" {
			name = id
		}
		return StandbyEndpoint{ID: id, Name: name}, true
	}
	return ParseGUITaskStandby(s.Result)
}

func isRunGUITaskStep(s items.Step) bool {
	if s.Kind != items.Tool {
		return false
	}
	if s.PhoneTool == "run_gui_task" {
		return true
	}
	name := strings.TrimSpace(s.Name)
	return name == "run_gui_task" || strings.HasSuffix(name, "__run_gui_task")
}
