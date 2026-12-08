package com.dzshzx.zeta.assistant

import android.os.Looper
import com.dzshzx.zeta.RobolectricTests
import com.dzshzx.zeta.core.awaitMain
import com.dzshzx.zeta.core.joinThreadsNamed
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicInteger
import kotlinx.coroutines.runBlocking
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.experimental.categories.Category
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config

/**
 * 一次唤起采到的屏幕：系统分几份交来应用内容（份数随第一份告诉），交齐才算不再等；同一份不收两次，最多等 4 份； 浮窗关了以后迟到的不收；读出错也算交了。读内容在后台线程上，结果投回主线程。
 */
@RunWith(RobolectricTestRunner::class)
@Category(RobolectricTests::class)
@Config(sdk = [37])
class AssistCaptureTest {
    private fun capture(apps: List<ScreenApp> = emptyList()) =
        AssistCapture("c1", apps, waitingAssist = true, waitingScreenshot = true)

    private fun screen(pkg: String) = ScreenApp(pkg, pkg, lines = listOf("$pkg 的内容"))

    /** 等后台读完、投回主线程的那一步也做完。 */
    private fun settled() {
        joinThreadsNamed("zeta-assist-read")
        shadowOf(Looper.getMainLooper()).idle()
    }

    @Test
    fun waitsUntilEveryAnnouncedPartArrives() {
        val capture = capture()
        capture.acceptAssist(index = 0, count = 2, focused = true) { screen("com.a") }
        settled()
        assertEquals(listOf("com.a"), capture.apps.map { it.packageName })
        assertTrue("两份才到一份", capture.waitingAssist)

        capture.acceptAssist(index = 1, count = 2, focused = false) { screen("com.b") }
        awaitMain { !capture.waitingAssist }
        assertEquals(listOf("com.a", "com.b"), capture.apps.map { it.packageName })
    }

    @Test
    fun theSamePartIsTakenOnce() {
        val capture = capture()
        val reads = AtomicInteger()
        repeat(2) {
            capture.acceptAssist(index = 0, count = 2, focused = true) {
                reads.incrementAndGet()
                screen("com.a")
            }
        }
        settled()
        assertEquals(1, reads.get())
        assertEquals(1, capture.apps.size)
        assertTrue("重复的一份不算第二份", capture.waitingAssist)
    }

    /** 系统说的份数再多，最多等 4 份。 */
    @Test
    fun waitsForAtMostFourParts() {
        val capture = capture()
        repeat(4) { index ->
            capture.acceptAssist(index, count = 10, focused = index == 0) { screen("com.p$index") }
        }
        awaitMain { !capture.waitingAssist }
        assertEquals(4, capture.apps.size)
    }

    /** 读出错的那一份照样算交了，不会一直等。 */
    @Test
    fun aFailedReadStillCounts() {
        val capture = capture()
        capture.acceptAssist(index = 0, count = 1, focused = true) { error("读不了") }
        awaitMain { !capture.waitingAssist }
        assertEquals(emptyList<ScreenApp>(), capture.apps)
    }

    /** 读到一半浮窗关了：读完的结果不再放进来，关了以后来的也不读。 */
    @Test
    fun nothingIsTakenAfterClose() {
        val capture = capture(listOf(ScreenApp("com.a", "A")))
        val reading = CountDownLatch(1)
        val release = CountDownLatch(1)
        capture.acceptAssist(index = 0, count = 2, focused = true) {
            reading.countDown()
            release.await(5, TimeUnit.SECONDS)
            screen("com.a")
        }
        assertTrue(reading.await(5, TimeUnit.SECONDS))
        capture.close()
        release.countDown()
        settled()
        assertEquals("只有包名的占位没被换掉", listOf(ScreenApp("com.a", "A")), capture.apps)
        assertFalse(capture.waitingAssist || capture.waitingScreenshot)

        val reads = AtomicInteger()
        capture.acceptAssist(index = 1, count = 2, focused = false) {
            reads.incrementAndGet()
            screen("com.b")
        }
        settled()
        assertEquals(0, reads.get())
        assertEquals(1, capture.apps.size)
    }

    @Test
    fun noScreenshotStopsWaitingForIt() {
        val capture = capture()
        capture.acceptScreenshot(null)
        assertFalse(capture.waitingScreenshot)
        assertTrue(capture.waitingAssist)
    }

    /** 发送时等不齐就不等了：过了时限两样都算到齐，[AssistCapture.empty] 据此判断。 */
    @Test
    fun settleGivesUpAfterTheTimeout() {
        val capture = capture()
        runBlocking { capture.settle(timeoutMs = 50) }
        assertFalse(capture.waitingAssist || capture.waitingScreenshot)
        assertTrue(capture.empty)
    }
}
