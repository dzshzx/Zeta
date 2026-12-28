package conv

import (
	"crypto/rand"
	"fmt"
	"slices"
	"strings"

	"github.com/dzshzx/Zeta/helper/bridgeproto"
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

type outgoing struct {
	uuid                string
	asyncAnswer         bool     // 只能插入原轮次，被拒绝时退回输入框
	wireUUID            string   // 实际写入进程 stdin 的 uuid；打断重发时换新值，避免 CLI 按 uuid 去重
	staleWireUUIDs      []string // 打断重发轮换前的旧 wireUUID；仅用于匹配已在途的 command_lifecycle/started 防止重复发送
	text                string
	wireText            string                // 发往引擎 stdin 的原文（如跨对话信封）；为空时使用 text
	peer                sessionproto.PeerMeta // 非空时表示另一对话发来的对等消息
	peerIdemKey         string
	peerFromAutoApprove bool
	peerFromHop         int
	peerExpiresAt       int64
	peerAck             chan peerAckOutcome
	peerCancelled       bool
	everHanded          bool
	delegatedRound      int
	delegatedGeneration int
	images              []Image
	files               []string
	item                *transcript.Item
	waitMode            sessionproto.BusySendMode
	phase               messagePhase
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

func (m *outgoing) inlineImages() []transcript.Image {
	var out []transcript.Image
	for i, im := range m.images {
		out = append(out, transcript.Image{Kind: "inline", Key: fmt.Sprintf("a:%s:%d", m.uuid, i), Data: im.Data, Original: im.Original})
	}
	for _, f := range m.files {
		if !transcript.IsImageFile(f) {
			continue
		}
		if slices.ContainsFunc(m.images, func(im Image) bool { return im.Original == f }) {
			continue
		}
		out = append(out, transcript.Image{Kind: "file", Path: f, Original: f})
	}
	return out
}

// line 将待发消息编码为 bridgeproto v2 的 user_prompt 帧（携带显式 harness 与 command_uuid）。
func (m *outgoing) line(harness string) []byte {
	var blocks []bridgeproto.ContentBlock
	for _, im := range m.images {
		blocks = append(blocks, bridgeproto.ContentBlock{
			Type:      "image",
			MediaType: im.MediaType,
			Data:      im.Data,
		})
	}
	for _, f := range m.files {
		if !transcript.IsImageFile(f) {
			continue
		}
		if slices.ContainsFunc(m.images, func(im Image) bool { return im.Original == f }) {
			continue
		}
		blocks = append(blocks, bridgeproto.ContentBlock{
			Type: "image",
			Ref:  f,
		})
	}
	body := m.text
	if m.wireText != "" {
		body = m.wireText
	}
	if text := transcript.WithAttachedFiles(body, m.files); text != "" {
		blocks = append(blocks, bridgeproto.ContentBlock{Type: "text", Text: text})
	}
	trimmed := strings.TrimSpace(body)
	ub := bridgeproto.UserPromptBody{
		CommandUUID: m.sendUUID(),
		Blocks:      blocks,
		IsClear:     isClearCommand(trimmed, m.images, m.files),
		IsCompact:   trimmed == "/compact" && len(m.images) == 0 && len(m.files) == 0,
		IsReview:    (trimmed == "/review" || strings.HasPrefix(trimmed, "/review ")) && len(m.images) == 0 && len(m.files) == 0,
	}
	return encodeBusIn(harness, ub)
}

func encodeBusIn(harness string, body bridgeproto.Body) []byte {
	b, _ := bridgeproto.EncodeFrame(bridgeproto.Header{
		Harness:   harness,
		Direction: bridgeproto.DirIn,
	}, body)
	return b
}

func userPromptLine(harness, uuid, text string, shouldQuery *bool) []byte {
	return encodeBusIn(harness, bridgeproto.UserPromptBody{
		CommandUUID: uuid,
		Blocks:      []bridgeproto.ContentBlock{{Type: "text", Text: text}},
		ShouldQuery: shouldQuery,
		IsCompact:   strings.TrimSpace(text) == "/compact",
	})
}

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
	held messagePhase = iota
	handed
	awaitingStart
	behindTurn
	started // 已经开始，cancelled 不再撤回它
	recalling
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
