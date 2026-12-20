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
import com.dzshzx.zeta.core.useHost
import java.io.File
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.intOrNull
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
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
        installFakeAgy(
            home,
            listOf("""{"title":"进程退出","steps":[{"text":"处理中","pauseMs":60000}]}"""),
        )
        val server = TestSshServer(key, home).also { closers += it::close }
        val target = "zeta-test@127.0.0.1:${server.target.port}"
        val host =
            RemoteHost(
                id = "r-intr0001",
                customName = "测试主机",
                target = target,
                home = home.path,
                defaultCwd = home.path,
                hostKey = server.hostKey,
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
        runtime.deviceSettings.useHost(host)
        runtime.conversations.foreground = false

        runtime.conversations.startNew()
        val conversation = runtime.conversations.current
        conversation.send("开始")
        fun hostedPid(): Int? =
            File(home, ".cache")
                .walkTopDown()
                .firstOrNull { it.isFile && it.name == "meta.json" }
                ?.let { file ->
                    runCatching {
                        Json.parseToJsonElement(file.readText())
                            .jsonObject["pid"]
                            ?.jsonPrimitive
                            ?.intOrNull
                    }
                        .getOrNull()
                }
                ?.takeIf { it > 0 }
        awaitMain(30_000L) { conversation.busy && hostedPid() != null }
        val pid = checkNotNull(hostedPid())
        assertEquals(0, ProcessBuilder("kill", "-9", pid.toString()).start().waitFor())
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
}
