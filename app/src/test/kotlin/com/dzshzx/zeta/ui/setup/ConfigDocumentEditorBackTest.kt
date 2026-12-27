package com.dzshzx.zeta.ui.setup

import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.test.assertCountEquals
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.hasSetTextAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performTextInput
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.harness.HarnessConfigCore
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.Fixtures
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.BackHandler
import com.dzshzx.zeta.ui.components.LocalPageLeaving
import com.dzshzx.zeta.ui.components.ProvideAppModules
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import org.junit.Assert.assertEquals
import org.junit.Test

class ConfigDocumentEditorBackTest : ComposeUiTest() {
    @Test
    fun configDocumentEditorDisablesDirtyBackHandlerWhileConfirmingOrLeaving() {
        val runtime = Fixtures.readyRuntime(app)
        val client =
            HarnessConfigCore(Harnesses.DEFAULT) { method, _, _ ->
                when (method) {
                    "config.memory.readFile" ->
                        buildJsonObject {
                            put("content", "")
                            put("sha", "")
                            put("exists", false)
                        }
                    else -> buildJsonObject {}
                }
            }
        var leaving by mutableStateOf(false)
        var outerBacks = 0
        var editorBacks = 0

        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    BackHandler { outerBacks++ }
                    CompositionLocalProvider(LocalPageLeaving provides leaving) {
                        ConfigDocumentEditor(
                            client = client,
                            path = "/tmp/AGENTS.md",
                            title = "规则文件",
                            fileLabel = "AGENTS.md",
                            placeholder = "输入内容",
                            onBack = { editorBacks++ },
                            onSaved = {},
                        )
                    }
                }
            }
        }
        awaitNodes(hasSetTextAction())

        compose.onNode(hasSetTextAction()).performTextInput("# Unsaved rule")
        compose.waitForIdle()

        // 活跃脏文档按返回弹出放弃更改确认框
        compose.runOnUiThread { compose.activity.onBackPressedDispatcher.onBackPressed() }
        awaitNodes(hasText(Strings.setupHarnessDiscardTitle()))
        compose.onNodeWithText(Strings.setupHarnessDiscardTitle()).assertIsDisplayed()
        assertEquals(0, outerBacks)

        // confirmLeave 为真时 ConfigDocumentEditor 让出返回键，再次按返回直接收起确认框
        compose.runOnUiThread { compose.activity.onBackPressedDispatcher.onBackPressed() }
        awaitNodes(hasText(Strings.setupHarnessDiscardTitle()), present = false)
        assertEquals(0, outerBacks)
        assertEquals(0, editorBacks)

        // 退场期按返回不弹放弃更改确认框
        leaving = true
        compose.waitForIdle()
        compose.runOnUiThread { compose.activity.onBackPressedDispatcher.onBackPressed() }
        compose.waitForIdle()
        compose.onAllNodesWithText(Strings.setupHarnessDiscardTitle()).assertCountEquals(0)
        assertEquals(1, outerBacks)
        assertEquals(0, editorBacks)
    }
}
