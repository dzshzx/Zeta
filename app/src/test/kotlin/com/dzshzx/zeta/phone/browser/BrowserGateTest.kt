package com.dzshzx.zeta.phone.browser

import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import kotlin.concurrent.thread
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/** 浏览器的接管闸门：用户接管时 Claude 的浏览器操作等着，交还后继续；停止这一轮时等着的作废并交回原因；等太久交回超时的说明。 */
class BrowserGateTest {
    /** 在另一个线程里过闸门的一次浏览器操作。 */
    private class Call(gate: BrowserGate) {
        @Volatile private var result: String? = null
        private val done = CountDownLatch(1)
        private val worker =
            thread(name = "browser-gate-call") {
                result = gate.await()
                done.countDown()
            }

        /** 等到它真的停在闸门前（线程进了限时等待），不靠睡一段时间来猜。 */
        fun awaitBlocked() {
            val deadline = System.currentTimeMillis() + 5_000
            while (worker.state != Thread.State.TIMED_WAITING) {
                check(done.count == 1L) { "没在闸门前等，直接过去了：$result" }
                check(System.currentTimeMillis() < deadline) { "5 秒内没停到闸门前" }
                Thread.yield()
            }
        }

        fun result(): String? {
            assertTrue("5 秒内没从闸门出来", done.await(5, TimeUnit.SECONDS))
            return result
        }
    }

    @Test
    fun openGateLetsCallsThrough() {
        assertNull(BrowserGate().await())
    }

    @Test
    fun heldCallWaitsUntilHandedBack() {
        val gate = BrowserGate()
        gate.hold(true)
        val call = Call(gate)
        call.awaitBlocked()
        gate.hold(false)
        assertNull(call.result())
        assertNull("交还以后照常通过", gate.await())
    }

    /** 停止这一轮：等着的作废、交回原因；仍接管着，之后来的照样等，交还后通过。 */
    @Test
    fun cancelHandsTheReasonToWaitingCallsOnly() {
        val gate = BrowserGate()
        gate.hold(true)
        val first = Call(gate)
        first.awaitBlocked()
        gate.cancel("用户停止了操作")
        assertEquals("用户停止了操作", first.result())

        val next = Call(gate)
        next.awaitBlocked()
        gate.hold(false)
        assertNull(next.result())
    }

    @Test
    fun cancelWithoutTakeoverDoesNotStopLaterCalls() {
        val gate = BrowserGate()
        gate.cancel("停了")
        assertNull(gate.await())
    }

    @Test
    fun waitingTooLongGivesUp() {
        val gate = BrowserGate(timeoutMs = 50)
        gate.hold(true)
        val reason = Call(gate).result()
        assertTrue(reason, reason!!.startsWith("用户接管了浏览器") && "没有执行" in reason)
    }
}
