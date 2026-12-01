package com.dzshzx.zeta.core

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/** 改文件的对比照核心下发的 `patch` 画：核心算好了改法和标记，这里只换成界面用的 [FileChange]。 */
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
    fun drawsWhatTheCoreSent() {
        val change =
            fileChangeOf(
                EditPatch(
                    created = false,
                    hunks = listOf(hunk),
                    path = "/w/a.txt",
                    numbered = true,
                    truncated = true,
                    replaceAll = true,
                ),
            )!!
        assertEquals("/w/a.txt", change.path)
        assertEquals(FileChange.Kind.Edit, change.kind)
        assertTrue(change.numbered && change.truncated && change.replaceAll)
        assertEquals(1, change.added)
        assertEquals(1, change.removed)
        assertEquals(3, change.lineCount)
    }

    @Test
    fun createdAndOverwriteChooseTheKind() {
        val created =
            fileChangeOf(EditPatch(created = true, hunks = emptyList(), path = "/w/new"))!!
        assertEquals(FileChange.Kind.Create, created.kind)
        assertFalse(created.numbered)
        val overwrite =
            fileChangeOf(EditPatch(created = false, hunks = listOf(hunk), overwrite = true))!!
        assertEquals(FileChange.Kind.Overwrite, overwrite.kind)
    }

    @Test
    fun noPatchIsNoChange() {
        assertNull(fileChangeOf(null))
    }
}
