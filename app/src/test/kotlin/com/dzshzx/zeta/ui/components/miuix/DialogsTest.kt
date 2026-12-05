package com.dzshzx.zeta.ui.components.miuix

import androidx.compose.foundation.layout.width
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.semantics.SemanticsActions
import androidx.compose.ui.test.SemanticsNodeInteraction
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.text.TextLayoutResult
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.shots.ShotTest
import com.dzshzx.zeta.ui.app.ZetaTheme
import org.junit.Assert.assertEquals
import org.junit.Test
import top.yukonga.miuix.kmp.basic.Scaffold

/** 对话框经公开接口的行为：说明按排出来的行数定对齐，确认只回调不自己关。 */
class DialogsTest : ShotTest() {
    private fun SemanticsNodeInteraction.textAlign(): TextAlign {
        val results = mutableListOf<TextLayoutResult>()
        fetchSemanticsNode().config[SemanticsActions.GetTextLayoutResult].action!!(results)
        return results.first().layoutInput.style.textAlign
    }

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
