package claudecfg

import (
	"context"

	clientlocales "github.com/dzshzx/Zeta/hub/locales"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/viewstate"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
)

// 设备页里的 CLI 一行：那台主机上的版本，未安装时点「安装」通过官方脚本安装，已安装时点「更新」跑
// claude update / agy update（docs/core.md「主机」的 system.claude*、system.agy*，同手机版的 ClaudeCodeUpdateRow）。
// 已经在跑的对话不受影响，之后起的用新版本。

type cliAction int

const (
	cliIdle cliAction = iota
	cliUpdating
	cliInstalling
)

type claudeState struct {
	started bool // 读过或正在读版本
	loaded  bool
	version string // 空是没装
	action  cliAction
	note    func() string // 读版本没成或上次更新/安装的结果，显示时按界面现在的语言出字；没有时为 nil
}

// loadClaude 读这台主机上这种工具的 CLI 版本。
func (p *Page) loadClaude() {
	p.claude.started = true
	p.async(func(ctx context.Context) func() {
		v, err := p.opts.Core.CLIVersion(ctx)
		return func() {
			p.claude.loaded = err == nil
			p.claude.version = v
			p.claude.note = nil
			if err != nil {
				p.claude.note = func() string { return locales.ClaudecfgClaudeVersionFailed(clientlocales.ErrorText(err)) }
			}
		}
	})
}

func (p *Page) claudeRow(l *widget.List) {
	st := &p.claude
	title := p.harness().Names.CLI
	summary := clientlocales.Now(st.note)
	switch st.action {
	case cliInstalling:
		summary = locales.ClaudecfgClaudeInstalling()
	case cliUpdating:
		summary = locales.ClaudecfgClaudeUpdating()
	}
	if !st.loaded && st.note != nil {
		l.Row(widget.Row{Title: title, Summary: summary})
		return
	}
	value, _ := p.CLIVersionText()
	action, actionLabel := cliUpdating, locales.ClaudecfgClaudeUpdate()
	if st.loaded && st.version == "" {
		action, actionLabel = cliInstalling, locales.ClaudecfgClaudeInstall()
	}
	l.Row(widget.Row{Title: title, Summary: summary, Value: value, End: func() {
		widget.SmallButton(actionLabel).Disabled(!st.loaded || st.action != cliIdle).OnClick(viewstate.Action(func() { p.runCLI(action) }))
	}})
}

func (p *Page) runCLI(action cliAction) {
	if !p.claude.loaded || p.claude.action != cliIdle {
		return
	}
	p.claude.action, p.claude.note = action, nil
	exec := p.opts.Core.UpdateCLI
	failNote := locales.ClaudecfgClaudeUpdateFailed
	if action == cliInstalling {
		exec = p.opts.Core.InstallCLI
		failNote = locales.ClaudecfgClaudeInstallFailed
	}
	p.asyncTimeout(cliActionTimeout, func(ctx context.Context) func() {
		u, err := exec(ctx)
		return func() {
			p.claude.action = cliIdle
			if err != nil {
				p.claude.note = func() string { return failNote(clientlocales.ErrorText(err)) }
				return
			}
			p.claude.version = u.Version
			if u.Note != "" {
				note := u.Note
				p.claude.note = func() string { return note }
			}
			if u.OK && u.Version != "" && p.opts.OnCLIChanged != nil {
				p.opts.OnCLIChanged()
			}
		}
	})
}

// LoadCLI 读这台主机上这种工具的 CLI 版本；读过或正在读时不再读（设备页的工具列表打开时调）。
func (p *Page) LoadCLI() {
	if !p.claude.started {
		p.loadClaude()
	}
}

// CLIVersionText 是 CLI 版本那格的字：读到的版本号，没装时「未安装」，还在读时「读取中」，没读成时是原因（同手机版）；installed 是读到了且装着。
// 工具页的版本行和设备页工具列表的小字都用它。
func (p *Page) CLIVersionText() (text string, installed bool) {
	st := &p.claude
	switch {
	case st.loaded && st.version != "":
		return st.version, true
	case st.loaded:
		return locales.ClaudecfgClaudeNotInstalled(), false
	case st.note != nil:
		return st.note(), false
	}
	return locales.CommonLoading(), false
}
