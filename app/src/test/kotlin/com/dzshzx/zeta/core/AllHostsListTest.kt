package com.dzshzx.zeta.core

import android.app.Application
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.RobolectricTests
import com.dzshzx.zeta.core.hub.HubBridge
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.shots.Fixtures
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.experimental.categories.Category
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/** 侧栏列全部设备的对话（设备胶囊里的「全部设备」）：各台的列表合在一起、各读各的；选回一台就只列那台。 */
@RunWith(RobolectricTestRunner::class)
@Category(RobolectricTests::class)
@Config(sdk = [37])
class AllHostsListTest {
    private val app = ApplicationProvider.getApplicationContext<Application>()
    private val remote = Fixtures.workstation.id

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

    private fun harness(hosts: List<RemoteHost> = listOf(Fixtures.workstation)): Harness {
        val settings = Settings.of(app)
        val transport = InMemoryHubTransport()
        lateinit var sessionList: SessionList
        lateinit var bridge: HubBridge
        val deviceSettings =
            DeviceSettingsStore(
                settings = settings,
                isLocalDebianReady = { true },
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
            assertEquals(listOf(Backends.LOCAL), h.deviceSettings.listedBackends)
            h.deviceSettings.selectAllHosts()
            assertTrue(h.deviceSettings.allHosts)
            assertEquals(listOf(Backends.LOCAL, remote), h.deviceSettings.listedBackends)

            val list = h.sessionList
            list.listedOn(
                Backends.LOCAL,
                listOf(session("p2", Backends.LOCAL, 40), session("p1", Backends.LOCAL, 10)),
            )
            list.listedOn(remote, listOf(session("w2", remote, 30), session("w1", remote, 20)))
            assertEquals(setOf("p1", "p2", "w1", "w2"), list.sessions.map { it.id }.toSet())
            // 重读其中一台：只换它的，另一台的留着
            list.listedOn(remote, listOf(session("w3", remote, 50)))
            assertEquals(setOf("p1", "p2", "w3"), list.sessions.map { it.id }.toSet())
        }
    }

    /** 一台推来的变化（zeta-helper serve）：只换、只删那台的项，别的主机上同 id 的不动。 */
    @Test
    fun pushedChangesTouchOnlyTheirHost() {
        harness().use { h ->
            h.deviceSettings.selectAllHosts()
            val list = h.sessionList
            list.received(
                Backends.LOCAL,
                true,
                listOf(session("p2", Backends.LOCAL, 40), session("p1", Backends.LOCAL, 10)),
                emptyList(),
            )
            list.received(
                remote,
                true,
                listOf(session("w1", remote, 20), session("p1", remote, 5)),
                emptyList(),
            )
            assertEquals(
                setOf(
                    "p1" to Backends.LOCAL,
                    "p2" to Backends.LOCAL,
                    "w1" to remote,
                    "p1" to remote,
                ),
                list.sessions.map { it.id to it.backend }.toSet(),
            )
            list.received(
                Backends.LOCAL,
                false,
                listOf(session("p1", Backends.LOCAL, 60)),
                listOf("p2"),
            )
            assertEquals(
                setOf("p1" to Backends.LOCAL, "w1" to remote, "p1" to remote),
                list.sessions.map { it.id to it.backend }.toSet(),
            )
        }
    }

    @Test
    fun choosingOneHostLeavesAllHosts() {
        harness().use { h ->
            h.deviceSettings.selectAllHosts()
            h.sessionList.listedOn(remote, listOf(session("w1", remote, 20)))
            // 新对话空白页上的胶囊只换新对话开在哪台，列表照旧列全部
            h.deviceSettings.selectBackend(remote)
            assertTrue(h.deviceSettings.allHosts)
            assertEquals(remote, h.deviceSettings.backend)
            assertEquals(listOf("w1"), h.sessionList.sessions.map { it.id })
            // 侧栏的胶囊选一台：只列那台，别的主机的那些不留
            h.deviceSettings.listOnly(Backends.LOCAL)
            assertFalse(h.deviceSettings.allHosts)
            assertEquals(listOf(Backends.LOCAL), h.deviceSettings.listedBackends)
            assertTrue(h.sessionList.sessions.isEmpty())
            // 选的就是侧栏正看着的那台：它已经读到的那些留着
            h.deviceSettings.selectAllHosts()
            h.sessionList.listedOn(Backends.LOCAL, listOf(session("p1", Backends.LOCAL, 10)))
            h.sessionList.listedOn(remote, listOf(session("w1", remote, 20)))
            h.deviceSettings.listOnly(Backends.LOCAL)
            assertEquals(listOf("p1"), h.sessionList.sessions.map { it.id })
        }
    }

    /** 没有远程设备了，「全部设备」不算数。 */
    @Test
    fun allHostsNeedsARemoteHost() {
        harness(hosts = emptyList()).use { h ->
            h.deviceSettings.selectAllHosts()
            assertFalse(h.deviceSettings.allHosts)
        }
    }
}
