package sessions

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/helper/conv"
	"github.com/dzshzx/Zeta/helper/internal/harness"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

func TestReadSubagentDelegatedAcrossHarnesses(t *testing.T) {
	e := harness.NewEnvAt(t.TempDir(), "zeta")
	e.TmpDir = t.TempDir()

	parentID := "019c8e12-dddd-7000-8000-000000000001"
	codexChildID := "019c8e12-dddd-7000-8000-000000000002"
	claudeChildID := "11111111-2222-4333-8444-555555555555"
	agyChildID := "22222222-3333-4444-8555-666666666666"

	codexPath := filepath.Join(e.Home, ".codex", "sessions", "2026", "12", "19", "rollout-2026-12-19T18-00-00-"+codexChildID+".jsonl")
	writeLinesForTest(t, codexPath,
		`{"ordinal":0,"timestamp":"2026-12-19T18:00:00Z","type":"session_meta","payload":{"id":"`+codexChildID+`","cwd":"/repo","cli_version":"0.179.0","history_mode":"paginated"}}`,
		`{"ordinal":1,"timestamp":"2026-12-19T18:00:00Z","type":"turn_context","payload":{"model":"gpt-5.4","effort":"medium"}}`,
		`{"ordinal":2,"timestamp":"2026-12-19T18:00:01Z","type":"event_msg","payload":{"type":"item_completed","item":{"type":"UserMessage","id":"u1","content":[{"type":"text","text":"审查 calc.go 除零"}]}}}`,
		`{"ordinal":3,"timestamp":"2026-12-19T18:00:02Z","type":"event_msg","payload":{"type":"item_completed","item":{"type":"AgentMessage","id":"m1","content":[{"type":"Text","text":"calc.go:5 缺 b==0 判断"}]}}}`,
	)

	claudePath := filepath.Join(e.Home, ".claude", "projects", "-repo", claudeChildID+".jsonl")
	writeLinesForTest(t, claudePath,
		`{"type":"user","message":{"role":"user","content":"核对并发锁序"}}`,
		`{"type":"assistant","effort":"high","message":{"id":"msg_1","model":"claude-sonnet-4-6","role":"assistant","content":[{"type":"text","text":"锁序一致"}]}}`,
	)

	agyPath := filepath.Join(e.Home, ".gemini", "antigravity-cli", "brain", agyChildID, ".system_generated", "logs", "transcript.jsonl")
	writeLinesForTest(t, agyPath,
		`{"type":"USER_INPUT","content":"<USER_REQUEST>\n检查溢出边界\n</USER_REQUEST>"}`,
		`{"type":"PLANNER_RESPONSE","thinking":"核对边界","content":"64 位 MinInt / -1 回绕"}`,
	)

	for _, tc := range []struct {
		name    string
		harness string
		session string
		nodeID  string
		wantTxt string
	}{
		{"codex", sessionproto.HarnessCodex, codexChildID, "delegation:del-codex", "calc.go:5"},
		{"claude", sessionproto.HarnessClaude, claudeChildID, "delegation:del-claude", "锁序一致"},
		{"agy", sessionproto.HarnessAgy, agyChildID, "delegation:del-agy", "MinInt / -1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			res, err := ReadSubagent(e, conv.SubagentRequest{
				ToolUse:          tc.nodeID,
				AgentID:          tc.nodeID,
				DelegatedHarness: tc.harness,
				DelegatedSession: tc.session,
				Sessions:         []string{parentID},
				Cwd:              "/repo",
			}, SubagentChunk)
			if err != nil {
				t.Fatalf("ReadSubagent(%s) error: %v", tc.name, err)
			}
			if res.Missing || res.Meta.AgentID != tc.nodeID || len(res.Events) < 2 {
				t.Fatalf("ReadSubagent(%s) unexpected result: %+v", tc.name, res)
			}
			if !res.Events[0].Prompt {
				t.Fatalf("ReadSubagent(%s) first event should be marked Prompt: %+v", tc.name, res.Events[0])
			}
			foundText := false
			for _, ev := range res.Events {
				for _, b := range ev.Message.Content.Blocks {
					if b.Type == "text" && strings.Contains(b.Text, tc.wantTxt) {
						foundText = true
					}
				}
			}
			if !foundText {
				t.Fatalf("ReadSubagent(%s) did not contain %q in %+v", tc.name, tc.wantTxt, res.Events)
			}
		})
	}

	// 记录文件尚未落盘时返回 Missing=true 且不报错
	missingRes, err := ReadSubagent(e, conv.SubagentRequest{
		ToolUse:          "delegation:del-pending",
		AgentID:          "delegation:del-pending",
		DelegatedHarness: sessionproto.HarnessCodex,
		DelegatedSession: "019c8e12-dddd-7000-8000-000000000099",
		Sessions:         []string{parentID},
	}, SubagentChunk)
	if err != nil || !missingRes.Missing {
		t.Fatalf("未落盘委派会话应返回 Missing=true, got (%+v, %v)", missingRes, err)
	}

	// 非法 DelegatedSession 必须拒绝
	if _, err := ReadSubagent(e, conv.SubagentRequest{
		ToolUse:          "delegation:del-bad",
		DelegatedHarness: sessionproto.HarnessCodex,
		DelegatedSession: "../escape",
		Sessions:         []string{parentID},
	}, SubagentChunk); err != ErrReadArgs {
		t.Fatalf("非法 DelegatedSession 应返回 ErrReadArgs, got %v", err)
	}
}
