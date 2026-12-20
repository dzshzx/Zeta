package com.dzshzx.zeta.ui.markdown

internal const val MAX_FENCE_INDENT = 3
internal const val MIN_FENCE_LEN = 3

/** 围栏记号紧凑值类：零堆分配，低 1 位记 `~`/`\``，高位记连续长度。 */
@JvmInline
internal value class FenceToken(private val bits: Int) {
    val isOpen: Boolean
        get() = bits != 0

    val char: Char
        get() = if (bits and 1 == 1) '~' else '`'

    val length: Int
        get() = bits ushr 1

    fun marker(): String = char.toString().repeat(length)

    companion object {
        val NONE = FenceToken(0)

        fun of(char: Char, length: Int) = FenceToken((length shl 1) or if (char == '~') 1 else 0)
    }
}

/** 判断 `[start, end)` 区间是否全为空白。 */
internal fun isBlankRange(text: String, start: Int, end: Int): Boolean {
    for (i in start until end) {
        if (!text[i].isWhitespace()) return false
    }
    return true
}

/** 扫描不超过 [MAX_FENCE_INDENT] 个前导空格后的首个非空格下标，超缩进或越界返回 -1。 */
internal fun scanFenceIndent(text: String, start: Int, end: Int): Int {
    var i = start
    while (i < end && text[i] == ' ' && i - start <= MAX_FENCE_INDENT) i++
    return if (i - start <= MAX_FENCE_INDENT && i < end) i else -1
}

/** 从已知缩进终点 [lead] 起扫描围栏记号；不满足至少 3 个连续 `` ` `` 或 `~` 时返回 [FenceToken.NONE]。 */
internal fun scanFenceTokenAt(text: String, lead: Int, end: Int): FenceToken {
    if (lead < 0 || lead >= end) return FenceToken.NONE
    val c = text[lead]
    if (c != '`' && c != '~') return FenceToken.NONE
    var run = lead
    while (run < end && text[run] == c) run++
    return if (run - lead >= MIN_FENCE_LEN) FenceToken.of(c, run - lead) else FenceToken.NONE
}

/** 扫描 `[start, end)` 行的围栏记号（不含引用前缀）；不满足至少 3 个连续 `` ` `` 或 `~` 时返回 [FenceToken.NONE]。 */
internal fun scanFenceToken(text: String, start: Int, end: Int): FenceToken =
    scanFenceTokenAt(text, scanFenceIndent(text, start, end), end)

/** 逐行推进简单围栏状态（供 [TexMathDelimiters.fenceAfterLine] 与 `StreamingTail` 共用）。 */
internal fun fenceAfterRange(open: FenceToken, text: String, start: Int, end: Int): FenceToken {
    val lead = scanFenceIndent(text, start, end)
    val token = scanFenceTokenAt(text, lead, end)
    if (!open.isOpen) return token
    if (!token.isOpen || token.char != open.char || token.length < open.length) return open
    return if (isBlankRange(text, lead + token.length, end)) FenceToken.NONE else open
}

/** 扫描行首 CommonMark 引用前缀（`>`），返回打包 `Long`（高 32 位为前缀结束下标，低 32 位为引用深度）。 */
internal fun scanQuotePrefix(text: String, start: Int, end: Int): Long {
    var i = start
    var depth = 0
    while (i < end) {
        val lead = scanFenceIndent(text, i, end)
        if (lead < 0 || text[lead] != '>') break
        depth++
        var next = lead + 1
        if (next < end && text[next] == ' ') next++
        i = next
    }
    return (i.toLong() shl 32) or (depth.toLong() and 0xFFFFFFFFL)
}

internal fun unpackQuoteEnd(packed: Long): Int = (packed ushr 32).toInt()

internal fun unpackQuoteDepth(packed: Long): Int = packed.toInt()

/** 预览场景（如流式思考尾窗）需降级为纯围栏的重型渲染块语言名，统一归口在 `ui/markdown` 内维护。 */
internal fun isHeavyFenceLanguage(lang: String): Boolean =
    lang.equals("mermaid", ignoreCase = true) || lang.equals("carousel", ignoreCase = true)
