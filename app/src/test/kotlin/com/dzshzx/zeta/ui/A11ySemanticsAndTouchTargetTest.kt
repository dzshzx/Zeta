package com.dzshzx.zeta.ui

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.text.input.TextFieldState
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.ProgressBarRangeInfo
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.SemanticsActions
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.semantics.getOrNull
import androidx.compose.ui.semantics.progressBarRangeInfo
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.state.ToggleableState
import androidx.compose.ui.test.SemanticsMatcher
import androidx.compose.ui.test.click
import androidx.compose.ui.test.getBoundsInRoot
import androidx.compose.ui.test.hasAnyDescendant
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.test.hasSetTextAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performTouchInput
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.height
import androidx.compose.ui.unit.width
import com.dzshzx.zeta.core.AnswerItem
import com.dzshzx.zeta.core.ContextLevel
import com.dzshzx.zeta.core.DiffHunk
import com.dzshzx.zeta.core.DiffKind
import com.dzshzx.zeta.core.DiffLine
import com.dzshzx.zeta.core.ElicitField
import com.dzshzx.zeta.core.ElicitationRequest
import com.dzshzx.zeta.core.FileActivity
import com.dzshzx.zeta.core.FileActivityKind
import com.dzshzx.zeta.core.FileDiff
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.PermissionRequest
import com.dzshzx.zeta.core.Question
import com.dzshzx.zeta.core.QuestionOption
import com.dzshzx.zeta.core.SessionStatus
import com.dzshzx.zeta.core.SessionSummary
import com.dzshzx.zeta.core.TodoEntry
import com.dzshzx.zeta.core.TodoList
import com.dzshzx.zeta.core.TodoStatus
import com.dzshzx.zeta.core.ToolTerminalBlock
import com.dzshzx.zeta.core.UsageView
import com.dzshzx.zeta.core.UserItem
import com.dzshzx.zeta.core.conv.BackgroundStatus
import com.dzshzx.zeta.core.conv.ComposerModelChoice
import com.dzshzx.zeta.core.conv.ComposerModelMenu
import com.dzshzx.zeta.core.conv.ConvMode
import com.dzshzx.zeta.core.conv.ConvSubagent
import com.dzshzx.zeta.core.conv.HostCpu
import com.dzshzx.zeta.core.conv.SubagentState
import com.dzshzx.zeta.core.core
import com.dzshzx.zeta.core.voice.SpeechEngine
import com.dzshzx.zeta.core.voice.SpeechInputError
import com.dzshzx.zeta.core.voice.SpeechPhase
import com.dzshzx.zeta.core.voice.SpeechState
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.Fixtures.showChat
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.chat.ChatActionBar
import com.dzshzx.zeta.ui.chat.ChatActionSlot
import com.dzshzx.zeta.ui.chat.ChatFindBar
import com.dzshzx.zeta.ui.chat.ChatFindState
import com.dzshzx.zeta.ui.chat.ChatFlowState
import com.dzshzx.zeta.ui.chat.ChatScreen
import com.dzshzx.zeta.ui.chat.Composer
import com.dzshzx.zeta.ui.chat.ComposerFullScreenEditor
import com.dzshzx.zeta.ui.chat.ComposerMentionState
import com.dzshzx.zeta.ui.chat.ComposerSlashState
import com.dzshzx.zeta.ui.chat.ComposerStatusLane
import com.dzshzx.zeta.ui.chat.FileActivityHeader
import com.dzshzx.zeta.ui.chat.FileChangeCard
import com.dzshzx.zeta.ui.chat.HostCpuSection
import com.dzshzx.zeta.ui.chat.LocalFilePreviewHost
import com.dzshzx.zeta.ui.chat.MathFullScreenPage
import com.dzshzx.zeta.ui.chat.MultiFileDiffPage
import com.dzshzx.zeta.ui.chat.MultiFileDiffTarget
import com.dzshzx.zeta.ui.chat.OfflineReconnectStrip
import com.dzshzx.zeta.ui.chat.PendingPromptBar
import com.dzshzx.zeta.ui.chat.PromptSheet
import com.dzshzx.zeta.ui.chat.ReadAloudButton
import com.dzshzx.zeta.ui.chat.SubagentPage
import com.dzshzx.zeta.ui.chat.TableFullScreenPage
import com.dzshzx.zeta.ui.chat.TerminalFullScreenPage
import com.dzshzx.zeta.ui.chat.permissionModeLabel
import com.dzshzx.zeta.ui.chat.rememberFollowBottom
import com.dzshzx.zeta.ui.components.AgentSectionTitle
import com.dzshzx.zeta.ui.components.ConversationSidePaneScaffold
import com.dzshzx.zeta.ui.components.NoticeBlock
import com.dzshzx.zeta.ui.components.ProvideAppModules
import com.dzshzx.zeta.ui.components.StatusTone
import com.dzshzx.zeta.ui.components.WorkflowBar
import com.dzshzx.zeta.ui.components.emptyStableList
import com.dzshzx.zeta.ui.components.miuix.ActionPill
import com.dzshzx.zeta.ui.components.miuix.ButtonBar
import com.dzshzx.zeta.ui.components.miuix.ButtonBarAction
import com.dzshzx.zeta.ui.components.miuix.CopyIconButton
import com.dzshzx.zeta.ui.components.miuix.DialogSectionTitle
import com.dzshzx.zeta.ui.components.miuix.DropdownPill
import com.dzshzx.zeta.ui.components.miuix.FilterPillRow
import com.dzshzx.zeta.ui.components.miuix.FoldHeaderLevel
import com.dzshzx.zeta.ui.components.miuix.FoldHeaderRow
import com.dzshzx.zeta.ui.components.miuix.IconButtonSize
import com.dzshzx.zeta.ui.components.miuix.LabelPill
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.PageBottomSheet
import com.dzshzx.zeta.ui.components.miuix.PageDialog
import com.dzshzx.zeta.ui.components.miuix.PageTopBar
import com.dzshzx.zeta.ui.components.miuix.PreferenceGroup
import com.dzshzx.zeta.ui.components.miuix.SelectPill
import com.dzshzx.zeta.ui.components.miuix.SwitchPreference
import com.dzshzx.zeta.ui.components.miuix.SwitchWithDividerPreference
import com.dzshzx.zeta.ui.components.miuix.TypingRow
import com.dzshzx.zeta.ui.components.miuix.pageBlock
import com.dzshzx.zeta.ui.markdown.CompactInlineAction
import com.dzshzx.zeta.ui.markdown.MarkdownMath
import com.dzshzx.zeta.ui.markdown.MarkdownTable
import com.dzshzx.zeta.ui.markdown.MarkdownTableCell
import com.dzshzx.zeta.ui.markdown.staticMarkdownDocumentCache
import com.dzshzx.zeta.ui.overlay.ResultCard
import com.dzshzx.zeta.ui.pane.TestSessionPane
import com.dzshzx.zeta.ui.voice.BarAction
import com.dzshzx.zeta.ui.voice.MicButton
import com.dzshzx.zeta.ui.voice.Talk
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.serialization.json.JsonObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import top.yukonga.miuix.kmp.basic.LinearProgressIndicator
import top.yukonga.miuix.kmp.basic.Scaffold
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

class A11ySemanticsAndTouchTargetTest : ComposeUiTest() {
    private class IdleSpeechEngine : SpeechEngine {
        override val state = MutableStateFlow(SpeechState(SpeechPhase.Idle))
        var startCount = 0

        override fun start(
            autoEnd: Boolean,
            onResult: (String) -> Unit,
            onError: (SpeechInputError) -> Unit,
        ) {
            startCount++
            state.value = SpeechState(SpeechPhase.Listening)
        }

        override fun finish() {
            state.value = SpeechState(SpeechPhase.Idle)
        }

        override fun cancel() {
            state.value = SpeechState(SpeechPhase.Idle)
        }
    }

    @Test
    fun sharedPrimitivesExposeHeadingsLiveRegionsAndProgressSemantics() {
        val find =
            ChatFindState().apply {
                open()
                input = "hello"
                update("hello", emptyList(), emptyMap())
            }
        val prompt =
            PermissionRequest(
                requestId = "perm-live",
                toolName = "Bash",
                input = JsonObject(emptyMap()),
            )
        compose.setContent {
            ZetaTheme {
                Scaffold {
                    Column(Modifier.fillMaxWidth()) {
                        PageTopBar(title = "页面标题", isContentScrolled = false)
                        PreferenceGroup(title = "分组标题") {
                            item { Text("内容行") }
                        }
                        AgentSectionTitle(active = true, count = 2)
                        DialogSectionTitle(title = "表单分区")
                        TypingRow(text = "正在思考", live = true)
                        NoticeBlock(text = "出错告警", tone = StatusTone.Error)
                        NoticeBlock(text = "中性说明", tone = StatusTone.Neutral)
                        PendingPromptBar(prompt = prompt, onExpand = {})
                        OfflineReconnectStrip(
                            reason = "连接已断开",
                            offlineSinceMs = 0L,
                            onReconnect = {},
                        )
                        ChatFindBar(find = find, earlierLeft = 0, earlierProblem = null)
                        LinearProgressIndicator(
                            progress = { 0.45f },
                            modifier =
                                Modifier.testTag("usage-bar").semantics {
                                    progressBarRangeInfo = ProgressBarRangeInfo(0.45f, 0f..1f)
                                },
                        )
                        WorkflowBar(
                            ended = 2,
                            failed = 0,
                            total = 5,
                            modifier = Modifier.fillMaxWidth().testTag("workflow-bar"),
                        )
                    }
                    PageDialog(show = true, onDismissRequest = {}, title = "对话框标题") {
                        ButtonBar(ButtonBarAction("关闭", onClick = {}))
                    }
                    PageBottomSheet(
                        show = true,
                        onDismissRequest = {},
                        title = "底栏面板标题",
                        liveTitle = true,
                    ) {
                        Text("面板正文")
                    }
                }
            }
        }
        compose.waitForIdle()

        for (headingText in listOf("页面标题", "分组标题", "表单分区", "对话框标题", "底栏面板标题")) {
            val node = compose.onNodeWithText(headingText).fetchSemanticsNode()
            assertTrue(
                "「$headingText」必须暴露 Heading 语义",
                SemanticsProperties.Heading in node.config,
            )
        }
        val agentSection = compose.onNodeWithText("进行中 · 2").fetchSemanticsNode()
        assertTrue(
            "AgentSectionTitle 必须暴露 Heading 语义",
            SemanticsProperties.Heading in agentSection.config,
        )

        val waitingNode = compose.onNodeWithText("正在思考").fetchSemanticsNode()
        assertEquals(
            LiveRegionMode.Polite,
            waitingNode.config.getOrNull(SemanticsProperties.LiveRegion),
        )
        val errorNotice = compose.onNodeWithText("出错告警").fetchSemanticsNode()
        assertEquals(
            LiveRegionMode.Polite,
            errorNotice.config.getOrNull(SemanticsProperties.LiveRegion),
        )
        val neutralNotice = compose.onNodeWithText("中性说明").fetchSemanticsNode()
        assertNull(neutralNotice.config.getOrNull(SemanticsProperties.LiveRegion))

        val findCountNode = compose.onNodeWithText(Strings.chatNoResults()).fetchSemanticsNode()
        assertEquals(
            LiveRegionMode.Polite,
            findCountNode.config.getOrNull(SemanticsProperties.LiveRegion),
        )
        val offlineNode = compose.onNodeWithText("连接已断开").fetchSemanticsNode()
        assertEquals(
            LiveRegionMode.Polite,
            offlineNode.config.getOrNull(SemanticsProperties.LiveRegion),
        )
        val sheetTitle = compose.onNodeWithText("底栏面板标题").fetchSemanticsNode()
        assertEquals(
            LiveRegionMode.Polite,
            sheetTitle.config.getOrNull(SemanticsProperties.LiveRegion),
        )

        val usageBarNode = compose.onNodeWithTag("usage-bar").fetchSemanticsNode()
        assertEquals(
            ProgressBarRangeInfo(0.45f, 0f..1f),
            usageBarNode.config.getOrNull(SemanticsProperties.ProgressBarRangeInfo),
        )
        val workflowNode = compose.onNodeWithTag("workflow-bar").fetchSemanticsNode()
        assertEquals(
            ProgressBarRangeInfo(2f, 0f..5f, steps = 5),
            workflowNode.config.getOrNull(SemanticsProperties.ProgressBarRangeInfo),
        )
    }

    @Test
    fun resultCardHeaderExposesHeadingAndLiveRegion() {
        compose.setContent {
            ZetaTheme {
                ResultCard(
                    title = "任务完成",
                    text = "正文结果",
                    failed = false,
                    visible = true,
                    onDismiss = {},
                    onOpen = {},
                )
            }
        }
        compose.waitForIdle()
        val header = compose.onNodeWithText(Strings.overlayPhaseFinished()).fetchSemanticsNode()
        assertTrue(SemanticsProperties.Heading in header.config)
        assertEquals(
            LiveRegionMode.Polite,
            header.config.getOrNull(SemanticsProperties.LiveRegion),
        )
    }

    @Test
    fun statusLaneHostCpuAndDropdownEliminateDuplicateSpeech() {
        val runtime = Fixtures.readyRuntime(app)
        val conv = runtime.conversations.current
        val todos =
            TodoList(
                listOf(
                    TodoEntry("0", "第一项", "第一项", TodoStatus.Completed),
                    TodoEntry("1", "第二项", "正在处理第二项", TodoStatus.InProgress),
                ),
            )
        conv.core {
            it.copy(
                busy = true,
                process = true,
                todos = todos,
                background = BackgroundStatus(active = true, running = 2, rest = 2),
            )
        }
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    Column(Modifier.width(340.dp)) {
                        val listState = rememberLazyListState()
                        val follow = rememberFollowBottom(listState, following = true)
                        ComposerStatusLane(
                            conversation = conv,
                            follow = follow,
                            flow = ChatFlowState(),
                        )
                        HostCpuSection(host = "CpuHost", cpu = HostCpu(percent = 60, cores = 8))
                        DropdownPill(
                            text = "BenchHost",
                            chevronDescription = Strings.sidebarSwitchDevice(),
                            onClick = {},
                            elevated = false,
                        )
                    }
                }
            }
        }
        compose.waitForIdle()

        val todoA11y = Strings.chatTodoA11y(1, 2, "正在处理第二项")
        val todoNode = compose.onNodeWithContentDescription(todoA11y).fetchSemanticsNode()
        assertEquals(Role.Button, todoNode.config.getOrNull(SemanticsProperties.Role))
        assertNull("TodoStatusPill 清除子文本防重复朗读", todoNode.config.getOrNull(SemanticsProperties.Text))
        assertNotNull(
            "TodoStatusPill 仍保留进度条语义",
            todoNode.config.getOrNull(SemanticsProperties.ProgressBarRangeInfo),
        )

        val cpuTitleNode = compose.onNodeWithText(Strings.chatDeviceLoad()).fetchSemanticsNode()
        assertTrue(
            "HostCpuSection 标题必须暴露 Heading 语义",
            SemanticsProperties.Heading in cpuTitleNode.config,
        )

        val dropdownNode = compose.onNodeWithText("BenchHost").fetchSemanticsNode()
        assertEquals(Role.Button, dropdownNode.config.getOrNull(SemanticsProperties.Role))
        assertNull(
            "DropdownPill 不应在子图标挂 contentDescription 触发混合重复朗读",
            dropdownNode.config.getOrNull(SemanticsProperties.ContentDescription),
        )
        assertEquals(
            Strings.sidebarSwitchDevice(),
            dropdownNode.config.getOrNull(SemanticsActions.OnClick)?.label,
        )
    }

    @Test
    fun switchesAndComposerFieldEliminateMissingLabels() {
        val runtime = Fixtures.readyRuntime(app)
        val draft = TextFieldState()
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    Column(Modifier.fillMaxWidth()) {
                        SwitchPreference(
                            checked = true,
                            onCheckedChange = {},
                            title = "对话中保持屏幕常亮",
                        )
                        SwitchWithDividerPreference(
                            checked = false,
                            onCheckedChange = {},
                            title = "无障碍守护",
                            onClick = {},
                        )
                        Composer(
                            state = draft,
                            busy = false,
                            enabled = true,
                            attachments = emptyStableList(),
                            files = emptyStableList(),
                            onPickImages = {},
                            onTakePhoto = {},
                            onPickFiles = {},
                            onEnterPath = {},
                            onOpenPrompts = {},
                            onRemoveAttachment = {},
                            onRemoveFile = {},
                            onSend = {},
                            onStop = {},
                        )
                    }
                }
            }
        }
        compose.waitForIdle()

        val switchRow = compose.onNodeWithText("对话中保持屏幕常亮").fetchSemanticsNode()
        assertEquals(Role.Switch, switchRow.config.getOrNull(SemanticsProperties.Role))
        assertEquals(
            ToggleableState.On,
            switchRow.config.getOrNull(SemanticsProperties.ToggleableState),
        )
        assertTrue("SwitchPreference 内层开关不应暴露独立无标签可点子节点", switchRow.children.isEmpty())

        val dividerSwitch = compose.onNodeWithContentDescription("无障碍守护").fetchSemanticsNode()
        assertEquals(Role.Switch, dividerSwitch.config.getOrNull(SemanticsProperties.Role))

        val fieldNode = compose.onNode(hasSetTextAction()).fetchSemanticsNode()
        val fieldDesc = fieldNode.config.getOrNull(SemanticsProperties.ContentDescription)
        assertTrue("Composer EditText 必须具备无障碍标签", !fieldDesc.isNullOrEmpty())
        val placeholderNode = compose.onNodeWithText(fieldDesc!!.first()).fetchSemanticsNode()
        assertTrue(
            "Composer 占位文本应对读屏隐藏防重复朗读",
            SemanticsProperties.HideFromAccessibility in placeholderNode.config,
        )
    }

    @Test
    fun drawerScrimExposesCloseLabelAndButtonRole() {
        compose.setContent {
            ZetaTheme {
                ConversationSidePaneScaffold(
                    visible = true,
                    backHandlerEnabled = true,
                    onOpen = {},
                    onDismiss = {},
                    pane = { _, _, mod -> Box(mod.fillMaxSize()) { Text("侧栏") } },
                ) {
                    Box(Modifier.fillMaxSize()) { Text("主内容") }
                }
            }
        }
        compose.waitForIdle()
        val scrimNode =
            compose.onNode(hasContentDescription(Strings.commonClose())).fetchSemanticsNode()
        assertEquals(Role.Button, scrimNode.config.getOrNull(SemanticsProperties.Role))
    }

    @Test
    fun transparentTouchTargetsMeet48dpWhilePreservingVisualSizes() {
        val talk = Talk(IdleSpeechEngine())
        val answer = AnswerItem("a1", "测试回复", streaming = false)
        compose.setContent {
            ZetaTheme {
                Column(Modifier.width(360.dp)) {
                    ChatActionBar {
                        ChatActionSlot {
                            CopyIconButton(
                                text = answer.text,
                                size = IconButtonSize.Small,
                                tint = MiuixTheme.colorScheme.onSurfaceVariantSummary,
                            )
                        }
                        ReadAloudButton(answer)
                    }
                    Row(Modifier.testTag("mic-slot-host")) {
                        MicButton(
                            talk = talk,
                            enabled = true,
                            modifier = Modifier.testTag("mic-box"),
                        )
                    }
                    FoldHeaderRow(
                        icon = MiuixSymbolIcons.Edit,
                        title = "可展开步骤",
                        expanded = false,
                        onClick = {},
                        level = FoldHeaderLevel.Step,
                    )
                    FoldHeaderRow(
                        icon = MiuixSymbolIcons.Edit,
                        title = "可展开卡片",
                        expanded = true,
                        onClick = {},
                        level = FoldHeaderLevel.Card,
                    )
                    Row(Modifier.testTag("pills-row")) {
                        ActionPill(text = "好", onClick = {})
                        SelectPill(text = "选", selected = false, onClick = {})
                        LabelPill(text = "点", onClick = {})
                        BarAction(text = "完成", primary = true, onClick = {})
                    }
                    Column(Modifier.fillMaxWidth().pageBlock()) {
                        FileActivityHeader(
                            path = "src/Main.kt",
                            activity = FileActivity(FileActivityKind.Read),
                            canOpenFile = true,
                            onOpenFile = {},
                            copyContent = null,
                        )
                        Text("文件内容预览行", Modifier.padding(12.dp))
                    }
                    CompositionLocalProvider(LocalFilePreviewHost provides null) {
                        FileChangeCard(
                            diff =
                                FileDiff(
                                    created = false,
                                    path = "src/Change.kt",
                                    numbered = true,
                                    hunks =
                                        listOf(
                                            DiffHunk(
                                                listOf(
                                                    DiffLine(
                                                        DiffKind.Added,
                                                        "val x = 1",
                                                        newLine = 1,
                                                    ),
                                                ),
                                            ),
                                        ),
                                ),
                        )
                    }
                }
            }
        }
        compose.waitForIdle()

        // 1. 消息操作栏按钮实际边界与中心距均达到 48×48dp，彻底消除 30.2dp 挤压
        val copyBounds =
            compose.onNodeWithContentDescription(Strings.commonCopy()).getBoundsInRoot()
        val readBounds =
            compose.onNodeWithContentDescription(Strings.chatReadAloud()).getBoundsInRoot()
        assertTrue(
            "CopyIconButton(Small) 宽应 >= 48dp（实际 ${copyBounds.width}）",
            copyBounds.width >= 47.99.dp,
        )
        assertTrue(
            "CopyIconButton(Small) 高应 >= 48dp（实际 ${copyBounds.height}）",
            copyBounds.height >= 47.99.dp,
        )
        assertTrue(
            "ReadAloudButton 宽应 >= 48dp（实际 ${readBounds.width}）",
            readBounds.width >= 47.99.dp,
        )
        assertTrue(
            "ReadAloudButton 高应 >= 48dp（实际 ${readBounds.height}）",
            readBounds.height >= 47.99.dp,
        )
        val copyCenterX = (copyBounds.left + copyBounds.right) / 2
        val readCenterX = (readBounds.left + readBounds.right) / 2
        assertTrue(
            "复制与朗读按钮中心距应 >= 48dp（实际 ${readCenterX - copyCenterX}）",
            readCenterX - copyCenterX >= 47.5.dp,
        )

        // 2. MicButton 透明热区 48×48dp，同时视觉规格严格锁定 36dp / 20dp（零增胖底栏）
        assertEquals(36.dp, IconButtonSize.Medium.box)
        assertEquals(20.dp, IconButtonSize.Medium.icon)
        val micTouch =
            compose
                .onNodeWithContentDescription(Strings.composerStartVoiceInput())
                .getBoundsInRoot()
        assertTrue("MicButton 透明热区宽应 >= 48dp（实际 ${micTouch.width}）", micTouch.width >= 47.99.dp)
        assertTrue("MicButton 透明热区高应 >= 48dp（实际 ${micTouch.height}）", micTouch.height >= 47.99.dp)

        // 3. FoldHeaderRow Role.Button + stateDescription + 最小触控高度
        val stepNode = compose.onNodeWithText("可展开步骤").fetchSemanticsNode()
        assertEquals(Role.Button, stepNode.config.getOrNull(SemanticsProperties.Role))
        assertEquals(
            Strings.chatExpand(),
            stepNode.config.getOrNull(SemanticsProperties.StateDescription),
        )
        val stepHeight = compose.onNodeWithText("可展开步骤").getBoundsInRoot().height
        assertTrue("Step 级可点折叠行高应 >= 44dp（实际 $stepHeight）", stepHeight >= 43.99.dp)
        val cardNode = compose.onNodeWithText("可展开卡片").fetchSemanticsNode()
        assertEquals(Role.Button, cardNode.config.getOrNull(SemanticsProperties.Role))
        assertEquals(
            Strings.chatCollapse(),
            cardNode.config.getOrNull(SemanticsProperties.StateDescription),
        )
        val cardHeight = compose.onNodeWithText("可展开卡片").getBoundsInRoot().height
        assertTrue("Card 级可点折叠行高应 >= 48dp（实际 $cardHeight）", cardHeight >= 47.99.dp)

        // 4. 短文案 ActionPill / SelectPill / 可点 LabelPill / BarAction 宽高均 >= 48dp 且不撑高单行条
        val pillsRowHeight = compose.onNodeWithTag("pills-row").getBoundsInRoot().height
        assertTrue("胶囊行视觉布局高应保持紧凑（< 40dp，实际 $pillsRowHeight）", pillsRowHeight < 40.dp)
        for (label in listOf("好", "选", "点", "完成")) {
            val bounds = compose.onNodeWithText(label).getBoundsInRoot()
            assertTrue("「$label」热区宽应 >= 48dp（实际 ${bounds.width}）", bounds.width >= 47.99.dp)
            assertTrue("「$label」热区高应 >= 48dp（实际 ${bounds.height}）", bounds.height >= 47.99.dp)
        }

        // 5. 文件活动卡（28dp 打开文件钮）与文件变更卡（22dp Mini 路径/Diff 复制钮）均达到 48×48dp
        val openFileBounds =
            compose.onNodeWithContentDescription(Strings.fileActivityOpenFile()).getBoundsInRoot()
        assertTrue(
            "FileActivity 打开文件钮宽应 >= 48dp（实际 ${openFileBounds.width}）",
            openFileBounds.width >= 47.99.dp,
        )
        assertTrue(
            "FileActivity 打开文件钮高应 >= 48dp（实际 ${openFileBounds.height}）",
            openFileBounds.height >= 47.99.dp,
        )
        val diffCopyBounds =
            compose.onNodeWithContentDescription(Strings.chatCopyDiffContent()).getBoundsInRoot()
        assertTrue(
            "DiffCopyContentButton 宽应 >= 48dp（实际 ${diffCopyBounds.width}）",
            diffCopyBounds.width >= 47.99.dp,
        )
        assertTrue(
            "DiffCopyContentButton 高应 >= 48dp（实际 ${diffCopyBounds.height}）",
            diffCopyBounds.height >= 47.99.dp,
        )
    }

    @Test
    fun micButtonTransparentApronTriggersRealPointerInputInsideComposer() {
        val runtime = Fixtures.readyRuntime(app)
        val engine = IdleSpeechEngine()
        val talk = Talk(engine)
        val draft = TextFieldState()
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    Box(Modifier.fillMaxWidth().padding(vertical = 32.dp)) {
                        Composer(
                            state = draft,
                            busy = false,
                            enabled = true,
                            attachments = emptyStableList(),
                            files = emptyStableList(),
                            onPickImages = {},
                            onTakePhoto = {},
                            onPickFiles = {},
                            onEnterPath = {},
                            onOpenPrompts = {},
                            onRemoveAttachment = {},
                            onRemoveFile = {},
                            onSend = {},
                            onStop = {},
                            talk = talk,
                        )
                    }
                }
            }
        }
        compose.waitForIdle()

        val micNode = compose.onNodeWithContentDescription(Strings.composerStartVoiceInput())
        val rect = micNode.fetchSemanticsNode().boundsInRoot
        val density = compose.density
        val insetPx = with(density) { 2.dp.toPx() }
        val minTouchPx = with(density) { 47.99.dp.toPx() }
        assertTrue("Composer 内 MicButton 热区宽 >= 48dp", rect.width >= minTouchPx)
        assertTrue("Composer 内 MicButton 热区高 >= 48dp", rect.height >= minTouchPx)

        // 实测 36dp 视觉圆外 6dp 透明围裙（距热区上/下/左缘 2dp，即视觉圆外 4dp）均可真实触达 talkGesture
        val apronPoints =
            listOf(
                "top-apron" to Offset((rect.left + rect.right) / 2f, rect.top + insetPx),
                "bottom-apron" to Offset((rect.left + rect.right) / 2f, rect.bottom - insetPx),
                "left-apron" to Offset(rect.left + insetPx, (rect.top + rect.bottom) / 2f),
            )
        apronPoints.forEachIndexed { idx, (name, point) ->
            compose.onRoot().performTouchInput { click(point) }
            advanceUi(100)
            assertEquals("MicButton 透明围裙($name) 真实指针点击应触发录音", idx + 1, engine.startCount)
            compose.runOnUiThread { talk.cancel() }
            advanceUi(100)
        }
    }

    @Test
    fun composerFullScreenEditorExposesHeadingAndFieldLabel() {
        val runtime = Fixtures.readyRuntime(app)
        val draft = TextFieldState()
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    ComposerFullScreenEditor(
                        show = true,
                        onDismiss = {},
                        state = draft,
                        busy = false,
                        enabled = true,
                        sendEnabled = false,
                        textStyle = TextStyle.Default,
                        attachments = emptyStableList(),
                        files = emptyStableList(),
                        onRemoveAttachment = {},
                        onRemoveFile = {},
                        onSend = {},
                        onStop = {},
                        slash = ComposerSlashState(),
                        onPickSlash = {},
                        mention = ComposerMentionState(),
                        onPickMention = {},
                        talk = null,
                        harness = Harnesses.DEFAULT,
                        clearOnSend = true,
                    )
                }
            }
        }
        compose.waitForIdle()

        val titleNode = compose.onNodeWithText(Strings.composerExpandEditor()).fetchSemanticsNode()
        assertTrue("全屏编辑器标题必须暴露 Heading 语义", SemanticsProperties.Heading in titleNode.config)
        val fieldNode = compose.onNode(hasSetTextAction()).fetchSemanticsNode()
        val fieldDesc = fieldNode.config.getOrNull(SemanticsProperties.ContentDescription)
        assertTrue("全屏编辑器 EditText 必须具备无障碍标签", !fieldDesc.isNullOrEmpty())
        val placeholderNode = compose.onNodeWithText(fieldDesc!!.first()).fetchSemanticsNode()
        assertTrue(
            "全屏编辑器占位文本应对读屏隐藏防重复朗读",
            SemanticsProperties.HideFromAccessibility in placeholderNode.config,
        )
    }

    @Test
    fun pr09AndPr10ControlsExposeHeadingsRolesAnd48dpTargets() {
        val runtime = Fixtures.readyRuntime(app)
        var screen by mutableStateOf("table")
        val sampleTable =
            MarkdownTable(
                start = 0,
                alignments = emptyList(),
                header = listOf(MarkdownTableCell(0, AnnotatedString("Col1"), emptyList())),
                rows = listOf(listOf(MarkdownTableCell(1, AnnotatedString("Val1"), emptyList()))),
            )
        val sampleMath =
            MarkdownMath(
                start = 0,
                latex = "x^2 + y^2 = z^2",
                source = "\$\$x^2 + y^2 = z^2\$\$",
                layout = null,
            )
        val sampleDiff1 =
            FileDiff(
                created = false,
                path = "src/A.kt",
                numbered = true,
                hunks =
                    listOf(DiffHunk(listOf(DiffLine(DiffKind.Added, "val a = 1", newLine = 1)))),
            )
        val sampleDiff2 =
            FileDiff(
                created = false,
                path = "src/B.kt",
                numbered = true,
                hunks =
                    listOf(DiffHunk(listOf(DiffLine(DiffKind.Added, "val b = 2", newLine = 1)))),
            )
        val sampleTerm =
            ToolTerminalBlock(terminalId = "t1", command = "go test ./...", output = "PASS\n")
        val sampleQuestionPrompt =
            PermissionRequest(
                requestId = "q-a11y",
                toolName = "AskUserQuestion",
                input = JsonObject(emptyMap()),
                questions =
                    listOf(
                        Question(
                            question = "选择方案？",
                            header = "步骤一",
                            options = listOf(QuestionOption("A", "")),
                            multiSelect = false,
                        ),
                        Question(
                            question = "确认范围？",
                            header = "步骤二",
                            options = listOf(QuestionOption("B", "")),
                            multiSelect = false,
                        ),
                    ),
            )
        val sampleToolPrompt =
            PermissionRequest(
                requestId = "p-a11y",
                toolName = "Bash",
                input = JsonObject(emptyMap()),
            )
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    when (screen) {
                        "table" -> TableFullScreenPage(table = sampleTable, onBack = {})
                        "math" -> MathFullScreenPage(math = sampleMath, onBack = {})
                        "multidiff" ->
                            MultiFileDiffPage(
                                target = MultiFileDiffTarget(listOf(sampleDiff1, sampleDiff2)),
                                onBack = {},
                            )
                        "terminal" -> TerminalFullScreenPage(terminal = sampleTerm, onBack = {})
                        "subagent" ->
                            SubagentPage(
                                log =
                                    ConvSubagent(
                                        toolUseId = "sub-a11y",
                                        state = SubagentState.Running,
                                    ),
                                onBack = {},
                                canSendFollowUp = true,
                                onSendFollowUp = { Result.success(Unit) },
                            )
                        "prompt" ->
                            Scaffold {
                                Column(Modifier.fillMaxSize().padding(16.dp)) {
                                    CompactInlineAction(
                                        icon = MiuixSymbolIcons.GridView,
                                        label = Strings.markdownFullscreen(),
                                        active = false,
                                        onClick = {},
                                    )
                                    FilterPillRow(
                                        selected = "all",
                                        onSelect = {},
                                    ) {
                                        option("all", Strings.sidebarFilterAll())
                                        option("active", Strings.sidebarFilterActive())
                                    }
                                    PendingPromptBar(
                                        prompt = sampleToolPrompt,
                                        onExpand = {},
                                        onQuickDeny = {},
                                        onQuickAllow = {},
                                    )
                                    PromptSheet(
                                        prompt = sampleQuestionPrompt,
                                        onReply = { _, _ -> },
                                        onElicit = { _, _, _, _ -> },
                                        onMinimize = {},
                                    )
                                }
                            }
                    }
                }
            }
        }
        compose.waitForIdle()

        // 1. TableFullScreenPage 标题具备 Heading（来自 MiuixPageScaffold SmallTopAppBar）
        assertTrue(
            "TableFullScreenPage 顶栏应暴露 Heading",
            compose
                .onNode(
                    SemanticsMatcher.keyIsDefined(SemanticsProperties.Heading) and
                        hasAnyDescendant(hasText(Strings.filePreviewModeTable())),
                    useUnmergedTree = true,
                )
                .fetchSemanticsNode()
                .config
                .contains(SemanticsProperties.Heading),
        )

        // 2. MathFullScreenPage 标题具备 Heading
        screen = "math"
        compose.waitForIdle()
        assertTrue(
            "MathFullScreenPage 顶栏应暴露 Heading",
            compose
                .onNode(
                    SemanticsMatcher.keyIsDefined(SemanticsProperties.Heading) and
                        hasAnyDescendant(hasText(Strings.markdownMathTitle())),
                    useUnmergedTree = true,
                )
                .fetchSemanticsNode()
                .config
                .contains(SemanticsProperties.Heading),
        )

        // 3. MultiFileDiffPage 标题具备 Heading，且文件 Tab 胶囊具备 Role.Tab、selected 与 >=48×48dp 热区
        screen = "multidiff"
        compose.waitForIdle()
        val tabNode = compose.onNodeWithText("B.kt")
        assertEquals(
            Role.Tab,
            tabNode.fetchSemanticsNode().config.getOrNull(SemanticsProperties.Role),
        )
        assertEquals(
            false,
            tabNode.fetchSemanticsNode().config.getOrNull(SemanticsProperties.Selected),
        )
        val tabBounds = tabNode.getBoundsInRoot()
        assertTrue(
            "MultiFileDiffPage Tab 宽 >= 48dp（实际 ${tabBounds.width}）",
            tabBounds.width >= 47.99.dp,
        )
        assertTrue(
            "MultiFileDiffPage Tab 高 >= 48dp（实际 ${tabBounds.height}）",
            tabBounds.height >= 47.99.dp,
        )

        // 4. TerminalFullScreenPage 标题具备 Heading
        screen = "terminal"
        compose.waitForIdle()
        assertTrue(
            "TerminalFullScreenPage 顶栏应暴露 Heading",
            compose
                .onNode(
                    SemanticsMatcher.keyIsDefined(SemanticsProperties.Heading) and
                        hasAnyDescendant(hasText("go test ./...")),
                    useUnmergedTree = true,
                )
                .fetchSemanticsNode()
                .config
                .contains(SemanticsProperties.Heading),
        )

        // 5. SubagentPage 自定义标题暴露 Heading，追问输入栏暴露 EditText 标签、隐藏占位与 >=48×48dp 发送钮
        screen = "subagent"
        compose.waitForIdle()
        val subTitle = compose.onNodeWithText(Strings.chatSubagent()).fetchSemanticsNode()
        assertTrue("SubagentPage 自定义标题必须暴露 Heading", SemanticsProperties.Heading in subTitle.config)
        val followField = compose.onNode(hasSetTextAction()).fetchSemanticsNode()
        assertEquals(
            listOf(Strings.subagentSendHint()),
            followField.config.getOrNull(SemanticsProperties.ContentDescription),
        )
        val followPlaceholder =
            compose.onNodeWithText(Strings.subagentSendHint()).fetchSemanticsNode()
        assertTrue(
            "SubagentFollowUpBar 占位应对读屏隐藏",
            SemanticsProperties.HideFromAccessibility in followPlaceholder.config,
        )
        val followSendBounds =
            compose.onNodeWithContentDescription(Strings.composerSend()).getBoundsInRoot()
        assertTrue(
            "SubagentFollowUpBar 发送钮宽 >= 48dp（实际 ${followSendBounds.width}）",
            followSendBounds.width >= 47.99.dp,
        )
        assertTrue(
            "SubagentFollowUpBar 发送钮高 >= 48dp（实际 ${followSendBounds.height}）",
            followSendBounds.height >= 47.99.dp,
        )

        // 6. CompactInlineAction + PendingPromptBar 快捷胶囊 + PromptSheet 收起钮与步骤 Tab 均 >= 48×48dp
        screen = "prompt"
        compose.waitForIdle()
        val inlineActionBounds =
            compose.onNodeWithText(Strings.markdownFullscreen()).getBoundsInRoot()
        assertTrue(
            "CompactInlineAction 宽 >= 48dp（实际 ${inlineActionBounds.width}）",
            inlineActionBounds.width >= 47.99.dp,
        )
        assertTrue(
            "CompactInlineAction 高 >= 48dp（实际 ${inlineActionBounds.height}）",
            inlineActionBounds.height >= 47.99.dp,
        )
        val filterAllNode = compose.onNodeWithText(Strings.sidebarFilterAll())
        assertEquals(
            Role.RadioButton,
            filterAllNode.fetchSemanticsNode().config.getOrNull(SemanticsProperties.Role),
        )
        assertEquals(
            true,
            filterAllNode.fetchSemanticsNode().config.getOrNull(SemanticsProperties.Selected),
        )
        val filterAllBounds = filterAllNode.getBoundsInRoot()
        assertTrue(
            "FilterPillRow 快捷筛选胶囊高 >= 48dp（实际 ${filterAllBounds.height}）",
            filterAllBounds.height >= 47.99.dp,
        )
        val quickDenyBounds = compose.onNodeWithText(Strings.composerDeny()).getBoundsInRoot()
        assertTrue(
            "PendingPromptBar 拒绝胶囊宽 >= 48dp（实际 ${quickDenyBounds.width}）",
            quickDenyBounds.width >= 47.99.dp,
        )
        assertTrue(
            "PendingPromptBar 拒绝胶囊高 >= 48dp（实际 ${quickDenyBounds.height}）",
            quickDenyBounds.height >= 47.99.dp,
        )
        val minimizeBounds =
            compose.onNodeWithContentDescription(Strings.promptMinimize()).getBoundsInRoot()
        assertTrue(
            "PromptMinimizeAction 宽 >= 48dp（实际 ${minimizeBounds.width}）",
            minimizeBounds.width >= 47.99.dp,
        )
        assertTrue(
            "PromptMinimizeAction 高 >= 48dp（实际 ${minimizeBounds.height}）",
            minimizeBounds.height >= 47.99.dp,
        )
        val stepChip = compose.onNodeWithText("步骤一")
        assertEquals(
            Role.Tab,
            stepChip.fetchSemanticsNode().config.getOrNull(SemanticsProperties.Role),
        )
        assertEquals(
            true,
            stepChip.fetchSemanticsNode().config.getOrNull(SemanticsProperties.Selected),
        )
        val stepChipBounds = stepChip.getBoundsInRoot()
        assertTrue(
            "QuestionStepChip 宽 >= 48dp（实际 ${stepChipBounds.width}）",
            stepChipBounds.width >= 47.99.dp,
        )
        assertTrue(
            "QuestionStepChip 高 >= 48dp（实际 ${stepChipBounds.height}）",
            stepChipBounds.height >= 47.99.dp,
        )
    }

    @Test
    fun uiautomatorZeroTargetsAndZeroDuplicateSpeechRegression() {
        val runtime = Fixtures.readyRuntime(app)
        val longAnswerWithTable = buildString {
            for (i in 1..4) {
                append("第 $i 段用于触发块级展平并验证表尾与消息动作栏之间无热区裁切。\n\n")
            }
            append("| Col1 | Col2 | Col3 | Col4 |\n")
            append("| --- | --- | --- | --- |\n")
            append("| a1 | b1 | c1 | d1 |\n")
            append("| a2 | b2 | c2 | d2 |")
        }
        runtime.showChat(
            "Uiautomator Zero",
            listOf(
                UserItem("u1", "展示富文本"),
                AnswerItem("a1", longAnswerWithTable, streaming = false),
            ),
        )
        runtime.conversations.current.core {
            it.copy(
                mode = ConvMode(user = "auto", shown = "auto"),
                effort = "medium",
                appliedEffort = "medium",
                effortLevels = listOf("low", "medium", "high"),
                composerModel =
                    ComposerModelMenu(
                        available = true,
                        canOpen = true,
                        chosen = "pro",
                        chosenName = "Gemini Pro Fake",
                        iconKey = "gemini",
                        latest = listOf(ComposerModelChoice("pro", "Gemini Pro Fake")),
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
        val elicit =
            ElicitationRequest(
                requestId = "e-zero",
                server = "deploy-mcp",
                message = "Select deployment target options",
                fields =
                    listOf(
                        ElicitField(
                            key = "env",
                            title = "Environment",
                            description = "",
                            required = true,
                            kind = ElicitField.Kind.Single,
                            choices =
                                listOf(
                                    ElicitField.Choice("staging", "staging"),
                                    ElicitField.Choice("prod", "prod"),
                                ),
                        ),
                    ),
            )
        val drawerSessions =
            listOf(
                SessionSummary(
                    id = "s-agy-idle",
                    file = "/w/s-agy-idle.jsonl",
                    cwd = "/home",
                    title = "A11y Rich Chat",
                    preview = "",
                    updated = 200L,
                    backend = Fixtures.workstation.id,
                    harness = Harnesses.AGY,
                    live = true,
                ),
            )
        var mode by mutableStateOf("chat")
        var minimizedCount = 0
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    when (mode) {
                        "chat" -> ChatScreen(onOpenPane = {}, onOpenSettings = {})
                        "drawer" ->
                            TestSessionPane(
                                sessions = drawerSessions,
                                statusOf = { SessionStatus(SessionStatus.Activity.Idle) },
                            )
                        "elicit" ->
                            Scaffold {
                                PromptSheet(
                                    prompt = elicit,
                                    onReply = { _, _ -> },
                                    onElicit = { _, _, _, _ -> },
                                    onMinimize = { minimizedCount++ },
                                )
                            }
                    }
                }
            }
        }
        awaitUi { staticMarkdownDocumentCache.hasContent(longAnswerWithTable) }
        advanceUi(300)

        // 1. 1220px@520dpi 宽度下底栏左 5 键 + 右 2 键全部 >= 48.0×48.0dp 且相邻零像素重叠
        val left5 =
            listOf(
                Strings.composerAttach(),
                Strings.composerPermissionMode(permissionModeLabel("auto", Harnesses.AGY)),
                Strings.composerModelDescription("Gemini Pro Fake"),
                Strings.composerEffortDescription(
                    com.dzshzx.zeta.core.effortLabel("medium").orEmpty(),
                ),
                Strings.composerContextUsagePercent(42),
            )
        val leftBounds = left5.map { compose.onNodeWithContentDescription(it).getBoundsInRoot() }
        for (i in left5.indices) {
            assertTrue(
                "${left5[i]} 宽应 >= 48dp（实际 ${leftBounds[i].width}）",
                leftBounds[i].width >= 47.99.dp,
            )
            assertTrue(
                "${left5[i]} 高应 >= 48dp（实际 ${leftBounds[i].height}）",
                leftBounds[i].height >= 47.99.dp,
            )
            if (i > 0) {
                assertTrue(
                    "相邻底栏键零像素重叠：${left5[i - 1]}.right=${leftBounds[i - 1].right} <= ${left5[i]}.left=${leftBounds[i].left}",
                    leftBounds[i - 1].right <= leftBounds[i].left + 0.01.dp,
                )
            }
        }
        val sendBounds =
            compose.onNodeWithContentDescription(Strings.composerSend()).getBoundsInRoot()
        assertTrue(
            "发送键 >= 48×48dp（实际 $sendBounds）",
            sendBounds.width >= 47.99.dp && sendBounds.height >= 47.99.dp,
        )

        // 2. 展平回答中表格「全屏」与消息动作栏「复制」均 >= 48×48dp、零左缘裁切且上下互不遮挡
        val fullscreenBounds =
            compose.onNodeWithText(Strings.markdownFullscreen()).getBoundsInRoot()
        val copyBounds =
            compose.onNodeWithContentDescription(Strings.commonCopy()).getBoundsInRoot()
        assertTrue(
            "表格全屏钮 >= 48×48dp（实际 ${fullscreenBounds.width}×${fullscreenBounds.height}）",
            fullscreenBounds.width >= 47.99.dp && fullscreenBounds.height >= 47.99.dp,
        )
        assertTrue(
            "展平回答复制钮 >= 48×48dp 且不越出左屏边（实际 left=${copyBounds.left}, ${copyBounds.width}×${copyBounds.height}）",
            copyBounds.left >= 0.dp &&
                copyBounds.width >= 47.99.dp &&
                copyBounds.height >= 47.99.dp,
        )
        assertTrue(
            "表格操作条底缘不应与下方消息动作栏重叠：fullscreen.bottom=${fullscreenBounds.bottom}, copy.top=${copyBounds.top}",
            fullscreenBounds.bottom <= copyBounds.top + 0.01.dp,
        )

        // 3. drawer SessionRow 无内部 ContentDescription 与文本混排重复朗读，且保留状态语义
        mode = "drawer"
        compose.waitForIdle()
        val rowNode = compose.onNodeWithText("A11y Rich Chat").fetchSemanticsNode()
        assertTrue(
            "SessionRow 不应同时合并子图标 ContentDescription 与文本，实际 desc=${rowNode.config.getOrNull(SemanticsProperties.ContentDescription)}",
            rowNode.config.getOrNull(SemanticsProperties.ContentDescription).isNullOrEmpty(),
        )
        assertEquals(
            Strings.sidebarStatusIdle(),
            rowNode.config.getOrNull(SemanticsProperties.StateDescription),
        )

        // 4. elicitation_sheet 不再有包裹整张弹层的 clickable 祖先，保留 48×48dp 收起钮与点击暗幕收起
        mode = "elicit"
        compose.waitForIdle()
        val minimizeNode =
            compose.onNodeWithContentDescription(Strings.promptMinimize()).fetchSemanticsNode()
        var ancestor = minimizeNode.parent
        while (ancestor != null) {
            assertFalse(
                "ElicitationSheet 不应存在带 OnClick 动作包裹整张弹层的祖先节点",
                SemanticsActions.OnClick in ancestor.config,
            )
            ancestor = ancestor.parent
        }
        val minBounds =
            compose.onNodeWithContentDescription(Strings.promptMinimize()).getBoundsInRoot()
        assertTrue(
            "ElicitationSheet 收起钮 >= 48×48dp（实际 ${minBounds.width}×${minBounds.height}）",
            minBounds.width >= 47.99.dp && minBounds.height >= 47.99.dp,
        )
        // 点击顶部暗幕（远离底部弹层）仍正常触发 onMinimize
        compose.onRoot().performTouchInput { click(Offset(center.x, 40f)) }
        compose.waitForIdle()
        assertEquals("点击暗幕应正常收起弹层", 1, minimizedCount)
    }
}
