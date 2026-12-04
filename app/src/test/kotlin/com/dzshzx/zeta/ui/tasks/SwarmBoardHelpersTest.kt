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
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.shots.Fixtures
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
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

    // 已终止的成员身上留着旧告警：页顶只算已终止，和名册把它收进「已终止」一组是同一条分法
    @Test
    fun subtitleCountsTerminatedMembersLikeTheRoster() {
        val board =
            SwarmPage(
                loaded = true,
                members =
                    listOf(
                        SwarmBoardMember(name = "live", status = "working"),
                        SwarmBoardMember(name = "gone", status = "killed"),
                    ),
                alerts =
                    listOf(
                        SwarmAlertView(id = "a1", kind = "error", member = "live"),
                        SwarmAlertView(id = "a2", kind = "error", member = "gone"),
                    ),
            )
        val roster = swarmRoster(board.members, board.alerts)
        assertEquals(listOf("gone"), roster.terminated.map { it.member.name })
        // 已终止成员身上的旧告警不算出错：出错只有 live 一个
        val subtitle = swarmSubtitle(board)
        assertTrue(subtitle, Strings.swarmSummaryErrored(1) in subtitle)
        assertTrue(subtitle, Strings.swarmSummaryTerminated(1) in subtitle)
        assertFalse(subtitle, Strings.swarmSummaryErrored(2) in subtitle)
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
