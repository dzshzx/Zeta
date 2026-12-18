package com.dzshzx.zeta.ui.markdown

/**
 * 流式中途的「虚拟结尾」：文本末尾常停在半截语法上，解析前先把末尾补齐或藏起，免得半截语法先按原文闪一下、闭合后再变样子。 结果是保留前 [keep] 个字符、再接上
 * [append]；改动只在末尾，前面的偏移不变，所以同样的处理可以原样作用在调用方的原文上。
 */
internal class StreamingEnd(val keep: Int, val append: String, val openFence: Int = -1) {
    fun applyTo(text: String): String =
        if (append.isEmpty()) text.substring(0, keep) else text.substring(0, keep) + append
}

/**
 * 按顺序：藏起还没确认的表格、补上还开着的代码围栏（补了就到此为止）、藏起没写完的链接、补上行内结构的闭合。[text] 是替换过定界符的文本。
 *
 * 每个流式分片都要调用一次，所以全文只按行扫一遍（[TailLines]），代码行也只算一次、两遍行内扫描共用（[CodeLines]）。不用藏东西时 `substring`
 * 取的是全长，直接返回原串，不拷贝。
 */
internal fun streamingEnd(text: String): StreamingEnd {
    val embed = pendingEmbedStart(text)
    if (embed >= 0) {
        // 在代码里的不是标记，照常显示
        val head = streamingEnd(text.substring(0, embed))
        if (head.openFence < 0 && '`' !in head.append) return head
    }
    // 只有表格、围栏、链接、行内代码或强调可能改变结尾。
    if (text.none { it == '|' || it == '`' || it == '~' || it == '[' || it == '*' || it == '_' }) {
        return StreamingEnd(text.length, "")
    }
    val lines = TailLines(text)
    if (lines.fence.isOpen) {
        val newline = if (text.isEmpty() || text.endsWith('\n')) "" else "\n"
        // 缩进和开头那行一样，否则列表里的代码块收不了口，还会在后面多开出一个
        val indent = text.substring(lines.openFence).takeWhile { it == ' ' }
        return StreamingEnd(
            text.length,
            newline + indent + lines.fence.marker(),
            lines.openFence,
        )
    }
    val cut = lines.tableCut()
    val kept = text.substring(0, cut)
    val code = CodeLines(kept)
    val linkCut = unfinishedLinkStart(kept, code)
    val visible = kept.substring(0, linkCut)
    return StreamingEnd(linkCut, inlineClosers(visible, code))
}

private const val EMBED_OPEN = "<agent-embed"
private const val EMBED_CLOSE = "</agent-embed>"
private const val VISUALIZE_OPEN = "\uE200visualize"
private const val VISUALIZE_CLOSE = '\uE201'

/** 末尾还没写完的嵌入标记从哪里开始，没有时 -1。规则同 Go 侧 `sessionproto.StripIncompleteEmbedTail`。 */
private fun pendingEmbedStart(text: String): Int {
    val visualize =
        text.lastIndexOf(VISUALIZE_OPEN).takeIf {
            it >= 0 && text.indexOf(VISUALIZE_CLOSE, it) < 0
        }
    val embed =
        text.lastIndexOf(EMBED_OPEN, ignoreCase = true).takeIf {
            it >= 0 && embedTagPending(text.substring(it))
        }
    return listOfNotNull(visualize, embed).minOrNull() ?: -1
}

/** 开始标签写完后接着写起了别的正文的不算没写完：漏写了结束标签，再等下去后面的正文一直不显示。 */
private fun embedTagPending(tail: String): Boolean {
    if ("/>" in tail || tail.contains(EMBED_CLOSE, ignoreCase = true)) return false
    val open = tail.indexOf('>')
    return open < 0 || EMBED_CLOSE.startsWith(tail.substring(open + 1).trim(), ignoreCase = true)
}

@JvmInline
private value class Fence(private val bits: Int) {
    val isOpen: Boolean
        get() = bits != 0

    val char: Char
        get() = if (bits and 1 == 1) '~' else '`'

    val length: Int
        get() = bits ushr 1

    fun marker(): String = char.toString().repeat(length)

    companion object {
        val NONE = Fence(0)

        fun of(char: Char, length: Int) = Fence(length shl 1 or if (char == '~') 1 else 0)
    }
}

private const val MAX_FENCE_INDENT = 3
private const val MIN_FENCE = 3

/** `[start, end)` 这一行的围栏记号：去掉不超过 3 个前导空格后至少 3 个连续反引号或波浪线，没有时 [Fence.NONE]。 */
private fun fenceMarkerAt(text: String, start: Int, end: Int): Fence {
    var lead = start
    while (lead < end && text[lead] == ' ') lead++
    if (lead - start > MAX_FENCE_INDENT || lead >= end) return Fence.NONE
    val c = text[lead]
    if (c != '`' && c != '~') return Fence.NONE
    var run = lead
    while (run < end && text[run] == c) run++
    return if (run - lead >= MIN_FENCE) Fence.of(c, run - lead) else Fence.NONE
}

/** 看完 `[start, end)` 这一行之后开着的围栏：闭合要求同种记号、不短于开头、且记号后面只剩空白。 */
private fun fenceAfter(open: Fence, text: String, start: Int, end: Int): Fence {
    val marker = fenceMarkerAt(text, start, end)
    if (!open.isOpen) return marker
    if (!marker.isOpen || marker.char != open.char || marker.length < open.length) return open
    var rest = start
    while (text[rest] == ' ') rest++
    return if (isBlank(text, rest + marker.length, end)) Fence.NONE else open
}

private fun contentStart(text: String, start: Int, end: Int): Int {
    var i = start
    while (i < end && text[i].let { it == ' ' || it == '\t' || it == '>' }) i++
    return i
}

private fun isBlank(text: String, from: Int, to: Int): Boolean {
    for (i in from until to) if (!text[i].isWhitespace()) return false
    return true
}

private fun hasPipe(text: String, from: Int, to: Int): Boolean {
    for (i in from until to) if (text[i] == '|' && (i == from || text[i - 1] != '\\')) return true
    return false
}

/** 写完的表格分隔行：去掉首尾各一个 `|` 后按 `|` 切开，每格去掉两头的 `:` 后是至少 3 个 `-`。 */
private fun isCompleteDelimiterRow(text: String, from: Int, to: Int): Boolean {
    var start = skipWhitespace(text, from, to)
    var end = trimWhitespaceEnd(text, start, to)
    if (start < end && text[start] == '|') start++
    if (start < end && text[end - 1] == '|') end--
    var cell = start
    while (true) {
        var bar = cell
        while (bar < end && text[bar] != '|') bar++
        if (!isDelimiterCell(text, cell, bar)) return false
        if (bar >= end) return true
        cell = bar + 1
    }
}

private const val MIN_DELIMITER_DASHES = 3

private fun skipWhitespace(text: String, from: Int, to: Int): Int {
    var i = from
    while (i < to && text[i].isWhitespace()) i++
    return i
}

private fun trimWhitespaceEnd(text: String, from: Int, to: Int): Int {
    var end = to
    while (end > from && text[end - 1].isWhitespace()) end--
    return end
}

private fun isDelimiterCell(text: String, from: Int, to: Int): Boolean {
    var start = skipWhitespace(text, from, to)
    var end = trimWhitespaceEnd(text, start, to)
    while (start < end && text[start] == ':') start++
    while (end > start && text[end - 1] == ':') end--
    if (end - start < MIN_DELIMITER_DASHES) return false
    for (i in start until end) if (text[i] != '-') return false
    return true
}

private fun looksLikeDelimiterRow(text: String, from: Int, to: Int): Boolean {
    if (isBlank(text, from, to)) return false
    for (i in from until to) {
        val c = text[i]
        if (c != '|' && c != ':' && c != '-' && !c.isWhitespace()) return false
    }
    return true
}

private enum class MathLine {
    Continues,
    Closes,
    NotFormula,
}

private class TailLines(private val text: String) {
    var fence = Fence.NONE
        private set

    var openFence = -1
        private set

    private var openMath = false
    private var mathPending = false
    private var bracketWhilePending = false
    private var confirmedTable = false
    private var previousHasPipe = false
    private var previousStart = 0
    private var lastStart = 0
    private var lastContent = 0

    init {
        var start = 0
        while (true) {
            val newline = text.indexOf('\n', start)
            if (newline < 0) break
            line(start, newline, isLast = false)
            start = newline + 1
        }
        line(start, text.length, isLast = true)
        if (mathPending) openMath = true
    }

    private fun line(start: Int, end: Int, isLast: Boolean) {
        val content = contentStart(text, start, end)
        val before = fence
        fence = fenceAfter(before, text, start, end)
        if (!before.isOpen && fence.isOpen) openFence = start
        if (!openMath) math(start, end, content, inFence = before.isOpen || fence.isOpen)
        if (previousHasPipe && isCompleteDelimiterRow(text, content, end)) confirmedTable = true
        if (isLast) {
            lastStart = start
            lastContent = content
        } else {
            if (isBlank(text, content, end)) confirmedTable = false
            previousStart = start
            previousHasPipe = hasPipe(text, content, end)
        }
    }

    private fun math(start: Int, end: Int, content: Int, inFence: Boolean) {
        if (mathPending && !resolvePending(start, end, content)) return
        if (inFence) return
        when {
            text.startsWith("\\[", content) -> openMath = true
            opensBlockMath(text, content, end) -> {
                mathPending = true
                bracketWhilePending = false
            }
        }
    }

    private fun resolvePending(start: Int, end: Int, content: Int): Boolean =
        when (pendingMathLine(start, end, content)) {
            MathLine.Closes -> {
                mathPending = false
                false
            }
            MathLine.Continues -> {
                if (text.startsWith("\\[", content)) bracketWhilePending = true
                false
            }
            MathLine.NotFormula -> {
                mathPending = false
                openMath = bracketWhilePending
                !openMath
            }
        }

    private fun pendingMathLine(start: Int, end: Int, content: Int): MathLine {
        if (fenceMarkerAt(text, start, end).isOpen) return MathLine.NotFormula
        val closeAt = closingDollars(text, content, end)
        return when {
            closeAt == null ->
                if (findUnescapedDollars(text, content, end) >= 0) MathLine.NotFormula
                else MathLine.Continues
            closeAt >= 0 -> MathLine.Closes
            else -> MathLine.NotFormula
        }
    }

    /**
     * 最后一个块里还没确认的表格从哪里藏起，按原文的行算，只在末尾没有开着的围栏时调用；块级公式还开着时公式里的竖线不当表格，和不用藏时一样返回文本长度。上一行带竖线（像表头）时：
     * 当前行空着或像在写分隔行，就从上一行起藏，分隔行写完、或表头后空了一整行时不藏。
     */
    fun tableCut(): Int {
        val end = text.length
        if (openMath || confirmedTable) return end
        val pipe = hasPipe(text, lastContent, end)
        if (!previousHasPipe) return if (pipe) lastStart else end
        return when {
            isBlank(text, lastContent, end) -> if (text.endsWith("\n\n")) end else previousStart
            looksLikeDelimiterRow(text, lastContent, end) ->
                if (isCompleteDelimiterRow(text, lastContent, end)) end else previousStart
            pipe -> lastStart
            else -> end
        }
    }
}

private fun opensBlockMath(text: String, content: Int, end: Int): Boolean =
    text.startsWith("$$", content) &&
        !text.startsWith("$$$", content) &&
        findUnescapedDollars(text, content + 2, end) < 0

private class Skip(val next: Int, val stop: Boolean = false)

private class TailScanner(private val text: String, private val code: CodeLines) {
    private var segment = 0

    fun skipAt(i: Int): Skip? {
        segment = code.firstEndingAfter(i, segment)
        val after = code.skip(segment, i)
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
 * 下一行行首)`，按位置递增。只记下标，读的位置由各个扫描自己记。
 */
private class CodeLines(text: String) {
    private val starts = IntArrayList()
    private val ends = IntArrayList()

    init {
        var fence = Fence.NONE
        var previous = LineKind.Blank
        var listIndent = 0
        var lineStart = 0
        while (lineStart <= text.length) {
            val end = text.indexOf('\n', lineStart).let { if (it < 0) text.length else it }
            val next = fenceAfter(fence, text, lineStart, end)
            val fenced = fence.isOpen || next.isOpen
            fence = next
            val indent = indentOf(text, lineStart, end)
            val kind =
                when {
                    fenced -> LineKind.Code
                    isBlank(text, lineStart, end) -> LineKind.Blank
                    previous != LineKind.Text && indent >= listIndent + CODE_INDENT -> LineKind.Code
                    else -> LineKind.Text
                }
            if (kind == LineKind.Code) add(lineStart, end + 1)
            if (kind == LineKind.Text) {
                val item = listContentIndent(text, lineStart, end)
                listIndent =
                    when {
                        item >= 0 -> item
                        previous == LineKind.Blank && indent < listIndent -> 0
                        else -> listIndent
                    }
            }
            previous = kind
            lineStart = end + 1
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

    /** 从第 [from] 段起第一段结束在 [i] 之后的段的序号，没有时是段数。 */
    fun firstEndingAfter(i: Int, from: Int): Int {
        var k = from
        while (k < ends.size && ends[k] <= i) k++
        return k
    }

    /** [i] 落在第 [segment] 段里时返回这段代码之后的位置，否则原样返回。 */
    fun skip(segment: Int, i: Int): Int =
        if (segment < ends.size && starts[segment] <= i) ends[segment] else i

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
private const val MAX_ORDERED_DIGITS = 9

/** 行首空白按列数计，制表符跳到下一个 4 的倍数。 */
private fun indentOf(text: String, start: Int, end: Int): Int {
    var column = 0
    for (i in start until end) {
        column =
            when (text[i]) {
                ' ' -> column + 1
                '\t' -> column + TAB_STOP - column % TAB_STOP
                else -> return column
            }
    }
    return column
}

/**
 * 列表记号行（行首空白后是 `-`、`+`、`*` 或 1 到 9 位数字加 `.`、`)`，再接空格制表符或行尾）的内容缩进：记号之后在行内的位置，加上记号后的空白个数（1 到 4
 * 个照算，否则按 1 个）。不是记号行时 -1。
 */
private fun listContentIndent(text: String, start: Int, end: Int): Int {
    var i = start
    while (i < end && (text[i] == ' ' || text[i] == '\t')) i++
    val markerEnd = listMarkerEnd(text, i, end)
    if (markerEnd < 0) return -1
    var gap = markerEnd
    while (gap < end && (text[gap] == ' ' || text[gap] == '\t')) gap++
    val spaces = gap - markerEnd
    if (spaces == 0 && !atLineEnd(text, markerEnd, end)) return -1
    return markerEnd - start + if (spaces in 1..MAX_MARKER_SPACES) spaces else 1
}

private fun listMarkerEnd(text: String, at: Int, end: Int): Int {
    if (at >= end) return -1
    if (text[at] == '-' || text[at] == '+' || text[at] == '*') return at + 1
    var digits = at
    while (digits < end && text[digits] in '0'..'9') digits++
    val count = digits - at
    if (count !in 1..MAX_ORDERED_DIGITS || digits >= end) return -1
    return if (text[digits] == '.' || text[digits] == ')') digits + 1 else -1
}

/** 记号后面算行尾：真到行尾，或只剩一个行结束符（CRLF 换行切行后留下的 `\r`，或 Unicode 的 `\u0085`、`\u2028`、`\u2029`）。 */
private fun atLineEnd(text: String, at: Int, end: Int): Boolean =
    at == end || at == end - 1 && text[at] in LINE_TERMINATORS

private const val LINE_TERMINATORS = "\r\u0085  "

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

private fun unfinishedLinkStart(text: String, code: CodeLines): Int {
    val scanner = TailScanner(text, code)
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

private fun inlineClosers(text: String, code: CodeLines): String {
    val scanner = TailScanner(text, code)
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

private fun emphasisAt(text: String, at: Int, stack: MutableList<String>): Int {
    val c = text[at]
    if (c != '*' && c != '_' && c != '~') return at + 1
    val run = runOf(text, at, c)
    if (run >= 3 && c != '~') {
        if (!ruleLine(text, at, c)) longRun(text, at, run, stack)
        return at + run
    }
    val length = if (run >= 2) 2 else 1
    if (c != '~' || length == 2) emphasis(text, at, text.substring(at, at + length), stack)
    return at + length
}

private fun longRun(text: String, at: Int, run: Int, stack: MutableList<String>) {
    var left = run
    val prev = text.getOrNull(at - 1)
    if (prev != null && !prev.isWhitespace()) {
        while (left > 0) {
            val top = stack.lastOrNull() ?: break
            if (top[0] != text[at] || top.length > left) break
            stack.removeAt(stack.lastIndex)
            left -= top.length
        }
    }
    val next = text.getOrNull(at + run)
    val midWord =
        text[at] == '_' && prev?.isLetterOrDigit() == true && next?.isLetterOrDigit() == true
    if (left == 0 || next == null || next.isWhitespace() || midWord) return
    val c = text[at].toString()
    if (left % 2 == 1) stack += c
    repeat(left / 2) { stack += c + c }
}

/** [at] 所在行只由 [c] 和空白组成（`***`、`___` 分隔线），这行的记号不是强调。 */
private fun ruleLine(text: String, at: Int, c: Char): Boolean {
    val start = text.lastIndexOf('\n', at) + 1
    val end = text.indexOf('\n', at).let { if (it < 0) text.length else it }
    for (i in start until end) if (
        text[i] != c && text[i] != ' ' && text[i] != '\t' && text[i] != '\r'
    )
        return false
    return true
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
