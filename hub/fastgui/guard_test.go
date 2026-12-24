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
