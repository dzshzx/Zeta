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
 * 改文件的工具这一步改了什么：核心下发的 `patch`（见 docs/core.md「工具调用的样子」），核心按工具名和参数算好，这里照着画、不认工具名。 [created]
 * 是画成新文件，[overwrite] 是整份重写了已有的文件，都不是时是改了其中几处；[numbered] 是行号是文件里的真实行号； [truncated]
 * 是参数被截断过、对比只到截断处；[replaceAll] 是所有相同的片段都换了。
 */
@Immutable
data class EditPatch(
    val created: Boolean,
    val hunks: List<DiffHunk>,
    val path: String = "",
    val overwrite: Boolean = false,
    val numbered: Boolean = false,
    val truncated: Boolean = false,
    val replaceAll: Boolean = false,
)

/** 一次改文件的工具调用改了什么，界面据此画红绿对比。 */
@Immutable
data class FileChange(
    val path: String,
    val kind: Kind,
    val hunks: List<DiffHunk>,
    /** 行号是文件里的真实行号；只按新旧字符串对比时不知道在文件第几行，不显示行号。 */
    val numbered: Boolean,
    /** 参数里过长的内容被截断过，对比只到截断处。 */
    val truncated: Boolean = false,
    /** 文件里所有相同的片段都换了。 */
    val replaceAll: Boolean = false,
) {
    enum class Kind {
        Create,
        Overwrite,
        Edit,
    }

    val added: Int = hunks.sumOf { hunk -> hunk.lines.count { it.kind == DiffKind.Added } }
    val removed: Int = hunks.sumOf { hunk -> hunk.lines.count { it.kind == DiffKind.Removed } }
    val lineCount: Int = hunks.sumOf { it.lines.size }
}

/** 核心下发的改动 [patch] 画成什么；这一步不是改文件的（没有 patch）时为 null。 */
fun fileChangeOf(patch: EditPatch?): FileChange? {
    patch ?: return null
    val kind =
        when {
            patch.created -> FileChange.Kind.Create
            patch.overwrite -> FileChange.Kind.Overwrite
            else -> FileChange.Kind.Edit
        }
    return FileChange(
        patch.path,
        kind,
        patch.hunks,
        numbered = patch.numbered,
        truncated = patch.truncated,
        replaceAll = patch.replaceAll,
    )
}
