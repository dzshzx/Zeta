package main

import (
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/helper/internal/sessions"
)

func TestExportIncludesLocalCommandAndBashOutput(t *testing.T) {
	e := testEnv(t)
	file := e.Root + "/-p/66666666-6666-6666-6666-666666666666.jsonl"
	writeLines(t, file,
		`{"type":"user","uuid":"u1","message":{"content":"<command-name>/context</command-name>"}}`,
		`{"type":"system","subtype":"local_command","uuid":"s1","content":"<local-command-stdout>Context usage: 12%</local-command-stdout>"}`,
		`{"type":"user","uuid":"u2","message":{"content":"<bash-input>echo hi</bash-input>"}}`,
		`{"type":"user","uuid":"u3","message":{"content":"<bash-stdout>hi\n</bash-stdout><bash-stderr>warn</bash-stderr><bash-exit-code>2</bash-exit-code>"}}`,
	)
	md, _, err := sessions.ExportSession(file, "zh-CN")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"/context", "Context usage: 12%", "! echo hi", "```\nhi\nwarn\nexit code 2\n```"} {
		if !strings.Contains(md, want) {
			t.Errorf("exported markdown missing %q:\n%s", want, md)
		}
	}
}
