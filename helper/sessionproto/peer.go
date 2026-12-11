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
	zetaPeerEnvelopeRe   = regexp.MustCompile(`(?s)^<zeta-peer-message([^>]*)>\s*(.*?)\s*</zeta-peer-message>$`)
	claudePeerEnvelopeRe = regexp.MustCompile(`(?s)^<cross-session-message([^>]*)>\s*(.*?)\s*</cross-session-message>$`)
	peerAttrRe           = regexp.MustCompile(`([A-Za-z0-9_-]+)="([^"]*)"`)

	peerAttrEscaper = strings.NewReplacer(
		"&", "&amp;",
		`"`, "&quot;",
		"<", "&lt;",
		">", "&gt;",
		"\r", " ",
		"\n", " ",
	)
	peerAttrUnescaper = strings.NewReplacer(
		"&quot;", `"`,
		"&lt;", "<",
		"&gt;", ">",
		"&amp;", "&",
	)
	// 防止不可信正文里夹带闭合标签提前结束协作信封，收发成对转义保持原文无损。
	peerBodyEscaper = strings.NewReplacer(
		"</zeta-peer-message", "&lt;/zeta-peer-message",
		"</cross-session-message", "&lt;/cross-session-message",
	)
	peerBodyUnescaper = strings.NewReplacer(
		"&lt;/zeta-peer-message", "</zeta-peer-message",
		"&lt;/cross-session-message", "</cross-session-message",
	)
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
	b.WriteString(peerBodyEscaper.Replace(strings.TrimSpace(body)))
	b.WriteString("\n</zeta-peer-message>")
	return b.String()
}

// ParseZetaPeerEnvelope 仅解析 Zeta 核心注入的 <zeta-peer-message> 信封；
// 用于非 Claude 存储与普通用户文本行，避免用户手贴 <cross-session-message> 伪造跨对话卡片。
func ParseZetaPeerEnvelope(text string) (meta PeerMeta, body string, ok bool) {
	trimmed := strings.TrimSpace(text)
	if !strings.HasPrefix(trimmed, "<zeta-peer-message") {
		return PeerMeta{}, "", false
	}
	m := zetaPeerEnvelopeRe.FindStringSubmatch(trimmed)
	if m == nil {
		return PeerMeta{}, "", false
	}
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
	return meta, strings.TrimSpace(peerBodyUnescaper.Replace(m[2])), true
}

// ParsePeerEnvelope 解析 Zeta 跨对话信封（<zeta-peer-message>）或 Claude Code 原生信封（<cross-session-message>）。
// 命中时返回来源元数据与去掉外壳的正文；否则 ok 为假。
func ParsePeerEnvelope(text string) (meta PeerMeta, body string, ok bool) {
	if meta, body, ok := ParseZetaPeerEnvelope(text); ok {
		return meta, body, true
	}
	trimmed := strings.TrimSpace(text)
	if !strings.HasPrefix(trimmed, "<cross-session-message") {
		return PeerMeta{}, "", false
	}
	m := claudePeerEnvelopeRe.FindStringSubmatch(trimmed)
	if m == nil {
		return PeerMeta{}, "", false
	}
	attrs := parsePeerAttrs(m[1])
	meta = PeerMeta{
		Name:    attrs["from-name"],
		Session: attrs["from-session"],
		Harness: HarnessClaude,
	}
	if meta.Name == "" {
		meta.Name = attrs["from"]
	}
	return meta, strings.TrimSpace(peerBodyUnescaper.Replace(m[2])), true
}

// ParseClaudePeerFrom 解析 Claude Code 原生 <cross-session-message> 的 from 属性（如 uds:/run/.../123.sock）。
func ParseClaudePeerFrom(text string) string {
	trimmed := strings.TrimSpace(text)
	if !strings.HasPrefix(trimmed, "<cross-session-message") {
		return ""
	}
	m := claudePeerEnvelopeRe.FindStringSubmatch(trimmed)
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
	return peerAttrEscaper.Replace(s)
}

func unescapePeerAttr(s string) string {
	return strings.TrimSpace(peerAttrUnescaper.Replace(s))
}
