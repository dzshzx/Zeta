package com.dzshzx.zeta.ui.chat

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.input.TextFieldState
import androidx.compose.foundation.verticalScroll
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.test.assertCountEquals
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.getBoundsInRoot
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.text.TextRange
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.height
import com.dzshzx.zeta.core.AnswerItem
import com.dzshzx.zeta.core.Attachment
import com.dzshzx.zeta.core.ContextLevel
import com.dzshzx.zeta.core.Conversation
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.PermissionRequest
import com.dzshzx.zeta.core.UsageView
import com.dzshzx.zeta.core.UserItem
import com.dzshzx.zeta.core.conv.ComposerModelChoice
import com.dzshzx.zeta.core.conv.ComposerModelMenu
import com.dzshzx.zeta.core.conv.ConvMessage
import com.dzshzx.zeta.core.conv.ConvMode
import com.dzshzx.zeta.core.core
import com.dzshzx.zeta.core.effortLabel
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.CrewSamples
import com.dzshzx.zeta.ui.Fixtures
import com.dzshzx.zeta.ui.Fixtures.showChat
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.LocalHubBridge
import com.dzshzx.zeta.ui.components.ProvideAppModules
import com.dzshzx.zeta.ui.components.emptyStableList
import kotlin.math.abs
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import org.robolectric.annotation.GraphicsMode
import top.yukonga.miuix.kmp.basic.Scaffold

@GraphicsMode(GraphicsMode.Mode.NATIVE)
class ChatBottomBarLayoutContractTest : ComposeUiTest() {
    @Test
    fun compactBoundedViewportNeverClipsActionRowAttachmentsOrMinimizedPrompt() {
        val runtime = Fixtures.readyRuntime(app)
        runtime.showChat(
            "紧凑底栏契约",
            listOf(UserItem("u1", "你好"), AnswerItem("a1", "在的。", streaming = false)),
        )
        val prompt =
            PermissionRequest(
                requestId = "req-compact-1",
                toolName = "Bash",
                input = JsonObject(mapOf("command" to JsonPrimitive("git status"))),
            )
        val conversation = runtime.conversations.current
        conversation.core {
            it.copy(
                busy = true,
                process = true,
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
                swarmCrew = CrewSamples.crew,
                prompts = listOf(prompt),
                queued =
                    listOf(
                        ConvMessage("q1", "排队消息一", canCancel = true),
                        ConvMessage("q2", "排队消息二", canCancel = true),
                    ),
            )
        }
        val draft = runtime.drafts.of(conversation)
        draft.input.edit {
            replace(0, length, "第 1 行\n第 2 行\n第 3 行\n第 4 行\n第 5 行\n第 6 行")
        }
        draft.attachments.add(Attachment("shot-1", ImageBitmap(8, 8), "image/jpeg", "AAAA"))

        val flow = ChatFlowState().apply { minimizePrompt(prompt) }
        var viewportHeight by mutableStateOf(720.dp)

        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    Scaffold {
                        Box(
                            modifier = Modifier.size(width = 360.dp, height = viewportHeight),
                            contentAlignment = Alignment.BottomCenter,
                        ) {
                            val listState = rememberLazyListState()
                            val follow = rememberFollowBottom(listState, following = true)
                            val promptsUi = rememberPromptsUi(draft.input)
                            val pathAttach = remember { PathAttach() }
                            val bridge = LocalHubBridge.current
                            val sink = remember {
                                IntakeSink(
                                    deviceSettings = runtime.deviceSettings,
                                    platform = runtime.platform,
                                    bridge = bridge,
                                    scope = runtime.drafts.scope,
                                    draft = draft,
                                    maxImages = 4,
                                    backend = conversation.backend,
                                )
                            }
                            val pickers = rememberAttachmentPickers(sink::addFiles)
                            val find = remember { ChatFindState() }
                            val focus = remember { FocusRequester() }
                            val backToBottom = remember { BackToBottomOverlayState() }
                            ConversationBottomOverlay(
                                conversation = conversation,
                                hasItems = true,
                                draft = draft,
                                follow = follow,
                                prompts = promptsUi,
                                pathAttach = pathAttach,
                                pickers = pickers,
                                sink = sink,
                                find = find,
                                paneOpen = false,
                                flow = flow,
                                composerFocus = focus,
                                onOpenHarnessConfig = null,
                                backToBottom = backToBottom,
                                bottomInsets = WindowInsets(0, 0, 0, 0),
                            )
                        }
                    }
                }
            }
        }
        compose.waitForIdle()

        // 先展开蜂群停靠栏与排队条，确保紧凑视口下三者叠加同时处于展开态
        compose.onNodeWithTag(SwarmDockTag).performClick()
        compose.onNodeWithText(Strings.chatQueuedCount(2)).performClick()
        advanceUi(400)
        compose.onNodeWithText("hub-delta").assertIsDisplayed()
        compose.onNodeWithText("排队消息二").assertIsDisplayed()

        // 收紧为 360dp x 240dp 显式有界视口
        compose.runOnIdle { viewportHeight = 240.dp }
        advanceUi(200)

        val actionDescriptions =
            listOf(
                Strings.composerAttach(),
                Strings.composerPermissionMode(permissionModeLabel("auto", Harnesses.AGY)),
                Strings.composerModelDescription("Opus"),
                Strings.composerEffortDescription(effortLabel("high").orEmpty()),
                Strings.composerContextUsagePercent(42),
                Strings.composerSend(),
            )
        for (desc in actionDescriptions) {
            val bounds =
                compose.onNodeWithContentDescription(desc).assertIsDisplayed().getBoundsInRoot()
            assertEquals("底栏按键 $desc 必须保持完整 36dp 高度", 36f, bounds.height.value, 0.5f)
            assertTrue(
                "底栏按键 $desc 必须位于 240dp 视口内（实际 $bounds）",
                bounds.top >= (-0.5).dp && bounds.bottom <= 240.5.dp,
            )
        }

        // 附件移除键必须始终可见且在视口内（P0 红线：附件永不静默隐藏）
        val removeBounds =
            compose
                .onNodeWithContentDescription(Strings.composerRemove())
                .assertIsDisplayed()
                .getBoundsInRoot()
        assertTrue(
            "附件移除键必须在视口内（实际 $removeBounds）",
            removeBounds.top >= (-0.5).dp && removeBounds.bottom <= 240.5.dp,
        )

        // 最小化审批操作键必须始终可见且在视口内
        val denyBounds =
            compose.onNodeWithText(Strings.composerDeny()).assertIsDisplayed().getBoundsInRoot()
        val allowBounds =
            compose.onNodeWithText(Strings.composerAllow()).assertIsDisplayed().getBoundsInRoot()
        assertTrue(
            "最小化审批拒绝键必须在视口内（实际 $denyBounds）",
            denyBounds.top >= (-0.5).dp && denyBounds.bottom <= 240.5.dp,
        )
        assertTrue(
            "最小化审批允许键必须在视口内（实际 $allowBounds）",
            allowBounds.top >= (-0.5).dp && allowBounds.bottom <= 240.5.dp,
        )

        // 全屏展开键与发送键水平中轴保持对齐（dx <= 8px）
        val expandBounds =
            compose
                .onNodeWithContentDescription(Strings.composerExpandEditor())
                .assertIsDisplayed()
                .getBoundsInRoot()
        val sendBounds =
            compose.onNodeWithContentDescription(Strings.composerSend()).getBoundsInRoot()
        val expandCenterX =
            with(compose.density) { ((expandBounds.left + expandBounds.right) / 2).toPx() }
        val sendCenterX =
            with(compose.density) { ((sendBounds.left + sendBounds.right) / 2).toPx() }
        assertTrue(
            "展开键与发送键水平中轴偏差应 <= 8px（实际 ${abs(expandCenterX - sendCenterX)}px）",
            abs(expandCenterX - sendCenterX) <= 8f,
        )
    }

    @Test
    fun sixLineDraftWithAtMentionKeepsSuggestionsAndSendButtonVisibleInBoundedViewport() {
        val text = "第 1 行\n第 2 行\n第 3 行\n第 4 行\n第 5 行\n第 6 行 @comp"
        val draft = TextFieldState(text, TextRange(text.length))
        val mention =
            ComposerMentionState(
                query = "comp",
                suggestions =
                    listOf(
                        MentionFileEntry("ui/chat/Composer.kt", "Composer.kt"),
                        MentionFileEntry(
                            "ui/chat/ComposerFileMention.kt",
                            "ComposerFileMention.kt",
                        ),
                    ),
            )

        compose.setContent {
            ZetaTheme {
                Box(
                    modifier = Modifier.size(width = 360.dp, height = 240.dp),
                    contentAlignment = Alignment.BottomCenter,
                ) {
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
                        mention = mention,
                    )
                }
            }
        }
        compose.waitForIdle()

        val suggestionBounds =
            compose.onNodeWithText("@Composer.kt").assertIsDisplayed().getBoundsInRoot()
        assertTrue(
            "@补全项必须在 240dp 视口内（实际 $suggestionBounds）",
            suggestionBounds.top >= (-0.5).dp && suggestionBounds.bottom <= 240.5.dp,
        )

        val sendBounds =
            compose
                .onNodeWithContentDescription(Strings.composerSend())
                .assertIsDisplayed()
                .getBoundsInRoot()
        assertEquals("发送键必须保持完整 36dp 高度", 36f, sendBounds.height.value, 0.5f)
        assertTrue(
            "发送键必须在 240dp 视口内（实际 $sendBounds）",
            sendBounds.top >= (-0.5).dp && sendBounds.bottom <= 240.5.dp,
        )
    }

    @Test
    fun boundedViewportKeepsQueueStripHeaderWithMentionAttachmentsAndSendButton() {
        val runtime = Fixtures.readyRuntime(app)
        runtime.showChat(
            "排队与补全共存",
            listOf(UserItem("u1", "你好"), AnswerItem("a1", "在的。", streaming = false)),
        )
        val conversation = runtime.conversations.current
        conversation.core {
            it.copy(
                busy = true,
                queued =
                    listOf(
                        ConvMessage("q1", "排队消息一", canCancel = true),
                        ConvMessage("q2", "排队消息二", canCancel = true),
                    ),
            )
        }
        val text = "第 1 行\n第 2 行\n第 3 行\n第 4 行\n第 5 行\n第 6 行 @comp"
        val draft = TextFieldState(text, TextRange(text.length))
        val attachment = Attachment("shot-queue", ImageBitmap(8, 8), "image/jpeg", "AAAA")
        val mention =
            ComposerMentionState(
                query = "comp",
                suggestions =
                    listOf(
                        MentionFileEntry("ui/chat/Composer.kt", "Composer.kt"),
                        MentionFileEntry(
                            "ui/chat/ComposerFileMention.kt",
                            "ComposerFileMention.kt",
                        ),
                    ),
            )

        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    Scaffold {
                        Box(
                            modifier = Modifier.size(width = 360.dp, height = 340.dp),
                            contentAlignment = Alignment.BottomCenter,
                        ) {
                            BottomBarColumn(
                                keepHeaderInAnchor = false,
                                hasHeaderContent = false,
                                hasQueueContent = true,
                                hasAttachments = true,
                                onHeights = { _, _ -> },
                                header = {},
                                prompt = {},
                                queue = {
                                    QueueStrip(
                                        queued = conversation.queued,
                                        steering = false,
                                        onSteer = {},
                                        onRecall = {},
                                        onRemove = {},
                                    )
                                },
                                composer = {
                                    Composer(
                                        state = draft,
                                        busy = true,
                                        enabled = true,
                                        attachments =
                                            com.dzshzx.zeta.ui.components.StableList(
                                                listOf(attachment),
                                            ),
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
                                        mention = mention,
                                    )
                                },
                            )
                        }
                    }
                }
            }
        }
        compose.waitForIdle()

        val queueHeaderBounds =
            compose.onNodeWithText(Strings.chatQueuedCount(2)).assertIsDisplayed().getBoundsInRoot()
        assertTrue(
            "QueueStrip 单行头部不得被补全饿死（实际 $queueHeaderBounds）",
            queueHeaderBounds.top >= (-0.5).dp && queueHeaderBounds.bottom <= 340.5.dp,
        )
        val suggestionBounds =
            compose.onNodeWithText("@Composer.kt").assertIsDisplayed().getBoundsInRoot()
        assertTrue(
            "@补全项必须在 340dp 视口内（实际 $suggestionBounds）",
            suggestionBounds.top >= (-0.5).dp && suggestionBounds.bottom <= 340.5.dp,
        )
        val removeBounds =
            compose
                .onNodeWithContentDescription(Strings.composerRemove())
                .assertIsDisplayed()
                .getBoundsInRoot()
        assertTrue(
            "附件删除钮必须在 340dp 视口内（实际 $removeBounds）",
            removeBounds.top >= (-0.5).dp && removeBounds.bottom <= 340.5.dp,
        )
        val sendBounds =
            compose
                .onNodeWithContentDescription(Strings.composerSend())
                .assertIsDisplayed()
                .getBoundsInRoot()
        assertEquals("发送键必须保持完整 36dp 高度", 36f, sendBounds.height.value, 0.5f)
        assertTrue(
            "发送键必须在 340dp 视口内（实际 $sendBounds）",
            sendBounds.top >= (-0.5).dp && sendBounds.bottom <= 340.5.dp,
        )
    }

    @Test
    fun compactHeightWithAttachmentsAndMentionStillShowsSuggestionsAndSendButton() {
        val text = "第 1 行\n第 2 行\n第 3 行\n第 4 行\n第 5 行\n第 6 行 @comp"
        val draft = TextFieldState(text, TextRange(text.length))
        val attachment = Attachment("shot-compact-at", ImageBitmap(8, 8), "image/jpeg", "AAAA")
        val mention =
            ComposerMentionState(
                query = "comp",
                suggestions =
                    listOf(
                        MentionFileEntry("ui/chat/Composer.kt", "Composer.kt"),
                        MentionFileEntry(
                            "ui/chat/ComposerFileMention.kt",
                            "ComposerFileMention.kt",
                        ),
                    ),
            )

        compose.setContent {
            ZetaTheme {
                Box(
                    modifier = Modifier.size(width = 360.dp, height = 196.dp),
                    contentAlignment = Alignment.BottomCenter,
                ) {
                    Composer(
                        state = draft,
                        busy = false,
                        enabled = true,
                        attachments = com.dzshzx.zeta.ui.components.StableList(listOf(attachment)),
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
                        mention = mention,
                    )
                }
            }
        }
        compose.waitForIdle()

        val suggestionBounds =
            compose.onNodeWithText("@Composer.kt").assertIsDisplayed().getBoundsInRoot()
        assertTrue(
            "196dp 紧缩高度下 @补全项必须可见（实际 $suggestionBounds）",
            suggestionBounds.top >= (-0.5).dp && suggestionBounds.bottom <= 196.5.dp,
        )
        val removeBounds =
            compose
                .onNodeWithContentDescription(Strings.composerRemove())
                .assertIsDisplayed()
                .getBoundsInRoot()
        assertTrue(
            "196dp 紧缩高度下附件移除钮必须可见（实际 $removeBounds）",
            removeBounds.top >= (-0.5).dp && removeBounds.bottom <= 196.5.dp,
        )
        val sendBounds =
            compose
                .onNodeWithContentDescription(Strings.composerSend())
                .assertIsDisplayed()
                .getBoundsInRoot()
        assertEquals("发送键必须保持完整 36dp 高度", 36f, sendBounds.height.value, 0.5f)
        assertTrue(
            "发送键必须在 196dp 视口内（实际 $sendBounds）",
            sendBounds.top >= (-0.5).dp && sendBounds.bottom <= 196.5.dp,
        )
    }

    @Test
    fun crewDockSaveKeyIsolatesAcrossRunsAndConversations() {
        val runtime = Fixtures.readyRuntime(app)
        lateinit var convA: Conversation
        lateinit var convB: Conversation
        compose.runOnUiThread {
            convA =
                Conversation(
                    runtime.conversations,
                    Fixtures.workstation.defaultCwd,
                    "conv-a",
                    "会话 A",
                    backend = Fixtures.workstation.id,
                )
            convB =
                Conversation(
                    runtime.conversations,
                    Fixtures.workstation.defaultCwd,
                    "conv-b",
                    "会话 B",
                    backend = Fixtures.workstation.id,
                )
            convA.core { it.copy(process = true, workflows = listOf(CrewSamples.run)) }
            convB.core { it.copy(process = true, swarmCrew = CrewSamples.crew) }
            runtime.conversations.park(convA)
            runtime.conversations.park(convB)
            runtime.conversations.openConversation("conv-a")
        }

        var activeConversation by mutableStateOf(convA)
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    val listState = rememberLazyListState()
                    val follow = rememberFollowBottom(listState, following = true)
                    ComposerStatusLane(
                        conversation = activeConversation,
                        follow = follow,
                        flow = ChatFlowState(),
                    )
                }
            }
        }
        compose.waitForIdle()

        // 展开会话 A 第一轮工作流 wf-1
        compose.onNodeWithTag(WorkflowDockTag).performClick()
        advanceUi(400)
        compose.onNodeWithText("4/4").assertIsDisplayed()

        // 同会话 wf-1 结束并启动新工作流 wf-2：不得沿用旧展开态
        compose.runOnUiThread {
            convA.core {
                it.copy(
                    workflows =
                        listOf(
                            CrewSamples.finished,
                            CrewSamples.run.copy(id = "wf-2", title = "第二轮工作流"),
                        ),
                )
            }
        }
        advanceUi(400)
        compose.onNodeWithTag(WorkflowDockTag).assertIsDisplayed()
        compose.onAllNodesWithText("4/4").assertCountEquals(0)

        // 展开 wf-2 后结束并开启蜂群：不得误展开蜂群
        compose.onNodeWithTag(WorkflowDockTag).performClick()
        advanceUi(400)
        compose.onNodeWithText("4/4").assertIsDisplayed()
        compose.runOnUiThread {
            convA.core { it.copy(workflows = emptyList(), swarmCrew = CrewSamples.crew) }
        }
        advanceUi(400)
        compose.onNodeWithTag(SwarmDockTag).assertIsDisplayed()
        compose.onAllNodesWithText("hub-delta").assertCountEquals(0)

        // 展开会话 A 蜂群后切到会话 B：会话 B 蜂群不得串台自动展开
        compose.onNodeWithTag(SwarmDockTag).performClick()
        advanceUi(400)
        compose.onNodeWithText("hub-delta").assertIsDisplayed()
        compose.runOnIdle { activeConversation = convB }
        advanceUi(400)
        compose.onNodeWithTag(SwarmDockTag).assertIsDisplayed()
        compose.onAllNodesWithText("hub-delta").assertCountEquals(0)
    }

    @Test
    fun queueStripAndCrewDockCollapseOnTickAndInvokeBeforeExpand() {
        val runtime = Fixtures.readyRuntime(app)
        runtime.conversations.current.core {
            it.copy(process = true, swarmCrew = CrewSamples.crew)
        }
        var collapseTick by mutableIntStateOf(0)
        var queueBeforeExpand = 0
        var crewBeforeExpand = 0

        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    Scaffold {
                        val listState = rememberLazyListState()
                        val follow = rememberFollowBottom(listState, following = true)
                        androidx.compose.foundation.layout.Column {
                            ComposerStatusLane(
                                conversation = runtime.conversations.current,
                                follow = follow,
                                flow = ChatFlowState(),
                                collapsePanelsTick = collapseTick,
                                onBeforeExpandPanel = { crewBeforeExpand++ },
                            )
                            QueueStrip(
                                queued =
                                    listOf(
                                        ConvMessage("q1", "第一条排队消息", canCancel = true),
                                        ConvMessage("q2", "第二条排队消息", canCancel = true),
                                    ),
                                steering = false,
                                onSteer = {},
                                onRecall = {},
                                onRemove = {},
                                collapseTick = collapseTick,
                                onBeforeExpand = { queueBeforeExpand++ },
                            )
                        }
                    }
                }
            }
        }
        compose.waitForIdle()

        // 展开蜂群停靠栏与排队条，均应触发各自的 onBeforeExpand 回调
        compose.onNodeWithTag(SwarmDockTag).performClick()
        compose.onNodeWithText(Strings.chatQueuedCount(2)).performClick()
        advanceUi(400)
        assertEquals(1, crewBeforeExpand)
        assertEquals(1, queueBeforeExpand)
        compose.onNodeWithText("hub-delta").assertIsDisplayed()
        compose.onNodeWithText("第二条排队消息").assertIsDisplayed()

        // 递增 collapseTick，两者均应自动收起为单行，且不再重复触发 onBeforeExpand
        compose.runOnIdle { collapseTick++ }
        advanceUi(400)
        compose.onAllNodesWithText("hub-delta").assertCountEquals(0)
        compose.onAllNodesWithText("第二条排队消息").assertCountEquals(0)
        assertEquals(1, crewBeforeExpand)
        assertEquals(1, queueBeforeExpand)
    }

    @Test
    fun unboundedVerticalScrollKeepsExpandedSwarmDockAndComposerIntact() {
        val runtime = Fixtures.readyRuntime(app)
        val text = "第 1 行\n第 2 行\n第 3 行\n第 4 行\n第 5 行\n第 6 行 @comp"
        val draft = TextFieldState(text, TextRange(text.length))
        val attachment = Attachment("shot-unbounded", ImageBitmap(8, 8), "image/jpeg", "AAAA")
        val mention =
            ComposerMentionState(
                query = "comp",
                suggestions =
                    listOf(
                        MentionFileEntry("ui/chat/Composer.kt", "Composer.kt"),
                        MentionFileEntry(
                            "ui/chat/ComposerFileMention.kt",
                            "ComposerFileMention.kt",
                        ),
                    ),
            )

        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    Scaffold {
                        Column(
                            modifier =
                                Modifier.fillMaxWidth().verticalScroll(rememberScrollState()),
                        ) {
                            BottomBarColumn(
                                keepHeaderInAnchor = true,
                                hasHeaderContent = true,
                                hasAttachments = true,
                                onHeights = { _, _ -> },
                                header = {
                                    CrewDock(
                                        content =
                                            CrewDockContent(
                                                runs = emptyList(),
                                                crew = CrewSamples.crew,
                                            ),
                                        expanded = true,
                                        onToggle = {},
                                        modifier = Modifier.fillMaxWidth(),
                                    )
                                },
                                prompt = {},
                                queue = {},
                                composer = {
                                    Composer(
                                        state = draft,
                                        busy = false,
                                        enabled = true,
                                        attachments =
                                            com.dzshzx.zeta.ui.components.StableList(
                                                listOf(attachment),
                                            ),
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
                                        mention = mention,
                                    )
                                },
                            )
                        }
                    }
                }
            }
        }
        compose.waitForIdle()

        compose.onNodeWithText("hub-delta").assertIsDisplayed()
        compose.onNodeWithText(Strings.swarmOpenBoard()).assertIsDisplayed()
        compose.onNodeWithText("@Composer.kt").assertIsDisplayed()
        compose.onNodeWithContentDescription(Strings.composerRemove()).assertIsDisplayed()
        compose.onNodeWithText("第 1 行", substring = true).assertIsDisplayed()
        val sendBounds =
            compose
                .onNodeWithContentDescription(Strings.composerSend())
                .assertIsDisplayed()
                .getBoundsInRoot()
        assertEquals("无界高度容器内发送键必须保持完整 36dp 高度", 36f, sendBounds.height.value, 0.5f)
    }
}
