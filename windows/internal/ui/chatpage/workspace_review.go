package chatpage

import (
	"cmp"
	"context"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/hub/chat"
	"github.com/dzshzx/Zeta/hub/chat/items"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/chatview"
	"github.com/dzshzx/Zeta/windows/internal/ui/viewstate"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/i18n"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

const turnScope = "last-turn"

type workspaceReview struct {
	scope, base, commit             string
	cwd                             string
	conv                            *chat.Conversation
	loaded                          bool
	seq                             uint64
	generation                      int
	cancel                          context.CancelFunc
	overview                        coreapi.ReviewResult
	changes                         []chat.TurnChange
	loading                         bool
	problem                         string
	selected                        string
	edit                            int
	diff                            reviewDiff
	revision                        int
	hidden, allFiles, split, nowrap bool
	contextLines                    int
	scroll                          *ui.ScrollState
	search, hashInput               string
}

type reviewDiff struct {
	loading, partial, binary bool
	problem, raw             string
	view                     *editor.DiffState
	fallback                 *editor.State
	line                     int
	ranges                   []reviewRange
}

func (r *workspaceReview) close() {
	r.generation++
	if r.cancel != nil {
		r.cancel()
		r.cancel = nil
	}
}

func (r *workspaceReview) query(file string) coreapi.ReviewQuery {
	q := coreapi.ReviewQuery{Cwd: r.cwd, Scope: r.scope, Path: file, Context: r.contextLines}
	if r.scope == "branch" {
		q.Base = r.base
		if file != "" {
			q.Base = cmp.Or(r.overview.Base, q.Base)
		}
	}
	if r.scope == "commit" {
		q.Commit = r.commit
		if file != "" {
			q.Commit = cmp.Or(r.overview.Commit, q.Commit)
		}
	}
	return q
}

func reviewError(err error) string {
	code, _ := hostlink.ReplyCode(err)
	switch code {
	case coreapi.ReviewNoRepo:
		return locales.WsReviewNoRepo()
	case coreapi.ReviewMissingGit:
		return locales.WsReviewMissingGit()
	case coreapi.ReviewBadRef:
		return locales.WsReviewBadRef()
	case coreapi.ReviewError:
		return locales.WsReviewError()
	}
	return err.Error()
}

// 两次读取共用一个请求序列。换范围、换文件、刷新、关闭都会使旧结果失效。
func (a *Page) loadReview(p *chatPane, t *workspaceTab, file string, apply func(coreapi.ReviewResult, error)) {
	r := t.review
	r.close()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	r.cancel = cancel
	gen := r.generation
	q := r.query(file)
	f := a.hub.FileClient(p.src.Backend)
	a.async(func() func() {
		defer cancel()
		res, err := f.Review(ctx, q)
		return func() {
			if a.pane != p || p.ws.byID(t.id) != t || r.generation != gen {
				return
			}
			r.cancel = nil
			apply(res, err)
			r.revision++
		}
	})
}

func (a *Page) workspaceLastTurn(p *chatPane) {
	a.openWorkspace(p, wsReview)
	if t := p.ws.current(); t != nil && t.kind == wsReview {
		if t.review == nil {
			t.review = &workspaceReview{}
		}
		a.changeReviewScope(p, t, turnScope, "")
	}
}

func (a *Page) changeReviewScope(p *chatPane, t *workspaceTab, scope, ref string) {
	r := t.review
	r.close()
	r.scope = scope
	if scope == "branch" {
		r.base = ref
	}
	if scope == "commit" {
		r.commit = ref
	}
	r.loaded = false
	r.selected = ""
	r.scroll = nil
	r.allFiles = false
	r.search, r.hashInput = "", ""
	r.revision++
	a.workspaceSave(p)
}

func (a *Page) workspaceReviewNavigation(_ *chatPane, t *workspaceTab) {
	if t == nil || t.review == nil {
		return
	}
	t.review.hidden = !t.review.hidden
	t.review.revision++
}

func (a *Page) workspaceReviewBody(p *chatPane, t *workspaceTab) {
	if t.review == nil {
		t.review = &workspaceReview{}
	}
	r := t.review
	if r.scope == "" {
		r.scope = "uncommitted"
	}
	type source struct {
		cwd    string
		conv   *chat.Conversation
		seq    uint64
		scope  string
		loaded bool
	}
	ui.Watch(viewstate.Bind(func() source {
		src := source{cwd: a.workspaceRoot(p), conv: p.src.Conv, scope: r.scope, loaded: r.loaded}
		if src.scope == turnScope {
			src.seq = p.itemSeq
		}
		return src
	}), func(src, _ source) {
		if !r.loaded || src.cwd != r.cwd || src.conv != r.conv {
			r.cwd, r.conv = src.cwd, src.conv
			a.refreshReview(p, t)
		} else if src.scope == turnScope && src.seq != r.seq {
			a.reviewTurn(p, t, false)
		}
	})
	type layout struct {
		rev                     int
		wide, dark, commentable bool
	}
	ui.DynamicOn(viewstate.Bind(func() layout {
		return layout{r.revision, a.workspaceWidth(p) >= 550, widget.Of().Dark, reviewCanComment(p)}
	}), func(l layout) {
		a.drawReview(p, t, l.wide)
	})
}

func (a *Page) refreshReview(p *chatPane, t *workspaceTab) {
	r := t.review
	r.close()
	r.loaded = true
	r.overview = coreapi.ReviewResult{}
	r.changes = nil
	r.diff = reviewDiff{}
	r.loading = false
	r.problem = ""
	r.revision++
	if r.scope == turnScope {
		a.reviewTurn(p, t, true)
		return
	}
	if r.cwd == "" {
		r.problem = locales.WsReviewNoDirectory()
		return
	}
	r.loading = true
	a.loadReview(p, t, "", func(res coreapi.ReviewResult, err error) {
		r.loading = false
		if err != nil {
			r.problem = reviewError(err)
			return
		}
		r.setOverview(res)
		a.reviewSelectInitial(p, t)
	})
}

// 普通流式追加不应重新读取延迟差异，也不能让正在查看的改动滚回顶部。
func sameTurnChanges(a, b []chat.TurnChange) bool {
	return slices.EqualFunc(a, b, func(x, y chat.TurnChange) bool {
		return x.Path == y.Path && x.Added == y.Added && x.Deleted == y.Deleted && slices.Equal(x.Edits, y.Edits)
	})
}

func stepDiffs(s *items.Step) []*items.Diff {
	if s.Status != items.ToolSuccess {
		return nil
	}
	if len(s.Diffs) > 0 {
		out := make([]*items.Diff, 0, len(s.Diffs))
		for i := range s.Diffs {
			d := &s.Diffs[i]
			if strings.TrimSpace(cmp.Or(d.Path, s.Path)) != "" {
				out = append(out, d)
			}
		}
		if len(out) > 0 {
			return out
		}
	}
	if s.Diff != nil && strings.TrimSpace(cmp.Or(s.Diff.Path, s.Path)) != "" {
		return []*items.Diff{s.Diff}
	}
	return nil
}

func hasStepDiff(s *items.Step) bool {
	if s.Status != items.ToolSuccess {
		return false
	}
	if s.Diff != nil && strings.TrimSpace(cmp.Or(s.Diff.Path, s.Path)) != "" {
		return true
	}
	for i := range s.Diffs {
		if strings.TrimSpace(cmp.Or(s.Diffs[i].Path, s.Path)) != "" {
			return true
		}
	}
	return false
}

func hasLastTurnChanges(list []items.Item) bool {
	for i := len(list) - 1; i >= 0 && list[i].Kind != items.User; i-- {
		for j := range list[i].Steps {
			if hasStepDiff(&list[i].Steps[j]) {
				return true
			}
		}
	}
	return false
}

func collectLastTurnChanges(list []items.Item) []chat.TurnChange {
	start := len(list)
	for start > 0 && list[start-1].Kind != items.User {
		start--
	}
	var changes []chat.TurnChange
	indices := make(map[string]int)
	for _, it := range list[start:] {
		for j := range it.Steps {
			step := &it.Steps[j]
			for _, d := range stepDiffs(step) {
				file := cmp.Or(d.Path, step.Path)
				if strings.TrimSpace(file) == "" {
					continue
				}
				idx, ok := indices[file]
				if !ok {
					idx = len(changes)
					indices[file] = idx
					changes = append(changes, chat.TurnChange{Path: file})
				}
				f := &changes[idx]
				f.Edits = append(f.Edits, chat.TurnEdit{ID: step.ID, Version: step.DetailVer, Diff: d})
				added, removed, _ := d.Counts()
				f.Added += added
				f.Deleted += removed
			}
		}
	}
	return changes
}

// 摘要与审查页共享同一份只读数据，避免逐次重算大补丁的行数（同时兼容单份 Diff 与多份 Diffs）。
func (p *chatPane) lastTurnChanges() []chat.TurnChange {
	if p.turnChanges == nil {
		changes := collectLastTurnChanges(p.list.Items())
		p.turnChanges = &changes
	}
	return *p.turnChanges
}

func (a *Page) reviewTurn(p *chatPane, t *workspaceTab, force bool) {
	r := t.review
	r.seq = p.itemSeq
	changes := p.lastTurnChanges()
	if !force && sameTurnChanges(r.changes, changes) {
		return
	}
	var before chat.TurnEdit
	if prev := r.selectedEdits(); r.edit >= 0 && r.edit < len(prev) {
		before = prev[r.edit]
	}
	r.changes = changes
	overview := coreapi.ReviewResult{Root: r.cwd}
	for _, c := range changes {
		status := "M"
		if c.Edits[0].Diff.Created {
			status = "A"
		}
		overview.Files = append(overview.Files, coreapi.ReviewFile{Path: c.Path, Status: status, Added: c.Added, Deleted: c.Deleted})
	}
	r.setOverview(overview)
	r.revision++
	if !force {
		if after := r.selectedEdits(); r.edit >= 0 && r.edit < len(after) && before == after[r.edit] {
			return
		}
	}
	a.reviewSelectInitial(p, t)
}

const reviewSearchThreshold = 12

func (r *workspaceReview) setOverview(overview coreapi.ReviewResult) {
	r.overview = overview
	if len(overview.Files) <= reviewSearchThreshold {
		r.search = ""
		r.scroll = nil
	}
}

func (r *workspaceReview) selectedEdits() []chat.TurnEdit {
	if r.scope == turnScope {
		for _, c := range r.changes {
			if c.Path == r.selected {
				return c.Edits
			}
		}
	}
	return nil
}

func (r *workspaceReview) file(name string) (coreapi.ReviewFile, bool) {
	for _, f := range r.overview.Files {
		if f.Path == name {
			return f, true
		}
	}
	return coreapi.ReviewFile{}, false
}

func (r *workspaceReview) absolute(file string) string {
	if path.IsAbs(file) || strings.HasPrefix(file, "~/") || r.overview.Root == "" {
		return file
	}
	return path.Join(r.overview.Root, file)
}

func (a *Page) reviewSelectInitial(p *chatPane, t *workspaceTab) {
	r := t.review
	if len(r.overview.Files) == 0 {
		r.close()
		r.selected = ""
		r.diff = reviewDiff{}
		return
	}
	f, ok := r.file(r.selected)
	if !ok {
		f = r.overview.Files[0]
	}
	a.selectReviewFile(p, t, f, -1)
}

func (a *Page) selectReviewFile(p *chatPane, t *workspaceTab, f coreapi.ReviewFile, edit int) {
	r := t.review
	r.close()
	r.selected = f.Path
	r.revision++
	r.diff = reviewDiff{binary: f.Binary}
	if f.Binary {
		return
	}
	if edits := r.selectedEdits(); len(edits) > 0 {
		if edit < 0 || edit >= len(edits) {
			edit = len(edits) - 1
		}
		r.edit = edit
		chosen := edits[edit]
		if !chosen.Diff.Deferred {
			r.diff = turnReviewDiff(chosen.Diff)
			return
		}
		load := p.list.LoadToolDetail
		if load == nil || chosen.ID == "" {
			r.diff.problem = locales.WsReviewMissing()
			return
		}
		gen := r.generation
		lang := i18n.Locale()
		r.diff.loading = true
		a.async(func() func() {
			_, d, err := load(chosen.ID, lang)
			return func() {
				if a.pane != p || p.ws.byID(t.id) != t || r.generation != gen {
					return
				}
				if err != nil {
					r.diff = reviewDiff{problem: reviewError(err)}
				} else {
					r.diff = turnReviewDiff(d)
				}
				r.revision++
			}
		})
		return
	}
	r.diff.loading = true
	a.loadReview(p, t, f.Path, func(res coreapi.ReviewResult, err error) {
		switch {
		case err != nil:
			r.diff = reviewDiff{problem: reviewError(err)}
		case res.Binary:
			r.diff = reviewDiff{binary: true}
		default:
			r.diff = gitReviewDiff(res)
		}
	})
}

func turnReviewDiff(d *items.Diff) reviewDiff {
	if d == nil || d.Deferred {
		return reviewDiff{problem: locales.WsReviewMissing()}
	}
	patch := chatview.ReviewPatch(d.Hunks)
	return newReviewDiff(patch, d.Numbered, d.Truncated)
}

func gitReviewDiff(res coreapi.ReviewResult) reviewDiff {
	files, err := editor.ParsePatch(res.Diff)
	if err == nil && len(files) == 1 && len(files[0].Hunks) > 0 {
		d := newReviewDiff(files[0], true, res.Truncated)
		d.raw = res.Diff
		return d
	}
	// Git 的合并冲突、模式变动、超长截断片段可能不是完整的双栏补丁，保留原文供检查。
	d := reviewDiff{partial: res.Truncated, raw: res.Diff}
	if strings.TrimSpace(res.Diff) != "" {
		d.fallback = &editor.State{ReadOnly: true, Font: editor.Font{Family: widget.Mono}, Buffer: editor.NewBuffer(res.Diff)}
	}
	return d
}

func newReviewDiff(patch editor.FilePatch, numbered, partial bool) reviewDiff {
	d := reviewDiff{partial: partial}
	if len(patch.Hunks) == 0 {
		return d
	}
	d.view = &editor.DiffState{
		Font:          editor.Font{Family: widget.Mono},
		LineHeight:    1.45,
		NoLineNumbers: !numbered,
		Indicators:    editor.DiffClassic,
		RenderSeparator: func(sep ui.Element, info *editor.DiffSeparator) {
			k := widget.Of()
			text := strings.TrimSpace(info.Header)
			if text == "" {
				text = "⋯"
			}
			sep.Style(s.Padding(4, 8)).Children(func() {
				widget.Surface{Shape: widget.ShapeCompact, Fill: k.Tint}.Paint(ui.Row()).
					Style(s.Grow(1), s.AlignSelf(s.Stretch), s.Align(s.Center), s.Padding(0, 10)).Children(func() {
					ui.Text(text).Style(s.Font(widget.Mono), s.FontSize(widget.SizeBodyXS), s.TextColor(k.Secondary), s.SingleLine(true), s.Ellipsis("…"))
				})
			})
		},
	}
	d.view.SetPatch(patch)
	if numbered {
		for _, h := range patch.Hunks {
			d.ranges = append(d.ranges, reviewRange{h.OldStart, h.OldLines, h.NewStart, h.NewLines})
		}
		h := patch.Hunks[0]
		d.line = max(1, h.NewStart)
		for _, line := range h.Lines {
			if !strings.HasPrefix(line, " ") {
				break
			}
			d.line++
		}
	}
	return d
}

// mygo 的补丁编辑器只保存各片段的正文。定位源码时把压紧的光标行还原为文件行。
type reviewRange struct{ oldStart, oldCount, newStart, newCount int }

func (d *reviewDiff) fileLine(side editor.DiffSide, line int) int {
	if line < 0 {
		return 0
	}
	for _, h := range d.ranges {
		start, count := h.newStart, h.newCount
		if side == editor.DiffOld {
			start, count = h.oldStart, h.oldCount
		}
		if line < count {
			if start < 1 {
				return 0
			}
			return start + line
		}
		line -= count
	}
	return 0
}

func (d *reviewDiff) sourceLine() int {
	if d.view == nil || d.view.ActiveSide() != editor.DiffNew || d.view.Cursor() == 0 {
		return d.line
	}
	return cmp.Or(d.fileLine(editor.DiffNew, d.view.CursorPos().Line), d.line)
}

func reviewCanComment(p *chatPane) bool {
	return p.list.Quote != nil && p.src.Conv != nil
}

func reviewSide(side editor.DiffSide) string {
	if side == editor.DiffOld {
		return locales.WsReviewOldSide()
	}
	return locales.WsReviewNewSide()
}

// 只在当前主会话的草稿中追加引用，不触发发送或写入仓库。
func (a *Page) reviewComment(p *chatPane, t *workspaceTab, line editor.DiffLineRange) {
	if p != a.pane || p.ws.current() != t || !reviewCanComment(p) {
		return
	}
	r := t.review
	n := r.diff.fileLine(line.Side, line.Start)
	if n == 0 {
		return
	}
	source := reviewScopeTitle(r.scope)
	switch r.scope {
	case "commit":
		source += " " + r.overview.Commit
	case "branch":
		source += " " + cmp.Or(r.overview.Branch, "HEAD") + " → " + r.overview.Base
	case turnScope:
		source += " · " + locales.WsReviewStep(r.edit+1)
	}
	file := r.absolute(r.selected)
	if strings.ContainsAny(file, "\n\r\t") {
		file = strconv.Quote(file)
	}
	text := source + " · " + reviewSide(line.Side) + " · " + file + ":" + strconv.Itoa(n)
	if a.workspaceFull(p) {
		if p.ws.full {
			a.workspaceExpand(p)
		}
		if a.workspaceFull(p) {
			a.workspaceToggle(p)
		}
	}
	p.quoteReply(text)
}
