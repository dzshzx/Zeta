package com.dzshzx.zeta.core

import android.app.Application
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.shots.Fixtures
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotSame
import org.junit.Assert.assertSame
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/**
 * 手机工具的外部入口按客户端标识各给一份手机工具（[openBridged]）：工作站上的命令一次调用连一次， 同一个标识重连拿回原来那份（后台屏幕上的应用、上次读屏的控件编号都在里面，
 * 所以能按上次的编号点按）；换一个标识是另一份，用不到别人的编号。 真套接字、root 身份（普通用户连上被拒）和真的开应用在模拟器上验（devicetest 的
 * PhoneBridgeTest）。
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [37])
class BridgeClientsTest {
    private val app = ApplicationProvider.getApplicationContext<Application>()

    @Test
    fun sameKeyGetsItsOwnPhoneToolsBackAcrossConnections() {
        val hub = Fixtures.readyHub(app)
        val first = hub.phoneHost.openBridged("bridge-test") { false }
        // 一次调用结束、连接断开后再连
        hub.phoneHost.onBridgeCall("bridge-test", started = true)
        hub.phoneHost.onBridgeCall("bridge-test", started = false)
        assertSame(first, hub.phoneHost.openBridged("bridge-test") { false })
        val other = hub.phoneHost.openBridged("other") { false }
        assertNotSame("换一个标识是另一份手机工具", first, other)
        assertSame(other, hub.phoneHost.openBridged("other") { false })
        assertEquals(listOf("bridge-test", "other"), hub.bridgeFoci.map { it.key })
    }

    @Test
    fun bridgedPhoneToolsAreNotTheConversationsOnes() {
        val hub = Fixtures.readyHub(app)
        val bridged = hub.phoneHost.openBridged("workstation") { false }
        assertNotSame(hub.current.phone, bridged)
    }
}
