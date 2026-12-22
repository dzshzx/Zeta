package com.dzshzx.zeta.ui.chat

import androidx.compose.runtime.Immutable
import com.dzshzx.zeta.core.DiffHunk
import com.dzshzx.zeta.core.DiffKind
import com.dzshzx.zeta.core.DiffLine
import com.dzshzx.zeta.i18n.Strings

internal const val HUNK_GAP_EXPAND_STEP = 15
internal const val HUNK_GAP_FLUSH_THRESHOLD = 25

/** 两个相邻 hunk 之间可展开的上下文范围（1-based 闭区间，优先使用新文件行号）。 */
@Immutable
internal data class HunkGapRange(
    val gapId: String,
    val startLine: Int,
    val endLine: Int,
    val count: Int,
    val oldLineOffset: Int = 0,
)

/**
 * 计算两个相邻 hunk 之间被省略的未改动行数（对齐 `hub/chat/items.HunkGapLines`）： 仅在 [numbered]
 * 为真时计算；优先用新文件行号（`newLine`），若任一段为纯删除 hunk（无正数 `newLine`）则回退旧文件行号（`oldLine`）。
 */
internal fun hunkGapLines(prev: DiffHunk, next: DiffHunk, numbered: Boolean): Int {
    if (!numbered || prev.lines.isEmpty() || next.lines.isEmpty()) return 0
    val prevNew = prev.lines.lastOrNull { (it.newLine ?: 0) > 0 }?.newLine ?: 0
    val nextNew = next.lines.firstOrNull { (it.newLine ?: 0) > 0 }?.newLine ?: 0
    if (prevNew > 0 && nextNew > 0) {
        return (nextNew - prevNew - 1).coerceAtLeast(0)
    }
    val prevOld = prev.lines.lastOrNull { (it.oldLine ?: 0) > 0 }?.oldLine ?: 0
    val nextOld = next.lines.firstOrNull { (it.oldLine ?: 0) > 0 }?.oldLine ?: 0
    if (prevOld > 0 && nextOld > 0) {
        return (nextOld - prevOld - 1).coerceAtLeast(0)
    }
    return 0
}

/** 计算可展开间隙的精确 1-based 行号区间（用于从远端源文件读取上下文行）；不可定位时返回 null。 */
internal fun hunkGapRange(
    prev: DiffHunk,
    next: DiffHunk,
    numbered: Boolean,
    gapId: String,
): HunkGapRange? {
    if (!numbered || prev.lines.isEmpty() || next.lines.isEmpty()) return null
    val prevNewLine = prev.lines.lastOrNull { (it.newLine ?: 0) > 0 }
    val nextNewLine = next.lines.firstOrNull { (it.newLine ?: 0) > 0 }
    val prevNew = prevNewLine?.newLine ?: 0
    val nextNew = nextNewLine?.newLine ?: 0
    if (prevNew > 0 && nextNew > prevNew + 1) {
        val count = nextNew - prevNew - 1
        val prevOld = prevNewLine?.oldLine ?: prevNew
        return HunkGapRange(
            gapId = gapId,
            startLine = prevNew + 1,
            endLine = nextNew - 1,
            count = count,
            oldLineOffset = prevOld - prevNew,
        )
    }
    val prevOld = prev.lines.lastOrNull { (it.oldLine ?: 0) > 0 }?.oldLine ?: 0
    val nextOld = next.lines.firstOrNull { (it.oldLine ?: 0) > 0 }?.oldLine ?: 0
    if (prevOld > 0 && nextOld > prevOld + 1) {
        val count = nextOld - prevOld - 1
        return HunkGapRange(
            gapId = gapId,
            startLine = prevOld + 1,
            endLine = nextOld - 1,
            count = count,
            oldLineOffset = 0,
        )
    }
    return null
}

/**
 * 从源文件行列表中按 [step] 行（剩余 ≤ [flushThreshold] 时一次全展开）切出本次展开的上下文 [DiffLine] 列表， 同时返回剩余未展开的
 * [HunkGapRange]（已全部展开时返回 null）。
 */
internal fun expandGapFromSource(
    range: HunkGapRange,
    sourceLines: List<String>,
    step: Int = HUNK_GAP_EXPAND_STEP,
    flushThreshold: Int = HUNK_GAP_FLUSH_THRESHOLD,
): Pair<List<DiffLine>, HunkGapRange?> {
    if (range.count <= 0 || sourceLines.isEmpty()) return emptyList<DiffLine>() to null
    val take = if (range.count <= flushThreshold) range.count else step.coerceAtLeast(1)
    val endInclusive = (range.startLine + take - 1).coerceAtMost(range.endLine)
    val expanded = ArrayList<DiffLine>(endInclusive - range.startLine + 1)
    for (lineNo in range.startLine..endInclusive) {
        val text = sourceLines.getOrNull(lineNo - 1) ?: break
        val oldNo = (lineNo + range.oldLineOffset).takeIf { it > 0 }
        expanded += DiffLine(DiffKind.Context, text, oldLine = oldNo, newLine = lineNo)
    }
    val consumed = expanded.size
    if (consumed == 0) return emptyList<DiffLine>() to null
    val nextStart = range.startLine + consumed
    val remaining =
        if (nextStart <= range.endLine) {
            range.copy(startLine = nextStart, count = range.endLine - nextStart + 1)
        } else {
            null
        }
    return expanded to remaining
}

/** 分隔条显示文案：已知未改动行数时显示本地化「未改动 N 行」，否则回退 `"⋯"`。 */
internal fun hunkGapText(gap: Int): String = if (gap > 0) Strings.chatUnchangedLines(gap) else "⋯"
