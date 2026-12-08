package com.dzshzx.zeta.ui

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.test.getUnclippedBoundsInRoot
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.height
import androidx.core.graphics.Insets
import com.dzshzx.zeta.core.AnswerItem
import com.dzshzx.zeta.core.DiffHunk
import com.dzshzx.zeta.core.DiffKind
import com.dzshzx.zeta.core.DiffLine
import com.dzshzx.zeta.core.FileDiff
import com.dzshzx.zeta.core.NoticeItem
import com.dzshzx.zeta.core.SessionSummary
import com.dzshzx.zeta.core.conv.ArtifactGroup
import com.dzshzx.zeta.core.conv.ArtifactInfo
import com.dzshzx.zeta.core.conv.ArtifactKind
import com.dzshzx.zeta.core.conv.ConvSubagent
import com.dzshzx.zeta.core.conv.SubagentMeta
import com.dzshzx.zeta.core.conv.SubagentState
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.shots.Fixtures
import com.dzshzx.zeta.shots.ShotNow
import com.dzshzx.zeta.shots.ShotTest
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.browser.BrowserBottomBar
import com.dzshzx.zeta.ui.browser.BrowserBottomBarBackgroundTag
import com.dzshzx.zeta.ui.chat.ArtifactDocumentPage
import com.dzshzx.zeta.ui.chat.FileChangeCard
import com.dzshzx.zeta.ui.chat.SubagentPage
import com.dzshzx.zeta.ui.components.ConversationSidePaneScaffold
import com.dzshzx.zeta.ui.components.ProvideAppModules
import com.dzshzx.zeta.ui.components.miuix.ButtonBar
import com.dzshzx.zeta.ui.components.miuix.ButtonBarAction
import com.dzshzx.zeta.ui.components.miuix.CardFooterGap
import com.dzshzx.zeta.ui.components.miuix.CardGroupHorizontalPadding
import com.dzshzx.zeta.ui.components.miuix.CardListSegment
import com.dzshzx.zeta.ui.components.miuix.CardTextInset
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
import com.dzshzx.zeta.ui.components.miuix.PageTopBarTotalHeight
import com.dzshzx.zeta.ui.components.miuix.cardListGroup
import com.dzshzx.zeta.ui.pane.PaneHorizontalPadding
import com.dzshzx.zeta.ui.pane.SelectionHeader
import com.dzshzx.zeta.ui.pane.SessionPane
import com.dzshzx.zeta.ui.settings.TimeDialog
import java.time.LocalTime
import kotlin.math.abs
import org.junit.Assert.assertTrue
import org.junit.Test
import top.yukonga.miuix.kmp.basic.Scaffold
import top.yukonga.miuix.kmp.glass.GlassTopAppBarDefaults

/** 跨组件几何对齐契约测试：锁住顶栏/底栏高度、安全区、双按钮间距、卡片行内边距、弹窗区块间距、大字号与滚轮单位间距，避免重构或改样式时再次漂移。 */
class UiAlignmentContractTest : ShotTest() {
    private fun setThemedContent(fontScale: Float? = null, content: @Composable () -> Unit) {
        compose.setContent {
            ZetaTheme(windowBackdrop = false) {
                if (fontScale == null) {
                    content()
                } else {
                    val base = LocalDensity.current
                    CompositionLocalProvider(
                        LocalDensity provides Density(base.density, fontScale = fontScale),
                        content = content,
                    )
                }
            }
        }
        compose.waitForIdle()
    }

    private fun assertDpClose(label: String, expected: Dp, actual: Dp, tolerance: Dp = 1.dp) {
        val diff = abs(expected.value - actual.value)
        assertTrue("$label: 期望 $expected，实际 $actual（差 ${diff}dp）", diff <= tolerance.value)
    }

    @Test
    fun paneTopBarAlignsVerticallyWithPageTopBarUnderRealInsetsAndIme() {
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
        setThemedContent {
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
        dispatchWindowInsets(
            statusBars = Insets.of(0, 120, 0, 0),
            navigationBars = Insets.of(0, 0, 0, 80),
            displayCutout = Insets.of(0, 120, 0, 0),
        )

        val paneBefore =
            compose
                .onNodeWithContentDescription(Strings.sidebarNewConversation())
                .getUnclippedBoundsInRoot()
        val chatBefore =
            compose.onNodeWithTag("chatSidebar", useUnmergedTree = true).getUnclippedBoundsInRoot()
        assertDpClose("真实状态栏下侧栏与聊天顶栏按钮顶边对齐", chatBefore.top, paneBefore.top)
        assertDpClose("真实状态栏下侧栏与聊天顶栏按钮底边对齐", chatBefore.bottom, paneBefore.bottom)
        assertDpClose(
            "侧栏水平边距与玻璃顶栏一致",
            GlassTopAppBarDefaults.HorizontalPadding,
            PaneHorizontalPadding,
        )

        dispatchWindowInsets(
            statusBars = Insets.of(0, 120, 0, 0),
            navigationBars = Insets.of(0, 0, 0, 80),
            displayCutout = Insets.of(0, 120, 0, 0),
            ime = Insets.of(0, 0, 0, 900),
        )
        val paneWithIme =
            compose
                .onNodeWithContentDescription(Strings.sidebarNewConversation())
                .getUnclippedBoundsInRoot()
        val chatWithIme =
            compose.onNodeWithTag("chatSidebar", useUnmergedTree = true).getUnclippedBoundsInRoot()
        assertDpClose("弹键盘时侧栏顶栏不偏移", paneBefore.top, paneWithIme.top)
        assertDpClose("弹键盘时聊天顶栏不偏移", chatBefore.top, chatWithIme.top)
    }

    @Test
    fun browserBottomBarStaysAnchoredAtBottomUnderCutoutAndIme() {
        setThemedContent {
            Box(Modifier.fillMaxSize(), contentAlignment = Alignment.BottomCenter) {
                BrowserBottomBar(canGoBack = true, onGoBack = {}, url = "https://example.com")
            }
        }
        // 模拟底部存在挖孔而导航栏高度为 0 的横屏场景，校验背景带与前景按钮共享同一底部安全区
        dispatchWindowInsets(displayCutout = Insets.of(0, 0, 0, 80))
        val backBefore =
            compose.onNodeWithContentDescription(Strings.browserBack()).getUnclippedBoundsInRoot()
        val bgBefore =
            compose.onNodeWithTag(BrowserBottomBarBackgroundTag).getUnclippedBoundsInRoot()
        assertTrue(
            "底部挖孔下背景带应包住前景按钮：bg=[${bgBefore.top}..${bgBefore.bottom}], back=[${backBefore.top}..${backBefore.bottom}]",
            bgBefore.top <= backBefore.top && bgBefore.bottom >= backBefore.bottom,
        )

        dispatchWindowInsets(
            displayCutout = Insets.of(0, 0, 0, 80),
            ime = Insets.of(0, 0, 0, 900),
        )
        val backAfter =
            compose.onNodeWithContentDescription(Strings.browserBack()).getUnclippedBoundsInRoot()
        val bgAfter =
            compose.onNodeWithTag(BrowserBottomBarBackgroundTag).getUnclippedBoundsInRoot()
        assertDpClose("网页弹键盘时浏览器底栏不与背景分离上浮", backBefore.bottom, backAfter.bottom)
        assertTrue(
            "网页弹键盘时背景带仍包住前景按钮：bg=[${bgAfter.top}..${bgAfter.bottom}], back=[${backAfter.top}..${backAfter.bottom}]",
            bgAfter.top <= backAfter.top && bgAfter.bottom >= backAfter.bottom,
        )
    }

    @Test
    fun pageTopBarMultipleActionsHaveExplicitGap() {
        setThemedContent {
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

        val first = compose.onNodeWithContentDescription("刷新按钮").getUnclippedBoundsInRoot()
        val second = compose.onNodeWithContentDescription("添加按钮").getUnclippedBoundsInRoot()
        assertDpClose("顶栏相邻操作按钮间距", 8.dp, second.left - first.right)
    }

    @Test
    fun cardListSegmentAndCardListGroupLeaveStandardFooterGap() {
        setThemedContent {
            LazyColumn(Modifier.fillMaxWidth()) {
                item {
                    CardListSegment(0, 1, footerBelow = true) {
                        Box(Modifier.fillMaxWidth().height(48.dp).testTag("segment"))
                    }
                }
                item { Box(Modifier.fillMaxWidth().testTag("footer")) { FooterHint("许可说明") } }
                cardListGroup(key = "mixed", title = "混合分组", footer = "已截断提示") {
                    item(key = "title") { Box(Modifier.fillMaxWidth().height(40.dp)) }
                    items(listOf("footer", "b"), key = { _, it -> it }) { _, it ->
                        Box(Modifier.fillMaxWidth().height(40.dp).testTag("row-$it"))
                    }
                }
                cardListGroup(key = "empty-group", title = "不应出现的空标题", footer = "不应出现的空底注") {}
            }
        }

        val segment = compose.onNodeWithTag("segment").getUnclippedBoundsInRoot()
        val footer = compose.onNodeWithTag("footer").getUnclippedBoundsInRoot()
        assertDpClose("CardListSegment 与 FooterHint 间距", CardFooterGap, footer.top - segment.bottom)

        val lastRow = compose.onNodeWithTag("row-b").getUnclippedBoundsInRoot()
        val groupFooter = compose.onNodeWithText("已截断提示").getUnclippedBoundsInRoot()
        assertDpClose(
            "cardListGroup 末行与底注间距",
            CardFooterGap,
            groupFooter.top - lastRow.bottom,
        )
        assertTrue(
            "空 cardListGroup 不应渲染孤立标题或底注",
            placed("不应出现的空标题") == 0 && placed("不应出现的空底注") == 0,
        )
    }

    @Test
    fun subagentPageAppliesLocalChatItemInsetsToTextAndErrorCard() {
        val log =
            ConvSubagent(
                toolUseId = "toolu_1",
                meta = SubagentMeta(agentId = "a1", description = "检查缩进"),
                state = SubagentState.Completed,
                skipped = 3,
                items =
                    listOf(
                        AnswerItem("a1", "子代理正文缩进核对", streaming = false),
                        NoticeItem("e1", "子代理错误提示卡片", error = true),
                    ),
            )
        setThemedContent {
            SubagentPage(log = log, onBack = {})
        }

        val answer = compose.onNodeWithText("子代理正文缩进核对").getUnclippedBoundsInRoot()
        val errorText = compose.onNodeWithText("子代理错误提示卡片").getUnclippedBoundsInRoot()
        val skipped =
            compose.onNodeWithText(Strings.chatEarlierNotLoaded(3)).getUnclippedBoundsInRoot()
        assertDpClose("子代理正文左缩进为 CardTextInset（28dp）", CardTextInset, answer.left)
        assertTrue(
            "子代理 skipped 提示水平边距不小于 CardTextInset：left=${skipped.left}",
            skipped.left >= CardTextInset - 1.dp,
        )
        assertTrue(
            "子代理错误卡片内文案至少距屏边 CardGroupHorizontalPadding（12dp）+ 卡片内边距：left=${errorText.left}",
            errorText.left >= CardGroupHorizontalPadding + 12.dp,
        )
    }

    @Test
    fun dialogOptionRowUsesStandardCardPaddingInsideGlassSectionCard() {
        setThemedContent {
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

        val cardWrap = compose.onNodeWithTag("cardWrap").getUnclippedBoundsInRoot()
        val cardTitle =
            compose.onNodeWithText("卡片内选项", useUnmergedTree = true).getUnclippedBoundsInRoot()
        val dialogWrap = compose.onNodeWithTag("dialogWrap").getUnclippedBoundsInRoot()
        val dialogTitle =
            compose.onNodeWithText("弹窗全宽选项", useUnmergedTree = true).getUnclippedBoundsInRoot()

        assertDpClose("GlassSectionCard 内选项标题左侧内边距", 16.dp, cardTitle.left - cardWrap.left)
        assertDpClose(
            "全宽对话框单选行标题左侧缩进（24dp + 20dp 指示器 + 12dp 间距）",
            DialogContentPadding + 20.dp + 12.dp,
            dialogTitle.left - dialogWrap.left,
        )
    }

    @Test
    fun pageDialogDoesNotDoubleStackBlockGap() {
        setThemedContent {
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
        setThemedContent {
            Scaffold {
                PageBottomSheet(
                    show = true,
                    onDismissRequest = {},
                    title = "面板标题",
                    bottomBar = { Box(Modifier.fillMaxWidth().height(48.dp).testTag("sheetBar")) },
                ) {
                    Box(Modifier.fillMaxWidth().height(40.dp).testTag("sheetBody"))
                }
            }
        }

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
        // 紧凑高度下未加 scope.contentPadding 时居中提示会被顶栏覆盖，用来验证 contentPadding 真实生效
        setThemedContent {
            Box(Modifier.fillMaxWidth().height(160.dp)) {
                ArtifactDocumentPage(item = doc, read = { null }, onBack = {})
            }
        }
        awaitNodes(hasText(Strings.chatArtifactLoadFailed()))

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
                                listOf(
                                    DiffLine(DiffKind.Added, "val aligned = true", newLine = 1),
                                ),
                        ),
                    ),
            )
        setThemedContent { FileChangeCard(diff = diff, header = false) }

        val pathBounds =
            compose
                .onNodeWithText("app/src/Main.kt", useUnmergedTree = true)
                .getUnclippedBoundsInRoot()
        val gutterBounds =
            compose.onNodeWithText("+", useUnmergedTree = true).getUnclippedBoundsInRoot()
        assertDpClose("文件路径栏与 diff 左侧符号列左缘对齐", pathBounds.left, gutterBounds.left)
    }

    @Test
    fun selectionHeaderHoldsPageTopBarHeightUnderLargeFont() {
        setThemedContent(fontScale = 1.8f) {
            Box(Modifier.fillMaxWidth().testTag("largeSelHeader")) {
                SelectionHeader(
                    count = 2,
                    allSelected = false,
                    canSelectAll = true,
                    onToggleAll = {},
                    onExit = {},
                )
            }
        }
        val selHeader = compose.onNodeWithTag("largeSelHeader").getUnclippedBoundsInRoot()
        assertDpClose(
            "大字号下多选顶栏仍与 PageTopBarTotalHeight 严格等高",
            PageTopBarTotalHeight,
            selHeader.height,
        )
    }

    @Test
    fun scheduleTimeWheelUnitStaysAdjacentUnderLargeFont() {
        setThemedContent(fontScale = 1.6f) {
            Scaffold {
                TimeDialog(
                    visible = true,
                    initial = LocalTime.of(9, 30),
                    onConfirm = {},
                    onDismiss = {},
                )
            }
        }

        val hour = compose.onNodeWithText("09").getUnclippedBoundsInRoot()
        val hourUnit =
            compose.onNodeWithText(Strings.settingsScheduleHourUnit()).getUnclippedBoundsInRoot()
        val minute = compose.onNodeWithText("30").getUnclippedBoundsInRoot()
        val minuteUnit =
            compose.onNodeWithText(Strings.settingsScheduleMinuteUnit()).getUnclippedBoundsInRoot()

        assertTrue(
            "大字号下小时单位紧邻数字且不重叠：gap=${hourUnit.left - hour.right}",
            hourUnit.left >= hour.right && hourUnit.left - hour.right < 40.dp,
        )
        assertTrue(
            "大字号下分钟单位紧邻数字且不重叠：gap=${minuteUnit.left - minute.right}",
            minuteUnit.left >= minute.right && minuteUnit.left - minute.right < 40.dp,
        )
        assertTrue("滚轮行高应正常渲染", hour.height > 0.dp && minute.height > 0.dp)
    }
}
