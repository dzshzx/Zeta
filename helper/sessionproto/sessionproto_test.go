package sessionproto

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/locales"
)

func TestExportFileName(t *testing.T) {
	at := time.Date(2026, 11, 22, 9, 5, 0, 0, time.UTC)
	for title, want := range map[string]string{
		"  a/b:c*?\"<>|\t d\x01 ":     "Zeta-abc d-20261122-0905.md",
		"":                            "Zeta-对话-20261122-0905.md",
		"/:*":                         "Zeta-对话-20261122-0905.md",
		"多行\n\n标题":                    "Zeta-多行 标题-20261122-0905.md",
		strings.Repeat("长", 50) + "x": "Zeta-" + strings.Repeat("长", ExportTitleMax) + "-20261122-0905.md",
	} {
		if got := ExportFileName(title, at, ""); got != want {
			t.Errorf("%q：%q，要 %q", title, got, want)
		}
	}
}

func TestExportFileNameAtOffset(t *testing.T) {
	at := time.Date(2026, 11, 22, 20, 30, 0, 0, time.UTC)
	for offset, want := range map[int]string{
		480:  "Zeta-t-20261123-0430.md",
		-300: "Zeta-t-20261122-1530.md",
		0:    "Zeta-t-20261122-2030.md",
		330:  "Zeta-t-20261123-0200.md",
	} {
		if got := ExportFileName("t", AtOffset(at, offset), ""); got != want {
			t.Errorf("utc_offset %d：%q，要 %q", offset, got, want)
		}
	}
}

func TestCleanTitle(t *testing.T) {
	for title, want := range map[string]string{
		"  天气\t预报 \n":                   "天气 预报",
		" \t ":                          "",
		strings.Repeat("字", TitleMax+5): strings.Repeat("字", TitleMax),
		"\x1b[31m红色\x1b[0m\t标题":         "红色 标题",
		"\x1b]0;window title\x07正文\x1b]8;;https://a\x1b\\链接": "正文链接",
		"\x1bP1$r\x1b\\正常\u202e反转\u200b零宽":                   "正常反转零宽",
		"家庭 👨‍👩‍👧\u200b测试\x00\x7f":                           "家庭 👨‍👩‍👧测试",
		"\x1b[31m\x1b[0m\u202e":                              "",
		"bad\xffutf8":                                        "badutf8",
	} {
		if got := CleanTitle(title); got != want {
			t.Errorf("%q：%q，要 %q", title, got, want)
		}
	}
	at := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
	if got := ExportFileName("\x1b[31m部署\x1b[0m\u202e报告", at, ""); got != "Zeta-部署报告-20261231-1200.md" {
		t.Errorf("ExportFileName(ANSI+BiDi) = %q", got)
	}
}

func TestCombineExports(t *testing.T) {
	if title, md := CombineExports([]ExportPart{{Title: "一", Markdown: "# 一\n\n正文\n\n"}}, ""); title != "一" || md != "# 一\n\n正文\n\n" {
		t.Fatalf("一个：%q %q", title, md)
	}
	title, md := CombineExports([]ExportPart{{Title: "一", Markdown: "# 一\n \n"}, {Title: "二", Markdown: "# 二"}, {Title: "三", Markdown: "# 三\n"}}, "")
	if title != "3个对话" || md != "# 一\n\n---\n\n# 二\n\n---\n\n# 三\n" {
		t.Fatalf("几个：%q %q", title, md)
	}
	if title, _ := CombineExports([]ExportPart{{Title: "一"}, {Title: "二"}}, "en"); title != "2 conversations" {
		t.Errorf("英文：%q", title)
	}
	at := time.Date(2026, 1, 2, 3, 4, 0, 0, time.UTC)
	if got := ExportFileName(" ", at, "en"); got != "Zeta-Conversation-20260102-0304.md" {
		t.Errorf("英文的空标题：%q", got)
	}
}

func TestIsOrchestratorModel(t *testing.T) {
	if !IsOrchestratorModel("gemini-pro-orchestrator") || !IsOrchestratorModel("gemini-pro-orchestrator-neon") {
		t.Fatal("expected gemini-pro-orchestrator* to match")
	}
	if IsOrchestratorModel("gemini-4-neon") || IsOrchestratorModel("") {
		t.Fatal("non-orchestrator model should not match")
	}
}

func TestSplitEffortVariantAndStripDisplaySuffix(t *testing.T) {
	for _, tc := range []struct {
		id        string
		wantBase  string
		wantLevel string
		wantOK    bool
	}{
		{"gemini-4-neon-high", "gemini-4-neon", "high", true},
		{"gemini-4-neon-xhigh", "gemini-4-neon", "xhigh", true},
		{"x-none", "x", "none", true},
		{"gemini-4-neon-none", "gemini-4-neon", "none", true},
		{"gpt-5.4-ultra", "", "", false},
		{"claude-opus-5-5-max", "claude-opus-5-5", "max", true},
		{"gemini-4-neon", "", "", false},
		{"-ultra", "", "", false},
	} {
		base, lv, ok := SplitEffortVariant(tc.id)
		if ok != tc.wantOK || base != tc.wantBase || lv != tc.wantLevel {
			t.Errorf("SplitEffortVariant(%q) = (%q, %q, %v), want (%q, %q, %v)",
				tc.id, base, lv, ok, tc.wantBase, tc.wantLevel, tc.wantOK)
		}
	}

	for in, want := range map[string]string{
		"Gemini 4 Neon (None)":   "Gemini 4 Neon",
		"Gemini 4 Neon (Low)":    "Gemini 4 Neon",
		"Gemini 4 Neon (Medium)": "Gemini 4 Neon",
		"Gemini 4 Neon (High)":   "Gemini 4 Neon",
		"Gemini 4 Neon (XHigh)":  "Gemini 4 Neon",
		"Gemini 4 Neon (Extra)":  "Gemini 4 Neon",
		"Claude Opus 5.5 (Max)":  "Claude Opus 5.5",
		"GPT-5.4 (Ultra)":        "GPT-5.4 (Ultra)",
		" (Ultra)":               " (Ultra)",
		"Orchestrator (Neon)":    "Orchestrator (Neon)",
	} {
		if got := StripDisplayEffortSuffix(in); got != want {
			t.Errorf("StripDisplayEffortSuffix(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestKnownAndFallbackEffortLevels(t *testing.T) {
	if KnownEffortLevels[0] != "none" || KnownEffortLevels[1] != "low" {
		t.Fatalf("KnownEffortLevels = %v，want none 在 low 前", KnownEffortLevels)
	}
	want := []string{"low", "medium", "high", "xhigh", "max"}
	if !slices.Equal(FallbackEffortLevels, want) {
		t.Fatalf("FallbackEffortLevels = %v, want %v", FallbackEffortLevels, want)
	}
}

func TestEffortLevelsFor(t *testing.T) {
	perModel := HarnessInfo{Caps: HarnessCaps{Effort: EffortPerModel},
		ModelEfforts: []HarnessModelEffort{{Match: "mini", Levels: []string{"high", "low"}}, {Match: "", Levels: []string{"none", "low", "xhigh"}}}}
	bare := HarnessInfo{Caps: HarnessCaps{Effort: EffortPerModel}}
	cases := []struct {
		name  string
		info  HarnessInfo
		model string
		want  []string
	}{
		{"不能设", HarnessInfo{}, "", []string{}},
		{"先对上的限定优先", perModel, "gpt-mini", []string{"low", "high"}},
		{"空 Match 兜底", perModel, "", []string{"low", "xhigh"}},
		{"没有限定", bare, "", FallbackEffortLevels},
	}
	for _, c := range cases {
		if got := c.info.EffortLevelsFor(c.model); got == nil || !slices.Equal(got, c.want) {
			t.Errorf("%s: EffortLevelsFor(%q) = %#v, want %v", c.name, c.model, got, c.want)
		}
	}
}

func TestAgentTreeSharedHelpers(t *testing.T) {
	msgs := []AgentTreeMessage{
		{ID: "b", Timestamp: 20},
		{ID: "a", Timestamp: 20},
		{ID: "c", Timestamp: 10},
	}
	SortAgentTreeMessages(msgs)
	if msgs[0].ID != "c" || msgs[1].ID != "a" || msgs[2].ID != "b" {
		t.Fatalf("SortAgentTreeMessages = %+v", msgs)
	}

	if ClassifyAgentFailure("") != nil {
		t.Fatal("empty failure text should return nil")
	}
	if ClassifyAgentFailure("   \t\n ") != nil {
		t.Fatal("whitespace-only failure text should return nil")
	}
	if f := ClassifyAgentFailure("  network timeout \n"); f == nil || f.Kind != "error" || f.Text != "network timeout" {
		t.Fatalf("ClassifyAgentFailure(trimmed) = %+v", f)
	}
	for _, text := range []string{"429 Too Many Requests", "rate limit", "RESOURCE_EXHAUSTED", "quota exceeded", "API overloaded"} {
		f := ClassifyAgentFailure(text)
		if f == nil || f.Kind != "quota" || f.Text != text {
			t.Fatalf("ClassifyAgentFailure(%q) = %+v, want quota", text, f)
		}
	}
	if f := ClassifyAgentFailure("network timeout"); f == nil || f.Kind != "error" || f.Text != "network timeout" {
		t.Fatalf("ClassifyAgentFailure(error) = %+v", f)
	}

	nodes := []AgentTreeNode{
		{ID: "l1", Depth: 1, Label: "Coord", Status: AgentNodeRunning, Activity: "coord"},
		{ID: "l2", Depth: 2, Label: "Worker", Status: AgentNodeRunning, Activity: "run tests"},
		{ID: "killed", Depth: 2, Label: "Dead", Status: AgentNodeRunning, Killed: true, Activity: "dead"},
	}
	alerts := []AgentTreeAlert{{ID: "a1", Kind: "error", NodeID: "l2"}}
	snap := NewAgentTreeSnapshot("root", nodes, msgs, alerts, 5)
	if snap.TotalNodes != 3 || snap.ActiveCount != 2 || snap.AlertCount != 1 || snap.TotalMessages != 5 {
		t.Fatalf("snap counts = %+v", snap)
	}
	if snap.ActiveLabel != "Worker" || snap.ActiveAction != "run tests" {
		t.Fatalf("snap active = (%q, %q)", snap.ActiveLabel, snap.ActiveAction)
	}

	multiD1 := NewAgentTreeSnapshot("root", []AgentTreeNode{
		{ID: "old", Depth: 1, Label: "Old", Status: AgentNodeRunning, Activity: "old work"},
		{ID: "new", Depth: 1, Label: "New", Status: AgentNodeRunning, Activity: "new work"},
	}, nil, nil, 0)
	if multiD1.ActiveLabel != "New" || multiD1.ActiveAction != "new work" {
		t.Fatalf("同层多运行节点应取最新：got (%q, %q)", multiD1.ActiveLabel, multiD1.ActiveAction)
	}
	deeper := NewAgentTreeSnapshot("root", []AgentTreeNode{
		{ID: "d2-a", Depth: 2, Label: "L2-A", Status: AgentNodeRunning, Activity: "step a"},
		{ID: "d3", Depth: 3, Label: "L3", Status: AgentNodeRunning, Activity: "deep work"},
		{ID: "d2-b", Depth: 2, Label: "L2-B", Status: AgentNodeRunning, Activity: "step b"},
	}, nil, nil, 0)
	if deeper.ActiveLabel != "L3" || deeper.ActiveAction != "deep work" {
		t.Fatalf("更深层运行节点不应被较浅层覆盖：got (%q, %q)", deeper.ActiveLabel, deeper.ActiveAction)
	}
	upgradeEmpty := NewAgentTreeSnapshot("root", []AgentTreeNode{
		{ID: "d2-empty", Depth: 2, Label: "L2-Empty", Status: AgentNodeRunning},
		{ID: "d1-act", Depth: 1, Label: "L1-Act", Status: AgentNodeRunning, Activity: "real work"},
	}, nil, nil, 0)
	if upgradeEmpty.ActiveLabel != "L1-Act" || upgradeEmpty.ActiveAction != "real work" {
		t.Fatalf("非空动作应优先于空动作节点：got (%q, %q)", upgradeEmpty.ActiveLabel, upgradeEmpty.ActiveAction)
	}

	prepMsg := locales.M("subagentPreparingOutput")
	msgSnap := NewAgentTreeSnapshot("root", []AgentTreeNode{
		{ID: "w1", Depth: 1, Label: "Worker", Status: AgentNodeRunning, Activity: prepMsg.String(), ActivityMsg: &prepMsg},
	}, nil, nil, 0)
	if msgSnap.ActiveActionIn("en") != "Preparing output" || msgSnap.ActiveActionIn("zh-Hans") != "整理结果中" {
		t.Fatalf("snap.ActiveActionIn unexpected: en=%q zh=%q", msgSnap.ActiveActionIn("en"), msgSnap.ActiveActionIn("zh-Hans"))
	}
	st := msgSnap.State()
	if st == nil || st.ActiveActionIn("en") != "Preparing output" || len(st.Roots) != 1 || st.Roots[0].ActivityIn("en") != "Preparing output" {
		t.Fatalf("state ActivityMsg propagation unexpected: %+v", st)
	}
	cloned := CloneAgentTreeState(st)
	cloned.ActiveActionMsg.Key = "mutated"
	cloned.Roots[0].ActivityMsg.Key = "mutated"
	if st.ActiveActionMsg.Key != "subagentPreparingOutput" || st.Roots[0].ActivityMsg.Key != "subagentPreparingOutput" {
		t.Fatal("CloneAgentTreeState must deep-clone ActivityMsg and ActiveActionMsg")
	}
	if !st.Roots[0].Same(st.Roots[0]) || st.Roots[0].Same(cloned.Roots[0]) {
		t.Fatal("AgentTreeRootSummary.Same should compare ActivityMsg by value")
	}
}

func TestNormalizeStepStatus(t *testing.T) {
	cases := map[string]string{
		"done":        TodoCompleted,
		"DONE":        TodoCompleted,
		"skipped":     TodoSkipped,
		"failed":      TodoFailed,
		"error":       TodoFailed,
		"cancelled":   TodoCancelled,
		"canceled":    TodoCancelled,
		"completed":   TodoCompleted,
		"in_progress": TodoInProgress,
		"in-progress": TodoInProgress,
		"inProgress":  TodoInProgress,
		" pending ":   TodoPending,
		"":            TodoPending,
		"unknown":     TodoPending,
	}
	for in, want := range cases {
		if got := NormalizeStepStatus(in); got != want {
			t.Errorf("NormalizeStepStatus(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestSwarmMemberBriefFullwidthSpace(t *testing.T) {
	snap := &SwarmSnapshot{
		Messages: []SwarmMessage{
			{Seq: 1, Kind: "brief", Text: "@alpha\u3000请检查登录流程"},
			{Seq: 2, Kind: "brief", Text: "@alpha2 其他人的交办"},
		},
	}
	if got := snap.MemberBrief("alpha"); got != "请检查登录流程" {
		t.Fatalf("MemberBrief(alpha) = %q, want 请检查登录流程", got)
	}
}
