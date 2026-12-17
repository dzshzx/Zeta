package com.dzshzx.zeta.core

import android.app.Application
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.RobolectricTests
import com.dzshzx.zeta.core.hub.HubBridge
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.ui.Fixtures
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.experimental.categories.Category
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

@RunWith(RobolectricTestRunner::class)
@Category(RobolectricTests::class)
@Config(sdk = [37])
class AllHostsListTest {
    private val app = ApplicationProvider.getApplicationContext<Application>()
    private val hostA = Fixtures.workstation
    private val hostB = RemoteHost("r-second", "VPS", "me@127.0.0.1:2222", "/root", "/root")
    private val backendA = hostA.id
    private val backendB = hostB.id

    private class Harness(
        val deviceSettings: DeviceSettingsStore,
        val sessionList: SessionList,
        private val bridge: HubBridge,
        private val transport: InMemoryHubTransport,
    ) : AutoCloseable {
        override fun close() {
            bridge.close()
            transport.shutdown()
        }
    }

    private fun harness(hosts: List<RemoteHost> = listOf(hostA, hostB)): Harness {
        val settings = Settings.of(app)
        val transport = InMemoryHubTransport()
        lateinit var sessionList: SessionList
        lateinit var bridge: HubBridge
        val deviceSettings =
            DeviceSettingsStore(
                settings = settings,
                bridgeProvider = { bridge },
                onRelistBackend = { sessionList.listOnly(it) },
                onListAllSessions = { sessionList.listAll() },
            )
        sessionList = SessionList(deviceSettings = deviceSettings)
        bridge = HubBridge(deviceSettings = deviceSettings, sessionList = sessionList) { transport }
        bridge.bindClient(transport)
        sessionList.attachHubBridge(bridge)
        if (hosts.isNotEmpty()) deviceSettings.updateRemoteHosts(hosts)
        return Harness(deviceSettings, sessionList, bridge, transport)
    }

    private fun session(id: String, backend: String, updated: Long) =
        SessionSummary(id, "/p/$id.jsonl", "/w", id, "", updated, backend = backend)

    @Test
    fun listsOfAllHostsAreMerged() {
        harness().use { h ->
            assertEquals(listOf(backendA), h.deviceSettings.listedBackends)
            h.deviceSettings.selectAllHosts()
            assertTrue(h.deviceSettings.allHosts)
            assertEquals(listOf(backendA, backendB), h.deviceSettings.listedBackends)

            val list = h.sessionList
            list.listedOn(
                backendA,
                listOf(session("p2", backendA, 40), session("p1", backendA, 10)),
            )
            list.listedOn(
                backendB,
                listOf(session("w2", backendB, 30), session("w1", backendB, 20)),
            )
            assertEquals(setOf("p1", "p2", "w1", "w2"), list.sessions.map { it.id }.toSet())
            list.listedOn(backendB, listOf(session("w3", backendB, 50)))
            assertEquals(setOf("p1", "p2", "w3"), list.sessions.map { it.id }.toSet())
        }
    }

    @Test
    fun pushedChangesTouchOnlyTheirHost() {
        harness().use { h ->
            h.deviceSettings.selectAllHosts()
            val list = h.sessionList
            list.received(
                backendA,
                true,
                listOf(session("p2", backendA, 40), session("p1", backendA, 10)),
                emptyList(),
            )
            list.received(
                backendB,
                true,
                listOf(session("w1", backendB, 20), session("p1", backendB, 5)),
                emptyList(),
            )
            assertEquals(
                setOf(
                    "p1" to backendA,
                    "p2" to backendA,
                    "w1" to backendB,
                    "p1" to backendB,
                ),
                list.sessions.map { it.id to it.backend }.toSet(),
            )
            list.received(
                backendA,
                false,
                listOf(session("p1", backendA, 60)),
                listOf("p2"),
            )
            assertEquals(
                setOf("p1" to backendA, "w1" to backendB, "p1" to backendB),
                list.sessions.map { it.id to it.backend }.toSet(),
            )
        }
    }

    @Test
    fun choosingOneHostLeavesAllHosts() {
        harness().use { h ->
            h.deviceSettings.selectAllHosts()
            h.sessionList.listedOn(backendB, listOf(session("w1", backendB, 20)))
            h.deviceSettings.selectBackend(backendB)
            assertTrue(h.deviceSettings.allHosts)
            assertEquals(backendB, h.deviceSettings.backend)
            assertEquals(listOf("w1"), h.sessionList.sessions.map { it.id })
            h.deviceSettings.listOnly(backendA)
            assertFalse(h.deviceSettings.allHosts)
            assertEquals(listOf(backendA), h.deviceSettings.listedBackends)
            assertTrue(h.sessionList.sessions.isEmpty())
            h.deviceSettings.selectAllHosts()
            h.sessionList.listedOn(backendA, listOf(session("p1", backendA, 10)))
            h.sessionList.listedOn(backendB, listOf(session("w1", backendB, 20)))
            h.deviceSettings.listOnly(backendA)
            assertEquals(listOf("p1"), h.sessionList.sessions.map { it.id })
        }
    }

    @Test
    fun allHostsNeedsMultipleRemoteHosts() {
        harness(hosts = listOf(hostA)).use { h ->
            h.deviceSettings.selectAllHosts()
            assertFalse(h.deviceSettings.allHosts)
        }
        harness(hosts = emptyList()).use { h ->
            h.deviceSettings.selectAllHosts()
            assertFalse(h.deviceSettings.allHosts)
        }
    }
}
