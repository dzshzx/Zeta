package com.dzshzx.zeta.ui.chat

import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.input.nestedscroll.NestedScrollSource
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.Velocity
import kotlinx.coroutines.runBlocking
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

/** 纯 JVM 校验 [SwipeKeyboard] 门面开关、重置取消与撞底余速阻尼契约。 */
class SwipeKeyboardTest {
    private class StubHost(var visible: Boolean = false) : ImeAnimationHost {
        var requests = 0
        var cancelled = 0

        override fun isImeVisible(): Boolean = visible

        override fun requestControl(
            onReady: (ImeInsetController) -> Unit,
            onFinished: (ImeInsetController) -> Unit,
            onCancelled: (ImeInsetController?) -> Unit,
        ): ImeControlCancellation {
            requests++
            return ImeControlCancellation { cancelled++ }
        }
    }

    @Test
    fun disabledSwipeKeyboardIgnoresScrollAndFling() = runBlocking {
        val host = StubHost(visible = true)
        val swipe =
            SwipeKeyboard(
                SafeImeNestedScrollConnection(
                    host = host,
                    density = Density(3f),
                    pullUpActivatePx = 96f,
                    fallbackOpenPx = 168f,
                ),
            )
        swipe.enabled = false
        assertEquals(Offset.Zero, swipe.onPreScroll(Offset(0f, 100f), NestedScrollSource.UserInput))
        assertEquals(0, host.requests)

        host.visible = false
        assertEquals(
            Offset.Zero,
            swipe.onPostScroll(Offset.Zero, Offset(0f, -200f), NestedScrollSource.UserInput),
        )
        assertEquals(Velocity.Zero, swipe.onPostFling(Velocity.Zero, Velocity(0f, -1000f)))
        assertEquals(0, host.requests)
    }

    @Test
    fun resetCancelsPendingControlAndPostFlingDampensBottomImpact() = runBlocking {
        val host = StubHost(visible = true)
        val swipe =
            SwipeKeyboard(
                SafeImeNestedScrollConnection(
                    host = host,
                    density = Density(3f),
                    pullUpActivatePx = 96f,
                    fallbackOpenPx = 168f,
                ),
            )
        swipe.onPreScroll(Offset(0f, 50f), NestedScrollSource.UserInput)
        assertTrue(swipe.connection.hasActiveController)

        swipe.reset()
        assertFalse(swipe.connection.hasActiveController)
        assertEquals(1, host.cancelled)

        host.visible = false
        assertEquals(
            Velocity(0f, -1000f * 0.70f),
            swipe.onPostFling(Velocity(0f, -400f), Velocity(0f, -1000f)),
        )
        assertEquals(Velocity.Zero, swipe.onPostFling(Velocity.Zero, Velocity(0f, 900f)))
    }
}
