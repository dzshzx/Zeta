package com.dzshzx.zeta.core

import android.Manifest
import android.app.Application
import android.app.Notification
import android.content.ComponentName
import android.content.pm.PackageManager
import android.graphics.PixelFormat
import android.graphics.Rect
import android.media.ImageReader
import android.os.HandlerThread
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.RobolectricTests
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.core.ssh.MemorySshKeyStore
import com.dzshzx.zeta.ui.Fixtures
import com.dzshzx.zeta.ui.newFakeScreen
import kotlinx.serialization.json.boolean
import kotlinx.serialization.json.jsonPrimitive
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
import org.robolectric.RobolectricTestRunner
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config

@RunWith(RobolectricTestRunner::class)
@Category(RobolectricTests::class)
@Config(sdk = [37])
class ConversationNoticeTest {
    private val app = ApplicationProvider.getApplicationContext<Application>()
    private val driver = NoticeTestDriver(app)
    private var activeRuntime: ZetaRuntime? = null
    private val manager
        get() = driver.manager

    @Before fun setUp() = driver.setUp()

    @After
    fun tearDown() {
        activeRuntime?.host?.shutdown()
        activeRuntime = null
        ZetaRuntime.setForTest(null)
        driver.tearDown()
    }

    private fun runtime(
        transport: InMemoryHubTransport? = null,
    ): Pair<ZetaRuntime, InMemoryHubTransport> {
        val resolved = transport ?: InMemoryHubTransport().installDefaultConvHandlers()
        val rt =
            testRuntime(
                app,
                transport = resolved,
                attachHubBridge = transport != null,
                keyFactory = { Fixtures.sshKey },
                keyStore = MemorySshKeyStore(),
                registerProcess = true,
            )
        rt.deviceSettings.useHost(Fixtures.workstation)
        rt.conversations.renewBlank()
        activeRuntime = rt
        return rt to resolved
    }

    private fun statusNotification(): Notification? = driver.statusNotification()

    private fun completedNotification(): Notification? = driver.completedNotification()

    private fun allNotifications(): List<Notification> = driver.allNotifications()

    private fun text(n: Notification?) = notificationText(n)

    private fun focus(n: Notification) = focusParamV2(n)

    private fun bash(id: String) = bashPermissionRequest(id)

    private fun todos(vararg statuses: TodoStatus) =
        TodoList(statuses.mapIndexed { i, s -> TodoEntry("$i", "第 $i 项", "正在做第 $i 项", s) })

    private val posted = mutableListOf<Notification>()

    private fun record(n: Notification?) {
        n?.let(posted::add)
    }

    @Test
    fun buttonBroadcastAnswersTheRequest() {
        val (rt, transport) = runtime(InMemoryHubTransport().installDefaultConvHandlers())
        rt.conversations.foreground = false
        val chat = rt.conversations.current
        chat.core { it.copy(prompts = listOf(bash("rcv-r1"))) }
        rt.host.flushSync()
        shadowOf(android.os.Looper.getMainLooper()).idle()
        val allow = statusNotification()!!.actions.first()
        assertEquals("允许", allow.title.toString())
        val intent = shadowOf(allow.actionIntent).savedIntent
        assertEquals(ComponentName(app, AlertReplyReceiver::class.java), intent.component)
        AlertReplyReceiver().onReceive(app, intent)
        val answered = transport.awaitCall("answer")
        assertEquals("rcv-r1", answered.params.str("request_id"))
        assertEquals("allow", answered.params.obj("reply")?.str("kind"))
    }

    @Test
    fun outOfRangeButtonBroadcastIsIgnoredBeforeAnswering() {
        val (rt, transport) = runtime(InMemoryHubTransport().installDefaultConvHandlers())
        rt.conversations.foreground = false
        val chat = rt.conversations.current
        chat.core { it.copy(prompts = listOf(bash("rcv-bad-idx"))) }
        rt.host.flushSync()
        shadowOf(android.os.Looper.getMainLooper()).idle()
        val template = shadowOf(statusNotification()!!.actions.first().actionIntent).savedIntent

        for (badIndex in listOf(-1, AlertNotice.MAX_BUTTONS, 99)) {
            val bad = android.content.Intent(template).putExtra("index", badIndex)
            AlertReplyReceiver().onReceive(app, bad)
        }
        rt.host.flushSync()
        shadowOf(android.os.Looper.getMainLooper()).idle()
        assertTrue(transport.calls("answer").isEmpty())
    }

    @Test
    fun waitingAlertsAndFloatsTheIsland() {
        val (rt, _) = runtime()
        rt.conversations.foreground = false
        val chat = rt.conversations.current
        chat.core { it.copy(busy = true, prompts = listOf(bash("float-r1"))) }
        val first = statusNotification()!!
        assertEquals(Notifier.CHANNEL_ALERT, first.channelId)
        assertEquals(0, first.flags and Notification.FLAG_ONLY_ALERT_ONCE)
        assertTrue(focus(first)["enableFloat"]!!.jsonPrimitive.boolean)
        assertTrue(focus(first)["islandFirstFloat"]!!.jsonPrimitive.boolean)
        assertNotNull(manager.getNotificationChannel(Notifier.CHANNEL_ALERT))

        rt.conversations.foreground = true
        rt.conversations.foreground = false
        val again = statusNotification()!!
        assertEquals(Notifier.CHANNEL_ALERT, again.channelId)
        assertEquals(Notifier.SILENT_GROUP, again.group)
        assertTrue(again.flags and Notification.FLAG_ONLY_ALERT_ONCE != 0)
        assertFalse(focus(again)["enableFloat"]!!.jsonPrimitive.boolean)
    }

    @Test
    fun oneTurnOnOneNotificationWithoutPromotion() {
        val (rt, _) = runtime()
        rt.conversations.foreground = false
        val chat = rt.conversations.current
        chat.core {
            it.copy(
                busy = true,
                todos = todos(TodoStatus.Completed, TodoStatus.InProgress, TodoStatus.Pending),
            )
        }
        rt.platform.alerts.sync()
        val progress = statusNotification()!!
        record(progress)
        assertEquals(1, allNotifications().size)
        assertNull("不设 ProgressStyle 模板", progress.extras.getString(Notification.EXTRA_TEMPLATE))
        assertNull(focus(progress)["progressInfo"])

        chat.core { it.copy(prompts = listOf(bash("turn-r1"))) }
        val waiting = statusNotification()!!
        record(waiting)
        assertEquals(1, allNotifications().size)
        assertEquals(2, waiting.actions.size)

        chat.core { it.copy(prompts = emptyList()) }
        val resumed = statusNotification()!!
        record(resumed)
        assertEquals(1, allNotifications().size)

        chat.core { it.copy(busy = false) }
        rt.platform.alerts.turnFinished(chat, stopped = false)
        rt.platform.alerts.sync()
        val done = completedNotification()!!
        record(done)
        assertEquals("已完成", text(done))
        assertEquals("全应用只有这一条", 1, allNotifications().size)
        assertNull("已完成不上超级岛", done.extras.getString(FocusParam.EXTRA))
        assertEquals("已完成不带按钮", 0, done.actions?.size ?: 0)
        assertFalse(done.extras.getBoolean(Notification.EXTRA_SHOW_CHRONOMETER))
        assertNull(done.extras.getString(Notification.EXTRA_TEMPLATE))

        assertEquals(4, posted.size)
        posted.forEach {
            assertFalse(it.extras.getBoolean(Notification.EXTRA_REQUEST_PROMOTED_ONGOING))
            assertEquals(0, it.flags and Notification.FLAG_PROMOTED_ONGOING)
        }
        // 清单已为非小米 Android 16+ 声明 POST_PROMOTED_NOTIFICATIONS；但 HyperOS 与未授权环境由运行时双轨策略严格隔离，永不申请
        // promoted ongoing
        val requested =
            app.packageManager
                .getPackageInfo(app.packageName, PackageManager.GET_PERMISSIONS)
                .requestedPermissions
                .orEmpty()
        assertTrue(Manifest.permission.POST_PROMOTED_NOTIFICATIONS in requested)
        assertEquals(
            NotificationTrack.HYPEROS_SUPER_ISLAND,
            NotificationTrackPolicy.resolve(
                NotificationEnv(isHyperOsOrMiui = true, sdkInt = 37, canPostPromoted = true),
            ),
        )
    }

    @Test
    fun capsuleShowingThisConversationDropsItsNotice() {
        val (rt, _) = runtime()
        rt.conversations.foreground = false
        val chat = rt.conversations.current
        chat.core { it.copy(busy = true) }
        rt.platform.alerts.sync()
        assertTrue("没用手机、没有胶囊：上岛", statusNotification()!!.extras.containsKey(FocusParam.EXTRA))

        val worker = HandlerThread("notice-fake-vd").apply { start() }
        val reader = ImageReader.newInstance(320, 640, PixelFormat.RGBA_8888, 2)
        try {
            chat.phone.slot.agentDisplay = newFakeScreen(reader, worker)
            chat.phone.slot.agentDisplayAsleep = false
            chat.phone.engage()
            shadowOf(android.os.Looper.getMainLooper()).idle()
            rt.platform.updateCapsuleBounds(Rect(0, 0, 400, 120))
            assertEquals(chat.overlay, rt.platform.alerts.overlayFocus)
            assertNull(
                "胶囊显示着这个对话：退回普通保活，不上岛",
                statusNotification()!!.extras.getString(FocusParam.EXTRA),
            )

            rt.platform.updateCapsuleBounds(null)
            val restored = statusNotification()!!
            assertTrue("胶囊退场：恢复上岛", restored.extras.containsKey(FocusParam.EXTRA))
            assertEquals("胶囊退场：恢复步骤", chat.overlay!!.stepInfo.text, text(restored))
        } finally {
            chat.phone.slot.agentDisplay = null
            reader.close()
            worker.quitSafely()
        }
    }
}
