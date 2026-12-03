package com.dzshzx.zeta.core

import android.app.Application
import android.content.Context
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.BuildConfig
import java.io.File
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/** 设备测试调短计时器（[TestTimers]）：测试版认设置里的调短值，正式版（开关是常量 false）不认。 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [37])
class TestTimersTest {
    private val prefs =
        ApplicationProvider.getApplicationContext<Application>()
            .getSharedPreferences(Settings.FILE, Context.MODE_PRIVATE)

    @After fun reset() = TestTimers.load(prefs.apply { edit().clear().commit() })

    @Test
    fun testBuildUsesTheShortenedTimers() {
        prefs
            .edit()
            .putInt(TestTimer.BridgeLinger.key, 1_500)
            .putInt(TestTimer.HubStable.key, 0) // 不是正数：照默认
            .commit()
        assertTrue(BuildConfig.TEST_TIMERS)
        TestTimers.load(prefs)
        assertEquals(1_500L, TestTimer.BridgeLinger.ms(BridgeFocus.LINGER_MS))
        assertEquals(30_000L, TestTimer.HubStable.ms(30_000L))
        assertEquals(600_000L, TestTimer.AgentDisplayIdle.ms(600_000L))
    }

    @Test
    fun releaseBuildIgnoresTheSetting() {
        prefs.edit().putInt(TestTimer.BridgeLinger.key, 1_500).commit()
        // 正式版读设置时什么也不记下
        TestTimers.load(prefs, enabled = false)
        assertEquals(
            BridgeFocus.LINGER_MS,
            TestTimers.ms(TestTimer.BridgeLinger, BridgeFocus.LINGER_MS),
        )
        // 测试版记下的调短值，正式版的读法也不用
        TestTimers.load(prefs)
        assertEquals(
            BridgeFocus.LINGER_MS,
            TestTimers.ms(TestTimer.BridgeLinger, BridgeFocus.LINGER_MS, enabled = false),
        )
    }

    /** 设备测试（devicetest/ 的 kit/Prefs.kt）照同样的键名写调短值：键名改了两边一起改。 */
    @Test
    fun deviceTestsUseTheSameKeys() {
        val kit =
            File("../devicetest/src/main/kotlin/com/dzshzx/zeta/devicetest/kit/Prefs.kt").readText()
        for (timer in TestTimer.entries) {
            assertTrue(
                "devicetest 里没有 ${timer.name}(\"${timer.key}\")",
                kit.contains("${timer.name}(\"${timer.key}\")"),
            )
        }
    }
}
