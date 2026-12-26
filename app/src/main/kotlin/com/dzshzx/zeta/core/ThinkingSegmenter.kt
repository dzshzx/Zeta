package com.dzshzx.zeta.core

import androidx.compose.runtime.Immutable

/** 首个闭合正文段的最小 Unicode code point 阈值，优先缩短首段译文可见延迟。 */
const val DEFAULT_FIRST_SEGMENT_MIN_RUNES = 160

/** 后续闭合正文段贪心合并的目标最小 Unicode code point 阈值。 */
const val DEFAULT_SEGMENT_MIN_RUNES = 1000

/** 单个正文段的软上限（Unicode code point）；超长单段按换行/句末标点/空白/code point 细分。 */
const val DEFAULT_SEGMENT_SOFT_MAX_RUNES = 1800

/**
 * 思维链前缀确定性切分出的单个语义段；按序拼接 `text + separator` 可严格无损还原原始输入。 与 Go 权威实现
 * `helper/thinktranslate/segment.go` 逐字节对齐。
 */
@Immutable
data class ThinkingSegment(
    val text: String,
    val separator: String,
    val passthrough: Boolean,
    val open: Boolean,
)

private class RawLine(
    val start: Int,
    val contentEnd: Int,
    val end: Int,
    val hasNewline: Boolean,
)

private class AtomicBlock(
    val startOffset: Int,
    val text: String,
    val sep: String,
    val passthrough: Boolean,
    val isFence: Boolean,
    val unclosedFence: Boolean = false,
    val hasBlankAfter: Boolean = false,
    val startsWithNonBlank: Boolean = false,
)

private class SegmentSplitResult(
    val segments: List<ThinkingSegment>,
    val lockableSegmentCount: Int,
    val lockableCharEnd: Int,
    val lockableSeenFirstProse: Boolean,
)

/**
 * 流式运行态（`running = true`）的增量前缀切分器：仅在精确 `AtomicBlock` 且已清空缓冲区的稳定边界前进游标， 对长思维链流式追加将切分耗时从 O(N²) 降至
 * O(Δ)，并保证输出与全量 [splitThinkingSegments] 逐字节一致。
 */
internal class ThinkingStreamSplitter {
    private var committedPrefix: String = ""
    private var committedSegments: List<ThinkingSegment> = emptyList()
    private var committedSeenFirstProse: Boolean = false

    fun split(src: String): List<ThinkingSegment> {
        if (src.isEmpty()) {
            reset()
            return emptyList()
        }
        if (committedPrefix.isNotEmpty() && !src.startsWith(committedPrefix)) {
            reset()
        }
        val tailSrc = if (committedPrefix.isEmpty()) src else src.substring(committedPrefix.length)
        val tailResult =
            splitThinkingSegmentsInternal(
                src = tailSrc,
                running = true,
                initialSeenFirstProse = committedSeenFirstProse,
            )
        val full =
            if (committedSegments.isEmpty()) {
                tailResult.segments
            } else {
                ArrayList<ThinkingSegment>(committedSegments.size + tailResult.segments.size)
                    .apply {
                        addAll(committedSegments)
                        addAll(tailResult.segments)
                    }
            }
        if (tailResult.lockableSegmentCount > 0 && tailResult.lockableCharEnd > 0) {
            val newCommittedEnd = committedPrefix.length + tailResult.lockableCharEnd
            committedPrefix = src.substring(0, newCommittedEnd)
            committedSegments =
                ArrayList<ThinkingSegment>(committedSegments.size + tailResult.lockableSegmentCount)
                    .apply {
                        addAll(committedSegments)
                        addAll(tailResult.segments.subList(0, tailResult.lockableSegmentCount))
                    }
            committedSeenFirstProse = tailResult.lockableSeenFirstProse
        }
        return full
    }

    private fun reset() {
        committedPrefix = ""
        committedSegments = emptyList()
        committedSeenFirstProse = false
    }
}

/**
 * 将思维链文本按 CommonMark 空行与围栏代码块切分为前缀确定性段落。
 *
 * 当 [running] 为 `true` 时，末尾未闭合正文或未闭合围栏代码块最多输出一个 `open = true` 的尾部段； 已闭合（`open = false`）前序段随文本追加及
 * `running: true -> false` 切换保持字节级完全不变。
 */
fun splitThinkingSegments(src: String, running: Boolean): List<ThinkingSegment> =
    splitThinkingSegmentsInternal(src = src, running = running, initialSeenFirstProse = false)
        .segments

private fun splitThinkingSegmentsInternal(
    src: String,
    running: Boolean,
    initialSeenFirstProse: Boolean,
): SegmentSplitResult {
    if (src.isEmpty()) {
        return SegmentSplitResult(emptyList(), 0, 0, initialSeenFirstProse)
    }
    val lines = splitRawLines(src)
    val blocks = parseAtomicBlocks(src, lines, running)
    if (blocks.isEmpty()) {
        return SegmentSplitResult(emptyList(), 0, 0, initialSeenFirstProse)
    }

    val out = ArrayList<ThinkingSegment>()
    var seenFirstProse = initialSeenFirstProse
    var bufHas = false
    var bufText = ""
    var bufSep = ""
    var bufRunes = 0
    var lockableSegCount = 0
    var lockableCharEnd = 0
    var lockableSeenFirstProse = initialSeenFirstProse

    fun flushBuf(open: Boolean) {
        if (!bufHas) return
        out.add(
            ThinkingSegment(
                text = bufText,
                separator = bufSep,
                passthrough = false,
                open = open,
            ),
        )
        if (!open) seenFirstProse = true
        bufHas = false
        bufText = ""
        bufSep = ""
        bufRunes = 0
    }

    fun appendToBuf(text: String, sep: String) {
        if (!bufHas) {
            bufText = text
            bufSep = sep
            bufRunes = runeCount(text)
            bufHas = true
            return
        }
        bufText = bufText + bufSep + text
        bufSep = sep
        bufRunes = runeCount(bufText)
    }

    fun minTarget(): Int =
        if (!seenFirstProse) DEFAULT_FIRST_SEGMENT_MIN_RUNES else DEFAULT_SEGMENT_MIN_RUNES

    for (idx in blocks.indices) {
        val blk = blocks[idx]
        if (running && idx > 0 && !bufHas && out.isNotEmpty() && blk.startsWithNonBlank) {
            lockableSegCount = out.size
            lockableCharEnd = blk.startOffset
            lockableSeenFirstProse = seenFirstProse
        }
        val isLast = idx == blocks.lastIndex
        val blkOpen =
            if (running && isLast) {
                if (blk.isFence) {
                    blk.unclosedFence
                } else if (!blk.passthrough) {
                    !blk.hasBlankAfter
                } else {
                    false
                }
            } else {
                false
            }

        if (blk.passthrough) {
            if (bufHas) flushBuf(open = false)
            out.add(
                ThinkingSegment(
                    text = blk.text,
                    separator = blk.sep,
                    passthrough = true,
                    open = blkOpen,
                ),
            )
            continue
        }

        if (blkOpen) {
            appendToBuf(blk.text, blk.sep)
            flushBuf(open = true)
            continue
        }

        val blkRunes = runeCount(blk.text)
        if (blkRunes > DEFAULT_SEGMENT_SOFT_MAX_RUNES) {
            if (bufHas) flushBuf(open = false)
            out.addAll(subdivideOversizedProse(blk.text, blk.sep))
            seenFirstProse = true
            continue
        }

        if (bufHas) {
            val combined = bufRunes + runeCount(bufSep) + blkRunes
            if (combined > DEFAULT_SEGMENT_SOFT_MAX_RUNES) {
                flushBuf(open = false)
            }
        }
        appendToBuf(blk.text, blk.sep)
        if (bufRunes >= minTarget()) {
            flushBuf(open = false)
        }
    }

    if (bufHas) {
        flushBuf(open = running)
    }
    return SegmentSplitResult(
        segments = out,
        lockableSegmentCount = lockableSegCount,
        lockableCharEnd = lockableCharEnd,
        lockableSeenFirstProse = lockableSeenFirstProse,
    )
}

private fun runeCount(s: String): Int = s.codePointCount(0, s.length)

private fun splitRawLines(src: String): List<RawLine> {
    val lines = ArrayList<RawLine>()
    var start = 0
    while (start < src.length) {
        val nl = src.indexOf('\n', startIndex = start)
        val end: Int
        var contentEnd: Int
        if (nl >= 0) {
            end = nl + 1
            contentEnd = nl
            if (contentEnd > start && src[contentEnd - 1] == '\r') {
                contentEnd--
            }
        } else {
            end = src.length
            contentEnd = end
        }
        lines.add(
            RawLine(start = start, contentEnd = contentEnd, end = end, hasNewline = nl >= 0),
        )
        start = end
    }
    return lines
}

private fun isBlankLine(s: String): Boolean {
    for (i in s.indices) {
        val ch = s[i]
        if (ch != ' ' && ch != '\t') return false
    }
    return true
}

private fun countLeadingChar(s: String, ch: Char): Int {
    var n = 0
    while (n < s.length && s[n] == ch) {
        n++
    }
    return n
}

private class FenceOpen(val ch: Char, val len: Int)

private fun parseFenceOpen(content: String): FenceOpen? {
    val trimmed = content.trimStart(' ', '\t')
    val leading = content.length - trimmed.length
    if (leading > 3) return null
    if (!trimmed.startsWith("```") && !trimmed.startsWith("~~~")) return null
    val ch = trimmed[0]
    val n = countLeadingChar(trimmed, ch)
    if (ch == '`' && trimmed.indexOf('`', startIndex = n) >= 0) return null
    return FenceOpen(ch = ch, len = n)
}

private fun isFenceClose(content: String, fenceChar: Char, fenceLen: Int): Boolean {
    val trimmed = content.trimStart(' ', '\t')
    val leading = content.length - trimmed.length
    if (leading > 3 || trimmed.length < fenceLen || trimmed[0] != fenceChar) return false
    val n = countLeadingChar(trimmed, fenceChar)
    return n >= fenceLen && isBlankLine(trimmed.substring(n))
}

private fun parseAtomicBlocks(
    src: String,
    lines: List<RawLine>,
    running: Boolean,
): List<AtomicBlock> {
    val blocks = ArrayList<AtomicBlock>()
    var i = 0
    val n = lines.size

    fun lineComplete(idx: Int): Boolean = !running || lines[idx].hasNewline

    fun isCompleteBlank(idx: Int): Boolean =
        lineComplete(idx) && isBlankLine(src.substring(lines[idx].start, lines[idx].contentEnd))

    fun tryFenceOpen(idx: Int): FenceOpen? =
        if (!lineComplete(idx)) {
            null
        } else {
            parseFenceOpen(src.substring(lines[idx].start, lines[idx].contentEnd))
        }

    if (i < n && isCompleteBlank(i)) {
        val start = lines[i].start
        var end = lines[i].end
        i++
        while (i < n && isCompleteBlank(i)) {
            end = lines[i].end
            i++
        }
        blocks.add(
            AtomicBlock(
                startOffset = start,
                text = "",
                sep = src.substring(start, end),
                passthrough = true,
                isFence = false,
                hasBlankAfter = true,
                startsWithNonBlank = false,
            ),
        )
    }

    while (i < n) {
        val fence = tryFenceOpen(i)
        if (fence != null) {
            val start = lines[i].start
            var bodyEnd = lines[i].contentEnd
            var endWithEol = lines[i].end
            i++
            var closed = false
            while (i < n) {
                bodyEnd = lines[i].contentEnd
                endWithEol = lines[i].end
                if (
                    lineComplete(i) &&
                        isFenceClose(
                            src.substring(lines[i].start, lines[i].contentEnd),
                            fence.ch,
                            fence.len,
                        )
                ) {
                    closed = true
                    i++
                    break
                }
                i++
            }
            if (!closed) {
                blocks.add(
                    AtomicBlock(
                        startOffset = start,
                        text = src.substring(start, endWithEol),
                        sep = "",
                        passthrough = true,
                        isFence = true,
                        unclosedFence = true,
                        startsWithNonBlank = true,
                    ),
                )
                continue
            }
            val sepStart = bodyEnd
            var sepEnd = endWithEol
            var hasBlank = false
            while (i < n && isCompleteBlank(i)) {
                sepEnd = lines[i].end
                hasBlank = true
                i++
            }
            blocks.add(
                AtomicBlock(
                    startOffset = start,
                    text = src.substring(start, sepStart),
                    sep = src.substring(sepStart, sepEnd),
                    passthrough = true,
                    isFence = true,
                    unclosedFence = false,
                    hasBlankAfter = hasBlank,
                    startsWithNonBlank = true,
                ),
            )
            continue
        }

        val start = lines[i].start
        val firstLineNonBlank = !isBlankLine(src.substring(lines[i].start, lines[i].contentEnd))
        var bodyEnd = lines[i].contentEnd
        var endWithEol = lines[i].end
        i++
        while (i < n) {
            if (isCompleteBlank(i)) break
            if (tryFenceOpen(i) != null) break
            bodyEnd = lines[i].contentEnd
            endWithEol = lines[i].end
            i++
        }
        val sepStart = bodyEnd
        var sepEnd = endWithEol
        var hasBlank = false
        while (i < n && isCompleteBlank(i)) {
            sepEnd = lines[i].end
            hasBlank = true
            i++
        }
        blocks.add(
            AtomicBlock(
                startOffset = start,
                text = src.substring(start, sepStart),
                sep = src.substring(sepStart, sepEnd),
                passthrough = false,
                isFence = false,
                hasBlankAfter = hasBlank,
                startsWithNonBlank = firstLineNonBlank,
            ),
        )
    }
    return blocks
}

private fun subdivideOversizedProse(text: String, finalSep: String): List<ThinkingSegment> {
    val segs = ArrayList<ThinkingSegment>()
    var rem = text
    while (runeCount(rem) > DEFAULT_SEGMENT_SOFT_MAX_RUNES) {
        val limitIdx = charIndexAfterCodePoints(rem, DEFAULT_SEGMENT_SOFT_MAX_RUNES)
        val window = rem.substring(0, limitIdx)
        val (pieceEnd, sepEnd) = findSubdivideCut(window)
        segs.add(
            ThinkingSegment(
                text = rem.substring(0, pieceEnd),
                separator = rem.substring(pieceEnd, sepEnd),
                passthrough = false,
                open = false,
            ),
        )
        rem = rem.substring(sepEnd)
    }
    segs.add(
        ThinkingSegment(
            text = rem,
            separator = finalSep,
            passthrough = false,
            open = false,
        ),
    )
    return segs
}

private fun charIndexAfterCodePoints(s: String, maxCodePoints: Int): Int {
    var count = 0
    var i = 0
    while (i < s.length) {
        if (count == maxCodePoints) return i
        i += Character.charCount(Character.codePointAt(s, i))
        count++
    }
    return s.length
}

private fun findSubdivideCut(window: String): Pair<Int, Int> {
    // 1. 优先在窗口内最后一个换行处切分
    val nl = window.lastIndexOf('\n')
    if (nl > 0) {
        var pEnd = nl
        if (pEnd > 0 && window[pEnd - 1] == '\r') {
            pEnd--
        }
        if (pEnd > 0) {
            return pEnd to (nl + 1)
        }
    }

    // 2. 其次在窗口内最后一个句末标点处切分
    var bestSentPiece = -1
    var bestSentSep = -1
    var i = 0
    while (i < window.length) {
        val cp = Character.codePointAt(window, i)
        val next = i + Character.charCount(cp)
        when (cp) {
            '。'.code,
            '！'.code,
            '？'.code,
            '；'.code -> {
                bestSentPiece = next
                bestSentSep = next
            }
            '.'.code,
            '!'.code,
            '?'.code,
            ';'.code -> {
                if (next < window.length && (window[next] == ' ' || window[next] == '\t')) {
                    var sEnd = next
                    while (sEnd < window.length && (window[sEnd] == ' ' || window[sEnd] == '\t')) {
                        sEnd++
                    }
                    bestSentPiece = next
                    bestSentSep = sEnd
                }
            }
        }
        i = next
    }
    if (bestSentPiece > 0) {
        return bestSentPiece to bestSentSep
    }

    // 3. 再次在窗口内最后一个 ASCII 水平空白处切分
    for (j in window.length - 1 downTo 1) {
        if (window[j] == ' ' || window[j] == '\t') {
            return j to (j + 1)
        }
    }

    // 4. 在窗口末尾按 code point 硬切
    return window.length to window.length
}
