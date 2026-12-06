package com.dzshzx.zeta.core.hub

import com.dzshzx.zeta.core.diag.DiagLog
import com.dzshzx.zeta.core.diag.DiagTopic
import java.util.concurrent.atomic.AtomicBoolean

/**
 * 各 Bridge 共用的 [HubTransport] 绑定：记住当前传输实例，切换实例时把监听从旧实例摘下、挂到新实例上。
 *
 * [provider] 按需创建或返回共用传输层；[closed] 是所属 Bridge 的关闭标记，置位后不再绑定；Bridge 关闭时调用 [unbind] 摘掉全部监听。
 */
internal class HubClientBinding(
    private val closed: AtomicBoolean,
    private val provider: () -> HubTransport,
    private val observer: HubTransport.LifecycleObserver? = null,
    private val deltaListener: ((HubDelta) -> Unit)? = null,
    private val eventListener: ((HubEvent) -> Unit)? = null,
) {
    @Volatile
    var client: HubTransport? = null
        private set

    /** 已绑定且处于运行态的传输实例。 */
    val running: HubTransport?
        get() = client?.takeIf { it.isRunning }

    /** 把监听挂到 [next] 上（幂等，不主动拉起子进程）。 */
    fun bind(next: HubTransport) {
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

    /** 经 [provider] 取得传输实例并绑定；已关闭或取不到（记一条诊断日志）时返回 null。 */
    fun obtain(): HubTransport? {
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

    /** 经 [obtain] 取得传输实例并按需启动、触发一次初始全量快照；失败时回滚 [initialSynced] 并返回 null。 */
    fun obtainSynced(initialSynced: AtomicBoolean, failureLabel: String): HubTransport? {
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

    private fun detach(old: HubTransport) {
        deltaListener?.let(old::removeDeltaListener)
        eventListener?.let(old::removeEventListener)
        observer?.let(old::removeObserver)
    }
}
