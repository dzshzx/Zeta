package com.dzshzx.zeta.ui.chat

/**
 * 流式思考尾部预览窗口：从可能数万字符的长思考文本中截出末尾约 [WINDOW_TARGET_LINES] 行（最多 [WINDOW_MAX_CHARS] 字符），
 * 并在截点落在未闭合围栏或块公式内时做安全修复，避免 `ThinkingTail` 每帧重解析全文或触发重型组件。
 *
 * 按思考步骤 id 持有实例时，流式单调追加只增量扫描新增的 `\n` 完整行；若文本缩短或抽样指纹不匹配则自动重置重扫。
 */
internal class ThinkingTailWindow {
    private var lineStarts = IntArray(64)
    private var lineEnds = IntArray(64)
    private var fenceAtStart = arrayOfNulls<FenceState>(64)
    private var mathAtStart = ByteArray(64)
    private var mathOpenLineAtStart = IntArray(64)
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

    private fun ensureCapacity(needed: Int) {
        if (needed <= lineStarts.size) return
        val newCap = maxOf(lineStarts.size * 2, needed)
        lineStarts = lineStarts.copyOf(newCap)
        lineEnds = lineEnds.copyOf(newCap)
        fenceAtStart = fenceAtStart.copyOf(newCap)
        mathAtStart = mathAtStart.copyOf(newCap)
        mathOpenLineAtStart = mathOpenLineAtStart.copyOf(newCap)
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
            ensureCapacity(idx + 1)
            lineStarts[idx] = pos
            lineEnds[idx] = nl
            fenceAtStart[idx] = currentFence
            mathAtStart[idx] = currentMath
            mathOpenLineAtStart[idx] = currentMathOpenLine
            val brokenQuoteFence =
                currentFence != null && isQuotedFenceBroken(text, pos, nl, currentFence!!)
            val nextFence = nextFenceState(text, pos, nl, currentFence)
            val (nextMath, nextMathOpen) =
                nextMathState(
                    text,
                    pos,
                    nl,
                    currentMath,
                    currentMathOpenLine,
                    idx,
                    fenceActive = (!brokenQuoteFence && currentFence != null) || nextFence != null,
                )
            currentFence = nextFence
            currentMath = nextMath
            currentMathOpenLine = nextMathOpen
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

        fun startOf(line: Int): Int = if (line < completedLines) lineStarts[line] else tailStart
        fun endOf(line: Int): Int = if (line < completedLines) lineEnds[line] else tailEnd
        fun fenceIn(line: Int): FenceState? =
            if (line < completedLines) fenceAtStart[line] else currentFence
        fun mathIn(line: Int): Byte = if (line < completedLines) mathAtStart[line] else currentMath
        fun mathOpenIn(line: Int): Int =
            if (line < completedLines) mathOpenLineAtStart[line] else currentMathOpenLine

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
                    isRangeBlank(text, startOf(line), endOf(line))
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
                    !isRangeBlank(text, startOf(closeLine + 1), tailEnd)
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
            val openFence = fenceIn(line)
            val brokenQuoteFence = openFence != null && isQuotedFenceBroken(text, s, e, openFence)
            val activeFence =
                (!brokenQuoteFence && openFence != null) ||
                    ((openFence == null || brokenQuoteFence) && parseFenceOpen(text, s, e) != null)
            if (activeFence) continue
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
            if (current != null && isQuotedFenceBroken(text, s, e, current)) {
                current = null
            }
            if (current == null) {
                val opened = parseFenceOpen(text, s, e)
                if (opened != null) {
                    if (isHeavyFenceLang(opened.language)) {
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
                if (closesFence(text, s, e, current)) {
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

private const val MAX_FENCE_INDENT = 3
private const val MIN_FENCE_LEN = 3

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
    /** 重建开行文本；`mermaid` / `carousel` 已在构造处清空 [info]，避免尾窗预览触发重型组件。 */
    val safeOpener: String
        get() = quotePrefix + indent + marker + info
}

private fun isHeavyFenceLang(lang: String): Boolean =
    lang.equals("mermaid", ignoreCase = true) || lang.equals("carousel", ignoreCase = true)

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

private fun isRangeBlank(text: String, start: Int, end: Int): Boolean {
    for (i in start until end) {
        if (!text[i].isWhitespace()) return false
    }
    return true
}

private fun scanQuotePrefix(text: String, start: Int, end: Int): Pair<Int, Int> {
    var i = start
    var depth = 0
    while (i < end) {
        var spaces = 0
        var j = i
        while (j < end && text[j] == ' ' && spaces <= MAX_FENCE_INDENT) {
            j++
            spaces++
        }
        if (spaces > MAX_FENCE_INDENT || j >= end || text[j] != '>') break
        depth++
        j++
        if (j < end && text[j] == ' ') j++
        i = j
    }
    return i to depth
}

private fun isQuotedFenceBroken(text: String, start: Int, end: Int, open: FenceState): Boolean {
    if (open.quoteDepth <= 0) return false
    val (_, quoteDepth) = scanQuotePrefix(text, start, end)
    return quoteDepth < open.quoteDepth
}

private fun nextFenceState(text: String, start: Int, end: Int, open: FenceState?): FenceState? =
    when {
        open == null -> parseFenceOpen(text, start, end)
        // CommonMark §5.1：引用块内围栏遇到较浅引用行即在此行之前终止，随后此行按新围栏重新解析
        isQuotedFenceBroken(text, start, end, open) -> parseFenceOpen(text, start, end)
        closesFence(text, start, end, open) -> null
        else -> open
    }

private fun parseFenceOpen(text: String, start: Int, end: Int): FenceState? {
    val (quoteEnd, quoteDepth) = scanQuotePrefix(text, start, end)
    var i = quoteEnd
    var indent = 0
    while (i < end && text[i] == ' ' && indent <= MAX_FENCE_INDENT) {
        i++
        indent++
    }
    if (indent > MAX_FENCE_INDENT || i >= end) return null
    val markerChar = text[i]
    if (markerChar != '`' && markerChar != '~') return null
    var markerEnd = i
    while (markerEnd < end && text[markerEnd] == markerChar) markerEnd++
    if (markerEnd - i < MIN_FENCE_LEN) return null
    // 反引号围栏的 info string 不能含反引号，避免把行内代码误判为围栏开行
    if (markerChar == '`') {
        for (k in markerEnd until end) {
            if (text[k] == '`') return null
        }
    }
    val quotePrefix = if (quoteEnd > start) text.substring(start, quoteEnd) else ""
    val indentStr = if (indent > 0) text.substring(quoteEnd, i) else ""
    val marker = text.substring(i, markerEnd)
    val info = text.substring(markerEnd, end).trim()
    val lang = extractFenceLang(info)
    return FenceState(
        marker = marker,
        quotePrefix = quotePrefix,
        quoteDepth = quoteDepth,
        indent = indentStr,
        language = lang,
        info = if (isHeavyFenceLang(lang)) "" else info,
    )
}

private fun closesFence(text: String, start: Int, end: Int, open: FenceState): Boolean {
    val (quoteEnd, quoteDepth) = scanQuotePrefix(text, start, end)
    // 引用块内围栏遇到较浅引用的空行时随引用块一起结束
    if (open.quoteDepth > 0 && quoteDepth < open.quoteDepth) {
        return isRangeBlank(text, quoteEnd, end)
    }
    if (quoteDepth != open.quoteDepth) return false
    var i = quoteEnd
    var indent = 0
    while (i < end && text[i] == ' ' && indent <= MAX_FENCE_INDENT) {
        i++
        indent++
    }
    if (indent > MAX_FENCE_INDENT || i >= end) return false
    val c = open.marker[0]
    if (text[i] != c) return false
    var markerEnd = i
    while (markerEnd < end && text[markerEnd] == c) markerEnd++
    if (markerEnd - i < open.marker.length) return false
    return isRangeBlank(text, markerEnd, end)
}

private fun extractFenceLang(info: String): String {
    if (info.isEmpty()) return ""
    var end = 0
    while (end < info.length && !info[end].isWhitespace()) end++
    return info.substring(0, end)
}

private fun nextMathState(
    text: String,
    start: Int,
    end: Int,
    current: Byte,
    currentOpenLine: Int,
    lineIndex: Int,
    fenceActive: Boolean,
): Pair<Byte, Int> {
    if (fenceActive) return current to currentOpenLine
    val (quoteEnd, _) = scanQuotePrefix(text, start, end)
    var s = quoteEnd
    var e = end
    while (s < e && text[s].isWhitespace()) s++
    while (e > s && text[e - 1].isWhitespace()) e--
    if (s == e) return current to currentOpenLine
    return when (current) {
        MATH_NONE ->
            when {
                startsWithToken(text, s, e, "$$") ->
                    if (e - s == 2 || !hasUnescapedToken(text, s + 2, e, "$$")) {
                        MATH_DOLLAR to lineIndex
                    } else {
                        MATH_NONE to -1
                    }
                startsWithToken(text, s, e, "\\[") ->
                    if (e - s == 2 || !hasUnescapedToken(text, s + 2, e, "\\]")) {
                        MATH_BRACKET to lineIndex
                    } else {
                        MATH_NONE to -1
                    }
                else -> MATH_NONE to -1
            }
        MATH_DOLLAR ->
            if (hasUnescapedToken(text, s, e, "$$")) MATH_NONE to -1
            else MATH_DOLLAR to currentOpenLine
        MATH_BRACKET ->
            if (hasUnescapedToken(text, s, e, "\\]")) MATH_NONE to -1
            else MATH_BRACKET to currentOpenLine
        else -> MATH_NONE to -1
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
