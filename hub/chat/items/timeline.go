package items

import (
	"cmp"
	"slices"
	"strings"

	"github.com/dzshzx/Zeta/helper/locales"
)

// Row 是时间轴上的一行：一步，或相邻的几步同类操作合成的一行（Act 非空）。
// Android 端 ui/chat/WorkTimeline.kt 用同一套规则，两边都跑 testdata/timeline.json 的用例。
type Row struct {
	Act   string
	Steps []Step
}

// ID 是这一行的标识：取第一步的，后面再并进新的步骤时不变。
func (r Row) ID() string { return r.Steps[0].ID }

// Merged 报告这一行是不是几步合成的。
func (r Row) Merged() bool { return len(r.Steps) > 1 }

// mergeable 报告这一步能不能和相邻的同类合并：带图和起了子代理的保持独立，其余同类步骤（含运行中、失败与实时输出）相邻时并成一行。
func (s Step) mergeable() bool {
	return s.Kind == Tool && s.Act != "" && s.ID != "" && len(s.Images) == 0 && !s.Subagent
}

// Running 返回这一行里最后一个仍在运行的步骤，没有时为 nil。
func (r Row) Running() *Step {
	for i := len(r.Steps) - 1; i >= 0; i-- {
		if r.Steps[i].Running() {
			return &r.Steps[i]
		}
	}
	return nil
}

// FailedCount 返回这一行里失败的步骤数。
func (r Row) FailedCount() int {
	n := 0
	for _, s := range r.Steps {
		if s.Status == ToolFailed {
			n++
		}
	}
	return n
}

// FailedSaid 返回这一行失败步骤数的本地化文本，没有失败时为空串。
func (r Row) FailedSaid(locale string) string {
	if n := r.FailedCount(); n > 0 {
		return locales.M("chatSummaryFailed", "count", n).In(locale)
	}
	return ""
}

// Timeline 把工作组的各步排成时间轴：只合并相邻且同类的，不改先后。
func Timeline(steps []Step) []Row {
	rows := make([]Row, 0, len(steps))
	for _, s := range steps {
		act := ""
		if s.mergeable() {
			act = s.Act
		}
		if last := len(rows) - 1; last >= 0 && act != "" && rows[last].Act == act {
			rows[last].Steps = append(rows[last].Steps, s)
			continue
		}
		rows = append(rows, Row{Act: act, Steps: []Step{s}})
	}
	return rows
}

// TitleSaid 是合并后那一行的标题：读、改文件按不同的文件数，同一个文件时写它的名字；其余按次数。
func (r Row) TitleSaid(locale string) string {
	count := len(r.Steps)
	paths := map[string]bool{}
	files, last := 0, ""
	for _, s := range r.Steps {
		if s.Path == "" || !paths[s.Path] {
			files++
		}
		paths[s.Path], last = true, s.Path
	}
	same := files == 1 && last != ""
	switch r.Act {
	case "read":
		if same {
			return locales.M("chatGroupReadSame", "name", BaseName(last), "count", count).In(locale)
		}
		return locales.M("chatGroupRead", "count", files).In(locale)
	case "edit":
		if same {
			return locales.M("chatGroupEditSame", "name", BaseName(last), "count", count).In(locale)
		}
		return locales.M("chatGroupEdit", "count", files).In(locale)
	case "search":
		return locales.M("chatGroupSearch", "count", count).In(locale)
	case "run":
		return locales.M("chatGroupRun", "count", count).In(locale)
	case "web":
		return locales.M("chatGroupWeb", "count", count).In(locale)
	case "screen":
		return locales.M("chatGroupScreen", "count", count).In(locale)
	case "phone":
		return locales.M("chatGroupPhone", "count", count).In(locale)
	case "browser":
		return locales.M("chatGroupBrowser", "count", count).In(locale)
	}
	return locales.M("chatGroupOther", "count", count).In(locale)
}

// Summary 是整组做完后的一行摘要：想了几次、调了几个工具、失败几个，没有的不写。
func Summary(steps []Step, locale string) string {
	var thinking, tools, failed int
	for _, s := range steps {
		switch {
		case s.Kind == Thinking:
			thinking++
		case s.Status == ToolFailed:
			failed++
			tools++
		default:
			tools++
		}
	}
	var parts []string
	for _, p := range []struct {
		key   string
		count int
	}{{"chatSummaryThinking", thinking}, {"chatSummaryTools", tools}, {"chatSummaryFailed", failed}} {
		if p.count > 0 {
			parts = append(parts, locales.M(p.key, "count", p.count).In(locale))
		}
	}
	return strings.Join(parts, " · ")
}

// OutcomeSaid 是这一步结果的一句话；结果是核心自己写的（已中断、已跳过）时按语言出字。
func (s Step) OutcomeSaid(locale string) string {
	if s.ResultCode == "" || s.Status == ToolRunning {
		return s.Outcome
	}
	said, _, _ := strings.Cut(strings.TrimSpace(s.ResultSaid(locale)), "\n")
	return said
}

// Counts 是这一行里各步增删行数之和；没有改文件的步骤时 ok 为假。
func (r Row) Counts() (added, removed int, ok bool) {
	for _, s := range r.Steps {
		if s.Diff == nil {
			continue
		}
		a, d, _ := s.Diff.Counts()
		added, removed, ok = added+a, removed+d, true
	}
	return added, removed, ok
}

type timeInterval struct {
	start, end int64
}

// ElapsedMs 返回这一行的实际用时（毫秒）：带有效起止时刻的步骤按时间区间并集去重合后求和，
// 缺起止时刻的步骤不算。
func (r Row) ElapsedMs(now int64) int64 {
	if len(r.Steps) == 0 {
		return 0
	}
	if len(r.Steps) == 1 {
		if ms, ok := r.Steps[0].ElapsedMs(now); ok && ms > 0 {
			return ms
		}
		return 0
	}
	var intervals []timeInterval
	for _, s := range r.Steps {
		if ms, ok := s.ElapsedMs(now); ok && ms > 0 {
			intervals = append(intervals, timeInterval{start: s.StartedAt, end: s.StartedAt + ms})
		}
	}
	if len(intervals) == 0 {
		return 0
	}
	slices.SortFunc(intervals, func(a, b timeInterval) int {
		if a.start != b.start {
			return cmp.Compare(a.start, b.start)
		}
		return cmp.Compare(a.end, b.end)
	})
	curStart, curEnd := intervals[0].start, intervals[0].end
	var total int64
	for _, iv := range intervals[1:] {
		if iv.start <= curEnd {
			if iv.end > curEnd {
				curEnd = iv.end
			}
			continue
		}
		total += curEnd - curStart
		curStart, curEnd = iv.start, iv.end
	}
	return total + (curEnd - curStart)
}

// BaseName 是路径的最后一段。
func BaseName(path string) string {
	for len(path) > 1 && path[len(path)-1] == '/' {
		path = path[:len(path)-1]
	}
	for i := len(path) - 1; i >= 0; i-- {
		if path[i] == '/' {
			return path[i+1:]
		}
	}
	return path
}

// DirName 是路径去掉最后一段后的目录，没有目录时为空。
func DirName(path string) string {
	name := BaseName(path)
	for len(path) > 1 && path[len(path)-1] == '/' {
		path = path[:len(path)-1]
	}
	dir := path[:len(path)-len(name)]
	if len(dir) > 1 {
		return dir[:len(dir)-1]
	}
	return dir
}

// 对比的紧凑预览：总行数不超过 PreviewMax 时全画，否则只画头 PreviewHead 行和尾 PreviewTail 行。
const (
	PreviewMax  = 12
	PreviewHead = 7
	PreviewTail = 4
)

// Preview 取对比的紧凑预览：头、尾各几段，omitted 是中间省掉的行数（0 表示全在 head 里）。
func Preview(hunks []Hunk) (head, tail []Hunk, omitted int) {
	total := 0
	for _, h := range hunks {
		total += len(h.Lines)
	}
	if total <= PreviewMax {
		return hunks, nil, 0
	}
	return cutHunks(hunks, 0, PreviewHead), cutHunks(hunks, total-PreviewTail, total), total - PreviewHead - PreviewTail
}

// cutHunks 取整份对比按行数算 [from, to) 的那一截，仍按原来的段分开。
func cutHunks(hunks []Hunk, from, to int) []Hunk {
	var out []Hunk
	at := 0
	for _, h := range hunks {
		lo, hi := max(from-at, 0), min(to-at, len(h.Lines))
		if lo < hi {
			out = append(out, Hunk{Lines: h.Lines[lo:hi]})
		}
		at += len(h.Lines)
	}
	return out
}
