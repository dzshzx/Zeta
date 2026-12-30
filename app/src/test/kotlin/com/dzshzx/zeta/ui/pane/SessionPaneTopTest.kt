package com.dzshzx.zeta.ui.pane

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.assertIsNotDisplayed
import androidx.compose.ui.test.hasScrollToIndexAction
import androidx.compose.ui.test.longClick
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollToIndex
import androidx.compose.ui.test.performTouchInput
import com.dzshzx.zeta.core.ActiveChatCounts
import com.dzshzx.zeta.core.ActiveChatItem
import com.dzshzx.zeta.core.SessionStatus
import com.dzshzx.zeta.core.SessionSummary
import com.dzshzx.zeta.core.ZetaRuntime
import com.dzshzx.zeta.core.hub.HubSessionPatch
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.Fixtures
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.ProvideAppModules
import java.util.Calendar
import org.junit.Assert.assertTrue
import org.junit.Test

class SessionPaneTopTest : ComposeUiTest() {
    private val todayStart =
        Calendar.getInstance()
            .apply {
                set(Calendar.HOUR_OF_DAY, 0)
                set(Calendar.MINUTE, 0)
                set(Calendar.SECOND, 0)
                set(Calendar.MILLISECOND, 0)
            }
            .timeInMillis

    private fun session(
        id: String,
        title: String,
        updated: Long,
        backend: String,
    ) =
        SessionSummary(
            id,
            "/home/u/.codex/sessions/2026/12/05/$id.jsonl",
            "/w",
            title,
            "",
            updated,
            backend = backend,
        )

    private val earlier =
        (1..30).map { session("e$it", "较早的对话 $it", todayStart - it * 86_400_000L, "local") }

    private val newer =
        (1..3).map {
            session("t$it", "今天的对话 $it", todayStart + (10 - it) * 60_000L, "r1")
        }

    private fun show(
        setupRuntime: (ZetaRuntime) -> Unit = {},
    ): Pair<ZetaRuntime, (List<SessionSummary>) -> Unit> {
        var sessions by mutableStateOf(earlier)
        val runtime = Fixtures.readyRuntime(app)
        setupRuntime(runtime)
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme(darkTheme = false) {
                ProvideAppModules(runtime) { TestSessionPane(sessions) }
            }
        }
        advanceUi()
        return runtime to { sessions = it }
    }

    private fun enterMultiSelectOnFirstSession() {
        compose.onNodeWithText("较早的对话 1").performTouchInput { longClick() }
        advanceUi()
        compose.onNodeWithText(Strings.sidebarSelect()).performClick()
        advanceUi()
        compose.onNodeWithContentDescription(Strings.sidebarExitSelection()).assertExists()
    }

    @Test
    fun newSessionsAboveShowWhenAtTop() {
        val (_, update) = show()
        compose.onNodeWithText(Strings.sidebarChats()).assertIsDisplayed()
        update((newer + earlier).sortedByDescending { it.updated })
        advanceUi()
        compose.onNodeWithText(Strings.sidebarChats()).assertIsDisplayed()
        compose.onNodeWithText("今天的对话 1").assertIsDisplayed()
    }

    @Test
    fun scrolledDownStaysWhereItWas() {
        val (_, update) = show()
        compose.mainClock.autoAdvance = true
        compose.onNode(hasScrollToIndexAction()).performScrollToIndex(15)
        compose.mainClock.autoAdvance = false
        advanceUi()
        compose.onNodeWithText("较早的对话 15").assertIsDisplayed()
        update((newer + earlier).sortedByDescending { it.updated })
        advanceUi()
        compose.onNodeWithText("较早的对话 15").assertIsDisplayed()
        compose.onNodeWithText("今天的对话 1").assertIsNotDisplayed()
    }

    @Test
    fun exitingMultiSelectAtTopKeepsBackgroundTasksEntryDisplayed() {
        show { runtime ->
            runtime.sessionList.applyHubPatch(
                HubSessionPatch(
                    full = false,
                    sideUpdated = true,
                    activeChats =
                        listOf(
                            ActiveChatItem(
                                backend = "local",
                                id = "e1",
                                title = "较早的对话 1",
                                activity = SessionStatus.Activity.Waiting,
                                pendingCount = 1,
                            ),
                        ),
                    activeChatCounts = ActiveChatCounts(waiting = 1),
                ),
            )
        }
        compose.onNodeWithText(Strings.tasksEntry()).assertIsDisplayed()
        val headerBottom =
            compose
                .onNodeWithContentDescription(Strings.sidebarNewConversation())
                .fetchSemanticsNode()
                .boundsInRoot
                .bottom
        val initialEntryBounds =
            compose.onNodeWithText(Strings.tasksEntry()).fetchSemanticsNode().boundsInRoot
        assertTrue(
            "初始后台任务入口应位于顶栏下方: entry=$initialEntryBounds, headerBottom=$headerBottom",
            initialEntryBounds.top >= headerBottom,
        )

        enterMultiSelectOnFirstSession()
        compose.onNodeWithContentDescription(Strings.sidebarExitSelection()).performClick()
        advanceUi()

        val entryNode = compose.onNodeWithText(Strings.tasksEntry())
        entryNode.assertIsDisplayed()
        val afterEntryBounds = entryNode.fetchSemanticsNode().boundsInRoot
        assertTrue(
            "退出多选后后台任务入口被推入顶栏下方/视口上方: entry=$afterEntryBounds, initialTop=${initialEntryBounds.top}, headerBottom=$headerBottom",
            afterEntryBounds.top >= headerBottom,
        )
    }

    @Test
    fun problemBannerAppearingInMultiSelectAtTopIsDisplayed() {
        val (runtime, _) = show()
        compose.onNodeWithText(Strings.sidebarChats()).assertIsDisplayed()

        enterMultiSelectOnFirstSession()
        val headerBottom =
            compose
                .onNodeWithContentDescription(Strings.sidebarExitSelection())
                .fetchSemanticsNode()
                .boundsInRoot
                .bottom
        val error = "无法读取对话列表"
        compose.runOnUiThread {
            runtime.sessionList.applyHubPatch(
                HubSessionPatch(
                    full = false,
                    problemUpdated = true,
                    problem = error,
                ),
            )
        }
        advanceUi()

        val bannerNode = compose.onNodeWithText(error)
        bannerNode.assertIsDisplayed()
        val bannerBounds = bannerNode.fetchSemanticsNode().boundsInRoot
        assertTrue(
            "多选顶部出现的错误横幅被推入顶栏下方/视口上方: banner=$bannerBounds, headerBottom=$headerBottom",
            bannerBounds.top >= headerBottom,
        )
    }
}
