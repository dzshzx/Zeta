package mobile

import (
	"cmp"
	"slices"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/client/sshlink"
	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/prompt"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/helper/tasks"
	"github.com/dzshzx/Zeta/helper/usage"
	"github.com/dzshzx/Zeta/hub"
	"github.com/dzshzx/Zeta/hub/chat"
	"github.com/dzshzx/Zeta/hub/chat/items"
	"github.com/dzshzx/Zeta/hub/locales"
	"github.com/egoist/mygo/i18n"
)

// State 是方法 state 的结果：界面要画的全部，字都已按界面语言出好。
type State struct {
	// Seq 是单调递增的状态序号，供增量拉取（state.delta）与全量对齐使用。
	Seq     uint64   `json:"seq"`
	Devices []Device `json:"devices"`
	// LocalName 是本机的自定义设备名（无本机 Debian 环境、Devices 里不含 local 时也供 Android 端读取），空时省略。
	LocalName string `json:"local_name,omitempty"`
	// Listed 是会话列表列的哪台设备，空是全部设备；Backend 是新对话开在哪台。
	Listed  string `json:"listed"`
	Backend string `json:"backend"`
	// Sessions 照所选的排序排好（置顶的不提前），界面照这个先后画、按置顶和 Session.Today 分组，不自己排；Problem 是没读成会话列表的原因。
	Sessions []Session `json:"sessions"`
	Problem  string    `json:"problem"`
	// Chat 是聊天页里的对话，没有时为 null。
	Chat *Chat `json:"chat"`
	// Side 是侧栏的其余部分（sessions.go）：排序、搜索、后台对话、提醒。
	Side Side `json:"side"`
	// Background 是订阅着的后台对话（bg.watch，watchconv.go），没订阅的时候省略。
	Background []Chat `json:"background,omitempty"`
}

// Device 是一台设备。
type Device struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	CustomName     string `json:"custom_name,omitempty"`
	Hostname       string `json:"hostname,omitempty"`
	Target         string `json:"target"`
	Home           string `json:"home"`
	DefaultCwd     string `json:"default_cwd,omitempty"`
	Off            bool   `json:"off"`
	HostKey        string `json:"host_key,omitempty"`
	Fingerprint    string `json:"fingerprint"`
	Via            string `json:"via,omitempty"`
	Key            string `json:"key,omitempty"`
	DefaultHarness string `json:"default_harness,omitempty"`
	Unavailable    string `json:"unavailable,omitempty"`
	// Harnesses 是这台的工具描述（连上过它的核心时是它下发的，否则是中枢编进去的），叫法已按界面语言说好（harnesses.go）
	Harnesses *[]sessionproto.HarnessInfo `json:"harnesses"`
}

// Session 是会话列表的一行。
type Session struct {
	Backend  string `json:"backend"`
	ID       string `json:"id"`
	Harness  string `json:"harness"`
	Title    string `json:"title"`
	Place    string `json:"place"`
	Updated  int64  `json:"updated"`
	Pinned   bool   `json:"pinned"`
	External bool   `json:"external"`
	Ended    bool   `json:"ended"`
	Archived bool   `json:"archived"`
	// Activity、Tasks 是行尾的状态（hub.Status，见 sessions.go 的 activityName）；Snippet 是搜索时内容里命中处的片段。
	Activity string `json:"activity"`
	Tasks    int    `json:"tasks"`
	Snippet  string `json:"snippet"`
	// Draft 是这个会话存着的没发出的草稿的一行预览（输入栏正跟着的那个不算），没有时为空。
	Draft string `json:"draft"`
	// 以下可选字段供 Android 会话列表展示与分组（零值省略，iOS 不用）。Today 是按时间排序时归「今天」那组（hub.SessionRow.Today），
	// Android 照它分「今天 / 更早」，不自己比时间。
	File        string `json:"file,omitempty"`
	Cwd         string `json:"cwd,omitempty"`
	Preview     string `json:"preview,omitempty"`
	PreviewCode string `json:"preview_code,omitempty"`
	Today       bool   `json:"today,omitempty"`
	SessionLink string `json:"session_link,omitempty"`
}

// Chat 是聊天页的样子。Items 是上次 state 以后条目的变化：Full 时第一项是整份，界面依次套上（同桌面版的 Take）。
type Chat struct {
	ConvID           string             `json:"conv_id,omitempty"`
	Backend          string             `json:"backend"`
	Session          string             `json:"session"`
	Harness          string             `json:"harness"`
	CanSwitchHarness bool               `json:"can_switch_harness"`
	Title            string             `json:"title"`
	Device           string             `json:"device"`
	Cwd              string             `json:"cwd"`
	Off              bool               `json:"off,omitempty"`
	Opening          bool               `json:"opening"`
	Problem          string             `json:"problem"`
	LinkProblem      string             `json:"link_problem"`
	Connected        bool               `json:"connected"`
	Busy             bool               `json:"busy"`
	Blocked          bool               `json:"blocked"`
	Status           string             `json:"status"`
	Model            string             `json:"model"`
	Earlier          int                `json:"earlier"`
	Prompts          []prompt.Prompt    `json:"prompts"`
	Items            []chat.ItemsChange `json:"items"`
	// Failed 是最近一次操作（发消息、停止、回应确认）没成的原因，交出去一次就清掉。
	Failed string `json:"failed"`
	// Tasks、Todos、Process 同 conv.state；Finished 是上次 state 以后答完的各轮的结局（通知用，tasks.go）。
	Tasks     []tasks.Task           `json:"tasks"`
	Todos     []Todo                 `json:"todos"`
	Artifacts []coreapi.ArtifactInfo `json:"artifacts"`
	Swarm     *ChatSwarm             `json:"swarm"`
	Process   bool                   `json:"process"`
	Finished  []string               `json:"finished"`
	// Composer 是输入栏（composer.go），对话还没打开成时为 null。
	Composer *Composer `json:"composer"`
	// 下面是聊天页的操作要的（chat 块）：现在能不能改写、分支（CanRewind）、正在剪会话、正在载入更早的；
	// 会话被别处占着时那边的样子（Occupant）、正在接管、上次没接管成的原因；回答里的网络图片是否不等点击就加载。
	CanRewind      bool                    `json:"can_rewind"`
	Rewinding      bool                    `json:"rewinding"`
	EarlierLoading bool                    `json:"earlier_loading"`
	Occupant       *sessionproto.Occupancy `json:"occupant"`
	Handing        bool                    `json:"handing"`
	HandoffProblem string                  `json:"handoff_problem"`
	AutoImages     bool                    `json:"auto_images"`
	// SessionLink 是「更多」菜单里「复制会话链接」放进剪贴板的文字（hub.ChatLink），还没有会话号时省略，菜单不显示这一项。
	SessionLink string `json:"session_link,omitempty"`
	// 以下可选字段供 Android 端直接投射到现有 Conversation 状态（零值省略，保持 iOS 协议与契约样例兼容）。
	Key              string            `json:"key,omitempty"`
	LoadingHistory   bool              `json:"loading_history,omitempty"`
	ChosenModel      string            `json:"chosen_model,omitempty"`
	ModelFromSession bool              `json:"model_from_session,omitempty"`
	ConvMode         *chat.Mode        `json:"conv_mode,omitempty"`
	Commands         []chat.Command    `json:"commands,omitempty"`
	RawUsage         *usage.Usage      `json:"raw_usage,omitempty"`
	LastActivity     int64             `json:"last_activity,omitempty"`
	RawQueued        []coreapi.Message `json:"raw_queued,omitempty"`
	// Recalled 是撤回放回输入框、还没取走的那条：Android 经 chat.take_recalled 取进自己的输入框，iOS 经 composer.take_recalled 取进中枢输入栏。
	Recalled *coreapi.Message `json:"recalled,omitempty"`

	// delta 为真表示本 Chat 作为非全量 state.delta 发出（MarshalJSON 按 omit 显式写出未省略的大字段，即便为空也输出 [] / null）；
	// omit 记录因未变化而省略编码的大字段位掩码；全量快照与对外结构体中两者始终为零值。
	delta bool
	omit  chatOmit
}

func (c *Core) device(x sshlink.Host) Device {
	h := c.hub
	return Device{
		ID:             x.ID,
		Name:           x.Name(),
		CustomName:     x.CustomName,
		Hostname:       x.Hostname,
		Target:         x.Target,
		Home:           x.Home,
		DefaultCwd:     x.DefaultCwd,
		Off:            x.Off,
		HostKey:        x.HostKey,
		Fingerprint:    x.Fingerprint(),
		Via:            x.Via,
		Key:            x.Key,
		DefaultHarness: h.DefaultHarness(x.ID),
		Unavailable:    h.Unavailable(x.ID),
		Harnesses:      c.harnesses(x.ID),
	}
}

func (c *Core) state() State {
	h := c.hub
	locale := i18n.Locale()
	st := State{
		Seq:       c.seq.Load(),
		LocalName: h.Settings().LocalName(),
		Backend:   h.Backend(),
		Problem:   h.Problem(),
		Devices:   []Device{},
		Sessions:  []Session{},
	}
	if !h.AllHosts() {
		st.Listed = h.Backend()
	}
	for _, x := range h.Hosts() {
		st.Devices = append(st.Devices, c.device(x))
	}
	c.forgetRemovedHarnesses()
	var current hostlink.Session
	var local hub.Local
	ch := c.comp().sync()
	if ch != nil {
		current = ch.Session
		if ch.Conv != nil {
			local = hub.LocalFromState(ch.Conv.State())
		}
	}
	rows := h.SessionRows(c.Now(), current, local, locale, func(id string) string {
		draft, _ := c.comp().rowDraft(id)
		return draft
	})
	for _, r := range rows {
		st.Sessions = append(st.Sessions, Session{
			Backend:     r.Backend,
			ID:          r.ID,
			Harness:     r.Harness,
			Title:       r.Title,
			Place:       r.Place,
			Updated:     r.Updated,
			Pinned:      r.Pinned,
			External:    r.External,
			Ended:       r.Ended,
			Archived:    r.Archived,
			Activity:    r.Activity,
			Tasks:       r.Tasks,
			Snippet:     r.Snippet,
			Draft:       r.Draft,
			File:        r.Session.File,
			Cwd:         r.Session.Cwd,
			Preview:     r.Session.Preview,
			PreviewCode: r.Session.PreviewCode,
			Today:       r.Today,
			SessionLink: h.RowLink(r.Session),
		})
	}
	st.Side = c.side()
	st.Chat = c.chatState(locale)
	c.fillComposer(st.Chat, ch, locale)
	st.Background = c.backgroundState(locale)
	return st
}

func (c *Core) chatState(locale string) *Chat {
	h := c.hub
	ch := h.Chat()
	if ch == nil {
		c.shown = nil
		return nil
	}
	out := &Chat{ConvID: h.ChatConvID(), Backend: ch.Backend, Session: ch.Session.ID, Harness: ch.Harness(),
		Title: hub.SessionLabel(ch.Session, locale), Device: h.Name(ch.Backend),
		Cwd: ch.Session.Cwd, Off: h.Off(ch.Backend), Opening: ch.Opening, Problem: cmp.Or(locales.ErrorText(ch.Problem), locales.ErrorText(ch.CwdProblem)),
		LinkProblem: h.ChatLinkProblem(), Prompts: []prompt.Prompt{}, Items: []chat.ItemsChange{}, Failed: c.problem}
	out.Handing, out.HandoffProblem = ch.Handoff.Handing, locales.ErrorText(ch.Handoff.Problem)
	out.AutoImages = h.Settings().AutoLoadRemoteImages()
	out.SessionLink = h.ChatLink(ch)
	c.problem = ""
	if ch.Conv == nil {
		c.shown = nil
		out.Items = []chat.ItemsChange{{Full: true, Items: []items.Item{}}}
		return out
	}
	var u chat.Update
	if c.shown != ch.Conv {
		c.shown = ch.Conv
		u = ch.Conv.TakeAll()
	} else {
		u = ch.Conv.Take()
	}
	c.fillConv(out, ch.Conv, u, locale)
	out.CanSwitchHarness = ch.Session.ID == "" && u.State.CanSwitchHarness() && ch.Conv.CanSwitchHarness()
	return out
}

// fillConv 把对话 conv 此刻的状态和取走的变化 u 填进 out（聊天窗格里的对话和订阅着的后台对话共用）。
func (c *Core) fillConv(out *Chat, conv *chat.Conversation, u chat.Update, locale string) {
	c.chatExtras(out, u, locale)
	s := u.State
	out.Harness = sessionproto.NormalizeHarness(s.Harness)
	out.Artifacts = s.Artifacts
	if out.Artifacts == nil {
		out.Artifacts = []coreapi.ArtifactInfo{}
	}
	if s.Swarm != nil && len(s.Swarm.Members) > 0 {
		out.Swarm = chatSwarm(s.Swarm, locale, c.modelLists(out.Backend, s)...)
	} else {
		out.Swarm = chatSwarm(s.Swarm, locale)
	}
	out.Session = cmp.Or(s.Session, out.Session)
	out.Title = cmp.Or(s.Title, out.Title)
	if out.Title == "" {
		out.Title = locales.ChatNewTitle()
	}
	out.Cwd = cmp.Or(s.Cwd, out.Cwd)
	out.Connected, out.Busy, out.Blocked, out.Earlier = u.Connected, conv.Busy(), s.Blocked, s.Earlier
	out.Status = s.StatusIn(locale)
	out.Model = s.ReportedModel
	out.CanRewind, out.Rewinding, out.EarlierLoading, out.Occupant = s.CanRewind, s.Rewinding, s.EarlierLoading, s.Occupant
	fillAndroidChatFields(out, s)
	if s.Prompts != nil {
		out.Prompts = promptsSaid(s.Prompts, locale)
	}
	for _, change := range u.Items {
		if len(change.Items) > 0 {
			change.Items = said(change.Items, locale)
		}
		out.Items = append(out.Items, change)
	}
}

func fillAndroidChatFields(out *Chat, s chat.State) {
	out.Key = s.Key
	out.LoadingHistory = s.LoadingHistory
	if s.Model != nil {
		out.ChosenModel = *s.Model
	} else if out.Session != "" {
		out.ModelFromSession = true
	}
	if s.Mode.User != "" || s.Mode.Process != "" {
		m := s.Mode
		out.ConvMode = &m
	}
	out.Commands, out.RawQueued = s.Commands, s.Queued // 都是 omitempty，空的不出现
	if hasUsageData(s.Usage) {
		u := s.Usage
		out.RawUsage = &u
	}
	out.LastActivity = s.LastActivity
	out.Recalled = s.Recalled
}

func hasUsageData(u usage.Usage) bool {
	return u.ContextTokens != nil || u.ContextWindow != nil || u.Model != "" ||
		len(u.Turns) > 0 || u.Compactions > 0 || u.AppliedEffort != "" ||
		u.Total.Total() > 0 || u.TotalCost != nil
}

// said 把条目里核心按种类码写的字（提示、工具结果、工具调用的标题）换成界面语言说的，界面只管显示 text、result、title。改的是副本。
func said(list []items.Item, locale string) []items.Item {
	out := slices.Clone(list)
	for i := range out {
		it := &out[i]
		it.Text = it.Said(locale)
		if len(it.Steps) > 0 {
			it.Steps = slices.Clone(it.Steps)
			for j := range it.Steps {
				s := &it.Steps[j]
				s.Result = s.ResultSaid(locale)
				s.Title = s.TitleSaid(locale)
			}
		}
	}
	return out
}
