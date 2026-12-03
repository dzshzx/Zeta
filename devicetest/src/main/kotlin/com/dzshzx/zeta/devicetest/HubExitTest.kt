package com.dzshzx.zeta.devicetest

import com.dzshzx.zeta.devicetest.kit.ColdStart
import com.dzshzx.zeta.devicetest.kit.Device
import com.dzshzx.zeta.devicetest.kit.HubExits
import com.dzshzx.zeta.devicetest.kit.TestTimer
import com.dzshzx.zeta.devicetest.kit.Zeta
import com.dzshzx.zeta.devicetest.kit.ZetaAccessibility
import com.dzshzx.zeta.devicetest.kit.ZetaRule
import com.dzshzx.zeta.devicetest.kit.processAgeMs
import com.dzshzx.zeta.devicetest.kit.shortenTimers
import com.dzshzx.zeta.devicetest.kit.waitFor
import com.dzshzx.zeta.devicetest.kit.waitUntil
import com.dzshzx.zeta.devicetest.kit.within
import org.junit.Assert.assertTrue
import org.junit.Assert.fail
import org.junit.Rule
import org.junit.Test

/**
 * zeta-hub 子进程意外退出时应用跟着退出、由系统拉起（进程被杀、系统按绑着的无障碍服务重新拉起应用，原生 Android 就能代表）。 子进程「稳定运行」的门槛
 * （[TestTimer.HubStable]，正式版 30 秒）调短到 [STABLE_MS]，冷启动后只往启用列表里追加测试版的无障碍服务，等子进程就绪并运行过门槛， 经 root 按进程号
 * kill -9 子进程（只杀它，不 force-stop），核对应用进程跟着退出、系统把应用重新拉起、无障碍服务仍启用。结束时把退出记录放回开跑前的样子。
 *
 * 退出记录怎么算（先落盘再结束应用、很快退出算连续启动失败、到上限不再跟着退出）由 ZetaHubClientTest 管，运行日志里那一条由 HubExitLogLinesTest 管，
 * 诊断页「zeta-hub 子进程」一组和退出详情由 HubExitsPageTest 管。不开对话，没有要删的测试会话。
 */
// 调短了只在进程起来时读的计时器
@ColdStart
class HubExitTest {
    @get:Rule val zeta = ZetaRule()

    @Test
    fun appFollowsTheHubOutAndTheSystemRelaunchesIt() {
        shortenTimers(TestTimer.HubStable to STABLE_MS.toInt())
        // 停下测试版再存记录，之后不再 force-stop：累计启动次数再加一就是这次打开的进程起的子进程就绪了
        val saved = HubExits.save(stopFirst = true)
        try {
            Device.sh("input keyevent KEYCODE_WAKEUP; wm dismiss-keyguard")
            Zeta.launch()
            Zeta.composer()
            ZetaAccessibility.enable()
            waitUntil("测试版的无障碍服务启用", 20_000) { ZetaAccessibility.enabled() }
            if (!within("zeta-hub 子进程就绪", 60_000) { HubExits.starts() > saved.starts })
                fail(
                    "60 秒没等到 zeta-hub 子进程就绪：退出记录 ${HubExits.describe()}，开跑前 starts=${saved.starts}",
                )
            val app = waitFor("测试版的进程", 10_000) { Zeta.pid() }
            val hub = waitFor("测试版的 zeta-hub 子进程", 10_000) { Zeta.hubPid() }
            waitUntil("zeta-hub（pid $hub）运行满 $STABLE_MS 毫秒", STABLE_MS + 30_000, 100) {
                (processAgeMs(hub) ?: 0) > STABLE_MS + MARGIN_MS
            }
            assertTrue("应用进程 $app 在杀子进程之前就没了", Zeta.alive(app))

            Device.sh("kill -9 $hub")
            waitUntil("kill -9 zeta-hub 后应用进程 $app 跟着退出", 15_000, 100) { !Zeta.alive(app) }
            waitFor("系统把应用重新拉起来（新的进程）", 60_000) { Zeta.pid()?.takeIf { it != app } }
            if (!within("应用被拉起后无障碍服务仍启用", 20_000) { ZetaAccessibility.enabled() })
                fail("应用被拉起后无障碍服务不在启用状态：${ZetaAccessibility.describe()}")
        } finally {
            HubExits.restore(saved)
        }
    }

    private companion object {
        const val STABLE_MS = 2_000L

        /** 应用从起完子进程那一刻开始算运行时长，比 /proc 里的进程年龄晚起几毫秒：多等这一点，免得卡在门槛上被当成启动失败。 */
        const val MARGIN_MS = 300L
    }
}
