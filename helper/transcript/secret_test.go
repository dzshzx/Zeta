package transcript

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestTypedSecretLeavesTheChat(t *testing.T) {
	const word = "correct-horse"
	typed := func(name, input, result string) *Step {
		s := &Step{Kind: StepTool, Name: name, Input: json.RawMessage(input), Status: ToolRunning}
		s.derive()
		if result != "" {
			s.Status, s.Result = ToolSuccess, result
			s.deriveResult()
		}
		return s
	}
	const phone = "mcp__zeta-phone-use__"
	cases := []struct {
		name, tool, input, result string
		hidden                    bool
	}{
		{"结果说是密码框", phone + "type_text", `{"node":3,"text":"correct-horse"}`, secretTypedMark + "\n主屏", true},
		{"参数写明是密码框，还没有结果", phone + "type_text", `{"match":"登录密码","text":"correct-horse"}`, "", true},
		{"资源 id 写明是密码框", phone + "type_text", `{"id":"com.x:id/et_password","text":"correct-horse"}`, "", true},
		{"Antigravity 套了一层", "call_mcp_tool", `{"ServerName":"zeta-phone-use","ToolName":"type_text","Arguments":{"node":1,"text":"correct-horse"}}`, secretTypedMark, true},
		{"网页的密码框", phone + "browser", `{"action":"type","element":2,"text":"correct-horse"}`, secretTypedMark, true},
		{"普通输入框", phone + "type_text", `{"node":3,"text":"correct-horse"}`, "主屏", false},
		{"等网页出字", phone + "browser", `{"action":"wait","text":"correct-horse"}`, "", false},
		{"别的工具碰巧有这句", "Bash", `{"command":"echo","text":"correct-horse"}`, secretTypedMark, false},
		{"run_steps 按 match 命名脱敏", phone + "run_steps", `{"steps":[{"op":"type_text","match":"输入密码","text":"correct-horse"}]}`, "", true},
		{"run_steps 按 id 命名脱敏", phone + "run_steps", `{"steps":[{"action":"type_text","id":"com.x:id/pwd_input","text":"correct-horse"}]}`, "", true},
		{"run_steps 按结果标记脱敏", phone + "run_steps", `{"steps":[{"op":"type_text","node":2,"text":"correct-horse"}]}`, secretTypedMark + "\n主屏", true},
		{"run_steps 普通非密码子步不误脱敏", phone + "run_steps", `{"steps":[{"op":"type_text","match":"搜索","text":"correct-horse"}]}`, "主屏", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := typed(c.tool, c.input, c.result)
			look, _ := json.Marshal(s)
			all := string(look) + s.Present("").Detail
			if got := !strings.Contains(all, word); got != c.hidden {
				t.Fatalf("抹掉了=%v，要 %v：%s", got, c.hidden, all)
			}
		})
	}
}
