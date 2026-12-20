package com.dzshzx.zeta.core

/** 截断的位置 [end] 落在一对代理（表情、生僻字这类 BMP 之外的字）中间时往前退一格，不把它切成两半； [from] 是这一段的开头，最多退到它。不在中间时原样返回。 */
fun safeCut(text: CharSequence, end: Int, from: Int = 0): Int =
    if (end > from && end < text.length && text[end - 1].isHighSurrogate()) end - 1 else end

/** 最多 [max] 个字符（UTF-16），不把表情切成两半；截掉了就去掉末尾空白、接上 [ellipsis]（比如「…」，空的就只截不接）。 */
fun String.clipChars(max: Int, ellipsis: String = ""): String {
    if (length <= max) return this
    val head = substring(0, safeCut(this, max.coerceAtLeast(0)))
    return if (ellipsis.isEmpty()) head else head.trimEnd() + ellipsis
}

private val WHITESPACE_RUN = Regex("\\s+")

/** 压成一行（连续的空白换成一个空格、去掉首尾空白）。 */
fun String.singleLine(): String = replace(WHITESPACE_RUN, " ").trim()

/** 压成一行，再截到 [max] 个字符、接上「…」：工具调用的一句话标题用。 */
fun String.clipLine(max: Int): String = singleLine().clipChars(max, "…")

/** 折叠态下截出足够填满 [collapsedLines] 并触发省略号的预览前缀，避免未展开时解析和排版全篇超长正文。 */
fun collapsedTextPreview(text: String, collapsedLines: Int): Pair<String, Boolean> {
    val maxLines = collapsedLines + 6
    val maxChars = maxOf(collapsedLines * 90, 900)
    var lines = 0
    var i = 0
    while (i < text.length) {
        if (text[i] == '\n') {
            lines++
            if (lines >= maxLines) return text.substring(0, i) to true
        }
        if (i >= maxChars) {
            val end = safeCut(text, i + 1)
            return text.substring(0, end) to (end < text.length)
        }
        i++
    }
    return text to false
}
