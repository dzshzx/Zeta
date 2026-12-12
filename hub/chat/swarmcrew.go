package chat

import (
	"cmp"
	"slices"
	"strings"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/helper/tasks"
	"github.com/dzshzx/Zeta/hub/locales"
)

// 协同队伍（Antigravity 的 swarm）：用户随时可以经主对话调整分工、并行度和方向，没有固定终点，所以不画进度，
// 只画此刻有谁、各是什么身份、在做什么。输入框上方的队伍条（桌面端是右侧栏）和聊天里那行记录画 SwarmCrew。

// SwarmCrew 是对话里协同队伍此刻的样子。
type SwarmCrew struct {
	Title string `json:"title"`
	// Live：队伍还在，队伍条要显示。
	Live bool `json:"live"`
	// Members 是没结束的成员：协调者在最前，巡检这类旁观的在最后，其余照名册。
	Members []SwarmCrewMember `json:"members"`
	// Record 是聊天里那行记录行尾的字：「进行中」，或结束后的「6 个成员」。
	Record string `json:"record"`
}

// SwarmCrewMember 是队伍里的一个成员。
type SwarmCrewMember struct {
	Name string `json:"name"`
	// Identity 是协调者交办时给它的身份原话，协调者和旁观的写角色名；没写明时为空。Kind 是头像画哪种（sessionproto.SwarmKind*）。
	Identity string `json:"identity,omitempty"`
	Kind     string `json:"kind"`
	// ID 用来打开它的完整步骤，协调者就是主对话，没有。
	ID string `json:"id,omitempty"`
	// Working：正在工作，头像右下角是蓝点，Activity 是正在做的。
	Working  bool   `json:"working,omitempty"`
	Activity string `json:"activity,omitempty"`
	// Alert 是出了什么事（「出错」「额度用完」「无进展」），AlertSeverity 是它的严重度（SwarmAlertSeverity*）；没有时都为空。
	Alert         string `json:"alert,omitempty"`
	AlertSeverity string `json:"alertSeverity,omitempty"`
}

// SwarmCrew 是对话里的协同队伍，没有时为 nil。
func (s State) SwarmCrew(lang string) *SwarmCrew {
	if s.Swarm == nil || len(s.Swarm.Members) == 0 {
		return nil
	}
	msgs := locales.In(lang)
	out := &SwarmCrew{Title: cmp.Or(tasks.SingleLine(s.Swarm.Title), msgs.SwarmUntitled()), Members: []SwarmCrewMember{}}
	workers := 0
	for _, m := range s.Swarm.Members {
		nonWorker := isSwarmNonWorkerMember(m.Name, m.Role)
		if !nonWorker {
			workers++
		}
		if IsSwarmTerminated(m.Status) {
			continue
		}
		out.Live = out.Live || (s.Process && !nonWorker)
		activity := ""
		if s.AgentTree != nil {
			if i := slices.IndexFunc(s.AgentTree.Roots, func(r coreapi.AgentTreeRootSummary) bool { return r.ID != "" && r.ID == m.ConversationID }); i >= 0 {
				activity = s.AgentTree.Roots[i].Activity
			}
		}
		member := SwarmCrewMember{Name: m.Name, Identity: m.Identity, Kind: m.Kind, ID: m.ConversationID,
			Working: s.Process && m.Status == "working", Activity: activity, AlertSeverity: SwarmAlertSeverity(m.AlertKind)}.said(m.Role, lang)
		if m.AlertKind == "stuck" {
			member.Alert, member.AlertSeverity = msgs.SwarmMemberStuck(), SwarmAlertSeverityWarning
		}
		out.Members = append(out.Members, member)
	}
	slices.SortStableFunc(out.Members, func(a, b SwarmCrewMember) int { return cmp.Compare(swarmCrewRank(a.Kind), swarmCrewRank(b.Kind)) })
	out.Record = msgs.SwarmMemberCount(workers)
	if out.Live {
		out.Record = msgs.RecordOngoing()
	}
	return out
}

func swarmCrewRank(kind string) int {
	switch kind {
	case sessionproto.SwarmKindCoordinator:
		return 0
	case sessionproto.SwarmKindMonitor:
		return 2
	}
	return 1
}

// said 把照名册填的成员整理成界面要画的：协调者和旁观的没有交办，身份写角色 role 的名字；协调者就是主对话，没有 ID；不在工作时不写在做什么。
func (m SwarmCrewMember) said(role, lang string) SwarmCrewMember {
	m.Kind = cmp.Or(m.Kind, sessionproto.SwarmKindMember)
	switch m.Kind {
	case sessionproto.SwarmKindCoordinator:
		m.ID = ""
		fallthrough
	case sessionproto.SwarmKindMonitor:
		m.Identity = cmp.Or(m.Identity, SwarmRoleText(role, lang))
	}
	m.Activity = tasks.SingleLine(m.Activity)
	if !m.Working {
		m.Activity = ""
	}
	m.Alert = swarmSeverityText(m.AlertSeverity, locales.In(lang))
	return m
}

func swarmSeverityText(severity string, msgs locales.Messages) string {
	switch severity {
	case SwarmAlertSeverityError:
		return msgs.SwarmMemberErrored()
	case SwarmAlertSeverityWarning:
		return msgs.SwarmMemberOutOfQuota()
	}
	return ""
}

// SwarmLineup 是工作板总览：协调者单列在最上面，其余按计划里的分组排。
type SwarmLineup struct {
	Coordinator *SwarmLineupMember `json:"coordinator,omitempty"`
	// Assigned 是「已交办 6 个成员」，Goal 是整队的目标。
	Assigned string       `json:"assigned,omitempty"`
	Goal     string       `json:"goal,omitempty"`
	Groups   []SwarmGroup `json:"groups"`
}

// SwarmGroup 是计划里的一组成员；Title 为空时不写标题，Collapsed 的一开始收起（已结束的那组）。
type SwarmGroup struct {
	Title     string              `json:"title,omitempty"`
	Collapsed bool                `json:"collapsed,omitempty"`
	Members   []SwarmLineupMember `json:"members"`
}

// SwarmLineupMember 在 SwarmCrewMember 之上多一行计划里给它的任务。
type SwarmLineupMember struct {
	SwarmCrewMember
	Task string `json:"task,omitempty"`
}

// Lineup 把工作板的成员按计划排好。
func (b SwarmBoard) Lineup(lang string) SwarmLineup {
	msgs := locales.In(lang)
	out := SwarmLineup{Groups: []SwarmGroup{}}
	var threads []coreapi.SwarmPlanThread
	var plan map[string]string
	if b.Plan != nil {
		threads, plan = b.Plan.Threads, make(map[string]string, len(b.Plan.Tasks))
		for name, task := range b.Plan.Tasks {
			plan[swarmNameKey(name)] = task
		}
		if b.Plan.Goal != nil {
			out.Goal = strings.TrimSpace(cmp.Or(b.Plan.Goal.Line, b.Plan.Goal.Title))
		}
	}
	groups := make([]SwarmGroup, len(threads))
	for i, th := range threads {
		groups[i].Title = tasks.SingleLine(cmp.Or(th.Title, th.Goal, th.ID))
	}
	others := SwarmGroup{Title: msgs.SwarmOtherMembers()}
	ended := SwarmGroup{Collapsed: true}
	assigned := 0
	for _, m := range b.crewOrder() {
		v := SwarmLineupMember{SwarmCrewMember: m.crewMember(lang), Task: tasks.SingleLine(plan[swarmNameKey(m.Name)])}
		if v.Kind == sessionproto.SwarmKindCoordinator {
			out.Coordinator = &v
			continue
		}
		if !isSwarmNonWorkerMember(m.Name, m.Role) {
			assigned++
		}
		if m.Terminated {
			ended.Members = append(ended.Members, v)
			continue
		}
		i := slices.IndexFunc(threads, func(th coreapi.SwarmPlanThread) bool {
			return slices.ContainsFunc(th.Tasks, func(name string) bool { return swarmNameKey(name) == swarmNameKey(m.Name) })
		})
		if i < 0 {
			others.Members = append(others.Members, v)
		} else {
			groups[i].Members = append(groups[i].Members, v)
		}
	}
	if assigned > 0 {
		out.Assigned = msgs.SwarmAssigned(assigned)
	}
	for _, g := range groups {
		if len(g.Members) > 0 {
			out.Groups = append(out.Groups, g)
		}
	}
	if len(out.Groups) == 0 {
		others.Title = "" // 计划里没分组：就是一份名单
	}
	if len(others.Members) > 0 {
		out.Groups = append(out.Groups, others)
	}
	if len(ended.Members) > 0 {
		ended.Title = msgs.SwarmEndedMembers(len(ended.Members))
		out.Groups = append(out.Groups, ended)
	}
	return out
}

// swarmNameKey 是认成员名用的：计划由模型写，大小写和空白可能和名册不一样。
func swarmNameKey(name string) string { return strings.ToLower(strings.TrimSpace(name)) }

// crewOrder 是名册的成员，次序同队伍条。
func (b SwarmBoard) crewOrder() []SwarmBoardMember {
	list := slices.Clone(b.Members)
	slices.SortStableFunc(list, func(a, b SwarmBoardMember) int {
		return cmp.Or(cmp.Compare(swarmCrewRank(a.Kind), swarmCrewRank(b.Kind)), strings.Compare(a.Name, b.Name))
	})
	return list
}

func (m SwarmBoardMember) crewMember(lang string) SwarmCrewMember {
	return SwarmCrewMember{Name: m.Name, Identity: m.Identity, Kind: m.Kind, ID: m.ConversationID,
		Working: !m.Terminated && m.Status == "working", Activity: m.Activity, AlertSeverity: m.AlertSeverity}.said(m.Role, lang)
}
