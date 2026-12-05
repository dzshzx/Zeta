package com.dzshzx.zeta.ui.markdown

/**
 * 流式中途的「虚拟结尾」：文本末尾常停在半截语法上，解析前先把末尾补齐或藏起，免得半截语法先按原文闪一下、闭合后再变样子。 结果是保留前 [keep] 个字符、再接上
 * [append]；改动只在末尾，前面的偏移不变，所以同样的处理可以原样作用在调用方的原文上。
 */
internal class StreamingEnd(val keep: Int, val append: String) {
    fun applyTo(text: String): String = text.substring(0, keep) + append
}

/** 按顺序：藏起还没确认的表格、补上还开着的代码围栏（补了就到此为止）、藏起没写完的链接、补上行内结构的闭合。[text] 是替换过定界符的文本。 */
internal fun streamingEnd(text: String): StreamingEnd {
    val cut =
        if (openFence(text) == null && !hasOpenBlockMath(text)) unconfirmedTableStart(text)
        else text.length
    val kept = text.substring(0, cut)
    val fence = openFence(kept)
    if (fence != null) {
        val newline = if (kept.isEmpty() || kept.endsWith('\n')) "" else "\n"
        return StreamingEnd(cut, newline + fence)
    }
    val linkCut = unfinishedLinkStart(kept)
    val visible = kept.substring(0, linkCut)
    return StreamingEnd(linkCut, inlineClosers(visible))
}

private fun openFence(text: String): String? {
    var open: String? = null
    for (line in text.split('\n')) open = TexMathDelimiters.fenceAfterLine(open, line)
    return open
}

/** 围栏外有没闭合的块级公式：以 `$$` 开头、同一行和后面都没闭合；或替换后仍以 `\[` 开头的行。 */
private fun hasOpenBlockMath(text: String): Boolean {
    val lines = text.split('\n')
    var fence: String? = null
    for ((index, line) in lines.withIndex()) {
        val next = TexMathDelimiters.fenceAfterLine(fence, line)
        val inFence = fence != null || next != null
        fence = next
        if (inFence) continue
        val trimmed = line.trimStart()
        if (trimmed.startsWith("\\[")) return true
        if (!trimmed.startsWith("$$")) continue
        val closedLater =
            hasUnescapedDollars(trimmed.substring(2)) ||
                (index + 1 until lines.size).any { hasUnescapedDollars(lines[it]) }
        if (!closedLater) return true
    }
    return false
}

private fun hasPipe(line: String): Boolean {
    for (i in line.indices) if (line[i] == '|' && (i == 0 || line[i - 1] != '\\')) return true
    return false
}

private val DelimiterCell = Regex("-{3,}")

/** 写完的表格分隔行：去掉首尾各一个 `|` 后按 `|` 切开，每格去掉两头的 `:` 后是至少 3 个 `-`。 */
private fun isCompleteDelimiterRow(line: String): Boolean {
    val cells = line.trim().removePrefix("|").removeSuffix("|").split('|')
    return cells.all { DelimiterCell.matches(it.trim().trim(':')) }
}

private fun looksLikeDelimiterRow(line: String) =
    line.isNotBlank() && line.all { it == '|' || it == ':' || it == '-' || it.isWhitespace() }

/** 最后一个块里还没确认的表格从哪里藏起；不用藏时返回文本长度。 */
private fun unconfirmedTableStart(text: String): Int {
    val lines = text.split('\n')
    val last = lines.size - 1
    val first = lastBlockStart(lines)
    if ((first until last).any { hasPipe(lines[it]) && isCompleteDelimiterRow(lines[it + 1]) }) {
        return text.length
    }
    val current = lines[last]
    val currentStart = text.length - current.length
    val previous = if (last > first) lines[last - 1] else null
    if (previous == null || !hasPipe(previous)) {
        return if (current.isNotBlank() && hasPipe(current)) currentStart else text.length
    }
    return afterHeaderRow(text, current, currentStart - previous.length - 1)
}

/** 上一行带竖线（像表头）时：当前行空着或像在写分隔行，就从上一行起藏，分隔行写完、或表头后空了一整行时不藏。 */
private fun afterHeaderRow(text: String, current: String, previousStart: Int): Int {
    val currentStart = text.length - current.length
    return when {
        current.isBlank() -> if (text.endsWith("\n\n")) text.length else previousStart
        looksLikeDelimiterRow(current) ->
            if (isCompleteDelimiterRow(current)) text.length else previousStart
        hasPipe(current) -> currentStart
        else -> text.length
    }
}

/** 最后一个块的第一行：最后一个空行之后。最后一行是空的只说明刚换行，不算分块的空行。 */
private fun lastBlockStart(lines: List<String>): Int {
    for (i in lines.size - 2 downTo 0) if (lines[i].isBlank()) return i + 1
    return 0
}

/** 扫描时遇到的一处特殊写法：跳到 [next] 继续，或 [stop] 表示末尾是正在输入的公式、行内代码，后面不再看。 */
private class Skip(val next: Int, val stop: Boolean = false)

/** 两遍扫描共用的跳过规则：转义、行内代码、已闭合的公式整段跳过；没闭合的行内代码和正在输入的公式停止。没有特殊写法时 null。 */
private fun skipAt(text: String, i: Int): Skip? =
    when (text[i]) {
        '\\' -> backslashAt(text, i)
        '`' -> {
            val run = runOf(text, i, '`')
            val close = findRun(text, i + run, run)
            if (close < 0) Skip(i, stop = true) else Skip(close + run)
        }
        '$' -> dollarAt(text, i)
        else -> null
    }

private fun backslashAt(text: String, i: Int): Skip =
    when (text.getOrNull(i + 1)) {
        '(' -> if (!hasBlankLine(text, i + 2)) Skip(i, stop = true) else Skip(i + 2)
        '[' -> if (onlySpaceBefore(text, i)) Skip(i, stop = true) else Skip(i + 2)
        else -> Skip(i + 2)
    }

private fun dollarAt(text: String, i: Int): Skip {
    if (text.startsWith("$$", i)) {
        val close = findUnescapedDollars(text, i + 2)
        return if (close < 0) Skip(i, stop = true) else Skip(close + 2)
    }
    val next = text.getOrNull(i + 1)
    val prev = text.getOrNull(i - 1)
    val canOpen =
        next != null &&
            !next.isWhitespace() &&
            !(prev != null && (prev.isAsciiWord() || prev == '$'))
    if (!canOpen) return Skip(i + 1)
    val close = nextDollar(text, i + 1)
    if (close >= 0 && closesFormula(text, close)) return Skip(close + 1)
    val tail = text.substring(i + 1)
    val typing = '\n' !in tail && tail.any { it in "\\^_{[=" }
    return if (typing) Skip(i, stop = true) else Skip(i + 1)
}

private fun closesFormula(text: String, at: Int): Boolean {
    val after = text.getOrNull(at + 1)
    return !text[at - 1].isWhitespace() && !(after != null && (after.isAsciiWord() || after == '$'))
}

private fun nextDollar(text: String, from: Int): Int {
    var i = from
    while (i < text.length) {
        when (text[i]) {
            '\\' -> i += 2
            '$' -> return i
            else -> i++
        }
    }
    return -1
}

private fun findUnescapedDollars(text: String, from: Int): Int {
    var i = from
    while (i < text.length - 1) {
        when {
            text[i] == '\\' -> i += 2
            text[i] == '$' && text[i + 1] == '$' -> return i
            else -> i++
        }
    }
    return -1
}

private fun hasBlankLine(text: String, from: Int): Boolean {
    val lines = text.substring(from).split('\n')
    for (k in 1 until lines.size) if (lines[k].isBlank()) return true
    return false
}

private fun onlySpaceBefore(text: String, at: Int): Boolean {
    var i = at - 1
    while (i >= 0 && text[i] != '\n') {
        if (!text[i].isWhitespace()) return false
        i--
    }
    return true
}

private fun runOf(text: String, start: Int, c: Char): Int {
    var end = start
    while (end < text.length && text[end] == c) end++
    return end - start
}

/** 从 [from] 起恰好 [length] 个反引号的串的位置，没有时 -1。 */
private fun findRun(text: String, from: Int, length: Int): Int {
    var i = from
    while (i < text.length) {
        if (text[i] != '`') {
            i++
            continue
        }
        val n = runOf(text, i, '`')
        if (n == length) return i
        i += n
    }
    return -1
}

/** 没写完的链接从哪里藏起（前面紧挨 `!` 时连它一起）；没有时返回文本长度。 */
private fun unfinishedLinkStart(text: String): Int {
    val brackets = ArrayList<Int>()
    var i = 0
    while (i < text.length) {
        val skip = skipAt(text, i)
        when {
            skip != null && skip.stop -> break
            skip != null -> i = skip.next
            text[i] == '[' -> brackets += i++
            text[i] == ']' && brackets.isNotEmpty() -> {
                val open = brackets.removeAt(brackets.lastIndex)
                val close = if (text.getOrNull(i + 1) == '(') destinationEnd(text, i + 2) else i
                if (close < 0) return withBang(text, open)
                i = close + 1
            }
            else -> i++
        }
    }
    return if (brackets.isEmpty()) text.length else withBang(text, brackets.last())
}

private fun withBang(text: String, at: Int) = if (at > 0 && text[at - 1] == '!') at - 1 else at

/** 链接目标的右括号位置（目标里的括号要配平），到末尾都没闭合时 -1。 */
private fun destinationEnd(text: String, from: Int): Int {
    var depth = 1
    var i = from
    while (i < text.length) {
        when (text[i]) {
            '\\' -> i++
            '(' -> depth++
            ')' -> {
                depth--
                if (depth == 0) return i
            }
        }
        i++
    }
    return -1
}

/** 行内结构的闭合：停在行内代码里时补反引号，开着的强调记号按后开先闭补上。 */
private fun inlineClosers(text: String): String {
    val stack = ArrayList<String>()
    var i = 0
    while (i < text.length) {
        val skip = skipAt(text, i)
        if (skip != null && skip.stop) {
            val code = if (text[i] == '`') "`".repeat(runOf(text, i, '`')) else ""
            return code + stack.asReversed().joinToString("")
        }
        i = skip?.next ?: emphasisAt(text, i, stack)
    }
    return stack.asReversed().joinToString("")
}

/** [at] 处可能是强调记号（`**`、`__`、`~~`、`*`、`_`）：按开闭规则进出栈，返回下一个位置。 */
private fun emphasisAt(text: String, at: Int, stack: MutableList<String>): Int {
    val c = text[at]
    if (c != '*' && c != '_' && c != '~') return at + 1
    val length = if (runOf(text, at, c) >= 2) 2 else 1
    if (c != '~' || length == 2) emphasis(text, at, text.substring(at, at + length), stack)
    return at + length
}

private fun emphasis(text: String, at: Int, token: String, stack: MutableList<String>) {
    val prev = text.getOrNull(at - 1)
    val next = text.getOrNull(at + token.length)
    if (prev != null && !prev.isWhitespace() && stack.lastOrNull() == token) {
        stack.removeAt(stack.lastIndex)
        return
    }
    val midWord =
        token[0] == '_' &&
            prev != null &&
            prev.isLetterOrDigit() &&
            next != null &&
            next.isLetterOrDigit()
    if (next != null && !next.isWhitespace() && !midWord) stack += token
}
