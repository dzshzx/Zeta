package transcript

import (
	"encoding/json"
	"testing"

	"github.com/dzshzx/Zeta/helper/bridgeproto"
)

func TestReducerApplyBusFrameRichToolAndStreaming(t *testing.T) {
	r := New("bus")
	line10 := 10
	line25 := 25
	exit0 := 0
	oldA := "a=1\n"
	oldB := "b=2\n"

	apply := func(body bridgeproto.Body, now int64) {
		t.Helper()
		f, err := bridgeproto.NewFrame(bridgeproto.Header{Harness: bridgeproto.HarnessAgy, SessionID: "s-bus"}, body)
		if err != nil {
			t.Fatal(err)
		}
		r.ApplyBusFrame(f, body, now)
	}

	apply(bridgeproto.MessageStartBody{MessageID: "m1", Model: "gemini-pro"}, 1000)
	apply(bridgeproto.ContentDeltaBody{MessageID: "m1", BlockIndex: 0, BlockKind: "thinking", Delta: "checking", Fold: true}, 1010)
	apply(bridgeproto.ContentBlockStopBody{MessageID: "m1", BlockIndex: 0, BlockKind: "thinking", Text: "checking", Fold: true}, 1020)

	apply(bridgeproto.ToolCallBody{
		ToolCallID: "call-1",
		Name:       "multi_edit_file",
		Status:     bridgeproto.ToolPending,
		RawInput:   json.RawMessage(`{"Path":"pkg/a.go"}`),
		Locations:  []bridgeproto.ToolLocation{{Path: "pkg/a.go", Line: &line10}},
	}, 1030)

	apply(bridgeproto.ToolUpdateBody{
		ToolCallID: "call-1",
		Name:       "multi_edit_file",
		Status:     bridgeproto.ToolInProgress,
		Locations: []bridgeproto.ToolLocation{
			{Path: "pkg/a.go", Line: &line10},
			{Path: "pkg/b.go", Line: &line25},
		},
		Terminals: []bridgeproto.ToolTerminalBlock{
			{TerminalID: "term-1", Command: "go test ./...", Output: "RUN TestA\n", Running: true},
		},
		Diffs: []bridgeproto.ToolDiff{
			{Path: "pkg/a.go", OldText: &oldA, NewText: "a=2\n"},
		},
	}, 1040)

	apply(bridgeproto.ToolResultBody{
		ToolCallID: "call-1",
		Name:       "multi_edit_file",
		Status:     bridgeproto.ToolCompleted,
		ExitCode:   &exit0,
		Text:       "PASS",
		Locations: []bridgeproto.ToolLocation{
			{Path: "pkg/a.go", Line: &line10},
			{Path: "pkg/b.go", Line: &line25},
		},
		Terminals: []bridgeproto.ToolTerminalBlock{
			{TerminalID: "term-1", Command: "go test ./...", Output: "RUN TestA\nPASS\n", ExitCode: &exit0},
		},
		Diffs: []bridgeproto.ToolDiff{
			{Path: "pkg/a.go", OldText: &oldA, NewText: "a=2\n"},
			{Path: "pkg/b.go", OldText: &oldB, NewText: "b=3\n"},
		},
	}, 1050)

	if len(r.Items) != 1 || r.Items[0].Kind != KindWork {
		t.Fatalf("expected 1 work item, got %+v", r.Items)
	}
	var toolStep *Step
	for _, s := range r.Items[0].Steps {
		if s.Kind == StepTool && s.ID == "call-1" {
			toolStep = s
		}
	}
	if toolStep == nil {
		t.Fatal("missing tool step call-1")
	}
	if toolStep.Status != ToolSuccess || len(toolStep.Locations) != 2 || len(toolStep.Diffs) != 2 || len(toolStep.Terminals) != 1 {
		t.Fatalf("rich tool fields lost: status=%s locs=%d diffs=%d terms=%d", toolStep.Status, len(toolStep.Locations), len(toolStep.Diffs), len(toolStep.Terminals))
	}
	if toolStep.Terminals[0].ExitCode == nil || *toolStep.Terminals[0].ExitCode != 0 {
		t.Fatalf("terminal exitCode lost: %+v", toolStep.Terminals[0])
	}
}
