package com.dzshzx.zeta.ui.overlay

import android.os.Looper
import android.view.View
import android.view.WindowManager
import android.view.inspector.WindowInspector
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.platform.WindowInfo
import com.dzshzx.zeta.ui.ComposeUiTest
import java.time.Duration
import org.robolectric.Shadows.shadowOf

internal class FakeWindowInfo(initialFocused: Boolean = true) : WindowInfo {
    override var isWindowFocused by mutableStateOf(initialFocused)
}

internal fun ComposeUiTest.settleOverlayMotion() {
    repeat(12) {
        shadowOf(Looper.getMainLooper()).idleFor(Duration.ofMillis(60))
        compose.mainClock.advanceTimeBy(60)
        shadowOf(Looper.getMainLooper()).idle()
    }
}

internal fun overlayWindows(title: String): List<View> =
    WindowInspector.getGlobalWindowViews().filter {
        (it.layoutParams as? WindowManager.LayoutParams)?.title == title
    }
