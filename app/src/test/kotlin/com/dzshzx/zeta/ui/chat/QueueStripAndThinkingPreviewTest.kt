package com.dzshzx.zeta.ui.chat

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.test.assertHasNoClickAction
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onFirst
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import com.dzshzx.zeta.core.ThinkingStep
import com.dzshzx.zeta.core.ToolLook
import com.dzshzx.zeta.core.ToolStatus
import com.dzshzx.zeta.core.ToolStep
import com.dzshzx.zeta.core.WallClock
import com.dzshzx.zeta.core.WorkItem
import com.dzshzx.zeta.core.conv.ConvMessage
import com.dzshzx.zeta.core.formatElapsed
import com.dzshzx.zeta.i18n.CoreStrings
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.TestNow
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.markdown.MarkdownInlineStyle
import com.dzshzx.zeta.ui.markdown.MarkdownTone
import com.dzshzx.zeta.ui.markdown.ThinkingTailWindow
import com.dzshzx.zeta.ui.markdown.rememberMarkdownStyle
import com.dzshzx.zeta.ui.markdown.staticMarkdownDocumentCache
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Test
import top.yukonga.miuix.kmp.basic.Scaffold

class QueueStripAndThinkingPreviewTest : ComposeUiTest() {
    @Test
    fun nonCancellableSingleItemHidesDeleteAndDisablesRecall() {
        var steers = 0
        var recalls = 0
        var removes = 0
        compose.setContent {
            ZetaTheme {
                Scaffold {
                    QueueStrip(
                        queued =
                            listOf(
                                ConvMessage(
                                    uuid = "q1",
                                    text = "已注入队列的追问",
                                    waitMode = "after_step",
                                    canCancel = false,
                                ),
                            ),
                        steering = false,
                        waitNote = { "等待当前步骤完成后发送" },
                        onSteer = { steers++ },
                        onRecall = { recalls++ },
                        onRemove = { removes++ },
                    )
                }
            }
        }
        compose.waitForIdle()
        compose.onNodeWithText("已注入队列的追问").assertHasNoClickAction()
        compose.onNodeWithText("等待当前步骤完成后发送").assertExists()
        compose.onNodeWithContentDescription(Strings.chatRemoveQueued()).assertDoesNotExist()
        compose.onNodeWithContentDescription(Strings.chatSteerNow()).performClick()
        assertEquals(1, steers)
        assertEquals(0, recalls)
        assertEquals(0, removes)
    }

    @Test
    fun expandedMixedQueueSeparatesCancellableAndNonCancellableRows() {
        val recalled = mutableListOf<String>()
        val removed = mutableListOf<String>()
        compose.setContent {
            ZetaTheme {
                Scaffold {
                    QueueStrip(
                        queued =
                            listOf(
                                ConvMessage(
                                    uuid = "q1",
                                    text = "不可撤回的第一条",
                                    waitMode = "after_step",
                                    canCancel = false,
                                ),
                                ConvMessage(
                                    uuid = "q2",
                                    text = "可撤回的第二条",
                                    waitMode = "after_turn",
                                    canCancel = true,
                                ),
                            ),
                        steering = false,
                        waitNote = { "等待整轮回复完成后发送" },
                        onSteer = {},
                        onRecall = { recalled += it.uuid },
                        onRemove = { removed += it.uuid },
                    )
                }
            }
        }
        compose.waitForIdle()
        compose.onNodeWithText("不可撤回的第一条").assertHasNoClickAction()
        compose.onNodeWithText("等待整轮回复完成后发送").assertExists()
        compose.onNodeWithContentDescription(Strings.chatRemoveQueued()).assertDoesNotExist()

        compose.onNodeWithText(Strings.chatQueuedCount(2)).performClick()
        advanceUi(400)
        compose.onNodeWithText("不可撤回的第一条").assertHasNoClickAction()
        compose.onNodeWithText("可撤回的第二条").performClick()
        assertEquals(listOf("q2"), recalled)

        compose.onNodeWithContentDescription(Strings.chatRemoveQueued()).performClick()
        assertEquals(listOf("q2"), removed)
    }

    @Test
    fun steeringHidesWaitNoteAndBoltButton() {
        compose.setContent {
            ZetaTheme {
                Scaffold {
                    QueueStrip(
                        queued =
                            listOf(
                                ConvMessage(
                                    uuid = "q1",
                                    text = "正在打断中的消息",
                                    waitMode = "after_turn",
                                    canCancel = true,
                                ),
                            ),
                        steering = true,
                        waitNote = { "等待整轮回复完成后发送" },
                        onSteer = {},
                        onRecall = {},
                        onRemove = {},
                    )
                }
            }
        }
        compose.waitForIdle()
        compose.onNodeWithText(Strings.chatSteering()).assertExists()
        compose.onNodeWithText("等待整轮回复完成后发送").assertDoesNotExist()
        compose.onNodeWithContentDescription(Strings.chatSteerNow()).assertDoesNotExist()
    }

    @Test
    fun collapsedWorkGroupSubscribesToLiveThinkingPreviewAndSwitchesWhenExpanded() {
        var livePreview by mutableStateOf("")
        compose.setContent {
            ZetaTheme {
                Scaffold {
                    WorkGroup(
                        item =
                            WorkItem(
                                "w1",
                                listOf(ThinkingStep("t1", "占位", running = true, seconds = null)),
                            ),
                        liveThinking = { it.copy(preview = livePreview) },
                    )
                }
            }
        }
        compose.waitForIdle()
        compose.onNodeWithText(Strings.chatThinking()).assertExists()

        livePreview = "先检查 QueueStrip.kt 里的权限控制逻辑。"
        compose.waitForIdle()
        compose.onNodeWithText("先检查 QueueStrip.kt 里的权限控制逻辑。").assertExists()

        compose.onNodeWithText("先检查 QueueStrip.kt 里的权限控制逻辑。").performClick()
        advanceUi(400)
        compose.onNodeWithText("先检查 QueueStrip.kt 里的权限控制逻辑。").assertDoesNotExist()
    }

    @Test
    fun toolAndCompletedWorkGroupShowCleanSingleSummaryLineWhenCollapsed() {
        var toolStatus by mutableStateOf(ToolStatus.Running)
        compose.setContent {
            ZetaTheme {
                Scaffold {
                    WorkGroup(
                        item =
                            WorkItem(
                                "w-tool",
                                listOf(
                                    ThinkingStep(
                                        "t1",
                                        "第一段思考：核对折叠卡片展示边界。\n接下来检查工具调用衔接时的中文摘要露出。",
                                        running = false,
                                        seconds = 2,
                                    ),
                                    ToolStep(
                                        id = "s1",
                                        name = "Read",
                                        input = null,
                                        status = toolStatus,
                                        result = null,
                                        look = ToolLook("file", "读取 ChatItems.kt"),
                                    ),
                                ),
                            ),
                    )
                }
            }
        }
        compose.waitForIdle()
        compose.onNodeWithText(Strings.chatWorkRunningStep(1, "读取 ChatItems.kt")).assertExists()
        compose.onNodeWithText("接下来检查工具调用衔接时的中文摘要露出。").assertDoesNotExist()

        toolStatus = ToolStatus.Success
        compose.waitForIdle()
        val summary = "${CoreStrings.chatSummaryThinking(1)} · ${CoreStrings.chatSummaryTools(1)}"
        compose.onNodeWithText(summary).assertExists()
        compose.onNodeWithText("接下来检查工具调用衔接时的中文摘要露出。").assertDoesNotExist()

        // 点击摘要行展开时间轴，再点思考步骤查看全文。
        compose.onNodeWithText(summary).performClick()
        advanceUi(400)
        compose.onNodeWithText("读取 ChatItems.kt").assertExists()
        compose.onNodeWithText(Strings.chatThinkingDoneIn(2)).performClick()
        advanceUi(400)
        compose.onNodeWithText("第一段思考：核对折叠卡片展示边界。", substring = true).assertExists()
    }

    @Test
    fun pureFinishedThinkingStaysSingleLineWhenCollapsedAndTogglesBody() {
        compose.setContent {
            ZetaTheme {
                Scaffold {
                    WorkGroup(
                        item =
                            WorkItem(
                                "w-pure-text",
                                listOf(
                                    ThinkingStep(
                                        "th1",
                                        "## 检查实现\n先核对纯思考卡片折叠后的展示，点一下标题展开全文。",
                                        running = false,
                                        seconds = 5,
                                    ),
                                ),
                            ),
                    )
                }
            }
        }
        compose.waitForIdle()
        compose.onNodeWithText(Strings.chatThinkingDoneIn(5)).assertExists()
        compose.onNodeWithText("先核对纯思考卡片折叠后的展示，点一下标题展开全文。", substring = true).assertDoesNotExist()

        compose.onNodeWithText(Strings.chatThinkingDoneIn(5)).performClick()
        advanceUi(400)
        compose.onNodeWithText("先核对纯思考卡片折叠后的展示，点一下标题展开全文。", substring = true).assertExists()

        compose.onNodeWithText(Strings.chatThinkingDoneIn(5)).performClick()
        advanceUi(400)
        compose.onNodeWithText("先核对纯思考卡片折叠后的展示，点一下标题展开全文。", substring = true).assertDoesNotExist()
    }

    @Test
    fun pureFinishedThinkingWithoutTextHasNoPreviewAndNoClickAction() {
        compose.setContent {
            ZetaTheme {
                Scaffold {
                    WorkGroup(
                        item =
                            WorkItem(
                                "w-pure-empty",
                                listOf(
                                    ThinkingStep("th-empty", "   ", running = false, seconds = 3),
                                ),
                            ),
                    )
                }
            }
        }
        compose.waitForIdle()
        compose.onNodeWithText(Strings.chatThinkingDoneIn(3)).assertHasNoClickAction()
    }

    @Test
    fun mixedWorkGroupWithBlankThinkingShowsNoThinkingPreview() {
        compose.setContent {
            ZetaTheme {
                Scaffold {
                    WorkGroup(
                        item =
                            WorkItem(
                                "w-mixed-blank",
                                listOf(
                                    ThinkingStep(
                                        "th-blank",
                                        "  \n---\n  ",
                                        running = false,
                                        seconds = 1,
                                    ),
                                    ToolStep(
                                        id = "s1",
                                        name = "Read",
                                        input = null,
                                        status = ToolStatus.Success,
                                        result = "ok",
                                        look = ToolLook("file", "读取 work.go"),
                                    ),
                                ),
                            ),
                    )
                }
            }
        }
        compose.waitForIdle()
        compose
            .onNodeWithText(
                "${CoreStrings.chatSummaryThinking(1)} · ${CoreStrings.chatSummaryTools(1)}",
            )
            .assertExists()
        compose.onNodeWithText("---").assertDoesNotExist()
    }

    @Test
    fun liveWorkGroupDefaultsToCollapsedUntilClicked() {
        val item =
            WorkItem(
                "w-live-collapsed",
                listOf(
                    ThinkingStep("t1", "思考内容", running = false, seconds = 1),
                    ToolStep(
                        id = "s1",
                        name = "Read",
                        input = null,
                        status = ToolStatus.Success,
                        result = "ok",
                        look = ToolLook("file", "读取 output.txt"),
                    ),
                    ToolStep(
                        id = "s2",
                        name = "swarm",
                        input = null,
                        status = ToolStatus.Success,
                        result = "ok",
                        look = ToolLook("tool", "协同代理 · status"),
                    ),
                ),
            )
        compose.setContent {
            ZetaTheme {
                Scaffold {
                    WorkGroup(
                        item = item,
                        live = { true },
                    )
                }
            }
        }
        compose.waitForIdle()
        val summary = workSummarySaid(item.steps)
        compose.onNodeWithText(summary).assertExists()
        compose.onNodeWithText("读取 output.txt").assertDoesNotExist()
        compose.onNodeWithText("协同代理 · status").assertDoesNotExist()

        compose.onNodeWithText(summary).performClick()
        advanceUi(400)
        compose.onNodeWithText("读取 output.txt").assertExists()
        compose.onNodeWithText("协同代理 · status").assertExists()

        compose.onNodeWithText(summary).performClick()
        advanceUi(400)
        compose.onNodeWithText("读取 output.txt").assertDoesNotExist()
        compose.onNodeWithText("协同代理 · status").assertDoesNotExist()
    }

    @Test
    fun liveWorkGroupWithRunningThinkingShowsThreeLineTailCollapsedAndAutoFolds() {
        val headMarker = "RunningThinkingHeadMarker_11b"
        val tailMarker = "RunningThinkingTailMarker_42a"
        val text = buildString {
            append("首行思考：$headMarker\n")
            repeat(22) { i -> append("中间思考第 $i 行：核对运行中思考尾窗裁切行为。\n") }
            append("末尾思考：$tailMarker")
        }
        val step =
            ThinkingStep(
                id = "th-live-tail",
                text = text,
                running = true,
                seconds = null,
                preview = "正在检查运行中思考尾窗",
            )
        var liveNow by mutableStateOf(true)
        compose.setContent {
            ZetaTheme {
                Scaffold {
                    WorkGroup(
                        item = WorkItem("w-live-thinking", listOf(step)),
                        live = { liveNow },
                    )
                }
            }
        }
        compose.waitForIdle()
        compose.onNodeWithText("正在检查运行中思考尾窗").assertExists()
        // T-08：运行期折叠态直接露出 2–3 行活体 ThinkingTail，仅显示尾窗、裁掉头部
        awaitUi {
            runCatching { compose.onNodeWithText(tailMarker, substring = true).assertExists() }
                .isSuccess
        }
        compose.onNodeWithText(headMarker, substring = true).assertDoesNotExist()

        // 点击展开时间轴仍保留运行中尾窗
        compose.onNodeWithText("正在检查运行中思考尾窗").performClick()
        advanceUi(400)
        awaitUi {
            runCatching { compose.onNodeWithText(tailMarker, substring = true).assertExists() }
                .isSuccess
        }
        compose.onNodeWithText(headMarker, substring = true).assertDoesNotExist()

        // 收起后一旦进入正文（live = false），活体尾窗自动折叠隐藏
        compose.onAllNodesWithText(Strings.chatThinking()).onFirst().performClick()
        advanceUi(400)
        liveNow = false
        advanceUi(400)
        compose.onNodeWithText(tailMarker, substring = true).assertDoesNotExist()
    }

    @Test
    fun thinkingTailDoesNotPolluteStaticMarkdownDocumentCache() {
        val uniqueMarker = "ThinkingTailNoCacheMarker_9f42c1"
        val fullText = buildString {
            repeat(24) { i -> append("前序思考第 $i 行：校验状态机与缓存边界。\n") }
            append("尾窗最后一行：$uniqueMarker")
        }
        val expectedTail = ThinkingTailWindow().slice(fullText)
        var running by mutableStateOf(true)
        var capturedInline: MarkdownInlineStyle? = null
        compose.setContent {
            ZetaTheme {
                Scaffold {
                    capturedInline = rememberMarkdownStyle(MarkdownTone.Thinking).inline
                    WorkStepRow(
                        step =
                            ThinkingStep(
                                "th-tail-cache",
                                fullText,
                                running = running,
                                seconds = null,
                            ),
                        expanded = running,
                        onExpandedChange = {},
                        onOpenSubagent = null,
                        place = StepPlace.Timeline,
                        tail = running,
                    )
                }
            }
        }
        awaitUi {
            runCatching {
                compose.onNodeWithText(uniqueMarker, substring = true).assertExists()
            }
                .isSuccess
        }
        val inline = requireNotNull(capturedInline)
        assertFalse(staticMarkdownDocumentCache.hasContent(expectedTail))
        assertFalse(staticMarkdownDocumentCache.hasContent(fullText))
        assertNull(staticMarkdownDocumentCache.peekHandoff(expectedTail, inline))
        assertNull(staticMarkdownDocumentCache.peekHandoff(fullText, inline))

        // 结束思考触发退场动画期间仍保持流式尾窗且不写入静态缓存或交接槽
        running = false
        advanceUi(500)
        assertFalse(staticMarkdownDocumentCache.hasContent(expectedTail))
        assertFalse(staticMarkdownDocumentCache.hasContent(fullText))
        assertNull(staticMarkdownDocumentCache.peekHandoff(expectedTail, inline))
        assertNull(staticMarkdownDocumentCache.peekHandoff(fullText, inline))
    }

    @Test
    fun thinkingTailStartingEmptyDoesNotFreezeBlankWhenFinishedWithText() {
        var stepText by mutableStateOf("")
        var running by mutableStateOf(true)
        compose.setContent {
            ZetaTheme {
                Scaffold {
                    WorkStepRow(
                        step =
                            ThinkingStep(
                                "th-empty-start",
                                stepText,
                                running = running,
                                seconds = null,
                            ),
                        expanded = true,
                        onExpandedChange = {},
                        onOpenSubagent = null,
                        place = StepPlace.Timeline,
                        tail = true,
                    )
                }
            }
        }
        compose.waitForIdle()
        stepText = "极快完成的最终思考内容"
        running = false
        awaitUi {
            runCatching {
                compose.onNodeWithText("极快完成的最终思考内容", substring = true).assertExists()
            }
                .isSuccess
        }
    }

    @Test
    fun thinkingStalledTracksProgressPausesAndFormatsLabels() {
        var now = TestNow
        WallClock.source = { now }
        var stepText by mutableStateOf("")
        var paused by mutableStateOf(false)
        var stalled: ThinkingStall? = null
        val step = ThinkingStep("th-stall", "", running = true, seconds = null)
        compose.setContent {
            ZetaTheme {
                stalled = rememberThinkingStalled(step, { stepText }, paused)
            }
        }
        compose.waitForIdle()
        assertNull(stalled)

        // 推进 25 秒，0 字首包等待触发
        now = TestNow + 25_000L
        advanceUi(25_000L)
        assertEquals(ThinkingStall(seconds = 25, hasText = false), stalled)
        assertEquals(
            "${Strings.chatWaitingReply()} · ${formatElapsed(25_000L)}",
            thinkingStalledLabel(25, hasText = false),
        )
        assertEquals(Strings.chatWaitedSeconds(45), thinkingStalledLabel(45, hasText = true))

        // 新字推进后清零停顿
        stepText = "正在核对索引"
        advanceUi(1_000L)
        assertNull(stalled)

        // 再停顿 20 秒触发已等待提示
        now += 20_000L
        advanceUi(20_000L)
        assertEquals(ThinkingStall(seconds = 20, hasText = true), stalled)

        // 时钟回拨到 lastAdvanceMs 之前后从新基准重新计时
        now -= 30_000L
        advanceUi(1_000L)
        assertNull(stalled)
        now += 20_000L
        advanceUi(20_000L)
        assertEquals(ThinkingStall(seconds = 20, hasText = true), stalled)

        // paused 时返回 null
        paused = true
        compose.waitForIdle()
        assertNull(stalled)
    }

    @Test
    fun liveWorkGroupShowsCollapsedThreeLineThinkingTailAndAutoFoldsOnAnswer() {
        var liveNow by mutableStateOf(true)
        var runningNow by mutableStateOf(true)
        val bodyText = "正在核对 ApprovalQueueState 状态机与非破坏底栏不变量。\n下一步验证回底呼吸计数。"
        compose.setContent {
            ZetaTheme {
                Scaffold {
                    WorkGroup(
                        item =
                            WorkItem(
                                "w-live-tail",
                                listOf(
                                    ThinkingStep(
                                        id = "th-live",
                                        text = bodyText,
                                        running = runningNow,
                                        seconds = null,
                                    ),
                                ),
                            ),
                        liveThinking = { it.copy(text = bodyText, running = runningNow) },
                        live = { liveNow },
                    )
                }
            }
        }
        awaitUi(5_000) {
            compose
                .onAllNodesWithText("下一步验证回底呼吸计数", substring = true)
                .fetchSemanticsNodes()
                .isNotEmpty()
        }

        // 出正文后 live() 变为 false：活体思考尾窗自动折叠
        liveNow = false
        advanceUi(400)
        compose.onNodeWithText("下一步验证回底呼吸计数", substring = true).assertDoesNotExist()
    }
}
