package com.dzshzx.zeta.ui.markdown

/**
 * 流式思考尾部预览窗口：从可能数万字符的长思考文本中截出末尾约 [WINDOW_TARGET_LINES] 行（最多 [WINDOW_MAX_CHARS] 字符），
 * 并在截点落在未闭合围栏或块公式内时做安全修复，避免 `ThinkingTail` 每帧重解析全文或触发重型组件。
 *
 * 按思考步骤 id 持有实例时，流式单调追加只增量扫描新增的 `\n` 完整行；若文本缩短或抽样指纹不匹配则自动重置重扫。
 */
internal class ThinkingTailWindow {
    // 固定 64 槽环形缓冲：buildWindow 最多回看 WINDOW_TARGET_LINES(16) - 1 + MATH_BACKTRACK_MAX_LINES(24) = 39
    // 行 < 64
    private val lineStarts = IntArray(RING_CAPACITY)
    private val lineEnds = IntArray(RING_CAPACITY)
    private val fenceAtStart = arrayOfNulls<FenceState>(RING_CAPACITY)
    private val mathAtStart = ByteArray(RING_CAPACITY)
    private val mathOpenLineAtStart = IntArray(RING_CAPACITY)
    private var completedLines = 0

    // 已提交进数组的前缀终点（若 > 0，其前一个字符必为 '\n'）
    private var scannedEnd = 0
    // 未完成尾行已确认不含 '\n' 的最远位置及首/中/尾校验锚点，防止超长单行追加退化为 O(L^2)
    private var tailScannedOffset = 0
    private var tailHeadAnchor: String? = null
    private var tailMidAnchor: String? = null
    private var tailMidOffset = 0
    private var tailEndAnchor: String? = null
    private var currentFence: FenceState? = null
    private var currentMath: Byte = MATH_NONE
    private var currentMathOpenLine: Int = -1

    // O(1) 抽样指纹，避免每次流式追加做 O(N) 全串 startsWith
    private var prevLength = 0
    private var prevScannedEnd = 0
    private var anchorCount = 0
    private val anchorOffsets = IntArray(ANCHOR_CAPACITY)
    private val anchorSnippets = arrayOfNulls<String>(ANCHOR_CAPACITY)

    fun slice(text: String): String {
        if (
            text.length <= SHORT_MAX_CHARS &&
                countLinesUpTo(text, SHORT_MAX_LINES + 1) <= SHORT_MAX_LINES
        ) {
            if (prevLength > 0) reset()
            return text
        }
        if (!matchesSnapshot(text)) {
            reset()
        }
        advanceCompletedLines(text)
        recordSnapshot(text)
        return buildWindow(text)
    }

    private fun reset() {
        completedLines = 0
        scannedEnd = 0
        tailScannedOffset = 0
        tailHeadAnchor = null
        tailMidAnchor = null
        tailMidOffset = 0
        tailEndAnchor = null
        currentFence = null
        currentMath = MATH_NONE
        currentMathOpenLine = -1
        prevLength = 0
        prevScannedEnd = 0
        anchorCount = 0
        anchorSnippets.fill(null)
        fenceAtStart.fill(null)
    }

    private fun matchesSnapshot(text: String): Boolean {
        if (prevScannedEnd == 0) return text.length >= prevLength
        if (text.length < prevLength || prevScannedEnd > text.length) return false
        if (text[prevScannedEnd - 1] != '\n') return false
        for (i in 0 until anchorCount) {
            val snippet = anchorSnippets[i] ?: continue
            val offset = anchorOffsets[i]
            if (offset + snippet.length > text.length) return false
            if (!text.regionMatches(offset, snippet, 0, snippet.length)) return false
        }
        return true
    }

    private fun recordSnapshot(text: String) {
        prevLength = text.length
        if (scannedEnd == prevScannedEnd) return
        prevScannedEnd = scannedEnd
        anchorCount = 0
        if (scannedEnd == 0) return
        addAnchor(text, 0, minOf(ANCHOR_EDGE_LEN, scannedEnd))
        if (scannedEnd > ANCHOR_EDGE_LEN * 2) {
            addAnchor(text, scannedEnd / 4, minOf(ANCHOR_MID_LEN, scannedEnd - scannedEnd / 4))
            addAnchor(text, scannedEnd / 2, minOf(ANCHOR_MID_LEN, scannedEnd - scannedEnd / 2))
            val q3 = (scannedEnd / 4) * 3
            addAnchor(text, q3, minOf(ANCHOR_MID_LEN, scannedEnd - q3))
        }
        val tailStart = maxOf(0, scannedEnd - ANCHOR_EDGE_LEN)
        addAnchor(text, tailStart, scannedEnd - tailStart)
    }

    private fun tailMatchesCheckpoint(text: String): Boolean {
        if (tailScannedOffset <= scannedEnd || tailScannedOffset > text.length) return false
        val head = tailHeadAnchor ?: return false
        val mid = tailMidAnchor ?: return false
        val end = tailEndAnchor ?: return false
        if (!text.regionMatches(scannedEnd, head, 0, head.length)) return false
        if (!text.regionMatches(tailMidOffset, mid, 0, mid.length)) return false
        return text.regionMatches(tailScannedOffset - end.length, end, 0, end.length)
    }

    private fun recordTailCheckpoint(text: String, pos: Int) {
        tailScannedOffset = text.length
        val tailLen = text.length - pos
        if (tailLen >= TAIL_ANCHOR_MIN_LEN) {
            val anchorLen = minOf(TAIL_ANCHOR_LEN, tailLen)
            tailHeadAnchor = text.substring(pos, pos + anchorLen)
            tailMidOffset = pos + (tailLen - anchorLen) / 2
            tailMidAnchor = text.substring(tailMidOffset, tailMidOffset + anchorLen)
            tailEndAnchor = text.substring(text.length - anchorLen, text.length)
        } else {
            tailHeadAnchor = null
            tailMidAnchor = null
            tailMidOffset = 0
            tailEndAnchor = null
        }
    }

    private fun addAnchor(text: String, offset: Int, len: Int) {
        if (len <= 0 || anchorCount >= ANCHOR_CAPACITY) return
        anchorOffsets[anchorCount] = offset
        anchorSnippets[anchorCount] = text.substring(offset, offset + len)
        anchorCount++
    }

    private fun advanceCompletedLines(text: String) {
        var pos = scannedEnd
        var searchFrom = if (tailMatchesCheckpoint(text)) tailScannedOffset else pos
        while (pos < text.length) {
            val nl = text.indexOf('\n', searchFrom)
            if (nl < 0) {
                recordTailCheckpoint(text, pos)
                break
            }
            val idx = completedLines
            val slot = idx and RING_MASK
            lineStarts[slot] = pos
            lineEnds[slot] = nl
            fenceAtStart[slot] = currentFence
            mathAtStart[slot] = currentMath
            mathOpenLineAtStart[slot] = currentMathOpenLine
            val quote = scanQuotePrefix(text, pos, nl)
            val brokenQuoteFence =
                currentFence != null && isQuotedFenceBroken(currentFence!!, unpackQuoteDepth(quote))
            val nextFence = nextFenceState(text, pos, nl, currentFence, quote)
            val fenceActive = (!brokenQuoteFence && currentFence != null) || nextFence != null
            val packedMath =
                nextMathState(
                    text,
                    pos,
                    nl,
                    currentMath,
                    currentMathOpenLine,
                    idx,
                    fenceActive = fenceActive,
                    quoteEnd = unpackQuoteEnd(quote),
                )
            currentFence = nextFence
            currentMath = unpackMathKind(packedMath)
            currentMathOpenLine = unpackMathOpenLine(packedMath)
            completedLines = idx + 1
            pos = nl + 1
            searchFrom = pos
        }
        if (pos >= text.length) {
            tailScannedOffset = pos
            tailHeadAnchor = null
            tailMidAnchor = null
            tailMidOffset = 0
            tailEndAnchor = null
        }
        scannedEnd = pos
    }

    private fun buildWindow(text: String): String {
        val tailStart = scannedEnd
        val tailEnd = text.length
        val totalLines = completedLines + 1
        val lastLine = completedLines

        fun startOf(line: Int): Int =
            if (line < completedLines) lineStarts[line and RING_MASK] else tailStart
        fun endOf(line: Int): Int =
            if (line < completedLines) lineEnds[line and RING_MASK] else tailEnd
        fun fenceIn(line: Int): FenceState? =
            if (line < completedLines) fenceAtStart[line and RING_MASK] else currentFence
        fun mathIn(line: Int): Byte =
            if (line < completedLines) mathAtStart[line and RING_MASK] else currentMath
        fun mathOpenIn(line: Int): Int =
            if (line < completedLines) mathOpenLineAtStart[line and RING_MASK]
            else currentMathOpenLine

        // 单行超长（无换行）直接做代理对安全的尾部截断
        if (tailEnd - tailStart > WINDOW_MAX_CHARS) {
            val cutPos = safeTailOffset(text, tailStart, tailEnd, SINGLE_LINE_TAIL_CHARS)
            val fence = fenceIn(lastLine)
            return if (fence != null) {
                fence.safeOpener + "\n" + text.substring(cutPos)
            } else {
                text.substring(cutPos)
            }
        }

        // 从末尾往前挑最多 WINDOW_TARGET_LINES 行且总长 <= WINDOW_MAX_CHARS 的窗口起点
        var windowStartLine = lastLine
        while (windowStartLine > 0) {
            val candidate = windowStartLine - 1
            val linesCount = totalLines - candidate
            val charsCount = tailEnd - startOf(candidate)
            if (linesCount > WINDOW_TARGET_LINES || charsCount > WINDOW_MAX_CHARS) break
            windowStartLine = candidate
        }

        // 优先在窗口前半段找处于普通文本（非围栏、非块公式）内的空行作为截点
        var cutLine = windowStartLine
        val midLine = windowStartLine + (totalLines - windowStartLine) / 2
        for (line in windowStartLine until midLine) {
            if (
                fenceIn(line) == null &&
                    mathIn(line) == MATH_NONE &&
                    isBlankRange(text, startOf(line), endOf(line))
            ) {
                cutLine = line + 1
                break
            }
        }

        val cutFence = fenceIn(cutLine)
        if (cutFence != null) {
            return emitWindow(text, cutLine, totalLines, ::startOf, ::endOf, cutFence)
        }

        // 截点落在多行 $$ 或 \[ 块公式内时，在安全上限内回溯到开定界符行；超限则纯文本尾截不留残缺伪公式
        val cutMath = mathIn(cutLine)
        if (cutMath != MATH_NONE) {
            val openLine = mathOpenIn(cutLine)
            val closeLine =
                findMathCloseLine(
                    text,
                    cutLine,
                    lastLine,
                    cutMath,
                    ::startOf,
                    ::endOf,
                    ::fenceIn,
                )
            val spanEndLine = closeLine ?: lastLine
            val canBacktrack =
                openLine >= 0 &&
                    cutLine - openLine <= MATH_BACKTRACK_MAX_LINES &&
                    startOf(cutLine) - startOf(openLine) <= MATH_BACKTRACK_MAX_CHARS &&
                    spanEndLine - openLine + 1 <= MATH_BACKTRACK_MAX_LINES &&
                    endOf(spanEndLine) - startOf(openLine) <= MATH_BACKTRACK_MAX_CHARS
            if (canBacktrack) {
                return emitWindow(
                    text,
                    openLine,
                    totalLines,
                    ::startOf,
                    ::endOf,
                    initialFence = null,
                )
            }
            if (
                closeLine != null &&
                    closeLine + 1 < totalLines &&
                    !isBlankRange(text, startOf(closeLine + 1), tailEnd)
            ) {
                val afterLine = closeLine + 1
                return emitWindow(
                    text,
                    afterLine,
                    totalLines,
                    ::startOf,
                    ::endOf,
                    initialFence = fenceIn(afterLine),
                )
            }
            return plainFallbackTail(text, startOf(cutLine), tailEnd, cutMath)
        }

        return emitWindow(text, cutLine, totalLines, ::startOf, ::endOf, initialFence = null)
    }

    private fun findMathCloseLine(
        text: String,
        fromLine: Int,
        lastLine: Int,
        mathKind: Byte,
        startOf: (Int) -> Int,
        endOf: (Int) -> Int,
        fenceIn: (Int) -> FenceState?,
    ): Int? {
        val token = if (mathKind == MATH_DOLLAR) "$$" else "\\]"
        for (line in fromLine..lastLine) {
            val s = startOf(line)
            val e = endOf(line)
            val quote = scanQuotePrefix(text, s, e)
            if (isFenceActiveOnLine(text, s, e, fenceIn(line), quote)) continue
            if (hasUnescapedToken(text, s, e, token)) return line
        }
        return null
    }

    private fun emitWindow(
        text: String,
        cutLine: Int,
        totalLines: Int,
        startOf: (Int) -> Int,
        endOf: (Int) -> Int,
        initialFence: FenceState?,
    ): String {
        val windowStart = startOf(cutLine)
        var sb: StringBuilder? =
            if (initialFence != null) {
                StringBuilder(text.length - windowStart + initialFence.safeOpener.length + 1)
                    .append(initialFence.safeOpener)
                    .append('\n')
            } else {
                null
            }
        var current = initialFence
        for (line in cutLine until totalLines) {
            val s = startOf(line)
            val e = endOf(line)
            val quote = scanQuotePrefix(text, s, e)
            if (current != null && isQuotedFenceBroken(current, unpackQuoteDepth(quote))) {
                current = null
            }
            if (current == null) {
                val opened = parseFenceOpen(text, s, e, quote)
                if (opened != null) {
                    if (isHeavyFenceLanguage(opened.language)) {
                        val out =
                            sb
                                ?: StringBuilder(text.length - windowStart)
                                    .append(text, windowStart, s)
                                    .also { sb = it }
                        out.append(opened.safeOpener)
                    } else {
                        sb?.append(text, s, e)
                    }
                    current = opened
                } else {
                    sb?.append(text, s, e)
                }
            } else {
                sb?.append(text, s, e)
                if (closesFence(text, s, e, current, quote)) {
                    current = null
                }
            }
            if (line < totalLines - 1) sb?.append('\n')
        }
        return sb?.toString() ?: if (windowStart == 0) text else text.substring(windowStart)
    }

    private fun plainFallbackTail(
        text: String,
        fromOffset: Int,
        endOffset: Int,
        mathKind: Byte,
    ): String {
        val token = if (mathKind == MATH_DOLLAR) "$$" else "\\]"
        var tailEnd = endOffset
        // 去掉因截掉开定界符而孤立落在末尾的块公式闭定界符行
        while (tailEnd > fromOffset) {
            val prevNl = text.lastIndexOf('\n', tailEnd - 1)
            val lineStart = if (prevNl < fromOffset) fromOffset else prevNl + 1
            val trimmed = text.substring(lineStart, tailEnd).trim()
            if (trimmed == token || trimmed.isEmpty()) {
                tailEnd = if (prevNl < fromOffset) fromOffset else prevNl
                if (tailEnd > fromOffset && text[tailEnd - 1] == '\r') tailEnd--
            } else {
                break
            }
        }
        val cutPos = safeTailOffset(text, fromOffset, tailEnd, SINGLE_LINE_TAIL_CHARS)
        return text.substring(cutPos, tailEnd)
    }

    private companion object {
        const val RING_CAPACITY = 64
        const val RING_MASK = RING_CAPACITY - 1
        const val SHORT_MAX_LINES = 16
        const val SHORT_MAX_CHARS = 1_600
        const val WINDOW_TARGET_LINES = 16
        const val WINDOW_MAX_CHARS = 1_800
        const val SINGLE_LINE_TAIL_CHARS = 1_400
        const val MATH_BACKTRACK_MAX_LINES = 24
        const val MATH_BACKTRACK_MAX_CHARS = 1_500

        const val ANCHOR_CAPACITY = 5
        const val ANCHOR_EDGE_LEN = 64
        const val ANCHOR_MID_LEN = 32
        const val TAIL_ANCHOR_MIN_LEN = 256
        const val TAIL_ANCHOR_LEN = 16
    }
}

/** 无状态便捷入口，等价于新建 [ThinkingTailWindow] 后调用 [ThinkingTailWindow.slice]。 */
internal fun sliceThinkingTail(text: String): String = ThinkingTailWindow().slice(text)

private const val MATH_NONE: Byte = 0
private const val MATH_DOLLAR: Byte = 1
private const val MATH_BRACKET: Byte = 2

private data class FenceState(
    val marker: String,
    val quotePrefix: String,
    val quoteDepth: Int,
    val indent: String,
    val language: String,
    val info: String,
) {
    /** 重建开行文本；重型渲染块语言已在构造处清空 [info]，避免尾窗预览触发重型组件。 */
    val safeOpener: String
        get() = quotePrefix + indent + marker + info
}

private fun countLinesUpTo(text: String, limit: Int): Int {
    var lines = 1
    var i = 0
    while (i < text.length) {
        if (text[i] == '\n') {
            lines++
            if (lines >= limit) return lines
        }
        i++
    }
    return lines
}

private fun safeTailOffset(text: String, minStart: Int, end: Int, maxChars: Int): Int {
    var cut = maxOf(minStart, end - maxChars)
    if (cut < end && Character.isLowSurrogate(text[cut])) {
        cut++
    }
    return cut
}

private fun isQuotedFenceBroken(open: FenceState, quoteDepth: Int): Boolean =
    open.quoteDepth > 0 && quoteDepth < open.quoteDepth

private fun isFenceActiveOnLine(
    text: String,
    start: Int,
    end: Int,
    openFence: FenceState?,
    quote: Long,
): Boolean {
    val broken = openFence != null && isQuotedFenceBroken(openFence, unpackQuoteDepth(quote))
    return (!broken && openFence != null) || parseFenceOpen(text, start, end, quote) != null
}

private fun nextFenceState(
    text: String,
    start: Int,
    end: Int,
    open: FenceState?,
    quote: Long,
): FenceState? =
    when {
        open == null -> parseFenceOpen(text, start, end, quote)
        // CommonMark §5.1：引用块内围栏遇到较浅引用行即在此行之前终止，随后此行按新围栏重新解析
        isQuotedFenceBroken(open, unpackQuoteDepth(quote)) ->
            parseFenceOpen(text, start, end, quote)
        closesFence(text, start, end, open, quote) -> null
        else -> open
    }

private fun parseFenceOpen(text: String, start: Int, end: Int, quote: Long): FenceState? {
    val quoteEnd = unpackQuoteEnd(quote)
    val quoteDepth = unpackQuoteDepth(quote)
    val lead = scanFenceIndent(text, quoteEnd, end)
    val token = scanFenceTokenAt(text, lead, end)
    if (!token.isOpen) return null
    val markerEnd = lead + token.length
    // 反引号围栏的 info string 不能含反引号，避免把行内代码误判为围栏开行
    if (token.char == '`') {
        for (k in markerEnd until end) {
            if (text[k] == '`') return null
        }
    }
    val quotePrefix = if (quoteEnd > start) text.substring(start, quoteEnd) else ""
    val indentStr = if (lead > quoteEnd) text.substring(quoteEnd, lead) else ""
    val marker = text.substring(lead, markerEnd)
    val info = text.substring(markerEnd, end).trim()
    val lang = extractFenceLang(info)
    return FenceState(
        marker = marker,
        quotePrefix = quotePrefix,
        quoteDepth = quoteDepth,
        indent = indentStr,
        language = lang,
        info = if (isHeavyFenceLanguage(lang)) "" else info,
    )
}

private fun closesFence(
    text: String,
    start: Int,
    end: Int,
    open: FenceState,
    quote: Long,
): Boolean {
    val quoteEnd = unpackQuoteEnd(quote)
    val quoteDepth = unpackQuoteDepth(quote)
    // 引用块内围栏遇到较浅引用的空行时随引用块一起结束
    if (open.quoteDepth > 0 && quoteDepth < open.quoteDepth) {
        return isBlankRange(text, quoteEnd, end)
    }
    if (quoteDepth != open.quoteDepth) return false
    val lead = scanFenceIndent(text, quoteEnd, end)
    val token = scanFenceTokenAt(text, lead, end)
    if (!token.isOpen || token.char != open.marker[0] || token.length < open.marker.length) {
        return false
    }
    return isBlankRange(text, lead + token.length, end)
}

private fun extractFenceLang(info: String): String {
    if (info.isEmpty()) return ""
    var end = 0
    while (end < info.length && !info[end].isWhitespace()) end++
    return info.substring(0, end)
}

private fun packMathState(kind: Byte, openLine: Int): Long =
    (kind.toLong() shl 32) or (openLine.toLong() and 0xFFFFFFFFL)

private fun unpackMathKind(packed: Long): Byte = (packed ushr 32).toByte()

private fun unpackMathOpenLine(packed: Long): Int = packed.toInt()

private fun nextMathState(
    text: String,
    start: Int,
    end: Int,
    current: Byte,
    currentOpenLine: Int,
    lineIndex: Int,
    fenceActive: Boolean,
    quoteEnd: Int,
): Long {
    if (fenceActive) return packMathState(current, currentOpenLine)
    var s = quoteEnd
    var e = end
    while (s < e && text[s].isWhitespace()) s++
    while (e > s && text[e - 1].isWhitespace()) e--
    if (s == e) return packMathState(current, currentOpenLine)
    return when (current) {
        MATH_NONE ->
            when {
                startsWithToken(text, s, e, "$$") ->
                    if (e - s == 2 || !hasUnescapedToken(text, s + 2, e, "$$")) {
                        packMathState(MATH_DOLLAR, lineIndex)
                    } else {
                        packMathState(MATH_NONE, -1)
                    }
                startsWithToken(text, s, e, "\\[") ->
                    if (e - s == 2 || !hasUnescapedToken(text, s + 2, e, "\\]")) {
                        packMathState(MATH_BRACKET, lineIndex)
                    } else {
                        packMathState(MATH_NONE, -1)
                    }
                else -> packMathState(MATH_NONE, -1)
            }
        MATH_DOLLAR ->
            if (hasUnescapedToken(text, s, e, "$$")) packMathState(MATH_NONE, -1)
            else packMathState(MATH_DOLLAR, currentOpenLine)
        MATH_BRACKET ->
            if (hasUnescapedToken(text, s, e, "\\]")) packMathState(MATH_NONE, -1)
            else packMathState(MATH_BRACKET, currentOpenLine)
        else -> packMathState(MATH_NONE, -1)
    }
}

private fun startsWithToken(text: String, start: Int, end: Int, token: String): Boolean =
    end - start >= token.length && text[start] == token[0] && text[start + 1] == token[1]

private fun hasUnescapedToken(text: String, from: Int, end: Int, token: String): Boolean {
    val first = token[0]
    val second = token[1]
    var i = from
    while (i + 1 < end) {
        if (text[i] == first && text[i + 1] == second && !isEscaped(text, from, i)) {
            return true
        }
        i++
    }
    return false
}

private fun isEscaped(text: String, minStart: Int, pos: Int): Boolean {
    var backslashes = 0
    var k = pos - 1
    while (k >= minStart && text[k] == '\\') {
        backslashes++
        k--
    }
    return backslashes % 2 == 1
}
