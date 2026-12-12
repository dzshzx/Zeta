package com.dzshzx.zeta.core

import com.dzshzx.zeta.core.NetworkChange.Reconnect
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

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

    @Test
    fun sameNetworkBackAfterLossReconnects() {
        val change = NetworkChange<String>()
        change.available("wifi")
        change.lost("wifi")
        assertEquals(Reconnect("wifi", wasLost = true), change.available("wifi"))
        assertNull(change.available("wifi"))
    }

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
