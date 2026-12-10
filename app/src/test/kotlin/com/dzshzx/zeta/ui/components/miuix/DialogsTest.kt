package com.dzshzx.zeta.ui.components.miuix

import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.IntrinsicSize
import androidx.compose.foundation.layout.width
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.semantics.SemanticsActions
import androidx.compose.ui.test.SemanticsNodeInteraction
import androidx.compose.ui.test.assertIsFocused
import androidx.compose.ui.test.hasSetTextAction
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performClick
import androidx.compose.ui.text.TextLayoutResult
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.app.ZetaTheme
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import org.robolectric.annotation.GraphicsMode
import top.yukonga.miuix.kmp.basic.Scaffold

/** 对话框经公开接口的行为：说明按排出来的行数定对齐，确认只回调不自己关。 */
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
    fun summaryCentersUpToTwoLinesAndStartsLonger() {
        val short = "确定删除吗？"
        val long = "这是一段很长的说明，".repeat(12)
        compose.setContent {
            ZetaTheme(darkTheme = false, windowBackdrop = false) {
                androidx.compose.foundation.layout.Column {
                    DialogSummaryText(short, Modifier.width(300.dp))
                    DialogSummaryText(long, Modifier.width(300.dp))
                }
            }
        }
        assertEquals(TextAlign.Center, compose.onNodeWithText(short).textAlign())
        assertEquals(TextAlign.Start, compose.onNodeWithText(long).textAlign())
        // 居中是在整行宽度里居中：一行短字的左缘离开起点
        assertTrue(compose.onNodeWithText(short).layout().getLineLeft(0) > 0f)
    }

    @Test
    fun summaryAnswersIntrinsicSizeQueries() {
        val short = "确定删除吗？"
        compose.setContent {
            ZetaTheme(darkTheme = false, windowBackdrop = false) {
                Column(Modifier.width(IntrinsicSize.Max)) { DialogSummaryText(short) }
            }
        }
        val node = compose.onNodeWithText(short)
        assertEquals(TextAlign.Center, node.textAlign())
        // 按固有宽度量出来的列正好是一行字宽，不会把整屏撑满
        val width = node.fetchSemanticsNode().size.width
        val rootWidth = compose.onRoot().fetchSemanticsNode().size.width
        assertTrue("固有宽度 $width 应小于整屏 $rootWidth", width in 1 until rootWidth)
    }

    @Test
    fun summaryRealignsWhenTheWidthChanges() {
        val text = "这是一段会随宽度换行的说明。".repeat(3)
        var width by mutableStateOf(200.dp)
        compose.setContent {
            ZetaTheme(darkTheme = false, windowBackdrop = false) {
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
            ZetaTheme(darkTheme = false, windowBackdrop = false) {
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
    fun confirmOnlyCallsBackAndStaysOpen() {
        var confirmed by mutableIntStateOf(0)
        var dismissed by mutableIntStateOf(0)
        var show by mutableStateOf(true)
        compose.setContent {
            ZetaTheme(darkTheme = false, windowBackdrop = false) {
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
}
