package com.dzshzx.zeta.ui.chat

import android.content.ClipboardManager
import android.content.Context
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.size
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
import androidx.compose.ui.test.assertHasNoClickAction
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.getUnclippedBoundsInRoot
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.text.TextLayoutResult
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.height
import com.dzshzx.zeta.core.AnswerItem
import com.dzshzx.zeta.core.DiffHunk
import com.dzshzx.zeta.core.DiffKind
import com.dzshzx.zeta.core.DiffLine
import com.dzshzx.zeta.core.FileDiff
import com.dzshzx.zeta.core.NoticeItem
import com.dzshzx.zeta.core.ToolLook
import com.dzshzx.zeta.core.ToolStatus
import com.dzshzx.zeta.core.ToolStep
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
import com.dzshzx.zeta.ui.components.miuix.AnchoredCardPopup
import com.dzshzx.zeta.ui.components.miuix.FoldHeaderLevel
import com.dzshzx.zeta.ui.components.miuix.FoldHeaderRow
import com.dzshzx.zeta.ui.components.miuix.LocalInPanelSurface
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import org.robolectric.annotation.GraphicsMode
import top.yukonga.miuix.kmp.basic.Scaffold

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
    fun rememberTurnStatsReadsHubPreformattedMapByStableIdWithoutOffset() {
        val runtime = Fixtures.readyRuntime(app)
        // Codex 截断历史 + 在途新轮：各轮带稳定 turnId，中枢已排除在途轮并按稳定标识下发预格式化文本。
        val items =
            listOf(
                UserItem("h1", "一", turnId = "codex-t7", roundLast = "a1"),
                AnswerItem("a1", "答一", streaming = false),
                UserItem("h2", "无用量命令", turnId = "codex-t-zero", roundLast = "a2"),
                AnswerItem("a2", "答二", streaming = false),
                UserItem("h3", "三", turnId = "codex-t8", roundLast = "a3"),
                AnswerItem("a3", "答三", streaming = false),
                UserItem("u4", "在途四", turnId = "codex-t9", roundLast = "a4"),
                AnswerItem("a4", "生成中", streaming = true),
            )
        val turns = TurnIndex(userTurns(items))
        runtime.conversations.current.core {
            it.copy(
                busy = true,
                usage =
                    UsageView(
                        earlier = true,
                        turnCount = 9,
                        turnStats =
                            mapOf(
                                "codex-t7" to "4 秒",
                                "codex-t8" to "1.2 秒 · 42 tok/s",
                            ),
                    ),
            )
        }
        var s1: String? = null
        var s2: String? = null
        var s3: String? = null
        var s4: String? = null
        compose.setContent {
            s1 = rememberTurnStatsData("a1", turns, runtime.conversations.current)?.text
            s2 = rememberTurnStatsData("a2", turns, runtime.conversations.current)?.text
            s3 = rememberTurnStatsData("a3", turns, runtime.conversations.current)?.text
            s4 = rememberTurnStatsData("a4", turns, runtime.conversations.current)?.text
        }
        compose.waitForIdle()
        assertEquals("4 秒", s1)
        assertNull(s2)
        assertEquals("1.2 秒 · 42 tok/s", s3)
        assertNull(s4)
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
                Column {
                    FoldHeaderRow(
                        icon = MiuixSymbolIcons.Edit,
                        title = "MainTitle-$dark",
                        hint = "SubHint-$dark",
                        expanded = false,
                        onClick = {},
                        level = FoldHeaderLevel.Step,
                    )
                    FoldHeaderRow(
                        icon = MiuixSymbolIcons.Edit,
                        title = "ActiveTitle-$dark",
                        hint = "ActiveHint-$dark",
                        expanded = false,
                        onClick = {},
                        level = FoldHeaderLevel.Step,
                        active = true,
                    )
                }
            }
        }
        val titleColor = resolvedTextColor("MainTitle-$dark")
        val hintColor = resolvedTextColor("SubHint-$dark")
        val activeTitleColor = resolvedTextColor("ActiveTitle-$dark")
        assertTrue(
            "dark=$dark 已完成主标题应保持退后柔灰 ($titleColor)",
            titleColor.alpha < 0.65f,
        )
        assertTrue(
            "dark=$dark 运行中主标题对比度应高于已完成主标题 ($activeTitleColor vs $titleColor)",
            activeTitleColor.alpha > titleColor.alpha,
        )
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
                    FileChangeCard(diff = diffState.value)
                }
            }
        }

        // 无预览宿主时（如数字助理浮窗）统一走中性灰 FoldToggleRow 原位展开，不出现「查看完整 Diff」蓝字；
        // 省略行数标注落在中缝纯视觉分割条，不再重复塞进底栏。
        compose.onNodeWithText(Strings.chatViewFullDiff()).assertDoesNotExist()
        compose.onNodeWithText(Strings.chatExpand()).assertIsDisplayed()
        compose
            .onNodeWithText(Strings.chatOmittedLines(4))
            .assertIsDisplayed()
            .assertHasNoClickAction()
        val collapsedColor = resolvedTextColor(Strings.chatExpand())
        val collapsedHeight =
            compose.onNodeWithText(Strings.chatExpand()).getUnclippedBoundsInRoot().height
        assertTrue("折叠底栏高度应不低于 40dp：actual=$collapsedHeight", collapsedHeight >= 39.dp)

        compose.onNodeWithContentDescription(Strings.chatCopyFilePath()).assertIsDisplayed()
        compose.onNodeWithText(Strings.chatCopyDiffContent()).assertDoesNotExist()
        compose.onNodeWithContentDescription(Strings.chatCopyDiffContent()).performClick()
        val copied = clipboard.primaryClip?.getItemAt(0)?.text?.toString()
        assertEquals(diffCopyText(diff), copied)
        compose.onNodeWithContentDescription(Strings.commonCopied()).assertIsDisplayed()

        // 仅元数据变化且 hunks 内容未变时，已复制勾号不应被重置。
        compose.runOnUiThread { diffState.value = diff.copy(truncated = true, overwrite = true) }
        compose.waitForIdle()
        compose.onNodeWithContentDescription(Strings.commonCopied()).assertIsDisplayed()

        compose.onNodeWithText(Strings.chatExpand()).performClick()
        compose.onNodeWithText("line 10", substring = true).assertIsDisplayed()
        compose.onNodeWithText(Strings.chatCollapse()).assertIsDisplayed()
        compose.onNodeWithText(Strings.chatOmittedLines(4)).assertDoesNotExist()
        val expandedColor = resolvedTextColor(Strings.chatCollapse())
        val expandedHeight =
            compose.onNodeWithText(Strings.chatCollapse()).getUnclippedBoundsInRoot().height
        assertEquals("展开与收起态底栏文字颜色应保持一致", collapsedColor, expandedColor)
        assertEquals("展开与收起态底栏高度应保持一致", collapsedHeight, expandedHeight)
    }

    @Test
    fun rememberTurnStatsDoesNotShiftWithEarlierHistory() {
        val runtime = Fixtures.readyRuntime(app)
        val u1 = UserItem("u1", "一", roundLast = "a1")
        val a1 = AnswerItem("a1", "答一", streaming = false)
        val u2 = UserItem("u2", "二", roundLast = "a2")
        val a2 = AnswerItem("a2", "答二", streaming = false)
        val turns = TurnIndex(userTurns(listOf(u1, a1, u2, a2)))
        runtime.conversations.current.core {
            it.copy(
                busy = false,
                usage =
                    UsageView(
                        earlier = true,
                        turnCount = 8,
                        turns =
                            listOf(
                                UsageTurnView(n = 8, duration = "8 秒"),
                                UsageTurnView(n = 7, duration = "7 秒"),
                            ),
                        turnStats = mapOf("u1" to "7 秒", "u2" to "8 秒"),
                    ),
            )
        }
        var firstStats: String? = null
        var secondStats: String? = null
        compose.setContent {
            firstStats = rememberTurnStatsData("a1", turns, runtime.conversations.current)?.text
            secondStats = rememberTurnStatsData("a2", turns, runtime.conversations.current)?.text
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
                        turns = listOf(UsageTurnView(n = 1, duration = "3 秒")),
                        turnStats = mapOf("u1" to "0.8 秒 · 40 tok/s"),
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
    fun usageDialogShowsTurnCacheDrop() {
        val dropText = "缓存掉底 · 空闲 6 分 00 秒，超过服务端保活期"
        compose.setContent {
            ZetaTheme {
                Scaffold {
                    UsageDialog(
                        visible = true,
                        usage =
                            UsageView(
                                turnCount = 2,
                                turns =
                                    listOf(
                                        UsageTurnView(
                                            n = 2,
                                            duration = "4 秒",
                                            detail = "输入 82K · 输出 300",
                                            cacheDrop = dropText,
                                        ),
                                        UsageTurnView(
                                            n = 1,
                                            duration = "3 秒",
                                            detail = "输入 2K · 缓存读 80K（97.6%） · 输出 200",
                                        ),
                                    ),
                            ),
                        canCompact = true,
                        onCompact = {},
                        onDismissRequest = {},
                    )
                }
            }
        }
        compose.waitForIdle()
        compose.onNodeWithText(dropText).assertExists()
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
        // 已移除移动端 resultArgs 回退：没有结构化 look.exitCode 时不再从 resultArgs 反推退出码胶囊。
        val legacyResultArgsOnly =
            ToolStep(
                id = "c3",
                name = "Bash",
                input = null,
                status = ToolStatus.Failed,
                result = "boom",
                resultCode = "stepShellExit",
                resultArgs = buildJsonObject { put("code", "7") },
                look = ToolLook(icon = "terminal", title = "Legacy shell", act = "run"),
            )
        var clicked = false

        compose.setContent {
            ZetaTheme(darkTheme = false) {
                Column {
                    ToolStatusTrail(failedCmd, StepPlace.Timeline)
                    ToolStatusTrail(okCmd, StepPlace.Timeline)
                    ToolStatusTrail(legacyResultArgsOnly, StepPlace.Timeline)
                    TurnStatsPill(text = "1.2 秒 · 42 tok/s", onClick = { clicked = true })
                }
            }
        }

        compose.onNodeWithText(Strings.chatExitCode(2)).assertIsDisplayed()
        compose.onNodeWithText(Strings.chatExitCode(7)).assertDoesNotExist()
        compose.onNodeWithText("1.2 秒 · 42 tok/s").performClick()
        assertTrue("点击统计胶囊应触发回调", clicked)
    }

    @Test
    fun mergedRunningAndFailedGroupListsAllStepsWithoutTruncation() {
        val steps =
            listOf(
                ToolStep(
                    id = "r1",
                    name = "Read",
                    input = null,
                    status = ToolStatus.Success,
                    result = "ok1",
                    look =
                        ToolLook(icon = "file", title = "读取 a.kt", path = "/w/a.kt", act = "read"),
                ),
                ToolStep(
                    id = "r2",
                    name = "Read",
                    input = null,
                    status = ToolStatus.Failed,
                    result = "missing",
                    look =
                        ToolLook(icon = "file", title = "读取 b.kt", path = "/w/b.kt", act = "read"),
                ),
                ToolStep(
                    id = "r3",
                    name = "Read",
                    input = null,
                    status = ToolStatus.Success,
                    result = "ok3",
                    look =
                        ToolLook(icon = "file", title = "读取 c.kt", path = "/w/c.kt", act = "read"),
                ),
                ToolStep(
                    id = "r4",
                    name = "Read",
                    input = null,
                    status = ToolStatus.Success,
                    result = "ok4",
                    look =
                        ToolLook(icon = "file", title = "读取 d.kt", path = "/w/d.kt", act = "read"),
                ),
                ToolStep(
                    id = "r5",
                    name = "Read",
                    input = null,
                    status = ToolStatus.Running,
                    result = null,
                    look =
                        ToolLook(icon = "file", title = "读取 e.kt", path = "/w/e.kt", act = "read"),
                ),
            )
        compose.setContent {
            ZetaTheme(darkTheme = false) {
                WorkTimeline(
                    steps = steps,
                    folds = rememberWorkFolds("w-merge"),
                    onOpenSubagent = null,
                    liveThinking = null,
                    live = { true },
                )
            }
        }
        compose.waitForIdle()
        compose.onNodeWithText("读取 5 个文件").assertIsDisplayed()
        compose.onNodeWithText("读取 e.kt").assertIsDisplayed()
        compose.onNodeWithText("读取 5 个文件").performClick()
        compose.waitForIdle()
        compose.onNodeWithText("a.kt").assertIsDisplayed()
        compose.onNodeWithText("b.kt").assertIsDisplayed()
        compose.onNodeWithText("c.kt").assertIsDisplayed()
        compose.onNodeWithText("d.kt").assertIsDisplayed()
        compose.onNodeWithText("e.kt").assertIsDisplayed()
    }

    @Test
    fun turnStatsButtonOpensAnchoredPopoverAndRoutesToFullUsage() {
        var openedUsage = false
        val data =
            TurnStatsData(
                text = "1.2 秒 · 42 tok/s",
                turn =
                    UsageTurnView(
                        n = 3,
                        turnId = "u3",
                        duration = "4 秒",
                        ttft = "1.2 秒",
                        speed = "42 tok/s",
                        cost = "$0.012",
                        detail = "输入 1K · 输出 200",
                    ),
            )
        compose.setContent {
            ZetaTheme {
                Scaffold {
                    TurnStatsButton(data = data, onOpenUsage = { openedUsage = true })
                }
            }
        }
        compose.onNodeWithText("1.2 秒 · 42 tok/s").performClick()
        advanceUi(400)
        compose.onNodeWithText(Strings.composerTurnNumber("3")).assertIsDisplayed()
        compose.onNodeWithText(Strings.composerTurnDuration()).assertIsDisplayed()
        compose.onNodeWithText("4 秒").assertIsDisplayed()
        compose.onNodeWithText("1.2 秒").assertIsDisplayed()
        compose.onNodeWithText("42 tok/s").assertIsDisplayed()
        compose.onNodeWithText("$0.012").assertIsDisplayed()
        compose.onNodeWithText("输入 1K · 输出 200").assertDoesNotExist()
        compose.onNodeWithText(Strings.composerViewAllUsage()).performClick()
        advanceUi(400)
        assertTrue("点击浮卡底部查看全部用量入口应触发打开完整用量面板", openedUsage)
    }

    @Test
    fun anchoredCardPopupProvidesInPanelSurfaceContext() {
        var inPanel: Boolean? = null
        compose.setContent {
            ZetaTheme {
                Scaffold {
                    Box(Modifier.size(40.dp)) {
                        AnchoredCardPopup(show = true, onDismiss = {}) {
                            inPanel = LocalInPanelSurface.current
                        }
                    }
                }
            }
        }
        advanceUi(300)
        assertEquals(true, inPanel)
    }

    @Test
    fun singleLineRedundantToolResultHidesExpandActionAndCompactionNoticeRenders() {
        val redundant =
            ToolStep(
                id = "t-single",
                name = "mcp__custom__ping",
                input = null,
                status = ToolStatus.Success,
                result = "pong",
                look =
                    ToolLook(icon = "wrench", title = "Ping", outcome = "pong", hasDetail = false),
            )
        compose.setContent {
            ZetaTheme {
                Column {
                    WorkStepRow(
                        step = redundant,
                        expanded = false,
                        onExpandedChange = {},
                        onOpenSubagent = null,
                        place = StepPlace.Timeline,
                    )
                    NoticeRow(
                        NoticeItem(
                            id = "n-compact",
                            text = "上下文已自动压缩（压缩前 92K）",
                            error = false,
                            code = "noticeAutoCompactedFrom",
                            args = buildJsonObject { put("tokens", "92K") },
                        ),
                    )
                }
            }
        }
        compose.waitForIdle()
        compose.onNodeWithText("Ping").assertHasNoClickAction()
        compose.onNodeWithText("pong").assertIsDisplayed()
        compose.onNodeWithText("上下文已自动压缩（压缩前 92K）").assertIsDisplayed()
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
