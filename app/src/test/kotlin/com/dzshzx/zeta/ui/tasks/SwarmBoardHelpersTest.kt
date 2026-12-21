package com.dzshzx.zeta.ui.tasks

import com.dzshzx.zeta.core.conv.SwarmCrew
import com.dzshzx.zeta.core.conv.SwarmCrewMember
import com.dzshzx.zeta.core.conv.SwarmKind
import com.dzshzx.zeta.core.conv.SwarmMember
import com.dzshzx.zeta.core.conv.SwarmMessage
import com.dzshzx.zeta.core.conv.SwarmState
import com.dzshzx.zeta.ui.components.StatusTone
import com.dzshzx.zeta.ui.components.alertSeverityTone
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Test

class SwarmBoardHelpersTest {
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
        assertEquals(StatusTone.Warning, alertSeverityTone("stuck"))
        assertNull(alertSeverityTone(""))
    }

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
}
