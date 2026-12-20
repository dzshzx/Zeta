package com.dzshzx.zeta.devicetest

import com.dzshzx.zeta.devicetest.kit.ColdStart
import com.dzshzx.zeta.devicetest.kit.FakeAgy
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

/** 远程直连 SSH 会话：侧栏切到一台隔离的远程直连测试主机（[RemoteHost]），冷启动后经 Zeta 内置 SSH 直连跑通一轮假 AGY 对话，核对收到正常回答。 */
@ColdStart
class RemoteHostTest {
    @get:Rule val zeta = ZetaRule()

    @Test
    fun directSshSessionCompletesTurn() {
        FakeAgy.play(turn("假 AGY · 远程", Step.text("远程主机上的假 AGY 答一轮。")))
        RemoteHost.use("r-phonetest")
        try {
            Zeta.coldStart()
            RemoteHost.authorizeZetaKey()
            val log = FakeLog()
            Zeta.send("remote-host-1")
            val result = log.awaitResult(1, 30_000)
            assertFalse(
                "远程直连这一轮不该出错：$result",
                result.getJSONObject("payload").optBoolean("is_error"),
            )
            val answer = log.assistantText()
            assertTrue("远程直连回答不对：$answer（结果 $result）", answer.contains("答一轮"))
        } finally {
            RemoteHost.dropConnections()
        }
    }
}
