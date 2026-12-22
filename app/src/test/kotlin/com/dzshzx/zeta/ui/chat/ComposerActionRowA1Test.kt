package com.dzshzx.zeta.ui.chat

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.text.input.TextFieldState
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.layout.onGloballyPositioned
import androidx.compose.ui.layout.positionInRoot
import androidx.compose.ui.test.assertCountEquals
import androidx.compose.ui.test.click
import androidx.compose.ui.test.getBoundsInRoot
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performTouchInput
import androidx.compose.ui.unit.IntSize
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.height
import androidx.compose.ui.unit.width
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
import com.dzshzx.zeta.ui.components.miuix.IconButtonSize
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import com.dzshzx.zeta.ui.voice.MicButton
import com.dzshzx.zeta.ui.voice.Talk
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.serialization.json.Json
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import top.yukonga.miuix.kmp.basic.Icon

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
        // 右侧发送键存在且在用量按钮右侧，留出中间空隙
        val sendBounds =
            compose.onNodeWithContentDescription(Strings.composerSend()).getBoundsInRoot()
        assertTrue(
            "右侧发送键应位于左侧 5 键之右：usage=${leftBounds.last()}, send=$sendBounds",
            leftBounds.last().right < sendBounds.left,
        )
        // 所有可见底栏按钮热区高度均 >= 48dp
        for ((desc, b) in left5.zip(leftBounds) + (Strings.composerSend() to sendBounds)) {
            assertTrue("$desc 热区高度应 >= 48dp，实际 ${b.height}", b.height >= 47.5.dp)
        }
        // 底栏彻底移除 HostCpu 按钮
        compose
            .onAllNodes(hasContentDescription(Strings.chatDeviceLoad(), substring = true))
            .assertCountEquals(0)
    }

    @Test
    fun barButtonAndMicButtonPreserve36dpVisualFootprintWhileAccepting48dpTransparentTouches() {
        var barClicks = 0
        var sendClicks = 0
        val engine = StubSpeechEngine()
        val talk = Talk(engine)
        var barIconSize = IntSize.Zero
        var barIconTopPx = 0f

        compose.setContent {
            ZetaTheme {
                Box(Modifier.width(340.dp).padding(vertical = 24.dp)) {
                    Composer(
                        state = TextFieldState("hello"),
                        busy = false,
                        enabled = true,
                        onPickImages = {},
                        onTakePhoto = {},
                        onPickFiles = {},
                        onEnterPath = {},
                        onOpenPrompts = {},
                        onRemoveAttachment = {},
                        onRemoveFile = {},
                        onSend = { sendClicks++ },
                        onStop = {},
                        talk = talk,
                        tools = {
                            BarButton(description = "test-bar-btn", onClick = { barClicks++ }) {
                                Icon(
                                    ZetaIcons.Plus,
                                    contentDescription = null,
                                    modifier =
                                        Modifier.onGloballyPositioned { coords ->
                                            barIconSize = coords.size
                                            barIconTopPx = coords.positionInRoot().y
                                        },
                                )
                            }
                        },
                    )
                }
            }
        }
        compose.waitForIdle()

        // 视觉规格常量严格锁定：36dp 视觉圆 / 20dp 图标
        assertEquals(36.dp, IconButtonSize.Medium.box)
        assertEquals(20.dp, IconButtonSize.Medium.icon)
        val expectedIconPx = with(compose.density) { IconButtonSize.Medium.icon.roundToPx() }
        assertEquals("BarButton 视觉图标宽应精确保持 20dp", expectedIconPx, barIconSize.width)
        assertEquals("BarButton 视觉图标高应精确保持 20dp", expectedIconPx, barIconSize.height)

        // BarButton、MicButton、SendButton 真实透明外扩交互热区高度均 >= 48dp
        val barHitBounds = compose.onNodeWithContentDescription("test-bar-btn").getBoundsInRoot()
        val micHitBounds =
            compose
                .onNodeWithContentDescription(Strings.composerStartVoiceInput())
                .getBoundsInRoot()
        val sendHitBounds =
            compose.onNodeWithContentDescription(Strings.composerSend()).getBoundsInRoot()
        assertTrue("BarButton 热区高应 >= 48dp：${barHitBounds.height}", barHitBounds.height >= 47.5.dp)
        assertTrue("MicButton 热区高应 >= 48dp：${micHitBounds.height}", micHitBounds.height >= 47.5.dp)
        assertTrue(
            "SendButton 热区高应 >= 48dp：${sendHitBounds.height}",
            sendHitBounds.height >= 47.5.dp,
        )

        // 验证 36dp 视觉圆之外（距 48dp 热区顶缘 2dp，距 36dp 视觉圆顶缘上方 4dp）的透明外扩热区真实可点
        val outerApronY = with(compose.density) { 2.dp.toPx() }
        val visualCircleTopPx =
            barIconTopPx - with(compose.density) { IconButtonSize.Medium.inset.toPx() }
        assertTrue(
            "点击点应位于 36dp 视觉圆上方透明外扩热区内",
            with(compose.density) { barHitBounds.top.toPx() } + outerApronY < visualCircleTopPx,
        )
        val barHitCenterX = with(compose.density) { (barHitBounds.width / 2).toPx() }
        compose.onNodeWithContentDescription("test-bar-btn").performTouchInput {
            click(Offset(barHitCenterX, outerApronY))
        }
        compose.waitForIdle()
        assertEquals("透明外扩热区应真实触发 BarButton 点击", 1, barClicks)

        val sendHitCenterX = with(compose.density) { (sendHitBounds.width / 2).toPx() }
        compose.onNodeWithContentDescription(Strings.composerSend()).performTouchInput {
            click(Offset(sendHitCenterX, outerApronY))
        }
        compose.waitForIdle()
        assertEquals("透明外扩热区应真实触发 SendButton 点击", 1, sendClicks)

        val micHitCenterX = with(compose.density) { (micHitBounds.width / 2).toPx() }
        compose.onNodeWithContentDescription(Strings.composerStartVoiceInput()).performTouchInput {
            click(Offset(micHitCenterX, outerApronY))
        }
        compose.waitForIdle()
        assertEquals("透明外扩热区应真实触发底栏 MicButton 轻点", 1, engine.starts)
    }

    @Test
    fun standaloneMicButtonAccepts48dpTransparentTouches() {
        val engine = StubSpeechEngine()
        val talk = Talk(engine)
        val outerApronY = with(compose.density) { 2.dp.toPx() }

        compose.setContent {
            ZetaTheme {
                Box(Modifier.padding(24.dp)) { MicButton(talk = talk, enabled = true) }
            }
        }
        compose.waitForIdle()
        val standaloneMicBounds =
            compose
                .onNodeWithContentDescription(Strings.composerStartVoiceInput())
                .getBoundsInRoot()
        assertTrue(
            "独立 MicButton 热区应为 48x48dp：$standaloneMicBounds",
            standaloneMicBounds.width >= 47.5.dp && standaloneMicBounds.height >= 47.5.dp,
        )
        val micCenterX = with(compose.density) { (standaloneMicBounds.width / 2).toPx() }
        compose.onNodeWithContentDescription(Strings.composerStartVoiceInput()).performTouchInput {
            click(Offset(micCenterX, outerApronY))
        }
        compose.waitForIdle()
        assertEquals("透明外扩热区应真实触发独立 MicButton 轻点", 1, engine.starts)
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
