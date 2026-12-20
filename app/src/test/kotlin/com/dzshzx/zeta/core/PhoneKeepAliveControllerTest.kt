package com.dzshzx.zeta.core

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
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
        val controller =
            PhoneKeepAliveController(
                phoneToolsEnabled = { phoneTools },
                chargingEnabled = { chargingPref },
                wifiEnabled = { wifiPref },
                clock = { 1_000L },
                onChanged = { changes += it },
            )

        assertFalse(controller.isActive)
        controller.setCharging(true)
        assertFalse(controller.isActive)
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

        controller.enableTemporary(PhoneKeepAliveController.TEMP_30_MIN_MS)
        assertTrue(controller.isActive)
        assertEquals(PhoneKeepAliveController.TEMP_30_MIN_MS, controller.temporaryRemainingMs())
        assertEquals(listOf(true), changes)
        assertEquals(1, scheduler.pendingCount())

        now += 10 * 60_000L
        assertEquals(20 * 60_000L, controller.temporaryRemainingMs())
        scheduler.runDue()
        assertTrue(controller.isActive)

        now += 20 * 60_000L
        scheduler.runDue()
        assertFalse(controller.isActive)
        assertEquals(0L, controller.temporaryRemainingMs())
        assertEquals(listOf(true, false), changes)

        controller.enableTemporary(PhoneKeepAliveController.TEMP_2_HOUR_MS)
        assertTrue(controller.isActive)
        controller.clearTemporary()
        assertFalse(controller.isActive)
        assertEquals(0L, controller.temporaryRemainingMs())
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

        // 激活 120s 唤醒租约
        controller.activateWakeLease(120_000L)
        assertTrue(controller.isActive)
        assertTrue(controller.isWakeLeaseActive)
        assertEquals(listOf(true), changes)

        // 较短的 activate 不会缩短已有更长租约
        now += 10_000L
        controller.activateWakeLease(30_000L)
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
}
