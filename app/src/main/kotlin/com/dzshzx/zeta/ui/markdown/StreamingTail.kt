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

/**
 * 围栏外有没闭合的块级公式：开头行和关闭行配对着往下扫。开头是去掉容器前缀后以恰好两个 `$` 开头的行，同一行剩下的部分另有 `$$` 时不算开头； 往后第一个以 `$$`
 * 结尾的行把它关上，关闭行本身不再当开头看。途中遇到围栏记号行时这个开头不成公式。替换后仍以 `\[` 开头的行也算没闭合。
 */
private fun hasOpenBlockMath(text: String): Boolean {
    val lines = text.split('\n')
    var fence: String? = null
    var i = 0
    while (i < lines.size) {
        val line = lines[i]
        val next = TexMathDelimiters.fenceAfterLine(fence, line)
        val inFence = fence != null || next != null
        fence = next
        i++
        if (inFence) continue
        val content = blockContent(line)
        if (content.startsWith("\\[")) return true
        if (!opensBlockMath(content)) continue
        val close = blockMathClose(lines, i)
        if (close == MATH_UNCLOSED) return true
        if (close != MATH_NOT_FORMULA) i = close + 1
    }
    return false
}

private const val MATH_UNCLOSED = -1
private const val MATH_NOT_FORMULA = -2

/** 这一行（已去掉容器前缀）开启一个多行块级公式：恰好两个 `$` 开头，同一行剩下的部分里没有别的 `$$`。 */
private fun opensBlockMath(content: String): Boolean =
    content.startsWith("$$") && !content.startsWith("$$$") && findUnescapedDollars(content, 2) < 0

/**
 * 从第 [from] 行起找关闭行，结尾规则和解析器认块级公式的一致（[closingDollars]）。以 `$$` 结尾但不满足条件、中间夹着 `$$`、遇到围栏记号行时
 * 这个开头不成公式，返回 [MATH_NOT_FORMULA]；到文末都没有关闭行时返回 [MATH_UNCLOSED]。
 */
private fun blockMathClose(lines: List<String>, from: Int): Int {
    for (k in from until lines.size) {
        val line = lines[k]
        if (TexMathDelimiters.fenceAfterLine(null, line) != null) return MATH_NOT_FORMULA
        val content = blockContent(line)
        val close = closingDollars(content)
        if (close != null) return if (close >= 0) k else MATH_NOT_FORMULA
        if (hasUnescapedDollars(content)) return MATH_NOT_FORMULA
    }
    return MATH_UNCLOSED
}

/**
 * 和解析器认块级公式结尾的规则一致：去掉行尾空格、制表符、`\r` 后不以 `$$` 结尾时 null；以 `$$` 结尾但前面紧挨 `$`、被奇数个反斜杠转义、 或前面另夹着未转义的 `$$`
 * 时 -1；满足时返回结尾 `$$` 的位置。
 */
private fun closingDollars(line: String): Int? {
    var end = line.length
    while (end > 0 && line[end - 1].let { it == ' ' || it == '\t' || it == '\r' }) end--
    if (end < 2 || line[end - 1] != '$' || line[end - 2] != '$') return null
    val at = end - 2
    if (at > 0 && line[at - 1] == '$') return -1
    var backslashes = 0
    while (at - backslashes - 1 >= 0 && line[at - backslashes - 1] == '\\') backslashes++
    if (backslashes % 2 == 1 || hasUnescapedDollars(line.subSequence(0, at))) return -1
    return at
}

/** 去掉行首的空白和引用记号 `>`：引用、列表里的表格行和公式行按去掉容器前缀后的内容判断。 */
private fun blockContent(line: String): String = line.trimStart {
    it == ' ' || it == '\t' || it == '>'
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

/** 最后一个块里还没确认的表格从哪里藏起；不用藏时返回文本长度。各行按去掉容器前缀后的内容判断，藏的起点按原文的行算。 */
private fun unconfirmedTableStart(text: String): Int {
    val lines = text.split('\n')
    val content = lines.map(::blockContent)
    val last = lines.size - 1
    val first = lastBlockStart(content)
    if (
        (first until last).any { hasPipe(content[it]) && isCompleteDelimiterRow(content[it + 1]) }
    ) {
        return text.length
    }
    val current = content[last]
    val currentStart = text.length - lines[last].length
    if (last <= first || !hasPipe(content[last - 1])) {
        return if (current.isNotBlank() && hasPipe(current)) currentStart else text.length
    }
    return afterHeaderRow(text, current, currentStart, currentStart - lines[last - 1].length - 1)
}

/** 上一行带竖线（像表头）时：当前行空着或像在写分隔行，就从上一行起藏，分隔行写完、或表头后空了一整行时不藏。 */
private fun afterHeaderRow(text: String, current: String, currentStart: Int, previousStart: Int) =
    when {
        current.isBlank() -> if (text.endsWith("\n\n")) text.length else previousStart
        looksLikeDelimiterRow(current) ->
            if (isCompleteDelimiterRow(current)) text.length else previousStart
        hasPipe(current) -> currentStart
        else -> text.length
    }

/** 最后一个块的第一行：最后一个空行之后。最后一行是空的只说明刚换行，不算分块的空行。 */
private fun lastBlockStart(lines: List<String>): Int {
    for (i in lines.size - 2 downTo 0) if (lines[i].isBlank()) return i + 1
    return 0
}

/** 扫描时遇到的一处特殊写法：跳到 [next] 继续，或 [stop] 表示末尾是正在输入的公式、行内代码，后面不再看。 */
private class Skip(val next: Int, val stop: Boolean = false)

/**
 * 两遍扫描（藏链接、补闭合）共用的跳过规则：代码块的行（[CodeLines]）整行跳过；转义、行内代码、已闭合的公式整段跳过； 没闭合的行内代码和正在输入的公式停止。[skipAt]
 * 的位置只增不减。
 */
private class TailScanner(private val text: String) {
    private val code = CodeLines(text)

    /** [i] 处的特殊写法，没有时 null。 */
    fun skipAt(i: Int): Skip? {
        val after = code.skip(i)
        if (after != i) return Skip(after)
        return when (text[i]) {
            '\\' -> backslashAt(i)
            '`' -> backticksAt(i)
            '$' -> dollarAt(text, i)
            else -> null
        }
    }

    private fun backticksAt(i: Int): Skip {
        val run = runOf(text, i, '`')
        return when (val close = codeSpanEnd(text, i + run, run) { !code.contains(it) }) {
            CODE_SPAN_OPEN_TO_END -> Skip(i, stop = true)
            CODE_SPAN_BLOCKED -> Skip(i + run)
            else -> Skip(close + run)
        }
    }

    private fun backslashAt(i: Int): Skip =
        when (text.getOrNull(i + 1)) {
            '(' -> if (!hasBlankLine(text, i + 2)) Skip(i, stop = true) else Skip(i + 2)
            '[' -> if (onlySpaceBefore(text, i)) Skip(i, stop = true) else Skip(i + 2)
            else -> Skip(i + 2)
        }
}

/**
 * 代码块里的行：围栏代码块（含两头的记号行）和四格缩进代码。缩进代码要接在空行或另一行缩进代码后面（不能打断段落）， 在列表里按列表项内容的缩进再多 4 格算。 每段是 `[起点,
 * 下一行行首)`，按位置递增。
 */
private class CodeLines(text: String) {
    private val starts = IntArrayList()
    private val ends = IntArrayList()
    private var cursor = 0

    init {
        var fence: String? = null
        var previous = LineKind.Blank
        var listIndent = 0
        var lineStart = 0
        while (lineStart <= text.length) {
            val newline = text.indexOf('\n', lineStart).let { if (it < 0) text.length else it }
            val line = text.substring(lineStart, newline)
            val next = TexMathDelimiters.fenceAfterLine(fence, line)
            val fenced = fence != null || next != null
            fence = next
            val indent = indentOf(line)
            val kind =
                when {
                    fenced -> LineKind.Code
                    line.isBlank() -> LineKind.Blank
                    previous != LineKind.Text && indent >= listIndent + CODE_INDENT -> LineKind.Code
                    else -> LineKind.Text
                }
            if (kind == LineKind.Code) add(lineStart, newline + 1)
            if (kind == LineKind.Text)
                listIndent = listIndentAfter(line, indent, previous, listIndent)
            previous = kind
            lineStart = newline + 1
        }
    }

    private fun add(start: Int, end: Int) {
        if (ends.size > 0 && ends[ends.size - 1] == start) {
            ends[ends.size - 1] = end
        } else {
            starts.add(start)
            ends.add(end)
        }
    }

    /** [i] 落在代码行里时返回这段代码之后的位置，否则原样返回。[i] 只增不减地调用。 */
    fun skip(i: Int): Int {
        while (cursor < ends.size && ends[cursor] <= i) cursor++
        return if (cursor < ends.size && starts[cursor] <= i) ends[cursor] else i
    }

    /** 行首 [lineStart] 这一行是不是代码行。 */
    fun contains(lineStart: Int): Boolean {
        var lo = 0
        var hi = starts.size - 1
        while (lo <= hi) {
            val mid = (lo + hi) / 2
            when {
                ends[mid] <= lineStart -> lo = mid + 1
                starts[mid] > lineStart -> hi = mid - 1
                else -> return true
            }
        }
        return false
    }
}

private enum class LineKind {
    Blank,
    Text,
    Code,
}

private const val CODE_INDENT = 4
private const val TAB_STOP = 4
private const val MAX_MARKER_SPACES = 4

private val ListMarker = Regex("""^[ \t]*(?:[-+*]|\d{1,9}[.)])(?:([ \t]+)|$)""")

/** 行首空白按列数计，制表符跳到下一个 4 的倍数。 */
private fun indentOf(line: String): Int {
    var column = 0
    for (c in line) {
        column =
            when (c) {
                ' ' -> column + 1
                '\t' -> column + TAB_STOP - column % TAB_STOP
                else -> return column
            }
    }
    return column
}

/** 看完普通文字行 [line] 之后列表项内容的缩进：列表记号行换成它的内容缩进，空行后顶格退出列表的行回到 0，其余不变。 */
private fun listIndentAfter(line: String, indent: Int, previous: LineKind, current: Int): Int {
    val marker = ListMarker.find(line)
    if (marker != null) {
        val spaces = marker.groups[1]?.value?.length ?: 1
        val markerEnd = marker.range.last + 1 - (marker.groups[1]?.value?.length ?: 0)
        return markerEnd + if (spaces in 1..MAX_MARKER_SPACES) spaces else 1
    }
    return if (previous == LineKind.Blank && indent < current) 0 else current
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
    return if (typingFormula(text, i + 1)) Skip(i, stop = true) else Skip(i + 1)
}

/** 从 [from] 到文末是不是一段正在输入的公式：没有换行，且含有 `\`、`^`、`_`、`{`、`[`、`=` 之一。遇到换行即停。 */
private fun typingFormula(text: String, from: Int): Boolean {
    var found = false
    for (k in from until text.length) {
        val c = text[k]
        if (c == '\n') return false
        if (c in FORMULA_HINTS) found = true
    }
    return found
}

private const val FORMULA_HINTS = "\\^_{[="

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

/** [from] 之后到文末有没有空行（文末刚换完行、最后一行是空的也算）。在原串上逐行看，遇到第一个空行即停。 */
private fun hasBlankLine(text: String, from: Int): Boolean {
    var newline = text.indexOf('\n', from)
    while (newline >= 0) {
        if (isBlankLineAt(text, newline + 1)) return true
        newline = text.indexOf('\n', newline + 1)
    }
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

/** 没写完的链接从哪里藏起（前面紧挨 `!` 时连它一起）；没有时返回文本长度。 */
private fun unfinishedLinkStart(text: String): Int {
    val scanner = TailScanner(text)
    val brackets = ArrayList<Int>()
    var i = 0
    while (i < text.length) {
        val skip = scanner.skipAt(i)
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
    val scanner = TailScanner(text)
    val stack = ArrayList<String>()
    var i = 0
    while (i < text.length) {
        val skip = scanner.skipAt(i)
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
