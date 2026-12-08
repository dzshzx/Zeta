package com.dzshzx.zeta.core

import android.app.Application
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.RobolectricTests
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.core.ssh.MemorySshKeyStore
import com.dzshzx.zeta.shots.Fixtures
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotSame
import org.junit.Assert.assertSame
import org.junit.Test
import org.junit.experimental.categories.Category
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/**
 * 手机工具的外部入口按客户端标识各给一份手机工具（[openBridged]）：工作站上的命令一次调用连一次， 同一个标识重连拿回原来那份（后台屏幕上的应用、上次读屏的控件编号都在里面，
 * 所以能按上次的编号点按）；换一个标识是另一份，用不到别人的编号。 真套接字、root 身份（普通用户连上被拒）和真的开应用在模拟器上验（devicetest 的
 * PhoneBridgeTest）。
 */
@RunWith(RobolectricTestRunner::class)
@Category(RobolectricTests::class)
@Config(sdk = [37])
class BridgeClientsTest {
    private val app = ApplicationProvider.getApplicationContext<Application>()

    private fun newRuntime(): ZetaRuntime {
        Settings.of(app).env = Fixtures.env
        return testRuntime(
                app,
                transport = InMemoryHubTransport(),
                keyFactory = { Fixtures.sshKey },
                keyStore = MemorySshKeyStore(),
            )
            .also { it.platform.environment.setup = SetupState.Ready }
    }

    @Test
    fun sameKeyGetsItsOwnPhoneToolsBackAcrossConnections() {
        val rt = newRuntime()
        try {
            val first = rt.platform.phoneHost.openBridged("bridge-test") { false }
            // 一次调用结束、连接断开后再连
            rt.platform.phoneHost.onBridgeCall("bridge-test", started = true)
            rt.platform.phoneHost.onBridgeCall("bridge-test", started = false)
            assertSame(first, rt.platform.phoneHost.openBridged("bridge-test") { false })
            val other = rt.platform.phoneHost.openBridged("other") { false }
            assertNotSame("换一个标识是另一份手机工具", first, other)
            assertSame(other, rt.platform.phoneHost.openBridged("other") { false })
            assertEquals(listOf("bridge-test", "other"), rt.platform.bridgeFoci.map { it.key })
        } finally {
            rt.host.shutdown()
        }
    }

    @Test
    fun bridgedPhoneToolsAreNotTheConversationsOnes() {
        val rt = newRuntime()
        try {
            val bridged = rt.platform.phoneHost.openBridged("workstation") { false }
            assertNotSame(rt.conversations.current.phone, bridged)
        } finally {
            rt.host.shutdown()
        }
    }

    @Test
    fun isolatesSameKeyAcrossBackendsAndPassesBackendToPhoneTools() {
        val rt = newRuntime()
        try {
            val local = rt.platform.phoneHost.openBridged("term-1", Backends.LOCAL) { false }
            val remoteA = rt.platform.phoneHost.openBridged("term-1", "r-a") { false }
            val remoteB = rt.platform.phoneHost.openBridged("term-1", "r-b") { false }

            assertEquals(Backends.LOCAL, local.backend)
            assertEquals("r-a", remoteA.backend)
            assertEquals("r-b", remoteB.backend)
            assertNotSame(local, remoteA)
            assertNotSame(remoteA, remoteB)
            assertSame(remoteA, rt.platform.phoneHost.openBridged("term-1", "r-a") { false })
            assertSame(local, rt.platform.phoneHost.bridgeSession("term-1", Backends.LOCAL))
            assertSame(remoteA, rt.platform.phoneHost.bridgeSession("term-1", "r-a"))
            assertSame(remoteB, rt.platform.phoneHost.bridgeSession("term-1", "r-b"))
            assertEquals(
                listOf("term-1", "r-a/term-1", "r-b/term-1"),
                rt.platform.bridgeFoci.map { it.key },
            )
        } finally {
            rt.host.shutdown()
        }
    }
}
