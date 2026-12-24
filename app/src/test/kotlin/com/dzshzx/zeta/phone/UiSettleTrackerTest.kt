package com.dzshzx.zeta.phone

import android.view.accessibility.AccessibilityEvent
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicBoolean
import java.util.concurrent.atomic.AtomicLong
import java.util.concurrent.atomic.AtomicReference
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class UiSettleTrackerTest {
    private class FakeScheduler {
        var pendingTask: Runnable? = null
        var pendingDelayMs: Long = -1L
        val maskHistory = ArrayList<Boolean>()

        fun connect(engine: UiSettleEngine, selfPkg: String = "com.dzshzx.zeta.dev") {
            engine.onConnected(
                packageName = selfPkg,
                applyMask = { active -> maskHistory += active },
                scheduleIdle = { delayMs, task ->
                    pendingDelayMs = delayMs
                    pendingTask = task
                },
                cancelIdle = { task ->
                    if (pendingTask === task) {
                        pendingTask = null
                        pendingDelayMs = -1L
                    }
                },
            )
        }

        fun fireIdle() {
            val task = pendingTask ?: return
            pendingTask = null
            pendingDelayMs = -1L
            task.run()
        }
    }

    @Test
    fun filtersSelfPackageAndNonForegroundSystemUiButAcceptsForegroundSystemUi() {
        var now = 1_000L
        val engine = UiSettleEngine(clock = { now })
        val scheduler = FakeScheduler()
        scheduler.connect(engine, selfPkg = "com.dzshzx.zeta.dev")

        assertFalse(
            "本包事件必须忽略",
            engine.onEvent(
                displayId = 0,
                eventType = AccessibilityEvent.TYPE_WINDOW_STATE_CHANGED,
                packageName = "com.dzshzx.zeta.dev",
                nowUptimeMs = now,
            ),
        )
        assertTrue(
            "普通前台应用切换被记录",
            engine.onEvent(
                displayId = 0,
                eventType = AccessibilityEvent.TYPE_WINDOW_STATE_CHANGED,
                packageName = "com.example.shop",
                nowUptimeMs = now,
            ),
        )
        now += 50L
        assertFalse(
            "非前台 systemui 内容刷新（状态栏时间/电量）必须忽略",
            engine.onEvent(
                displayId = 0,
                eventType = AccessibilityEvent.TYPE_WINDOW_CONTENT_CHANGED,
                packageName = "com.android.systemui",
                nowUptimeMs = now,
            ),
        )

        // 拉下通知栏：systemui 成为前台
        now += 50L
        assertTrue(
            "systemui 窗口切换应被接受并切换前台归属",
            engine.onEvent(
                displayId = 0,
                eventType = AccessibilityEvent.TYPE_WINDOW_STATE_CHANGED,
                packageName = "com.android.systemui",
                nowUptimeMs = now,
            ),
        )
        now += 50L
        assertTrue(
            "systemui 在前台时的内容变更应被接受",
            engine.onEvent(
                displayId = 0,
                eventType = AccessibilityEvent.TYPE_WINDOW_CONTENT_CHANGED,
                packageName = "com.android.systemui",
                nowUptimeMs = now,
            ),
        )

        // 切回应用后再次过滤非前台 systemui
        now += 50L
        assertTrue(
            engine.onEvent(
                displayId = 0,
                eventType = AccessibilityEvent.TYPE_WINDOW_STATE_CHANGED,
                packageName = "com.example.shop",
                nowUptimeMs = now,
            ),
        )
        now += 50L
        assertFalse(
            engine.onEvent(
                displayId = 0,
                eventType = AccessibilityEvent.TYPE_WINDOW_CONTENT_CHANGED,
                packageName = "com.android.systemui",
                nowUptimeMs = now,
            ),
        )
    }

    @Test
    fun throttlesContentEventsAt25msWhileNeverThrottlingWindowChanges() {
        var now = 2_000L
        val engine = UiSettleEngine(clock = { now })
        FakeScheduler().connect(engine)

        assertTrue(
            engine.onEvent(
                0,
                AccessibilityEvent.TYPE_WINDOW_CONTENT_CHANGED,
                "com.example.app",
                now,
            ),
        )
        now += 10L
        assertFalse(
            "25ms 内的重复内容事件应节流",
            engine.onEvent(
                0,
                AccessibilityEvent.TYPE_WINDOW_CONTENT_CHANGED,
                "com.example.app",
                now,
            ),
        )
        now += 14L // 距上次记录共 24ms
        assertFalse(
            engine.onEvent(
                0,
                AccessibilityEvent.TYPE_WINDOW_CONTENT_CHANGED,
                "com.example.app",
                now,
            ),
        )
        // 窗口切换不受 25ms 节流限制
        assertTrue(
            "窗口切换事件不得被节流丢弃",
            engine.onEvent(
                0,
                AccessibilityEvent.TYPE_WINDOW_STATE_CHANGED,
                "com.example.app",
                now,
            ),
        )
        now += 25L
        assertTrue(
            "满 25ms 后的内容事件恢复接受",
            engine.onEvent(
                0,
                AccessibilityEvent.TYPE_WINDOW_CONTENT_CHANGED,
                "com.example.app",
                now,
            ),
        )
    }

    @Test
    fun isolatesEventsAndExtendsQuietWindowOnWindowStateChange() {
        val now = AtomicLong(10_000L)
        val waited = ArrayList<Long>()
        val engine =
            UiSettleEngine(
                clock = { now.get() },
                waitOnLock = { _, ms ->
                    waited += ms
                    now.addAndGet(ms)
                },
            )
        FakeScheduler().connect(engine)

        // 1. 无事件时仅等待 initialQuietMs 即返回 QUIET
        val tokenNoEvent = engine.beginAction(displayId = 0)
        // 另一块屏幕 display 7 的事件不得影响 display 0
        engine.onEvent(
            displayId = 7,
            eventType = AccessibilityEvent.TYPE_WINDOW_STATE_CHANGED,
            packageName = "com.example.bg",
            nowUptimeMs = now.get(),
        )
        assertEquals(
            SettleOutcome.QUIET,
            engine.awaitSettle(
                tokenNoEvent,
                initialQuietMs = 180L,
                quietMs = 180L,
                windowChangeQuietMs = 380L,
                maxWaitMs = 1_400L,
            ),
        )
        assertEquals(listOf(180L), waited)

        // 2. 动作期间发生窗口切换：静默期延长至 windowChangeQuietMs
        waited.clear()
        val tokenWin = engine.beginAction(displayId = 0)
        now.addAndGet(20L)
        engine.onEvent(
            displayId = 0,
            eventType = AccessibilityEvent.TYPE_WINDOW_STATE_CHANGED,
            packageName = "com.example.next",
            nowUptimeMs = now.get(),
        )
        val outcome =
            engine.awaitSettle(
                tokenWin,
                initialQuietMs = 180L,
                quietMs = 180L,
                windowChangeQuietMs = 380L,
                maxWaitMs = 1_400L,
            )
        assertEquals(SettleOutcome.QUIET, outcome)
        assertEquals("窗口切换后应等满 windowChangeQuietMs", listOf(380L), waited)
    }

    @Test
    fun timeoutCapsContinuousEventStorm() {
        val now = AtomicLong(20_000L)
        lateinit var engine: UiSettleEngine
        engine =
            UiSettleEngine(
                clock = { now.get() },
                waitOnLock = { _, ms ->
                    val step = minOf(ms, 50L)
                    now.addAndGet(step)
                    engine.onEvent(
                        displayId = 0,
                        eventType = AccessibilityEvent.TYPE_WINDOW_CONTENT_CHANGED,
                        packageName = "com.example.video",
                        nowUptimeMs = now.get(),
                    )
                },
            )
        FakeScheduler().connect(engine)

        val token = engine.beginAction(displayId = 0)
        val outcome =
            engine.awaitSettle(
                token,
                initialQuietMs = 180L,
                quietMs = 180L,
                windowChangeQuietMs = 380L,
                maxWaitMs = 600L,
            )
        assertEquals(SettleOutcome.TIMEOUT, outcome)
        assertEquals(20_600L, now.get())
    }

    @Test
    fun wakesImmediatelyOnCancelAndDisconnectWithPerDisplayIsolation() {
        val engine = UiSettleEngine()
        FakeScheduler().connect(engine)

        // 1. cancel(0) 立刻唤醒 display 0，不打扰 display 7
        val token0 = engine.beginAction(displayId = 0)
        val token7 = engine.beginAction(displayId = 7)
        val outcome0 = AtomicReference<SettleOutcome?>()
        val outcome7 = AtomicReference<SettleOutcome?>()
        val done0 = CountDownLatch(1)
        val done7 = CountDownLatch(1)

        val t0 = Thread {
            outcome0.set(
                engine.awaitSettle(
                    token0,
                    initialQuietMs = 3_000L,
                    maxWaitMs = 5_000L,
                ),
            )
            done0.countDown()
        }
        val t7 = Thread {
            outcome7.set(
                engine.awaitSettle(
                    token7,
                    initialQuietMs = 3_000L,
                    maxWaitMs = 5_000L,
                ),
            )
            done7.countDown()
        }
        t0.start()
        t7.start()
        Thread.sleep(40L)

        engine.cancel(displayId = 0)
        assertTrue("cancel(0) 应立即唤醒 display 0", done0.await(1, TimeUnit.SECONDS))
        assertEquals(SettleOutcome.CANCELLED, outcome0.get())
        assertFalse("cancel(0) 不得误唤醒 display 7", done7.await(60, TimeUnit.MILLISECONDS))

        // 2. onDisconnected() 立即唤醒剩余等待线程
        engine.onDisconnected()
        assertTrue("onDisconnected() 应立即唤醒 display 7", done7.await(1, TimeUnit.SECONDS))
        assertEquals(SettleOutcome.DISCONNECTED, outcome7.get())
        t0.join(1_000L)
        t7.join(1_000L)
    }

    @Test
    fun expandsEventMaskOnActiveAndFallsBackAfter10sIdleWithoutHoldingLock() {
        val now = AtomicLong(50_000L)
        val engine = UiSettleEngine(clock = { now.get() })
        val scheduler = FakeScheduler()
        val maskCalledWhileLockFree = AtomicBoolean(true)

        engine.onConnected(
            packageName = "com.dzshzx.zeta.dev",
            applyMask = { active ->
                scheduler.maskHistory += active
                // 若持锁调用 applyMask，此处重入 isMaskExpanded 会死锁或异常；在另一线程验证锁未持有
                val probeDone = CountDownLatch(1)
                Thread {
                    engine.isMaskExpanded
                    probeDone.countDown()
                }
                    .start()
                if (!probeDone.await(500, TimeUnit.MILLISECONDS)) {
                    maskCalledWhileLockFree.set(false)
                }
            },
            scheduleIdle = { delayMs, task ->
                scheduler.pendingDelayMs = delayMs
                scheduler.pendingTask = task
            },
            cancelIdle = { task ->
                if (scheduler.pendingTask === task) {
                    scheduler.pendingTask = null
                    scheduler.pendingDelayMs = -1L
                }
            },
        )

        assertFalse(engine.isMaskExpanded)
        engine.beginAction(0)
        assertTrue(engine.isMaskExpanded)
        assertEquals(listOf(true), scheduler.maskHistory)
        assertEquals(UiSettleEngine.IDLE_FALLBACK_MS, scheduler.pendingDelayMs)
        assertTrue("applyMask 绝不得在持锁状态下调用", maskCalledWhileLockFree.get())

        // 5s 后触发定时（未满 10s）：重新调度剩余 5s，不提前回落
        now.addAndGet(5_000L)
        scheduler.fireIdle()
        assertTrue(engine.isMaskExpanded)
        assertEquals(5_000L, scheduler.pendingDelayMs)
        assertEquals(listOf(true), scheduler.maskHistory)

        // 再过 5s 满 10s 空闲：回落轻量掩码
        now.addAndGet(5_000L)
        scheduler.fireIdle()
        assertFalse(engine.isMaskExpanded)
        assertEquals(listOf(true, false), scheduler.maskHistory)
        assertTrue("回落回调亦不得在持锁状态下调用", maskCalledWhileLockFree.get())
    }

    @Test
    fun scrollTrackingTransientIsStrictlyScopedAndCapturesScrollSamples() {
        val engine = UiSettleEngine(clock = { 1_000L })
        FakeScheduler().connect(engine, selfPkg = "com.dzshzx.zeta.dev")

        assertFalse(engine.isScrollTrackingActive(0))
        val session = engine.beginScrollTracking(0)
        assertTrue(engine.isScrollTrackingActive(0))
        assertFalse(engine.isScrollTrackingActive(7))

        val box = Box(0, 400, 1080, 2000)
        engine.onScrollEvent(0, "com.example.feed", box, deltaX = 0, deltaY = 320)
        engine.onScrollEvent(0, "com.dzshzx.zeta.dev", box, deltaX = 0, deltaY = 999)
        engine.onScrollEvent(0, "com.android.systemui", box, deltaX = 0, deltaY = 888)

        val samples = engine.snapshotScrollEvents(session)
        assertEquals(listOf(ScrollEventSample(box, 0, 320)), samples)

        engine.endScrollTracking(session)
        assertFalse(engine.isScrollTrackingActive(0))
        assertTrue(engine.snapshotScrollEvents(session).isEmpty())
    }

    @Test
    fun imeWindowStateEventDoesNotClobberForegroundPackage() {
        val engine = UiSettleEngine(clock = { 1_000L })
        FakeScheduler().connect(engine, selfPkg = "com.dzshzx.zeta.dev")

        engine.onEvent(
            displayId = 0,
            eventType = AccessibilityEvent.TYPE_WINDOW_STATE_CHANGED,
            packageName = "com.google.android.contacts",
            nowUptimeMs = 1_100L,
        )
        assertEquals("com.google.android.contacts", engine.foregroundPackage(0))

        // IME window popping up MUST NOT overwrite foregroundPackage while still recording settle
        // event
        val token = engine.beginAction(0)
        val accepted =
            engine.onEvent(
                displayId = 0,
                eventType = AccessibilityEvent.TYPE_WINDOW_STATE_CHANGED,
                packageName = "com.google.android.inputmethod.latin",
                nowUptimeMs = 1_200L,
                isImeWindow = true,
            )
        assertTrue(accepted)
        assertEquals(
            "输入法弹窗不得覆盖应用包名",
            "com.google.android.contacts",
            engine.foregroundPackage(0),
        )
        assertTrue(token.eventSeq < engine.beginAction(0).eventSeq)
    }

    @Test
    fun selfPackageUpdatesForegroundWithoutBumpingSeqAndDisconnectedRejectsLateEvents() {
        val engine = UiSettleEngine(clock = { 1_000L })
        FakeScheduler().connect(engine, selfPkg = "com.dzshzx.zeta.dev")

        engine.onEvent(0, AccessibilityEvent.TYPE_WINDOW_STATE_CHANGED, "com.example.shop", 1_100L)
        assertEquals("com.example.shop", engine.foregroundPackage(0))

        // Toast / 浮层等非应用窗口（updatesForeground = false）不得污染 foregroundPackage
        engine.onEvent(
            displayId = 0,
            eventType = AccessibilityEvent.TYPE_WINDOW_STATE_CHANGED,
            packageName = "com.android.systemui",
            nowUptimeMs = 1_150L,
            updatesForeground = false,
        )
        assertEquals("com.example.shop", engine.foregroundPackage(0))

        // 切回 Zeta 自身前台窗口：不计入静默期 seq（返回 false），但必须更新 foregroundPackage 防止滞留旧包名
        val beforeSeq = engine.beginAction(0).eventSeq
        val selfAccepted =
            engine.onEvent(
                displayId = 0,
                eventType = AccessibilityEvent.TYPE_WINDOW_STATE_CHANGED,
                packageName = "com.dzshzx.zeta.dev",
                nowUptimeMs = 1_200L,
                updatesForeground = true,
            )
        assertFalse(selfAccepted)
        assertEquals(beforeSeq, engine.beginAction(0).eventSeq)
        assertEquals("com.dzshzx.zeta.dev", engine.foregroundPackage(0))

        // 服务断开后迟到的事件不得重新写入脏缓存
        engine.onDisconnected()
        assertFalse(
            engine.onEvent(
                0,
                AccessibilityEvent.TYPE_WINDOW_STATE_CHANGED,
                "com.example.stale",
                1_300L,
            ),
        )
        assertNull(engine.foregroundPackage(0))
    }
}
