package com.dzshzx.zeta.ui.markdown

/**
 * LaTeX 的 `\(...\)`、`\[...\]` 定界符：GFM 不认识，反斜杠还会被当成转义吃掉。解析前把能确认是公式的成对定界符原地等长换成 `$$`，
 * 所有字符偏移不变，解析结果的位置可以直接回到原文取字。代码（围栏代码块、行内代码）、转义和没闭合的保持原文。
 */
object TexMathDelimiters {
    fun normalize(source: String): String {
        if (!source.contains("\\(") && !source.contains("\\[")) return source
        return Normalizer(source).run()
    }

    /**
     * 逐行跟踪代码围栏：[open] 是这一行之前开着的围栏记号串（如 "```"），没开着为 null；返回看完 [line] 之后开着的围栏。 记号行是去掉不超过 3 个前导空格后以至少
     * 3 个连续反引号或波浪线开头的行；闭合要求同种记号、不短于开头、且整行只有这串记号。
     */
    fun fenceAfterLine(open: String?, line: String): String? {
        val marker = fenceMarker(line)
        if (open == null) return marker
        val closes =
            marker != null &&
                marker[0] == open[0] &&
                marker.length >= open.length &&
                line.trim() == marker
        return if (closes) null else open
    }

    private fun fenceMarker(line: String): String? {
        var lead = 0
        while (lead < line.length && line[lead] == ' ') lead++
        if (lead > MAX_FENCE_INDENT || lead >= line.length) return null
        val c = line[lead]
        if (c != '`' && c != '~') return null
        var end = lead
        while (end < line.length && line[end] == c) end++
        return if (end - lead >= MIN_FENCE) line.substring(lead, end) else null
    }

    private const val MAX_FENCE_INDENT = 3
    private const val MIN_FENCE = 3

    /** 一次替换：先按行算出哪些行在代码围栏里，再从左到右扫。 */
    private class Normalizer(private val text: String) {
        private val out = text.toCharArray()
        private val lineStarts = IntArrayList()
        private lateinit var fenced: BooleanArray

        fun run(): String {
            splitLines()
            var i = 0
            while (i < text.length) {
                val line = lineAt(i)
                if (fenced[line]) {
                    i = lineEnd(line) + 1
                    continue
                }
                i =
                    when (text[i]) {
                        '\\' -> afterBackslash(i)
                        '`' -> afterBackticks(i)
                        else -> i + 1
                    }
            }
            return String(out)
        }

        private fun splitLines() {
            lineStarts.add(0)
            for (i in text.indices) if (text[i] == '\n') lineStarts.add(i + 1)
            fenced = BooleanArray(lineStarts.size)
            var open: String? = null
            for (line in 0 until lineStarts.size) {
                val content = text.substring(lineStarts[line], lineEnd(line))
                val next = fenceAfterLine(open, content)
                fenced[line] = open != null || next != null
                open = next
            }
        }

        private fun lineEnd(line: Int): Int =
            if (line + 1 < lineStarts.size) lineStarts[line + 1] - 1 else text.length

        private fun lineAt(pos: Int): Int {
            var lo = 0
            var hi = lineStarts.size - 1
            while (lo < hi) {
                val mid = (lo + hi + 1) / 2
                if (lineStarts[mid] <= pos) lo = mid else hi = mid - 1
            }
            return lo
        }

        private fun isBlankLine(line: Int): Boolean = isBlankLineAt(text, lineStarts[line])

        private fun afterBackslash(i: Int): Int =
            when (text.getOrNull(i + 1)) {
                '(' -> inlineFormula(i)
                '[' -> displayFormula(i)
                else -> i + 2
            }

        /** `\(`：往后找未转义的 `\)`，不跨空行、不进围栏行，中间不能全是空白。 */
        private fun inlineFormula(open: Int): Int {
            val close = findClose(open + 2, ')', crossBlank = false)
            return if (close < 0) open + 2 else replaceIfFilled(open, close)
        }

        /** `\[`：前面这一行只有空白；往后找未转义的 `\]`，可以跨空行、不进围栏行，`\]` 后面这一行只剩空白。 */
        private fun displayFormula(open: Int): Int {
            val lineStart = lineStarts[lineAt(open)]
            if (!isBlank(lineStart, open)) return open + 2
            val close = findClose(open + 2, ']', crossBlank = true)
            if (close < 0 || !isBlank(close + 2, lineEnd(lineAt(close)))) return open + 2
            return replaceIfFilled(open, close)
        }

        private fun isBlank(from: Int, to: Int): Boolean {
            for (k in from until to) if (!text[k].isWhitespace()) return false
            return true
        }

        /** 从 [from] 起找未转义的 `\`+[closer]：不进围栏行，[crossBlank] 为 false 时也不跨空行。找不到时 -1。 */
        private fun findClose(from: Int, closer: Char, crossBlank: Boolean): Int {
            var j = from
            while (j < text.length) {
                when (text[j]) {
                    '\n' -> {
                        if (!canEnterLine(j + 1, crossBlank)) return -1
                        j++
                    }
                    '\\' -> {
                        if (text.getOrNull(j + 1) == closer) return j
                        j += 2
                    }
                    else -> j++
                }
            }
            return -1
        }

        /** 从 [start] 开始的下一行能不能跨进去：围栏行不能，[crossBlank] 为 false 时空行和文末也不能。 */
        private fun canEnterLine(start: Int, crossBlank: Boolean): Boolean {
            if (start >= text.length) return crossBlank
            val line = lineAt(start)
            return !fenced[line] && (crossBlank || !isBlankLine(line))
        }

        private fun replaceIfFilled(open: Int, close: Int): Int {
            var filled = false
            for (k in open + 2 until close) if (!text[k].isWhitespace()) filled = true
            if (!filled) return open + 2
            out[open] = '$'
            out[open + 1] = '$'
            out[close] = '$'
            out[close + 1] = '$'
            return close + 2
        }

        /** 行内代码：N 个反引号往后找恰好 N 个的串（不跨空行、不进围栏行），找到就整段跳过，否则这串反引号只是普通字符。 */
        private fun afterBackticks(start: Int): Int {
            val run = runLength(start)
            val close = codeSpanEnd(text, start + run, run) { !fenced[lineAt(it)] }
            return if (close >= 0) close + run else start + run
        }

        private fun runLength(start: Int): Int = backtickRunEnd(text, start) - start
    }
}

/** 只存 Int 的可增长数组，免得装箱。 */
internal class IntArrayList(capacity: Int = 16) {
    private var data = IntArray(capacity)
    var size = 0
        private set

    fun add(value: Int) {
        if (size == data.size) data = data.copyOf(maxOf(4, size * 2))
        data[size++] = value
    }

    operator fun get(index: Int): Int = data[index]

    operator fun set(index: Int, value: Int) {
        data[index] = value
    }
}

/** [codeSpanEnd] 找不到结尾：被空行或调用方不让跨进的行挡住。 */
internal const val CODE_SPAN_BLOCKED = -1

/** [codeSpanEnd] 找不到结尾：一直到文末都没有，后面的文字还可能把它闭合。 */
internal const val CODE_SPAN_OPEN_TO_END = -2

/**
 * 行内代码的结尾：从 [from] 起找恰好 [length] 个反引号的串，返回它的位置。行内代码不跨空行，[canEnter] 再对每个要跨进去的行首判断一次
 * （例如围栏代码块里的行不能进）。被挡住时返回 [CODE_SPAN_BLOCKED]，到文末都没有时返回 [CODE_SPAN_OPEN_TO_END]。
 */
internal inline fun codeSpanEnd(
    text: String,
    from: Int,
    length: Int,
    canEnter: (lineStart: Int) -> Boolean = { true },
): Int {
    var j = from
    while (j < text.length) {
        when (text[j]) {
            '\n' -> {
                val next = j + 1
                if (next >= text.length) return CODE_SPAN_OPEN_TO_END
                if (isBlankLineAt(text, next) || !canEnter(next)) return CODE_SPAN_BLOCKED
                j = next
            }
            '`' -> {
                val end = backtickRunEnd(text, j)
                if (end - j == length) return j
                j = end
            }
            else -> j++
        }
    }
    return CODE_SPAN_OPEN_TO_END
}

/** 从 [start] 起连续反引号串的结束位置。 */
internal fun backtickRunEnd(text: String, start: Int): Int {
    var end = start
    while (end < text.length && text[end] == '`') end++
    return end
}

/** 从行首 [start] 开始的这一行（到换行或文末）是否只有空白。 */
internal fun isBlankLineAt(text: String, start: Int): Boolean {
    var i = start
    while (i < text.length && text[i] != '\n') {
        if (!text[i].isWhitespace()) return false
        i++
    }
    return true
}
