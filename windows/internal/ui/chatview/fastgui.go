package chatview

import (
	"strings"

	"github.com/dzshzx/Zeta/hub/chat/items"
)

// StandbyEndpoint 是 run_gui_task 失败摘要中解析出的备用视觉模型端点信息。
type StandbyEndpoint struct {
	ID   string
	Name string
}

// ParseGUITaskStandby 从 run_gui_task 的失败结果文本中解析 standby_endpoint_id 与 standby_endpoint_name。
// 仅当存在独立的非空 standby_endpoint_id 行时返回 ok=true；名称缺失时回退为 ID。
func ParseGUITaskStandby(text string) (StandbyEndpoint, bool) {
	if text == "" {
		return StandbyEndpoint{}, false
	}
	var id, name string
	for _, rawLine := range strings.Split(text, "\n") {
		line := strings.TrimSpace(rawLine)
		if val, ok := strings.CutPrefix(line, "standby_endpoint_id:"); ok {
			if id == "" {
				id = strings.TrimSpace(val)
			}
			continue
		}
		if val, ok := strings.CutPrefix(line, "standby_endpoint_name:"); ok {
			if name == "" {
				name = strings.TrimSpace(val)
			}
		}
	}
	if id == "" {
		return StandbyEndpoint{}, false
	}
	if name == "" {
		name = id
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
