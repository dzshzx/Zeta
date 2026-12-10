package agystore

import "testing"

func TestReadTimelineTracksPerTurnForkAnchor(t *testing.T) {
	dir := t.TempDir()
	sid := "11111111-2222-3333-4444-555555555555"
	txPath := TranscriptPath(dir, sid)
	lines := "" +
		`{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","created_at":"2026-12-10T08:00:00Z","content":"<USER_REQUEST>\n第一轮\n</USER_REQUEST>"}` + "\n" +
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-10T08:00:01Z","model":"gemini-4-neon-high","tool_calls":[{"id":"c1","name":"read_file","args":{"Path":"\"a.go\""}}]}` + "\n" +
		`{"step_index":2,"source":"MODEL","type":"GENERIC","status":"DONE","created_at":"2026-12-10T08:00:02Z","content":"file body"}` + "\n" +
		`{"step_index":3,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-10T08:00:03Z","model":"gemini-4-neon-high","content":"第一轮完成"}` + "\n" +
		`{"step_index":4,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","created_at":"2026-12-10T08:01:00Z","content":"<USER_REQUEST>\n第二轮\n</USER_REQUEST>"}` + "\n" +
		`{"step_index":5,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-10T08:01:01Z","model":"gemini-4-neon-high","content":"第二轮完成"}` + "\n"
	writeTestFile(t, txPath, lines)

	tl, err := ReadTimeline(txPath)
	if err != nil {
		t.Fatalf("ReadTimeline: %v", err)
	}
	var anchors []string
	for _, ev := range tl.Events {
		if ev.Type == "user" && ev.UUID != "" {
			anchors = append(anchors, ev.ForkAnchor)
		}
	}
	if len(anchors) != 2 || anchors[0] != "step-3" || anchors[1] != "step-5" {
		t.Fatalf("各轮 ForkAnchor = %v，期望 [step-3 step-5]", anchors)
	}
}
