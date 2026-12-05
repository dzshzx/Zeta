package main

import (
	"strings"
	"testing"
)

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

func TestExportIncludesLocalCommandAndBashOutput(t *testing.T) {
	e := testEnv(t)
	file := e.root + "/-p/66666666-6666-6666-6666-666666666666.jsonl"
	writeLines(t, file,
		`{"type":"user","uuid":"u1","message":{"content":"<command-name>/context</command-name>"}}`,
		`{"type":"system","subtype":"local_command","uuid":"s1","content":"<local-command-stdout>Context usage: 12%</local-command-stdout>"}`,
		`{"type":"user","uuid":"u2","message":{"content":"<bash-input>echo hi</bash-input>"}}`,
		`{"type":"user","uuid":"u3","message":{"content":"<bash-stdout>hi\n</bash-stdout><bash-stderr>warn</bash-stderr><bash-exit-code>2</bash-exit-code>"}}`,
	)
	md, _, err := exportSession(file, "zh-CN")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"/context", "Context usage: 12%", "! echo hi", "```\nhi\nwarn\nexit code 2\n```"} {
		if !strings.Contains(md, want) {
			t.Errorf("exported markdown missing %q:\n%s", want, md)
		}
	}
}
