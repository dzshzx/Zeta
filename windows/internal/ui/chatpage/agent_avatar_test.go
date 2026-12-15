package chatpage

import (
	"bytes"
	"testing"
)

func TestAgentAvatars(t *testing.T) {
	for id, index := range map[string]int{"actor-5": 18, "检查🪐": 11, "agent_7ffe386d-bd62-4320-8a81-90b3cb933bb2": 12} {
		if got := agentAvatarIndex(id); got != index {
			t.Errorf("头像 %q 索引 %d，期望 %d", id, got, index)
		}
	}
	for i, shape := range agentShapes {
		light, dark := shape.light(), shape.dark()
		if len(light.Unsupported()) != 0 || len(dark.Unsupported()) != 0 {
			t.Errorf("头像 %d 不支持：%v %v", i, light.Unsupported(), dark.Unsupported())
		}
		a, b := light.Image(24, 24, nil), dark.Image(24, 24, nil)
		if bytes.Equal(a.Pix, b.Pix) {
			t.Errorf("头像 %d 没有随深色模式变化", i)
		}
	}
}
