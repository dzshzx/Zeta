package com.dzshzx.zeta.ui.pane

import androidx.compose.ui.test.assertCountEquals
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import com.dzshzx.zeta.core.SessionStatus
import com.dzshzx.zeta.core.SessionSummary
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.Fixtures
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.ProvideAppModules
import org.junit.Test

class SessionPaneFilterTest : ComposeUiTest() {
    @Test
    fun quickFilterPillsFilterActiveAndPendingSessions() {
        val runtime = Fixtures.readyRuntime(app)
        val sessions =
            listOf(
                SessionSummary(
                    "s-run",
                    "/w/s-run.jsonl",
                    "/work/a",
                    "运行中会话",
                    "",
                    300,
                    backend = Fixtures.workstation.id,
                ),
                SessionSummary(
                    "s-wait",
                    "/w/s-wait.jsonl",
                    "/work/b",
                    "待审批会话",
                    "",
                    200,
                    backend = Fixtures.workstation.id,
                ),
                SessionSummary(
                    "s-idle",
                    "/w/s-idle.jsonl",
                    "/work/c",
                    "空闲历史会话",
                    "",
                    100,
                    backend = Fixtures.workstation.id,
                ),
            )
        val statuses =
            mapOf(
                "s-run" to SessionStatus(SessionStatus.Activity.Answering),
                "s-wait" to SessionStatus(SessionStatus.Activity.Waiting),
                "s-idle" to SessionStatus(SessionStatus.Activity.Idle),
            )
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    TestSessionPane(
                        sessions = sessions,
                        statusOf = { statuses[it] },
                    )
                }
            }
        }
        compose.waitForIdle()
        compose.onNodeWithText(Strings.sidebarFilterAll()).assertExists()
        compose.onNodeWithText(Strings.sidebarFilterActiveCount(2)).assertExists()
        compose.onNodeWithText(Strings.sidebarFilterPendingCount(1)).assertExists()
        compose.onNodeWithText("空闲历史会话").assertExists()

        compose.onNodeWithText(Strings.sidebarFilterPendingCount(1)).performClick()
        compose.waitForIdle()
        compose.onNodeWithText("待审批会话").assertExists()
        compose.onAllNodesWithText("运行中会话").assertCountEquals(0)
        compose.onAllNodesWithText("空闲历史会话").assertCountEquals(0)

        compose.onNodeWithText(Strings.sidebarFilterActiveCount(2)).performClick()
        compose.waitForIdle()
        compose.onNodeWithText("运行中会话").assertExists()
        compose.onNodeWithText("待审批会话").assertExists()
        compose.onAllNodesWithText("空闲历史会话").assertCountEquals(0)
    }

    @Test
    fun pendingPillAutoHidesWhenNoSessionAwaitsApproval() {
        val runtime = Fixtures.readyRuntime(app)
        val sessions =
            listOf(
                SessionSummary(
                    "s-idle",
                    "/w/s-idle.jsonl",
                    "/work/c",
                    "空闲会话",
                    "",
                    100,
                    backend = Fixtures.workstation.id,
                ),
            )
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    TestSessionPane(sessions = sessions)
                }
            }
        }
        compose.waitForIdle()
        compose.onNodeWithText(Strings.sidebarFilterAll()).assertExists()
        compose.onNodeWithText(Strings.sidebarFilterActive()).assertExists()
        compose.onAllNodesWithText(Strings.sidebarFilterPending()).assertCountEquals(0)
    }
}
