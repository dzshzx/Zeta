package chat

import (
	"context"
	"testing"

	"github.com/dzshzx/Zeta/hub/chat/items"
)

func TestFindReadImageMainAndSubagent(t *testing.T) {
	_, client, conv, _ := opened(t)
	ctx := context.Background()

	client.Handle(line(`{"type":"conv.items","conv":"w1","full":true,"items":[
		{"kind":"work","id":"w1","steps":[
			{"kind":"tool","id":"t1","name":"Read","status":"success","images":[{"kind":"session","file":"s.jsonl","ref":"1.0","read_from":"/tmp/shot.png"}]},
			{"kind":"tool","id":"t2","name":"Read","status":"success","images":[{"kind":"session","file":"s.jsonl","ref":"2.0","read_from":"/tmp/shot.png"}]},
			{"kind":"tool","id":"t3","name":"Read","status":"success","images":[{"kind":"inline","key":"k-home","data":"AAAA","read_from":"/home/u/pic.png"}]}
		]}
	]}`))

	got, ok := conv.FindReadImage("/tmp/shot.png", "", "/home/u")
	if !ok || got.Kind != items.Session || got.Ref != "2.0" {
		t.Fatalf("应返回最近一次读取结果：got=%+v ok=%v", got, ok)
	}
	got, ok = conv.FindReadImage("~/pic.png", "", "/home/u")
	if !ok || got.Kind != items.Inline || got.Key != "k-home" {
		t.Fatalf("~/ 路径应按 home 展开匹配：got=%+v ok=%v", got, ok)
	}
	if _, ok := conv.FindReadImage("/tmp/never.png", "", "/home/u"); ok {
		t.Fatal("未读取过的路径不应命中")
	}

	// 子代理通道：只查指定子代理的条目
	if err := conv.Watch(ctx, SubagentTarget("tu-1"), true); err != nil {
		t.Fatal(err)
	}
	client.Handle(line(`{"type":"conv.subagent","conv":"w1","tool_use_id":"tu-1","full":true,"loaded":true,"items":[
		{"kind":"work","id":"sw1","steps":[
			{"kind":"tool","id":"st1","name":"Read","status":"success","images":[{"kind":"session","file":"sub.jsonl","ref":"9.0","read_from":"/tmp/sub.png"}]}
		]}
	]}`))
	got, ok = conv.FindReadImage("/tmp/sub.png", "tu-1", "/home/u")
	if !ok || got.File != "sub.jsonl" || got.Ref != "9.0" {
		t.Fatalf("子代理 ReadFrom 回退不对：got=%+v ok=%v", got, ok)
	}
	if _, ok := conv.FindReadImage("/tmp/shot.png", "tu-1", "/home/u"); ok {
		t.Fatal("子代理查找不应串用主列表")
	}
}
