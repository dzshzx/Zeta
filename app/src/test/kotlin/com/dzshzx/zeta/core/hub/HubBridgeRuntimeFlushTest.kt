package com.dzshzx.zeta.core.hub

import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import org.junit.After
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Assert.fail
import org.junit.Test

class HubBridgeRuntimeFlushTest {
    private val runtime =
        HubBridgeRuntime(
            clientProvider = { error("本测试不连中枢") },
            onStartedCallback = {},
            onDeltaCallback = {},
            onEventCallback = {},
            onCloseExtra = {},
        )
    private val release = CountDownLatch(1)

    @After
    fun tearDown() {
        release.countDown()
        runtime.close()
    }

    @Test
    fun failedClientLookupReleasesPendingSettingsWrites() {
        val ops = HubConfigOps(deviceSettings = null, runtime = runtime)
        ops.setDefaultHarness("host", "codex")
        ops.setLocalHarness("host", autoTitle = false)
        runtime.flush()
        assertFalse(ops.hasPendingDefaultHarnessWrite("host"))
        assertFalse(ops.hasPendingLocalHarnessWrite("host"))
    }

    private fun occupyWorker() {
        val entered = CountDownLatch(1)
        runtime.executeTracked(runtime.workerPool) {
            entered.countDown()
            release.await(10, TimeUnit.SECONDS)
        }
        assertTrue(entered.await(5, TimeUnit.SECONDS))
    }

    @Test
    fun flushFailsWithReasonWhenTrackedTaskOutlivesDeadline() {
        occupyWorker()
        try {
            runtime.flush(50L)
            fail("在途任务未跑完时 flush 不应静默返回")
        } catch (e: IllegalStateException) {
            assertTrue(e.message.orEmpty(), e.message.orEmpty().contains("1 个在途任务"))
        }
    }

    @Test
    fun awaitIdleReturnsPendingDescriptionInsteadOfThrowing() {
        occupyWorker()
        assertNotNull(runtime.awaitIdle(50L))
        release.countDown()
        assertNull(runtime.awaitIdle(5_000L))
    }

    @Test(timeout = 10_000L)
    fun awaitIdleStopsWaitingAndKeepsInterruptFlagWhenInterrupted() {
        occupyWorker()
        Thread.currentThread().interrupt()
        val reason = runtime.awaitIdle(60_000L)
        val stillInterrupted = Thread.interrupted()
        assertTrue(reason.orEmpty(), reason.orEmpty().contains("中断"))
        assertTrue("应恢复中断标志", stillInterrupted)
    }

    @Test
    fun flushReturnsOnceQueuesDrain() {
        runtime.executeTracked(runtime.workerPool) {}
        runtime.flush(5_000L)
    }
}
