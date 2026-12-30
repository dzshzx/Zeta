package com.dzshzx.zeta.ui.chat

import androidx.compose.ui.test.assertCountEquals
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.SessionSummary
import com.dzshzx.zeta.core.awaitCore
import com.dzshzx.zeta.core.harness.HarnessDefaults
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.core.str
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.Fixtures
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.ProvideAppModules
import com.dzshzx.zeta.ui.pane.TestSessionPane
import com.dzshzx.zeta.ui.settings.HostSettingsScreen
import org.junit.Assert.assertEquals
import org.junit.Test

class AgyChatTest : ComposeUiTest() {

    @Test
    fun newChatHarnessSwitcherUpdatesConversationAndHeader() {
        val transport = InMemoryHubTransport().installDefaultConvHandlers()
        transport.onCall("composer.harness") { params ->
            val convId = params.str("conv_id") ?: "c1"
            transport.pushChat(convId, full = true, harness = params.str("value").orEmpty())
            InMemoryHubTransport.OK_REPLY
        }
        val runtime = Fixtures.readyRuntime(app, transport = transport)
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    ChatScreen(
                        onOpenPane = {},
                        onOpenSettings = {},
                    )
                }
            }
        }
        val model = Strings.chatModel()
        compose.onNodeWithText(Harnesses.title(Harnesses.AGY)).performClick()
        compose.onNodeWithText(Harnesses.title(Harnesses.CODEX)).performClick()
        val switched = transport.awaitCall("composer.harness")
        assertEquals(Harnesses.CODEX, switched.params.str("value"))
        awaitCore { runtime.conversations.current.harness == Harnesses.CODEX }
        compose.mainClock.advanceTimeBy(600)
        compose.waitForIdle()
        val tool = Harnesses.shortTitle(Harnesses.CODEX)
        compose.onNodeWithText(Harnesses.title(Harnesses.CODEX)).assertExists()
        compose.onNodeWithContentDescription(Strings.composerModelDescription(model)).assertExists()
        compose.onNodeWithText(Strings.composerHintIdle(tool)).assertExists()
    }

    @Test
    fun sessionPaneShowsAgyAndCodexBadges() {
        val runtime = Fixtures.readyRuntime(app)
        val sessions =
            listOf(
                SessionSummary(
                    id = "s-agy",
                    file = "/f/s-agy.jsonl",
                    cwd = "/workspace/repo",
                    title = "Antigravity 会话",
                    preview = "摘要",
                    updated = 1_795_000_000_000L,
                    harness = Harnesses.AGY,
                ),
                SessionSummary(
                    id = "s-codex",
                    file = "/f/s-codex.jsonl",
                    cwd = "/workspace/repo",
                    title = "Codex 会话",
                    preview = "摘要",
                    updated = 1_794_999_000_000L,
                    harness = Harnesses.CODEX,
                ),
            )
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    TestSessionPane(sessions = sessions)
                }
            }
        }
        compose.onNodeWithText("Antigravity 会话").assertExists()
        compose
            .onNodeWithTag("session_harness_${Harnesses.AGY}", useUnmergedTree = true)
            .assertExists()
        compose.onNodeWithText("Codex 会话").assertExists()
        compose
            .onNodeWithTag("session_harness_${Harnesses.CODEX}", useUnmergedTree = true)
            .assertExists()
    }

    @Test
    fun hostSettingsShowsDefaultHarnessAndAntigravityItems() {
        val runtime = Fixtures.readyRuntime(app)
        runtime.deviceSettings.updateHarnessDefaults(
            Fixtures.workstation.id,
            HarnessDefaults(null, null, emptyMap(), null),
            Harnesses.AGY,
        )
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    HostSettingsScreen(
                        backend = Fixtures.workstation.id,
                        onBack = {},
                        onShowChat = {},
                        initialHarness = Harnesses.AGY,
                    )
                }
            }
        }
        compose.onNodeWithText("Antigravity 内置默认").assertExists()
        compose.onNodeWithText("默认模式").assertExists()
        compose.onNodeWithText("默认工具放行").assertExists()
        compose.onNodeWithText("默认权限模式").assertDoesNotExist()
        compose.onNodeWithText("默认思考强度").assertDoesNotExist()
        compose.onAllNodesWithText("新对话默认工具").assertCountEquals(0)
        compose.runOnIdle { compose.activity.onBackPressedDispatcher.onBackPressed() }
        compose.waitForIdle()
        compose.onNodeWithText("新对话默认工具").assertExists()
    }
}
