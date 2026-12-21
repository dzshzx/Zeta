package com.dzshzx.zeta.ui.tasks

import androidx.compose.ui.test.assertCountEquals
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.hasClickAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.StateRestorationTester
import androidx.compose.ui.test.onAllNodesWithContentDescription
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import com.dzshzx.zeta.core.conv.SwarmChannel
import com.dzshzx.zeta.core.conv.SwarmCrewMember
import com.dzshzx.zeta.core.conv.SwarmLineup
import com.dzshzx.zeta.core.conv.SwarmLineupGroup
import com.dzshzx.zeta.core.conv.SwarmMessage
import com.dzshzx.zeta.core.conv.SwarmPage
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.Fixtures
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.ProvideAppModules
import org.junit.Assert.assertEquals
import org.junit.Test

class SwarmBoardSaveStateTest : ComposeUiTest() {
    private fun sampleBoard(): SwarmPage {
        val channels = listOf(SwarmChannel(name = "general"), SwarmChannel(name = "design"))
        return SwarmPage(
            watched = true,
            loaded = true,
            rev = 1,
            id = "sw-save",
            title = "协同状态测试",
            subtitle = "1 工作中 · 1 已终止",
            backend = "local",
            head = 2,
            boardEpoch = 1,
            workingCount = 1,
            total = 2,
            lineup =
                SwarmLineup(
                    groups =
                        listOf(
                            SwarmLineupGroup(
                                members = listOf(SwarmCrewMember(name = "worker-a", id = "conv-a")),
                            ),
                        ),
                ),
            channels = channels,
            visibleChannels = channels,
            messages =
                listOf(
                    SwarmMessage(
                        seq = 1,
                        agent = "worker-a",
                        text = "默认频道消息一",
                        time = "12:00:00",
                        shortTime = "12:00",
                        kind = "post",
                        channel = "general",
                    ),
                    SwarmMessage(
                        seq = 2,
                        agent = "worker-a",
                        text = "设计频道消息二",
                        time = "12:01:00",
                        shortTime = "12:01",
                        kind = "post",
                        channel = "design",
                    ),
                ),
        )
    }

    @Test
    fun saverRestoresAllUiStateFields() {
        val original =
            SwarmBoardUiState(
                initialTab = SwarmTab.Feed,
                endedExpanded = true,
                channelFilter = "design",
                showDashboard = true,
            )
        val saved =
            with(SwarmBoardUiState.Saver) {
                androidx.compose.runtime.saveable.SaverScope { true }.save(original)
            }
        val restored = SwarmBoardUiState.Saver.restore(saved!!)!!
        assertEquals(SwarmTab.Feed, restored.tab)
        assertEquals(true, restored.endedExpanded)
        assertEquals("design", restored.channelFilter)
        assertEquals(true, restored.showDashboard)
    }

    @Test
    fun dashboardToggleVisibleWhenDashboardJsonPresent() {
        val board = sampleBoard().copy(dashboardJson = """{"loaded":true,"members":[]}""")
        compose.setContent {
            ZetaTheme {
                SwarmBoardPage(board = board, onBack = {})
            }
        }
        compose.waitForIdle()
        compose.onNodeWithText(Strings.swarmModeDashboard()).assertIsDisplayed()
    }

    @Test
    fun tabAndChannelFilterSurviveRecreation() {
        val board = sampleBoard()
        val tester = StateRestorationTester(compose)
        tester.setContent {
            ZetaTheme {
                SwarmBoardPage(board = board, onBack = {})
            }
        }
        compose.waitForIdle()
        compose.onNodeWithText(Strings.swarmTabFeed(2)).performClick()
        compose.waitForIdle()
        compose.onNode(hasText("#design") and hasClickAction()).performClick()
        compose.waitForIdle()
        compose.onNodeWithText("设计频道消息二", substring = true).assertIsDisplayed()
        compose.onAllNodesWithText("默认频道消息一", substring = true).assertCountEquals(0)

        tester.emulateSavedInstanceStateRestore()
        compose.waitForIdle()

        compose.onNodeWithText("设计频道消息二", substring = true).assertIsDisplayed()
        compose.onAllNodesWithText("默认频道消息一", substring = true).assertCountEquals(0)
    }

    @Test
    fun openedMemberDetailSurvivesRecreation() {
        val runtime = Fixtures.readyRuntime(app)
        val board = sampleBoard()
        compose.runOnUiThread { runtime.conversations.current.mirrorSwarmBoard(board) }
        val key = runtime.conversations.current.key
        val tester = StateRestorationTester(compose)
        tester.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    SwarmBoardScreen(conversationKey = key, onBack = {})
                }
            }
        }
        compose.waitForIdle()
        compose.onAllNodesWithContentDescription(Strings.chatBack()).assertCountEquals(1)
        compose.onNodeWithText("worker-a").performClick()
        compose.waitForIdle()
        compose.onAllNodesWithContentDescription(Strings.chatBack()).assertCountEquals(2)

        tester.emulateSavedInstanceStateRestore()
        compose.waitForIdle()
        compose.onAllNodesWithContentDescription(Strings.chatBack()).assertCountEquals(2)
    }
}
