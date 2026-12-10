package com.dzshzx.zeta.ui.chat

import android.os.Looper
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import com.dzshzx.zeta.core.BackgroundTask
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.TaskKind
import com.dzshzx.zeta.core.TaskState
import com.dzshzx.zeta.core.ThinkingStep
import com.dzshzx.zeta.core.WorkItem
import com.dzshzx.zeta.core.ZetaRuntime
import com.dzshzx.zeta.core.awaitCore
import com.dzshzx.zeta.core.awaitMain
import com.dzshzx.zeta.core.conv.ConvSubagent
import com.dzshzx.zeta.core.conv.SubagentState
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.Fixtures
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.ProvideAppModules
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotSame
import org.junit.Assert.assertNull
import org.junit.Assert.assertSame
import org.junit.Test
import org.robolectric.Shadows.shadowOf

/** 子代理查看页：后台任务按 `id` 或 `toolUseId` 匹配，出错卡片按 `log.error` -> `task.error` -> 失败任务的 `summary` 顺序展示。 */
class SubagentScreenTest : ComposeUiTest() {
    private fun task(state: TaskState, error: String? = null, summary: String? = null) =
        SubagentTask(
            task =
                BackgroundTask(
                    id = "task-1",
                    type = "local_agent",
                    kind = TaskKind.Agent,
                    description = "实现模块",
                    command = null,
                    agentType = "coder",
                    toolUseId = null,
                    startedAt = 1000L,
                    state = state,
                    summary = summary,
                    error = error,
                ),
            canStop = false,
            onStop = {},
        )

    /** 等待页面首次挂载触发的 watch/subagent 初始拉取回落主线程，避免晚到的 Loading 快照覆写测试注入状态。 */
    private fun settleSubagentWatch(runtime: ZetaRuntime, transport: InMemoryHubTransport) {
        compose.waitForIdle()
        transport.awaitCall("subagent")
        runtime.bridge.flush()
        shadowOf(Looper.getMainLooper()).idle()
        compose.waitForIdle()
    }

    @Test
    fun errorTextFollowsPriorityOrder() {
        val failedWithBoth = task(TaskState.Failed, error = "任务错误", summary = "失败摘要")
        assertEquals(
            "核心错误",
            subagentErrorText(ConvSubagent("a1", error = "核心错误"), failedWithBoth),
        )
        assertEquals("任务错误", subagentErrorText(ConvSubagent("a1"), failedWithBoth))
        assertEquals(
            "失败摘要",
            subagentErrorText(ConvSubagent("a1"), task(TaskState.Failed, summary = "失败摘要")),
        )
        assertNull(
            subagentErrorText(ConvSubagent("a1"), task(TaskState.Completed, summary = "完成摘要")),
        )
        assertNull(subagentErrorText(ConvSubagent("a1"), null))
    }

    @Test
    fun matchesTaskByIdAndDisplaysErrorText() {
        val transport = InMemoryHubTransport().installDefaultConvHandlers()
        val runtime = Fixtures.readyRuntime(app, transport = transport)
        val conversation = runtime.conversations.current
        conversation.prepare()
        transport.awaitCall("new")
        runtime.bridge.flush()
        val convId = runtime.bridge.convIdOf(conversation)!!

        transport.pushChat(convId, full = true, harness = Harnesses.AGY) {
            put("title", "Test Subagent")
            put(
                "tasks",
                JsonArray(
                    listOf(
                        buildJsonObject {
                            put("id", "node-uuid-1")
                            put("type", "local_agent")
                            put("kind", "agent")
                            put("description", "代码实现")
                            put("started_at", 1700000000000L)
                            put("ended_at", 1700000005000L)
                            put("state", "failed")
                            put("summary", "仅任务摘要报错")
                        },
                    ),
                ),
            )
        }
        awaitCore { conversation.tasks.list.isNotEmpty() }

        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme(windowBackdrop = false) {
                    SubagentScreen(
                        conversationKey = conversation.key,
                        toolUseId = "node-uuid-1",
                        onBack = {},
                    )
                }
            }
        }
        settleSubagentWatch(runtime, transport)
        // 通过任务 id 匹配到后台任务，并在没有 task.error 时回退展示 failed 任务的 summary
        compose.onNodeWithText(Strings.tasksError()).assertExists()
        compose.onNodeWithText("仅任务摘要报错").assertExists()

        // 推来核心 error 后优先展示核心下发的错误文案
        compose.runOnUiThread {
            conversation.coreSubagent(
                ConvSubagent(
                    toolUseId = "node-uuid-1",
                    state = SubagentState.Failed,
                    error = "执行树节点失败",
                ),
            )
        }
        shadowOf(Looper.getMainLooper()).idle()
        compose.waitForIdle()
        compose.onNodeWithText("执行树节点失败").assertExists()
    }

    @Test
    fun collapsedThinkingStreamKeepsListViewStableUntilStepExpanded() {
        val transport = InMemoryHubTransport().installDefaultConvHandlers()
        val runtime = Fixtures.readyRuntime(app, transport = transport)
        val conversation = runtime.conversations.current
        conversation.prepare()
        transport.awaitCall("new")
        runtime.bridge.flush()

        fun pushThinking(text: String, running: Boolean, seconds: Int? = null) {
            compose.runOnUiThread {
                conversation.coreSubagent(
                    ConvSubagent(
                        toolUseId = "agent-1",
                        state = SubagentState.Running,
                        items =
                            listOf(
                                WorkItem(
                                    "w1",
                                    listOf(
                                        ThinkingStep(
                                            "t1",
                                            text,
                                            running = running,
                                            seconds = seconds,
                                        ),
                                    ),
                                ),
                            ),
                    ),
                )
            }
            shadowOf(Looper.getMainLooper()).idle()
            compose.waitForIdle()
        }

        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme(windowBackdrop = false) {
                    SubagentScreen(
                        conversationKey = conversation.key,
                        toolUseId = "agent-1",
                        onBack = {},
                    )
                }
            }
        }
        settleSubagentWatch(runtime, transport)

        pushThinking("开始思考", running = true)
        val firstView = conversation.subagentListView("agent-1")
        assertEquals(SubagentState.Running, firstView?.state)

        // 思考行未展开时追加非空白思考正文，列表过滤视图保持同一引用且不展示正文
        pushThinking("开始思考，继续分析渲染路径", running = true)
        assertSame(
            "折叠思考纯文本追加不应刷新 subagentListView",
            firstView,
            conversation.subagentListView("agent-1"),
        )
        val liveAfterAppend =
            ((conversation.subagent("agent-1")?.items?.single() as WorkItem).steps.single()
                    as ThinkingStep)
                .text
        assertEquals("开始思考，继续分析渲染路径", liveAfterAppend)
        compose.onNodeWithText("开始思考，继续分析渲染路径").assertDoesNotExist()

        // 展开思考行后直接读到实时全文，且后续增量实时刷新展示
        compose.onAllNodesWithText(Strings.chatThinking())[1].performClick()
        awaitMain {
            compose.waitForIdle()
            compose.onAllNodesWithText("开始思考，继续分析渲染路径").fetchSemanticsNodes().isNotEmpty()
        }
        compose.onNodeWithText("开始思考，继续分析渲染路径").assertExists()

        pushThinking("开始思考，继续分析渲染路径并收敛", running = true)
        assertSame("展开态实时读取期间列表过滤视图仍保持隔离", firstView, conversation.subagentListView("agent-1"))
        awaitMain {
            compose.waitForIdle()
            compose.onAllNodesWithText("开始思考，继续分析渲染路径并收敛").fetchSemanticsNodes().isNotEmpty()
        }
        compose.onNodeWithText("开始思考，继续分析渲染路径并收敛").assertExists()

        // 思考结束后状态翻转必须立刻更新列表视图
        pushThinking("开始思考，继续分析渲染路径并收敛", running = false, seconds = 3)
        assertNotSame(
            "思考结束必须更新 subagentListView",
            firstView,
            conversation.subagentListView("agent-1"),
        )
    }
}
