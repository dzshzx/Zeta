package com.dzshzx.zeta.core

import android.app.Application
import android.content.Context
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.BuildConfig
import com.dzshzx.zeta.RobolectricTests
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.experimental.categories.Category
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/** 设备测试调短计时器（[TestTimers]）：测试版认设置里的调短值，正式版（开关是常量 false）不认。 */
@RunWith(RobolectricTestRunner::class)
@Category(RobolectricTests::class)
@Config(sdk = [37])
class TestTimersTest {
    private val prefs =
        ApplicationProvider.getApplicationContext<Application>()
            .getSharedPreferences(Settings.FILE, Context.MODE_PRIVATE)

    @After fun reset() = TestTimers.load(prefs.apply { edit().clear().commit() }.all)

    @Test
    fun testBuildUsesTheShortenedTimers() {
        prefs
            .edit()
            .putInt(TestTimer.BridgeLinger.key, 1_500)
            .putInt(TestTimer.HubStable.key, 0) // 不是正数：照默认
            .commit()
        assertTrue(BuildConfig.TEST_BUILD)
        TestTimers.load(prefs.all)
        assertEquals(1_500L, TestTimer.BridgeLinger.ms(BridgeFocus.LINGER_MS))
        assertEquals(30_000L, TestTimer.HubStable.ms(30_000L))
        assertEquals(600_000L, TestTimer.AgentDisplayIdle.ms(600_000L))
    }

    @Test
    fun releaseBuildIgnoresTheSetting() {
        prefs.edit().putInt(TestTimer.BridgeLinger.key, 1_500).commit()
        // 正式版读设置时什么也不记下
        TestTimers.load(prefs.all, enabled = false)
        assertEquals(
            BridgeFocus.LINGER_MS,
            TestTimers.ms(TestTimer.BridgeLinger, BridgeFocus.LINGER_MS),
        )
        // 测试版记下的调短值，正式版的读法也不用
        TestTimers.load(prefs.all)
        assertEquals(
            BridgeFocus.LINGER_MS,
            TestTimers.ms(TestTimer.BridgeLinger, BridgeFocus.LINGER_MS, enabled = false),
        )
    }
}
