package transcript

import (
	"encoding/json"
	"strings"
	"testing"
)

func toolUse(r *Reducer, message, id, name string) {
	r.ApplyAssistant(Message{ID: message, Content: Content{Blocks: []Block{
		{Type: "tool_use", ID: id, Name: name, Input: json.RawMessage(`{}`)},
	}}}, false)
}

func toolResult(r *Reducer, id string, result *ToolUseResult) {
	r.ApplyUser(Message{Content: Content{Blocks: []Block{
		{Type: "tool_result", ToolUseID: id, Content: Content{Text: "done"}},
	}}}, false, UserOptions{Result: result})
}

// 发起子代理的工具那一步一开始就标着能点进子代理查看页；技能要等 Claude Code 报了它在子代理里跑才标上。
func TestStepMarksSubagentLaunch(t *testing.T) {
	r := New("p")
	toolUse(r, "m1", "agent1", "Agent")
	toolUse(r, "m2", "skill1", "Skill")
	agent, skill := r.tools["agent1"], r.tools["skill1"]
	if !agent.step.Subagent || skill.step.Subagent {
		t.Fatalf("一开始：Agent=%v（要 true），Skill=%v（要 false）", agent.step.Subagent, skill.step.Subagent)
	}

	rev := skill.item.Rev()
	if !r.MarkSubagent("skill1", "a1") || !skill.step.Subagent || skill.item.Rev() == rev {
		t.Fatalf("报了以后：Subagent=%v，条目版本 %d → %d", skill.step.Subagent, rev, skill.item.Rev())
	}
	if r.MarkSubagent("skill1", "a1") || r.MarkSubagent("nope", "a1") {
		t.Fatal("重复报、报不认识的调用不该算有变化")
	}
	if got := r.SubagentID("skill1"); got != "a1" {
		t.Fatalf("SubagentID = %q，要 a1", got)
	}

	data, err := json.Marshal(skill.step)
	if err != nil || !strings.Contains(string(data), `"subagent":true`) || strings.Contains(string(data), "a1") {
		t.Fatalf("发给客户端的那一步：%s（err=%v），要带 subagent、不带子代理 id", data, err)
	}
}

// 会话记录里读出来的没有 task_started：技能的结果带着子代理 id（Claude Code 记的 toolUseResult.agentId），照它标上。
func TestStepMarksSubagentFromResult(t *testing.T) {
	r := New("p")
	toolUse(r, "m1", "skill1", "Skill")
	toolUse(r, "m2", "skill2", "Skill")
	toolResult(r, "skill1", &ToolUseResult{AgentID: "a1"})
	toolResult(r, "skill2", nil)
	if s := r.tools["skill1"].step; !s.Subagent || r.SubagentID("skill1") != "a1" {
		t.Fatalf("结果带子代理 id 的那一步：Subagent=%v，id=%q", s.Subagent, r.SubagentID("skill1"))
	}
	if s := r.tools["skill2"].step; s.Subagent || r.SubagentID("skill2") != "" {
		t.Fatalf("就在主对话里跑的技能不该标：Subagent=%v", s.Subagent)
	}
}
