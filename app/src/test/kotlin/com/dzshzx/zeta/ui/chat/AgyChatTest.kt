package com.dzshzx.zeta.ui.chat

import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import com.dzshzx.zeta.core.Backends
import com.dzshzx.zeta.core.FakeCore
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.SessionSummary
import com.dzshzx.zeta.core.awaitCore
import com.dzshzx.zeta.core.claude.ClaudeDefaults
import com.dzshzx.zeta.core.fileChangeOf
import com.dzshzx.zeta.shots.Fixtures
import com.dzshzx.zeta.shots.PaneShot
import com.dzshzx.zeta.shots.ShotTest
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.settings.HostSettingsScreen
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.jsonObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Test

/** Antigravity 在聊天里的几处：改文件的工具画成对比，新对话工具切换、会话角标与主机设置页切换。 */
class AgyChatTest : ShotTest() {
    private fun input(json: String): JsonObject = Json.parseToJsonElement(json).jsonObject

    /** Antigravity 改文件的工具（edit_file、write_file）画成对比。 */
    @Test
    fun agyFileToolsAreDrawnAsDiffs() {
        val editIn =
            input(
                """{"Path":"/workspace/app/Main.kt","Target":"val a = 1","Replacement":"val a = 2"}""",
            )
        val editChange = fileChangeOf("edit_file", editIn, patch = null)
        assertNotNull(editChange)
        assertEquals("/workspace/app/Main.kt", editChange!!.path)

        val writeIn = input("""{"Path":"/workspace/app/New.kt","Content":"package app\n"}""")
        assertNotNull(fileChangeOf("write_file", writeIn, patch = null))
    }

    @Test
    fun newChatHarnessSwitcherUpdatesConversationAndHeader() {
        val hub = Fixtures.readyHub(app)
        val core = FakeCore().install(hub)
        compose.setContent {
            ZetaTheme(windowBackdrop = false) {
                ChatScreen(
                    hub = hub,
                    onOpenPane = {},
                    onOpenSettings = {},
                    onOpenInstall = {},
                    onOpenLogin = {},
                )
            }
        }
        compose.onNodeWithText("Claude · 默认").performClick()
        compose.onNodeWithText("Antigravity").performClick()
        val switched = core.next("conv.harness")
        assertEquals(Harnesses.AGY, switched.str("value"))
        awaitCore { hub.current.harness == Harnesses.AGY }
        compose.onNodeWithText("Antigravity · 默认").assertExists()
        compose.onNodeWithText("交给 Antigravity 去完成").assertExists()
    }

    @Test
    fun sessionPaneShowsAgyBadge() {
        Fixtures.readyHub(app)
        val sessions =
            listOf(
                SessionSummary(
                    id = "s-agy",
                    file = "/f/s-agy.jsonl",
                    cwd = "/workspace/claude",
                    title = "Antigravity 会话",
                    preview = "摘要",
                    updated = 1_795_000_000_000L,
                    harness = Harnesses.AGY,
                ),
                SessionSummary(
                    id = "s-cc",
                    file = "/f/s-cc.jsonl",
                    cwd = "/workspace/claude",
                    title = "Claude 会话",
                    preview = "摘要",
                    updated = 1_794_999_000_000L,
                    harness = Harnesses.CLAUDE,
                ),
            )
        compose.setContent {
            ZetaTheme(windowBackdrop = false) {
                PaneShot(sessions = sessions)
            }
        }
        compose.onNodeWithText("Antigravity 会话").assertExists()
        compose.onNodeWithContentDescription("Antigravity").assertExists()
        compose.onNodeWithText("Claude 会话").assertExists()
        compose.onNodeWithContentDescription("Claude Code").assertExists()
    }

    @Test
    fun hostSettingsShowsDefaultHarnessAndAntigravityItems() {
        val hub = Fixtures.readyHub(app)
        hub.updateClaudeDefaults(
            Backends.LOCAL,
            ClaudeDefaults(null, null, emptyMap(), null),
            Harnesses.AGY,
        )
        compose.setContent {
            ZetaTheme(windowBackdrop = false) {
                HostSettingsScreen(
                    hub = hub,
                    backend = Backends.LOCAL,
                    onBack = {},
                    onOpenLinux = {},
                    onShowChat = {},
                    initialHarness = Harnesses.AGY,
                )
            }
        }
        compose.onNodeWithText("新对话默认工具").assertExists()
        compose.onNodeWithText("Antigravity 内置默认").assertExists()
        // Antigravity 的模式和工具放行分开两行，没有 Claude Code 那行「默认权限模式」
        compose.onNodeWithText("默认模式").assertExists()
        compose.onNodeWithText("默认工具放行").assertExists()
        compose.onNodeWithText("默认权限模式").assertDoesNotExist()
        compose.onNodeWithText("默认思考强度").assertDoesNotExist()
    }
}
