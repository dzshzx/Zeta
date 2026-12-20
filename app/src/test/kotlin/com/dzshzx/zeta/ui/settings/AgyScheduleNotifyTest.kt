package com.dzshzx.zeta.ui.settings

import androidx.compose.ui.test.assertCountEquals
import androidx.compose.ui.test.assertIsNotEnabled
import androidx.compose.ui.test.getUnclippedBoundsInRoot
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performTouchInput
import androidx.compose.ui.test.swipeUp
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.awaitMain
import com.dzshzx.zeta.core.notify.NotifyRule
import com.dzshzx.zeta.core.notify.NotifyRuleStore
import com.dzshzx.zeta.core.notify.NotifyRules
import com.dzshzx.zeta.core.schedule.ScheduleRule
import com.dzshzx.zeta.core.schedule.ScheduleStore
import com.dzshzx.zeta.core.schedule.ScheduledTask
import com.dzshzx.zeta.core.schedule.Schedules
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.Fixtures
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.ProvideAppModules
import java.time.LocalTime
import org.junit.Assert.assertEquals
import org.junit.Test

class AgyScheduleNotifyTest : ComposeUiTest() {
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
            "approval_policy=on-request,approvals_reviewer=auto_review" to false,
            migratePermissionForHarness(Harnesses.CODEX, "plan", allowAll = true),
        )
        assertEquals(
            "approval_policy=on-request,approvals_reviewer=auto_review" to false,
            migratePermissionForHarness(Harnesses.CODEX, "auto", allowAll = true),
        )
    }

    @Test
    fun notifyTriggerShowsHighRiskWarningForAgyAllowAllInSafeMode() {
        val runtime = Fixtures.readyRuntime(app)
        NotifyRuleStore.update(app) {
            listOf(
                NotifyRule(
                    id = "r-agy-safe-allow",
                    backend = Fixtures.workstation.id,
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
                    backend = Fixtures.workstation.id,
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
            ProvideAppModules(runtime) {
                ZetaTheme {
                    NotifyTriggerScreen(
                        backend = Fixtures.workstation.id,
                        onBack = {},
                        onOpenConversation = {},
                    )
                }
            }
        }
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
        val runtime = Fixtures.readyRuntime(app)
        NotifyRuleStore.update(app) {
            listOf(
                NotifyRule(
                    id = "r-agy-safe-off",
                    backend = Fixtures.workstation.id,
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
            ProvideAppModules(runtime) {
                ZetaTheme {
                    NotifyTriggerScreen(
                        backend = Fixtures.workstation.id,
                        onBack = {},
                        onOpenConversation = {},
                    )
                }
            }
        }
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
    fun scheduleEditorShowsAgyAllowAllToggleAndHidesItForCodex() {
        val runtime = Fixtures.readyRuntime(app)
        ScheduleStore.update(app) {
            listOf(
                ScheduledTask(
                    id = "t-agy",
                    backend = Fixtures.workstation.id,
                    name = "agy 巡检",
                    prompt = "查状态",
                    rule = ScheduleRule.Daily(LocalTime.of(9, 0)),
                    harness = Harnesses.AGY,
                    permissionMode = "auto",
                    allowAll = true,
                ),
                ScheduledTask(
                    id = "t-codex",
                    backend = Fixtures.workstation.id,
                    name = "codex 巡检",
                    prompt = "查状态",
                    rule = ScheduleRule.Daily(LocalTime.of(9, 0)),
                    harness = Harnesses.CODEX,
                    permissionMode = "config",
                ),
            )
        }
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    ScheduleScreen(
                        backend = Fixtures.workstation.id,
                        onBack = {},
                        onOpenConversation = {},
                    )
                }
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

    @Test
    fun notifyTriggerPermissionBannerDoesNotShiftListAfterFirstFrame() {
        val runtime = Fixtures.readyRuntime(app)
        NotifyRuleStore.update(app) {
            listOf(
                NotifyRule(
                    id = "r-layout",
                    backend = Fixtures.workstation.id,
                    name = "取件码规则",
                    packageName = "com.example.chat",
                    appLabel = "Chat",
                    prompt = "处理 {text}",
                ),
            )
        }
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    NotifyTriggerScreen(
                        backend = Fixtures.workstation.id,
                        onBack = {},
                        onOpenConversation = {},
                    )
                }
            }
        }
        compose.onNodeWithText(Strings.notifyListenerMissing()).assertExists()
        val initialTop = compose.onNodeWithText("取件码规则").getUnclippedBoundsInRoot().top
        compose.mainClock.advanceTimeBy(1_500)
        awaitMain(3_000L) {
            compose.waitForIdle()
            compose
                .onAllNodesWithText(Strings.notifyListenerMissing())
                .fetchSemanticsNodes()
                .size == 1
        }
        val afterTop = compose.onNodeWithText("取件码规则").getUnclippedBoundsInRoot().top
        assertEquals(initialTop, afterTop)
    }

    @Test
    fun schedulePermissionBannerDoesNotShiftListAfterFirstFrame() {
        val runtime = Fixtures.readyRuntime(app)
        ScheduleStore.update(app) {
            listOf(
                ScheduledTask(
                    id = "t-layout",
                    backend = Fixtures.workstation.id,
                    name = "早间巡检",
                    prompt = "查状态",
                    rule = ScheduleRule.Daily(LocalTime.of(9, 0)),
                ),
            )
        }
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    ScheduleScreen(
                        backend = Fixtures.workstation.id,
                        onBack = {},
                        onOpenConversation = {},
                    )
                }
            }
        }
        compose.onNodeWithText(Strings.settingsScheduleExactAlarmMissing()).assertExists()
        val initialTop = compose.onNodeWithText("早间巡检").getUnclippedBoundsInRoot().top
        compose.mainClock.advanceTimeBy(1_500)
        awaitMain(3_000L) {
            compose.waitForIdle()
            compose
                .onAllNodesWithText(Strings.settingsScheduleExactAlarmMissing())
                .fetchSemanticsNodes()
                .size == 1
        }
        val afterTop = compose.onNodeWithText("早间巡检").getUnclippedBoundsInRoot().top
        assertEquals(initialTop, afterTop)
    }

    @Test
    fun permissionHealthScreenLoadsSnapshotAsynchronously() {
        val runtime = Fixtures.readyRuntime(app)
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    PermissionHealthScreen(onBack = {})
                }
            }
        }
        awaitMain(5_000L) {
            compose.waitForIdle()
            compose.onAllNodesWithText(Strings.commonChecking()).fetchSemanticsNodes().isEmpty()
        }
        compose.onAllNodesWithText(Strings.commonChecking()).assertCountEquals(0)
    }

    @Test
    fun scheduleScreenShowsGlobalLimitNoticeWhenFull() {
        val runtime = Fixtures.readyRuntime(app)
        try {
            ScheduleStore.update(app) {
                (1..Schedules.MAX_TASKS).map { i ->
                    ScheduledTask(
                        id = "t-limit-$i",
                        backend = "other-host",
                        name = "任务$i",
                        prompt = "巡检",
                        rule = ScheduleRule.Daily(LocalTime.of(8, 0)),
                    )
                }
            }
            compose.setContent {
                ProvideAppModules(runtime) {
                    ZetaTheme {
                        ScheduleScreen(
                            backend = Fixtures.workstation.id,
                            onBack = {},
                            onOpenConversation = {},
                        )
                    }
                }
            }
            compose
                .onNodeWithText(Strings.settingsScheduleLimitReached(Schedules.MAX_TASKS))
                .assertExists()
            compose.onNodeWithText(Strings.settingsScheduleLimitReachedSummary()).assertExists()
            compose.onNodeWithContentDescription(Strings.settingsScheduleNew()).assertIsNotEnabled()
        } finally {
            ScheduleStore.update(app) { emptyList() }
        }
    }

    @Test
    fun notifyTriggerScreenShowsGlobalLimitNoticeWhenFull() {
        val runtime = Fixtures.readyRuntime(app)
        try {
            NotifyRuleStore.update(app) {
                (1..NotifyRules.MAX_RULES).map { i ->
                    NotifyRule(
                        id = "r-limit-$i",
                        backend = "other-host",
                        name = "规则$i",
                        packageName = "com.example.app",
                        appLabel = "App",
                        prompt = "处理 {text}",
                    )
                }
            }
            compose.setContent {
                ProvideAppModules(runtime) {
                    ZetaTheme {
                        NotifyTriggerScreen(
                            backend = Fixtures.workstation.id,
                            onBack = {},
                            onOpenConversation = {},
                        )
                    }
                }
            }
            compose.onNodeWithText(Strings.notifyLimitReached(NotifyRules.MAX_RULES)).assertExists()
            compose.onNodeWithText(Strings.notifyLimitReachedSummary()).assertExists()
            compose.onNodeWithContentDescription(Strings.notifyNewRule()).assertIsNotEnabled()
        } finally {
            NotifyRuleStore.update(app) { emptyList() }
        }
    }
}
