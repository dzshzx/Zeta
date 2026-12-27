package com.dzshzx.zeta.ui.components

import androidx.compose.foundation.MutatePriority
import androidx.compose.foundation.gestures.ScrollScope
import androidx.compose.foundation.gestures.TargetedFlingBehavior
import androidx.compose.runtime.MonotonicFrameClock
import androidx.compose.runtime.snapshots.Snapshot
import androidx.compose.ui.MotionDurationScale
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.CoroutineStart
import kotlinx.coroutines.Job
import kotlinx.coroutines.cancelAndJoin
import kotlinx.coroutines.launch
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.withContext
import kotlinx.coroutines.yield
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/** 纯 JVM 测试：覆盖 [PaneDrawerState] 持久化返回拖曳、中途改宽、锁交接、显式目标取消、退场弹簧与甩动目标锁存。 */
class PaneDrawerStateTest {
    private class FixedScale(override val scaleFactor: Float) : MotionDurationScale

    private class SteppingFrameClock(private val stepNanos: Long = 16_000_000L) :
        MonotonicFrameClock {
        private var nowNanos = 0L
        var frames = 0
            private set

        override suspend fun <R> withFrameNanos(onFrame: (frameTimeNanos: Long) -> R): R {
            nowNanos += stepNanos
            frames++
            return onFrame(nowNanos)
        }
    }

    @Test
    fun scrubBackAnchorsAtCurrentOffsetFractionInsteadOfJumpingToOpen() = runBlocking {
        val drawer = PaneDrawerState(initiallyOpen = false, scope = this)
        drawer.updateWidth(1000)
        drawer.anchored.anchoredDrag { dragTo(300f, 0f) }
        assertEquals(300f, drawer.anchored.offset, 0.01f)

        drawer.scrubBack(0f)
        assertTrue(drawer.scrubbingBack)
        assertEquals("半途介入起点必须锚定当前位，绝不瞬移回满开位", 300f, drawer.anchored.offset, 0.01f)

        drawer.scrubBack(0.5f)
        yield()
        assertEquals(300f * (1f - 0.55f * 0.5f), drawer.anchored.offset, 0.01f)
        assertTrue("继续推进应严格向左收拢", drawer.anchored.offset < 300f)

        drawer.scrubBack(1f)
        yield()
        assertEquals(300f * (1f - 0.55f), drawer.anchored.offset, 0.01f)

        drawer.endBackScrub()
        assertFalse(drawer.scrubbingBack)
        drawer.joinCancelledBackScrub()
    }

    @Test
    fun scrubBackPastNinetyOnePercentSurvivesAndRescalesOnMidScrubWidthChange() = runBlocking {
        val drawer = PaneDrawerState(initiallyOpen = true, scope = this)
        drawer.updateWidth(1000)
        assertEquals(1000f, drawer.anchored.offset, 0.01f)

        // progress = 0.95 时 offset = 477.5 < 500，anchored.targetValue 已落到 Closed，但不得自杀或吸附
        drawer.scrubBack(0.95f)
        assertTrue(drawer.scrubbingBack)
        assertTrue(drawer.revealed)
        assertEquals(PaneStop.Closed, drawer.anchored.targetValue)
        assertEquals(1000f * (1f - 0.55f * 0.95f), drawer.anchored.offset, 0.01f)

        // 持锁期间修改宽度：不吸附到 Closed/Open，且立即按新宽度等比例重算
        drawer.updateWidth(800)
        Snapshot.sendApplyNotifications()
        repeat(10) { yield() }
        assertTrue("中途改宽不应打断持久化返回拖曳", drawer.scrubbingBack)
        assertEquals(800f * (1f - 0.55f * 0.95f), drawer.anchored.offset, 0.01f)

        drawer.endBackScrub()
        withContext(FixedScale(0f)) { drawer.settleBackCancel(PaneStop.Open) }
        assertEquals(800f, drawer.anchored.offset, 0.01f)
    }

    @Test
    fun joinCancelledBackScrubWaitsForCancelledLockWithoutInterruptingActiveScrub() = runBlocking {
        val drawer = PaneDrawerState(initiallyOpen = true, scope = this)
        drawer.updateWidth(1000)
        drawer.scrubBack(0.4f)
        val scrubbedOffset = drawer.anchored.offset
        assertTrue(drawer.scrubbingBack)

        // 活跃拖曳期间 Default 优先级 settleTo 不得误打断活跃手势
        var settleCancelled = false
        try {
            withContext(FixedScale(0f)) { drawer.settleTo(PaneStop.Open, takeOver = false) }
        } catch (_: CancellationException) {
            settleCancelled = true
        }
        assertTrue("活跃返回拖曳应保持 UserInput 优先级", settleCancelled)
        assertTrue(drawer.scrubbingBack)
        assertEquals(scrubbedOffset, drawer.anchored.offset, 0.01f)

        // 调用 endBackScrub 后立刻 settleBackCancel(Closed)：joinCancelledBackScrub 须等释锁并完整归位
        drawer.endBackScrub()
        assertFalse(drawer.scrubbingBack)
        withContext(FixedScale(0f)) { drawer.settleBackCancel(PaneStop.Closed) }
        assertEquals(0f, drawer.anchored.offset, 0.01f)
        assertFalse(drawer.revealed)
    }

    @Test
    fun settleBackCancelRespectsExplicitTargetInBothDirections() = runBlocking {
        val drawer = PaneDrawerState(initiallyOpen = true, scope = this)
        drawer.updateWidth(1000)

        drawer.anchored.anchoredDrag { dragTo(400f, 0f) }
        withContext(FixedScale(0f)) { drawer.settleBackCancel(PaneStop.Closed) }
        assertEquals(0f, drawer.anchored.offset, 0.01f)
        assertEquals(PaneStop.Closed, drawer.anchored.settledValue)

        drawer.anchored.anchoredDrag { dragTo(400f, 0f) }
        withContext(FixedScale(0f)) { drawer.settleBackCancel(PaneStop.Open) }
        assertEquals(1000f, drawer.anchored.offset, 0.01f)
        assertEquals(PaneStop.Open, drawer.anchored.settledValue)
    }

    @Test
    fun settleToClosedUsesFasterExitSpecThanOpenSpec() = runBlocking {
        val closeClock = SteppingFrameClock()
        val closeDrawer = PaneDrawerState(initiallyOpen = true, scope = this)
        closeDrawer.updateWidth(1000)
        withContext(FixedScale(1f) + closeClock) { closeDrawer.settleTo(PaneStop.Closed) }
        assertEquals(0f, closeDrawer.anchored.offset, PaneRestTolerancePx)

        val openClock = SteppingFrameClock()
        val openDrawer = PaneDrawerState(initiallyOpen = false, scope = this)
        openDrawer.updateWidth(1000)
        withContext(FixedScale(1f) + openClock) { openDrawer.settleTo(PaneStop.Open) }
        assertEquals(1000f, openDrawer.anchored.offset, PaneRestTolerancePx)

        assertTrue(
            "关闭动画应使用更快的 spatialStandardExit：closeFrames=${closeClock.frames}, openFrames=${openClock.frames}",
            closeClock.frames < openClock.frames,
        )
    }

    @Test
    fun trackFlingLatchesTargetOverDummyZeroAndClearsAfterOnSettled() = runBlocking {
        val drawer = PaneDrawerState(initiallyOpen = true, scope = this)
        drawer.updateWidth(1000)
        drawer.anchored.anchoredDrag { dragTo(800f, 0f) }

        val gate = CompletableDeferred<Unit>()
        var targetAfterDummyZero: PaneStop? = null
        var targetAfterRealRemaining: PaneStop? = null
        var targetInsideOnSettled: PaneStop? = null
        var settledStop: PaneStop? = null

        // 模拟 SnapFlingBehavior：先回调 approachOffset = 0f，再在首帧回调真实残余位移 -800f
        val fakeBase =
            object : TargetedFlingBehavior {
                override suspend fun ScrollScope.performFling(
                    initialVelocity: Float,
                    onRemainingDistanceUpdated: (Float) -> Unit,
                ): Float {
                    onRemainingDistanceUpdated(0f)
                    targetAfterDummyZero = drawer.flingingTo
                    gate.await()
                    onRemainingDistanceUpdated(-800f)
                    targetAfterRealRemaining = drawer.flingingTo
                    scrollBy(-800f)
                    onRemainingDistanceUpdated(0f)
                    return 0f
                }
            }

        val tracked =
            drawer.trackFling(
                base = fakeBase,
                onSettled = { stop ->
                    settledStop = stop
                    targetInsideOnSettled = drawer.flingingTo
                },
                velocityThresholdPx = 400f,
            )

        val flingJob =
            launch(start = CoroutineStart.UNDISPATCHED) {
                drawer.anchored.anchoredDrag {
                    val scope =
                        object : ScrollScope {
                            override fun scrollBy(pixels: Float): Float {
                                val next = (drawer.anchored.offset + pixels).coerceIn(0f, 1000f)
                                val consumed = next - drawer.anchored.offset
                                dragTo(next, 0f)
                                return consumed
                            }
                        }
                    with(tracked) { scope.performFling(-2000f) }
                }
            }

        assertEquals("快甩向左在首帧前即应锁存 Closed", PaneStop.Closed, targetAfterDummyZero)
        assertEquals(PaneStop.Closed, drawer.flingingTo)
        gate.complete(Unit)
        flingJob.join()

        assertEquals(PaneStop.Closed, targetAfterRealRemaining)
        assertEquals(PaneStop.Closed, settledStop)
        assertEquals("onSettled 回调时 flingingTo 尚未清空", PaneStop.Closed, targetInsideOnSettled)
        assertNull("finally 结束后 flingingTo 必须清空", drawer.flingingTo)
    }

    @Test
    fun trackFlingWithoutVelocityThresholdStillLatchesFromFirstNonZeroRemaining() = runBlocking {
        val drawer = PaneDrawerState(initiallyOpen = true, scope = this)
        drawer.updateWidth(1000)
        drawer.anchored.anchoredDrag { dragTo(800f, 0f) }

        var targetDuringMove: PaneStop? = null
        val fakeBase =
            object : TargetedFlingBehavior {
                override suspend fun ScrollScope.performFling(
                    initialVelocity: Float,
                    onRemainingDistanceUpdated: (Float) -> Unit,
                ): Float {
                    onRemainingDistanceUpdated(0f)
                    onRemainingDistanceUpdated(-800f)
                    targetDuringMove = drawer.flingingTo
                    scrollBy(-800f)
                    return 0f
                }
            }

        val tracked = drawer.trackFling(base = fakeBase, onSettled = {})
        drawer.anchored.anchoredDrag {
            val scope =
                object : ScrollScope {
                    override fun scrollBy(pixels: Float): Float {
                        val next = (drawer.anchored.offset + pixels).coerceIn(0f, 1000f)
                        val consumed = next - drawer.anchored.offset
                        dragTo(next, 0f)
                        return consumed
                    }
                }
            with(tracked) { scope.performFling(-2000f) }
        }
        assertEquals("跳过 dummy 0f 后应由首个非零 remaining 锁存 Closed", PaneStop.Closed, targetDuringMove)
        assertNull(drawer.flingingTo)
    }

    @Test
    fun trackFlingClearsFlingingToAndSkipsOnSettledWhenCancelled() = runBlocking {
        val drawer = PaneDrawerState(initiallyOpen = false, scope = this)
        drawer.updateWidth(1000)
        drawer.anchored.anchoredDrag { dragTo(250f, 0f) }

        val started = CompletableDeferred<Unit>()
        val hold = CompletableDeferred<Unit>()
        var settledCalls = 0
        val fakeBase =
            object : TargetedFlingBehavior {
                override suspend fun ScrollScope.performFling(
                    initialVelocity: Float,
                    onRemainingDistanceUpdated: (Float) -> Unit,
                ): Float {
                    onRemainingDistanceUpdated(750f)
                    started.complete(Unit)
                    hold.await()
                    return 0f
                }
            }

        val tracked =
            drawer.trackFling(fakeBase, onSettled = { settledCalls++ }, velocityThresholdPx = 400f)
        val flingJob: Job = launch {
            drawer.anchored.anchoredDrag {
                val scope =
                    object : ScrollScope {
                        override fun scrollBy(pixels: Float): Float = pixels
                    }
                with(tracked) { scope.performFling(2000f) }
            }
        }
        started.await()
        assertEquals(PaneStop.Open, drawer.flingingTo)

        flingJob.cancelAndJoin()
        assertEquals("甩动被取消时不得回调 onSettled", 0, settledCalls)
        assertNull("甩动被取消时 finally 必须清空 flingingTo", drawer.flingingTo)
    }

    @Test
    fun settleToClosedPreemptsRightFlingWithinRestTolerance() = runBlocking {
        val drawer = PaneDrawerState(initiallyOpen = false, scope = this)
        drawer.updateWidth(1000)
        // 模拟高速右甩首帧：offset 仍落在 PaneRestTolerancePx (0.5px) 内，但 flingingTo 已锁存为 Open
        drawer.anchored.anchoredDrag { dragTo(0.2f, 0f) }
        assertTrue(drawer.anchored.offset < PaneRestTolerancePx)

        val started = CompletableDeferred<Unit>()
        val hold = CompletableDeferred<Unit>()
        var settledCalls = 0
        val fakeBase =
            object : TargetedFlingBehavior {
                override suspend fun ScrollScope.performFling(
                    initialVelocity: Float,
                    onRemainingDistanceUpdated: (Float) -> Unit,
                ): Float {
                    started.complete(Unit)
                    hold.await()
                    scrollBy(1000f)
                    return 0f
                }
            }
        val tracked =
            drawer.trackFling(
                base = fakeBase,
                onSettled = { settledCalls++ },
                velocityThresholdPx = 400f,
            )
        val flingJob = launch {
            drawer.anchored.anchoredDrag(MutatePriority.Default) {
                val scope =
                    object : ScrollScope {
                        override fun scrollBy(pixels: Float): Float {
                            val next = (drawer.anchored.offset + pixels).coerceIn(0f, 1000f)
                            val consumed = next - drawer.anchored.offset
                            dragTo(next, 0f)
                            return consumed
                        }
                    }
                with(tracked) { scope.performFling(2000f) }
            }
        }
        try {
            started.await()
            assertEquals(PaneStop.Open, drawer.flingingTo)
            assertTrue(drawer.anchored.offset < PaneRestTolerancePx)

            withContext(FixedScale(1f) + SteppingFrameClock()) { drawer.settleTo(PaneStop.Closed) }
            yield()

            assertTrue("settleTo(Closed) 必须抢占并取消初帧高速右甩", flingJob.isCancelled)
            assertEquals("被抢占的右甩不得回调 onSettled", 0, settledCalls)
            assertNull("抢占后 flingingTo 必须清空", drawer.flingingTo)
            assertEquals(0f, drawer.anchored.offset, PaneRestTolerancePx)
            assertEquals(PaneStop.Closed, drawer.anchored.settledValue)
        } finally {
            hold.complete(Unit)
            flingJob.cancelAndJoin()
        }
    }

    @Test
    fun settleToClosedKeepsIsAnimationRunningFalseAndClearsAfterMidCloseWidthChange() =
        runBlocking {
            // 正常关闭路径全程走 1 参 anchoredDrag：isAnimationRunning 恒为 false，避免尾段单点误触发即时拖曳
            val normalDrawer = PaneDrawerState(initiallyOpen = true, scope = this)
            normalDrawer.updateWidth(1000)
            var sawRunningInNormalClose = false
            val normalClock =
                object : MonotonicFrameClock {
                    private var nowNanos = 0L

                    override suspend fun <R> withFrameNanos(onFrame: (Long) -> R): R {
                        nowNanos += 16_000_000L
                        if (normalDrawer.anchored.isAnimationRunning) {
                            sawRunningInNormalClose = true
                        }
                        return onFrame(nowNanos)
                    }
                }
            withContext(FixedScale(1f) + normalClock) { normalDrawer.settleTo(PaneStop.Closed) }
            assertFalse("正常关闭动画全程 isAnimationRunning 须保持 false", sawRunningInNormalClose)
            assertFalse(normalDrawer.anchored.isAnimationRunning)
            assertEquals(0f, normalDrawer.anchored.offset, PaneRestTolerancePx)
            assertEquals(PaneStop.Closed, normalDrawer.anchored.settledValue)

            // 关闭中途触发 updateWidth 改宽：updateAnchors 会写入 dragTarget，关闭结束后必须兜底清空
            val resizedDrawer = PaneDrawerState(initiallyOpen = true, scope = this)
            resizedDrawer.updateWidth(1000)
            var resized = false
            var sawRunningAfterResize = false
            val resizeClock =
                object : MonotonicFrameClock {
                    private var nowNanos = 0L
                    private var frames = 0

                    override suspend fun <R> withFrameNanos(onFrame: (Long) -> R): R {
                        yield()
                        nowNanos += 16_000_000L
                        frames++
                        if (!resized && frames == 3) {
                            resized = true
                            resizedDrawer.updateWidth(800)
                            Snapshot.sendApplyNotifications()
                            sawRunningAfterResize = resizedDrawer.anchored.isAnimationRunning
                        }
                        return onFrame(nowNanos)
                    }
                }
            withContext(FixedScale(1f) + resizeClock) { resizedDrawer.settleTo(PaneStop.Closed) }
            assertTrue("关闭中途改宽应触发 updateAnchors 写入 dragTarget", sawRunningAfterResize)
            assertFalse(
                "关闭结束后必须清空残留的 isAnimationRunning",
                resizedDrawer.anchored.isAnimationRunning,
            )
            assertEquals(0f, resizedDrawer.anchored.offset, PaneRestTolerancePx)
            assertEquals(PaneStop.Closed, resizedDrawer.anchored.settledValue)
            assertEquals(PaneStop.Closed, resizedDrawer.anchored.currentValue)
            assertEquals(PaneStop.Closed, resizedDrawer.anchored.targetValue)
        }
}
