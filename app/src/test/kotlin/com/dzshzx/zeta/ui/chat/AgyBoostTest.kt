package com.dzshzx.zeta.ui.chat

import androidx.compose.ui.test.assertCountEquals
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import com.dzshzx.zeta.core.ConversationHub
import com.dzshzx.zeta.core.FakeCore
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.awaitCore
import com.dzshzx.zeta.core.conv.ConvMode
import com.dzshzx.zeta.core.conv.backgroundTaskOf
import com.dzshzx.zeta.core.conv.userPromptOf
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.shots.Fixtures
import com.dzshzx.zeta.shots.ShotTest
import com.dzshzx.zeta.ui.app.ZetaTheme
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.jsonObject
import org.junit.Assert.assertEquals
import org.junit.Test

/**
 * Antigravity 的 /boost 在聊天页上的样子：嵌套子代理发起的工具确认写明是哪个子代理，后台任务条显示子代理的进展、任务结束后收起，
 * 权限模式菜单切到「逐项确认」。核心给的确认和任务照核心的写法（JSON）读进来；核心那头由 helper/agybridge/boost_test.go、
 * helper/conv/boost_test.go、helper/agystore/boost_test.go 管，子代理的工具不进主对话由
 * helper/conv/boost_items_test.go 管。 借截图测试的 Robolectric 环境，不出图。
 */
class AgyBoostTest : ShotTest() {
    private fun json(text: String) = Json.parseToJsonElement(text).jsonObject

    private fun show(hub: ConversationHub) = compose.setContent {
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

    /** 接上假核心、开好一个 Antigravity 对话，返回它在核心里的标识。 */
    private fun agyChat(hub: ConversationHub, core: FakeCore): String {
        val conversation = hub.current
        conversation.prepare()
        val conv = core.next("conv.open").conv
        core.push(
            """{"type":"conv.items","conv":"$conv","full":true,"items":[""" +
                """{"kind":"user","id":"u1","text":"/boost fix calc"},""" +
                """{"kind":"answer","id":"a1","text":"Executing Delegation Routine (DeepCoder).","streaming":true}]}""",
        )
        core.state(conv) { it.copy(harness = Harnesses.AGY, title = "Boost Calc Fix") }
        awaitCore { conversation.harness == Harnesses.AGY && conversation.items.size == 2 }
        return conv
    }

    @Test
    fun nestedSubagentPermissionNamesTheSubagent() {
        val hub = Fixtures.readyHub(app)
        val core = FakeCore().install(hub)
        val conv = agyChat(hub, core)
        val prompt =
            userPromptOf(
                json(
                    """{"kind":"permission","request_id":"agy-perm-1","tool_name":"run_command",""" +
                        """"tool_use_id":"$L0:call_cmd_1","input":{"CommandLine":"go test ./..."},""" +
                        """"title":"Run unit tests","icon":"terminal","agent_label":"Layer 0 Coding Worker"}""",
                ),
            )!!
        core.state(conv) { it.copy(busy = true, prompts = listOf(prompt)) }
        awaitCore { hub.current.prompts.isNotEmpty() }
        show(hub)
        // 确认框的说明一行一项：这次要做什么、来自哪个子代理
        compose
            .onNodeWithText(Strings.composerFromSubagent("Layer 0 Coding Worker"), substring = true)
            .assertExists()
    }

    @Test
    fun taskStripShowsSubagentProgressAndClosesWhenDone() {
        val hub = Fixtures.readyHub(app)
        val core = FakeCore().install(hub)
        val conv = agyChat(hub, core)
        fun boost(state: String) =
            backgroundTaskOf(
                json(
                    """{"id":"$COORD","type":"local_agent","kind":"agent","description":"Zeta Boost Adapter",""" +
                        """"agent_type":"DeepCoder","tool_use_id":"call_boost_1","started_at":1795000000000,""" +
                        """"state":"$state","progress":"Layer 0 Coding Worker · Run unit tests"}""",
                ),
            )
        core.state(conv) { it.copy(busy = true, tasks = listOf(boost("running"))) }
        awaitCore { hub.current.tasks.list.any { it.running } }
        show(hub)
        compose.onNodeWithText(Strings.tasksStripRunning(1)).assertExists()
        compose
            .onNodeWithText("Zeta Boost Adapter · Layer 0 Coding Worker · Run unit tests")
            .assertExists()

        core.state(conv) { it.copy(busy = false, tasks = listOf(boost("completed"))) }
        awaitCore { hub.current.tasks.list.none { it.running } }
        compose.waitForIdle()
        compose.onAllNodesWithText(Strings.tasksStripRunning(1)).assertCountEquals(0)
        compose.onAllNodesWithText("Layer 0 Coding Worker", substring = true).assertCountEquals(0)
    }

    /** 权限模式菜单里点「逐项确认」：发给核心的是 default，核心推回来以后按钮上写着「权限模式：逐项确认」。 */
    @Test
    fun permissionMenuSwitchesToAskEach() {
        val hub = Fixtures.readyHub(app)
        val core = FakeCore().install(hub)
        val conv = agyChat(hub, core)
        core.state(conv) {
            it.copy(mode = ConvMode(shown = "auto"), modes = permissionModesOf(Harnesses.AGY))
        }
        awaitCore { hub.current.view.state.mode.shown == "auto" }
        show(hub)
        compose
            .onNodeWithContentDescription(
                Strings.composerPermissionMode(permissionModeLabel("auto")),
            )
            .performClick()
        compose.onNodeWithText(permissionModeLabel("default")).performClick()
        assertEquals("default", core.next("conv.mode").str("value"))
        compose.waitForIdle()
        compose
            .onNodeWithContentDescription(
                Strings.composerPermissionMode(permissionModeLabel("default")),
            )
            .assertExists()
    }

    private companion object {
        const val COORD = "4bf93756-f139-48fa-b936-80fe253561cf"
        const val L0 = "926eee31-9974-428c-8c78-6583a58525ef"
    }
}
