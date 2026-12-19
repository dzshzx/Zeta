package com.dzshzx.zeta.ui.chat

import com.dzshzx.zeta.core.DiffHunk
import com.dzshzx.zeta.i18n.Strings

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

/** 分隔条显示文案：已知未改动行数时显示本地化「未改动 N 行」，否则回退 `"⋯"`。 */
internal fun hunkGapText(gap: Int): String = if (gap > 0) Strings.chatUnchangedLines(gap) else "⋯"
