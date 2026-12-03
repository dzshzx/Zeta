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
import org.junit.Assert.assertEquals
import org.junit.Rule
import org.junit.Test

/**
 * 远程主机经 Debian 的 OpenSSH（只留手机系统这一段接线）：侧栏切到一台经 Debian 连的远程主机（设备自己的 Debian，见 [LoopbackHost]），冷启动后应用经
 * su 进 Debian 的 chroot 起 ssh（订阅那台的会话列表），核对测试版底下有 ssh 子进程、它们跑在 Debian 的根目录里。
 *
 * 对话经 OpenSSH（ControlMaster）答一轮、掐断 ssh 客户端后自动重连、接回同一个托管进程、第二轮答完，由 Go 的 hub/remote_e2e_linux_test.go
 * （TestConversationViaDebianOpenSSH）测。
 */
@ColdStart
class RemoteHostTest {
    @get:Rule val zeta = ZetaRule()

    @Test
    fun sshRunsInsideDebian() {
        // 免得有对话时起真的 Claude
        FakeClaude.play(turn("假 Claude · 远程", Step.text("远程主机上的假 Claude 答一轮。")))
        LoopbackHost.use("r-phonetest")
        try {
            // 远程主机的设置只在测试版起来时读：显式冷启动
            Zeta.coldStart()
            val pids =
                waitFor("测试版底下有 ssh 进程（经 Debian 的 OpenSSH 连那台主机）", 30_000, 300) {
                    LoopbackHost.appSshPids().ifEmpty { null }
                }
            for (p in pids) {
                val root = Device.run("readlink /proc/$p/root").out.trim()
                assertEquals("ssh 进程 $p 的根目录不是 Debian", Zeta.ROOTFS, root)
            }
        } finally {
            LoopbackHost.dropConnections()
        }
    }
}
