package composer

import (
	"testing"
	"time"

	"github.com/dzshzx/Zeta/client/drafts"
	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/helper/usage"
	"github.com/dzshzx/Zeta/hub/chat"
)

func TestProjectLaunchModeAndQueued(t *testing.T) {
	cantCancel := false
	canCancel := true
	p := Project(ProjectionInput{
		HasConv:       true,
		EmptySession:  true,
		ConvCanSwitch: true,
		State: chat.State{
			Mode: chat.Mode{Process: "plan"},
			Queued: []coreapi.Message{
				{
					UUID:      "q1",
					Text:      "first\n  line",
					Images:    []coreapi.Image{{Original: "/a.png"}},
					Files:     []string{"/a.png", "/b.txt"},
					WaitMode:  string(sessionproto.BusySendAfterStep),
					CanCancel: &cantCancel,
				},
				{
					UUID:      "q2",
					Text:      "second",
					WaitMode:  string(sessionproto.BusySendAfterTurn),
					CanCancel: &canCancel,
				},
			},
		},
	})
	if !p.CanEditLaunch {
		t.Fatalf("expected launch editable: %+v", p)
	}
	if p.EffectiveMode != "plan" {
		t.Fatalf("EffectiveMode = %q, want plan", p.EffectiveMode)
	}
	if len(p.Queued) != 2 || p.Queued[0].Preview != "first line" || p.Queued[0].Extra != 2 ||
		p.Queued[0].WaitMode != string(sessionproto.BusySendAfterStep) || p.Queued[0].CanCancel == nil || *p.Queued[0].CanCancel {
		t.Fatalf("unexpected first queued summary: %+v", p.Queued)
	}
	if p.Queued[1].WaitMode != string(sessionproto.BusySendAfterTurn) || p.Queued[1].CanCancel == nil || !*p.Queued[1].CanCancel {
		t.Fatalf("unexpected second queued summary: %+v", p.Queued)
	}
	if Project(ProjectionInput{HasConv: true, ConvCanSwitch: true}).CanEditLaunch {
		t.Fatal("non-empty session should not edit launch")
	}
}

func TestCanSend(t *testing.T) {
	if !CanSend(true, false, "  hello ", 0, 0) || !CanSend(true, false, "", 1, 0) || !CanSend(true, false, "", 0, 1) {
		t.Fatal("ready with text, image or file should send")
	}
	if CanSend(false, false, "hi", 0, 0) || CanSend(true, true, "hi", 0, 0) || CanSend(true, false, "  ", 0, 0) {
		t.Fatal("not ready, uploading or blank should not send")
	}
}

func TestSlashAndUTF16Rules(t *testing.T) {
	text := "😀 /co"
	if got, ok := utf16ToRunesExact(text, 6); !ok || got != 5 {
		t.Fatalf("utf16ToRunesExact = (%d, %v), want (5, true)", got, ok)
	}
	if got := RunesToUTF16(text, 5); got != 6 {
		t.Fatalf("RunesToUTF16 = %d, want 6", got)
	}
	completed, caret := CompleteUTF16For(text, 6, "compact", "")
	if completed != "😀 /compact " || caret != RunesToUTF16(completed, len([]rune(completed))) {
		t.Fatalf("CompleteUTF16For = (%q, %d)", completed, caret)
	}
	if ResolveSettingsCommandFor("", " /config ", false) != chat.ConfigCommand {
		t.Fatal("expected config command")
	}
	if ResolveSettingsCommandFor("", "/config", true) != "" {
		t.Fatal("editing message should not intercept settings command")
	}
	if ResolveSettingsCommandFor("codex", "/permissions", false) != "" {
		t.Fatal("codex should not intercept /permissions")
	}
	if ResolveSettingsCommandFor("codex", "/mcp", false) != chat.McpCommand {
		t.Fatal("codex should intercept /mcp")
	}
	if ResolveSettingsCommandFor("agy", "/config", false) != chat.ConfigCommand {
		t.Fatal("agy should intercept /config")
	}
	if ResolveSettingsCommandFor("agy", " /mcp ", false) != chat.McpCommand {
		t.Fatal("agy should intercept /mcp")
	}
	if ResolveSettingsCommandFor("agy", "/permissions", false) != chat.PermissionsCommand {
		t.Fatal("agy should intercept /permissions")
	}
	if !ShouldPrepareForSlash(false, true, true, "", chat.State{}) {
		t.Fatal("should prepare on slash start")
	}
	if ShouldPrepareForSlash(true, true, true, "", chat.State{}) {
		t.Fatal("should not prepare repeatedly while already typing")
	}

	emojiText := "😀 /co"
	if _, _, typing := SuggestCommandsUTF16(emojiText, 7, chat.State{}, true); typing {
		t.Fatal("out-of-bounds UTF-16 caret should not match")
	}
	if _, _, typing := SuggestCommandsUTF16(emojiText, -1, chat.State{}, true); typing {
		t.Fatal("negative UTF-16 caret should not match")
	}
	if _, _, typing := SuggestCommandsUTF16("😀/co", 1, chat.State{}, true); typing {
		t.Fatal("caret inside UTF-16 surrogate pair should not match")
	}
	slash, cmds, typing := SuggestCommandsUTF16(emojiText, 6, chat.State{
		Commands: []chat.Command{{Name: "compact", Description: "压缩"}},
	}, true)
	if !typing || slash.Prefix != "co" || len(cmds) != 2 || cmds[0].Name != "compact" {
		t.Fatalf("emoji SuggestCommandsUTF16 = (%+v, %+v, %v)", slash, cmds, typing)
	}
	next, caret := CompleteUTF16For(emojiText, 6, "compact", "agy")
	if next != "😀 /compact " || caret != 12 {
		t.Fatalf("emoji CompleteUTF16For = (%q, %d), want (%q, 12)", next, caret, "😀 /compact ")
	}
	if unchanged, sameCaret := CompleteUTF16For("/x", 3, "compact", "agy"); unchanged != "/x" || sameCaret != 3 {
		t.Fatalf("out-of-bounds CompleteUTF16For should keep text unchanged: (%q, %d)", unchanged, sameCaret)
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
	codexUnset := Project(ProjectionInput{HasConv: true, State: chat.State{Harness: "codex"}})
	if codexUnset.ModeLabel != "默认权限" {
		t.Fatalf("codex unset ModeLabel = %q, want 默认权限", codexUnset.ModeLabel)
	}
	agyUnknown := Project(ProjectionInput{HasConv: true, State: chat.State{Harness: "agy", Mode: chat.Mode{User: "bypassPermissions"}}})
	if agyUnknown.ModeLabel != "bypassPermissions" {
		t.Fatalf("agy unknown ModeLabel = %q, want raw value", agyUnknown.ModeLabel)
	}
}

func TestShowUsageTotals(t *testing.T) {
	if ShowUsageTotals(usage.Usage{}) {
		t.Fatal("empty usage should not show totals")
	}
	if !ShowUsageTotals(usage.Usage{Total: usage.Tokens{Input: 1}}) {
		t.Fatal("non-zero total should show totals")
	}
	if !ShowUsageTotals(usage.Usage{Turns: []usage.Turn{{}}}) {
		t.Fatal("non-empty turns should show totals")
	}
	zeroCost := 0.0
	if !ShowUsageTotals(usage.Usage{TotalCost: &zeroCost}) {
		t.Fatal("non-nil total cost should show totals")
	}
	if !ShowUsageTotals(usage.Usage{Incomplete: true}) {
		t.Fatal("Incomplete=true should show totals")
	}
	if !ShowUsageTotals(usage.Usage{Background: &usage.BackgroundUsage{Tokens: usage.Tokens{Input: 10}}}) {
		t.Fatal("non-nil background usage should show totals")
	}
	ttft := int64(800)
	if !ShowUsageTotals(usage.Usage{AvgTTFTMs: &ttft}) {
		t.Fatal("non-nil AvgTTFTMs should show totals")
	}
	tps := 42.0
	if !ShowUsageTotals(usage.Usage{TokensPerSecond: &tps}) {
		t.Fatal("non-nil TokensPerSecond should show totals")
	}
}

func TestFormatTurnDetail(t *testing.T) {
	if got := FormatTurnDetail("zh-Hans", usage.Turn{}, true, true); got != "" {
		t.Fatalf("zero turn zh-Hans = %q, want empty", got)
	}
	if got := FormatTurnDetail("en", usage.Turn{}, true, true); got != "" {
		t.Fatalf("zero turn en = %q, want empty", got)
	}

	full := usage.Tokens{Input: 27, Output: 1200, CacheRead: 973, CacheWrite: 0}
	withWrite := usage.Tokens{Input: 200, Output: 500, CacheRead: 1600, CacheWrite: 200}
	noCacheThisTurn := usage.Tokens{Input: 100, Output: 50, CacheRead: 0, CacheWrite: 0}

	cases := []struct {
		name           string
		locale         string
		turn           usage.Turn
		showCacheRead  bool
		showCacheWrite bool
		want           string
	}{
		{
			name:           "zh all hidden",
			locale:         "zh-Hans",
			turn:           usage.Turn{Tokens: full},
			showCacheRead:  false,
			showCacheWrite: false,
			want:           "输入 27 · 输出 1.2K",
		},
		{
			name:           "zh cache read only",
			locale:         "zh-Hans",
			turn:           usage.Turn{Tokens: full},
			showCacheRead:  true,
			showCacheWrite: false,
			want:           "输入 27 · 缓存读 973（97.3%） · 输出 1.2K",
		},
		{
			name:           "zh cache write only",
			locale:         "zh-Hans",
			turn:           usage.Turn{Tokens: withWrite},
			showCacheRead:  false,
			showCacheWrite: true,
			want:           "输入 200 · 缓存写 200 · 输出 500",
		},
		{
			name:           "zh cache read and write",
			locale:         "zh-Hans",
			turn:           usage.Turn{Tokens: withWrite},
			showCacheRead:  true,
			showCacheWrite: true,
			want:           "输入 200 · 缓存读 1.6K（80.0%） · 缓存写 200 · 输出 500",
		},
		{
			name:           "zh cache read zero this turn omits parens",
			locale:         "zh-Hans",
			turn:           usage.Turn{Tokens: noCacheThisTurn},
			showCacheRead:  true,
			showCacheWrite: false,
			want:           "输入 100 · 缓存读 0 · 输出 50",
		},
		{
			name:           "zh with ttft and speed",
			locale:         "zh-Hans",
			turn:           usage.Turn{Tokens: noCacheThisTurn, StepTiming: usage.StepTiming{TTFTMs: 1200, TTFTSteps: 1, DecodeMs: 1000, DecodeTokens: 42}},
			showCacheRead:  false,
			showCacheWrite: false,
			want:           "输入 100 · 输出 50 · 首字 1.2 秒 · 42 tok/s",
		},
		{
			name:           "en all hidden",
			locale:         "en",
			turn:           usage.Turn{Tokens: full},
			showCacheRead:  false,
			showCacheWrite: false,
			want:           "In 27 · Out 1.2K",
		},
		{
			name:           "en cache read only",
			locale:         "en",
			turn:           usage.Turn{Tokens: full},
			showCacheRead:  true,
			showCacheWrite: false,
			want:           "In 27 · Cache read 973 (97.3%) · Out 1.2K",
		},
		{
			name:           "en cache write only",
			locale:         "en",
			turn:           usage.Turn{Tokens: withWrite},
			showCacheRead:  false,
			showCacheWrite: true,
			want:           "In 200 · Cache write 200 · Out 500",
		},
		{
			name:           "en cache read and write",
			locale:         "en",
			turn:           usage.Turn{Tokens: withWrite},
			showCacheRead:  true,
			showCacheWrite: true,
			want:           "In 200 · Cache read 1.6K (80.0%) · Cache write 200 · Out 500",
		},
		{
			name:           "en cache read zero this turn omits parens",
			locale:         "en",
			turn:           usage.Turn{Tokens: noCacheThisTurn},
			showCacheRead:  true,
			showCacheWrite: false,
			want:           "In 100 · Cache read 0 · Out 50",
		},
		{
			name:           "en with ttft and slow speed",
			locale:         "en",
			turn:           usage.Turn{Tokens: noCacheThisTurn, StepTiming: usage.StepTiming{TTFTMs: 800, TTFTSteps: 1, DecodeMs: 2000, DecodeTokens: 15}},
			showCacheRead:  false,
			showCacheWrite: false,
			want:           "In 100 · Out 50 · TTFT 0.8 s · 7.5 tok/s",
		},
	}
	for _, tc := range cases {
		if got := FormatTurnDetail(tc.locale, tc.turn, tc.showCacheRead, tc.showCacheWrite); got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestFormatTurnStats(t *testing.T) {
	dur := int64(4000)
	cases := []struct {
		name   string
		locale string
		turn   usage.Turn
		want   string
	}{
		{
			name:   "ttft and speed preferred over duration",
			locale: "zh-Hans",
			turn: usage.Turn{
				DurationMs: &dur,
				StepTiming: usage.StepTiming{TTFTMs: 1200, TTFTSteps: 1, DecodeMs: 4717, DecodeTokens: 200},
			},
			want: "1.2 秒 · 42 tok/s",
		},
		{
			name:   "ttft only",
			locale: "en",
			turn:   usage.Turn{DurationMs: &dur, StepTiming: usage.StepTiming{TTFTMs: 800, TTFTSteps: 1}},
			want:   "0.8 s",
		},
		{
			name:   "speed only",
			locale: "zh-Hans",
			turn:   usage.Turn{DurationMs: &dur, StepTiming: usage.StepTiming{DecodeMs: 2000, DecodeTokens: 100}},
			want:   "50 tok/s",
		},
		{
			name:   "duration fallback",
			locale: "zh-Hans",
			turn:   usage.Turn{DurationMs: &dur},
			want:   "4 秒",
		},
		{
			name:   "empty when no timing or duration",
			locale: "zh-Hans",
			turn:   usage.Turn{},
			want:   "",
		},
	}
	for _, tc := range cases {
		if got := FormatTurnStats(tc.locale, tc.turn); got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
}
