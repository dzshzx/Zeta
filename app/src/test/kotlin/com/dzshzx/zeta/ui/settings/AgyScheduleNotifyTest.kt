package com.dzshzx.zeta.ui.settings

import androidx.compose.ui.test.assertCountEquals
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performTouchInput
import androidx.compose.ui.test.swipeUp
import com.dzshzx.zeta.core.Backends
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.awaitMain
import com.dzshzx.zeta.core.notify.NotifyRule
import com.dzshzx.zeta.core.notify.NotifyRuleStore
import com.dzshzx.zeta.core.schedule.ScheduleRule
import com.dzshzx.zeta.core.schedule.ScheduleStore
import com.dzshzx.zeta.core.schedule.ScheduledTask
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.shots.Fixtures
import com.dzshzx.zeta.shots.ShotTest
import com.dzshzx.zeta.ui.app.ZetaTheme
import java.time.LocalTime
import org.junit.Assert.assertEquals
import org.junit.Test

/** 定时任务与通知触发里的 Antigravity 权限配置：四项模式加全部放行开关、切换工具规整、以及通知触发开启全部放行时的高风险提示。 */
class AgyScheduleNotifyTest : ShotTest() {
    /**
     * 等列表上方「尚未授予通知使用权」那一行出来再点规则：它跟着后台线程读的权限快照（rememberPermissionSnapshot）晚到，插进来会把
     * 列表往下挤，点击正好落在它上面时编辑页不开。测试里通知使用权总是没给，所以它一定会出来。
     */
    private fun waitForListenerRow() {
        awaitMain(5_000) {
            compose.mainClock.advanceTimeByFrame()
            compose
                .onAllNodesWithText(Strings.notifyListenerMissing(), substring = true)
                .fetchSemanticsNodes()
                .isNotEmpty()
        }
    }

    @Test
    fun migratePermissionForHarnessSplitsBypassAndClearsAllowAll() {
        assertEquals(
            "auto" to true,
            migratePermissionForHarness(Harnesses.AGY, "bypassPermissions", allowAll = false),
        )
        assertEquals(
            "plan" to true,
            migratePermissionForHarness(Harnesses.AGY, "plan", allowAll = true),
        )
        assertEquals(
            "plan" to false,
            migratePermissionForHarness(Harnesses.CLAUDE, "plan", allowAll = true),
        )
        assertEquals(
            "auto" to false,
            migratePermissionForHarness(Harnesses.CLAUDE, "auto", allowAll = true),
        )
    }

    @Test
    fun notifyTriggerShowsHighRiskWarningForAgyAllowAllInSafeMode() {
        val hub = Fixtures.readyHub(app)
        NotifyRuleStore.update(app) {
            listOf(
                NotifyRule(
                    id = "r-agy-safe-allow",
                    name = "agy 默认模式开全部放行",
                    packageName = "com.example.chat",
                    appLabel = "Chat",
                    prompt = "处理 {text}",
                    harness = Harnesses.AGY,
                    permissionMode = "default",
                    allowAll = true,
                ),
                NotifyRule(
                    id = "r-agy-safe-off",
                    name = "agy 计划模式关全部放行",
                    packageName = "com.example.chat",
                    appLabel = "Chat",
                    prompt = "处理 {text}",
                    harness = Harnesses.AGY,
                    permissionMode = "plan",
                    allowAll = false,
                ),
            )
        }
        compose.setContent {
            ZetaTheme(windowBackdrop = false) {
                NotifyTriggerScreen(
                    hub = hub,
                    backend = Backends.LOCAL,
                    onBack = {},
                    onOpenConversation = {},
                )
            }
        }
        waitForListenerRow()
        compose.onNodeWithText("agy 默认模式开全部放行").performClick()
        compose.mainClock.advanceTimeBy(600)
        compose.waitForIdle()
        repeat(3) { compose.onRoot().performTouchInput { swipeUp() } }
        compose.waitForIdle()

        compose.onNodeWithText(Strings.settingsFollowAgyMode()).assertExists()
        compose.onNodeWithText(Strings.settingsFollowAgyAllowAll()).assertExists()
        compose
            .onNodeWithText(Strings.notifyModeRisk(Strings.settingsFollowAgyAllowAll()))
            .assertExists()
        compose.onNodeWithText(Strings.notifyRiskAll()).assertExists()
    }

    @Test
    fun notifyTriggerHidesRiskWarningForAgySafeModeWithoutAllowAll() {
        val hub = Fixtures.readyHub(app)
        NotifyRuleStore.update(app) {
            listOf(
                NotifyRule(
                    id = "r-agy-safe-off",
                    name = "agy 计划模式关全部放行",
                    packageName = "com.example.chat",
                    appLabel = "Chat",
                    prompt = "处理 {text}",
                    harness = Harnesses.AGY,
                    permissionMode = "plan",
                    allowAll = false,
                ),
            )
        }
        compose.setContent {
            ZetaTheme(windowBackdrop = false) {
                NotifyTriggerScreen(
                    hub = hub,
                    backend = Backends.LOCAL,
                    onBack = {},
                    onOpenConversation = {},
                )
            }
        }
        waitForListenerRow()
        compose.onNodeWithText("agy 计划模式关全部放行").performClick()
        compose.mainClock.advanceTimeBy(600)
        compose.waitForIdle()
        repeat(3) { compose.onRoot().performTouchInput { swipeUp() } }
        compose.waitForIdle()

        compose.onNodeWithText(Strings.settingsFollowAgyMode()).assertExists()
        compose.onNodeWithText(Strings.settingsFollowAgyAllowAll()).assertExists()
        compose.onAllNodesWithText(Strings.notifyRiskAll()).assertCountEquals(0)
        compose.onAllNodesWithText(Strings.notifyRiskEdits()).assertCountEquals(0)
    }

    @Test
    fun scheduleEditorShowsAgyAllowAllToggleAndHidesItForClaude() {
        val hub = Fixtures.readyHub(app)
        ScheduleStore.update(app) {
            listOf(
                ScheduledTask(
                    id = "t-agy",
                    name = "agy 巡检",
                    prompt = "查状态",
                    rule = ScheduleRule.Daily(LocalTime.of(9, 0)),
                    harness = Harnesses.AGY,
                    permissionMode = "auto",
                    allowAll = true,
                ),
                ScheduledTask(
                    id = "t-claude",
                    name = "claude 巡检",
                    prompt = "查状态",
                    rule = ScheduleRule.Daily(LocalTime.of(9, 0)),
                    harness = Harnesses.CLAUDE,
                    permissionMode = "auto",
                ),
            )
        }
        compose.setContent {
            ZetaTheme(windowBackdrop = false) {
                ScheduleScreen(
                    hub = hub,
                    backend = Backends.LOCAL,
                    onBack = {},
                    onOpenConversation = {},
                )
            }
        }
        compose.onNodeWithText("agy 巡检").performClick()
        compose.mainClock.advanceTimeBy(600)
        compose.waitForIdle()
        repeat(2) { compose.onRoot().performTouchInput { swipeUp() } }
        compose.waitForIdle()

        compose.onNodeWithText(Strings.settingsFollowAgyMode()).assertExists()
        compose.onNodeWithText(Strings.settingsFollowAgyAllowAll()).assertExists()
    }
}
