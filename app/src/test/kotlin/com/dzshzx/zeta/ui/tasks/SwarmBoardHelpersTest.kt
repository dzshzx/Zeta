package com.dzshzx.zeta.ui.tasks

import android.app.Application
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.RobolectricTests
import com.dzshzx.zeta.core.Conversation
import com.dzshzx.zeta.core.ZetaRuntime
import com.dzshzx.zeta.core.conv.SwarmCrew
import com.dzshzx.zeta.core.conv.SwarmCrewMember
import com.dzshzx.zeta.core.conv.SwarmKind
import com.dzshzx.zeta.core.conv.SwarmMember
import com.dzshzx.zeta.core.conv.SwarmMessage
import com.dzshzx.zeta.core.conv.SwarmState
import com.dzshzx.zeta.core.core
import com.dzshzx.zeta.ui.Fixtures
import com.dzshzx.zeta.ui.components.StatusTone
import com.dzshzx.zeta.ui.components.alertSeverityTone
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

    /** 看板首次推送还没到时，先用队伍条的成员画总览。 */
    @Test
    fun fallbackSwarmPageUsesTheCrew() {
        val state = SwarmState(title = "Demo", members = listOf(SwarmMember()))
        val crew =
            SwarmCrew(
                members =
                    listOf(
                        SwarmCrewMember(name = "coordinator", kind = SwarmKind.Coordinator),
                        SwarmCrewMember(name = "alpha"),
                    ),
            )
        val page = fallbackSwarmPage(state, crew)
        assertEquals("Demo", page.title)
        assertEquals("coordinator", page.lineup.coordinator?.name)
        assertEquals(listOf("alpha"), page.lineup.groups.single().members.map { it.name })
        assertFalse(page.loaded)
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
                        members = listOf(SwarmMember()),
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
}
