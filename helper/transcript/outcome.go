package transcript

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"github.com/dzshzx/Zeta/helper/locales"
)

const maxOutcomeRunes = 120

var (
	ansiEscape     = regexp.MustCompile(`\x1b(?:\[[0-?]*[ -/]*[@-~]|\][^\x07\x1b]*(?:\x07|\x1b\\))`)
	exitCodeLine   = regexp.MustCompile(`(?i)^exit code:? ?(-?\d+)$`)
	bgExitCodeLine = regexp.MustCompile(`(?i)^command exited with code (-?\d+)\.?$`)
	errorTag       = regexp.MustCompile(`</?tool_use_error>`)
)

// outcome 从结果里挑一句给标题下面那行小字：命令的结论多半在输出末尾，取最后一行；搜索和别的工具取第一行；失败时是原因。
// 没什么可说的为空：还在跑、结果是核心自己写的（客户端按 ResultCode 出字）、读写文件、看屏幕、网页正文、子代理的报告和整段 JSON。
func (s *Step) outcome() string {
	out, _ := s.outcomeAndExitCode()
	return out
}

// outcomeAndExitCode 单次扫描同时计算步骤摘要与命令非零退出码，避免失败命令重复扫描和两遍正则清洗。
func (s *Step) outcomeAndExitCode() (string, *int) {
	failed := s.Status == ToolFailed
	isShell := s.Act == ActRun || s.PhoneTool == "shell"
	if failed && s.exitCode != nil && *s.exitCode != 0 {
		code := *s.exitCode
		if s.ResultCode != "" || s.Result == "" {
			return "", &code
		}
		if isShell {
			outcome, _, _, _, _, _ := scanLastOutcome(s.Result)
			return outcome, &code
		}
		line := firstOutcomeLine(s.Result)
		if line == "" {
			return "", &code
		}
		return clipOutcome(line), &code
	}
	if failed && isShell && s.exitCode == nil && (s.ResultCode == "stepShellExit" || s.ResultCode == "stepShellNoOutputExit") {
		if n, ok := intArg(s.ResultArgs, "code"); ok && n != 0 && n >= math.MinInt && n <= math.MaxInt {
			code := int(n)
			return "", &code
		}
		return "", nil
	}
	if s.Status == ToolRunning || s.ResultCode != "" || s.Result == "" {
		return "", nil
	}
	if s.PhoneTool == "run_gui_task" {
		if summary, ok := formatRunGUITaskOutcome(s.Result, failed); ok {
			return summary, nil
		}
	}
	if !failed && (s.Subagent || (!isShell && s.Act != ActSearch && s.Act != "")) {
		return "", nil
	}
	if isShell {
		outcome, first, last, lastCode, lastCodeOK, sawFirst := scanLastOutcome(s.Result)
		if !failed {
			return outcome, nil
		}
		if s.exitCode != nil {
			// 已有结构化退出码 0 时不再从文本首尾行反爬退出码
			return outcome, nil
		}
		if !sawFirst {
			first = firstOutcomeLine(s.Result)
		}
		return outcome, exitCodeFromEdges(first, last, lastCode, lastCodeOK)
	}
	line := firstOutcomeLine(s.Result)
	if line == "" || (!failed && strings.ContainsAny(line[:1], "{[<")) {
		return "", nil
	}
	return clipOutcome(line), nil
}

// scanLastOutcome 倒序扫描命令输出，一次取回摘要行、末尾非空行及其退出码解析结果；只说退出码的行没有别的行可用时才作为摘要。
// 若扫描抵达输出开头，同时返回首行有效内容并将 sawFirst 置为 true，避免再做正序扫描。
func scanLastOutcome(out string) (outcome, firstLine, lastLine string, lastCode int, lastCodeOK, sawFirst bool) {
	exit := ""
	for out != "" {
		out = strings.TrimRight(out, "\r\n")
		cut := strings.LastIndexByte(out, '\n') + 1
		line := cleanOutcomeLine(out[cut:])
		out = out[:cut]
		if line == "" {
			continue
		}
		code, ok, isExit := matchExitCodeLine(line)
		if lastLine == "" {
			lastLine = line
			lastCode, lastCodeOK = code, ok
		}
		if isExit {
			exit = line
			continue
		}
		if out == "" {
			return clipOutcome(line), line, lastLine, lastCode, lastCodeOK, true
		}
		return clipOutcome(line), "", lastLine, lastCode, lastCodeOK, false
	}
	return exit, exit, lastLine, lastCode, lastCodeOK, true
}

// cleanOutcomeLine 去掉终端控制码和错误标签；只有符号的行（分隔线、代码围栏）当空行。
func cleanOutcomeLine(line string) string {
	// 进度条用回车反复改写同一行，只看最后写的那份
	line = strings.TrimRight(line, "\r\n")
	line = line[strings.LastIndexByte(line, '\r')+1:]
	line = errorTag.ReplaceAllString(ansiEscape.ReplaceAllString(line, ""), "")
	line = strings.TrimSpace(strings.Map(func(r rune) rune {
		if r == '\t' {
			return ' '
		}
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, line))
	if !strings.ContainsFunc(line, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }) {
		return ""
	}
	return line
}

func clipOutcome(line string) string { return firstLine(line, maxOutcomeRunes) }

// 只检查首尾两个非空有效行，避免把长输出中间的日志误判为命令退出码。
func exitCodeFromEdges(first, last string, lastCode int, lastCodeOK bool) *int {
	if first != "" && first != last {
		if code, ok, _ := matchExitCodeLine(first); ok && code != 0 {
			return &code
		}
	}
	if last != "" && lastCodeOK && lastCode != 0 {
		return &lastCode
	}
	return nil
}

func firstOutcomeLine(out string) string {
	for raw := range strings.Lines(out) {
		if line := cleanOutcomeLine(raw); line != "" {
			return line
		}
	}
	return ""
}

// ParseBgExitCode 解析后台命令退出提示行（如 "Command exited with code 3."），返回退出码及是否匹配。
func ParseBgExitCode(line string) (int, bool) {
	m := bgExitCodeLine.FindStringSubmatch(line)
	if len(m) != 2 {
		return 0, false
	}
	code, err := strconv.Atoi(m[1])
	return code, err == nil
}

func matchExitCodeLine(line string) (code int, ok, matched bool) {
	m := exitCodeLine.FindStringSubmatch(line)
	if len(m) != 2 {
		m = bgExitCodeLine.FindStringSubmatch(line)
	}
	if len(m) != 2 {
		return 0, false, false
	}
	code, err := strconv.Atoi(m[1])
	return code, err == nil, true
}

type runGUITaskSummary struct {
	status       string
	endpoint     string
	failoverFrom string
	standbyID    string
	standbyName  string
	turns        int
	wallMs       int64
	errLine      string
	noteLine     string
	replyLine    string
	obsLine      string
}

func parseRunGUITaskSummary(raw string) (runGUITaskSummary, bool) {
	var info runGUITaskSummary
	section := ""
	for line := range strings.Lines(raw) {
		trimmed := strings.TrimSpace(line)
		if section == "reply" || section == "last_observation" {
			if isGUITaskSectionHeader(trimmed) {
				section = ""
			} else if trimmed != "" {
				if section == "reply" && info.replyLine == "" {
					info.replyLine = cleanOutcomeLine(trimmed)
				} else if section == "last_observation" && info.obsLine == "" {
					info.obsLine = cleanOutcomeLine(trimmed)
				}
				continue
			} else {
				continue
			}
		}
		if section != "" {
			if isGUITaskSectionHeader(trimmed) {
				section = ""
			} else {
				continue
			}
		}
		switch {
		case strings.HasPrefix(trimmed, "status:"):
			info.status = strings.TrimSpace(strings.TrimPrefix(trimmed, "status:"))
		case strings.HasPrefix(trimmed, "endpoint:"):
			info.endpoint = strings.TrimSpace(strings.TrimPrefix(trimmed, "endpoint:"))
		case strings.HasPrefix(trimmed, "failover_from:"):
			info.failoverFrom = strings.TrimSpace(strings.TrimPrefix(trimmed, "failover_from:"))
		case strings.HasPrefix(trimmed, "standby_endpoint_id:"):
			if info.standbyID == "" {
				info.standbyID = strings.TrimSpace(strings.TrimPrefix(trimmed, "standby_endpoint_id:"))
			}
		case strings.HasPrefix(trimmed, "standby_endpoint_name:"):
			if info.standbyName == "" {
				info.standbyName = strings.TrimSpace(strings.TrimPrefix(trimmed, "standby_endpoint_name:"))
			}
		case strings.HasPrefix(trimmed, "turns:"):
			info.turns, _ = strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(trimmed, "turns:")))
		case strings.HasPrefix(trimmed, "wall_ms:"):
			info.wallMs, _ = strconv.ParseInt(strings.TrimSpace(strings.TrimPrefix(trimmed, "wall_ms:")), 10, 64)
		case strings.HasPrefix(trimmed, "error:"):
			info.errLine = cleanOutcomeLine(strings.TrimSpace(strings.TrimPrefix(trimmed, "error:")))
		case strings.HasPrefix(trimmed, "note:"):
			info.noteLine = cleanOutcomeLine(strings.TrimSpace(strings.TrimPrefix(trimmed, "note:")))
		case trimmed == "reply:":
			section = "reply"
		case trimmed == "last_observation:":
			section = "last_observation"
		case isGUITaskSectionHeader(trimmed):
			section = "other"
		}
	}
	if info.status == "" {
		return runGUITaskSummary{}, false
	}
	return info, true
}

// deriveRunGUITaskLook 将 run_gui_task 的终态与备用视觉端点提取到 Look 中，确保精简推送剥离 Result 后两端仍可直接消费。
func (s *Step) deriveRunGUITaskLook() {
	s.GuiNeedsUser = false
	s.GuiStandbyID = ""
	s.GuiStandbyName = ""
	if s.PhoneTool != "run_gui_task" || s.Status == ToolRunning || s.ResultCode != "" || s.Result == "" {
		return
	}
	info, ok := parseRunGUITaskSummary(s.Result)
	if !ok {
		return
	}
	if info.status == "needs_user" {
		s.GuiNeedsUser = true
	}
	if s.Status == ToolFailed && info.standbyID != "" {
		s.GuiStandbyID = info.standbyID
		if info.standbyName != "" {
			s.GuiStandbyName = info.standbyName
		} else {
			s.GuiStandbyName = info.standbyID
		}
	}
}

// formatRunGUITaskOutcome 解析 phonehub.formatGUITaskSummary 的结构化输出，
// 为 run_gui_task 卡片生成干净的本地化折叠摘要，避免裸露 "status: completed"。
func formatRunGUITaskOutcome(raw string, failed bool) (string, bool) {
	info, ok := parseRunGUITaskSummary(raw)
	if !ok {
		return "", false
	}
	status := info.status
	endpoint := info.endpoint
	failoverFrom := info.failoverFrom
	turns := info.turns
	wallMs := info.wallMs
	errLine := info.errLine
	noteLine := info.noteLine
	replyLine := info.replyLine
	obsLine := info.obsLine

	var statusLabel string
	switch status {
	case "completed":
		statusLabel = locales.M("fastGuiOutcomeCompleted").In("")
	case "needs_user":
		statusLabel = locales.M("fastGuiOutcomeNeedsUser").In("")
	case "blocked":
		statusLabel = locales.M("fastGuiOutcomeBlocked").In("")
	case "max_turns":
		statusLabel = locales.M("fastGuiOutcomeMaxTurns").In("")
	case "interrupted_by_user":
		statusLabel = locales.M("fastGuiOutcomeInterruptedByUser").In("")
	case "cancelled":
		statusLabel = locales.M("fastGuiOutcomeCancelled").In("")
	case "error":
		statusLabel = locales.M("fastGuiOutcomeError").In("")
	default:
		if failed {
			statusLabel = locales.M("fastGuiOutcomeError").In("")
		} else {
			statusLabel = status
		}
	}

	meta := []string{statusLabel}
	if failoverFrom != "" {
		meta = append(meta, locales.M("fastGuiOutcomeFailover").In(""))
	}
	if turns > 0 {
		meta = append(meta, locales.M("fastGuiOutcomeTurns", "count", turns).In(""))
	}
	if wallMs > 0 {
		if wallMs >= 1000 {
			meta = append(meta, fmt.Sprintf("%.1fs", float64(wallMs)/1000))
		} else {
			meta = append(meta, strconv.FormatInt(wallMs, 10)+"ms")
		}
	}
	if endpoint != "" {
		meta = append(meta, endpoint)
	}

	tail := ""
	switch {
	case status == "error" || status == "cancelled" || failed:
		tail = errLine
		if tail == "" {
			tail = replyLine
		}
		if tail == "" {
			tail = obsLine
		}
	case status == "interrupted_by_user":
		tail = noteLine
		if tail == "" {
			tail = replyLine
		}
	default:
		tail = replyLine
		if tail == "" {
			tail = obsLine
		}
		if tail == "" {
			tail = errLine
		}
	}

	out := strings.Join(meta, " · ")
	if tail != "" {
		out += " — " + tail
	}
	return clipOutcome(out), true
}

func isGUITaskSectionHeader(line string) bool {
	switch line {
	case "reply:", "last_observation:", "warnings:", "steps:", "guard_triggers:":
		return true
	}
	return strings.HasPrefix(line, "usage:") ||
		strings.HasPrefix(line, "black_frame_turns:") ||
		strings.HasPrefix(line, "anr_dialog_turns:") ||
		strings.HasPrefix(line, "failover_note:") ||
		strings.HasPrefix(line, "standby_endpoint_id:") ||
		strings.HasPrefix(line, "standby_endpoint_name:") ||
		strings.HasPrefix(line, "error:") ||
		strings.HasPrefix(line, "note:")
}
