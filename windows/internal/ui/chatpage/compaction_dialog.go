package chatpage

import (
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

const compactionDialogWidth float32 = 680

type compactionDialogState struct {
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

func (s *compactionDialogState) hasStats() bool {
	return s.trigger != "" || s.coveredTurns > 0 || s.preTokens != nil || s.postTokens != nil
}

func (s *compactionDialogState) triggerLabel() string {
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

// openCompactionDialog 打开纯成功态上下文压缩摘要弹窗：先展示轻量元信息，再按需经 conv.notice_detail 懒加载 Markdown 摘要。
// 历史记录缺失锚点或 Compaction 元信息时平滑降级；全过程绝不修改 p.state.Usage 或误清底栏上下文圆环。
func (a *Page) openCompactionDialog(p *chatPane, it items.Item) {
	if p == nil || !chatview.IsCompactionNotice(it) {
		return
	}
	s := &compactionDialogState{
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
	p.prepareModal()
	p.dialog.openCompaction(s)
	// 旧记录或旧核心未携带 Compaction 元信息时直接平滑降级，不发出必然失败的 RPC。
	if it.Compaction == nil || it.ID == "" {
		return
	}
	a.loadCompactionDetail(p, s)
}

func (a *Page) loadCompactionDetail(p *chatPane, s *compactionDialogState) {
	if p == nil || s == nil || s.noticeID == "" {
		return
	}
	if p.src.Conv == nil || a.hub.Off(p.src.Backend) {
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
			if a.pane != p || p.dialog.compactionState() != s {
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

func (a *Page) compactionDialog(p *chatPane) {
	s := p.dialog.compactionState()
	if s == nil {
		return
	}
	open := true
	widget.WideDialog(&open, compactionDialogWidth, func() {
		type dlgKey struct {
			rev    uint64
			locale string
		}
		chatBranch(func() dlgKey { return dlgKey{s.rev, ui.Current().Locale()} }, func() {
			a.compactionDialogView(p, s)
		})
	}, func() {
		p.dialog.close()
	})
}

func (a *Page) compactionDialogView(p *chatPane, s *compactionDialogState) {
	k := widget.Of()
	var right func()
	if s.available && s.summary != "" {
		summary := s.summary
		right = func() {
			widget.CopyButton(&s.copiedAt, locales.CommonCopy(), summary)
		}
	}
	widget.DialogTitleWith(locales.ChatCompactionTitle(), s.notice.Said(ui.Current().Locale()), right)
	widget.ScrollBody().Key("compaction-body").Style(widget.ScrollHeightLimit(480, 0.6)).Children(func() {
		ui.Column().Style(style.Width(style.Fill), style.Padding(3, widget.DialogPadding, 8, widget.DialogPadding), style.Gap(12)).Children(func() {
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
					widget.ErrorRow(l, locales.ChatCompactionLoadFailed(), clientlocales.ErrorText(s.err), func() {
						a.loadCompactionDetail(p, s)
					})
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
	widget.ButtonBar(func() {
		widget.DialogButton(locales.CommonClose(), widget.Plain).OnClick(viewstate.Action(p.dialog.close))
	})
}

func compactionStatsBlock(s *compactionDialogState) {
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
		if s.postTokens != nil && s.postTokensExcludesSystem {
			ui.Text(locales.ChatCompactionPostExcludesSystem()).Style(style.FontSize(widget.SizeBodyXS), style.TextColor(k.Secondary))
		}
	})
}
