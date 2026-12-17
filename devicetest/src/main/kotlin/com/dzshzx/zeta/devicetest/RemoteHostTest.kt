package com.dzshzx.zeta.devicetest

import com.dzshzx.zeta.devicetest.kit.ColdStart
import com.dzshzx.zeta.devicetest.kit.FakeClaude
import com.dzshzx.zeta.devicetest.kit.FakeLog
import com.dzshzx.zeta.devicetest.kit.RemoteHost
import com.dzshzx.zeta.devicetest.kit.Step
import com.dzshzx.zeta.devicetest.kit.Zeta
import com.dzshzx.zeta.devicetest.kit.ZetaRule
import com.dzshzx.zeta.devicetest.kit.turn
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test

/**
 * 远程直连 SSH 会话（不依赖手机 Debian）：侧栏切到一台隔离的远程直连测试主机（[RemoteHost]），冷启动后经 Zeta 内置 SSH 直连跑通一轮假 Claude
 * 对话，核对收到正常回答且测试版进程树下没有外部 `ssh` 子进程。
 */
@ColdStart
class RemoteHostTest {
    @get:Rule val zeta = ZetaRule()

    @Test
    fun directSshSessionCompletesTurn() {
        FakeClaude.play(turn("假 Claude · 远程", Step.text("远程主机上的假 Claude 答一轮。")))
        RemoteHost.use("r-phonetest")
        try {
            Zeta.coldStart()
            RemoteHost.authorizeZetaKey()
            val log = FakeLog()
            Zeta.send("remote-host-1")
            val result = log.awaitResult(1, 30_000)
            assertFalse("远程直连这一轮不该出错：$result", result.getBoolean("is_error"))
            assertTrue("远程直连回答不对：$result", result.optString("result").contains("答一轮"))
            val ssh = RemoteHost.appSshPids()
            assertTrue("直连模式下测试版底下不应有外部 ssh 子进程：$ssh", ssh.isEmpty())
        } finally {
            RemoteHost.dropConnections()
        }
    }
}
