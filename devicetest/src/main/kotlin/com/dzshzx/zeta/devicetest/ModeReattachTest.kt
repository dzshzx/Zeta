package com.dzshzx.zeta.devicetest

import com.dzshzx.zeta.devicetest.kit.Device
import com.dzshzx.zeta.devicetest.kit.FakeClaude
import com.dzshzx.zeta.devicetest.kit.FakeLog
import com.dzshzx.zeta.devicetest.kit.Step
import com.dzshzx.zeta.devicetest.kit.Zeta
import com.dzshzx.zeta.devicetest.kit.ZetaRule
import com.dzshzx.zeta.devicetest.kit.turn
import com.dzshzx.zeta.devicetest.kit.waitFor
import com.dzshzx.zeta.devicetest.kit.waitUntil
import org.json.JSONObject
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test

/**
 * 强行停掉测试版不会结束 Debian 里托管的 Claude Code 进程（force-stop 只结束应用自己的进程，原生 Android 就能代表）：测试版换用假 Claude，发一条；
 * 回答到一半（剧本在这里等标记）am force-stop 测试版，等应用进程没了，核对托管目录记的进程还在；再放标记，它照样把这一轮答完 （日志里有第二句和 result）。
 *
 * 接回以后权限模式照旧、冷启动后在后台打开还在回答的对话，由 hub 的 TestReattachedConversationKeepsTheUsersMode 测。 假 Claude
 * 不写会话记录，没有要删的测试会话； 托管的进程在测试结束时结束（撤掉剧本后它也会自己退出）。
 */
class ModeReattachTest {
    @get:Rule val zeta = ZetaRule()

    @Test
    fun hostedTurnFinishesWhileTheAppIsStopped() {
        FakeClaude.play(
            turn("假接回", Step.text("开始回答。"), Step.wait("relaunched"), Step.text("答完了。")),
        )
        Zeta.coldStart()
        val log = FakeLog()
        Zeta.send("fake-reattach-1")
        // 假 Claude 先说一句，再等标记
        log.awaitLine("assistant", 30_000)
        val pid = waitFor("托管目录里的进程号（日志 ${log.path}）", 5_000) { log.hostPid() }
        try {
            assertTrue("托管目录里的进程 $pid 不在", Zeta.alive(pid))

            // force-stop 后系统可能马上又把测试版拉起来（通知监听重新绑定），所以看的是原来那个进程没了
            val app = waitFor("测试版的进程", 5_000) { Zeta.pid() }
            Zeta.forceStop()
            waitUntil("force-stop 后应用进程 $app 没了", 10_000, 100) { !Zeta.alive(app) }
            assertTrue("强行停掉测试版后，托管的进程 $pid 跟着没了", Zeta.alive(pid))

            FakeClaude.mark("relaunched")
            val result = log.awaitResult(1, 30_000)
            val answer = log.lines("assistant").joinToString(" ", transform = ::textOf)
            assertTrue("放标记后这一轮没答完：回答「$answer」，结果 $result", answer.contains("答完了"))
            assertTrue("答完以后托管的进程 $pid 没了", Zeta.alive(pid))
        } finally {
            Device.run("kill $pid")
        }
    }
}

/** 一行 assistant 消息里的文字部分，连成一串。 */
private fun textOf(line: JSONObject): String {
    val content = line.getJSONObject("message").optJSONArray("content") ?: return ""
    return (0 until content.length())
        .map { content.getJSONObject(it) }
        .filter { it.optString("type") == "text" }
        .joinToString(" ") { it.optString("text") }
}
