package com.dzshzx.zeta.ui.components

import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.ParagraphStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.style.TextIndent
import androidx.compose.ui.unit.TextUnit
import androidx.compose.ui.unit.sp

internal const val DEFAULT_WRAP_INDENT_MAX_COLS = 12
private const val WRAP_INDENT_MAX_WIDTH_RATIO = 0.35f
private const val WRAP_TAB_WIDTH = 4

/**
 * 计算一行代码在自动换行时的视觉续行缩进（以等宽字符列数计）：
 * 1. 统计行首空白列数（空格=1，制表符按 4 列展开）；
 * 2. 限制在 `[0, min(maxCols, floor(availableCols * 0.35))]`，防止深嵌套代码在窄屏被挤成单字竖条；
 * 3. 调用方配合 `ParagraphStyle(textIndent = TextIndent(firstLine = 0.sp, restLine = ...))` 使用，
 *    不向原文插入任何假空格，保证 `SelectableText` 复制、查找偏移与语法/词级 Diff 高亮 Span 跨折行完全不断裂。
 */
internal fun computeHangingIndentCols(
    lineText: String,
    availableCols: Int,
    maxCols: Int = DEFAULT_WRAP_INDENT_MAX_COLS,
): Int {
    if (lineText.isEmpty() || availableCols <= 0 || maxCols <= 0) return 0
    var cols = 0
    for (ch in lineText) {
        when (ch) {
            ' ' -> cols += 1
            '\t' -> cols += WRAP_TAB_WIDTH - (cols % WRAP_TAB_WIDTH)
            else -> break
        }
    }
    if (cols <= 0) return 0
    val cap = minOf(maxCols, (availableCols * WRAP_INDENT_MAX_WIDTH_RATIO).toInt().coerceAtLeast(0))
    return cols.coerceAtMost(cap)
}

/** 为单行已着色代码/Diff 文本附加首行 0、续行对齐代码起点的 `ParagraphStyle(TextIndent)`； 不修改任何字符或已有 `SpanStyle`。 */
internal fun applyHangingIndent(
    line: AnnotatedString,
    charWidthSp: TextUnit,
    availableCols: Int,
    maxCols: Int = DEFAULT_WRAP_INDENT_MAX_COLS,
): AnnotatedString {
    if (line.isEmpty() || charWidthSp.value <= 0f) return line
    val cols = computeHangingIndentCols(line.text, availableCols, maxCols)
    if (cols <= 0) return line
    val restIndent = (charWidthSp.value * cols).sp
    return buildAnnotatedString {
        append(line)
        addStyle(
            ParagraphStyle(textIndent = TextIndent(firstLine = 0.sp, restLine = restIndent)),
            0,
            line.length,
        )
    }
}

/**
 * 为多行已着色代码块逐逻辑行附加对应的 `ParagraphStyle(TextIndent)`，用于自动折行代码块整体渲染：
 * - 零假空格注入，复制与页内查找字符偏移 100% 保持原样；
 * - 所有语法高亮 `SpanStyle` 跨折行续行完全连续不断裂；
 * - 无需拆成数百个 Composable，超大代码块同样流畅。
 */
internal fun applyMultilineHangingIndent(
    code: AnnotatedString,
    charWidthSp: TextUnit,
    availableCols: Int,
    maxCols: Int = DEFAULT_WRAP_INDENT_MAX_COLS,
): AnnotatedString {
    if (code.isEmpty() || charWidthSp.value <= 0f || availableCols <= 0) return code
    val raw = code.text
    var hasAnyIndent = false
    var pos = 0
    while (pos < raw.length) {
        val nl = raw.indexOf('\n', pos).let { if (it < 0) raw.length else it }
        if (nl > pos && (raw[pos] == ' ' || raw[pos] == '\t')) {
            if (computeHangingIndentCols(raw.substring(pos, nl), availableCols, maxCols) > 0) {
                hasAnyIndent = true
                break
            }
        }
        pos = nl + 1
    }
    if (!hasAnyIndent) return code
    return buildAnnotatedString {
        append(code)
        var lineStart = 0
        while (lineStart < raw.length) {
            val nl = raw.indexOf('\n', lineStart).let { if (it < 0) raw.length else it }
            if (nl > lineStart && (raw[lineStart] == ' ' || raw[lineStart] == '\t')) {
                val cols =
                    computeHangingIndentCols(
                        raw.substring(lineStart, nl),
                        availableCols,
                        maxCols,
                    )
                if (cols > 0) {
                    val end = if (nl < raw.length) nl + 1 else nl
                    addStyle(
                        ParagraphStyle(
                            textIndent =
                                TextIndent(
                                    firstLine = 0.sp,
                                    restLine = (charWidthSp.value * cols).sp,
                                ),
                        ),
                        lineStart,
                        end,
                    )
                }
            }
            if (nl >= raw.length) break
            lineStart = nl + 1
        }
    }
}

/** 返回多行文本中每个逻辑行的起始字符偏移（用于自动折行代码块将左侧固定行号精准对齐各逻辑行的首行视觉位置）。 */
internal fun logicalLineStartOffsets(text: String): IntArray {
    if (text.isEmpty()) return IntArray(0)
    var count = 1
    for (i in text.indices) {
        if (text[i] == '\n') count++
    }
    val out = IntArray(count)
    var idx = 0
    out[idx++] = 0
    for (i in text.indices) {
        if (text[i] == '\n') out[idx++] = i + 1
    }
    return out
}
