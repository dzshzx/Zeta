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
    private val observer: ZetaHubClient.ChildObserver? = null,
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
            observer?.let(next::addObserver)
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

    /** 经 [obtain] 取得客户端并按需拉起子进程、触发一次初始全量快照；失败时回滚 [initialSynced] 并返回 null。 */
    fun obtainSynced(initialSynced: AtomicBoolean, failureLabel: String): ZetaHubClient? {
        val client = obtain() ?: return null
        if (initialSynced.compareAndSet(false, true)) {
            runCatching {
                client.start()
                client.ensureInitialSnapshot()
            }
                .onFailure { err ->
                    initialSynced.set(false)
                    DiagLog.warn(
                        DiagTopic.App,
                        "拉取 zeta-hub 初始快照失败（$failureLabel）：${err.message ?: err.javaClass.simpleName}",
                    )
                    return null
                }
        }
        return client
    }

    private fun detach(old: ZetaHubClient) {
        deltaListener?.let(old::removeDeltaListener)
        eventListener?.let(old::removeEventListener)
        observer?.let(old::removeObserver)
    }
}
