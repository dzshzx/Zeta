package agybridge

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/dzshzx/Zeta/helper/prompt"
)

func TestAgyQuestionElicitationRoundTrip(t *testing.T) {
	var out, acpOut bytes.Buffer
	b := newTestBridge(&out, &acpOut)

	raw := `{
		"serverName":"Antigravity",
		"message":"The agent has 2 questions.",
		"mode":"form",
		"requestedSchema":{
			"type":"object",
			"properties":{
				"q1":{
					"type":"string",
					"title":"探测路径收口边界？",
					"oneOf":[
						{"const":"1","title":"(Recommended) 下沉共享握手原语：保留独立返回结构"},
						{"const":"2","title":"彻底合并为单一入口"}
					]
				},
				"q1_other":{"type":"string","title":"Other","description":"Optional free-form answer"},
				"q2":{
					"type":"array",
					"title":"需要同步更新哪些端？",
					"items":{"type":"string","oneOf":[
						{"const":"a","title":"Android, 含平板"},
						{"const":"b","title":"Windows"}
					]}
				},
				"q2_other":{"type":"string","title":"Other"}
			}
		}
	}`

	b.onElicitationRequest(json.RawMessage("31"), json.RawMessage(raw))
	snap := b.prompts.Snapshot()
	if len(snap) != 1 {
		t.Fatalf("prompts=%d, want 1", len(snap))
	}
	p := prompt.Parse(snap[0])
	if p == nil || p.Kind != prompt.KindPermission || len(p.Questions) != 2 || !p.NoClarify {
		t.Fatalf("应转换为 2 题且 no_clarify=true 的 ask_question，got %+v", p)
	}
	opt0 := p.Questions[0].Options[0]
	if !opt0.Recommended || opt0.DisplayTitle() != "下沉共享握手原语" || opt0.DisplayDetail() != "保留独立返回结构" {
		t.Fatalf("选项展示分层解析错误：%+v", opt0)
	}
	if p.Questions[0].MultiSelect || !p.Questions[1].MultiSelect {
		t.Fatalf("单/多选解析错误：q0=%v q1=%v", p.Questions[0].MultiSelect, p.Questions[1].MultiSelect)
	}

	resp, err := p.Respond(prompt.Reply{
		Kind: prompt.ReplyAnswer,
		Answers: map[string]string{
			"探测路径收口边界？":  "(Recommended) 下沉共享握手原语：保留独立返回结构",
			"需要同步更新哪些端？": "Android, 含平板, iOS 也顺手改",
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	respBytes, _ := json.Marshal(resp)
	b.handlePromptResponse(p.RequestID, respBytes)

	replies := decodeLines(t, &acpOut)
	if len(replies) != 1 {
		t.Fatalf("got %d ACP replies, want 1", len(replies))
	}
	res := replies[0]["result"].(map[string]any)
	if res["action"] != "accept" {
		t.Fatalf("action = %v, want accept", res["action"])
	}
	content := res["content"].(map[string]any)
	if content["q1"] != "1" {
		t.Fatalf("q1 = %v, want 1", content["q1"])
	}
	q2 := content["q2"].([]any)
	if len(q2) != 1 || q2[0] != "a" {
		t.Fatalf("q2 = %v, want [a]", q2)
	}
	if content["q2_other"] != "iOS 也顺手改" {
		t.Fatalf("q2_other = %v, want iOS 也顺手改", content["q2_other"])
	}
}

func TestAgyQuestionElicitationOtherAndDecline(t *testing.T) {
	var out, acpOut bytes.Buffer
	b := newTestBridge(&out, &acpOut)
	raw := `{
		"serverName":"Antigravity",
		"message":"The agent has 1 question.",
		"mode":"form",
		"requestedSchema":{
			"type":"object",
			"properties":{
				"q1":{"type":"string","title":"怎么处理？","oneOf":[{"const":"1","title":"方案 A"}]},
				"q1_other":{"type":"string","title":"Other"}
			}
		}
	}`
	b.onElicitationRequest(json.RawMessage("32"), json.RawMessage(raw))
	p := prompt.Parse(b.prompts.Snapshot()[0])
	resp, err := p.Respond(prompt.Reply{
		Kind:    prompt.ReplyAnswer,
		Answers: map[string]string{"怎么处理？": "我选自定义方案 C"},
	})
	if err != nil {
		t.Fatal(err)
	}
	respBytes, _ := json.Marshal(resp)
	b.handlePromptResponse(p.RequestID, respBytes)

	replies := decodeLines(t, &acpOut)
	content := replies[0]["result"].(map[string]any)["content"].(map[string]any)
	if _, hasQ1 := content["q1"]; hasQ1 {
		t.Fatalf("填写自定义内容时不应同时填 q1：%v", content)
	}
	if content["q1_other"] != "我选自定义方案 C" {
		t.Fatalf("q1_other = %v", content["q1_other"])
	}

	// 普通 MCP 表单（含非 q1 键）不得误转成 ask_question
	b.onElicitationRequest(json.RawMessage("33"), json.RawMessage(`{
		"serverName":"deploy",
		"message":"发布前确认",
		"mode":"form",
		"requestedSchema":{"type":"object","properties":{"region":{"type":"string","title":"地区","oneOf":[{"const":"cn","title":"中国"}]}}}
	}`))
	p2 := prompt.Parse(b.prompts.Snapshot()[0])
	if p2 == nil || p2.Kind != prompt.KindElicitation {
		t.Fatalf("普通 MCP 表单应保持 KindElicitation，got %+v", p2)
	}
}
