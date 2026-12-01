package com.dzshzx.zeta.core

import org.junit.Assert.assertEquals
import org.junit.Test

/** 改文件的对比照核心下发的 `patch` 画：核心算好了改法和标记，这里只数增删的行。 */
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
        val patch = EditPatch(created = false, hunks = listOf(hunk, hunk), path = "/w/a.txt")
        assertEquals(2, patch.added)
        assertEquals(2, patch.removed)
        assertEquals(6, patch.lineCount)
    }

    @Test
    fun emptyPatchCountsNothing() {
        val patch = EditPatch(created = true, hunks = emptyList(), path = "/w/new")
        assertEquals(0, patch.added)
        assertEquals(0, patch.removed)
        assertEquals(0, patch.lineCount)
    }
}
