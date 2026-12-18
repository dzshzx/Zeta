package com.dzshzx.zeta.ui.tasks

import com.dzshzx.zeta.core.BackgroundTask
import com.dzshzx.zeta.core.TaskKind
import com.dzshzx.zeta.core.TaskState
import com.dzshzx.zeta.core.formatElapsed
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

class TaskLabelsTest {
    private fun task(
        kind: TaskKind,
        description: String = "跑测试",
        command: String? = "make test",
        state: TaskState = TaskState.Running,
        agent: String? = null,
    ) =
        BackgroundTask(
            id = "b1",
            type = if (kind == TaskKind.Agent) "local_agent" else "local_bash",
            kind = kind,
            description = description,
            command = command,
            agentType = agent,
            toolUseId = null,
            startedAt = 0,
            endedAt = if (state == TaskState.Running) null else 6_000,
            state = state,
        )

    @Test
    fun rowText() {
        assertEquals("后台命令", TaskLabels.kind(task(TaskKind.Command)))
        assertEquals("监视器", TaskLabels.kind(task(TaskKind.Monitor)))
        assertEquals("子代理", TaskLabels.kind(task(TaskKind.Agent)))
        assertEquals(
            "子代理 · general-purpose",
            TaskLabels.kind(task(TaskKind.Agent, agent = "general-purpose")),
        )
        assertEquals(
            "make test",
            TaskLabels.title(
                task(TaskKind.Command, description = "", command = "\nmake test\nmake lint"),
            ),
        )
        assertEquals(
            "后台命令",
            TaskLabels.title(task(TaskKind.Command, description = "", command = null)),
        )
    }

    @Test
    fun conversationState() {
        assertEquals(
            "等待确认",
            TaskLabels.conversation(busy = true, waiting = true, tasks = 0, schedule = null),
        )
        assertEquals(
            "正在回答",
            TaskLabels.conversation(busy = true, waiting = false, tasks = 2, schedule = null),
        )
        assertEquals(
            "2 个后台任务运行中",
            TaskLabels.conversation(busy = false, waiting = false, tasks = 2, schedule = null),
        )
        assertEquals(
            "定时任务「早报」 · 正在回答",
            TaskLabels.conversation(busy = true, waiting = false, tasks = 0, schedule = "早报"),
        )
    }

    @Test
    fun outputHeader() {
        assertEquals("输出", TaskLabels.outputHeader(0, false))
        assertEquals("输出 · 21 B", TaskLabels.outputHeader(21, false))
        assertEquals("输出 · 共 1.5 MB，只显示最后 8 KB", TaskLabels.outputHeader(1_500_000, true))
    }

    @Test
    fun elapsed() {
        assertEquals("3 秒", formatElapsed(3_400))
        assertEquals("2 分 05 秒", formatElapsed(125_000))
        assertEquals("1 小时 03 分", formatElapsed(3_780_000))
        assertEquals("已运行 2 分 05 秒", TaskLabels.elapsed(task(TaskKind.Command), 125_000))
        assertEquals(
            "用时 6 秒",
            TaskLabels.elapsed(task(TaskKind.Command, state = TaskState.Completed), 99_000),
        )
    }

    @Test
    fun elapsedOrNullGuardsTimestampsAndDropsRunningPrefix() {
        var nowReads = 0
        val readNow = {
            nowReads++
            125_000L
        }
        assertNull(TaskLabels.elapsedOrNull(task(TaskKind.Command), readNow))
        assertNull(
            TaskLabels.elapsedOrNull(
                task(TaskKind.Command, state = TaskState.Completed)
                    .copy(startedAt = 1_000L, endedAt = null),
                readNow,
            ),
        )
        assertEquals(0, nowReads)

        val running = task(TaskKind.Command).copy(startedAt = 10_000L)
        assertEquals("1 分 55 秒", TaskLabels.elapsedOrNull(running, readNow))
        assertEquals(1, nowReads)

        val completed =
            task(TaskKind.Command, state = TaskState.Completed)
                .copy(startedAt = 1_000L, endedAt = 7_000L)
        assertEquals("用时 6 秒", TaskLabels.elapsedOrNull(completed, readNow))
        assertEquals(1, nowReads)
    }

    @Test
    fun titleFlattensWhitespace() {
        assertEquals(
            "第一行 第二行 第三行",
            TaskLabels.title(
                task(TaskKind.Command, description = "  第一行\r\n  第二行\t\t第三行 \n"),
            ),
        )
        assertEquals(
            "echo hello world",
            TaskLabels.title(
                task(
                    TaskKind.Command,
                    description = " \n\t ",
                    command = "\n  echo\t hello   world  \nnext line",
                ),
            ),
        )
    }
}
