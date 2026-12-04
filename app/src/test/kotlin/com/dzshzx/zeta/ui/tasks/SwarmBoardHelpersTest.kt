package com.dzshzx.zeta.ui.tasks

import android.app.Application
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.core.Conversation
import com.dzshzx.zeta.core.conv.SwarmAlertView
import com.dzshzx.zeta.core.conv.SwarmBoardMember
import com.dzshzx.zeta.core.conv.SwarmChannel
import com.dzshzx.zeta.core.conv.SwarmMember
import com.dzshzx.zeta.core.conv.SwarmMessage
import com.dzshzx.zeta.core.conv.SwarmPage
import com.dzshzx.zeta.core.conv.SwarmState
import com.dzshzx.zeta.core.core
import com.dzshzx.zeta.shots.Fixtures
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

@RunWith(RobolectricTestRunner::class)
@Config(sdk = [37])
class SwarmBoardHelpersTest {
    private val app = ApplicationProvider.getApplicationContext<Application>()

    @Test
    fun swarmRosterOrdersWorkingWaitingAndSplitsTerminated() {
        val members =
            listOf(
                SwarmBoardMember(name = "dead", status = "killed"),
                SwarmBoardMember(name = "coord", status = "waiting"),
                SwarmBoardMember(name = "beta", status = "stopped"),
                SwarmBoardMember(name = "alpha", status = " Working "),
                SwarmBoardMember(name = "other", status = "idle"),
            )
        val grouped = swarmRoster(members, emptyList())
        assertEquals(listOf("alpha", "coord", "other"), grouped.active.map { it.member.name })
        assertEquals(listOf("dead", "beta"), grouped.terminated.map { it.member.name })
    }

    @Test
    fun tokenizeSwarmBodyHandlesInlineCodeMentionsAndValidSeqRefs() {
        val tokens =
            tokenizeSwarmBody(
                text = "@alpha Run `echo #1 @ignored` then check #1 and #99 with @#hub @all",
                seqRefs = setOf(1),
            )
        assertEquals(
            listOf(
                SwarmTextToken.Mention("@alpha"),
                SwarmTextToken.Plain(" Run "),
                SwarmTextToken.InlineCode("echo #1 @ignored"),
                SwarmTextToken.Plain(" then check "),
                SwarmTextToken.SeqRef(1, "#1"),
                SwarmTextToken.Plain(" and "),
                SwarmTextToken.Plain("#99"),
                SwarmTextToken.Plain(" with "),
                SwarmTextToken.Mention("@#hub"),
                SwarmTextToken.Plain(" "),
                SwarmTextToken.Mention("@all"),
            ),
            tokens,
        )
    }

    @Test
    fun mentionStopsBeforeTrailingPunctuation() {
        assertEquals(
            listOf(
                SwarmTextToken.Plain("mention "),
                SwarmTextToken.Mention("@coordinator"),
                SwarmTextToken.Plain(". ask "),
                SwarmTextToken.Mention("@node-2.b"),
                SwarmTextToken.Plain("-"),
            ),
            tokenizeSwarmBody("mention @coordinator. ask @node-2.b-", seqRefs = emptySet()),
        )
    }

    @Test
    fun channelsAndRecipientsFilterCorrectly() {
        val channels =
            listOf(
                SwarmChannel(name = "main"),
                SwarmChannel(name = "hub", topic = "中枢"),
                SwarmChannel(name = "old", archived = true),
            )
        assertEquals(listOf("hub"), visibleChannels(channels).map { it.name })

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
    fun subtitleAndAlertConversationFallback() {
        val board =
            SwarmPage(
                loaded = true,
                lastPostTime = "21:53:09",
                members =
                    listOf(
                        SwarmBoardMember(
                            name = "alpha",
                            status = "working",
                            conversationId = "c-a",
                        ),
                        SwarmBoardMember(
                            name = "coord",
                            status = "waiting",
                            conversationId = "c-c",
                        ),
                        SwarmBoardMember(name = "old", status = "killed"),
                    ),
            )
        val subtitle = swarmSubtitle(board)
        assertTrue(subtitle.contains("21:53"))
        assertTrue(subtitle.contains("1"))
        assertEquals("12-03 19:24", formatBoardTime("2026-12-03 19:24:05"))
        assertEquals("12-03 19:24", formatBoardTime("2026-12-03T19:24:05+08:00"))

        val alertWithoutId = SwarmAlertView(id = "a1", kind = "stuck", member = "alpha")
        assertEquals("c-a", resolveAlertConversationId(alertWithoutId, board.members))
    }

    @Test
    fun swarmWorkingCountCountsTowardConversationBackgroundTasks() {
        val hub = Fixtures.readyHub(app)
        val conv = Conversation(hub, "/workspace/demo", "s1", "Swarm", historyFile = null)
        conv.core {
            it.copy(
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
    }
}
