package com.dzshzx.zeta.phone.browser

import java.util.concurrent.TimeUnit
import java.util.concurrent.locks.ReentrantLock
import kotlin.concurrent.withLock

/**
 * 浏览器的接管闸门（[AgentBrowser] 持有，全应用一份）：用户在浏览器页上接管时，Claude 的浏览器操作在 [await] 前等着， 直到交还、被作废（停止这一轮），或等满
 * [timeoutMs]。工具线程在 [await] 里等，主线程经 [hold] 开关；[cancel] 任何线程都能调。
 */
internal class BrowserGate(private val timeoutMs: Long = TimeUnit.MINUTES.toMillis(30)) {
    private val lock = ReentrantLock()
    private val changed = lock.newCondition()
    private var held = false
    private var generation = 0
    private var cancelReason = ""

    /** 用户接管着时等。返回不该执行的原因，可以执行时返回 null。 */
    fun await(): String? = lock.withLock {
        if (!held) return null
        val mine = generation
        var left = TimeUnit.MILLISECONDS.toNanos(timeoutMs)
        while (held && generation == mine) {
            if (left <= 0) {
                val minutes = TimeUnit.MILLISECONDS.toMinutes(timeoutMs)
                return "用户接管了浏览器，$minutes 分钟内没有交还，这次操作没有执行。先别再用浏览器，在回复里告诉用户做到哪一步了"
            }
            left = changed.awaitNanos(left)
        }
        if (generation != mine) cancelReason else null
    }

    /** 接管（[held] 为 true）或交还。 */
    fun hold(held: Boolean) {
        lock.withLock {
            this.held = held
            changed.signalAll()
        }
    }

    /** 正在等的操作作废，交回 [reason]；没接管时什么也不做，之后来的照常。 */
    fun cancel(reason: String) {
        lock.withLock {
            if (!held) return
            generation++
            cancelReason = reason
            changed.signalAll()
        }
    }
}
