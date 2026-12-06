package main

import (
	"errors"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/conv"
	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/dzshzx/Zeta/helper/internal/sessions"
)

// 核心读子代理记录在进程里直接跑（readSubagent）：返回元数据与强类型事件；参数不对时出错。
func TestSubagentOutputInProcess(t *testing.T) {
	e := testEnv(t)
	path := subagentLog(t, e, "a1", "toolu_1",
		`{"type":"user","message":{"content":"任务说明"}}`,
		`{"type":"assistant","message":{"id":"m1","content":[{"type":"text","text":"做完了"}]}}`)
	res, err := sessions.ReadSubagent(e, conv.SubagentRequest{ToolUse: "toolu_1", Sessions: []string{testSession}}, sessions.SubagentChunk)
	if err != nil {
		t.Fatal(err)
	}
	if res.Missing || res.Meta.AgentID != "a1" || res.File != fsutil.RealPath(path) {
		t.Fatalf("概要：%+v", res)
	}
	if len(res.Events) != 2 || !res.Events[0].Prompt || res.Events[1].Type != "assistant" {
		t.Fatalf("事件：%+v", res.Events)
	}
	if _, err := sessions.ReadSubagent(e, conv.SubagentRequest{ToolUse: "toolu_1"}, sessions.SubagentChunk); !errors.Is(err, sessions.ErrReadArgs) {
		t.Fatalf("参数不全时应出错：%v", err)
	}
}

// 按会话号找会话记录：几个项目目录里都有时取最新的；不像会话号的、找不到的为空。
func TestSessionFile(t *testing.T) {
	e := testEnv(t)
	older := e.Root + "/-a/" + sessionA + ".jsonl"
	newer := e.Root + "/-b/" + sessionA + ".jsonl"
	writeLines(t, older, `{"type":"user","cwd":"/a","message":{"content":"旧"}}`)
	writeLines(t, newer, `{"type":"user","cwd":"/b","message":{"content":"新"}}`)
	age(t, older, time.Hour)
	if got := e.SessionFile(sessionA); got != newer {
		t.Fatalf("找到的：%q", got)
	}
	if e.SessionFile(sessionB) != "" || e.SessionFile("../x") != "" {
		t.Fatal("没有的、不像会话号的也找到了")
	}
}
