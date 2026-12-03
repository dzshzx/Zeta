package com.dzshzx.zeta.core.hub

import com.dzshzx.zeta.core.TestDir
import com.dzshzx.zeta.core.diag.DiagLog
import com.dzshzx.zeta.core.diag.HubExit
import com.dzshzx.zeta.core.diag.HubExitLog
import com.dzshzx.zeta.core.ssh.MemorySshKeyStore
import com.dzshzx.zeta.core.ssh.SshKey
import java.io.File
import java.util.concurrent.LinkedBlockingQueue
import java.util.concurrent.TimeUnit
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Rule
import org.junit.Test

/**
 * zeta-hub 子进程意外退出时运行日志里记的那一条（诊断页「运行日志」和导出里看得到），原先由设备脚本 hub-exit.sh 在模拟器上读 files/diag/events.jsonl
 * 核对：运行满门槛后被 kill -9 的记「被信号 9（SIGKILL）结束」、进程号和「Zeta 跟着退出」； 连续第 [ZetaHubClient.MAX_START_FAILURES]
 * 次很快退出的记「连续启动失败 3 次」、不说跟着退出。计数本身由 ZetaHubClientTest 管。
 */
class HubExitLogLinesTest {
    @get:Rule val tempDirRule = TestDir("zeta-hub-exit-log")
    private val clients = mutableListOf<ZetaHubClient>()
    private val appExits = LinkedBlockingQueue<HubExit>()
    private val key = SshKey.generate("zeta-hub-exit-log")

    @Before fun clearLog() = DiagLog.clear()

    @After fun tearDown() = clients.forEach { runCatching { it.shutdown() } }

    private fun client(exits: HubExitLog, stableUptimeMs: Long): ZetaHubClient {
        val dir = tempDirRule.file
        val assets = fakeHubAssets(dir, "exit-log")
        return ZetaHubClient(
                ownKey = { key },
                keyStore = MemorySshKeyStore(),
                initConfig = {
                    HubInitConfig(
                        dir = File(dir, "hub").apply { mkdirs() }.path,
                        device = "Pixel-ExitLog",
                        lang = "zh-Hans",
                        assetsDir = assets.path,
                        timeZone = "UTC",
                        trackRunning = false,
                    )
                },
                exitLog = exits,
                stableUptimeMs = stableUptimeMs,
                exitApp = { appExits.add(it) },
                program = ::hubBinary,
            )
            .also(clients::add)
    }

    private fun kill(pid: Long) =
        assertEquals(0, ProcessBuilder("kill", "-9", pid.toString()).start().waitFor())

    /** 运行日志里提到进程号 [pid] 的那几条。 */
    private fun logged(pid: Long) =
        DiagLog.entries().map { it.message }.filter { "pid $pid" in it || "PID $pid" in it }

    @Test
    fun killedAfterRunningLogsTheSignalAndThatZetaFollows() {
        val pid = client(HubExitLog(), stableUptimeMs = 0L).start()
        kill(pid)
        checkNotNull(appExits.poll(15, TimeUnit.SECONDS)) { "应结束应用进程" }
        val line = logged(pid).single()
        assertTrue(line, line.startsWith("zeta-hub 子进程退出：被信号 9（SIGKILL）结束"))
        assertTrue(line, "Zeta 跟着退出" in line)
        assertFalse("正常运行过的不算启动失败：$line", "连续启动失败" in line)
    }

    @Test
    fun quickExitAtTheLimitLogsTheFailuresAndStays() {
        val exits = HubExitLog()
        val earlier = HubExit(1L, 1L, 100L, 137, false, true, "", "")
        repeat(ZetaHubClient.MAX_START_FAILURES - 1) { exits.failed(earlier) }
        val pid = client(exits, ZetaHubClient.STABLE_UPTIME_MS).start()
        kill(pid)
        val deadline = System.currentTimeMillis() + 15_000
        while (logged(pid).isEmpty()) {
            check(System.currentTimeMillis() < deadline) { "15 秒内运行日志里没有这次退出" }
            Thread.sleep(20)
        }
        val line = logged(pid).single()
        assertTrue(line, "连续启动失败 ${ZetaHubClient.MAX_START_FAILURES} 次" in line)
        assertFalse("到上限后不跟着退出：$line", "Zeta 跟着退出" in line)
        assertTrue(appExits.isEmpty())
    }
}
