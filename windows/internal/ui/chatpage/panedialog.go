package chatpage

import (
	"github.com/dzshzx/Zeta/hub"
	hubpicker "github.com/dzshzx/Zeta/hub/dirpicker"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/dirpicker"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"
)

// paneDialogKind 是聊天窗格上当前打开的互斥模态对话框类型；同一时刻最多开一个。
type paneDialogKind int

const (
	paneDialogNone paneDialogKind = iota
	paneDialogEndChat
	paneDialogConfirm
	paneDialogLaunch
	paneDialogMCP
	paneDialogCwd
)

// paneDialog 统一管理聊天窗格上互斥的模态对话框状态（结束对话确认、消息操作确认、启动项、MCP 面板、工作目录选择），
// 保证任意时刻至多一个对话框生效；切换或关闭时自动释放上一个对话框的异步状态。
type paneDialog struct {
	kind       paneDialogKind
	endConfirm *hub.ActionConfirm
	confirm    *confirm
	launch     *launchState
	mcp        *mcpPanel
	// mcpSeq 跨打开/关闭单调递增：关上又打开以后，上次打开时发出、晚到的结果不落到这次上。
	mcpSeq int
	cwd    dirpicker.Dialog
}

// active 返回当前实际处于打开状态的对话框类型。
func (d *paneDialog) active() paneDialogKind {
	if d.kind == paneDialogCwd && !d.cwd.IsOpen() {
		return paneDialogNone
	}
	return d.kind
}

// close 关闭当前模态对话框并清理其关联的异步或临时状态（保留 mcpSeq 防止晚到回调串台）。
func (d *paneDialog) close() {
	if d.kind == paneDialogCwd {
		d.cwd.Close()
	}
	d.kind = paneDialogNone
	d.endConfirm = nil
	d.confirm = nil
	d.launch = nil
	d.mcp = nil
}

func (d *paneDialog) openEndChat(cf *hub.ActionConfirm) {
	d.close()
	d.kind = paneDialogEndChat
	d.endConfirm = cf
}

func (d *paneDialog) openConfirm(cf *confirm) {
	d.close()
	d.kind = paneDialogConfirm
	d.confirm = cf
}

func (d *paneDialog) openLaunch(s launchState) *launchState {
	d.close()
	s.open = true
	d.launch = &s
	d.kind = paneDialogLaunch
	return d.launch
}

func (d *paneDialog) openMCP() *mcpPanel {
	d.close()
	d.mcpSeq++
	d.mcp = &mcpPanel{open: true, seq: d.mcpSeq}
	d.kind = paneDialogMCP
	return d.mcp
}

func (d *paneDialog) openCwd(opt dirpicker.Options) {
	d.close()
	d.kind = paneDialogCwd
	d.cwd.Open(opt)
}

func (d *paneDialog) confirmState() *confirm {
	if d.kind != paneDialogConfirm {
		return nil
	}
	return d.confirm
}

func (d *paneDialog) launchState() *launchState {
	if d.kind != paneDialogLaunch || d.launch == nil || !d.launch.open {
		return nil
	}
	return d.launch
}

func (d *paneDialog) mcpState() *mcpPanel {
	if d.kind != paneDialogMCP || d.mcp == nil || !d.mcp.open {
		return nil
	}
	return d.mcp
}

func (d *paneDialog) mcpFor(seq int) *mcpPanel {
	s := d.mcpState()
	if s == nil || s.seq != seq {
		return nil
	}
	return s
}

// prepareModal 在聊天窗格打开模态对话框前收起可能开着的用量弹出框。
func (p *chatPane) prepareModal() {
	p.usage = false
}

// paneDialogs 按单一互斥状态画当前聊天窗格打开着的模态对话框。
func (a *Page) paneDialogs(c *ui.Context, p *chatPane) {
	switch p.dialog.active() {
	case paneDialogEndChat:
		a.endChatAlert(c, p)
	case paneDialogConfirm:
		a.messageDialogs(c, p)
	case paneDialogLaunch:
		a.launchDialog(c, p)
	case paneDialogMCP:
		a.mcpDialog(c, p)
	case paneDialogCwd:
		a.cwdDialog(c, p)
	}
}

// openCwdPicker 打开新对话切换工作目录的远程目录选择器：选定前经 DirChecker 核对，进不去时原因显示在列表位置不关弹窗，
// 连不上时照常用该目录开新对话。
func (a *Page) openCwdPicker(p *chatPane, cwd string) {
	id := p.src.Backend
	p.prepareModal()
	p.dialog.openCwd(dirpicker.Options{
		Hub:      a.hub,
		HostID:   id,
		Title:    locales.ChatCwdTitle,
		Summary:  func() string { return locales.ChatCwdSummary(a.hub.Name(id)) },
		Mode:     hubpicker.ModeNewChat,
		Current:  cwd,
		Async:    a.async,
		OnAccept: func(path string) { a.hub.NewChatIn(path) },
	})
}

// cwdDialog 是新对话换工作目录的远程目录选择器。
func (a *Page) cwdDialog(c *ui.Context, p *chatPane) {
	p.dialog.cwd.View(c)
	if !p.dialog.cwd.IsOpen() {
		p.dialog.close()
	}
}

func (a *Page) endChat(p *chatPane, confirmed bool) {
	if p == nil || p.src.Conv == nil {
		return
	}
	p.failed = nil
	if cf := a.hub.RequestEndChat(p.src.ConvID, confirmed, i18n.Locale(), func(err error) {
		if err != nil {
			p.fail(err)
		}
	}); cf != nil {
		p.prepareModal()
		p.dialog.openEndChat(cf)
	}
}

func (a *Page) endChatAlert(c *ui.Context, p *chatPane) {
	cf := p.dialog.endConfirm
	if p.src.Conv == nil || cf == nil {
		p.dialog.close()
		return
	}
	open := true
	if widget.Alert(c, &open, cf.Title, cf.Summary,
		widget.Action{Label: locales.CommonCancel()}, widget.Action{Label: cf.Button, Style: widget.Destructive}) == 1 {
		a.endChat(p, true)
	}
	if !open {
		p.dialog.close()
	}
}
