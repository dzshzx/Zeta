package com.dzshzx.zeta.core

import android.content.BroadcastReceiver
import android.content.Context
import android.content.ContextWrapper
import android.content.Intent
import android.content.IntentFilter
import java.util.Collections
import java.util.concurrent.CountDownLatch
import java.util.concurrent.Executors
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicInteger
import java.util.concurrent.atomic.AtomicReference
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class PhoneKeepAliveControllerTest {
    private class FakeScheduler(private val now: () -> Long) : KeepAliveScheduler {
        private class Entry(val atMs: Long, val action: () -> Unit, var cancelled: Boolean = false)

        private val entries = ArrayList<Entry>()

        override fun schedule(delayMs: Long, action: () -> Unit): KeepAliveCancellable {
            val entry = Entry(now() + delayMs, action)
            entries += entry
            return KeepAliveCancellable { entry.cancelled = true }
        }

        fun runDue() {
            while (true) {
                val next =
                    entries.filter { !it.cancelled && it.atMs <= now() }.minByOrNull { it.atMs }
                        ?: break
                next.cancelled = true
                next.action()
            }
        }

        fun pendingCount(): Int = entries.count { !it.cancelled }
    }

    @Test
    fun chargingAndWifiRespectTheirTogglesAndFireOnlyOnFlip() {
        var phoneTools = true
        var chargingPref = false
        var wifiPref = false
        val changes = mutableListOf<Boolean>()
        var phoneToolsReads = 0
        val controller =
            PhoneKeepAliveController(
                phoneToolsEnabled = {
                    phoneToolsReads += 1
                    phoneTools
                },
                chargingEnabled = { chargingPref },
                wifiEnabled = { wifiPref },
                clock = { 1_000L },
                onChanged = { changes += it },
            )

        assertFalse(controller.isActive)
        controller.setCharging(true)
        assertFalse(controller.isActive)
        assertEquals(emptyList<Boolean>(), changes)
        val readsAfterCharge = phoneToolsReads
        // 同值短路：重复置位不得再触发 refresh() 与回调
        controller.setCharging(true)
        assertEquals(readsAfterCharge, phoneToolsReads)
        assertEquals(emptyList<Boolean>(), changes)

        chargingPref = true
        assertTrue(controller.refresh())
        assertTrue(controller.isActive)
        assertEquals(listOf(true), changes)

        // 同时满足 WiFi 条件时不会重复触发 onChanged
        wifiPref = true
        controller.setWifi(true)
        assertTrue(controller.isActive)
        assertEquals(listOf(true), changes)
        val readsAfterWifi = phoneToolsReads
        controller.setWifi(true)
        assertEquals(readsAfterWifi, phoneToolsReads)
        assertEquals(listOf(true), changes)

        // 拔电但仍有 WiFi，保持在线
        controller.setCharging(false)
        assertTrue(controller.isActive)
        assertEquals(listOf(true), changes)

        // 断开 WiFi，翻转关闭
        controller.setWifi(false)
        assertFalse(controller.isActive)
        assertEquals(listOf(true, false), changes)
    }

    @Test
    fun temporaryModeExpiresAutomaticallyAndCanBeCleared() {
        var now = 10_000L
        val scheduler = FakeScheduler { now }
        val changes = mutableListOf<Boolean>()
        val controller =
            PhoneKeepAliveController(
                phoneToolsEnabled = { true },
                chargingEnabled = { false },
                wifiEnabled = { false },
                clock = { now },
                scheduler = scheduler,
                onChanged = { changes += it },
            )

        assertEquals(0L, controller.temporaryDurationMs)
        controller.enableTemporary(PhoneKeepAliveController.TEMP_30_MIN_MS)
        assertTrue(controller.isActive)
        assertEquals(PhoneKeepAliveController.TEMP_30_MIN_MS, controller.temporaryRemainingMs())
        assertEquals(PhoneKeepAliveController.TEMP_30_MIN_MS, controller.temporaryDurationMs)
        assertEquals(listOf(true), changes)
        assertEquals(1, scheduler.pendingCount())

        now += 10 * 60_000L
        assertEquals(20 * 60_000L, controller.temporaryRemainingMs())
        assertEquals(PhoneKeepAliveController.TEMP_30_MIN_MS, controller.temporaryDurationMs)
        scheduler.runDue()
        assertTrue(controller.isActive)

        now += 20 * 60_000L
        // 到期即使尚未执行 refresh，temporaryDurationMs 也应返回 0
        assertEquals(0L, controller.temporaryDurationMs)
        scheduler.runDue()
        assertFalse(controller.isActive)
        assertEquals(0L, controller.temporaryRemainingMs())
        assertEquals(0L, controller.temporaryDurationMs)
        assertEquals(listOf(true, false), changes)

        controller.enableTemporary(PhoneKeepAliveController.TEMP_2_HOUR_MS)
        assertTrue(controller.isActive)
        assertEquals(PhoneKeepAliveController.TEMP_2_HOUR_MS, controller.temporaryDurationMs)
        // 剩余不足 30 分钟时，档位仍应保持 2 小时而非跳成 30 分钟
        now += 100 * 60_000L
        assertEquals(20 * 60_000L, controller.temporaryRemainingMs())
        assertEquals(PhoneKeepAliveController.TEMP_2_HOUR_MS, controller.temporaryDurationMs)
        controller.clearTemporary()
        assertFalse(controller.isActive)
        assertEquals(0L, controller.temporaryRemainingMs())
        assertEquals(0L, controller.temporaryDurationMs)
        assertEquals(listOf(true, false, true, false), changes)
    }

    @Test
    fun wakeLeaseActivatesExtendsOnlyWhenActiveAndExpires() {
        var now = 5_000L
        val scheduler = FakeScheduler { now }
        val changes = mutableListOf<Boolean>()
        val controller =
            PhoneKeepAliveController(
                phoneToolsEnabled = { true },
                chargingEnabled = { false },
                wifiEnabled = { false },
                clock = { now },
                scheduler = scheduler,
                onChanged = { changes += it },
            )

        // 非唤醒状态下续期应无副作用
        controller.extendWakeLeaseIfActive(120_000L)
        assertFalse(controller.isActive)
        assertFalse(controller.isWakeLeaseActive)
        assertEquals(emptyList<Boolean>(), changes)

        // 非正数时长不应激活唤醒
        assertFalse(controller.activateWakeLease(0L))
        assertFalse(controller.activateWakeLease(-1_000L))
        assertFalse(controller.isActive)

        // 激活 120s 唤醒租约：发生翻转时返回 true
        assertTrue(controller.activateWakeLease(120_000L))
        assertTrue(controller.isActive)
        assertTrue(controller.isWakeLeaseActive)
        assertEquals(listOf(true), changes)

        // 较短的 activate 不会缩短已有更长租约，且未发生翻转时返回 false
        now += 10_000L
        assertFalse(controller.activateWakeLease(30_000L))
        now += 100_000L
        scheduler.runDue()
        assertTrue("不应被较短唤醒缩短租期", controller.isActive)

        // 窗口内收到 phone.call 续期 120s
        controller.extendWakeLeaseIfActive(120_000L)
        now += 60_000L
        scheduler.runDue()
        assertTrue("续期后应保持在线", controller.isActive)

        // 满 120s 无新调用后自动退出
        now += 60_000L
        scheduler.runDue()
        assertFalse(controller.isActive)
        assertFalse(controller.isWakeLeaseActive)
        assertEquals(listOf(true, false), changes)
    }

    @Test
    fun wakeLeaseClampsDurationToMinAndMaxBounds() {
        var now = 1_000L
        val scheduler = FakeScheduler { now }
        val controller =
            PhoneKeepAliveController(
                phoneToolsEnabled = { true },
                chargingEnabled = { false },
                wifiEnabled = { false },
                clock = { now },
                scheduler = scheduler,
            )

        // 小于最小值的正数钳位到 MIN_WAKE_LEASE_MS（15s）
        assertTrue(controller.activateWakeLease(1_000L))
        now += PhoneKeepAliveController.MIN_WAKE_LEASE_MS - 1L
        scheduler.runDue()
        assertTrue("小于最小时长应钳位到 MIN_WAKE_LEASE_MS", controller.isWakeLeaseActive)
        now += 1L
        scheduler.runDue()
        assertFalse(controller.isWakeLeaseActive)

        // 大于最大值的时长钳位到 MAX_WAKE_LEASE_MS（600s）
        assertTrue(
            controller.activateWakeLease(PhoneKeepAliveController.MAX_WAKE_LEASE_MS + 60_000L),
        )
        now += PhoneKeepAliveController.MAX_WAKE_LEASE_MS - 1L
        scheduler.runDue()
        assertTrue(controller.isWakeLeaseActive)
        now += 1L
        scheduler.runDue()
        assertFalse("大于最大时长应钳位到 MAX_WAKE_LEASE_MS", controller.isWakeLeaseActive)
    }

    @Test
    fun phoneToolsDisabledForcesKeepAliveOff() {
        var phoneTools = true
        val changes = mutableListOf<Boolean>()
        val controller =
            PhoneKeepAliveController(
                phoneToolsEnabled = { phoneTools },
                chargingEnabled = { true },
                wifiEnabled = { true },
                clock = { 1_000L },
                initialCharging = true,
                initialWifi = true,
                onChanged = { changes += it },
            )

        assertTrue(controller.isActive)
        controller.enableTemporary(PhoneKeepAliveController.TEMP_30_MIN_MS)
        controller.activateWakeLease(120_000L)

        phoneTools = false
        assertTrue(controller.refresh())
        assertFalse(controller.isActive)
        assertEquals(listOf(false), changes)

        phoneTools = true
        assertTrue(controller.refresh())
        assertTrue(controller.isActive)
        assertEquals(listOf(false, true), changes)
    }

    private class FakeContext(
        private val onRegister: (BroadcastReceiver) -> Unit = {},
        private val onUnregister: (BroadcastReceiver) -> Unit = {},
    ) : ContextWrapper(null) {
        val registered: MutableList<BroadcastReceiver> =
            Collections.synchronizedList(mutableListOf())
        val unregistered: MutableList<BroadcastReceiver> =
            Collections.synchronizedList(mutableListOf())

        override fun getApplicationContext(): Context = this

        override fun registerReceiver(
            receiver: BroadcastReceiver?,
            filter: IntentFilter?,
            flags: Int,
        ): Intent? {
            if (receiver != null) {
                onRegister(receiver)
                registered += receiver
            }
            return null
        }

        override fun unregisterReceiver(receiver: BroadcastReceiver?) {
            if (receiver != null) {
                onUnregister(receiver)
                unregistered += receiver
            }
        }
    }

    @Test
    fun stopPreventsSubsequentWifiAndChargingUpdatesFromFiringOnChanged() {
        val changes = Collections.synchronizedList(mutableListOf<Boolean>())
        val controller =
            PhoneKeepAliveController(
                phoneToolsEnabled = { true },
                chargingEnabled = { true },
                wifiEnabled = { true },
                clock = { 1_000L },
                scheduler = FakeScheduler { 1_000L },
                onChanged = { changes += it },
            )
        val ctx = FakeContext()
        controller.readBatteryCharging = { false }
        controller.start(ctx, initialWifi = false)
        controller.stop()

        controller.setWifi(true)
        controller.setCharging(true)
        assertFalse(controller.refresh())
        assertTrue("stop() 后不得再触发 onChanged", changes.isEmpty())
        assertEquals(1, ctx.registered.size)
        assertEquals(1, ctx.unregistered.size)
    }

    @Test
    fun concurrentStopDuringBatteryReadDoesNotReviveControllerOrRegisterReceiver() {
        val enteredBatteryRead = CountDownLatch(1)
        val releaseBatteryRead = CountDownLatch(1)
        val changes = Collections.synchronizedList(mutableListOf<Boolean>())
        val controller =
            PhoneKeepAliveController(
                phoneToolsEnabled = { true },
                chargingEnabled = { true },
                wifiEnabled = { true },
                clock = { 1_000L },
                scheduler = FakeScheduler { 1_000L },
                onChanged = { changes += it },
            )
        controller.readBatteryCharging = {
            enteredBatteryRead.countDown()
            releaseBatteryRead.await(5, TimeUnit.SECONDS)
            true
        }
        val ctx = FakeContext()
        val executor = Executors.newSingleThreadExecutor()
        try {
            val startFuture = executor.submit { controller.start(ctx, initialWifi = true) }
            assertTrue(enteredBatteryRead.await(5, TimeUnit.SECONDS))
            controller.stop()
            releaseBatteryRead.countDown()
            startFuture.get(5, TimeUnit.SECONDS)

            // 已被 stop() 打断，不得复活也不得注册广播或回调 onChanged
            controller.setWifi(true)
            controller.setCharging(true)
            assertFalse(controller.refresh())
            assertTrue(ctx.registered.isEmpty())
            assertTrue(changes.isEmpty())
        } finally {
            executor.shutdownNow()
        }
    }

    @Test
    fun concurrentStopDuringRegisterReceiverUnregistersImmediatelyWithoutLeak() {
        val enteredRegister = CountDownLatch(1)
        val releaseRegister = CountDownLatch(1)
        val changes = Collections.synchronizedList(mutableListOf<Boolean>())
        val controller =
            PhoneKeepAliveController(
                phoneToolsEnabled = { true },
                chargingEnabled = { true },
                wifiEnabled = { true },
                clock = { 1_000L },
                scheduler = FakeScheduler { 1_000L },
                onChanged = { changes += it },
            )
        controller.readBatteryCharging = { false }
        val ctx =
            FakeContext(
                onRegister = {
                    enteredRegister.countDown()
                    releaseRegister.await(5, TimeUnit.SECONDS)
                },
            )
        val executor = Executors.newSingleThreadExecutor()
        try {
            val startFuture = executor.submit { controller.start(ctx, initialWifi = true) }
            assertTrue(enteredRegister.await(5, TimeUnit.SECONDS))
            controller.stop()
            releaseRegister.countDown()
            startFuture.get(5, TimeUnit.SECONDS)

            assertEquals(1, ctx.registered.size)
            assertEquals("并发 stop() 时刚注册的接收器必须立即注销", 1, ctx.unregistered.size)
            assertTrue(ctx.registered.single() === ctx.unregistered.single())
            assertFalse(controller.refresh())
            assertTrue(changes.isEmpty())
        } finally {
            executor.shutdownNow()
        }
    }

    @Test
    fun concurrentFlipsSerializeDeliveryAndAlwaysEndAtLatestState() {
        // 第一段：确定性单消费者排空（线程 A 阻塞在首次回调中，线程 B 连续翻转后再释放）
        val enteredFirst = CountDownLatch(1)
        val releaseFirst = CountDownLatch(1)
        val delivered = Collections.synchronizedList(mutableListOf<Pair<Boolean, Boolean>>())
        val inFlight = AtomicInteger(0)
        val maxInFlight = AtomicInteger(0)
        val controller =
            PhoneKeepAliveController(
                phoneToolsEnabled = { true },
                chargingEnabled = { true },
                wifiEnabled = { true },
                clock = { 1_000L },
                scheduler = FakeScheduler { 1_000L },
                onStateChanged = { active, wake ->
                    val current = inFlight.incrementAndGet()
                    maxInFlight.accumulateAndGet(current, ::maxOf)
                    try {
                        delivered += active to wake
                        if (delivered.size == 1) {
                            enteredFirst.countDown()
                            releaseFirst.await(5, TimeUnit.SECONDS)
                        }
                    } finally {
                        inFlight.decrementAndGet()
                    }
                },
            )
        val executor = Executors.newSingleThreadExecutor()
        try {
            val firstFlip = executor.submit { controller.setWifi(true) }
            assertTrue(enteredFirst.await(5, TimeUnit.SECONDS))
            // 在线程 A 尚未退出回调时，主线程翻转回 false
            controller.setWifi(false)
            releaseFirst.countDown()
            firstFlip.get(5, TimeUnit.SECONDS)

            assertEquals(1, maxInFlight.get())
            assertEquals(listOf(true to false, false to false), delivered)
            assertEquals(controller.stateSnapshot(), delivered.last())
        } finally {
            executor.shutdownNow()
        }

        // 第二段：多线程高频并发翻转压力测试，确认无并发回调且最终送达态严格一致
        val stressInFlight = AtomicInteger(0)
        val stressMaxInFlight = AtomicInteger(0)
        val lastDelivered = AtomicReference<Pair<Boolean, Boolean>?>(null)
        val stressError = AtomicReference<Throwable?>(null)
        val stressController =
            PhoneKeepAliveController(
                phoneToolsEnabled = { true },
                chargingEnabled = { true },
                wifiEnabled = { true },
                clock = { 1_000L },
                scheduler = FakeScheduler { 1_000L },
                onStateChanged = { active, wake ->
                    val current = stressInFlight.incrementAndGet()
                    stressMaxInFlight.accumulateAndGet(current, ::maxOf)
                    try {
                        Thread.yield()
                        lastDelivered.set(active to wake)
                    } finally {
                        stressInFlight.decrementAndGet()
                    }
                },
            )
        val startGate = CountDownLatch(1)
        val doneGate = CountDownLatch(4)
        val pool = Executors.newFixedThreadPool(4)
        try {
            repeat(4) { threadIdx ->
                pool.submit {
                    try {
                        startGate.await(5, TimeUnit.SECONDS)
                        repeat(200) { iter ->
                            val value = (iter + threadIdx) % 2 == 0
                            if (threadIdx % 2 == 0) {
                                stressController.setWifi(value)
                            } else {
                                stressController.setCharging(value)
                            }
                        }
                    } catch (err: Throwable) {
                        stressError.compareAndSet(null, err)
                    } finally {
                        doneGate.countDown()
                    }
                }
            }
            startGate.countDown()
            assertTrue(doneGate.await(10, TimeUnit.SECONDS))
            assertNull(stressError.get())
            assertEquals("回调必须严格串行派发", 1, stressMaxInFlight.get())
            assertEquals(
                "最终送达快照必须与最新状态严格一致",
                stressController.stateSnapshot(),
                lastDelivered.get(),
            )
        } finally {
            pool.shutdownNow()
        }
    }
}
