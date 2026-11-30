package main

import (
	"errors"
	"testing"
	"time"
)

// 核心读子代理记录在进程里直接跑（subagentOutput）：第一行概要，之后一行一个事件；参数不对时出错。
func TestSubagentOutputInProcess(t *testing.T) {
	e := testEnv(t)
	path := subagentLog(t, e, "a1", "toolu_1",
		`{"type":"user","message":{"content":"任务说明"}}`,
		`{"type":"assistant","message":{"id":"m1","content":[{"type":"text","text":"做完了"}]}}`)
	out, err := subagentOutput(e, []string{"0", "0", "toolu_1", "-", testSession})
	if err != nil {
		t.Fatal(err)
	}
	lines := outputLines(t, out)
	if head := lines[0]; head["type"] != "zeta_subagent" || head["agent_id"] != "a1" || head["file"] != realPath(path) {
		t.Fatalf("概要：%v", head)
	}
	if len(lines) != 3 || lines[1]["prompt"] != true || lines[2]["type"] != "assistant" {
		t.Fatalf("事件：%v", lines[1:])
	}
	if _, err := subagentOutput(e, []string{"0", "0", "toolu_1"}); !errors.Is(err, errReadArgs) {
		t.Fatalf("参数不全时应出错：%v", err)
	}
}

// 按会话号找会话记录：几个项目目录里都有时取最新的；不像会话号的、找不到的为空。
func TestSessionFile(t *testing.T) {
	e := testEnv(t)
	older := e.root + "/-a/" + sessionA + ".jsonl"
	newer := e.root + "/-b/" + sessionA + ".jsonl"
	writeLines(t, older, `{"type":"user","cwd":"/a","message":{"content":"旧"}}`)
	writeLines(t, newer, `{"type":"user","cwd":"/b","message":{"content":"新"}}`)
	age(t, older, time.Hour)
	if got := sessionFile(e, sessionA); got != newer {
		t.Fatalf("找到的：%q", got)
	}
	if sessionFile(e, sessionB) != "" || sessionFile(e, "../x") != "" {
		t.Fatal("没有的、不像会话号的也找到了")
	}
}
