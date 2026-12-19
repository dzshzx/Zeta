package com.dzshzx.zeta.phone

/**
 * 物理主屏跨会话互斥闸门：
 * - 仅锁物理 `mainDisplay`，绝不影响多个后台虚拟屏并行操作；
 * - 严格遵守全局锁序 `ControlGate.await() -> PhoneTools.lock -> MainDisplayGate.lock ->
 *   UiSettleTracker.lock`；
 * - 绝不跨 `waitFor()` 的 `pause()`/`lock.wait()` 持有，也不回调 `PhoneTools.lock` 或 `PhoneHost.phones`。
 */
internal class MainDisplayGate {
    private val lock = Any()

    inline fun <T> withDisplay(onAgentDisplay: Boolean, block: () -> T): T =
        if (onAgentDisplay) block() else synchronized(lock) { block() }
}
