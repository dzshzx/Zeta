package com.dzshzx.zeta.phone

import java.util.concurrent.locks.ReentrantLock

/**
 * 物理主屏跨会话互斥闸门：
 * - 仅锁物理 `mainDisplay`，绝不影响多个后台虚拟屏并行操作；
 * - 使用可中断 [ReentrantLock]（`lockInterruptibly`），收到请求取消通知时排队线程立刻退出；
 * - 严格遵守全局锁序 `ControlGate.await() -> PhoneTools.lock -> MainDisplayGate.lock ->
 *   UiSettleTracker.lock`；
 * - 绝不跨 `waitFor()` 的 `pause()`/`lockChanged.await()` 持有，也不回调 `PhoneTools.lock` 或
 *   `PhoneHost.phones`。
 */
internal class MainDisplayGate {
    private val lock = ReentrantLock()

    inline fun <T> withDisplay(onAgentDisplay: Boolean, block: () -> T): T {
        if (onAgentDisplay) return block()
        lock.lockInterruptibly()
        try {
            return block()
        } finally {
            lock.unlock()
        }
    }
}
