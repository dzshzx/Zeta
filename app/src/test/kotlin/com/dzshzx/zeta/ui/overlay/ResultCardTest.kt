package com.dzshzx.zeta.ui.overlay

import android.Manifest
import android.app.Notification
import android.app.NotificationManager
import android.view.WindowManager
import android.view.accessibility.AccessibilityManager
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performTouchInput
import androidx.compose.ui.test.swipeDown
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.AnswerItem
import com.dzshzx.zeta.core.NoticeItem
import com.dzshzx.zeta.core.ResultCardPolicy
import com.dzshzx.zeta.core.TurnResult
import com.dzshzx.zeta.core.UserItem
import com.dzshzx.zeta.core.core
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.phone.ZetaAccessibilityService
import com.dzshzx.zeta.shots.Fixtures
import com.dzshzx.zeta.shots.Fixtures.force
import com.dzshzx.zeta.shots.Fixtures.showChat
import com.dzshzx.zeta.shots.ShotTest
import com.dzshzx.zeta.ui.app.ZetaTheme
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test
import org.robolectric.Robolectric
import org.robolectric.Shadows

/**
 * 一轮结束后屏幕底部的结果卡片怎么收起（没碰多久、碰了重新计时、下滑、按钮），hub 那边卡片跟着哪些状态走，一轮结束时弹不弹、 完成通知响不响。借截图测试的 Robolectric
 * 环境，不出图；卡片的样子见 ResultCardShots。弹、留的规则本身见 core 的 ResultCardPolicyTest。
 */
class ResultCardTest : ShotTest() {
    @Test
    fun dismissesAfterIdle() {
        var dismissed = 0
        val text = "计算器打开了，结果是 42。"
        present(text) { dismissed++ }
        val idle = ResultCardPolicy.idleDismissMs(text)
        advance(idle - 500)
        assertEquals("还没到时间", 0, dismissed)
        advance(1_000)
        assertEquals("没碰就自己收起", 1, dismissed)
    }

    @Test
    fun touchRestartsTheIdleTimer() {
        var dismissed = 0
        val text = "计算器打开了，结果是 42。"
        present(text) { dismissed++ }
        val idle = ResultCardPolicy.idleDismissMs(text)
        advance(idle - 1_000)
        compose.onNodeWithText(Strings.overlayPhaseFinished()).performTouchInput {
            down(center)
            up()
        }
        advance(1_500)
        assertEquals("松手后重新计时", 0, dismissed)
        advance(idle)
        assertEquals(1, dismissed)
    }

    @Test
    fun swipeDownDismisses() {
        var dismissed = 0
        present("计算器打开了。") { dismissed++ }
        compose.onNodeWithText(Strings.overlayPhaseFinished()).performTouchInput {
            swipeDown(startY = centerY, endY = centerY + 30.dp.toPx(), durationMillis = 600)
        }
        advance(500)
        assertEquals("拖一点点就松手：弹回去", 0, dismissed)
        compose.onNodeWithText(Strings.overlayPhaseFinished()).performTouchInput {
            swipeDown(startY = centerY, endY = centerY + 240.dp.toPx(), durationMillis = 300)
        }
        advance(500)
        assertEquals("拖得够远：关掉", 1, dismissed)
    }

    @Test
    fun buttons() {
        var dismissed = 0
        var opened = 0
        present("计算器打开了。", onOpen = { opened++ }) { dismissed++ }
        compose.onNodeWithText(Strings.overlayBackToConversation()).performClick()
        advance(100)
        assertEquals(1, opened)
        assertEquals("回到对话后卡片收起", 1, dismissed)
    }

    @Test
    fun doneDismisses() {
        var dismissed = 0
        present("计算器打开了。") { dismissed++ }
        compose.onNodeWithText(Strings.commonDone()).performClick()
        advance(100)
        assertEquals(1, dismissed)
    }

    @Test
    fun timeoutFollowsAccessibilitySetting() {
        val manager = app.getSystemService(AccessibilityManager::class.java)
        val shadow = Shadows.shadowOf(manager)
        shadow.setInteractiveUiTimeout(30_000)
        val text = "计算器打开了。"
        val base = ResultCardPolicy.idleDismissMs(text)
        val recommended = recommendedResultCardTimeoutMs(app, base)
        assertEquals(30_000L, recommended)

        var dismissed = 0
        present(text) { dismissed++ }
        advance(base + 2_000)
        assertEquals("系统无障碍超时更长时未提前消失", 0, dismissed)
        advance(recommended - base)
        assertEquals("达到无障碍推荐时长后自动收起", 1, dismissed)
    }

    @Test
    fun screenMetricsRecomputeAcrossRotation() {
        val density = 3f
        val portrait =
            ResultCardHost.calculateResultCardMetrics(
                screenWidthPx = 1080,
                screenHeightPx = 2400,
                navigationBottomPx = 72,
                density = density,
            )
        assertEquals(WindowManager.LayoutParams.MATCH_PARENT, portrait.windowWidth)
        assertEquals(400.dp, portrait.maxHeight)
        assertEquals(24.dp, portrait.bottomInset)

        val landscape =
            ResultCardHost.calculateResultCardMetrics(
                screenWidthPx = 2400,
                screenHeightPx = 1080,
                navigationBottomPx = 0,
                density = density,
            )
        assertTrue("横屏宽屏时收窄为固定像素宽", landscape.windowWidth > 0)
        assertEquals(180.dp, landscape.maxHeight)
        assertEquals(0.dp, landscape.bottomInset)

        val backToPortrait =
            ResultCardHost.calculateResultCardMetrics(
                screenWidthPx = 1080,
                screenHeightPx = 2400,
                navigationBottomPx = 72,
                density = density,
            )
        assertEquals(portrait, backToPortrait)
    }

    /** 平台告警侧：卡片的内容跟着聊天记录；回到 Zeta、这个对话又开始一轮时卡片不再留。 */
    @Test
    fun runtimeDropsTheCard() {
        val runtime = Fixtures.readyRuntime(app)
        val conversations = runtime.conversations
        val alerts = runtime.platform.alerts
        conversations.foreground = false
        runtime.showChat(
            "打开计算器",
            listOf(UserItem("u1", "打开计算器"), AnswerItem("a1", "打开了。", streaming = false)),
        )
        val card = TurnResult(conversations.current, emptySet())
        assertEquals("打开了。", card.text)
        assertFalse(card.failed)
        assertTrue(alerts.keepsResultCard(card, locked = false))

        conversations.foreground = true
        assertFalse("回到 Zeta", alerts.keepsResultCard(card, locked = false))
        conversations.foreground = false

        conversations.current.core { it.copy(busy = true) }
        assertFalse("这个对话又开始一轮", alerts.keepsResultCard(card, locked = false))
        conversations.current.core { it.copy(busy = false) }

        // 出错提示比一轮结束晚一步进聊天列表：卡片跟着变成错误
        runtime.showChat(
            "打开计算器",
            listOf(
                UserItem("u1", "打开计算器"),
                AnswerItem("a1", "打开了。", streaming = false),
                NoticeItem("n1", "出错了：网络断开", error = true),
            ),
        )
        assertEquals("出错了：网络断开", card.text)
        assertTrue(card.failed)
    }

    /**
     * 一轮结束的真实路径（onTurnEnding → onTurnFinished）：这一轮用过手机、Zeta 不在前台、无障碍服务连着，就弹卡片，
     * 完成通知照发但归进不提醒的组（不响铃、不横幅）；没用手机的一轮不弹，通知照常提醒。
     */
    @Test
    fun turnEndOffersCardAndSilencesTheAlert() {
        val runtime = Fixtures.readyRuntime(app)
        val conversations = runtime.conversations
        val alerts = runtime.platform.alerts
        conversations.foreground = false
        Shadows.shadowOf(app).grantPermissions(Manifest.permission.POST_NOTIFICATIONS)
        val manager = app.getSystemService(NotificationManager::class.java)
        val notifications = Shadows.shadowOf(manager)
        val service =
            ZetaAccessibilityService::class.java.getDeclaredField("instance").apply {
                isAccessible = true
            }
        service.set(null, Robolectric.buildService(ZetaAccessibilityService::class.java).get())
        try {
            val conversation = conversations.current
            conversation.phone.force("engagedThisTurn", true)
            conversations.onTurnEnding(conversation, "已完成")
            // 真实顺序里，onTurnFinished 之前手机工具的这一轮状态已经清掉了
            conversation.phone.force("engagedThisTurn", false)
            conversations.onTurnFinished(conversation)
            val card = alerts.resultCard
            assertTrue("用过手机：弹卡片", card != null && card.conversation === conversation)
            val silent = notifications.allNotifications.single()
            assertEquals("silent", silent.group)
            assertEquals(Notification.GROUP_ALERT_SUMMARY, silent.groupAlertBehavior)

            alerts.dismissResultCard(card!!)
            manager.cancelAll()
            conversations.onTurnEnding(conversation, "已完成")
            conversations.onTurnFinished(conversation)
            assertEquals("没用手机：不弹", null, alerts.resultCard)
            val loud = notifications.allNotifications.single()
            assertEquals(null, loud.group)
            assertEquals(Notification.GROUP_ALERT_ALL, loud.groupAlertBehavior)
        } finally {
            service.set(null, null)
        }
    }

    private fun present(text: String, onOpen: () -> Unit = {}, onDismiss: () -> Unit) {
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme(darkTheme = false, windowBackdrop = false) {
                Box(Modifier.fillMaxSize(), contentAlignment = Alignment.BottomCenter) {
                    ResultCard(
                        title = "打开计算器",
                        text = text,
                        failed = false,
                        visible = true,
                        onDismiss = onDismiss,
                        onOpen = onOpen,
                        maxHeight = 408.dp,
                    )
                }
            }
        }
        advance(100)
    }

    /** 先让触摸之类改的状态落到界面上（快照变更经主线程的消息队列送达），再拨时钟。 */
    private fun advance(ms: Long) {
        compose.waitForIdle()
        compose.mainClock.advanceTimeBy(ms)
        compose.waitForIdle()
    }
}
