package com.dzshzx.zeta.phone

import android.graphics.PixelFormat
import android.media.ImageReader
import android.os.Handler
import android.os.HandlerThread
import com.dzshzx.zeta.RobolectricTests
import com.dzshzx.zeta.core.joinThreadsNamed
import java.io.ByteArrayOutputStream
import java.io.InputStream
import java.io.OutputStream
import java.util.concurrent.CopyOnWriteArrayList
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.experimental.categories.Category
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/** 真的 [VirtualScreen] 配一个假的辅助进程：睡和醒的每条路都要按先后通知到，包括绕过 [AgentDisplaySlot] 的全屏查看。 */
@RunWith(RobolectricTestRunner::class)
@Category(RobolectricTests::class)
@Config(sdk = [37])
class VirtualScreenPowerTest {
    /** 按先后记下发给辅助进程的命令和两个通知。 */
    private val log = CopyOnWriteArrayList<String>()
    private val monitor = VirtualScreen.StartupMonitor(t0 = 0, nowMs = { 0 })
    private val replies =
        hashMapOf(
            "sleep" to VdHelper.ASLEEP,
            "wake" to VdHelper.AWAKE,
            "move 42 0" to VdHelper.MOVED,
            "release" to "",
        )
    private val worker = HandlerThread("test-frames").apply { start() }
    private val screen =
        VirtualScreen(
                displayId = 7,
                width = 100,
                height = 200,
                reader = ImageReader.newInstance(100, 200, PixelFormat.RGBA_8888, 3),
                worker = worker,
                handler = Handler(worker.looper),
                process = HelperProcess(),
            )
            .also {
                monitor.displayId = 7
                monitor.screen.set(it)
                it.beforeWake = { log += "beforeWake" }
                it.onAsleep = { log += "onAsleep(${it.asleep.value})" }
            }

    private inner class HelperProcess : Process() {
        private val input =
            object : OutputStream() {
                private val line = ByteArrayOutputStream()

                override fun write(b: Int) {
                    if (b != '\n'.code) return line.write(b)
                    val command = line.toString().also { line.reset() }
                    log += command
                    monitor.onLine(replies.getValue(command))
                }
            }

        override fun getOutputStream(): OutputStream = input

        override fun getInputStream(): InputStream = InputStream.nullInputStream()

        override fun getErrorStream(): InputStream = InputStream.nullInputStream()

        override fun waitFor(): Int = 0

        override fun exitValue(): Int = 0

        override fun destroy() = Unit
    }

    @After
    fun tearDown() {
        screen.release()
    }

    @Test
    fun tellsOnceAsleepAndBeforeWaking() {
        screen.sleep()
        assertEquals(listOf("sleep", "onAsleep(true)"), log)
        screen.sleep()
        assertEquals("已经睡着就不再通知", 2, log.size)

        log.clear()
        assertTrue(screen.wake())
        assertFalse(screen.asleep.value)
        assertEquals(listOf("beforeWake", "wake"), log)
        assertTrue(screen.wake())
        assertEquals("本来就醒着不通知", 2, log.size)
    }

    @Test
    fun unconfirmedSleepDoesNotCount() {
        replies["sleep"] = VdHelper.ERROR + "boom"
        screen.sleep()
        assertEquals(listOf("sleep"), log)
        assertFalse(screen.asleep.value)
    }

    @Test
    fun failedWakeCountsAsStillAsleep() {
        screen.sleep()
        log.clear()
        replies["wake"] = VdHelper.ERROR + "boom"
        assertFalse(screen.wake())
        assertEquals(listOf("beforeWake", "wake", "onAsleep(true)"), log)
    }

    @Test
    fun fullScreenViewingWakesAndSleepsThroughTheSameSteps() {
        screen.sleep()
        log.clear()

        val stop = screen.watch(intervalMs = 100, keepAwake = true)
        joinThreadsNamed("zeta-background-power")
        assertFalse("全屏查看把它唤醒了", screen.asleep.value)
        assertEquals(listOf("beforeWake", "wake"), log)

        log.clear()
        stop()
        joinThreadsNamed("zeta-background-power")
        assertTrue("看完睡回去了", screen.asleep.value)
        assertEquals(listOf("sleep", "onAsleep(true)"), log)
    }

    @Test
    fun watchSpecAggregationPreservesFullResolutionAndFastestInterval() {
        val mini = VirtualScreen.WatchSpec(intervalMs = 200L, maxHeight = 640)
        val live = VirtualScreen.WatchSpec(intervalMs = 33L, maxHeight = 0)
        val recorder = VirtualScreen.WatchSpec(intervalMs = 66L, maxHeight = 0)

        assertEquals(null, VirtualScreen.aggregateWatchSpecs(emptyList()))
        assertEquals(mini, VirtualScreen.aggregateWatchSpecs(listOf(mini)))
        assertEquals(
            VirtualScreen.WatchSpec(intervalMs = 33L, maxHeight = 0),
            VirtualScreen.aggregateWatchSpecs(listOf(mini, live)),
        )
        assertEquals(
            VirtualScreen.WatchSpec(intervalMs = 66L, maxHeight = 0),
            VirtualScreen.aggregateWatchSpecs(listOf(mini, recorder)),
        )
        assertEquals(
            VirtualScreen.WatchSpec(intervalMs = 33L, maxHeight = 0),
            VirtualScreen.aggregateWatchSpecs(listOf(mini, live, recorder)),
        )
    }

    @Test
    fun moveTaskToDisplayDelegatesToVdHelperAtmCommand() {
        assertTrue(screen.moveTaskToDisplay(42, 0))
        assertEquals(listOf("move 42 0"), log)

        log.clear()
        replies["move 42 0"] = VdHelper.ERROR + "not found"
        assertFalse(screen.moveTaskToDisplay(42, 0))
        assertEquals(listOf("move 42 0"), log)
    }
}
