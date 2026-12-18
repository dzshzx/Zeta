package com.dzshzx.zeta.ui.markdown

import androidx.compose.runtime.Immutable
import androidx.compose.ui.text.AnnotatedString
import org.intellij.markdown.MarkdownElementTypes
import org.intellij.markdown.parser.MarkdownParser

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
 * 解析会话：先解析块结构，只对不能复用的块展开行内语法。同一个会话连续解析时，起始位置相同、原文片段没变的顶层块返回上一次的同一个对象；
 * 行内样式或引用式链接定义变了时全部重建。不要求线程安全，调用方保证串行使用。不碰静态缓存。
 *
 * [isComplete] 为 false 表示流式中途：解析的是在原文末尾补齐或藏起半截语法之后的文本，且不解析引用式链接。 [baseOffset]
 * 是这段原文在整篇消息里的起点，块的偏移都加上它（轮播的一页用）。
 */
class StreamingGfmParserSession(private val baseOffset: Int = 0) {
    private var previousStarts = IntArrayList()
    private var previousEnds = IntArrayList()
    private var previousGroups = ArrayList<List<MarkdownBlock>>()
    private var previousBlocks = ArrayList<MarkdownBlock>()
    private var previousSource = ""
    private var plainTail = false
    private var previousStyle: MarkdownInlineStyle? = null
    private var previousLinks: Map<String, String> = emptyMap()
    private var previousOpenFence = -1
    private val slides = CarouselSlideCache()
    private val highlights = CodeHighlightCache()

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
        val canExtend = !isComplete && previousStyle == style && previousLinks.isEmpty()
        // 上次原文没有补尾，新增的普通文字也不可能闭合公式或改变 Markdown 定界符。
        if (canExtend && plainTail) {
            extendTail(source, StreamingEnd(source.length, ""))?.let {
                return it
            }
        }
        val normalized = TexMathDelimiters.normalize(source)
        val projection = if (isComplete) null else streamingEnd(normalized)
        val original = projection?.applyTo(source) ?: source
        if (canExtend && projection != null && normalized === source) {
            if (original == previousSource) return MarkdownDocument(previousBlocks)
            extendTail(original, projection)?.let {
                if (original !== source) plainTail = false
                return it
            }
        }
        val text =
            if (normalized === source) original else projection?.applyTo(normalized) ?: normalized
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
                baseOffset = baseOffset,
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
        remember(starts, ends, groups, blocks, original, currentOpenFence)
        previousStyle = style
        previousLinks = links
        return MarkdownDocument(blocks)
    }

    /** 尾段仍是单行普通文字，或还在同一顶格代码围栏里时，前面已排好的块和行内样式都不需要重算。 */
    private fun extendTail(original: String, projection: StreamingEnd): MarkdownDocument? {
        val groupIdx = previousGroups.lastIndex
        if (groupIdx < 0 || previousEnds[groupIdx] != previousSource.length) return null
        val lastGroup = previousGroups[groupIdx]
        if (lastGroup.size != 1) return null
        val index = previousBlocks.lastIndex
        val last = lastGroup[0]
        val start = previousStarts[groupIdx]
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
                        baseOffset + start,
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
                        baseOffset + start,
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
        return MarkdownDocument(previousBlocks)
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

    private fun fallback(source: String): MarkdownDocument {
        slides.retainUsed()
        highlights.retainUsed()
        remember(IntArrayList(), IntArrayList(), ArrayList(), ArrayList(), "", -1)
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

internal fun parseStaticDocument(content: String, style: MarkdownInlineStyle): MarkdownDocument {
    val document = StreamingGfmParserSession().parse(content, isComplete = true, style).document
    staticMarkdownDocumentCache.store(content, style, document)
    return document
}
