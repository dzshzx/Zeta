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
		key, next, ok := readJSONKey(b, i)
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

		switch string(key) {
		case "type":
			val, valEnd, ok := readJSONString(b, i)
			if !ok {
				return FrameMeta{Priority: PriorityControl}
			}
			meta.Type = val
			i = valEnd
			// 仅对需要提取 conv / slot / fence / full / id / ok 的控制与数据帧继续扫描，其余消息直接走 PriorityControl。
			if meta.Type != "" && meta.Type != "conv.items" && meta.Type != "conv.turn" && meta.Type != "conv.state" && meta.Type != "zeta_reply" {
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
		if (meta.Type == "conv.turn" || meta.Type == "conv.state") && meta.Conv != "" {
			return meta
		}
		if meta.Type == "zeta_reply" && len(idRaw) > 0 && okSet {
			meta.IDKey = string(idRaw)
			meta.OK = okVal
			return meta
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

func readJSONKey(b []byte, i int) ([]byte, int, bool) {
	if i >= len(b) || b[i] != '"' {
		return nil, i, false
	}
	start := i
	i++
	escaped := false
	for i < len(b) {
		c := b[i]
		if c == '"' {
			end := i + 1
			if !escaped {
				return b[start+1 : i], end, true
			}
			var s string
			if err := json.Unmarshal(b[start:end], &s); err != nil {
				return nil, end, false
			}
			return []byte(s), end, true
		}
		if c == '\\' {
			escaped = true
			i += 2
			continue
		}
		i++
	}
	return nil, len(b), false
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
	Line     []byte
	Meta     FrameMeta
	IsBulk   bool
	Action   func() error
	seq      uint64
	afterSeq uint64
}

const maxClosedConvs = 256

// OutboundQueue 实现控制面优先、可按槽位令牌与对话名取消的出口调度队列，
// 并为在途 conv.open 应答及同对话 conv.turn / conv.state 维护每对话快照顺序屏障。
type OutboundQueue struct {
	cfg OutboundConfig

	mu               sync.Mutex
	cond             *sync.Cond
	spaceCond        *sync.Cond
	controlQ         []OutItem
	controlBytes     int
	bulkQ            []OutItem
	bulkBytes        int
	nextSeq          uint64
	inFlightBulkConv string
	inFlightBulkSeq  uint64
	openReqConv      map[string]string
	heldByConv       map[string][]OutItem
	heldCount        int
	slotFence        map[string]uint64
	closedConvs      map[string]struct{}
	closedOrder      []string
	convGen          map[string]uint64
	blockedBulk      map[string]int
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
		closedConvs: map[string]struct{}{},
		convGen:     map[string]uint64{},
		blockedBulk: map[string]int{},
	}
	q.cond = sync.NewCond(&q.mu)
	q.spaceCond = sync.NewCond(&q.mu)
	return q
}

// ObserveRequest 解析影响出口调度的控制请求（conv.open / conv.fork / conv.close），
// 统一推进槽位令牌、解除旧关闭拦截、登记在途打开屏障或立即取消已关闭对话的积压快照。
func (q *OutboundQueue) ObserveRequest(id json.RawMessage, method, conv string, line []byte) {
	if q == nil {
		return
	}
	switch method {
	case "conv.open":
		var open struct {
			Conv  string `json:"conv"`
			Slot  string `json:"slot"`
			Fence uint64 `json:"fence"`
		}
		if json.Unmarshal(line, &open) == nil {
			if open.Slot != "" && open.Fence > 0 {
				q.AdvanceSlot(open.Slot, open.Fence)
			}
			if conv == "" {
				conv = open.Conv
			}
		}
		if conv != "" {
			q.ReopenConv(conv)
			q.TrackOpenReq(id, conv)
		}
	case "conv.fork":
		var fork struct {
			As string `json:"as"`
		}
		if json.Unmarshal(line, &fork) == nil && fork.As != "" {
			q.ReopenConv(fork.As)
			q.TrackOpenReq(id, fork.As)
		}
	case "conv.close":
		if conv == "" {
			var cl struct {
				Conv string `json:"conv"`
			}
			if json.Unmarshal(line, &cl) == nil {
				conv = cl.Conv
			}
		}
		if conv != "" {
			q.CancelConv(conv)
		}
	}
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
	if q.isDroppedLocked(meta) {
		return true, true
	}

	var barrierConv string
	switch meta.Type {
	case "zeta_reply":
		if meta.IDKey != "" {
			if conv, isOpen := q.openReqConv[meta.IDKey]; isOpen {
				delete(q.openReqConv, meta.IDKey)
				if meta.OK {
					barrierConv = conv
				}
			}
		}
	case "conv.turn", "conv.state":
		barrierConv = meta.Conv
	}
	if barrierConv != "" {
		if after := q.maxPendingBulkSeqLocked(barrierConv); after > 0 {
			if q.controlOverflowLocked(len(line)) {
				q.abortLocked()
				return false, false
			}
			q.heldByConv[barrierConv] = append(q.heldByConv[barrierConv], OutItem{Line: line, Meta: meta, afterSeq: after})
			q.heldCount++
			q.controlBytes += len(line)
			return true, false
		}
	}

	isBulk := meta.Priority == PriorityBulk ||
		(meta.Type == "conv.items" && meta.Conv != "" && q.hasPendingBulkLocked(meta.Conv))

	if isBulk {
		if q.bulkOverflowLocked(len(line)) {
			if !q.cfg.BlockWhenBulkFull {
				q.abortLocked()
				return false, false
			}
			var startGen uint64
			if meta.Conv != "" {
				q.blockedBulk[meta.Conv]++
				startGen = q.convGen[meta.Conv]
				defer func() {
					if q.blockedBulk[meta.Conv] > 1 {
						q.blockedBulk[meta.Conv]--
					} else {
						delete(q.blockedBulk, meta.Conv)
						delete(q.convGen, meta.Conv)
					}
				}()
			}
			for q.bulkOverflowLocked(len(line)) {
				q.spaceCond.Wait()
				if q.aborted || q.draining {
					return false, false
				}
				if q.isDroppedLocked(meta) || (meta.Conv != "" && q.convGen[meta.Conv] != startGen) {
					return true, true
				}
			}
		}
		if q.aborted || q.draining {
			return false, false
		}
		if q.isDroppedLocked(meta) {
			return true, true
		}
		q.nextSeq++
		q.bulkQ = append(q.bulkQ, OutItem{Line: line, Meta: meta, IsBulk: true, seq: q.nextSeq})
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
	totalFrames := len(q.controlQ) + q.heldCount
	if totalFrames == 0 {
		return false
	}
	return totalFrames >= q.cfg.MaxControlFrames || q.controlBytes+n > q.cfg.MaxControlBytes
}

func (q *OutboundQueue) bulkOverflowLocked(n int) bool {
	if len(q.bulkQ) == 0 {
		return false
	}
	return len(q.bulkQ) >= q.cfg.MaxBulkFrames || q.bulkBytes+n > q.cfg.MaxBulkBytes
}

func (q *OutboundQueue) isDroppedLocked(meta FrameMeta) bool {
	if meta.Type != "conv.items" {
		return false
	}
	if meta.Slot != "" && meta.Fence > 0 && meta.Fence < q.slotFence[meta.Slot] {
		return true
	}
	if meta.Conv != "" {
		if _, closed := q.closedConvs[meta.Conv]; closed {
			return true
		}
	}
	return false
}

func (q *OutboundQueue) hasPendingBulkLocked(conv string) bool {
	return q.maxPendingBulkSeqLocked(conv) > 0
}

func (q *OutboundQueue) maxPendingBulkSeqLocked(conv string) uint64 {
	if conv == "" {
		return 0
	}
	var maxSeq uint64
	if q.inFlightBulkConv == conv && q.inFlightBulkSeq > maxSeq {
		maxSeq = q.inFlightBulkSeq
	}
	for i := range q.bulkQ {
		if q.bulkQ[i].Meta.Conv == conv && q.bulkQ[i].seq > maxSeq {
			maxSeq = q.bulkQ[i].seq
		}
	}
	return maxSeq
}

func (q *OutboundQueue) hasPendingBulkBelowLocked(conv string, afterSeq uint64) bool {
	if conv == "" {
		return false
	}
	if q.inFlightBulkConv == conv && q.inFlightBulkSeq <= afterSeq {
		return true
	}
	for i := range q.bulkQ {
		if q.bulkQ[i].Meta.Conv == conv && q.bulkQ[i].seq <= afterSeq {
			return true
		}
	}
	return false
}

func popFront(queue []OutItem) (OutItem, []OutItem) {
	item := queue[0]
	queue[0] = OutItem{}
	if len(queue) == 1 {
		return item, queue[:0]
	}
	return item, queue[1:]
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
			item, rest := popFront(q.controlQ)
			q.controlQ = rest
			q.controlBytes -= len(item.Line)
			q.cond.Broadcast()
			return item, true
		}
		if len(q.bulkQ) > 0 {
			item, rest := popFront(q.bulkQ)
			q.bulkQ = rest
			q.bulkBytes -= len(item.Line)
			q.inFlightBulkConv = item.Meta.Conv
			q.inFlightBulkSeq = item.seq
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

// FinishBulk 在写完一条 PriorityBulk 帧后调用，解除同对话待发控制帧与 conv.open 应答的屏障。
func (q *OutboundQueue) FinishBulk(conv string) {
	q.mu.Lock()
	if q.inFlightBulkConv == conv {
		q.inFlightBulkConv = ""
		q.inFlightBulkSeq = 0
	}
	q.releaseHeldIfReadyLocked(conv)
	q.mu.Unlock()
}

// AdvanceSlot 推进槽位令牌到 fence，立即丢弃尚未发出的旧代次积压大帧并放行其受阻帧。
func (q *OutboundQueue) AdvanceSlot(slot string, fence uint64) (droppedFrames int, droppedBytes int) {
	if slot == "" || fence == 0 {
		return 0, 0
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	advanced := false
	if fence > q.slotFence[slot] {
		q.slotFence[slot] = fence
		advanced = true
	}
	curFence := q.slotFence[slot]
	var affected map[string]struct{}
	kept := q.bulkQ[:0]
	for i := range q.bulkQ {
		item := q.bulkQ[i]
		if item.Meta.Type == "conv.items" && item.Meta.Slot == slot && item.Meta.Fence > 0 && item.Meta.Fence < curFence {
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
		q.releaseHeldIfReadyLocked(conv)
	}
	if droppedFrames > 0 || advanced {
		q.spaceCond.Broadcast()
	}
	return droppedFrames, droppedBytes
}

// CancelConv 标记对话已关闭、递增代次并立即丢弃尚未发出的该对话 conv.items 帧，同时放行其受阻应答。
func (q *OutboundQueue) CancelConv(conv string) (droppedFrames int, droppedBytes int) {
	if conv == "" {
		return 0, 0
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	if _, exists := q.closedConvs[conv]; !exists {
		if len(q.closedOrder) >= maxClosedConvs {
			old := q.closedOrder[0]
			copy(q.closedOrder, q.closedOrder[1:])
			q.closedOrder[len(q.closedOrder)-1] = conv
			delete(q.closedConvs, old)
		} else {
			q.closedOrder = append(q.closedOrder, conv)
		}
		q.closedConvs[conv] = struct{}{}
	}
	if q.blockedBulk[conv] > 0 {
		q.convGen[conv]++
	}

	f, b := dropConvItemsLocked(&q.bulkQ, &q.bulkBytes, conv)
	droppedFrames += f
	droppedBytes += b

	f, b = dropConvItemsLocked(&q.controlQ, &q.controlBytes, conv)
	droppedFrames += f
	droppedBytes += b

	q.releaseHeldIfReadyLocked(conv)
	q.spaceCond.Broadcast()
	q.cond.Broadcast()
	return droppedFrames, droppedBytes
}

func dropConvItemsLocked(qPtr *[]OutItem, bytesPtr *int, conv string) (droppedFrames int, droppedBytes int) {
	items := *qPtr
	kept := items[:0]
	for i := range items {
		item := items[i]
		if item.Meta.Type == "conv.items" && item.Meta.Conv == conv {
			droppedFrames++
			droppedBytes += len(item.Line)
			*bytesPtr -= len(item.Line)
			continue
		}
		kept = append(kept, item)
	}
	clear(items[len(kept):])
	*qPtr = kept
	return droppedFrames, droppedBytes
}

// ReopenConv 清除指定对话名的关闭拦截标记，使复用同名的 conv.open / conv.fork 正常接收后续条目；
// 不递增 convGen 或唤醒 spaceCond，避免对活跃对话的重复打开误伤其正在等待空间的在途大帧。
func (q *OutboundQueue) ReopenConv(conv string) {
	if conv == "" {
		return
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	if _, exists := q.closedConvs[conv]; exists {
		delete(q.closedConvs, conv)
		for i, name := range q.closedOrder {
			if name == conv {
				q.closedOrder = append(q.closedOrder[:i], q.closedOrder[i+1:]...)
				break
			}
		}
	}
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
	q.heldCount = 0
	clear(q.openReqConv)
	clear(q.closedConvs)
	q.closedOrder = nil
	clear(q.convGen)
	clear(q.blockedBulk)
	q.cond.Broadcast()
	q.spaceCond.Broadcast()
}

func (q *OutboundQueue) releaseHeldIfReadyLocked(conv string) {
	if conv == "" {
		return
	}
	held := q.heldByConv[conv]
	if len(held) == 0 {
		return
	}
	released := 0
	for released < len(held) && !q.hasPendingBulkBelowLocked(conv, held[released].afterSeq) {
		released++
	}
	if released == 0 {
		return
	}
	q.controlQ = append(q.controlQ, held[:released]...)
	q.heldCount -= released
	if released == len(held) {
		delete(q.heldByConv, conv)
	} else {
		rem := copy(held, held[released:])
		clear(held[rem:])
		q.heldByConv[conv] = held[:rem]
	}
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
			q.heldCount -= len(held)
			moved = true
		}
		delete(q.heldByConv, conv)
	}
	q.heldCount = 0
	if moved {
		q.cond.Signal()
	}
	return moved
}
