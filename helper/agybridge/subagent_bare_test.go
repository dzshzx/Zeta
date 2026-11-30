package agybridge

import (
	"bufio"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/helper/agystore"
)

// agy 1.5.20 的 ACP 在 invoke_subagent 完成时只带参数，不带子代理 UUID 和结果文字（实测输出见提交说明）；
// 子代理 UUID 和「Created the following subagent」回执只在父会话 transcript.jsonl 里。
func TestBareInvokeSubagentStartsAsyncTaskFromTranscript(t *testing.T) {
	const (
		parentID = "7a54b0f5-6c06-4d20-b5ba-d9faabde610f"
		childID  = "e87143fc-f458-4396-8d47-b910b4babc5c"
	)
	tmp := t.TempDir()
	agyDir := agystore.Dir(tmp)
	parentPath := agystore.TranscriptPath(agyDir, parentID)
	childPath := agystore.TranscriptPath(agyDir, childID)
	for _, p := range []string{parentPath, childPath} {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	parentLines := strings.Join([]string{
		`{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","content":"go"}`,
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","tool_calls":[{"name":"invoke_subagent","args":{"Prompt":"\"answer 1+1\"","Role":"\"probe\"","TypeName":"\"research\""}}]}`,
		`{"step_index":2,"source":"MODEL","type":"GENERIC","status":"DONE","content":"Created the following subagent:\n{\"conversationId\":\"` + childID + `\"}"}`,
	}, "\n") + "\n"
	if err := os.WriteFile(parentPath, []byte(parentLines), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(childPath, []byte(`{"step_index":0,"source":"SYSTEM","type":"SYSTEM_MESSAGE","status":"DONE","content":"<SYSTEM_MESSAGE>\n[Message] content=answer 1+1\n</SYSTEM_MESSAGE>"}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	args := `{"Prompt":"answer 1+1","Role":"probe","TypeName":"research"}`
	fakeBin := filepath.Join(tmp, "fake-agy-bare-subagent.sh")
	script := `#!/usr/bin/env bash
set -euo pipefail
while IFS= read -r line; do
  id=$(printf '%s' "$line" | sed -n 's/.*"id":\([0-9]*\).*/\1/p')
  if [[ "$line" == *'"method":"initialize"'* ]]; then
    printf '{"jsonrpc":"2.0","id":%s,"result":{"protocolVersion":1,"agentInfo":{"name":"agy","version":"1.5.20"}}}\n' "$id"
  elif [[ "$line" == *'"method":"session/new"'* ]]; then
    printf '{"jsonrpc":"2.0","id":%s,"result":{"sessionId":"` + parentID + `","configOptions":[]}}\n' "$id"
  elif [[ "$line" == *'"method":"session/prompt"'* ]]; then
    printf '%s\n' '{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"` + parentID + `","update":{"sessionUpdate":"tool_call","toolCallId":"call_1","name":"invoke_subagent","args":` + args + `,"status":"in_progress","kind":"other","title":"Run invoke_subagent","rawInput":` + args + `}}}'
    printf '%s\n' '{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"` + parentID + `","update":{"sessionUpdate":"tool_call_update","toolCallId":"call_1","name":"invoke_subagent","args":` + args + `,"status":"completed","kind":"other","title":"Run invoke_subagent","rawInput":` + args + `}}}'
    printf '{"jsonrpc":"2.0","id":%s,"result":{"stopReason":"end_turn"}}\n' "$id"
  elif [[ "$line" == *'"method":"session/close"'* ]]; then
    printf '{"jsonrpc":"2.0","id":%s,"result":{}}\n' "$id"
    exit 0
  fi
done
`
	if err := os.WriteFile(fakeBin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", tmp)
	t.Setenv("ZETA_AGY_BIN", fakeBin)

	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	done := make(chan int, 1)
	go func() {
		done <- Run([]string{"--cwd", tmp}, inR, outW, io.Discard)
		_ = outW.Close()
	}()
	send := func(v any) {
		b, _ := json.Marshal(v)
		_, _ = inW.Write(append(b, '\n'))
	}
	send(map[string]any{"type": "control_request", "request_id": "init-1", "request": map[string]any{"subtype": "initialize"}})

	var sawStarted, sawTaskListed, sawReceipt, finishedEarly bool
	sc := bufio.NewScanner(outR)
	sc.Buffer(make([]byte, 0, 1<<20), 1<<20)
	for sc.Scan() {
		line := sc.Text()
		switch {
		case strings.Contains(line, `"request_id":"init-1"`):
			send(map[string]any{"type": "user", "uuid": "u-1", "message": map[string]any{"content": "go"}})
		case strings.Contains(line, `"subtype":"task_started"`):
			sawStarted = strings.Contains(line, `"task_id":"`+childID+`"`) && strings.Contains(line, `"tool_use_id":"call_1"`) &&
				strings.Contains(line, `"description":"probe"`)
		case strings.Contains(line, `"subtype":"background_tasks_changed"`):
			sawTaskListed = sawTaskListed || strings.Contains(line, `"task_id":"`+childID+`"`)
		case strings.Contains(line, `"tool_use_id":"call_1"`) && strings.Contains(line, `"tool_result"`):
			sawReceipt = strings.Contains(line, "Created the following subagent") && strings.Contains(line, `"agentId":"`+childID+`"`)
		case strings.Contains(line, `"subtype":"task_notification"`):
			finishedEarly = true
		case strings.Contains(line, `"type":"result"`):
			send(map[string]any{"type": "control_request", "request_id": "end-1", "request": map[string]any{"subtype": "end_session"}})
		}
	}
	<-done

	if !sawStarted || !sawTaskListed || !sawReceipt {
		t.Fatalf("后台子代理没登记出来：started=%v listed=%v receipt=%v", sawStarted, sawTaskListed, sawReceipt)
	}
	if finishedEarly {
		t.Fatal("子代理还在跑（transcript 里没有完成），不该在本轮结束前发 task_notification")
	}
}
