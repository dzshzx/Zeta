package com.dzshzx.zeta.ui.chat

import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.buildAnnotatedString
import com.dzshzx.zeta.core.DiffKind
import com.dzshzx.zeta.core.DiffLine
import com.dzshzx.zeta.ui.markdown.SyntaxPalette
import com.dzshzx.zeta.ui.markdown.SyntaxSpan
import com.dzshzx.zeta.ui.markdown.tokenizeSemantic

private const val MAX_WORD_DIFF_BLOCK_LINES = 64
private const val MAX_WORD_DIFF_LINE_CHARS = 1_000
private const val MAX_WORD_DIFF_TOKENS = 256
private const val MIN_PAIR_SIMILARITY_UNEQUAL = 0.45f
private const val MIN_PAIR_SIMILARITY_EQUAL = 0.25f

private data class WordToken(val start: Int, val end: Int, val text: String)

/**
 * 两阶段 Diff 行渲染管线：
 * 1. **阶段 1（语义语法前景着色）**：对旧侧（Context+Removed）与新侧（Context+Added）分别跑主题解耦的
 *    `CodeHighlighter.tokenizeSemantic`，避免某行删除未闭合字符串/注释污染新增行语法色；
 * 2. **阶段 2（词级行内差异底色）**：将相邻 `Removed` 块与紧随其后的 `Added` 块按行配对（等长 1:1，不等长按相似度 ≥ 0.45 保序贪心匹配）， 以
 *    `[字母数字下划线词 | 标点 | 空白]` 词元跑 LCS 词级对比，在语法前景色之上叠加更深一层增/删词级底色 `SpanStyle(background = ...)`。 两种
 *    Span 全部落在同一份 [AnnotatedString] 内，在 `wrapLines=true` 续行折行时 100% 连续不断裂。
 */
internal fun highlightDiffHunkLines(
    lines: List<DiffLine>,
    filePath: String,
    syntaxPalette: SyntaxPalette,
    diffPalette: DiffPalette,
    maxLineChars: Int = 400,
): List<AnnotatedString> {
    if (lines.isEmpty()) return emptyList()
    val displayTexts = List(lines.size) { displayLine(lines[it].text, maxLineChars) }

    // 阶段 1：分别对旧侧/新侧语义分词
    val syntaxByLine = computeSideAwareSyntaxSpans(lines, displayTexts, filePath)

    // 阶段 2：相邻 Removed + Added 块词级行内 Diff
    val wordDiffRanges = computeHunkWordDiffRanges(lines, displayTexts)

    return List(lines.size) { idx ->
        val text = displayTexts[idx]
        val syntaxSpans = syntaxByLine[idx]
        val wordRanges = wordDiffRanges[idx]
        if (syntaxSpans.isEmpty() && wordRanges.isEmpty()) {
            AnnotatedString(text)
        } else {
            val wordBg =
                when (lines[idx].kind) {
                    DiffKind.Added -> diffPalette.addedWordBackground
                    DiffKind.Removed -> diffPalette.removedWordBackground
                    DiffKind.Context -> Color.Unspecified
                }
            buildAnnotatedString {
                append(text)
                for (span in syntaxSpans) {
                    if (span.end > span.start && span.end <= text.length) {
                        addStyle(
                            SpanStyle(color = syntaxPalette.colorFor(span.kind)),
                            span.start,
                            span.end,
                        )
                    }
                }
                if (wordBg != Color.Unspecified) {
                    for (range in wordRanges) {
                        val s = range.first.coerceIn(0, text.length)
                        val e = (range.last + 1).coerceIn(s, text.length)
                        if (e > s) {
                            addStyle(SpanStyle(background = wordBg), s, e)
                        }
                    }
                }
            }
        }
    }
}

private fun computeSideAwareSyntaxSpans(
    lines: List<DiffLine>,
    displayTexts: List<String>,
    filePath: String,
): Array<List<SyntaxSpan>> {
    val result = Array<List<SyntaxSpan>>(lines.size) { emptyList() }
    val newIndices = ArrayList<Int>(lines.size)
    val oldIndices = ArrayList<Int>(lines.size)
    for (i in lines.indices) {
        when (lines[i].kind) {
            DiffKind.Context -> {
                newIndices += i
                oldIndices += i
            }
            DiffKind.Added -> newIndices += i
            DiffKind.Removed -> oldIndices += i
        }
    }
    fillSideSyntax(oldIndices, displayTexts, filePath, result, overwrite = true)
    fillSideSyntax(newIndices, displayTexts, filePath, result, overwrite = true)
    return result
}

private fun fillSideSyntax(
    indices: List<Int>,
    displayTexts: List<String>,
    filePath: String,
    out: Array<List<SyntaxSpan>>,
    overwrite: Boolean,
) {
    if (indices.isEmpty()) return
    val joined = buildString {
        indices.forEachIndexed { pos, idx ->
            if (pos > 0) append('\n')
            append(displayTexts[idx])
        }
    }
    val spans = tokenizeSemantic(joined, filePath)
    if (spans.isEmpty()) return
    var lineStart = 0
    var spanIdx = 0
    for (lineIndex in indices) {
        val len = displayTexts[lineIndex].length
        val lineEnd = lineStart + len
        while (spanIdx < spans.size && spans[spanIdx].end <= lineStart) spanIdx++
        if (overwrite || out[lineIndex].isEmpty()) {
            if (spanIdx < spans.size && spans[spanIdx].start < lineEnd) {
                val lineSpans = ArrayList<SyntaxSpan>()
                var j = spanIdx
                while (j < spans.size && spans[j].start < lineEnd) {
                    val s = maxOf(spans[j].start, lineStart) - lineStart
                    val e = minOf(spans[j].end, lineEnd) - lineStart
                    if (e > s) lineSpans += SyntaxSpan(s, e, spans[j].kind)
                    j++
                }
                out[lineIndex] = lineSpans
            }
        }
        lineStart = lineEnd + 1
    }
}

internal fun computeHunkWordDiffRanges(
    lines: List<DiffLine>,
    displayTexts: List<String> = lines.map { displayLine(it.text) },
): Array<List<IntRange>> {
    val out = Array<List<IntRange>>(lines.size) { emptyList() }
    var i = 0
    while (i < lines.size) {
        if (lines[i].kind != DiffKind.Removed) {
            i++
            continue
        }
        val remStart = i
        while (i < lines.size && lines[i].kind == DiffKind.Removed) i++
        val remEnd = i
        val addStart = i
        while (i < lines.size && lines[i].kind == DiffKind.Added) i++
        val addEnd = i
        val remCount = remEnd - remStart
        val addCount = addEnd - addStart
        if (remCount == 0 || addCount == 0) continue
        if (remCount > MAX_WORD_DIFF_BLOCK_LINES || addCount > MAX_WORD_DIFF_BLOCK_LINES) continue

        if (remCount == addCount) {
            for (k in 0 until remCount) {
                val rIdx = remStart + k
                val aIdx = addStart + k
                val pair =
                    computeInlineWordDiff(
                        displayTexts[rIdx],
                        displayTexts[aIdx],
                        minSimilarity = MIN_PAIR_SIMILARITY_EQUAL,
                    )
                if (pair != null) {
                    out[rIdx] = pair.first
                    out[aIdx] = pair.second
                }
            }
        } else {
            // 不等长块：按相似度 >= 0.45 保持相对顺序贪心配对
            var nextAdd = 0
            for (r in 0 until remCount) {
                val rIdx = remStart + r
                val rText = displayTexts[rIdx]
                var bestAdd = -1
                var bestSim = MIN_PAIR_SIMILARITY_UNEQUAL
                for (a in nextAdd until addCount) {
                    val aText = displayTexts[addStart + a]
                    val sim = lineSimilarity(rText, aText)
                    if (sim >= bestSim) {
                        bestSim = sim
                        bestAdd = a
                    }
                }
                if (bestAdd >= 0) {
                    val aIdx = addStart + bestAdd
                    val pair =
                        computeInlineWordDiff(
                            rText,
                            displayTexts[aIdx],
                            minSimilarity = MIN_PAIR_SIMILARITY_UNEQUAL,
                        )
                    if (pair != null) {
                        out[rIdx] = pair.first
                        out[aIdx] = pair.second
                    }
                    nextAdd = bestAdd + 1
                    if (nextAdd >= addCount) break
                }
            }
        }
    }
    return out
}

/** 计算单对增/删行的词级差异区间；若行过长、完全相同或相似度低于 [minSimilarity] 返回 null。 */
internal fun computeInlineWordDiff(
    oldLine: String,
    newLine: String,
    minSimilarity: Float = MIN_PAIR_SIMILARITY_EQUAL,
): Pair<List<IntRange>, List<IntRange>>? {
    if (oldLine == newLine || oldLine.isEmpty() || newLine.isEmpty()) return null
    if (oldLine.length > MAX_WORD_DIFF_LINE_CHARS || newLine.length > MAX_WORD_DIFF_LINE_CHARS) {
        return null
    }
    val oldTokens = tokenizeWords(oldLine)
    val newTokens = tokenizeWords(newLine)
    if (
        oldTokens.isEmpty() ||
            newTokens.isEmpty() ||
            oldTokens.size > MAX_WORD_DIFF_TOKENS ||
            newTokens.size > MAX_WORD_DIFF_TOKENS
    ) {
        return null
    }
    val lcs = computeTokenLcs(oldTokens, newTokens)
    var commonChars = 0
    for (pair in lcs) {
        val tok = oldTokens[pair.first]
        if (!tok.text.isBlank()) commonChars += tok.end - tok.start
    }
    val oldNonBlank = oldLine.count { !it.isWhitespace() }
    val newNonBlank = newLine.count { !it.isWhitespace() }
    val denom = oldNonBlank + newNonBlank
    if (denom == 0) return null
    val similarity = (2f * commonChars) / denom.toFloat()
    if (similarity < minSimilarity) return null

    val matchedOld = BooleanArray(oldTokens.size)
    val matchedNew = BooleanArray(newTokens.size)
    for ((oi, ni) in lcs) {
        matchedOld[oi] = true
        matchedNew[ni] = true
    }
    val oldRanges = buildChangedRanges(oldTokens, matchedOld)
    val newRanges = buildChangedRanges(newTokens, matchedNew)
    if (oldRanges.isEmpty() && newRanges.isEmpty()) return null
    return oldRanges to newRanges
}

internal fun lineSimilarity(a: String, b: String): Float {
    if (a.isEmpty() || b.isEmpty()) return 0f
    if (a == b) return 1f
    if (a.length > MAX_WORD_DIFF_LINE_CHARS || b.length > MAX_WORD_DIFF_LINE_CHARS) return 0f
    val ta = tokenizeWords(a)
    val tb = tokenizeWords(b)
    if (ta.size > MAX_WORD_DIFF_TOKENS || tb.size > MAX_WORD_DIFF_TOKENS) return 0f
    val lcs = computeTokenLcs(ta, tb)
    var commonChars = 0
    for ((ai, _) in lcs) {
        val tok = ta[ai]
        if (!tok.text.isBlank()) commonChars += tok.end - tok.start
    }
    val denom = a.count { !it.isWhitespace() } + b.count { !it.isWhitespace() }
    return if (denom == 0) 0f else (2f * commonChars) / denom.toFloat()
}

private fun tokenizeWords(line: String): List<WordToken> {
    val out = ArrayList<WordToken>()
    val n = line.length
    var i = 0
    while (i < n) {
        val c = line[i]
        when {
            c.isLetterOrDigit() || c == '_' -> {
                val start = i++
                while (i < n && (line[i].isLetterOrDigit() || line[i] == '_')) i++
                out += WordToken(start, i, line.substring(start, i))
            }
            c.isWhitespace() -> {
                val start = i++
                while (i < n && line[i].isWhitespace()) i++
                out += WordToken(start, i, line.substring(start, i))
            }
            else -> {
                out += WordToken(i, i + 1, line.substring(i, i + 1))
                i++
            }
        }
    }
    return out
}

private fun computeTokenLcs(
    a: List<WordToken>,
    b: List<WordToken>,
): List<Pair<Int, Int>> {
    val m = a.size
    val n = b.size
    // 先剥离完全相同的公共前后缀，常见单处改词场景几乎零 DP 计算
    var prefix = 0
    while (prefix < m && prefix < n && a[prefix].text == b[prefix].text) prefix++
    var suffix = 0
    while (
        suffix < (m - prefix) &&
            suffix < (n - prefix) &&
            a[m - 1 - suffix].text == b[n - 1 - suffix].text
    ) {
        suffix++
    }
    val out = ArrayList<Pair<Int, Int>>(prefix + suffix + 8)
    for (k in 0 until prefix) out += k to k

    val midM = m - prefix - suffix
    val midN = n - prefix - suffix
    if (midM > 0 && midN > 0) {
        val dp = Array(midM + 1) { IntArray(midN + 1) }
        for (i in midM - 1 downTo 0) {
            val at = a[prefix + i].text
            for (j in midN - 1 downTo 0) {
                dp[i][j] =
                    if (at == b[prefix + j].text) dp[i + 1][j + 1] + 1
                    else maxOf(dp[i + 1][j], dp[i][j + 1])
            }
        }
        var i = 0
        var j = 0
        while (i < midM && j < midN) {
            if (a[prefix + i].text == b[prefix + j].text) {
                out += (prefix + i) to (prefix + j)
                i++
                j++
            } else if (dp[i + 1][j] >= dp[i][j + 1]) {
                i++
            } else {
                j++
            }
        }
    }
    for (k in 0 until suffix) {
        out += (m - suffix + k) to (n - suffix + k)
    }
    return out
}

private fun buildChangedRanges(
    tokens: List<WordToken>,
    matched: BooleanArray,
): List<IntRange> {
    val out = ArrayList<IntRange>()
    var runStart = -1
    var runEnd = -1
    for (i in tokens.indices) {
        if (!matched[i]) {
            if (runStart < 0) runStart = tokens[i].start
            runEnd = tokens[i].end - 1
        } else if (runStart >= 0) {
            out += runStart..runEnd
            runStart = -1
            runEnd = -1
        }
    }
    if (runStart >= 0) out += runStart..runEnd
    return out
}
