package com.dzshzx.zeta.ui.markdown

import androidx.compose.runtime.Immutable
import androidx.compose.ui.text.AnnotatedString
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
 * 解析会话：在调用线程上同步解析整段原文。同一个会话连续解析时，起始位置相同、原文片段没变的顶层块返回上一次的同一个对象；
 * 行内样式或引用式链接定义变了时全部重建。不要求线程安全，调用方保证串行使用。不碰静态缓存。
 *
 * [isComplete] 为 false 表示流式中途：解析的是在原文末尾补齐或藏起半截语法之后的文本，且不解析引用式链接。
 */
class StreamingGfmParserSession {
    private var previousStarts = IntArrayList()
    private var previousEnds = IntArrayList()
    private var previousBlocks = ArrayList<MarkdownBlock>()
    private var previousSource = ""
    private var previousStyle: MarkdownInlineStyle? = null
    private var previousLinks: Map<String, String> = emptyMap()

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
        val normalized = TexMathDelimiters.normalize(source)
        val (text, original) =
            if (isComplete) {
                normalized to source
            } else {
                val end = streamingEnd(normalized)
                end.applyTo(normalized) to end.applyTo(source)
            }
        val root =
            MarkdownParser(ChatGfmFlavourDescriptor(originalSource = original))
                .buildMarkdownTreeFromString(text)
        val links = if (isComplete) collectLinkDefinitions(root, original) else emptyMap()
        val reusable = style == previousStyle && links == previousLinks
        val builder =
            DocumentBuilder(InlineContext(original, style, if (isComplete) links else null))
        val starts = IntArrayList()
        val ends = IntArrayList()
        val blocks = ArrayList<MarkdownBlock>()
        var k = 0
        for (node in root.children) {
            val start = node.startOffset
            val end = node.endOffset
            while (k < previousStarts.size && previousStarts[k] < start) k++
            val old =
                if (reusable && k < previousStarts.size && sameSlice(k, original, start, end)) {
                    previousBlocks[k]
                } else {
                    null
                }
            val block = old ?: builder.block(node) ?: continue
            starts.add(start)
            ends.add(end)
            blocks += block
        }
        remember(starts, ends, blocks, original)
        previousStyle = style
        previousLinks = links
        return MarkdownDocument(blocks)
    }

    private fun sameSlice(k: Int, source: String, start: Int, end: Int): Boolean =
        previousStarts[k] == start &&
            previousEnds[k] == end &&
            source.regionMatches(start, previousSource, start, end - start)

    private fun remember(
        starts: IntArrayList,
        ends: IntArrayList,
        blocks: ArrayList<MarkdownBlock>,
        source: String,
    ) {
        previousStarts = starts
        previousEnds = ends
        previousBlocks = blocks
        previousSource = source
    }

    private fun fallback(source: String): MarkdownDocument {
        remember(IntArrayList(), IntArrayList(), ArrayList(), "")
        return fallbackDocument(source)
    }

    private fun fallbackDocument(source: String): MarkdownDocument {
        val text = source.trim()
        if (text.isEmpty()) return MarkdownDocument(emptyList())
        val paragraph =
            MarkdownParagraph(source.indexOf(text[0]), AnnotatedString(text), emptyList())
        return MarkdownDocument(listOf(paragraph))
    }
}

internal fun parseStaticDocument(content: String, style: MarkdownInlineStyle): MarkdownDocument {
    val document = StreamingGfmParserSession().parse(content, isComplete = true, style).document
    staticMarkdownDocumentCache.store(content, style, document)
    return document
}
