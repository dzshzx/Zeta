package com.dzshzx.zeta.ui.chat

import androidx.compose.ui.test.assertCountEquals
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.ZetaRuntime
import com.dzshzx.zeta.core.awaitCore
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.core.str
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.Fixtures
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.ProvideAppModules
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.buildJsonArray
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.put
import org.junit.Assert.assertEquals
import org.junit.Test

class AgyBoostTest : ComposeUiTest() {
    private fun json(text: String) = Json.parseToJsonElement(text).jsonObject

    private fun show(runtime: ZetaRuntime, onOpen: (String) -> Unit = {}) = compose.setContent {
        ProvideAppModules(runtime) {
            ZetaTheme {
                ChatScreen(
                    onOpenPane = {},
                    onOpenSettings = {},
                    onOpenSubagent = { _, id -> onOpen(id) },
                )
            }
        }
    }

    private fun agyChat(runtime: ZetaRuntime, transport: InMemoryHubTransport): String {
        val conversation = runtime.conversations.current
        conversation.prepare()
        transport.awaitCall("new")
        runtime.bridge.flush()
        val conv = runtime.bridge.convIdOf(conversation)!!
        transport.pushChat(conv, full = true, harness = Harnesses.AGY) {
            put("title", "Boost Calc Fix")
            put("items", fullItemsChange(INITIAL_ITEMS))
        }
        awaitCore { conversation.harness == Harnesses.AGY && conversation.items.size == 2 }
        return conv
    }

    private fun agyModesJson() = buildJsonArray {
        for ((value, label) in permissionModesOf(Harnesses.AGY)) {
            add(
                buildJsonObject {
                    put("value", value)
                    put("name", label)
                },
            )
        }
    }

    @Test
    fun nestedSubagentPermissionNamesTheSubagent() {
        val transport = InMemoryHubTransport().installDefaultConvHandlers()
        val runtime = Fixtures.readyRuntime(app, transport = transport)
        val conv = agyChat(runtime, transport)
        val promptJson =
            json(
                """{"kind":"permission","request_id":"agy-perm-1","tool_name":"run_command",""" +
                    """"tool_use_id":"$L0:call_cmd_1","input":{"CommandLine":"go test ./..."},""" +
                    """"title":"Run unit tests","icon":"terminal","agent_label":"Layer 0 Coding Worker"}""",
            )
        transport.pushChat(conv, full = false, harness = Harnesses.AGY) {
            put("title", "Boost Calc Fix")
            put("busy", true)
            put("prompts", JsonArray(listOf(promptJson)))
        }
        awaitCore { runtime.conversations.current.prompts.isNotEmpty() }
        show(runtime)
        compose
            .onNodeWithText(Strings.composerFromSubagent("Layer 0 Coding Worker"), substring = true)
            .assertExists()
    }

    @Test
    fun taskStripShowsSubagentProgressAndCollapsesWhenDone() {
        val transport = InMemoryHubTransport().installDefaultConvHandlers()
        val runtime = Fixtures.readyRuntime(app, transport = transport)
        val conv = agyChat(runtime, transport)
        fun boost(state: String) =
            json(
                """{"id":"$COORD","type":"local_agent","kind":"agent","description":"Zeta Boost Adapter",""" +
                    """"agent_type":"DeepCoder","tool_use_id":"call_boost_1","started_at":1795000000000,""" +
                    """"state":"$state","progress":"Layer 0 Coding Worker · Run unit tests"}""",
            )
        transport.pushChat(conv, full = false, harness = Harnesses.AGY) {
            put("title", "Boost Calc Fix")
            put("busy", true)
            put("tasks", JsonArray(listOf(boost("running"))))
            put(
                "background",
                json(
                    """{"active":true,"running":1,"rest":1,"total":1,"hasEntries":true,"agentsOnly":true,""" +
                        """"tone":"running","activity":"Layer 0 Coding Worker · Run unit tests","extra":["$COORD"]}""",
                ),
            )
        }
        awaitCore { runtime.conversations.current.tasks.list.any { it.running } }
        var opened = ""
        show(runtime) { opened = it }
        compose.onNodeWithText(Strings.chatLaneAgents(1)).assertExists()
        compose.onNodeWithText(Strings.chatLaneAgents(1)).performClick()
        compose.waitForIdle()
        compose.onNodeWithText("Zeta Boost Adapter").assertExists()
        compose.onNodeWithText(Strings.tasksStateRunning()).assertExists()
        compose.onNodeWithText("Layer 0 Coding Worker · Run unit tests").assertExists()
        compose.onNodeWithText("Zeta Boost Adapter").performClick()
        assertEquals("call_boost_1", opened)
        compose.onNodeWithText(Strings.chatStatusTabAgents(1)).performClick()
        compose.waitForIdle()
        // 展开态 AgentDock 与叠层 ComposerStatusSheet 均展示该进度文案，打开面板后语义树中应同见两处
        compose.onAllNodesWithText("Layer 0 Coding Worker · Run unit tests").assertCountEquals(2)

        transport.pushChat(conv, full = false, harness = Harnesses.AGY) {
            put("title", "Boost Calc Fix")
            put("busy", false)
            put("tasks", JsonArray(listOf(boost("completed"))))
            put(
                "background",
                json(
                    """{"active":false,"total":1,"hasEntries":true,"agentsOnly":true,"tone":"neutral","extra":["$COORD"]}""",
                ),
            )
        }
        awaitCore { runtime.conversations.current.tasks.list.none { it.running } }
        compose.waitForIdle()
        compose.onAllNodesWithText(Strings.chatLaneAgents(1)).assertCountEquals(0)
        compose.onNodeWithText("Zeta Boost Adapter").assertExists()
        compose.onNodeWithText(Strings.subagentsNoActive()).assertExists()
    }

    @Test
    fun permissionMenuSwitchesToAskEach() {
        val transport = InMemoryHubTransport().installDefaultConvHandlers()
        val runtime = Fixtures.readyRuntime(app, transport = transport)
        val conv = agyChat(runtime, transport)
        val modes = agyModesJson()
        fun pushMode(mode: String) {
            transport.pushChat(conv, full = false, harness = Harnesses.AGY) {
                put("title", "Boost Calc Fix")
                put(
                    "composer",
                    buildJsonObject {
                        put("mode", mode)
                        put("modes", modes)
                    },
                )
            }
        }
        transport.onCall("composer.mode") { params ->
            pushMode(params.str("value").orEmpty())
            InMemoryHubTransport.OK_REPLY
        }
        pushMode("auto")
        awaitCore { runtime.conversations.current.view.state.mode.shown == "auto" }
        show(runtime)
        compose
            .onNodeWithContentDescription(
                Strings.composerPermissionMode(permissionModeLabel("auto")),
            )
            .performClick()
        compose.onNodeWithText(permissionModeLabel("default")).performClick()
        assertEquals("default", transport.awaitCall("composer.mode").params.str("value"))
        awaitCore { runtime.conversations.current.view.state.mode.shown == "default" }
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
        const val INITIAL_ITEMS =
            """[{"kind":"user","id":"u1","text":"/boost fix calc"},""" +
                """{"kind":"answer","id":"a1","text":"Executing Delegation Routine (DeepCoder).","streaming":true}]"""
    }
}
