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

/**
 * 进程里还没有任何界面时（定时任务、通知触发把被杀的 Zeta 拉起来在后台跑一轮），悬浮层的 snapshotFlow 靠 [SnapshotNotifier] 收到 hub
 * 状态的变化：在组合之外写的状态，挂上以后在主线程上发出通知，一阵写入只发一次也都带上，排上的通知被丢掉以后还能再排上。悬浮窗口在冷进程里真的挂出来由 devicetest 的
 * OverlaysColdTest 在模拟器上核对。
 *
 * 同一个测试进程里别的用例画过界面时 Compose 自己的 GlobalSnapshotManager 也在发通知，这个用例单独跑才分得出是不是靠它（变异测试这样跑）。
 */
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

            // 一阵写入：通知发出前再来的都由那一次带上，收到的是最后的值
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
