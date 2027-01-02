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
		if m["step_id"] == "fa-1" {
			return json.RawMessage(`{"text":"line1","result":"line1","file_activity_view":{"kind":"read","read_lines":[{"num":1,"text":"line1"}]}}`), nil
		}
		return json.RawMessage(`{"text":"/w/a.txt\n\nline1"}`), nil
	})

	convID := f.hub.NewChat()
	ch := f.hub.Conv(convID)
	if ch == nil || ch.Conv == nil {
		t.Fatalf("对话未打开：%+v", ch)
	}
	f.link().Push(`{"type":"conv.state","conv":"` + ch.Conv.Name() + `","full":true,"key":"k1"}`)

	stepLoad := f.hub.ToolDetailFullLoader(ch.Backend, ch.Conv, "")
	got, err := stepLoad("step-1", "en", false)
	if err != nil || got.Text != "/w/a.txt\n\nline1" || got.Diff != nil {
		t.Fatalf("主对话步骤详情：%+v err=%v", got, err)
	}
	diffRes, err := stepLoad("diff-1", "en", false)
	if err != nil || diffRes.Diff == nil || diffRes.Diff.Deferred || len(diffRes.Diff.Hunks) != 1 || diffRes.Diff.Path != "/w/big.go" {
		t.Fatalf("带 Diff 的步骤详情：%+v err=%v", diffRes, err)
	}
	faRes, err := stepLoad("fa-1", "en", false)
	if err != nil || faRes.Result != "line1" || faRes.FileActivityView == nil || faRes.FileActivityView.Kind != "read" || len(faRes.FileActivityView.ReadLines) != 1 || faRes.FileActivityView.ReadLines[0].Text != "line1" {
		t.Fatalf("带 FileActivityView 的步骤详情：%+v err=%v", faRes, err)
	}
	subLoad := f.hub.ToolDetailFullLoader(ch.Backend, ch.Conv, "agent-7")
	if _, err := subLoad("step-2", "zh-Hans", false); err != nil {
		t.Fatalf("子代理步骤详情：%v", err)
	}
	promptLoad := f.hub.PromptDetailLoader(ch.Backend, ch.Conv)
	if _, err := promptLoad("req-9", "en"); err != nil {
		t.Fatalf("确认详情：%v", err)
	}
	if len(seen) != 5 {
		t.Fatalf("调用次数 = %d，want 5", len(seen))
	}
	if seen[0]["key"] != "k1" || seen[0]["step_id"] != "step-1" || seen[0]["lang"] != "en" {
		t.Errorf("主对话步骤参数：%v", seen[0])
	}
	if seen[3]["key"] != "k1" || seen[3]["step_id"] != "step-2" || seen[3]["subagent_id"] != "agent-7" || seen[3]["lang"] != "zh-Hans" {
		t.Errorf("子代理参数：%v", seen[3])
	}
	if seen[4]["key"] != "k1" || seen[4]["prompt_id"] != "req-9" || seen[4]["lang"] != "en" {
		t.Errorf("确认参数：%v", seen[4])
	}

	nextErr = errors.New("disconnected")
	if _, err := stepLoad("step-1", "en", false); err == nil || !strings.Contains(err.Error(), "disconnected") {
		t.Fatalf("瞬时断连错误应直接返回：%v", err)
	}

	nextErr = errors.New("unknown method: conv.tool_detail")
	if _, err := stepLoad("step-1", "en", false); err == nil {
		t.Fatal("丢失核心错误")
	}

	// Offline fallback (conv.Key() == "") must mark Degraded: true and parse FileActivityView.
	offlineID := f.hub.NewChat()
	offlineCh := f.hub.Conv(offlineID)
	f.link().Push(`{"type":"conv.state","conv":"` + offlineCh.Conv.Name() + `","full":true,"key":""}`)
	f.link().Push(`{"type":"conv.items","conv":"` + offlineCh.Conv.Name() + `","full":true,"items":[{"kind":"work","id":"w1","steps":[{"kind":"tool","id":"off-1","name":"read_file","status":"success","input":{"Path":"/w/off.txt"},"result":"offline content\nline2\nline3\nline4\nline5\nline6\nline7\nline8\nline9\nline10\nline11\nline12","file_activity":{"kind":"read","start_line":1,"end_line":12,"total_lines":12}}]}]}`)
	offlineFullLoad := f.hub.ToolDetailFullLoader(offlineCh.Backend, offlineCh.Conv, "")
	offPrev, err := offlineFullLoad("off-1", "en", false)
	if err != nil || !offPrev.Degraded || !strings.Contains(offPrev.Result, "offline content") || offPrev.FileActivityView == nil || offPrev.FileActivityView.HeadCount != 6 || offPrev.FileActivityView.Omitted != 3 {
		t.Fatalf("offline fallback preview unexpected: %+v err=%v", offPrev, err)
	}
	offFull, err := offlineFullLoad("off-1", "en", true)
	if err != nil || !offFull.Degraded || offFull.FileActivityView == nil || offFull.FileActivityView.Omitted != 0 || len(offFull.FileActivityView.ReadLines) != 12 {
		t.Fatalf("offline fallback full unexpected: %+v err=%v", offFull, err)
	}
	if got.Degraded {
		t.Fatalf("live conv.tool_detail should have Degraded=false: %+v", got)
	}

	// Offline leaned step (result == "" && result_in_detail == true) must NOT fabricate FileActivityView{Empty: true}.
	leanID := f.hub.NewChat()
	leanCh := f.hub.Conv(leanID)
	f.link().Push(`{"type":"conv.state","conv":"` + leanCh.Conv.Name() + `","full":true,"key":""}`)
	f.link().Push(`{"type":"conv.items","conv":"` + leanCh.Conv.Name() + `","full":true,"items":[{"kind":"work","id":"w2","steps":[{"kind":"tool","id":"lean-read","name":"read_file","status":"success","input":{"Path":"/w/lean.txt"},"result":"","result_in_detail":true,"file_activity":{"kind":"read","start_line":1,"end_line":5,"total_lines":5}},{"kind":"tool","id":"lean-grep","name":"grep_search","status":"success","input":{"Query":"needle"},"result":"","result_in_detail":true,"file_activity":{"kind":"grep","match_count":3,"file_count":1}}]}]}`)
	leanLoad := f.hub.ToolDetailFullLoader(leanCh.Backend, leanCh.Conv, "")
	if leanReadRes, err := leanLoad("lean-read", "en", false); err == nil || leanReadRes.FileActivityView != nil {
		t.Fatalf("offline leaned Read step must not fabricate empty FileActivityView: %+v err=%v", leanReadRes, err)
	}
	if leanGrepRes, err := leanLoad("lean-grep", "en", false); err != nil || !leanGrepRes.Degraded || leanGrepRes.FileActivityView != nil {
		t.Fatalf("offline leaned Grep step must not fabricate empty FileActivityView: %+v err=%v", leanGrepRes, err)
	}
}
