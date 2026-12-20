package main

import (
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/agystore"
	"github.com/dzshzx/Zeta/helper/conv"
	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/dzshzx/Zeta/helper/internal/sessions"
)

func TestSubagentOutputInProcess(t *testing.T) {
	e := testEnv(t)
	seedAgySession(t, e)
	path := agystore.TranscriptPath(e.Agy, agyChildID)
	res, err := sessions.ReadSubagent(e, conv.SubagentRequest{ToolUse: "call-sub-1", Sessions: []string{agyParentID}}, sessions.SubagentChunk)
	if err != nil {
		t.Fatal(err)
	}
	if res.Missing || res.Meta.AgentID != agyChildID || res.File != fsutil.RealPath(path) {
		t.Fatalf("概要：%+v", res)
	}
	if len(res.Events) != 2 || !res.Events[0].Prompt || res.Events[1].Type != "assistant" {
		t.Fatalf("事件：%+v", res.Events)
	}
	if _, err := sessions.ReadSubagent(e, conv.SubagentRequest{ToolUse: "call-sub-1"}, sessions.SubagentChunk); !errors.Is(err, sessions.ErrReadArgs) {
		t.Fatalf("参数不全时应出错：%v", err)
	}
}

func TestSessionFile(t *testing.T) {
	e := testEnv(t)
	older := filepath.Join(e.Home, ".codex", "sessions", "2026", "12", "01", "rollout-2026-12-01T08-00-00-"+sessionA+".jsonl")
	newer := filepath.Join(e.Home, ".codex", "sessions", "2026", "12", "02", "rollout-2026-12-02T08-00-00-"+sessionA+".jsonl")
	writeLines(t, older, `{"timestamp":"2026-12-01T08:00:00Z","type":"session_meta","payload":{"id":"`+sessionA+`","cwd":"/a","source":"cli"}}`, `{"timestamp":"2026-12-01T08:00:01Z","type":"event_msg","payload":{"type":"user_message","message":"旧"}}`)
	writeLines(t, newer, `{"timestamp":"2026-12-02T08:00:00Z","type":"session_meta","payload":{"id":"`+sessionA+`","cwd":"/b","source":"cli"}}`, `{"timestamp":"2026-12-02T08:00:01Z","type":"event_msg","payload":{"type":"user_message","message":"新"}}`)
	age(t, older, time.Hour)
	if got := e.SessionFile(sessionA); got != newer {
		t.Fatalf("找到的：%q", got)
	}
	if e.SessionFile(sessionB) != "" || e.SessionFile("../x") != "" {
		t.Fatal("没有的、不像会话号的也找到了")
	}
}
