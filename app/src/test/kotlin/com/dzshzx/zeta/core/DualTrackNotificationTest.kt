package com.dzshzx.zeta.core

import android.Manifest
import android.app.Application
import android.app.Notification
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.RobolectricTests
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test
import org.junit.experimental.categories.Category
import org.junit.runner.RunWith
import org.robolectric.Robolectric
import org.robolectric.RobolectricTestRunner
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config

/**
 * 双轨通知 Robolectric 验证：
 * 1. HyperOS 轨道：即使 Android 17 且具备 promoted 权限，也绝对走超级岛 `miui.focus.*`、绝不设
 *    `EXTRA_REQUEST_PROMOTED_ONGOING` 或 `ProgressStyle`（零 HyperOS 回归）；
 * 2. 非小米 Android 16+ 轨道：走官方 `Notification.ProgressStyle` + `setRequestPromotedOngoing(true)` +
 *    `setShortCriticalText`，绝不污染 `miui.focus.*` extras；
 * 3. 标准降级轨道：不设 `EXTRA_REQUEST_PROMOTED_ONGOING`。
 */
@RunWith(RobolectricTestRunner::class)
@Category(RobolectricTests::class)
@Config(sdk = [37])
class DualTrackNotificationTest {
    private val app: Application
        get() = ApplicationProvider.getApplicationContext()

    @Before
    fun setUp() {
        shadowOf(app).grantPermissions(Manifest.permission.POST_NOTIFICATIONS)
    }

    @After
    fun tearDown() {
        NotificationEnvDetector.resetForTest()
        AgentService.forgetState()
    }

    private fun service() = Robolectric.buildService(AgentService::class.java).create().get()

    private fun sampleLive(kind: StepKind = StepKind.TOOL) =
        LiveStatus(
            key = "conv-1",
            title = "整理代码",
            text = "运行单元测试",
            kind = kind,
            startedAt = 2_000L,
            runningCount = 1,
        )

    private fun sampleWaiting() =
        AgentFocus.Waiting(
            key = "conv-1",
            requestId = "req-42",
            title = "执行命令",
            text = "需要你确认：git status",
            short = "待确认",
            right = "git status",
            detail = "命令原文：git status",
            replies = listOf(AlertReply.Allow, AlertReply.Deny),
            silent = false,
        )

    @Test
    fun hyperOsTrackStrictlyUsesSuperIslandAndNeverSetsPromotedOngoing() {
        NotificationEnvDetector.envOverrideForTest =
            NotificationEnv(isHyperOsOrMiui = true, sdkInt = 37, canPostPromoted = true)
        val svc = service()

        val progress =
            svc.notification(
                StatusNotice(
                    active = true,
                    busy = true,
                    runningText = "整理代码",
                    runningCount = 1,
                    focus = AgentFocus.Progress(sampleLive()),
                ),
            )
        assertFalse(
            "HyperOS 严禁设置 EXTRA_REQUEST_PROMOTED_ONGOING",
            progress.extras.getBoolean(Notification.EXTRA_REQUEST_PROMOTED_ONGOING),
        )
        assertNull("HyperOS 不设 shortCriticalText", progress.shortCriticalText)
        assertNull(
            "HyperOS 进行中不使用 ProgressStyle",
            progress.extras.getString(Notification.EXTRA_TEMPLATE),
        )
        assertNotNull("HyperOS 必须保留超级岛焦点参数", progress.extras.getString(FocusParam.EXTRA))
        assertNotNull(progress.extras.getBundle(FocusParam.PICS))

        val waiting =
            svc.notification(
                StatusNotice(
                    active = true,
                    busy = true,
                    runningText = "执行命令",
                    runningCount = 1,
                    focus = sampleWaiting(),
                ),
            )
        assertFalse(waiting.extras.getBoolean(Notification.EXTRA_REQUEST_PROMOTED_ONGOING))
        assertNotNull(waiting.extras.getString(FocusParam.EXTRA))
        assertEquals(
            "HyperOS 等待确认保留 BigTextStyle 详情",
            "命令原文：git status",
            waiting.extras.getCharSequence(Notification.EXTRA_BIG_TEXT).toString(),
        )
    }

    @Test
    fun nonXiaomiAndroid16PromotedTrackUsesOfficialProgressStyleLiveUpdates() {
        NotificationEnvDetector.envOverrideForTest =
            NotificationEnv(isHyperOsOrMiui = false, sdkInt = 37, canPostPromoted = true)
        val svc = service()

        val progress =
            svc.notification(
                StatusNotice(
                    active = true,
                    busy = true,
                    runningText = "整理代码",
                    runningCount = 1,
                    focus = AgentFocus.Progress(sampleLive(StepKind.TOOL)),
                ),
            )
        assertTrue(
            "非小米 Android 16+ 必须开启 promoted ongoing",
            progress.extras.getBoolean(Notification.EXTRA_REQUEST_PROMOTED_ONGOING),
        )
        assertEquals("执行中", progress.shortCriticalText)
        assertTrue(
            "必须使用官方 Notification.ProgressStyle 模板",
            progress.extras
                .getString(Notification.EXTRA_TEMPLATE)
                .orEmpty()
                .contains("ProgressStyle"),
        )
        assertTrue(progress.extras.getBoolean(Notification.EXTRA_PROGRESS_INDETERMINATE))
        assertNull("Live Updates 轨道不注入小米焦点参数", progress.extras.getString(FocusParam.EXTRA))
        assertNull(progress.extras.getBundle(FocusParam.PICS))
        assertNull(progress.extras.getBundle(FocusParam.ACTIONS))

        // 暂停/需用户关注时切换为确定态进度段
        val paused =
            svc.notification(
                StatusNotice(
                    active = true,
                    busy = true,
                    runningText = "整理代码",
                    runningCount = 1,
                    focus = AgentFocus.Progress(sampleLive(StepKind.PAUSED)),
                ),
            )
        assertTrue(paused.extras.getBoolean(Notification.EXTRA_REQUEST_PROMOTED_ONGOING))
        assertFalse(paused.extras.getBoolean(Notification.EXTRA_PROGRESS_INDETERMINATE))

        val waiting =
            svc.notification(
                StatusNotice(
                    active = true,
                    busy = true,
                    runningText = "执行命令",
                    runningCount = 1,
                    focus = sampleWaiting(),
                ),
            )
        assertTrue(waiting.extras.getBoolean(Notification.EXTRA_REQUEST_PROMOTED_ONGOING))
        assertEquals("待确认", waiting.shortCriticalText)
        assertTrue(
            "有待确认详情时必须保留 BigTextStyle，不覆写丢失命令原文",
            waiting.extras
                .getString(Notification.EXTRA_TEMPLATE)
                .orEmpty()
                .contains("BigTextStyle"),
        )
        assertEquals(
            "命令原文：git status",
            waiting.extras.getCharSequence(Notification.EXTRA_BIG_TEXT).toString(),
        )
        assertNull(waiting.extras.getString(FocusParam.EXTRA))
        assertEquals(listOf("允许", "拒绝"), waiting.actions.map { it.title.toString() })

        // 无详情时回退确定态 ProgressStyle
        val waitingNoDetail =
            svc.notification(
                StatusNotice(
                    active = true,
                    busy = true,
                    runningText = "执行命令",
                    runningCount = 1,
                    focus = sampleWaiting().copy(detail = ""),
                ),
            )
        assertTrue(waitingNoDetail.extras.getBoolean(Notification.EXTRA_REQUEST_PROMOTED_ONGOING))
        assertEquals("待确认", waitingNoDetail.shortCriticalText)
        assertTrue(
            waitingNoDetail.extras
                .getString(Notification.EXTRA_TEMPLATE)
                .orEmpty()
                .contains("ProgressStyle"),
        )
    }

    @Test
    fun standardTrackWithoutPromotedPermissionDoesNotPromote() {
        NotificationEnvDetector.envOverrideForTest =
            NotificationEnv(isHyperOsOrMiui = false, sdkInt = 37, canPostPromoted = false)
        val svc = service()

        val progress =
            svc.notification(
                StatusNotice(
                    active = true,
                    busy = true,
                    runningText = "整理代码",
                    runningCount = 1,
                    focus = AgentFocus.Progress(sampleLive()),
                ),
            )
        assertFalse(progress.extras.getBoolean(Notification.EXTRA_REQUEST_PROMOTED_ONGOING))
        assertNull(progress.shortCriticalText)
    }
}
