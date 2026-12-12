package conv

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/helper/transcript"
)

// Image 是消息里附带的一张图（客户端传来的 base64）。
type Image struct {
	MediaType string `json:"media_type"`
	Data      string `json:"data"`
	// Original 是这张图对应的原文件（消息 files 里的一项）：它是那个图片文件的缩小图。见 orderImages。
	Original string `json:"original,omitempty"`
}

// orderImages 排好一条消息里的图：单独的图在前，图片文件的缩小图在后、和 files 同序，模型照这个顺序对上原文件
// （imagesHint）。Original 不在 files 里的当单独的图。
func orderImages(images []Image, files []string) []Image {
	var own, shrunk []Image
	for _, im := range images {
		if im.Original == "" || !slices.Contains(files, im.Original) {
			im.Original = ""
			own = append(own, im)
		}
	}
	for _, f := range files {
		for _, im := range images {
			if im.Original == f {
				shrunk = append(shrunk, im)
				break
			}
		}
	}
	return append(own, shrunk...)
}

// outgoing 是一条要发给引擎的用户消息：回答进行中时先排队（queued），按发送时机交给进程。
type outgoing struct {
	uuid           string
	asyncAnswer    bool     // 只能插入原轮次，被拒绝时退回输入框
	wireUUID       string   // 实际写入进程 stdin 的 uuid；打断重发时换新值，避免 Claude Code 按 uuid 去重
	staleWireUUIDs []string // 打断重发轮换前的旧 wireUUID；仅用于匹配已在途的 command_lifecycle/started 防止重复发送
	text           string
	wireText       string                // 发往引擎 stdin 的原文（如跨对话信封）；为空时使用 text
	peer           sessionproto.PeerMeta // 非空时表示另一对话发来的对等消息
	images         []Image
	files          []string // 主机上的路径（附件行，见 transcript.WithAttachedFiles）
	item           *transcript.Item
	waitMode       sessionproto.BusySendMode
	phase          messagePhase
}

func (m *outgoing) sendUUID() string {
	if m.wireUUID != "" {
		return m.wireUUID
	}
	return m.uuid
}

func (m *outgoing) matchesStartUUID(id string) bool {
	return m.sendUUID() == id || slices.Contains(m.staleWireUUIDs, id)
}

func (m *outgoing) view() messageView {
	return messageView{UUID: m.uuid, Text: m.text, Images: nonNilSlice(m.images), Files: nonNilSlice(m.files)}
}

func (m *outgoing) queuedView(canCancel bool) messageView {
	return messageView{
		UUID:      m.uuid,
		Text:      m.text,
		Images:    nonNilSlice(m.images),
		Files:     nonNilSlice(m.files),
		WaitMode:  string(m.waitMode),
		CanCancel: &canCancel,
	}
}

func nonNilSlice[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}

// inlineImages 是消息里的图在聊天条目里的样子。
func (m *outgoing) inlineImages() []transcript.Image {
	var out []transcript.Image
	for i, im := range m.images {
		out = append(out, transcript.Image{Kind: "inline", Key: fmt.Sprintf("a:%s:%d", m.uuid, i), Data: im.Data, Original: im.Original})
	}
	return out
}

// line 是发进 Claude Code 标准输入的那一行（stream-json 的 user 消息，uuid 就是它在会话记录里的 uuid）。
func (m *outgoing) line() []byte {
	type source struct {
		Type      string `json:"type"`
		MediaType string `json:"media_type"`
		Data      string `json:"data"`
	}
	type block struct {
		Type   string  `json:"type"`
		Text   string  `json:"text,omitempty"`
		Source *source `json:"source,omitempty"`
	}
	var content []block
	for _, im := range m.images {
		content = append(content, block{Type: "image", Source: &source{"base64", im.MediaType, im.Data}})
	}
	body := m.text
	if m.wireText != "" {
		body = m.wireText
	}
	if text := transcript.WithAttachedFiles(body, m.files); text != "" {
		content = append(content, block{Type: "text", Text: text})
	}
	return userLine(m.sendUUID(), content)
}

// userMessage 是发给 Claude Code 的一条用户消息（stream-json 的 user 行）。
func userMessage(uuid string, content any) map[string]any {
	return map[string]any{"type": "user", "uuid": uuid, "message": map[string]any{"role": "user", "content": content}}
}

func userLine(uuid string, content any) []byte {
	b, _ := json.Marshal(userMessage(uuid, content))
	return b
}

// merge 把撤回的消息并进待放回输入框的那份：连续撤回几条时按顺序拼起来。
func merge(before, m *outgoing) *outgoing {
	if before == nil {
		return m
	}
	text := before.text
	switch {
	case text == "":
		text = m.text
	case m.text != "":
		text += "\n" + m.text
	}
	return &outgoing{uuid: before.uuid, text: text,
		images: append(append([]Image{}, before.images...), m.images...),
		files:  append(append([]string{}, before.files...), m.files...)}
}

func newUUID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

// 消息只在 queued 或 inFlight 中出现一次。已开始的消息拿到会话号后不再需要跟踪。
type messagePhase uint8

const (
	held          messagePhase = iota // 扣在核心
	handed                            // 已交给进程，还没见到输出
	awaitingStart                     // 已有输出，等待 started
	behindTurn                        // 排在工具自行发起的一轮之后
	started                           // 已经开始，cancelled 不再撤回它
	recalling                         // 已要求撤回到输入框
)

func (c *Conversation) pendingStart() *outgoing {
	for _, m := range c.inFlight {
		switch m.phase {
		case handed, awaitingStart, behindTurn:
			return m
		}
	}
	return nil
}

func (c *Conversation) markStarted(m *outgoing) {
	m.phase = started
	if c.session != "" || m.item == nil {
		c.inFlight = slices.DeleteFunc(c.inFlight, func(u *outgoing) bool { return u == m })
	}
}

// 有的工具不报 started。接着发起新一轮时，上一轮的消息不再等开始回执。
func (c *Conversation) trackStart(m *outgoing) {
	if prev := c.pendingStart(); prev != nil {
		c.markStarted(prev)
	}
	c.inFlight = append(c.inFlight, m)
}
