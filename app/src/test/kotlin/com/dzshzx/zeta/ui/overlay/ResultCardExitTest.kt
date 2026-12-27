package com.dzshzx.zeta.ui.overlay

import android.animation.ValueAnimator
import android.os.Looper
import android.view.WindowManager
import android.view.inspector.WindowInspector
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.semantics.SemanticsActions
import androidx.compose.ui.test.getUnclippedBoundsInRoot
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performSemanticsAction
import androidx.compose.ui.test.performTouchInput
import androidx.compose.ui.test.swipeDown
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.AnswerItem
import com.dzshzx.zeta.core.UserItem
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.phone.ZetaAccessibilityService
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.Fixtures
import com.dzshzx.zeta.ui.Fixtures.showChat
import com.dzshzx.zeta.ui.app.ZetaTheme
import java.time.Duration
import kotlin.math.abs
import org.junit.Assert.assertEquals
import org.junit.Assert.assertSame
import org.junit.Assert.assertTrue
import org.junit.Test
import org.robolectric.Robolectric
import org.robolectric.Shadows

class ResultCardExitTest : ComposeUiTest(motionScale = 1f) {
    @Test
    fun allButtonsBlockedByPointerSwallowAndGuardDuringExternalExit() {
        var visible by mutableStateOf(true)
        var dismissed = 0
        var openedChat = 0
        var openedScreen = 0
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme(darkTheme = false) {
                Box(Modifier.fillMaxSize(), contentAlignment = Alignment.BottomCenter) {
                    ResultCard(
                        title = "打开设置",
                        text = "已打开设置页面。",
                        failed = false,
                        visible = visible,
                        onDismiss = { dismissed++ },
                        onOpen = { openedChat++ },
                        hasVirtualScreen = true,
                        onOpenScreen = { openedScreen++ },
                        maxHeight = 408.dp,
                    )
                }
            }
        }
        advance(600)

        visible = false
        advance(16)
        compose.onNodeWithText(Strings.overlayPhaseFinished()).assertExists()

        // 退场期触摸点击被 Initial 阶段 swallowAll 吞噬
        compose.onNodeWithText(Strings.commonDone()).performClick()
        compose.onNodeWithText(Strings.overlayOpenScreen()).performClick()
        compose.onNodeWithText(Strings.overlayBackToConversation()).performClick()
        advance(16)

        // 退场期无障碍直接触发 OnClick 同样被 !shown 守卫拦截
        compose
            .onNodeWithText(Strings.commonDone())
            .performSemanticsAction(SemanticsActions.OnClick)
        compose
            .onNodeWithText(Strings.overlayOpenScreen())
            .performSemanticsAction(SemanticsActions.OnClick)
        compose
            .onNodeWithText(Strings.overlayBackToConversation())
            .performSemanticsAction(SemanticsActions.OnClick)
        advance(16)

        assertEquals("退场期完成按钮不得触发 onDismiss", 0, dismissed)
        assertEquals("退场期顶栏回到对话按钮不得触发 onOpen", 0, openedChat)
        assertEquals("退场期打开画面按钮不得触发 onOpenScreen", 0, openedScreen)
    }

    @Test
    fun internalDismissBlocksDuplicateButtonClicksDuringExit() {
        var dismissed = 0
        var openedChat = 0
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme(darkTheme = false) {
                Box(Modifier.fillMaxSize(), contentAlignment = Alignment.BottomCenter) {
                    ResultCard(
                        title = "打开计算器",
                        text = "计算器打开了。",
                        failed = false,
                        visible = true,
                        onDismiss = { dismissed++ },
                        onOpen = { openedChat++ },
                        maxHeight = 408.dp,
                    )
                }
            }
        }
        advance(600)

        compose.onNodeWithText(Strings.commonDone()).performClick()
        advance(16)
        assertEquals(1, dismissed)

        compose.onNodeWithText(Strings.overlayBackToConversation()).performClick()
        compose.onNodeWithText(Strings.commonDone()).performClick()
        compose
            .onNodeWithText(Strings.overlayBackToConversation())
            .performSemanticsAction(SemanticsActions.OnClick)
        compose
            .onNodeWithText(Strings.commonDone())
            .performSemanticsAction(SemanticsActions.OnClick)
        advance(16)

        assertEquals("点完成后退场期内不得再触发回到对话", 0, openedChat)
        assertEquals("退场期内不得重复触发 onDismiss", 1, dismissed)
    }

    @Test
    fun dragDisabledAndSwallowedDuringExit() {
        var visible by mutableStateOf(true)
        var dismissed = 0
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme(darkTheme = false) {
                Box(Modifier.fillMaxSize(), contentAlignment = Alignment.BottomCenter) {
                    ResultCard(
                        title = "打开计算器",
                        text = "计算器打开了。",
                        failed = false,
                        visible = visible,
                        onDismiss = { dismissed++ },
                        onOpen = {},
                        maxHeight = 408.dp,
                    )
                }
            }
        }
        advance(600)
        val restTop =
            compose.onNodeWithText(Strings.overlayPhaseFinished()).getUnclippedBoundsInRoot().top

        visible = false
        advance(16)
        compose.onNodeWithText(Strings.overlayPhaseFinished()).performTouchInput {
            swipeDown(startY = centerY, endY = centerY + 240.dp.toPx(), durationMillis = 80)
        }
        advance(16)
        assertEquals("退场期下拉拖拽应被禁用并吞噬，不得触发 onDismiss", 0, dismissed)

        visible = true
        advance(600)
        val reopenedTop =
            compose.onNodeWithText(Strings.overlayPhaseFinished()).getUnclippedBoundsInRoot().top
        assertTrue(
            "退场期拖拽后复显应回到原稳态位置：restTop=$restTop reopenedTop=$reopenedTop",
            abs(reopenedTop.value - restTop.value) <= 1f,
        )

        compose.onNodeWithText(Strings.overlayPhaseFinished()).performTouchInput {
            swipeDown(startY = centerY, endY = centerY + 240.dp.toPx(), durationMillis = 150)
        }
        advance(16)
        assertEquals("复显后正常下拉拖拽仍可关闭", 1, dismissed)
    }

    @Test
    fun reopeningMidExitResetsLeavingAndCardOffset() {
        var visible by mutableStateOf(true)
        var dismissed = 0
        var opened = 0
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme(darkTheme = false) {
                Box(Modifier.fillMaxSize(), contentAlignment = Alignment.BottomCenter) {
                    ResultCard(
                        title = "打开计算器",
                        text = "计算器打开了。",
                        failed = false,
                        visible = visible,
                        onDismiss = {
                            dismissed++
                            visible = false
                        },
                        onOpen = { opened++ },
                        maxHeight = 408.dp,
                    )
                }
            }
        }
        advance(600)
        val restTop =
            compose.onNodeWithText(Strings.overlayPhaseFinished()).getUnclippedBoundsInRoot().top

        // 下拉超过阈值触发内部 dismiss（leaving = true 且 card.offset > 0）
        compose.onNodeWithText(Strings.overlayPhaseFinished()).performTouchInput {
            swipeDown(startY = centerY, endY = centerY + 240.dp.toPx(), durationMillis = 150)
        }
        advance(16)
        assertEquals(1, dismissed)
        compose.onNodeWithText(Strings.overlayPhaseFinished()).assertExists()

        // 退场途中复显：LaunchedEffect(visible) 须复位 leaving = false 与 card.reset()
        visible = true
        advance(600)
        compose.onNodeWithText(Strings.overlayPhaseFinished()).assertExists()
        val reopenedTop =
            compose.onNodeWithText(Strings.overlayPhaseFinished()).getUnclippedBoundsInRoot().top
        assertTrue(
            "复显后 card.offset 必须复位回 0：restTop=$restTop reopenedTop=$reopenedTop",
            abs(reopenedTop.value - restTop.value) <= 1f,
        )

        compose.onNodeWithText(Strings.overlayBackToConversation()).performClick()
        advance(16)
        assertEquals("复显复位 leaving 后按钮必须恢复可点", 1, opened)
        assertEquals("复显后再次操作应正常触发 onDismiss", 2, dismissed)
    }

    @Test
    fun resultCardTouchableFlagsToggleWithoutBreakingNonFocusableInvariant() {
        val base = ResultCardHost.windowParams().flags
        assertEquals(0, base and WindowManager.LayoutParams.FLAG_NOT_TOUCHABLE)
        assertTrue(OverlayWindowPolicy.isResultCardNonFocusable(base))

        val exiting = ResultCardHost.resultCardTouchableFlags(base, touchable = false)
        assertTrue((exiting and WindowManager.LayoutParams.FLAG_NOT_TOUCHABLE) != 0)
        assertTrue(OverlayWindowPolicy.isResultCardNonFocusable(exiting))

        val restored = ResultCardHost.resultCardTouchableFlags(exiting, touchable = true)
        assertEquals(0, restored and WindowManager.LayoutParams.FLAG_NOT_TOUCHABLE)
        assertTrue(OverlayWindowPolicy.isResultCardNonFocusable(restored))
    }

    @Test
    fun resultCardHostSetsNotTouchableOnExitAndClearsWhenReusingWindow() {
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
        val setDurationScale =
            ValueAnimator::class.java.getMethod("setDurationScale", Float::class.javaPrimitiveType)
        field.set(null, service)
        setDurationScale.invoke(null, 1f)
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
            settleOverlayMotion()

            val attached = resultCardWindows().single()
            val shownFlags = (attached.layoutParams as WindowManager.LayoutParams).flags
            assertEquals(
                "首次展示结果卡窗口时不得置 FLAG_NOT_TOUCHABLE",
                0,
                shownFlags and WindowManager.LayoutParams.FLAG_NOT_TOUCHABLE,
            )
            assertTrue(OverlayWindowPolicy.isResultCardNonFocusable(shownFlags))

            // 触发退场：窗口保持挂载等待动画收尾，同时立刻置 FLAG_NOT_TOUCHABLE 放行下方触摸
            val firstCard = checkNotNull(runtime.platform.alerts.resultCard)
            runtime.platform.alerts.dismissResultCard(firstCard)
            Shadows.shadowOf(Looper.getMainLooper()).idleFor(Duration.ofMillis(16))

            val exiting = resultCardWindows().single()
            assertSame("退场收尾前应保持同一结果卡窗口挂载", attached, exiting)
            val exitingFlags = (exiting.layoutParams as WindowManager.LayoutParams).flags
            assertTrue(
                "退场期间必须置 FLAG_NOT_TOUCHABLE",
                (exitingFlags and WindowManager.LayoutParams.FLAG_NOT_TOUCHABLE) != 0,
            )
            assertTrue(OverlayWindowPolicy.isResultCardNonFocusable(exitingFlags))

            // 退场收尾前再次展示：show() 复用旧窗口并清除 FLAG_NOT_TOUCHABLE + update()
            conversation.phone.engage()
            awaitUi { conversation.phone.engagedThisTurn }
            conversations.onTurnEnding(conversation, "再次完成")
            conversation.phone.onTurnEnded()
            awaitUi { !conversation.phone.engagedThisTurn }
            conversations.onTurnFinished(conversation)
            Shadows.shadowOf(Looper.getMainLooper()).idleFor(Duration.ofMillis(16))

            val reused = resultCardWindows().single()
            assertSame("退场期内复显应复用既有窗口", attached, reused)
            val reusedFlags = (reused.layoutParams as WindowManager.LayoutParams).flags
            assertEquals(
                "show() 复用窗口时必须清除 FLAG_NOT_TOUCHABLE",
                0,
                reusedFlags and WindowManager.LayoutParams.FLAG_NOT_TOUCHABLE,
            )
            assertTrue(OverlayWindowPolicy.isResultCardNonFocusable(reusedFlags))

            // 再次退场并等动画完整收尾后应移除窗口
            val secondCard = checkNotNull(runtime.platform.alerts.resultCard)
            runtime.platform.alerts.dismissResultCard(secondCard)
            settleOverlayMotion()
            assertTrue("退场动画收尾后应移除结果卡窗口", resultCardWindows().isEmpty())
        } finally {
            ResultCardHost.detach()
            setDurationScale.invoke(null, 0f)
            field.set(null, null)
        }
    }

    private fun resultCardWindows() =
        WindowInspector.getGlobalWindowViews().filter {
            (it.layoutParams as? WindowManager.LayoutParams)?.title == ResultCardHost.WINDOW_TITLE
        }

    private fun settleOverlayMotion() {
        repeat(12) {
            Shadows.shadowOf(Looper.getMainLooper()).idleFor(Duration.ofMillis(60))
            advanceUi(60)
        }
    }

    private fun advance(ms: Long) {
        compose.waitForIdle()
        compose.mainClock.advanceTimeBy(ms)
        compose.waitForIdle()
    }
}
