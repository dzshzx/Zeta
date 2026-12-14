package accounts

import (
	"strings"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	acct "github.com/dzshzx/Zeta/hub/accounts"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/viewstate"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// 中转：账号页的「中转」一组（点一行换过去，行尾「编辑」），和添加、编辑中转的编辑页。编辑页占整页（换掉账号页的几组，
// 标题由 Title 给设置页），不用居中对话框：字段多（名称、地址、密钥、默认模型），模型列表可能有几十上百项，
// 对话框放不下；照设置的规矩不带返回键，底下「取消」或 Esc（Back）回到账号页。逻辑（草稿、拉模型列表、保存删除）在
// hub/accounts 的 relays.go。

const (
	// filterFrom：模型多于这么多个时列表上面给筛选框。
	filterFrom = 8
	// shownModels：模型列表最多列这么多行，多的说还有几个、请筛选。
	shownModels = 40
)

func relaySummary(r coreapi.Relay, relay sessionproto.HarnessRelay) string {
	url := strings.TrimSpace(r.BaseURL)
	if url == "" && relay.URLOptional {
		url = locales.AccountsRelayOfficialEndpoint(relay.Protocol)
	}
	if r.Model == "" {
		return url
	}
	return locales.AccountsRelaySummaryModel(url, r.Model)
}

// Title 是编辑页的标题（添加中转、编辑中转 名字）；没在编辑时为空，设置页用它自己的标题。
func (p *Page) Title() string {
	switch {
	case p.edit == nil:
		return ""
	case p.edit.Create:
		return locales.AccountsRelayAdd()
	}
	return locales.AccountsRelayEditTitle(p.edit.Name)
}

// Back 从编辑页回到账号页（草稿丢掉）；没在编辑时返回假（设置页拿 Esc 的时候用）。
func (p *Page) Back() bool {
	if p.edit == nil {
		return false
	}
	p.edit = nil
	p.Accounts.DismissProblem()
	return true
}

func (p *Page) openEditor(d *acct.RelayDraft) {
	p.edit, p.modelFilter, p.showKey = d, "", false
	p.Accounts.DismissProblem()
}

func (p *Page) relays(rows accountRows) {
	st := rows.accounts
	if !rows.loaded {
		return
	}
	idle := rows.working == ""
	footer := locales.AccountsRelaysFooter(p.Harness.Names.CLI, p.Harness.Relay.Protocol)
	widget.Group(locales.AccountsRelaysTitle(), footer, func(l *widget.List) {
		for _, r := range st.Relays {
			row := widget.Row{Key: "relay:" + r.Name, Title: r.Name, Summary: relaySummary(r, p.Harness.Relay), End: func() {
				widget.SmallButton(locales.CommonEdit()).Key("edit:" + r.Name).Disabled(!idle).
					OnClick(viewstate.Action(func() { p.openEditor(acct.EditRelayDraftFor(p.Harness.Name, r)) }))
			}}
			switch {
			case r.Current:
				row.Value = locales.AccountsCurrent()
			case idle:
				row.OnClick = func() { p.switchingRelay, p.askSwitchRelay = r, true }
			}
			l.Row(row)
		}
		add := widget.Row{Key: "relay-add", Title: locales.AccountsRelayAdd(), Arrow: true}
		if idle {
			add.OnClick = func() { p.openEditor(acct.NewRelayDraftFor(p.Harness.Name)) }
		}
		l.Row(add)
	})
}

func (p *Page) relayAlerts() {
	widget.Alert(&p.askSwitchRelay, locales.AccountsRelaySwitchTitle(p.switchingRelay.Name), locales.AccountsRelaySwitchMessage(p.Harness.Names.Command),
		widget.Action{Label: locales.CommonCancel()}, widget.Action{Label: locales.AccountsSwitch(), Style: widget.Recommend, Run: func() {
			p.Accounts.SwitchRelay(p.switchingRelay)
		}})

	widget.Alert(&p.askRemoveRelay, locales.AccountsRelayRemoveTitle(p.removingRelay), locales.AccountsRelayRemoveMessage(),
		widget.Action{Label: locales.CommonCancel()}, widget.Action{Label: locales.CommonDelete(), Style: widget.Destructive, Run: func() {
			d := p.edit
			p.Accounts.RemoveRelay(p.removingRelay, func() {
				if p.edit == d {
					p.edit = nil
				}
			})
		}})
}

func (p *Page) editor(d *acct.RelayDraft) {
	widget.Group("", "", func(l *widget.List) {
		if d.Create {
			field(l, locales.AccountsRelayName(), "", func() {
				widget.LineInput(&d.Name, 1, locales.AccountsRelayNameHint()).Key("relay-name").
					Label(locales.AccountsRelayName()).AutoFocus()
			})
		} else {
			l.Row(widget.Row{Title: locales.AccountsRelayName(), Summary: locales.AccountsRelayNameFixed(), Value: d.Name})
		}
		urlNote := locales.AccountsRelayUrlNote(p.Harness.Relay.Protocol)
		if d.OptionalURL {
			urlNote = locales.AccountsRelayUrlOptionalNote(p.Harness.Relay.Protocol)
		}
		field(l, locales.AccountsRelayUrl(), urlNote, func() {
			widget.LineInput(&d.BaseURL, 1, "https://").Key("relay-url").Label(locales.AccountsRelayUrl())
		})
		p.keyField(l, d)
	})
	ui.DynamicOn(viewstate.Bind(func() relayModels {
		ms, fetched := d.Models()
		key := relayModels{loaded: fetched, count: len(ms), loading: d.Loading(), problem: d.ModelsProblem(), canFetch: d.CanFetch()}
		if len(ms) > 0 {
			key.first = &ms[0]
		}
		return key
	}), func(relayModels) { p.modelGroup(d) })
	ui.DynamicOn(viewstate.Bind(func() [2]string { return [2]string{p.Accounts.Working(), p.Accounts.Problem()} }), func([2]string) { p.editorFooter(d) })
}

type relayModels struct {
	loaded, loading, canFetch bool
	count                     int
	problem                   string
	first                     *coreapi.RelayModel
}

func (p *Page) editorFooter(d *acct.RelayDraft) {
	svc := p.Accounts
	idle := svc.Working() == ""
	k := widget.Of()
	if d.Current || svc.Working() != "" || svc.Problem() != "" {
		ui.Column().Style(s.Padding(0, 16, 4, 16), s.Gap(12)).Children(func() {
			if d.Current {
				widget.Notice(locales.AccountsRelayCurrentNote(), widget.Info)
			}
			if w := svc.Working(); w != "" {
				ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
					widget.Spinner().Style(s.Width(widget.SpinnerSM), s.Height(widget.SpinnerSM)).Label(w)
					ui.Text(w).Style(s.FontSize(widget.SizeBodyM), s.TextColor(k.Text))
				})
			}
			if problem := svc.Problem(); problem != "" {
				widget.Notice(problem, widget.Failure)
			}
		})
	}
	var left func()
	if !d.Create {
		left = func() {
			widget.SmallDangerButton(locales.CommonDelete()).Key("relay-delete").Disabled(!idle || d.Current).OnClick(viewstate.Action(func() {
				p.removingRelay, p.askRemoveRelay = d.Name, true
			}))
		}
	}
	widget.ButtonBarWith(left, func() {
		widget.SmallButton(locales.CommonCancel()).Key("relay-cancel").OnClick(viewstate.Action(func() { p.Back() }))
		widget.SmallPrimaryButton(locales.CommonSave()).Key("relay-save").Disabled(viewstate.Bind(func() bool { return svc.Working() != "" || !d.Ready() })).OnClick(viewstate.Action(func() {
			svc.SaveRelay(d, func() {
				if p.edit == d {
					p.edit = nil
				}
			})
		}))
	})
}

func (p *Page) keyField(l *widget.List, d *acct.RelayDraft) {
	note := ""
	if !d.KeyEditable {
		note = locales.AccountsRelayKeyReadOnly()
	}
	placeholder := ""
	if !d.Create && d.HasKey {
		placeholder = locales.AccountsRelayKeyKeep()
	}
	field(l, locales.AccountsRelayKey(), note, func() {
		widget.PasswordInput("relay-key", &d.Key, &p.showKey, locales.AccountsRelayKey(), placeholder, !d.KeyEditable)
	})
}

func (p *Page) modelGroup(d *acct.RelayDraft) {
	svc := p.Accounts
	widget.Group(locales.AccountsRelayModel(), locales.AccountsRelayModelFooter(), func(l *widget.List) {
		l.Custom(func() {
			ui.Box().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
				widget.LineInput(&d.Model, 1, locales.AccountsRelayModelNone()).Key("relay-model").
					Label(locales.AccountsRelayModel())
			})
			widget.SmallButton(locales.AccountsRelayClearModel(), widget.ButtonHeight(widget.ControlLG)).Key("relay-model-clear").Disabled(viewstate.Bind(func() bool { return d.Model == "" })).
				OnClick(viewstate.Action(func() { d.Model = "" }))
			widget.SmallButton(locales.AccountsRelayFetchModels(), widget.ButtonHeight(widget.ControlLG)).Key("relay-fetch").Disabled(!d.CanFetch()).
				OnClick(viewstate.Action(func() { svc.FetchRelayModels(d) }))
		})
		switch {
		case d.Loading():
			widget.LoadingRow(l, locales.AccountsRelayFetching())
		case d.ModelsProblem() != "":
			l.Block(func() {
				widget.Notice(d.ModelsProblem(), widget.Failure)
			})
		case d.Create && !d.CanFetch():
			l.Message(locales.AccountsRelayFetchNeeds())
		}
		p.modelList(l, d)
	})
}

func (p *Page) modelList(l *widget.List, d *acct.RelayDraft) {
	models, fetched := d.Models()
	if !fetched {
		return
	}
	if len(models) == 0 {
		l.Message(locales.AccountsRelayModelsEmpty())
		return
	}
	if len(models) > filterFrom {
		l.Custom(func() {
			widget.LineInput(&p.modelFilter, 1, locales.AccountsRelayModelsFilter()).Key("relay-model-filter").
				Label(locales.AccountsRelayModelsFilter())
		})
	}
	// 筛选框和默认模型输入框在结果更新时保持挂载。
	start := *l
	ui.DynamicOn(viewstate.Bind(func() [2]string { return [2]string{p.modelFilter, d.Model} }), func(choice [2]string) {
		rows := start
		modelRows(&rows, models, choice[0], choice[1], d)
	})
}

func modelRows(l *widget.List, models []coreapi.RelayModel, filter, selected string, d *acct.RelayDraft) {
	shown := acct.FilterModels(models, filter)
	if len(shown) == 0 {
		l.Message(locales.AccountsRelayModelsNoMatch())
		return
	}
	for _, m := range shown[:min(len(shown), shownModels)] {
		row := widget.Row{Key: "model:" + m.ID, Title: m.ID, OnClick: func() { d.Model = m.ID }}
		if m.DisplayName != "" && m.DisplayName != m.ID {
			row.Title, row.Summary = m.DisplayName, m.ID
		}
		if m.ID == selected {
			row.Value = locales.AccountsRelayModelChosen()
		}
		l.Row(row)
	}
	if more := len(shown) - shownModels; more > 0 {
		l.Message(locales.AccountsRelayModelsMore(more))
	}
}

func field(l *widget.List, label, note string, fn func()) {
	l.Block(func() {
		widget.FormField(label, note, "", fn)
	})
}
