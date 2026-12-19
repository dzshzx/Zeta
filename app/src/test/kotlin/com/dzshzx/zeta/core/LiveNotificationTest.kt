package com.dzshzx.zeta.core

import android.Manifest
import android.app.Activity
import android.app.Application
import android.app.KeyguardManager
import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.content.Intent
import android.os.Looper
import android.os.PowerManager
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.RobolectricTests
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.core.ssh.MemorySshKeyStore
import com.dzshzx.zeta.core.voice.ReadAloudService
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.phone.AccessibilityGuard
import com.dzshzx.zeta.phone.PhoneTools
import com.dzshzx.zeta.phone.ZetaAccessibilityService
import com.dzshzx.zeta.ui.Fixtures
import java.io.File
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.boolean
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.put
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
 * 通知（Robolectric 上用真的 Notification.Builder）：前台服务那唯一一条通知在有对话进行中或等你确认时直接挂超级岛焦点参数， 不申请 Android 16
 * 的实时通知（见 docs/assistant.md「超级岛（焦点通知）鉴权」）；无对话焦点时退回安静的普通保活通知。 胶囊那句当前步骤分出的类别（大岛左边的词据此取）。岛和卡片的样子要上真机看。
 */
@RunWith(RobolectricTestRunner::class)
@Category(RobolectricTests::class)
@Config(sdk = [37])
class LiveNotificationTest {
    private val app: Application
        get() = ApplicationProvider.getApplicationContext()

    @Before
    fun grantNotifications() =
        shadowOf(app).grantPermissions(Manifest.permission.POST_NOTIFICATIONS)

    @After
    fun resetLockAndService() {
        shadowOf(app.getSystemService(KeyguardManager::class.java)).setKeyguardLocked(false)
        shadowOf(app.getSystemService(PowerManager::class.java)).setIsInteractive(true)
        LockRedactedNoticeRegistry.resetForTest()
        AgentService.forgetState()
        ScreenLock.resetForTest()
    }

    private fun service() = Robolectric.buildService(AgentService::class.java).create().get()

    private fun live(runningCount: Int = 1) =
        LiveStatus(
            "s1",
            "修 bug",
            "运行 ls",
            StepKind.TOOL,
            startedAt = 1_000L,
            runningCount = runningCount,
        )

    private fun progress(live: LiveStatus): Notification =
        service()
            .notification(
                StatusNotice(
                    active = true,
                    busy = true,
                    running = listOf(live.title),
                    focus = AgentFocus.Progress(live),
                ),
            )

    @Test
    fun progressCarriesStepWithoutPromotion() {
        val n = progress(live())
        assertFalse(n.extras.getBoolean(Notification.EXTRA_REQUEST_PROMOTED_ONGOING))
        assertNull(n.shortCriticalText)
        assertEquals("执行中", focus(n)["aodTitle"]!!.jsonPrimitive.content)
        // 进行中走 CHANNEL_ALERT 以便 HyperOS 焦点插件渲染，靠静音组不出声不弹横幅
        assertEquals(Notifier.CHANNEL_ALERT, n.channelId)
        assertEquals(Notifier.SILENT_GROUP, n.group)
        assertEquals(
            AppVariant.current.notificationTitle("修 bug"),
            n.extras.getCharSequence(Notification.EXTRA_TITLE).toString(),
        )
        assertEquals("运行 ls", n.extras.getCharSequence(Notification.EXTRA_TEXT).toString())
        assertEquals(1_000L, n.`when`)
        assertTrue(n.extras.getBoolean(Notification.EXTRA_SHOW_CHRONOMETER))
        assertEquals("进行中没有按钮", 0, n.actions?.size ?: 0)
        assertNull(focus(n)["textButton"])
        assertTrue(n.extras.getBundle(FocusParam.PICS)!!.containsKey(FocusParam.PIC_APP))
        assertEquals(
            "s1",
            shadowOf(n.contentIntent)
                .savedIntent
                .getStringExtra("com.dzshzx.zeta.extra.CONVERSATION"),
        )

        val multi =
            progress(
                LiveUpdate.status(
                    key = "s1",
                    modelLabel = "Claude Sonnet 4.5",
                    step = Step("运行 ls", StepKind.TOOL),
                    startedAt = 1_000L,
                    runningCount = 3,
                ),
            )
        assertEquals(
            AppVariant.current.notificationTitle("3 个任务运行中"),
            multi.extras.getCharSequence(Notification.EXTRA_TITLE).toString(),
        )
        assertEquals(
            "U7a=B：正文不再拼接重复人数后缀",
            "运行 ls",
            multi.extras.getCharSequence(Notification.EXTRA_TEXT).toString(),
        )
        assertEquals("运行 ls", big(focus(multi), "imageTextInfoRight"))
        assertEquals(Notification.VISIBILITY_PRIVATE, n.visibility)
        assertNotNull(n.publicVersion)
        assertEquals(
            AppVariant.current.notificationTitle(Strings.notifyLockedRunningTitle()),
            n.publicVersion.extras.getCharSequence(Notification.EXTRA_TITLE).toString(),
        )
        assertEquals(
            Strings.notifyLockedRunningBody(),
            n.publicVersion.extras.getCharSequence(Notification.EXTRA_TEXT).toString(),
        )
    }

    @Test
    fun notificationsRedactContentWhenLockedAndRefreshOnBroadcast() {
        val keyguard = shadowOf(app.getSystemService(KeyguardManager::class.java))
        val waiting =
            AgentFocus.Waiting(
                key = "s-secret",
                requestId = "req-1",
                title = "机密对话标题",
                text = "需要你确认：rm -rf /tmp/demo",
                short = "待确认",
                right = "rm -rf /tmp/demo",
                detail = "命令原文：rm -rf /tmp/demo",
                replies = listOf(AlertReply.Allow, AlertReply.Deny),
                silent = false,
            )
        val runningState =
            StatusNotice(
                active = true,
                busy = true,
                running = listOf("机密对话标题"),
                focus = AgentFocus.Progress(live()),
            )

        keyguard.setKeyguardLocked(true)
        val svc = service()

        val lockedProgress = svc.notification(runningState)
        assertEquals(Notification.VISIBILITY_PUBLIC, lockedProgress.visibility)
        assertNull(lockedProgress.publicVersion)
        assertEquals(
            AppVariant.current.notificationTitle(Strings.notifyLockedRunningTitle()),
            lockedProgress.extras.getCharSequence(Notification.EXTRA_TITLE).toString(),
        )
        assertEquals(
            Strings.notifyLockedRunningBody(),
            lockedProgress.extras.getCharSequence(Notification.EXTRA_TEXT).toString(),
        )
        val lockedProgressFocus = focus(lockedProgress)
        assertEquals(
            Strings.notifyLockedRunningTitle(),
            lockedProgressFocus["iconTextInfo"]!!.jsonObject["title"]!!.jsonPrimitive.content,
        )
        assertEquals(
            Strings.notifyLockedRunningBody(),
            lockedProgressFocus["iconTextInfo"]!!.jsonObject["content"]!!.jsonPrimitive.content,
        )
        assertEquals(
            Strings.notifyLockedRunningTitle(),
            lockedProgressFocus["aodTitle"]!!.jsonPrimitive.content,
        )
        assertEquals(
            Strings.notifyLockedRunningTitle(),
            big(lockedProgressFocus, "imageTextInfoLeft"),
        )
        assertEquals(
            Strings.notifyLockedRunningBody().clipLine(FocusParam.ISLAND_CHARS),
            big(lockedProgressFocus, "imageTextInfoRight"),
        )
        assertFalse(lockedProgressFocus.toString().contains(live().short))
        assertFalse(lockedProgressFocus.toString().contains("运行 ls"))

        val lockedService =
            svc.notification(
                StatusNotice(active = true, busy = true, running = listOf("机密对话标题")),
            )
        assertEquals(Notification.VISIBILITY_PUBLIC, lockedService.visibility)
        assertNull(lockedService.publicVersion)
        assertEquals(
            AppVariant.current.notificationTitle(Strings.notifyLockedRunningTitle()),
            lockedService.extras.getCharSequence(Notification.EXTRA_TITLE).toString(),
        )
        assertEquals(
            Strings.notifyLockedRunningBody(),
            lockedService.extras.getCharSequence(Notification.EXTRA_TEXT).toString(),
        )
        assertEquals("锁屏保活通知不暴露运行控制或截屏按钮", 0, lockedService.actions?.size ?: 0)

        val lockedWaiting = svc.notification(runningState.copy(focus = waiting))
        assertEquals(Notification.VISIBILITY_PUBLIC, lockedWaiting.visibility)
        assertNull(lockedWaiting.publicVersion)
        assertEquals(
            AppVariant.current.notificationTitle(Strings.notifyLockedAlertTitle()),
            lockedWaiting.extras.getCharSequence(Notification.EXTRA_TITLE).toString(),
        )
        assertEquals(
            Strings.notifyLockedAlertBody(),
            lockedWaiting.extras.getCharSequence(Notification.EXTRA_TEXT).toString(),
        )
        assertNull(
            "锁屏态不得附加确认详情 BigText",
            lockedWaiting.extras.getCharSequence(Notification.EXTRA_BIG_TEXT),
        )
        assertEquals(2, lockedWaiting.actions.size)
        assertTrue(
            "锁屏态等待通知的所有操作按钮（含拒绝）均须先解锁",
            lockedWaiting.actions.all { it.isAuthenticationRequired },
        )
        val lockedWaitingFocus = focus(lockedWaiting)
        assertEquals(
            Strings.notifyLockedAlertTitle(),
            lockedWaitingFocus["iconTextInfo"]!!.jsonObject["title"]!!.jsonPrimitive.content,
        )
        assertEquals(
            Strings.notifyLockedAlertBody(),
            lockedWaitingFocus["iconTextInfo"]!!.jsonObject["content"]!!.jsonPrimitive.content,
        )
        assertEquals(
            Strings.notifyLockedAlertTitle(),
            lockedWaitingFocus["aodTitle"]!!.jsonPrimitive.content,
        )
        assertEquals(
            Strings.notifyLockedAlertTitle(),
            big(lockedWaitingFocus, "imageTextInfoLeft"),
        )
        assertEquals(
            Strings.notifyLockedAlertBody().clipLine(FocusParam.ISLAND_CHARS),
            big(lockedWaitingFocus, "imageTextInfoRight"),
        )
        assertNull("锁屏焦点参数不附带回复按钮文案", lockedWaitingFocus["textButton"])
        assertTrue(
            "锁屏焦点参数不附带按钮 Bundle",
            lockedWaiting.extras.getBundle(FocusParam.ACTIONS)!!.isEmpty,
        )
        assertEquals(
            "锁屏态等待焦点通知不得自动弹岛",
            false,
            lockedWaitingFocus["enableFloat"]?.jsonPrimitive?.boolean,
        )
        assertEquals(
            "锁屏态等待焦点通知不得首次浮窗",
            false,
            lockedWaitingFocus["islandFirstFloat"]?.jsonPrimitive?.boolean,
        )
        assertFalse(lockedWaitingFocus.toString().contains(waiting.short))
        assertFalse(lockedWaitingFocus.toString().contains("rm -rf /tmp/demo"))

        val lockedQuestion =
            svc.notification(
                runningState.copy(
                    focus =
                        waiting.copy(
                            replies = listOf(AlertReply.Answer("删除生产数据库")),
                        ),
                ),
            )
        assertEquals("锁屏态隐藏带明文选项的 Answer 按钮", 0, lockedQuestion.actions?.size ?: 0)
        assertFalse(focus(lockedQuestion).toString().contains("删除生产数据库"))

        // 锁屏下发出的 ID_ALERT 主动脱敏且不附 BigText，解锁仍在列时静默还原（U8=A）
        Notifier.completed(
            app,
            key = "s-secret",
            title = "机密完成标题",
            text = "已完成：机密结论",
            bigText = "展开后的机密详情",
        )
        val manager = shadowOf(app.getSystemService(NotificationManager::class.java))
        val lockedCompleted =
            manager.activeNotifications.single { it.id == Notifier.ID_ALERT }.notification
        assertEquals(Notification.VISIBILITY_PUBLIC, lockedCompleted.visibility)
        assertNull(lockedCompleted.publicVersion)
        assertEquals(
            AppVariant.current.notificationTitle(Strings.notifyLockedAlertTitle()),
            lockedCompleted.extras.getCharSequence(Notification.EXTRA_TITLE).toString(),
        )
        assertEquals(
            Strings.notifyLockedAlertBody(),
            lockedCompleted.extras.getCharSequence(Notification.EXTRA_TEXT).toString(),
        )
        assertFalse(
            lockedCompleted.extras
                .getCharSequence(Notification.EXTRA_TEXT)
                .toString()
                .contains("机密结论"),
        )
        assertNull(
            "锁屏态 ID_ALERT 不得附加 BigText",
            lockedCompleted.extras.getCharSequence(Notification.EXTRA_BIG_TEXT),
        )

        // 前台服务随解锁/息屏广播自动切换原文与脱敏版本
        val controller =
            Robolectric.buildService(
                AgentService::class.java,
                Intent(app, AgentService::class.java),
            )
        AgentService.update(app, runningState)
        controller.create().startCommand(0, 1)
        val started = controller.get()
        assertEquals(
            Strings.notifyLockedRunningBody(),
            shadowOf(started)
                .lastForegroundNotification
                .extras
                .getCharSequence(Notification.EXTRA_TEXT)
                .toString(),
        )
        keyguard.setKeyguardLocked(false)
        app.sendBroadcast(Intent(Intent.ACTION_USER_PRESENT))
        shadowOf(Looper.getMainLooper()).idle()
        assertEquals(
            "运行 ls",
            shadowOf(started)
                .lastForegroundNotification
                .extras
                .getCharSequence(Notification.EXTRA_TEXT)
                .toString(),
        )
        // 解锁后仍在列的 ID_ALERT 已静默还原为真实正文与 BigText，并附 VISIBILITY_PRIVATE + publicVersion
        val restoredCompleted =
            manager.activeNotifications.single { it.id == Notifier.ID_ALERT }.notification
        assertEquals(Notification.VISIBILITY_PRIVATE, restoredCompleted.visibility)
        assertTrue(restoredCompleted.flags and Notification.FLAG_ONLY_ALERT_ONCE != 0)
        assertEquals(Notifier.SILENT_GROUP, restoredCompleted.group)
        assertEquals(
            AppVariant.current.notificationTitle("机密完成标题"),
            restoredCompleted.extras.getCharSequence(Notification.EXTRA_TITLE).toString(),
        )
        assertEquals(
            "已完成：机密结论",
            restoredCompleted.extras.getCharSequence(Notification.EXTRA_TEXT).toString(),
        )
        assertEquals(
            "展开后的机密详情",
            restoredCompleted.extras.getCharSequence(Notification.EXTRA_BIG_TEXT).toString(),
        )
        val publicCompleted = restoredCompleted.publicVersion
        assertNotNull(publicCompleted)
        assertEquals(Notification.VISIBILITY_PUBLIC, publicCompleted.visibility)
        assertEquals(
            AppVariant.current.notificationTitle(Strings.notifyLockedAlertTitle()),
            publicCompleted.extras.getCharSequence(Notification.EXTRA_TITLE).toString(),
        )
        assertEquals(
            Strings.notifyLockedAlertBody(),
            publicCompleted.extras.getCharSequence(Notification.EXTRA_TEXT).toString(),
        )
        assertNull(publicCompleted.extras.getCharSequence(Notification.EXTRA_BIG_TEXT))
        keyguard.setKeyguardLocked(true)
        app.sendBroadcast(Intent(Intent.ACTION_SCREEN_OFF))
        shadowOf(Looper.getMainLooper()).idle()
        assertEquals(
            Strings.notifyLockedRunningBody(),
            shadowOf(started)
                .lastForegroundNotification
                .extras
                .getCharSequence(Notification.EXTRA_TEXT)
                .toString(),
        )
        controller.destroy()
    }

    @Test
    fun screenOffRaceAndLockRefreshStayRedactedAndSilent() {
        val keyguard = shadowOf(app.getSystemService(KeyguardManager::class.java))
        val power = shadowOf(app.getSystemService(PowerManager::class.java))
        keyguard.setKeyguardLocked(false)
        power.setIsInteractive(true)
        val waiting =
            AgentFocus.Waiting(
                key = "s-secret",
                requestId = "req-race",
                title = "机密对话标题",
                text = "需要你确认：rm -rf /tmp/demo",
                short = "待确认",
                right = "rm -rf /tmp/demo",
                detail = "命令原文：rm -rf /tmp/demo",
                replies = listOf(AlertReply.Allow, AlertReply.Deny),
                silent = false,
            )
        val waitingState =
            StatusNotice(
                active = true,
                busy = true,
                running = listOf("机密对话标题"),
                focus = waiting,
            )
        val controller =
            Robolectric.buildService(
                AgentService::class.java,
                Intent(app, AgentService::class.java),
            )
        AgentService.update(app, waitingState)
        controller.create().startCommand(0, 1)
        val started = controller.get()

        val initial = shadowOf(started).lastForegroundNotification
        assertEquals(0, initial.flags and Notification.FLAG_ONLY_ALERT_ONCE)
        assertEquals(true, focus(initial)["enableFloat"]?.jsonPrimitive?.boolean)
        assertEquals(true, focus(initial)["islandFirstFloat"]?.jsonPrimitive?.boolean)
        assertEquals(2, initial.actions.size)
        assertTrue(initial.actions.first().isAuthenticationRequired)
        assertFalse(initial.actions.last().isAuthenticationRequired)

        // 息屏瞬间 isKeyguardLocked 仍可能为 false，收到 ACTION_SCREEN_OFF 必须立即脱敏并静默刷新
        app.sendBroadcast(Intent(Intent.ACTION_SCREEN_OFF))
        shadowOf(Looper.getMainLooper()).idle()
        val screenOff = shadowOf(started).lastForegroundNotification
        assertEquals(Notification.VISIBILITY_PUBLIC, screenOff.visibility)
        assertEquals(
            AppVariant.current.notificationTitle(Strings.notifyLockedAlertTitle()),
            screenOff.extras.getCharSequence(Notification.EXTRA_TITLE).toString(),
        )
        assertEquals(
            Strings.notifyLockedAlertBody(),
            screenOff.extras.getCharSequence(Notification.EXTRA_TEXT).toString(),
        )
        assertTrue(screenOff.flags and Notification.FLAG_ONLY_ALERT_ONCE != 0)
        assertEquals(Notifier.SILENT_GROUP, screenOff.group)
        val screenOffFocus = focus(screenOff)
        assertEquals(false, screenOffFocus["enableFloat"]?.jsonPrimitive?.boolean)
        assertEquals(false, screenOffFocus["islandFirstFloat"]?.jsonPrimitive?.boolean)
        assertEquals(
            Strings.notifyLockedAlertTitle(),
            screenOffFocus["iconTextInfo"]!!.jsonObject["title"]!!.jsonPrimitive.content,
        )
        assertEquals(
            Strings.notifyLockedAlertBody(),
            screenOffFocus["iconTextInfo"]!!.jsonObject["content"]!!.jsonPrimitive.content,
        )
        assertFalse(screenOffFocus.toString().contains(waiting.short))
        assertFalse(screenOffFocus.toString().contains("rm -rf /tmp/demo"))
        assertEquals(2, screenOff.actions.size)
        assertTrue(
            "锁屏态等待通知的所有操作按钮（含拒绝）均须先解锁",
            screenOff.actions.all { it.isAuthenticationRequired },
        )

        // 解锁刷新也须走静默路径，不二次响铃、震动或弹岛，并恢复解锁态按钮策略
        app.sendBroadcast(Intent(Intent.ACTION_USER_PRESENT))
        shadowOf(Looper.getMainLooper()).idle()
        val unlocked = shadowOf(started).lastForegroundNotification
        assertEquals(Notification.VISIBILITY_PRIVATE, unlocked.visibility)
        assertEquals(
            "需要你确认：rm -rf /tmp/demo",
            unlocked.extras.getCharSequence(Notification.EXTRA_TEXT).toString(),
        )
        assertTrue(unlocked.flags and Notification.FLAG_ONLY_ALERT_ONCE != 0)
        assertEquals(Notifier.SILENT_GROUP, unlocked.group)
        assertEquals(false, focus(unlocked)["enableFloat"]?.jsonPrimitive?.boolean)
        assertEquals(false, focus(unlocked)["islandFirstFloat"]?.jsonPrimitive?.boolean)
        assertTrue(unlocked.actions.first().isAuthenticationRequired)
        assertFalse(unlocked.actions.last().isAuthenticationRequired)

        // 息屏（isInteractive == false）即使 keyguard 未锁，也按锁屏脱敏并强制解锁验证
        power.setIsInteractive(false)
        ScreenLock.refresh(app)
        val nonInteractive = started.notification(waitingState)
        assertEquals(
            Strings.notifyLockedAlertBody(),
            nonInteractive.extras.getCharSequence(Notification.EXTRA_TEXT).toString(),
        )
        assertFalse(focus(nonInteractive).toString().contains("rm -rf /tmp/demo"))
        assertTrue(nonInteractive.actions.all { it.isAuthenticationRequired })

        // 显式 lockRefresh = true 时强制 ONLY_ALERT_ONCE 且 FocusParam 不 float
        power.setIsInteractive(true)
        val silentRefresh = started.notification(waitingState, locked = false, lockRefresh = true)
        assertTrue(silentRefresh.flags and Notification.FLAG_ONLY_ALERT_ONCE != 0)
        assertEquals(Notifier.SILENT_GROUP, silentRefresh.group)
        assertEquals(false, focus(silentRefresh)["enableFloat"]?.jsonPrimitive?.boolean)
        assertEquals(false, focus(silentRefresh)["islandFirstFloat"]?.jsonPrimitive?.boolean)
        controller.destroy()
    }

    @Test
    fun agentServiceRedactsWithoutAccessibilityAndRecoversWhenUserPresentIsMissed() {
        val keyguard = shadowOf(app.getSystemService(KeyguardManager::class.java))
        val power = shadowOf(app.getSystemService(PowerManager::class.java))
        assertNull("前提：无障碍服务未连接", ZetaAccessibilityService.instance)
        keyguard.setKeyguardLocked(false)
        power.setIsInteractive(true)

        val waiting =
            AgentFocus.Waiting(
                key = "s-secret",
                requestId = "req-hyperos",
                title = "机密任务",
                text = "需要你确认：rm -rf /tmp/demo",
                short = "待确认",
                right = "rm -rf /tmp/demo",
                detail = "命令原文：rm -rf /tmp/demo",
                replies = listOf(AlertReply.Allow, AlertReply.Deny),
                silent = false,
            )
        val waitingState =
            StatusNotice(
                active = true,
                busy = true,
                running = listOf("机密任务"),
                focus = waiting,
            )
        val controller =
            Robolectric.buildService(
                AgentService::class.java,
                Intent(app, AgentService::class.java),
            )
        AgentService.update(app, waitingState)
        controller.create().startCommand(0, 1)
        val started = controller.get()
        try {
            fun assertSilentPlaintext(note: Notification, expectedText: String) {
                assertEquals(Notification.VISIBILITY_PRIVATE, note.visibility)
                assertEquals(
                    expectedText,
                    note.extras.getCharSequence(Notification.EXTRA_TEXT).toString(),
                )
                assertTrue(note.flags and Notification.FLAG_ONLY_ALERT_ONCE != 0)
                assertEquals(Notifier.SILENT_GROUP, note.group)
                val f = focus(note)
                assertEquals(false, f["enableFloat"]?.jsonPrimitive?.boolean)
                assertEquals(false, f["islandFirstFloat"]?.jsonPrimitive?.boolean)
            }

            // 1. 无障碍未连接时息屏仍立即脱敏
            app.sendBroadcast(Intent(Intent.ACTION_SCREEN_OFF))
            shadowOf(Looper.getMainLooper()).idle()
            assertEquals(
                Strings.notifyLockedAlertBody(),
                shadowOf(started)
                    .lastForegroundNotification
                    .extras
                    .getCharSequence(Notification.EXTRA_TEXT)
                    .toString(),
            )

            // 2. 息屏状态落位后再模拟解锁漏掉 USER_PRESENT，经 ScreenLock.onWindowChanged() 静默恢复明文
            power.setIsInteractive(false)
            ScreenLock.refresh(app)
            assertEquals(
                Strings.notifyLockedAlertBody(),
                shadowOf(started)
                    .lastForegroundNotification
                    .extras
                    .getCharSequence(Notification.EXTRA_TEXT)
                    .toString(),
            )
            power.setIsInteractive(true)
            ScreenLock.onWindowChanged()
            assertSilentPlaintext(
                shadowOf(started).lastForegroundNotification,
                "需要你确认：rm -rf /tmp/demo",
            )

            // 3. 再次锁屏并待系统状态落位后，模拟解锁漏广播，经 AgentService.update(sameState) 静默恢复明文
            app.sendBroadcast(Intent(Intent.ACTION_SCREEN_OFF))
            shadowOf(Looper.getMainLooper()).idle()
            assertEquals(
                Strings.notifyLockedAlertBody(),
                shadowOf(started)
                    .lastForegroundNotification
                    .extras
                    .getCharSequence(Notification.EXTRA_TEXT)
                    .toString(),
            )
            power.setIsInteractive(false)
            ScreenLock.refresh(app)
            power.setIsInteractive(true)
            AgentService.update(app, waitingState)
            assertSilentPlaintext(
                shadowOf(started).lastForegroundNotification,
                "需要你确认：rm -rf /tmp/demo",
            )
        } finally {
            controller.destroy()
        }

        // 4. 冻结恢复后经 HubHost.onActivityResumed() 解锁并静默恢复明文（含 isKeyguardLocked 尚未清零的早恢复场景）
        AgentService.forgetState()
        ScreenLock.resetForTest()
        val runtime =
            testRuntime(
                app = app,
                attachHubBridge = false,
                keyFactory = { Fixtures.sshKey },
                keyStore = MemorySshKeyStore(),
            )
        val host =
            HubHost(
                app = app,
                settings = runtime.settings,
                deviceSettingsProvider = { runtime.deviceSettings },
                conversationsProvider = { runtime.conversations },
                sessionListProvider = { runtime.sessionList },
                draftsProvider = { runtime.drafts },
                accountsProvider = { runtime.accounts },
                platformProvider = { runtime.platform },
                keyFactory = { Fixtures.sshKey },
                keyStore = MemorySshKeyStore(),
                hubProgram = { File("/nonexistent/zeta-hub") },
                attachHubBridge = false,
                startAndroidServices = true,
            )
        host.start()
        val resumeController =
            Robolectric.buildService(
                AgentService::class.java,
                Intent(app, AgentService::class.java),
            )
        val activity = Robolectric.buildActivity(Activity::class.java).create().start()
        try {
            val bg =
                Conversation(
                    store = runtime.conversations,
                    cwd = "/w",
                    sessionId = "s-bg",
                    title = "后台机密会话",
                    backend = "r-1",
                )
            runtime.conversations.park(bg)
            bg.core { it.copy(busy = true, title = "后台机密会话") }
            runtime.platform.turnEvents.activityChanged()
            resumeController.create().startCommand(0, 1)
            val svc = resumeController.get()

            keyguard.setKeyguardLocked(true)
            power.setIsInteractive(false)
            app.sendBroadcast(Intent(Intent.ACTION_SCREEN_OFF))
            activity.stop()
            shadowOf(Looper.getMainLooper()).idle()
            assertEquals(
                Strings.notifyLockedRunningBody(),
                shadowOf(svc)
                    .lastForegroundNotification
                    .extras
                    .getCharSequence(Notification.EXTRA_TEXT)
                    .toString(),
            )

            // 亮屏但系统仍报 keyguardLocked=true 且未派发 USER_PRESENT；主屏 Activity resume 后须切回明文并保持静默
            power.setIsInteractive(true)
            activity.restart().resume()
            shadowOf(Looper.getMainLooper()).idle()
            val afterResume = shadowOf(svc).lastForegroundNotification
            assertFalse(ScreenLock.locked.value)
            assertEquals(Notification.VISIBILITY_PRIVATE, afterResume.visibility)
            assertEquals(
                Strings.coreStepThinking(),
                afterResume.extras.getCharSequence(Notification.EXTRA_TEXT).toString(),
            )
            assertTrue(afterResume.flags and Notification.FLAG_ONLY_ALERT_ONCE != 0)
            assertEquals(Notifier.SILENT_GROUP, afterResume.group)
            assertEquals(false, focus(afterResume)["enableFloat"]?.jsonPrimitive?.boolean)
            assertEquals(false, focus(afterResume)["islandFirstFloat"]?.jsonPrimitive?.boolean)

            // 早恢复后（isKeyguardLocked 仍为 true）发生 StatusNotice 变更或迟到 ACTION_SCREEN_ON 均须保持明文不回退脱敏
            bg.core { it.copy(busy = true, title = "后台机密会话·更新", reportedModel = "claude-opus-4-6") }
            runtime.platform.turnEvents.activityChanged()
            shadowOf(Looper.getMainLooper()).idle()
            val afterNoticeChange = shadowOf(svc).lastForegroundNotification
            assertFalse(ScreenLock.locked.value)
            assertEquals(Notification.VISIBILITY_PRIVATE, afterNoticeChange.visibility)
            assertEquals(
                AppVariant.current.notificationTitle("claude-opus-4-6"),
                afterNoticeChange.extras.getCharSequence(Notification.EXTRA_TITLE).toString(),
            )
            assertEquals(
                Strings.coreStepThinking(),
                afterNoticeChange.extras.getCharSequence(Notification.EXTRA_TEXT).toString(),
            )

            app.sendBroadcast(Intent(Intent.ACTION_SCREEN_ON))
            shadowOf(Looper.getMainLooper()).idle()
            val afterLateScreenOn = shadowOf(svc).lastForegroundNotification
            assertFalse(ScreenLock.locked.value)
            assertEquals(Notification.VISIBILITY_PRIVATE, afterLateScreenOn.visibility)
            assertEquals(
                AppVariant.current.notificationTitle("claude-opus-4-6"),
                afterLateScreenOn.extras.getCharSequence(Notification.EXTRA_TITLE).toString(),
            )
            assertEquals(
                Strings.coreStepThinking(),
                afterLateScreenOn.extras.getCharSequence(Notification.EXTRA_TEXT).toString(),
            )
        } finally {
            activity.pause().stop().destroy()
            resumeController.destroy()
            host.shutdown()
            runtime.host.shutdown()
        }
    }

    @Test
    fun screenOffRaceWindowIgnoresSyncRefreshNoticeChangeAndHubHostScreenOff() {
        val keyguard = shadowOf(app.getSystemService(KeyguardManager::class.java))
        val power = shadowOf(app.getSystemService(PowerManager::class.java))
        keyguard.setKeyguardLocked(false)
        power.setIsInteractive(true)

        val runtime =
            testRuntime(
                app = app,
                attachHubBridge = false,
                keyFactory = { Fixtures.sshKey },
                keyStore = MemorySshKeyStore(),
            )
        val host =
            HubHost(
                app = app,
                settings = runtime.settings,
                deviceSettingsProvider = { runtime.deviceSettings },
                conversationsProvider = { runtime.conversations },
                sessionListProvider = { runtime.sessionList },
                draftsProvider = { runtime.drafts },
                accountsProvider = { runtime.accounts },
                platformProvider = { runtime.platform },
                keyFactory = { Fixtures.sshKey },
                keyStore = MemorySshKeyStore(),
                hubProgram = { File("/nonexistent/zeta-hub") },
                attachHubBridge = false,
                startAndroidServices = true,
            )
        host.start()
        val controller =
            Robolectric.buildService(
                AgentService::class.java,
                Intent(app, AgentService::class.java),
            )
        try {
            val bg =
                Conversation(
                    store = runtime.conversations,
                    cwd = "/w",
                    sessionId = "s-race-bg",
                    title = "机密后台会话",
                    backend = "r-1",
                )
            runtime.conversations.park(bg)
            bg.core { it.copy(busy = true, title = "机密后台会话") }
            runtime.platform.turnEvents.activityChanged()
            controller.create().startCommand(0, 1)
            val svc = controller.get()

            assertEquals(
                Strings.coreStepThinking(),
                shadowOf(svc)
                    .lastForegroundNotification
                    .extras
                    .getCharSequence(Notification.EXTRA_TEXT)
                    .toString(),
            )

            fun assertRedacted(note: Notification) {
                assertTrue(ScreenLock.locked.value)
                assertEquals(Notification.VISIBILITY_PUBLIC, note.visibility)
                assertEquals(
                    AppVariant.current.notificationTitle(Strings.notifyLockedRunningTitle()),
                    note.extras.getCharSequence(Notification.EXTRA_TITLE).toString(),
                )
                assertEquals(
                    Strings.notifyLockedRunningBody(),
                    note.extras.getCharSequence(Notification.EXTRA_TEXT).toString(),
                )
                val f = focus(note)
                assertFalse(f.toString().contains("机密"))
                assertFalse(f.toString().contains("运行 ls"))
                assertFalse(f.toString().contains(Strings.coreStepThinking()))
            }

            // 竞态窗口（isInteractive=true && isKeyguardLocked=false）内触发 ACTION_SCREEN_OFF（含
            // HubHost.handleScreenOff）
            app.sendBroadcast(Intent(Intent.ACTION_SCREEN_OFF))
            shadowOf(Looper.getMainLooper()).idle()
            assertRedacted(shadowOf(svc).lastForegroundNotification)

            // 重复触发 HubHost.handleScreenOff()（覆盖 silentState=true 分支）
            app.sendBroadcast(Intent(Intent.ACTION_SCREEN_OFF))
            shadowOf(Looper.getMainLooper()).idle()
            assertRedacted(shadowOf(svc).lastForegroundNotification)

            // StatusNotice 变更（state != published）且显式传入滞后 interactive=true 仍须保持脱敏
            val updatedNotice =
                StatusNotice(
                    active = true,
                    busy = true,
                    running = listOf("机密后台会话"),
                    focus = AgentFocus.Progress(live()),
                )
            AgentService.update(app, updatedNotice, interactive = true)
            assertRedacted(shadowOf(svc).lastForegroundNotification)

            // 同状态（state == published）显式传入滞后 interactive=true 仍须保持脱敏
            AgentService.update(app, updatedNotice, interactive = true)
            assertRedacted(shadowOf(svc).lastForegroundNotification)

            // 竞态窗口内窗口变化回调也不得提前撤销脱敏
            ScreenLock.onWindowChanged()
            assertRedacted(shadowOf(svc).lastForegroundNotification)
        } finally {
            controller.destroy()
            host.shutdown()
            runtime.host.shutdown()
        }
    }

    @Test
    fun staleAgentServiceDestroyDoesNotDetachActiveInstance() {
        val keyguard = shadowOf(app.getSystemService(KeyguardManager::class.java))
        val power = shadowOf(app.getSystemService(PowerManager::class.java))
        keyguard.setKeyguardLocked(false)
        power.setIsInteractive(true)

        val runningState =
            StatusNotice(
                active = true,
                busy = true,
                running = listOf("机密任务"),
                focus = AgentFocus.Progress(live()),
            )
        val oldController =
            Robolectric.buildService(
                AgentService::class.java,
                Intent(app, AgentService::class.java),
            )
        val newController =
            Robolectric.buildService(
                AgentService::class.java,
                Intent(app, AgentService::class.java),
            )
        AgentService.update(app, runningState)
        oldController.create().startCommand(0, 1)
        // 新实例接管后，旧实例延迟到达的 onDestroy 不得摘掉新实例的锁屏监听
        newController.create().startCommand(0, 2)
        val active = newController.get()
        try {
            oldController.destroy()

            assertEquals(
                "运行 ls",
                shadowOf(active)
                    .lastForegroundNotification
                    .extras
                    .getCharSequence(Notification.EXTRA_TEXT)
                    .toString(),
            )
            app.sendBroadcast(Intent(Intent.ACTION_SCREEN_OFF))
            shadowOf(Looper.getMainLooper()).idle()
            val locked = shadowOf(active).lastForegroundNotification
            assertTrue(ScreenLock.locked.value)
            assertEquals(Notification.VISIBILITY_PUBLIC, locked.visibility)
            assertEquals(
                Strings.notifyLockedRunningBody(),
                locked.extras.getCharSequence(Notification.EXTRA_TEXT).toString(),
            )
        } finally {
            newController.destroy()
        }
    }

    @Test
    fun serviceNoticeOnlyKeepsAlive() {
        val n =
            service()
                .notification(
                    StatusNotice(active = true, busy = true, running = listOf("修 bug")),
                )
        assertEquals(Notifier.CHANNEL_SERVICE, n.channelId)
        assertFalse(n.extras.getBoolean(Notification.EXTRA_REQUEST_PROMOTED_ONGOING))
        assertNull("不上超级岛", n.extras.getString(FocusParam.EXTRA))
        assertTrue(n.flags and Notification.FLAG_ONGOING_EVENT != 0)
        assertEquals(
            AppVariant.current.notificationTitle("Zeta 正在工作"),
            n.extras.getCharSequence(Notification.EXTRA_TITLE).toString(),
        )
        assertEquals("修 bug", n.extras.getCharSequence(Notification.EXTRA_TEXT).toString())
        assertEquals(listOf("停止", "截屏"), n.actions.map { it.title.toString() })
        assertTrue(
            "保活通知的停止与截屏按钮须强制解锁认证",
            n.actions.all { it.isAuthenticationRequired },
        )
        val idle =
            service().notification(StatusNotice(active = true, busy = false, running = emptyList()))
        assertEquals(
            AppVariant.current.notificationTitle("Zeta 正在保持对话"),
            idle.extras.getCharSequence(Notification.EXTRA_TITLE).toString(),
        )
        val waitingConfirm =
            service()
                .notification(
                    StatusNotice(
                        active = true,
                        busy = true,
                        running = listOf("等确认"),
                        wakeLock = false,
                    ),
                )
        assertEquals(
            AppVariant.current.notificationTitle("Zeta 正在工作"),
            waitingConfirm.extras.getCharSequence(Notification.EXTRA_TITLE).toString(),
        )
        assertEquals(
            NotificationManager.IMPORTANCE_MIN,
            app.getSystemService(NotificationManager::class.java)
                .getNotificationChannel(Notifier.CHANNEL_SERVICE)
                .importance,
        )
    }

    private fun big(p: JsonObject, side: String) =
        p["param_island"]!!
            .jsonObject["bigIslandArea"]!!
            .jsonObject[side]!!
            .jsonObject["textInfo"]!!
            .jsonObject["title"]!!
            .jsonPrimitive
            .content

    private fun focus(n: Notification): JsonObject = focusParamV2(n)

    /** 不用了的渠道还在就删掉（含旧的常驻通知渠道“status”），不在时不去删（删渠道会顺带清一遍这个应用的通知）。 */
    @Test
    fun retiredChannelsGo() {
        val manager = app.getSystemService(NotificationManager::class.java)
        manager.createNotificationChannel(
            NotificationChannel("island_waiting", "x", NotificationManager.IMPORTANCE_HIGH),
        )
        manager.createNotificationChannel(
            NotificationChannel("status", "x", NotificationManager.IMPORTANCE_LOW),
        )
        Notifier.ensureChannels(app)
        assertNull(manager.getNotificationChannel("island_waiting"))
        assertNull(manager.getNotificationChannel("waiting"))
        assertNull(manager.getNotificationChannel("status"))
        assertEquals(
            listOf("alert", "service", "update"),
            manager.notificationChannels.map { it.id }.sorted(),
        )
    }

    @Test
    fun progressNotificationCarriesNoProgressStyleOrProgressInfo() {
        val n = progress(live())
        assertNull(n.extras.getString(Notification.EXTRA_TEMPLATE))
        assertFalse(n.extras.getBoolean(Notification.EXTRA_REQUEST_PROMOTED_ONGOING))
        val focus = focus(n)
        assertNull(focus["progressInfo"])
        assertEquals(false, focus["enableFloat"]?.jsonPrimitive?.boolean)
    }

    @Test
    fun lockRedactedNoticeRegistryRestoresOnlyActiveNoticesAndNeverResurrectsDismissed() {
        val keyguard = shadowOf(app.getSystemService(KeyguardManager::class.java))
        val nm = app.getSystemService(NotificationManager::class.java)
        val shadowNm = shadowOf(nm)

        keyguard.setKeyguardLocked(true)
        // 锁屏下发 1 条 ID_ALERT 和 2 条不同 tag 的 ID_SCHEDULE
        Notifier.completed(
            app,
            key = "conv-dismissed",
            title = "机密对话A",
            text = "机密总结A",
            bigText = "机密全文A",
        )
        Notifier.post(
            app,
            tag = "schedule:keep",
            id = Notifier.ID_SCHEDULE,
            title = "早报任务",
            text = "今日机密汇总",
            open = Notifier.openAppIntent(app),
            bigText = "今日机密详细汇总",
            lockPrivacy = LockPrivacy.alert(),
        )
        Notifier.post(
            app,
            tag = "schedule:swiped",
            id = Notifier.ID_SCHEDULE,
            title = "被滑掉任务",
            text = "不应复活的机密内容",
            open = Notifier.openAppIntent(app),
            bigText = "不应复活的详情",
            lockPrivacy = LockPrivacy.alert(),
        )

        // 锁屏期间全部脱敏且无 BigText
        assertEquals(3, shadowNm.activeNotifications.size)
        for (sbn in shadowNm.activeNotifications) {
            val n = sbn.notification
            assertEquals(Notification.VISIBILITY_PUBLIC, n.visibility)
            assertEquals(
                AppVariant.current.notificationTitle(Strings.notifyLockedAlertTitle()),
                n.extras.getCharSequence(Notification.EXTRA_TITLE).toString(),
            )
            assertEquals(
                Strings.notifyLockedAlertBody(),
                n.extras.getCharSequence(Notification.EXTRA_TEXT).toString(),
            )
            assertNull(n.extras.getCharSequence(Notification.EXTRA_BIG_TEXT))
        }

        // 模拟用户在锁屏上直接滑掉了 ID_ALERT 和 schedule:swiped（直接经系统 nm.cancel，不经过 Notifier.cancel）
        nm.cancel(null, Notifier.ID_ALERT)
        nm.cancel("schedule:swiped", Notifier.ID_SCHEDULE)
        assertEquals(1, shadowNm.activeNotifications.size)

        // 解锁后仅仍在列的 schedule:keep 静默还原，已滑掉的两条绝不复活
        keyguard.setKeyguardLocked(false)
        app.sendBroadcast(Intent(Intent.ACTION_USER_PRESENT))
        shadowOf(Looper.getMainLooper()).idle()

        val active = shadowNm.activeNotifications
        assertEquals("已滑掉的锁屏通知不得在解锁时复活", 1, active.size)
        assertEquals("schedule:keep", active.single().tag)
        assertEquals(Notifier.ID_SCHEDULE, active.single().id)
        val restored = active.single().notification
        assertEquals(Notification.VISIBILITY_PRIVATE, restored.visibility)
        assertNotNull(restored.publicVersion)
        assertTrue(restored.flags and Notification.FLAG_ONLY_ALERT_ONCE != 0)
        assertEquals(Notifier.SILENT_GROUP, restored.group)
        assertEquals(
            AppVariant.current.notificationTitle("早报任务"),
            restored.extras.getCharSequence(Notification.EXTRA_TITLE).toString(),
        )
        assertEquals(
            "今日机密汇总",
            restored.extras.getCharSequence(Notification.EXTRA_TEXT).toString(),
        )
        assertEquals(
            "今日机密详细汇总",
            restored.extras.getCharSequence(Notification.EXTRA_BIG_TEXT).toString(),
        )
    }

    @Test
    fun unlockedCompletedAlertKeepsPlaintextWithPrivateVisibility() {
        val keyguard = shadowOf(app.getSystemService(KeyguardManager::class.java))
        keyguard.setKeyguardLocked(false)
        Notifier.completed(
            app,
            key = "conv-open",
            title = "亮屏完成标题",
            text = "亮屏完成正文",
            bigText = "亮屏完成详情",
        )
        val manager = shadowOf(app.getSystemService(NotificationManager::class.java))
        val note = manager.activeNotifications.single { it.id == Notifier.ID_ALERT }.notification
        assertEquals(Notification.VISIBILITY_PRIVATE, note.visibility)
        assertNotNull(note.publicVersion)
        assertEquals(
            AppVariant.current.notificationTitle("亮屏完成标题"),
            note.extras.getCharSequence(Notification.EXTRA_TITLE).toString(),
        )
        assertEquals("亮屏完成正文", note.extras.getCharSequence(Notification.EXTRA_TEXT).toString())
        assertEquals(
            "亮屏完成详情",
            note.extras.getCharSequence(Notification.EXTRA_BIG_TEXT).toString(),
        )
    }

    @Test
    fun lockedProgressNeedsUserNeverFloatsAndAccessibilityAndReadAloudSetVisibility() {
        val keyguard = shadowOf(app.getSystemService(KeyguardManager::class.java))
        keyguard.setKeyguardLocked(true)

        val pausedLive =
            LiveStatus(
                key = "s-paused",
                title = "机密暂停会话",
                text = "已暂停，等你继续",
                kind = StepKind.PAUSED,
                startedAt = 2_000L,
            )
        val lockedPaused =
            service()
                .notification(
                    StatusNotice(
                        active = true,
                        busy = true,
                        running = listOf("机密暂停会话"),
                        focus = AgentFocus.Progress(pausedLive),
                    ),
                )
        assertEquals(false, focus(lockedPaused)["enableFloat"]?.jsonPrimitive?.boolean)
        assertEquals(false, focus(lockedPaused)["islandFirstFloat"]?.jsonPrimitive?.boolean)

        // AccessibilityGuard.notice 须携带 LockPrivacy.alert()（VISIBILITY_PRIVATE + publicVersion）
        val noticeMethod =
            AccessibilityGuard::class
                .java
                .getDeclaredMethod(
                    "notice",
                    android.content.Context::class.java,
                    String::class.java,
                    String::class.java,
                )
        noticeMethod.isAccessible = true
        noticeMethod.invoke(AccessibilityGuard, app, "无障碍已关闭", "请重新开启无障碍服务")
        val a11yNote =
            shadowOf(app.getSystemService(NotificationManager::class.java))
                .activeNotifications
                .single { it.id == Notifier.ID_ACCESSIBILITY }
                .notification
        assertEquals(Notification.VISIBILITY_PRIVATE, a11yNote.visibility)
        assertNotNull(a11yNote.publicVersion)
        assertEquals(
            Strings.notifyLockedAlertBody(),
            a11yNote.publicVersion.extras.getCharSequence(Notification.EXTRA_TEXT).toString(),
        )

        // ReadAloudService 前台通知须显式声明 VISIBILITY_PUBLIC
        val readAloudController =
            Robolectric.buildService(
                ReadAloudService::class.java,
                Intent(app, ReadAloudService::class.java),
            )
        readAloudController.create().startCommand(0, 1)
        val readAloudNote = shadowOf(readAloudController.get()).lastForegroundNotification
        assertNotNull(readAloudNote)
        assertEquals(Notification.VISIBILITY_PUBLIC, readAloudNote.visibility)
        readAloudController.destroy()
    }

    @Test
    fun waitingGoesOnIsland() {
        fun param(content: IslandContent) =
            Json.parseToJsonElement(FocusParam.build(content)).jsonObject["param_v2"]!!.jsonObject

        val ask =
            param(
                FocusParam.waiting(
                    "修 bug",
                    "需要你确认：列出文件",
                    "待确认",
                    "列出文件",
                    listOf("允许", "拒绝"),
                    silent = false,
                ),
            )
        assertEquals(true, ask["islandFirstFloat"]?.jsonPrimitive?.boolean)
        assertNull(ask["param_island"]!!.jsonObject["islandTimeout"])
        assertEquals("待确认", big(ask, "imageTextInfoLeft"))
        assertEquals("列出文件", big(ask, "imageTextInfoRight"))

        val quiet =
            param(
                FocusParam.waiting(
                    "修 bug",
                    "需要你确认：列出文件",
                    "待确认",
                    "列出文件",
                    listOf("允许", "拒绝"),
                    silent = true,
                ),
            )
        assertEquals(false, quiet["enableFloat"]?.jsonPrimitive?.boolean)

        val long =
            param(
                FocusParam.waiting(
                    "t",
                    "需要你回答",
                    "待回答",
                    "把登录页的按钮\n改成蓝色的",
                    emptyList(),
                    silent = false,
                ),
            )
        assertEquals("把登录页的按钮 改成蓝…", big(long, "imageTextInfoRight"))
    }

    @Test
    fun stepKinds() {
        val runtime =
            testRuntime(
                app,
                transport = InMemoryHubTransport(),
                keyFactory = { Fixtures.sshKey },
                keyStore = MemorySshKeyStore(),
            )
        runtime.deviceSettings.useHost(Fixtures.workstation)
        runtime.conversations.renewBlank()
        try {
            val conversation = runtime.conversations.current
            val focus = conversation.overlay!!
            fun showChat(title: String, items: List<ChatItem>) {
                conversation.core { it.copy(title = title) }
                conversation.coreItems(items)
            }

            showChat("t", listOf(AnswerItem("a", "你好", streaming = true)))
            assertEquals(Step("正在回答", StepKind.ANSWERING), focus.stepInfo)
            assertEquals("正在回答", focus.step)

            val bash =
                ToolStep(
                    "t1",
                    "Bash",
                    buildJsonObject { put("command", "ls -la") },
                    ToolStatus.Running,
                    null,
                    look = ToolLook(icon = "terminal", title = "ls -la"),
                )
            showChat("t", listOf(WorkItem("w", listOf(bash))))
            assertEquals(Step("ls -la", StepKind.TOOL), focus.stepInfo)

            val tap =
                ToolStep(
                    "t2",
                    "mcp__${PhoneTools.SERVER}__tap",
                    buildJsonObject { put("id", 3) },
                    ToolStatus.Running,
                    null,
                    look = ToolLook(icon = "tap", title = "手机 · tap", phoneTool = "tap"),
                )
            showChat("t", listOf(WorkItem("w", listOf(tap))))
            assertEquals(StepKind.PHONE, focus.stepInfo.kind)

            showChat("t", listOf(WorkItem("w", listOf(bash.copy(status = ToolStatus.Success)))))
            assertEquals(Step("正在思考", StepKind.THINKING), focus.stepInfo)

            conversation.core { it.copy(status = "正在压缩上下文") }
            assertEquals(Step("正在压缩上下文", StepKind.STATUS), focus.stepInfo)

            conversation.core {
                it.copy(
                    prompts = listOf(PermissionRequest("step-r1", "Bash", JsonObject(emptyMap()))),
                )
            }
            assertEquals(Step("需要你确认", StepKind.CONFIRMING), focus.stepInfo)
            conversation.core {
                it.copy(
                    prompts =
                        listOf(
                            PermissionRequest(
                                "step-r2",
                                "AskUserQuestion",
                                JsonObject(emptyMap()),
                                asksInput = true,
                            ),
                        ),
                )
            }
            assertEquals(Step("需要你回答", StepKind.ASKING), focus.stepInfo)
        } finally {
            runtime.host.shutdown()
        }
    }
}
