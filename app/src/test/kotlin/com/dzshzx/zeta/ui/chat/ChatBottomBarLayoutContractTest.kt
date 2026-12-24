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
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.test.SemanticsNodeInteraction
import androidx.compose.ui.test.assertCountEquals
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.getBoundsInRoot
import androidx.compose.ui.test.hasSetTextAction
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.text.TextRange
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.DpRect
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.height
import androidx.compose.ui.unit.width
import com.dzshzx.zeta.core.AnswerItem
import com.dzshzx.zeta.core.Attachment
import com.dzshzx.zeta.core.ContextLevel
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
import com.dzshzx.zeta.ui.components.StableList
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
                queued = sampleQueued(),
            )
        }
        val draft = runtime.drafts.of(conversation)
        draft.input.edit {
            replace(0, length, "第 1 行\n第 2 行\n第 3 行\n第 4 行\n第 5 行\n第 6 行")
        }
        draft.attachments.add(sampleAttachment("shot-1"))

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
        var sendBounds: DpRect? = null
        for (desc in actionDescriptions) {
            val bounds =
                assertWithinViewport(
                    compose.onNodeWithContentDescription(desc),
                    240.dp,
                    "底栏按键 $desc",
                    expectHeightDp = 36f,
                )
            if (desc == Strings.composerSend()) sendBounds = bounds
        }

        // 附件移除键必须始终可见且在视口内（P0 红线：附件永不静默隐藏）
        assertWithinViewport(
            compose.onNodeWithContentDescription(Strings.composerRemove()),
            240.dp,
            "附件移除键",
        )

        // 最小化审批操作键必须始终可见且在视口内
        assertWithinViewport(compose.onNodeWithText(Strings.composerDeny()), 240.dp, "最小化审批拒绝键")
        assertWithinViewport(compose.onNodeWithText(Strings.composerAllow()), 240.dp, "最小化审批允许键")

        // 全屏展开键与发送键水平中轴保持对齐（dx <= 2.5dp）且展开键本身位于视口内
        val expandBounds =
            assertWithinViewport(
                compose.onNodeWithContentDescription(Strings.composerExpandEditor()),
                240.dp,
                "全屏展开键",
            )
        val resolvedSendBounds = checkNotNull(sendBounds)
        val centerDiffDp =
            abs(
                ((expandBounds.left + expandBounds.right) -
                        (resolvedSendBounds.left + resolvedSendBounds.right))
                    .value / 2f,
            )
        assertTrue(
            "展开键与发送键水平中轴偏差应 <= 2.5dp（实际 ${centerDiffDp}dp）",
            centerDiffDp <= 2.5f,
        )
    }

    @Test
    fun sixLineDraftWithAtMentionKeepsSuggestionsAndSendButtonVisibleInBoundedViewport() {
        val draft = sixLineMentionDraft()
        val mention = sampleMention()

        compose.setContent {
            ZetaTheme {
                Box(
                    modifier = Modifier.size(width = 360.dp, height = 240.dp),
                    contentAlignment = Alignment.BottomCenter,
                ) {
                    StubComposer(state = draft, mention = mention)
                }
            }
        }
        compose.waitForIdle()

        assertWithinViewport(compose.onNodeWithText("@Composer.kt"), 240.dp, "@补全项")
        assertInputFieldVisible(240.dp)
        assertWithinViewport(
            compose.onNodeWithContentDescription(Strings.composerSend()),
            240.dp,
            "发送键",
            expectHeightDp = 36f,
        )
    }

    @Test
    fun boundedViewportKeepsQueueStripHeaderWithMentionAttachmentsAndSendButton() {
        val queued = sampleQueued()
        val draft = sixLineMentionDraft()
        val attachment = sampleAttachment("shot-queue")
        val mention = sampleMention()

        compose.setContent {
            ZetaTheme {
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
                                queued = queued,
                                steering = false,
                                onSteer = {},
                                onRecall = {},
                                onRemove = {},
                            )
                        },
                        composer = {
                            StubComposer(
                                state = draft,
                                busy = true,
                                attachments = listOf(attachment),
                                mention = mention,
                            )
                        },
                    )
                }
            }
        }
        compose.waitForIdle()

        assertWithinViewport(
            compose.onNodeWithText(Strings.chatQueuedCount(2)),
            340.dp,
            "QueueStrip 单行头部",
        )
        assertWithinViewport(compose.onNodeWithText("@Composer.kt"), 340.dp, "@补全项")
        assertInputFieldVisible(340.dp)
        assertWithinViewport(
            compose.onNodeWithContentDescription(Strings.composerRemove()),
            340.dp,
            "附件删除钮",
        )
        assertWithinViewport(
            compose.onNodeWithContentDescription(Strings.composerSend()),
            340.dp,
            "发送键",
            expectHeightDp = 36f,
        )
    }

    @Test
    fun compactHeightWithAttachmentsAndMentionStillShowsSuggestionsAndSendButton() {
        val draft = sixLineMentionDraft()
        val attachment = sampleAttachment("shot-compact-at")
        val mention = sampleMention()

        compose.setContent {
            ZetaTheme {
                Box(
                    modifier = Modifier.size(width = 360.dp, height = 196.dp),
                    contentAlignment = Alignment.BottomCenter,
                ) {
                    StubComposer(
                        state = draft,
                        attachments = listOf(attachment),
                        mention = mention,
                    )
                }
            }
        }
        compose.waitForIdle()

        assertWithinViewport(compose.onNodeWithText("@Composer.kt"), 196.dp, "196dp 紧缩高度下 @补全项")
        assertInputFieldVisible(196.dp)
        assertWithinViewport(
            compose.onNodeWithContentDescription(Strings.composerRemove()),
            196.dp,
            "196dp 紧缩高度下附件移除钮",
        )
        assertWithinViewport(
            compose.onNodeWithContentDescription(Strings.composerSend()),
            196.dp,
            "发送键",
            expectHeightDp = 36f,
        )
    }

    @Test
    fun narrowBandWithHeaderAndQueuePreservesQueuePriorityAndNonZeroBottomInset() {
        val queued = sampleQueued()
        val draft = sixLineMentionDraft()
        var reportedTotalPx = 0
        var reportedAnchorPx = 0
        val insetDp = 48.dp

        compose.setContent {
            ZetaTheme {
                Box(
                    modifier = Modifier.size(width = 360.dp, height = 240.dp),
                    contentAlignment = Alignment.BottomCenter,
                ) {
                    BottomBarColumn(
                        keepHeaderInAnchor = true,
                        hasHeaderContent = true,
                        hasQueueContent = true,
                        hasAttachments = false,
                        bottomInsetPx = { insetDp.roundToPx() },
                        onHeights = { totalPx, anchorPx ->
                            reportedTotalPx = totalPx
                            reportedAnchorPx = anchorPx
                        },
                        header = {
                            CrewDock(
                                content =
                                    CrewDockContent(runs = emptyList(), crew = CrewSamples.crew),
                                expanded = false,
                                onToggle = {},
                                modifier = Modifier.fillMaxWidth(),
                            )
                        },
                        prompt = {},
                        queue = {
                            QueueStrip(
                                queued = queued,
                                steering = false,
                                onSteer = {},
                                onRecall = {},
                                onRemove = {},
                            )
                        },
                        composer = { StubComposer(state = draft, busy = true) },
                    )
                }
            }
        }
        compose.waitForIdle()

        // 240dp 扣除 4dp 顶距、8dp 底距、48dp 安全区后净高 180dp（恰落入 [142dp, 186dp) 区间）：
        // QueueStrip 优先级高于 header，不得被 header 预留饿死成 0px
        assertWithinViewport(
            compose.onNodeWithText(Strings.chatQueuedCount(2)),
            240.dp,
            "窄高区间含非零安全区下 QueueStrip 单行头部",
        )
        assertWithinViewport(
            compose.onNodeWithContentDescription(Strings.composerSend()),
            240.dp,
            "窄高区间含非零安全区下发送键",
            expectHeightDp = 36f,
        )
        val insetPx = with(compose.density) { insetDp.roundToPx() }
        assertTrue("总高上报必须包含非零底部安全区：$reportedTotalPx vs $insetPx", reportedTotalPx > insetPx)
        assertTrue("锚点高上报必须包含非零底部安全区：$reportedAnchorPx vs $insetPx", reportedAnchorPx > insetPx)
    }

    @Test
    fun crampedSuggestionsBelowMinimumHeightAreOmittedCleanly() {
        val draft = sixLineMentionDraft()
        val mention = sampleMention()

        compose.setContent {
            ZetaTheme {
                Box(
                    modifier = Modifier.size(width = 360.dp, height = 112.dp),
                    contentAlignment = Alignment.BottomCenter,
                ) {
                    StubComposer(state = draft, mention = mention)
                }
            }
        }
        compose.waitForIdle()

        // 剩余给补全区的高度不足 32dp 时，整块补全（含分割线）退出摆放，输入框与发送键保持完整
        compose.onAllNodesWithText("@Composer.kt").assertCountEquals(0)
        assertInputFieldVisible(112.dp)
        assertWithinViewport(
            compose.onNodeWithContentDescription(Strings.composerSend()),
            112.dp,
            "极矮高度下发送键",
            expectHeightDp = 36f,
        )
    }

    @Test
    fun unboundedVerticalScrollKeepsExpandedSwarmDockAndComposerIntact() {
        val draft = sixLineMentionDraft()
        val attachment = sampleAttachment("shot-unbounded")
        val mention = sampleMention()

        compose.setContent {
            ZetaTheme {
                Column(modifier = Modifier.fillMaxWidth().verticalScroll(rememberScrollState())) {
                    BottomBarColumn(
                        keepHeaderInAnchor = true,
                        hasHeaderContent = true,
                        hasAttachments = true,
                        onHeights = { _, _ -> },
                        header = {
                            CrewDock(
                                content =
                                    CrewDockContent(runs = emptyList(), crew = CrewSamples.crew),
                                expanded = true,
                                onToggle = {},
                                modifier = Modifier.fillMaxWidth(),
                            )
                        },
                        prompt = {},
                        queue = {},
                        composer = {
                            StubComposer(
                                state = draft,
                                attachments = listOf(attachment),
                                mention = mention,
                            )
                        },
                    )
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

    private fun sixLineMentionDraft(): TextFieldState {
        val text = "第 1 行\n第 2 行\n第 3 行\n第 4 行\n第 5 行\n第 6 行 @comp"
        return TextFieldState(text, TextRange(text.length))
    }

    private fun sampleMention(): ComposerMentionState =
        ComposerMentionState(
            query = "comp",
            suggestions =
                listOf(
                    MentionFileEntry("ui/chat/Composer.kt", "Composer.kt"),
                    MentionFileEntry("ui/chat/ComposerFileMention.kt", "ComposerFileMention.kt"),
                ),
        )

    private fun sampleAttachment(id: String): Attachment =
        Attachment(id, ImageBitmap(8, 8), "image/jpeg", "AAAA")

    private fun sampleQueued(): List<ConvMessage> =
        listOf(
            ConvMessage("q1", "排队消息一", canCancel = true),
            ConvMessage("q2", "排队消息二", canCancel = true),
        )

    private fun assertInputFieldVisible(maxHeight: Dp, maxWidth: Dp = 360.dp) {
        val bounds =
            assertWithinViewport(
                compose.onNode(hasSetTextAction()),
                maxHeight,
                "输入框",
                maxWidth = maxWidth,
            )
        assertTrue("输入框高度应 >= 1 行最小高 20dp（实际 ${bounds.height}）", bounds.height >= 20.dp)
    }

    private fun assertWithinViewport(
        node: SemanticsNodeInteraction,
        maxHeight: Dp,
        label: String,
        expectHeightDp: Float? = null,
        maxWidth: Dp = 360.dp,
    ): DpRect {
        val bounds = node.assertIsDisplayed().getBoundsInRoot()
        if (expectHeightDp != null) {
            assertEquals(
                "$label 必须保持完整 ${expectHeightDp.toInt()}dp 高度",
                expectHeightDp,
                bounds.height.value,
                0.5f,
            )
        }
        assertTrue(
            "$label 必须在 ${maxWidth.value.toInt()}dp×${maxHeight.value.toInt()}dp 视口内（实际 $bounds）",
            bounds.left >= (-0.5).dp &&
                bounds.right <= maxWidth + 0.5.dp &&
                bounds.top >= (-0.5).dp &&
                bounds.bottom <= maxHeight + 0.5.dp,
        )
        return bounds
    }

    @Composable
    private fun StubComposer(
        state: TextFieldState,
        busy: Boolean = false,
        attachments: List<Attachment> = emptyList(),
        mention: ComposerMentionState = ComposerMentionState(),
    ) {
        Composer(
            state = state,
            busy = busy,
            enabled = true,
            attachments = if (attachments.isEmpty()) emptyStableList() else StableList(attachments),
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
