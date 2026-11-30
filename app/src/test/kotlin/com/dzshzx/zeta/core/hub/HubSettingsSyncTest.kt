package com.dzshzx.zeta.core.hub

import android.app.Application
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.core.AndroidHubPlatform
import com.dzshzx.zeta.core.ConversationHub
import com.dzshzx.zeta.core.SessionSort
import com.dzshzx.zeta.core.diag.HubExit
import com.dzshzx.zeta.core.removeTestDir
import com.dzshzx.zeta.core.ssh.MemorySshKeyStore
import com.dzshzx.zeta.core.ssh.SshKey
import com.dzshzx.zeta.core.str
import com.dzshzx.zeta.core.waitUntil
import com.dzshzx.zeta.ui.settings.restoreBackup
import java.io.File
import java.nio.file.Files
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import kotlin.concurrent.thread
import kotlinx.serialization.json.jsonObject
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/**
 * 归属中枢的设置改动只经 RPC 推给 `zeta-hub`：中枢在初始化、推送失败时 Kotlin 都不写 `hubDir/zeta.json`，等中枢就绪后再推，
 * 改动由中枢自己存盘，重启后还在。 用一个包着真 `zeta-hub` 的脚本控制它什么时候能完成握手。
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [37])
class HubSettingsSyncTest {
    private val app = ApplicationProvider.getApplicationContext<Application>()
    private lateinit var tempDir: File
    private lateinit var key: SshKey
    private val platforms = mutableListOf<AndroidHubPlatform>()
    private val clients = mutableListOf<ZetaHubClient>()

    @Before
    fun setUp() {
        tempDir = Files.createTempDirectory("zeta-hub-settings-sync-test").toFile()
        key = SshKey.generate("zeta-settings-sync-test")
    }

    @After
    fun tearDown() {
        platforms.forEach { runCatching { it.shutdownHub() } }
        platforms.clear()
        clients.forEach { runCatching { it.shutdown() } }
        clients.clear()
        removeTestDir(tempDir)
    }

    /** 先执行 [prelude]（sh 片段）再换成真 `zeta-hub` 的启动脚本。 */
    private fun wrappedHub(prelude: String): File =
        File(tempDir, "zeta-hub-wrapper.sh").apply {
            writeText("#!/bin/sh\n$prelude\nexec \"${hubBinary().path}\" \"\$@\"\n")
            setExecutable(true)
        }

    private fun newPlatform(program: File): Pair<AndroidHubPlatform, ConversationHub> {
        val platform =
            AndroidHubPlatform(
                    app = app,
                    keyFactory = { key },
                    keyStore = MemorySshKeyStore(),
                    hubProgram = { program },
                )
                .also(platforms::add)
        return platform to ConversationHub(platform)
    }

    private fun diskEntries(platform: AndroidHubPlatform): Map<String, HubJsonEntry> =
        HubJsonStore.readEntries(HubJsonStore.fileIn(platform.hubDir))

    private fun diskBytes(platform: AndroidHubPlatform): List<Byte>? =
        HubJsonStore.fileIn(platform.hubDir).takeIf { it.isFile }?.readBytes()?.toList()

    @Test
    fun settingsChangedWhileHubInitializesReachItOnceReadyWithoutKotlinWritingItsFile() {
        val gate = File(tempDir, "hello-gate")
        assertEquals(0, ProcessBuilder("mkfifo", gate.path).start().waitFor())
        val launched = File(tempDir, "launched")
        val program =
            wrappedHub(
                """
                echo up > "${launched.path}"
                read _ < "${gate.path}"
                """
                    .trimIndent(),
            )
        val (platform, hub) = newPlatform(program)
        val client = platform.zetaHub
        val starter = thread { runCatching { client.start() } }

        // 子进程已拉起、卡在握手之前：客户端这时还不算就绪
        assertTrue("包装脚本应被拉起", waitUntil(15) { launched.isFile })
        assertFalse(client.isRunning)
        val before = diskBytes(platform)

        hub.settings.paneAll = true
        hub.settings.sessionSort = SessionSort.Created
        assertTrue(
            restoreBackup(
                app,
                hub.settings,
                mapOf(
                    "autoLoadRemoteImages" to true,
                    "pinnedSessions" to setOf("local/init-pinned"),
                ),
            ),
        )
        assertEquals("中枢初始化期间 Kotlin 不应写 zeta.json", before, diskBytes(platform))

        gate.writeText("go\n")
        starter.join(TimeUnit.SECONDS.toMillis(30))
        platform.flushHubSync()

        val state = client.call("state").jsonObject
        assertEquals("paneAll=true 时 listed 应为空串", "", state.str("listed"))
        assertEquals("created", state["side"]!!.jsonObject.str("sort"))

        // 中枢自己存的盘：关掉后另起一个中枢读同一个目录，设置都还在
        platform.shutdownHub()
        val disk = diskEntries(platform)
        assertEquals(HubJsonEntry.bool(true), disk["paneAll"])
        assertEquals(HubJsonEntry.bool(true), disk["autoLoadRemoteImages"])
        assertEquals(
            HubJsonEntry.stringSet(listOf("local/init-pinned")),
            disk[HubMigration.KEY_PINNED_SESSIONS],
        )
        val reopened =
            realHubClient(key, fakeHubAssets(tempDir, "reopen"), platform.hubDir, "Pixel-Reopen")
                .also(clients::add)
        assertTrue(reopened.start() > 0L)
        val reopenedState = reopened.call("state").jsonObject
        assertEquals("", reopenedState.str("listed"))
        assertEquals("created", reopenedState["side"]!!.jsonObject.str("sort"))
    }

    @Test
    fun settingsWhosePushFailedReachHubWhenItIsReadyAgain() {
        val allow = File(tempDir, "allow-start")
        // 放行前每次都在握手前退出（启动即失败），推送必然失败
        val program = wrappedHub("[ -f \"${allow.path}\" ] || exit 1")
        val (platform, hub) = newPlatform(program)
        val client = platform.zetaHub
        val started = CountDownLatch(1)
        val failed = CountDownLatch(1)
        client.addObserver(
            object : ZetaHubClient.ChildObserver {
                override fun onStarted(pid: Long) = started.countDown()

                override fun onStartFailed(exit: HubExit, failures: Int) = failed.countDown()
            },
        )

        hub.settings.paneAll = true
        hub.settings.sessionSort = SessionSort.Created
        platform.flushHubSync()
        assertTrue("放行前中枢起不来，应报启动失败", failed.await(15, TimeUnit.SECONDS))
        assertFalse(client.isRunning)
        assertNotEquals(
            "推送失败时 Kotlin 不应把设置写进 zeta.json",
            HubJsonEntry.bool(true),
            diskEntries(platform)["paneAll"],
        )

        // 放行后下一次调用拉起中枢，就绪时把没推成的推上去
        assertTrue(allow.createNewFile())
        assertTrue(client.start() > 0L)
        assertTrue("放行后中枢应就绪", started.await(30, TimeUnit.SECONDS))
        platform.flushHubSync()

        val state = client.call("state").jsonObject
        assertEquals("推送失败的设置应在中枢就绪后推上去", "", state.str("listed"))
        assertEquals("created", state["side"]!!.jsonObject.str("sort"))
        assertEquals(HubJsonEntry.bool(true), diskEntries(platform)["paneAll"])
    }
}
