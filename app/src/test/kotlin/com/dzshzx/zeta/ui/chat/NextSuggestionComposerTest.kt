package com.dzshzx.zeta.ui.chat

import androidx.compose.foundation.text.input.TextFieldState
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.test.assertIsOff
import androidx.compose.ui.test.assertIsOn
import androidx.compose.ui.test.hasAnyAncestor
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.isDialog
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.text.TextRange
import com.dzshzx.zeta.core.AnswerItem
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.UserItem
import com.dzshzx.zeta.core.core
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.Fixtures
import com.dzshzx.zeta.ui.Fixtures.showChat
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.ProvideAppModules
import com.dzshzx.zeta.ui.components.emptyStableList
import com.dzshzx.zeta.ui.settings.HostSettingsScreen
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

/** 下一句建议 Android UI 状态、显示门控、2A 先填后发语义与主机设置开关单测。 */
class NextSuggestionComposerTest : ComposeUiTest() {
    @Test
    fun fillThenSendTransitionsCleanlyWithoutAutoSending() {
        val draft = TextFieldState()
        val sent = mutableListOf<String>()
        val suggestion = "帮我补齐边界单测"

        compose.setContent {
            ZetaTheme {
                Composer(
                    state = draft,
                    busy = false,
                    enabled = true,
                    attachments = emptyStableList(),
                    files = emptyStableList(),
                    onPickMedia = {},
                    onTakePhoto = {},
                    onPickFiles = {},
                    onEnterPath = {},
                    onOpenPrompts = {},
                    onRemoveAttachment = {},
                    onRemoveFile = {},
                    onSend = { sent += it },
                    onStop = {},
                    nextSuggestion = suggestion,
                )
            }
        }
        compose.waitForIdle()

        // 空框有建议：展示建议占位、按钮语义为填入建议
        compose.onNodeWithText(suggestion).assertExists()
        compose.onNodeWithContentDescription(Strings.composerFillSuggestion()).assertExists()
        compose.onNodeWithContentDescription(Strings.composerSend()).assertDoesNotExist()

        // 第 1 次点击：仅填入输入框并将光标置尾，不发送
        compose.onNodeWithContentDescription(Strings.composerFillSuggestion()).performClick()
        compose.waitForIdle()
        assertEquals(suggestion, draft.text.toString())
        assertEquals(TextRange(suggestion.length), draft.selection)
        assertTrue("第 1 次点击只填入不发送", sent.isEmpty())
        compose.onNodeWithContentDescription(Strings.composerFillSuggestion()).assertDoesNotExist()
        compose.onNodeWithContentDescription(Strings.composerSend()).assertExists()

        // 第 2 次点击：同位发送
        compose.onNodeWithContentDescription(Strings.composerSend()).performClick()
        compose.waitForIdle()
        assertEquals(listOf(suggestion), sent)
    }

    @Test
    fun offlinePendingAndFullScreenSuppressSuggestion() {
        val draft = TextFieldState()
        val suggestion = "继续排查日志"
        var sendEnabled by mutableStateOf(false)
        var offlineHint by mutableStateOf<String?>(Strings.chatOfflineReadOnlyHint())
        var hasPendingPrompt by mutableStateOf(false)
        var fullScreen by mutableStateOf(false)

        compose.setContent {
            ZetaTheme {
                Composer(
                    state = draft,
                    busy = false,
                    enabled = true,
                    sendEnabled = sendEnabled,
                    offlineHint = offlineHint,
                    nextSuggestion = suggestion,
                    hasPendingPrompt = hasPendingPrompt,
                    fullScreenOpen = fullScreen,
                    onFullScreenOpenChange = { fullScreen = it },
                    attachments = emptyStableList(),
                    files = emptyStableList(),
                    onPickMedia = {},
                    onTakePhoto = {},
                    onPickFiles = {},
                    onEnterPath = {},
                    onOpenPrompts = {},
                    onRemoveAttachment = {},
                    onRemoveFile = {},
                    onSend = {},
                    onStop = {},
                    harness = Harnesses.AGY,
                )
            }
        }
        compose.waitForIdle()

        // 离线只读不得覆写 chatOfflineReadOnlyHint，也不得进入填入态
        compose.onNodeWithText(Strings.chatOfflineReadOnlyHint()).assertExists()
        compose.onNodeWithText(suggestion).assertDoesNotExist()
        compose.onNodeWithContentDescription(Strings.composerFillSuggestion()).assertDoesNotExist()

        // 恢复在线但存在未决审批/提问：回退默认空闲提示
        compose.runOnIdle {
            sendEnabled = true
            offlineHint = null
            hasPendingPrompt = true
        }
        compose.waitForIdle()
        compose.onNodeWithText(suggestion).assertDoesNotExist()
        compose
            .onNodeWithText(Strings.composerHintIdle(Harnesses.shortTitle(Harnesses.AGY)))
            .assertExists()
        compose.onNodeWithContentDescription(Strings.composerFillSuggestion()).assertDoesNotExist()

        // 清除审批后显示建议；切入全屏编辑器后全屏弹窗内不展示建议与填入钮
        compose.runOnIdle { hasPendingPrompt = false }
        compose.waitForIdle()
        compose.onNodeWithText(suggestion).assertExists()
        compose.onNodeWithContentDescription(Strings.composerFillSuggestion()).assertExists()

        compose.runOnIdle { fullScreen = true }
        compose.waitForIdle()
        compose.onNode(hasText(suggestion) and hasAnyAncestor(isDialog())).assertDoesNotExist()
        compose
            .onNode(
                hasContentDescription(Strings.composerFillSuggestion()) and
                    hasAnyAncestor(isDialog()),
            )
            .assertDoesNotExist()
    }

    @Test
    fun shortcutSendActionSharesFillThenSendSemantics() {
        val sentTexts = mutableListOf<String>()
        val transport =
            InMemoryHubTransport().installDefaultConvHandlers().onCall("chat.send") { params ->
                sentTexts += (params["text"] as? JsonPrimitive)?.content.orEmpty()
                buildJsonObject { put("ok", true) }
            }
        val runtime = Fixtures.readyRuntime(app, transport = transport)
        val suggestion = "运行增量验收测试"
        runtime.showChat(
            "快捷键测试",
            listOf(UserItem("u1", "hi"), AnswerItem("a1", "ok", streaming = false)),
        )
        runtime.conversations.current.core { it.copy(nextSuggestion = suggestion) }
        val shortcuts = ChatShortcutHost()

        compose.setContent {
            ProvideAppModules(runtime) {
                CompositionLocalProvider(LocalChatShortcutHost provides shortcuts) {
                    ZetaTheme { ChatScreen(onOpenPane = {}, onOpenSettings = {}) }
                }
            }
        }
        compose.waitForIdle()

        // 第 1 次触发快捷键：填入建议但不发送
        var handled = false
        compose.runOnIdle { handled = shortcuts.sendAction?.invoke() == true }
        compose.waitForIdle()
        runtime.bridge.flush()
        assertTrue(handled)
        assertEquals(
            suggestion,
            runtime.drafts.of(runtime.conversations.current).input.text.toString(),
        )
        assertTrue("首次快捷键只填入不发送", sentTexts.isEmpty())

        // 第 2 次触发快捷键：发送已填入文本
        compose.runOnIdle { handled = shortcuts.sendAction?.invoke() == true }
        compose.waitForIdle()
        runtime.bridge.flush()
        assertTrue(handled)
        assertEquals(listOf(suggestion), sentTexts)
    }

    @Test
    fun hostSettingsNextSuggestionSwitchUpdatesDeviceLocalSetting() {
        var lastSetNextSuggestion: Boolean? = null
        val transport =
            InMemoryHubTransport()
                .installDefaultConvHandlers()
                .onCall("harnesscfg.local") {
                    buildJsonObject {
                        put("autoTitle", true)
                        put("nextSuggestion", true)
                        put("cwd", "/w")
                    }
                }
                .onCall("harnesscfg.setlocal") { params ->
                    val next =
                        (params["nextSuggestion"] as? JsonPrimitive)
                            ?.content
                            ?.toBooleanStrictOrNull()
                    lastSetNextSuggestion = next
                    buildJsonObject {
                        put("autoTitle", true)
                        put("nextSuggestion", next ?: true)
                        put("cwd", "/w")
                    }
                }
        val runtime = Fixtures.readyRuntime(app, transport = transport)
        val backend = Fixtures.workstation.id

        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    HostSettingsScreen(
                        backend = backend,
                        onBack = {},
                        onShowChat = {},
                    )
                }
            }
        }
        compose.waitForIdle()

        val row = compose.onNodeWithText(Strings.settingsNextSuggestion())
        row.assertExists()
        row.assertIsOn()
        compose.onNodeWithText(Strings.settingsNextSuggestionSummary()).assertExists()

        row.performClick()
        compose.waitForIdle()
        runtime.bridge.flush()
        compose.waitForIdle()

        row.assertIsOff()
        assertFalse(runtime.deviceSettings.harnessLocal(backend).nextSuggestion)
        assertEquals(false, lastSetNextSuggestion)
    }
}
