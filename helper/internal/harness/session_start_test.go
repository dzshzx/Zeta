package harness

import (
	"testing"

	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

func TestSessionStartAllSourcesAndReleaseFlag(t *testing.T) {
	const sid = "11111111-2222-4333-8444-555555555555"

	cases := []struct {
		name        string
		input       fsutil.Obj
		wantHarness string
		wantSource  string
		wantRelease bool
	}{
		{"claude_startup", fsutil.Obj{"session_id": sid, "source": "startup"}, sessionproto.HarnessClaude, "startup", false},
		{"claude_resume", fsutil.Obj{"session_id": sid, "source": "resume"}, sessionproto.HarnessClaude, "resume", true},
		{"claude_clear", fsutil.Obj{"session_id": sid, "source": "clear"}, sessionproto.HarnessClaude, "clear", false},
		{"claude_compact", fsutil.Obj{"session_id": sid, "source": "compact"}, sessionproto.HarnessClaude, "compact", false},
		{"codex_startup", fsutil.Obj{"thread_id": sid, "source": "startup"}, sessionproto.HarnessCodex, "startup", false},
		{"codex_resume", fsutil.Obj{"thread_id": sid, "source": "resume"}, sessionproto.HarnessCodex, "resume", true},
		{"codex_clear", fsutil.Obj{"threadId": sid, "source": "clear"}, sessionproto.HarnessCodex, "clear", false},
		{"codex_compact", fsutil.Obj{"thread_id": sid, "source": "compact"}, sessionproto.HarnessCodex, "compact", false},
		{"codex_empty_source", fsutil.Obj{"thread_id": sid}, sessionproto.HarnessCodex, "", true},
		{"agy_startup", fsutil.Obj{"conversationId": sid, "source": "startup"}, sessionproto.HarnessAgy, "startup", false},
		{"agy_resume", fsutil.Obj{"conversationId": sid, "source": "resume"}, sessionproto.HarnessAgy, "resume", true},
		{"agy_clear", fsutil.Obj{"conversation_id": sid, "source": "clear"}, sessionproto.HarnessAgy, "clear", false},
		{"agy_compact", fsutil.Obj{"conversationId": sid, "source": "compact"}, sessionproto.HarnessAgy, "compact", false},
		{"agy_empty_source", fsutil.Obj{"conversationId": sid}, sessionproto.HarnessAgy, "", true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			info, ok := SessionStartTarget(tc.input)
			if !ok {
				t.Fatalf("SessionStartTarget(%v) returned ok=false", tc.input)
			}
			if info.Harness != tc.wantHarness || info.ID != sid || info.Source != tc.wantSource || info.Release != tc.wantRelease {
				t.Fatalf("got %+v, want harness=%s id=%s source=%q release=%v",
					info, tc.wantHarness, sid, tc.wantSource, tc.wantRelease)
			}
		})
	}
}
