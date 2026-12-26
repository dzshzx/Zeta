package conv

import (
	"encoding/json"
	"maps"
	"strings"

	"github.com/dzshzx/Zeta/helper/tasks"
	"github.com/dzshzx/Zeta/helper/transcript"
)

// PhoneBinding 是核心里当前绑定了某个托管进程的对话快照，供手机工具中转识别归属并拦截本回合被禁用的工具。
type PhoneBinding struct {
	ConvKey   string
	HostKey   string
	SessionID string
	Harness   string
	MessageID string // 对话最近一条回复消息号，随 phone.call 惰性带给手机提供端推进控件编号
	Conv      string // 仅当指定提供端客户端同时持有该对话时非空
	DeniedAll bool
	Denied    map[string]bool
}

// IsDenied 报告本回合是否禁止调用指定的手机工具（短名，如 create_scheduled_task）。
func (b PhoneBinding) IsDenied(tool string) bool {
	if b.DeniedAll {
		return true
	}
	return b.Denied[tool]
}

// PhoneHostEvent 是核心向手机提供端发出的主机级取消事件负载。
type PhoneHostEvent struct {
	ConvKey   string
	HostKey   string
	SessionID string
	Harness   string
	Holders   map[int]string
}

func (c *Conversation) currentHostKey() string {
	if c.proc != nil {
		return c.proc.link.Key()
	}
	if c.attachAfterHistory != nil {
		return c.attachAfterHistory.Key
	}
	return ""
}

func (c *Conversation) phoneHostEvent() PhoneHostEvent {
	return PhoneHostEvent{
		ConvKey:   c.ID,
		HostKey:   c.currentHostKey(),
		SessionID: c.session,
		Harness:   c.harness,
		Holders:   maps.Clone(c.holders),
	}
}

func (c *Conversation) setPhoneDenied(rules json.RawMessage) {
	c.deniedAllPhone, c.deniedPhone = ParseDeniedPhoneRules(rules)
	c.deniedAllPeer, c.deniedPeer = ParseDeniedPeerRules(rules)
}

var (
	peerAllRules = map[string]bool{
		"mcp__zeta-peers": true, "mcp__zeta-peers__*": true,
		"mcp__zeta_peers": true, "mcp__zeta_peers__*": true,
		"mcp(zeta-peers)": true, "mcp(zeta-peers/*)": true,
		"mcp(zeta_peers)": true, "mcp(zeta_peers/*)": true,
	}
	peerParenPrefixes = []string{"mcp(zeta-peers/", "mcp(zeta_peers/"}

	phoneAllRules = map[string]bool{
		"mcp__zeta-phone-use": true, "mcp__zeta-phone-use__*": true,
		"mcp__zeta_phone_use": true, "mcp__zeta_phone_use__*": true,
		"mcp__phone": true, "mcp__phone__*": true,
		"mcp(zeta-phone-use)": true, "mcp(zeta-phone-use/*)": true,
		"mcp(zeta_phone_use)": true, "mcp(zeta_phone_use/*)": true,
		"mcp(phone)": true, "mcp(phone/*)": true,
	}
	phoneParenPrefixes = []string{"mcp(zeta-phone-use/", "mcp(zeta_phone_use/", "mcp(phone/"}
)

// ParseDeniedPeerRules 从 conv.send 的 rules（{"deny":[...]}）里提取被禁用的跨对话互通工具集合。
func ParseDeniedPeerRules(raw json.RawMessage) (all bool, tools map[string]bool) {
	return parseDeniedMcpRules(raw, peerAllRules, peerParenPrefixes, transcript.PeerToolSuffix)
}

// ParseDeniedPhoneRules 从 conv.send 的 rules（{"deny":[...]}）里提取被禁用的手机工具集合。
// 支持 mcp__zeta-phone-use__<name>、mcp__zeta_phone_use__<name>、mcp__phone__<name>、
// mcp(zeta-phone-use/<name>)、mcp(phone/<name>) 及整服通配规则。
func ParseDeniedPhoneRules(raw json.RawMessage) (all bool, tools map[string]bool) {
	return parseDeniedMcpRules(raw, phoneAllRules, phoneParenPrefixes, transcript.PhoneToolSuffix)
}

func parseDeniedMcpRules(
	raw json.RawMessage,
	allRules map[string]bool,
	parenPrefixes []string,
	suffixFn func(string) (string, bool),
) (all bool, tools map[string]bool) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return false, nil
	}
	var payload struct {
		Deny []string `json:"deny"`
	}
	if json.Unmarshal(raw, &payload) != nil || len(payload.Deny) == 0 {
		return false, nil
	}
	for _, rule := range payload.Deny {
		s := strings.TrimSpace(rule)
		if s == "" {
			continue
		}
		if allRules[s] {
			return true, nil
		}
		if name, ok := extractMcpToolRule(s, parenPrefixes, suffixFn); ok {
			if tools == nil {
				tools = map[string]bool{}
			}
			tools[name] = true
		}
	}
	return false, tools
}

func extractMcpToolRule(s string, parenPrefixes []string, suffixFn func(string) (string, bool)) (string, bool) {
	if name, ok := suffixFn(s); ok && !strings.Contains(name, "*") {
		return name, true
	}
	for _, prefix := range parenPrefixes {
		if rest, ok := strings.CutPrefix(s, prefix); ok {
			if name, ok2 := strings.CutSuffix(rest, ")"); ok2 && name != "" && !strings.Contains(name, "*") {
				return name, true
			}
		}
	}
	return "", false
}

func (m *Manager) allConversations() []*Conversation {
	m.mu.Lock()
	convs := make([]*Conversation, 0, len(m.all))
	for c := range m.all {
		convs = append(convs, c)
	}
	m.mu.Unlock()
	return convs
}

// LookupByHostKey 按托管进程 host_key 查找当前活跃的对话快照。
// providerClient 为当前注册的手机提供端客户端 ID（<=0 表示不填 Conv）。
func (m *Manager) LookupByHostKey(hostKey string, providerClient int) (PhoneBinding, bool) {
	if hostKey == "" {
		return PhoneBinding{}, false
	}
	for _, c := range m.allConversations() {
		v, err := c.Call(func() (any, error) {
			if c.currentHostKey() != hostKey {
				return nil, nil
			}
			b := PhoneBinding{
				ConvKey:   c.ID,
				HostKey:   hostKey,
				SessionID: c.session,
				Harness:   c.harness,
				MessageID: c.lastReply,
				DeniedAll: c.deniedAllPhone,
				Denied:    maps.Clone(c.deniedPhone),
			}
			if providerClient > 0 {
				b.Conv = c.holders[providerClient]
			}
			return b, nil
		})
		if err == nil && v != nil {
			return v.(PhoneBinding), true
		}
	}
	return PhoneBinding{}, false
}

// PhoneGUIProgress 描述活跃 run_gui_task 推送给对话步骤的实时阶段与尾日志快照。
type PhoneGUIProgress struct {
	ConvKey string
	HostKey string
	Hint    string
	Output  string
	Done    bool
}

// SetPhoneSupplement 注入用户补充指令优雅中止活跃 run_gui_task 的回调（并发安全）。
func (m *Manager) SetPhoneSupplement(fn func(PhoneHostEvent) bool) {
	if fn == nil {
		m.phoneSupplement.Store(nil)
		return
	}
	m.phoneSupplement.Store(&fn)
}

// SetPhoneTaskOutput 注入读取活跃 run_gui_task 托管步进日志的回调（并发安全）。
func (m *Manager) SetPhoneTaskOutput(fn func(convKey string) (string, bool)) {
	if fn == nil {
		m.phoneTaskOutput.Store(nil)
		return
	}
	m.phoneTaskOutput.Store(&fn)
}

func (m *Manager) phoneSupplementFn() func(PhoneHostEvent) bool {
	if m == nil {
		return nil
	}
	if p := m.phoneSupplement.Load(); p != nil {
		return *p
	}
	return nil
}

func (m *Manager) phoneTaskOutputFn() func(string) (string, bool) {
	if m == nil {
		return nil
	}
	if p := m.phoneTaskOutput.Load(); p != nil {
		return *p
	}
	return nil
}

// UpdatePhoneGUIProgress 把 phonehub 推送的 run_gui_task 实时进度异步投递给对应对话。
func (m *Manager) UpdatePhoneGUIProgress(ev PhoneGUIProgress) {
	if m == nil || ev.ConvKey == "" {
		return
	}
	var target *Conversation
	m.mu.Lock()
	for c := range m.all {
		if c.ID == ev.ConvKey {
			target = c
			break
		}
	}
	m.mu.Unlock()
	if target == nil {
		return
	}
	target.do(func() {
		target.applyPhoneGUIProgress(ev)
	})
}

func (c *Conversation) supplementPhone() {
	if fn := c.deps.Coord.PhoneSupplement; fn != nil {
		fn(c.phoneHostEvent())
		return
	}
	if fn := c.mgr.phoneSupplementFn(); fn != nil {
		fn(c.phoneHostEvent())
	}
}

func (c *Conversation) lookupPhoneTaskOutput(convKey string) (string, bool) {
	if fn := c.deps.Coord.PhoneTaskOutput; fn != nil {
		return fn(convKey)
	}
	if fn := c.mgr.phoneTaskOutputFn(); fn != nil {
		return fn(convKey)
	}
	return "", false
}

func (c *Conversation) isPhoneGUIStep(id string) bool {
	if id == "" {
		return false
	}
	if c.phoneGUILive[id] {
		return true
	}
	if c.r == nil {
		return false
	}
	s, ok := findWorkToolStep(c.r.Items, "", id)
	return ok && s.Look.PhoneTool == "run_gui_task"
}

func findPhoneGUITaskStep(items []*transcript.Item, tracked map[string]bool, wantRunning bool) (*transcript.Item, *transcript.Step) {
	for i := len(items) - 1; i >= 0; i-- {
		it := items[i]
		if it.Kind != transcript.KindWork {
			continue
		}
		for j := len(it.Steps) - 1; j >= 0; j-- {
			s := it.Steps[j]
			if s.Kind != transcript.StepTool || s.Look.PhoneTool != "run_gui_task" {
				continue
			}
			if wantRunning {
				if s.Status == transcript.ToolRunning {
					return it, s
				}
				continue
			}
			if s.ID != "" && tracked[s.ID] {
				return it, s
			}
		}
	}
	return nil, nil
}

func (c *Conversation) applyPhoneGUIProgress(ev PhoneGUIProgress) {
	if c.r == nil {
		return
	}
	it, s := findPhoneGUITaskStep(c.r.Items, c.phoneGUILive, true)
	if s == nil && ev.Done && len(c.phoneGUILive) > 0 {
		it, s = findPhoneGUITaskStep(c.r.Items, c.phoneGUILive, false)
	}
	if s == nil || s.ID == "" {
		return
	}
	if ev.Done {
		delete(c.phoneGUILive, s.ID)
		delete(c.phoneGUIHints, s.ID)
		if it.SetStepLiveHint(s, "", false) {
			c.changed()
		}
		if w := c.taskOutputs[s.ID]; w != nil {
			stopTaskOutputTimer(w)
			if ev.Output != "" {
				c.publishTaskOutput(s.ID, w, tasks.Output{Text: ev.Output})
			}
			w.settled = true
		}
		return
	}

	if c.phoneGUILive == nil {
		c.phoneGUILive = map[string]bool{}
	}
	if c.phoneGUIHints == nil {
		c.phoneGUIHints = map[string]string{}
	}
	c.phoneGUILive[s.ID] = true
	if ev.Hint != "" {
		c.phoneGUIHints[s.ID] = ev.Hint
	}
	hint := c.phoneGUIHints[s.ID]
	if it.SetStepLiveHint(s, hint, true) {
		c.changed()
	}
	if w := c.taskOutputs[s.ID]; w != nil && ev.Output != "" {
		c.publishTaskOutput(s.ID, w, tasks.Output{Text: ev.Output})
	}
}
