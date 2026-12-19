package com.dzshzx.zeta.ui.chat

import com.dzshzx.zeta.core.DiffHunk
import com.dzshzx.zeta.core.DiffKind
import com.dzshzx.zeta.core.DiffLine
import com.dzshzx.zeta.core.FileDiff
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.i18n.UiLanguage
import org.junit.Assert.assertEquals
import org.junit.Test

/** 对齐 `hub/chat/items/hunkgap_test.go` 的行距计算与 `DiffPreviewPage` 纯删除 hunk 单测。 */
class HunkGapTest {
    @Test
    fun hunkGapLinesMatchesGoSemantics() {
        val prevNormal =
            DiffHunk(
                listOf(
                    DiffLine(DiffKind.Context, "a", oldLine = 10, newLine = 10),
                    DiffLine(DiffKind.Added, "b", oldLine = null, newLine = 11),
                ),
            )
        val nextNormal =
            DiffHunk(listOf(DiffLine(DiffKind.Context, "c", oldLine = 20, newLine = 21)))
        assertEquals(0, hunkGapLines(prevNormal, nextNormal, numbered = false))
        assertEquals(9, hunkGapLines(prevNormal, nextNormal, numbered = true))

        // 纯删除 hunk 作为前段：无 newLine>0，回退 oldLine 计算
        val prevPureDel =
            DiffHunk(
                listOf(
                    DiffLine(DiffKind.Removed, "del1", oldLine = 11, newLine = null),
                    DiffLine(DiffKind.Removed, "del2", oldLine = 12, newLine = null),
                ),
            )
        val nextAfterDel =
            DiffHunk(listOf(DiffLine(DiffKind.Context, "ctx", oldLine = 20, newLine = 18)))
        assertEquals(7, hunkGapLines(prevPureDel, nextAfterDel, numbered = true))
        assertEquals(0, hunkGapLines(prevPureDel, nextAfterDel, numbered = false))

        // 纯删除 hunk 作为后段：无 newLine>0，回退 oldLine 计算
        val prevBeforeDel =
            DiffHunk(
                listOf(
                    DiffLine(DiffKind.Context, "ctx", oldLine = 10, newLine = 10),
                    DiffLine(DiffKind.Added, "add", oldLine = null, newLine = 11),
                ),
            )
        val nextPureDel =
            DiffHunk(listOf(DiffLine(DiffKind.Removed, "del", oldLine = 20, newLine = null)))
        assertEquals(9, hunkGapLines(prevBeforeDel, nextPureDel, numbered = true))

        // 相邻 hunk 无间隔
        val adjNext =
            DiffHunk(listOf(DiffLine(DiffKind.Context, "adj", oldLine = 11, newLine = 12)))
        assertEquals(0, hunkGapLines(prevNormal, adjNext, numbered = true))
    }

    @Test
    fun hunkGapLinesHandlesConsecutivePureDeleteZeroAndEmptyEdgeCases() {
        val del1 = DiffHunk(listOf(DiffLine(DiffKind.Removed, "d1", oldLine = 5, newLine = 0)))
        val del2 = DiffHunk(listOf(DiffLine(DiffKind.Removed, "d2", oldLine = 12, newLine = 0)))
        assertEquals(6, hunkGapLines(del1, del2, numbered = true))

        // 纯新增后接纯删除：既无共享 newLine 又无共享 oldLine，安全回退 0
        val pureAdd = DiffHunk(listOf(DiffLine(DiffKind.Added, "a1", oldLine = null, newLine = 3)))
        assertEquals(0, hunkGapLines(pureAdd, del2, numbered = true))

        // 空 hunk 或行号倒挂不返回负数
        val empty = DiffHunk(emptyList())
        assertEquals(0, hunkGapLines(empty, del2, numbered = true))
        assertEquals(0, hunkGapLines(del1, empty, numbered = true))
        assertEquals(0, hunkGapLines(del2, del1, numbered = true))
    }

    @Test
    fun hunkGapTextFormatsPositiveGapAndEllipsisFallback() {
        assertEquals("⋯", hunkGapText(0))
        assertEquals("⋯", hunkGapText(-3))
        UiLanguage.within("zh-Hans") {
            assertEquals(Strings.chatUnchangedLines(7), hunkGapText(7))
        }
        UiLanguage.within("en") {
            assertEquals(Strings.chatUnchangedLines(1), hunkGapText(1))
        }
    }

    @Test
    fun diffPageRowsHandlesPureDeleteHunksWithoutStaleLineCarryover() {
        val diff =
            FileDiff(
                created = false,
                numbered = true,
                hunks =
                    listOf(
                        DiffHunk(
                            listOf(DiffLine(DiffKind.Context, "top", oldLine = 5, newLine = 5)),
                        ),
                        DiffHunk(
                            listOf(
                                DiffLine(DiffKind.Removed, "del1", oldLine = 11, newLine = null),
                                DiffLine(DiffKind.Removed, "del2", oldLine = 12, newLine = null),
                            ),
                        ),
                        DiffHunk(
                            listOf(DiffLine(DiffKind.Context, "bot", oldLine = 20, newLine = 18)),
                        ),
                    ),
            )
        val page = diffPageRows(diff)
        assertEquals(listOf(0, 2, 5), page.starts)
        // hunk0(old=5) -> hunk1(old=11): 5 行未改动；hunk1(old=12) -> hunk2(old=20): 7 行未改动
        assertEquals(DiffPageRow.Gap(5), page.rows[1])
        assertEquals(DiffPageRow.Gap(7), page.rows[4])
        assertEquals(6, page.rows.size)

        val unnumbered = diffPageRows(diff.copy(numbered = false))
        assertEquals(DiffPageRow.Gap(0), unnumbered.rows[1])
        assertEquals(DiffPageRow.Gap(0), unnumbered.rows[4])
    }

    @Test
    fun numberWidthHandlesPureDeleteAndEmptyHunks() {
        val pureDel =
            FileDiff(
                created = false,
                numbered = true,
                hunks =
                    listOf(
                        DiffHunk(emptyList()),
                        DiffHunk(
                            listOf(
                                DiffLine(DiffKind.Removed, "gone", oldLine = 125, newLine = null),
                            ),
                        ),
                    ),
            )
        assertEquals(3, numberWidth(pureDel))
        assertEquals(0, numberWidth(pureDel.copy(numbered = false)))
    }
}
