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
import org.robolectric.RobolectricTestRunner
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config

/**
 * 对话那条通知（id=2，tag 是会话号）在一轮里的样子，原先由设备脚本 alerts.sh、live-updates.sh、capsule-live.sh 在模拟器上看 dumpsys 核对：
 * 按钮经 [AlertReplyReceiver] 回答请求；等你时这一条要提醒、超级岛自己弹出（HyperOS 只在通知提醒时展开岛，见 883e49a9）；
 * 有任务清单时带进度，一轮结束原地换成「已完成」、不带按钮；哪一条都不申请 Android 16 的实时通知（带了 HyperOS 通知栏卡片会空白，见
 * e19cab35）；顶部胶囊显示着这个对话时这一条撤掉、不上岛。超级岛的实际样子要在手机上看。
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [37])
class ConversationNoticeTest {
    private val app = ApplicationProvider.getApplicationContext<Application>()
    private val manager
        get() = app.getSystemService(NotificationManager::class.java)

    @Before
    fun grantNotifications() {
        shadowOf(app).grantPermissions(Manifest.permission.POST_NOTIFICATIONS)
        Notifier.forgetRings(emptySet())
    }

    @After
    fun hideCapsule() {
        OverlayBridge.capsuleBounds = null
    }

    private fun notification(key: String): Notification? =
        shadowOf(manager).getNotification(key, Notifier.ID_ALERT)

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

    /** 一轮里每次发出的通知都记下来（同一条原地更新，shadow 只留最后一次）。 */
    private val posted = mutableListOf<Notification>()

    private fun record(key: String) {
        notification(key)?.let(posted::add)
    }

    /** 按钮的 PendingIntent 发到 [AlertReplyReceiver]，收到后照按钮回答那个请求。 */
    @Test
    fun buttonBroadcastAnswersTheRequest() {
        val hub = Fixtures.readyHub(app)
        val core = FakeCore().install(hub)
        hub.foreground = false
        val chat = hub.current
        chat.core { it.copy(prompts = listOf(bash("rcv-r1"))) }
        val allow = notification(chat.openKey)!!.actions.first()
        assertEquals("允许", allow.title.toString())
        val intent = shadowOf(allow.actionIntent).savedIntent
        assertEquals(ComponentName(app, AlertReplyReceiver::class.java), intent.component)
        AlertReplyReceiver().onReceive(app, intent)
        val answered = core.next("conv.answer")
        assertEquals("rcv-r1", answered.str("request_id"))
        assertEquals("allow", answered.params.obj("reply")?.str("kind"))
    }

    /** 等你那一次要提醒：在「对话进展」渠道、不进不提醒的组、超级岛自己弹出；同一个请求再发时不再提醒、岛不弹。 */
    @Test
    fun waitingAlertsAndFloatsTheIsland() {
        val hub = Fixtures.readyHub(app)
        hub.foreground = false
        val chat = hub.current
        chat.core { it.copy(busy = true, prompts = listOf(bash("float-r1"))) }
        val first = notification(chat.openKey)!!
        assertEquals(Notifier.CHANNEL_ALERT, first.channelId)
        assertNull("第一次提醒：不进不提醒的组", first.group)
        assertTrue(focus(first)["enableFloat"]!!.jsonPrimitive.boolean)
        assertTrue(focus(first)["islandFirstFloat"]!!.jsonPrimitive.boolean)
        assertNotNull(manager.getNotificationChannel(Notifier.CHANNEL_ALERT))

        hub.foreground = true
        hub.foreground = false
        val again = notification(chat.openKey)!!
        assertEquals("silent", again.group)
        assertFalse(focus(again)["enableFloat"]!!.jsonPrimitive.boolean)
    }

    /**
     * 一轮从进行中（有任务清单时带进度条）、等你确认（带按钮）、又进行中，到「已完成」，都在同一条上；「已完成」不带按钮、不走秒、没有进度条。 每一次都不申请实时通知，清单里也不要这个权限。
     */
    @Test
    fun oneTurnOnOneNotificationWithoutPromotion() {
        val hub = Fixtures.readyHub(app)
        hub.foreground = false
        val chat = hub.current
        val key = chat.openKey
        chat.core {
            it.copy(
                busy = true,
                todos = todos(TodoStatus.Completed, TodoStatus.InProgress, TodoStatus.Pending),
            )
        }
        hub.alerts.sync()
        record(key)
        val progress = notification(key)!!
        assertEquals(
            Notification.ProgressStyle::class.java.name,
            progress.extras.getString(Notification.EXTRA_TEMPLATE),
        )
        assertEquals(1, progress.extras.getInt(Notification.EXTRA_PROGRESS))
        assertEquals(3, progress.extras.getInt(Notification.EXTRA_PROGRESS_MAX))

        chat.core { it.copy(prompts = listOf(bash("turn-r1"))) }
        record(key)
        assertEquals(2, notification(key)!!.actions.size)

        chat.core { it.copy(prompts = emptyList()) }
        record(key)
        chat.core { it.copy(busy = false) }
        hub.alerts.turnFinished(chat, stopped = false)
        hub.alerts.sync()
        record(key)
        val done = notification(key)!!
        assertEquals("已完成", text(done))
        assertEquals("一个对话只有这一条", 1, shadowOf(manager).allNotifications.size)
        assertEquals("已完成不带按钮", 0, done.actions?.size ?: 0)
        assertEquals(0, done.extras.getBundle(FocusParam.ACTIONS)?.size() ?: 0)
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

    /** 顶部胶囊显示着这个对话时，它那条「进行中」撤掉、不上岛（顶部不同时出现两个说同一件事的胶囊）；胶囊一退场就发回来。 */
    @Test
    fun capsuleShowingThisConversationDropsItsNotice() {
        val hub = Fixtures.readyHub(app)
        hub.foreground = false
        val chat = hub.current
        val key = chat.openKey
        chat.core { it.copy(busy = true) }
        hub.alerts.sync()
        assertTrue("没用手机、没有胶囊：上岛", notification(key)!!.extras.containsKey(FocusParam.EXTRA))

        chat.phone.force("engagedThisTurn", true)
        OverlayBridge.capsuleBounds = Rect(0, 0, 400, 120)
        assertEquals(chat.overlay, hub.alerts.overlayFocus)
        hub.alerts.sync()
        assertNull("胶囊显示着这个对话：撤掉", notification(key))

        OverlayBridge.capsuleBounds = null
        hub.alerts.sync()
        assertEquals("胶囊退场：发回来", chat.overlay.stepInfo.text, text(notification(key)))
    }
}
