package core

import (
	"bytes"
	"encoding/json"
	"strconv"
	"sync"
)

// FramePriority 表示核心与 serve 出口帧的调度优先级。
type FramePriority uint8

const (
	// PriorityControl 用于控制面与小帧（握手、应答、conv.state、conv.turn、小增量等），严格优先于 PriorityBulk 发出。
	PriorityControl FramePriority = iota
	// PriorityBulk 用于可抢占的大体积会话快照帧（conv.items full:true 或 > 16 KiB）。
	PriorityBulk
)

// BulkLineThreshold 是 conv.items 无需 full:true 也升格为可抢占 PriorityBulk 的单行字节阈值（16 KiB）。
const BulkLineThreshold = 16 * 1024

// FrameMeta 是出口 JSON 行在调度边界提取的轻量元数据。
type FrameMeta struct {
	Priority FramePriority
	Type     string
	Conv     string
	Slot     string
	Fence    uint64
	IDKey    string
	OK       bool
}

// ClassifyFrame 扫描单行 NDJSON 的顶层字段以决定调度优先级与取消键，不反序列化庞大的 items 数组。
func ClassifyFrame(line []byte) FrameMeta {
	meta := FrameMeta{Priority: PriorityControl}
	b := line
	i := skipWS(b, 0)
	if i >= len(b) || b[i] != '{' {
		return meta
	}
	i++

	var full bool
	var okSet bool
	var okVal bool
	var idRaw []byte

	for {
		i = skipWS(b, i)
		if i >= len(b) || b[i] == '}' {
			break
		}
		if b[i] == ',' {
			i++
			continue
		}
		if b[i] != '"' {
			return FrameMeta{Priority: PriorityControl}
		}
		key, next, ok := readJSONString(b, i)
		if !ok {
			return FrameMeta{Priority: PriorityControl}
		}
		i = skipWS(b, next)
		if i >= len(b) || b[i] != ':' {
			return FrameMeta{Priority: PriorityControl}
		}
		i = skipWS(b, i+1)
		if i >= len(b) {
			break
		}

		switch key {
		case "type":
			val, valEnd, ok := readJSONString(b, i)
			if !ok {
				return FrameMeta{Priority: PriorityControl}
			}
			meta.Type = val
			i = valEnd
			// 非 conv.items 且非 zeta_reply 的消息均走 PriorityControl，无需继续扫描其余大字段。
			if meta.Type != "" && meta.Type != "conv.items" && meta.Type != "zeta_reply" {
				return meta
			}
		case "conv":
			if b[i] == '"' {
				val, valEnd, ok := readJSONString(b, i)
				if !ok {
					return FrameMeta{Priority: PriorityControl}
				}
				meta.Conv = val
				i = valEnd
			} else {
				valEnd, ok := skipJSONValue(b, i)
				if !ok {
					return FrameMeta{Priority: PriorityControl}
				}
				i = valEnd
			}
		case "slot":
			if b[i] == '"' {
				val, valEnd, ok := readJSONString(b, i)
				if !ok {
					return FrameMeta{Priority: PriorityControl}
				}
				meta.Slot = val
				i = valEnd
			} else {
				valEnd, ok := skipJSONValue(b, i)
				if !ok {
					return FrameMeta{Priority: PriorityControl}
				}
				i = valEnd
			}
		case "fence":
			valEnd, ok := skipJSONValue(b, i)
			if !ok {
				return FrameMeta{Priority: PriorityControl}
			}
			if v, err := strconv.ParseUint(string(bytes.TrimSpace(b[i:valEnd])), 10, 64); err == nil {
				meta.Fence = v
			}
			i = valEnd
		case "full":
			valEnd, ok := skipJSONValue(b, i)
			if !ok {
				return FrameMeta{Priority: PriorityControl}
			}
			if bytes.Equal(bytes.TrimSpace(b[i:valEnd]), []byte("true")) {
				full = true
			}
			i = valEnd
		case "id":
			valEnd, ok := skipJSONValue(b, i)
			if !ok {
				return FrameMeta{Priority: PriorityControl}
			}
			idRaw = bytes.TrimSpace(b[i:valEnd])
			i = valEnd
		case "ok":
			valEnd, ok := skipJSONValue(b, i)
			if !ok {
				return FrameMeta{Priority: PriorityControl}
			}
			okSet = true
			okVal = bytes.Equal(bytes.TrimSpace(b[i:valEnd]), []byte("true"))
			i = valEnd
		default:
			valEnd, ok := skipJSONValue(b, i)
			if !ok {
				return FrameMeta{Priority: PriorityControl}
			}
			i = valEnd
		}
	}

	if meta.Type == "conv.items" && (full || len(line) > BulkLineThreshold) {
		meta.Priority = PriorityBulk
	}
	if meta.Type == "zeta_reply" && len(idRaw) > 0 {
		meta.IDKey = string(idRaw)
		if okSet {
			meta.OK = okVal
		}
	}
	return meta
}

func skipWS(b []byte, i int) int {
	for i < len(b) {
		switch b[i] {
		case ' ', '\t', '\r', '\n':
			i++
		default:
			return i
		}
	}
	return i
}

func readJSONString(b []byte, i int) (string, int, bool) {
	if i >= len(b) || b[i] != '"' {
		return "", i, false
	}
	start := i
	i++
	escaped := false
	for i < len(b) {
		c := b[i]
		if c == '"' {
			end := i + 1
			if !escaped {
				return string(b[start+1 : i]), end, true
			}
			var s string
			if err := json.Unmarshal(b[start:end], &s); err != nil {
				return "", end, false
			}
			return s, end, true
		}
		if c == '\\' {
			escaped = true
			i += 2
			continue
		}
		i++
	}
	return "", len(b), false
}

func skipJSONValue(b []byte, i int) (int, bool) {
	if i >= len(b) {
		return i, false
	}
	switch b[i] {
	case '"':
		i++
		for i < len(b) {
			if b[i] == '"' {
				return i + 1, true
			}
			if b[i] == '\\' {
				i += 2
				continue
			}
			i++
		}
		return len(b), false
	case '{', '[':
		depth := 1
		i++
		for i < len(b) && depth > 0 {
			switch b[i] {
			case '"':
				i++
				for i < len(b) {
					if b[i] == '"' {
						i++
						break
					}
					if b[i] == '\\' {
						i += 2
						continue
					}
					i++
				}
			case '{', '[':
				depth++
				i++
			case '}', ']':
				depth--
				i++
			default:
				i++
			}
		}
		return i, depth == 0
	default:
		for i < len(b) {
			switch b[i] {
			case ' ', '\t', '\r', '\n', ',', '}', ']':
				return i, true
			default:
				i++
			}
		}
		return i, true
	}
}

// NormalizeIDKey 将 JSON 请求的 id 规整为用于匹配应答的键串。
func NormalizeIDKey(id json.RawMessage) string {
	trimmed := bytes.TrimSpace(id)
	if len(trimmed) == 0 {
		return "null"
	}
	return string(trimmed)
}

// OutboundConfig 定义 OutboundQueue 的有界容量与背压策略。
type OutboundConfig struct {
	MaxControlBytes   int
	MaxControlFrames  int
	MaxBulkBytes      int
	MaxBulkFrames     int
	BlockWhenBulkFull bool
}

// OutItem 表示从 OutboundQueue 取出的单个待发送帧或控制动作。
type OutItem struct {
	Line   []byte
	Meta   FrameMeta
	IsBulk bool
	Action func() error
}

// OutboundQueue 实现控制面优先、可按槽位令牌与对话名取消的出口调度队列，
// 并为在途 conv.open 维护单对话应答屏障（保证不先于同对话初始快照返回）。
type OutboundQueue struct {
	cfg OutboundConfig

	mu               sync.Mutex
	cond             *sync.Cond
	spaceCond        *sync.Cond
	controlQ         []OutItem
	controlBytes     int
	bulkQ            []OutItem
	bulkBytes        int
	inFlightBulkConv string
	openReqConv      map[string]string
	heldByConv       map[string][]OutItem
	slotFence        map[string]uint64
	draining         bool
	aborted          bool
}

// NewOutboundQueue 创建一个出口优先调度队列。
func NewOutboundQueue(cfg OutboundConfig) *OutboundQueue {
	if cfg.MaxControlBytes <= 0 {
		cfg.MaxControlBytes = 64 << 20
	}
	if cfg.MaxControlFrames <= 0 {
		cfg.MaxControlFrames = 65536
	}
	if cfg.MaxBulkBytes <= 0 {
		cfg.MaxBulkBytes = 64 << 20
	}
	if cfg.MaxBulkFrames <= 0 {
		cfg.MaxBulkFrames = 256
	}
	q := &OutboundQueue{
		cfg:         cfg,
		openReqConv: map[string]string{},
		heldByConv:  map[string][]OutItem{},
		slotFence:   map[string]uint64{},
	}
	q.cond = sync.NewCond(&q.mu)
	q.spaceCond = sync.NewCond(&q.mu)
	return q
}

// TrackOpenReq 记录在途 conv.open 的请求号与对话名，用于对其 zeta_reply 施加每对话快照顺序屏障。
func (q *OutboundQueue) TrackOpenReq(id json.RawMessage, conv string) {
	if conv == "" {
		return
	}
	key := NormalizeIDKey(id)
	q.mu.Lock()
	if !q.aborted {
		if len(q.openReqConv) >= 4096 {
			clear(q.openReqConv)
		}
		q.openReqConv[key] = conv
	}
	q.mu.Unlock()
}

// Enqueue 将一行已编码 JSON 放入相应优先级队列；因队列已关闭或无阻塞溢出返回 false。
// 返回 dropped=true 表示该帧在入队时已被更高槽位令牌取代而跳过。
func (q *OutboundQueue) Enqueue(line []byte) (accepted bool, dropped bool) {
	meta := ClassifyFrame(line)
	q.mu.Lock()
	defer q.mu.Unlock()

	if q.aborted || q.draining {
		return false, false
	}

	if meta.Type == "conv.items" && meta.Slot != "" && meta.Fence > 0 {
		if cur := q.slotFence[meta.Slot]; meta.Fence < cur {
			return true, true
		}
	}

	if meta.Type == "zeta_reply" && meta.IDKey != "" {
		if conv, isOpen := q.openReqConv[meta.IDKey]; isOpen {
			delete(q.openReqConv, meta.IDKey)
			if meta.OK && conv != "" && q.hasPendingBulkLocked(conv) {
				if q.controlOverflowLocked(len(line)) {
					q.abortLocked()
					return false, false
				}
				q.heldByConv[conv] = append(q.heldByConv[conv], OutItem{Line: line, Meta: meta})
				q.controlBytes += len(line)
				return true, false
			}
		}
	}

	isBulk := meta.Priority == PriorityBulk ||
		(meta.Type == "conv.items" && meta.Conv != "" && q.hasPendingBulkLocked(meta.Conv))

	if isBulk {
		for q.bulkOverflowLocked(len(line)) {
			if !q.cfg.BlockWhenBulkFull {
				q.abortLocked()
				return false, false
			}
			q.spaceCond.Wait()
			if q.aborted || q.draining {
				return false, false
			}
			if meta.Slot != "" && meta.Fence > 0 && meta.Fence < q.slotFence[meta.Slot] {
				return true, true
			}
		}
		q.bulkQ = append(q.bulkQ, OutItem{Line: line, Meta: meta, IsBulk: true})
		q.bulkBytes += len(line)
		q.cond.Signal()
		return true, false
	}

	if q.controlOverflowLocked(len(line)) {
		q.abortLocked()
		return false, false
	}
	q.controlQ = append(q.controlQ, OutItem{Line: line, Meta: meta})
	q.controlBytes += len(line)
	q.cond.Signal()
	return true, false
}

// EnqueueControlAction 将控制面动作排入 controlQ（按控制队列 FIFO 执行），用于流式压缩切换等严格帧序操作。
func (q *OutboundQueue) EnqueueControlAction(fn func() error) bool {
	if fn == nil {
		return false
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.aborted || q.draining {
		return false
	}
	q.controlQ = append(q.controlQ, OutItem{Action: fn})
	q.cond.Signal()
	return true
}

func (q *OutboundQueue) controlOverflowLocked(n int) bool {
	if len(q.controlQ) == 0 && len(q.heldByConv) == 0 {
		return false
	}
	return len(q.controlQ) >= q.cfg.MaxControlFrames || q.controlBytes+n > q.cfg.MaxControlBytes
}

func (q *OutboundQueue) bulkOverflowLocked(n int) bool {
	if len(q.bulkQ) == 0 {
		return false
	}
	return len(q.bulkQ) >= q.cfg.MaxBulkFrames || q.bulkBytes+n > q.cfg.MaxBulkBytes
}

func (q *OutboundQueue) hasPendingBulkLocked(conv string) bool {
	if conv == "" {
		return false
	}
	if q.inFlightBulkConv == conv {
		return true
	}
	for i := range q.bulkQ {
		if q.bulkQ[i].Meta.Conv == conv {
			return true
		}
	}
	return false
}

// Pop 阻塞等待并返回下一条要写出的帧或控制动作；队列终止时返回 ok=false。
func (q *OutboundQueue) Pop() (OutItem, bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	for {
		if q.aborted {
			return OutItem{}, false
		}
		if len(q.controlQ) > 0 {
			item := q.controlQ[0]
			q.controlQ[0] = OutItem{}
			q.controlQ = q.controlQ[1:]
			if len(q.controlQ) == 0 {
				q.controlQ = q.controlQ[:0]
			}
			q.controlBytes -= len(item.Line)
			q.cond.Broadcast()
			return item, true
		}
		if len(q.bulkQ) > 0 {
			item := q.bulkQ[0]
			q.bulkQ[0] = OutItem{}
			q.bulkQ = q.bulkQ[1:]
			if len(q.bulkQ) == 0 {
				q.bulkQ = q.bulkQ[:0]
			}
			q.bulkBytes -= len(item.Line)
			q.inFlightBulkConv = item.Meta.Conv
			q.spaceCond.Broadcast()
			return item, true
		}
		if q.draining {
			if q.releaseAllHeldLocked() {
				continue
			}
			return OutItem{}, false
		}
		q.cond.Wait()
	}
}

// FinishBulk 在写完一条 PriorityBulk 帧后调用，解除同对话待发 conv.open 应答的屏障。
func (q *OutboundQueue) FinishBulk(conv string) {
	q.mu.Lock()
	if q.inFlightBulkConv == conv {
		q.inFlightBulkConv = ""
	}
	q.releaseHeldIfNoBulkLocked(conv)
	q.mu.Unlock()
}

// AdvanceSlot 推进槽位令牌到 fence，立即丢弃尚未发出的旧代次积压大帧并放行其受阻应答。
func (q *OutboundQueue) AdvanceSlot(slot string, fence uint64) (droppedFrames int, droppedBytes int) {
	if slot == "" || fence == 0 {
		return 0, 0
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	if fence > q.slotFence[slot] {
		q.slotFence[slot] = fence
	}
	curFence := q.slotFence[slot]
	var affected map[string]struct{}
	kept := q.bulkQ[:0]
	for i := range q.bulkQ {
		item := q.bulkQ[i]
		if item.Meta.Slot == slot && item.Meta.Fence > 0 && item.Meta.Fence < curFence {
			droppedFrames++
			droppedBytes += len(item.Line)
			q.bulkBytes -= len(item.Line)
			if item.Meta.Conv != "" {
				if affected == nil {
					affected = map[string]struct{}{}
				}
				affected[item.Meta.Conv] = struct{}{}
			}
			continue
		}
		kept = append(kept, item)
	}
	clear(q.bulkQ[len(kept):])
	q.bulkQ = kept
	for conv := range affected {
		q.releaseHeldIfNoBulkLocked(conv)
	}
	if droppedFrames > 0 {
		q.spaceCond.Broadcast()
	}
	return droppedFrames, droppedBytes
}

// CancelConv 立即丢弃尚未发出的指定对话大帧并放行其受阻应答。
func (q *OutboundQueue) CancelConv(conv string) (droppedFrames int, droppedBytes int) {
	if conv == "" {
		return 0, 0
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	kept := q.bulkQ[:0]
	for i := range q.bulkQ {
		item := q.bulkQ[i]
		if item.Meta.Conv == conv {
			droppedFrames++
			droppedBytes += len(item.Line)
			q.bulkBytes -= len(item.Line)
			continue
		}
		kept = append(kept, item)
	}
	clear(q.bulkQ[len(kept):])
	q.bulkQ = kept
	q.releaseHeldIfNoBulkLocked(conv)
	if droppedFrames > 0 {
		q.spaceCond.Broadcast()
	}
	return droppedFrames, droppedBytes
}

// Drain 拒绝新帧并通知写协程在排空当前排队帧后退出。
func (q *OutboundQueue) Drain() {
	q.mu.Lock()
	q.draining = true
	q.cond.Broadcast()
	q.spaceCond.Broadcast()
	q.mu.Unlock()
}

// Abort 立即中止队列并唤醒所有等待协程。
func (q *OutboundQueue) Abort() {
	q.mu.Lock()
	q.abortLocked()
	q.mu.Unlock()
}

// Closed 报告队列是否已中止。
func (q *OutboundQueue) Closed() bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.aborted
}

func (q *OutboundQueue) abortLocked() {
	if q.aborted {
		return
	}
	q.aborted = true
	clear(q.controlQ)
	q.controlQ = nil
	q.controlBytes = 0
	clear(q.bulkQ)
	q.bulkQ = nil
	q.bulkBytes = 0
	clear(q.heldByConv)
	clear(q.openReqConv)
	q.cond.Broadcast()
	q.spaceCond.Broadcast()
}

func (q *OutboundQueue) releaseHeldIfNoBulkLocked(conv string) {
	if conv == "" || q.hasPendingBulkLocked(conv) {
		return
	}
	held := q.heldByConv[conv]
	if len(held) == 0 {
		return
	}
	delete(q.heldByConv, conv)
	q.controlQ = append(q.controlQ, held...)
	q.cond.Signal()
}

func (q *OutboundQueue) releaseAllHeldLocked() bool {
	if len(q.heldByConv) == 0 {
		return false
	}
	moved := false
	for conv, held := range q.heldByConv {
		if len(held) > 0 {
			q.controlQ = append(q.controlQ, held...)
			moved = true
		}
		delete(q.heldByConv, conv)
	}
	if moved {
		q.cond.Signal()
	}
	return moved
}
