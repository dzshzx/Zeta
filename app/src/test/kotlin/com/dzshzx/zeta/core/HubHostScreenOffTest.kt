package com.dzshzx.zeta.core

import android.app.Application
import android.content.Intent
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.core.ssh.MemorySshKeyStore
import com.dzshzx.zeta.core.ssh.SshKey
import java.io.File
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config

/**
 * [HubHost] 收到物理息屏广播（`ACTION_SCREEN_OFF`）时无条件调用离屏浏览器空闲释放回调（由 `AgentBrowser.releaseIfIdleNow`
 * 内部自行判断是否打开或在途），不被远程或本机活跃对话拖住。
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [37])
class HubHostScreenOffTest {
    private val app = ApplicationProvider.getApplicationContext<Application>()
    private val hosts = mutableListOf<HubHost>()
    private val hubs = mutableListOf<ConversationHub>()

    @After
    fun tearDown() {
        hosts.forEach { runCatching { it.shutdown() }.getOrNull() }
        hosts.clear()
        hubs.forEach { runCatching { it.shutdownHub() }.getOrNull() }
        hubs.clear()
    }

    @Test
    fun screenOffReleasesIdleBrowserEvenWhileRemoteOrLocalConversationsAreBusy() {
        val key = SshKey.generate("zeta-screen-off-test")
        val hub =
            ConversationHub(
                    context = app,
                    keyFactory = { key },
                    keyStore = MemorySshKeyStore(),
                    attachHubBridges = false,
                )
                .also(hubs::add)
        var releaseCalls = 0
        val host =
            HubHost(
                    app = app,
                    settings = hub.settings,
                    hub = hub,
                    keyFactory = { key },
                    keyStore = MemorySshKeyStore(),
                    hubProgram = { File("/nonexistent/zeta-hub") },
                    attachHubBridges = false,
                    releaseIdleBrowser = { releaseCalls++ },
                )
                .also(hosts::add)
        host.start()

        // 远程对话和本机对话都在忙时息屏，仍直接触发离屏浏览器空闲释放
        val remote =
            Conversation(
                hub = hub,
                cwd = "/home/user/work",
                sessionId = "s-remote",
                title = "远程对话",
                backend = "r-1",
            )
        hub.park(remote)
        remote.core { it.copy(busy = true) }
        hub.current.core { it.copy(busy = true) }

        app.sendBroadcast(Intent(Intent.ACTION_SCREEN_OFF))
        shadowOf(app.mainLooper).idle()
        assertEquals("远程与本机对话在忙时息屏仍应调用离屏浏览器释放", 1, releaseCalls)

        // shutdown 后不再响应息屏广播
        host.shutdown()
        app.sendBroadcast(Intent(Intent.ACTION_SCREEN_OFF))
        shadowOf(app.mainLooper).idle()
        assertEquals(1, releaseCalls)
    }
}
