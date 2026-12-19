package hub

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/hub/hubtest"
)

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
		if m["step_id"] == "diff-1" {
			return json.RawMessage(`{"text":"/w/big.go\n\ncode","diff":{"path":"/w/big.go","created":true,"numbered":true,"added":2,"line_count":2,"hunks":[{"lines":[{"kind":"added","text":"a","new":1},{"kind":"added","text":"b","new":2}]}]}}`), nil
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
	if err != nil || got.Text != "/w/a.txt\n\nline1" || got.Diff != nil {
		t.Fatalf("主对话步骤详情：%+v err=%v", got, err)
	}
	diffRes, err := stepLoad("diff-1", "en")
	if err != nil || diffRes.Diff == nil || diffRes.Diff.Deferred || len(diffRes.Diff.Hunks) != 1 || diffRes.Diff.Path != "/w/big.go" {
		t.Fatalf("带 Diff 的步骤详情：%+v err=%v", diffRes, err)
	}
	subLoad := f.hub.ToolDetailLoader(ch.Backend, ch.Conv, "agent-7")
	if _, err := subLoad("step-2", "zh-Hans"); err != nil {
		t.Fatalf("子代理步骤详情：%v", err)
	}
	promptLoad := f.hub.PromptDetailLoader(ch.Backend, ch.Conv)
	if _, err := promptLoad("req-9", "en"); err != nil {
		t.Fatalf("确认详情：%v", err)
	}
	if len(seen) != 4 {
		t.Fatalf("调用次数 = %d，want 4", len(seen))
	}
	if seen[0]["key"] != "k1" || seen[0]["step_id"] != "step-1" || seen[0]["lang"] != "en" {
		t.Errorf("主对话步骤参数：%v", seen[0])
	}
	if seen[2]["key"] != "k1" || seen[2]["step_id"] != "step-2" || seen[2]["subagent_id"] != "agent-7" || seen[2]["lang"] != "zh-Hans" {
		t.Errorf("子代理参数：%v", seen[2])
	}
	if seen[3]["key"] != "k1" || seen[3]["prompt_id"] != "req-9" || seen[3]["lang"] != "en" {
		t.Errorf("确认参数：%v", seen[3])
	}

	nextErr = errors.New("disconnected")
	if _, err := stepLoad("step-1", "en"); err == nil || !strings.Contains(err.Error(), "disconnected") {
		t.Fatalf("瞬时断连错误应直接返回：%v", err)
	}

	nextErr = errors.New("unknown method: conv.tool_detail")
	if _, err := stepLoad("step-1", "en"); err == nil {
		t.Fatal("丢失核心错误")
	}

	// Offline fallback (conv.Key() == "") must mark Degraded: true.
	offlineID := f.hub.NewChat()
	offlineCh := f.hub.Conv(offlineID)
	f.link().Push(`{"type":"conv.state","conv":"` + offlineCh.Conv.Name() + `","full":true,"key":""}`)
	f.link().Push(`{"type":"conv.items","conv":"` + offlineCh.Conv.Name() + `","full":true,"items":[{"kind":"work","id":"w1","steps":[{"kind":"tool","id":"off-1","name":"Read","status":"success","input":{"file_path":"/w/off.txt"},"result":"offline content"}]}]}`)
	offlineLoad := f.hub.ToolDetailLoader(offlineCh.Backend, offlineCh.Conv, "")
	offRes, err := offlineLoad("off-1", "en")
	if err != nil || !offRes.Degraded || !strings.Contains(offRes.Text, "offline content") {
		t.Fatalf("offline fallback should set Degraded=true: %+v err=%v", offRes, err)
	}
	if got.Degraded {
		t.Fatalf("live conv.tool_detail should have Degraded=false: %+v", got)
	}
}
