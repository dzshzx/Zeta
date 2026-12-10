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
import com.dzshzx.zeta.core.conv.SwarmBoardMember
import com.dzshzx.zeta.core.conv.SwarmChannel
import com.dzshzx.zeta.core.conv.SwarmMessage
import com.dzshzx.zeta.core.conv.SwarmPage
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.Fixtures
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.ProvideAppModules
import org.junit.Assert.assertEquals
import org.junit.Test

/** 协同看板配置变更（转屏）后保留当前标签页、频道筛选、已结束成员展开状态和打开的成员详情。 */
class SwarmBoardSaveStateTest : ComposeUiTest() {
    private fun sampleBoard(): SwarmPage {
        val workerA =
            SwarmBoardMember(
                name = "worker-a",
                role = "worker",
                roleText = "执行成员",
                model = "sonnet",
                status = "working",
                statusText = "工作中",
                displayStatusText = "工作中",
                conversationId = "conv-a",
            )
        val workerDone =
            SwarmBoardMember(
                name = "worker-done",
                role = "worker",
                roleText = "执行成员",
                model = "sonnet",
                status = "killed",
                statusText = "已终止",
                displayStatusText = "已终止",
                conversationId = "conv-done",
                terminated = true,
            )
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
            members = listOf(workerA, workerDone),
            activeMembers = listOf(workerA),
            terminatedMembers = listOf(workerDone),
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
                terminatedExpanded = true,
                channelFilter = "design",
                followingLatest = false,
            )
        val saved =
            with(SwarmBoardUiState.Saver) {
                androidx.compose.runtime.saveable.SaverScope { true }.save(original)
            }
        val restored = SwarmBoardUiState.Saver.restore(saved!!)!!
        assertEquals(SwarmTab.Feed, restored.tab)
        assertEquals(true, restored.terminatedExpanded)
        assertEquals("design", restored.channelFilter)
        assertEquals(false, restored.followingLatest)
    }

    @Test
    fun tabAndChannelFilterSurviveRecreation() {
        val board = sampleBoard()
        val tester = StateRestorationTester(compose)
        tester.setContent {
            ZetaTheme(windowBackdrop = false) {
                SwarmBoardPage(board = board, onBack = {})
            }
        }
        compose.waitForIdle()
        // 切到动态标签并筛选 design 频道
        compose.onNodeWithText(Strings.swarmTabFeed(2)).performClick()
        compose.waitForIdle()
        compose.onNode(hasText("#design") and hasClickAction()).performClick()
        compose.waitForIdle()
        compose.onNodeWithText("设计频道消息二", substring = true).assertIsDisplayed()
        compose.onAllNodesWithText("默认频道消息一", substring = true).assertCountEquals(0)

        // 模拟转屏重建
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
                ZetaTheme(windowBackdrop = false) {
                    SwarmBoardScreen(conversationKey = key, onBack = {})
                }
            }
        }
        compose.waitForIdle()
        compose.onAllNodesWithContentDescription(Strings.chatBack()).assertCountEquals(1)
        // 点击成员打开子代理详情页（SlideInPage 叠在看板上，返回钮变为 2 个）
        compose.onNodeWithText("worker-a").performClick()
        compose.waitForIdle()
        compose.onAllNodesWithContentDescription(Strings.chatBack()).assertCountEquals(2)

        // 模拟转屏重建，打开的成员详情页仍保留
        tester.emulateSavedInstanceStateRestore()
        compose.waitForIdle()
        compose.onAllNodesWithContentDescription(Strings.chatBack()).assertCountEquals(2)
    }
}
