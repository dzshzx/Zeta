package com.dzshzx.zeta.ui.overlay

import android.Manifest
import android.app.Notification
import android.app.NotificationManager
import android.os.Looper
import android.view.WindowManager
import android.view.accessibility.AccessibilityManager
import android.view.inspector.WindowInspector
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.test.hasScrollToIndexAction
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollToIndex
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
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.Fixtures
import com.dzshzx.zeta.ui.Fixtures.showChat
import com.dzshzx.zeta.ui.app.ZetaTheme
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test
import org.robolectric.Robolectric
import org.robolectric.Shadows

class ResultCardTest : ComposeUiTest() {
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
    fun virtualScreenAliveShowsOpenScreenPrimaryAndHeaderBackToChat() {
        var dismissed = 0
        var openedChat = 0
        var openedScreen = 0
        present(
            text = "已打开设置页面。",
            hasVirtualScreen = true,
            onOpen = { openedChat++ },
            onOpenScreen = { openedScreen++ },
        ) {
            dismissed++
        }
        compose.onNodeWithText(Strings.commonDone()).assertExists()
        compose.onNodeWithText(Strings.overlayOpenScreen()).assertExists()
        compose.onNodeWithText(Strings.overlayBackToConversation()).assertExists()

        compose.onNodeWithText(Strings.overlayOpenScreen()).performClick()
        advance(100)
        assertEquals("点主按钮「打开画面」移至主屏", 1, openedScreen)
        assertEquals(0, openedChat)
        assertEquals("打开画面后自动关闭卡片", 1, dismissed)
    }

    @Test
    fun virtualScreenAliveTopBarStillReturnsToConversation() {
        var dismissed = 0
        var openedChat = 0
        var openedScreen = 0
        present(
            text = "已打开设置页面。",
            hasVirtualScreen = true,
            onOpen = { openedChat++ },
            onOpenScreen = { openedScreen++ },
        ) {
            dismissed++
        }
        compose.onNodeWithText(Strings.overlayBackToConversation()).performClick()
        advance(100)
        assertEquals("点顶栏仍可回到对话", 1, openedChat)
        assertEquals(0, openedScreen)
        assertEquals("回到对话后关闭卡片", 1, dismissed)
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
    fun longMarkdownScrollsAndStillSupportsSwipeDownDismiss() {
        var dismissed = 0
        val longMarkdown = (1..60).joinToString("\n\n") { "### 段落 $it\n\n这是第 $it 段结果说明。" }
        present(longMarkdown) { dismissed++ }
        awaitUi(5_000) {
            compose.onAllNodesWithText("段落 1", substring = true).fetchSemanticsNodes().isNotEmpty()
        }
        compose.onNodeWithText("段落 60", substring = true).assertDoesNotExist()
        compose.onNode(hasScrollToIndexAction()).performScrollToIndex(119)
        advance(100)
        compose.onNodeWithText("段落 60", substring = true).assertExists()
        assertEquals("滚动正文不应触发关闭", 0, dismissed)

        compose.onNodeWithText(Strings.overlayPhaseFinished()).performTouchInput {
            swipeDown(startY = centerY, endY = centerY + 240.dp.toPx(), durationMillis = 300)
        }
        advance(500)
        assertEquals("下拉卡片仍应正常关闭", 1, dismissed)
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

    @Test
    fun resultCardHostRestoresFlagNotFocusableOnAttachedWindow() {
        val params = ResultCardHost.windowParams()
        assertTrue(
            "ResultCardHost 窗口参数必须保留 FLAG_NOT_FOCUSABLE",
            OverlayWindowPolicy.isResultCardNonFocusable(params.flags),
        )

        val runtime = Fixtures.readyRuntime(app)
        val conversations = runtime.conversations
        conversations.foreground = false
        runtime.showChat(
            "打开计算器",
            listOf(UserItem("u1", "打开计算器"), AnswerItem("a1", "打开了。", streaming = false)),
        )
        val service = Robolectric.buildService(ZetaAccessibilityService::class.java).get()
        val field =
            ZetaAccessibilityService::class.java.getDeclaredField("instance").apply {
                isAccessible = true
            }
        field.set(null, service)
        SnapshotNotifier.ensureStarted()
        ResultCardHost.attach(service)
        try {
            val conversation = conversations.current
            conversation.phone.engage()
            awaitUi { conversation.phone.engagedThisTurn }
            conversations.onTurnEnding(conversation, "已完成")
            conversation.phone.onTurnEnded()
            awaitUi { !conversation.phone.engagedThisTurn }
            conversations.onTurnFinished(conversation)
            Shadows.shadowOf(Looper.getMainLooper()).idle()
            advanceUi(100)

            val attached =
                WindowInspector.getGlobalWindowViews().single {
                    (it.layoutParams as? WindowManager.LayoutParams)?.title ==
                        ResultCardHost.WINDOW_TITLE
                }
            val flags = (attached.layoutParams as WindowManager.LayoutParams).flags
            assertTrue(
                "已挂载的 ZetaResultCard 必须带 FLAG_NOT_FOCUSABLE 防夺焦点",
                (flags and WindowManager.LayoutParams.FLAG_NOT_FOCUSABLE) != 0,
            )
            assertEquals(
                "已挂载的 ZetaResultCard 不得带 FLAG_ALT_FOCUSABLE_IM",
                0,
                flags and WindowManager.LayoutParams.FLAG_ALT_FOCUSABLE_IM,
            )
        } finally {
            ResultCardHost.detach()
            field.set(null, null)
        }
    }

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
            conversation.phone.engage()
            awaitUi { conversation.phone.engagedThisTurn }
            conversations.onTurnEnding(conversation, "已完成")
            conversation.phone.onTurnEnded()
            awaitUi { !conversation.phone.engagedThisTurn }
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

    private fun present(
        text: String,
        hasVirtualScreen: Boolean = false,
        onOpen: () -> Unit = {},
        onOpenScreen: () -> Unit = {},
        onDismiss: () -> Unit,
    ) {
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme(darkTheme = false) {
                Box(Modifier.fillMaxSize(), contentAlignment = Alignment.BottomCenter) {
                    ResultCard(
                        title = "打开计算器",
                        text = text,
                        failed = false,
                        visible = true,
                        onDismiss = onDismiss,
                        onOpen = onOpen,
                        hasVirtualScreen = hasVirtualScreen,
                        onOpenScreen = onOpenScreen,
                        maxHeight = 408.dp,
                    )
                }
            }
        }
        advance(100)
    }

    private fun advance(ms: Long) {
        compose.waitForIdle()
        compose.mainClock.advanceTimeBy(ms)
        compose.waitForIdle()
    }
}
