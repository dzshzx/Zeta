package com.dzshzx.zeta.core.hub

import android.Manifest
import android.app.Application
import android.app.Notification
import android.app.NotificationManager
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.RobolectricTests
import com.dzshzx.zeta.core.Notifier
import com.dzshzx.zeta.core.RemoteHost
import com.dzshzx.zeta.core.TestDir
import com.dzshzx.zeta.core.ZetaRuntime
import com.dzshzx.zeta.core.awaitMain
import com.dzshzx.zeta.core.ssh.MemorySshKeyStore
import com.dzshzx.zeta.core.ssh.SshKey
import com.dzshzx.zeta.core.ssh.TestSshServer
import com.dzshzx.zeta.core.updateRemoteHosts
import java.io.File
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Rule
import org.junit.Test
import org.junit.experimental.categories.Category
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config

/**
 * Claude Code 进程在一轮中途意外退出，到对话那条通知写「已中断」的整条路：假 Claude（tools/fake-claude）发完消息就退出，真的 zeta-helper 记成
 * interrupted，真的 zeta-hub 转成 turnFinished，[HubConversationOps] 交给真的 TurnAlerts 发提醒。 原先由设备脚本
 * alerts.sh 的第三轮在模拟器上核对；Go 侧 helper/conv 的 TestProcessExitWhileBusy 只核对结局是 interrupted。
 */
@RunWith(RobolectricTestRunner::class)
@Category(RobolectricTests::class)
@Config(sdk = [37])
class InterruptedAlertTest {
    @get:Rule val tempDirRule = TestDir("zeta-interrupted-alert")
    private val app = ApplicationProvider.getApplicationContext<Application>()
    private val tempDir: File
        get() = tempDirRule.file

    private val closers = mutableListOf<() -> Unit>()

    @After fun tearDown() = closers.asReversed().forEach { runCatching { it() } }

    @Test
    fun processExitMidTurnAlertsInterrupted() {
        shadowOf(app).grantPermissions(Manifest.permission.POST_NOTIFICATIONS)
        val key = SshKey.generate("zeta-interrupted-alert")
        val assetsDir = fakeHubAssets(tempDir, "interrupted-alert")
        val home = File(tempDir, "home").apply { mkdirs() }
        installFakeClaude(home, """{"title":"进程退出","steps":[{"exit":1}]}""")
        val server = TestSshServer(key, home).also { closers += it::close }
        val target = "zeta-test@127.0.0.1:${server.target.port}"
        val host =
            RemoteHost(
                id = "r-intr0001",
                customName = "测试主机",
                target = target,
                home = home.path,
                defaultCwd = home.path,
                via = RemoteHost.Via.Direct,
                hostKey =
                    probeHubHostKey(key, assetsDir, tempDir, target) { closers += it::shutdown },
                connected = true,
            )
        val runDir = File(tempDir, "hub").apply { mkdirs() }
        HubJsonStore.writeAtomic(
            HubJsonStore.fileIn(runDir),
            mapOf(
                "remoteHosts" to HubJsonEntry.string(HubJsonStore.encodeRemoteHosts(listOf(host))),
                "backend" to HubJsonEntry.string(host.id),
            ),
        )
        val client =
            ZetaHubClient(
                    ownKey = { key },
                    keyStore = MemorySshKeyStore(),
                    initConfig = {
                        HubInitConfig(
                            dir = runDir.path,
                            device = "Pixel-Interrupted",
                            lang = "zh-Hans",
                            assetsDir = assetsDir.path,
                            assetFiles = realHelperAssets(),
                            timeZone = "UTC",
                            trackRunning = true,
                        )
                    },
                    program = ::hubBinary,
                )
                .also { closers += it::shutdown }
        // 平台用真的（提醒是真的 TurnAlerts），接上这次起的真实 zeta-hub
        val runtime =
            ZetaRuntime(
                    context = app,
                    keyFactory = { key },
                    keyStore = MemorySshKeyStore(),
                    attachHubBridge = true,
                    startAndroidServices = false,
                    transportOverride = client,
                )
                .also { closers += it.host::shutdown }
        runtime.deviceSettings.updateRemoteHosts(listOf(host))
        runtime.deviceSettings.selectBackend(host.id)
        runtime.conversations.foreground = false

        runtime.conversations.startNew()
        val conversation = runtime.conversations.current
        conversation.send("开始")
        val manager = app.getSystemService(NotificationManager::class.java)
        fun text() =
            shadowOf(manager)
                .getNotification(Notifier.ID_ALERT)
                ?.extras
                ?.getCharSequence(Notification.EXTRA_TEXT)
                ?.toString()
        awaitMain(30_000L) { text() == "已中断" }
        val alert = shadowOf(manager).getNotification(Notifier.ID_ALERT)!!
        assertEquals("进程意外退出也要提醒：不进不提醒的组", null, alert.group)
        assertNull(alert.actions)
    }

    private fun installFakeClaude(home: File, scenario: String) {
        val script = File(home, "fake-claude.sh")
        File("../tools/fake-claude/fake-claude.sh").copyTo(script, overwrite = true)
        script.setExecutable(true)
        val lines = File(home, "scenario.jsonl").apply { writeText(scenario + "\n") }
        File(home, ".local/bin").mkdirs()
        File(home, ".local/bin/claude").apply {
            writeText(
                "#!/bin/bash\nexec env FAKE_CLAUDE_SCENARIO=\"${lines.path}\" \"${script.path}\" \"\$@\"\n",
            )
            setExecutable(true)
        }
    }
}
