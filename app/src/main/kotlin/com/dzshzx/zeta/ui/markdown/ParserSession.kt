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
    /** 解析时用的行内样式：交给静态缓存时作键。 */
    internal val style: MarkdownInlineStyle,
)

/**
 * 解析会话：在调用线程上同步解析整段原文。同一个会话连续解析时，起始位置相同、原文片段没变的顶层块返回上一次的同一个对象；
 * 行内样式或引用式链接定义变了时全部重建。不要求线程安全，调用方保证串行使用。不碰静态缓存。
 *
 * [isComplete] 为 false 表示流式中途：解析的是在原文末尾补齐或藏起半截语法之后的文本，且不解析引用式链接。
 */
class StreamingGfmParserSession {
    /** 上一次解析的顶层块：起始位置 → （那一块的原文片段，块）。 */
    private var previous: Map<Int, Pair<String, MarkdownBlock>> = emptyMap()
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
                // 解析器逐层递归处理嵌套：极深的嵌套在解析里就可能压爆栈，同样退回原文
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
        val blocks = ArrayList<MarkdownBlock>()
        val next = HashMap<Int, Pair<String, MarkdownBlock>>()
        for (node in root.children) {
            val slice = original.substring(node.startOffset, node.endOffset)
            val old = previous[node.startOffset]?.takeIf { reusable && it.first == slice }
            val block = old?.second ?: builder.block(node) ?: continue
            blocks += block
            next[node.startOffset] = slice to block
        }
        previous = next
        previousStyle = style
        previousLinks = links
        return MarkdownDocument(blocks)
    }

    /** 解析器自身出错时不丢内容：整段原文当一个段落，下一次不复用这一次之前的块。 */
    private fun fallback(source: String): MarkdownDocument {
        previous = emptyMap()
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

/** 解析一段已完成的内容并放进静态缓存。在后台线程调用。 */
internal fun parseStaticDocument(content: String, style: MarkdownInlineStyle): MarkdownDocument {
    val document = StreamingGfmParserSession().parse(content, isComplete = true, style).document
    staticMarkdownDocumentCache.store(content, style, document)
    return document
}
