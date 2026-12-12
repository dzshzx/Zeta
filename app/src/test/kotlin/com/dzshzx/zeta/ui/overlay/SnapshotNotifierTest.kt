package com.dzshzx.zeta.ui.overlay

import android.os.Looper
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.snapshotFlow
import com.dzshzx.zeta.RobolectricTests
import kotlinx.coroutines.MainScope
import kotlinx.coroutines.cancel
import kotlinx.coroutines.launch
import org.junit.Assert.assertEquals
import org.junit.Test
import org.junit.experimental.categories.Category
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config

@RunWith(RobolectricTestRunner::class)
@Category(RobolectricTests::class)
@Config(sdk = [37])
class SnapshotNotifierTest {
    @Test
    fun writesOutsideCompositionReachSnapshotFlow() {
        val state = mutableIntStateOf(0)
        val seen = mutableListOf<Int>()
        val scope = MainScope()
        try {
            SnapshotNotifier.ensureStarted()
            SnapshotNotifier.ensureStarted()
            scope.launch { snapshotFlow { state.intValue }.collect { seen += it } }
            shadowOf(Looper.getMainLooper()).idle()
            assertEquals(listOf(0), seen)

            state.intValue = 1
            shadowOf(Looper.getMainLooper()).idle()
            assertEquals(listOf(0, 1), seen)

            state.intValue = 2
            state.intValue = 3
            shadowOf(Looper.getMainLooper()).idle()
            assertEquals(listOf(0, 1, 3), seen)

            // 排上的通知被丢掉（Robolectric 每个用例结束清空主线程队列，上个用例留下的就这样没了）以后，再写还能排上新的
            state.intValue = 4
            shadowOf(Looper.getMainLooper().queue).reset()
            state.intValue = 5
            shadowOf(Looper.getMainLooper()).idle()
            assertEquals(listOf(0, 1, 3, 5), seen)
        } finally {
            scope.cancel()
        }
    }
}
