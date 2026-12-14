package com.dzshzx.zeta.ui.chat

import androidx.compose.foundation.text.input.OutputTransformation
import androidx.compose.foundation.text.input.TextFieldBuffer
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.FontStyle
import androidx.compose.ui.text.style.TextDecoration
import androidx.compose.ui.unit.em
import com.dzshzx.zeta.ui.components.InlineCodeFont
import com.dzshzx.zeta.ui.components.ZetaFontWeight
import com.dzshzx.zeta.ui.components.markInlineCode
import com.dzshzx.zeta.ui.components.rememberInlineCodeBackdrop
import com.dzshzx.zeta.ui.markdown.MarkdownStyle
import com.dzshzx.zeta.ui.markdown.TexMathDelimiters

enum class ComposerMark {
    Marker,
    Bold,
    Italic,
    Strike,
    Code,
    CodeBlock,
    Heading,
    Quote,
    Bullet,
}

/** 一段要加样式的文字，[start]、[end] 按 UTF-16 下标算，左闭右开。 */
data class ComposerSpan(val mark: ComposerMark, val start: Int, val end: Int)

private val HeadingPrefix = Regex("^ {0,3}(#{1,6})( |$)")
private val QuotePrefix = Regex("^ {0,3}>")
private val BulletPrefix = Regex("""^\s*([-*+]|\d{1,9}[.)]) """)

private val Delims =
    listOf(
        "**" to ComposerMark.Bold,
        "__" to ComposerMark.Bold,
        "~~" to ComposerMark.Strike,
        "*" to ComposerMark.Italic,
        "_" to ComposerMark.Italic,
    )

fun composerMarkdownSpans(text: String): List<ComposerSpan> {
    val out = mutableListOf<ComposerSpan>()
    var fence: String? = null
    var offset = 0
    for (line in text.split('\n')) {
        val end = offset + line.length
        val next = TexMathDelimiters.fenceAfterLine(fence, line)
        when {
            next != fence -> {
                out += ComposerSpan(ComposerMark.CodeBlock, offset, end)
                out += ComposerSpan(ComposerMark.Marker, offset, end)
            }
            fence != null -> out += ComposerSpan(ComposerMark.CodeBlock, offset, end)
            else -> lineSpans(line, offset, out)
        }
        fence = next
        offset = end + 1
    }
    return out
}

private fun lineSpans(line: String, offset: Int, out: MutableList<ComposerSpan>) {
    HeadingPrefix.find(line)?.let {
        out += ComposerSpan(ComposerMark.Heading, offset, offset + line.length)
        out += ComposerSpan(ComposerMark.Marker, offset, offset + it.groups[1]!!.range.last + 1)
    }
    QuotePrefix.find(line)?.let {
        out += ComposerSpan(ComposerMark.Quote, offset, offset + line.length)
        out += ComposerSpan(ComposerMark.Marker, offset, offset + it.range.last + 1)
    }
    BulletPrefix.find(line)?.groups?.get(1)?.let {
        out +=
            ComposerSpan(ComposerMark.Bullet, offset + it.range.first, offset + it.range.last + 1)
    }
    val busy = BooleanArray(line.length)
    for ((s, e, run) in codeSpans(line)) {
        for (i in s until e) busy[i] = true
        out += ComposerSpan(ComposerMark.Code, offset + s, offset + e)
        out += ComposerSpan(ComposerMark.Marker, offset + s, offset + s + run)
        out += ComposerSpan(ComposerMark.Marker, offset + e - run, offset + e)
    }
    for ((mark, kind) in Delims) {
        for ((s, e) in emphasis(line, busy, mark)) {
            out += ComposerSpan(kind, offset + s, offset + e)
            out += ComposerSpan(ComposerMark.Marker, offset + s, offset + s + mark.length)
            out += ComposerSpan(ComposerMark.Marker, offset + e - mark.length, offset + e)
        }
    }
}

private fun codeSpans(line: String): List<Triple<Int, Int, Int>> {
    val found = mutableListOf<Triple<Int, Int, Int>>()
    var i = 0
    while (i < line.length) {
        if (line[i] != '`') {
            i++
            continue
        }
        val run = runOf(line, i, '`')
        val close = codeSpanClose(line, i + run, run)
        if (close >= 0) found += Triple(i, close + run, run)
        i = if (close >= 0) close + run else i + run
    }
    return found
}

private fun codeSpanClose(line: String, from: Int, run: Int): Int {
    var j = from
    while (j < line.length) {
        val n = runOf(line, j, '`')
        if (n == run) return j
        j += maxOf(n, 1)
    }
    return -1
}

private fun runOf(line: String, start: Int, char: Char): Int {
    var end = start
    while (end < line.length && line[end] == char) end++
    return end - start
}

private fun emphasis(line: String, busy: BooleanArray, mark: String): List<Pair<Int, Int>> {
    val found = mutableListOf<Pair<Int, Int>>()
    val w = mark.length
    var i = 0
    while (i + w < line.length) {
        if (!opens(line, busy, mark, i)) {
            i++
            continue
        }
        var j = i + w + 1
        while (j + w <= line.length && !busy[j] && !closes(line, mark, j)) j++
        val closed = j + w <= line.length && !busy[j]
        if (closed) found += i to j + w
        i = if (closed) j + w else j
    }
    return found
}

private fun opens(line: String, busy: BooleanArray, mark: String, i: Int): Boolean {
    if (!line.startsWith(mark, i) || busy[i]) return false
    val c = mark[0]
    val prev = line.getOrNull(i - 1)
    if (prev != null && (prev == c || prev == '\\' || c == '_' && prev.isLetterOrDigit()))
        return false
    val next = line[i + mark.length]
    return !next.isWhitespace() && next != c
}

private fun closes(line: String, mark: String, j: Int): Boolean {
    if (!line.startsWith(mark, j)) return false
    val c = mark[0]
    val prev = line[j - 1]
    if (prev.isWhitespace() || prev == c || prev == '\\') return false
    val next = line.getOrNull(j + mark.length) ?: return true
    return next != c && !(c == '_' && next.isLetterOrDigit())
}

/**
 * 把原文 [text] 按输入框里的样子着色：文字还是原文，只加样式。输入框（[ComposerMarkdownStyle]）和用户自己的消息气泡都用它， 发出去以后看到的和打字时一样。
 *
 * 颜色取回答的 Markdown 样式 [answer]：标记符号用它的 secondaryColor，引用也用它，列表记号的颜色同回答的链接。行内代码（连两头的反引号）标成
 * [markInlineCode]，字形和圆角底块同回答里的行内代码，底块由显示它的地方按排版画（[rememberInlineCodeBackdrop]），反引号就是底块左右的留白。
 */
fun markdownSourceText(text: String, answer: MarkdownStyle): AnnotatedString {
    val styles =
        mapOf(
            ComposerMark.Marker to
                SpanStyle(color = answer.secondaryColor, fontWeight = ZetaFontWeight.Body),
            ComposerMark.Bold to SpanStyle(fontWeight = ZetaFontWeight.Strong),
            ComposerMark.Italic to SpanStyle(fontStyle = FontStyle.Italic),
            ComposerMark.Strike to SpanStyle(textDecoration = TextDecoration.LineThrough),
            ComposerMark.CodeBlock to InlineCodeFont,
            ComposerMark.Heading to
                SpanStyle(fontWeight = ZetaFontWeight.Strong, fontSize = 1.1.em),
            ComposerMark.Quote to SpanStyle(color = answer.secondaryColor),
            ComposerMark.Bullet to
                SpanStyle(color = answer.inline.linkColor, fontWeight = ZetaFontWeight.Strong),
        )
    val (markers, content) =
        composerMarkdownSpans(text).partition { it.mark == ComposerMark.Marker }
    return buildAnnotatedString {
        append(text)
        for (span in content + markers) {
            when {
                span.start >= span.end -> Unit
                span.mark == ComposerMark.Code -> markInlineCode(span.start, span.end)
                else -> addStyle(styles.getValue(span.mark), span.start, span.end)
            }
        }
    }
}

/**
 * 接到输入框 `outputTransformation` 上；只加样式、不改文字，所以光标和选区不受影响。样式见 [markdownSourceText]。
 * 输入框只收得下样式、收不下行内代码的注解， 底块由输入框按 [styled] 另画。
 */
class ComposerMarkdownStyle(private val answer: MarkdownStyle) : OutputTransformation {
    private var last: AnnotatedString? = null

    /** [text] 着好色的样子（[markdownSourceText]），输入框画行内代码的底块也用这一份。 */
    fun styled(text: String): AnnotatedString =
        last?.takeIf { it.text == text } ?: markdownSourceText(text, answer).also { last = it }

    override fun TextFieldBuffer.transformOutput() {
        for (span in styled(originalText.toString()).spanStyles) {
            addStyle(span.item, span.start, span.end)
        }
    }
}
