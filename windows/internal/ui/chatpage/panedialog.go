package chatpage

import (
	"github.com/dzshzx/Zeta/hub"
	hubpicker "github.com/dzshzx/Zeta/hub/dirpicker"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/dirpicker"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo/i18n"
)

type paneDialogKind int

const (
	paneDialogNone paneDialogKind = iota
	paneDialogEndChat
	paneDialogConfirm
	paneDialogLaunch
	paneDialogMCP
	paneDialogCwd
	paneDialogDownload
	paneDialogFileActivity
	paneDialogCompaction
)

// paneDialog 统一管理聊天窗格上互斥的模态对话框状态（结束对话确认、消息操作确认、启动项、MCP 面板、工作目录选择、文件活动全量检视、上下文压缩详情），
// 保证任意时刻至多一个对话框生效；切换或关闭时自动释放上一个对话框的异步状态。
type paneDialog struct {
	kind         paneDialogKind
	endConfirm   *hub.ActionConfirm
	confirm      *confirm
	launch       *launchState
	mcp          *mcpPanel
	cwd          dirpicker.Dialog
	download     *downloadConfirm
	fileActivity *fileActivityDialogState
	compaction   *compactionDialogState
}

func (d *paneDialog) active() paneDialogKind {
	if d.kind == paneDialogCwd && !d.cwd.IsOpen() {
		return paneDialogNone
	}
	return d.kind
}

func (d *paneDialog) close() {
	if d.kind == paneDialogCwd {
		d.cwd.Close()
	}
	d.kind = paneDialogNone
	d.endConfirm = nil
	d.confirm = nil
	d.launch = nil
	d.mcp = nil
	d.download = nil
	d.fileActivity = nil
	d.compaction = nil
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
	d.mcp = &mcpPanel{open: true}
	d.kind = paneDialogMCP
	return d.mcp
}

func (d *paneDialog) openCwd(opt dirpicker.Options) {
	d.close()
	d.kind = paneDialogCwd
	d.cwd.Open(opt)
}

func (d *paneDialog) openDownload(dc *downloadConfirm) {
	d.close()
	d.kind = paneDialogDownload
	d.download = dc
}

func (d *paneDialog) openFileActivity(s *fileActivityDialogState) *fileActivityDialogState {
	d.close()
	d.kind = paneDialogFileActivity
	d.fileActivity = s
	return d.fileActivity
}

func (d *paneDialog) fileActivityState() *fileActivityDialogState {
	if d.kind != paneDialogFileActivity || d.fileActivity == nil || !d.fileActivity.open {
		return nil
	}
	return d.fileActivity
}

func (d *paneDialog) openCompaction(s *compactionDialogState) *compactionDialogState {
	d.close()
	d.kind = paneDialogCompaction
	d.compaction = s
	return d.compaction
}

func (d *paneDialog) compactionState() *compactionDialogState {
	if d.kind != paneDialogCompaction {
		return nil
	}
	return d.compaction
}

func (d *paneDialog) downloadState() *downloadConfirm {
	if d.kind != paneDialogDownload {
		return nil
	}
	return d.download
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

func (p *chatPane) prepareModal() {
	p.usage = false
}

func (a *Page) paneDialogs(p *chatPane) {
	switch p.dialog.active() {
	case paneDialogEndChat:
		a.endChatAlert(p)
	case paneDialogConfirm:
		a.messageDialogs(p)
	case paneDialogLaunch:
		a.launchDialog(p)
	case paneDialogMCP:
		a.mcpDialog(p)
	case paneDialogCwd:
		a.cwdDialog(p)
	case paneDialogDownload:
		a.downloadDialog(p)
	case paneDialogFileActivity:
		a.fileActivityDialog(p)
	case paneDialogCompaction:
		a.compactionDialog(p)
	}
}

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

func (a *Page) cwdDialog(p *chatPane) {
	p.dialog.cwd.View()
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

func (a *Page) endChatAlert(p *chatPane) {
	cf := p.dialog.endConfirm
	if p.src.Conv == nil || cf == nil {
		p.dialog.close()
		return
	}
	open := true
	close := p.dialog.close
	widget.AlertWithDismiss(&open, cf.Title, cf.Summary, close,
		widget.Action{Label: locales.CommonCancel(), Run: close},
		widget.Action{Label: cf.Button, Style: widget.Destructive, Run: func() { close(); a.endChat(p, true) }})

}
