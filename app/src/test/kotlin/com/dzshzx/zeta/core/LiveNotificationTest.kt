package com.dzshzx.zeta.core

import android.Manifest
import android.app.Application
import android.app.KeyguardManager
import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.content.Intent
import android.os.PowerManager
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.RobolectricTests
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.core.ssh.MemorySshKeyStore
import com.dzshzx.zeta.core.voice.ReadAloudService
import com.dzshzx.zeta.phone.AccessibilityGuard
import com.dzshzx.zeta.phone.PhoneTools
import com.dzshzx.zeta.ui.Fixtures
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.boolean
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.jsonArray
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
                    runningText = live.title,
                    runningCount = live.runningCount,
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
        assertNull("不强行挂脱敏 publicVersion", n.publicVersion)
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
                    title = "修复登录页崩溃",
                    step = Step("运行 ls", StepKind.TOOL),
                    startedAt = 1_000L,
                    runningCount = 3,
                ),
            )
        assertEquals(
            AppVariant.current.notificationTitle("修复登录页崩溃 · 共 3 个进行中"),
            multi.extras.getCharSequence(Notification.EXTRA_TITLE).toString(),
        )
        assertEquals(
            "正文只保留当前步骤，不拼接人数后缀",
            "运行 ls",
            multi.extras.getCharSequence(Notification.EXTRA_TEXT).toString(),
        )
        assertEquals("运行 ls", big(focus(multi), "imageTextInfoRight"))
    }

    @Test
    fun notificationsKeepPlaintextAndButtonsWhenLockedOrScreenOff() {
        val keyguard = shadowOf(app.getSystemService(KeyguardManager::class.java))
        val power = shadowOf(app.getSystemService(PowerManager::class.java))
        keyguard.setKeyguardLocked(true)
        power.setIsInteractive(false)

        val svc = service()
        val runningState =
            StatusNotice(
                active = true,
                busy = true,
                runningText = "修 bug",
                runningCount = 1,
                focus = AgentFocus.Progress(live()),
            )
        val lockedProgress = svc.notification(runningState)
        assertNull(lockedProgress.publicVersion)
        assertEquals(
            AppVariant.current.notificationTitle("修 bug"),
            lockedProgress.extras.getCharSequence(Notification.EXTRA_TITLE).toString(),
        )
        assertEquals(
            "运行 ls",
            lockedProgress.extras.getCharSequence(Notification.EXTRA_TEXT).toString(),
        )
        val progressFocus = focus(lockedProgress)
        assertEquals("执行中", progressFocus["aodTitle"]!!.jsonPrimitive.content)
        assertEquals(
            "修 bug",
            progressFocus["iconTextInfo"]!!.jsonObject["title"]!!.jsonPrimitive.content,
        )
        assertEquals(
            "运行 ls",
            progressFocus["iconTextInfo"]!!.jsonObject["content"]!!.jsonPrimitive.content,
        )
        assertEquals("执行中", big(progressFocus, "imageTextInfoLeft"))
        assertEquals("运行 ls", big(progressFocus, "imageTextInfoRight"))

        val pausedLive =
            LiveStatus(
                key = "s-paused",
                title = "排查构建超时",
                text = "已暂停，等你继续",
                kind = StepKind.PAUSED,
                startedAt = 2_000L,
            )
        val pausedNote =
            svc.notification(
                StatusNotice(
                    active = true,
                    busy = true,
                    runningText = "排查构建超时",
                    runningCount = 1,
                    focus = AgentFocus.Progress(pausedLive),
                ),
            )
        assertEquals(true, focus(pausedNote)["enableFloat"]?.jsonPrimitive?.boolean)
        assertEquals(true, focus(pausedNote)["islandFirstFloat"]?.jsonPrimitive?.boolean)

        val silentPausedNote =
            svc.notification(
                StatusNotice(
                    active = true,
                    busy = true,
                    runningText = "排查构建超时",
                    runningCount = 1,
                    focus = AgentFocus.Progress(pausedLive, silent = true),
                ),
            )
        assertEquals(Notifier.SILENT_GROUP, silentPausedNote.group)
        assertTrue(silentPausedNote.flags and Notification.FLAG_ONLY_ALERT_ONCE != 0)
        assertEquals(false, focus(silentPausedNote)["enableFloat"]?.jsonPrimitive?.boolean)
        assertEquals(false, focus(silentPausedNote)["islandFirstFloat"]?.jsonPrimitive?.boolean)

        val waiting =
            AgentFocus.Waiting(
                key = "s-wait",
                requestId = "req-1",
                title = "清理测试目录",
                text = "需要你确认：rm -rf /tmp/demo",
                short = "待确认",
                right = "rm -rf /tmp/demo",
                detail = "命令原文：rm -rf /tmp/demo",
                replies = listOf(AlertReply.Allow, AlertReply.Deny),
                silent = false,
            )
        val lockedWaiting = svc.notification(runningState.copy(focus = waiting))
        assertNull(lockedWaiting.publicVersion)
        assertEquals(
            AppVariant.current.notificationTitle("清理测试目录"),
            lockedWaiting.extras.getCharSequence(Notification.EXTRA_TITLE).toString(),
        )
        assertEquals(
            "需要你确认：rm -rf /tmp/demo",
            lockedWaiting.extras.getCharSequence(Notification.EXTRA_TEXT).toString(),
        )
        assertEquals(
            "命令原文：rm -rf /tmp/demo",
            lockedWaiting.extras.getCharSequence(Notification.EXTRA_BIG_TEXT).toString(),
        )
        assertEquals(listOf("允许", "拒绝"), lockedWaiting.actions.map { it.title.toString() })
        assertEquals(
            "允许需解锁防误触，拒绝免解锁",
            listOf(true, false),
            lockedWaiting.actions.map { it.isAuthenticationRequired },
        )
        val waitingFocus = focus(lockedWaiting)
        assertEquals(true, waitingFocus["enableFloat"]?.jsonPrimitive?.boolean)
        assertEquals(true, waitingFocus["islandFirstFloat"]?.jsonPrimitive?.boolean)
        assertEquals("待确认", waitingFocus["aodTitle"]!!.jsonPrimitive.content)
        assertEquals("待确认", big(waitingFocus, "imageTextInfoLeft"))
        assertEquals(
            "rm -rf /tmp/demo".clipLine(FocusParam.ISLAND_CHARS),
            big(waitingFocus, "imageTextInfoRight"),
        )
        assertEquals(2, waitingFocus["textButton"]!!.jsonArray.size)
        assertEquals(2, lockedWaiting.extras.getBundle(FocusParam.ACTIONS)!!.size())

        val lockedQuestion =
            svc.notification(
                runningState.copy(
                    focus =
                        waiting.copy(
                            replies = listOf(AlertReply.Answer("方案 A"), AlertReply.Answer("方案 B")),
                        ),
                ),
            )
        assertEquals(listOf("方案 A", "方案 B"), lockedQuestion.actions.map { it.title.toString() })
        assertTrue(
            "单选题选项按钮保留解锁认证防误触",
            lockedQuestion.actions.all { it.isAuthenticationRequired },
        )
        assertEquals(2, focus(lockedQuestion)["textButton"]!!.jsonArray.size)
        assertEquals(2, lockedQuestion.extras.getBundle(FocusParam.ACTIONS)!!.size())

        val lockedService =
            svc.notification(
                StatusNotice(
                    active = true,
                    busy = true,
                    runningText = "修 bug · 共 2 个进行中",
                    runningCount = 2,
                ),
            )
        assertNull(lockedService.publicVersion)
        assertEquals(
            AppVariant.current.notificationTitle("Zeta 正在工作"),
            lockedService.extras.getCharSequence(Notification.EXTRA_TITLE).toString(),
        )
        assertEquals(
            "修 bug · 共 2 个进行中",
            lockedService.extras.getCharSequence(Notification.EXTRA_TEXT).toString(),
        )
        assertEquals(listOf("全部停止", "截屏"), lockedService.actions.map { it.title.toString() })
        assertTrue(
            "保活通知的停止与截屏按钮保留解锁认证防误触",
            lockedService.actions.all { it.isAuthenticationRequired },
        )

        Notifier.completed(
            app,
            key = "s-done",
            title = "修复通知脱敏",
            text = "已完成修改并跑通测试",
            bigText = "已完成修改并跑通测试，详情见提交记录",
        )
        val manager = shadowOf(app.getSystemService(NotificationManager::class.java))
        val completed =
            manager.activeNotifications.single { it.id == Notifier.ID_ALERT }.notification
        assertNull(completed.publicVersion)
        assertEquals(
            AppVariant.current.notificationTitle("修复通知脱敏"),
            completed.extras.getCharSequence(Notification.EXTRA_TITLE).toString(),
        )
        assertEquals(
            "已完成修改并跑通测试",
            completed.extras.getCharSequence(Notification.EXTRA_TEXT).toString(),
        )
        assertEquals(
            "已完成修改并跑通测试，详情见提交记录",
            completed.extras.getCharSequence(Notification.EXTRA_BIG_TEXT).toString(),
        )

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
            manager.activeNotifications.single { it.id == Notifier.ID_ACCESSIBILITY }.notification
        assertNull(a11yNote.publicVersion)
        assertEquals(
            AppVariant.current.notificationTitle("无障碍已关闭"),
            a11yNote.extras.getCharSequence(Notification.EXTRA_TITLE).toString(),
        )
        assertEquals(
            "请重新开启无障碍服务",
            a11yNote.extras.getCharSequence(Notification.EXTRA_TEXT).toString(),
        )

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
    fun staleAgentServiceDestroyDoesNotClearActiveInstance() {
        val initial =
            StatusNotice(
                active = true,
                busy = true,
                runningText = "修 bug",
                runningCount = 1,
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
        AgentService.update(app, initial)
        oldController.create().startCommand(0, 1)
        newController.create().startCommand(0, 2)
        val active = newController.get()
        try {
            oldController.destroy()
            val updated =
                initial.copy(
                    focus = AgentFocus.Progress(live().copy(text = "运行测试")),
                )
            AgentService.update(app, updated)
            assertEquals(
                "运行测试",
                shadowOf(active)
                    .lastForegroundNotification
                    .extras
                    .getCharSequence(Notification.EXTRA_TEXT)
                    .toString(),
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
                    StatusNotice(
                        active = true,
                        busy = true,
                        runningText = "修 bug",
                        runningCount = 1,
                    ),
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

        val multi =
            service()
                .notification(
                    StatusNotice(
                        active = true,
                        busy = true,
                        runningText = "修 bug · 共 2 个进行中",
                        runningCount = 2,
                    ),
                )
        assertEquals(
            "修 bug · 共 2 个进行中",
            multi.extras.getCharSequence(Notification.EXTRA_TEXT).toString(),
        )
        assertEquals(listOf("全部停止", "截屏"), multi.actions.map { it.title.toString() })

        val idle = service().notification(StatusNotice(active = true, busy = false))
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
                        runningText = "等确认",
                        runningCount = 1,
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
