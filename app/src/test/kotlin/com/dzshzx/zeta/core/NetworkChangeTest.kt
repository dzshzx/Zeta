package com.dzshzx.zeta.core

import com.dzshzx.zeta.core.NetworkChange.Reconnect
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class NetworkChangeTest {
    @Test
    fun firstNetworkIsOnlyRemembered() {
        val change = NetworkChange<String>()
        assertTrue("收到首个可用回调前应允许处理能力变化", change.isCurrent("wifi"))
        assertNull("注册回调时报的当前网络不算变化", change.available("wifi"))
        assertTrue(change.isCurrent("wifi"))
        assertFalse(change.isCurrent("cellular"))
        assertNull("同一个网络再报一次也不算", change.available("wifi"))
    }

    @Test
    fun switchingToAnotherNetworkReconnects() {
        val change = NetworkChange<String>()
        change.available("wifi")
        assertEquals(Reconnect("wifi", wasLost = false), change.available("cellular"))
        assertFalse(change.isCurrent("wifi"))
        assertTrue(change.isCurrent("cellular"))
        assertNull(change.available("cellular"))
    }

    @Test
    fun sameNetworkBackAfterLossReconnects() {
        val change = NetworkChange<String>()
        change.available("wifi")
        assertTrue(change.lost("wifi"))
        assertFalse("已断开网络的过期能力回调不应视为当前网络", change.isCurrent("wifi"))
        assertEquals(Reconnect("wifi", wasLost = true), change.available("wifi"))
        assertTrue(change.isCurrent("wifi"))
        assertNull(change.available("wifi"))
    }

    @Test
    fun losingAnOldNetworkIsNotALoss() {
        val change = NetworkChange<String>()
        change.available("wifi")
        change.available("cellular")
        assertFalse(change.lost("wifi"))
        assertNull(change.available("cellular"))
    }

    @Test
    fun lossBeforeAnyNetworkDoesNotReconnect() {
        val change = NetworkChange<String>()
        assertFalse(change.lost("wifi"))
        assertNull(change.available("wifi"))
    }
}
