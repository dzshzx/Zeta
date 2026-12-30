package conv

import (
	"encoding/json"
	"sync"

	"github.com/dzshzx/Zeta/helper/bridgeproto"
	"github.com/dzshzx/Zeta/helper/host"
	"github.com/dzshzx/Zeta/helper/locales"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/helper/tasks"
)

// 核心起来时接回还在干活的托管进程：上一个核心崩溃、被结束，或升级换了核心时，host-run 托管的进程还在跑（它和核心不是父子关系）。
// 在回答、等确认、有后台任务的接上（没人拿着，跑完闲够了照常放开）；闲着的不动，看门狗按闲置超时收掉它，
// 这之前有人打开那个会话发消息时 host.Manager.Start 按会话号找到它，照常接回同一个进程。

// Hosted 是核心扫到的一个托管进程（helper/hosts.go 的 hostedProcesses）。
type Hosted struct {
	Key     string `json:"key"`
	Cwd     string `json:"cwd"`
	Title   string `json:"title"`
	Harness string `json:"harness"`
	Session string `json:"session"`
	File    string `json:"file"`
	// Lines 是输出日志已有的行数，接上时从下一行读起
	Lines int  `json:"lines"`
	Busy  bool `json:"busy"`
	// Pending 是还在等用户回应的 control_request 行（原样），按到达顺序
	Pending []json.RawMessage `json:"pending"`
	Mode    string            `json:"mode"`
	// UserMode 是用户在这个对话里的权限模式（核心记在托管目录的 user_mode，经 Deps.Host.UpdateMeta）；没记过时为空
	UserMode string `json:"user_mode"`
	// UserEffort 是用户在这个对话里显式覆盖的思考强度（核心记在托管目录的 user_effort）；未覆盖时为空
	UserEffort string `json:"user_effort"`
	// AllowAll 是 Antigravity 对话的本对话全部放行开没开（核心记在托管目录的 allow_all，经 Deps.Host.UpdateMeta）；没记过时为假
	AllowAll bool `json:"allow_all"`
	// Tasks 是还在跑的后台任务数；TaskEvents 是它们的事件（task_started、最后一条 background_tasks_changed、最近的 task_progress）
	Tasks      int              `json:"tasks"`
	TaskEvents []host.TaskEvent `json:"task_events"`
}

// Active：在回答、等确认或有后台任务，和 Conversation.active 同一口径。这一轮结束了但后台任务还在跑的也算，否则结束它会把任务一起杀掉。
func (h Hosted) Active() bool { return h.Busy || len(h.Pending) > 0 || h.Tasks > 0 }

// Adopt 处理扫到的托管进程：已经接着的、闲着的不动，在干活的接上。
func (m *Manager) Adopt(hosted []Hosted) {
	activeDeleg := m.indexActiveDelegations()
	for _, h := range hosted {
		if m.attached(h.Key) || !h.Active() {
			continue
		}
		m.mu.Lock()
		if h.Session != "" && m.bySession[h.Session] != nil {
			m.mu.Unlock()
			continue
		}
		spec := Spec{Session: h.Session, File: h.File, Cwd: h.Cwd, Title: h.Title, Harness: h.Harness, attach: &h}
		if task, ok := activeDeleg.match(h); ok {
			applyDelegatedSpec(&spec, task, h.Busy, h.Tasks)
		}
		m.registerConvLocked(spec)
		m.mu.Unlock()
	}
	m.adoptDelegatedTasks(hosted)
}

func (m *Manager) attached(key string) bool {
	m.mu.Lock()
	all := make([]*Conversation, 0, len(m.all))
	for c := range m.all {
		all = append(all, c)
	}
	m.mu.Unlock()
	for _, c := range all {
		v, _ := c.Call(func() (any, error) { return c.proc != nil && c.proc.link.Key() == key, nil })
		if v == true {
			return true
		}
	}
	return false
}

func (c *Conversation) adopt(h *Hosted) {
	c.busy = h.Busy
	c.turnActive = h.Busy
	c.turnStartedAt = 0 // 接回时这一轮早已开始，开始时刻不知道
	c.backgroundTasks = h.Tasks
	if h.Busy && c.tool().LiveUsage != nil {
		c.usage.SetLedgerBusy(true)
	}
	now := c.deps.now()
	c.lastActivity = now
	for _, ev := range h.TaskEvents {
		f, body, err := bridgeproto.DecodeLenientNoPayload(ev.Raw)
		if err != nil {
			continue
		}
		if ts, ok := body.(bridgeproto.TaskStartedBody); ok && (ev.Tool != nil || ev.At != 0) {
			meta := tasks.StartMeta{At: ev.At}
			if ev.Tool != nil {
				meta.ToolName = ev.Tool.Name
				meta.ToolInput = ev.Tool.Input
			}
			c.tasks.ObserveTaskStarted(f, ts, now, meta)
		} else {
			c.tasks.ObserveBusFrame(f, body, now)
		}
		c.subagents.observeBus(f, body)
	}
	// 进程现在的模式可能是后台运行的，用户的另记在托管目录的 meta.json 里
	c.modes.process = c.modes.normalize(h.Mode)
	_, c.modes.retired = c.def().Info().ModeAliases[h.Mode]
	c.modes.user = c.modes.normalize(h.UserMode)
	if sessionproto.ValidEffort(c.harness, h.UserEffort) {
		c.effort = h.UserEffort
	}
	// 托管目录记的是用户的开关；进程的可能被后台运行切成了别的，记成未知，用户或后台运行的下一条照它自己的开关发 set_allow_all
	c.allow.user, c.allow.process, c.allow.processUnknown = h.AllowAll, h.AllowAll, true
	c.syncedMeta.key = h.Key
	c.syncedMeta.title = h.Title
	c.syncedMeta.userMode = h.UserMode
	c.syncedMeta.userEffort = c.effort
	c.syncedMeta.allowAll = h.AllowAll
	c.syncedMeta.valid = true
	if h.File != "" {
		c.attachAfterHistory = h
		return
	}
	c.do(func() { c.attach(h) })
}

func (c *Conversation) attach(h *Hosted) {
	p := newProcess(c.harness)
	link, err := c.deps.Host.Attach(h.Key, h.Lines+1)
	if err != nil {
		c.endTurnState()
		c.r.AddNoticeMsg(locales.M("noticeReattachFailed", "reason", locales.ErrArg(err)), true)
		c.changed()
		return
	}
	p.link = link
	p.events = link.Events()
	c.proc = p
	c.processStarted(p)
	// 若历史异步加载期间用户调整或清空了显式思考强度，附着完成后立即补发给已运行进程
	if c.effort != h.UserEffort {
		p.request(effortSettingsControl(c.effort), nil)
		c.querySettings(p)
	}
	for _, line := range h.Pending {
		c.receive(p, line)
	}
	c.changed()
}

// Release 交班时用：停止清扫定时器、关掉每个对话到托管进程的连接（进程照跑，新核心起来时接回在干活的），关掉全部对话并收齐后台任务。
func (m *Manager) Release() {
	m.bgMu.Lock()
	m.released.Store(true)
	m.bgClosing = true
	m.bgMu.Unlock()
	m.mu.Lock()
	all := make([]*Conversation, 0, len(m.all))
	for c := range m.all {
		all = append(all, c)
	}
	clear(m.all)
	clear(m.bySession)
	clear(m.idleWatches)
	m.mu.Unlock()
	// 摘除活跃索引后立即关闭 releaseCh，让在途 m.runBg 等待（如 DeliverPeer 等待投递回执）立刻退出，
	// 且不再有并发调用通过 bySession 向即将关闭的对话派发新消息或回写 idleWatches。
	m.releaseOnce.Do(func() {
		if m.releaseCh != nil {
			close(m.releaseCh)
		}
	})
	m.stopSweeper()
	m.delegMu.Lock()
	for _, ad := range m.activeDelegations {
		if ad != nil && ad.timer != nil {
			ad.timer.Stop()
			ad.timer = nil
		}
	}
	clear(m.activeDelegations)
	m.delegMu.Unlock()
	// 并发释放各对话及其后台读取协程，避免多对话同时打开时等待时间按对话数线性叠加。
	var releaseWG sync.WaitGroup
	for _, c := range all {
		releaseWG.Add(1)
		go func(conv *Conversation) {
			defer releaseWG.Done()
			_, _ = conv.Call(func() (any, error) {
				conv.persistPeerStateOnHandover()
				if conv.proc != nil {
					conv.proc.failUnacked(errPeerDeliveryUnverified)
					conv.proc.link.Leave()
					conv.proc = nil
				}
				return nil, nil
			})
			conv.close()
			conv.bg.Wait()
		}(c)
	}
	releaseWG.Wait()
	m.bgWG.Wait()
}
