package com.dzshzx.zeta.ui.chat

import android.content.ClipboardManager
import android.content.Context
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.getUnclippedBoundsInRoot
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import com.dzshzx.zeta.core.DiffHunk
import com.dzshzx.zeta.core.DiffKind
import com.dzshzx.zeta.core.DiffLine
import com.dzshzx.zeta.core.FileDiff
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.app.ZetaTheme
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import org.robolectric.annotation.GraphicsMode

@GraphicsMode(GraphicsMode.Mode.NATIVE)
class FileChangeCardTest : ComposeUiTest() {
    @Test
    fun headerShowsTwoDistinctIconOnlyButtonsSideBySide() {
        val diff =
            FileDiff(
                created = false,
                path = "app/src/main/Demo.kt",
                numbered = true,
                hunks =
                    listOf(
                        DiffHunk(
                            listOf(
                                DiffLine(
                                    DiffKind.Removed,
                                    "oldLine()",
                                    oldLine = 1,
                                    newLine = null,
                                ),
                                DiffLine(DiffKind.Added, "newLine()", oldLine = null, newLine = 1),
                            ),
                        ),
                    ),
            )
        val clipboard = app.getSystemService(Context.CLIPBOARD_SERVICE) as ClipboardManager

        compose.setContent { ZetaTheme(darkTheme = false) { FileChangeCard(diff = diff) } }

        // 两个按钮均为纯图标且使用不同图标，不出现文字标签，且提供准确无障碍描述
        assertNotEquals(copyPathButtonIcon, copyDiffContentButtonIcon)
        compose.onNodeWithText(Strings.chatCopyFilePath()).assertDoesNotExist()
        compose.onNodeWithText(Strings.chatCopyDiffContent()).assertDoesNotExist()

        val pathButton = compose.onNodeWithContentDescription(Strings.chatCopyFilePath())
        val contentButton = compose.onNodeWithContentDescription(Strings.chatCopyDiffContent())
        pathButton.assertIsDisplayed()
        contentButton.assertIsDisplayed()

        // 路径图标在左、复制内容图标在右并列排布
        val pathBounds = pathButton.getUnclippedBoundsInRoot()
        val contentBounds = contentButton.getUnclippedBoundsInRoot()
        assertTrue(
            "复制路径图标应在复制内容图标左侧：path=$pathBounds content=$contentBounds",
            pathBounds.right <= contentBounds.left,
        )

        // 先点复制路径：剪贴板写入路径，仅路径按钮切换为已复制态，复制内容按钮保持原描述
        pathButton.performClick()
        assertEquals(diff.path, clipboard.primaryClip?.getItemAt(0)?.text?.toString())
        compose.onNodeWithContentDescription(Strings.commonCopied()).assertIsDisplayed()
        compose.onNodeWithContentDescription(Strings.chatCopyDiffContent()).assertIsDisplayed()

        // 再点复制内容：剪贴板写入纯改动文本
        compose.onNodeWithContentDescription(Strings.chatCopyDiffContent()).performClick()
        assertEquals(diffCopyText(diff), clipboard.primaryClip?.getItemAt(0)?.text?.toString())
    }

    @Test
    fun deferredOrEmptyDiffKeepsCopyPathOnlyAndBlankPathKeepsCopyContentOnly() {
        val emptyDiff = FileDiff(created = false, path = "src/Empty.kt", hunks = emptyList())
        compose.setContent { ZetaTheme(darkTheme = false) { FileChangeCard(diff = emptyDiff) } }
        compose.onNodeWithContentDescription(Strings.chatCopyFilePath()).assertIsDisplayed()
        compose.onNodeWithContentDescription(Strings.chatCopyDiffContent()).assertDoesNotExist()
    }

    @Test
    fun blankPathDiffShowsCopyContentButtonOnly() {
        val namelessDiff =
            FileDiff(
                created = false,
                path = "",
                hunks =
                    listOf(DiffHunk(listOf(DiffLine(DiffKind.Added, "val x = 1", newLine = 1)))),
            )
        compose.setContent { ZetaTheme(darkTheme = false) { FileChangeCard(diff = namelessDiff) } }
        compose.onNodeWithContentDescription(Strings.chatCopyFilePath()).assertDoesNotExist()
        compose.onNodeWithContentDescription(Strings.chatCopyDiffContent()).assertIsDisplayed()
    }

    @Test
    fun inlineHunkGapShowsOmittedUnchangedLinesAndPureDeleteFallback() {
        val diff =
            FileDiff(
                created = false,
                path = "src/Gap.kt",
                numbered = true,
                hunks =
                    listOf(
                        DiffHunk(
                            listOf(
                                DiffLine(DiffKind.Removed, "del1", oldLine = 11, newLine = null),
                                DiffLine(DiffKind.Removed, "del2", oldLine = 12, newLine = null),
                            ),
                        ),
                        DiffHunk(
                            listOf(
                                DiffLine(DiffKind.Context, "mid", oldLine = 20, newLine = 18),
                                DiffLine(DiffKind.Added, "add", oldLine = null, newLine = 19),
                            ),
                        ),
                        DiffHunk(
                            listOf(
                                DiffLine(DiffKind.Context, "end", oldLine = 30, newLine = 29),
                            ),
                        ),
                    ),
            )

        compose.setContent { ZetaTheme(darkTheme = false) { FileChangeCard(diff = diff) } }

        // 纯删除 hunk(old=12) -> hunk2(old=20): 未改动 7 行；hunk2(new=19) -> hunk3(new=29): 未改动 9 行
        compose.onNodeWithText(Strings.chatUnchangedLines(7)).assertIsDisplayed()
        compose.onNodeWithText(Strings.chatUnchangedLines(9)).assertIsDisplayed()
    }

    @Test
    fun inlineHunkGapFallsBackToEllipsisWhenUnnumbered() {
        val diff =
            FileDiff(
                created = false,
                path = "src/Unnumbered.kt",
                numbered = false,
                hunks =
                    listOf(
                        DiffHunk(listOf(DiffLine(DiffKind.Context, "a", oldLine = 1, newLine = 1))),
                        DiffHunk(
                            listOf(DiffLine(DiffKind.Context, "b", oldLine = 15, newLine = 15)),
                        ),
                    ),
            )

        compose.setContent { ZetaTheme(darkTheme = false) { FileChangeCard(diff = diff) } }

        compose.onNodeWithText("⋯").assertIsDisplayed()
        compose.onNodeWithText(Strings.chatUnchangedLines(13)).assertDoesNotExist()
    }

    @Test
    fun diffPreviewPageRendersPureDeleteHunkGapsAndOldLineNumbers() {
        val diff =
            FileDiff(
                created = false,
                path = "src/PureDelete.kt",
                numbered = true,
                hunks =
                    listOf(
                        DiffHunk(
                            listOf(DiffLine(DiffKind.Context, "head", oldLine = 5, newLine = 5)),
                        ),
                        DiffHunk(
                            listOf(
                                DiffLine(
                                    DiffKind.Removed,
                                    "removed_a",
                                    oldLine = 11,
                                    newLine = null,
                                ),
                                DiffLine(
                                    DiffKind.Removed,
                                    "removed_b",
                                    oldLine = 12,
                                    newLine = null,
                                ),
                            ),
                        ),
                        DiffHunk(
                            listOf(DiffLine(DiffKind.Context, "tail", oldLine = 20, newLine = 18)),
                        ),
                    ),
            )

        compose.setContent {
            ZetaTheme(darkTheme = false) { DiffPreviewPage(diff = diff, onBack = {}) }
        }

        compose.onNodeWithText(Strings.chatUnchangedLines(5)).assertIsDisplayed()
        compose.onNodeWithText(Strings.chatUnchangedLines(7)).assertIsDisplayed()
        compose.onNodeWithText("11 -", useUnmergedTree = true).assertIsDisplayed()
        compose.onNodeWithText("12 -", useUnmergedTree = true).assertIsDisplayed()
        assertEquals(0, compose.onAllNodesWithText("⋯").fetchSemanticsNodes().size)
    }
}
