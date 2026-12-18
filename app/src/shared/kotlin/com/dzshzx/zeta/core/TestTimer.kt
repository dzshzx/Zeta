package com.dzshzx.zeta.core

/**
 * 设备测试（devicetest/）要等的产品计时器：测试版里可以经设置（zeta.xml）的整数项 [key]（毫秒）调短，测试照样验同一件系统行为，只是不用干等； 怎么设见
 * docs/testing.md「仪器测试」。
 *
 * 本文件所在的 app/src/shared/kotlin 同时编进应用和设备测试（两边的 build.gradle.kts 都把它加进源码目录），键名只此一份：应用照它读
 * （core/TestTimers.kt），设备测试照它写（devicetest 的 kit/Prefs.kt）。这里只放两边都要的名字，不引用应用里的别的类。
 */
enum class TestTimer(val key: String) {
    /** 外部入口的胶囊在最后一个调用结束后停留多久（BridgeFocus.LINGER_MS，正式版 30 秒）。 */
    BridgeLinger("testTimerBridgeLingerMs"),

    /** zeta-hub 子进程运行满多久算稳定、连续启动失败归零（ZetaHubClient.STABLE_UPTIME_MS，正式版 30 秒）。 */
    HubStable("testTimerHubStableMs"),

    /** 一轮结束后后台屏幕闲置多久睡下（AgentDisplaySlot，正式版 10 分钟）。 */
    AgentDisplayIdle("testTimerAgentDisplayIdleMs"),

    /** 内置浏览器闲置多久收掉 WebView 和离屏窗口（AgentBrowser.IDLE_RELEASE_MS，正式版 15 分钟）。 */
    BrowserIdle("testTimerBrowserIdleMs"),

    /** 没人用的后台屏幕留多久收掉（PhoneHost.UNHELD_LIMIT_MS，正式版 30 分钟）。 */
    AgentDisplayUnheld("testTimerAgentDisplayUnheldMs"),
}
