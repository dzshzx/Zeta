package sessionproto

import (
	"cmp"
	"strings"
)

// ThreadEvent 是主会话里真正提交的用户请求或一轮完整回复。At 是记录内的 Unix 毫秒。
type ThreadEvent struct {
	At   int64
	User bool
	Step int `json:",omitempty"`
}

// After 同一秒内 Antigravity 可能连续落下多条记录，使用步骤号区分。
func (e ThreadEvent) After(prev ThreadEvent) bool {
	if e.At != prev.At {
		return e.At > prev.At
	}
	if e.At == 0 {
		return false
	}
	if e.Step != prev.Step {
		return e.Step > prev.Step
	}
	// 同一毫秒的输入和回复只能单向推进，重读旧输入不能让已完成的会话再次上浮。
	return prev.User && !e.User
}

func UserEvent(at int64, text string, attachment bool) ThreadEvent {
	text = strings.TrimSpace(text)
	if _, _, peer := ParseZetaPeerEnvelope(text); peer {
		return ThreadEvent{}
	}
	if !attachment {
		if PromptBody(text) == "" {
			return ThreadEvent{}
		}
		switch strings.Fields(text)[0] {
		case "/model", "/rename", "/clear", "/resume", "/exit", "/quit", "/compact", "/rewind", "/config", "/permissions", "/status", "/help", "/effort", "/switch", "/conversation", "/title":
			return ThreadEvent{}
		}
	}
	return ThreadEvent{At: at, User: true}
}

// ComparePosition 供主机截取工作集和中枢跨主机混排共用。位置越大越靠前。
func ComparePosition(a, b float64, hostA, hostB, idA, idB string) int {
	return cmp.Or(cmp.Compare(b, a), strings.Compare(idA, idB), strings.Compare(hostA, hostB))
}
