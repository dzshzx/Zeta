package com.dzshzx.zeta.xposed

import io.github.libxposed.api.XposedInterface
import java.util.concurrent.CopyOnWriteArrayList
import java.util.concurrent.atomic.AtomicBoolean
import java.util.concurrent.atomic.AtomicInteger

/** 可安全解绑的 Hook 句柄抽象（生产封装 `XposedInterface.HookHandle`，纯 JVM 测试可注入假句柄）。 */
internal fun interface Unhookable {
    fun unhook()
}

internal fun XposedInterface.HookHandle.asUnhookable(): Unhookable = Unhookable { unhook() }

/**
 * 子系统级 Hook 熔断器：
 * - 任一 Hook 回调连续异常达到 [maxConsecutiveErrors]（默认 3 次）时自动熔断并立即解绑本子系统所有 Hook， 静默降级至现有用户态路径（例如
 *   `VdHelper` 或 `AccessibilityGuard`），绝不影响 `system_server` 稳定性；
 * - 任一成功调用立即清零连续异常计数；
 * - 支持外部热开关（如 RemotePreferences 置 false 或签名核验失败）主动调用 [unhookAll] 即时卸载。
 */
internal class HookCircuitBreaker(
    val subsystem: String,
    val maxConsecutiveErrors: Int = DEFAULT_MAX_ERRORS,
    private val onTripped: (subsystem: String, error: Throwable) -> Unit = { _, _ -> },
) {
    private val handles = CopyOnWriteArrayList<Unhookable>()
    private val consecutive = AtomicInteger(0)
    private val trippedFlag = AtomicBoolean(false)

    val isTripped: Boolean
        get() = trippedFlag.get()

    val consecutiveErrors: Int
        get() = consecutive.get()

    val handleCount: Int
        get() = handles.size

    fun register(handle: Unhookable) {
        if (trippedFlag.get()) {
            runCatching { handle.unhook() }
            return
        }
        handles += handle
        if (trippedFlag.get()) unhookAll()
    }

    fun register(handle: XposedInterface.HookHandle) = register(handle.asUnhookable())

    fun recordSuccess() {
        if (consecutive.get() != 0) consecutive.set(0)
    }

    /** 记录一次 Hook 内部异常；达到阈值时触发熔断并解绑全部句柄，返回是否本次触发了熔断。 */
    fun recordFailure(error: Throwable): Boolean {
        if (trippedFlag.get()) return false
        val count = consecutive.incrementAndGet()
        if (count >= maxConsecutiveErrors && trippedFlag.compareAndSet(false, true)) {
            unhookAll()
            runCatching { onTripped(subsystem, error) }
            return true
        }
        return false
    }

    /** 主动卸载本子系统所有已注册 Hook（幂等，吞掉底层解绑异常）。 */
    fun unhookAll() {
        val snapshot = ArrayList(handles)
        handles.clear()
        for (handle in snapshot) {
            runCatching { handle.unhook() }
        }
    }

    /** 熔断状态下不执行自定义逻辑；未熔断时运行 [block]，捕获异常计入熔断器并回退到 [fallback]。 */
    inline fun <T> runGuarded(fallback: () -> T, block: () -> T): T {
        if (isTripped) return fallback()
        return try {
            val result = block()
            recordSuccess()
            result
        } catch (t: Throwable) {
            recordFailure(t)
            fallback()
        }
    }

    companion object {
        const val DEFAULT_MAX_ERRORS = 3
    }
}
