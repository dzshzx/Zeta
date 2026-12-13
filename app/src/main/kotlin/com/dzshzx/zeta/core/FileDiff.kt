package com.dzshzx.zeta.core

import androidx.compose.runtime.Immutable

enum class DiffKind {
    Context,
    Added,
    Removed,
}

/** 对比里的一行。[oldLine]、[newLine] 是它在原文件、新文件里的行号（从 1 起），不知道或不适用时为 null。 */
@Immutable
data class DiffLine(
    val kind: DiffKind,
    val text: String,
    val oldLine: Int? = null,
    val newLine: Int? = null,
)

/** 一段连续的改动连同前后几行上下文；两段之间的行没变，界面上用分隔条表示。 */
@Immutable data class DiffHunk(val lines: List<DiffLine>)

/**
 * 改文件的工具这一步改了什么：核心下发的 `diff`（见 docs/core.md「工具调用的样子」），核心按工具名和参数算好，这里照着画、不认工具名。 [created]
 * 是画成新文件，[overwrite] 是整份重写了已有的文件，都不是时是改了其中几处；[numbered] 是行号是文件里的真实行号，为假时不显示行号；[truncated]
 * 是参数被截断过、对比只到截断处；[replaceAll] 是所有相同的片段都换了。
 */
@Immutable
data class FileDiff(
    val created: Boolean,
    val hunks: List<DiffHunk>,
    val path: String = "",
    val overwrite: Boolean = false,
    val numbered: Boolean = false,
    val truncated: Boolean = false,
    val replaceAll: Boolean = false,
    val deferred: Boolean = false,
    val addedCount: Int? = null,
    val removedCount: Int? = null,
    val totalLineCount: Int? = null,
) {
    /** 增删的行数和对比的总行数，摘要延迟模式使用核心预填统计，其余画的时候才数。 */
    val added: Int by lazy {
        if (deferred || (hunks.isEmpty() && addedCount != null)) addedCount ?: 0
        else count(DiffKind.Added)
    }
    val removed: Int by lazy {
        if (deferred || (hunks.isEmpty() && removedCount != null)) removedCount ?: 0
        else count(DiffKind.Removed)
    }
    val lineCount: Int by lazy {
        if (deferred || (hunks.isEmpty() && totalLineCount != null)) totalLineCount ?: 0
        else hunks.sumOf { it.lines.size }
    }

    private fun count(kind: DiffKind): Int = hunks.sumOf { hunk ->
        hunk.lines.count { it.kind == kind }
    }
}
