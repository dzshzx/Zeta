package conv

import (
	"context"
	"encoding/json"
	"time"

	"github.com/dzshzx/Zeta/helper/accounts"
	"github.com/dzshzx/Zeta/helper/bridgeproto"
	"github.com/dzshzx/Zeta/helper/host"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/helper/usage"
)

// ReadStateHooks 把回合结束水位与历史已读水位接到主机级 read_state.json 存储。
type ReadStateHooks struct {
	Get              func(session string) sessionproto.ReadStateEntry
	RecordTurnFinish func(session string, nowMs int64, outcome, preview string) (sessionproto.ReadStateEntry, bool)
}

// Deps 是对话用到的外部部件：收拢为托管进程运行时（Host）、会话存储（Store）、会话协调（Coord）、
// 轮询配置（Poll）、各工具在这台主机上的部件（Harnesses）与时钟（Now）。
// 核心进程里接上真的，测试里按需只填关心的端口字段；未填的回调按无操作兜底。
type Deps struct {
	Host      HostRuntime
	Store     SessionStore
	Coord     SessionCoord
	Poll      PollConfig
	ReadState ReadStateHooks
	// Settings 读取当前主机核心设置（默认 CLI、自动标题、默认目录、闲置超时）；为 nil 时按默认值。
	Settings  func() sessionproto.CoreSettings
	Harnesses map[string]*Harness
	// PublishDelay 是前台流式攒批推送间隔；<=0 时回退默认 publishDelay（100ms）。
	PublishDelay time.Duration
	// Now 是现在的时刻，测试里换成假的；不给时用 time.Now
	Now func() time.Time
}

// HostRuntime 是对话背后托管进程的运行时端口：起停/附着托管进程、原子更新元信息与定位输出日志。
type HostRuntime struct {
	// Start 起一个 CLI 进程并接上（host-run）；事件经返回的 Link.Events() 按到达顺序交回。
	Start func(host.StartOptions) (Link, error)
	// Attach 接上一个已在跑的托管进程（host-run），从输出日志的第 from 行（从 1 起）读起。
	Attach func(key string, from int) (Link, error)
	// EndHosted 结束本包托管、正跑着会话 session 的进程，不等它退出，返回有没有这样的进程。
	// 对话没接着进程时结束会话用（conv.end）；可以是 nil，那时只结束对话接着的进程。
	EndHosted func(session string) bool
	// Running 是本包托管、正跑着会话 session 的进程的元信息；没有这样的进程时返回 false。可以是 nil，那时当没有。
	Running func(session string) (host.Meta, bool)
	// UpdateMeta 原子更新托管进程 key 的元信息（能改的见 host.MetaPatch），经 host.sock 一次写入文件。可以是 nil。
	UpdateMeta func(key string, patch host.MetaPatch) error
	// OutputPath 是托管标识 key 的进程的输出日志（托管目录里 host-run 写的 out.jsonl）；可以是 nil。
	OutputPath func(key string) string
}

// SessionStore 是对话用到的会话存储端口：历史、子代理、会话文件定位、改名、取图、已有标题与主机缓存。
type SessionStore struct {
	// History 读一段会话历史（最新一页，或往上翻时更早的一页）。
	History func(HistoryRequest) (HistoryResult, error)
	// Subagent 增量读一段子代理记录（子代理查看页）。
	Subagent func(SubagentRequest) (SubagentResult, error)
	// SessionFile 是会话号 session 的会话记录（几份时取最新的），没有时为空；可以是 nil。
	SessionFile func(session string) string
	// SessionHarness 认已有会话属于哪个工具（返回工具名）：有会话记录 file 时按记录认，没有时按会话号 session；
	// 可以是 nil，那时按默认的工具。
	SessionHarness func(session, file string) string
	// Rename 给会话记录 file 改名（追加一行 custom-title），返回实际写下的标题；可以是 nil。
	Rename func(file, title string) (string, error)
	// SessionTitle 轻量读取会话记录 file 当前的正式标题及是否来自用户手动改名（不扫正文），用于外部改名后解锁刷新；可以是 nil。
	SessionTitle func(file string) (title string, custom bool)
	// SessionImage 取回会话记录 file 里位置 ref 的一张图（同 sessions.image），重新生成时原样重发用；可以是 nil，那时会话记录里的图发不了。
	SessionImage func(file, ref string) (Image, error)
	// SessionTitles 是这台主机上工作目录 cwd 里已有会话的标题，分支起标题时避开重名；可以是 nil。
	SessionTitles func(cwd string) []string
	// Windows 是这台主机上学到的各模型的上下文窗口（用量条用），几个对话共用；可以是 nil。
	Windows *usage.Windows
	// Efforts 按会话号持久化的显式思考强度覆盖表（区别于历史记录里工具实际运行的默认档位）；可以是 nil。
	Efforts *EffortStore
	// PeerLedger 跨对话互通的持久化投递台账（防伪造信封、卡片跳转、待打开队列与本对话始终放行）；可以是 nil。
	PeerLedger *PeerLedger
	// Delegations 跨工具只读委派子会话的持久化执行与回传台账；可以是 nil（退回内存运行）。
	Delegations *DelegationStore
	// Commands 记着这台主机上各工作目录最近一次拿到的斜杠命令，还没起进程时打开对话也给得出来；可以是 nil。
	Commands *CommandStore
	// Home 是这台主机的用户家目录，用于回答内 Markdown 图片路径的 ~/ 展开；为空时保留 ~/。
	Home string
	// FileVersion 查询主机本地文件路径的版本串（mtime_ns-size，供回答内 Markdown 图片刷新缓存）；可以是 nil。
	FileVersion func(path string) string
	// FullToolResult 从原始会话记录按 stepID 回读完整工具输出（施加 maxBytes / maxLines 硬护栏）；可以是 nil。
	FullToolResult func(file, stepID string, maxBytes, maxLines int) (text string, totalLines, totalBytes int, truncated, found bool, err error)
	// CompactionSummary 按唯一锚点从原始会话记录回读压缩摘要 Markdown（不超过 maxBytes 字节）；可以是 nil。
	CompactionSummary func(file, boundaryAnchor, summaryAnchor string, maxBytes int) (summary string, available, truncated bool, err error)
}

// PathOccupant 描述一个工作目录等于或位于目标路径之下的存活进程占用项。
type PathOccupant struct {
	PID       int
	Harness   string
	Session   string
	Cwd       string
	Status    string
	OwnHost   bool
	Delegated bool
	Shared    bool
}

// SessionCoord 是对话与主机外部协调的端口：外部占用查询、交接、客户端设备与语言、手机取消及同机对等会话解析。
type SessionCoord struct {
	// Occupant 查 Zeta 之外有没有进程占着会话 session；可以是 nil，那时当没人占着。
	Occupant func(session string) sessionproto.Occupancy
	// PathOccupants 查工作目录等于或位于 path 之下的存活会话持有者（供可写委派 worktree 占用校验）；可以是 nil。
	PathOccupants func(path string) []PathOccupant
	// Handoff 把会话 session 从别处接过来，要等那边退出；可以是 nil，那时当已交出来。
	Handoff func(session string) sessionproto.Handoff
	// HandoffContext 同 Handoff，支持随 ctx 取消中断等待；未提供时回退到 Handoff。
	HandoffContext func(ctx context.Context, session string) (sessionproto.Handoff, error)
	// ClientDevice 是客户端 client 是哪台设备（按它的 core.client 定），没报过时是零值；可以是 nil。
	ClientDevice func(client int) Device
	// ClientLang 是客户端 client 界面的语言（core.client 报的 lang，没报过时为空）：会存下来的字（分支标题、新对话的临时标题）
	// 按发起操作的那个客户端的语言写；可以是 nil，那时用源语言。
	ClientLang func(client int) string
	// PhoneCancel：当前回合被打断或插话，通知主机级手机提供端取消挂起等待；可以是 nil。
	PhoneCancel func(ev PhoneHostEvent)
	// PhoneSupplement：回答进行中用户补充一句（非打断发送），优雅中止同会话活跃 run_gui_task 回交主 Agent；可以是 nil。
	PhoneSupplement func(ev PhoneHostEvent) bool
	// PhoneTaskOutput：读取指定对话活跃 run_gui_task 的托管步进日志；无活跃任务时 ok 为 false。可以是 nil。
	PhoneTaskOutput func(convKey string) (string, bool)
}

// PollConfig 是磁盘状态轮询间隔配置；各项 <=0 时使用默认值，测试里可调短。
type PollConfig struct {
	// Swarm 是有活跃进程或客户端观察者时低频刷新磁盘 swarm 状态的间隔。
	Swarm time.Duration
	// SwarmWatch 是有客户端通过 conv.swarm 订阅看板时的刷新间隔；<=0 时回落到 Swarm 或默认值。
	SwarmWatch time.Duration
	// SwarmIdle 是有客户端拿着、却没有成员在干活、协调者也没在回答时的刷新间隔。
	SwarmIdle time.Duration
	// AgentTree 是有活跃进程或客户端观察者时低频刷新磁盘执行树的间隔。
	AgentTree time.Duration
	// AgentTreeWatch 是有客户端通过 conv.agent_tree 订阅执行树看板时的刷新间隔；<=0 时回落到 AgentTree 或默认值。
	AgentTreeWatch time.Duration
	// AgentTreeIdle 是外部占用或闲置状态下的执行树刷新间隔。
	AgentTreeIdle time.Duration
	// LiveUsage 是活跃会话轮询磁盘实时用量（主会话进行中步数与子代理 / swarm 成员）的间隔。
	LiveUsage time.Duration
}

// Harness 是一种工具在这台主机上给对话的部件（核心里由 helper/harness.go 的实现给）。对话按自己的工具取（Conversation.tool），
// 不按名字分支：某一样为 nil 就是这种工具没有它，入口照样能调，答「没有」。不依赖主机的（能做什么、进程怎么起）在
// helper/harnessdef（Conversation.def）。
type Harness struct {
	// DefaultMode 是这种工具设置里新对话的默认权限模式，没设时为空或这种工具的默认
	DefaultMode func() string
	// AutoApproves 说权限模式 mode 合上这种工具现在的设置（或桥接上报的生效配置 configPerms 与元数据 meta），会不会不经人过目就放行；
	// nil 时只看模式本身（harnessdef.IsAutoApproveMode）
	AutoApproves func(mode string, configPerms map[string]string, meta *bridgeproto.ConfigPermissionsMeta) bool
	// DefaultSpeed 是这种工具设置里新对话的默认速度档，没设时为空；没有速度档的工具为 nil
	DefaultSpeed func() string
	// Quota 收下这种工具给的这台主机的订阅额度（核心里接到额度存储，quota.get 读的那份）：输出里的强类型 rate_limit、
	// 起进程时顺便问的 get_usage。nil 时这些不管，起进程时也不问额度
	Quota Quota
	// QueryQuota 不经对话进程、由核心直接问一次订阅额度（conv.quota 在还没起进程时用）；无登录时返回 nil, nil
	QueryQuota func() (*accounts.Snapshot, error)
	// AllowAllLocked：设置里已经全部放行，各对话的「本对话全部放行」开着且关不掉；进程还没报时用它
	AllowAllLocked func() bool
	// Artifacts 列出会话 session 的可见产物；ReadArtifact 读其中一份的正文
	Artifacts    func(session string) []sessionproto.ArtifactInfo
	ReadArtifact func(session, name, cwd, home string) (sessionproto.ArtifactContent, error)
	// Swarm 读会话 session 磁盘上的协同工作板，没有工作板时返回 nil
	Swarm func(session string) *sessionproto.SwarmSnapshot
	// AgentTree 读会话 session 磁盘上的多代理执行树快照（includeMessages 为假时跳过常规消息正文与已读位）；无子节点时返回 nil
	AgentTree func(session string, includeMessages bool) *sessionproto.AgentTreeSnapshot
	// ReadAgentTreeMessage 校验 nodeID 归属 sessions 后按需读取单条执行树消息全文
	ReadAgentTreeMessage func(sessions []string, nodeID, messageID string) (sessionproto.AgentTreeMessageContent, error)
	// LiveUsage 读会话 session 磁盘上的完整会话账本快照（主会话各轮与后代子会话 / swarm 成员）；不支持时为 nil
	LiveUsage func(session string) *usage.LedgerSnapshot
	// CachedModels 是这种工具在磁盘缓存里记着的模型清单（同 initialize.models 的 JSON 数组）；还没起进程时打开对话先带上，起了进程换成它报的。可以是 nil
	CachedModels func() json.RawMessage
}

// Quota 是订阅额度的去处，几个对话共用一份。方法在各对话自己的 goroutine 上调用，几个对话可能同时调。
type Quota interface {
	// RateLimit 收下总线传来的强类型限流事件。
	RateLimit(ev bridgeproto.RateLimitBody)
	// ClaimQuery：刚起或刚接上进程，要不要顺便问一次 get_usage；返回 true 时算作问过了。
	// 由它定多久问一次（取额度的接口会限流），对话只管问。
	ClaimQuery() bool
	// QueryDropped：ClaimQuery 答了 true 的那次没等到应答，进程的连接先结束了；这次不算问过。
	QueryDropped()
	// Usage 收下一次强类型订阅额度快照。
	Usage(snap accounts.Snapshot)
	// Subscribed 是这台主机有订阅额度可问：在用中转（非账号目标）或在用的登录已经结束时为假，conv.quota 不问。
	Subscribed() bool
	// NotifyChanged 通知订阅端重读并推送最新的额度或登录失效状态。
	NotifyChanged()
}

// Link 是和一个托管进程的连接（*host.Link 直接满足此接口）。
type Link interface {
	// Send 写一行进 CLI 的标准输入；接上之前写的存着，接上后按序写；连接已关闭时返回错误。
	Send(line []byte) error
	// SendTracked 写一行带确认序号的消息；host-run 写入子进程标准输入后经 Events() 回推 host.InputAck。
	SendTracked(line []byte) (uint64, error)
	// Stop 结束进程（等于终端里 /exit）；Leave 只关掉这条连接、不动进程：没有别的一方接着、又闲着时，
	// 看门狗过这台主机设的闲置时长后收掉它（docs/core.md「协议兼容性」的 system.settings）。都立即返回，之后不再投递事件。
	Stop() <-chan struct{}
	Leave()
	// Key 是托管标识：接上本包现成的进程时换成那个进程的。
	Key() string
	// Events 返回按到达顺序投递的托管事件通道（host.Attached、host.Line、host.InputAck、host.Exit）。
	Events() <-chan host.Event
}

func (d Deps) now() int64 {
	if d.Now != nil {
		return d.Now().UnixMilli()
	}
	return time.Now().UnixMilli()
}

func (d Deps) coreSettings() sessionproto.CoreSettings {
	if d.Settings != nil {
		return d.Settings()
	}
	return sessionproto.DefaultCoreSettings("")
}

func (d Deps) readStateTurnEnd(session string) int64 {
	if session == "" || d.ReadState.Get == nil {
		return 0
	}
	return d.ReadState.Get(session).TurnEnd
}

func (s SessionStore) sessionFile(session string) string {
	if session == "" || s.SessionFile == nil {
		return ""
	}
	return s.SessionFile(session)
}

func (sc SessionCoord) deviceOf(client int) Device {
	if sc.ClientDevice == nil {
		return Device{}
	}
	return sc.ClientDevice(client)
}

func (sc SessionCoord) langOf(client int) string {
	if sc.ClientLang == nil {
		return ""
	}
	return sc.ClientLang(client)
}
