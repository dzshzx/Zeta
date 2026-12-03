package com.dzshzx.zeta.devicetest

import androidx.test.uiautomator.By
import com.dzshzx.zeta.devicetest.kit.Device
import com.dzshzx.zeta.devicetest.kit.FakeClaude
import com.dzshzx.zeta.devicetest.kit.FakeLog
import com.dzshzx.zeta.devicetest.kit.Step
import com.dzshzx.zeta.devicetest.kit.Zeta
import com.dzshzx.zeta.devicetest.kit.ZetaRule
import com.dzshzx.zeta.devicetest.kit.turn
import com.dzshzx.zeta.devicetest.kit.waitFor
import com.dzshzx.zeta.devicetest.kit.waitUntil
import java.time.Instant
import java.util.UUID
import java.util.regex.Pattern
import org.json.JSONArray
import org.json.JSONObject
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test

/**
 * 强行停掉测试版，托管的 Claude Code 进程照样在：它的去留只看主机的闲置超时，和 Zeta 在不在无关（托管进程不在本应用的进程组里）。 在设备 Debian 里摆一份测试会话，
 * 测试版换用假 Claude，按会话号打开它发一轮、等它答完，记下托管的进程，am force-stop 测试版、等应用进程没了，核对托管的进程还在。 假 Claude
 * 不写会话记录：会话要先摆好，核心才按它带 --resume 起进程。
 *
 * 离开屏幕后前台服务停下由 ForegroundServiceReleaseTest 管，当前对话放开由 IdleRetireTest 管，核心不再接着、回来接上同一个进程由 Go 的
 * helper/conv TestReleaseWhenIdle 与 helper/hosttest 管。测试会话、它的工作目录和托管的进程在测试结束时收掉。
 */
class ReleaseWhenUnwatchedTest {
    @get:Rule val zeta = ZetaRule()

    @Test
    fun hostedProcessOutlivesForceStop() {
        val id = UUID.randomUUID().toString()
        FakeClaude.play(turn("假 Claude · 远程第一轮", Step.text("远程主机上的假 Claude 答第一轮。")))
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
            assertTrue("强行停掉测试版，托管的进程 $host 跟着没了", Zeta.alive(host))
        } finally {
            dropSession(id, pid)
        }
    }

    private val project: String
        get() = "${Zeta.home}/.claude/projects/${CWD.replace('/', '-')}"

    /** 在 Debian 里摆一份一问一答的测试会话（工作目录和 ~/.claude/projects 下对应的目录都建好），交给 Linux 用户。 */
    private fun seedSession(id: String) {
        val ts = Instant.now().toString()
        fun line(type: String, uuid: String, message: JSONObject) =
            JSONObject()
                .put("type", type)
                .put("cwd", CWD)
                .put("sessionId", id)
                .put("uuid", uuid)
                .put("timestamp", ts)
                .put("message", message)
        val user =
            line("user", "u1", JSONObject().put("role", "user").put("content", "release probe"))
        val text = JSONObject().put("type", "text").put("text", "probe reply")
        val assistant =
            line(
                "assistant",
                "a1",
                JSONObject()
                    .put("role", "assistant")
                    .put("model", "claude-sonnet-5-5")
                    .put("content", JSONArray().put(text)),
            )
        Device.sh("mkdir -p $project ${Zeta.ROOTFS}$CWD")
        Device.writeFile("$project/$id.jsonl", "$user\n$assistant\n".toByteArray())
        Device.sh(
            "o=$(stat -c %u:%g ${Zeta.home}) && chown \$o ${Zeta.home}/.claude ${Zeta.home}/.claude/projects && chown -R \$o $project ${Zeta.ROOTFS}$CWD",
        )
    }

    /** 在开着的测试版里按会话号打开这份会话（同从胶囊打开），等聊天页换成它（看得到摆好的回答）。 */
    private fun openConversation(id: String) {
        Device.sh(
            "am start -W --user 0 --display 0 --activity-single-top -n ${Zeta.PKG}/${Zeta.ACTIVITY} --es com.dzshzx.zeta.extra.CONVERSATION $id >/dev/null",
        )
        waitUntil("聊天页换成摆好的测试会话", 15_000) {
            Device.ui.hasObject(By.pkg(Zeta.PKG).text(Pattern.compile("(?s).*probe reply.*")))
        }
    }

    /** 收掉测试会话：结束托管的进程和还登记着这份会话的进程，删掉登记、会话记录和工作目录。 */
    private fun dropSession(id: String, pid: Int?) {
        Device.run(
            """
            ${if (pid != null) "kill $pid" else ":"}
            for f in ${Zeta.home}/.claude/sessions/*.json; do
              grep -qs $id "${'$'}f" || continue
              p=${'$'}{f##*/}; kill ${'$'}{p%.json} 2>/dev/null; rm -f "${'$'}f"
            done
            rm -rf $project ${Zeta.ROOTFS}$CWD
            """
                .trimIndent(),
        )
    }

    private companion object {
        /** 测试会话在 Debian 里的工作目录。 */
        const val CWD = "/tmp/zeta-release-unwatched"
    }
}
