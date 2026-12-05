package com.dzshzx.zeta.core

import android.Manifest
import android.app.Application
import android.app.Notification
import android.app.NotificationManager
import android.content.ComponentName
import android.content.pm.PackageManager
import android.graphics.Rect
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.phone.OverlayBridge
import com.dzshzx.zeta.shots.Fixtures
import com.dzshzx.zeta.shots.Fixtures.force
import kotlinx.serialization.json.Json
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
import org.junit.runner.RunWith
import org.robolectric.Robolectric
import org.robolectric.RobolectricTestRunner
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config

/**
 * 全应用唯一通知在一轮里的流转：有对话在忙时前台服务通知（id=1）直接承接超级岛（进行中带进度条与 colorProgress、等你确认自动弹岛并带回答按钮）；
 * 全部结束后前台服务停掉，换成唯一一条普通完成通知（id=2，不上岛、不带按钮）；哪一条都不申请 Android 16 实时通知；
 * 顶部胶囊显示着这个对话时退回普通保活通知、不上岛。任意时刻全应用最多 1 条通知。
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [37])
class ConversationNoticeTest {
    private val app = ApplicationProvider.getApplicationContext<Application>()
    private val manager
        get() = app.getSystemService(NotificationManager::class.java)

    private var serviceController:
        org.robolectric.android.controller.ServiceController<AgentService>? =
        null

    @Before
    fun grantNotifications() {
        shadowOf(app).grantPermissions(Manifest.permission.POST_NOTIFICATIONS)
        Notifier.forgetRings(emptySet())
        AgentService.forgetState()
    }

    @After
    fun tearDown() {
        OverlayBridge.capsuleBounds = null
        serviceController?.destroy()
        serviceController = null
        AgentService.forgetState()
    }

    /** Robolectric 不自动拉起 startForegroundService：按队列顺序驱动真实前台服务的启停。 */
    private fun driveService() {
        while (true) {
            val stopped = shadowOf(app).nextStoppedService
            if (stopped != null) {
                serviceController?.get()?.stopForeground(android.app.Service.STOP_FOREGROUND_REMOVE)
                serviceController?.destroy()
                serviceController = null
                continue
            }
            val started = shadowOf(app).nextStartedService ?: break
            if (serviceController == null) {
                serviceController =
                    Robolectric.buildService(AgentService::class.java, started)
                        .create()
                        .startCommand(0, 1)
            }
        }
    }

    private fun statusNotification(): Notification? {
        driveService()
        val service = serviceController?.get() ?: return null
        val shadow = shadowOf(service)
        return if (shadow.isForegroundStopped) null else shadow.lastForegroundNotification
    }

    private fun completedNotification(): Notification? {
        driveService()
        return shadowOf(manager).getNotification(Notifier.ID_ALERT)
    }

    private fun allNotifications(): List<Notification> {
        driveService()
        return shadowOf(manager).allNotifications
    }

    private fun text(n: Notification?) =
        n?.extras?.getCharSequence(Notification.EXTRA_TEXT)?.toString()

    /** 通知里超级岛焦点参数的 param_v2。 */
    private fun focus(n: Notification) =
        Json.parseToJsonElement(n.extras.getString(FocusParam.EXTRA)!!)
            .jsonObject["param_v2"]!!
            .jsonObject

    private fun bash(id: String) =
        PermissionRequest(
            requestId = id,
            toolName = "Bash",
            input =
                buildJsonObject {
                    put("command", "ls")
                    put("description", "列出文件")
                },
            notice = "Claude 想用 Bash",
            look = ToolLook(icon = "terminal", title = "列出文件"),
        )

    private fun todos(vararg statuses: TodoStatus) =
        TodoList(statuses.mapIndexed { i, s -> TodoEntry("$i", "第 $i 项", "正在做第 $i 项", s) })

    /** 一轮里每次发出的通知都记下来。 */
    private val posted = mutableListOf<Notification>()

    private fun record(n: Notification?) {
        n?.let(posted::add)
    }

    /** 按钮的 PendingIntent 发到 [AlertReplyReceiver]，收到后照按钮回答那个请求。 */
    @Test
    fun buttonBroadcastAnswersTheRequest() {
        val hub = Fixtures.readyHub(app)
        val core = FakeCore().install(hub)
        hub.foreground = false
        val chat = hub.current
        chat.core { it.copy(prompts = listOf(bash("rcv-r1"))) }
        val allow = statusNotification()!!.actions.first()
        assertEquals("允许", allow.title.toString())
        val intent = shadowOf(allow.actionIntent).savedIntent
        assertEquals(ComponentName(app, AlertReplyReceiver::class.java), intent.component)
        AlertReplyReceiver().onReceive(app, intent)
        val answered = core.next("conv.answer")
        assertEquals("rcv-r1", answered.str("request_id"))
        assertEquals("allow", answered.params.obj("reply")?.str("kind"))
    }

    /** 等你那一次要提醒：首次在「对话进展」渠道、超级岛自己弹出；同一个请求再发时退到低重要度渠道、不弹岛。 */
    @Test
    fun waitingAlertsAndFloatsTheIsland() {
        val hub = Fixtures.readyHub(app)
        hub.foreground = false
        val chat = hub.current
        chat.core { it.copy(busy = true, prompts = listOf(bash("float-r1"))) }
        val first = statusNotification()!!
        assertEquals(Notifier.CHANNEL_ALERT, first.channelId)
        assertEquals(0, first.flags and Notification.FLAG_ONLY_ALERT_ONCE)
        assertTrue(focus(first)["enableFloat"]!!.jsonPrimitive.boolean)
        assertTrue(focus(first)["islandFirstFloat"]!!.jsonPrimitive.boolean)
        assertNotNull(manager.getNotificationChannel(Notifier.CHANNEL_ALERT))

        hub.foreground = true
        hub.foreground = false
        val again = statusNotification()!!
        assertEquals(Notifier.CHANNEL_ALERT, again.channelId)
        assertEquals(Notifier.SILENT_GROUP, again.group)
        assertTrue(again.flags and Notification.FLAG_ONLY_ALERT_ONCE != 0)
        assertFalse(focus(again)["enableFloat"]!!.jsonPrimitive.boolean)
    }

    /**
     * 一轮从进行中（有任务清单时带进度条与 colorProgress）、等你确认（带按钮）、又进行中，到全部结束换成普通「已完成」通知； 全程任意时刻最多 1 条通知，且不申请实时通知。
     */
    @Test
    fun oneTurnOnOneNotificationWithoutPromotion() {
        val hub = Fixtures.readyHub(app)
        hub.foreground = false
        val chat = hub.current
        chat.core {
            it.copy(
                busy = true,
                todos = todos(TodoStatus.Completed, TodoStatus.InProgress, TodoStatus.Pending),
            )
        }
        hub.alerts.sync()
        val progress = statusNotification()!!
        record(progress)
        assertEquals(1, allNotifications().size)
        assertEquals(
            Notification.ProgressStyle::class.java.name,
            progress.extras.getString(Notification.EXTRA_TEMPLATE),
        )
        assertEquals(1, progress.extras.getInt(Notification.EXTRA_PROGRESS))
        assertEquals(3, progress.extras.getInt(Notification.EXTRA_PROGRESS_MAX))
        assertNull(focus(progress)["progressInfo"])
        assertTrue(
            focus(progress)["iconTextInfo"]!!
                .jsonObject["content"]!!
                .jsonPrimitive
                .content
                .endsWith("· 1/3"),
        )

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
        hub.alerts.turnFinished(chat, stopped = false)
        hub.alerts.sync()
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
        val requested =
            app.packageManager
                .getPackageInfo(app.packageName, PackageManager.GET_PERMISSIONS)
                .requestedPermissions
                .orEmpty()
        assertFalse(Manifest.permission.POST_PROMOTED_NOTIFICATIONS in requested)
    }

    /** 顶部胶囊显示着这个对话时，前台服务通知退回普通保活（不上岛）；胶囊一退场就恢复超级岛。 */
    @Test
    fun capsuleShowingThisConversationDropsItsNotice() {
        val hub = Fixtures.readyHub(app)
        hub.foreground = false
        val chat = hub.current
        chat.core { it.copy(busy = true) }
        hub.alerts.sync()
        assertTrue("没用手机、没有胶囊：上岛", statusNotification()!!.extras.containsKey(FocusParam.EXTRA))

        chat.phone.force("engagedThisTurn", true)
        OverlayBridge.capsuleBounds = Rect(0, 0, 400, 120)
        assertEquals(chat.overlay, hub.alerts.overlayFocus)
        hub.alerts.sync()
        assertNull(
            "胶囊显示着这个对话：退回普通保活，不上岛",
            statusNotification()!!.extras.getString(FocusParam.EXTRA),
        )

        OverlayBridge.capsuleBounds = null
        hub.alerts.sync()
        val restored = statusNotification()!!
        assertTrue("胶囊退场：恢复上岛", restored.extras.containsKey(FocusParam.EXTRA))
        assertEquals("胶囊退场：恢复步骤", chat.overlay.stepInfo.text, text(restored))
    }
}
