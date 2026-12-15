package sessionproto

// 子代理可操作范围由当前托管进程决定。旧桥接对未知控制请求也可能答 success，必须等它明确声明能力。
const (
	SubagentControlCapability = "subagent_control_v1"
	SubagentControlThread     = "thread"
	SubagentControlTask       = "task"
)

// SubagentControls 是查询时的快照，实际操作前桥接会再核对一次。
type SubagentControls struct {
	CanSend bool   `json:"can_send"`
	CanStop bool   `json:"can_stop"`
	Model   string `json:"model,omitempty"`
	Effort  string `json:"effort,omitempty"`
}
