package com.dzshzx.zeta.core

import android.app.Application
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.RobolectricTests
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.core.ssh.MemorySshKeyStore
import com.dzshzx.zeta.phone.RecordDelivery
import com.dzshzx.zeta.ui.Fixtures
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotSame
import org.junit.Assert.assertSame
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.experimental.categories.Category
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

@RunWith(RobolectricTestRunner::class)
@Category(RobolectricTests::class)
@Config(sdk = [37])
class BridgeClientsTest {
    private val app = ApplicationProvider.getApplicationContext<Application>()

    private fun newRuntime(): ZetaRuntime {
        return testRuntime(
                app,
                transport = InMemoryHubTransport(),
                keyFactory = { Fixtures.sshKey },
                keyStore = MemorySshKeyStore(),
            )
            .also {
                it.deviceSettings.updateRemoteHosts(listOf(Fixtures.workstation))
                it.deviceSettings.selectBackend(Fixtures.workstation.id)
                it.conversations.renewBlank()
            }
    }

    @Test
    fun sameKeyGetsItsOwnPhoneToolsBackAcrossConnections() {
        val rt = newRuntime()
        try {
            val first = rt.platform.phoneHost.openLocalBridged("bridge-test") { false }
            rt.platform.phoneHost.onLocalBridgeCall("bridge-test", started = true)
            rt.platform.phoneHost.onLocalBridgeCall("bridge-test", started = false)
            assertSame(first, rt.platform.phoneHost.openLocalBridged("bridge-test") { false })
            val other = rt.platform.phoneHost.openLocalBridged("other") { false }
            assertNotSame("换一个标识是另一份手机工具", first, other)
            assertSame(other, rt.platform.phoneHost.openLocalBridged("other") { false })
            assertEquals(
                listOf(
                    PhoneHost.localBridgeKey("bridge-test"),
                    PhoneHost.localBridgeKey("other"),
                ),
                rt.platform.bridgeFoci.map { it.key },
            )
        } finally {
            rt.host.shutdown()
        }
    }

    @Test
    fun bridgedPhoneToolsAreNotTheConversationsOnes() {
        val rt = newRuntime()
        try {
            val bridged = rt.platform.phoneHost.openLocalBridged("workstation") { false }
            assertNotSame(rt.conversations.current.phone, bridged)
        } finally {
            rt.host.shutdown()
        }
    }

    @Test
    fun isolatesSameKeyAcrossLocalAndRemoteBackendsWithoutCollision() {
        val rt = newRuntime()
        try {
            val local = rt.platform.phoneHost.openLocalBridged("term-1") { false }
            val remoteA = rt.platform.phoneHost.openBridged("term-1", "r-a") { false }
            val remoteB = rt.platform.phoneHost.openBridged("term-1", "r-b") { false }
            val remoteNamedLocal =
                rt.platform.phoneHost.openBridged("term-1", PhoneHost.LOCAL_BRIDGE_BACKEND) {
                    false
                }

            assertEquals(PhoneHost.LOCAL_BRIDGE_BACKEND, local.backend)
            assertEquals("r-a", remoteA.backend)
            assertEquals("r-b", remoteB.backend)
            assertNotSame(local, remoteA)
            assertNotSame(remoteA, remoteB)
            assertNotSame("即使远端主机名与本机前缀同名也不能碰撞", local, remoteNamedLocal)
            assertSame(remoteA, rt.platform.phoneHost.openBridged("term-1", "r-a") { false })
            assertSame(local, rt.platform.phoneHost.localBridgeSession("term-1"))
            assertSame(remoteA, rt.platform.phoneHost.bridgeSession("term-1", "r-a"))
            assertSame(remoteB, rt.platform.phoneHost.bridgeSession("term-1", "r-b"))
            assertSame(
                remoteNamedLocal,
                rt.platform.phoneHost.bridgeSession("term-1", PhoneHost.LOCAL_BRIDGE_BACKEND),
            )
            assertEquals(
                listOf(
                    PhoneHost.localBridgeKey("term-1"),
                    PhoneHost.remoteBridgeKey("r-a", "term-1"),
                    PhoneHost.remoteBridgeKey("r-b", "term-1"),
                    PhoneHost.remoteBridgeKey(PhoneHost.LOCAL_BRIDGE_BACKEND, "term-1"),
                ),
                rt.platform.bridgeFoci.map { it.key },
            )

            assertSame(
                "本机 root 客户端不得向远端主机转发录屏",
                RecordDelivery.Local,
                local.recorder.delivery,
            )
            assertTrue(remoteA.recorder.delivery is RecordDelivery.Remote)
            assertEquals("r-a", (remoteA.recorder.delivery as RecordDelivery.Remote).backend)
            assertTrue(remoteB.recorder.delivery is RecordDelivery.Remote)
            assertEquals("r-b", (remoteB.recorder.delivery as RecordDelivery.Remote).backend)
            val convPhone = rt.platform.phoneHost.phoneFor("conv-1", "r-a")
            assertTrue(convPhone.recorder.delivery is RecordDelivery.Remote)
            assertEquals("r-a", (convPhone.recorder.delivery as RecordDelivery.Remote).backend)
        } finally {
            rt.host.shutdown()
        }
    }
}
