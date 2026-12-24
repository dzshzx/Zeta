package com.dzshzx.zeta.ui.chat

import androidx.compose.animation.core.tween
import androidx.compose.runtime.MonotonicFrameClock
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.input.nestedscroll.NestedScrollSource
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.Velocity
import kotlinx.coroutines.async
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.withContext
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

internal data class ImeControlRequest(
    val onReady: (ImeInsetController) -> Unit,
    val onFinished: (ImeInsetController) -> Unit,
    val onCancelled: (ImeInsetController?) -> Unit,
    var signalCancelled: Boolean = false,
)

internal class FakeImeAnimationHost(var visible: Boolean = true) : ImeAnimationHost {
    val requests = mutableListOf<ImeControlRequest>()
    val cancelledCount: Int
        get() = requests.count { it.signalCancelled }

    override fun isImeVisible(): Boolean = visible

    override fun requestControl(
        onReady: (ImeInsetController) -> Unit,
        onFinished: (ImeInsetController) -> Unit,
        onCancelled: (ImeInsetController?) -> Unit,
    ): ImeControlCancellation {
        val req = ImeControlRequest(onReady, onFinished, onCancelled)
        requests += req
        return ImeControlCancellation { req.signalCancelled = true }
    }
}

/** 纯 JVM 校验 [SafeImeNestedScrollConnection] 的双向 1:1 跟手、无过冲落位、降级兜底与防二次 resume 契约。 */
class SafeImeNestedScrollTest {
    private class FakeController(
        override val hiddenBottom: Int = 0,
        override val shownBottom: Int = 900,
        initialBottom: Int = shownBottom,
    ) : ImeInsetController {
        override var currentBottom: Int = initialBottom
        override var isReady: Boolean = true
        val history = mutableListOf<Int>()
        val finishCalls = mutableListOf<Boolean>()

        override fun setBottom(bottom: Int) {
            currentBottom = bottom
            history += bottom
        }

        override fun finish(shown: Boolean) {
            isReady = false
            finishCalls += shown
        }
    }

    private val steppingClock =
        object : MonotonicFrameClock {
            private var nowNs = 0L

            override suspend fun <R> withFrameNanos(onFrame: (frameTimeNanos: Long) -> R): R {
                nowNs += 16_000_000L
                return onFrame(nowNs)
            }
        }

    @Test
    fun disposeBeforeLateOnReadyNeverDoubleResumesContinuation() = runBlocking {
        val host = FakeImeAnimationHost(visible = true)
        val conn = SafeImeNestedScrollConnection(host, Density(3f))

        conn.onPreScroll(Offset(0f, 40f), NestedScrollSource.UserInput)
        val flingDeferred = async { conn.onPreFling(Velocity(0f, 800f)) }
        kotlinx.coroutines.yield()

        assertEquals(1, host.requests.size)
        conn.dispose()
        assertTrue("dispose 必须取消仍在等待的 CancellationSignal", host.requests[0].signalCancelled)

        val lateController = FakeController(initialBottom = 900)
        // 复现 Android 17 ViewRootInsetsControllerHost.onPreDraw 迟到回调 onReady：绝不得二次 resume 崩溃
        host.requests[0].onReady(lateController)
        assertEquals(listOf(true), lateController.finishCalls)
        assertEquals(Velocity.Zero, flingDeferred.await())
    }

    @Test
    fun pendingDeltaAppliedOnReadyAndBidirectionalScrubPassesExactRemainder() {
        val host = FakeImeAnimationHost(visible = true)
        var openingStarts = 0
        val conn =
            SafeImeNestedScrollConnection(
                host = host,
                density = Density(3f),
                onOpeningStart = { openingStarts++ },
            )

        // 等 onReady 期间的两次下拉位移必须累计，就绪首帧立即同步到键盘高度，零空拉卡顿
        assertEquals(40f, conn.onPreScroll(Offset(0f, 40f), NestedScrollSource.UserInput).y, 0.01f)
        assertEquals(60f, conn.onPreScroll(Offset(0f, 60f), NestedScrollSource.UserInput).y, 0.01f)
        val controller = FakeController(hiddenBottom = 0, shownBottom = 900, initialBottom = 900)
        host.requests[0].onReady(controller)
        assertEquals(800, controller.currentBottom)

        // 中途反向手指上推（当前 800 距顶 900 只剩 100px）：在 onPreScroll 直接 1:1 升回、仅消费用掉的 100px 并触发跟底回呼
        assertEquals(
            -100f,
            conn.onPreScroll(Offset(0f, -200f), NestedScrollSource.UserInput).y,
            0.01f,
        )
        assertEquals(900, controller.currentBottom)
        assertEquals(1, openingStarts)

        // 继续下拉接近 0 并同帧越过 hiddenBottom：仅消费键盘用掉的像素，余量交还列表无缝滚历史
        assertEquals(
            870f,
            conn.onPreScroll(Offset(0f, 870f), NestedScrollSource.UserInput).y,
            0.01f,
        )
        assertEquals(30, controller.currentBottom)
        assertEquals(30f, conn.onPreScroll(Offset(0f, 100f), NestedScrollSource.UserInput).y, 0.01f)
        assertEquals(0, controller.currentBottom)

        // 已在 0 时继续下拉直接放行给 LazyColumn
        assertEquals(0f, conn.onPreScroll(Offset(0f, 50f), NestedScrollSource.UserInput).y, 0.01f)
    }

    @Test
    fun pullUpFromHiddenControls1to1AndFocusesOnCommitWithoutOvershoot() = runBlocking {
        val host = FakeImeAnimationHost(visible = false)
        val events = mutableListOf<String>()
        val conn =
            SafeImeNestedScrollConnection(
                host = host,
                density = Density(3f),
                pullUpActivatePx = 96f,
                fallbackOpenPx = 168f,
                settleSpec = tween(durationMillis = 64),
                onOpeningStart = { events += "openingStart" },
                onShownCommitted = { events += "shown" },
                onDismissCommitted = { events += "dismiss" },
            )

        // 未越过激活门槛前阻尼吸收 88%，不提前唤醒 IME
        val pre = conn.onPostScroll(Offset.Zero, Offset(0f, -60f), NestedScrollSource.UserInput)
        assertEquals(-60f * 0.88f, pre.y, 0.01f)
        assertEquals(0, host.requests.size)

        // 越过 96px 门槛即刻申请控盘并全量消费向上过滚；onOpeningStart 等 onReady 确认后再触发（避免拒控误锁跟底）
        val act = conn.onPostScroll(Offset.Zero, Offset(0f, -60f), NestedScrollSource.UserInput)
        assertEquals(-60f, act.y, 0.01f)
        assertEquals(1, host.requests.size)
        assertTrue(events.isEmpty())

        val controller = FakeController(hiddenBottom = 0, shownBottom = 900, initialBottom = 0)
        host.requests[0].onReady(controller)
        assertEquals(listOf("openingStart"), events)
        // 拖过 50% 后松手：平滑临界落位到 900 并提交聚焦，全程严禁超过 shownBottom
        conn.onPostScroll(Offset.Zero, Offset(0f, -500f), NestedScrollSource.UserInput)
        assertTrue(controller.currentBottom > 500)

        withContext(steppingClock) {
            val consumed = conn.onPreFling(Velocity(0f, -200f))
            assertEquals(-200f, consumed.y, 0.01f)
        }
        assertTrue("落位全程不得过冲超过 shownBottom", controller.history.all { it in 0..900 })
        assertEquals(900, controller.currentBottom)
        assertEquals(listOf(true), controller.finishCalls)
        assertEquals(listOf("openingStart", "shown"), events)
    }

    @Test
    fun rejectedControlWhileHiddenFallsBackCleanlyToFallbackOpen() = runBlocking {
        val host = FakeImeAnimationHost(visible = false)
        var fallbackOpens = 0
        val conn =
            SafeImeNestedScrollConnection(
                host = host,
                density = Density(3f),
                pullUpActivatePx = 96f,
                fallbackOpenPx = 168f,
                onFallbackOpen = {
                    fallbackOpens++
                    true
                },
            )

        conn.onPostScroll(Offset.Zero, Offset(0f, -100f), NestedScrollSource.UserInput)
        assertEquals(1, host.requests.size)
        // 模拟 OEM 在未聚焦态拒绝 controlWindowInsetsAnimation
        host.requests[0].onCancelled(null)
        assertFalse(conn.hasActiveController)

        // 继续上拉跨过 fallbackOpenPx 自动平滑降级呼出，且抬手吞掉向上惯性防回弹
        val second = conn.onPostScroll(Offset.Zero, Offset(0f, -80f), NestedScrollSource.UserInput)
        assertEquals(1, fallbackOpens)
        assertEquals(-80f, second.y, 0.01f)
        assertEquals(Velocity(0f, -1800f), conn.onPreFling(Velocity(0f, -1800f)))
    }

    @Test
    fun sideEffectScrollAndOrphanSettleAreHandledSafely() = runBlocking {
        val host = FakeImeAnimationHost(visible = true)
        var dismissed = 0
        val conn =
            SafeImeNestedScrollConnection(
                host = host,
                density = Density(3f),
                settleSpec = tween(durationMillis = 48),
                onDismissCommitted = { dismissed++ },
            )

        // 惯性阶段 SideEffect 不得误触发控盘
        assertEquals(Offset.Zero, conn.onPreScroll(Offset(0f, 120f), NestedScrollSource.SideEffect))
        assertEquals(0, host.requests.size)

        // 拖到半空后若未收到 fling，兜底 settleIfOrphaned 必须平滑收口
        conn.onPreScroll(Offset(0f, 50f), NestedScrollSource.UserInput)
        val controller = FakeController(hiddenBottom = 0, shownBottom = 900, initialBottom = 900)
        host.requests[0].onReady(controller)
        conn.onPreScroll(Offset(0f, 550f), NestedScrollSource.UserInput)
        assertEquals(300, controller.currentBottom)

        withContext(steppingClock) { conn.settleIfOrphaned() }
        assertEquals(0, controller.currentBottom)
        assertEquals(listOf(false), controller.finishCalls)
        assertEquals(1, dismissed)
        assertFalse(conn.hasActiveController)
    }

    @Test
    fun settleIfOrphanedDoesNotCancelPendingFlingAwaitingOnReady() = runBlocking {
        val host = FakeImeAnimationHost(visible = true)
        var dismissed = 0
        val conn =
            SafeImeNestedScrollConnection(
                host = host,
                density = Density(3f),
                settleSpec = tween(durationMillis = 48),
                onDismissCommitted = { dismissed++ },
            )

        conn.onPreScroll(Offset(0f, 40f), NestedScrollSource.UserInput)
        val flingDeferred = async(steppingClock) { conn.onPreFling(Velocity(0f, 9000f)) }
        kotlinx.coroutines.yield()

        // onPreFling 正在等待 onReady 时，isSettling 必须为真且兜底收口不得抢占或丢弃甩动速度
        assertTrue(conn.isSettling)
        conn.settleIfOrphaned()

        val controller = FakeController(hiddenBottom = 0, shownBottom = 900, initialBottom = 900)
        host.requests[0].onReady(controller)
        val consumed = flingDeferred.await()

        assertEquals(0, controller.currentBottom)
        assertEquals(listOf(false), controller.finishCalls)
        assertEquals(1, dismissed)
        assertTrue(
            "onPreFling 应按真实惯性衰减并保留余速而非被孤儿收口打断",
            consumed.y > 0f && consumed.y < 9000f,
        )
    }

    @Test
    fun staleCancelledNullNeverClobbersNewPendingRequestAndLateOnReadyIsRejected() = runBlocking {
        val host = FakeImeAnimationHost(visible = false)
        val conn =
            SafeImeNestedScrollConnection(
                host = host,
                density = Density(3f),
                pullUpActivatePx = 96f,
                fallbackOpenPx = 168f,
            )

        // 请求 #1 发出后被取消，随即发起请求 #2
        conn.onPostScroll(Offset.Zero, Offset(0f, -110f), NestedScrollSource.UserInput)
        assertEquals(1, host.requests.size)
        conn.cancelActiveControl()

        conn.onPostScroll(Offset.Zero, Offset(0f, -110f), NestedScrollSource.UserInput)
        assertEquals(2, host.requests.size)
        val flingDeferred = async(steppingClock) { conn.onPreFling(Velocity(0f, -300f)) }
        kotlinx.coroutines.yield()

        // 请求 #1 迟到 onCancelled(null)：绝不得冲掉请求 #2 的 pending 状态或恢复其 continuation
        host.requests[0].onCancelled(null)
        assertTrue(conn.hasActiveController)
        assertFalse(flingDeferred.isCompleted)

        val c2 = FakeController(hiddenBottom = 0, shownBottom = 900, initialBottom = 0)
        host.requests[1].onReady(c2)
        // 请求 #2 已被接受；同 token 异常迟到的二次 onReady 须被拒绝（在完成后 requestToken 已递增）
        flingDeferred.await()
        val stale = FakeController(hiddenBottom = 0, shownBottom = 900, initialBottom = 100)
        host.requests[1].onReady(stale)
        assertEquals(listOf(false), stale.finishCalls)
    }

    @Test
    fun downwardDismissIntoHistoryFollowedByUpwardFlingDoesNotReopenKeyboard() = runBlocking {
        val host = FakeImeAnimationHost(visible = true)
        var dismissStarts = 0
        var dismissed = 0
        var shown = 0
        val conn =
            SafeImeNestedScrollConnection(
                host = host,
                density = Density(3f),
                onDismissStart = { dismissStarts++ },
                onDismissCommitted = { dismissed++ },
                onShownCommitted = { shown++ },
            )

        conn.onPreScroll(Offset(0f, 50f), NestedScrollSource.UserInput)
        assertEquals(1, dismissStarts)
        val controller = FakeController(hiddenBottom = 0, shownBottom = 900, initialBottom = 900)
        host.requests[0].onReady(controller)
        assertEquals(850, controller.currentBottom)

        // 一路下拉将键盘收至 0 并继续滑进历史（LazyColumn 消费了 200px）
        conn.onPreScroll(Offset(0f, 900f), NestedScrollSource.UserInput)
        assertEquals(0, controller.currentBottom)
        conn.onPostScroll(Offset(0f, 200f), Offset.Zero, NestedScrollSource.UserInput)

        // 在历史中反向上甩：必须直接收起并 100% 放行速度，绝不能重弹键盘
        val consumed = conn.onPreFling(Velocity(0f, -4500f))
        assertEquals(Velocity.Zero, consumed)
        assertEquals(listOf(false), controller.finishCalls)
        assertEquals(1, dismissed)
        assertEquals(0, shown)
    }

    @Test
    fun visibleStateRejectionTripsBreakerAndFallbackJitterNeverHijacksNativeOpen() = runBlocking {
        val host = FakeImeAnimationHost(visible = true)
        val conn =
            SafeImeNestedScrollConnection(
                host = host,
                density = Density(3f),
                pullUpActivatePx = 96f,
                fallbackOpenPx = 168f,
            )

        // 键盘可见态下被系统拒控一次后，本手势剩余下拉位移应直接放行给列表
        assertEquals(40f, conn.onPreScroll(Offset(0f, 40f), NestedScrollSource.UserInput).y, 0.01f)
        host.requests[0].onCancelled(null)
        assertEquals(Offset.Zero, conn.onPreScroll(Offset(0f, 80f), NestedScrollSource.UserInput))
        assertEquals(1, host.requests.size)

        // 手势空闲重置后恢复，并验证降级呼出后微抖下拉不劫持原生入场动画（RS1）
        conn.resetGestureIfIdle()
        host.visible = false
        var fallbackCalls = 0
        val conn2 =
            SafeImeNestedScrollConnection(
                host = host,
                density = Density(3f),
                pullUpActivatePx = 96f,
                fallbackOpenPx = 168f,
                onFallbackOpen = {
                    fallbackCalls++
                    host.visible = true
                    true
                },
            )
        conn2.onPostScroll(Offset.Zero, Offset(0f, -100f), NestedScrollSource.UserInput)
        host.requests.last().onCancelled(null)
        conn2.onPostScroll(Offset.Zero, Offset(0f, -80f), NestedScrollSource.UserInput)
        assertEquals(1, fallbackCalls)
        val reqBeforeJitter = host.requests.size
        // 离屏前 +4px 向下抖动：吞掉位移且严禁新申请控盘劫持入场动画
        assertEquals(4f, conn2.onPreScroll(Offset(0f, 4f), NestedScrollSource.UserInput).y, 0.01f)
        assertEquals(reqBeforeJitter, host.requests.size)
        // 无 fling 时通过 resetGestureIfIdle 清理残留标记（D8）
        conn2.resetGestureIfIdle()
        host.visible = false
        conn2.onPostScroll(Offset.Zero, Offset(0f, -120f), NestedScrollSource.UserInput)
        assertEquals(reqBeforeJitter + 1, host.requests.size)
    }

    @Test
    fun zeroSpanHiddenControllerAndPendingTravelFallBackCleanly() = runBlocking {
        val host = FakeImeAnimationHost(visible = false)
        var openingStarts = 0
        var fallbackCalls = 0
        val conn =
            SafeImeNestedScrollConnection(
                host = host,
                density = Density(3f),
                pullUpActivatePx = 96f,
                fallbackOpenPx = 168f,
                onOpeningStart = { openingStarts++ },
                onFallbackOpen = {
                    fallbackCalls++
                    true
                },
            )

        // 过 96px 门槛发起请求，并在等 onReady 期间继续上拉 100px（总行程 200px >= 168px）
        conn.onPostScroll(Offset.Zero, Offset(0f, -100f), NestedScrollSource.UserInput)
        conn.onPostScroll(Offset.Zero, Offset(0f, -100f), NestedScrollSource.UserInput)
        // 模拟悬浮键盘 / 冷启动返回零跨度控制器（RS4）
        val zeroSpan = FakeController(hiddenBottom = 0, shownBottom = 0, initialBottom = 0)
        host.requests[0].onReady(zeroSpan)
        assertEquals(listOf(false), zeroSpan.finishCalls)
        assertEquals(0, openingStarts)

        // 慢速抬手：因等 onReady 期间累计了 pullUpTravel（D10），直接走降级呼出
        val consumed = conn.onPreFling(Velocity(0f, -200f))
        assertEquals(1, fallbackCalls)
        assertEquals(-200f, consumed.y, 0.01f)
    }

    @Test
    fun canOpenFromHiddenFalseBlocksPullUpAndFailedFallbackAttemptsOnlyOnce() = runBlocking {
        val host = FakeImeAnimationHost(visible = false)
        var allowed = false
        var fallbackCalls = 0
        val conn =
            SafeImeNestedScrollConnection(
                host = host,
                density = Density(3f),
                pullUpActivatePx = 96f,
                fallbackOpenPx = 168f,
                canOpenFromHidden = { allowed },
                onFallbackOpen = {
                    fallbackCalls++
                    false
                },
            )

        assertEquals(
            Offset.Zero,
            conn.onPostScroll(Offset.Zero, Offset(0f, -200f), NestedScrollSource.UserInput),
        )
        assertEquals(0, host.requests.size)

        // 允许打开但系统拒控且 onFallbackOpen 返回 false：同一手势内最多尝试一次（D15）
        allowed = true
        conn.onPostScroll(Offset.Zero, Offset(0f, -100f), NestedScrollSource.UserInput)
        host.requests[0].onCancelled(null)
        conn.onPostScroll(Offset.Zero, Offset(0f, -80f), NestedScrollSource.UserInput)
        conn.onPostScroll(Offset.Zero, Offset(0f, -80f), NestedScrollSource.UserInput)
        conn.onPreFling(Velocity(0f, -2000f))
        assertEquals(1, fallbackCalls)
    }

    @Test
    fun pendingReversalClampsExcessAndNewDragSupersedesWaitingFling() = runBlocking {
        val host = FakeImeAnimationHost(visible = true)
        val conn =
            SafeImeNestedScrollConnection(
                host = host,
                density = Density(3f),
                settleSpec = tween(durationMillis = 48),
            )

        // 展开态等 onReady 时下拉 20px 后立刻反推 -100px：仅消费 -20px，余量 -80px 归列表（D9）
        assertEquals(20f, conn.onPreScroll(Offset(0f, 20f), NestedScrollSource.UserInput).y, 0.01f)
        assertEquals(
            -20f,
            conn.onPreScroll(Offset(0f, -100f), NestedScrollSource.UserInput).y,
            0.01f,
        )

        // 手势 1 进入 onPreFling 挂起等待 onReady，手势 2 立即重新下拉接管（RS3）
        val oldFling = async(steppingClock) { conn.onPreFling(Velocity(0f, 5000f)) }
        kotlinx.coroutines.yield()
        conn.onPreScroll(Offset(0f, 60f), NestedScrollSource.UserInput)
        // 旧 fling 被新拖动废止且不清空当前 pendingDeltaBottom
        assertEquals(5000f, oldFling.await().y, 0.01f)

        val controller = FakeController(hiddenBottom = 0, shownBottom = 900, initialBottom = 900)
        host.requests[0].onReady(controller)
        assertEquals("新拖动的 60px 待应用位移不得被旧 fling 清空", 840, controller.currentBottom)
        assertTrue("旧 fling 不得在 onReady 时抢先 finish 控制器", controller.finishCalls.isEmpty())
    }

    @Test
    fun disablingMidSettleReturnsZeroVelocityAndDismissNotifiesOnce() = runBlocking {
        val host = FakeImeAnimationHost(visible = true)
        var dismissStarts = 0
        val conn =
            SafeImeNestedScrollConnection(
                host = host,
                density = Density(3f),
                settleSpec = tween(durationMillis = 120),
                onDismissStart = { dismissStarts++ },
            )
        conn.onPreScroll(Offset(0f, 500f), NestedScrollSource.UserInput)
        val controller = FakeController(hiddenBottom = 0, shownBottom = 900, initialBottom = 900)
        host.requests[0].onReady(controller)
        assertEquals(1, dismissStarts)

        // 触发温和落位（animateTo 分支），中途禁用连接后不得吞掉 fling 速度，且 onDismissStart 仍仅回调一次
        val fling = async(steppingClock) { conn.onPreFling(Velocity(0f, 100f)) }
        kotlinx.coroutines.yield()
        assertEquals("收键盘手势落位阶段不得重复触发 onDismissStart", 1, dismissStarts)
        conn.enabled = false
        val consumed = fling.await()
        assertEquals("连接禁用取消落位后应返回 0 速度而非吞掉 fling", 0f, consumed.y, 0.01f)
    }

    @Test
    fun midAirPushBackNotifiesOpeningStartOnlyOncePerReversal() {
        val host = FakeImeAnimationHost(visible = true)
        var openingStarts = 0
        val conn =
            SafeImeNestedScrollConnection(
                host = host,
                density = Density(3f),
                onOpeningStart = { openingStarts++ },
            )

        conn.onPreScroll(Offset(0f, 300f), NestedScrollSource.UserInput)
        val controller = FakeController(hiddenBottom = 0, shownBottom = 900, initialBottom = 900)
        host.requests[0].onReady(controller)
        assertEquals(600, controller.currentBottom)

        // 半空连续多帧反推上拉：同一轮反推仅应通知一次 onOpeningStart，不逐帧重复触发
        conn.onPreScroll(Offset(0f, -80f), NestedScrollSource.UserInput)
        conn.onPreScroll(Offset(0f, -80f), NestedScrollSource.UserInput)
        conn.onPreScroll(Offset(0f, -80f), NestedScrollSource.UserInput)
        assertEquals(840, controller.currentBottom)
        assertEquals("半空连续上推多帧只应触发一次 onOpeningStart", 1, openingStarts)

        // 再次下拉后再反推上拉，应允许重新通知一次
        conn.onPreScroll(Offset(0f, 100f), NestedScrollSource.UserInput)
        conn.onPreScroll(Offset(0f, -50f), NestedScrollSource.UserInput)
        conn.onPreScroll(Offset(0f, -50f), NestedScrollSource.UserInput)
        assertEquals(2, openingStarts)
    }
}
