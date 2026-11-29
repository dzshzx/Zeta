package com.dzshzx.zeta.core.hub

import com.dzshzx.zeta.core.diag.DiagLog
import com.dzshzx.zeta.core.diag.DiagTopic
import java.util.concurrent.atomic.AtomicBoolean

/**
 * 各 Bridge 共用的 [ZetaHubClient] 绑定：记住当前客户端，换客户端时把监听从旧客户端摘下、挂到新客户端上。
 *
 * [provider] 按需创建或返回共用客户端；[closed] 是所属 Bridge 的关闭标记，置位后不再绑定；Bridge 关闭时调用 [unbind] 摘掉全部监听。
 */
internal class HubClientBinding(
    private val closed: AtomicBoolean,
    private val provider: () -> ZetaHubClient,
    private val observer: ZetaHubClient.ChildObserver,
    private val deltaListener: ((HubDelta) -> Unit)? = null,
    private val eventListener: ((HubEvent) -> Unit)? = null,
) {
    @Volatile
    var client: ZetaHubClient? = null
        private set

    /** 已绑定且子进程正在运行的客户端。 */
    val running: ZetaHubClient?
        get() = client?.takeIf { it.isRunning }

    /** 把监听挂到 [next] 上（幂等，不主动拉起子进程）。 */
    fun bind(next: ZetaHubClient) {
        synchronized(this) {
            if (closed.get() || client === next) return
            client?.let(::detach)
            client = next
            deltaListener?.let(next::addDeltaListener)
            eventListener?.let(next::addEventListener)
            next.addObserver(observer)
        }
    }

    fun unbind() {
        synchronized(this) {
            client?.let(::detach)
            client = null
        }
    }

    /** 经 [provider] 取得客户端并绑定；已关闭或取不到（记一条诊断日志）时返回 null。 */
    fun obtain(): ZetaHubClient? {
        if (closed.get()) return null
        val next =
            runCatching(provider).getOrElse { err ->
                DiagLog.warn(
                    DiagTopic.App,
                    "获取 zeta-hub 客户端失败：${err.message ?: err.javaClass.simpleName}",
                )
                return null
            }
        bind(next)
        return next
    }

    private fun detach(old: ZetaHubClient) {
        deltaListener?.let(old::removeDeltaListener)
        eventListener?.let(old::removeEventListener)
        old.removeObserver(observer)
    }
}

/** 主线程上的补丁顺序判断：丢弃 `zeta-hub` 崩溃重启前（更早一代）的补丁，以及同一代里序号倒退的非全量补丁， 避免旧增量覆盖恢复后的全量快照。只在主线程使用。 */
internal class HubPatchOrder {
    private var generation = -1L
    private var seq = -1L

    /** 补丁应当应用时记下它的代与序号并返回 true。 */
    fun accept(gen: Long, seq: Long, full: Boolean): Boolean {
        if (gen < generation) return false
        if (gen == generation && !full && seq > 0L && seq < this.seq) return false
        generation = gen
        if (seq > 0L) this.seq = seq
        return true
    }
}
