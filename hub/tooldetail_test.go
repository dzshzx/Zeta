package hub

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/hub/hubtest"
)

// conv.tool_detail 按需取主对话步骤、子代理步骤与待确认请求详情；
// 核心返回的错误直接交给界面。
func TestToolDetailCallerAndFallback(t *testing.T) {
	f := newChatFixture(t)
	var seen []map[string]any
	var nextErr error
	f.devices.Handle("conv.tool_detail", func(_ *hubtest.ChatLink, c hubtest.Call) (json.RawMessage, error) {
		var m map[string]any
		_ = json.Unmarshal([]byte(c.JSON()), &m)
		seen = append(seen, m)
		if nextErr != nil {
			err := nextErr
			nextErr = nil
			return nil, err
		}
		return json.RawMessage(`{"text":"/w/a.txt\n\nline1"}`), nil
	})

	convID := f.hub.NewChat()
	ch := f.hub.Conv(convID)
	if ch == nil || ch.Conv == nil {
		t.Fatalf("对话未打开：%+v", ch)
	}
	f.link().Push(`{"type":"conv.state","conv":"` + ch.Conv.Name() + `","full":true,"key":"k1"}`)

	stepLoad := f.hub.ToolDetailLoader(ch.Backend, ch.Conv, "")
	got, err := stepLoad("step-1", "en")
	if err != nil || got != "/w/a.txt\n\nline1" {
		t.Fatalf("主对话步骤详情：%q err=%v", got, err)
	}
	subLoad := f.hub.ToolDetailLoader(ch.Backend, ch.Conv, "agent-7")
	if _, err := subLoad("step-2", "zh-Hans"); err != nil {
		t.Fatalf("子代理步骤详情：%v", err)
	}
	promptLoad := f.hub.PromptDetailLoader(ch.Backend, ch.Conv)
	if _, err := promptLoad("req-9", "en"); err != nil {
		t.Fatalf("确认详情：%v", err)
	}
	if len(seen) != 3 {
		t.Fatalf("调用次数 = %d，want 3", len(seen))
	}
	if seen[0]["key"] != "k1" || seen[0]["step_id"] != "step-1" || seen[0]["lang"] != "en" {
		t.Errorf("主对话步骤参数：%v", seen[0])
	}
	if seen[1]["key"] != "k1" || seen[1]["step_id"] != "step-2" || seen[1]["subagent_id"] != "agent-7" || seen[1]["lang"] != "zh-Hans" {
		t.Errorf("子代理参数：%v", seen[1])
	}
	if seen[2]["key"] != "k1" || seen[2]["prompt_id"] != "req-9" || seen[2]["lang"] != "en" {
		t.Errorf("确认参数：%v", seen[2])
	}

	// 普通错误不回退
	nextErr = errors.New("disconnected")
	if _, err := stepLoad("step-1", "en"); err == nil || !strings.Contains(err.Error(), "disconnected") {
		t.Fatalf("瞬时断连错误应直接返回：%v", err)
	}

	nextErr = errors.New("unknown method: conv.tool_detail")
	if _, err := stepLoad("step-1", "en"); err == nil {
		t.Fatal("丢失核心错误")
	}
}
