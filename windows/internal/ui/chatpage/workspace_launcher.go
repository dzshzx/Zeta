package chatpage

import (
	"context"
	"time"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/hub/chat"
	"github.com/dzshzx/Zeta/windows/internal/ui/viewstate"
	"github.com/egoist/mygo/ui"
)

// 只在目录明确不是仓库或主机没有 Git 时收起入口。连接暂时失败仍可点开重试。
type workspaceRepo struct {
	branch      string
	unavailable bool
}

func (a *Page) watchWorkspaceRepo(p *chatPane) {
	type location struct {
		dir  string
		conv *chat.Conversation
		busy bool
	}
	ui.Watch(viewstate.Bind(func() location {
		if !a.inspectorAvailable(p) && !p.ws.visible() {
			return location{}
		}
		if p.src.Conv == nil || a.hub.Off(p.src.Backend) {
			return location{}
		}
		return location{a.workspaceRoot(p), p.src.Conv, p.state.Busy}
	}), func(src, prev location) {
		if prev.dir != src.dir || prev.conv != src.conv {
			p.ws.repo = workspaceRepo{}
		}
		if src.dir == "" || src.busy && prev.dir == src.dir && prev.conv == src.conv {
			return
		}
		// 首次进入和一轮结束后各取一次。流式响应不逐条请求，换会话或换目录就丢掉迟到的结果。
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		ui.OnCleanup(cancel)
		client := a.hub.FileClient(p.src.Backend)
		a.async(func() func() {
			result, err := client.Review(ctx, coreapi.ReviewQuery{Scope: coreapi.ReviewRepository, Cwd: src.dir})
			code, _ := hostlink.ReplyCode(err)
			return func() {
				defer cancel()
				if ctx.Err() != nil || a.pane != p || p.src.Conv != src.conv || a.workspaceRoot(p) != src.dir {
					return
				}
				p.ws.repo = workspaceRepo{branch: result.Branch, unavailable: code == coreapi.ReviewNoRepo || code == coreapi.ReviewMissingGit}
			}
		})
	})
}

// 按会话实际能打开的内容生成入口。已打开的标签即使内容清空也能从原位置返回。
func (a *Page) workspaceChoices(p *chatPane) []string {
	var kinds []string
	files := p.src != nil && a.workspaceRoot(p) != ""
	if files {
		kinds = append(kinds, wsFiles)
	}
	if files && !p.ws.repo.unavailable || p.list != nil && chat.HasLastTurnChanges(p.list.Items()) {
		kinds = append(kinds, wsReview)
	}
	if p.crews.agents.any() {
		kinds = append(kinds, wsAgents)
	}
	if len(p.state.Artifacts) > 0 {
		kinds = append(kinds, wsArtifacts)
	}
	if len(p.state.Todos) > 0 {
		kinds = append(kinds, wsPlan)
	}
	if p.crews.agents.any() || len(p.crews.runs) > 0 || hasAgentTreeEntry(p.state) || chat.HasSwarmBoard(p.state.Swarm) || len(p.crews.agents.other) > 0 {
		kinds = append(kinds, wsTasks)
	}
	return kinds
}

func (a *Page) launchChoice(p *chatPane, kind string) {
	if kind == wsReview && (p.ws.repo.unavailable || a.workspaceRoot(p) == "") && chat.HasLastTurnChanges(p.list.Items()) {
		a.workspaceLastTurn(p)
		return
	}
	a.openWorkspace(p, kind)
}

// 已有标签先恢复原选择。首次只有一个入口就直达，多个入口由空白工作区提供选择。
func (a *Page) workspaceLaunch(p *chatPane) {
	if !p.ws.visible() && len(p.ws.tabs) == 0 {
		if choices := a.workspaceChoices(p); len(choices) == 1 {
			a.launchChoice(p, choices[0])
			return
		}
	}
	a.workspaceToggle(p)
}
