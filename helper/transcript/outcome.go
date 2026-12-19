package transcript

import (
	"math"
	"regexp"
	"strconv"
	"strings"
	"unicode"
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
