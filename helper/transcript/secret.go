package transcript

import (
	"encoding/json"
	"regexp"
	"strings"
)

const (
	// secretTypedMark 是手机往密码框里输入以后写进结果的一句（Android 的 CaptureGuard.kt，SECRET_TYPED_MARK），改的时候两边一起改。
	secretTypedMark = "填的是密码框，内容不显示"
	// secretMask 代替抹掉的字；Android 的标题见到它就说“输入密码”（SECRET_MASK）。
	secretMask = "••••"
)

// secretField 认按文字或资源 id 指明的密码框：结果还没回来时就先抹掉。
var secretField = regexp.MustCompile(`(?i)密码|口令|password|passwd|passcode|\bpwd\b|_pwd|pwd_|pin_?code|\bcvv\b`)

// hideTypedSecret 抹掉手机工具往密码框里输入的字：聊天的标题、展开的详情都从参数来，抹在参数上就哪里都看不到。
// 凭结果里的一句认（按编号或焦点输入时参数里看不出是不是密码框），参数里写明了是密码框的不用等结果。改了返回 true。
func (s *Step) hideTypedSecret() bool {
	tool, ok := PhoneToolSuffix(s.Name)
	if !ok && s.PhoneTool != "" {
		tool, ok = s.PhoneTool, true
	}
	if !ok || tool != "type_text" && tool != BrowserTool && tool != "run_steps" {
		return false
	}
	in := parseInputObject(s.Input)
	args, _ := phoneToolArgs(in)
	if tool == "run_steps" {
		rawSteps, ok := args["steps"].([]any)
		if !ok || len(rawSteps) == 0 {
			return false
		}
		hasMark := strings.Contains(s.Result, secretTypedMark)
		changed := false
		for _, item := range rawSteps {
			step, ok := item.(map[string]any)
			if !ok {
				continue
			}
			op := strings.ToLower(strings.TrimSpace(strOf(step, "op")))
			if op == "" {
				op = strings.ToLower(strings.TrimSpace(strOf(step, "action")))
			}
			if op != "type_text" {
				continue
			}
			text := strOf(step, "text")
			if text == "" || text == secretMask {
				continue
			}
			named := secretField.MatchString(strOf(step, "match")) || secretField.MatchString(strOf(step, "id"))
			if !named && !hasMark {
				continue
			}
			step["text"] = secretMask
			changed = true
		}
		if !changed {
			return false
		}
		out, err := json.Marshal(in)
		if err != nil {
			return false
		}
		s.Input = out
		return true
	}
	text := strOf(args, "text")
	if text == "" || text == secretMask || tool == BrowserTool && strOf(args, "action") != "type" {
		return false
	}
	named := secretField.MatchString(strOf(args, "match")) || secretField.MatchString(strOf(args, "id"))
	if !named && !strings.Contains(s.Result, secretTypedMark) {
		return false
	}
	args["text"] = secretMask
	out, err := json.Marshal(in)
	if err != nil {
		return false
	}
	s.Input = out
	return true
}
