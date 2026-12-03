package com.dzshzx.zeta.core

import android.content.SharedPreferences
import com.dzshzx.zeta.BuildConfig

/**
 * 设备测试（devicetest/）要等的产品计时器。测试版里可以经设置（zeta.xml）的整数项 [key]（毫秒）调短，测试照样验同一件系统行为，只是不用干等； 怎么设见
 * docs/testing.md「仪器测试」。
 */
enum class TestTimer(val key: String) {
    /** 外部入口的胶囊在最后一个调用结束后停留多久（[BridgeFocus.LINGER_MS]）。 */
    BridgeLinger("testTimerBridgeLingerMs"),

    /** zeta-hub 子进程运行满多久算稳定，连续启动失败归零（[com.dzshzx.zeta.core.hub.ZetaHubClient.STABLE_UPTIME_MS]）。 */
    HubStable("testTimerHubStableMs"),

    /** 一轮结束后后台屏幕闲置多久睡下（[com.dzshzx.zeta.phone.AgentDisplaySlot]）。 */
    AgentDisplayIdle("testTimerAgentDisplayIdleMs");

    /** 这个计时器在本包里的时长：测试版设了调短时是设的值，否则是 [default]。 */
    fun ms(default: Long): Long = TestTimers.ms(this, default)
}

/**
 * [TestTimer] 的调短值。进程起来时读一次设置（[load]，ZetaApp），设备测试改设置后冷启动测试版生效。
 *
 * 只有测试版的 [BuildConfig.TEST_TIMERS] 是 true；正式版里它是常量 false，[load] 不读设置、[ms] 总是默认值，读设置的分支被 R8 去掉。
 * `enabled` 参数只给单元测试用：测试跑在测试版上，要传 false 才测得到正式版的行为。
 */
object TestTimers {
    @Volatile private var overrides: Map<TestTimer, Long> = emptyMap()

    fun load(prefs: SharedPreferences, enabled: Boolean = BuildConfig.TEST_TIMERS) {
        if (!enabled) {
            overrides = emptyMap()
            return
        }
        val all = prefs.all
        overrides =
            TestTimer.entries
                .mapNotNull { timer ->
                    (all[timer.key] as? Number)?.toLong()?.takeIf { it > 0 }?.let { timer to it }
                }
                .toMap()
    }

    fun ms(timer: TestTimer, default: Long, enabled: Boolean = BuildConfig.TEST_TIMERS): Long =
        if (enabled) overrides[timer] ?: default else default
}
