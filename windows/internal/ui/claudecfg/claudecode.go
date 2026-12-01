package claudecfg

import (
	"context"
	"strings"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
)

// 设备页里的 CLI 一行：那台主机上的版本，未安装时点「安装」通过官方脚本安装，已安装时点「更新」跑
// claude update / agy update（docs/core.md「主机」的 system.claude*、system.agy*，同手机版的 ClaudeCodeUpdateRow）。
// 已经在跑的对话不受影响，之后起的用新版本。

// claudeState 是这台主机上当前 CLI 的版本和安装/更新进展。
type claudeState struct {
	loaded     bool
	version    string // 空是没装
	updating   bool
	installing bool
	note       string // 读版本或上次更新/安装的结果，没有时为空
}

// loadClaude 读这台主机上当前工具（claude 或 agy）的版本（打开设备页时）。
func (p *Page) loadClaude() {
	p.async(func(ctx context.Context) func() {
		v, err := p.opts.Core.CLIVersion(ctx)
		return func() {
			p.claude.loaded = err == nil
			p.claude.version = v
			p.claude.note = ""
			if err != nil {
				p.claude.note = locales.ClaudecfgClaudeVersionFailed(err.Error())
			}
		}
	})
}

// claudeRow 是 CLI 版本与安装/更新一行：右边版本和「安装」/「更新」，说明是上次的结果。
func (p *Page) claudeRow(l *widget.List) {
	c := l.Context()
	st := &p.claude
	busy := st.updating || st.installing
	summary := st.note
	if st.installing {
		summary = locales.ClaudecfgClaudeInstalling()
	} else if st.updating {
		summary = locales.ClaudecfgClaudeUpdating()
	}
	value := "…"
	if st.loaded {
		value = st.version
		if value == "" {
			value = locales.ClaudecfgClaudeNotInstalled()
		}
	}
	title := "Claude Code"
	if p.isAgy() {
		title = "Antigravity CLI"
	}
	install := st.loaded && st.version == ""
	actionLabel := locales.ClaudecfgClaudeUpdate()
	if install {
		actionLabel = locales.ClaudecfgClaudeInstall()
	}
	l.Row(widget.Row{Title: title, Summary: summary, Value: value, End: func() {
		widget.SmallButton(c, actionLabel).Disabled(!st.loaded || busy).OnClick(func() { p.runCLI(install) })
	}})
}

// runCLI 在这台主机上安装或更新当前 CLI，最多几分钟。
func (p *Page) runCLI(install bool) {
	p.claude.note = ""
	if install {
		p.claude.installing = true
	} else {
		p.claude.updating = true
	}
	p.asyncTimeout(cliActionTimeout, func(ctx context.Context) func() {
		var (
			u   coreapi.ClaudeUpdate
			err error
		)
		if install {
			u, err = p.opts.Core.InstallCLI(ctx)
		} else {
			u, err = p.opts.Core.UpdateCLI(ctx)
		}
		return func() {
			p.claude.updating, p.claude.installing = false, false
			if err != nil {
				if install {
					p.claude.note = locales.ClaudecfgClaudeInstallFailed(err.Error())
				} else {
					p.claude.note = locales.ClaudecfgClaudeUpdateFailed(err.Error())
				}
				return
			}
			p.claude.version = u.Version
			if install {
				p.claude.note = installNote(u, p.opts.Harness)
			} else {
				p.claude.note = updateNote(u, p.opts.Harness)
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
func installNote(u coreapi.ClaudeUpdate, harness string) string {
	if !u.OK || u.Version == "" {
		fallback := locales.ClaudecfgClaudeInstallError()
		if sessionproto.NormalizeHarness(harness) == sessionproto.HarnessAgy {
			fallback = locales.ClaudecfgAgyInstallError()
		}
		return locales.ClaudecfgClaudeInstallFailed(lastNonEmptyLine(u.Output, fallback))
	}
	return locales.ClaudecfgClaudeInstalled(u.Version)
}

// updateNote 是更新完的一句话：成了说新旧版本，没成说 claude/agy update 输出的最后一行（同手机版的 updateNote）。
func updateNote(u coreapi.ClaudeUpdate, harness string) string {
	switch {
	case !u.OK:
		fallback := locales.ClaudecfgClaudeUpdateError()
		if sessionproto.NormalizeHarness(harness) == sessionproto.HarnessAgy {
			fallback = locales.ClaudecfgAgyUpdateError()
		}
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
