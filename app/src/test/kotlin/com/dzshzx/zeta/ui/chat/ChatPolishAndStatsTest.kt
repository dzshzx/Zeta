package com.dzshzx.zeta.ui.chat

import android.content.ClipboardManager
import android.content.Context
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.input.rememberTextFieldState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.luminance
import androidx.compose.ui.semantics.SemanticsActions
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.text.TextLayoutResult
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.AnswerItem
import com.dzshzx.zeta.core.DiffHunk
import com.dzshzx.zeta.core.DiffKind
import com.dzshzx.zeta.core.DiffLine
import com.dzshzx.zeta.core.FileDiff
import com.dzshzx.zeta.core.ToolLook
import com.dzshzx.zeta.core.ToolStatus
import com.dzshzx.zeta.core.ToolStep
import com.dzshzx.zeta.core.Turn
import com.dzshzx.zeta.core.UsageTurnView
import com.dzshzx.zeta.core.UsageView
import com.dzshzx.zeta.core.UserItem
import com.dzshzx.zeta.core.core
import com.dzshzx.zeta.core.userTurns
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.Fixtures
import com.dzshzx.zeta.ui.Fixtures.showChat
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.ProvideAppModules
import com.dzshzx.zeta.ui.components.miuix.FoldHeaderLevel
import com.dzshzx.zeta.ui.components.miuix.FoldHeaderRow
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import org.robolectric.annotation.GraphicsMode

@GraphicsMode(GraphicsMode.Mode.NATIVE)
class ChatPolishAndStatsTest : ComposeUiTest() {
    @Test
    fun diffCopyTextFormatsLinesAndHunks() {
        val diff =
            FileDiff(
                created = false,
                path = "src/Demo.kt",
                hunks =
                    listOf(
                        DiffHunk(
                            listOf(
                                DiffLine(DiffKind.Context, "val a = 1", 1, 1),
                                DiffLine(DiffKind.Removed, "val b = 2", 2, null),
                                DiffLine(DiffKind.Added, "val b = 3", null, 2),
                            ),
                        ),
                        DiffHunk(listOf(DiffLine(DiffKind.Added, "val c = 4", null, 10))),
                    ),
            )
        assertEquals(" val a = 1\n-val b = 2\n+val b = 3\n\n+val c = 4", diffCopyText(diff))
    }

    @Test
    fun usageTurnMappingAndStatsText() {
        val t1 = Turn(UserItem("u1", "一"), laterTurns = 2)
        val t2 = Turn(UserItem("u2", "二"), laterTurns = 1)
        val t3 = Turn(UserItem("u3", "三"), laterTurns = 0)
        val usage =
            UsageView(
                turnCount = 3,
                turns =
                    listOf(
                        UsageTurnView(n = 3, duration = "6 秒", ttft = "1.2 秒", speed = "42 tok/s"),
                        UsageTurnView(n = 2, duration = "4 秒"),
                        UsageTurnView(n = 1),
                    ),
            )
        assertEquals(3, usageTurnFor(t3, usage, turnCount = 3, busy = false, isLast = true)?.n)
        assertEquals(2, usageTurnFor(t2, usage, turnCount = 3, busy = false, isLast = false)?.n)
        assertEquals(1, usageTurnFor(t1, usage, turnCount = 3, busy = false, isLast = false)?.n)

        // 进行中的新轮次尚未写入 usage.turns，旧轮次按偏移 +1 对齐，末轮隐藏。
        val t1Busy = Turn(UserItem("u1", "一"), laterTurns = 3)
        val t3Busy = Turn(UserItem("u3", "三"), laterTurns = 1)
        val t4Busy = Turn(UserItem("u4", "四"), laterTurns = 0)
        assertNull(usageTurnFor(t4Busy, usage, turnCount = 4, busy = true, isLast = true))
        assertEquals(3, usageTurnFor(t3Busy, usage, turnCount = 4, busy = true, isLast = false)?.n)
        assertEquals(1, usageTurnFor(t1Busy, usage, turnCount = 4, busy = true, isLast = false)?.n)

        // 跳过早期历史但仅按末尾对齐时依然命中正确轮次。
        val earlierUsage =
            usage.copy(
                earlier = true,
                turnCount = 8,
                turns = listOf(UsageTurnView(n = 8, speed = "50 tok/s")),
            )
        assertEquals(
            8,
            usageTurnFor(t3, earlierUsage, turnCount = 3, busy = false, isLast = true)?.n,
        )
        assertEquals(
            8,
            usageTurnFor(t3Busy, earlierUsage, turnCount = 4, busy = true, isLast = false)?.n,
        )

        assertEquals("1.2 秒 · 42 tok/s", turnStatsText(usage.turns[0]))
        assertEquals("4 秒", turnStatsText(usage.turns[1]))
        assertEquals("", turnStatsText(usage.turns[2]))
    }

    @Test
    fun foldHeaderTitleHasStrongerContrastThanHintInLight() {
        assertFoldHeaderContrast(dark = false)
    }

    @Test
    fun foldHeaderTitleHasStrongerContrastThanHintInDark() {
        assertFoldHeaderContrast(dark = true)
    }

    private fun assertFoldHeaderContrast(dark: Boolean) {
        compose.setContent {
            ZetaTheme(darkTheme = dark) {
                FoldHeaderRow(
                    icon = MiuixSymbolIcons.Edit,
                    title = "MainTitle-$dark",
                    hint = "SubHint-$dark",
                    expanded = false,
                    onClick = {},
                    level = FoldHeaderLevel.Step,
                )
            }
        }
        val titleColor = resolvedTextColor("MainTitle-$dark")
        val hintColor = resolvedTextColor("SubHint-$dark")
        assertTrue(
            "dark=$dark 主标题透明度应高于副标题 ($titleColor vs $hintColor)",
            titleColor.alpha > hintColor.alpha,
        )
        if (dark) {
            assertTrue("深色模式下主标题应比副标题更亮", titleColor.luminance() >= hintColor.luminance())
        } else {
            assertTrue("浅色模式下主标题应比副标题更深", titleColor.luminance() <= hintColor.luminance())
        }
    }

    @Test
    fun fileChangeCardCopiesContentAndFallsBackToInPlaceExpand() {
        val lines = (1..15).map { DiffLine(DiffKind.Added, "line $it", newLine = it) }
        val diff =
            FileDiff(
                created = false,
                path = "src/Big.kt",
                numbered = true,
                hunks = listOf(DiffHunk(lines)),
            )
        val clipboard = app.getSystemService(Context.CLIPBOARD_SERVICE) as ClipboardManager

        val diffState = mutableStateOf(diff)
        compose.setContent {
            ZetaTheme(darkTheme = false) {
                CompositionLocalProvider(LocalFilePreviewHost provides null) {
                    FileChangeCard(diff = diffState.value, header = false)
                }
            }
        }

        val footerClickLabel =
            compose
                .onNodeWithText(Strings.chatViewFullDiff())
                .fetchSemanticsNode()
                .config[SemanticsActions.OnClick]
                .label
        assertEquals(Strings.chatExpand(), footerClickLabel)

        compose.onNodeWithText(Strings.chatCopyDiffContent()).performClick()
        val copied = clipboard.primaryClip?.getItemAt(0)?.text?.toString()
        assertEquals(diffCopyText(diff), copied)
        compose.onNodeWithText(Strings.commonCopied()).assertIsDisplayed()

        // 仅元数据变化且 hunks 内容未变时，已复制勾号不应被重置。
        compose.runOnUiThread { diffState.value = diff.copy(truncated = true, overwrite = true) }
        compose.waitForIdle()
        compose.onNodeWithText(Strings.commonCopied()).assertIsDisplayed()

        compose.onNodeWithText(Strings.chatOmittedLines(4)).assertIsDisplayed()
        compose.onNodeWithText(Strings.chatViewFullDiff()).performClick()
        compose.onNodeWithText("line 10", substring = true).assertIsDisplayed()
    }

    @Test
    fun rememberTurnStatsDoesNotShiftDuringRewindWithEarlierHistory() {
        val runtime = Fixtures.readyRuntime(app)
        val u1 = UserItem("u1", "一", roundLast = "a1")
        val a1 = AnswerItem("a1", "答一", streaming = false)
        val u2 = UserItem("u2", "二", roundLast = "a2")
        val a2 = AnswerItem("a2", "答二", streaming = false)
        val turns = TurnIndex(userTurns(listOf(u1, a1, u2, a2)))
        runtime.conversations.current.core {
            it.copy(
                busy = false,
                rewinding = true,
                usage =
                    UsageView(
                        earlier = true,
                        turnCount = 8,
                        turns =
                            listOf(
                                UsageTurnView(n = 8, duration = "8 秒"),
                                UsageTurnView(n = 7, duration = "7 秒"),
                            ),
                    ),
            )
        }
        var firstStats: String? = null
        var secondStats: String? = null
        compose.setContent {
            firstStats = rememberTurnStats("a1", turns, runtime.conversations.current)
            secondStats = rememberTurnStats("a2", turns, runtime.conversations.current)
        }
        compose.waitForIdle()
        assertEquals("7 秒", firstStats)
        assertEquals("8 秒", secondStats)
    }

    @Test
    fun usageDialogOpensWhileFindBarActive() {
        val runtime =
            Fixtures.readyRuntime(app).also {
                it.showChat(
                    "统计弹窗测试",
                    listOf(
                        UserItem("u1", "你好", roundLast = "a1"),
                        AnswerItem("a1", "世界", streaming = false),
                    ),
                )
            }
        runtime.conversations.current.core {
            it.copy(
                usage =
                    UsageView(
                        turnCount = 1,
                        turns =
                            listOf(
                                UsageTurnView(
                                    n = 1,
                                    duration = "3 秒",
                                    ttft = "0.8 秒",
                                    speed = "40 tok/s",
                                ),
                            ),
                    ),
            )
        }
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    ChatScreen(onOpenPane = {}, onOpenSettings = {})
                }
            }
        }
        compose.waitForIdle()

        compose.tapNode(compose.onNodeWithContentDescription(Strings.componentsMore()))
        compose.tap(Strings.chatFindInChat())
        compose.onNodeWithContentDescription(Strings.chatCloseFind()).assertIsDisplayed()

        compose.tap("0.8 秒 · 40 tok/s")
        compose.onNodeWithText(Strings.composerUsageTitle()).assertIsDisplayed()
        compose.onNodeWithContentDescription(Strings.chatCloseFind()).assertExists()
    }

    @Test
    fun composerActionRowDynamicSecondaryToolsAndWidthThresholds() {
        val widthState = mutableStateOf(240.dp)
        val secondaryCount = mutableStateOf(1)
        var secComposed = false
        compose.setContent {
            ZetaTheme {
                val draft = rememberTextFieldState()
                val secondary: List<@Composable () -> Unit> =
                    List(secondaryCount.value) { i ->
                        {
                            if (i == 0) {
                                DisposableEffect(Unit) {
                                    secComposed = true
                                    onDispose { secComposed = false }
                                }
                            }
                            BarButton("sec-$i", onClick = {}) {}
                        }
                    }
                Box(Modifier.width(widthState.value)) {
                    Composer(
                        state = draft,
                        busy = false,
                        enabled = true,
                        attachments = emptyList(),
                        files = emptyList(),
                        onPickImages = {},
                        onTakePhoto = {},
                        onPickFiles = {},
                        onEnterPath = {},
                        onOpenPrompts = {},
                        onRemoveAttachment = {},
                        onRemoveFile = {},
                        onSend = {},
                        onStop = {},
                        tools = {
                            repeat(4) { i -> BarButton("primary-$i", onClick = {}) {} }
                        },
                        secondaryTools = secondary,
                    )
                }
            }
        }
        // 首帧直接处于窄屏时，次要工具不应被 subcompose
        compose.waitForIdle()
        assertFalse(secComposed)
        compose.onNodeWithContentDescription("sec-0").assertDoesNotExist()

        // 切到宽屏（7 键可放下）：次要工具进入组合树
        compose.runOnUiThread { widthState.value = 300.dp }
        compose.waitForIdle()
        assertTrue(secComposed)
        compose.onNodeWithContentDescription("sec-0").assertExists()

        // 宽屏下动态增加次要工具至 2 个（8 键放不下）：整组次要工具退出组合树
        compose.runOnUiThread { secondaryCount.value = 2 }
        compose.waitForIdle()
        assertFalse(secComposed)
        compose.onNodeWithContentDescription("sec-0").assertDoesNotExist()
        compose.onNodeWithContentDescription("sec-1").assertDoesNotExist()

        // 动态减回 1 个：立刻恢复显示
        compose.runOnUiThread { secondaryCount.value = 1 }
        compose.waitForIdle()
        assertTrue(secComposed)
        compose.onNodeWithContentDescription("sec-0").assertExists()

        // 动态清零后切窄屏再恢复宽屏并加回次要工具：无滞留状态
        compose.runOnUiThread {
            secondaryCount.value = 0
            widthState.value = 240.dp
        }
        compose.waitForIdle()
        assertFalse(secComposed)
        compose.onNodeWithContentDescription("sec-0").assertDoesNotExist()

        compose.runOnUiThread {
            widthState.value = 300.dp
            secondaryCount.value = 1
        }
        compose.waitForIdle()
        assertTrue(secComposed)
        compose.onNodeWithContentDescription("sec-0").assertExists()
    }

    @Test
    fun composerActionRowKeepsToolStateAcrossWidthChange() {
        val widthState = mutableStateOf(300.dp)
        compose.setContent {
            ZetaTheme {
                val draft = rememberTextFieldState()
                Box(Modifier.width(widthState.value)) {
                    Composer(
                        state = draft,
                        busy = false,
                        enabled = true,
                        attachments = emptyList(),
                        files = emptyList(),
                        onPickImages = {},
                        onTakePhoto = {},
                        onPickFiles = {},
                        onEnterPath = {},
                        onOpenPrompts = {},
                        onRemoveAttachment = {},
                        onRemoveFile = {},
                        onSend = {},
                        onStop = {},
                        tools = {
                            var taps by remember { mutableStateOf(0) }
                            BarButton("taps-$taps", onClick = { taps += 1 }) {}
                            repeat(3) { i -> BarButton("tool-$i", onClick = {}) {} }
                        },
                        secondaryTools = listOf { BarButton("cpu-optional", onClick = {}) {} },
                    )
                }
            }
        }
        compose.waitForIdle()
        compose.onNodeWithContentDescription("cpu-optional").assertExists()
        compose.onNodeWithContentDescription("taps-0").performClick()
        compose.onNodeWithContentDescription("taps-1").assertExists()

        compose.runOnUiThread { widthState.value = 240.dp }
        compose.waitForIdle()
        compose.onNodeWithContentDescription("cpu-optional").assertDoesNotExist()
        compose.onNodeWithContentDescription("taps-1").assertExists()

        compose.runOnUiThread { widthState.value = 300.dp }
        compose.waitForIdle()
        compose.onNodeWithContentDescription("cpu-optional").assertExists()
        compose.onNodeWithContentDescription("taps-1").assertExists()
    }

    @Test
    fun composerActionRowHandlesUnboundedWidth() {
        compose.setContent {
            ZetaTheme {
                val draft = rememberTextFieldState()
                Box(Modifier.horizontalScroll(rememberScrollState())) {
                    Composer(
                        state = draft,
                        busy = false,
                        enabled = true,
                        attachments = emptyList(),
                        files = emptyList(),
                        onPickImages = {},
                        onTakePhoto = {},
                        onPickFiles = {},
                        onEnterPath = {},
                        onOpenPrompts = {},
                        onRemoveAttachment = {},
                        onRemoveFile = {},
                        onSend = {},
                        onStop = {},
                        tools = {
                            BarButton("unbounded-tool", onClick = {}) {}
                        },
                        secondaryTools =
                            listOf { BarButton("unbounded-secondary", onClick = {}) {} },
                    )
                }
            }
        }
        compose.waitForIdle()
        compose.onNodeWithContentDescription("unbounded-tool").assertExists()
        compose.onNodeWithContentDescription("unbounded-secondary").assertExists()
    }

    @Test
    fun exitCodePillAndTurnStatsPillRenderProperly() {
        val failedCmd =
            ToolStep(
                id = "c1",
                name = "Bash",
                input = null,
                status = ToolStatus.Failed,
                result = "Exit code 2",
                look = ToolLook(icon = "terminal", title = "Run tests", act = "run", exitCode = 2),
            )
        val okCmd =
            ToolStep(
                id = "c2",
                name = "Bash",
                input = null,
                status = ToolStatus.Success,
                result = "ok",
                look = ToolLook(icon = "terminal", title = "Run ok", act = "run"),
            )
        var clicked = false

        compose.setContent {
            ZetaTheme(darkTheme = false) {
                Column {
                    ToolStatusTrail(failedCmd, StepPlace.Timeline)
                    ToolStatusTrail(okCmd, StepPlace.Timeline)
                    TurnStatsPill(text = "1.2 秒 · 42 tok/s", onClick = { clicked = true })
                }
            }
        }

        compose.onNodeWithText(Strings.chatExitCode(2)).assertIsDisplayed()
        compose.onNodeWithText("1.2 秒 · 42 tok/s").performClick()
        assertTrue("点击统计胶囊应触发回调", clicked)
    }

    private fun resolvedTextColor(text: String) =
        mutableListOf<TextLayoutResult>().run {
            check(
                compose
                    .onNodeWithText(text, useUnmergedTree = true)
                    .fetchSemanticsNode()
                    .config[SemanticsActions.GetTextLayoutResult]
                    .action
                    ?.invoke(this) == true,
            )
            first().layoutInput.style.color
        }
}
