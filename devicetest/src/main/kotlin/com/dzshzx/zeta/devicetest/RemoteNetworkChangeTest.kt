package com.dzshzx.zeta.devicetest

import com.dzshzx.zeta.devicetest.kit.ColdStart
import com.dzshzx.zeta.devicetest.kit.Device
import com.dzshzx.zeta.devicetest.kit.FakeClaude
import com.dzshzx.zeta.devicetest.kit.LoopbackHost
import com.dzshzx.zeta.devicetest.kit.Step
import com.dzshzx.zeta.devicetest.kit.Zeta
import com.dzshzx.zeta.devicetest.kit.ZetaRule
import com.dzshzx.zeta.devicetest.kit.turn
import com.dzshzx.zeta.devicetest.kit.waitFor
import com.dzshzx.zeta.devicetest.kit.waitUntil
import org.json.JSONObject
import org.junit.Rule
import org.junit.Test

/**
 * 手机换网络时，Zeta 关掉经 Debian 连远程主机的 ssh 主连接：侧栏切到设备自己的 Debian（经 Debian 的 OpenSSH，同 [RemoteHostTest]），等
 * Debian 里有了 Zeta 的 ControlMaster 主连接，开关一次飞行模式（系统的默认网络回调报断网、恢复），核对 Zeta 自己关掉了这条主连接（连的是
 * 127.0.0.1，换网络本身断不了它，主连接没了只能是 Zeta 关的）。开关飞行模式会断掉设备的网络，只在模拟器上跑。
 *
 * 只留手机系统这一段：系统网络回调 → 中枢 drop_all → 主连接被关。哪些回调要断开重连由 NetworkChangeTest 测；关掉主连接、重连后接回同一个托管进程、下一轮答完，由
 * Go 的 hub/remote_e2e_linux_test.go（TestConversationViaDebianOpenSSH）测。
 */
@ColdStart
class RemoteNetworkChangeTest {
    @get:Rule val zeta = ZetaRule()

    @Test
    fun airplaneModeDropsControlMaster() {
        FakeClaude.play(turn("假 Claude · 远程", Step.text("远程主机上的假 Claude 答一轮。")))
        LoopbackHost.use("r-phonetest", via = "debian")
        try {
            // 远程主机的设置只在测试版起来时读：显式冷启动
            Zeta.coldStart()
            val before =
                waitFor("Debian 里有 Zeta 的 ssh 主连接（经 Debian 的 OpenSSH 连那台主机）", 30_000, 300) {
                    LoopbackHost.controlMasters().ifEmpty { null }
                }
            toggleAirplaneMode()
            waitUntil("换网络后原来的主连接 $before 被 Zeta 关掉", 20_000, 300) {
                before.none(Zeta::alive)
            }
        } finally {
            LoopbackHost.dropConnections()
        }
    }

    /** 开一次飞行模式，等测试版自己收到默认网络断开的回调，再关掉：系统在恢复时报 onAvailable，Zeta 据此断开重连。 */
    private fun toggleAirplaneMode() {
        try {
            // 设备的时钟按秒取，往前退一秒：日志里比它晚的「默认网络断开」只能是这次开飞行模式报的
            val since = (Device.sh("date +%s").trim().toLong() - 1) * 1000
            Device.sh("cmd connectivity airplane-mode enable")
            waitUntil("测试版收到默认网络断开的回调（运行日志「默认网络断开」）", 15_000) {
                lostSince(since)
            }
        } finally {
            Device.sh("cmd connectivity airplane-mode disable")
        }
    }

    /** 测试版运行日志（每行 `{"t":毫秒,…,"m":"…"}`）里有 [since] 毫秒以后报的默认网络断开。 */
    private fun lostSince(since: Long): Boolean =
        Zeta.events(100).lines().any { line ->
            val e = runCatching { JSONObject(line) }.getOrNull()
            e != null && e.optLong("t") >= since && e.optString("m").startsWith("默认网络断开")
        }
}
