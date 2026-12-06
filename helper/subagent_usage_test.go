package main

import (
	"fmt"
	"reflect"
	"testing"

	"github.com/dzshzx/Zeta/helper/conv"
	"github.com/dzshzx/Zeta/helper/internal/sessions"
	ctxusage "github.com/dzshzx/Zeta/helper/usage"
)

// agentAnswer 是子代理记录里的一行回答：消息 id、模型、usage 四项、思考强度，可带发起子代理的工具调用。
func agentAnswer(id, model, effort string, in, out, read, write int, toolUses ...string) string {
	content := `[{"type":"text","text":"x"}]`
	if len(toolUses) > 0 {
		content = "["
		for i, u := range toolUses {
			if i > 0 {
				content += ","
			}
			content += fmt.Sprintf(`{"type":"tool_use","id":%q,"name":"Agent","input":{}}`, u)
		}
		content += "]"
	}
	return fmt.Sprintf(`{"type":"assistant","effort":%q,"message":{"id":%q,"model":%q,"content":%s,`+
		`"usage":{"input_tokens":%d,"output_tokens":%d,"cache_read_input_tokens":%d,"cache_creation_input_tokens":%d}}}`,
		effort, id, model, content, in, out, read, write)
}

// 一页里发起子代理的回答后面跟一条 subagent_usage：它和它又派的子代理按模型加起来；同一条消息拆成几行只算一次，
// 合成的回答不算；没有记录的调用不跟。
func TestHistoryFollowsSubagentCallsWithTheirUsage(t *testing.T) {
	e := testEnv(t)
	file := e.Root + "/-p/" + testSession + ".jsonl"
	writeLines(t, file,
		userLine("u1", "go"),
		`{"type":"assistant","message":{"id":"m1","model":"claude-opus-5-5","content":[`+
			`{"type":"tool_use","id":"toolu_a","name":"Agent","input":{}},{"type":"tool_use","id":"toolu_none","name":"Agent","input":{}}]},"uuid":"a1"}`,
		answerLine("a2", "done"))
	subagentLog(t, e, "aa", "toolu_a",
		`{"type":"user","message":{"content":"task"}}`,
		agentAnswer("s1", "claude-sonnet-5-5", "medium", 1, 2, 3, 4),
		agentAnswer("s1", "claude-sonnet-5-5", "medium", 1, 2, 3, 4, "toolu_b"), // 同一条消息的另一块
		agentAnswer("s2", "<synthetic>", "", 100, 100, 100, 100))
	subagentLog(t, e, "bb", "toolu_b",
		agentAnswer("h1", "claude-haiku-5-5", "low", 10, 20, 30, 40),
		agentAnswer("s3", "claude-sonnet-5-5", "low", 1, 1, 1, 1))

	res := mustHistory(t, e, conv.HistoryRequest{File: file})
	var kinds []string
	for _, ev := range res.Events {
		kinds = append(kinds, ev.Type)
	}
	if fmt.Sprint(kinds) != "[user assistant subagent_usage assistant]" {
		t.Fatalf("events %v", kinds)
	}
	u := res.Events[2]
	if u.ToolUseID != "toolu_a" {
		t.Fatalf("usage %+v", u)
	}
	got := map[string]ctxusage.APITokens{}
	for _, m := range u.Models {
		got[m.Model] = m.Usage
	}
	want := map[string]ctxusage.APITokens{
		"claude-sonnet-5-5": {Input: 2, Output: 3, CacheRead: 4, CacheWrite: 5},
		"claude-haiku-5-5":  {Input: 10, Output: 20, CacheRead: 30, CacheWrite: 40},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("models %+v, want %+v", got, want)
	}
}

// 子代理查看页读到的回答带着实际用的模型和思考强度；合成的回答不带；meta 里指定的思考强度照样带出。
func TestSubagentEventsCarryModelAndEffort(t *testing.T) {
	e := testEnv(t)
	dir := e.Root + "/-p/" + testSession + "/subagents"
	writeLines(t, dir+"/agent-cc.jsonl",
		agentAnswer("s1", "claude-sonnet-5-5", "medium", 1, 1, 1, 1),
		`{"type":"assistant","effort":"high","message":{"id":"s2","model":"<synthetic>","content":[{"type":"text","text":"x"}]}}`)
	writeFile(t, dir+"/agent-cc.meta.json", `{"toolUseId":"toolu_c","model":"sonnet","effort":"medium"}`)
	res := mustSubagent(t, e, conv.SubagentRequest{ToolUse: "toolu_c", Sessions: []string{testSession}})
	if res.Meta.Model != "sonnet" || res.Meta.Effort != "medium" {
		t.Errorf("meta %+v", res.Meta)
	}
	if len(res.Events) != 2 || res.Events[0].Message.Model != "claude-sonnet-5-5" || res.Events[0].Effort != "medium" {
		t.Fatalf("events %+v", res.Events)
	}
	if res.Events[1].Message.Model != "" {
		t.Errorf("synthetic answer carries a model: %+v", res.Events[1])
	}
	if res.Events[1].Effort != "" {
		t.Errorf("synthetic answer carries an effort: %+v", res.Events[1])
	}
}

func TestSubagentUsagePreservesCacheCreationSpeedAndUnmatched(t *testing.T) {
	e := testEnv(t)
	file := e.Root + "/-p/" + testSession + ".jsonl"
	writeLines(t, file,
		userLine("u1", "run workflow"),
		`{"type":"assistant","message":{"id":"m1","model":"claude-opus-5-5","content":[{"type":"tool_use","id":"toolu_a","name":"Agent","input":{}}]},"uuid":"a1"}`,
		answerLine("a2", "done"))
	// 有 toolUseId 的子代理：同时含 5m 缓存写入与 fast 速率请求
	subagentLog(t, e, "aa", "toolu_a",
		`{"type":"assistant","message":{"id":"s1","model":"claude-sonnet-5-5","content":[{"type":"text","text":"x"}],`+
			`"usage":{"input_tokens":10,"output_tokens":20,"cache_read_input_tokens":30,"cache_creation_input_tokens":40,"cache_creation":{"ephemeral_5m_input_tokens":40}}}}`,
		`{"type":"assistant","message":{"id":"s2","model":"claude-sonnet-5-5","content":[{"type":"text","text":"y"}],`+
			`"usage":{"input_tokens":5,"output_tokens":6,"cache_read_input_tokens":7,"cache_creation_input_tokens":8,"cache_creation":{"ephemeral_1h_input_tokens":8},"speed":"fast"}}}`)
	// 无 toolUseId 的 workflow-subagent：应通过 unmatchedEvent 纳入历史用量，且在历史中补出入口
	dir := e.Root + "/-p/" + testSession + "/subagents"
	writeLines(t, dir+"/agent-wf1.jsonl",
		`{"type":"user","message":{"content":"workflow step"}}`,
		`{"type":"assistant","message":{"id":"w1","model":"claude-haiku-5-5","content":[{"type":"text","text":"ok"}],`+
			`"usage":{"input_tokens":100,"output_tokens":50,"cache_read_input_tokens":0,"cache_creation_input_tokens":200,"cache_creation":{"ephemeral_5m_input_tokens":200}}}}`)
	writeFile(t, dir+"/agent-wf1.meta.json", `{"agentType":"workflow-subagent","description":"lint","finished":true}`)

	res := mustHistory(t, e, conv.HistoryRequest{File: file})
	var matched, unmatched *conv.HistoryEvent
	foundWorkflowEntry := false
	for i := range res.Events {
		ev := &res.Events[i]
		if ev.Type == "subagent_usage" && ev.ToolUseID == "toolu_a" {
			matched = ev
		}
		if ev.Type == "subagent_usage" && ev.ToolUseID == "claude-subagents" {
			unmatched = ev
		}
		if ev.ToolUseResult != nil && ev.ToolUseResult.AgentID == "wf1" {
			foundWorkflowEntry = true
		}
	}
	if matched == nil || len(matched.Models) != 2 {
		t.Fatalf("matched subagent usage = %+v", matched)
	}
	if matched.Models[0].Usage.Speed != "" || matched.Models[0].Usage.CacheCreation == nil || matched.Models[0].Usage.CacheCreation.Ephemeral5m != 40 {
		t.Errorf("standard bucket = %+v", matched.Models[0])
	}
	if matched.Models[1].Usage.Speed != "fast" || matched.Models[1].Usage.CacheCreation == nil || matched.Models[1].Usage.CacheCreation.Ephemeral1h != 8 {
		t.Errorf("fast bucket = %+v", matched.Models[1])
	}
	if unmatched == nil || len(unmatched.Models) != 1 || unmatched.Models[0].Model != "claude-haiku-5-5" ||
		unmatched.Models[0].Usage.Input != 100 || unmatched.Models[0].Usage.CacheCreation == nil || unmatched.Models[0].Usage.CacheCreation.Ephemeral5m != 200 {
		t.Fatalf("unmatched subagent usage = %+v", unmatched)
	}
	if !foundWorkflowEntry {
		t.Errorf("workflow-subagent entry not added to history")
	}
	// 能通过 agentId 读到 workflow-subagent 的记录
	subRes, err := sessions.ReadSubagent(e, conv.SubagentRequest{ToolUse: "zeta-subagent-wf1", AgentID: "wf1", Sessions: []string{testSession}}, sessions.SubagentChunk)
	if err != nil || subRes.Missing || subRes.Meta.AgentID != "wf1" {
		t.Fatalf("read workflow subagent: %v %+v", err, subRes)
	}
}
