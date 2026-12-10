package com.dzshzx.zeta.ui.settings

import androidx.compose.ui.test.assertCountEquals
import androidx.compose.ui.test.getUnclippedBoundsInRoot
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
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.Fixtures
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.ProvideAppModules
import java.time.LocalTime
import org.junit.Assert.assertEquals
import org.junit.Test

/** 定时任务与通知触发里的 Antigravity 权限配置：四项模式加全部放行开关、切换工具规整、以及通知触发开启全部放行时的高风险提示。 */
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
        val runtime = Fixtures.readyRuntime(app)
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
            ProvideAppModules(runtime) {
                ZetaTheme(windowBackdrop = false) {
                    NotifyTriggerScreen(
                        backend = Backends.LOCAL,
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
                ZetaTheme(windowBackdrop = false) {
                    NotifyTriggerScreen(
                        backend = Backends.LOCAL,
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
    fun scheduleEditorShowsAgyAllowAllToggleAndHidesItForClaude() {
        val runtime = Fixtures.readyRuntime(app)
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
            ProvideAppModules(runtime) {
                ZetaTheme(windowBackdrop = false) {
                    ScheduleScreen(
                        backend = Backends.LOCAL,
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

    /** 打开通知触发页时，权限提示行在首帧就在位，后续刷新不会把规则列表往下顶。 */
    @Test
    fun notifyTriggerPermissionBannerDoesNotShiftListAfterFirstFrame() {
        val runtime = Fixtures.readyRuntime(app)
        NotifyRuleStore.update(app) {
            listOf(
                NotifyRule(
                    id = "r-layout",
                    name = "取件码规则",
                    packageName = "com.example.chat",
                    appLabel = "Chat",
                    prompt = "处理 {text}",
                ),
            )
        }
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme(windowBackdrop = false) {
                    NotifyTriggerScreen(
                        backend = Backends.LOCAL,
                        onBack = {},
                        onOpenConversation = {},
                    )
                }
            }
        }
        compose.onNodeWithText(Strings.notifyListenerMissing()).assertExists()
        val initialTop = compose.onNodeWithText("取件码规则").getUnclippedBoundsInRoot().top
        compose.mainClock.advanceTimeBy(1_500)
        // 等待 Dispatchers.IO 定时刷新一轮写回并完成重组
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

    /** 打开定时任务页时，精确闹钟权限提示行在首帧就在位，后续刷新不会把任务列表往下顶。 */
    @Test
    fun schedulePermissionBannerDoesNotShiftListAfterFirstFrame() {
        val runtime = Fixtures.readyRuntime(app)
        ScheduleStore.update(app) {
            listOf(
                ScheduledTask(
                    id = "t-layout",
                    name = "早间巡检",
                    prompt = "查状态",
                    rule = ScheduleRule.Daily(LocalTime.of(9, 0)),
                ),
            )
        }
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme(windowBackdrop = false) {
                    ScheduleScreen(
                        backend = Backends.LOCAL,
                        onBack = {},
                        onOpenConversation = {},
                    )
                }
            }
        }
        compose.onNodeWithText(Strings.settingsScheduleExactAlarmMissing()).assertExists()
        val initialTop = compose.onNodeWithText("早间巡检").getUnclippedBoundsInRoot().top
        compose.mainClock.advanceTimeBy(1_500)
        // 等待 Dispatchers.IO 定时刷新一轮写回并完成重组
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

    /** 打开权限健康页时，在后台线程异步加载本地权限快照，加载完成后不再显示「检查中」。 */
    @Test
    fun permissionHealthScreenLoadsSnapshotAsynchronously() {
        val runtime = Fixtures.readyRuntime(app)
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme(windowBackdrop = false) {
                    PermissionHealthScreen(onBack = {}, onOpenLinux = {})
                }
            }
        }
        awaitMain(5_000L) {
            compose.waitForIdle()
            compose.onAllNodesWithText(Strings.commonChecking()).fetchSemanticsNodes().isEmpty()
        }
        compose.onAllNodesWithText(Strings.commonChecking()).assertCountEquals(0)
    }
}
