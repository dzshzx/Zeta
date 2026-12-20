package main

import (
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/helper/agystore"
	"github.com/dzshzx/Zeta/helper/internal/sessions"
)

func TestExportCombinedShellCommandInAgyTranscript(t *testing.T) {
	e := testEnv(t)
	file := agystore.TranscriptPath(e.Agy, "11111111-1111-4111-8111-111111111111")
	writeLines(t, file,
		`{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","created_at":"2026-12-07T10:00:00Z","content":"<USER_REQUEST>\n<bash-input>echo hi</bash-input>\n<bash-stdout>hi\n</bash-stdout><bash-stderr>warn</bash-stderr><bash-exit-code>2</bash-exit-code>\n</USER_REQUEST>"}`,
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-07T10:00:02Z","model":"gemini-4-neon","content":"看到了"}`,
		`{"step_index":2,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","created_at":"2026-12-07T10:00:03Z","content":"<USER_REQUEST>\n<bash-stdout></bash-stdout><bash-stderr></bash-stderr>\n</USER_REQUEST>"}`,
		`{"step_index":3,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","created_at":"2026-12-07T10:00:04Z","content":"<USER_REQUEST>\n<bash-input>pwd</bash-input>\n顺便看看这里\n</USER_REQUEST>"}`,
	)
	md, title, err := sessions.ExportSession(file, "zh-CN")
	if err != nil {
		t.Fatal(err)
	}
	if title != "! echo hi" {
		t.Errorf("title = %q, want %q", title, "! echo hi")
	}
	for _, want := range []string{"! echo hi", "```\nhi\nwarn\nexit code 2\n```", "看到了", "! pwd", "顺便看看这里"} {
		if !strings.Contains(md, want) {
			t.Errorf("exported markdown missing %q:\n%s", want, md)
		}
	}
	if strings.Contains(md, "<bash-stdout>") {
		t.Errorf("exported markdown leaked raw <bash-stdout> tag:\n%s", md)
	}
}
