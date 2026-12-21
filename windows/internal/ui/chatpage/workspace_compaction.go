package chatpage

import (
	"cmp"
	"strings"
	"time"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/helper/usage"
	"github.com/dzshzx/Zeta/hub/chat/items"
	clientlocales "github.com/dzshzx/Zeta/hub/locales"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/chatview"
	"github.com/dzshzx/Zeta/windows/internal/ui/viewstate"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type compactionView struct {
	noticeID                 string
	notice                   items.Item
	trigger                  string
	preTokens                *int64
	postTokens               *int64
	postTokensExcludesSystem bool
	coveredTurns             int
	summary                  string
	available                bool
	truncated                bool
	loading                  bool
	err                      error
	rev                      uint64
	copiedAt                 time.Time
	doc                      *chatview.Document
}

func cloneInt64Ptr(p *int64) *int64 {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func (s *compactionView) hasStats() bool {
	return s.trigger != "" || s.coveredTurns > 0 || s.preTokens != nil || s.postTokens != nil
}

func (s *compactionView) triggerLabel() string {
	switch strings.ToLower(strings.TrimSpace(s.trigger)) {
	case "auto":
		return locales.ChatCompactionTriggerAuto()
	case "manual":
		return locales.ChatCompactionTriggerManual()
	default:
		return s.trigger
	}
}

func (a *Page) newCompactionDocument(p *chatPane) *chatview.Document {
	doc := chatview.NewDocument()
	doc.Compact = true
	doc.WrapLines = a.wrapLines
	doc.SetWrapLines = a.setWrapLines
	doc.OnOpenFile = func(path string) { a.openFileLink(p, path) }
	doc.OnOpenFileAt = func(path string, startLine, endLine int) { a.openFileAt(p, path, startLine, endLine) }
	doc.OnOpenConversation = func(id string) { a.openConversationLink(p, id) }
	doc.ResolveBase = func() (string, string) { return a.resolveBaseDirs(p) }
	return doc
}

// openCompaction 在右侧工作区标签（无工作区时进页栈子页）展示上下文压缩摘要，取代居中模态弹窗：
// 先展示轻量元信息，再按需经 conv.notice_detail 懒加载 Markdown 摘要；绝不修改 p.state.Usage。
func (a *Page) openCompaction(p *chatPane, it items.Item) {
	if p == nil || !chatview.IsCompactionNotice(it) {
		return
	}
	s := &compactionView{
		noticeID: it.ID,
		notice:   it,
		doc:      a.newCompactionDocument(p),
	}
	if it.Compaction != nil {
		s.trigger = it.Compaction.Trigger
		s.preTokens = cloneInt64Ptr(it.Compaction.PreTokens)
		s.postTokens = cloneInt64Ptr(it.Compaction.PostTokens)
		s.postTokensExcludesSystem = it.Compaction.PostTokensExcludesSystem
		s.coveredTurns = it.Compaction.CoveredTurns
	}
	if a.usesPageStack(p) {
		p.pages.stack = append(p.pages.stack, subpage{compaction: s})
	} else {
		tabID := wsCompaction + ":" + cmp.Or(it.ID, "compaction")
		if existing := p.ws.byID(tabID); existing != nil {
			existing.stack = []subpage{{compaction: s}}
			a.workspaceSelect(p, existing.id)
		} else {
			t := &workspaceTab{
				kind:    wsCompaction,
				id:      tabID,
				title:   locales.ChatCompactionTitle(),
				preview: true,
				stack:   []subpage{{compaction: s}},
			}
			a.workspaceShow(p, t)
		}
	}
	if it.Compaction == nil || it.ID == "" {
		return
	}
	a.loadCompactionDetail(p, s)
}

func (a *Page) loadCompactionDetail(p *chatPane, s *compactionView) {
	if p == nil || s == nil || s.noticeID == "" {
		return
	}
	if p.src == nil || p.src.Conv == nil || a.hub.Off(p.src.Backend) {
		s.loading = false
		s.available = false
		s.rev++
		return
	}
	loader := a.hub.NoticeDetailLoader(p.src.Backend, p.src.Conv)
	if loader == nil {
		s.loading = false
		s.available = false
		s.rev++
		return
	}
	s.loading = true
	s.err = nil
	s.rev++
	noticeID := s.noticeID
	locale := i18n.Locale()
	a.async(func() func() {
		res, err := loader(noticeID, locale)
		return func() {
			if a.pane != p || !paneHasSubpage(p, subpage{compaction: s}) {
				return
			}
			s.loading = false
			if err != nil {
				if isLegacyNoticeDetailError(err) {
					s.err = nil
					s.available = false
				} else {
					s.err = err
				}
				s.rev++
				return
			}
			s.err = nil
			if res.Trigger != "" {
				s.trigger = res.Trigger
			}
			if res.PreTokens != nil {
				s.preTokens = cloneInt64Ptr(res.PreTokens)
			}
			if res.PostTokens != nil {
				s.postTokens = cloneInt64Ptr(res.PostTokens)
			}
			s.postTokensExcludesSystem = s.postTokensExcludesSystem || res.PostTokensExcludesSystem
			if res.CoveredTurns > 0 {
				s.coveredTurns = res.CoveredTurns
			}
			s.summary = strings.TrimSpace(res.Summary)
			s.available = res.Available && s.summary != ""
			s.truncated = res.Truncated
			s.rev++
		}
	})
}

func isLegacyNoticeDetailError(err error) bool {
	code, ok := hostlink.ReplyCode(err)
	return ok && code == sessionproto.CodeNoNoticeDetail
}

func (a *Page) compactionPage(p *chatPane, s *compactionView, inWorkspace bool) {
	if s == nil {
		widget.PageMessage(locales.WsMissing(), "", "", nil)
		return
	}
	t := p.subpageTab(subpage{compaction: s})
	type viewKey struct {
		rev    uint64
		locale string
	}
	chatBranch(func() viewKey { return viewKey{s.rev, ui.Current().Locale()} }, func() {
		a.compactionPageContent(p, t, s, inWorkspace)
	})
}

func (a *Page) compactionPageContent(p *chatPane, t *workspaceTab, s *compactionView, inWorkspace bool) {
	k := widget.Of()
	locale := ui.Current().Locale()

	ui.Column().Key("compaction-page").Style(style.Grow(1), style.MinHeight(0), style.Width(style.Fill)).Children(func() {
		ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Padding(6, 10), style.Gap(6), style.BorderWidth(0, 0, 1, 0), style.BorderColor(k.Divider), style.NoShrink(true)).Children(func() {
			if !inWorkspace {
				ui.Shortcut(0, ui.KeyEscape, viewstate.Action(func() { a.back(p) }))
				widget.FlatButton(widget.IconBack, locales.WidgetBack(), widget.FlatToolbar).OnClick(viewstate.Action(func() { a.back(p) }))
				ui.Text(locales.ChatCompactionTitle()).Style(style.FontSize(widget.SizeBodyS), style.FontWeight(style.Weight(widget.WeightItemTitle)), style.TextColor(k.Text), style.SingleLine(true), style.NoShrink(true))
			}
			if subtitle := s.notice.Said(locale); subtitle != "" {
				widget.Footnote(subtitle).Style(style.SingleLine(true), style.Ellipsis("…"), style.Shrink(1), style.MinWidth(0))
			}
			ui.Spacer()
			if s.available && s.summary != "" {
				summary := s.summary
				widget.FlatCopyButton(&s.copiedAt, locales.ChatCopyDiffContent(), func() string { return summary }, widget.FlatToolbar)
			}
		})

		a.fileContent(p, t, func() {
			widget.ScrollBody().Key("compaction-body").Style(style.Grow(1), style.MinHeight(0), style.Width(style.Fill)).Children(func() {
				ui.Column().Style(style.Width(style.Fill), style.Padding(12, 16, 20, 16), style.Gap(12)).Children(func() {
					if s.hasStats() {
						compactionStatsBlock(s)
					}
					switch {
					case s.loading:
						widget.Card(func(l *widget.List) {
							widget.LoadingRow(l, locales.CommonLoading())
						})
					case s.err != nil:
						widget.Card(func(l *widget.List) {
							widget.ErrorRow(l, locales.ChatCompactionLoadFailed(), clientlocales.ErrorText(s.err), viewstate.Action(func() {
								a.loadCompactionDetail(p, s)
							}))
						})
					case s.available && s.summary != "":
						widget.Surface{Shape: widget.ShapeControl, Fill: k.NestedBlock}.Paint(ui.Column()).
							Style(style.Width(style.Fill), style.Padding(12, 14), style.Gap(8)).
							Children(func() {
								s.doc.View(s.summary).Style(style.Width(style.Fill))
								if s.truncated {
									ui.Text(locales.ChatCompactionTruncated()).Style(style.FontSize(widget.SizeBodyXS), style.TextColor(k.Secondary))
								}
							})
					default:
						widget.Card(func(l *widget.List) {
							widget.EmptyRow(l, locales.ChatCompactionUnavailable())
						})
					}
				})
			})
		})
	})
}

func compactionStatsBlock(s *compactionView) {
	k := widget.Of()
	ui.Column().Style(style.Width(style.Fill), style.Gap(6)).Children(func() {
		widget.Card(func(l *widget.List) {
			l.Custom(func() {
				ui.Column().Style(style.Width(style.Fill), style.Gap(6)).Children(func() {
					if trig := s.triggerLabel(); trig != "" {
						widget.StatLine(locales.ChatCompactionTrigger(), trig)
					}
					if s.coveredTurns > 0 {
						widget.StatLine(locales.ChatCompactionCoveredTurns(), locales.ChatCompactionTurns(s.coveredTurns))
					}
					if s.preTokens != nil {
						widget.StatLine(locales.ChatCompactionPreTokens(), usage.FormatTokens(*s.preTokens))
					}
					if s.postTokens != nil {
						widget.StatLine(locales.ChatCompactionPostTokens(), usage.FormatTokens(*s.postTokens))
					}
				})
			})
		})
		if s.postTokensExcludesSystem && s.postTokens != nil {
			ui.Text(locales.ChatCompactionPostExcludesSystem()).Style(style.FontSize(widget.SizeBodyXS), style.TextColor(k.Secondary), style.Padding(0, 4))
		}
	})
}
