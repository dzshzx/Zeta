package sessions

import (
	"cmp"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/dzshzx/Zeta/helper/conv"
	"github.com/dzshzx/Zeta/helper/internal/harness"
	"github.com/dzshzx/Zeta/helper/nextsuggest"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/helper/sessionstore"
	"github.com/dzshzx/Zeta/helper/transcript"
)

// collectSessionExists 从候选文本块中提取 conversation:// 会话 ID，并在 I/O 边界统一检查目标会话文件是否存在。
// 始终返回非 nil 映射，表示本次读盘已完成存在性采集。
func collectSessionExists(e *harness.Env, texts []string) map[string]bool {
	exists := map[string]bool{}
	for _, text := range texts {
		for _, id := range sessionproto.ExtractConversationLinkIDs(text) {
			if _, seen := exists[id]; !seen {
				exists[id] = e.SessionFile(id) != ""
			}
		}
	}
	return exists
}

func appendAssistantLinkTexts(out []string, msg transcript.Message) []string {
	for _, b := range msg.Content.Blocks {
		switch b.Type {
		case "text":
			out = append(out, b.Text)
		case "thinking":
			out = append(out, b.Thinking)
		}
	}
	return out
}

func assistantLinkTextsFromHistory(events []conv.HistoryEvent) []string {
	var texts []string
	for _, ev := range events {
		if ev.Type != "assistant" || ev.Message == nil {
			continue
		}
		texts = appendAssistantLinkTexts(texts, *ev.Message)
	}
	return texts
}

// FileVersionOf 在主机文件系统上读取 path 的修改时刻与大小版本串；读不到或非常规文件时返回空串。
func FileVersionOf(path string) string {
	fi, err := os.Stat(path)
	if err != nil || !fi.Mode().IsRegular() {
		return ""
	}
	return sessionproto.FormatFileVersion(fi.ModTime().UnixNano(), fi.Size())
}

func collectMessageImageVersions(cwd, home string, texts []string) map[string]string {
	versions := map[string]string{}
	seen := map[string]bool{}
	for _, text := range texts {
		parsed := sessionproto.SplitMarkdownImages(text, cwd, home)
		if parsed == nil {
			continue
		}
		for _, p := range parsed.FilePaths() {
			if seen[p] {
				continue
			}
			seen[p] = true
			if v := FileVersionOf(p); v != "" {
				versions[p] = v
			}
		}
	}
	return versions
}

func assistantTextsFromHistory(events []conv.HistoryEvent) []string {
	var texts []string
	for _, ev := range events {
		if ev.Type != "assistant" || ev.Message == nil {
			continue
		}
		for _, b := range ev.Message.Content.Blocks {
			if b.Type == "text" && strings.Contains(b.Text, "![") {
				texts = append(texts, b.Text)
			}
		}
	}
	return texts
}

var ErrReadArgs = errors.New("读会话记录的参数不对")

const (
	MaxEvents   = 160
	HistoryPage = 400
)

// SwitchedModel 返回最后一次真实回答之后终端里 /model 换成的模型显示名；之后已有回答或没换过时为空。
func SwitchedModel(t *harness.Timeline) string {
	if len(t.Switches) == 0 {
		return ""
	}
	last := t.Switches[len(t.Switches)-1]
	if _, _, answered := LastAnswer(t.Events[last.At:]); answered {
		return ""
	}
	return last.Name
}

// ReadHistory 读取一页历史记录并附上模型、思考强度、任务清单种子和子代理用量事件。
func ReadHistory(e *harness.Env, req conv.HistoryRequest) (conv.HistoryResult, error) {
	if !e.InsideRoot(req.File) {
		return conv.HistoryResult{}, ErrReadArgs
	}
	rec := harness.OpenRecord(req.File)
	t, err := rec.ReadTimeline()
	if err != nil {
		return conv.HistoryResult{}, err
	}
	n := len(t.Events)
	var start, end int
	switch {
	case !req.Paging:
		end = n
		start = PageStart(PageStarts(t.Events), end, MaxEvents)
	case pageEnd(t.Owners, req.End, req.Anchor) == 0:
		return conv.HistoryResult{Stale: true}, nil
	case req.Rest:
		end = pageEnd(t.Owners, req.End, req.Anchor)
	default:
		end = pageEnd(t.Owners, req.End, req.Anchor)
		start = PageStart(PageStarts(t.Events), end, HistoryPage)
	}
	res := conv.HistoryResult{
		Skipped:       start,
		TodoSeed:      TodoSeed(t.Events[:start]),
		Speed:         t.MetaSpeed,
		SwitchedModel: SwitchedModel(t),
		HookSeen:      t.HookSeen,
	}
	// 例如点击通知时列表还没到。用整份记录的首句，不能取当前页的第一条；标题与自定义标记用全量 TitleInfo，避免超 128 KiB 记录漏扫中间段 custom-title。
	if req.NeedTitle || (!req.Paging && req.Cwd == "") {
		if req.NeedTitle {
			res.Title, res.TitleCustom = rec.TitleInfo()
		}
		if summary, ok, err := rec.Summarize(nil); err == nil && ok {
			summary = cleanSummary(summary)
			if req.NeedTitle {
				if res.Title == "" {
					res.Title, res.TitleCustom = summary.Title, summary.TitleCustom
				}
				res.Preview = summary.Preview
			}
			if cwd, _ := summary.Cwd.(string); req.Cwd == "" && filepath.IsAbs(cwd) {
				res.Cwd = cwd
			}
		}
		if strings.Contains(res.Title, nextsuggest.MarkerPrefix) {
			res.Title, _ = nextsuggest.Strip(res.Title)
		}
	}
	if start > 0 {
		res.Anchor = t.Owners[start-1]
	}
	if model, effort, ok := LastAnswer(t.Events); ok {
		res.Model = model
		res.Effort = effort
		if res.Effort == "" {
			res.Effort = t.MetaEffort
		}
	} else {
		res.Model = t.MetaModel
		res.Effort = t.MetaEffort
	}
	page := t.Events[start:end]
	if t.FullUsage != nil && req.Paging {
		res.Events = slices.Clone(page)
		res.UsageAlreadyCounted = true
	} else {
		var subagents harness.SubagentUsages
		if t.FullUsage != nil {
			res.FullUsage, subagents = t.FullUsage()
		} else {
			subagents = historySubagents(e, t, rec, page, end == n)
		}
		if end == n {
			res.UsageBaseline = subagents.Baseline()
		}
		res.Events = withSubagentUsage(page, subagents, end == n)
	}
	stripHistoryEvents(res.Events)
	res.FileVersions = collectMessageImageVersions(cmp.Or(req.Cwd, res.Cwd), e.Home, assistantTextsFromHistory(res.Events))
	res.SessionExists = collectSessionExists(e, assistantLinkTextsFromHistory(res.Events))
	return res, nil
}

func stripHistoryEvents(events []conv.HistoryEvent) {
	for i := range events {
		ev := &events[i]
		if ev.Type != "assistant" || ev.Message == nil {
			continue
		}
		msg := *ev.Message
		if len(msg.Content.Blocks) == 0 {
			if msg.Content.Text == "" {
				continue
			}
			clean, _ := nextsuggest.Strip(msg.Content.Text)
			if clean != msg.Content.Text {
				msg.Content.Text = clean
				ev.Message = &msg
			}
			continue
		}
		var cloned []transcript.Block
		for j, b := range msg.Content.Blocks {
			if b.Type != "text" || b.Text == "" {
				continue
			}
			clean, _ := nextsuggest.Strip(b.Text)
			if clean != b.Text {
				if cloned == nil {
					cloned = slices.Clone(msg.Content.Blocks)
				}
				cloned[j].Text = clean
			}
		}
		if cloned != nil {
			msg.Content.Blocks = cloned
			ev.Message = &msg
		}
	}
}

// pageEnd 是要的那一页到哪里为止：第 end 条的来源行应当是 anchor。Codex 的步骤做完才写进记录，再放回开始的地方，
// 前面会多出几条、把它往后推，这时按它现在的位置算。对不上（前面的少了、它没了）时为 0。
func pageEnd(owners []string, end int, anchor string) int {
	if end <= 0 || end > len(owners) {
		return 0
	}
	if anchor == "" {
		return end
	}
	if i := slices.Index(owners[end-1:], anchor); i >= 0 {
		return end + i
	}
	return 0
}

func withSubagentUsage(page []conv.HistoryEvent, subagents harness.SubagentUsages, atEnd bool) []conv.HistoryEvent {
	events := make([]conv.HistoryEvent, 0, len(page))
	for _, ev := range page {
		events = append(events, ev)
		for _, call := range subagents.SubagentCalls(ev) {
			if u := subagents.Event(call); u != nil {
				events = append(events, *u)
			}
		}
	}
	if atEnd {
		if u := subagents.UnmatchedEvent(); u != nil {
			events = append(events, *u)
		}
	}
	return events
}

func historySubagents(e *harness.Env, t *harness.Timeline, rec harness.Record, page []conv.HistoryEvent, atEnd bool) harness.SubagentUsages {
	if !atEnd && !pageHasToolUse(page) {
		return harness.EmptySubagentUsages()
	}
	if t.Usages != nil {
		return t.Usages(e)
	}
	return rec.SubagentUsages(e)
}

func pageHasToolUse(page []conv.HistoryEvent) bool {
	for _, ev := range page {
		if ev.Type != "assistant" || ev.Message == nil {
			continue
		}
		for _, b := range ev.Message.Content.Blocks {
			if b.Type == "tool_use" {
				return true
			}
		}
	}
	return false
}

// PageBounds 记着每个位置能不能当一页的开头；Open 是那里还没有结果的调用数，从那里切会把它们和结果分开。
type PageBounds struct {
	Turn, Safe []bool
	Open       []int
}

func PageStarts(events []conv.HistoryEvent) PageBounds {
	calls := map[string]int{}
	spans := make([]int, len(events)+1)
	turn := make([]bool, len(events))
	for i, e := range events {
		results := recordEventToolSpans(e, i, calls, spans)
		turn[i] = (e.Type == "system" && e.Subtype != "turn_duration") || (e.Type == "user" && results == 0)
	}
	b := PageBounds{Turn: make([]bool, len(events)), Safe: make([]bool, len(events)), Open: make([]int, len(events))}
	depth := 0
	for i := range events {
		depth += spans[i]
		b.Open[i] = depth
		b.Safe[i] = i == 0 || depth == 0
		b.Turn[i] = i == 0 || (turn[i] && b.Safe[i])
	}
	return b
}

func recordEventToolSpans(e conv.HistoryEvent, idx int, calls map[string]int, spans []int) int {
	if e.Message == nil {
		return 0
	}
	results := 0
	for _, b := range e.Message.Content.Blocks {
		switch {
		case e.Type == "assistant" && (b.Type == "tool_use" || b.Type == "server_tool_use") && b.ID != "":
			calls[b.ID] = idx
		case b.Type == "tool_result" || (b.ToolUseID != "" && strings.HasSuffix(b.Type, "_tool_result")):
			if b.Type == "tool_result" {
				results++
			}
			if start, ok := calls[b.ToolUseID]; ok {
				delete(calls, b.ToolUseID)
				spans[start+1]++
				spans[idx+1]--
			}
		}
	}
	return results
}

func PageStart(b PageBounds, end, size int) int {
	target := end - size
	if target <= size/2 {
		return 0
	}
	lo, hi := target-size/2, min(end-1, target+size/2)
	for _, good := range [][]bool{b.Turn, b.Safe} {
		best := -1
		for i := lo; i <= hi; i++ {
			if good[i] && (best < 0 || abs(i-target) < abs(best-target)) {
				best = i
			}
		}
		if best >= 0 {
			return best
		}
	}
	// 整段都被跑得久的调用跨着：切开的调用越少越好
	best := target
	for i := lo; i <= hi && i < len(b.Open); i++ {
		if b.Open[i] < b.Open[best] || (b.Open[i] == b.Open[best] && abs(i-target) < abs(best-target)) {
			best = i
		}
	}
	return best
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

func LastAnswer(events []conv.HistoryEvent) (model, effort string, ok bool) {
	for i := len(events) - 1; i >= 0; i-- {
		e := events[i]
		if e.Type != "assistant" || e.Message == nil {
			continue
		}
		if sessionstore.RealModel(e.Message.Model) {
			return e.Message.Model, e.Effort, true
		}
	}
	return "", "", false
}

func TodoSeed(skipped []conv.HistoryEvent) []*transcript.Step {
	var seed conv.TodoSeedReducer
	for _, e := range skipped {
		if (e.Type != "assistant" && e.Type != "user") || e.Message == nil {
			continue
		}
		msgID := e.Message.ID
		for _, b := range e.Message.Content.Blocks {
			switch {
			case e.Type == "assistant" && b.Type == "tool_use":
				in := b.Input
				seed.AddToolUse(msgID, b.ID, b.Name, func() json.RawMessage { return in })
			case e.Type == "user" && b.Type == "tool_result":
				ct := b.Content
				seed.AddToolResult(b.ToolUseID, b.IsError, func() transcript.Content { return ct })
			}
		}
	}
	return seed.Steps()
}
