package com.dzshzx.zeta.core

import android.Manifest
import android.app.Application
import android.app.Notification
import android.app.NotificationManager
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.core.schedule.RunReport
import com.dzshzx.zeta.core.schedule.UnattendedRun
import com.dzshzx.zeta.shots.Fixtures
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertSame
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.Robolectric
import org.robolectric.RobolectricTestRunner
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config

/**
 * [TurnAlerts]：全应用任何时候最多 1 条通知——有对话在忙时前台服务通知直接承接超级岛（优先等你确认，其次进行中，看着或无焦点时退回普通保活）；
 * 全部对话结束后才发唯一一条普通完成通知（不上岛）；用户叫停的不提醒；新对话拿到正式会话号后已读清理仍能对上。
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [37])
class TurnAlertsTest {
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
        serviceController?.destroy()
        serviceController = null
        AgentService.forgetState()
    }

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

    private fun alerts(): List<String> =
        allNotifications().map {
            it.extras.getCharSequence(Notification.EXTRA_TEXT)?.toString().orEmpty()
        }

    private fun clear() = manager.cancelAll()

    private fun text(n: Notification?): String? =
        n?.extras?.getCharSequence(Notification.EXTRA_TEXT)?.toString()

    private fun conversation(hub: ConversationHub, title: String) =
        Conversation(hub, "/workspace/claude", sessionId = null, title = title, historyFile = null)

    /** Claude Code 要批准一次 Bash（核心推来的样子）。 */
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

    /** Claude Code 问一道单选题。 */
    private fun running(i: Int) =
        BackgroundTask("t$i", "local_agent", TaskKind.Agent, "", null, null, null, startedAt = 0)

    private fun question(id: String) =
        PermissionRequest(
            requestId = id,
            toolName = "AskUserQuestion",
            input = JsonObject(emptyMap()),
            questions =
                listOf(
                    Question(
                        "先改哪个？",
                        "顺序",
                        listOf(QuestionOption("界面", ""), QuestionOption("文档", "")),
                        multiSelect = false,
                    ),
                ),
            notice = "Zeta 有问题要问你",
            asksInput = true,
        )

    /** 核心推来：多了一个等用户回应的请求。 */
    private fun Conversation.ask(prompt: UserPrompt) = core {
        it.copy(prompts = it.prompts + prompt)
    }

    /** 核心推来：请求 [id] 没了（Claude Code 撤回了）。 */
    private fun Conversation.withdraw(id: String) = core { s ->
        s.copy(prompts = s.prompts.filterNot { it.requestId == id })
    }

    @Test
    fun completionAlertOnlyWhenNotWatching() {
        val hub = Fixtures.readyHub(app)
        hub.foreground = true
        hub.alerts.turnFinished(hub.current, stopped = false)
        assertEquals(emptyList<String>(), alerts())
        // Zeta 切到后台了
        hub.foreground = false
        hub.alerts.turnFinished(hub.current, stopped = true)
        assertEquals("用户叫停的不提醒", emptyList<String>(), alerts())
        hub.alerts.turnFinished(hub.current, stopped = false)
        assertEquals(listOf("已完成"), alerts())
        assertNull("已完成不上超级岛", completedNotification()!!.extras.getString(FocusParam.EXTRA))
        clear()
        // 前台显示的是别的对话
        hub.foreground = true
        val other =
            Conversation(
                hub,
                "/workspace/claude",
                sessionId = null,
                title = "别的",
                historyFile = null,
            )
        hub.alerts.turnFinished(other, stopped = false)
        assertEquals(listOf("已完成"), alerts())
    }

    /** 后台任务还在跑时不另发完成通知（由前台服务唯一通知承接）；后台都做完、最后一轮答完时才发普通「已完成」通知。 */
    @Test
    fun backgroundTasksStillRunningDoesNotPostSecondNotice() {
        val hub = Fixtures.readyHub(app)
        hub.foreground = false
        val chat = hub.current
        chat.core { it.copy(tasks = List(3) { i -> running(i) }) }
        hub.alerts.turnFinished(chat, stopped = false)
        assertNull("后台任务仍在跑，不另发完成通知", completedNotification())
        assertEquals("全应用最多 1 条通知", 1, allNotifications().size)

        chat.core { it.copy(tasks = emptyList()) }
        hub.alerts.turnFinished(chat, stopped = false)
        assertEquals("已完成", text(completedNotification()))
        assertNotEquals("都做完了才响铃", "silent", completedNotification()!!.group)
        assertEquals("全应用最多 1 条通知", 1, allNotifications().size)
    }

    @Test
    fun attentionAlertOnlyWhenNotWatching() {
        val hub = Fixtures.readyHub(app)
        hub.foreground = true
        hub.current.ask(bash("r1"))
        assertNull("正在看着该对话，不上岛", statusNotification()!!.extras.getString(FocusParam.EXTRA))
        hub.current.withdraw("r1")
        assertEquals(emptyList<String>(), alerts())
        hub.foreground = false
        hub.current.ask(bash("r2"))
        assertEquals(listOf("需要你确认：列出文件"), alerts())
    }

    /** 请求在用户看着时来、用户随后离开：照样提醒，第一次响铃；回来看过再离开只在低重要度渠道静默更新、不响铃。 */
    @Test
    fun leavingAWaitingConversationAlerts() {
        val hub = Fixtures.readyHub(app)
        hub.foreground = true
        hub.current.ask(bash("r1"))
        assertNull(statusNotification()!!.extras.getString(FocusParam.EXTRA))
        hub.foreground = false
        val first = statusNotification()!!
        assertEquals("需要你确认：列出文件", text(first))
        assertEquals("第一次响铃", Notifier.CHANNEL_ALERT, first.channelId)
        hub.foreground = true
        assertNull(statusNotification()!!.extras.getString(FocusParam.EXTRA))
        hub.foreground = false
        val again = statusNotification()!!
        assertEquals("再次离开静默更新", Notifier.SILENT_GROUP, again.group)
        assertEquals(listOf("允许", "拒绝"), again.actions.map { it.title.toString() })
    }

    /** 多对话同时活跃时全应用仍最多 1 条通知：等确认优先于进行中；其中一个先结束而另一个仍在忙时，不另发完成通知。 */
    @Test
    fun singleSlotAcrossMultipleConversations() {
        val hub = Fixtures.readyHub(app)
        hub.foreground = false
        val other = conversation(hub, "别的")
        hub.park(other)
        hub.current.core { it.copy(busy = true) }
        other.core { it.copy(busy = true) }
        hub.alerts.sync()
        assertEquals("全应用最多 1 条", 1, allNotifications().size)
        assertTrue(text(statusNotification())!!.contains("2 个对话进行中"))

        other.ask(bash("multi-r1"))
        assertEquals("等确认优先于进行中", "需要你确认：列出文件", text(statusNotification()))
        assertEquals("全应用最多 1 条", 1, allNotifications().size)

        // current 先跑完但 other 还在等确认：不另发完成通知，保持唯一 1 条
        hub.current.core { it.copy(busy = false) }
        hub.alerts.turnFinished(hub.current, stopped = false)
        assertNull("还有对话在忙，不另发完成通知", completedNotification())
        assertEquals("全应用最多 1 条", 1, allNotifications().size)
    }

    /** 已有完成通知后新对话启动，自动清掉旧完成通知，绝不并存 2 条。 */
    @Test
    fun newActiveTurnClearsPreviousCompletedNotice() {
        val hub = Fixtures.readyHub(app)
        hub.foreground = false
        hub.alerts.turnFinished(hub.current, stopped = false)
        assertEquals("已完成", text(completedNotification()))
        assertEquals(1, allNotifications().size)

        hub.current.core { it.copy(busy = true) }
        hub.alerts.sync()
        assertNull("新对话启动后清掉旧完成通知", completedNotification())
        assertEquals("全应用最多 1 条", 1, allNotifications().size)
    }

    /** 等的请求没了（Claude Code 撤回、用户在别处回答），前沿焦点随即撤销。 */
    @Test
    fun alertGoesAwayWithTheRequest() {
        val hub = Fixtures.readyHub(app)
        hub.foreground = false
        hub.current.ask(bash("r1"))
        assertEquals("需要你确认：列出文件", text(statusNotification()))
        hub.current.withdraw("r1")
        assertEquals(emptyList<String>(), alerts())
        hub.current.ask(bash("r2"))
        assertEquals("需要你确认：列出文件", text(statusNotification()))
        hub.current.withdraw("r2")
        assertEquals(emptyList<String>(), alerts())
    }

    /** 回到前台看着刚完成的对话时，完成通知撤掉；新对话拿到正式会话号后仍能对上并撤掉。 */
    @Test
    fun watchingClearsCompletedNoticeEvenAfterRekey() {
        val hub = Fixtures.readyHub(app)
        hub.foreground = false
        val chat = hub.current
        val oldKey = chat.openKey
        hub.alerts.turnFinished(chat, stopped = false)
        assertEquals("已完成", text(completedNotification()))

        // 模拟新对话拿到正式会话号
        chat.core { it.copy(session = "s-rekeyed") }
        assertNotEquals(oldKey, chat.openKey)
        hub.foreground = true
        assertNull("拿到新会话号后回到前台仍能清掉完成通知", completedNotification())
    }

    /** 同一等待请求在后台期间，其他对话状态变化或本对话拿到正式会话号触发重刷时，不重复响铃、不重弹岛，且点击打开的新会话号对得上。 */
    @Test
    fun waitingDoesNotReRingOnUnrelatedStatusUpdate() {
        val hub = Fixtures.readyHub(app)
        hub.foreground = false
        val chat = hub.current
        chat.ask(bash("no-rering-r1"))
        val first = statusNotification()!!
        assertEquals("首次响铃", Notifier.CHANNEL_ALERT, first.channelId)
        assertEquals(0, first.flags and Notification.FLAG_ONLY_ALERT_ONCE)

        // 另一对话启动又停止，且当前对话拿到正式会话号，均触发 StatusNotice 重刷
        val other = conversation(hub, "别的")
        hub.park(other)
        other.core { it.copy(busy = true) }
        chat.core { it.copy(session = "s-waiting-rekey") }
        val refreshed = statusNotification()!!
        assertEquals("重刷降为静默组，不再重响", Notifier.SILENT_GROUP, refreshed.group)
        assertTrue(refreshed.flags and Notification.FLAG_ONLY_ALERT_ONCE != 0)
        assertEquals(
            "s-waiting-rekey",
            shadowOf(refreshed.contentIntent)
                .savedIntent
                .getStringExtra("com.dzshzx.zeta.extra.CONVERSATION"),
        )
    }

    /** 前台服务刚 startForegroundService 还没进 onStartCommand 对话就结束时，补跑的 onStartCommand 不误删刚发出的完成通知。 */
    @Test
    fun finishBeforeServiceStartCommandKeepsCompletedNotice() {
        val hub = Fixtures.readyHub(app)
        hub.foreground = false
        val chat = hub.current
        // 触发 startForegroundService，但故意先不驱动 onStartCommand（模拟 starting == true）
        chat.core { it.copy(busy = true) }
        assertTrue(shadowOf(app).peekNextStartedService() != null)
        // 对话立刻结束并发出完成通知
        chat.core { it.copy(busy = false) }
        hub.alerts.turnFinished(chat, stopped = false)
        assertEquals("已完成", text(shadowOf(manager).getNotification(Notifier.ID_ALERT)))

        // 随后系统回调 onStartCommand：进前台后立即停掉，但不得清掉刚发出的完成通知
        val intent = shadowOf(app).nextStartedService
        val controller =
            Robolectric.buildService(AgentService::class.java, intent).create().startCommand(0, 1)
        controller.destroy()
        assertEquals("已完成", text(shadowOf(manager).getNotification(Notifier.ID_ALERT)))
    }

    /**
     * 提醒上的按钮：一般工具“允许”“拒绝”，只有允许要先解锁；按下就回答那个请求，通知随之撤销；过时的按钮不回答新的请求。 展开后是标题和这次调用的详情（中枢的 tool.detail
     * 给的）。
     */
    @Test
    fun replyFromTheAlert() {
        val hub = Fixtures.readyHub(app)
        val core = FakeCore().install(hub)
        core.detail = { name, input -> input?.str("command")?.takeIf { name == "Bash" } }
        hub.foreground = false
        val conversation = hub.current
        conversation.ask(bash("r1"))
        val notice = statusNotification()!!
        assertEquals(
            "列出文件\nls",
            notice.extras.getCharSequence(Notification.EXTRA_BIG_TEXT).toString(),
        )
        val actions = notice.actions.toList()
        assertEquals(listOf("允许", "拒绝"), actions.map { it.title.toString() })
        assertEquals(listOf(true, false), actions.map { it.isAuthenticationRequired })
        conversation.withdraw("r1")
        conversation.ask(bash("r2"))
        hub.alerts.reply(conversation.openKey, "r1", 0)
        assertEquals("过时的按钮不动新的请求", "r2", conversation.pending?.requestId)
        hub.alerts.reply(conversation.openKey, "r2", 1)
        val answered = core.next("conv.answer")
        assertEquals("r2", answered.str("request_id"))
        assertEquals("deny", answered.params.obj("reply")?.str("kind"))
        awaitCore { conversation.pending == null }
        assertEquals(emptyList<String>(), alerts())
    }

    /** 只有一道单选题时，选项就是按钮；按下就按这个选项回答。 */
    @Test
    fun singleChoiceQuestionHasOptionButtons() {
        val hub = Fixtures.readyHub(app)
        val core = FakeCore().install(hub)
        hub.foreground = false
        val conversation = hub.current
        conversation.ask(question("q1"))
        val alert = statusNotification()!!
        assertEquals("需要你回答：先改哪个？", alert.extras.getCharSequence(Notification.EXTRA_TEXT))
        assertEquals(listOf("界面", "文档"), alert.actions.map { it.title.toString() })
        hub.alerts.reply(conversation.openKey, "q1", 1)
        val answered = core.next("conv.answer")
        assertEquals(
            """{"kind":"answer","answers":{"先改哪个？":"文档"}}""",
            answered.params.obj("reply").toString(),
        )
    }

    /** 后台运行跑着的对话（挂着 [UnattendedRun]）：完成和确认由 ScheduleRunner 带任务名提醒，通用的这两条不发。 */
    @Test
    fun unattendedRunsAlertThemselves() {
        val hub = Fixtures.readyHub(app)
        hub.foreground = false
        val run = UnattendedRun(onlyOnChange = false)
        hub.current.unattended = run
        assertSame("手机工具上同步挂着", run, hub.current.phone.unattended)
        hub.alerts.turnFinished(hub.current, stopped = false)
        assertNull(completedNotification())
        hub.current.ask(bash("r1"))
        assertNull("后台运行起的对话不上岛", statusNotification()!!.extras.getString(FocusParam.EXTRA))
        hub.current.withdraw("r1")
        // 跑完摘掉标记，就是普通对话了
        hub.current.unattended = null
        assertNull(hub.current.phone.unattended)
        hub.current.ask(bash("r2"))
        assertEquals(listOf("需要你确认：列出文件"), alerts())
    }

    /** 只在有变化时提醒的后台运行：Claude 上报没有变化、也没停下来等过确认，这一轮跑完不提醒、不弹结果卡片。 */
    @Test
    fun unattendedRunIsQuietOnlyWithoutChange() {
        val run = UnattendedRun(onlyOnChange = true)
        assertFalse("没上报：照常提醒", run.quiet)
        run.report = RunReport(changed = false, summary = "没有新邮件")
        assertTrue(run.quiet)
        run.notifiedRequest = "r1"
        assertTrue(run.asked)
        assertFalse("等过确认：照常提醒", run.quiet)
        assertFalse(
            "每次都提醒的不会安静",
            UnattendedRun(onlyOnChange = false).apply { report = RunReport(false, "") }.quiet,
        )
    }

    @Test
    fun nothingToShowWhenNobodyUsesThePhone() {
        val hub = Fixtures.readyHub(app)
        assertNull(hub.alerts.overlayFocus)
        assertNull(hub.alerts.resultCard)
    }

    /** 全应用唯一一条通知跟随一轮完整流转：进行中、等你确认、又进行中、全部结束换成普通完成通知；看着它时退回普通保活、叫停时撤掉。 */
    @Test
    fun oneNotificationFollowsTheTurn() {
        val hub = Fixtures.readyHub(app)
        hub.foreground = false
        val chat = hub.current
        chat.core { it.copy(busy = true) }
        hub.alerts.sync()
        val progress = statusNotification()!!
        assertEquals(chat.overlay.stepInfo.text, text(progress))
        assertEquals("进行中在对话进展渠道静默更新", Notifier.CHANNEL_ALERT, progress.channelId)
        assertEquals(Notifier.SILENT_GROUP, progress.group)
        assertTrue(progress.extras.getBoolean(Notification.EXTRA_SHOW_CHRONOMETER))
        assertTrue(progress.extras.containsKey(FocusParam.EXTRA))
        assertEquals(1, allNotifications().size)

        chat.ask(bash("one-r1"))
        hub.alerts.sync()
        val waiting = statusNotification()!!
        assertEquals("需要你确认：列出文件", text(waiting))
        assertEquals(listOf("允许", "拒绝"), waiting.actions.map { it.title.toString() })
        val buttons = waiting.extras.getBundle(FocusParam.ACTIONS)!!
        assertEquals(2, buttons.size())
        assertEquals(1, allNotifications().size)

        chat.withdraw("one-r1")
        hub.alerts.sync()
        assertEquals("请求没了，接着显示进行中", chat.overlay.stepInfo.text, text(statusNotification()))

        chat.core { it.copy(busy = false) }
        hub.alerts.turnFinished(chat, stopped = false)
        hub.alerts.sync()
        assertEquals(listOf("已完成"), alerts())
        assertNull("已完成不上超级岛", completedNotification()!!.extras.getString(FocusParam.EXTRA))

        // 叫停：前台服务停掉且不发完成通知
        clear()
        chat.core { it.copy(busy = true) }
        hub.alerts.sync()
        assertEquals(1, allNotifications().size)
        chat.core { it.copy(busy = false) }
        hub.alerts.turnFinished(chat, stopped = true)
        hub.alerts.sync()
        assertEquals(emptyList<String>(), alerts())

        // 看着这个对话时前台服务退回普通保活（不上岛）
        chat.core { it.copy(busy = true) }
        hub.alerts.sync()
        assertTrue(statusNotification()!!.extras.containsKey(FocusParam.EXTRA))
        hub.foreground = true
        hub.alerts.sync()
        assertNull(statusNotification()!!.extras.getString(FocusParam.EXTRA))
        assertEquals(1, allNotifications().size)
    }
}
