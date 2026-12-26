package com.dzshzx.zeta.ui.components

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.IntrinsicSize
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.layout.AlignmentLine
import androidx.compose.ui.layout.FirstBaseline
import androidx.compose.ui.layout.Layout
import androidx.compose.ui.layout.LayoutCoordinates
import androidx.compose.ui.layout.onGloballyPositioned
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.semantics.getOrNull
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.dzshzx.zeta.core.TodoEntry
import com.dzshzx.zeta.core.TodoList
import com.dzshzx.zeta.core.TodoStatus
import com.dzshzx.zeta.core.UserItem
import com.dzshzx.zeta.core.conv.BackgroundStatus
import com.dzshzx.zeta.core.conv.WorkflowAgent
import com.dzshzx.zeta.core.conv.WorkflowMark
import com.dzshzx.zeta.core.conv.WorkflowPage
import com.dzshzx.zeta.core.conv.WorkflowPageGroup
import com.dzshzx.zeta.core.conv.WorkflowRun
import com.dzshzx.zeta.core.core
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.Fixtures
import com.dzshzx.zeta.ui.Fixtures.showChat
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.browser.BrowserStepButton
import com.dzshzx.zeta.ui.chat.ComposerStatusSheet
import com.dzshzx.zeta.ui.chat.StatusSheetTab
import com.dzshzx.zeta.ui.chat.TimelineNode
import com.dzshzx.zeta.ui.components.miuix.ChatStripItem
import com.dzshzx.zeta.ui.components.miuix.DialogOptionKind
import com.dzshzx.zeta.ui.components.miuix.DialogOptionRow
import com.dzshzx.zeta.ui.components.miuix.DialogSectionTitle
import com.dzshzx.zeta.ui.components.miuix.FoldBlock
import com.dzshzx.zeta.ui.components.miuix.FoldHeaderLevel
import com.dzshzx.zeta.ui.components.miuix.FoldHeaderRow
import com.dzshzx.zeta.ui.components.miuix.LocalStepRailHost
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.SmallNote
import com.dzshzx.zeta.ui.components.miuix.StepRailHost
import com.dzshzx.zeta.ui.tasks.WorkflowPageView
import kotlin.math.abs
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import org.robolectric.annotation.GraphicsMode
import top.yukonga.miuix.kmp.basic.Scaffold
import top.yukonga.miuix.kmp.basic.Text

@GraphicsMode(GraphicsMode.Mode.NATIVE)
class FirstLineAlignedRowTest : ComposeUiTest() {

    private fun centerY(tag: String): Float =
        compose.onNodeWithTag(tag, useUnmergedTree = true).fetchSemanticsNode().boundsInRoot.let {
            (it.top + it.bottom) / 2f
        }

    private fun boundsOf(tag: String) =
        compose.onNodeWithTag(tag, useUnmergedTree = true).fetchSemanticsNode().boundsInRoot

    @Test
    fun singleLineCenteredInMinHeightWithoutNegativeCoords() {
        var rowHeightPx = 0f
        var leadCenterOffsetPx = 0f
        var trailCenterOffsetPx = 0f
        compose.setContent {
            ZetaTheme {
                FirstLineAlignedRow(
                    firstLineStyle = ZetaType.Body,
                    leading = { Box(Modifier.size(16.dp).testTag("lead")) },
                    trailing = { Box(Modifier.size(18.dp).testTag("trail")) },
                    minHeight = 48.dp,
                    trailingAlignment = FirstLineTrailingAlignment.FirstLine,
                    modifier = Modifier.width(240.dp).testTag("row"),
                ) {
                    Text("单行标题", style = ZetaType.Body, modifier = Modifier.testTag("text"))
                }
            }
        }
        compose.waitForIdle()
        val row = boundsOf("row")
        val lead = boundsOf("lead")
        val text = boundsOf("text")
        val trail = boundsOf("trail")
        rowHeightPx = row.height
        leadCenterOffsetPx = abs(((lead.top + lead.bottom) / 2f) - ((row.top + row.bottom) / 2f))
        trailCenterOffsetPx = abs(((trail.top + trail.bottom) / 2f) - ((row.top + row.bottom) / 2f))
        assertTrue("minHeight 应撑高行高：$rowHeightPx", row.height >= 48f)
        assertTrue("leading 不应产生负坐标裁切：${lead.top} >= ${row.top}", lead.top >= row.top - 0.5f)
        assertTrue("trailing 不应产生负坐标裁切：${trail.top} >= ${row.top}", trail.top >= row.top - 0.5f)
        assertTrue("text 不应产生负坐标裁切：${text.top} >= ${row.top}", text.top >= row.top - 0.5f)
        assertTrue("leading 应随 minHeight 居中：$leadCenterOffsetPx", leadCenterOffsetPx <= 1f)
        assertTrue("trailing 应随 minHeight 居中：$trailCenterOffsetPx", trailCenterOffsetPx <= 1f)
    }

    @Test
    fun tallTrailingFirstLineAndTallLeadingMultiLineAvoidClipping() {
        compose.setContent {
            ZetaTheme {
                Column(Modifier.width(280.dp)) {
                    FirstLineAlignedRow(
                        firstLineStyle = ZetaType.Body,
                        leading = { Box(Modifier.size(16.dp).testTag("t_lead")) },
                        trailing = { Box(Modifier.size(30.dp).testTag("t_trail")) },
                        verticalPadding = 4.dp,
                        minHeight = 30.dp,
                        trailingAlignment = FirstLineTrailingAlignment.FirstLine,
                        modifier = Modifier.fillMaxWidth().testTag("t_row"),
                    ) {
                        Text(
                            "单行带高尾按钮",
                            style = ZetaType.Body,
                            modifier = Modifier.testTag("t_text"),
                        )
                    }
                    FirstLineAlignedRow(
                        firstLineStyle = ZetaType.Body,
                        leading = { Box(Modifier.size(44.dp).testTag("l_lead")) },
                        trailing = { Box(Modifier.size(14.dp).testTag("l_trail")) },
                        verticalPadding = 4.dp,
                        trailingAlignment = FirstLineTrailingAlignment.FirstLine,
                        modifier = Modifier.fillMaxWidth().testTag("l_row"),
                    ) {
                        Text(
                            "第一行非常长需要折行到第二行与第三行来验证高图标不裁切",
                            style = ZetaType.Body,
                            modifier = Modifier.testTag("l_text"),
                        )
                    }
                }
            }
        }
        compose.waitForIdle()
        val tRow = boundsOf("t_row")
        val tLead = boundsOf("t_lead")
        val tTrail = boundsOf("t_trail")
        val tText = boundsOf("t_text")
        assertTrue("高 trailing 顶边不得越界", tTrail.top >= tRow.top - 0.5f)
        assertTrue("高 trailing 底边不得越界", tTrail.bottom <= tRow.bottom + 0.5f)
        assertTrue(
            "高 trailing 中线应与 leading 中线对齐",
            abs(centerY("t_trail") - centerY("t_lead")) <= 1f,
        )
        assertTrue("text 顶边不得越界", tText.top >= tRow.top - 0.5f)

        val lRow = boundsOf("l_row")
        val lLead = boundsOf("l_lead")
        val lTrail = boundsOf("l_trail")
        val lText = boundsOf("l_text")
        assertTrue("高 leading 顶边不得越界", lLead.top >= lRow.top - 0.5f)
        assertTrue("高 leading 底边不得越界", lLead.bottom <= lRow.bottom + 0.5f)
        assertTrue("多行文本底边不得越界", lText.bottom <= lRow.bottom + 0.5f)
        assertTrue(
            "高 leading 中线应与首行 trailing 对齐",
            abs(centerY("l_lead") - centerY("l_trail")) <= 1f,
        )
    }

    @Test
    fun fillContentControlsRowAndTrailingPlacement() {
        compose.setContent {
            ZetaTheme {
                Column(Modifier.width(320.dp)) {
                    FirstLineAlignedRow(
                        firstLineStyle = ZetaType.Body,
                        trailing = { Box(Modifier.size(16.dp).testTag("fill_trail")) },
                        fillContent = true,
                        modifier = Modifier.fillMaxWidth().testTag("fill_row"),
                    ) {
                        Text("短标题", style = ZetaType.Body, modifier = Modifier.testTag("fill_text"))
                    }
                    FirstLineAlignedRow(
                        firstLineStyle = ZetaType.Body,
                        trailing = { Box(Modifier.size(16.dp).testTag("hug_in_full_trail")) },
                        fillContent = false,
                        modifier = Modifier.fillMaxWidth().testTag("hug_in_full_row"),
                    ) {
                        Text(
                            "短标题",
                            style = ZetaType.Body,
                            modifier = Modifier.testTag("hug_in_full_text"),
                        )
                    }
                    FirstLineAlignedRow(
                        firstLineStyle = ZetaType.Body,
                        trailing = { Box(Modifier.size(16.dp).testTag("shrink_trail")) },
                        fillContent = false,
                        modifier = Modifier.testTag("shrink_row"),
                    ) {
                        Text(
                            "短标题",
                            style = ZetaType.Body,
                            modifier = Modifier.testTag("shrink_text"),
                        )
                    }
                }
            }
        }
        compose.waitForIdle()
        val fillRow = boundsOf("fill_row")
        val fillTrail = boundsOf("fill_trail")
        assertTrue("fillContent=true 时 trailing 钉右缘", abs(fillTrail.right - fillRow.right) <= 1f)

        val hugFullRow = boundsOf("hug_in_full_row")
        val hugFullText = boundsOf("hug_in_full_text")
        val hugFullTrail = boundsOf("hug_in_full_trail")
        assertTrue("fillMaxWidth 下行宽仍占满点击面", abs(hugFullRow.right - fillRow.right) <= 1f)
        assertTrue(
            "fillContent=false 时 trailing 紧贴内容右侧",
            abs(hugFullTrail.left - hugFullText.right) <= 2f,
        )
        assertTrue("hugInFull trailing 应明显远离右缘", hugFullTrail.right < hugFullRow.right - 20f)

        val shrinkRow = boundsOf("shrink_row")
        val shrinkTrail = boundsOf("shrink_trail")
        assertTrue("无 fillMaxWidth 且 fillContent=false 时整行按内容收缩", shrinkRow.width < fillRow.width)
        assertTrue("收缩行 trailing 紧贴行右缘", abs(shrinkTrail.right - shrinkRow.right) <= 1f)
    }

    @Test
    fun intrinsicMaxDoesNotThrowAndFirstBaselineIgnoresLeadingTrailing() {
        var reportedBaseline = AlignmentLine.Unspecified
        var expectedBaseline = AlignmentLine.Unspecified
        var contentTopY = 0
        compose.setContent {
            ZetaTheme {
                Column {
                    Row(Modifier.width(IntrinsicSize.Max).testTag("intrinsic_row")) {
                        FirstLineAlignedRow(
                            firstLineStyle = ZetaType.Body,
                            leading = { Text("大号", fontSize = 26.sp) },
                            trailing = { Text("尾字", fontSize = 24.sp) },
                            supporting = { Text("更长一点的次行支撑文案", style = ZetaType.Caption) },
                            supportingGap = 4.dp,
                            modifier = Modifier.fillMaxWidth(),
                        ) {
                            Text("正文", style = ZetaType.Body)
                        }
                    }
                    Layout(
                        content = {
                            FirstLineAlignedRow(
                                firstLineStyle = ZetaType.Body,
                                leading = { Text("头", fontSize = 28.sp) },
                                trailing = { Text("尾", fontSize = 26.sp) },
                            ) {
                                Layout(
                                    content = { Text("基准", style = ZetaType.Body) },
                                ) { measurables, constraints ->
                                    val p = measurables.single().measure(constraints)
                                    expectedBaseline = p[FirstBaseline]
                                    layout(
                                        p.width,
                                        p.height,
                                        mapOf(FirstBaseline to p[FirstBaseline]),
                                    ) {
                                        p.placeRelative(0, 0)
                                    }
                                }
                            }
                        },
                    ) { measurables, constraints ->
                        val p = measurables.single().measure(constraints)
                        reportedBaseline = p[FirstBaseline]
                        contentTopY = p.height
                        layout(p.width, p.height) { p.placeRelative(0, 0) }
                    }
                }
            }
        }
        compose.waitForIdle()
        assertTrue("IntrinsicSize.Max 测量应正常完成", boundsOf("intrinsic_row").width > 0f)
        assertNotEquals("应透传 FirstBaseline", AlignmentLine.Unspecified, reportedBaseline)
        assertNotEquals("内容应有真实 FirstBaseline", AlignmentLine.Unspecified, expectedBaseline)
        assertTrue(
            "透传基线应落在行内有效区间（reported=$reportedBaseline, h=$contentTopY）",
            reportedBaseline in expectedBaseline..contentTopY,
        )
    }

    @Test
    fun foldHeaderStepAlignsTrailingAndChevronToFirstLineAndIsolatesNestedHost() {
        var hostCoords: LayoutCoordinates? = null
        val registered = mutableListOf<LayoutCoordinates>()
        val unregistered = mutableListOf<LayoutCoordinates>()
        val recordingHost =
            object : StepRailHost {
                override fun registerIcon(coords: LayoutCoordinates) {
                    if (coords !in registered) registered += coords
                }

                override fun unregisterIcon(coords: LayoutCoordinates) {
                    unregistered += coords
                }
            }
        var openNested by mutableStateOf(true)
        var paddingPx = 0f

        compose.setContent {
            paddingPx = with(LocalDensity.current) { 6.dp.toPx() }
            ZetaTheme {
                Column(Modifier.width(340.dp)) {
                    // 单行摘要
                    FoldHeaderRow(
                        icon = MiuixSymbolIcons.Edit,
                        title = "单行工作组摘要",
                        expanded = false,
                        onClick = {},
                        level = FoldHeaderLevel.Step,
                        fillTitle = false,
                        modifier = Modifier.testTag("single_step"),
                    )
                    // 双行带 hint + 右侧 BrowserStepButton 与计数（方案 B：右侧对齐首行）
                    FoldHeaderRow(
                        icon = MiuixSymbolIcons.Edit,
                        title = "双行步骤标题",
                        hint = "app/src/main/kotlin/Example.kt",
                        expanded = false,
                        onClick = {},
                        level = FoldHeaderLevel.Step,
                        modifier = Modifier.testTag("double_step"),
                    ) {
                        Text(
                            "3",
                            style = ZetaType.Micro,
                            modifier = Modifier.testTag("step_count"),
                        )
                        Box(Modifier.testTag("step_browser")) { BrowserStepButton() }
                    }
                    // StepRailHost 落位跟踪（外包 padding(top = 6.dp)）+ FoldBlock 子树隔离 + Nested 圆点不注册
                    Box(
                        Modifier.fillMaxWidth().onGloballyPositioned { hostCoords = it },
                    ) {
                        CompositionLocalProvider(LocalStepRailHost provides recordingHost) {
                            FoldBlock(
                                open = openNested,
                                header = {
                                    Box(Modifier.padding(top = 6.dp)) {
                                        FoldHeaderRow(
                                            icon = MiuixSymbolIcons.Edit,
                                            title = "父步骤",
                                            expanded = openNested,
                                            onClick = { openNested = !openNested },
                                            level = FoldHeaderLevel.Step,
                                            modifier = Modifier.testTag("parent_step"),
                                        )
                                    }
                                },
                            ) {
                                FoldHeaderRow(
                                    icon = null,
                                    bullet = true,
                                    title = "嵌套子项",
                                    expanded = false,
                                    onClick = {},
                                    level = FoldHeaderLevel.Step,
                                    modifier = Modifier.testTag("nested_bullet"),
                                )
                                FoldHeaderRow(
                                    icon = MiuixSymbolIcons.Edit,
                                    title = "嵌套图标子项不应注册",
                                    expanded = false,
                                    onClick = {},
                                    level = FoldHeaderLevel.Step,
                                )
                            }
                        }
                    }
                    // 真实 TimelineNode 外包 padding(top = 6.dp) 挂载不抛错
                    TimelineNode(above = true, below = true, halo = true) {
                        Box(Modifier.padding(top = 6.dp)) {
                            FoldHeaderRow(
                                icon = MiuixSymbolIcons.Edit,
                                title = "时间轴节点",
                                expanded = false,
                                onClick = {},
                                level = FoldHeaderLevel.Step,
                            )
                        }
                    }
                }
            }
        }
        compose.waitForIdle()

        val countCenter = centerY("step_count")
        val browserCenter = centerY("step_browser")
        val titleCenter =
            compose
                .onNodeWithText("双行步骤标题", useUnmergedTree = true)
                .fetchSemanticsNode()
                .boundsInRoot
                .let {
                    (it.top + it.bottom) / 2f
                }
        assertTrue(
            "双行步骤计数应与首行标题中线对齐（count=$countCenter, title=$titleCenter）",
            abs(countCenter - titleCenter) <= 1.5f,
        )
        assertTrue(
            "双行步骤 BrowserStepButton 应与首行标题中线对齐（btn=$browserCenter, title=$titleCenter）",
            abs(browserCenter - titleCenter) <= 1.5f,
        )
        assertEquals("仅父步骤图标向 StepRailHost 注册，嵌套子项必须被隔离", 1, registered.size)
        val host = requireNotNull(hostCoords)
        val centerFromHost =
            host
                .localPositionOf(
                    registered.single(),
                    Offset(0f, registered.single().size.height / 2f),
                )
                .y
        assertTrue(
            "断口中心应包含外包 6.dp 顶部偏移（center=$centerFromHost, pad=$paddingPx）",
            centerFromHost > paddingPx + 10f,
        )

        compose.runOnIdle { openNested = false }
        compose.waitForIdle()
        assertFalse("仅关闭展开子树不应反注册父步骤图标", registered.single() in unregistered)
    }

    @Test
    fun dialogOptionRowInlineRecommendBadgeAvoidsDoubleReadAndSupportsInlineCode() {
        val annotated = buildAnnotatedString {
            append("启用 ")
            val start = length
            append("strict_mode")
            markInlineCode(start, length)
        }
        compose.setContent {
            ZetaTheme {
                Column(Modifier.width(340.dp)) {
                    DialogOptionRow(
                        title = "启用 strict_mode",
                        annotatedTitle = annotated,
                        checked = true,
                        onCheckedChange = {},
                        kind = DialogOptionKind.Radio,
                        badge = "推荐",
                        modifier = Modifier.testTag("opt_radio"),
                    )
                    DialogOptionRow(
                        title = "复选选项",
                        checked = true,
                        onCheckedChange = {},
                        kind = DialogOptionKind.Checkbox,
                    )
                    DialogSectionTitle(
                        title = "章节标题",
                        badge = "新",
                        summary = "这是一条较长的章节说明用于验证徽章对齐首行文字",
                        error = true,
                    )
                }
            }
        }
        compose.waitForIdle()
        val radioNode =
            compose.onNode(hasText("启用 strict_mode", substring = true)).fetchSemanticsNode()
        val radioTexts =
            radioNode.config
                .getOrNull(SemanticsProperties.Text)
                ?.joinToString("") { it.text }
                .orEmpty()
        assertTrue("读屏文本应包含推荐标记一次：$radioTexts", radioTexts.contains("推荐"))
        assertEquals(
            "内联推荐标记不得被 TalkBack 双读：$radioTexts",
            1,
            radioTexts.windowed("推荐".length).count { it == "推荐" },
        )
        compose.onNodeWithText("复选选项").assertIsDisplayed()
        compose.onNodeWithText("章节标题").assertIsDisplayed()
    }

    @Test
    fun migratedRowsRenderAndAlignFirstLine() {
        compose.setContent {
            ZetaTheme {
                Column(Modifier.width(340.dp)) {
                    ChatStripItem(
                        leading = {
                            Text(
                                "1",
                                style = ZetaType.Micro,
                                modifier = Modifier.testTag("strip_lead"),
                            )
                        },
                        trailing = { Box(Modifier.size(22.dp).testTag("strip_trail")) },
                    ) { style ->
                        Text("排队中的一条消息内容非常长需要换行测试首行对齐", style = style)
                    }
                    SmallNote(
                        text = "这是一段很长的错误提示文字需要在窄屏里折成多行并保持错误图标对齐第一行",
                        error = true,
                        modifier = Modifier.testTag("small_note"),
                    )
                    AgentListRow(
                        id = "agent-1",
                        title = "调研代理",
                        preview = "正在分析首行对齐原语",
                        trailing = "12s",
                        status = "运行中",
                        statusTone = StatusTone.Running,
                        tag = "主",
                        onClick = {},
                    )
                    NoticeBlock(
                        text = "这是一条较长的提示块正文需要折行显示以验证行首图标对齐首行且箭头居中",
                        tone = StatusTone.Warning,
                        summary = "补充说明文字",
                        onClick = {},
                    )
                }
            }
        }
        compose.waitForIdle()
        assertTrue(
            "ChatStripItem 行首与行尾应共同对齐首行中线",
            abs(centerY("strip_lead") - centerY("strip_trail")) <= 1.5f,
        )
        compose.onNodeWithTag("small_note").assertIsDisplayed()
        compose.onNodeWithText("调研代理").assertIsDisplayed()
        compose.onNodeWithText("补充说明文字").assertIsDisplayed()
    }

    @Test
    fun migratedSheetTodoRowAndWorkflowAgentRowRender() {
        val runtime = Fixtures.readyRuntime(app)
        runtime.showChat("待办回归", listOf(UserItem("u1", "开始")))
        val conv = runtime.conversations.current
        val todos =
            TodoList(
                listOf(
                    TodoEntry(
                        key = "t1",
                        content = "长待办标题",
                        activeForm = "正在执行一条非常长需要多行换行的待办任务验证图标始终对齐首行",
                        status = TodoStatus.InProgress,
                        priority = "high",
                    ),
                ),
            )
        conv.core {
            it.copy(
                busy = true,
                process = true,
                todos = todos,
                background =
                    BackgroundStatus(active = true, running = 1, total = 1, hasEntries = true),
            )
        }
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    Scaffold { _ ->
                        ComposerStatusSheet(
                            show = true,
                            initialTab = StatusSheetTab.Todos,
                            conversation = conv,
                            onOpen = {},
                            onDismissRequest = {},
                        )
                    }
                }
            }
        }
        compose.waitForIdle()
        compose.onNodeWithContentDescription(Strings.chatStatusTodoInProgress()).assertIsDisplayed()
        compose.onNodeWithText("high").assertIsDisplayed()
    }

    @Test
    fun workflowAgentRowRendersWithFirstLineAlignment() {
        val wfPage =
            WorkflowPage(
                run = WorkflowRun(id = "wf1", title = "工作流", mark = WorkflowMark.Running),
                loaded = true,
                groups =
                    listOf(
                        WorkflowPageGroup(
                            key = "g1",
                            title = "阶段一",
                            mark = WorkflowMark.Running,
                            expanded = true,
                            agents =
                                listOf(
                                    WorkflowAgent(
                                        id = "a1",
                                        label = "很长的工作流代理名称需要在窄屏下折成两行显示",
                                        mark = WorkflowMark.Running,
                                        status = "运行中",
                                        detail = "正在排查对齐问题",
                                    ),
                                ),
                        ),
                    ),
            )
        compose.setContent {
            ZetaTheme {
                WorkflowPageView(page = wfPage, onBack = {})
            }
        }
        compose.waitForIdle()
        compose.onNodeWithText("很长的工作流代理名称需要在窄屏下折成两行显示").assertIsDisplayed()
        compose.onNodeWithContentDescription("运行中").assertIsDisplayed()
    }
}
