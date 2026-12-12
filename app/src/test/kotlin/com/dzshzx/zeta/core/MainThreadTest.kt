package com.dzshzx.zeta.core

import android.os.Looper
import com.dzshzx.zeta.RobolectricTests
import java.util.concurrent.atomic.AtomicBoolean
import java.util.concurrent.atomic.AtomicReference
import kotlin.concurrent.thread
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.experimental.categories.Category
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config

/** Robolectric 里测试跑在主线程上，主线程的消息要手动放（idle）：用它摆出“主线程忙着、没空执行”的情形。 */
@RunWith(RobolectricTestRunner::class)
@Category(RobolectricTests::class)
@Config(sdk = [37])
class MainThreadTest {
    private fun <T> fromWorker(call: () -> T): Result<T> {
        val result = AtomicReference<Result<T>>()
        val worker = thread { result.set(runCatching(call)) }
        while (worker.isAlive) {
            shadowOf(Looper.getMainLooper()).idle()
            Thread.sleep(5)
        }
        return result.get()
    }

    @Test
    fun runsOnTheMainThreadAndReturnsTheValue() {
        val result = fromWorker { onMain { Looper.myLooper() == Looper.getMainLooper() } }
        assertEquals(true, result.getOrThrow())
        assertEquals(3, onMain { 1 + 2 })
    }

    @Test
    fun theBlocksOwnExceptionComesOutUnwrapped() {
        val failure = fromWorker {
            onMain { throw IllegalStateException("页面已经关掉了") }
        }
            .exceptionOrNull()
        assertTrue(
            failure.toString(),
            failure is IllegalStateException && failure.message == "页面已经关掉了",
        )
    }

    @Test
    fun aTimedOutTaskIsWithdrawnBeforeItRuns() {
        val ran = AtomicBoolean(false)
        val failure = AtomicReference<Throwable>()
        val worker = thread {
            failure.set(runCatching { onMain(50) { ran.set(true) } }.exceptionOrNull())
        }
        worker.join(5_000)
        assertTrue(failure.get().toString(), failure.get() is MainThreadTimeout)
        shadowOf(Looper.getMainLooper()).idle()
        assertFalse(ran.get())
    }
}
