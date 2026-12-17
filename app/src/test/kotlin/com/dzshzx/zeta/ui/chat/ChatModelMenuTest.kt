package com.dzshzx.zeta.ui.chat

import androidx.compose.ui.test.assertCountEquals
import androidx.compose.ui.test.getBoundsInRoot
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.isSelected
import androidx.compose.ui.test.onAllNodesWithContentDescription
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.Backends
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.ReportedComposerModelMenu
import com.dzshzx.zeta.core.ReportedModelChoices
import com.dzshzx.zeta.core.UserItem
import com.dzshzx.zeta.core.awaitCore
import com.dzshzx.zeta.core.conv.ComposerModelChoice
import com.dzshzx.zeta.core.conv.ComposerModelMenu
import com.dzshzx.zeta.core.conv.TurnActivity
import com.dzshzx.zeta.core.core
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.core.hub.wire.ComposerChoiceWire
import com.dzshzx.zeta.core.hub.wire.ComposerModelMenuWire
import com.dzshzx.zeta.core.hub.wire.ComposerWire
import com.dzshzx.zeta.core.hub.wire.HubWireJson
import com.dzshzx.zeta.core.str
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.Fixtures
import com.dzshzx.zeta.ui.Fixtures.showChat
import com.dzshzx.zeta.ui.TestNow
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.ProvideAppModules
import kotlinx.serialization.json.put
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

class ChatModelMenuTest : ComposeUiTest() {
    private fun composerJson(menu: ComposerModelMenu) =
        HubWireJson.encodeObject(
            ComposerWire.serializer(),
            ComposerWire(
                model =
                    ComposerModelMenuWire(
                        available = menu.available,
                        canOpen = menu.canOpen,
                        chosen = menu.chosen,
                        chosenName = menu.chosenName,
                        latest = menu.latest.map { ComposerChoiceWire(it.value, it.name) },
                        older = menu.older.map { ComposerChoiceWire(it.value, it.name) },
                    ),
            ),
        )

    @Test
    fun choosingAnOlderModel() {
        val transport = InMemoryHubTransport().installDefaultConvHandlers()
        val runtime = Fixtures.readyRuntime(app, transport = transport)
        runtime.deviceSettings.updateModelChoices(Backends.LOCAL, ReportedModelChoices)
        val conversation = runtime.conversations.current
        conversation.prepare()
        transport.awaitCall("new")
        runtime.bridge.flush()
        val conv = runtime.bridge.convIdOf(conversation)!!
        transport.onCall("composer.model") { params ->
            val value = params.str("value").orEmpty()
            val name = ReportedModelChoices.models.firstOrNull { it.value == value }?.label ?: value
            val updated = ReportedComposerModelMenu.copy(chosen = value, chosenName = name)
            transport.pushChat(conv, full = false) {
                put("chosen_model", value)
                put("composer", composerJson(updated))
            }
            InMemoryHubTransport.OK_REPLY
        }
        transport.pushChat(conv, full = true) {
            put("can_switch_harness", true)
            put("composer", composerJson(ReportedComposerModelMenu))
        }
        awaitCore { conversation.view.state.composerModel.latest.isNotEmpty() }
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    ChatScreen(
                        onOpenPane = {},
                        onOpenSettings = {},
                        onOpenInstall = {},
                        onOpenLogin = {},
                    )
                }
            }
        }
        // 空态胶囊仅显示并切换 Agent，不含模型名与模型选项
        compose.onNodeWithText(Harnesses.title(Harnesses.CLAUDE)).assertExists()
        compose.tap(Harnesses.title(Harnesses.CLAUDE))
        compose.onNodeWithText(Harnesses.title(Harnesses.AGY)).assertExists()
        assertTrue(
            "Agent 胶囊菜单不应混入模型选项",
            compose.onAllNodesWithText(Strings.settingsModelMore()).fetchSemanticsNodes().isEmpty(),
        )
        compose.runOnUiThread { compose.activity.onBackPressedDispatcher.onBackPressed() }
        compose.waitForIdle()

        // 模型选择在底部聊天浮岛中，且不混入 Agent 选项
        compose
            .onNodeWithContentDescription(Strings.composerModelDescription("Opus 5.5"))
            .performClick()
        compose.waitForIdle()
        assertTrue(
            "底栏模型菜单不应混入 Agent 选项",
            compose
                .onAllNodesWithText(Harnesses.title(Harnesses.AGY))
                .fetchSemanticsNodes()
                .isEmpty(),
        )
        compose.tap(Strings.settingsModelMore())
        compose.tap("Opus 4.7")
        assertEquals("claude-opus-4-7", transport.awaitCall("composer.model").params.str("value"))
        awaitCore { runtime.conversations.current.model == "claude-opus-4-7" }
        compose.waitForIdle()
        assertTrue(
            "底栏模型按钮换成 Opus 4.7",
            runCatching {
                compose
                    .onNodeWithContentDescription(Strings.composerModelDescription("Opus 4.7"))
                    .fetchSemanticsNode()
            }
                .isSuccess,
        )
        assertTrue("菜单收起了", compose.onAllNodesWithText("Opus 4.6").fetchSemanticsNodes().isEmpty())
    }

    @Test
    fun bottomBarModelMenuStaysAboveBottomBar() {
        val transport = InMemoryHubTransport().installDefaultConvHandlers()
        val runtime = Fixtures.readyRuntime(app, transport = transport)
        runtime.deviceSettings.updateModelChoices(Backends.LOCAL, ReportedModelChoices)
        val conversation = runtime.conversations.current
        conversation.prepare()
        transport.awaitCall("new")
        runtime.bridge.flush()
        val conv = runtime.bridge.convIdOf(conversation)!!
        transport.pushChat(conv, full = true) {
            put(
                "items",
                fullItemsChange(
                    """[{"kind":"user","id":"u1","text":"hi"},""" +
                        """{"kind":"answer","id":"a1","text":"hello"}]""",
                ),
            )
        }
        awaitCore { conversation.items.size == 2 }
        val manyModels = (1..24).map { idx -> ComposerModelChoice("m-$idx", "Model Choice $idx") }
        conversation.core {
            it.copy(
                title = "长菜单测试",
                composerModel =
                    ComposerModelMenu(
                        available = true,
                        canOpen = true,
                        chosen = "m-1",
                        chosenName = "Model Choice 1",
                        latest = manyModels,
                    ),
            )
        }
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    ChatScreen(
                        onOpenPane = {},
                        onOpenSettings = {},
                        onOpenInstall = {},
                        onOpenLogin = {},
                    )
                }
            }
        }
        compose.waitForIdle()
        compose.tap("长菜单测试")
        assertTrue(
            "点顶栏标题不应弹出模型菜单",
            compose
                .onAllNodes(hasText("Model Choice 2") and IsPlaced)
                .fetchSemanticsNodes()
                .isEmpty(),
        )
        val button =
            compose.onNodeWithContentDescription(Strings.composerModelDescription("Model Choice 1"))
        val buttonBounds = button.getBoundsInRoot()
        button.performClick()
        compose.waitForIdle()
        val firstItem =
            compose
                .onNode(hasText("Model Choice 1") and isSelected() and IsPlaced)
                .getBoundsInRoot()
        assertTrue("菜单第一项应可见：top=${firstItem.top}", firstItem.top >= 0.dp)
        val visibleItems =
            compose
                .onAllNodes(hasText("Model Choice ", substring = true) and IsPlaced)
                .fetchSemanticsNodes()
        assertTrue("菜单里应有可见选项", visibleItems.isNotEmpty())
        val lowestBottom = visibleItems.maxOf { it.boundsInRoot.bottom }
        val buttonBottomPx = with(compose.density) { buttonBounds.bottom.toPx() }
        assertTrue(
            "菜单可见项不应低于模型按钮底边：$lowestBottom <= $buttonBottomPx",
            lowestBottom <= buttonBottomPx,
        )
    }

    @Test
    fun headerIsInfoOnlyWhileBusy() {
        val runtime = Fixtures.readyRuntime(app)
        runtime.showChat("", listOf(UserItem("u1", "开始排查")))
        val conv = runtime.conversations.current
        conv.core {
            it.copy(
                title = "新对话",
                untitled = true,
                busy = true,
                turnActivity =
                    TurnActivity(
                        kind = "tool",
                        prominent = true,
                        text = "正在运行探针",
                        startedAt = TestNow - 12_000L,
                    ),
                composerModel = ReportedComposerModelMenu,
            )
        }
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    ChatScreen(
                        onOpenPane = {},
                        onOpenSettings = {},
                        onOpenInstall = {},
                        onOpenLogin = {},
                    )
                }
            }
        }
        compose.waitForIdle()
        val header = "${Harnesses.shortTitle(conv.harness)} · ${conv.shownModelName}"
        compose.onNodeWithText(header).assertExists()
        compose.onAllNodesWithText("新对话").assertCountEquals(0)
        for (target in listOf("正在运行探针", header)) {
            compose.onNodeWithText(target).performClick()
            compose.waitForIdle()
            assertTrue(
                "点顶栏「$target」不应弹出模型菜单",
                compose
                    .onAllNodesWithText(Strings.settingsModelMore())
                    .fetchSemanticsNodes()
                    .isEmpty(),
            )
        }
        compose.onAllNodesWithContentDescription(Strings.chatSwitchAgent()).assertCountEquals(0)

        compose
            .onNodeWithContentDescription(Strings.composerModelDescription(conv.shownModelName))
            .performClick()
        compose.waitForIdle()
        compose.onNodeWithText(Strings.settingsModelMore()).assertExists()
    }
}
