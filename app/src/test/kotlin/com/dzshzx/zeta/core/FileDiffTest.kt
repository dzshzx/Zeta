package com.dzshzx.zeta.core

import org.junit.Assert.assertEquals
import org.junit.Test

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
    fun emptyDiffCountsNothing() {
        val diff = FileDiff(created = true, hunks = emptyList(), path = "/w/new")
        assertEquals(0, diff.added)
        assertEquals(0, diff.removed)
        assertEquals(0, diff.lineCount)
    }
}
