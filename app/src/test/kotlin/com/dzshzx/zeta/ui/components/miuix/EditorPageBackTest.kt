package com.dzshzx.zeta.ui.components.miuix

import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.test.assertCountEquals
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithText
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.BackHandler
import com.dzshzx.zeta.ui.components.LocalPageLeaving
import org.junit.Assert.assertEquals
import org.junit.Test

class EditorPageBackTest : ComposeUiTest() {
    @Test
    fun dirtyEditorPageBlocksDiscardDialogWhileLeavingAndDismissesDialogOnSecondBack() {
        var leaving by mutableStateOf(false)
        var outerBacks = 0
        var editorBacks = 0

        compose.setContent {
            ZetaTheme {
                BackHandler { outerBacks++ }
                CompositionLocalProvider(LocalPageLeaving provides leaving) {
                    EditorPage(
                        title = "编辑",
                        dirty = true,
                        canSave = true,
                        onSave = {},
                        onBack = { editorBacks++ },
                    ) {}
                }
            }
        }
        compose.waitForIdle()

        // 活跃脏表单按返回应弹放弃更改确认框
        compose.runOnUiThread { compose.activity.onBackPressedDispatcher.onBackPressed() }
        awaitNodes(hasText(Strings.setupHarnessDiscardTitle()))
        compose.onNodeWithText(Strings.setupHarnessDiscardTitle()).assertIsDisplayed()
        assertEquals(0, outerBacks)
        assertEquals(0, editorBacks)

        // 确认框已弹出时再次按返回，由确认框自身收起而不重新触发外层返回
        compose.runOnUiThread { compose.activity.onBackPressedDispatcher.onBackPressed() }
        awaitNodes(hasText(Strings.setupHarnessDiscardTitle()), present = false)
        assertEquals(0, outerBacks)
        assertEquals(0, editorBacks)

        // 退场期按返回：EditorPage 脏数据 BackHandler 必须断电，不弹放弃更改确认框
        leaving = true
        compose.waitForIdle()
        compose.runOnUiThread { compose.activity.onBackPressedDispatcher.onBackPressed() }
        compose.waitForIdle()
        compose.onAllNodesWithText(Strings.setupHarnessDiscardTitle()).assertCountEquals(0)
        assertEquals(1, outerBacks)
        assertEquals(0, editorBacks)
    }
}
