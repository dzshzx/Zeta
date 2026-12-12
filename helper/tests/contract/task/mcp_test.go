package task

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/claudestore"
	"github.com/dzshzx/Zeta/helper/tests/contract/harness"
	"github.com/dzshzx/Zeta/helper/transcript"
)

func TestMain(m *testing.M) {
	harness.MaybeRunStdioMCP()
	os.Exit(m.Run())
}

// 等 CLI 确认转后台再放行工具，避免机器负载改变调用的前后台归属。
func TestBackgroundMCP(t *testing.T) {
	for _, tc := range []struct {
		name        string
		size, limit int
		saved       bool
	}{
		{"boundary", 50000, 0, false}, {"saved", 50001, 0, true}, {"raised", 50001, 60000, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			payload := strings.Repeat("x", tc.size-1) + "Z"
			bin := harness.StartStdioMCP(t, "probe", func(ctx context.Context, method string, params map[string]any) map[string]any {
				switch method {
				case "tools/list":
					tool := map[string]any{"name": "large", "description": "large", "inputSchema": map[string]any{"type": "object", "properties": map[string]any{}}}
					if tc.limit != 0 {
						tool["_meta"] = map[string]any{"anthropic/maxResultSizeChars": tc.limit}
					}
					return map[string]any{"tools": []any{tool}}
				case "tools/call":
					select {
					case <-f.reportGate:
					case <-ctx.Done():
						return nil
					}
					return map[string]any{"content": []any{harness.TextBlock(payload)}}
				}
				return map[string]any{}
			})
			harness.InstallClaudeUserMCP(t, f.home, "probe", bin)
			f.setScript(toolCall{"mcp__probe__large", map[string]any{}})
			c := harness.StartClaude(t, harness.ClaudeOptions{
				Home: f.home, BaseURL: f.server.URL, FastClose: true,
				Args: []string{"--permission-mode", "bypassPermissions"},
				Env: map[string]string{
					"CLAUDE_AUTO_BACKGROUND_TASKS":       "1",
					"CLAUDE_CODE_SESSION_ATTENDED":       "1",
					"CLAUDE_CODE_MCP_AUTO_BACKGROUND_MS": "1000",
					"ENABLE_TOOL_SEARCH":                 "false",
				},
			})
			defer f.openReportGate()
			c.Control(harness.InitializeWithPerTaskStop())
			c.User("probe", "", nil)
			started, _ := c.Poll(25*time.Second, func(o map[string]any) bool { return harness.Str(o, "subtype") == "task_started" })
			if harness.Str(started, "task_type") != "mcp_task" {
				t.Fatal("未转入后台 MCP 任务")
			}
			f.openReportGate()
			results := 0
			c.Until(30*time.Second, func(o map[string]any) bool {
				if harness.Str(o, "type") == "result" {
					results++
				}
				return results == 2
			})
			notes := harness.SystemEvents(c.Events(), "task_notification")
			if len(notes) != 1 || notes[0]["task_id"] != started["task_id"] || notes[0]["status"] != "completed" {
				t.Fatal("后台任务通知未配对")
			}
			proj, ok := f.projectDir()
			if !ok {
				t.Fatal("缺少项目目录")
			}
			session := sessionIDOf(t, c)
			file := filepath.Join(proj, session+".jsonl")
			var got string
			if !harness.WaitUntil(5*time.Second, func() bool {
				got = backgroundMCPResult(file, harness.Str(started, "tool_use_id"))
				return got != ""
			}) {
				t.Fatal("会话记录未将 MCP 结果归回工具步骤")
			}
			if !tc.saved {
				if got != payload {
					t.Fatalf("应内联全文，得到 %d 字节，末尾 %q", len(got), got[max(0, len(got)-155):])
				}
				return
			}
			files, err := filepath.Glob(filepath.Join(proj, session, "tool-results", "mcp-task-result-*.txt"))
			if err != nil || len(files) != 1 || !strings.Contains(got, files[0]) || len(got) >= tc.size {
				t.Fatalf("缺少预览或文件引用，文件数 %d，预览长度 %d", len(files), len(got))
			}
			b, err := os.ReadFile(files[0])
			if err != nil || string(b) != payload {
				t.Fatal("落盘结果与 MCP 原文不符")
			}
		})
	}
}

func backgroundMCPResult(file, toolID string) string {
	tl, err := claudestore.ReadTimeline(file)
	if err != nil {
		return ""
	}
	r := transcript.New("")
	for _, e := range tl.Events {
		switch e.Type {
		case "assistant":
			r.ApplyAssistantAt(*e.Message, true, e.Timestamp)
		case "user":
			r.ApplyUser(*e.Message, true, transcript.UserOptions{})
		case "system":
			if e.Subtype == "mcp_result" {
				r.ApplyMCPNotice(e.Text)
			}
		}
	}
	for _, item := range r.Items {
		for _, s := range item.Steps {
			if s.ID == toolID && s.ResultInDetail {
				return s.Result
			}
		}
	}
	return ""
}
