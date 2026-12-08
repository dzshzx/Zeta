package com.dzshzx.zeta.ui

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.test.getUnclippedBoundsInRoot
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.height
import com.dzshzx.zeta.core.DiffHunk
import com.dzshzx.zeta.core.DiffKind
import com.dzshzx.zeta.core.DiffLine
import com.dzshzx.zeta.core.FileDiff
import com.dzshzx.zeta.core.SessionSummary
import com.dzshzx.zeta.core.conv.ArtifactGroup
import com.dzshzx.zeta.core.conv.ArtifactInfo
import com.dzshzx.zeta.core.conv.ArtifactKind
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.shots.Fixtures
import com.dzshzx.zeta.shots.ShotNow
import com.dzshzx.zeta.shots.ShotTest
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.chat.ArtifactDocumentPage
import com.dzshzx.zeta.ui.chat.FileChangeCard
import com.dzshzx.zeta.ui.components.ConversationSidePaneScaffold
import com.dzshzx.zeta.ui.components.ProvideAppModules
import com.dzshzx.zeta.ui.components.miuix.ButtonBar
import com.dzshzx.zeta.ui.components.miuix.ButtonBarAction
import com.dzshzx.zeta.ui.components.miuix.CardListSegment
import com.dzshzx.zeta.ui.components.miuix.DialogContentPadding
import com.dzshzx.zeta.ui.components.miuix.DialogOptionKind
import com.dzshzx.zeta.ui.components.miuix.DialogOptionRow
import com.dzshzx.zeta.ui.components.miuix.FooterHint
import com.dzshzx.zeta.ui.components.miuix.GlassSectionCard
import com.dzshzx.zeta.ui.components.miuix.IconActionButton
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.PageBottomSheet
import com.dzshzx.zeta.ui.components.miuix.PageDialog
import com.dzshzx.zeta.ui.components.miuix.PageTopBar
import com.dzshzx.zeta.ui.pane.PaneHorizontalPadding
import com.dzshzx.zeta.ui.pane.SessionPane
import com.dzshzx.zeta.ui.settings.TimeDialog
import java.time.LocalTime
import kotlin.math.abs
import org.junit.Assert.assertTrue
import org.junit.Test
import top.yukonga.miuix.kmp.basic.Scaffold
import top.yukonga.miuix.kmp.glass.GlassTopAppBarDefaults

/** 跨组件几何对齐契约测试：锁住顶栏/底栏高度、边距、双按钮间距、卡片行内边距、弹窗区块间距与滚轮单位间距，避免重构或改样式时再次漂移。 */
class UiAlignmentContractTest : ShotTest() {
    private fun assertDpClose(label: String, expected: Dp, actual: Dp, tolerance: Dp = 1.dp) {
        val diff = abs(expected.value - actual.value)
        assertTrue("$label: 期望 $expected，实际 $actual（差 ${diff}dp）", diff <= tolerance.value)
    }

    @Test
    fun paneTopBarAlignsVerticallyWithPageTopBarAndUsesGlassHorizontalPadding() {
        val runtime = Fixtures.readyRuntime(app)
        val sessions =
            listOf(
                SessionSummary(
                    id = "s1",
                    file = "/tmp/s1.jsonl",
                    cwd = "/workspace/zeta",
                    title = "对齐检查",
                    preview = "",
                    updated = ShotNow,
                    live = true,
                ),
            )
        compose.setContent {
            ZetaTheme(windowBackdrop = false) {
                ProvideAppModules(runtime) {
                    ConversationSidePaneScaffold(
                        visible = true,
                        backHandlerEnabled = true,
                        onOpen = {},
                        onDismiss = {},
                        pane = { width, revealed, modifier ->
                            SessionPane(
                                width = width,
                                sessions = sessions,
                                currentSessionId = "s1",
                                revealed = revealed,
                                statusOf = { null },
                                onNewChat = {},
                                onOpen = {},
                                onDelete = {},
                                onRename = { _, _ -> },
                                onArchive = { _, _ -> },
                                onOpenSettings = {},
                                modifier = modifier,
                            )
                        },
                    ) {
                        Box(Modifier.fillMaxSize()) {
                            PageTopBar(
                                title = "聊天",
                                isContentScrolled = false,
                                backdrop = null,
                                navigationIcon = {
                                    IconActionButton(
                                        icon = MiuixSymbolIcons.Sidebar,
                                        contentDescription = "侧栏按钮",
                                        modifier = Modifier.testTag("chatSidebar"),
                                    ) {}
                                },
                            )
                        }
                    }
                }
            }
        }
        compose.waitForIdle()

        val paneNew =
            compose
                .onNodeWithContentDescription(Strings.sidebarNewConversation())
                .getUnclippedBoundsInRoot()
        val chatSidebar =
            compose.onNodeWithTag("chatSidebar", useUnmergedTree = true).getUnclippedBoundsInRoot()
        assertDpClose("侧栏与聊天顶栏按钮顶边对齐", chatSidebar.top, paneNew.top)
        assertDpClose("侧栏与聊天顶栏按钮底边对齐", chatSidebar.bottom, paneNew.bottom)
        assertDpClose(
            "侧栏水平边距与玻璃顶栏一致",
            GlassTopAppBarDefaults.HorizontalPadding,
            PaneHorizontalPadding,
        )
    }

    @Test
    fun pageTopBarMultipleActionsHaveExplicitGap() {
        compose.setContent {
            ZetaTheme(windowBackdrop = false) {
                PageTopBar(
                    title = "工具",
                    isContentScrolled = false,
                    backdrop = null,
                    actions = {
                        IconActionButton(MiuixSymbolIcons.Refresh, "刷新按钮") {}
                        IconActionButton(MiuixSymbolIcons.Add, "添加按钮") {}
                    },
                )
            }
        }
        compose.waitForIdle()

        val first = compose.onNodeWithContentDescription("刷新按钮").getUnclippedBoundsInRoot()
        val second = compose.onNodeWithContentDescription("添加按钮").getUnclippedBoundsInRoot()
        assertDpClose("顶栏相邻操作按钮间距", 8.dp, second.left - first.right)
    }

    @Test
    fun cardListSegmentFooterBelowLeavesEightDpGap() {
        compose.setContent {
            ZetaTheme(windowBackdrop = false) {
                LazyColumn(Modifier.fillMaxWidth()) {
                    item {
                        CardListSegment(0, 1, footerBelow = true) {
                            Box(Modifier.fillMaxWidth().height(48.dp).testTag("segment"))
                        }
                    }
                    item {
                        Box(Modifier.fillMaxWidth().testTag("footer")) { FooterHint("许可说明") }
                    }
                }
            }
        }
        compose.waitForIdle()

        val segment = compose.onNodeWithTag("segment").getUnclippedBoundsInRoot()
        val footer = compose.onNodeWithTag("footer").getUnclippedBoundsInRoot()
        assertDpClose("CardListSegment 与 FooterHint 间距", 8.dp, footer.top - segment.bottom)
    }

    @Test
    fun dialogOptionRowUsesStandardCardPaddingInsideGlassSectionCard() {
        compose.setContent {
            ZetaTheme(windowBackdrop = false) {
                Column(Modifier.fillMaxWidth()) {
                    Box(Modifier.fillMaxWidth().testTag("cardWrap")) {
                        GlassSectionCard {
                            DialogOptionRow(
                                title = "卡片内选项",
                                checked = true,
                                onCheckedChange = {},
                                kind = DialogOptionKind.Switch,
                            )
                        }
                    }
                    Box(Modifier.fillMaxWidth().testTag("dialogWrap")) {
                        DialogOptionRow(
                            title = "弹窗全宽选项",
                            checked = false,
                            onCheckedChange = {},
                            kind = DialogOptionKind.Radio,
                        )
                    }
                }
            }
        }
        compose.waitForIdle()

        val cardWrap = compose.onNodeWithTag("cardWrap").getUnclippedBoundsInRoot()
        val cardTitle =
            compose.onNodeWithText("卡片内选项", useUnmergedTree = true).getUnclippedBoundsInRoot()
        val dialogWrap = compose.onNodeWithTag("dialogWrap").getUnclippedBoundsInRoot()
        val dialogTitle =
            compose.onNodeWithText("弹窗全宽选项", useUnmergedTree = true).getUnclippedBoundsInRoot()

        assertDpClose("GlassSectionCard 内选项标题左侧内边距", 16.dp, cardTitle.left - cardWrap.left)
        assertTrue(
            "全宽对话框选项行应使用 DialogContentPadding（24dp）",
            dialogTitle.left - dialogWrap.left > DialogContentPadding,
        )
    }

    @Test
    fun pageDialogDoesNotDoubleStackBlockGap() {
        compose.setContent {
            ZetaTheme(windowBackdrop = false) {
                Scaffold {
                    PageDialog(
                        show = true,
                        onDismissRequest = {},
                        title = "标题",
                        summary = "一段说明",
                    ) {
                        ButtonBar(ButtonBarAction("关闭", onClick = {}))
                    }
                }
            }
        }
        compose.waitForIdle()

        val summary = compose.onNodeWithText("一段说明").getUnclippedBoundsInRoot()
        val close = compose.onNodeWithText("关闭").getUnclippedBoundsInRoot()
        val summaryToButtonText = close.top - summary.bottom
        assertTrue(
            "PageDialog 说明到按钮区间距过大（疑似重复叠加 BlockGap）：$summaryToButtonText",
            summaryToButtonText < 32.dp,
        )
    }

    @Test
    fun pageBottomSheetDoesNotDoubleStackBlockGap() {
        compose.setContent {
            ZetaTheme(windowBackdrop = false) {
                Scaffold {
                    PageBottomSheet(
                        show = true,
                        onDismissRequest = {},
                        title = "面板标题",
                        bottomBar = {
                            Box(Modifier.fillMaxWidth().height(48.dp).testTag("sheetBar"))
                        },
                    ) {
                        Box(Modifier.fillMaxWidth().height(40.dp).testTag("sheetBody"))
                    }
                }
            }
        }
        compose.waitForIdle()

        val body = compose.onNodeWithTag("sheetBody").getUnclippedBoundsInRoot()
        val bar = compose.onNodeWithTag("sheetBar").getUnclippedBoundsInRoot()
        assertDpClose("PageBottomSheet 正文到底栏只留单份 12dp", 12.dp, bar.top - body.bottom)
    }

    @Test
    fun artifactDocumentFailedStateRespectsTopBarPadding() {
        val doc =
            ArtifactInfo(
                name = "report.md",
                kind = ArtifactKind.MARKDOWN,
                group = ArtifactGroup.DOCUMENT,
                size = 128,
                updatedAt = "2026-12-08T00:00:00Z",
                path = "/tmp/report.md",
                preview = "",
            )
        compose.setContent {
            ZetaTheme(windowBackdrop = false) {
                ArtifactDocumentPage(item = doc, read = { null }, onBack = {})
            }
        }
        awaitUi(timeoutMs = 5_000) {
            runCatching {
                    compose.onNodeWithText(Strings.chatArtifactLoadFailed()).fetchSemanticsNode()
                    true
                }
                .getOrDefault(false)
        }

        val back =
            compose.onNodeWithContentDescription(Strings.commonBack()).getUnclippedBoundsInRoot()
        val failed =
            compose.onNodeWithText(Strings.chatArtifactLoadFailed()).getUnclippedBoundsInRoot()
        assertTrue(
            "产物文档失败态不能被顶栏遮挡：back.bottom=${back.bottom}, failed.top=${failed.top}",
            failed.top >= back.bottom,
        )
    }

    @Test
    fun fileChangeCardPathAlignsWithHunkText() {
        val diff =
            FileDiff(
                created = false,
                path = "app/src/Main.kt",
                hunks =
                    listOf(
                        DiffHunk(
                            lines =
                                listOf(DiffLine(DiffKind.Added, "val aligned = true", newLine = 1)),
                        ),
                    ),
            )
        compose.setContent {
            ZetaTheme(windowBackdrop = false) {
                FileChangeCard(diff = diff, header = false)
            }
        }
        compose.waitForIdle()

        val pathBounds =
            compose
                .onNodeWithText("app/src/Main.kt", useUnmergedTree = true)
                .getUnclippedBoundsInRoot()
        val gutterBounds =
            compose.onNodeWithText("+", useUnmergedTree = true).getUnclippedBoundsInRoot()
        assertDpClose("文件路径栏与 diff 左侧符号列左缘对齐", pathBounds.left, gutterBounds.left)
    }

    @Test
    fun scheduleTimeWheelUnitSitsAdjacentToPicker() {
        compose.setContent {
            ZetaTheme(windowBackdrop = false) {
                Scaffold {
                    TimeDialog(
                        visible = true,
                        initial = LocalTime.of(9, 30),
                        onConfirm = {},
                        onDismiss = {},
                    )
                }
            }
        }
        compose.waitForIdle()

        val hour = compose.onNodeWithText("09").getUnclippedBoundsInRoot()
        val hourUnit =
            compose.onNodeWithText(Strings.settingsScheduleHourUnit()).getUnclippedBoundsInRoot()
        val minute = compose.onNodeWithText("30").getUnclippedBoundsInRoot()
        val minuteUnit =
            compose.onNodeWithText(Strings.settingsScheduleMinuteUnit()).getUnclippedBoundsInRoot()

        assertTrue(
            "小时单位应紧邻数字列居中排布，不应漂到右侧：gap=${hourUnit.left - hour.right}",
            hourUnit.left - hour.right < 48.dp,
        )
        assertTrue(
            "分钟单位应紧邻数字列居中排布，不应漂到右侧：gap=${minuteUnit.left - minute.right}",
            minuteUnit.left - minute.right < 48.dp,
        )
        assertTrue("滚轮行高应正常渲染", hour.height > 0.dp && minute.height > 0.dp)
    }
}
