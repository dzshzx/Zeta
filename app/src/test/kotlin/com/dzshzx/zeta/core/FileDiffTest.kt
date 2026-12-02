package com.dzshzx.zeta.core

import org.junit.Assert.assertEquals
import org.junit.Test

/** 改文件的对比照核心下发的 `diff` 画：核心算好了改法和标记，这里只数增删的行。 */
class FileDiffTest {
    private val hunk =
        DiffHunk(
            listOf(
                DiffLine(DiffKind.Context, "a", 40, 40),
                DiffLine(DiffKind.Removed, "b", oldLine = 41),
                DiffLine(DiffKind.Added, "c", newLine = 41),
            ),
        )

    @Test
    fun countsAddedAndRemovedLines() {
        val diff = FileDiff(created = false, hunks = listOf(hunk, hunk), path = "/w/a.txt")
        assertEquals(2, diff.added)
        assertEquals(2, diff.removed)
        assertEquals(6, diff.lineCount)
    }

    @Test
    fun emptyPatchCountsNothing() {
        val diff = FileDiff(created = true, hunks = emptyList(), path = "/w/new")
        assertEquals(0, diff.added)
        assertEquals(0, diff.removed)
        assertEquals(0, diff.lineCount)
    }
}
