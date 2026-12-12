package com.dzshzx.zeta.core

import android.app.Application
import android.os.Looper
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.RobolectricTests
import com.dzshzx.zeta.core.hub.HubBridge
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.core.ssh.SshKey
import com.dzshzx.zeta.ui.Fixtures
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotSame
import org.junit.Assert.assertNull
import org.junit.Assert.assertSame
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.experimental.categories.Category
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config

@RunWith(RobolectricTestRunner::class)
@Category(RobolectricTests::class)
@Config(sdk = [37])
class BackendSwitchTest {
    private val app = ApplicationProvider.getApplicationContext<Application>()
    private val remote =
        RemoteHost("r-00000001", "工作站", "dev-box", "/home/user", "/home/user/workspace")

    private class Harness(
        val deviceSettings: DeviceSettingsStore,
        val conversations: ConversationStore,
        val bridge: HubBridge,
        val transport: InMemoryHubTransport,
    ) : AutoCloseable {
        fun flush() {
            bridge.flush()
            shadowOf(Looper.getMainLooper()).idle()
        }

        override fun close() {
            bridge.close()
            transport.shutdown()
        }
    }

    private fun harness(
        localReady: Boolean = true,
        hosts: List<RemoteHost> = listOf(remote),
    ): Harness {
        val settings = Settings.of(app).apply { env = if (localReady) Fixtures.env else null }
        val transport = InMemoryHubTransport().installDefaultConvHandlers()
        lateinit var conversations: ConversationStore
        lateinit var bridge: HubBridge
        val deviceSettings =
            DeviceSettingsStore(
                settings = settings,
                isLocalDebianReady = { localReady },
                localEnvDefaultCwdProvider = { if (localReady) Fixtures.env.defaultCwd else null },
                bridgeProvider = { bridge },
                onHostWorkingQuery = { conversations.hostWorking(it) },
                onReleaseHost = { conversations.releaseHost(it) },
                onDisconnectHost = { conversations.releaseHost(it.id) },
                onReconnectHost = { conversations.reconnectHost(it) },
                onCleanupRemovedHosts = { conversations.removeHostsNotIn(it) },
                onRenewBlank = { conversations.renewBlank() },
                onStartNew = { conversations.startNew() },
                onCurrentBackend = { conversations.current.backend },
            )
        conversations =
            ConversationStore(
                deviceSettings = deviceSettings,
                bridgeProvider = { bridge },
            )
        bridge =
            HubBridge(deviceSettings = deviceSettings, conversations = conversations) { transport }
        bridge.bindClient(transport)
        bridge.start()
        bridge.flush()
        shadowOf(Looper.getMainLooper()).idle()
        if (hosts.isNotEmpty()) deviceSettings.updateRemoteHosts(hosts)
        return Harness(deviceSettings, conversations, bridge, transport)
    }

    private companion object {
        const val DIRECT_TARGET = "me@127.0.0.1:1"
    }

    @Test
    fun selectingAHostStartsTheNewConversationThere() {
        harness().use { h ->
            assertEquals(Backends.LOCAL, h.deviceSettings.backend)
            h.deviceSettings.selectBackend(remote.id)
            assertEquals(remote.id, h.deviceSettings.backend)
            assertEquals(remote.id, h.conversations.current.backend)
            assertEquals("/home/user/workspace", h.conversations.current.cwd)
            h.deviceSettings.selectBackend("r-nope")
            assertEquals(remote.id, h.deviceSettings.backend)
            h.deviceSettings.selectBackend(Backends.LOCAL)
            assertEquals(Backends.LOCAL, h.conversations.current.backend)
        }
    }

    @Test
    fun openingASessionOnAnotherHostMovesTheSidebarThere() {
        harness().use { h ->
            val summary =
                SessionSummary(
                    "s-remote",
                    "/home/user/.claude/projects/-w/s-remote.jsonl",
                    "/home/user/workspace/Zeta",
                    "远程会话",
                    "",
                    0L,
                    backend = remote.id,
                )
            h.conversations.open(summary)
            assertEquals(remote.id, h.conversations.current.backend)
            assertEquals(remote.id, h.deviceSettings.backend)
            val opened = h.conversations.current
            h.conversations.startNew()
            assertNotSame(opened, h.conversations.current)
            assertEquals(remote.id, h.conversations.current.backend)
        }
    }

    @Test
    fun directHostsDoNotNeedDebian() {
        harness(localReady = false, hosts = emptyList()).use { h ->
            val direct =
                RemoteHost(
                    "r-00000002",
                    "vps",
                    DIRECT_TARGET,
                    "/root",
                    "/root",
                    RemoteHost.Via.Direct,
                    RemoteHosts.encodeKey(SshKey.generate().blob),
                )
            h.deviceSettings.updateRemoteHosts(listOf(remote, direct))
            assertFalse(h.deviceSettings.usable(Backends.LOCAL))
            assertEquals("尚未配置 Linux 环境，请前往设置检查", h.deviceSettings.unavailable(Backends.LOCAL))
            assertFalse(h.deviceSettings.usable(remote.id))
            assertEquals(
                "「工作站」需经手机 Debian 连接，但 Debian 环境尚未就绪",
                h.deviceSettings.unavailable(remote.id),
            )
            assertTrue(h.deviceSettings.usable(direct.id))
            assertNull(h.deviceSettings.unavailable(direct.id))
            h.deviceSettings.selectBackend(direct.id)
            assertEquals(direct.id, h.conversations.current.backend)
            assertEquals("/root", h.conversations.current.cwd)
            assertEquals("该远程设备已从设置中移除", h.deviceSettings.unavailable("r-gone"))
        }
    }

    @Test
    fun redetectingDebianKeepsDirectConversations() {
        harness().use { h ->
            val direct =
                RemoteHost(
                    "r-00000002",
                    "vps",
                    DIRECT_TARGET,
                    "/root",
                    "/root",
                    RemoteHost.Via.Direct,
                    RemoteHosts.encodeKey(SshKey.generate().blob),
                )
            h.deviceSettings.updateRemoteHosts(listOf(remote, direct))
            h.deviceSettings.selectBackend(direct.id)
            val onDirect = h.conversations.current
            h.conversations.dropConversations()
            assertSame(onDirect, h.conversations.current)
            assertEquals(direct.id, h.deviceSettings.backend)
            h.deviceSettings.selectBackend(remote.id)
            val viaDebian = h.conversations.current
            h.conversations.dropConversations()
            assertNotSame(viaDebian, h.conversations.current)
        }
    }

    @Test
    fun removingTheHostInUseFallsBackToThePhone() {
        harness().use { h ->
            h.deviceSettings.selectBackend(remote.id)
            val onRemote = h.conversations.current
            h.deviceSettings.updateRemoteHosts(emptyList())
            assertEquals(Backends.LOCAL, h.deviceSettings.backend)
            assertEquals(Backends.LOCAL, h.conversations.current.backend)
            assertNotSame(onRemote, h.conversations.current)
            val local = h.conversations.current
            h.deviceSettings.selectBackend(Backends.LOCAL)
            assertSame(local, h.conversations.current)
        }
    }

    @Test
    fun loginChangesOnlyWaitForThatHostsOwnConversations() {
        harness().use { h ->
            assertEquals(RemoteHost.Via.Debian, remote.via)
            h.deviceSettings.selectBackend(remote.id)
            h.conversations.current.core { it.copy(busy = true) }
            assertFalse(h.conversations.canChangeLogin(remote.id))
            assertTrue(h.conversations.canChangeLogin(Backends.LOCAL))
            h.conversations.current.core { it.copy(busy = false) }
            h.deviceSettings.selectBackend(Backends.LOCAL)
            h.conversations.current.core { it.copy(busy = true) }
            assertFalse(h.conversations.canChangeLogin(Backends.LOCAL))
            assertTrue(h.conversations.canChangeLogin(remote.id))
        }
    }

    @Test
    fun defaultViaIsAlwaysDirect() {
        harness(localReady = true).use { h ->
            assertEquals(RemoteHost.Via.Direct, h.deviceSettings.defaultVia)
        }
        harness(localReady = false, hosts = emptyList()).use { h ->
            assertEquals(RemoteHost.Via.Direct, h.deviceSettings.defaultVia)
        }
    }

    @Test
    fun changingTheViaWaitsForWorkToFinish() {
        harness().use { h ->
            val direct =
                RemoteHost(
                    "r-00000002",
                    "vps",
                    DIRECT_TARGET,
                    "/root",
                    "/root",
                    RemoteHost.Via.Direct,
                    RemoteHosts.encodeKey(SshKey.generate().blob),
                )
            h.deviceSettings.updateRemoteHosts(listOf(remote, direct))
            h.deviceSettings.selectBackend(direct.id)
            val target = RemoteHosts.targetFor(direct.target, RemoteHost.Via.Debian)!!
            assertEquals("ssh://$DIRECT_TARGET", target)
            h.conversations.current.core { it.copy(busy = true) }
            assertTrue(h.conversations.hostWorking(direct.id))
            assertFalse(
                h.deviceSettings.applyViaChanged(direct.id, RemoteHost.Via.Debian, target, null),
            )
            assertEquals(direct, h.deviceSettings.remoteHost(direct.id))
            h.conversations.current.core { it.copy(busy = false) }
            assertTrue(
                h.deviceSettings.applyViaChanged(
                    direct.id,
                    RemoteHost.Via.Debian,
                    target,
                    "ignored",
                ),
            )
            val changed = h.deviceSettings.remoteHost(direct.id)!!
            assertEquals(RemoteHost.Via.Debian, changed.via)
            assertEquals(target, changed.target)
            assertNull(changed.hostKey)
            assertTrue(h.deviceSettings.usable(direct.id))
            assertEquals(direct.id, h.deviceSettings.backend)
            assertEquals(remote, h.deviceSettings.remoteHost(remote.id))
        }
    }

    @Test
    fun disconnectingAHostReleasesItsConversationsUntilReconnected() {
        harness().use { h ->
            h.conversations.open(
                SessionSummary(
                    "s-remote",
                    "/home/user/.claude/projects/-w/s-remote.jsonl",
                    "/home/user/workspace/Zeta",
                    "远程会话",
                    "",
                    0L,
                    backend = remote.id,
                ),
            )
            val opened = h.conversations.current
            opened.core { it.copy(busy = true) }
            assertTrue(h.conversations.hostWorking(remote.id))
            h.deviceSettings.setConnected(remote.id, false)
            assertFalse(h.deviceSettings.usable(remote.id))
            assertEquals(
                "「工作站」已断开，请在设置中该设备的页面开启「连接」",
                h.deviceSettings.unavailable(remote.id),
            )
            assertSame(opened, h.conversations.current)
            assertFalse(h.conversations.hostWorking(remote.id))
            assertFalse(h.deviceSettings.remoteHosts.single().connected)
            h.deviceSettings.setConnected(remote.id, true)
            h.flush()
            assertTrue(h.deviceSettings.usable(remote.id))
            assertNotSame(opened, h.conversations.current)
            assertEquals("s-remote", h.conversations.current.sessionId)
            assertEquals(remote.id, h.conversations.current.backend)
            assertEquals(remote.id, h.deviceSettings.backend)
        }
    }

    @Test
    fun activeBlankConversationIsNotReplacedByRenewBlankOrSetHostKey() {
        harness(hosts = emptyList()).use { h ->
            val direct =
                RemoteHost(
                    "r-00000004",
                    "vps",
                    DIRECT_TARGET,
                    "/root",
                    "/root",
                    RemoteHost.Via.Direct,
                    RemoteHosts.encodeKey(SshKey.generate().blob),
                )
            h.deviceSettings.updateRemoteHosts(listOf(direct))
            h.deviceSettings.selectBackend(direct.id)
            val active = h.conversations.current
            active.core { it.copy(busy = true) }
            assertFalse(active.notStarted)
            h.conversations.renewBlank()
            assertSame(active, h.conversations.current)
            h.deviceSettings.setHostKey(direct.id, "zeta")
            assertSame(active, h.conversations.current)
            assertEquals("zeta", h.deviceSettings.remoteHost(direct.id)?.key)
        }
    }
}
