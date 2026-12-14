package com.dzshzx.zeta.ui

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.asAndroidBitmap
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.test.captureToImage
import androidx.compose.ui.test.getUnclippedBoundsInRoot
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.height
import androidx.compose.ui.unit.width
import androidx.core.graphics.Insets
import com.dzshzx.zeta.core.AnswerItem
import com.dzshzx.zeta.core.DiffHunk
import com.dzshzx.zeta.core.DiffKind
import com.dzshzx.zeta.core.DiffLine
import com.dzshzx.zeta.core.FileDiff
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.NoticeItem
import com.dzshzx.zeta.core.SessionSummary
import com.dzshzx.zeta.core.UsageView
import com.dzshzx.zeta.core.conv.ArtifactGroup
import com.dzshzx.zeta.core.conv.ArtifactInfo
import com.dzshzx.zeta.core.conv.ArtifactKind
import com.dzshzx.zeta.core.conv.ConvSubagent
import com.dzshzx.zeta.core.conv.McpLogin
import com.dzshzx.zeta.core.conv.McpServer
import com.dzshzx.zeta.core.conv.SubagentMeta
import com.dzshzx.zeta.core.conv.SubagentState
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.browser.BrowserBottomBar
import com.dzshzx.zeta.ui.browser.BrowserBottomBarBackgroundTag
import com.dzshzx.zeta.ui.chat.ArtifactDocumentPage
import com.dzshzx.zeta.ui.chat.FileChangeCard
import com.dzshzx.zeta.ui.chat.McpActions
import com.dzshzx.zeta.ui.chat.McpPanelState
import com.dzshzx.zeta.ui.chat.McpSheet
import com.dzshzx.zeta.ui.chat.SubagentPage
import com.dzshzx.zeta.ui.chat.UsageDialog
import com.dzshzx.zeta.ui.components.ConversationSidePaneScaffold
import com.dzshzx.zeta.ui.components.ProvideAppModules
import com.dzshzx.zeta.ui.components.miuix.ButtonBar
import com.dzshzx.zeta.ui.components.miuix.ButtonBarAction
import com.dzshzx.zeta.ui.components.miuix.ButtonRole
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
import com.dzshzx.zeta.ui.components.miuix.LocalOnGlassPanel
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.PageBlurHost
import com.dzshzx.zeta.ui.components.miuix.PageBottomSheet
import com.dzshzx.zeta.ui.components.miuix.PageDialog
import com.dzshzx.zeta.ui.components.miuix.PageTopBar
import com.dzshzx.zeta.ui.components.miuix.PageTopBarTotalHeight
import com.dzshzx.zeta.ui.components.miuix.cardListGroup
import com.dzshzx.zeta.ui.components.miuix.pageBlurSource
import com.dzshzx.zeta.ui.components.miuix.rememberPageBackdrop
import com.dzshzx.zeta.ui.pane.PaneHorizontalPadding
import com.dzshzx.zeta.ui.pane.SelectionHeader
import com.dzshzx.zeta.ui.pane.SessionHarnessIconSize
import com.dzshzx.zeta.ui.pane.SessionPane
import com.dzshzx.zeta.ui.settings.TimeDialog
import java.time.LocalTime
import kotlin.math.abs
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.runBlocking
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import org.robolectric.annotation.GraphicsMode
import top.yukonga.miuix.kmp.basic.Scaffold
import top.yukonga.miuix.kmp.glass.GlassTopAppBarDefaults

@GraphicsMode(GraphicsMode.Mode.NATIVE)
class UiAlignmentContractTest : ComposeUiTest() {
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

    private fun countByDescription(description: String): Int =
        compose.onAllNodes(hasContentDescription(description)).fetchSemanticsNodes().size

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
                    updated = TestNow,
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
            "全宽对话框单选行标题左侧缩进（16dp + 20dp 指示器 + 12dp 间距）",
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
        var headerOnGlassPanel = false
        setThemedContent {
            Scaffold {
                PageBottomSheet(
                    show = true,
                    onDismissRequest = {},
                    title = "面板标题",
                    startAction = { headerOnGlassPanel = LocalOnGlassPanel.current },
                    bottomBar = { Box(Modifier.fillMaxWidth().height(48.dp).testTag("sheetBar")) },
                ) {
                    Box(Modifier.fillMaxWidth().height(40.dp).testTag("sheetBody"))
                }
            }
        }

        val body = compose.onNodeWithTag("sheetBody").getUnclippedBoundsInRoot()
        val bar = compose.onNodeWithTag("sheetBar").getUnclippedBoundsInRoot()
        assertDpClose("PageBottomSheet 正文到底栏只留单份 12dp", 12.dp, bar.top - body.bottom)
        assertTrue("PageBottomSheet 顶栏按钮槽应处于 LocalOnGlassPanel，禁止二次采样底图", headerOnGlassPanel)
        assertEquals(
            "PageBottomSheet 默认保留顶部拖拽条，不再自动绘制重复的右上角关闭钮",
            0,
            countByDescription(Strings.commonClose()),
        )
    }

    @Test
    fun pageDialogAndPageBottomSheetShareBottomFloatingBaseline() {
        setThemedContent {
            Scaffold {
                PageDialog(show = true, onDismissRequest = {}, title = "负载") {
                    Box(Modifier.fillMaxWidth().height(50.dp).testTag("dialogBtn"))
                }
                PageBottomSheet(
                    show = true,
                    onDismissRequest = {},
                    title = "用量",
                    bottomBar = { Box(Modifier.fillMaxWidth().height(50.dp).testTag("sheetBtn")) },
                ) {
                    Box(Modifier.fillMaxWidth().height(40.dp))
                }
            }
        }
        dispatchWindowInsets(navigationBars = Insets.of(0, 0, 0, 65))
        val dialogBtn = compose.onNodeWithTag("dialogBtn").getUnclippedBoundsInRoot()
        val sheetBtn = compose.onNodeWithTag("sheetBtn").getUnclippedBoundsInRoot()
        assertDpClose(
            "PageDialog 与 PageBottomSheet 外框底边同距导航栏 8dp 对齐",
            dialogBtn.bottom + DialogContentPadding,
            sheetBtn.bottom + 12.dp,
        )
    }

    @Test
    fun usageDialogHasSingleCompactActionAndNoDuplicateCloseControls() {
        setThemedContent {
            Scaffold {
                UsageDialog(
                    visible = true,
                    usage =
                        UsageView(
                            fraction = 0.05f,
                            context = "10K / 200K · 5.0%",
                            contextKnown = true,
                        ),
                    canCompact = true,
                    onCompact = {},
                    onDismissRequest = {},
                )
            }
        }
        assertEquals("用量面板不显示右上角关闭圆钮", 0, countByDescription(Strings.commonClose()))
        assertEquals("用量面板底部不再显示重复的关闭按钮", 0, placed(Strings.commonClose()))
        assertEquals("用量面板底部只保留压缩上下文主操作", 1, placed(Strings.composerCompact()))
    }

    @Test
    fun mcpSheetLoginUsesTopStartBackInsteadOfCloseIcon() {
        val actions =
            object : McpActions {
                override fun status() = emptyList<McpServer>()

                override fun toggle(name: String, enabled: Boolean) = emptyList<McpServer>()

                override fun reconnect(name: String) = emptyList<McpServer>()

                override fun logout(name: String) = emptyList<McpServer>()

                override fun login(name: String) = McpLogin("https://example.com/auth", true)

                override fun loginCallback(name: String, callbackUrl: String) =
                    emptyList<McpServer>()
            }
        val serverName = "enterprise-workspace-production-mcp-server"
        val state = McpPanelState(actions, Dispatchers.Unconfined)
        runBlocking { state.startLogin(serverName) }
        var dismissed = 0
        setThemedContent {
            Scaffold { McpSheet(show = true, state = state, onDismissRequest = { dismissed++ }) }
        }
        assertEquals("MCP 登录视图顶栏应显示返回列表按钮", 1, countByDescription(Strings.commonBack()))
        assertEquals(
            "MCP 登录视图不再用取消/关闭图标表达退回列表",
            0,
            countByDescription(Strings.commonCancel()),
        )
        val backBounds =
            compose.onNodeWithContentDescription(Strings.commonBack()).getUnclippedBoundsInRoot()
        val titleBounds =
            compose.onNodeWithText(Strings.chatMcpLoginTitle(serverName)).getUnclippedBoundsInRoot()
        assertTrue(
            "长服务器名标题不应覆盖左上角返回按钮：title.left=${titleBounds.left} back.right=${backBounds.right}",
            titleBounds.left >= backBounds.right - 0.5.dp,
        )
        compose.runOnUiThread { compose.activity.onBackPressedDispatcher.onBackPressed() }
        compose.waitForIdle()
        assertEquals("登录子视图按系统返回应退回列表而非关闭整张面板", null, state.login)
        assertEquals("登录子视图按系统返回不应触发整张面板关闭回调", 0, dismissed)
    }

    @Test
    fun darkModePageBottomSheetStaysDarkAndDisabledPrimaryIsNeutral() {
        val bitmap =
            captureBackdropSheetBitmap(
                darkTheme = true,
                title = "深色校验",
                bottomBar = {
                    ButtonBar(
                        ButtonBarAction(
                            "提交",
                            enabled = false,
                            role = ButtonRole.Primary,
                            onClick = {},
                        ),
                        modifier = Modifier.testTag("darkDisabledPrimary"),
                    )
                },
            ) {
                Box(Modifier.fillMaxWidth().height(160.dp).testTag("darkSheetBody"))
            }
        val pixel = sampleTagPixel(bitmap, "darkSheetBody")
        val luma = pixelLuma(pixel)
        assertTrue(
            "深色模式 PageBottomSheet 底板应为深炭灰（既不透黑也不发白）：pixel=#${Integer.toHexString(pixel)} luma=$luma",
            luma in 0.05..0.25,
        )
        assertNeutralGrayButton(
            bitmap = bitmap,
            tag = "darkDisabledPrimary",
            sheetLuma = luma,
            message = "深色禁用主按钮应退回中性灰底而非暗蓝",
        )
    }

    @Test
    fun lightModeGlassSectionCardSeparatesAndDisabledPrimaryIsNeutral() {
        val bitmap =
            captureBackdropSheetBitmap(
                darkTheme = false,
                title = "浅色层次校验",
                bottomBar = {
                    ButtonBar(
                        ButtonBarAction(
                            "提交",
                            enabled = false,
                            role = ButtonRole.Primary,
                            onClick = {},
                        ),
                        modifier = Modifier.testTag("lightDisabledPrimary"),
                    )
                },
            ) {
                Box(Modifier.fillMaxWidth().height(24.dp).testTag("lightSheetGap"))
                GlassSectionCard {
                    Box(Modifier.fillMaxWidth().height(80.dp).testTag("lightCardBody"))
                }
            }
        val sheetLuma = pixelLuma(sampleTagPixel(bitmap, "lightSheetGap"))
        val cardLuma = pixelLuma(sampleTagPixel(bitmap, "lightCardBody"))
        assertTrue(
            "浅色 GlassSectionCard 应与磨砂弹层底板明显拉开层次：sheet=$sheetLuma card=$cardLuma",
            cardLuma - sheetLuma >= 0.035,
        )
        assertNeutralGrayButton(
            bitmap = bitmap,
            tag = "lightDisabledPrimary",
            sheetLuma = sheetLuma,
            message = "浅色禁用主按钮应退回中性灰底而非淡蓝",
        )
    }

    private fun captureBackdropSheetBitmap(
        darkTheme: Boolean,
        title: String,
        bottomBar: (@Composable () -> Unit)? = null,
        content: @Composable ColumnScope.() -> Unit,
    ): android.graphics.Bitmap {
        compose.setContent {
            ZetaTheme(darkTheme = darkTheme, windowBackdrop = true) {
                val backdrop = rememberPageBackdrop()
                Scaffold {
                    Box(
                        Modifier.fillMaxSize()
                            .background(if (darkTheme) Color.Black else Color.White)
                            .pageBlurSource(backdrop),
                    )
                    PageBlurHost(backdrop) {
                        PageBottomSheet(
                            show = true,
                            onDismissRequest = {},
                            title = title,
                            bottomBar = bottomBar,
                            content = content,
                        )
                    }
                }
            }
        }
        compose.waitForIdle()
        return compose.onRoot().captureToImage().asAndroidBitmap()
    }

    private fun assertNeutralGrayButton(
        bitmap: android.graphics.Bitmap,
        tag: String,
        sheetLuma: Double,
        message: String,
    ) {
        val btnPixel = sampleTagPixel(bitmap, tag, xFraction = 0.2f)
        val chroma =
            abs(android.graphics.Color.blue(btnPixel) - android.graphics.Color.red(btnPixel))
        assertTrue("$message：pixel=#${Integer.toHexString(btnPixel)} chroma=$chroma", chroma <= 10)
        val btnLuma = pixelLuma(btnPixel)
        assertTrue(
            "$message（按钮底色应与弹层底板拉开层次而非透明透底）：btnLuma=$btnLuma sheetLuma=$sheetLuma",
            abs(btnLuma - sheetLuma) >= 0.025,
        )
    }

    private fun sampleTagPixel(
        bitmap: android.graphics.Bitmap,
        tag: String,
        xFraction: Float = 0.5f,
    ): Int {
        val bounds = compose.onNodeWithTag(tag).getUnclippedBoundsInRoot()
        val d = compose.density.density
        val x =
            ((bounds.left.value * (1f - xFraction) + bounds.right.value * xFraction) * d).toInt()
        val y = ((bounds.top.value + bounds.bottom.value) * 0.5f * d).toInt()
        return bitmap.getPixel(x, y)
    }

    private fun pixelLuma(pixel: Int): Double {
        val r = android.graphics.Color.red(pixel)
        val g = android.graphics.Color.green(pixel)
        val b = android.graphics.Color.blue(pixel)
        return (0.299 * r + 0.587 * g + 0.114 * b) / 255.0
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

    @Test
    fun sessionRowHarnessIconMatchesStandardSizeAndAlignsWithRow() {
        val runtime = Fixtures.readyRuntime(app)
        val sessions =
            listOf(
                SessionSummary(
                    id = "s1",
                    file = "/tmp/s1.jsonl",
                    cwd = "/workspace/zeta",
                    title = "图标对齐校验",
                    preview = "",
                    updated = TestNow,
                    live = true,
                    harness = Harnesses.AGY,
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
                            onOpenSettings = {},
                            modifier = modifier,
                        )
                    },
                ) {
                    Box(Modifier.fillMaxSize())
                }
            }
        }

        val iconBounds =
            compose
                .onNodeWithContentDescription(
                    Harnesses.title(Harnesses.AGY),
                    useUnmergedTree = true,
                )
                .getUnclippedBoundsInRoot()
        val titleBounds =
            compose.onNodeWithText("图标对齐校验", useUnmergedTree = true).getUnclippedBoundsInRoot()
        val subBounds =
            compose.onNodeWithText("zeta", useUnmergedTree = true).getUnclippedBoundsInRoot()

        assertDpClose("移动端聊天列表图标宽度", SessionHarnessIconSize, iconBounds.width)
        assertDpClose("移动端聊天列表图标高度", SessionHarnessIconSize, iconBounds.height)
        assertDpClose("移动端聊天列表图标与标题水平间距", 10.dp, titleBounds.left - iconBounds.right)
        val iconCenterY = (iconBounds.top + iconBounds.bottom) / 2
        val textCenterY = (titleBounds.top + subBounds.bottom) / 2
        assertDpClose("移动端聊天列表图标与两行文案垂直居中", textCenterY, iconCenterY, tolerance = 2.dp)
    }
}
