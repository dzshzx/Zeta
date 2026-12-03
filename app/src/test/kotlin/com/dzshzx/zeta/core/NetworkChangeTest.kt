package com.dzshzx.zeta.core

import com.dzshzx.zeta.core.NetworkChange.Reconnect
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

/** 系统默认网络的回调里哪几次要让中枢断开重连（[AndroidHubPlatform] 的 watchNetwork）。网络用字符串代替。 */
class NetworkChangeTest {
    @Test
    fun firstNetworkIsOnlyRemembered() {
        val change = NetworkChange<String>()
        assertNull("注册回调时报的当前网络不算变化", change.available("wifi"))
        assertNull("同一个网络再报一次也不算", change.available("wifi"))
    }

    @Test
    fun switchingToAnotherNetworkReconnects() {
        val change = NetworkChange<String>()
        change.available("wifi")
        assertEquals(Reconnect("wifi", wasLost = false), change.available("cellular"))
        assertNull(change.available("cellular"))
    }

    /** 开关飞行模式：断网后回来的是同一个网络也要重连，回来以后再报一次不重连。 */
    @Test
    fun sameNetworkBackAfterLossReconnects() {
        val change = NetworkChange<String>()
        change.available("wifi")
        change.lost("wifi")
        assertEquals(Reconnect("wifi", wasLost = true), change.available("wifi"))
        assertNull(change.available("wifi"))
    }

    /** 已经换走的旧网络这时才报断开：当前的网络没断，不算断网。 */
    @Test
    fun losingAnOldNetworkIsNotALoss() {
        val change = NetworkChange<String>()
        change.available("wifi")
        change.available("cellular")
        change.lost("wifi")
        assertNull(change.available("cellular"))
    }

    @Test
    fun lossBeforeAnyNetworkDoesNotReconnect() {
        val change = NetworkChange<String>()
        change.lost("wifi")
        assertNull(change.available("wifi"))
    }
}
