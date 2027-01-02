package mobile

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/helper/bridgeproto"
	"github.com/dzshzx/Zeta/helper/prompt"
	"github.com/dzshzx/Zeta/hub/chat"
	"github.com/dzshzx/Zeta/hub/chat/items"
	"github.com/dzshzx/Zeta/hub/hubtest"
	"github.com/egoist/mygo/i18n"
)

func TestSaidFillsToolTitleInUILanguage(t *testing.T) {
	raw := `[{"kind":"work","id":"w1","steps":[
		{"kind":"tool","id":"t1","name":"Write","input":{"file_path":"/w/a.txt","content":"x"},"status":"running",
		 "icon":"edit","title":"写入 a.txt","title_code":"chatToolWrite","title_args":{"name":"a.txt"}},
		{"kind":"tool","id":"t2","name":"swarm","input":{"title":"review"},"status":"running",
		 "icon":"agent","title":"协同代理 · review","title_code":"chatToolTitleWith",
		 "title_args":{"title":{"code":"chatToolSwarm"},"detail":"review"}},
		{"kind":"tool","id":"t3","name":"Bash","input":{"command":"ls","description":"列出文件"},"status":"running",
		 "icon":"terminal","title":"列出文件"},
		{"kind":"tool","id":"t4","name":"call_mcp_tool","status":"running",
		 "input":{"ServerName":"phone","ToolName":"tap","Arguments":{"node":3}},
		 "icon":"tap","title":"手机 · tap","title_code":"chatToolPhone","title_args":{"tool":"tap"},
		 "phone_tool":"tap","phone_args":{"node":3}}]}]`
	list, err := items.Decode([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	out := said(list, "en")
	steps := out[0].Steps
	for i, want := range []string{"Write a.txt", "Swarm · review", "列出文件", "Phone · tap"} {
		if steps[i].Title != want {
			t.Errorf("第 %d 步标题 = %q，want %q", i, steps[i].Title, want)
		}
	}
	if steps[3].PhoneTool != "tap" || steps[3].PhoneArgs["node"] != float64(3) || steps[3].Icon != "tap" {
		t.Errorf("手机工具 = %+v", steps[3])
	}
	if list[0].Steps[0].Title != "写入 a.txt" {
		t.Errorf("said 不该改原来的列表：%q", list[0].Steps[0].Title)
	}
	b, err := json.Marshal(out[0].Steps[0])
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), `"detail"`) {
		t.Errorf("发给界面的步骤不带详情：%s", b)
	}
}

func TestPromptsSaidFillsToolTitle(t *testing.T) {
	raw, err := bridgeproto.EncodeFrame(
		bridgeproto.Header{Harness: bridgeproto.HarnessAgy, SessionID: "s-title"},
		bridgeproto.PermissionRequestBody{
			RequestID: "r",
			ToolName:  "read_file",
			Input:     json.RawMessage(`{"Path":"/w/a.go"}`),
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	p := prompt.Parse(raw)
	out := promptsSaid([]prompt.Prompt{*p}, "en")
	if out[0].Title != "Read a.go" || out[0].Notice != "Zeta wants to use read_file" || out[0].Icon != "code" {
		t.Errorf("确认 = %+v", out[0])
	}
	if p.Title != "读取 a.go" {
		t.Errorf("promptsSaid 不该改原来的请求：%q", p.Title)
	}
}

func TestToolDetail(t *testing.T) {
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })
	i18n.SetLocaleFunc(func() string { return "en" })
	call := func(params string) string {
		t.Helper()
		got, err := routes["tool.detail"].blocking(nil, json.RawMessage(params))
		if err != nil {
			t.Fatal(err)
		}
		rep := got.(ToolDetailReply)
		if !rep.Degraded {
			t.Errorf("离线回退应标记 Degraded=true: %+v", rep)
		}
		return rep.Text
	}
	if got := call(`{"name":"write_file","input":{"Path":"/w/a.txt","Content":"整个文件"}}`); got != "/w/a.txt\n\n整个文件" {
		t.Errorf("write_file 的详情 = %q", got)
	}
	if got := call(`{"step_id":"s-off","name":"run_command","input":{"CommandLine":"echo hi"}}`); got != "echo hi" {
		t.Errorf("带 step_id 的离线回退详情 = %q", got)
	}
	if got := call(`{"name":"call_mcp_tool","input":{"ServerName":"phone","ToolName":"shell","Arguments":{"command":"id"}}}`); got != "id" {
		t.Errorf("手机命令行的详情 = %q", got)
	}
	if got := call(`{"name":"mcp__github__create_issue","input":{"title":"bug"}}`); !strings.Contains(got, `"title": "bug"`) {
		t.Errorf("MCP 工具的详情是整份参数：%q", got)
	}
	if got := call(`{"name":"read_file"}`); got != "" {
		t.Errorf("没有参数时详情为空：%q", got)
	}
}

func TestToolDetailFromConvRPC(t *testing.T) {
	c, d, changed := newWatchedCore(t)
	d.OnChat = func(l *hubtest.ChatLink) { l.Connect() }
	p := probeDevice(t, c, "me@box", "")
	added := call[AddReply](t, c, "add", map[string]string{"token": p.Token})
	backend := added.Device.ID

	var gotCalls []string
	d.Handle("conv.tool_detail", func(_ *hubtest.ChatLink, req hubtest.Call) (json.RawMessage, error) {
		gotCalls = append(gotCalls, req.JSON())
		if strings.Contains(req.JSON(), `"step_id":"diff-1"`) {
			return json.RawMessage(`{"text":"remote diff detail","diff":{"path":"/w/big.go","created":true,"numbered":true,"added":1,"line_count":1,"hunks":[{"lines":[{"kind":"added","text":"x","new":1}]}]}}`), nil
		}
		return json.RawMessage(`{"text":"remote detail","head":"remote"}`), nil
	})

	opened := call[OpenReply](t, c, "new", map[string]string{"backend": backend})
	var convName string
	until(t, c, changed, func() bool {
		ch := c.hub.Conv(opened.ConvID)
		if ch == nil || ch.Conv == nil {
			return false
		}
		convName = ch.Conv.Name()
		return d.Chat(backend) != nil
	})
	d.Chat(backend).Push(`{"type":"conv.state","conv":"` + convName + `","full":true,"key":"k-mob"}`)
	until(t, c, changed, func() bool {
		ch := c.hub.Conv(opened.ConvID)
		return ch != nil && ch.Conv != nil && ch.Conv.Key() == "k-mob"
	})

	reply := call[ToolDetailReply](t, c, "tool.detail", map[string]any{
		"conv_id":     opened.ConvID,
		"step_id":     "s1",
		"subagent_id": "sub1",
	})
	if reply.Text != "remote detail" || reply.Head != "remote" || reply.Diff != nil || reply.Degraded {
		t.Fatalf("tool.detail = %+v", reply)
	}
	diffReply := call[ToolDetailReply](t, c, "tool.detail", map[string]any{
		"conv_id": opened.ConvID,
		"step_id": "diff-1",
	})
	if diffReply.Text != "remote diff detail" || diffReply.Degraded || diffReply.Diff == nil || diffReply.Diff.Deferred || len(diffReply.Diff.Hunks) != 1 || diffReply.Diff.Path != "/w/big.go" {
		t.Fatalf("tool.detail diff = %+v", diffReply)
	}
	if len(gotCalls) != 2 || !strings.Contains(gotCalls[0], `"step_id":"s1"`) || !strings.Contains(gotCalls[0], `"subagent_id":"sub1"`) {
		t.Fatalf("conv.tool_detail 请求：%v", gotCalls)
	}

	// 验证 conv.Key() 为空走 hub 离线回退时，mobile.ToolDetailReply 原样透传 Degraded=true。
	offOpened := call[OpenReply](t, c, "new", map[string]string{"backend": backend})
	var offConvName string
	until(t, c, changed, func() bool {
		ch := c.hub.Conv(offOpened.ConvID)
		if ch == nil || ch.Conv == nil {
			return false
		}
		offConvName = ch.Conv.Name()
		return d.Chat(backend) != nil
	})
	d.Chat(backend).Push(`{"type":"conv.state","conv":"` + offConvName + `","full":true,"key":""}`)
	d.Chat(backend).Push(`{"type":"conv.items","conv":"` + offConvName + `","full":true,"items":[{"kind":"work","id":"w-off","steps":[{"kind":"tool","id":"off-step","name":"Bash","status":"success","input":{"command":"echo off"},"result":"off"}]}]}`)
	until(t, c, changed, func() bool {
		ch := c.hub.Conv(offOpened.ConvID)
		return ch != nil && ch.Conv != nil && len(ch.Conv.Items()) > 0
	})
	offReply := call[ToolDetailReply](t, c, "tool.detail", map[string]any{
		"conv_id": offOpened.ConvID,
		"step_id": "off-step",
	})
	if !offReply.Degraded || !strings.Contains(offReply.Text, "echo off") {
		t.Fatalf("offline conv tool.detail should forward Degraded=true: %+v", offReply)
	}
}

func TestStepPatchLocalizationAndDeltaMerge(t *testing.T) {
	u := &chat.Update{
		Items: []chat.ItemsChange{
			{
				At:    0,
				Items: []items.Item{},
				StepPatch: &items.StepPatch{
					ID: "w1",
					Updates: []items.StepPatchUpdate{{
						Index: 0,
						Step: items.Step{
							Kind: items.Tool, ID: "t1", Name: "Write", Status: items.ToolSuccess,
							Title: "写入 a.txt", TitleCode: "chatToolWrite", TitleArgs: map[string]any{"name": "a.txt"},
							Result: "已中断", ResultCode: "stepInterrupted",
						},
					}},
					Append: []items.Step{{
						Kind: items.Tool, ID: "t2", Name: "Read", Status: items.ToolRunning,
						Title: "读取 b.txt", TitleCode: "chatToolRead", TitleArgs: map[string]any{"name": "b.txt"},
						HasDetail: true,
					}},
				},
			},
		},
	}
	var out Chat
	appendChatDeltas(&out, u, false, "en")
	patched := out.Items[0].StepPatch
	if patched.Updates[0].Step.Title != "Write a.txt" || patched.Updates[0].Step.Result != "Interrupted" {
		t.Fatalf("StepPatch Updates 未本地化：%#v", patched.Updates[0].Step)
	}
	if patched.Append[0].Title != "Read b.txt" {
		t.Fatalf("StepPatch Append 未本地化：%#v", patched.Append[0])
	}
	if u.Items[0].StepPatch.Updates[0].Step.Title != "写入 a.txt" {
		t.Fatalf("appendChatDeltas 不应修改原日志：%q", u.Items[0].StepPatch.Updates[0].Step.Title)
	}
	merged := mergeChatItems(
		[]chat.ItemsChange{{Full: true, Items: []items.Item{{Kind: items.Work, ID: "w1", Steps: []items.Step{{Kind: items.Tool, ID: "t1", Status: items.ToolRunning}}}}}},
		out.Items,
	)
	gotSteps := merged[0].Items[0].Steps
	if len(gotSteps) != 2 || gotSteps[0].Status != items.ToolSuccess || gotSteps[1].ID != "t2" || !gotSteps[1].HasDetail {
		t.Fatalf("mergeChatItems StepPatch 结果不对：%#v", gotSteps)
	}
}

func TestMobileToolDetailFullAndNoticeDetail(t *testing.T) {
	c, d, changed := newWatchedCore(t)
	d.OnChat = func(l *hubtest.ChatLink) { l.Connect() }
	p := probeDevice(t, c, "me@box", "")
	added := call[AddReply](t, c, "add", map[string]string{"token": p.Token})
	backend := added.Device.ID

	var gotFullReq string
	var gotNoticeReq string
	d.Handle("conv.tool_detail", func(_ *hubtest.ChatLink, req hubtest.Call) (json.RawMessage, error) {
		gotFullReq = req.JSON()
		return json.RawMessage(`{"text":"full file body","result":"full file body","file_activity_view":{"kind":"read","read_lines":[{"num":1,"text":"full file body"}]},"truncated":true,"total_lines":2500,"total_bytes":300000}`), nil
	})
	d.Handle("conv.notice_detail", func(_ *hubtest.ChatLink, req hubtest.Call) (json.RawMessage, error) {
		gotNoticeReq = req.JSON()
		return json.RawMessage(`{"summary":"# Summary\nOK","available":true,"trigger":"auto","pre_tokens":80000,"post_tokens":12000,"post_tokens_excludes_system":true,"covered_turns":5}`), nil
	})

	opened := call[OpenReply](t, c, "new", map[string]string{"backend": backend})
	var convName string
	until(t, c, changed, func() bool {
		ch := c.hub.Conv(opened.ConvID)
		if ch == nil || ch.Conv == nil {
			return false
		}
		convName = ch.Conv.Name()
		return d.Chat(backend) != nil
	})
	d.Chat(backend).Push(`{"type":"conv.state","conv":"` + convName + `","full":true,"key":"k-p2"}`)
	until(t, c, changed, func() bool {
		ch := c.hub.Conv(opened.ConvID)
		return ch != nil && ch.Conv != nil && ch.Conv.Key() == "k-p2"
	})

	td := call[ToolDetailReply](t, c, "tool.detail", map[string]any{
		"conv_id": opened.ConvID,
		"step_id": "step-1",
		"full":    true,
	})
	if !strings.Contains(gotFullReq, `"full":true`) || td.Text != "full file body" || td.Result != "full file body" || td.FileActivityView == nil || td.FileActivityView.Kind != items.FileActivityRead || len(td.FileActivityView.ReadLines) != 1 || !td.Truncated || td.TotalLines != 2500 || td.TotalBytes != 300000 {
		t.Fatalf("tool.detail(full=true) req=%s reply=%+v", gotFullReq, td)
	}

	nd := call[NoticeDetailReply](t, c, "notice.detail", map[string]any{
		"conv_id":   opened.ConvID,
		"notice_id": "n-1",
	})
	if !strings.Contains(gotNoticeReq, `"notice_id":"n-1"`) || !nd.Available || nd.Summary != "# Summary\nOK" || !nd.PostTokensExcludesSystem || nd.CoveredTurns != 5 || nd.PreTokens == nil || *nd.PreTokens != 80000 {
		t.Fatalf("notice.detail req=%s reply=%+v", gotNoticeReq, nd)
	}
}
