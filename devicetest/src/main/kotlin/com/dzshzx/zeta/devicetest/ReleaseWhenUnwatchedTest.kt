package com.dzshzx.zeta.devicetest

import androidx.test.uiautomator.By
import com.dzshzx.zeta.devicetest.kit.Device
import com.dzshzx.zeta.devicetest.kit.FakeAgy
import com.dzshzx.zeta.devicetest.kit.FakeLog
import com.dzshzx.zeta.devicetest.kit.RemoteHost
import com.dzshzx.zeta.devicetest.kit.Step
import com.dzshzx.zeta.devicetest.kit.Zeta
import com.dzshzx.zeta.devicetest.kit.ZetaRule
import com.dzshzx.zeta.devicetest.kit.turn
import com.dzshzx.zeta.devicetest.kit.waitFor
import com.dzshzx.zeta.devicetest.kit.waitUntil
import java.time.Instant
import java.util.UUID
import java.util.regex.Pattern
import org.json.JSONObject
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test

/**
 * 强行停掉测试版，远程主机上托管的 AGY 进程照样在：它的去留只看主机的闲置超时，和 Zeta 在不在无关（托管进程不在本应用的进程组里）。 在远程测试主机的临时 HOME 里摆一份 AGY
 * 测试会话，测试版换用假 AGY，按会话号打开它发一轮、等它答完，记下托管的进程，am force-stop 测试版、等应用进程没了，核对远程托管进程还在。 假 AGY
 * 不写会话记录：会话要先摆好，核心才按它恢复会话起进程。
 *
 * 离开屏幕后前台服务停下由 ForegroundServiceReleaseTest 管，当前对话放开由 IdleRetireTest 管，核心不再接着、回来接上同一个进程由 Go 的
 * helper/conv TestReleaseWhenIdle 与 helper/hosttest 管。测试会话、它的工作目录和托管的进程在测试结束时收掉。
 */
class ReleaseWhenUnwatchedTest {
    @get:Rule val zeta = ZetaRule()

    @Test
    fun hostedProcessOutlivesForceStop() {
        val id = UUID.randomUUID().toString()
        FakeAgy.play(turn("假 AGY · 远程第一轮", Step.text("远程主机上的假 AGY 答第一轮。")))
        val log = FakeLog()
        var pid: Int? = null
        try {
            seedSession(id)
            openConversation(id)
            Zeta.send("fake-release-1")
            log.awaitResult(1, 40_000)
            val host = waitFor("托管目录里的进程号（日志 ${log.path}）", 5_000) { log.hostPid() }
            pid = host

            // force-stop 后系统可能马上又把测试版拉起来（通知监听重新绑定），所以看的是原来那个进程没了
            val app = waitFor("测试版的进程", 5_000) { Zeta.pid() }
            Zeta.forceStop()
            waitUntil("force-stop 后应用进程 $app 没了", 10_000, 100) { !Zeta.alive(app) }
            assertTrue("强行停掉测试版，远端托管的进程 $host 跟着没了", RemoteHost.alive(host))
        } finally {
            dropSession(id, pid)
        }
    }

    private val cwd: String
        get() = "${RemoteHost.home}/zeta-release-unwatched"

    private val agyDir: String
        get() = "${RemoteHost.home}/.gemini/antigravity-cli"

    private fun brainDir(id: String): String = "$agyDir/brain/$id"

    private fun transcriptPath(id: String): String =
        "${brainDir(id)}/.system_generated/logs/transcript.jsonl"

    private fun seedSession(id: String) {
        val ts = Instant.now().toString()
        val user =
            JSONObject()
                .put("step_index", 0)
                .put("source", "USER_EXPLICIT")
                .put("type", "USER_INPUT")
                .put("status", "DONE")
                .put("created_at", ts)
                .put(
                    "content",
                    "<user_information>\nCommand Working Directory: $cwd\n</user_information>\n<USER_REQUEST>release probe</USER_REQUEST>",
                )
        val assistant =
            JSONObject()
                .put("step_index", 1)
                .put("source", "MODEL")
                .put("type", "PLANNER_RESPONSE")
                .put("status", "DONE")
                .put("created_at", ts)
                .put("model", "gemini-pro-fake")
                .put("content", "probe reply")
        val meta = JSONObject().put("cwd", cwd)
        RemoteHost.sh("mkdir -p ${Device.q(cwd)}")
        RemoteHost.writeFile(transcriptPath(id), "$user\n$assistant\n".toByteArray())
        RemoteHost.writeFile("${brainDir(id)}/.zeta_meta.json", "$meta\n".toByteArray())
    }

    private fun openConversation(id: String) {
        Zeta.launch(Zeta.EXTRA_CONVERSATION to id)
        waitUntil("聊天页换成摆好的测试会话", 15_000) {
            Device.ui.hasObject(By.pkg(Zeta.PKG).text(Pattern.compile("(?s).*probe reply.*")))
        }
    }

    private fun dropSession(id: String, pid: Int?) {
        if (!RemoteHost.configured) return
        val brainQ = Device.q(brainDir(id))
        val presenceQ = Device.q("$agyDir/presence/$id.lock")
        val annotationQ = Device.q("$agyDir/annotations/$id.pbtxt")
        val convDbQ = Device.q("$agyDir/conversations/$id.db")
        val convPbQ = Device.q("$agyDir/conversations/$id.pb")
        RemoteHost.run(
            """
            ${if (pid != null) "kill $pid 2>/dev/null || true" else ":"}
            rm -rf $brainQ $presenceQ $annotationQ $convDbQ $convPbQ ${Device.q(cwd)}
            """
                .trimIndent(),
        )
    }
}
