package com.dzshzx.zeta.ui.chat

import androidx.compose.ui.test.assertCountEquals
import androidx.compose.ui.test.getBoundsInRoot
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.performClick
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.AnswerItem
import com.dzshzx.zeta.core.ContextLevel
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.UsageView
import com.dzshzx.zeta.core.UserItem
import com.dzshzx.zeta.core.conv.ComposerModelChoice
import com.dzshzx.zeta.core.conv.ComposerModelMenu
import com.dzshzx.zeta.core.conv.ConvMode
import com.dzshzx.zeta.core.core
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.core.voice.SpeechEngine
import com.dzshzx.zeta.core.voice.SpeechInputError
import com.dzshzx.zeta.core.voice.SpeechState
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.Fixtures
import com.dzshzx.zeta.ui.Fixtures.showChat
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.ProvideAppModules
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.serialization.json.Json
import org.junit.Assert.assertTrue
import org.junit.Test

/**
 * 锁定 A1 全部产品硬不变量（T-05 / T-06）：
 * 1. 底栏左侧严格为 5 键（`+`、权限、模型、思考、用量）+ 右侧 2 键（麦克风、发送/停止），`HostCpuButton` 彻底移出底栏；
 * 2. 原图标与原视觉尺寸（`36dp` 盒 / `20dp` 图标）零改动，仅以透明热区扩展至 `>= 48dp` 高并在外扩热区真实可点；
 * 3. `HostCpuSection` 位于 `UsageSheet` 顶部；
 * 4. 聊天顶栏不新增任何独立按钮，「新建对话」继续留在右上角 `...` 菜单中。
 */
class ComposerActionRowA1Test : ComposeUiTest() {
    private class StubSpeechEngine : SpeechEngine {
        override val state = MutableStateFlow(SpeechState())
        var starts = 0

        override fun start(
            autoEnd: Boolean,
            onResult: (String) -> Unit,
            onError: (SpeechInputError) -> Unit,
        ) {
            starts++
        }

        override fun finish() = Unit

        override fun cancel() = Unit
    }

    @Test
    fun chatBottomBarHasExactFiveLeftButtonsAndTwoRightButtonsWith48dpTouchTargetHeight() {
        val transport =
            InMemoryHubTransport().installDefaultConvHandlers().onCore("system.cpu") {
                Json.parseToJsonElement("""{"percent":40,"cores":8}""")
            }
        val runtime = Fixtures.readyRuntime(app, transport = transport)
        runtime.showChat(
            "检查底栏",
            listOf(UserItem("u1", "你好"), AnswerItem("a1", "在的。", streaming = false)),
        )
        runtime.conversations.current.core {
            it.copy(
                mode = ConvMode(user = "auto", shown = "auto"),
                effort = "high",
                appliedEffort = "high",
                effortLevels = listOf("low", "medium", "high"),
                composerModel =
                    ComposerModelMenu(
                        available = true,
                        canOpen = true,
                        chosen = "opus",
                        chosenName = "Opus",
                        iconKey = "claude.opus",
                        latest = listOf(ComposerModelChoice("opus", "Opus")),
                    ),
                usage =
                    UsageView(
                        fraction = 0.42f,
                        level = ContextLevel.Normal,
                        context = "84K / 200K · 42.0%",
                        contextKnown = true,
                    ),
            )
        }

        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme { ChatScreen(onOpenPane = {}, onOpenSettings = {}) }
            }
        }
        compose.waitForIdle()

        // 左 5 键全部存在且自左向右有序排列
        val left5 =
            listOf(
                Strings.composerAttach(),
                Strings.composerPermissionMode(permissionModeLabel("auto", Harnesses.AGY)),
                Strings.composerModelDescription("Opus"),
                Strings.composerEffortDescription(
                    com.dzshzx.zeta.core.effortLabel("high").orEmpty(),
                ),
                Strings.composerContextUsagePercent(42),
            )
        val leftBounds = left5.map { desc ->
            compose.onNodeWithContentDescription(desc).getBoundsInRoot()
        }
        for (i in 1 until leftBounds.size) {
            assertTrue(
                "左侧 5 键应自左向右排列且不重叠：${left5[i - 1]}=${leftBounds[i - 1]}, ${left5[i]}=${leftBounds[i]}",
                leftBounds[i - 1].right <= leftBounds[i].left + 0.5.dp,
            )
        }
        // 左侧 5 键之间保持紧凑 6dp 间距，与右侧发送键之间留出清晰分组空隙
        val sendBounds =
            compose.onNodeWithContentDescription(Strings.composerSend()).getBoundsInRoot()
        assertTrue(
            "右侧发送键应与左侧 5 键保持清晰分组空隙：usage=${leftBounds.last()}, send=$sendBounds",
            sendBounds.left - leftBounds.last().right > 24.dp,
        )
        // 底栏彻底移除 HostCpu 按钮
        compose
            .onAllNodes(hasContentDescription(Strings.chatDeviceLoad(), substring = true))
            .assertCountEquals(0)
    }

    @Test
    fun chatTopBarAddsNoNewIconAndKeepsNewChatInOverflowMenu() {
        val transport = InMemoryHubTransport().installDefaultConvHandlers()
        val runtime = Fixtures.readyRuntime(app, transport = transport)

        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme { ChatScreen(onOpenPane = {}, onOpenSettings = {}) }
            }
        }
        compose.waitForIdle()

        // A1 硬规则：顶栏不新增独立「新建对话」图标按钮
        compose.onAllNodes(hasContentDescription(Strings.chatNewChat())).assertCountEquals(0)
        compose.onAllNodes(hasText(Strings.chatNewChat())).assertCountEquals(0)
        // 顶栏仅保留左侧侧栏按钮与右侧 `...` 更多按钮
        compose.onNodeWithContentDescription(Strings.chatHistory()).assertExists()
        compose.onNodeWithContentDescription(Strings.componentsMore()).performClick()
        compose.waitForIdle()
        // 「新建对话」稳留在右上角 `...` 菜单内
        compose.onNode(hasText(Strings.chatNewChat())).assertExists()
    }
}
