package com.dzshzx.zeta.ui.chat

import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.input.nestedscroll.NestedScrollSource
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.Velocity
import kotlinx.coroutines.CoroutineStart
import kotlinx.coroutines.async
import kotlinx.coroutines.launch
import kotlinx.coroutines.runBlocking
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

/**
 * 纯 JVM 验证 [SafeImeNestedScrollConnection] 的生命周期与防二次 resume 契约，覆盖 Android 17 / HyperOS 4.0 上
 * `dispose()` 先于 `onReady()`、重复回调 `onReady()` 及协程中途取消等真机崩溃路径。
 */
class SafeImeNestedScrollTest {
    private class FakeController(
        override val hiddenBottom: Int = 0,
        override val shownBottom: Int = 800,
        initialBottom: Int = 800,
    ) : ImeInsetController {
        override var currentBottom: Int = initialBottom
        override var isReady: Boolean = true
        var finishedShown: Boolean? = null
        var finishCount: Int = 0

        override fun setBottom(bottom: Int) {
            if (!isReady) return
            currentBottom = bottom
        }

        override fun finish(shown: Boolean) {
            if (!isReady) return
            finishCount++
            finishedShown = shown
            isReady = false
        }
    }

    private class PendingRequest(
        val onReady: (ImeInsetController) -> Unit,
        val onFinished: (ImeInsetController) -> Unit,
        val onCancelled: (ImeInsetController?) -> Unit,
    ) {
        var cancelled: Boolean = false
    }

    private class FakeHost(var imeVisible: Boolean = true) : ImeAnimationHost {
        val requests = ArrayList<PendingRequest>()

        override fun isImeVisible(): Boolean = imeVisible

        override fun requestControl(
            onReady: (ImeInsetController) -> Unit,
            onFinished: (ImeInsetController) -> Unit,
            onCancelled: (ImeInsetController?) -> Unit,
        ): ImeControlCancellation {
            val req = PendingRequest(onReady, onFinished, onCancelled)
            requests += req
            return ImeControlCancellation { req.cancelled = true }
        }
    }

    @Test
    fun lateOnReadyAfterDisposeDoesNotThrowAlreadyResumedAndFinishesController() = runBlocking {
        val host = FakeHost(imeVisible = true)
        val conn = SafeImeNestedScrollConnection(host, Density(3f))

        // 模拟下拉松手进入 onPreFling 挂起等待 onPreDraw -> onReady
        val flingResult =
            async(start = CoroutineStart.UNDISPATCHED) { conn.onPreFling(Velocity(0f, 1200f)) }
        assertEquals("应发起一次控制请求", 1, host.requests.size)
        val req = host.requests.single()

        // 在 onReady 到达前卸载修饰符（等价于 imeDismissArmed 翻假或退页）
        conn.dispose()
        assertTrue("dispose 应主动取消在途 CancellationSignal", req.cancelled)
        assertEquals("挂起的 fling 应安全退出并返回零速度", Velocity.Zero, flingResult.await())

        // 模拟 Android 17 ViewRootInsetsControllerHost$1.onPreDraw 在下一帧仍补发 onReady
        val lateController = FakeController(initialBottom = 800)
        req.onReady(lateController)
        assertFalse("迟到的控制器应被立即收尾不泄漏", lateController.isReady)
        assertEquals(1, lateController.finishCount)
        assertEquals(true, lateController.finishedShown)

        // 再次重复回调 onReady / onCancelled 亦不得抛 Already resumed
        req.onReady(lateController)
        req.onCancelled(lateController)
    }

    @Test
    fun duplicateOnReadyAndCancelMidAwaitNeverCrash() = runBlocking {
        val host = FakeHost(imeVisible = true)
        val conn = SafeImeNestedScrollConnection(host, Density(3f))

        // 协程在等待 onReady 时被中途取消，随后系统回调 onReady 两次
        val flingJob =
            launch(start = CoroutineStart.UNDISPATCHED) { conn.onPreFling(Velocity(0f, 900f)) }
        assertEquals(1, host.requests.size)
        val req = host.requests.single()
        flingJob.cancel()

        val controller = FakeController(initialBottom = 800)
        req.onReady(controller)
        req.onReady(controller)
        assertTrue("未 dispose 时控制器仍可供后续拖动接管", controller.isReady)

        // 后续继续下拉可正常驱动同一控制器
        val consumed = conn.onPreScroll(Offset(0f, 150f), NestedScrollSource.UserInput)
        assertEquals(150f, consumed.y, 0.01f)
        assertEquals(650, controller.currentBottom)

        // 反向拖动（未松手回推）由 onPostScroll 接管回升
        val backUp = conn.onPostScroll(Offset.Zero, Offset(0f, -50f), NestedScrollSource.UserInput)
        assertEquals(-50f, backUp.y, 0.01f)
        assertEquals(700, controller.currentBottom)

        // 结束前先收尾
        conn.dispose()
        assertFalse(controller.isReady)
    }

    @Test
    fun pullDownAndScrollToBoundaryReleasesScrollBackToList() {
        val host = FakeHost(imeVisible = true)
        val conn = SafeImeNestedScrollConnection(host, Density(3f))

        // 首帧请求控制并消费位移
        val first = conn.onPreScroll(Offset(0f, 100f), NestedScrollSource.UserInput)
        assertEquals(100f, first.y, 0.01f)
        assertEquals(1, host.requests.size)

        val controller = FakeController(hiddenBottom = 0, shownBottom = 800, initialBottom = 800)
        host.requests.single().onReady(controller)

        // 拖动 800px 贴到底部隐藏位
        val down = conn.onPreScroll(Offset(0f, 800f), NestedScrollSource.UserInput)
        assertEquals(800f, down.y, 0.01f)
        assertEquals(0, controller.currentBottom)

        // 已达隐藏位后再往下拉，应返回 Offset.Zero 放行给 LazyColumn 滚动
        val overflow = conn.onPreScroll(Offset(0f, 60f), NestedScrollSource.UserInput)
        assertEquals(Offset.Zero, overflow)
    }
}
