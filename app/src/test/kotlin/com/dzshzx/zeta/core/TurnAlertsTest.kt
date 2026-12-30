package com.dzshzx.zeta.core

import android.app.Application
import android.app.Notification
import android.graphics.Rect
import android.os.Looper
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.core.schedule.RunReport
import com.dzshzx.zeta.core.schedule.UnattendedRun
import com.dzshzx.zeta.core.ssh.MemorySshKeyStore
import com.dzshzx.zeta.phone.FakeAgentDisplay
import com.dzshzx.zeta.phone.OverlayPhase
import com.dzshzx.zeta.phone.PhoneTools
import com.dzshzx.zeta.phone.ZetaAccessibilityService
import com.dzshzx.zeta.ui.Fixtures
import java.time.Duration
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.boolean
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.put
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertNotNull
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
import org.robolectric.shadows.ShadowPowerManager

@RunWith(RobolectricTestRunner::class)
@Config(sdk = [37])
class TurnAlertsTest {
    private val app = ApplicationProvider.getApplicationContext<Application>()
    private val driver = NoticeTestDriver(app)
    private var activeRuntime: ZetaRuntime? = null
    private val cleanups = mutableListOf<() -> Unit>()
    private val manager
        get() = driver.manager

    @Before fun setUp() = driver.setUp()

    @After
    fun tearDown() {
        cleanups.asReversed().forEach { runCatching(it) }
        cleanups.clear()
        activeRuntime?.host?.shutdown()
        activeRuntime = null
        ZetaRuntime.setForTest(null)
        driver.tearDown()
    }

    private fun attachFakeDisplay(phone: PhoneTools) {
        if (phone.agentDisplayAlive) return
        phone.slot.setDisplayForTest(FakeAgentDisplay())
        cleanups += { phone.slot.setDisplayForTest(null) }
    }

    private fun newRuntime(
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

    private fun alerts(): List<String> = allNotifications().map { notificationText(it).orEmpty() }

    private fun clear() = driver.clear()

    private fun text(n: Notification?): String? = notificationText(n)

    private fun conversation(store: ConversationStore, title: String) =
        Conversation(store, "/workspace/zeta", sessionId = null, title = title)

    private fun bash(id: String) = bashPermissionRequest(id)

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
            notice = "有问题需要你回答",
            asksInput = true,
        )

    private fun Conversation.ask(prompt: UserPrompt) = core {
        it.copy(prompts = it.prompts + prompt)
    }

    private fun Conversation.withdraw(id: String) = core { s ->
        s.copy(prompts = s.prompts.filterNot { it.requestId == id })
    }

    private fun idle(ms: Long = 0) = shadowOf(Looper.getMainLooper()).idleFor(Duration.ofMillis(ms))

    private fun Conversation.usePhone() {
        phone.engage()
        idle()
    }

    private fun Conversation.goOffline() =
        mirror(view.copy(state = view.state.copy(busy = false), connected = false))

    /** 用后台虚拟屏答完一轮，返回时胶囊正停留在它的“已完成”上。 */
    private fun finishPhoneTurn(rt: ZetaRuntime): Conversation {
        rt.conversations.foreground = false
        val chat = rt.conversations.current
        val alerts = rt.platform.alerts
        attachFakeDisplay(chat.phone)
        chat.core { it.copy(busy = true) }
        chat.usePhone()
        assertSame("正在用后台虚拟屏", chat.overlay, alerts.overlayFocus)
        chat.applyHubTurnEnding("已完成")
        alerts.sync()
        chat.applyHubTurnFinished(stopped = false, text = "已完成", answer = "")
        assertFalse(chat.busy)
        assertSame("收尾途中的状态刷新不打断停留", chat.overlay, alerts.overlayFocus)
        assertEquals("已完成", chat.overlay!!.step)
        return chat
    }

    @Test
    fun completionAlertOnlyWhenNotWatching() {
        val (rt, _) = newRuntime()
        rt.conversations.foreground = true
        rt.platform.alerts.turnFinished(rt.conversations.current, stopped = false)
        assertEquals(emptyList<String>(), alerts())
        rt.conversations.foreground = false
        rt.platform.alerts.turnFinished(rt.conversations.current, stopped = true)
        assertEquals("用户叫停的不提醒", emptyList<String>(), alerts())
        rt.platform.alerts.turnFinished(rt.conversations.current, stopped = false)
        assertEquals(listOf("已完成"), alerts())
        assertNull("已完成不上超级岛", completedNotification()!!.extras.getString(FocusParam.EXTRA))
        clear()
        rt.conversations.foreground = true
        val other =
            Conversation(
                rt.conversations,
                "/workspace/zeta",
                sessionId = null,
                title = "别的",
            )
        rt.platform.alerts.turnFinished(other, stopped = false)
        assertEquals(listOf("已完成"), alerts())
    }

    @Test
    fun backgroundTasksStillRunningDoesNotPostSecondNotice() {
        val (rt, _) = newRuntime()
        rt.conversations.foreground = false
        val chat = rt.conversations.current
        chat.core { it.copy(tasks = List(3) { i -> running(i) }, activeTasks = 3) }
        rt.platform.alerts.turnFinished(chat, stopped = false)
        assertNull("后台任务仍在跑，不另发完成通知", completedNotification())
        assertEquals("全应用最多 1 条通知", 1, allNotifications().size)

        chat.core { it.copy(tasks = emptyList(), activeTasks = 0) }
        rt.platform.alerts.turnFinished(chat, stopped = false)
        assertEquals("已完成", text(completedNotification()))
        assertNotEquals("都做完了才响铃", "silent", completedNotification()!!.group)
        assertEquals("全应用最多 1 条通知", 1, allNotifications().size)
    }

    @Test
    fun attentionAlertOnlyWhenNotWatching() {
        val (rt, _) = newRuntime()
        rt.conversations.foreground = true
        rt.conversations.current.ask(bash("r1"))
        val watching = statusNotification()!!
        assertNotNull("前台正看着该对话仍保持焦点通知以支持直接上岛", watching.extras.getString(FocusParam.EXTRA))
        assertEquals("前台正看着该对话：静默组不响铃", Notifier.SILENT_GROUP, watching.group)
        assertTrue(watching.flags and Notification.FLAG_ONLY_ALERT_ONCE != 0)
        assertFalse(focusParamV2(watching)["enableFloat"]!!.jsonPrimitive.boolean)
        assertFalse(focusParamV2(watching)["islandFirstFloat"]!!.jsonPrimitive.boolean)
        rt.conversations.current.withdraw("r1")
        assertEquals(emptyList<String>(), alerts())
        rt.conversations.foreground = false
        rt.conversations.current.ask(bash("r2"))
        val background = statusNotification()!!
        assertEquals(listOf("需要你确认：列出文件"), alerts())
        assertTrue(focusParamV2(background)["enableFloat"]!!.jsonPrimitive.boolean)
        assertTrue(focusParamV2(background)["islandFirstFloat"]!!.jsonPrimitive.boolean)
    }

    @Test
    fun leavingAWaitingConversationAlerts() {
        val (rt, _) = newRuntime()
        rt.conversations.foreground = true
        rt.conversations.current.ask(bash("r1"))
        val watching = statusNotification()!!
        assertNotNull("前台保留静默焦点通知供切回桌面直接上岛", watching.extras.getString(FocusParam.EXTRA))
        assertEquals(Notifier.SILENT_GROUP, watching.group)
        assertFalse(focusParamV2(watching)["enableFloat"]!!.jsonPrimitive.boolean)
        rt.conversations.foreground = false
        val first = statusNotification()!!
        assertEquals("需要你确认：列出文件", text(first))
        assertEquals("第一次响铃", Notifier.CHANNEL_ALERT, first.channelId)
        assertNotEquals(Notifier.SILENT_GROUP, first.group)
        assertTrue(focusParamV2(first)["enableFloat"]!!.jsonPrimitive.boolean)
        rt.conversations.foreground = true
        val backInApp = statusNotification()!!
        assertNotNull(backInApp.extras.getString(FocusParam.EXTRA))
        assertEquals(Notifier.SILENT_GROUP, backInApp.group)
        assertFalse(focusParamV2(backInApp)["enableFloat"]!!.jsonPrimitive.boolean)
        rt.conversations.foreground = false
        val again = statusNotification()!!
        assertEquals("再次离开静默更新", Notifier.SILENT_GROUP, again.group)
        assertFalse(focusParamV2(again)["enableFloat"]!!.jsonPrimitive.boolean)
        assertEquals(listOf("允许", "拒绝"), again.actions.map { it.title.toString() })
    }

    @Test
    fun singleSlotAcrossMultipleConversations() {
        val (rt, _) = newRuntime()
        rt.conversations.foreground = false
        val other = conversation(rt.conversations, "别的")
        rt.conversations.park(other)
        rt.conversations.current.core { it.copy(busy = true, title = "主对话") }
        other.core { it.copy(busy = true) }
        rt.platform.alerts.sync()
        assertEquals("全应用最多 1 条", 1, allNotifications().size)
        val multiNotice = statusNotification()!!
        assertEquals(
            AppVariant.current.notificationTitle("主对话 · 共 2 个进行中"),
            multiNotice.extras.getCharSequence(Notification.EXTRA_TITLE).toString(),
        )
        assertFalse(
            "正文只保留当前步骤，不重复拼接人数后缀",
            text(multiNotice)!!.contains("2 个进行中"),
        )

        other.ask(bash("multi-r1"))
        assertEquals("等确认优先于进行中", "需要你确认：列出文件", text(statusNotification()))
        assertEquals("全应用最多 1 条", 1, allNotifications().size)

        rt.conversations.current.core { it.copy(busy = false) }
        rt.platform.alerts.turnFinished(rt.conversations.current, stopped = false)
        assertNull("还有对话在忙，不另发完成通知", completedNotification())
        assertEquals("全应用最多 1 条", 1, allNotifications().size)
    }

    @Test
    fun newActiveTurnClearsPreviousCompletedNotice() {
        val (rt, _) = newRuntime()
        rt.conversations.foreground = false
        rt.platform.alerts.turnFinished(rt.conversations.current, stopped = false)
        assertEquals("已完成", text(completedNotification()))
        assertEquals(1, allNotifications().size)

        rt.conversations.current.core { it.copy(busy = true) }
        rt.platform.alerts.sync()
        assertNull("新对话启动后清掉旧完成通知", completedNotification())
        assertEquals("全应用最多 1 条", 1, allNotifications().size)
    }

    @Test
    fun firstActiveTurnClearsStaleCompletedNoticeFromPreviousProcess() {
        Notifier.completed(app, "stale-key", "旧进程对话", "已完成")
        assertEquals(1, shadowOf(manager).allNotifications.size)

        val (rt, _) = newRuntime()
        rt.conversations.foreground = false
        rt.conversations.current.core { it.copy(busy = true) }
        rt.platform.alerts.sync()
        assertNull("跨进程遗留的完成通知应被清理", completedNotification())
        assertEquals("全应用最多 1 条", 1, allNotifications().size)
    }

    @Test
    fun alertGoesAwayWithTheRequest() {
        val (rt, _) = newRuntime()
        rt.conversations.foreground = false
        rt.conversations.current.ask(bash("r1"))
        assertEquals("需要你确认：列出文件", text(statusNotification()))
        rt.conversations.current.withdraw("r1")
        assertEquals(emptyList<String>(), alerts())
        rt.conversations.current.ask(bash("r2"))
        assertEquals("需要你确认：列出文件", text(statusNotification()))
        rt.conversations.current.withdraw("r2")
        assertEquals(emptyList<String>(), alerts())
    }

    @Test
    fun watchingClearsCompletedNoticeEvenAfterRekey() {
        val (rt, _) = newRuntime()
        rt.conversations.foreground = false
        val chat = rt.conversations.current
        val oldKey = chat.openKey
        rt.platform.alerts.turnFinished(chat, stopped = false)
        assertEquals("已完成", text(completedNotification()))

        chat.core { it.copy(session = "s-rekeyed") }
        assertNotEquals(oldKey, chat.openKey)
        rt.conversations.foreground = true
        assertNull("拿到新会话号后回到前台仍能清掉完成通知", completedNotification())
    }

    @Test
    fun waitingDoesNotReRingOnUnrelatedStatusUpdate() {
        val (rt, _) = newRuntime()
        rt.conversations.foreground = false
        val chat = rt.conversations.current
        chat.ask(bash("no-rering-r1"))
        val first = statusNotification()!!
        assertEquals("首次响铃", Notifier.CHANNEL_ALERT, first.channelId)
        assertEquals(0, first.flags and Notification.FLAG_ONLY_ALERT_ONCE)

        val other = conversation(rt.conversations, "别的")
        rt.conversations.park(other)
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

    @Test
    fun finishBeforeServiceStartCommandKeepsCompletedNotice() {
        val (rt, _) = newRuntime()
        rt.conversations.foreground = false
        val chat = rt.conversations.current
        chat.core { it.copy(busy = true) }
        assertTrue(shadowOf(app).peekNextStartedService() != null)
        chat.core { it.copy(busy = false) }
        rt.platform.alerts.turnFinished(chat, stopped = false)
        assertEquals("已完成", text(shadowOf(manager).getNotification(Notifier.ID_ALERT)))

        val intent = shadowOf(app).nextStartedService
        val controller =
            Robolectric.buildService(AgentService::class.java, intent).create().startCommand(0, 1)
        controller.destroy()
        assertEquals("已完成", text(shadowOf(manager).getNotification(Notifier.ID_ALERT)))
    }

    @Test
    fun replyFromTheAlert() {
        lateinit var conversation: Conversation
        val transport =
            InMemoryHubTransport().installDefaultConvHandlers().onCall("tool.detail") { params ->
                val promptId = params.str("prompt_id")
                val text =
                    if (!params.str("conv_id").isNullOrEmpty() && !promptId.isNullOrEmpty()) {
                        val req = conversation.pending as? PermissionRequest
                        if (req?.requestId == promptId && params["input"] == null) {
                            req.input.str("command").orEmpty()
                        } else {
                            ""
                        }
                    } else {
                        params
                            .obj("input")
                            ?.str("command")
                            ?.takeIf { params.str("name") == "Bash" }
                            .orEmpty()
                    }
                buildJsonObject { put("text", text) }
            }
        val (rt, _) = newRuntime(transport)
        rt.conversations.foreground = false
        conversation = rt.conversations.current
        conversation.ask(bash("r1"))
        rt.host.flushSync()
        shadowOf(Looper.getMainLooper()).idle()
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
        rt.platform.alerts.reply(conversation.openKey, "r1", 0)
        assertEquals("过时的按钮不动新的请求", "r2", conversation.pending?.requestId)
        rt.platform.alerts.reply(conversation.openKey, "r2", 1)
        val answered = transport.awaitCall("answer")
        assertEquals("r2", answered.params.str("request_id"))
        assertEquals("deny", answered.params.obj("reply")?.str("kind"))
        conversation.withdraw("r2")
        assertNull(conversation.pending)
        assertEquals(emptyList<String>(), alerts())
    }

    @Test
    fun singleChoiceQuestionHasOptionButtons() {
        val (rt, transport) = newRuntime(InMemoryHubTransport().installDefaultConvHandlers())
        rt.conversations.foreground = false
        val conversation = rt.conversations.current
        conversation.ask(question("q1"))
        rt.host.flushSync()
        shadowOf(Looper.getMainLooper()).idle()
        val alert = statusNotification()!!
        assertEquals("需要你回答：先改哪个？", alert.extras.getCharSequence(Notification.EXTRA_TEXT))
        assertEquals(listOf("界面", "文档"), alert.actions.map { it.title.toString() })
        rt.platform.alerts.reply(conversation.openKey, "q1", 1)
        val answered = transport.awaitCall("answer")
        assertEquals(
            """{"kind":"answer","answers":{"先改哪个？":"文档"}}""",
            answered.params.obj("reply").toString(),
        )
    }

    @Test
    fun unattendedRunsAlertThemselves() {
        val (rt, _) = newRuntime()
        rt.conversations.foreground = false
        val run = UnattendedRun(onlyOnChange = false)
        rt.conversations.current.unattended = run
        assertSame("手机工具上同步挂着", run, rt.conversations.current.phone.unattended)
        rt.platform.alerts.turnFinished(rt.conversations.current, stopped = false)
        assertNull(completedNotification())
        rt.conversations.current.ask(bash("r1"))
        assertNull("后台运行起的对话不上岛", statusNotification()!!.extras.getString(FocusParam.EXTRA))
        rt.conversations.current.withdraw("r1")
        rt.conversations.current.unattended = null
        assertNull(rt.conversations.current.phone.unattended)
        rt.conversations.current.ask(bash("r2"))
        assertEquals(listOf("需要你确认：列出文件"), alerts())
    }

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
        val (rt, _) = newRuntime()
        assertNull(rt.platform.alerts.overlayFocus)
        assertNull(rt.platform.alerts.resultCard)
    }

    @Test
    fun finishedCapsuleDoesNotReturnBetweenSendingAndBusy() {
        val (rt, _) = newRuntime()
        val chat = finishPhoneTurn(rt)
        chat.core { it.copy(busy = true) }
        assertNull("下一轮没用手机", rt.platform.alerts.overlayFocus)
        chat.core { it.copy(busy = false) }
        assertNull("发送应答到了、busy 还没到的空档", rt.platform.alerts.overlayFocus)
        chat.applyHubTurnEnding("发生错误")
        chat.applyHubTurnFinished(stopped = false, text = "发生错误", answer = "")
        assertNull("这一轮出错结束，不该冒出上一轮的“已完成”", rt.platform.alerts.overlayFocus)
    }

    @Test
    fun finishedCapsuleDoesNotReturnAfterAQuickNextTurn() {
        val (rt, _) = newRuntime()
        val chat = finishPhoneTurn(rt)
        chat.applyHubTurnEnding("发生错误")
        chat.applyHubTurnFinished(stopped = false, text = "发生错误", answer = "")
        assertNull("下一轮快到 busy 都没推来就结束了", rt.platform.alerts.overlayFocus)
    }

    @Test
    fun capsuleThoughtLineShowsTheHubPreviewWhileThinking() {
        val (rt, _) = newRuntime()
        rt.conversations.foreground = false
        val chat = rt.conversations.current
        chat.core { it.copy(busy = true) }
        fun think(running: Boolean, preview: String) =
            chat.coreItems(
                listOf(
                    WorkItem(
                        "w1",
                        listOf(
                            ThinkingStep("t1", "## **原文**", running, null, preview = preview),
                        ),
                    ),
                ),
            )
        think(running = true, preview = "先核对投影规则")
        chat.usePhone()
        assertEquals("先核对投影规则", chat.overlay!!.thought)
        think(running = false, preview = "")
        assertEquals("", chat.overlay!!.thought)
    }

    @Test
    fun finishedCapsuleGivesWayToAMessageAlreadySent() {
        val (rt, _) = newRuntime()
        rt.conversations.foreground = false
        val chat = rt.conversations.current
        chat.core { it.copy(busy = true) }
        chat.usePhone()
        chat.applyHubTurnEnding("已完成")
        chat.core { it.copy(busy = false) }
        chat.beginBackgroundSend()
        chat.applyHubTurnFinished(
            stopped = false,
            text = "已完成",
            answer = "",
            preserveNewerState = true,
        )
        assertTrue("下一条已经在发", chat.busy)
        chat.finishBackgroundSend(null, notify = false)
        assertFalse(chat.busy)
        assertNull("发完、busy 还没到：不回头显示上一轮的“已完成”", rt.platform.alerts.overlayFocus)
    }

    @Test
    fun finishedTextStaysWhileTheCapsuleExits() {
        val (rt, _) = newRuntime()
        val chat = finishPhoneTurn(rt)
        val focus = chat.overlay!!
        idle(2_100)
        assertNull("停留满了收起", rt.platform.alerts.overlayFocus)
        assertEquals("退场动画还在读它", "已完成", focus.step)
        assertEquals(OverlayPhase.FINISHED, focus.phase)

        chat.phone.pauseByUser()
        assertSame(focus, rt.platform.alerts.overlayFocus)
        assertEquals("又因为暂停显示：说现在的状态", "已暂停", focus.step)
        assertEquals(OverlayPhase.PAUSED, focus.phase)
        chat.phone.resumeByUser()

        chat.core { it.copy(busy = true) }
        assertEquals("正在思考", focus.step)
        chat.core { it.copy(busy = false) }
        assertEquals("新一轮开始过，上一轮的结束文案已经丢掉", "正在思考", focus.step)
    }

    @Test
    fun releasedConversationLeavesTheCapsule() {
        val (rt, _) = newRuntime()
        val chat = finishPhoneTurn(rt)
        chat.leave()
        assertTrue(chat.isReleased)
        assertNull("对话放开了：不再停留", rt.platform.alerts.overlayFocus)
        assertEquals("不再留着它的结束文案", "正在思考", chat.overlay!!.step)
    }

    /** 用户按住手机操作的两种方式。接管平时要有后台屏幕才行，这里直接拨闸门。 */
    private val holds: List<(PhoneTools) -> Unit> =
        listOf({ it.pauseByUser() }, { it.gate.set(pause = false, control = true) })

    @Test
    fun turnEndedWhileOfflineReleasesThePhone() {
        val (rt, _) = newRuntime()
        rt.conversations.foreground = false
        val chat = rt.conversations.current
        for (hold in holds) {
            chat.core { it.copy(busy = true) }
            chat.usePhone()
            hold(chat.phone)
            chat.goOffline()
            assertTrue("断线时还不知道这一轮结束没有", chat.phone.engagedThisTurn && chat.phone.gate.held)

            chat.core { it.copy(busy = false) }
            assertFalse("重连后不忙：这一轮已经结束", chat.phone.engagedThisTurn)
            assertFalse("按住的是那一轮，和正常结束一样放开", chat.phone.gate.held)
            assertNull(rt.platform.alerts.overlayFocus)
            chat.core { it.copy(busy = true) }
            assertNull("下一轮没用手机，不冒出胶囊", rt.platform.alerts.overlayFocus)
        }
    }

    @Test
    fun reconnectKeepsTheGateWhenNoPhoneTurnEnded() {
        val (rt, _) = newRuntime()
        rt.conversations.foreground = false
        val chat = rt.conversations.current
        attachFakeDisplay(chat.phone)
        for (hold in holds) {
            chat.core { it.copy(busy = true) }
            chat.usePhone()
            hold(chat.phone)
            chat.goOffline()
            chat.core { it.copy(busy = true) }
            assertTrue("这一轮还在跑：照旧按住", chat.phone.engagedThisTurn && chat.phone.gate.held)
            assertSame(chat.overlay, rt.platform.alerts.overlayFocus)

            chat.applyHubTurnEnding("已完成")
            chat.applyHubTurnFinished(stopped = false, text = "已完成", answer = "")
            assertFalse(chat.phone.gate.held)
            hold(chat.phone)
            chat.goOffline()
            chat.core { it.copy(busy = false) }
            assertTrue("一轮结束以后用户才按住的，断线重连不替他放开", chat.phone.gate.held)
        }
    }

    @Test
    fun oneNotificationFollowsTheTurn() {
        val (rt, _) = newRuntime()
        rt.conversations.foreground = false
        val chat = rt.conversations.current
        chat.core { it.copy(busy = true) }
        rt.platform.alerts.sync()
        val progress = statusNotification()!!
        assertEquals(chat.overlay!!.stepInfo.text, text(progress))
        assertEquals("进行中在对话进展渠道静默更新", Notifier.CHANNEL_ALERT, progress.channelId)
        assertEquals(Notifier.SILENT_GROUP, progress.group)
        assertTrue(progress.extras.getBoolean(Notification.EXTRA_SHOW_CHRONOMETER))
        assertTrue(progress.extras.containsKey(FocusParam.EXTRA))
        assertEquals(1, allNotifications().size)

        chat.ask(bash("one-r1"))
        rt.platform.alerts.sync()
        val waiting = statusNotification()!!
        assertEquals("需要你确认：列出文件", text(waiting))
        assertEquals(listOf("允许", "拒绝"), waiting.actions.map { it.title.toString() })
        val buttons = waiting.extras.getBundle(FocusParam.ACTIONS)!!
        assertEquals(2, buttons.size())
        assertEquals(1, allNotifications().size)

        chat.withdraw("one-r1")
        rt.platform.alerts.sync()
        assertEquals("请求没了，接着显示进行中", chat.overlay!!.stepInfo.text, text(statusNotification()))

        chat.core { it.copy(busy = false) }
        rt.platform.alerts.turnFinished(chat, stopped = false)
        rt.platform.alerts.sync()
        assertEquals(listOf("已完成"), alerts())
        assertNull("已完成不上超级岛", completedNotification()!!.extras.getString(FocusParam.EXTRA))

        clear()
        chat.core { it.copy(busy = true) }
        rt.platform.alerts.sync()
        assertEquals(1, allNotifications().size)
        chat.core { it.copy(busy = false) }
        rt.platform.alerts.turnFinished(chat, stopped = true)
        rt.platform.alerts.sync()
        assertEquals(emptyList<String>(), alerts())

        chat.core { it.copy(busy = true) }
        rt.platform.alerts.sync()
        assertTrue(statusNotification()!!.extras.containsKey(FocusParam.EXTRA))
        rt.conversations.foreground = true
        rt.platform.alerts.sync()
        val fgProgress = statusNotification()!!
        assertTrue("回到前台仍保留焦点参数，保证再次上滑回桌面时直接上岛", fgProgress.extras.containsKey(FocusParam.EXTRA))
        assertEquals(Notifier.SILENT_GROUP, fgProgress.group)
        assertFalse(focusParamV2(fgProgress)["enableFloat"]!!.jsonPrimitive.boolean)
        assertFalse(focusParamV2(fgProgress)["islandFirstFloat"]!!.jsonPrimitive.boolean)
        assertEquals(1, allNotifications().size)
    }

    @Test
    fun remoteConversationKeepsForegroundNoticeWithoutWakeLock() {
        ShadowPowerManager.reset()
        val (rt, _) = newRuntime()
        rt.conversations.foreground = false
        val remote =
            Conversation(
                rt.conversations,
                "/home/user/project",
                sessionId = null,
                title = "远程对话",
                backend = "r-1",
            )
        rt.conversations.park(remote)
        remote.core { it.copy(busy = true) }
        rt.platform.alerts.sync()

        assertNotNull("远程对话仍由前台服务通知承接进度", statusNotification())
        assertTrue(statusNotification()!!.extras.containsKey(FocusParam.EXTRA))
        val remoteLock = ShadowPowerManager.getLatestWakeLock()
        assertTrue("远程对话不得持有唤醒锁", remoteLock == null || !remoteLock.isHeld)
    }

    @Test
    fun finishBarrierCancelsLingerOnResultCardAndDismissRestoresConcurrentIsland() {
        val (rt, _) = newRuntime()
        rt.conversations.foreground = false
        val serviceField =
            ZetaAccessibilityService::class.java.getDeclaredField("instance").apply {
                isAccessible = true
            }
        serviceField.set(null, Robolectric.buildService(ZetaAccessibilityService::class.java).get())
        try {
            val chat = rt.conversations.current
            val other = conversation(rt.conversations, "后台编译任务")
            other.core { it.copy(busy = true, reportedModel = "claude-opus-4-6") }
            rt.conversations.park(other)

            chat.core { it.copy(busy = true, reportedModel = "claude-sonnet-4-5") }
            chat.usePhone()
            rt.platform.updateCapsuleBounds(Rect(0, 0, 200, 80))
            rt.platform.updateCapsuleDocked(false)

            chat.applyHubTurnEnding("已完成")
            chat.applyHubTurnFinished(stopped = false, text = "已完成", answer = "处理完成")

            val card = rt.platform.alerts.resultCard
            assertNotNull("用过手机结束后应弹出 ResultCard", card)
            assertNull("ResultCard 命中时应立即撤掉 2s ending 停留", rt.platform.alerts.overlayFocus)
            assertNull(
                "ResultCard 展示期间并发 Progress 不得闪现上岛",
                statusNotification()?.extras?.getString(FocusParam.EXTRA),
            )

            rt.platform.updateCapsuleBounds(null)
            rt.platform.alerts.dismissResultCard(card!!)
            val restored = statusNotification()!!
            assertNotNull(
                "关闭 ResultCard 末尾应立即 sync 恢复并发超级岛",
                restored.extras.getString(FocusParam.EXTRA),
            )
            assertTrue(
                restored.extras
                    .getCharSequence(Notification.EXTRA_TITLE)
                    .toString()
                    .contains("后台编译任务"),
            )
        } finally {
            rt.platform.clearCapsuleWindow()
            serviceField.set(null, null)
        }
    }

    @Test
    fun releaseGuiReboundsSuperIslandAndStillOffersResultCardAtTurnEnd() {
        val (rt, _) = newRuntime()
        rt.conversations.foreground = false
        val serviceField =
            ZetaAccessibilityService::class.java.getDeclaredField("instance").apply {
                isAccessible = true
            }
        serviceField.set(null, Robolectric.buildService(ZetaAccessibilityService::class.java).get())
        try {
            val chat = rt.conversations.current
            attachFakeDisplay(chat.phone)
            chat.core { it.copy(busy = true, title = "整理截图") }
            chat.usePhone()
            assertTrue(chat.phone.engagedThisTurn)
            assertTrue(chat.phone.usedPhoneInTurn)
            assertSame("后台虚拟屏操作中应显示胶囊", chat.overlay, rt.platform.alerts.overlayFocus)
            rt.platform.updateCapsuleBounds(Rect(0, 0, 200, 80))
            rt.platform.updateCapsuleDocked(false)
            assertNull(
                "胶囊展示期间不重复上超级岛",
                statusNotification()?.extras?.getString(FocusParam.EXTRA),
            )

            // 1. release_gui 释放胶囊，保留 usedPhoneInTurn
            chat.phone.releaseGui(closeBackground = false)
            idle()
            assertFalse("release_gui 应清掉 engagedThisTurn", chat.phone.engagedThisTurn)
            assertTrue("release_gui 应保留 usedPhoneInTurn", chat.phone.usedPhoneInTurn)
            assertNull("release_gui 后胶囊焦点应清空", rt.platform.alerts.overlayFocus)

            // 2. 胶囊退场边沿自动触发 sync，超级岛回弹显示对话标题与当前步骤
            rt.platform.updateCapsuleBounds(null)
            val rebounded = statusNotification()!!
            assertNotNull(
                "release_gui 后后台纯文本思考应回弹超级岛",
                rebounded.extras.getString(FocusParam.EXTRA),
            )
            assertTrue(
                rebounded.extras
                    .getCharSequence(Notification.EXTRA_TITLE)
                    .toString()
                    .contains("整理截图"),
            )
            assertEquals("正在思考", text(rebounded))

            // 3. 回合结束：因保留了 usedPhoneInTurn，仍弹出 ResultCard 并清零 usedPhoneInTurn
            chat.applyHubTurnEnding("已完成")
            chat.applyHubTurnFinished(stopped = false, text = "已完成", answer = "已经完成分析")
            assertNotNull(
                "release_gui 后回合结束仍应基于 usedPhoneInTurn 弹出 ResultCard",
                rt.platform.alerts.resultCard,
            )
            assertFalse("onTurnEnded 后 usedPhoneInTurn 应归零", chat.phone.usedPhoneInTurn)
        } finally {
            rt.platform.clearCapsuleWindow()
            serviceField.set(null, null)
        }
    }

    @Test
    fun foregroundSameSessionOverlayReactsToVirtualDisplaySleepWakeAndInAppViewer() {
        val (rt, _) = newRuntime()
        val fakeDisplay = FakeAgentDisplay()
        try {
            val chat = rt.conversations.current
            rt.conversations.foreground = true
            chat.core { it.copy(busy = true, title = "前台后台屏测试") }
            chat.usePhone()

            // 无后台虚拟屏：前台查看同会话自动隐藏胶囊（零压标题）
            assertNull("前台同会话无后台虚拟屏应隐藏胶囊", rt.platform.alerts.overlayFocus)

            // 挂载活跃唤醒态后台虚拟屏：立即恢复胶囊焦点
            chat.phone.slot.setDisplayForTest(fakeDisplay)
            assertEquals("前台同会话有唤醒虚拟屏时应显示胶囊", chat.overlay, rt.platform.alerts.overlayFocus)

            // 虚拟屏休眠：Compose SnapshotState 驱动 derivedStateOf 立即隐藏胶囊
            chat.phone.slot.agentDisplayAsleep = true
            assertNull("虚拟屏休眠后前台同会话应实时隐藏胶囊", rt.platform.alerts.overlayFocus)

            // 虚拟屏唤醒：derivedStateOf 立即重新显示胶囊
            chat.phone.slot.agentDisplayAsleep = false
            assertEquals("虚拟屏唤醒后应实时恢复胶囊", chat.overlay, rt.platform.alerts.overlayFocus)

            // 应用内全屏打开 AgentDisplayViewer：抑制胶囊避免叠加与双路采帧
            rt.platform.setViewingVirtualDisplay(chat.phone, true)
            assertNull("应用内全屏查看虚拟屏时必须抑制胶囊", rt.platform.alerts.overlayFocus)

            // 关闭全屏查看器后恢复胶囊
            rt.platform.setViewingVirtualDisplay(chat.phone, false)
            assertEquals("关闭全屏查看器后应恢复胶囊", chat.overlay, rt.platform.alerts.overlayFocus)
        } finally {
            rt.conversations.current.phone.slot.setDisplayForTest(null)
        }
    }

    @Test
    fun mainScreenPhoneUseHidesCapsuleWhileKeepingSuperIslandAndResultCard() {
        val (rt, _) = newRuntime()
        rt.conversations.foreground = false
        val serviceField =
            ZetaAccessibilityService::class.java.getDeclaredField("instance").apply {
                isAccessible = true
            }
        serviceField.set(null, Robolectric.buildService(ZetaAccessibilityService::class.java).get())
        try {
            val chat = rt.conversations.current
            chat.core { it.copy(busy = true, title = "主屏查销量") }
            chat.usePhone()
            assertNull("主屏操作（无后台虚拟屏）不得弹出主屏胶囊", rt.platform.alerts.overlayFocus)
            assertNotNull(
                "主屏操作无胶囊时超级岛应保持展示",
                statusNotification()?.extras?.getString(FocusParam.EXTRA),
            )

            // 即使挂有后台虚拟屏，切回主屏操作时也应立即隐藏胶囊
            attachFakeDisplay(chat.phone)
            assertSame(chat.overlay, rt.platform.alerts.overlayFocus)
            chat.phone.actingOnMain = true
            assertNull("actingOnMain=true 时必须抑制主屏胶囊", rt.platform.alerts.overlayFocus)

            // 暂停态即使 actingOnMain=true 或后台虚拟屏消失也必须保留胶囊入口防 gate.await() 死锁
            chat.phone.pauseByUser()
            assertSame("暂停态叠 actingOnMain 时胶囊必须可见", chat.overlay, rt.platform.alerts.overlayFocus)
            chat.phone.slot.setDisplayForTest(null)
            assertSame("暂停态后台屏消失后胶囊必须可见", chat.overlay, rt.platform.alerts.overlayFocus)
            chat.phone.resumeByUser()
            assertNull("恢复后无后台屏再次隐藏胶囊", rt.platform.alerts.overlayFocus)

            chat.applyHubTurnEnding("已完成")
            chat.applyHubTurnFinished(stopped = false, text = "已完成", answer = "今日销量 2 台")
            assertNotNull("主屏操作结束后仍保留 ResultCard", rt.platform.alerts.resultCard)
        } finally {
            rt.platform.clearCapsuleWindow()
            serviceField.set(null, null)
        }
    }

    @Test
    fun sessionReadWithdrawsMatchingCompletedAlertWithoutTouchingWaitingStatus() {
        val (rt, _) = newRuntime()
        rt.conversations.foreground = false
        val chat = rt.conversations.current
        chat.core { it.copy(session = "s-done", title = "跨端已读会话") }

        rt.platform.alerts.turnFinished(chat, stopped = false, text = "已完成")
        assertEquals("已完成", text(completedNotification()))

        rt.conversations.onSessionRead("s-other")
        assertEquals("其他会话已读不得撤回本会话完成通知", "已完成", text(completedNotification()))

        rt.conversations.onSessionRead("s-done")
        assertNull("匹配会话在别处已读应撤回完成通知", completedNotification())

        chat.ask(bash("req-stay"))
        val waitingBefore = statusNotification()!!
        assertEquals("需要你确认：列出文件", text(waitingBefore))
        assertEquals(listOf("允许", "拒绝"), waitingBefore.actions.map { it.title.toString() })

        rt.conversations.onSessionRead("s-done")
        val waitingAfter = statusNotification()!!
        assertEquals("sessionRead 不得撤回活跃审批通知", "需要你确认：列出文件", text(waitingAfter))
        assertEquals(listOf("允许", "拒绝"), waitingAfter.actions.map { it.title.toString() })
    }
}
