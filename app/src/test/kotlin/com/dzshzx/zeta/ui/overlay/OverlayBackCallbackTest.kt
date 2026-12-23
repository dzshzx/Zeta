package com.dzshzx.zeta.ui.overlay

import android.window.BackEvent
import com.dzshzx.zeta.RobolectricTests
import org.junit.Assert.assertEquals
import org.junit.Test
import org.junit.experimental.categories.Category
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

@RunWith(RobolectricTestRunner::class)
@Category(RobolectricTests::class)
@Config(sdk = [37])
class OverlayBackCallbackTest {
    @Test
    fun overlayBackAnimationCallbackForwardsProgressCancelAndInvoke() {
        val seen = mutableListOf<Float>()
        var cancels = 0
        var invokes = 0
        val callback =
            overlayBackAnimationCallback(
                onProgress = { seen += it },
                onCancel = { cancels++ },
                onBack = { invokes++ },
            )
        callback.onBackStarted(BackEvent(0f, 100f, 0.15f, BackEvent.EDGE_LEFT))
        callback.onBackProgressed(BackEvent(0f, 100f, 0.65f, BackEvent.EDGE_LEFT))
        callback.onBackCancelled()
        callback.onBackInvoked()
        assertEquals(listOf(0.15f, 0.65f), seen)
        assertEquals(1, cancels)
        assertEquals(1, invokes)
    }
}
