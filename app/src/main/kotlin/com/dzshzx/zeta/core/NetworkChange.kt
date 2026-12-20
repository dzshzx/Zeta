package com.dzshzx.zeta.core

/**
 * 从系统默认网络的回调里挑出要让中枢断开重连的时刻：默认网络换成了另一个，或者断过网又恢复（回来的是同一个网络也算，
 * 断网期间连接可能已经坏了）。注册回调时系统报的当前网络只记下、不算变化；断掉的不是当前那个网络时不算断网。 系统按顺序在同一个线程上回调，这里不加锁。[N] 在手机上是
 * [android.net.Network]。
 */
internal class NetworkChange<N : Any> {
    /** 要断开重连的一次变化：原来的网络 [previous]，中间断过网 [wasLost]。 */
    data class Reconnect<N>(val previous: N, val wasLost: Boolean)

    private var last: N? = null
    private var lost = false

    /** 默认网络 [network] 可用了；要断开重连时返回这次变化，否则返回 null。 */
    fun available(network: N): Reconnect<N>? {
        val previous = last
        val wasLost = lost
        last = network
        lost = false
        return if (previous != null && (previous != network || wasLost))
            Reconnect(previous, wasLost)
        else null
    }

    /** [network] 是否为当前活跃默认网络（尚未收到首个可用回调前也返回 true，避免吞掉初始能力变化；已断开时返回 false）。 */
    fun isCurrent(network: N): Boolean = last == null || (!lost && last == network)

    /** 网络 [network] 断了；仅当断掉的是当前默认网络时记录并返回 true。 */
    fun lost(network: N): Boolean {
        if (last != network) return false
        lost = true
        return true
    }
}
