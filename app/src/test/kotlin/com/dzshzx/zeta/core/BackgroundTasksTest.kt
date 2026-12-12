package com.dzshzx.zeta.core

import org.junit.Assert.assertEquals
import org.junit.Test

class BackgroundTasksTest {
    private fun agent(id: String, state: TaskState, endedAt: Long? = null) =
        BackgroundTask(
            id = id,
            type = "local_agent",
            kind = TaskKind.Agent,
            description = id,
            command = null,
            agentType = "general-purpose",
            toolUseId = "toolu_$id",
            startedAt = 1,
            endedAt = endedAt,
            state = state,
        )

    @Test
    fun clearFinishedHidesOnlyTheFinishedOnes() {
        var pushed =
            listOf(agent("a", TaskState.Running), agent("b", TaskState.Completed, endedAt = 5))
        val tasks = BackgroundTasks { pushed }
        tasks.clearFinished()
        assertEquals(listOf("a"), tasks.list.map { it.id })
        assertEquals(1, tasks.running)
        pushed =
            listOf(
                agent("a", TaskState.Completed, endedAt = 9),
                agent("b", TaskState.Completed, endedAt = 5),
            )
        assertEquals(listOf("a"), tasks.list.map { it.id })
    }

    @Test
    fun aClearedTaskShowsAgainWhenItRunsAgain() {
        var pushed = listOf(agent("a", TaskState.Completed, endedAt = 5))
        val tasks = BackgroundTasks { pushed }
        tasks.clearFinished()
        assertEquals(emptyList<String>(), tasks.list.map { it.id })

        pushed = listOf(agent("a", TaskState.Running))
        assertEquals(listOf("a"), tasks.list.map { it.id })
        assertEquals(1, tasks.running)

        pushed = listOf(agent("a", TaskState.Failed, endedAt = 20))
        assertEquals(listOf("a"), tasks.list.map { it.id })

        tasks.clearFinished()
        assertEquals(emptyList<String>(), tasks.list.map { it.id })
    }
}
