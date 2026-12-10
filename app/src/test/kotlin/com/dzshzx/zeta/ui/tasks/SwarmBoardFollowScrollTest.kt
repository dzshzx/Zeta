package com.dzshzx.zeta.ui.tasks

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performTouchInput
import androidx.compose.ui.test.swipeDown
import com.dzshzx.zeta.core.conv.SwarmBoardMember
import com.dzshzx.zeta.core.conv.SwarmMessage
import com.dzshzx.zeta.core.conv.SwarmPage
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.app.ZetaTheme
import org.junit.Test

/** 验证协同工作板消息板在用户拖动后立刻暂停跟随最新，新消息到达时不会把列表强行拉回底部。 */
class SwarmBoardFollowScrollTest : ComposeUiTest() {
    @Test
    fun draggingUpCancelsFollowLatestBeforeNewMessagesArrive() {
        val baseMessages =
            (1..25).map { idx ->
                SwarmMessage(
                    seq = idx,
                    agent = "worker-1",
                    text = "消息正文内容第 $idx 条，用来撑开列表高度便于验证手动滚动取消贴底跟随。",
                    time = "12:00:00",
                    kind = "post",
                )
            }
        var board by
            mutableStateOf(
                SwarmPage(
                    watched = true,
                    loaded = true,
                    rev = 1,
                    id = "sw-test",
                    title = "测试协同",
                    backend = "local",
                    head = baseMessages.size,
                    boardEpoch = 1,
                    workingCount = 1,
                    total = baseMessages.size,
                    members =
                        listOf(
                            SwarmBoardMember(
                                name = "worker-1",
                                role = "worker",
                                roleText = "执行成员",
                                model = "sonnet",
                                status = "working",
                                statusText = "工作中",
                                displayStatusText = "工作中",
                                conversationId = "c1",
                            ),
                        ),
                    activeMembers =
                        listOf(
                            SwarmBoardMember(
                                name = "worker-1",
                                role = "worker",
                                roleText = "执行成员",
                                model = "sonnet",
                                status = "working",
                                statusText = "工作中",
                                displayStatusText = "工作中",
                                conversationId = "c1",
                            ),
                        ),
                    messages = baseMessages,
                ),
            )

        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme(darkTheme = false, windowBackdrop = false) {
                SwarmBoardPage(
                    board = board,
                    onBack = {},
                    initialTab = SwarmTab.Feed,
                )
            }
        }
        advanceUi(600)

        // 初始开启跟随最新，已滚到最底部（第 25 条可见）
        compose.onNodeWithText(baseMessages.last().text, substring = true).assertIsDisplayed()

        // 向下滑（向上翻看较早消息），拖动开始即取消跟随最新
        repeat(4) {
            compose.onRoot().performTouchInput { swipeDown() }
            advanceUi(300)
        }

        // 此时到达新消息，列表不应被强行拉回底部
        val newest =
            SwarmMessage(
                seq = 26,
                agent = "worker-1",
                text = "最新到达的 26 号消息不应把向上翻看的列表拉回底部",
                time = "12:01:00",
                kind = "post",
            )
        board =
            board.copy(
                rev = 2,
                head = 26,
                total = 26,
                messages = baseMessages + newest,
            )
        advanceUi(500)

        compose.onNodeWithText(newest.text, substring = true).assertDoesNotExist()
    }
}
