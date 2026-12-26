package fastgui

import (
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"strings"
)

const guardWindowSize = 6

// TurnObservation feeds one executed tool turn into LoopGuard.
type TurnObservation struct {
	Turn         int
	ToolName     string
	Args         map[string]any
	ObsText      string
	ImageBytes   []byte
	HasValidTree bool
	IsError      bool
}

type windowEntry struct {
	sig     string
	tool    string
	imgHash string
}

// LoopGuard detects ANR dialogs, repeated black/blank frames, identical image stalls,
// consecutive repeated actions, A-B-A-B oscillations, and unproductive wait loops.
type LoopGuard struct {
	lastActionSig           string
	sameActionCnt           int
	lastObsHash             string
	lastTreeHash            string
	sameTreeStreak          int
	lastImgHash             string
	sameImgStreak           int
	blackImgStreak          int
	anrTurnStreak           int
	blackAlertArmed         bool
	blackStallTurns         int
	guardStallTurns         int
	turnSawANR              bool
	turnBlackAlertFired     bool
	turnGuardAlertFired     bool
	turnHasNonBlackImg      bool
	turnHasImgProgress      bool
	turnHasValidChangedTree bool
	turnOpenedApp           bool
	window                  []windowEntry
}

// NewLoopGuard constructs a clean LoopGuard for a single Executor.Run session.
func NewLoopGuard() *LoopGuard {
	return &LoopGuard{}
}

// IsANRDialogText reports whether an accessibility/tool text payload shows an Android ANR dialog.
func IsANRDialogText(text string) bool {
	if text == "" {
		return false
	}
	lower := strings.ToLower(text)
	if strings.Contains(lower, "aerr_wait") || strings.Contains(lower, "aerr_close") {
		return true
	}
	if strings.Contains(text, "无响应") && (strings.Contains(text, "等待") || strings.Contains(text, "关闭应用")) {
		return true
	}
	if strings.Contains(lower, "isn't responding") && (strings.Contains(lower, "wait") || strings.Contains(lower, "close app")) {
		return true
	}
	return false
}

func normalizeObserveMode(v any) string {
	s, ok := v.(string)
	if !ok {
		return "auto"
	}
	norm := strings.ToLower(strings.TrimSpace(s))
	switch norm {
	case "":
		return "auto"
	case "vision":
		return "fast_vision"
	default:
		return norm
	}
}

func actionSignature(tool string, args map[string]any) string {
	if len(args) == 0 && tool != "screen" {
		return tool + ":{}"
	}
	// Strip ephemeral/non-semantic parameters so signatures remain comparable.
	cleaned := make(map[string]any, len(args)+1)
	for k, v := range args {
		if k == "image_max_edge" || (k == "observe_mode" && tool != "screen") {
			continue
		}
		cleaned[k] = v
	}
	if tool == "screen" {
		cleaned["observe_mode"] = normalizeObserveMode(cleaned["observe_mode"])
	}
	b, err := json.Marshal(cleaned)
	if err != nil {
		return tool
	}
	return tool + ":" + string(b)
}

func stripTransientUnchangedHints(text string) string {
	const inlineUnchanged = "[画面未变化：可能已滑到底或未点中目标]"
	const lineUnchangedPrefix = "动作做了，但界面看上去没有变化："
	lines := strings.Split(text, "\n")
	kept := make([]string, 0, len(lines))
	for _, line := range lines {
		if strings.HasPrefix(strings.TrimSpace(line), lineUnchangedPrefix) {
			continue
		}
		if strings.Contains(line, inlineUnchanged) {
			line = strings.ReplaceAll(line, inlineUnchanged, "")
		}
		kept = append(kept, strings.TrimRight(line, " \t\r"))
	}
	return strings.TrimSpace(strings.Join(kept, "\n"))
}

func obsTextHash(text string) string {
	sum := sha1.Sum([]byte(stripTransientUnchangedHints(text)))
	return hex.EncodeToString(sum[:8])
}

// ObserveResult carries per-turn Guard findings along with decoded frame/ANR flags.
type ObserveResult struct {
	Alert        *GuardAlert
	IsBlack      bool
	IsANR        bool
	TreeChanged  bool
	ImageChecked bool
	IsRawBlank   bool
}

// Observe updates LoopGuard state with the latest turn outcome and returns any stuck alert.
func (g *LoopGuard) Observe(ev TurnObservation) *GuardAlert {
	return g.ObserveDetail(ev).Alert
}

// ObserveDetail updates LoopGuard state and returns both the optional alert and black/ANR flags
// without requiring callers to decode screenshots twice.
func (g *LoopGuard) ObserveDetail(ev TurnObservation) ObserveResult {
	sig := actionSignature(ev.ToolName, ev.Args)
	obsH := obsTextHash(ev.ObsText)
	obsChanged := g.lastObsHash != "" && obsH != g.lastObsHash

	// App switch clears black-screen streak and history window cleanly, while preserving
	// lastActionSig/sameActionCnt so repeating the exact same open_app still trips GuardRepeatAction.
	switchedApp := !ev.IsError && (ev.ToolName == "open_app" || ev.ToolName == "show_to_user" || runStepsHasOp(ev.ToolName, ev.Args, "open_app"))
	if switchedApp {
		g.blackImgStreak = 0
		g.sameImgStreak = 0
		g.sameTreeStreak = 0
		g.lastImgHash = ""
		clear(g.window)
		g.window = g.window[:0]
		g.lastObsHash = ""
		g.lastTreeHash = ""
		obsChanged = false
		g.turnOpenedApp = true
	}

	// Track control-tree changes independently from non-tree/error observations so alternating
	// fast_vision frames or failed tool calls cannot fabricate TreeChanged=true.
	treeChanged := false
	if !ev.IsError && ev.HasValidTree {
		if !switchedApp {
			if g.lastTreeHash != "" {
				treeChanged = obsH != g.lastTreeHash
			} else if g.lastObsHash != "" {
				treeChanged = true
			}
		}
		if switchedApp || g.lastTreeHash == "" || treeChanged {
			g.sameTreeStreak = 1
		} else {
			g.sameTreeStreak++
		}
		g.lastTreeHash = obsH
	}
	if treeChanged {
		g.turnHasValidChangedTree = true
	}

	var imgHash string
	hasImg := len(ev.ImageBytes) > 0
	isBlack := false
	imageChecked := false
	isRawBlank := false
	isANR := IsANRDialogText(ev.ObsText)
	if isANR {
		g.turnSawANR = true
	}
	if hasImg {
		prevImgHash := g.lastImgHash
		if rawBlack, rawWhite, h, err := inspectImage(ev.ImageBytes); err == nil {
			imageChecked = true
			isRawBlank = rawBlack || rawWhite
			// 纯黑无条件视为异常帧；纯白仅在无有效控件树变化时视为加载/空白异常（防误杀白底极简页）。
			isBlack = rawBlack || (rawWhite && !treeChanged)
			imgHash = h
			if isBlack {
				g.blackImgStreak++
			} else {
				g.blackImgStreak = 0
				g.turnHasNonBlackImg = true
			}
		}
		if imgHash != "" {
			if prevImgHash != "" && imgHash != prevImgHash {
				obsChanged = true
				g.turnHasImgProgress = true
			} else if prevImgHash != "" && imgHash == prevImgHash {
				obsChanged = false
			}
			if imgHash == prevImgHash {
				g.sameImgStreak++
			} else {
				g.lastImgHash = imgHash
				g.sameImgStreak = 1
			}
		}
	} else {
		// Text-only turn:
		// 1) NEVER reset blackImgStreak here (so alternating fast_vision + tree cannot hide black frames!).
		// 2) Reset sameImgStreak when a valid changing tree is observed (prevents stale image-streak false spam!).
		if !ev.IsError && ev.HasValidTree && treeChanged {
			g.sameImgStreak = 0
			g.lastImgHash = ""
		}
	}

	if sig == g.lastActionSig {
		g.sameActionCnt++
	} else {
		g.lastActionSig = sig
		g.sameActionCnt = 1
	}
	if !ev.IsError {
		g.lastObsHash = obsH
	}

	g.window = append(g.window, windowEntry{
		sig:     sig,
		tool:    ev.ToolName,
		imgHash: imgHash,
	})
	if len(g.window) > guardWindowSize {
		n := copy(g.window, g.window[len(g.window)-guardWindowSize:])
		clear(g.window[n:])
		g.window = g.window[:n]
	}

	res := ObserveResult{
		IsBlack:      isBlack,
		IsANR:        isANR,
		TreeChanged:  treeChanged,
		ImageChecked: imageChecked,
		IsRawBlank:   isRawBlank,
	}
	finalize := func(alert *GuardAlert) ObserveResult {
		if alert != nil {
			g.turnGuardAlertFired = true
			res.Alert = alert
		}
		return res
	}

	// Priority 1: Android ANR dialog.
	if isANR {
		return finalize(&GuardAlert{
			Turn:    ev.Turn,
			Kind:    GuardANRDialog,
			Message: "[系统防死循环检测] 检测到应用无响应（ANR）系统弹窗：请立即评估关闭/重开或停止盲试，避免持续卡死。",
		})
	}

	// Priority 2: Repeated black / blank frames (e.g., FLAG_SECURE or render failure).
	if hasImg && isBlack && g.blackImgStreak >= 2 {
		g.turnBlackAlertFired = true
		return finalize(&GuardAlert{
			Turn:    ev.Turn,
			Kind:    GuardBlackScreen,
			Message: "[系统防死循环检测] 连续多次截到全黑/空白画面（可能为防截屏保护或渲染异常）：请切换控件树/搜索路径，若控件树也无有效进展请及时释放并如实汇报。",
		})
	}

	// Priority 3: A -> B -> A -> B oscillation (more specific diagnostic than generic unchanged tree/image).
	if n := len(g.window); n >= 4 {
		a1, b1, a2, b2 := g.window[n-4], g.window[n-3], g.window[n-2], g.window[n-1]
		if a1.sig == a2.sig && b1.sig == b2.sig && a1.sig != b1.sig {
			return finalize(&GuardAlert{
				Turn:    ev.Turn,
				Kind:    GuardOscillation,
				Message: "[系统防死循环检测] 检测到 A→B→A→B 往返震荡：请停下交替操作，重新检查当前页面状态并换路推进。",
			})
		}
	}

	// Priority 4: Identical screenshot repeating on image-bearing turns, or unchanged tree streak in tree-only turns.
	if hasImg && g.sameImgStreak >= 3 {
		return finalize(&GuardAlert{
			Turn:    ev.Turn,
			Kind:    GuardRepeatOrUnchanged,
			Message: "[系统防死循环检测] 连续多步截图主体画面完全未变：请立即更换操作路径、控件或返回上一级，不要继续重复无效点击或等待。",
		})
	}
	if !hasImg && !ev.IsError && ev.HasValidTree && g.sameTreeStreak >= 3 {
		return finalize(&GuardAlert{
			Turn:    ev.Turn,
			Kind:    GuardRepeatOrUnchanged,
			Message: "[系统防死循环检测] 连续多步控件树内容完全未变：请立即更换操作路径、控件或返回上一级，不要继续重复无效操作。",
		})
	}
	if hasImg && imgHash != "" {
		dupInWindow := 0
		for _, w := range g.window {
			if w.imgHash == imgHash {
				dupInWindow++
			}
		}
		if dupInWindow >= 3 {
			return finalize(&GuardAlert{
				Turn:    ev.Turn,
				Kind:    GuardRepeatOrUnchanged,
				Message: "[系统防死循环检测] 最近几步画面反复回到同一截图：请跳出当前路径，改用其他入口或核对是否已到达边界。",
			})
		}
	}

	// Priority 5: Excessive wait loop in sliding window.
	if ev.ToolName == "wait" {
		waits := 0
		for _, w := range g.window {
			if w.tool == "wait" {
				waits++
			}
		}
		if waits >= 3 {
			return finalize(&GuardAlert{
				Turn:    ev.Turn,
				Kind:    GuardWaitLoop,
				Message: "[系统防死循环检测] 最近连续多次 wait 仍无推进：请改用明确交互、返回重试或判定页面异常后收尾。",
			})
		}
	}

	// Priority 6: Consecutive identical action (pagination safe; tap with changing obs relaxed to >= 3).
	isPagination := (ev.ToolName == "scroll" || ev.ToolName == "swipe") && obsChanged
	if !isPagination {
		threshold := 2
		if ev.ToolName == "tap" && obsChanged {
			threshold = 3
		}
		if g.sameActionCnt >= threshold {
			return finalize(&GuardAlert{
				Turn:    ev.Turn,
				Kind:    GuardRepeatAction,
				Message: "[系统防死循环检测] 连续多次执行相同动作（" + ev.ToolName + "）：请核对目标是否有效或换一条路径操作。",
			})
		}
	}

	return res
}

// EndTurn evaluates turn-level hard early-stop conditions, clears per-turn flags,
// and returns a non-empty reason string when the run should stop as StatusBlocked.
func (g *LoopGuard) EndTurn() string {
	if g.turnSawANR {
		g.anrTurnStreak++
	} else {
		g.anrTurnStreak = 0
	}

	if g.turnHasNonBlackImg || g.turnHasValidChangedTree || g.turnOpenedApp {
		g.blackAlertArmed = false
		g.blackStallTurns = 0
	} else if g.turnBlackAlertFired {
		if !g.blackAlertArmed {
			g.blackAlertArmed = true
			g.blackStallTurns = 0
		} else {
			g.blackStallTurns++
		}
	} else if g.blackAlertArmed {
		g.blackStallTurns++
	}

	if g.turnHasImgProgress || g.turnHasValidChangedTree || g.turnOpenedApp {
		g.guardStallTurns = 0
	} else if g.turnGuardAlertFired {
		g.guardStallTurns++
	} else {
		g.guardStallTurns = 0
	}

	g.turnSawANR = false
	g.turnBlackAlertFired = false
	g.turnGuardAlertFired = false
	g.turnHasNonBlackImg = false
	g.turnHasImgProgress = false
	g.turnHasValidChangedTree = false
	g.turnOpenedApp = false

	switch {
	case g.anrTurnStreak >= 3:
		return "连续 3 轮检测到应用无响应（ANR）弹窗，已提前中止"
	case g.blackAlertArmed && g.blackStallTurns >= 2:
		return "持续检测到黑屏/防截屏且连续 2 轮无有效界面进展，已提前中止"
	case g.guardStallTurns >= 4:
		return "连续 4 轮触发防死循环告警且画面与控件树均无有效进展，已提前中止"
	default:
		return ""
	}
}
