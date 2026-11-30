package composer

import (
	"testing"
	"time"

	"github.com/dzshzx/Zeta/client/drafts"
	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/usage"
	"github.com/dzshzx/Zeta/hub/chat"
)

func TestProjectActionAvailability(t *testing.T) {
	p := Project(ProjectionInput{
		HasConv:       true,
		Connected:     true,
		Text:          "  hello ",
		EmptySession:  true,
		ConvCanSwitch: true,
		State: chat.State{
			Busy: false,
			Mode: chat.Mode{Process: "plan"},
			Queued: []coreapi.Message{
				{UUID: "q1", Text: "first\n  line", Images: []coreapi.Image{{Original: "/a.png"}}, Files: []string{"/a.png", "/b.txt"}},
			},
		},
	})
	if !p.Ready || !p.CanSend || p.CanStop || !p.CanCompact || !p.CanSteer || !p.CanCancelQueued {
		t.Fatalf("unexpected projection flags: %+v", p)
	}
	if !p.CanSwitchHarness || !p.CanEditLaunch {
		t.Fatalf("expected harness/launch editable: %+v", p)
	}
	if p.EffectiveMode != "plan" {
		t.Fatalf("EffectiveMode = %q, want plan", p.EffectiveMode)
	}
	if len(p.Queued) != 1 || p.Queued[0].Preview != "first line" || p.Queued[0].Extra != 2 {
		t.Fatalf("unexpected queued summary: %+v", p.Queued)
	}

	// 上传中或工作目录不可用时禁止发送；忙时可停止、不可压缩
	busy := Project(ProjectionInput{
		HasConv:    true,
		Connected:  true,
		CwdProblem: "",
		Uploading:  true,
		Text:       "hi",
		State:      chat.State{Busy: true, Steering: true, Queued: []coreapi.Message{{UUID: "q1", Text: "x"}}},
	})
	if busy.CanSend {
		t.Fatal("uploading should block CanSend")
	}
	if !busy.CanStop || busy.CanCompact || busy.CanSteer || !busy.CanCancelQueued {
		t.Fatalf("unexpected busy projection: %+v", busy)
	}
}

func TestSlashAndUTF16Rules(t *testing.T) {
	text := "😀 /co"
	// 😀 占 2 个 UTF-16 code units，加上空格和 "/co" 共 6
	if got := UTF16ToRunes(text, 6); got != 5 {
		t.Fatalf("UTF16ToRunes = %d, want 5", got)
	}
	if got := RunesToUTF16(text, 5); got != 6 {
		t.Fatalf("RunesToUTF16 = %d, want 6", got)
	}
	completed, caret := CompleteUTF16(text, 6, "compact")
	if completed != "😀 /compact " || caret != RunesToUTF16(completed, len([]rune(completed))) {
		t.Fatalf("CompleteUTF16 = (%q, %d)", completed, caret)
	}
	if ResolveSettingsCommand(" /config ", false) != chat.ConfigCommand {
		t.Fatal("expected config command")
	}
	if ResolveSettingsCommand("/config", true) != "" {
		t.Fatal("editing message should not intercept settings command")
	}
	if !ShouldPrepareForSlash(false, true, true, "", chat.State{}) {
		t.Fatal("should prepare on slash start")
	}
	if ShouldPrepareForSlash(true, true, true, "", chat.State{}) {
		t.Fatal("should not prepare repeatedly while already typing")
	}
}

func TestDraftAndUsageHelpers(t *testing.T) {
	if got := DraftKey("s1", "s2", 3); got != "s1" {
		t.Fatalf("DraftKey = %q", got)
	}
	if got := DraftKey("", "", 0); got != drafts.NewKey {
		t.Fatalf("DraftKey = %q, want %q", got, drafts.NewKey)
	}
	if got := DraftKey("", "", 2); got != "" {
		t.Fatalf("DraftKey = %q, want empty", got)
	}
	if got := MergePutBackText("old", "new"); got != "old\nnew" {
		t.Fatalf("MergePutBackText = %q", got)
	}
	if got := MergePutBackText("old", "   "); got != "old" {
		t.Fatalf("MergePutBackText with blank current = %q", got)
	}
	records := map[string]drafts.Draft{
		"s1": BuildDraftRecord("s1", "hello", time.UnixMilli(100), nil, []drafts.File{{Entry: "/tmp/a.txt"}}),
		"s2": BuildDraftRecord("s2", "active", time.UnixMilli(100), nil, nil),
	}
	if _, ok := RowDraftPreview(records, "s2", "s2"); ok {
		t.Fatal("active draft should not show in row preview")
	}
	if preview, ok := RowDraftPreview(records, "s2", "s1"); !ok || preview == "" {
		t.Fatalf("RowDraftPreview = (%q, %v)", preview, ok)
	}

	costVal := 1.25
	if got := FormatCost(&costVal, true); got != "≈$1.25" {
		t.Fatalf("FormatCost = %q", got)
	}
	if got := FormatCost(nil, false); got != "—" {
		t.Fatalf("FormatCost nil = %q", got)
	}
	ctxTokens, ctxWindow := int64(12000), int64(200000)
	frac := float32(0.06)
	summary := FormatContextSummary(usage.Usage{ContextTokens: &ctxTokens, ContextWindow: &ctxWindow, Fraction: &frac})
	if summary == "" {
		t.Fatal("FormatContextSummary should not be empty")
	}
}

func TestProjectModeLabelByHarness(t *testing.T) {
	claudeUnset := Project(ProjectionInput{HasConv: true, State: chat.State{Harness: "claude"}})
	if claudeUnset.ModeLabel != "默认权限" {
		t.Fatalf("claude unset ModeLabel = %q, want 默认权限", claudeUnset.ModeLabel)
	}
	agyUnset := Project(ProjectionInput{HasConv: true, State: chat.State{Harness: "agy"}})
	if agyUnset.ModeLabel != "默认模式" {
		t.Fatalf("agy unset ModeLabel = %q, want 默认模式", agyUnset.ModeLabel)
	}
	agyFallback := Project(ProjectionInput{HasConv: true, Harness: "agy"})
	if agyFallback.ModeLabel != "默认模式" || len(agyFallback.Modes) != 4 {
		t.Fatalf("agy fallback ModeLabel = %q, modes = %d", agyFallback.ModeLabel, len(agyFallback.Modes))
	}
	agyPlan := Project(ProjectionInput{HasConv: true, State: chat.State{Harness: "agy", Mode: chat.Mode{User: "plan"}}})
	if agyPlan.ModeLabel != "计划模式" {
		t.Fatalf("agy plan ModeLabel = %q, want 计划模式", agyPlan.ModeLabel)
	}
	claudeBypass := Project(ProjectionInput{HasConv: true, State: chat.State{Harness: "claude", Mode: chat.Mode{User: "bypassPermissions"}}})
	if claudeBypass.ModeLabel != "完全放行" {
		t.Fatalf("claude bypass ModeLabel = %q, want 完全放行", claudeBypass.ModeLabel)
	}
	agyUnknown := Project(ProjectionInput{HasConv: true, State: chat.State{Harness: "agy", Mode: chat.Mode{User: "bypassPermissions"}}})
	if agyUnknown.ModeLabel != "bypassPermissions" {
		t.Fatalf("agy unknown ModeLabel = %q, want raw value", agyUnknown.ModeLabel)
	}
}
