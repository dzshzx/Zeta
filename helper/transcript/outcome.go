package transcript

import (
	"encoding/json"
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
	if s.Status == ToolRunning || s.ResultCode != "" || s.Result == "" {
		return ""
	}
	failed := s.Status == ToolFailed
	if !failed && (s.Subagent || s.Act != ActRun && s.Act != ActSearch && s.Act != "") {
		return ""
	}
	if s.Act == ActRun {
		return lastOutcomeLine(s.Result)
	}
	for line := range strings.Lines(s.Result) {
		line = cleanOutcomeLine(line)
		if line == "" {
			continue
		}
		if !failed && strings.ContainsAny(line[:1], "{[<") {
			return ""
		}
		return clipOutcome(line)
	}
	return ""
}

// lastOutcomeLine 取命令输出的最后一行；只说退出码的行没有别的行可用时才取。
func lastOutcomeLine(out string) string {
	exit := ""
	for out != "" {
		out = strings.TrimRight(out, "\r\n")
		cut := strings.LastIndexByte(out, '\n') + 1
		line := cleanOutcomeLine(out[cut:])
		out = out[:cut]
		switch {
		case line == "":
		case exitCodeLine.MatchString(line):
			exit = line
		default:
			return clipOutcome(line)
		}
	}
	return exit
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

// exitCode 仅在命令步骤失败且能解析出非零退出码时返回指针，其余情况返回 nil。
func (s *Step) exitCode() *int {
	if s.Status != ToolFailed || s.Act != ActRun {
		return nil
	}
	if s.ResultCode == "stepShellExit" || s.ResultCode == "stepShellNoOutputExit" {
		if code, ok := parseResultArgInt(s.ResultArgs, "code"); ok && code != 0 {
			return &code
		}
		return nil
	}
	if s.ResultCode != "" || s.Result == "" {
		return nil
	}
	// 只检查首尾两个非空有效行，避免把长输出中间的日志误判为命令退出码。
	for _, line := range []string{firstOutcomeLine(s.Result), lastNonEmptyOutcomeLine(s.Result)} {
		if line == "" {
			continue
		}
		if code, ok := parseExitCodeLine(line); ok {
			if code == 0 {
				return nil
			}
			return &code
		}
	}
	return nil
}

func firstOutcomeLine(out string) string {
	for out != "" {
		cut := strings.IndexByte(out, '\n')
		var raw string
		if cut < 0 {
			raw, out = out, ""
		} else {
			raw, out = out[:cut], out[cut+1:]
		}
		if line := cleanOutcomeLine(raw); line != "" {
			return line
		}
	}
	return ""
}

func lastNonEmptyOutcomeLine(out string) string {
	for out != "" {
		out = strings.TrimRight(out, "\r\n")
		cut := strings.LastIndexByte(out, '\n') + 1
		if line := cleanOutcomeLine(out[cut:]); line != "" {
			return line
		}
		out = out[:cut]
	}
	return ""
}

func parseExitCodeLine(line string) (int, bool) {
	for _, re := range []*regexp.Regexp{exitCodeLine, bgExitCodeLine} {
		if m := re.FindStringSubmatch(line); len(m) == 2 {
			code, err := strconv.Atoi(m[1])
			return code, err == nil
		}
	}
	return 0, false
}

func parseResultArgInt(args map[string]any, key string) (int, bool) {
	if args == nil {
		return 0, false
	}
	v, ok := args[key]
	if !ok || v == nil {
		return 0, false
	}
	switch x := v.(type) {
	case int:
		return x, true
	case int64:
		return int(x), true
	case float64:
		return int(x), true
	case json.Number:
		n, err := x.Int64()
		return int(n), err == nil
	case string:
		n, err := strconv.Atoi(strings.TrimSpace(x))
		return n, err == nil
	default:
		return 0, false
	}
}
