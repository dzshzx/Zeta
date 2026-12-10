package com.dzshzx.zeta.core

import android.app.Activity
import android.app.Application
import android.content.Intent
import android.hardware.display.DisplayManager
import android.os.PowerManager
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.RobolectricTests
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.core.ssh.MemorySshKeyStore
import com.dzshzx.zeta.core.ssh.SshKey
import java.io.File
import kotlinx.serialization.json.booleanOrNull
import kotlinx.serialization.json.jsonPrimitive
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.experimental.categories.Category
import org.junit.runner.RunWith
import org.robolectric.Robolectric
import org.robolectric.RobolectricTestRunner
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config
import org.robolectric.shadows.ShadowDisplayManager

/**
 * [HubHost] 收到物理息屏广播（`ACTION_SCREEN_OFF`）时无条件调用离屏浏览器空闲释放回调（由 `AgentBrowser.releaseIfIdleNow`
 * 内部自行判断是否打开或在途），不被远程或本机活跃对话拖住。
 */
@RunWith(RobolectricTestRunner::class)
@Category(RobolectricTests::class)
@Config(sdk = [37])
class HubHostScreenOffTest {
    private val app = ApplicationProvider.getApplicationContext<Application>()
    private val hosts = mutableListOf<HubHost>()
    private val runtimes = mutableListOf<ZetaRuntime>()

    @After
    fun tearDown() {
        hosts.forEach { runCatching { it.shutdown() }.getOrNull() }
        hosts.clear()
        runtimes.forEach { runCatching { it.host.shutdown() }.getOrNull() }
        runtimes.clear()
    }

    @Test
    fun screenOffReleasesIdleBrowserEvenWhileRemoteOrLocalConversationsAreBusy() {
        val key = SshKey.generate("zeta-screen-off-test")
        val runtime =
            testRuntime(
                    app = app,
                    attachHubBridge = false,
                    keyFactory = { key },
                    keyStore = MemorySshKeyStore(),
                )
                .also(runtimes::add)
        var releaseCalls = 0
        val host =
            HubHost(
                    app = app,
                    settings = runtime.settings,
                    deviceSettingsProvider = { runtime.deviceSettings },
                    conversationsProvider = { runtime.conversations },
                    sessionListProvider = { runtime.sessionList },
                    draftsProvider = { runtime.drafts },
                    accountsProvider = { runtime.accounts },
                    platformProvider = { runtime.platform },
                    keyFactory = { key },
                    keyStore = MemorySshKeyStore(),
                    hubProgram = { File("/nonexistent/zeta-hub") },
                    attachHubBridge = false,
                    startAndroidServices = true,
                    releaseIdleBrowser = { releaseCalls++ },
                )
                .also(hosts::add)
        host.start()

        // 远程对话和本机对话都在忙时息屏，仍直接触发离屏浏览器空闲释放
        val remote =
            Conversation(
                store = runtime.conversations,
                cwd = "/home/user/work",
                sessionId = "s-remote",
                title = "远程对话",
                backend = "r-1",
            )
        runtime.conversations.park(remote)
        remote.core { it.copy(busy = true) }
        runtime.conversations.current.core { it.copy(busy = true) }

        app.sendBroadcast(Intent(Intent.ACTION_SCREEN_OFF))
        shadowOf(app.mainLooper).idle()
        assertEquals("远程与本机对话在忙时息屏仍应调用离屏浏览器释放", 1, releaseCalls)

        // shutdown 后不再响应息屏广播
        host.shutdown()
        app.sendBroadcast(Intent(Intent.ACTION_SCREEN_OFF))
        shadowOf(app.mainLooper).idle()
        assertEquals(1, releaseCalls)
    }

    @Test
    fun secondaryDisplayActivityKeepsHubUnsilencedWhilePhysicalScreenIsOff() {
        shadowOf(app.getSystemService(PowerManager::class.java)).setIsInteractive(false)
        val secondaryId = ShadowDisplayManager.addDisplay("w1220dp-h2656dp-xhdpi")
        val secondaryDisplay =
            app.getSystemService(DisplayManager::class.java).getDisplay(secondaryId)
        val key = SshKey.generate("zeta-secondary-display-test")
        val transport = InMemoryHubTransport()
        val runtime =
            testRuntime(
                    app = app,
                    attachHubBridge = false,
                    keyFactory = { key },
                    keyStore = MemorySshKeyStore(),
                )
                .also(runtimes::add)
        val host =
            HubHost(
                    app = app,
                    settings = runtime.settings,
                    deviceSettingsProvider = { runtime.deviceSettings },
                    conversationsProvider = { runtime.conversations },
                    sessionListProvider = { runtime.sessionList },
                    draftsProvider = { runtime.drafts },
                    accountsProvider = { runtime.accounts },
                    platformProvider = { runtime.platform },
                    keyFactory = { key },
                    keyStore = MemorySshKeyStore(),
                    hubProgram = { File("/nonexistent/zeta-hub") },
                    attachHubBridge = true,
                    startAndroidServices = true,
                    transportOverride = transport,
                    activityDisplay = { secondaryDisplay },
                )
                .also(hosts::add)
        host.start()

        val controller = Robolectric.buildActivity(Activity::class.java).create().start()
        host.flushSync()
        shadowOf(app.mainLooper).idle()

        val startedAway = transport.lastCall("away")
        assertTrue("虚拟屏界面启动时应通知中枢进入前台", startedAway != null)
        assertEquals(false, startedAway?.params?.get("away")?.jsonPrimitive?.booleanOrNull)
        assertEquals(false, startedAway?.params?.get("silent")?.jsonPrimitive?.booleanOrNull)

        app.sendBroadcast(Intent(Intent.ACTION_SCREEN_OFF))
        shadowOf(app.mainLooper).idle()
        host.flushSync()
        shadowOf(app.mainLooper).idle()

        val afterScreenOff = transport.lastCall("away")
        assertEquals(false, afterScreenOff?.params?.get("silent")?.jsonPrimitive?.booleanOrNull)

        controller.stop()
        host.flushSync()
        shadowOf(app.mainLooper).idle()

        val stoppedAway = transport.lastCall("away")
        assertEquals(true, stoppedAway?.params?.get("away")?.jsonPrimitive?.booleanOrNull)
        assertEquals(true, stoppedAway?.params?.get("silent")?.jsonPrimitive?.booleanOrNull)
    }
}
