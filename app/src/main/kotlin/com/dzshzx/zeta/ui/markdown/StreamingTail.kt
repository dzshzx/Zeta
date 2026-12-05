package com.dzshzx.zeta.ui.markdown

/**
 * 流式中途的「虚拟结尾」：文本末尾常停在半截语法上，解析前先把末尾补齐或藏起，免得半截语法先按原文闪一下、闭合后再变样子。 结果是保留前 [keep] 个字符、再接上
 * [append]；改动只在末尾，前面的偏移不变，所以同样的处理可以原样作用在调用方的原文上。
 */
internal class StreamingEnd(val keep: Int, val append: String) {
    fun applyTo(text: String): String = text.substring(0, keep) + append
}

/**
 * 按顺序：藏起还没确认的表格、补上还开着的代码围栏（补了就到此为止）、藏起没写完的链接、补上行内结构的闭合。[text] 是替换过定界符的文本。
 *
 * 每个流式分片都要调用一次，所以全文只按行扫一遍（[TailLines]），代码行也只算一次、两遍行内扫描共用（[CodeLines]）。不用藏东西时 `substring`
 * 取的是全长，直接返回原串，不拷贝。
 */
internal fun streamingEnd(text: String): StreamingEnd {
    val lines = TailLines(text)
    // 藏表格只在末尾没有开着的围栏时发生；藏起的起点是带竖线的行，其后只剩空行、像分隔行的行或带竖线的行，都关不上围栏，
    // 所以藏起之后末尾也没有开着的围栏，只看全文末尾即可
    if (lines.fence.isOpen) {
        val newline = if (text.isEmpty() || text.endsWith('\n')) "" else "\n"
        return StreamingEnd(text.length, newline + lines.fence.marker())
    }
    val cut = lines.tableCut()
    val kept = text.substring(0, cut)
    // 藏链接的起点落在非代码行上，它之前的行在截短后的文本里分类不变，所以截短后照样用这一份代码行
    val code = CodeLines(kept)
    val linkCut = unfinishedLinkStart(kept, code)
    val visible = kept.substring(0, linkCut)
    return StreamingEnd(linkCut, inlineClosers(visible, code))
}

/**
 * 代码围栏的记号串：只记字符（反引号或波浪线）和长度，[NONE] 表示没有。判定规则和 [TexMathDelimiters.fenceAfterLine]
 * 一致，只是按行的起止下标看，不切出子串。
 */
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

/** 去掉行首的空白和引用记号 `>` 之后内容的起点：引用、列表里的表格行和公式行按去掉容器前缀后的内容判断。 */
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

/** `[from, to)` 里第一个非空白字符的位置，全是空白时 [to]。 */
private fun skipWhitespace(text: String, from: Int, to: Int): Int {
    var i = from
    while (i < to && text[i].isWhitespace()) i++
    return i
}

/** `[from, to)` 去掉结尾空白后的终点。 */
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

/** 块级公式扫描里一行的结论：还开着、在这一行关上、或这个开头不成公式。 */
private enum class MathLine {
    Continues,
    Closes,
    NotFormula,
}

/**
 * 一次按行扫完全文（只记行的起止下标，不切分、不拷贝），得出三件事：看完全文后开着的围栏 [fence]、有没有没闭合的块级公式、最后一个块里还没确认的表格从哪里藏起 （[tableCut]）。
 *
 * 块级公式：围栏外去掉容器前缀后以恰好两个 `$` 开头、同一行剩下的部分没有别的 `$$` 的行是开头；往后第一个以 `$$` 结尾的行把它关上，关闭行本身不再当开头看。
 * 开头之后遇到围栏记号行、结尾不合规的 `$$` 行或夹着 `$$` 的行时，这个开头不成公式，从那一行起照常往下看；其间以 `\[` 开头的行这时算没闭合。 替换后仍以 `\[`
 * 开头的行也算没闭合。
 */
private class TailLines(private val text: String) {
    var fence = Fence.NONE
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
        if (!openMath) math(start, end, content, inFence = before.isOpen || fence.isOpen)
        // 最后一个块里出现过「带竖线的行紧跟写完的分隔行」就是确认过的表格；最后一行是空的只说明刚换行，不算分块的空行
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

    /** 公式开头之后的一行。返回 true 表示开头不成公式，这一行还要当普通行再看一遍。 */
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
        var trimmed = end
        while (
            trimmed > content && text[trimmed - 1].let { it == ' ' || it == '\t' || it == '\r' }
        ) {
            trimmed--
        }
        if (trimmed - content < 2 || !text.startsWith("$$", trimmed - 2)) {
            val dollars = findUnescapedDollars(text, content, end)
            return if (dollars >= 0) MathLine.NotFormula else MathLine.Continues
        }
        return if (closesBlockMath(text, content, trimmed - 2)) MathLine.Closes
        else MathLine.NotFormula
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

/**
 * 行尾 [at] 处的 `$$`（已去掉其后的空格、制表符、`\r`）能关上块级公式，规则和解析器认块级公式结尾的一致：前面不紧挨 `$`、没被奇数个反斜杠转义、 从内容起点 [content]
 * 到它之间也不另夹未转义的 `$$`。
 */
private fun closesBlockMath(text: String, content: Int, at: Int): Boolean {
    if (at > content && text[at - 1] == '$') return false
    var backslashes = 0
    while (at - backslashes - 1 >= content && text[at - backslashes - 1] == '\\') backslashes++
    return backslashes % 2 == 0 && findUnescapedDollars(text, content, at) < 0
}

/** 这一行（从内容起点 [content] 到 [end]）开启一个多行块级公式：恰好两个 `$` 开头，同一行剩下的部分里没有别的 `$$`。 */
private fun opensBlockMath(text: String, content: Int, end: Int): Boolean =
    text.startsWith("$$", content) &&
        !text.startsWith("$$$", content) &&
        findUnescapedDollars(text, content + 2, end) < 0

/** 扫描时遇到的一处特殊写法：跳到 [next] 继续，或 [stop] 表示末尾是正在输入的公式、行内代码，后面不再看。 */
private class Skip(val next: Int, val stop: Boolean = false)

/**
 * 两遍扫描（藏链接、补闭合）共用的跳过规则：代码块的行（[CodeLines]）整行跳过；转义、行内代码、已闭合的公式整段跳过； 没闭合的行内代码和正在输入的公式停止。[skipAt]
 * 的位置只增不减。
 */
private class TailScanner(private val text: String, private val code: CodeLines) {
    private var segment = 0

    /** [i] 处的特殊写法，没有时 null。 */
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

private fun findUnescapedDollars(text: String, from: Int, to: Int = text.length): Int {
    var i = from
    while (i < to - 1) {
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

/** 行内结构的闭合：停在行内代码里时补反引号，开着的强调记号按后开先闭补上。 */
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

/** [at] 处可能是强调记号（`**`、`__`、`~~`、`*`、`_`）：按开闭规则进出栈，返回下一个位置。 */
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

/**
 * 三个及以上连写的 `*`/`_`（如 `***粗斜***`）：整串先按后开先闭依次闭合栈顶能配上的记号，余下的再整体开启。 逐段切成 `**`+`*` 各自比对时，闭合处的 `***`
 * 会因为和栈顶对不上被当成新的开启。
 */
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
