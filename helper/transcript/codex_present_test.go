package transcript

import (
	"strings"
	"testing"
)

func TestPresentCodexTools(t *testing.T) {
	cases := []struct {
		name    string
		input   map[string]any
		wantSub string
	}{
		{"exec", map[string]any{"command": "git status"}, "git status"},
		{"exec_command", map[string]any{"cmd": "go test", "justification": "Run unit tests"}, "Run unit tests"},
		{"apply_patch", map[string]any{"path": "helper/harness.go", "patch": "*** Update File: helper/harness.go"}, "harness.go"},
		{"spawn_agent", map[string]any{"task_name": "audit-codex", "message": "check"}, "audit-codex"},
		{"followup_task", map[string]any{"target": "worker-1", "message": "continue"}, "continue"},
		{"send_message", map[string]any{"target": "peer-2", "message": "hi"}, "hi"},
		{"write_stdin", map[string]any{"session_id": "42", "chars": "y"}, "y"},
		{"sleep", map[string]any{"duration_ms": "3000ms"}, "3000ms"},
		{"_fetch", map[string]any{"url": "https://openai.com"}, "openai.com"},
		{"image_generation", map[string]any{"savedPath": "/tmp/out.png"}, "out.png"},
		{"review_mode", map[string]any{"review": "Check diff"}, "Check diff"},
	}
	for _, tc := range cases {
		p := PresentToolMap(tc.name, tc.input, "en")
		if p.Title == "" {
			t.Errorf("PresentToolMap(%q) returned empty title", tc.name)
		}
		combined := p.Title + " " + p.Detail
		if tc.wantSub != "" && !strings.Contains(combined, tc.wantSub) {
			t.Errorf("PresentToolMap(%q) = {Title:%q, Detail:%q}, want substring %q", tc.name, p.Title, p.Detail, tc.wantSub)
		}
	}
}

func TestPresentCodexTitles(t *testing.T) {
	for _, tc := range []struct {
		name  string
		input map[string]any
		want  string
	}{
		{"exec_command", map[string]any{"command": "sed -n 1,5p src/a.go", "read_path": "/repo/src/a.go"}, "读取 a.go"},
		{"exec_command", map[string]any{"command": "rg -n beta .", "search_query": "beta"}, "搜索 beta"},
		{"exec_command", map[string]any{"command": "cat a", "read_path": "/a", "justification": "看一眼"}, "看一眼"},
		{"exec_command", map[string]any{"command": "cd '/a b' && go test ./..."}, "go test ./..."},
		{"exec_command", map[string]any{"command": "cd /repo; make\nmake install"}, "make"},
		{"exec_command", map[string]any{"command": "cd /repo"}, "cd /repo"},
		{"exec_command", map[string]any{"command": "cd /repo && "}, "cd /repo &&"},
		{"exec_command", map[string]any{"command": "cd $(git rev-parse --show-toplevel) && ls"}, "cd $(git rev-parse --show-toplevel) && ls"},
		{"file_add", map[string]any{"path": "/repo/n.txt", "content": "x"}, "写入 n.txt"},
		{"file_delete", map[string]any{"path": "/repo/old.txt", "content": "x"}, "删除 old.txt"},
		{"file_move", map[string]any{"path": "/repo/b.txt", "from": "/repo/a.txt"}, "重命名 a.txt → b.txt"},
		{"file_move", map[string]any{"path": "/repo/sub/a.txt", "from": "/repo/a.txt"}, "重命名 a.txt → /repo/sub/a.txt"},
		{"review_mode", map[string]any{"review": "current changes"}, "代码审查 · current changes"},
		{"image_generation", map[string]any{"revisedPrompt": "红色圆形", "savedPath": "/x/exec-1.png"}, "生成图片 · 红色圆形"},
		{"image_generation", map[string]any{}, "生成图片"},
	} {
		if got := PresentToolMap(tc.name, tc.input, "zh-Hans").Title; got != tc.want {
			t.Errorf("%s %v 的标题 = %q，应为 %q", tc.name, tc.input, got, tc.want)
		}
	}
}

func TestDeletedAndMovedFileDiff(t *testing.T) {
	d := diffOf("file_delete", map[string]any{"path": "/a", "content": "一\n二\n"}, nil, false)
	if d == nil || len(d.Hunks) != 1 || len(d.Hunks[0].Lines) != 2 || d.Hunks[0].Lines[1] != (DiffLine{Kind: DiffRemoved, Text: "二", Old: 2}) {
		t.Errorf("删除文件的对比 = %+v", d)
	}
	if d := diffOf("file_move", map[string]any{"path": "/b", "from": "/a"}, nil, false); d != nil {
		t.Errorf("只改名没有对比，得到 %+v", d)
	}
}
