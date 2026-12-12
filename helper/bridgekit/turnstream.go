package bridgekit

import (
	"strconv"
	"strings"
)

// TurnStream 管理单轮对话中的 stream-json 消息分片 ID、内容块起止、thinking/text 增量缓冲与工具块合成。
// 调用方须在事件循环上串行访问。
type TurnStream struct {
	turnID     string
	msgPart    int
	msgID      string
	startedMsg bool
	blockIndex int
	openKind   string // "" | "thinking" | "text"
	openBuf    strings.Builder

	emit  func(any)
	model func() string
}

// NewTurnStream 创建一轮新的块帧合成器，msgID 形如 "<turnID>-<part>"。turnID 由调用方从 [IDSource] 取，
// 保证桥接进程重启、/clear 之后也不与用过的消息编号重复。
func NewTurnStream(turnID string, emit func(any), model func() string) *TurnStream {
	return &TurnStream{
		turnID:  turnID,
		msgPart: 1,
		msgID:   turnID + "-1",
		emit:    emit,
		model:   model,
	}
}

// MsgID 返回当前分片消息的 ID。
func (ts *TurnStream) MsgID() string {
	return ts.msgID
}

// AdvanceMsg 在当前消息分片已经发出过事件时推进到下一个分片，重置块序号。
func (ts *TurnStream) AdvanceMsg() {
	if !ts.startedMsg {
		return
	}
	ts.startedMsg = false
	ts.msgPart++
	ts.msgID = ts.turnID + "-" + strconv.Itoa(ts.msgPart)
	ts.blockIndex = 0
}

// EnsureMessage 确保当前分片已发出 message_start。
func (ts *TurnStream) EnsureMessage() {
	if ts.startedMsg {
		return
	}
	ts.startedMsg = true
	ts.emitStreamEvent(map[string]any{
		"type":    "message_start",
		"message": map[string]any{"id": ts.msgID, "model": ts.currentModel()},
	})
}

// WriteDelta 追加一段 "thinking" 或 "text" 增量：按需切换开放块、写入缓冲并发出 content_block_delta。
func (ts *TurnStream) WriteDelta(kind, text string) {
	if text == "" {
		return
	}
	ts.EnsureMessage()
	if ts.openKind != kind {
		ts.CloseOpenBlock()
		ts.openKind = kind
		ts.openBuf.Reset()
		block := map[string]any{"type": kind}
		if kind == "thinking" {
			block["thinking"] = ""
			block["fold"] = true
		} else {
			block["text"] = ""
		}
		ts.emitStreamEvent(map[string]any{
			"type":          "content_block_start",
			"index":         ts.blockIndex,
			"content_block": block,
		})
	}
	ts.openBuf.WriteString(text)
	delta := map[string]any{"type": "text_delta", "text": text}
	if kind == "thinking" {
		delta = map[string]any{"type": "thinking_delta", "thinking": text}
	}
	ts.emitStreamEvent(map[string]any{
		"type":  "content_block_delta",
		"index": ts.blockIndex,
		"delta": delta,
	})
}

// CloseOpenBlock 关闭当前开放的 thinking/text 块，发出 content_block_stop 与汇总的 assistant 块。
func (ts *TurnStream) CloseOpenBlock() {
	if ts.openKind == "" {
		return
	}
	kind := ts.openKind
	text := ts.openBuf.String()
	idx := ts.blockIndex
	ts.blockIndex++
	ts.openKind = ""
	ts.openBuf.Reset()

	ts.emitStreamEvent(map[string]any{"type": "content_block_stop", "index": idx})
	block := map[string]any{"type": kind}
	if kind == "thinking" {
		block["thinking"] = text
		block["fold"] = true
	} else {
		block["text"] = text
	}
	ts.EmitAssistantBlocks([]any{block})
}

// BeginToolPrep 确保消息已开始并先关闭开放的文字/思考块，便于随后发送工具块。
func (ts *TurnStream) BeginToolPrep() {
	ts.EnsureMessage()
	ts.CloseOpenBlock()
}

// StartToolBlock 分配下一个块索引并发出 tool_use 的 content_block_start。
func (ts *TurnStream) StartToolBlock(callID, toolName string) {
	ts.BeginToolPrep()
	idx := ts.blockIndex
	ts.blockIndex++
	ts.emitStreamEvent(map[string]any{
		"type":  "content_block_start",
		"index": idx,
		"content_block": map[string]any{
			"type": "tool_use",
			"id":   callID,
			"name": toolName,
		},
	})
}

// EmitToolInput 在当前消息分片下发出包含 tool_use 参数的 assistant 帧。
func (ts *TurnStream) EmitToolInput(callID, toolName string, input any) {
	if input == nil {
		input = map[string]any{}
	}
	ts.EmitAssistantBlocks([]any{
		map[string]any{"type": "tool_use", "id": callID, "name": toolName, "input": input},
	})
}

// EmitAssistantBlocks 在当前消息分片下发出一条 assistant 帧。
func (ts *TurnStream) EmitAssistantBlocks(blocks []any) {
	ts.emit(AssistantBlocksEvent("", ts.msgID, ts.currentModel(), blocks))
}

func (ts *TurnStream) emitStreamEvent(ev map[string]any) {
	ts.emit(StreamEvent(ev))
}

func (ts *TurnStream) currentModel() string {
	if ts.model == nil {
		return ""
	}
	return ts.model()
}

// StreamEvent 构造 stream_event 顶层帧。
func StreamEvent(ev map[string]any) map[string]any {
	return map[string]any{"type": "stream_event", "event": ev}
}

// AssistantBlocksEvent 构造 assistant 顶层帧；parentToolUseID 非空时标记为子代理输出。
func AssistantBlocksEvent(parentToolUseID, msgID, model string, blocks []any) map[string]any {
	ev := map[string]any{
		"type": "assistant",
		"message": map[string]any{
			"id":      msgID,
			"model":   model,
			"content": blocks,
		},
	}
	if parentToolUseID != "" {
		ev["parent_tool_use_id"] = parentToolUseID
	}
	return ev
}

// ToolResultEvent 构造 user/tool_result 顶层帧；parentToolUseID 非空时标记为子代理工具结果。
func ToolResultEvent(parentToolUseID, callID string, isError bool, content any) map[string]any {
	ev := map[string]any{
		"type": "user",
		"message": map[string]any{
			"content": []any{
				map[string]any{
					"type":        "tool_result",
					"tool_use_id": callID,
					"is_error":    isError,
					"content":     content,
				},
			},
		},
	}
	if parentToolUseID != "" {
		ev["parent_tool_use_id"] = parentToolUseID
	}
	return ev
}

// ImageBlock 是带数据的图片内容块，data 是 base64。
func ImageBlock(mediaType, data string) map[string]any {
	return map[string]any{
		"type":   "image",
		"source": map[string]any{"type": "base64", "media_type": mediaType, "data": data},
	}
}

// ResultContent 是工具结果的内容：没有图片时就是文字，有图片时是内容块，文字在前。
func ResultContent(text string, images []any) any {
	if len(images) == 0 {
		return text
	}
	if text == "" {
		return images
	}
	return append([]any{map[string]any{"type": "text", "text": text}}, images...)
}
