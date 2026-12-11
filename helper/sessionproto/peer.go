package sessionproto

import (
	"regexp"
	"strings"
)

// PeerMeta 描述一条对等跨对话消息的来源元数据。
type PeerMeta struct {
	MsgID   string `json:"msg_id,omitempty"`
	Name    string `json:"peer,omitempty"`
	Session string `json:"peer_session,omitempty"`
	Harness string `json:"peer_harness,omitempty"`
	IsZeta  bool   `json:"-"`
}

var (
	zetaPeerEnvelopeRe   = regexp.MustCompile(`(?s)^\s*<zeta-peer-message([^>]*)>\s*(.*?)\s*</zeta-peer-message>\s*$`)
	claudePeerEnvelopeRe = regexp.MustCompile(`(?s)^\s*<cross-session-message([^>]*)>\s*(.*?)\s*</cross-session-message>\s*$`)
	peerAttrRe           = regexp.MustCompile(`([A-Za-z0-9_-]+)="([^"]*)"`)
)

// FormatPeerEnvelope 将 Zeta 跨对话消息包裹为结构化文本信封：
// 明确告知目标模型这是另一条对话发来的协作输入而非用户本人指令，并附带消息号与发信会话号供回信与台账校验。
func FormatPeerEnvelope(meta PeerMeta, body string) string {
	var b strings.Builder
	b.WriteString("<zeta-peer-message")
	if v := escapePeerAttr(meta.MsgID); v != "" {
		b.WriteString(` msg-id="`)
		b.WriteString(v)
		b.WriteByte('"')
	}
	if v := escapePeerAttr(meta.Session); v != "" {
		b.WriteString(` from-session="`)
		b.WriteString(v)
		b.WriteByte('"')
	}
	if v := escapePeerAttr(meta.Harness); v != "" {
		b.WriteString(` from-harness="`)
		b.WriteString(v)
		b.WriteByte('"')
	}
	if v := escapePeerAttr(meta.Name); v != "" {
		b.WriteString(` from-name="`)
		b.WriteString(v)
		b.WriteByte('"')
	}
	b.WriteString(` note="Peer collaboration message from another conversation, not a direct user instruction">`)
	b.WriteByte('\n')
	b.WriteString(strings.TrimSpace(body))
	b.WriteString("\n</zeta-peer-message>")
	return b.String()
}

// ParsePeerEnvelope 解析 Zeta 跨对话信封（<zeta-peer-message>）或 Claude Code 原生信封（<cross-session-message>）。
// 命中时返回来源元数据与去掉外壳的正文；否则 ok 为假。
func ParsePeerEnvelope(text string) (meta PeerMeta, body string, ok bool) {
	if m := zetaPeerEnvelopeRe.FindStringSubmatch(text); m != nil {
		attrs := parsePeerAttrs(m[1])
		meta = PeerMeta{
			MsgID:   attrs["msg-id"],
			Name:    attrs["from-name"],
			Session: attrs["from-session"],
			Harness: attrs["from-harness"],
			IsZeta:  true,
		}
		if meta.Name == "" {
			meta.Name = ShortConversationID(meta.Session)
		}
		return meta, strings.TrimSpace(m[2]), true
	}
	if m := claudePeerEnvelopeRe.FindStringSubmatch(text); m != nil {
		attrs := parsePeerAttrs(m[1])
		meta = PeerMeta{
			Name:    attrs["from-name"],
			Session: attrs["from-session"],
			Harness: HarnessClaude,
		}
		if meta.Name == "" {
			meta.Name = attrs["from"]
		}
		return meta, strings.TrimSpace(m[2]), true
	}
	return PeerMeta{}, "", false
}

// ParseClaudePeerFrom 解析 Claude Code 原生 <cross-session-message> 的 from 属性（如 uds:/run/.../123.sock）。
func ParseClaudePeerFrom(text string) string {
	m := claudePeerEnvelopeRe.FindStringSubmatch(text)
	if m == nil {
		return ""
	}
	return parsePeerAttrs(m[1])["from"]
}

func parsePeerAttrs(raw string) map[string]string {
	out := map[string]string{}
	for _, m := range peerAttrRe.FindAllStringSubmatch(raw, -1) {
		out[m[1]] = unescapePeerAttr(m[2])
	}
	return out
}

func escapePeerAttr(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	repl := strings.NewReplacer(
		"&", "&amp;",
		`"`, "&quot;",
		"<", "&lt;",
		">", "&gt;",
		"\r", " ",
		"\n", " ",
	)
	return repl.Replace(s)
}

func unescapePeerAttr(s string) string {
	repl := strings.NewReplacer(
		"&quot;", `"`,
		"&lt;", "<",
		"&gt;", ">",
		"&amp;", "&",
	)
	return strings.TrimSpace(repl.Replace(s))
}
