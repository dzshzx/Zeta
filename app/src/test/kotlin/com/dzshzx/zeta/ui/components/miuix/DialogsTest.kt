package com.dzshzx.zeta.ui.components.miuix

import android.view.WindowInsetsController
import androidx.compose.foundation.gestures.BringIntoViewSpec
import androidx.compose.foundation.gestures.LocalBringIntoViewSpec
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.IntrinsicSize
import androidx.compose.foundation.layout.width
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalView
import androidx.compose.ui.semantics.SemanticsActions
import androidx.compose.ui.test.SemanticsNodeInteraction
import androidx.compose.ui.test.assertIsEnabled
import androidx.compose.ui.test.assertIsFocused
import androidx.compose.ui.test.assertIsNotEnabled
import androidx.compose.ui.test.hasSetTextAction
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performClick
import androidx.compose.ui.text.TextLayoutResult
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import androidx.compose.ui.window.DialogWindowProvider
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.app.ZetaTheme
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import org.robolectric.annotation.GraphicsMode
import top.yukonga.miuix.kmp.basic.Scaffold
import top.yukonga.miuix.kmp.window.WindowDialog

@GraphicsMode(GraphicsMode.Mode.NATIVE)
class DialogsTest : ComposeUiTest() {
    private fun SemanticsNodeInteraction.layout(): TextLayoutResult {
        val results = mutableListOf<TextLayoutResult>()
        fetchSemanticsNode().config[SemanticsActions.GetTextLayoutResult].action!!(results)
        return results.first()
    }

    private fun SemanticsNodeInteraction.textAlign(): TextAlign =
        layout().layoutInput.style.textAlign

    @Test
    fun smallNoteWrapsByDefaultAndEllipsizesLimitedRows() {
        val summary = "一段需要换行才能完整展示的辅助说明"
        val status = "单行状态摘要在窄屏下保留末尾省略号"
        val error = "无法读取文件，检查设备连接后请再试一次"
        compose.setContent {
            ZetaTheme(darkTheme = false) {
                Column(Modifier.width(100.dp)) {
                    SmallNote(summary)
                    SmallNote(status, maxLines = 1)
                    SmallNote(error, error = true, maxLines = 2)
                }
            }
        }
        val wrapped = compose.onNodeWithText(summary).layout()
        assertTrue(wrapped.lineCount > 1)
        assertTrue(!wrapped.hasVisualOverflow)
        val single = compose.onNodeWithText(status).layout()
        assertEquals(1, single.lineCount)
        assertTrue(single.isLineEllipsized(0))
        val twoLines = compose.onNodeWithText(error).layout()
        assertEquals(2, twoLines.lineCount)
        assertTrue(twoLines.isLineEllipsized(1))
    }

    @Test
    fun summaryCentersUpToTwoLinesAndStartsLonger() {
        val short = "确定删除吗？"
        val long = "这是一段很长的说明，".repeat(12)
        compose.setContent {
            ZetaTheme(darkTheme = false) {
                androidx.compose.foundation.layout.Column {
                    DialogSummaryText(short, Modifier.width(300.dp))
                    DialogSummaryText(long, Modifier.width(300.dp))
                }
            }
        }
        assertEquals(TextAlign.Center, compose.onNodeWithText(short).textAlign())
        assertEquals(TextAlign.Start, compose.onNodeWithText(long).textAlign())
        assertTrue(compose.onNodeWithText(short).layout().getLineLeft(0) > 0f)
    }

    @Test
    fun summaryAnswersIntrinsicSizeQueries() {
        val short = "确定删除吗？"
        compose.setContent {
            ZetaTheme(darkTheme = false) {
                Column(Modifier.width(IntrinsicSize.Max)) { DialogSummaryText(short) }
            }
        }
        val node = compose.onNodeWithText(short)
        assertEquals(TextAlign.Center, node.textAlign())
        val width = node.fetchSemanticsNode().size.width
        val rootWidth = compose.onRoot().fetchSemanticsNode().size.width
        assertTrue("固有宽度 $width 应小于整屏 $rootWidth", width in 1 until rootWidth)
    }

    @Test
    fun summaryRealignsWhenTheWidthChanges() {
        val text = "这是一段会随宽度换行的说明。".repeat(3)
        var width by mutableStateOf(200.dp)
        compose.setContent {
            ZetaTheme(darkTheme = false) {
                DialogSummaryText(text, Modifier.width(width))
            }
        }
        assertEquals(TextAlign.Start, compose.onNodeWithText(text).textAlign())
        width = 1000.dp
        assertEquals(TextAlign.Center, compose.onNodeWithText(text).textAlign())
    }

    @Test
    fun textInputDialogFocusesWhenOpenedLater() {
        var show by mutableStateOf(false)
        compose.setContent {
            ZetaTheme(darkTheme = false) {
                MiuixPage(
                    title = "设置",
                    dialogs = {
                        TextInputDialog(
                            show = show,
                            title = "改名",
                            value = "旧名字",
                            onValueChange = {},
                            confirmText = "确定",
                            onConfirm = {},
                            onDismissRequest = { show = false },
                        )
                    },
                ) {}
            }
        }
        compose.waitForIdle()
        show = true
        compose.waitForIdle()
        compose.onNode(hasSetTextAction()).assertIsFocused()
    }

    @Test
    fun confirmSheetKeepsCancelAvailableUntilSubmitting() {
        var valid by mutableStateOf(false)
        var saving by mutableStateOf(false)
        var confirmed = 0
        var dismissed = 0
        compose.setContent {
            ZetaTheme(darkTheme = true) {
                Scaffold {
                    ConfirmSheet(
                        show = true,
                        title = "编辑规则",
                        confirmText = if (saving) "保存中" else "保存",
                        confirmEnabled = valid,
                        busy = saving,
                        onConfirm = {
                            confirmed++
                            saving = true
                        },
                        onDismissRequest = { dismissed++ },
                    ) {
                        SmallNote("每行一条规则")
                    }
                }
            }
        }
        compose.onNodeWithText("保存").assertIsNotEnabled()
        compose.onNodeWithText("取消").assertIsEnabled()
        valid = true
        compose.onNodeWithText("保存").assertIsEnabled().performClick()
        compose.onNodeWithText("保存中").assertIsNotEnabled()
        compose.onNodeWithText("取消").assertIsNotEnabled()
        compose.onNodeWithText("每行一条规则").assertExists()
        assertEquals(1, confirmed)
        assertEquals(0, dismissed)
        saving = false
        compose.onNodeWithText("保存").assertIsEnabled()
        compose.onNodeWithText("取消").assertIsEnabled().performClick()
        assertEquals(1, dismissed)
    }

    @Test
    fun confirmOnlyCallsBackAndStaysOpen() {
        var confirmed by mutableIntStateOf(0)
        var dismissed by mutableIntStateOf(0)
        var show by mutableStateOf(true)
        compose.setContent {
            ZetaTheme(darkTheme = false) {
                Scaffold {
                    ConfirmDialog(
                        show = show,
                        title = "删除会话",
                        summary = "删掉以后找不回来。",
                        confirmText = "删除",
                        onConfirm = { confirmed++ },
                        onDismissRequest = { dismissed++ },
                        destructive = true,
                    )
                }
            }
        }
        compose.onNodeWithText("删除").performClick()
        compose.waitForIdle()
        assertEquals(1, confirmed)
        compose.onNodeWithText("删除会话").assertExists()
        compose.onNodeWithText("取消").performClick()
        compose.waitForIdle()
        assertEquals(1, dismissed)
    }

    @Test
    fun syncDialogSystemBarsAppearanceMatchesThemeLuminance() {
        var dark by mutableStateOf(false)
        var dialogWindow: android.view.Window? = null
        compose.setContent {
            ZetaTheme(darkTheme = dark) {
                WindowDialog(show = true, onDismissRequest = {}) {
                    SyncDialogSystemBarsAppearance()
                    dialogWindow = (LocalView.current.parent as? DialogWindowProvider)?.window
                }
            }
        }
        compose.waitForIdle()
        val mask =
            WindowInsetsController.APPEARANCE_LIGHT_STATUS_BARS or
                WindowInsetsController.APPEARANCE_LIGHT_NAVIGATION_BARS
        assertEquals(
            "浅色主题下应设置深色系统栏图标",
            mask,
            dialogWindow!!.insetsController!!.systemBarsAppearance and mask,
        )

        dark = true
        compose.waitForIdle()
        assertEquals(
            "深色主题下应清除浅色系统栏标记",
            0,
            dialogWindow!!.insetsController!!.systemBarsAppearance and mask,
        )
    }

    @Test
    fun pageDialogAndSheetDoNotLeakBringIntoViewSpecIntoNestedScrollChildren() {
        var dialogInnerSpec: BringIntoViewSpec? = null
        var sheetInnerSpec: BringIntoViewSpec? = null
        compose.setContent {
            ZetaTheme(darkTheme = false) {
                Scaffold {
                    PageDialog(
                        show = true,
                        onDismissRequest = {},
                        title = "标题",
                        customContent = {
                            dialogInnerSpec = LocalBringIntoViewSpec.current
                            SmallNote("对话框正文")
                        },
                    ) {}
                    PageBottomSheet(
                        show = true,
                        onDismissRequest = {},
                        title = "面板",
                        scrollable = true,
                    ) {
                        sheetInnerSpec = LocalBringIntoViewSpec.current
                        SmallNote("面板正文")
                    }
                }
            }
        }
        compose.waitForIdle()
        val dialogSpec = requireNotNull(dialogInnerSpec)
        val sheetSpec = requireNotNull(sheetInnerSpec)
        assertEquals(
            "PageDialog 子树嵌套滚动容器不应继承外层 16dp/48dp BringIntoView 净空（左/上沿）",
            0f,
            dialogSpec.calculateScrollDistance(offset = 10f, size = 20f, containerSize = 80f),
            0.01f,
        )
        assertEquals(
            "PageDialog 子树嵌套滚动容器不应继承外层 16dp/48dp BringIntoView 净空（右/下沿）",
            0f,
            dialogSpec.calculateScrollDistance(offset = 50f, size = 20f, containerSize = 80f),
            0.01f,
        )
        assertEquals(
            "PageBottomSheet 子树嵌套滚动容器不应继承外层 16dp/48dp BringIntoView 净空（左/上沿）",
            0f,
            sheetSpec.calculateScrollDistance(offset = 10f, size = 20f, containerSize = 80f),
            0.01f,
        )
        assertEquals(
            "PageBottomSheet 子树嵌套滚动容器不应继承外层 16dp/48dp BringIntoView 净空（右/下沿）",
            0f,
            sheetSpec.calculateScrollDistance(offset = 50f, size = 20f, containerSize = 80f),
            0.01f,
        )
    }
}
