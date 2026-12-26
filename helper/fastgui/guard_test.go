package fastgui

import (
	"image/color"
	"testing"
)

func TestLoopGuard_TreeTurnsResetSameImgStreakAndPreserveBlackStreak(t *testing.T) {
	// Reproduce r3 failure mode:
	// 1. Multiple identical black frames (with bright bottom gesture pill) alternate with non-empty tree turns.
	// 2. Tree turns MUST NOT reset blackImgStreak -> 2nd black frame MUST trigger GuardBlackScreen!
	// 3. Subsequent tree turns with changing observations MUST reset sameImgStreak -> NO 33-turn false repeat spam!
	blackImg := makeRectImage(400, 800, color.RGBA{0, 0, 0, 255})
	for y := 775; y < 795; y++ {
		for x := 120; x < 280; x++ {
			blackImg.SetRGBA(x, y, color.RGBA{255, 255, 255, 255})
		}
	}
	blackRaw := encodeTestPNG(t, blackImg)

	g := NewLoopGuard()

	// Turn 1: fast_vision black frame -> streak=1
	a1 := g.Observe(TurnObservation{
		Turn:       1,
		ToolName:   "screen",
		Args:       map[string]any{"observe_mode": "fast_vision"},
		ObsText:    "main image_size=400x800",
		ImageBytes: blackRaw,
	})
	if a1 != nil && a1.Kind == GuardBlackScreen {
		t.Fatalf("unexpected black-screen alert on 1st frame: %+v", a1)
	}

	// Turn 2: tree turn with valid non-empty tree -> must NOT reset blackImgStreak!
	_ = g.Observe(TurnObservation{
		Turn:         2,
		ToolName:     "screen",
		Args:         map[string]any{"observe_mode": "tree"},
		ObsText:      "[0] TextView 强商群\n[1] Button 搜索",
		HasValidTree: true,
	})

	// Turn 3: 2nd fast_vision black frame -> streak reaches 2 -> MUST fire GuardBlackScreen!
	a3 := g.Observe(TurnObservation{
		Turn:       3,
		ToolName:   "screen",
		Args:       map[string]any{"observe_mode": "fast_vision"},
		ObsText:    "main image_size=400x800",
		ImageBytes: blackRaw,
	})
	if a3 == nil || a3.Kind != GuardBlackScreen {
		t.Fatalf("expected GuardBlackScreen on 2nd black frame across tree turn, got %+v", a3)
	}

	// Turn 4: 3rd identical black frame (pushes sameImgStreak to 3)
	_ = g.Observe(TurnObservation{
		Turn:       4,
		ToolName:   "screen",
		Args:       map[string]any{"observe_mode": "fast_vision"},
		ObsText:    "main image_size=400x800",
		ImageBytes: blackRaw,
	})

	// Turns 5..8: text-only tree actions with changing UI trees MUST reset sameImgStreak and NOT spam alerts!
	for turn := 5; turn <= 8; turn++ {
		alert := g.Observe(TurnObservation{
			Turn:         turn,
			ToolName:     "tap",
			Args:         map[string]any{"node": turn},
			ObsText:      "[0] Page " + string(rune('A'+turn)),
			HasValidTree: true,
		})
		if alert != nil {
			t.Fatalf("turn %d: unexpected false-positive guard alert on changing tree turn: %+v", turn, alert)
		}
	}

	// open_app resets blackImgStreak so a new app starts clean.
	_ = g.Observe(TurnObservation{
		Turn:     9,
		ToolName: "open_app",
		Args:     map[string]any{"app": "Settings"},
		ObsText:  "[0] Settings",
	})
	a10 := g.Observe(TurnObservation{
		Turn:       10,
		ToolName:   "screen",
		Args:       map[string]any{"observe_mode": "fast_vision"},
		ObsText:    "main",
		ImageBytes: blackRaw,
	})
	if a10 != nil && a10.Kind == GuardBlackScreen {
		t.Fatalf("expected blackImgStreak reset after open_app, got %+v", a10)
	}
}

func TestLoopGuard_PaginationSafeAndTapToggleRelaxed(t *testing.T) {
	g := NewLoopGuard()

	// 4 consecutive scroll-downs with changing observations must NEVER trigger false loop alert.
	for turn := 1; turn <= 4; turn++ {
		alert := g.Observe(TurnObservation{
			Turn:         turn,
			ToolName:     "scroll",
			Args:         map[string]any{"direction": "down"},
			ObsText:      "page " + string(rune('0'+turn)),
			HasValidTree: true,
		})
		if alert != nil {
			t.Fatalf("turn %d: pagination scroll with changing screen should not alert: %+v", turn, alert)
		}
	}

	// Tapping the same toggle node twice when observation changes (e.g. turn dark mode on, then restore off)
	// must NOT alert on the 2nd tap (threshold relaxed to >= 3 when obs changed).
	a1 := g.Observe(TurnObservation{
		Turn:         5,
		ToolName:     "tap",
		Args:         map[string]any{"node": 7},
		ObsText:      "[7] Switch DarkMode=ON",
		HasValidTree: true,
	})
	a2 := g.Observe(TurnObservation{
		Turn:         6,
		ToolName:     "tap",
		Args:         map[string]any{"node": 7},
		ObsText:      "[7] Switch DarkMode=OFF",
		HasValidTree: true,
	})
	if a1 != nil || a2 != nil {
		t.Fatalf("expected 2nd tap with changing observation not to alert: a1=%+v a2=%+v", a1, a2)
	}
	a3 := g.Observe(TurnObservation{
		Turn:         7,
		ToolName:     "tap",
		Args:         map[string]any{"node": 7},
		ObsText:      "[7] Switch DarkMode=ON",
		HasValidTree: true,
	})
	if a3 == nil || a3.Kind != GuardRepeatAction {
		t.Fatalf("expected 3rd identical tap to trigger GuardRepeatAction, got %+v", a3)
	}
}

func TestLoopGuard_DetectsANRAndOscillationAndWaitLoop(t *testing.T) {
	g := NewLoopGuard()
	anr := g.Observe(TurnObservation{
		Turn:     1,
		ToolName: "screen",
		ObsText:  "[0] TextView App 无响应\n[1] Button 等待 id=android:id/aerr_wait\n[2] Button 关闭应用",
	})
	if anr == nil || anr.Kind != GuardANRDialog {
		t.Fatalf("expected GuardANRDialog, got %+v", anr)
	}

	// Wait loop: 3 waits in sliding window without progress.
	g2 := NewLoopGuard()
	var waitAlert *GuardAlert
	for turn := 1; turn <= 3; turn++ {
		waitAlert = g2.Observe(TurnObservation{
			Turn:     turn,
			ToolName: "wait",
			Args:     map[string]any{"duration_ms": 2000 + turn*100},
			ObsText:  "loading...",
		})
	}
	if waitAlert == nil || waitAlert.Kind != GuardWaitLoop {
		t.Fatalf("expected GuardWaitLoop on 3rd wait, got %+v", waitAlert)
	}

	// Oscillation A -> B -> A -> B.
	g3 := NewLoopGuard()
	var osc *GuardAlert
	for i := 0; i < 4; i++ {
		node := 1
		if i%2 == 1 {
			node = 2
		}
		osc = g3.Observe(TurnObservation{
			Turn:         i + 1,
			ToolName:     "tap",
			Args:         map[string]any{"node": node},
			ObsText:      "obs",
			HasValidTree: true,
		})
	}
	if osc == nil || osc.Kind != GuardOscillation {
		t.Fatalf("expected GuardOscillation on A-B-A-B, got %+v", osc)
	}
}

func TestLoopGuard_FastVisionSwipePaginationWithIdenticalTextDoesNotAlert(t *testing.T) {
	// In fast_vision mode, consecutive identical swipes on a sheet return identical header text
	// ("main image_size=400x800 app=com.example.sheet") while the screenshot image changes each swipe.
	g := NewLoopGuard()
	colors := []color.RGBA{
		{30, 80, 140, 255},
		{180, 90, 40, 255},
		{60, 180, 90, 255},
		{200, 190, 50, 255},
	}
	for i, c := range colors {
		raw := encodeTestPNG(t, makeRectImage(400, 800, c))
		alert := g.Observe(TurnObservation{
			Turn:       i + 1,
			ToolName:   "swipe",
			Args:       map[string]any{"x1": 240, "y1": 700, "x2": 240, "y2": 200},
			ObsText:    "main image_size=400x800 app=com.example.sheet",
			ImageBytes: raw,
		})
		if alert != nil {
			t.Fatalf("swipe %d with changing screenshot must not trigger false loop alert: %+v", i+1, alert)
		}
	}
}

func TestLoopGuard_StripsTransientUnchangedAndSameImgForcesUnchanged(t *testing.T) {
	base := "main image_size=400x800"
	withInline := base + " [画面未变化：可能已滑到底或未点中目标]"
	withLine := "动作做了，但界面看上去没有变化：可能未命中目标、已在列表边界，或目标窗口无响应\n" + base
	if obsTextHash(base) != obsTextHash(withInline) || obsTextHash(base) != obsTextHash(withLine) {
		t.Fatalf("transient unchanged notes must be stripped before hashing")
	}

	raw := encodeTestPNG(t, makeRectImage(400, 800, color.RGBA{40, 80, 120, 255}))
	g := NewLoopGuard()
	_ = g.Observe(TurnObservation{Turn: 1, ToolName: "tap", Args: map[string]any{"x": 1, "y": 2}, ObsText: "t1", ImageBytes: raw})
	a2 := g.Observe(TurnObservation{Turn: 2, ToolName: "tap", Args: map[string]any{"x": 1, "y": 2}, ObsText: "t2-jitter", ImageBytes: raw})
	if a2 == nil || a2.Kind != GuardRepeatAction {
		t.Fatalf("identical image must force obsChanged=false and alert on 2nd tap, got %+v", a2)
	}
}

func TestLoopGuard_ErrorDoesNotResetAndOpenAppClearsWindow(t *testing.T) {
	blackRaw := encodeTestPNG(t, makeRectImage(400, 800, color.RGBA{0, 0, 0, 255}))
	g := NewLoopGuard()
	_ = g.Observe(TurnObservation{Turn: 1, ToolName: "screen", Args: map[string]any{"observe_mode": "fast_vision"}, ObsText: "m", ImageBytes: blackRaw})

	// Failed open_app MUST NOT reset blackImgStreak.
	_ = g.Observe(TurnObservation{Turn: 2, ToolName: "open_app", Args: map[string]any{"app": "X"}, ObsText: "err", IsError: true})
	// Corrupt image bytes MUST NOT reset blackImgStreak.
	_ = g.Observe(TurnObservation{Turn: 3, ToolName: "screen", Args: map[string]any{"observe_mode": "fast_vision"}, ObsText: "m", ImageBytes: []byte("not-an-image")})
	a4 := g.Observe(TurnObservation{Turn: 4, ToolName: "screen", Args: map[string]any{"observe_mode": "fast_vision"}, ObsText: "m", ImageBytes: blackRaw})
	if a4 == nil || a4.Kind != GuardBlackScreen {
		t.Fatalf("expected GuardBlackScreen preserved across error open_app and corrupt image, got %+v", a4)
	}

	// Successful open_app clears sliding window and obs/action state.
	_ = g.Observe(TurnObservation{Turn: 5, ToolName: "open_app", Args: map[string]any{"app": "Y"}, ObsText: "[0] Y"})
	if len(g.window) != 1 || g.sameActionCnt != 1 || g.blackImgStreak != 0 {
		t.Fatalf("expected open_app to clear prior window/state: win=%d cnt=%d black=%d", len(g.window), g.sameActionCnt, g.blackImgStreak)
	}
}

func TestLoopGuard_ScreenObserveModeSignatureNormalized(t *testing.T) {
	if actionSignature("screen", nil) != actionSignature("screen", map[string]any{"observe_mode": "auto"}) {
		t.Fatalf("screen default and auto observe_mode must match")
	}
	if actionSignature("screen", map[string]any{"observe_mode": "vision"}) != actionSignature("screen", map[string]any{"observe_mode": "fast_vision"}) {
		t.Fatalf("screen vision alias must normalize to fast_vision")
	}
	g := NewLoopGuard()
	a1 := g.Observe(TurnObservation{Turn: 1, ToolName: "screen", Args: map[string]any{"observe_mode": "tree"}, ObsText: "[0] ok", HasValidTree: true})
	a2 := g.Observe(TurnObservation{Turn: 2, ToolName: "screen", Args: map[string]any{"observe_mode": "fast_vision"}, ObsText: "img"})
	if a1 != nil || a2 != nil {
		t.Fatalf("switching screen observe_mode tree -> fast_vision must not trigger GuardRepeatAction: %+v %+v", a1, a2)
	}
}

func TestLoopGuard_ErrorTreeTurnDoesNotResetSameImgStreak(t *testing.T) {
	raw := encodeTestPNG(t, makeRectImage(400, 800, color.RGBA{50, 90, 130, 255}))
	g := NewLoopGuard()
	_ = g.Observe(TurnObservation{Turn: 1, ToolName: "screen", Args: map[string]any{"observe_mode": "fast_vision"}, ObsText: "img", ImageBytes: raw})
	_ = g.Observe(TurnObservation{Turn: 2, ToolName: "screen", Args: map[string]any{"observe_mode": "fast_vision"}, ObsText: "img", ImageBytes: raw})
	// Error turn claiming HasValidTree=true must NOT reset sameImgStreak.
	_ = g.Observe(TurnObservation{Turn: 3, ToolName: "screen", Args: map[string]any{"observe_mode": "tree"}, ObsText: "[0] err", HasValidTree: true, IsError: true})
	a4 := g.Observe(TurnObservation{Turn: 4, ToolName: "screen", Args: map[string]any{"observe_mode": "fast_vision"}, ObsText: "img", ImageBytes: raw})
	if a4 == nil || a4.Kind != GuardRepeatOrUnchanged {
		t.Fatalf("expected GuardRepeatOrUnchanged preserved across IsError tree turn, got %+v", a4)
	}
}

func TestLoopGuard_RepeatedIdenticalOpenAppStillTripsGuardRepeatAction(t *testing.T) {
	g := NewLoopGuard()
	args := map[string]any{"app": "com.example.shop"}
	a1 := g.ObserveDetail(TurnObservation{
		ToolName: "open_app",
		Args:     args,
		ObsText:  "已在后台屏幕上打开 Shop",
	})
	if a1.Alert != nil {
		t.Fatalf("first open_app should not alert, got %+v", a1.Alert)
	}
	a2 := g.ObserveDetail(TurnObservation{
		ToolName: "open_app",
		Args:     args,
		ObsText:  "已在后台屏幕上打开 Shop",
	})
	if a2.Alert == nil || a2.Alert.Kind != GuardRepeatAction {
		t.Fatalf("expected GuardRepeatAction on repeated identical open_app, got %+v", a2.Alert)
	}
}

func TestLoopGuard_TreeChangedNotOverwrittenByImageHash(t *testing.T) {
	blackRaw := encodeTestPNG(t, makeRectImage(400, 800, color.RGBA{0, 0, 0, 255}))
	g := NewLoopGuard()

	r1 := g.ObserveDetail(TurnObservation{
		Turn:         1,
		ToolName:     "screen",
		Args:         map[string]any{"observe_mode": "fast_vision"},
		ObsText:      "[0] TextView Page A",
		ImageBytes:   blackRaw,
		HasValidTree: true,
	})
	if r1.TreeChanged {
		t.Fatalf("first observation must have TreeChanged=false")
	}

	// Identical black screenshot (same imgHash!) MUST NOT overwrite TreeChanged when tree text changed.
	r2 := g.ObserveDetail(TurnObservation{
		Turn:         2,
		ToolName:     "tap",
		Args:         map[string]any{"node": 0},
		ObsText:      "[0] TextView Page B",
		ImageBytes:   blackRaw,
		HasValidTree: true,
	})
	if !r2.IsBlack || !r2.TreeChanged {
		t.Fatalf("expected IsBlack=true and TreeChanged=true despite identical image hash, got %+v", r2)
	}

	// Unchanged tree text with changing screenshot must keep TreeChanged=false.
	diffRaw := encodeTestPNG(t, makeRectImage(400, 800, color.RGBA{40, 120, 200, 255}))
	r3 := g.ObserveDetail(TurnObservation{
		Turn:         3,
		ToolName:     "tap",
		Args:         map[string]any{"node": 1},
		ObsText:      "[0] TextView Page B",
		ImageBytes:   diffRaw,
		HasValidTree: true,
	})
	if r3.TreeChanged {
		t.Fatalf("expected TreeChanged=false when text did not change even though image changed, got %+v", r3)
	}
}
