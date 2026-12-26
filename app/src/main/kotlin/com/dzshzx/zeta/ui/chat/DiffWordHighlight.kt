package com.dzshzx.zeta.ui.chat

import androidx.collection.LruCache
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
private const val DIFF_HUNK_CACHE_BUDGET_BYTES = 2 * 1024 * 1024
private const val DIFF_HUNK_CACHE_MIN_WEIGHT = 256

private data class WordToken(
    val start: Int,
    val end: Int,
    val text: String,
    val nonBlankWeight: Int,
)

private class DiffHunkCacheKey(
    val filePath: String,
    val maxLineChars: Int,
    val kinds: ByteArray,
    val rawTexts: Array<String>,
) {
    private val cachedHash: Int = run {
        var h = filePath.hashCode()
        h = 31 * h + maxLineChars
        h = 31 * h + kinds.contentHashCode()
        h = 31 * h + rawTexts.contentHashCode()
        h
    }

    override fun hashCode(): Int = cachedHash

    override fun equals(other: Any?): Boolean {
        if (this === other) return true
        if (other !is DiffHunkCacheKey) return false
        return cachedHash == other.cachedHash &&
            maxLineChars == other.maxLineChars &&
            filePath == other.filePath &&
            kinds.contentEquals(other.kinds) &&
            rawTexts.contentEquals(other.rawTexts)
    }
}

private class CachedDiffHunkAnalysis(
    val displayTexts: List<String>,
    val syntaxByLine: Array<List<SyntaxSpan>>,
    val wordDiffRanges: Array<List<IntRange>>,
    val approxBytes: Int,
)

private val diffHunkCache =
    object : LruCache<DiffHunkCacheKey, CachedDiffHunkAnalysis>(DIFF_HUNK_CACHE_BUDGET_BYTES) {
        override fun sizeOf(key: DiffHunkCacheKey, value: CachedDiffHunkAnalysis): Int =
            maxOf(value.approxBytes, DIFF_HUNK_CACHE_MIN_WEIGHT)
    }

private val diffHunkCacheHitCounter = java.util.concurrent.atomic.AtomicLong(0L)

internal fun diffHunkCacheHitCountForTest(): Long = diffHunkCacheHitCounter.get()

internal fun resetDiffHunkCacheForTest() {
    diffHunkCache.evictAll()
    diffHunkCacheHitCounter.set(0L)
}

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
    val analysis = analyzeDiffHunk(lines, filePath, maxLineChars)
    val displayTexts = analysis.displayTexts
    val syntaxByLine = analysis.syntaxByLine
    val wordDiffRanges = analysis.wordDiffRanges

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

private fun analyzeDiffHunk(
    lines: List<DiffLine>,
    filePath: String,
    maxLineChars: Int,
): CachedDiffHunkAnalysis {
    val key =
        DiffHunkCacheKey(
            filePath = filePath,
            maxLineChars = maxLineChars,
            kinds = ByteArray(lines.size) { lines[it].kind.ordinal.toByte() },
            rawTexts = Array(lines.size) { lines[it].text },
        )
    diffHunkCache[key]?.let {
        diffHunkCacheHitCounter.incrementAndGet()
        return it
    }
    val displayTexts = List(lines.size) { displayLine(lines[it].text, maxLineChars) }
    // 阶段 1：分别对旧侧/新侧语义分词
    val syntaxByLine = computeSideAwareSyntaxSpans(lines, displayTexts, filePath)
    // 阶段 2：相邻 Removed + Added 块词级行内 Diff
    val wordDiffRanges = computeHunkWordDiffRanges(lines, displayTexts)
    var approxBytes = filePath.length * 2 + lines.size * 32
    for (i in lines.indices) {
        approxBytes +=
            displayTexts[i].length * 2 + syntaxByLine[i].size * 16 + wordDiffRanges[i].size * 16
    }
    val result = CachedDiffHunkAnalysis(displayTexts, syntaxByLine, wordDiffRanges, approxBytes)
    diffHunkCache.put(key, result)
    return result
}

private fun computeSideAwareSyntaxSpans(
    lines: List<DiffLine>,
    displayTexts: List<String>,
    filePath: String,
): Array<List<SyntaxSpan>> {
    val result = Array<List<SyntaxSpan>>(lines.size) { emptyList() }
    val newIndices = ArrayList<Int>(lines.size)
    val oldIndices = ArrayList<Int>(lines.size)
    var hasRemoved = false
    for (i in lines.indices) {
        when (lines[i].kind) {
            DiffKind.Context -> {
                newIndices += i
                oldIndices += i
            }
            DiffKind.Added -> newIndices += i
            DiffKind.Removed -> {
                oldIndices += i
                hasRemoved = true
            }
        }
    }
    if (hasRemoved) {
        fillSideSyntax(oldIndices, displayTexts, filePath, result)
    }
    fillSideSyntax(newIndices, displayTexts, filePath, result)
    return result
}

private fun fillSideSyntax(
    indices: List<Int>,
    displayTexts: List<String>,
    filePath: String,
    out: Array<List<SyntaxSpan>>,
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
            // 不等长块：预分词并按相似度 >= 0.45 保持相对顺序贪心配对，避免胜出对重复分词与跑 LCS
            val remTokenized =
                Array(remCount) { k -> prepareTokenizedLine(displayTexts[remStart + k]) }
            val addTokenized =
                Array(addCount) { k -> prepareTokenizedLine(displayTexts[addStart + k]) }
            var nextAdd = 0
            for (r in 0 until remCount) {
                val rTok = remTokenized[r] ?: continue
                var bestAdd = -1
                var bestSim = MIN_PAIR_SIMILARITY_UNEQUAL
                for (a in nextAdd until addCount) {
                    val aTok = addTokenized[a] ?: continue
                    val match =
                        matchTokenizedLines(
                            rTok,
                            aTok,
                            minSimilarity = bestSim,
                            computeRanges = false,
                        )
                    if (match != null) {
                        bestSim = match.similarity
                        bestAdd = a
                    }
                }
                if (bestAdd >= 0) {
                    val bestRanges =
                        matchTokenizedLines(
                                rTok,
                                addTokenized[bestAdd]!!,
                                minSimilarity = bestSim,
                                computeRanges = true,
                            )
                            ?.ranges
                    if (bestRanges != null) {
                        out[remStart + r] = bestRanges.first
                        out[addStart + bestAdd] = bestRanges.second
                    }
                    nextAdd = bestAdd + 1
                    if (nextAdd >= addCount) break
                }
            }
        }
    }
    return out
}

private class TokenizedLine(
    val text: String,
    val tokens: List<WordToken>,
    val nonBlankCount: Int,
)

private class WordDiffMatch(
    val similarity: Float,
    val ranges: Pair<List<IntRange>, List<IntRange>>?,
)

private fun prepareTokenizedLine(line: String): TokenizedLine? {
    if (line.isEmpty() || line.length > MAX_WORD_DIFF_LINE_CHARS) return null
    val tokens = tokenizeWords(line)
    if (tokens.isEmpty() || tokens.size > MAX_WORD_DIFF_TOKENS) return null
    val nonBlank = line.count { !it.isWhitespace() }
    if (nonBlank == 0) return null
    return TokenizedLine(line, tokens, nonBlank)
}

private fun matchTokenizedLines(
    oldLine: TokenizedLine,
    newLine: TokenizedLine,
    minSimilarity: Float,
    computeRanges: Boolean = true,
): WordDiffMatch? {
    if (oldLine.text == newLine.text) {
        return if (1f >= minSimilarity) WordDiffMatch(1f, null) else null
    }
    val denom = oldLine.nonBlankCount + newLine.nonBlankCount
    if (denom == 0) return null
    // 长度上界早退剪枝：用严格 < 保持与原判定 (>= 胜出覆盖) 完全一致
    val minNonBlank = minOf(oldLine.nonBlankCount, newLine.nonBlankCount)
    if ((2f * minNonBlank) / denom.toFloat() < minSimilarity) return null
    if (!computeRanges) {
        val commonChars = computeTokenLcsCommonChars(oldLine.tokens, newLine.tokens)
        val similarity = (2f * commonChars) / denom.toFloat()
        return if (similarity < minSimilarity) null
        else WordDiffMatch(similarity = similarity, ranges = null)
    }

    val lcs = computeTokenLcs(oldLine.tokens, newLine.tokens)
    var commonChars = 0
    for (pair in lcs) {
        commonChars += oldLine.tokens[pair.first].nonBlankWeight
    }
    val similarity = (2f * commonChars) / denom.toFloat()
    if (similarity < minSimilarity) return null

    val matchedOld = BooleanArray(oldLine.tokens.size)
    val matchedNew = BooleanArray(newLine.tokens.size)
    for ((oi, ni) in lcs) {
        matchedOld[oi] = true
        matchedNew[ni] = true
    }
    val oldRanges = buildChangedRanges(oldLine.tokens, matchedOld)
    val newRanges = buildChangedRanges(newLine.tokens, matchedNew)
    val ranges = if (oldRanges.isEmpty() && newRanges.isEmpty()) null else oldRanges to newRanges
    return WordDiffMatch(similarity = similarity, ranges = ranges)
}

/** 计算单对增/删行的词级差异区间；若行过长、完全相同或相似度低于 [minSimilarity] 返回 null。 */
internal fun computeInlineWordDiff(
    oldLine: String,
    newLine: String,
    minSimilarity: Float = MIN_PAIR_SIMILARITY_EQUAL,
): Pair<List<IntRange>, List<IntRange>>? {
    if (oldLine == newLine || oldLine.isEmpty() || newLine.isEmpty()) return null
    val oldTok = prepareTokenizedLine(oldLine) ?: return null
    val newTok = prepareTokenizedLine(newLine) ?: return null
    return matchTokenizedLines(oldTok, newTok, minSimilarity, computeRanges = true)?.ranges
}

private fun tokenizeWords(line: String): List<WordToken> {
    val out = ArrayList<WordToken>()
    val n = line.length
    var i = 0
    while (i < n) {
        val c = line[i]
        val step = if (c.isHighSurrogate() && i + 1 < n && line[i + 1].isLowSurrogate()) 2 else 1
        val cp = if (step == 2) Character.codePointAt(line, i) else c.code
        when {
            Character.isLetterOrDigit(cp) || cp == '_'.code -> {
                val start = i
                i += step
                while (i < n) {
                    val nc = line[i]
                    val nStep =
                        if (nc.isHighSurrogate() && i + 1 < n && line[i + 1].isLowSurrogate()) 2
                        else 1
                    val nCp = if (nStep == 2) Character.codePointAt(line, i) else nc.code
                    if (!Character.isLetterOrDigit(nCp) && nCp != '_'.code) break
                    i += nStep
                }
                out += WordToken(start, i, line.substring(start, i), i - start)
            }
            Character.isWhitespace(cp) || Character.isSpaceChar(cp) -> {
                val start = i
                i += step
                while (i < n) {
                    val nc = line[i]
                    val nStep =
                        if (nc.isHighSurrogate() && i + 1 < n && line[i + 1].isLowSurrogate()) 2
                        else 1
                    val nCp = if (nStep == 2) Character.codePointAt(line, i) else nc.code
                    if (!Character.isWhitespace(nCp) && !Character.isSpaceChar(nCp)) break
                    i += nStep
                }
                out += WordToken(start, i, line.substring(start, i), 0)
            }
            else -> {
                val tokText = line.substring(i, i + step)
                out +=
                    WordToken(
                        i,
                        i + step,
                        tokText,
                        if (tokText.isBlank()) 0 else step,
                    )
                i += step
            }
        }
    }
    return out
}

/** 1D 双行滚动 DP 仅计算 LCS 非空白字符总长，按与 [computeTokenLcs] 回溯完全一致的 tie-breaking（>= 优先 i++）累加。 */
private fun computeTokenLcsCommonChars(
    a: List<WordToken>,
    b: List<WordToken>,
): Int {
    val m = a.size
    val n = b.size
    var prefix = 0
    var commonChars = 0
    while (prefix < m && prefix < n && a[prefix].text == b[prefix].text) {
        commonChars += a[prefix].nonBlankWeight
        prefix++
    }
    var suffix = 0
    while (
        suffix < (m - prefix) &&
            suffix < (n - prefix) &&
            a[m - 1 - suffix].text == b[n - 1 - suffix].text
    ) {
        commonChars += a[m - 1 - suffix].nonBlankWeight
        suffix++
    }
    val midM = m - prefix - suffix
    val midN = n - prefix - suffix
    if (midM > 0 && midN > 0) {
        var prevLen = IntArray(midN + 1)
        var currLen = IntArray(midN + 1)
        var prevChars = IntArray(midN + 1)
        var currChars = IntArray(midN + 1)
        for (i in midM - 1 downTo 0) {
            val aTok = a[prefix + i]
            val at = aTok.text
            val aw = aTok.nonBlankWeight
            for (j in midN - 1 downTo 0) {
                if (at == b[prefix + j].text) {
                    currLen[j] = prevLen[j + 1] + 1
                    currChars[j] = prevChars[j + 1] + aw
                } else if (prevLen[j] >= currLen[j + 1]) {
                    currLen[j] = prevLen[j]
                    currChars[j] = prevChars[j]
                } else {
                    currLen[j] = currLen[j + 1]
                    currChars[j] = currChars[j + 1]
                }
            }
            val tmpLen = prevLen
            prevLen = currLen
            currLen = tmpLen
            val tmpChars = prevChars
            prevChars = currChars
            currChars = tmpChars
        }
        commonChars += prevChars[0]
    }
    return commonChars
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
