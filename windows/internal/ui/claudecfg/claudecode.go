package claudecfg

import (
	"context"
	"strings"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	clientlocales "github.com/dzshzx/Zeta/hub/locales"
	"github.com/dzshzx/Zeta/windows/internal/locales"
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

// claudeState 是这台主机上当前 CLI 的版本和安装/更新进展。
type claudeState struct {
	loaded  bool
	version string // 空是没装
	action  cliAction
	note    func() string // 读版本没成或上次更新/安装的结果，显示时按界面现在的语言出字；没有时为 nil
}

// loadClaude 读这台主机上当前工具（claude 或 agy）的版本（打开设备页时）。
func (p *Page) loadClaude() {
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

// claudeRow 是 CLI 版本与安装/更新一行：右边版本和「安装」/「更新」，说明是上次的结果。版本没读到时只有说明，不给按钮。
func (p *Page) claudeRow(l *widget.List) {
	c := l.Context()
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
	value := "…"
	if st.loaded {
		value = st.version
		if value == "" {
			value = locales.ClaudecfgClaudeNotInstalled()
		}
	}
	action, actionLabel := cliUpdating, locales.ClaudecfgClaudeUpdate()
	if st.loaded && st.version == "" {
		action, actionLabel = cliInstalling, locales.ClaudecfgClaudeInstall()
	}
	l.Row(widget.Row{Title: title, Summary: summary, Value: value, End: func() {
		widget.SmallButton(c, actionLabel).Disabled(!st.loaded || st.action != cliIdle).OnClick(func() { p.runCLI(action) })
	}})
}

// runCLI 在这台主机上安装或更新当前 CLI，最多几分钟。
func (p *Page) runCLI(action cliAction) {
	if !p.claude.loaded || p.claude.action != cliIdle {
		return
	}
	p.claude.action, p.claude.note = action, nil
	exec := p.opts.Core.UpdateCLI
	failNote := locales.ClaudecfgClaudeUpdateFailed
	doneNote := updateNote
	if action == cliInstalling {
		exec = p.opts.Core.InstallCLI
		failNote = locales.ClaudecfgClaudeInstallFailed
		doneNote = installNote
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
			names := p.harness().Names
			p.claude.note = func() string { return doneNote(u, names) }
			if u.OK && u.Version != "" && p.opts.OnCLIChanged != nil {
				p.opts.OnCLIChanged()
			}
		}
	})
}

func lastNonEmptyLine(output, fallback string) string {
	last := fallback
	for _, line := range strings.Split(output, "\n") {
		if strings.TrimSpace(line) != "" {
			last = line
		}
	}
	return last
}

// installNote 是安装完的一句话：成了说新版本，没成说输出的最后一行。
func installNote(u coreapi.ClaudeUpdate, names sessionproto.HarnessNames) string {
	if !u.OK || u.Version == "" {
		fallback := locales.ClaudecfgClaudeInstallError(names.CLI)
		return locales.ClaudecfgClaudeInstallFailed(lastNonEmptyLine(u.Output, fallback))
	}
	return locales.ClaudecfgClaudeInstalled(u.Version)
}

// updateNote 是更新完的一句话：成了说新旧版本，没成说「<命令> update」输出的最后一行（同手机版的 updateNote）。
func updateNote(u coreapi.ClaudeUpdate, names sessionproto.HarnessNames) string {
	switch {
	case !u.OK:
		fallback := locales.ClaudecfgClaudeUpdateError(names.Command)
		return locales.ClaudecfgClaudeUpdateFailed(lastNonEmptyLine(u.Output, fallback))
	case u.Version != "" && u.Version != u.Before:
		before := u.Before
		if before == "" {
			before = locales.ClaudecfgClaudeNotInstalled()
		}
		return locales.ClaudecfgClaudeUpdated(before, u.Version)
	}
	return locales.ClaudecfgClaudeUpToDate()
}
