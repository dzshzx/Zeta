package com.dzshzx.zeta.core

import android.app.Application
import android.os.Looper
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.RobolectricTests
import com.dzshzx.zeta.core.hub.HubBridge
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.core.ssh.SshKey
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
        RemoteHost(
            "r-00000001",
            "工作站",
            "me@127.0.0.1:22",
            "/home/user",
            "/home/user/workspace",
            hostKey = encodeKey(SshKey.generate().blob),
        )
    private val second =
        RemoteHost(
            "r-00000002",
            "vps",
            "me@127.0.0.1:2222",
            "/root",
            "/root",
            hostKey = encodeKey(SshKey.generate().blob),
        )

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

    private fun harness(hosts: List<RemoteHost> = listOf(remote, second)): Harness {
        val settings = Settings.of(app)
        val transport = InMemoryHubTransport().installDefaultConvHandlers()
        lateinit var conversations: ConversationStore
        lateinit var bridge: HubBridge
        val deviceSettings =
            DeviceSettingsStore(
                settings = settings,
                bridgeProvider = { bridge },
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

    @Test
    fun selectingAHostStartsTheNewConversationThere() {
        harness().use { h ->
            assertEquals(remote.id, h.deviceSettings.backend)
            h.deviceSettings.selectBackend(second.id)
            assertEquals(second.id, h.deviceSettings.backend)
            assertEquals(second.id, h.conversations.current.backend)
            assertEquals("/root", h.conversations.current.cwd)
            h.deviceSettings.selectBackend("r-nope")
            assertEquals(second.id, h.deviceSettings.backend)
            h.deviceSettings.selectBackend(remote.id)
            assertEquals(remote.id, h.conversations.current.backend)
            assertEquals("/home/user/workspace", h.conversations.current.cwd)
        }
    }

    @Test
    fun openingASessionOnAnotherHostMovesTheSidebarThere() {
        harness().use { h ->
            val summary =
                SessionSummary(
                    "s-remote",
                    "/root/.codex/sessions/2026/12/05/s-remote.jsonl",
                    "/root/Zeta",
                    "远程会话",
                    "",
                    0L,
                    backend = second.id,
                )
            h.conversations.open(summary)
            assertEquals(second.id, h.conversations.current.backend)
            assertEquals(second.id, h.deviceSettings.backend)
            val opened = h.conversations.current
            h.conversations.startNew()
            assertNotSame(opened, h.conversations.current)
            assertEquals(second.id, h.conversations.current.backend)
        }
    }

    @Test
    fun unavailableReportsMissingAndRemovedHosts() {
        harness(hosts = emptyList()).use { h ->
            assertFalse(h.deviceSettings.usable(""))
            assertEquals("还没有选择设备", h.deviceSettings.unavailable(""))
            h.deviceSettings.updateRemoteHosts(listOf(second))
            assertTrue(h.deviceSettings.usable(second.id))
            assertNull(h.deviceSettings.unavailable(second.id))
            h.deviceSettings.selectBackend(second.id)
            assertEquals(second.id, h.conversations.current.backend)
            assertEquals("/root", h.conversations.current.cwd)
            assertEquals("该远程设备已从设置中移除", h.deviceSettings.unavailable("r-gone"))
        }
    }

    @Test
    fun removingTheHostInUsePrefersAConnectedOne() {
        val third = remote.copy(id = "r-third")
        harness(hosts = listOf(remote.copy(connected = false), second, third)).use { h ->
            h.deviceSettings.selectBackend(third.id)
            h.deviceSettings.updateRemoteHosts(listOf(remote.copy(connected = false), second))
            assertEquals("第一台的「连接」关着，改看开着的", second.id, h.deviceSettings.backend)
            assertEquals(second.id, h.conversations.current.backend)
        }
    }

    @Test
    fun pickingTheLastHostLeavesTheAllHostsList() {
        val relisted = mutableListOf<String>()
        val deviceSettings =
            DeviceSettingsStore(
                settings = Settings.of(app),
                bridgeProvider = { null },
                onRelistBackend = { relisted += it },
            )
        deviceSettings.updateRemoteHosts(listOf(remote, second))
        deviceSettings.selectBackend(remote.id)
        deviceSettings.selectAllHosts()
        deviceSettings.updateRemoteHosts(listOf(remote))
        relisted.clear()
        deviceSettings.listOnly(remote.id)
        assertEquals("只剩一台时点它，也要告诉中枢不再列全部", listOf(remote.id), relisted)
        deviceSettings.updateRemoteHosts(listOf(remote, second))
        assertFalse(deviceSettings.allHosts)
    }

    @Test
    fun removingTheHostInUseFallsBackToAnotherOrEmpty() {
        harness().use { h ->
            h.deviceSettings.selectBackend(second.id)
            val onSecond = h.conversations.current
            h.deviceSettings.updateRemoteHosts(listOf(remote))
            assertEquals(remote.id, h.deviceSettings.backend)
            assertEquals(remote.id, h.conversations.current.backend)
            assertNotSame(onSecond, h.conversations.current)

            h.deviceSettings.updateRemoteHosts(emptyList())
            assertEquals("", h.deviceSettings.backend)
            assertEquals("", h.conversations.current.backend)
        }
    }

    @Test
    fun loginChangesOnlyWaitForThatHostsOwnConversations() {
        harness().use { h ->
            h.deviceSettings.selectBackend(remote.id)
            h.conversations.current.core { it.copy(busy = true) }
            assertFalse(h.conversations.canChangeLogin(remote.id))
            assertTrue(h.conversations.canChangeLogin(second.id))
            h.conversations.current.core { it.copy(busy = false) }
            h.deviceSettings.selectBackend(second.id)
            h.conversations.current.core { it.copy(busy = true) }
            assertFalse(h.conversations.canChangeLogin(second.id))
            assertTrue(h.conversations.canChangeLogin(remote.id))
        }
    }

    @Test
    fun disconnectingAHostReleasesItsConversationsUntilReconnected() {
        harness(hosts = listOf(remote)).use { h ->
            h.conversations.open(
                SessionSummary(
                    "s-remote",
                    "/home/user/.codex/sessions/2026/12/05/s-remote.jsonl",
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
        harness(hosts = listOf(second)).use { h ->
            h.deviceSettings.selectBackend(second.id)
            val active = h.conversations.current
            active.core { it.copy(busy = true) }
            assertFalse(active.notStarted)
            h.conversations.renewBlank()
            assertSame(active, h.conversations.current)
            h.deviceSettings.setHostKey(second.id, "zeta")
            assertSame(active, h.conversations.current)
            assertEquals("zeta", h.deviceSettings.remoteHost(second.id)?.key)
        }
    }
}
