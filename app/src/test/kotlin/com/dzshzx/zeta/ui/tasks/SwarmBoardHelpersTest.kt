package com.dzshzx.zeta.ui.tasks

import android.app.Application
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.RobolectricTests
import com.dzshzx.zeta.core.Conversation
import com.dzshzx.zeta.core.ZetaRuntime
import com.dzshzx.zeta.core.conv.SwarmBoardMember
import com.dzshzx.zeta.core.conv.SwarmMember
import com.dzshzx.zeta.core.conv.SwarmMessage
import com.dzshzx.zeta.core.conv.SwarmState
import com.dzshzx.zeta.core.core
import com.dzshzx.zeta.shots.Fixtures
import com.dzshzx.zeta.ui.components.StatusTone
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.experimental.categories.Category
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

@RunWith(RobolectricTestRunner::class)
@Category(RobolectricTests::class)
@Config(sdk = [37])
class SwarmBoardHelpersTest {
    private val app = ApplicationProvider.getApplicationContext<Application>()

    @After
    fun tearDown() {
        ZetaRuntime.ifCreated()?.host?.shutdown()
        ZetaRuntime.setForTest(null)
    }

    @Test
    fun channelFilterAndRecipientsFormatCorrectly() {
        val msgs =
            listOf(
                SwarmMessage(seq = 1, agent = "coord", text = "hi", channel = "main", all = true),
                SwarmMessage(
                    seq = 2,
                    agent = "alpha",
                    text = "@#hub update",
                    channel = "main",
                    mentions = listOf("coord"),
                    channelMentions = listOf("hub"),
                ),
            )
        assertEquals(listOf(2), filterMessagesByChannel(msgs, "hub").map { it.seq })
        assertEquals("@all", formatRecipients(msgs[0]))
        assertEquals("@coord @#hub", formatRecipients(msgs[1]))
    }

    @Test
    fun alertSeverityMapsToStatusTone() {
        assertEquals(StatusTone.Error, alertSeverityTone("error"))
        assertEquals(StatusTone.Warning, alertSeverityTone("warning"))
        assertNull(alertSeverityTone(""))
        assertNull(alertSeverityTone("stuck"))
    }

    @Test
    fun fallbackSwarmPagePartitionsActiveAndTerminated() {
        val state =
            SwarmState(
                title = "Demo",
                members =
                    listOf(
                        SwarmMember(name = "alpha", status = "working"),
                        SwarmMember(name = "old", status = "killed"),
                    ),
            )
        val page = fallbackSwarmPage(state)
        assertEquals(listOf("alpha"), page.activeMembers.map { it.name })
        assertEquals(listOf("old"), page.terminatedMembers.map { it.name })
    }

    @Test
    fun swarmWorkingCountCountsTowardConversationBackgroundTasks() {
        val runtime = Fixtures.readyRuntime(app)
        val conv = Conversation(runtime.conversations, "/workspace/demo", "s1", "Swarm")
        conv.core {
            it.copy(
                process = true,
                swarm =
                    SwarmState(
                        title = "Sample Swarm",
                        workingCount = 2,
                        members = listOf(SwarmMember(name = "alpha", status = "working")),
                    ),
            )
        }
        assertEquals(2, conv.swarmWorkingCount)
        assertEquals(2, conv.backgroundTasks)
        assertTrue(conv.active)

        conv.core { it.copy(process = false) }
        assertEquals(0, conv.swarmWorkingCount)
        assertEquals(0, conv.backgroundTasks)
        assertFalse(conv.active)
    }

    @Test
    fun memberMetaLinePrefersHubModelName() {
        val withDisplay =
            SwarmBoardMember(
                name = "alpha",
                model = "gemini-4-neon-high",
                modelName = "Gemini 4 Neon",
                steps = 3,
                posts = 2,
                unread = 1,
            )
        val fallback =
            SwarmBoardMember(
                name = "beta",
                model = "claude-opus-4-6",
                steps = 1,
                posts = 0,
                unread = 0,
            )
        assertTrue(memberMetaLine(withDisplay).startsWith("Gemini 4 Neon · "))
        assertTrue(memberMetaLine(fallback).startsWith("claude-opus-4-6 · "))
    }
}
