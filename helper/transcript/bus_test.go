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
	if toolStep.Diff == nil {
		t.Fatalf("toolStep.Diff should be populated from native diffs: %+v", toolStep.Diffs)
	}
}

func TestReducerApplyBusFrameCancelledDiffPreserveAndTerminalDelta(t *testing.T) {
	r := New("bus-edge")
	exit7 := 7
	oldText := "old\n"

	apply := func(body bridgeproto.Body, now int64) {
		t.Helper()
		f, err := bridgeproto.NewFrame(bridgeproto.Header{Harness: bridgeproto.HarnessAgy, SessionID: "s-bus"}, body)
		if err != nil {
			t.Fatal(err)
		}
		r.ApplyBusFrame(f, body, now)
	}

	// D4: ToolCancelled 映射为 ToolFailed。
	apply(bridgeproto.ToolCallBody{ToolCallID: "cancel-1", Name: "run_command", Status: bridgeproto.ToolInProgress}, 100)
	apply(bridgeproto.ToolResultBody{ToolCallID: "cancel-1", Name: "run_command", Status: bridgeproto.ToolCancelled}, 110)

	// D12: 仅中间帧携带 Diffs、终态帧未重发 Diffs 时仍应回填 s.Diff。
	apply(bridgeproto.ToolCallBody{ToolCallID: "diff-1", Name: "edit_file", Status: bridgeproto.ToolInProgress}, 120)
	apply(bridgeproto.ToolUpdateBody{
		ToolCallID: "diff-1",
		Name:       "edit_file",
		Status:     bridgeproto.ToolInProgress,
		Diffs:      []bridgeproto.ToolDiff{{Path: "a.go", OldText: &oldText, NewText: "new\n"}},
	}, 130)
	apply(bridgeproto.ToolResultBody{ToolCallID: "diff-1", Name: "edit_file", Status: bridgeproto.ToolCompleted, Text: "ok"}, 140)

	// D38: 多分片 OutputDelta 增量累积，终态无 Terminals 时自动收口 Running=false 并回填 ExitCode。
	apply(bridgeproto.ToolCallBody{ToolCallID: "term-1", Name: "run_command", Status: bridgeproto.ToolInProgress}, 150)
	apply(bridgeproto.ToolUpdateBody{
		ToolCallID: "term-1",
		Name:       "run_command",
		Status:     bridgeproto.ToolInProgress,
		Terminals:  []bridgeproto.ToolTerminalBlock{{TerminalID: "t1", Command: "echo hi", OutputDelta: "chunk1-", Running: true}},
	}, 160)
	apply(bridgeproto.ToolUpdateBody{
		ToolCallID: "term-1",
		Name:       "run_command",
		Status:     bridgeproto.ToolInProgress,
		Terminals:  []bridgeproto.ToolTerminalBlock{{TerminalID: "t1", OutputDelta: "chunk2", Running: true}},
	}, 170)
	apply(bridgeproto.ToolResultBody{
		ToolCallID: "term-1",
		Name:       "run_command",
		Status:     bridgeproto.ToolFailed,
		ExitCode:   &exit7,
	}, 180)

	steps := map[string]*Step{}
	for _, it := range r.Items {
		for _, s := range it.Steps {
			steps[s.ID] = s
		}
	}
	if steps["cancel-1"] == nil || steps["cancel-1"].Status != ToolFailed {
		t.Fatalf("ToolCancelled 应归约为 ToolFailed，实际=%+v", steps["cancel-1"])
	}
	if steps["diff-1"] == nil || steps["diff-1"].Diff == nil || steps["diff-1"].Diff.Path != "a.go" {
		t.Fatalf("终态未重发 Diffs 时应保留既有 Diffs[0] 到 Diff，实际=%+v", steps["diff-1"])
	}
	ts := steps["term-1"]
	if ts == nil || len(ts.Terminals) != 1 {
		t.Fatalf("终端块缺失: %+v", ts)
	}
	tb := ts.Terminals[0]
	if tb.Output != "chunk1-chunk2" || tb.Running || tb.Command != "echo hi" || tb.ExitCode == nil || *tb.ExitCode != 7 {
		t.Fatalf("终端块累积或收口异常: %+v", tb)
	}
}

func TestReducerApplyBusToolResultDedupsBackfilledImages(t *testing.T) {
	r := New("bus-img")
	apply := func(body bridgeproto.Body, now int64) {
		t.Helper()
		f, err := bridgeproto.NewFrame(bridgeproto.Header{Harness: bridgeproto.HarnessAgy, SessionID: "s-img"}, body)
		if err != nil {
			t.Fatal(err)
		}
		r.ApplyBusFrameForSession(f, body, now, "/tmp/session.jsonl")
	}

	apply(bridgeproto.ToolCallBody{ToolCallID: "img-1", Name: "read_file", Status: bridgeproto.ToolInProgress}, 100)
	// 首帧终态：1 张 session 图 + 1 张 inline 图（含重复 ref 验证帧内去重）
	apply(bridgeproto.ToolResultBody{
		ToolCallID: "img-1",
		Name:       "read_file",
		Status:     bridgeproto.ToolCompleted,
		Content: []bridgeproto.ToolContentBlock{
			{Type: "image", Ref: "agy-stepmedia:10/a.png"},
			{Type: "image", Ref: "agy-stepmedia:10/a.png"},
			{Type: "image", MediaType: "image/png", Data: "iVBORw0KGgo="},
		},
	}, 110)
	step := r.Items[0].Steps[0]
	if len(step.Images) != 2 {
		t.Fatalf("首帧去重后应为 2 张图，实际 %+v", step.Images)
	}
	inlineKey := step.Images[1].Key

	// 磁盘回填重发完整结果（新增第 2 张 session 图，仍含旧图）→ 不应重复追加，且复用 inline Key
	apply(bridgeproto.ToolResultBody{
		ToolCallID: "img-1",
		Name:       "read_file",
		Status:     bridgeproto.ToolCompleted,
		Content: []bridgeproto.ToolContentBlock{
			{Type: "image", Ref: "agy-stepmedia:10/a.png"},
			{Type: "image", MediaType: "image/png", Data: "iVBORw0KGgo="},
			{Type: "image", Ref: "agy-stepmedia:10/b.png"},
		},
	}, 120)
	if len(step.Images) != 3 {
		t.Fatalf("回填重发后应恰好 3 张图（无重复），实际 %+v", step.Images)
	}
	if step.Images[0].Ref != "agy-stepmedia:10/a.png" || step.Images[1].Key != inlineKey || step.Images[2].Ref != "agy-stepmedia:10/b.png" {
		t.Fatalf("回填后图片列表或 inline Key 异常：%+v (want inlineKey=%q)", step.Images, inlineKey)
	}

	// 后续纯文本重发不应抹掉既有图片
	apply(bridgeproto.ToolResultBody{
		ToolCallID: "img-1",
		Name:       "read_file",
		Status:     bridgeproto.ToolCompleted,
		Text:       "updated text",
	}, 130)
	if len(step.Images) != 3 || step.Result != "updated text" {
		t.Fatalf("纯文本重发不应清空既有图片：images=%d result=%q", len(step.Images), step.Result)
	}
}
