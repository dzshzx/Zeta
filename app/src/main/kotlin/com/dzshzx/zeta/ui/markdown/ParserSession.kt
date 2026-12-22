package com.dzshzx.zeta.ui.markdown

import androidx.compose.runtime.Immutable
import androidx.compose.ui.text.AnnotatedString
import org.intellij.markdown.MarkdownElementTypes
import org.intellij.markdown.parser.MarkdownParser

private const val SAFE_TAIL_BLOCKS = 2
private const val FROZEN_CHUNK_SHIFT = 5
private const val FROZEN_CHUNK_SIZE = 1 shl FROZEN_CHUNK_SHIFT
private const val FROZEN_CHUNK_MASK = FROZEN_CHUNK_SIZE - 1

/** 一次解析的结果。[originalSource] 是调用方给的原文，一字不改；[isComplete] 表示按终态解析。 */
@Immutable
class StreamingGfmSnapshot
internal constructor(
    val originalSource: String,
    val isComplete: Boolean,
    val document: MarkdownDocument,
    internal val style: MarkdownInlineStyle,
)

/**
 * 不可变分块前缀容器（每页固定 32 块）：
 * - 追加冻结块只建极小尾页并复制外层页表（无锁、零历史快照共享可变数组竞态）；
 * - 随机访问 `O(1)`，与可变尾区通过 [ConcatBlockList] 零拷贝拼接。
 */
internal class ChunkedBlockPrefix
private constructor(
    private val fullChunks: Array<Array<MarkdownBlock>>,
    private val partial: Array<MarkdownBlock>,
    val size: Int,
) {
    val isEmpty: Boolean
        get() = size == 0

    operator fun get(index: Int): MarkdownBlock {
        val fullCount = fullChunks.size shl FROZEN_CHUNK_SHIFT
        return if (index < fullCount) {
            fullChunks[index ushr FROZEN_CHUNK_SHIFT][index and FROZEN_CHUNK_MASK]
        } else {
            partial[index - fullCount]
        }
    }

    fun append(extra: List<MarkdownBlock>): ChunkedBlockPrefix {
        if (extra.isEmpty()) return this
        val newFull =
            ArrayList<Array<MarkdownBlock>>(fullChunks.size + (extra.size / FROZEN_CHUNK_SIZE) + 1)
        for (chunk in fullChunks) newFull += chunk
        var buf = ArrayList<MarkdownBlock>(FROZEN_CHUNK_SIZE)
        for (b in partial) buf += b
        for (b in extra) {
            buf += b
            if (buf.size == FROZEN_CHUNK_SIZE) {
                newFull += buf.toTypedArray()
                buf = ArrayList(FROZEN_CHUNK_SIZE)
            }
        }
        return ChunkedBlockPrefix(
            fullChunks = newFull.toTypedArray(),
            partial = buf.toTypedArray(),
            size = size + extra.size,
        )
    }

    companion object {
        val EMPTY = ChunkedBlockPrefix(emptyArray(), emptyArray(), 0)
    }
}

/** 冻结前缀与可变尾区的零拷贝只读组合视图（支持 O(1) 随机访问）。 */
private class ConcatBlockList(
    private val prefix: ChunkedBlockPrefix,
    private val tail: List<MarkdownBlock>,
) : AbstractList<MarkdownBlock>(), RandomAccess {
    override val size: Int
        get() = prefix.size + tail.size

    override fun get(index: Int): MarkdownBlock =
        if (index < prefix.size) prefix[index] else tail[index - prefix.size]
}

/**
 * 不可变前缀边界：endOffset 之前的顶层块在流式期永久冻结，后续分片仅解析 `source.substring(endOffset)`。 不变量：
 * 1. `endOffset` 只能单调递增（除非 `source` 不再以 `previousFullSource[0 until endOffset]` 开头或样式变更，此时回退全量重置）；
 * 2. `endOffset` 必落在顶层块边界（空行后、顶格第 0 列、非围栏代码内、非未闭 `$$`/`\[` 公式内、非未闭嵌入标记内）；
 * 3. 保留最后 [SAFE_TAIL_BLOCKS] = 2 个活跃顶层块在可变尾区，防止 Setext 标题/列表/引用续行改变已冻结块结构。
 */
internal class FrozenPrefixState {
    var endOffset: Int = 0
    var blocks: ChunkedBlockPrefix = ChunkedBlockPrefix.EMPTY
    var hasLinkDef: Boolean = false

    fun reset() {
        endOffset = 0
        blocks = ChunkedBlockPrefix.EMPTY
        hasLinkDef = false
    }
}

/**
 * 解析会话：流式期间自动推进不可变冻结前缀（`O(tail)` 增量解析），只对可变尾区执行定界符归一化、虚拟收尾与块级/行内解析；
 * 同会话连续解析时，起始位置相同、原文片段未变的块直接复用上一次对象。行内样式或引用式链接定义变化时重建。 不要求线程安全，调用方保证串行使用。不碰静态缓存。
 *
 * [isComplete] 为 false 表示流式中途：解析的是在尾区末尾补齐或藏起半截语法之后的文本，且不解析引用式链接。 [baseOffset]
 * 是这段原文在整篇消息里的起点，块的偏移都加上它（轮播的一页用）。
 */
class StreamingGfmParserSession(private val baseOffset: Int = 0) {
    private val frozen = FrozenPrefixState()
    private var previousStarts = IntArrayList()
    private var previousEnds = IntArrayList()
    private var previousGroups = ArrayList<List<MarkdownBlock>>()
    private var previousBlocks = ArrayList<MarkdownBlock>()
    private var previousSource = ""
    private var previousFullSource = ""
    private var plainTail = false
    private var previousStyle: MarkdownInlineStyle? = null
    private var previousLinks: Map<String, String> = emptyMap()
    private var previousOpenFence = -1
    private val slides = CarouselSlideCache()
    private val highlights = CodeHighlightCache()

    /** 最近一次 [parse] 送入完整解析管线的尾区字符数（命中 `extendTail` 或缓存无变动时为 0）；供单测验证 `O(tail)` 不变量。 */
    internal var lastParsedTailLength: Int = 0
        private set

    /** 当前已冻结的原文前缀终点偏移；供单测验证冻结推进。 */
    internal val frozenEndOffset: Int
        get() = frozen.endOffset

    /** 本会话累计送入解析管线的字符数。 */
    internal var totalTailCharsParsed: Long = 0L
        private set

    fun parse(
        source: String,
        isComplete: Boolean,
        style: MarkdownInlineStyle,
    ): StreamingGfmSnapshot {
        val document =
            try {
                parseDocument(source, isComplete, style)
            } catch (_: RuntimeException) {
                fallback(source)
            } catch (_: StackOverflowError) {
                fallback(source)
            }
        return StreamingGfmSnapshot(source, isComplete, document, style)
    }

    private fun parseDocument(
        source: String,
        isComplete: Boolean,
        style: MarkdownInlineStyle,
    ): MarkdownDocument {
        val prefixValid =
            frozen.endOffset > 0 &&
                style == previousStyle &&
                source.length >= frozen.endOffset &&
                (source === previousFullSource ||
                    source.regionMatches(0, previousFullSource, 0, frozen.endOffset))

        if (isComplete) {
            // 终态封口快速路径：整篇不含任何引用式链接定义时直接复用冻结前缀，仅终态解析可变尾区（O(tail)）。
            val canSealTailOnly =
                prefixValid &&
                    !frozen.hasLinkDef &&
                    !containsPossibleLinkDef(source, frozen.endOffset, source.length)
            if (!canSealTailOnly && frozen.endOffset > 0) {
                resetSessionState()
            }
        } else if (frozen.endOffset > 0 && !prefixValid) {
            resetSessionState()
        }

        val sliceOffset = frozen.endOffset
        val tail = if (sliceOffset == 0) source else source.substring(sliceOffset)
        val canExtend = !isComplete && previousStyle == style && previousLinks.isEmpty()

        // 上次尾区没有补尾，新增的普通文字也不可能闭合公式或改变 Markdown 定界符。
        if (canExtend && plainTail) {
            extendTail(tail, StreamingEnd(tail.length, ""), sliceOffset)?.let { tailBlocks ->
                lastParsedTailLength = 0
                previousFullSource = source
                return MarkdownDocument(combineBlocks(frozen.blocks, tailBlocks))
            }
        }

        val normalized = TexMathDelimiters.normalize(tail)
        val projection = if (isComplete) null else streamingEnd(normalized)
        val original = projection?.applyTo(tail) ?: tail
        if (canExtend && projection != null && normalized === tail) {
            if (original == previousSource) {
                lastParsedTailLength = 0
                previousFullSource = source
                return MarkdownDocument(combineBlocks(frozen.blocks, previousBlocks))
            }
            extendTail(original, projection, sliceOffset)?.let { tailBlocks ->
                if (original !== tail) plainTail = false
                lastParsedTailLength = 0
                previousFullSource = source
                return MarkdownDocument(combineBlocks(frozen.blocks, tailBlocks))
            }
        }

        lastParsedTailLength = tail.length
        totalTailCharsParsed += tail.length

        val text =
            if (normalized === tail) original else projection?.applyTo(normalized) ?: normalized
        val parser = MarkdownParser(ChatGfmFlavourDescriptor(originalSource = original))
        val root = parser.parse(MarkdownElementTypes.MARKDOWN_FILE, text, parseInlines = false)
        val links = if (isComplete) collectLinkDefinitions(root, original) else emptyMap()
        val reusable = style == previousStyle && links == previousLinks
        val currentOpenFence = projection?.openFence ?: -1
        val builder =
            DocumentBuilder(
                InlineContext(original, style, if (isComplete) links else null),
                parser,
                text,
                openFenceOffset = currentOpenFence,
                baseOffset = baseOffset + sliceOffset,
                slides = slides,
                highlights = highlights,
            )
        val starts = IntArrayList()
        val ends = IntArrayList()
        val groups = ArrayList<List<MarkdownBlock>>()
        val blocks = ArrayList<MarkdownBlock>()
        var k = 0
        for (node in root.children) {
            val start = node.startOffset
            val end = node.endOffset
            while (k < previousStarts.size && previousStarts[k] < start) k++
            // 开着的围栏可能在列表里，不一定就是这个顶层块的开头
            val here = start until end
            val fenceStateUnchanged = (previousOpenFence in here) == (currentOpenFence in here)
            val old =
                if (
                    reusable &&
                        fenceStateUnchanged &&
                        k < previousStarts.size &&
                        sameSlice(k, original, start, end)
                ) {
                    previousGroups[k]
                } else {
                    null
                }
            val emitted = old ?: builder.blockNodes(node)
            if (emitted.isEmpty()) continue
            starts.add(start)
            ends.add(end)
            groups += emitted
            blocks += emitted
        }
        slides.retainUsed()
        highlights.retainUsed()

        if (!isComplete && projection != null && groups.size >= SAFE_TAIL_BLOCKS + 1) {
            val cut = findSafeFreezeCut(tail, starts, ends, groups, projection)
            if (cut != null) {
                val newlyFrozen = ArrayList<MarkdownBlock>()
                for (i in 0 until cut.freezeGroupCount) newlyFrozen += groups[i]
                frozen.blocks = frozen.blocks.append(newlyFrozen)
                if (!frozen.hasLinkDef && containsPossibleLinkDef(tail, 0, cut.localEndOffset)) {
                    frozen.hasLinkDef = true
                }
                frozen.endOffset += cut.localEndOffset
                val shift = cut.localEndOffset
                val nextStarts = IntArrayList(groups.size - cut.freezeGroupCount)
                val nextEnds = IntArrayList(groups.size - cut.freezeGroupCount)
                val nextGroups = ArrayList<List<MarkdownBlock>>(groups.size - cut.freezeGroupCount)
                val nextBlocks = ArrayList<MarkdownBlock>()
                for (i in cut.freezeGroupCount until groups.size) {
                    nextStarts.add(starts[i] - shift)
                    nextEnds.add(ends[i] - shift)
                    val g = groups[i]
                    nextGroups += g
                    nextBlocks += g
                }
                val shiftedOpenFence =
                    if (currentOpenFence >= shift) currentOpenFence - shift else -1
                val shiftedOriginal = original.substring(shift)
                remember(
                    nextStarts,
                    nextEnds,
                    nextGroups,
                    nextBlocks,
                    shiftedOriginal,
                    shiftedOpenFence,
                )
                previousFullSource = source
                previousStyle = style
                previousLinks = links
                return MarkdownDocument(combineBlocks(frozen.blocks, nextBlocks))
            }
        }

        remember(starts, ends, groups, blocks, original, currentOpenFence)
        previousFullSource = source
        previousStyle = style
        previousLinks = links
        return MarkdownDocument(combineBlocks(frozen.blocks, blocks))
    }

    private class FreezeCut(val freezeGroupCount: Int, val localEndOffset: Int)

    private fun findSafeFreezeCut(
        tail: String,
        starts: IntArrayList,
        ends: IntArrayList,
        groups: List<List<MarkdownBlock>>,
        projection: StreamingEnd,
    ): FreezeCut? {
        val maxFreeze = groups.size - SAFE_TAIL_BLOCKS
        if (maxFreeze < 1) return null
        var fence = FenceToken.NONE
        var openBracketMath = false
        var mathPending = false
        var bracketWhilePending = false
        var scanPos = 0
        var nextVizOpen = tail.indexOf(VISUALIZE_OPEN, 0)
        var lastVizOpen = -1
        var lastVizCheckedFor = -1
        var lastVizCloseAt = -1
        var nextEmbedOpen = tail.indexOf(EMBED_OPEN, 0, ignoreCase = true)
        var lastEmbedOpen = -1
        var lastEmbedResolvedFor = -1
        var best: FreezeCut? = null
        for (freezeCount in 1..maxFreeze) {
            val prevEnd = ends[freezeCount - 1]
            val nextStart = starts[freezeCount]
            val nextEnd = ends[freezeCount]
            if (nextStart > projection.keep || nextEnd > projection.keep) continue
            if (projection.openFence in 0 until nextStart) continue
            val lineStart = tail.lastIndexOf('\n', nextStart - 1) + 1
            if (lineStart <= prevEnd || lineStart >= tail.length || lineStart < scanPos) continue
            val firstChar = tail[lineStart]
            if (firstChar == ' ' || firstChar == '\t' || firstChar == '>') continue
            if (!hasBlankLineBetween(tail, prevEnd, lineStart)) continue
            if (
                groups[freezeCount - 1].lastOrNull() is MarkdownList &&
                    isListMarkerAt(tail, lineStart)
            ) {
                continue
            }
            // 单遍前向推进跨块语法状态（围栏、块级公式、嵌入标记），避免对历史片段反复重扫。
            while (scanPos < lineStart) {
                val lineEnd =
                    tail.indexOf('\n', scanPos).let {
                        if (it < 0 || it > lineStart) lineStart else it
                    }
                val content = contentStart(tail, scanPos, lineEnd)
                val before = fence
                fence = fenceAfterRange(before, tail, scanPos, lineEnd)
                val inFence = before.isOpen || fence.isOpen
                var checkMath = !inFence
                if (mathPending) {
                    when (pendingMathLine(tail, scanPos, lineEnd, content)) {
                        MathLine.Closes -> {
                            mathPending = false
                            checkMath = false
                        }
                        MathLine.Continues -> {
                            if (
                                tail.startsWith("\\[", content) &&
                                    !closesBracketMath(tail, content + 2, lineEnd)
                            ) {
                                bracketWhilePending = true
                            }
                            checkMath = false
                        }
                        MathLine.NotFormula -> {
                            mathPending = false
                            openBracketMath = bracketWhilePending
                            if (openBracketMath) checkMath = false
                        }
                    }
                }
                if (checkMath) {
                    if (openBracketMath) {
                        if (closesBracketMath(tail, content, lineEnd)) openBracketMath = false
                    } else if (tail.startsWith("\\[", content)) {
                        if (!closesBracketMath(tail, content + 2, lineEnd)) openBracketMath = true
                    } else if (opensBlockMath(tail, content, lineEnd)) {
                        mathPending = true
                        bracketWhilePending = false
                    }
                }
                scanPos =
                    if (lineEnd < tail.length && tail[lineEnd] == '\n') lineEnd + 1 else lineEnd
            }
            if (fence.isOpen || mathPending || openBracketMath) continue
            while (nextVizOpen in 0 until lineStart) {
                lastVizOpen = nextVizOpen
                nextVizOpen = tail.indexOf(VISUALIZE_OPEN, nextVizOpen + VISUALIZE_OPEN.length)
            }
            if (lastVizOpen >= 0 && lastVizCheckedFor != lastVizOpen) {
                lastVizCheckedFor = lastVizOpen
                lastVizCloseAt = tail.indexOf(VISUALIZE_CLOSE, lastVizOpen)
            }
            if (lastVizOpen >= 0 && (lastVizCloseAt < 0 || lastVizCloseAt >= lineStart)) continue
            while (nextEmbedOpen in 0 until lineStart) {
                lastEmbedOpen = nextEmbedOpen
                nextEmbedOpen =
                    tail.indexOf(EMBED_OPEN, nextEmbedOpen + EMBED_OPEN.length, ignoreCase = true)
            }
            if (lastEmbedOpen >= 0 && lastEmbedResolvedFor != lastEmbedOpen) {
                if (!embedTagPending(tail, lastEmbedOpen, lineStart)) {
                    lastEmbedResolvedFor = lastEmbedOpen
                }
            }
            if (lastEmbedOpen >= 0 && lastEmbedResolvedFor != lastEmbedOpen) continue
            best = FreezeCut(freezeCount, lineStart)
        }
        return best
    }

    /** 尾段仍是单行普通文字，或还在同一顶格代码围栏里时，前面已排好的块和行内样式都不需要重算。 */
    private fun extendTail(
        original: String,
        projection: StreamingEnd,
        sliceOffset: Int,
    ): List<MarkdownBlock>? {
        val groupIdx = previousGroups.lastIndex
        if (groupIdx < 0 || previousEnds[groupIdx] != previousSource.length) return null
        val lastGroup = previousGroups[groupIdx]
        if (lastGroup.size != 1) return null
        val index = previousBlocks.lastIndex
        val last = lastGroup[0]
        val start = previousStarts[groupIdx]
        val blockOffset = baseOffset + sliceOffset + start
        val next =
            when (last) {
                is MarkdownParagraph -> {
                    if (
                        original.length <= previousSource.length ||
                            !original.startsWith(previousSource)
                    )
                        return null
                    if (
                        !isPlainLine(
                            original,
                            start,
                            if (plainTail) previousSource.length else start,
                        )
                    )
                        return null
                    val end = if (original.last() == ' ') original.length - 1 else original.length
                    MarkdownParagraph(
                        blockOffset,
                        AnnotatedString(original.substring(start, end)),
                        emptyList(),
                    )
                }
                is MarkdownCodeBlock -> {
                    if (last.language.equals("carousel", ignoreCase = true)) return null
                    if (projection.openFence != start || original[start] !in "`~") return null
                    val body = original.indexOf('\n', start) + 1
                    if (body == 0 || !original.regionMatches(0, previousSource, 0, body))
                        return null
                    // 围栏必须有真实的第一行，且代码中没有可能提前关闭围栏的记号。
                    if (body > projection.keep || original.indexOf('\r', start) >= 0) return null
                    val end = original.lastIndexOf('\n').coerceAtLeast(body)
                    val marker = original.substring(start, start + 3)
                    if (original.indexOf(marker, body) < end) return null
                    MarkdownCodeBlock(
                        blockOffset,
                        last.language,
                        original.substring(body, end),
                        closed = false,
                    )
                }
                else -> return null
            }
        previousEnds[groupIdx] = original.length
        plainTail = next is MarkdownParagraph
        previousSource = original
        previousOpenFence = projection.openFence
        previousGroups = ArrayList(previousGroups).also { it[groupIdx] = listOf(next) }
        previousBlocks = ArrayList(previousBlocks).also { it[index] = next }
        return previousBlocks
    }

    /** 只放行不会产生块记号、行内格式、自动链接、转义或折叠空白的字符；拿不准就交还 GFM。半角句点只在字母之后、空格之前放行，右括号不跟在数字后，避开编号列表、网址和还没写完的句尾。 */
    private fun isPlainLine(source: String, start: Int, from: Int): Boolean {
        if (!source[start].isLetterOrDigit()) return false
        for (i in from until source.length) {
            val c = source[i]
            if (c == ' ' && source[i - 1] != ' ') continue
            if (c == '.' && source[i - 1].isLetter() && source.getOrNull(i + 1) == ' ') continue
            if (c == ')' && !source[i - 1].isDigit()) continue
            if (
                c.isLetterOrDigit() ||
                    c in '\u3001'..'\u303f' ||
                    c in '\uff01'..'\uff60' ||
                    c in '\u2013'..'\u2026' ||
                    c in ",;'\"(%-"
            )
                continue
            return false
        }
        return true
    }

    private fun sameSlice(k: Int, source: String, start: Int, end: Int): Boolean =
        previousStarts[k] == start &&
            previousEnds[k] == end &&
            source.regionMatches(start, previousSource, start, end - start)

    private fun remember(
        starts: IntArrayList,
        ends: IntArrayList,
        groups: ArrayList<List<MarkdownBlock>>,
        blocks: ArrayList<MarkdownBlock>,
        source: String,
        openFence: Int,
    ) {
        previousStarts = starts
        previousEnds = ends
        previousGroups = groups
        previousBlocks = blocks
        previousSource = source
        previousOpenFence = openFence
        plainTail = false
    }

    private fun resetSessionState() {
        frozen.reset()
        remember(IntArrayList(), IntArrayList(), ArrayList(), ArrayList(), "", -1)
        previousFullSource = ""
    }

    private fun fallback(source: String): MarkdownDocument {
        slides.retainUsed()
        highlights.retainUsed()
        resetSessionState()
        return fallbackDocument(source)
    }

    private fun fallbackDocument(source: String): MarkdownDocument {
        val text = source.trim()
        if (text.isEmpty()) return MarkdownDocument(emptyList())
        val start = baseOffset + source.indexOf(text[0])
        val paragraph = MarkdownParagraph(start, AnnotatedString(text), emptyList())
        return MarkdownDocument(listOf(paragraph))
    }
}

private fun combineBlocks(
    prefix: ChunkedBlockPrefix,
    tail: List<MarkdownBlock>,
): List<MarkdownBlock> = if (prefix.isEmpty) tail else ConcatBlockList(prefix, tail)

private fun hasBlankLineBetween(text: String, from: Int, to: Int): Boolean {
    var pos = text.indexOf('\n', from)
    if (pos < 0 || pos >= to) return false
    pos++
    while (pos < to) {
        val nl = text.indexOf('\n', pos).let { if (it < 0 || it > to) to else it }
        if (isBlankRange(text, pos, nl)) return true
        pos = nl + 1
    }
    return false
}

private fun isListMarkerAt(text: String, lineStart: Int): Boolean {
    if (lineStart >= text.length) return false
    val c = text[lineStart]
    if ((c == '-' || c == '*' || c == '+') && lineStart + 1 < text.length) {
        val next = text[lineStart + 1]
        return next == ' ' || next == '\t'
    }
    if (c in '0'..'9') {
        var i = lineStart
        while (i < text.length && text[i] in '0'..'9' && i - lineStart < 9) i++
        if (i < text.length && (text[i] == '.' || text[i] == ')')) {
            val after = text.getOrNull(i + 1)
            return after == ' ' || after == '\t'
        }
    }
    return false
}

private fun closesBracketMath(text: String, content: Int, lineEnd: Int): Boolean {
    var j = content
    while (j + 1 < lineEnd) {
        if (text[j] == '\\' && text[j + 1] == ']') {
            return isBlankRange(text, j + 2, lineEnd)
        }
        j++
    }
    return false
}

/** 扫描 `[from, to)` 是否存在疑似 CommonMark 引用式链接定义行（`^[ ]{0,3}\[[^\]]+\]:`）。 */
internal fun containsPossibleLinkDef(text: String, from: Int, to: Int): Boolean {
    var lineStart = from
    while (lineStart < to) {
        val lineEnd = text.indexOf('\n', lineStart).let { if (it < 0 || it > to) to else it }
        var i = lineStart
        var spaces = 0
        while (i < lineEnd && text[i] == ' ' && spaces < 3) {
            i++
            spaces++
        }
        if (i < lineEnd && text[i] == '[') {
            var j = i + 1
            while (j < lineEnd && text[j] != ']') {
                if (text[j] == '\\' && j + 1 < lineEnd) j += 2 else j++
            }
            if (j > i + 1 && j + 1 < lineEnd && text[j] == ']' && text[j + 1] == ':') {
                return true
            }
        }
        lineStart = lineEnd + 1
    }
    return false
}

internal fun parseStaticDocument(content: String, style: MarkdownInlineStyle): MarkdownDocument {
    val document = StreamingGfmParserSession().parse(content, isComplete = true, style).document
    staticMarkdownDocumentCache.store(content, style, document)
    return document
}
