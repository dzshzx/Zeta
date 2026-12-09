package com.dzshzx.zeta.core

import android.Manifest
import android.app.Application
import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.RobolectricTests
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.core.ssh.MemorySshKeyStore
import com.dzshzx.zeta.phone.PhoneTools
import com.dzshzx.zeta.shots.Fixtures
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.boolean
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.put
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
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
 * 的实时通知（见 docs/assistant.md「超级岛」）；无对话焦点时退回安静的普通保活通知。 胶囊那句当前步骤分出的类别（大岛左边的词据此取）。岛和卡片的样子要上真机看。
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

    /** [AgentService] 承接进行中对话时发出的唯一通知。 */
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
        // 点开回到这个对话
        assertEquals(
            "s1",
            shadowOf(n.contentIntent)
                .savedIntent
                .getStringExtra("com.dzshzx.zeta.extra.CONVERSATION"),
        )

        val multi = progress(live(runningCount = 3))
        assertEquals(
            "运行 ls · 3 个对话进行中",
            multi.extras.getCharSequence(Notification.EXTRA_TEXT).toString(),
        )
        assertEquals("运行 ls", big(focus(multi), "imageTextInfoRight"))
    }

    /** 无对话焦点时，前台服务那条退回安静的普通保活通知：最低重要度渠道，不带焦点参数，写“Zeta 正在工作”，带停止、截屏。 */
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

    /** 大岛 [side] 那边的字。 */
    private fun big(p: JsonObject, side: String) =
        p["param_island"]!!
            .jsonObject["bigIslandArea"]!!
            .jsonObject[side]!!
            .jsonObject["textInfo"]!!
            .jsonObject["title"]!!
            .jsonPrimitive
            .content

    /** 通知里超级岛焦点参数的 param_v2。 */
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

    /** 等用户确认/回答的焦点参数：不静音时岛自己展开、不设超时；静音时不弹；大岛右边太长截短。 */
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
        Settings.of(app).env = Fixtures.env
        val runtime =
            testRuntime(
                app,
                transport = InMemoryHubTransport(),
                keyFactory = { Fixtures.sshKey },
                keyStore = MemorySshKeyStore(),
            )
        runtime.platform.environment.setup = SetupState.Ready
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
            // 提问要用户回答：核心标好的（asks_input）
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
