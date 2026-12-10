package com.dzshzx.zeta.ui.components

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.width
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.layout.onGloballyPositioned
import androidx.compose.ui.layout.positionInRoot
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performTouchInput
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.app.ZetaTheme
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

/** 验证侧栏拖动半途被禁用时自动回弹回锚点，不会永久卡在半开位置。 */
class ConversationSidePaneDragDisableTest : ComposeUiTest() {
    @Test
    fun disablingDragMidGestureSettlesBackToClosedAnchor() {
        var backEnabled by mutableStateOf(true)
        var latestRevealed by mutableStateOf(false)
        var chatLeftPx by mutableFloatStateOf(0f)
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme(darkTheme = false, windowBackdrop = false) {
                ConversationSidePaneScaffold(
                    visible = false,
                    backHandlerEnabled = backEnabled,
                    onOpen = {},
                    onDismiss = {},
                    pane = { width, isRevealed, modifier ->
                        latestRevealed = isRevealed
                        Box(modifier.width(width).fillMaxSize())
                    },
                    content = {
                        Box(
                            Modifier.fillMaxSize().onGloballyPositioned {
                                chatLeftPx = it.positionInRoot().x
                            },
                        )
                    },
                )
            }
        }
        advanceUi(300)

        assertTrue("初始关闭时聊天舞台应在左缘 (chatLeftPx=$chatLeftPx)", chatLeftPx < 0.5f)

        // 按住向右拖出不到 50% 且不松手，此时聊天舞台已经偏离左缘
        compose.onRoot().performTouchInput {
            down(Offset(40f, center.y))
            moveBy(Offset(24f, 0f))
            moveBy(Offset(80f, 0f))
        }
        compose.mainClock.advanceTimeByFrame()
        compose.waitForIdle()

        val midDragLeft = chatLeftPx
        assertTrue("半途拖动时聊天舞台应已偏离左缘 (midDragLeft=$midDragLeft)", midDragLeft > 10f)

        // 半途禁用拖动（例如弹出覆盖层导致 backHandlerEnabled 变 false），随后松手
        backEnabled = false
        compose.mainClock.advanceTimeByFrame()
        compose.onRoot().performTouchInput { up() }
        advanceUi(800)

        assertTrue(
            "禁用拖动后应回弹到关闭锚点 (chatLeftPx=$chatLeftPx, midDragLeft=$midDragLeft)",
            chatLeftPx < 0.5f,
        )
        assertFalse("回弹后侧栏不应保持露出状态", latestRevealed)
    }
}
