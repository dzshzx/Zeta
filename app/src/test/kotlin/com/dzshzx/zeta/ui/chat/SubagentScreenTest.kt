package com.dzshzx.zeta.ui.chat

import androidx.compose.ui.test.onNodeWithText
import com.dzshzx.zeta.core.BackgroundTask
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.TaskKind
import com.dzshzx.zeta.core.TaskState
import com.dzshzx.zeta.core.awaitCore
import com.dzshzx.zeta.core.conv.ConvSubagent
import com.dzshzx.zeta.core.conv.SubagentState
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.shots.Fixtures
import com.dzshzx.zeta.shots.ShotTest
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.ProvideAppModules
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

/** 子代理查看页：后台任务按 `id` 或 `toolUseId` 匹配，出错卡片按 `log.error` -> `task.error` -> 失败任务的 `summary` 顺序展示。 */
class SubagentScreenTest : ShotTest() {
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
        compose.waitForIdle()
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
        compose.waitForIdle()
        compose.onNodeWithText("执行树节点失败").assertExists()
    }
}
