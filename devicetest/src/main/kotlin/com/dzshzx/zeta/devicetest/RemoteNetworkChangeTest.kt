package com.dzshzx.zeta.devicetest

import com.dzshzx.zeta.devicetest.kit.ColdStart
import com.dzshzx.zeta.devicetest.kit.Device
import com.dzshzx.zeta.devicetest.kit.FakeAgy
import com.dzshzx.zeta.devicetest.kit.FakeLog
import com.dzshzx.zeta.devicetest.kit.RemoteHost
import com.dzshzx.zeta.devicetest.kit.Step
import com.dzshzx.zeta.devicetest.kit.Zeta
import com.dzshzx.zeta.devicetest.kit.ZetaRule
import com.dzshzx.zeta.devicetest.kit.turn
import com.dzshzx.zeta.devicetest.kit.waitUntil
import org.json.JSONObject
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test

/**
 * 手机换网络后，Zeta 断掉旧直连 SSH 会话并自动恢复：侧栏切到隔离的远程直连测试主机（[RemoteHost]），先跑完第一轮确认连接建立，开关一次飞行模式
 * （系统的默认网络回调报断网、恢复），再发第二轮并核对重连后正常答完。开关飞行模式会断掉设备的网络，只在模拟器上跑。
 */
@ColdStart
class RemoteNetworkChangeTest {
    @get:Rule val zeta = ZetaRule()

    @Test
    fun airplaneModeReconnectsDirectSession() {
        FakeAgy.play(
            turn("假 AGY · 断网前", Step.text("断网前的第一轮回答。")),
            turn("假 AGY · 恢复后", Step.text("恢复后的第二轮回答。")),
        )
        RemoteHost.use("r-phonetest")
        try {
            Zeta.coldStart()
            RemoteHost.authorizeZetaKey()
            val log = FakeLog()

            Zeta.send("net-before")
            val first = log.awaitResult(1, 30_000)
            assertFalse("断网前第一轮不该出错：$first", first.getJSONObject("payload").optBoolean("is_error"))

            toggleAirplaneMode()

            Zeta.send("net-after")
            val second = log.awaitResult(2, 40_000)
            assertFalse(
                "网络恢复后第二轮不该出错：$second",
                second.getJSONObject("payload").optBoolean("is_error"),
            )
            val answer = log.assistantText()
            assertTrue("网络恢复后第二轮回答不对：$answer（结果 $second）", answer.contains("恢复后的第二轮"))
        } finally {
            RemoteHost.dropConnections()
        }
    }

    /** 开一次飞行模式，等测试版自己收到默认网络断开的回调，再关掉：系统在恢复时报 onAvailable，Zeta 据此断开重连。 */
    private fun toggleAirplaneMode() {
        try {
            val since = System.currentTimeMillis()
            Device.sh("cmd connectivity airplane-mode enable")
            waitUntil("测试版收到默认网络断开的回调（运行日志「默认网络断开」）", 15_000) {
                lostSince(since)
            }
        } finally {
            Device.sh("cmd connectivity airplane-mode disable")
        }
    }

    private fun lostSince(since: Long): Boolean =
        Zeta.events(100).lines().any { line ->
            val e = runCatching { JSONObject(line) }.getOrNull()
            e != null && e.optLong("t") >= since && e.optString("m").startsWith("默认网络断开")
        }
}
