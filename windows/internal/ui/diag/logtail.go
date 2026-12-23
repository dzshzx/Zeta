package diag

import (
	"regexp"
	"strings"

	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var (
	logTimestampRe = regexp.MustCompile(`^(?:\[)?(?:\d{4}-\d{2}-\d{2}[T ]\d{2}:\d{2}:\d{2}(?:\.\d+)?(?:Z|[+-]\d{2}:?\d{2})?|\d{2}-\d{2} \d{2}:\d{2}:\d{2}(?:\.\d+)?|\d{2}:\d{2}:\d{2}(?:\.\d+)?)(?:\])?`)
	logLevelRe     = regexp.MustCompile(`^(?:\[)?(?i:FATAL|PANIC|CRIT|CRITICAL|ERROR|ERR|WARN|WARNING|INFO|DEBUG|TRACE)(?:\])?(?::)?`)
	logModuleRe    = regexp.MustCompile(`^(?:\[[A-Za-z0-9_./:-]{1,32}\]|[A-Za-z0-9_./-]{1,28}:)`)
)

// logTailOutput 将原始日志文件尾部按时间戳、日志级别与模块标签分层着色渲染，
// 同时保留整段可选中、可复制与自动折行切换行为，不增删任何原始字符。
func logTailOutput(box ui.Element, text string, wrap bool, wrapKey, noWrapKey string, attrs ...style.Attr) {
	if wrap {
		box.Key(wrapKey)
	} else {
		box.Key(noWrapKey).Style(style.Overflow(style.ScrollBoth))
	}
	k := widget.Of()
	box.Selectable().Children(func() {
		ui.Spans(logTailSpans(k, text)).Style(
			style.Font(widget.Mono),
			style.FontSize(widget.SizeBodyXS),
			style.LineHeight(1.42),
			style.TextColor(k.Text),
			style.NoWrap(!wrap),
		).Style(attrs...)
	})
}

func logTailSpans(k *widget.Colors, text string) []ui.Span {
	if text == "" {
		return nil
	}
	lines := strings.SplitAfter(text, "\n")
	spans := make([]ui.Span, 0, len(lines)*4)
	tsStyle := style.Of(style.TextColor(k.Tertiary), style.FontFeatures("tnum"))
	modStyle := style.Of(style.TextColor(k.Secondary))
	bodyStyle := style.Of(style.TextColor(k.Text))
	errStyle := style.Of(style.TextColor(widget.StatusTextColor(k, widget.StatusError)), style.FontWeight(style.Weight(widget.WeightSectionTitle)))
	warnStyle := style.Of(style.TextColor(widget.StatusTextColor(k, widget.StatusWarning)), style.FontWeight(style.Weight(widget.WeightSectionTitle)))
	infoStyle := style.Of(style.TextColor(widget.StatusTextColor(k, widget.StatusRunning)), style.FontWeight(style.Weight(widget.WeightLabel)))
	debugStyle := style.Of(style.TextColor(k.Tertiary))

	for _, line := range lines {
		if line == "" {
			continue
		}
		rest := line
		// 1. 行首时间戳（降灰 + 等宽数字）
		if loc := logTimestampRe.FindStringIndex(rest); loc != nil && loc[0] == 0 {
			spans = append(spans, ui.Span{Text: rest[:loc[1]], Style: tsStyle})
			rest = rest[loc[1]:]
			if sp := leadingSpaces(rest); sp > 0 {
				spans = append(spans, ui.Span{Text: rest[:sp], Style: bodyStyle})
				rest = rest[sp:]
			}
		}
		// 2. 紧随其后的日志级别（ERROR/WARN/INFO/DEBUG）
		if loc := logLevelRe.FindStringIndex(rest); loc != nil && loc[0] == 0 {
			tok := rest[:loc[1]]
			after := rest[loc[1]:]
			if after == "" || after[0] == ' ' || after[0] == '\t' || after[0] == '\n' || after[0] == '\r' || strings.HasSuffix(tok, "]") || strings.HasSuffix(tok, ":") {
				spans = append(spans, ui.Span{Text: tok, Style: levelSpanStyle(tok, errStyle, warnStyle, infoStyle, debugStyle)})
				rest = after
				if sp := leadingSpaces(rest); sp > 0 {
					spans = append(spans, ui.Span{Text: rest[:sp], Style: bodyStyle})
					rest = rest[sp:]
				}
			}
		}
		// 3. 模块前缀（如 [core] 或 ssh:）
		if loc := logModuleRe.FindStringIndex(rest); loc != nil && loc[0] == 0 {
			tok := rest[:loc[1]]
			after := rest[loc[1]:]
			if after == "" || after[0] == ' ' || after[0] == '\t' || after[0] == '\n' || after[0] == '\r' {
				spans = append(spans, ui.Span{Text: tok, Style: modStyle})
				rest = after
			}
		}
		// 4. 其余正文保持默认高对比度正文色
		if rest != "" {
			spans = append(spans, ui.Span{Text: rest, Style: bodyStyle})
		}
	}
	return spans
}

func leadingSpaces(s string) int {
	i := 0
	for i < len(s) && (s[i] == ' ' || s[i] == '\t') {
		i++
	}
	return i
}

func levelSpanStyle(tok string, errStyle, warnStyle, infoStyle, debugStyle style.Attr) style.Attr {
	clean := strings.ToUpper(strings.Trim(tok, "[]:"))
	switch clean {
	case "FATAL", "PANIC", "CRIT", "CRITICAL", "ERROR", "ERR":
		return errStyle
	case "WARN", "WARNING":
		return warnStyle
	case "INFO":
		return infoStyle
	default:
		return debugStyle
	}
}
