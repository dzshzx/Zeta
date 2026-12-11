package conv

import (
	"encoding/json"
	"maps"
	"strings"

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

// currentHostKey 返回对话当前绑定（或待历史载入后接回）的托管进程标识。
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

// setPhoneDenied 按本回合 conv.send 下发的权限规则更新核心侧的手机工具与跨对话互通工具拒绝集合；rules 为空或 null 时清空。
func (c *Conversation) setPhoneDenied(rules json.RawMessage) {
	c.deniedAllPhone, c.deniedPhone = ParseDeniedPhoneRules(rules)
	c.deniedAllPeer, c.deniedPeer = ParseDeniedPeerRules(rules)
}

// ParseDeniedPeerRules 从 conv.send 的 rules（{"deny":[...]}）里提取被禁用的跨对话互通工具集合。
func ParseDeniedPeerRules(raw json.RawMessage) (all bool, tools map[string]bool) {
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
		if matchAllPeerRule(s) {
			return true, nil
		}
		if name, ok := extractPeerToolRule(s); ok {
			if tools == nil {
				tools = map[string]bool{}
			}
			tools[name] = true
		}
	}
	return false, tools
}

func matchAllPeerRule(s string) bool {
	switch s {
	case "mcp__zeta-peers", "mcp__zeta-peers__*",
		"mcp__zeta_peers", "mcp__zeta_peers__*",
		"mcp(zeta-peers)", "mcp(zeta-peers/*)",
		"mcp(zeta_peers)", "mcp(zeta_peers/*)":
		return true
	}
	return false
}

func extractPeerToolRule(s string) (string, bool) {
	if name, ok := transcript.PeerToolSuffix(s); ok && !strings.Contains(name, "*") {
		return name, true
	}
	for _, prefix := range []string{"mcp(zeta-peers/", "mcp(zeta_peers/"} {
		if rest, ok := strings.CutPrefix(s, prefix); ok {
			if name, ok2 := strings.CutSuffix(rest, ")"); ok2 && name != "" && !strings.Contains(name, "*") {
				return name, true
			}
		}
	}
	return "", false
}

// ParseDeniedPhoneRules 从 conv.send 的 rules（{"deny":[...]}）里提取被禁用的手机工具集合。
// 支持 mcp__zeta-phone-use__<name>、mcp__zeta_phone_use__<name>、mcp__phone__<name>、
// mcp(zeta-phone-use/<name>)、mcp(phone/<name>) 及整服通配规则。
func ParseDeniedPhoneRules(raw json.RawMessage) (all bool, tools map[string]bool) {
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
		if matchAllPhoneRule(s) {
			return true, nil
		}
		if name, ok := extractPhoneToolRule(s); ok {
			if tools == nil {
				tools = map[string]bool{}
			}
			tools[name] = true
		}
	}
	return false, tools
}

func matchAllPhoneRule(s string) bool {
	switch s {
	case "mcp__zeta-phone-use", "mcp__zeta-phone-use__*",
		"mcp__zeta_phone_use", "mcp__zeta_phone_use__*",
		"mcp__phone", "mcp__phone__*",
		"mcp(zeta-phone-use)", "mcp(zeta-phone-use/*)",
		"mcp(zeta_phone_use)", "mcp(zeta_phone_use/*)",
		"mcp(phone)", "mcp(phone/*)":
		return true
	}
	return false
}

func extractPhoneToolRule(s string) (string, bool) {
	if name, ok := transcript.PhoneToolSuffix(s); ok && !strings.Contains(name, "*") {
		return name, true
	}
	for _, prefix := range []string{"mcp(zeta-phone-use/", "mcp(zeta_phone_use/", "mcp(phone/"} {
		if rest, ok := strings.CutPrefix(s, prefix); ok {
			if name, ok2 := strings.CutSuffix(rest, ")"); ok2 && name != "" && !strings.Contains(name, "*") {
				return name, true
			}
		}
	}
	return "", false
}

// LookupByHostKey 按托管进程 host_key 查找当前活跃的对话快照。
// providerClient 为当前注册的手机提供端客户端 ID（<=0 表示不填 Conv）。
func (m *Manager) LookupByHostKey(hostKey string, providerClient int) (PhoneBinding, bool) {
	if hostKey == "" {
		return PhoneBinding{}, false
	}
	m.mu.Lock()
	convs := make([]*Conversation, 0, len(m.all))
	for c := range m.all {
		convs = append(convs, c)
	}
	m.mu.Unlock()

	for _, c := range convs {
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
