package main

import "testing"

// 导出里工具调用的一行摘要按两种工具的表（harnessdef.Tool 的 SummaryKeys）取参数。
func TestToolDetailFromToolTable(t *testing.T) {
	for _, c := range []struct {
		name string
		in   obj
		want string
	}{
		{"Bash", obj{"command": "ls -la\nwc -l", "description": "list"}, "ls -la …"},
		{"Task", obj{"description": "find bugs", "prompt": "look around"}, "find bugs"},
		{"view_file", obj{"AbsolutePath": "/w/a.go"}, "/w/a.go"},
		{"write_to_file", obj{"TargetFile": "/w/n.txt", "CodeContent": "x"}, "/w/n.txt"},
		{"replace_file_content", obj{"TargetFile": "/w/b.go", "TargetContent": "x"}, "/w/b.go"},
		{"send_message", obj{"Recipient": "worker", "Message": "go"}, "worker"},
		{"mcp__x__y", obj{"a": 1.0}, `{"a": 1}`},
	} {
		if got := toolDetail(c.name, c.in, nil); got != c.want {
			t.Errorf("toolDetail(%s) = %q，想要 %q", c.name, got, c.want)
		}
	}
}
