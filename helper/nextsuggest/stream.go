package nextsuggest

import "strings"

const (
	maxPendingWSBytes  = 4096
	maxMarkerLineBytes = 4096
	maxContainerDepth  = 32
)

type containerKind uint8

const (
	containerQuote containerKind = iota + 1
	containerList
)

type container struct {
	kind   containerKind
	indent int // containerList 相对于父容器内容列的必需缩进列宽
}

type lineState uint8

const (
	lsPrefix lineState = iota
	lsListMarker
	lsListAfterMarker
	lsFenceOpen
	lsFenceInfo
	lsFenceClose
	lsFenceCloseTrail
	lsBody
)

type markerState uint8

const (
	mcNone markerState = iota
	mcPrefix
	mcBody
	mcTrail
)

// Stream 是单调追加、跨任意 chunk 边界不变的流式建议注释剥离状态机。
// 正常正文字符零延迟吐出，仅对行尾连续 \r?\n 空白及行首疑似 MarkerPrefix
// 做有界暂扣；结束时调用 Flush() 刷出剩余未成型暂扣字节并结算最终建议。
type Stream struct {
	// 跨行 Markdown 状态
	containers []container
	inFence    bool
	fenceChar  byte
	fenceLen   int
	fenceDepth int

	inlineTicks int
	curTickRun  int
	escaped     bool

	canStartIndentedCode bool

	// 当前行解析状态
	lineState         lineState
	col               int
	relCol            int
	matchedContainers int
	quoteOptSpace     bool
	lineHadNonWS      bool
	lineWSFlushed     bool
	lineIndentedCode  bool

	listMarkerLead   int
	listMarkerWidth  int
	listMarkerDigits int
	listMarkerReady  bool
	postMarkerSpaces int

	fenceRunChar byte
	fenceRunLen  int

	// 行尾 \r 暂存（等待判断是否为 \r\n）
	sawCR bool

	// 输出暂扣与标记候选状态
	emittedAny         bool
	pendingWS          []byte
	pendingWSDroppable bool
	pendingLineWS      []byte

	markerState      markerState
	pendingMarker    []byte
	markerPayloadEnd int
	markerDashCount  int

	suggestion string
}

// NewStream 创建新的流式剥离状态机。
func NewStream() *Stream {
	return &Stream{canStartIndentedCode: true}
}

// Write 增量输入一段字节流，返回本批次可安全单调追加的清洗后正文。
func (s *Stream) Write(chunk string) string {
	if chunk == "" {
		return ""
	}
	var out strings.Builder
	out.Grow(len(chunk))
	s.writeTo(chunk, &out)
	return out.String()
}

func (s *Stream) writeTo(chunk string, out *strings.Builder) {
	for i := 0; i < len(chunk); i++ {
		s.stepByte(chunk[i], out)
	}
}

// Flush 在内容块结束、回合收尾或流中断时调用，刷出所有未成型的暂扣前缀与空白，
// 并在流尾刚好落在一个完整合法注释行（无尾随换行）时完成剥离与建议提取。
// 重复调用 Flush 幂等且返回空串。
func (s *Stream) Flush() string {
	var out strings.Builder
	s.flushTo(&out)
	return out.String()
}

func (s *Stream) flushTo(out *strings.Builder) {
	if s.sawCR {
		s.sawCR = false
		s.handleNonNewline('\r', out)
	}
	switch s.markerState {
	case mcTrail:
		payload := string(s.pendingMarker[len(MarkerPrefix):s.markerPayloadEnd])
		s.suggestion = Sanitize(payload)
		s.pendingMarker = s.pendingMarker[:0]
		s.pendingLineWS = s.pendingLineWS[:0]
		s.pendingWS = s.pendingWS[:0]
		s.pendingWSDroppable = false
		s.markerState = mcNone
	case mcPrefix, mcBody:
		s.flushPending(out)
		if len(s.pendingMarker) > 0 {
			out.Write(s.pendingMarker)
			s.emittedAny = true
			s.feedInlineBytes(s.pendingMarker)
			s.pendingMarker = s.pendingMarker[:0]
		}
		s.markerState = mcNone
	case mcNone:
		if s.pendingWSDroppable {
			s.pendingWS = s.pendingWS[:0]
			s.pendingLineWS = s.pendingLineWS[:0]
			s.pendingWSDroppable = false
		} else {
			s.flushPending(out)
		}
	}
}

// Suggestion 返回截至目前已剥离并清洗后的最后一条有效建议（无则为空串）。
func (s *Stream) Suggestion() string {
	return s.suggestion
}

func (s *Stream) stepByte(b byte, out *strings.Builder) {
	if s.sawCR {
		s.sawCR = false
		if b == '\n' {
			s.handleLineEnd(true, out)
			return
		}
		s.handleNonNewline('\r', out)
	}
	if b == '\r' {
		s.sawCR = true
		return
	}
	if b == '\n' {
		s.handleLineEnd(false, out)
		return
	}
	s.handleNonNewline(b, out)
}

func (s *Stream) handleLineEnd(crlf bool, out *strings.Builder) {
	if s.markerState != mcNone {
		if s.markerState == mcTrail {
			payload := string(s.pendingMarker[len(MarkerPrefix):s.markerPayloadEnd])
			s.suggestion = Sanitize(payload)
			s.pendingMarker = s.pendingMarker[:0]
			s.pendingLineWS = s.pendingLineWS[:0]
			s.markerState = mcNone
			if !s.emittedAny {
				s.pendingWS = s.pendingWS[:0]
			}
			s.pendingWSDroppable = true
			s.resetLine()
			return
		}
		// 未闭合的标记候选遇换行即放弃，原样放出并补跑行内反引号追踪。
		s.abortMarkerToBody(out)
	}

	if !s.lineHadNonWS {
		// 空行关闭所有未匹配的引用块，保留未匹配的列表容器，并重置行内代码状态。
		for i := s.matchedContainers; i < len(s.containers); i++ {
			if s.containers[i].kind == containerQuote {
				s.containers = s.containers[:i]
				break
			}
		}
		if s.inFence && len(s.containers) < s.fenceDepth {
			s.inFence = false
		}
		s.inlineTicks = 0
		s.curTickRun = 0
		s.escaped = false
		s.canStartIndentedCode = true

		if len(s.pendingLineWS) > 0 {
			s.appendPendingWS(s.pendingLineWS, out)
			s.pendingLineWS = s.pendingLineWS[:0]
		}
		s.appendPendingNewline(crlf, out)
		s.resetLine()
		return
	}

	// 非空行收尾：结算未完成的容器/围栏/行内反引号状态。
	switch s.lineState {
	case lsListMarker:
		if s.listMarkerReady {
			s.pushListContainer(s.listMarkerLead + s.listMarkerWidth + 1)
		} else {
			s.canStartIndentedCode = false
		}
	case lsListAfterMarker:
		s.pushListContainer(s.listMarkerLead + s.listMarkerWidth + 1)
	case lsFenceOpen:
		if s.fenceRunLen >= 3 {
			s.openFence()
		} else {
			if s.fenceRunChar == '`' {
				s.finishTickRun(s.fenceRunLen)
			}
			s.canStartIndentedCode = false
		}
	case lsFenceInfo:
		s.openFence()
	case lsFenceClose:
		if s.fenceRunLen >= s.fenceLen {
			s.closeFence()
		}
	case lsFenceCloseTrail:
		s.closeFence()
	case lsBody:
		if !s.inFence {
			if !s.lineIndentedCode {
				if s.curTickRun > 0 {
					s.finishTickRun(s.curTickRun)
					s.curTickRun = 0
				}
				s.escaped = false
				s.canStartIndentedCode = false
			} else {
				s.canStartIndentedCode = true
			}
		}
	}

	s.appendPendingNewline(crlf, out)
	s.resetLine()
}

func (s *Stream) handleNonNewline(b byte, out *strings.Builder) {
	if s.markerState != mcNone {
		s.stepMarker(b, out)
		return
	}

	if !s.lineHadNonWS && (b == ' ' || b == '\t') {
		s.holdLeadingSpace(b, out)
		s.advancePrefixSpace(b)
		return
	}

	if !s.lineHadNonWS {
		if s.quoteOptSpace {
			s.quoteOptSpace = false
		}
		// 首个非空白字节：先检查是否匹配已有容器或关闭未匹配容器。
		if s.matchedContainers < len(s.containers) {
			if s.containers[s.matchedContainers].kind == containerQuote && s.relCol <= 3 && b == '>' {
				s.flushPending(out)
				out.WriteByte(b)
				s.emittedAny = true
				s.lineHadNonWS = true
				s.matchedContainers++
				s.relCol = 0
				s.col++
				s.quoteOptSpace = true
				return
			}
			s.truncateContainers(s.matchedContainers)
		}

		// 处于所有代码块之外、行首 0-3 列缩进且遇到 '<' 时进入标记候选暂扣。
		if !s.inFence && s.inlineTicks == 0 && !s.lineWSFlushed && s.col <= 3 && b == '<' {
			s.markerState = mcPrefix
			s.pendingMarker = append(s.pendingMarker[:0], b)
			s.lineHadNonWS = true
			s.col++
			return
		}

		s.flushPending(out)
		s.lineHadNonWS = true
		out.WriteByte(b)
		s.emittedAny = true
		s.stepMarkdown(b)
		return
	}

	out.WriteByte(b)
	s.emittedAny = true
	s.stepMarkdown(b)
}

func (s *Stream) stepMarker(b byte, out *strings.Builder) {
	switch s.markerState {
	case mcPrefix:
		if b == MarkerPrefix[len(s.pendingMarker)] {
			s.pendingMarker = append(s.pendingMarker, b)
			s.col++
			if len(s.pendingMarker) == len(MarkerPrefix) {
				s.markerState = mcBody
				s.markerDashCount = 0
			}
			return
		}
		s.abortMarkerToBody(out)
		out.WriteByte(b)
		s.emittedAny = true
		s.stepBody(b)
	case mcBody:
		if len(s.pendingMarker) >= maxMarkerLineBytes {
			s.abortMarkerToBody(out)
			out.WriteByte(b)
			s.emittedAny = true
			s.stepBody(b)
			return
		}
		s.pendingMarker = append(s.pendingMarker, b)
		s.col++
		if b == '-' {
			s.markerDashCount++
		} else if b == '>' && s.markerDashCount >= 2 {
			s.markerPayloadEnd = len(s.pendingMarker) - len(MarkerSuffix)
			s.markerState = mcTrail
			s.markerDashCount = 0
		} else {
			s.markerDashCount = 0
		}
	case mcTrail:
		if (b == ' ' || b == '\t') && len(s.pendingMarker) < maxMarkerLineBytes {
			s.pendingMarker = append(s.pendingMarker, b)
			s.col++
			return
		}
		s.abortMarkerToBody(out)
		out.WriteByte(b)
		s.emittedAny = true
		s.stepBody(b)
	}
}

func (s *Stream) abortMarkerToBody(out *strings.Builder) {
	s.flushPending(out)
	if len(s.pendingMarker) > 0 {
		out.Write(s.pendingMarker)
		s.emittedAny = true
		s.feedInlineBytes(s.pendingMarker)
		s.pendingMarker = s.pendingMarker[:0]
	}
	s.markerState = mcNone
	s.lineState = lsBody
}

func (s *Stream) stepMarkdown(b byte) {
	switch s.lineState {
	case lsPrefix:
		if b == ' ' || b == '\t' {
			s.advancePrefixSpace(b)
			return
		}
		if s.quoteOptSpace {
			s.quoteOptSpace = false
		}
		if s.matchedContainers < len(s.containers) {
			if s.containers[s.matchedContainers].kind == containerQuote && s.relCol <= 3 && b == '>' {
				s.matchedContainers++
				s.relCol = 0
				s.col++
				s.quoteOptSpace = true
				return
			}
			s.truncateContainers(s.matchedContainers)
		}
		if s.inFence {
			if s.relCol <= 3 && b == s.fenceChar {
				s.lineState = lsFenceClose
				s.fenceRunLen = 1
				s.col++
				return
			}
			s.lineState = lsBody
			s.col++
			return
		}
		if s.relCol <= 3 {
			switch {
			case b == '>':
				if len(s.containers) < maxContainerDepth {
					s.containers = append(s.containers, container{kind: containerQuote})
					s.matchedContainers = len(s.containers)
				}
				s.relCol = 0
				s.col++
				s.quoteOptSpace = true
				s.inlineTicks = 0
				s.curTickRun = 0
				s.escaped = false
				s.canStartIndentedCode = true
				return
			case b == '`' || b == '~':
				s.lineState = lsFenceOpen
				s.fenceRunChar = b
				s.fenceRunLen = 1
				s.col++
				return
			case b == '-' || b == '+' || b == '*':
				s.lineState = lsListMarker
				s.listMarkerLead = s.relCol
				s.listMarkerWidth = 1
				s.listMarkerDigits = 0
				s.listMarkerReady = true
				s.col++
				return
			case b >= '0' && b <= '9':
				s.lineState = lsListMarker
				s.listMarkerLead = s.relCol
				s.listMarkerWidth = 1
				s.listMarkerDigits = 1
				s.listMarkerReady = false
				s.col++
				return
			}
		}
		if s.relCol >= 4 && s.canStartIndentedCode {
			s.lineIndentedCode = true
		}
		s.lineState = lsBody
		s.stepBody(b)

	case lsListMarker:
		if !s.listMarkerReady {
			if b >= '0' && b <= '9' && s.listMarkerDigits < 9 {
				s.listMarkerDigits++
				s.listMarkerWidth++
				s.col++
				return
			}
			if b == '.' || b == ')' {
				s.listMarkerReady = true
				s.listMarkerWidth++
				s.col++
				return
			}
			s.lineState = lsBody
			s.stepBody(b)
			return
		}
		if b == ' ' || b == '\t' {
			adv := s.spaceAdvance(b)
			s.col += adv
			s.postMarkerSpaces = adv
			s.lineState = lsListAfterMarker
			return
		}
		s.lineState = lsBody
		s.stepBody(b)

	case lsListAfterMarker:
		if b == ' ' || b == '\t' {
			adv := s.spaceAdvance(b)
			s.col += adv
			s.postMarkerSpaces += adv
			return
		}
		var indent int
		if s.postMarkerSpaces <= 4 {
			indent = s.listMarkerLead + s.listMarkerWidth + s.postMarkerSpaces
			s.relCol = 0
		} else {
			indent = s.listMarkerLead + s.listMarkerWidth + 1
			s.relCol = s.postMarkerSpaces - 1
		}
		s.pushListContainer(indent)
		s.lineState = lsPrefix
		s.stepMarkdown(b)

	case lsFenceOpen:
		if b == s.fenceRunChar {
			s.fenceRunLen++
			s.col++
			return
		}
		if s.fenceRunLen >= 3 {
			s.lineState = lsFenceInfo
			s.stepMarkdown(b)
			return
		}
		if s.fenceRunChar == '`' {
			s.finishTickRun(s.fenceRunLen)
		}
		s.lineState = lsBody
		s.stepBody(b)

	case lsFenceInfo:
		if s.fenceRunChar == '`' && b == '`' {
			// 反引号围栏的 info string 不可含反引号：按 CommonMark 退化为行内代码。
			s.finishTickRun(s.fenceRunLen)
			s.lineState = lsBody
			s.stepBody(b)
			return
		}
		s.col++

	case lsFenceClose:
		if b == s.fenceChar {
			s.fenceRunLen++
			s.col++
			return
		}
		if (b == ' ' || b == '\t') && s.fenceRunLen >= s.fenceLen {
			s.lineState = lsFenceCloseTrail
			s.col++
			return
		}
		s.lineState = lsBody
		s.col++

	case lsFenceCloseTrail:
		if b == ' ' || b == '\t' {
			s.col++
			return
		}
		s.lineState = lsBody
		s.col++

	case lsBody:
		s.stepBody(b)
	}
}

func (s *Stream) stepBody(b byte) {
	s.col++
	if s.inFence || s.lineIndentedCode {
		return
	}
	if b == '`' {
		if s.inlineTicks == 0 && s.escaped {
			s.escaped = false
			return
		}
		s.escaped = false
		s.curTickRun++
		return
	}
	if s.curTickRun > 0 {
		s.finishTickRun(s.curTickRun)
		s.curTickRun = 0
	}
	if s.inlineTicks == 0 && b == '\\' {
		s.escaped = !s.escaped
	} else {
		s.escaped = false
	}
}

func (s *Stream) feedInlineBytes(buf []byte) {
	for _, b := range buf {
		s.stepBody(b)
	}
}

func (s *Stream) finishTickRun(n int) {
	if s.inlineTicks == 0 {
		s.inlineTicks = n
	} else if s.inlineTicks == n {
		s.inlineTicks = 0
	}
}

func (s *Stream) spaceAdvance(b byte) int {
	if b == '\t' {
		return 4 - (s.col % 4)
	}
	return 1
}

func (s *Stream) advancePrefixSpace(b byte) {
	adv := s.spaceAdvance(b)
	s.col += adv
	if s.quoteOptSpace {
		s.quoteOptSpace = false
		adv--
	}
	s.relCol += adv
	for s.matchedContainers < len(s.containers) &&
		s.containers[s.matchedContainers].kind == containerList &&
		s.relCol >= s.containers[s.matchedContainers].indent {
		s.relCol -= s.containers[s.matchedContainers].indent
		s.matchedContainers++
	}
}

func (s *Stream) truncateContainers(n int) {
	s.containers = s.containers[:n]
	s.inlineTicks = 0
	s.curTickRun = 0
	s.escaped = false
	if s.inFence && len(s.containers) < s.fenceDepth {
		s.inFence = false
	}
}

func (s *Stream) pushListContainer(indent int) {
	if len(s.containers) < maxContainerDepth {
		s.containers = append(s.containers, container{kind: containerList, indent: indent})
		s.matchedContainers = len(s.containers)
	}
	s.inlineTicks = 0
	s.curTickRun = 0
	s.escaped = false
	s.canStartIndentedCode = true
}

func (s *Stream) openFence() {
	s.inFence = true
	s.fenceChar = s.fenceRunChar
	s.fenceLen = s.fenceRunLen
	s.fenceDepth = len(s.containers)
	s.inlineTicks = 0
	s.curTickRun = 0
	s.escaped = false
	s.canStartIndentedCode = false
}

func (s *Stream) closeFence() {
	s.inFence = false
	s.inlineTicks = 0
	s.curTickRun = 0
	s.escaped = false
	s.canStartIndentedCode = true
}

func (s *Stream) resetLine() {
	s.lineState = lsPrefix
	s.col = 0
	s.relCol = 0
	s.matchedContainers = 0
	s.quoteOptSpace = false
	s.lineHadNonWS = false
	s.lineWSFlushed = false
	s.lineIndentedCode = false
	s.listMarkerLead = 0
	s.listMarkerWidth = 0
	s.listMarkerDigits = 0
	s.listMarkerReady = false
	s.postMarkerSpaces = 0
	s.fenceRunChar = 0
	s.fenceRunLen = 0
}

func (s *Stream) holdLeadingSpace(b byte, out *strings.Builder) {
	if s.lineWSFlushed {
		out.WriteByte(b)
		s.emittedAny = true
		return
	}
	if len(s.pendingLineWS) >= maxPendingWSBytes {
		s.flushPending(out)
		out.WriteByte(b)
		s.emittedAny = true
		s.lineWSFlushed = true
		return
	}
	s.pendingLineWS = append(s.pendingLineWS, b)
}

func (s *Stream) appendPendingWS(data []byte, out *strings.Builder) {
	if len(s.pendingWS)+len(data) > maxPendingWSBytes {
		s.flushPendingWSKeepLastNL(out)
	}
	if len(data) > maxPendingWSBytes {
		s.flushPendingWSOnly(out)
		out.Write(data)
		s.emittedAny = true
		return
	}
	s.pendingWS = append(s.pendingWS, data...)
}

func (s *Stream) appendPendingNewline(crlf bool, out *strings.Builder) {
	need := 1
	if crlf {
		need = 2
	}
	if len(s.pendingWS)+need > maxPendingWSBytes {
		s.flushPendingWSKeepLastNL(out)
	}
	if crlf {
		s.pendingWS = append(s.pendingWS, '\r', '\n')
	} else {
		s.pendingWS = append(s.pendingWS, '\n')
	}
}

func (s *Stream) flushPendingWSOnly(out *strings.Builder) {
	if len(s.pendingWS) > 0 {
		out.Write(s.pendingWS)
		s.pendingWS = s.pendingWS[:0]
		s.emittedAny = true
	}
	s.pendingWSDroppable = false
}

// flushPendingWSKeepLastNL 在暂扣空白触达上限时刷出早期字节，保留末尾最近一个换行，
// 保证即使紧跟数千空行后出现合法注释行，仍能剥离其紧邻前置换行且总内存严格有界。
func (s *Stream) flushPendingWSKeepLastNL(out *strings.Builder) {
	n := len(s.pendingWS)
	if n == 0 {
		return
	}
	keep := 0
	if s.pendingWS[n-1] == '\n' {
		keep = 1
		if n >= 2 && s.pendingWS[n-2] == '\r' {
			keep = 2
		}
	}
	cut := n - keep
	if cut > 0 {
		out.Write(s.pendingWS[:cut])
		copy(s.pendingWS, s.pendingWS[cut:])
		s.pendingWS = s.pendingWS[:keep]
		s.emittedAny = true
	}
	s.pendingWSDroppable = false
}

func (s *Stream) flushPending(out *strings.Builder) {
	if len(s.pendingWS) > 0 {
		out.Write(s.pendingWS)
		s.pendingWS = s.pendingWS[:0]
		s.emittedAny = true
	}
	s.pendingWSDroppable = false
	if len(s.pendingLineWS) > 0 {
		out.Write(s.pendingLineWS)
		s.pendingLineWS = s.pendingLineWS[:0]
		s.emittedAny = true
	}
}
