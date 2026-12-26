package com.dzshzx.zeta.ui.chat

import android.content.ClipboardManager
import android.content.Context
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.longClick
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performTouchInput
import com.dzshzx.zeta.core.DiffHunk
import com.dzshzx.zeta.core.DiffKind
import com.dzshzx.zeta.core.DiffLine
import com.dzshzx.zeta.core.FileDiff
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.app.ZetaTheme
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import org.robolectric.annotation.GraphicsMode
import top.yukonga.miuix.kmp.basic.Scaffold

@GraphicsMode(GraphicsMode.Mode.NATIVE)
class FileChangeCardTest : ComposeUiTest() {
    @Test
    fun headerShowsSingleIconOnlyCopyPathButton() {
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

        // 顶栏仅保留纯图标复制路径按钮，不显示文字标签，不保留复制 Diff 按钮
        compose.onNodeWithText(Strings.chatCopyFilePath()).assertDoesNotExist()
        val pathButton = compose.onNodeWithContentDescription(Strings.chatCopyFilePath())
        pathButton.assertIsDisplayed()

        // 点击复制路径：剪贴板写入路径，按钮切换为已复制态
        pathButton.performClick()
        assertEquals(diff.path, clipboard.primaryClip?.getItemAt(0)?.text?.toString())
        compose.onNodeWithContentDescription(Strings.commonCopied()).assertIsDisplayed()
    }

    @Test
    fun emptyDiffKeepsCopyPathButton() {
        val emptyDiff = FileDiff(created = false, path = "src/Empty.kt", hunks = emptyList())
        compose.setContent { ZetaTheme(darkTheme = false) { FileChangeCard(diff = emptyDiff) } }
        compose.onNodeWithContentDescription(Strings.chatCopyFilePath()).assertIsDisplayed()
    }

    @Test
    fun blankPathDiffHidesCopyPathButton() {
        val namelessDiff =
            FileDiff(
                created = false,
                path = "",
                hunks =
                    listOf(DiffHunk(listOf(DiffLine(DiffKind.Added, "val x = 1", newLine = 1)))),
            )
        compose.setContent { ZetaTheme(darkTheme = false) { FileChangeCard(diff = namelessDiff) } }
        compose.onNodeWithContentDescription(Strings.chatCopyFilePath()).assertDoesNotExist()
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

    @Test
    fun copyPathMenuOffersCopyFileNameAfterCopyPath() {
        val clipboard = app.getSystemService(Context.CLIPBOARD_SERVICE) as ClipboardManager
        val nestedDiff =
            FileDiff(created = false, path = "app/src/main/Demo.kt", hunks = emptyList())
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme(darkTheme = false) { Scaffold { FileChangeCard(diff = nestedDiff) } }
        }
        advanceUi(300)

        compose.onNodeWithText("app/src/main/Demo.kt").performTouchInput { longClick() }
        advanceUi(600)
        val pathNode = compose.onNodeWithText(Strings.chatCopyFilePath()).assertIsDisplayed()
        val nameNode = compose.onNodeWithText(Strings.chatCopyFileName()).assertIsDisplayed()
        assertTrue(
            pathNode.fetchSemanticsNode().boundsInRoot.top <
                nameNode.fetchSemanticsNode().boundsInRoot.top,
        )
        nameNode.performClick()
        advanceUi(500)
        assertEquals("Demo.kt", clipboard.primaryClip?.getItemAt(0)?.text?.toString())
    }

    @Test
    fun copyPathMenuHidesCopyFileNameForBareFileName() {
        val bareDiff = FileDiff(created = false, path = "README.md", hunks = emptyList())
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme(darkTheme = false) { Scaffold { FileChangeCard(diff = bareDiff) } }
        }
        advanceUi(300)

        compose.onNodeWithText("README.md").performTouchInput { longClick() }
        advanceUi(600)
        compose.onNodeWithText(Strings.chatCopyFilePath()).assertIsDisplayed()
        compose.onNodeWithText(Strings.chatCopyFileName()).assertDoesNotExist()
    }

    @Test
    fun diffPreviewMenuCopiesFileNameAfterCopyPath() {
        val clipboard = app.getSystemService(Context.CLIPBOARD_SERVICE) as ClipboardManager
        val diff = FileDiff(created = false, path = "src/PureDelete.kt", hunks = emptyList())
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme(darkTheme = false) { DiffPreviewPage(diff = diff, onBack = {}) }
        }
        advanceUi(300)

        compose.onNodeWithContentDescription(Strings.componentsMore()).performClick()
        advanceUi(500)
        val pathNode = compose.onNodeWithText(Strings.chatCopyFilePath()).assertIsDisplayed()
        val nameNode = compose.onNodeWithText(Strings.chatCopyFileName()).assertIsDisplayed()
        assertTrue(
            pathNode.fetchSemanticsNode().boundsInRoot.top <
                nameNode.fetchSemanticsNode().boundsInRoot.top,
        )
        nameNode.performClick()
        advanceUi(500)
        assertEquals("PureDelete.kt", clipboard.primaryClip?.getItemAt(0)?.text?.toString())
    }
}
