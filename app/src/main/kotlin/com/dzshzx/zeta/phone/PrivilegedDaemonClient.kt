package com.dzshzx.zeta.phone

import android.content.Context
import android.os.SystemClock
import android.util.Log
import com.dzshzx.zeta.core.AppVariant
import com.dzshzx.zeta.core.PrivilegedProcessLauncher
import com.dzshzx.zeta.core.RootExec
import com.dzshzx.zeta.core.WmsExcludeConfig
import com.dzshzx.zeta.core.exitsWithin
import com.dzshzx.zeta.core.shizuku.ShizukuBinderSnapshot
import com.dzshzx.zeta.core.shizuku.ShizukuBridge
import com.dzshzx.zeta.phone.tools.appProcess
import java.io.BufferedInputStream
import java.io.ByteArrayOutputStream
import java.io.InputStream
import java.io.OutputStream
import java.util.Base64
import java.util.concurrent.CompletableFuture
import java.util.concurrent.ConcurrentHashMap
import java.util.concurrent.CountDownLatch
import java.util.concurrent.Executors
import java.util.concurrent.ScheduledExecutorService
import java.util.concurrent.ScheduledFuture
import java.util.concurrent.TimeUnit
import java.util.concurrent.TimeoutException
import java.util.concurrent.atomic.AtomicBoolean
import java.util.concurrent.atomic.AtomicInteger
import java.util.concurrent.atomic.AtomicLong
import java.util.concurrent.atomic.AtomicReference
import kotlin.concurrent.thread

/**
 * 常驻特权输入注入的三态结果：
 * - [INJECTED]：守护进程确认已注入完成；
 * - [UNAVAILABLE]：守护进程未就绪/无 Root/写管道失败或在事件派发前明确拒绝，调用方可安全回退无障碍或 `input`；
 * - [UNCERTAIN]：命令已 `flush()` 进入守护进程但后续超时、EOF 或线程被中断，事件可能已送达 InputDispatcher，禁止调用方回退重发非幂等手势。
 */
enum class InjectOutcome {
    INJECTED,
    UNAVAILABLE,
    UNCERTAIN,
}

/** 判定 `VdHelper` 返回的 `VD_ERR:` 错误属于派发前明确失败（可回退）还是派发后结果不确定（禁重发）。 */
internal fun classifyDaemonError(reply: String): InjectOutcome {
    val detail = reply.removePrefix(VdHelper.ERROR)
    if (detail.startsWith("${PrivilegedActions.ERR_RUNTIME}:")) return InjectOutcome.UNCERTAIN
    val safeToFallback =
        detail.contains("bad ") ||
            detail.contains("no display") ||
            detail.contains("no InputManager") ||
            detail.contains("inject down failed") ||
            detail.contains("inject swipe down failed") ||
            detail.contains("PRE_DISPATCH") ||
            detail.contains("BAD_ARGS") ||
            detail.contains("PERM") ||
            detail.contains("NO_SERVICE") ||
            detail.contains("NO_DISPLAY") ||
            detail.contains("UNSUPPORTED") ||
            detail == "released"
    return if (safeToFallback) InjectOutcome.UNAVAILABLE else InjectOutcome.UNCERTAIN
}

/** 跨屏幕常驻特权输入注入接口：真机走 [PrivilegedDaemonClient]，单测可注入假实现或 [NoopInputInjector]。 */
internal interface DisplayInputInjector {
    fun injectTap(displayId: Int, x: Int, y: Int, durationMs: Long = 25L): InjectOutcome

    fun injectMultiTap(
        displayId: Int,
        x: Int,
        y: Int,
        count: Int,
        gapMs: Long = MultiTap.GAP_MS,
        tapMs: Long = MultiTap.TAP_MS,
    ): InjectOutcome = InjectOutcome.UNAVAILABLE

    fun injectSwipe(
        displayId: Int,
        x1: Int,
        y1: Int,
        x2: Int,
        y2: Int,
        durationMs: Long = 220L,
        pressMs: Long = 0L,
        holdMs: Long = 0L,
    ): InjectOutcome

    fun injectKey(displayId: Int, keyCode: Int): InjectOutcome

    fun injectTextAscii(displayId: Int, text: String): InjectOutcome = InjectOutcome.UNAVAILABLE
}

internal object NoopInputInjector : DisplayInputInjector {
    override fun injectTap(displayId: Int, x: Int, y: Int, durationMs: Long): InjectOutcome =
        InjectOutcome.UNAVAILABLE

    override fun injectSwipe(
        displayId: Int,
        x1: Int,
        y1: Int,
        x2: Int,
        y2: Int,
        durationMs: Long,
        pressMs: Long,
        holdMs: Long,
    ): InjectOutcome = InjectOutcome.UNAVAILABLE

    override fun injectKey(displayId: Int, keyCode: Int): InjectOutcome = InjectOutcome.UNAVAILABLE
}

/** 主屏 `capture_display` 直截结果。 */
internal sealed interface CaptureDisplayOutcome {
    data class Success(val result: CaptureDisplayResult) : CaptureDisplayOutcome

    data object Secure : CaptureDisplayOutcome

    data object PermDenied : CaptureDisplayOutcome

    data object Unavailable : CaptureDisplayOutcome
}

/** 特权守护进程高频 RPC 契约：继承 [DisplayInputInjector]，供 [PhoneTools] 与单测注入假实现或 [NoopPrivilegedRpc]。 */
internal interface PrivilegedRpc : DisplayInputInjector {
    fun listTasks(): List<RootTask>?

    fun listTasksResult(): RpcResult =
        listTasks()?.let { RpcResult.Ok(PrivilegedActions.encodeTasksTsv(it)) }
            ?: RpcResult.Unavailable

    fun moveTask(taskId: Int, targetDisplayId: Int): RpcResult

    fun startActivity(
        displayId: Int,
        userId: Int,
        flags: Int,
        noAnim: Boolean,
        action: String?,
        category: String?,
        uri: String?,
        pkg: String?,
        component: String?,
    ): RpcResult

    fun resolveActivity(userId: Int, action: String?, uri: String?, pkg: String?): RpcResult

    fun statusBar(action: String): RpcResult

    fun displaySize(displayId: Int): Pair<Int, Int>?

    fun displaySizeResult(displayId: Int): RpcResult =
        displaySize(displayId)?.let { RpcResult.Ok("${it.first} ${it.second}") }
            ?: RpcResult.Unavailable

    fun captureDisplay(
        displayId: Int,
        maxEdge: Int,
        quality: Int,
        rejectSecure: Boolean,
        computeGrid: Boolean,
    ): CaptureDisplayOutcome = CaptureDisplayOutcome.Unavailable

    fun isWmsCaptureExcludeActive(context: Context): Boolean = false

    fun injectMultiTapResult(
        displayId: Int,
        x: Int,
        y: Int,
        count: Int,
        gapMs: Long = MultiTap.GAP_MS,
        tapMs: Long = MultiTap.TAP_MS,
    ): RpcResult = outcomeToRpcResult(injectMultiTap(displayId, x, y, count, gapMs, tapMs))

    fun injectTextAsciiResult(displayId: Int, text: String): RpcResult =
        outcomeToRpcResult(injectTextAscii(displayId, text))
}

internal object NoopPrivilegedRpc : PrivilegedRpc {
    override fun injectTap(displayId: Int, x: Int, y: Int, durationMs: Long): InjectOutcome =
        InjectOutcome.UNAVAILABLE

    override fun injectSwipe(
        displayId: Int,
        x1: Int,
        y1: Int,
        x2: Int,
        y2: Int,
        durationMs: Long,
        pressMs: Long,
        holdMs: Long,
    ): InjectOutcome = InjectOutcome.UNAVAILABLE

    override fun injectKey(displayId: Int, keyCode: Int): InjectOutcome = InjectOutcome.UNAVAILABLE

    override fun listTasks(): List<RootTask>? = null

    override fun moveTask(taskId: Int, targetDisplayId: Int): RpcResult = RpcResult.Unavailable

    override fun startActivity(
        displayId: Int,
        userId: Int,
        flags: Int,
        noAnim: Boolean,
        action: String?,
        category: String?,
        uri: String?,
        pkg: String?,
        component: String?,
    ): RpcResult = RpcResult.Unavailable

    override fun resolveActivity(
        userId: Int,
        action: String?,
        uri: String?,
        pkg: String?,
    ): RpcResult = RpcResult.Unavailable

    override fun statusBar(action: String): RpcResult = RpcResult.Unavailable

    override fun displaySize(displayId: Int): Pair<Int, Int>? = null
}

private fun outcomeToRpcResult(outcome: InjectOutcome): RpcResult =
    when (outcome) {
        InjectOutcome.INJECTED -> RpcResult.Ok("")
        InjectOutcome.UNAVAILABLE -> RpcResult.Unavailable
        InjectOutcome.UNCERTAIN -> RpcResult.Uncertain
    }

/** 受控特权守护进程句柄：隔离 Root `Process` 与后续 Shizuku `IRemoteProcess`，并支持纯 JVM 管道单测。 */
internal interface ManagedDaemonProcess {
    val inputStream: InputStream
    val outputStream: OutputStream
    val isAlive: Boolean

    fun exitsWithin(timeoutMs: Long): Boolean

    fun forceKill()

    /** Releases any remaining transport handles (e.g. stderr PFD) after process exit. */
    fun release() {}
}

internal enum class DaemonRole {
    PRIMARY,
    CLIPBOARD,
}

internal fun interface DaemonLauncher {
    fun launch(role: DaemonRole): ManagedDaemonProcess?

    fun sharesPrimaryForClipboard(): Boolean = false
}

/** 守护进程单次 RPC 的结构化结果。 */
internal sealed interface RpcResult {
    data class Ok(val payload: String) : RpcResult

    data class Err(val code: String, val detail: String) : RpcResult

    data object Unavailable : RpcResult

    data object Uncertain : RpcResult
}

/**
 * 进程级懒加载的双通道特权守护客户端：
 * - **Root 模式**：主常驻守护（[DaemonRole.PRIMARY]）以 `uid=1000` 启动（免疫 HyperOS `adbinput` 限制）；剪贴板读写按需懒起
 *   `uid=2000` 伴生守护（[DaemonRole.CLIPBOARD]，空闲 5 分钟自动发 `shutdown` 退出）。
 * - **Shizuku（`uid=2000`）单实例模式**：若主守护启动回报 `uid=2000`，剪贴板直接复用主守护不另起第二进程。
 * - **seq 多路复用**：写锁仅覆盖 `write + flush`，读线程零拷贝 `indexOf(' ')` 切头并施加 4MB 单行硬上限，允许 `I` 通道长滑动与 `R` 通道高速
 *   RPC 并发互不阻塞。
 * - **幂等/非幂等边界**：幂等读操作在 EOF 时自动重启重试一次；非幂等操作（输入注入、`start_activity` 等）在 `flush()` 后遇
 *   EOF/超时/中断直接回收进程并返回 [RpcResult.Uncertain] / [InjectOutcome.UNCERTAIN]，绝不重发；启动失败或连续闪退触发 60s 负缓存。
 */
internal class PrivilegedDaemonClient(
    private val launcher: DaemonLauncher,
    private val clockMs: () -> Long = SystemClock::uptimeMillis,
    private val clipboardIdleTimeoutMs: Long = CLIPBOARD_IDLE_TIMEOUT_MS,
    private val readyTimeoutMs: Long = READY_TIMEOUT_MS,
    private val maxLineBytes: Int = MAX_LINE_BYTES,
    private val onPrimaryPidChanged: ((Int) -> Unit)? = null,
    private val wmsModuleActiveProvider: (Context) -> Boolean = { false },
    private val wmsExcludeEnabledProvider: (Context) -> Boolean = { true },
    private val confirmedPrimaryPidProvider: (() -> Int)? = null,
    initialShizukuReady: Boolean = false,
) : PrivilegedRpc {
    private val primarySlot =
        DaemonSlot(
            name = "primary",
            role = DaemonRole.PRIMARY,
            idleTimeoutMs = 0L,
        )
    private val clipboardSlot =
        DaemonSlot(
            name = "clipboard",
            role = DaemonRole.CLIPBOARD,
            idleTimeoutMs = clipboardIdleTimeoutMs,
        )

    private val idleScheduler: ScheduledExecutorService =
        Executors.newSingleThreadScheduledExecutor { r ->
            Thread(r, "zeta-daemon-idle").apply { isDaemon = true }
        }
    private val pidReportLock = Any()
    private val lastReportedPrimaryPid = AtomicInteger(0)
    private val lastShizukuReady = AtomicBoolean(initialShizukuReady)
    private val primaryDeathListeners = java.util.concurrent.CopyOnWriteArrayList<() -> Unit>()

    /** 注册主守护断开回调（用于守护托管的虚拟屏及时触发 `onGone` 毒化画布）。返回注销函数。 */
    internal fun addPrimaryDeathListener(listener: () -> Unit): () -> Unit {
        primaryDeathListeners.add(listener)
        return { primaryDeathListeners.remove(listener) }
    }

    private fun notifyPrimaryDeath() {
        for (listener in primaryDeathListeners) {
            try {
                listener()
            } catch (_: Throwable) {}
        }
    }

    /** 首次活跃 GUI 会话启动时后台异步预热 `uid=2000` 剪贴板伴生守护（复用 5 分钟闲置自动退出机制）。 */
    fun prewarmClipboardAsync() {
        val targetSlot = slotForClipboard()
        if (targetSlot !== clipboardSlot) return
        if (clipboardSlot.activePid() != null) return
        thread(name = "zeta-clip-prewarm", isDaemon = true) {
            runCatching { clipboardSlot.prewarm() }
        }
    }

    /** 当前活跃主守护 PID（供 Step 5 LSPosed 浮层排除校验）；未启动为 null。 */
    val activePrimaryPid: Int?
        get() = primarySlot.activePid()

    /** 当前活跃主守护 UID；未启动为 null。 */
    val activePrimaryUid: Int?
        get() = primarySlot.activeUid()

    /**
     * Clears 60s negative caches on both slots so newly granted backends take effect immediately.
     */
    fun clearNegativeCache() {
        primarySlot.clearNegativeCache()
        clipboardSlot.clearNegativeCache()
    }

    /** Clears negative caches on the rising edge when Shizuku transitions into ready state. */
    internal fun onShizukuSnapshot(snapshot: ShizukuBinderSnapshot) {
        val wasReady = lastShizukuReady.getAndSet(snapshot.isReady)
        if (!wasReady && snapshot.isReady) {
            clearNegativeCache()
        }
    }

    /**
     * Returns true only when the primary daemon is active, its PID has been registered for capture
     * exclusion, the LSPosed module is confirmed active, and `wms_capture_exclude_enabled` is on.
     */
    override fun isWmsCaptureExcludeActive(context: Context): Boolean {
        val activePid = activePrimaryPid?.takeIf { it > 0 } ?: return false
        val registeredPid = confirmedPrimaryPidProvider?.invoke() ?: lastReportedPrimaryPid.get()
        if (registeredPid != activePid) return false
        if (!runCatching { wmsModuleActiveProvider(context) }.getOrDefault(false)) return false
        return runCatching { wmsExcludeEnabledProvider(context) }.getOrDefault(false)
    }

    private fun syncPrimaryPid() {
        val callback = onPrimaryPidChanged ?: return
        val current = primarySlot.activePidOrZero()
        synchronized(pidReportLock) {
            if (current == lastReportedPrimaryPid.get()) return
            lastReportedPrimaryPid.set(current)
            try {
                callback(current)
            } catch (_: Throwable) {}
        }
    }

    override fun injectTap(displayId: Int, x: Int, y: Int, durationMs: Long): InjectOutcome {
        val dur = durationMs.coerceIn(5L, 5_000L)
        return toInjectOutcome(
            primarySlot.call(
                lane = PrivilegedDaemon.LANE_INJECT,
                command = "tap $displayId $x $y $dur",
                timeoutMs = maxOf(BASE_TIMEOUT_MS, dur + 1_500L),
                idempotent = false,
            ),
        )
    }

    override fun injectMultiTap(
        displayId: Int,
        x: Int,
        y: Int,
        count: Int,
        gapMs: Long,
        tapMs: Long,
    ): InjectOutcome = toInjectOutcome(injectMultiTapResult(displayId, x, y, count, gapMs, tapMs))

    override fun injectMultiTapResult(
        displayId: Int,
        x: Int,
        y: Int,
        count: Int,
        gapMs: Long,
        tapMs: Long,
    ): RpcResult {
        val c = count.coerceIn(1, 10)
        val g = gapMs.coerceIn(10L, 500L)
        val t = tapMs.coerceIn(5L, 500L)
        val estMs = c * t + (c - 1) * g
        return primarySlot.call(
            lane = PrivilegedDaemon.LANE_INJECT,
            command = "multi_tap $displayId $x $y $c $g $t",
            timeoutMs = maxOf(BASE_TIMEOUT_MS, estMs + 1_500L),
            idempotent = false,
        )
    }

    override fun injectSwipe(
        displayId: Int,
        x1: Int,
        y1: Int,
        x2: Int,
        y2: Int,
        durationMs: Long,
        pressMs: Long,
        holdMs: Long,
    ): InjectOutcome {
        val dur = durationMs.coerceIn(30L, 5_000L)
        val press = pressMs.coerceIn(0L, 5_000L)
        val hold = holdMs.coerceIn(0L, 5_000L)
        return toInjectOutcome(
            primarySlot.call(
                lane = PrivilegedDaemon.LANE_INJECT,
                command = "swipe $displayId $x1 $y1 $x2 $y2 $dur $press $hold",
                timeoutMs = maxOf(BASE_TIMEOUT_MS, dur + press + hold + 1_500L),
                idempotent = false,
            ),
        )
    }

    override fun injectKey(displayId: Int, keyCode: Int): InjectOutcome =
        toInjectOutcome(
            primarySlot.call(
                lane = PrivilegedDaemon.LANE_INJECT,
                command = "key $displayId $keyCode",
                timeoutMs = BASE_TIMEOUT_MS,
                idempotent = false,
            ),
        )

    override fun injectTextAscii(displayId: Int, text: String): InjectOutcome =
        toInjectOutcome(injectTextAsciiResult(displayId, text))

    override fun injectTextAsciiResult(displayId: Int, text: String): RpcResult {
        if (text.isEmpty() || text.any { it.code < 32 || it.code > 126 }) {
            return RpcResult.Unavailable
        }
        val b64 = PrivilegedDaemon.encodeB64(text)
        return primarySlot.call(
            lane = PrivilegedDaemon.LANE_INJECT,
            command = "text_ascii $displayId $b64",
            timeoutMs = maxOf(BASE_TIMEOUT_MS, text.length * 15L + 1_500L),
            idempotent = false,
        )
    }

    fun ping(): Boolean =
        primarySlot.call(
            lane = PrivilegedDaemon.LANE_RPC,
            command = "ping",
            timeoutMs = BASE_TIMEOUT_MS,
            idempotent = true,
        ) is RpcResult.Ok

    fun createVirtualDisplay(
        authority: String,
        token: String,
        width: Int,
        height: Int,
        dpi: Int,
        displayName: String,
    ): RpcResult {
        if (!isValidSingleToken(authority) || !isValidSingleToken(token)) {
            return RpcResult.Err(PrivilegedActions.ERR_BAD_ARGS, "invalid create_vd args")
        }
        val nameB64 = PrivilegedDaemon.encodeB64(displayName)
        return primarySlot.call(
            lane = PrivilegedDaemon.LANE_RPC,
            command = "create_vd $authority $token $width $height $dpi $nameB64",
            timeoutMs = VD_CREATE_TIMEOUT_MS,
            idempotent = false,
        )
    }

    fun sleepVirtualDisplay(displayId: Int): RpcResult {
        if (displayId <= 0) {
            return RpcResult.Err(PrivilegedActions.ERR_BAD_ARGS, "invalid displayId $displayId")
        }
        return primarySlot.call(
            lane = PrivilegedDaemon.LANE_RPC,
            command = "sleep_vd $displayId",
            timeoutMs = BASE_TIMEOUT_MS,
            idempotent = false,
        )
    }

    fun wakeVirtualDisplay(displayId: Int): RpcResult {
        if (displayId <= 0) {
            return RpcResult.Err(PrivilegedActions.ERR_BAD_ARGS, "invalid displayId $displayId")
        }
        return primarySlot.call(
            lane = PrivilegedDaemon.LANE_RPC,
            command = "wake_vd $displayId",
            timeoutMs = BASE_TIMEOUT_MS,
            idempotent = false,
        )
    }

    fun releaseVirtualDisplay(displayId: Int): RpcResult {
        if (displayId <= 0) {
            return RpcResult.Err(PrivilegedActions.ERR_BAD_ARGS, "invalid displayId $displayId")
        }
        return primarySlot.call(
            lane = PrivilegedDaemon.LANE_RPC,
            command = "release_vd $displayId",
            timeoutMs = BASE_TIMEOUT_MS,
            idempotent = false,
        )
    }

    fun removeTasksOnDisplay(displayId: Int): RpcResult {
        if (displayId <= 0) {
            return RpcResult.Err(
                PrivilegedActions.ERR_BAD_ARGS,
                "refusing to remove tasks on display $displayId",
            )
        }
        return primarySlot.call(
            lane = PrivilegedDaemon.LANE_RPC,
            command = "remove_tasks_on_display $displayId",
            timeoutMs = BASE_TIMEOUT_MS,
            idempotent = false,
        )
    }

    override fun listTasks(): List<RootTask>? =
        (listTasksResult() as? RpcResult.Ok)?.let { ok ->
            runCatching { PrivilegedActions.decodeTasksTsv(ok.payload) }.getOrNull()
        }

    override fun listTasksResult(): RpcResult =
        primarySlot.call(
            lane = PrivilegedDaemon.LANE_RPC,
            command = "list_tasks",
            timeoutMs = BASE_TIMEOUT_MS,
            idempotent = true,
        )

    override fun moveTask(taskId: Int, targetDisplayId: Int): RpcResult =
        primarySlot.call(
            lane = PrivilegedDaemon.LANE_RPC,
            command = "move_task $taskId $targetDisplayId",
            timeoutMs = BASE_TIMEOUT_MS,
            idempotent = false,
        )

    override fun startActivity(
        displayId: Int,
        userId: Int,
        flags: Int,
        noAnim: Boolean,
        action: String?,
        category: String?,
        uri: String?,
        pkg: String?,
        component: String?,
    ): RpcResult {
        val cmd = buildString {
            append("start_activity ")
            append(displayId)
            append(' ')
            append(userId)
            append(' ')
            append(flags)
            append(' ')
            append(if (noAnim) 1 else 0)
            append(' ')
            append(PrivilegedDaemon.encodeB64Opt(action))
            append(' ')
            append(PrivilegedDaemon.encodeB64Opt(category))
            append(' ')
            append(PrivilegedDaemon.encodeB64Opt(uri))
            append(' ')
            append(PrivilegedDaemon.encodeB64Opt(pkg))
            append(' ')
            append(PrivilegedDaemon.encodeB64Opt(component))
        }
        return primarySlot.call(
            lane = PrivilegedDaemon.LANE_RPC,
            command = cmd,
            timeoutMs = START_ACTIVITY_TIMEOUT_MS,
            idempotent = false,
        )
    }

    override fun resolveActivity(
        userId: Int,
        action: String?,
        uri: String?,
        pkg: String?,
    ): RpcResult {
        val cmd =
            "resolve_activity $userId ${PrivilegedDaemon.encodeB64Opt(action)} " +
                "${PrivilegedDaemon.encodeB64Opt(uri)} ${PrivilegedDaemon.encodeB64Opt(pkg)}"
        return primarySlot.call(
            lane = PrivilegedDaemon.LANE_RPC,
            command = cmd,
            timeoutMs = BASE_TIMEOUT_MS,
            idempotent = true,
        )
    }

    fun appOpsGet(userId: Int, packageName: String, opCode: Int): RpcResult {
        if (!isValidSingleToken(packageName)) {
            return RpcResult.Err(PrivilegedActions.ERR_BAD_ARGS, "invalid packageName")
        }
        return primarySlot.call(
            lane = PrivilegedDaemon.LANE_RPC,
            command = "appops_get $userId $packageName $opCode",
            timeoutMs = BASE_TIMEOUT_MS,
            idempotent = true,
        )
    }

    fun appOpsSet(userId: Int, packageName: String, opCode: Int, mode: String): RpcResult {
        if (!isValidSingleToken(packageName) || !isValidSingleToken(mode)) {
            return RpcResult.Err(PrivilegedActions.ERR_BAD_ARGS, "invalid appops_set args")
        }
        return primarySlot.call(
            lane = PrivilegedDaemon.LANE_RPC,
            command = "appops_set $userId $packageName $opCode $mode",
            timeoutMs = BASE_TIMEOUT_MS,
            idempotent = true,
        )
    }

    fun clipboardGet(): RpcResult =
        slotForClipboard()
            .call(
                lane = PrivilegedDaemon.LANE_RPC,
                command = "clip_get",
                timeoutMs = BASE_TIMEOUT_MS,
                idempotent = true,
            )

    fun clipboardSet(text: String?, sensitive: Boolean = false): RpcResult {
        val arg = PrivilegedDaemon.encodeB64Opt(text)
        val command = if (sensitive) "clip_set $arg 1" else "clip_set $arg"
        return slotForClipboard()
            .call(
                lane = PrivilegedDaemon.LANE_RPC,
                command = command,
                timeoutMs = BASE_TIMEOUT_MS,
                idempotent = true,
            )
    }

    override fun statusBar(action: String): RpcResult {
        if (!isValidSingleToken(action)) {
            return RpcResult.Err(PrivilegedActions.ERR_BAD_ARGS, "invalid statusbar action")
        }
        return primarySlot.call(
            lane = PrivilegedDaemon.LANE_RPC,
            command = "statusbar $action",
            timeoutMs = BASE_TIMEOUT_MS,
            idempotent = true,
        )
    }

    override fun displaySize(displayId: Int): Pair<Int, Int>? {
        val res = displaySizeResult(displayId) as? RpcResult.Ok ?: return null
        val sp = res.payload.indexOf(' ')
        if (sp <= 0) return null
        val w = res.payload.substring(0, sp).toIntOrNull() ?: return null
        val h = res.payload.substring(sp + 1).trim().toIntOrNull() ?: return null
        return if (w > 0 && h > 0) w to h else null
    }

    override fun displaySizeResult(displayId: Int): RpcResult =
        primarySlot.call(
            lane = PrivilegedDaemon.LANE_RPC,
            command = "display_size $displayId",
            timeoutMs = BASE_TIMEOUT_MS,
            idempotent = true,
        )

    override fun captureDisplay(
        displayId: Int,
        maxEdge: Int,
        quality: Int,
        rejectSecure: Boolean,
        computeGrid: Boolean,
    ): CaptureDisplayOutcome {
        val secureFlag = if (rejectSecure) 1 else 0
        val gridFlag = if (computeGrid) 1 else 0
        return when (
            val res =
                primarySlot.call(
                    lane = PrivilegedDaemon.LANE_RPC,
                    command = "capture_display $displayId $maxEdge $quality $secureFlag $gridFlag",
                    timeoutMs = ScreenCapture.CAPTURE_DISPLAY_TIMEOUT_MS,
                    idempotent = true,
                )
        ) {
            is RpcResult.Ok ->
                parseCaptureDisplayPayload(res.payload)?.let(CaptureDisplayOutcome::Success)
                    ?: CaptureDisplayOutcome.Unavailable
            is RpcResult.Err ->
                when (res.code) {
                    PrivilegedActions.ERR_SECURE -> CaptureDisplayOutcome.Secure
                    PrivilegedActions.ERR_PERM -> CaptureDisplayOutcome.PermDenied
                    else -> CaptureDisplayOutcome.Unavailable
                }
            RpcResult.Unavailable,
            RpcResult.Uncertain -> CaptureDisplayOutcome.Unavailable
        }
    }

    /** 供自定义 RPC 扩展与协议单元测试直调指定通道。 */
    internal fun callRaw(
        lane: String,
        command: String,
        timeoutMs: Long = BASE_TIMEOUT_MS,
        idempotent: Boolean = lane == PrivilegedDaemon.LANE_RPC,
        role: DaemonRole = DaemonRole.PRIMARY,
    ): RpcResult {
        val slot = if (role == DaemonRole.CLIPBOARD) slotForClipboard() else primarySlot
        return slot.call(lane, command, timeoutMs, idempotent)
    }

    /** 主动关闭全部守护实例（测试清理或后端切换时调用）。 */
    fun shutdownAll() {
        primarySlot.shutdown()
        clipboardSlot.shutdown()
    }

    private fun slotForClipboard(): DaemonSlot =
        when (primarySlot.activeUid()) {
            PrivilegedActions.SHELL_UID -> primarySlot
            PrivilegedActions.SYSTEM_UID -> clipboardSlot
            else -> if (launcher.sharesPrimaryForClipboard()) primarySlot else clipboardSlot
        }

    private fun isValidSingleToken(value: String): Boolean =
        value.isNotEmpty() && value.none { it.isWhitespace() }

    private sealed interface WireReply {
        data class Ok(val payload: String) : WireReply

        data class Err(val code: String, val detail: String) : WireReply

        data object Eof : WireReply
    }

    private class DaemonSession(
        val process: ManagedDaemonProcess,
        val pid: Int,
        val uid: Int,
        val pending: ConcurrentHashMap<Long, CompletableFuture<WireReply>>,
        val closed: AtomicBoolean,
        val tearingDown: AtomicBoolean,
    ) {
        val writeLock = Any()
    }

    private inner class DaemonSlot(
        private val name: String,
        private val role: DaemonRole,
        private val idleTimeoutMs: Long,
    ) {
        private val stateLock = Any()
        @Volatile private var session: DaemonSession? = null
        private val seqGen = AtomicLong(0L)
        private var failedAtMs = 0L
        private var crashesWithoutSuccess = 0
        private var idleTask: ScheduledFuture<*>? = null

        fun activePid(): Int? = session?.takeIf { !it.closed.get() && it.process.isAlive }?.pid

        fun activePidOrZero(): Int = activePid()?.takeIf { it > 0 } ?: 0

        fun activeUid(): Int? = session?.takeIf { !it.closed.get() && it.process.isAlive }?.uid

        fun clearNegativeCache() {
            synchronized(stateLock) {
                failedAtMs = 0L
                crashesWithoutSuccess = 0
            }
        }

        fun prewarm() {
            val active = ensureSession() ?: return
            touchIdleTimer(active)
        }

        fun call(lane: String, command: String, timeoutMs: Long, idempotent: Boolean): RpcResult {
            if ('\n' in command || '\r' in command) {
                return RpcResult.Err(PrivilegedActions.ERR_BAD_ARGS, "command contains line break")
            }
            for (attempt in 0 until 2) {
                val active = ensureSession() ?: return RpcResult.Unavailable
                val seq = seqGen.incrementAndGet()
                val future = CompletableFuture<WireReply>()
                active.pending[seq] = future
                val frameBytes = "$seq $lane $command\n".toByteArray(Charsets.UTF_8)
                var wrote = false
                var preClosed = false
                synchronized(active.writeLock) {
                    if (active.closed.get() || !active.process.isAlive) {
                        preClosed = true
                    } else {
                        wrote =
                            runCatching {
                                active.process.outputStream.write(frameBytes)
                                active.process.outputStream.flush()
                            }
                                .isSuccess
                    }
                }
                if (preClosed || !wrote) {
                    active.pending.remove(seq)
                    teardownIfCurrent(active, sendShutdown = false)
                    if (attempt == 0) continue
                    return RpcResult.Unavailable
                }
                touchIdleTimer(active)
                val wire: WireReply =
                    try {
                        future.get(timeoutMs, TimeUnit.MILLISECONDS) ?: WireReply.Eof
                    } catch (_: InterruptedException) {
                        Thread.currentThread().interrupt()
                        active.pending.remove(seq)
                        if (lane == PrivilegedDaemon.LANE_INJECT) {
                            teardownIfCurrent(active, sendShutdown = false)
                        }
                        Thread.currentThread().interrupt()
                        return if (idempotent) RpcResult.Unavailable else RpcResult.Uncertain
                    } catch (_: TimeoutException) {
                        active.pending.remove(seq)
                        Log.w(TAG, "[$name] '$command' timed out after ${timeoutMs}ms")
                        teardownIfCurrent(active, sendShutdown = false)
                        return if (idempotent) RpcResult.Unavailable else RpcResult.Uncertain
                    } catch (_: Throwable) {
                        active.pending.remove(seq)
                        teardownIfCurrent(active, sendShutdown = false)
                        return if (idempotent) RpcResult.Unavailable else RpcResult.Uncertain
                    }
                when (wire) {
                    is WireReply.Ok -> {
                        synchronized(stateLock) { crashesWithoutSuccess = 0 }
                        touchIdleTimer(active)
                        return RpcResult.Ok(wire.payload)
                    }
                    is WireReply.Err -> {
                        synchronized(stateLock) { crashesWithoutSuccess = 0 }
                        touchIdleTimer(active)
                        return RpcResult.Err(wire.code, wire.detail)
                    }
                    WireReply.Eof -> {
                        var toreDown = false
                        val hitNegCache =
                            synchronized(stateLock) {
                                if (session === active) {
                                    teardownLockedIfCurrent(active, sendShutdown = false)
                                    toreDown = true
                                }
                                crashesWithoutSuccess++
                                if (crashesWithoutSuccess >= CRASH_NEG_CACHE_THRESHOLD) {
                                    failedAtMs = clockMs()
                                    true
                                } else false
                            }
                        if (toreDown && role == DaemonRole.PRIMARY) {
                            syncPrimaryPid()
                            notifyPrimaryDeath()
                        }
                        if (idempotent && attempt == 0 && !hitNegCache) continue
                        return if (idempotent) RpcResult.Unavailable else RpcResult.Uncertain
                    }
                }
            }
            return RpcResult.Unavailable
        }

        fun shutdown() {
            var toreDown = false
            synchronized(stateLock) {
                idleTask?.cancel(false)
                idleTask = null
                session?.let {
                    teardownLockedIfCurrent(it, sendShutdown = true)
                    toreDown = true
                }
            }
            if (toreDown && role == DaemonRole.PRIMARY) {
                syncPrimaryPid()
                notifyPrimaryDeath()
            }
        }

        private fun touchIdleTimer(active: DaemonSession) {
            if (idleTimeoutMs <= 0L) return
            synchronized(stateLock) {
                if (session !== active) return
                idleTask?.cancel(false)
                idleTask =
                    runCatching {
                        idleScheduler.schedule(
                            { teardownIfCurrent(active, sendShutdown = true) },
                            idleTimeoutMs,
                            TimeUnit.MILLISECONDS,
                        )
                    }
                        .getOrNull()
            }
        }

        private fun ensureSession(): DaemonSession? {
            session
                ?.takeIf { !it.closed.get() && it.process.isAlive }
                ?.let {
                    return it
                }
            var toreDownStale = false
            val created =
                synchronized(stateLock) {
                    val existing = session?.takeIf { !it.closed.get() && it.process.isAlive }
                    if (existing != null) return existing
                    session?.let {
                        teardownLockedIfCurrent(it, sendShutdown = false)
                        toreDownStale = true
                    }
                    val now = clockMs()
                    if (failedAtMs != 0L && now - failedAtMs < NEGATIVE_CACHE_MS) {
                        return@synchronized null
                    }

                    val proc = runCatching {
                        launcher.launch(role)
                    }
                        .onFailure { err ->
                            Log.w(TAG, "[$name] failed to launch daemon: ${err.message}")
                        }
                        .getOrNull()
                    if (proc == null) {
                        failedAtMs = now
                        return@synchronized null
                    }

                    val pending = ConcurrentHashMap<Long, CompletableFuture<WireReply>>()
                    val closed = AtomicBoolean(false)
                    val tearingDown = AtomicBoolean(false)
                    val readyLatch = CountDownLatch(1)
                    val readyPid = AtomicInteger(-1)
                    val readyUid = AtomicInteger(-1)
                    val readyOk = AtomicBoolean(false)

                    thread(name = "zeta-daemon-read-$name", isDaemon = true) {
                        val bis = BufferedInputStream(proc.inputStream, 32 * 1024)
                        try {
                            while (true) {
                                val line = readBoundedLine(bis, maxLineBytes) ?: break
                                if (line.isEmpty()) continue
                                if (!readyOk.get()) {
                                    if (line.startsWith(PrivilegedDaemon.READY_PREFIX)) {
                                        val rest =
                                            line.substring(PrivilegedDaemon.READY_PREFIX.length)
                                        val sp = rest.indexOf(' ')
                                        if (sp > 0) {
                                            readyPid.set(rest.substring(0, sp).toIntOrNull() ?: -1)
                                            readyUid.set(
                                                rest.substring(sp + 1).trim().toIntOrNull() ?: -1,
                                            )
                                        }
                                        readyOk.set(true)
                                        readyLatch.countDown()
                                        continue
                                    }
                                    if (line.startsWith(PrivilegedDaemon.ERR_PREFIX)) {
                                        Log.w(TAG, "[$name] daemon startup error: $line")
                                        readyLatch.countDown()
                                        break
                                    }
                                    continue
                                }
                                dispatchResponseLine(line, pending)
                            }
                        } catch (_: LineTooLongException) {
                            Log.w(
                                TAG,
                                "[$name] daemon line exceeded ${maxLineBytes}B limit; tearing down",
                            )
                        } catch (_: Throwable) {
                            // EOF / pipe closed
                        } finally {
                            closed.set(true)
                            try {
                                bis.close()
                            } catch (_: Throwable) {}
                            readyLatch.countDown()
                            val keys = pending.keys().toList()
                            for (k in keys) {
                                pending.remove(k)?.complete(WireReply.Eof)
                            }
                            if (readyOk.get() && !tearingDown.get()) {
                                val current = session
                                if (current != null && current.closed === closed) {
                                    teardownIfCurrent(current, sendShutdown = false)
                                } else if (tearingDown.compareAndSet(false, true)) {
                                    try {
                                        proc.outputStream.close()
                                    } catch (_: Throwable) {}
                                    try {
                                        proc.forceKill()
                                    } catch (_: Throwable) {}
                                    try {
                                        proc.release()
                                    } catch (_: Throwable) {}
                                }
                            }
                            if (role == DaemonRole.PRIMARY) syncPrimaryPid()
                        }
                    }

                    val signaled =
                        try {
                            readyLatch.await(readyTimeoutMs, TimeUnit.MILLISECONDS)
                        } catch (_: InterruptedException) {
                            Thread.currentThread().interrupt()
                            false
                        }
                    if (!signaled || !readyOk.get() || closed.get() || !proc.isAlive) {
                        Log.w(
                            TAG,
                            "[$name] daemon not ready (signaled=$signaled ok=${readyOk.get()} alive=${proc.isAlive} closed=${closed.get()})",
                        )
                        if (tearingDown.compareAndSet(false, true)) {
                            try {
                                proc.outputStream.close()
                            } catch (_: Throwable) {}
                            proc.forceKill()
                            try {
                                proc.release()
                            } catch (_: Throwable) {}
                        }
                        failedAtMs = clockMs()
                        return@synchronized null
                    }
                    failedAtMs = 0L
                    val pid = readyPid.get()
                    val uid = readyUid.get()
                    val fresh = DaemonSession(proc, pid, uid, pending, closed, tearingDown)
                    session = fresh
                    Log.i(TAG, "[$name] daemon ready pid=$pid uid=$uid")
                    fresh
                }
            if (role == DaemonRole.PRIMARY) {
                if (created != null || toreDownStale) syncPrimaryPid()
                if (toreDownStale) notifyPrimaryDeath()
                if (created != null && created.uid == PrivilegedActions.SHELL_UID) {
                    clipboardSlot.shutdown()
                }
            }
            return created
        }

        private fun teardownIfCurrent(target: DaemonSession, sendShutdown: Boolean) {
            var toreDown = false
            synchronized(stateLock) {
                if (session === target) {
                    teardownLockedIfCurrent(target, sendShutdown)
                    toreDown = true
                }
            }
            if (toreDown && role == DaemonRole.PRIMARY) {
                syncPrimaryPid()
                notifyPrimaryDeath()
            }
        }

        private fun teardownLockedIfCurrent(target: DaemonSession, sendShutdown: Boolean) {
            if (session !== target) return
            session = null
            idleTask?.cancel(false)
            idleTask = null
            target.tearingDown.set(true)
            target.closed.set(true)
            synchronized(target.writeLock) {
                if (sendShutdown) {
                    try {
                        target.process.outputStream.write(
                            "0 ${PrivilegedDaemon.LANE_RPC} shutdown\n".toByteArray(Charsets.UTF_8),
                        )
                        target.process.outputStream.flush()
                    } catch (_: Throwable) {}
                }
                try {
                    target.process.outputStream.close()
                } catch (_: Throwable) {}
            }
            val keys = target.pending.keys().toList()
            for (k in keys) {
                target.pending.remove(k)?.complete(WireReply.Eof)
            }
            val exited =
                if (Thread.currentThread().isInterrupted) {
                    false
                } else {
                    try {
                        target.process.exitsWithin(1_000L)
                    } catch (_: InterruptedException) {
                        Thread.currentThread().interrupt()
                        false
                    } catch (_: Throwable) {
                        false
                    }
                }
            if (!exited) {
                try {
                    target.process.forceKill()
                } catch (_: InterruptedException) {
                    Thread.currentThread().interrupt()
                } catch (_: Throwable) {}
            }
            try {
                target.process.release()
            } catch (_: Throwable) {}
        }
    }

    private class LineTooLongException : RuntimeException()

    companion object {
        private const val TAG = "ZetaPrivDaemon"
        internal const val DAEMON_CLASS = "com.dzshzx.zeta.phone.PrivilegedDaemon"
        internal const val SET_DAEMON_PID_SCRIPT =
            "settings put secure \"\$4\" 0 >/dev/null 2>&1 || true; settings put secure \"\$2\" \"\$3\""
        internal const val GET_ACK_PID_SCRIPT = "settings get secure \"\$2\""
        private const val ACK_POLL_ATTEMPTS = 5
        private const val ACK_POLL_STEP_MS = 60L
        private const val READY_TIMEOUT_MS = 10_000L
        private const val BASE_TIMEOUT_MS = 2_000L
        private const val VD_CREATE_TIMEOUT_MS = 10_000L
        private const val START_ACTIVITY_TIMEOUT_MS = 3_500L
        private const val NEGATIVE_CACHE_MS = 60_000L
        internal const val CLIPBOARD_IDLE_TIMEOUT_MS = 5 * 60 * 1_000L
        internal const val SERVER_IDLE_GRACE_MS = 30_000L
        private const val CRASH_NEG_CACHE_THRESHOLD = 2
        const val MAX_LINE_BYTES = 4 * 1024 * 1024

        @Volatile private var singleton: PrivilegedDaemonClient? = null

        fun forContext(context: Context): PrivilegedDaemonClient {
            singleton?.let {
                return it
            }
            val appCtx = context.applicationContext ?: context
            PrivilegedProcessLauncher.bindAppContext(appCtx)
            return synchronized(this) {
                singleton
                    ?: run {
                        val variant = AppVariant(appCtx.packageName)
                        val secureKey = WmsExcludeConfig.daemonPidSecureKey(variant)
                        val ackSecureKey = WmsExcludeConfig.daemonPidAckSecureKey(variant)
                        val targetPid = AtomicInteger(0)
                        val confirmedPid = AtomicInteger(0)
                        val polledAckPid = AtomicInteger(0)
                        val directAckReadFailed = AtomicBoolean(false)
                        val clientRef = AtomicReference<PrivilegedDaemonClient?>(null)
                        val pidSyncExecutor = Executors.newSingleThreadExecutor { r ->
                            Thread(r, "zeta-daemon-pid-sync").apply { isDaemon = true }
                        }
                        val onPidChanged: (Int) -> Unit = { pid ->
                            val normalized = pid.coerceAtLeast(0)
                            targetPid.set(normalized)
                            if (normalized == 0) polledAckPid.set(0)
                            pidSyncExecutor.execute {
                                val want = targetPid.get()
                                if (
                                    want == confirmedPid.get() &&
                                        (want == 0 || !directAckReadFailed.get())
                                ) {
                                    return@execute
                                }
                                polledAckPid.set(0)
                                val res = runCatching {
                                    PrivilegedProcessLauncher.runPositionalScript(
                                        SET_DAEMON_PID_SCRIPT,
                                        secureKey,
                                        want.toString(),
                                        ackSecureKey,
                                        timeoutMs = 5_000L,
                                        context = appCtx,
                                    )
                                }
                                    .getOrNull()
                                if (res?.exitCode == 0) {
                                    confirmedPid.set(want)
                                    if (want > 0 && directAckReadFailed.get()) {
                                        for (attempt in 0 until ACK_POLL_ATTEMPTS) {
                                            if (targetPid.get() != want) break
                                            val ackRaw = runCatching {
                                                PrivilegedProcessLauncher.runPositionalScript(
                                                        GET_ACK_PID_SCRIPT,
                                                        ackSecureKey,
                                                        timeoutMs = 2_000L,
                                                        context = appCtx,
                                                    )
                                                    .stdout
                                            }
                                                .getOrNull()
                                            if (WmsExcludeConfig.parsePidString(ackRaw) == want) {
                                                polledAckPid.set(want)
                                                break
                                            }
                                            if (attempt + 1 < ACK_POLL_ATTEMPTS) {
                                                try {
                                                    Thread.sleep(ACK_POLL_STEP_MS)
                                                } catch (_: InterruptedException) {
                                                    Thread.currentThread().interrupt()
                                                    break
                                                }
                                            }
                                        }
                                    }
                                }
                            }
                        }
                        val wmsModuleActive: (Context) -> Boolean = { ctx ->
                            val activePid = clientRef.get()?.activePrimaryPid ?: 0
                            if (activePid <= 0) {
                                false
                            } else {
                                try {
                                    val raw =
                                        android.provider.Settings.Secure.getString(
                                            ctx.contentResolver,
                                            ackSecureKey,
                                        )
                                    directAckReadFailed.set(false)
                                    WmsExcludeConfig.parsePidString(raw) == activePid
                                } catch (_: Throwable) {
                                    directAckReadFailed.set(true)
                                    polledAckPid.get() == activePid
                                }
                            }
                        }
                        PrivilegedDaemonClient(
                                launcher =
                                    AdaptiveDaemonLauncher(
                                        apkPath = { appCtx.applicationInfo.sourceDir },
                                        backendProvider = {
                                            PrivilegedProcessLauncher.activeBackend(appCtx)
                                        },
                                    ),
                                onPrimaryPidChanged = onPidChanged,
                                wmsModuleActiveProvider = wmsModuleActive,
                                confirmedPrimaryPidProvider = { confirmedPid.get() },
                                initialShizukuReady = ShizukuBridge.snapshot().isReady,
                            )
                            .also { client ->
                                clientRef.set(client)
                                ShizukuBridge.addStateChangedListener(client::onShizukuSnapshot)
                                // Close window between reading initialShizukuReady and registering
                                // the listener so a concurrent false -> true transition is caught.
                                client.onShizukuSnapshot(ShizukuBridge.snapshot())
                                singleton = client
                            }
                    }
            }
        }

        internal fun toInjectOutcome(res: RpcResult): InjectOutcome =
            when (res) {
                is RpcResult.Ok -> InjectOutcome.INJECTED
                RpcResult.Unavailable -> InjectOutcome.UNAVAILABLE
                RpcResult.Uncertain -> InjectOutcome.UNCERTAIN
                is RpcResult.Err ->
                    when (res.code) {
                        PrivilegedActions.ERR_PERM,
                        PrivilegedActions.ERR_BAD_ARGS,
                        PrivilegedActions.ERR_NO_DISPLAY,
                        PrivilegedActions.ERR_NO_SERVICE,
                        PrivilegedActions.ERR_PRE_DISPATCH,
                        PrivilegedActions.ERR_UNSUPPORTED -> InjectOutcome.UNAVAILABLE
                        else -> InjectOutcome.UNCERTAIN
                    }
            }

        /**
         * 零拷贝头部切分：仅用 `indexOf(' ')` 提取 `<seq>`、`OK|ERR`（及错误码），尾部载荷（如 400KB Base64）直接 `substring`
         * 透传，避免 `split(' ')` 复制整行。
         */
        private fun dispatchResponseLine(
            line: String,
            pending: ConcurrentHashMap<Long, CompletableFuture<WireReply>>,
        ) {
            val sp1 = line.indexOf(' ')
            if (sp1 <= 0) return
            val seq = line.substring(0, sp1).toLongOrNull() ?: return
            val future = pending.remove(seq) ?: return
            val sp2 = line.indexOf(' ', sp1 + 1)
            val status = if (sp2 < 0) line.substring(sp1 + 1) else line.substring(sp1 + 1, sp2)
            val rest = if (sp2 < 0) "" else line.substring(sp2 + 1)
            when (status) {
                "OK" -> future.complete(WireReply.Ok(rest))
                "ERR" -> {
                    val sp3 = rest.indexOf(' ')
                    val code = if (sp3 < 0) rest else rest.substring(0, sp3)
                    val detail = if (sp3 < 0) "" else rest.substring(sp3 + 1)
                    future.complete(WireReply.Err(code, detail))
                }
                else ->
                    future.complete(WireReply.Err(PrivilegedActions.ERR_RUNTIME, line.take(200)))
            }
        }

        /** 有界单行读取器：在累计字节超过 [maxBytes] 时立即中止，杜绝损坏流触发 OOM。 */
        internal fun readBoundedLine(input: BufferedInputStream, maxBytes: Int): String? {
            val buf = ByteArrayOutputStream(256)
            var sawAny = false
            while (true) {
                val b = input.read()
                if (b == -1) {
                    return if (!sawAny) null else buf.toString(Charsets.UTF_8.name())
                }
                sawAny = true
                if (b == '\n'.code) {
                    val raw = buf.toByteArray()
                    val len =
                        if (raw.isNotEmpty() && raw[raw.size - 1] == '\r'.code.toByte()) {
                            raw.size - 1
                        } else {
                            raw.size
                        }
                    return String(raw, 0, len, Charsets.UTF_8)
                }
                if (buf.size() >= maxBytes) throw LineTooLongException()
                buf.write(b)
            }
        }

        internal fun parseClipboardOk(payload: String): PrivilegedActions.ClipboardReadResult? =
            when {
                payload == "EMPTY" -> PrivilegedActions.ClipboardReadResult.Empty
                payload.startsWith("TEXT ") -> runCatching {
                        val text =
                            String(
                                Base64.getDecoder().decode(payload.substring(5)),
                                Charsets.UTF_8,
                            )
                        PrivilegedActions.ClipboardReadResult.Text(text)
                    }
                        .getOrNull()
                payload.startsWith("OTHER ") -> runCatching {
                        val desc =
                            String(
                                Base64.getDecoder().decode(payload.substring(6)),
                                Charsets.UTF_8,
                            )
                        PrivilegedActions.ClipboardReadResult.Other(desc)
                    }
                        .getOrNull()
                else -> null
            }

        internal fun parseAppOpsOk(payload: String): PrivilegedActions.AppOpsModesResult? {
            val sp1 = payload.indexOf(' ')
            if (sp1 <= 0) return null
            val sp2 = payload.indexOf(' ', sp1 + 1)
            if (sp2 <= sp1 + 1) return null
            val pkg = payload.substring(0, sp1).takeUnless { it == "-" }
            val uid = payload.substring(sp1 + 1, sp2).takeUnless { it == "-" }
            val def = payload.substring(sp2 + 1).trim().takeUnless { it == "-" || it.isEmpty() }
            return PrivilegedActions.AppOpsModesResult(pkg, uid, def)
        }
    }

    /**
     * Adaptive launcher picking Root first (`uid=1000` primary + lazy `uid=2000` clipboard), then
     * Shizuku (`uid=2000` single instance, or `--uid=1000` primary + lazy `uid=2000` clipboard when
     * Shizuku itself runs as `serverUid == 0`).
     */
    internal class AdaptiveDaemonLauncher(
        private val apkPath: () -> String,
        private val backendProvider: () -> PrivilegedProcessLauncher.Backend = {
            PrivilegedProcessLauncher.activeBackend(null)
        },
        private val shizukuUidProvider: () -> Int? = {
            ShizukuBridge.snapshot().takeIf { it.isReady }?.serverUid?.takeIf { it >= 0 }
        },
        private val clipboardIdleTimeoutMs: Long = CLIPBOARD_IDLE_TIMEOUT_MS,
        private val rootLauncher:
            (apk: String, args: List<String>, uid: Int) -> ManagedDaemonProcess? =
            { path, args, uid ->
                val script =
                    appProcess(
                        apk = path,
                        mainClass = DAEMON_CLASS,
                        args = args,
                        uid = uid,
                        discardStderr = true,
                    )
                val proc = RootExec.start(script, mergeStderr = false)
                RootManagedProcess(proc)
            },
        private val shizukuLauncher:
            (apk: String, args: List<String>, uid: Int?) -> ManagedDaemonProcess? =
            { path, args, uid ->
                val proc =
                    PrivilegedProcessLauncher.startShizukuAppProcess(
                        apkPath = path,
                        mainClass = DAEMON_CLASS,
                        args = args,
                        discardStderr = true,
                        uid = uid,
                    )
                ShizukuManagedProcess(proc)
            },
    ) : DaemonLauncher {
        override fun sharesPrimaryForClipboard(): Boolean =
            backendProvider() == PrivilegedProcessLauncher.Backend.SHIZUKU &&
                shizukuUidProvider() != 0

        override fun launch(role: DaemonRole): ManagedDaemonProcess? {
            val path = runCatching(apkPath).getOrNull()?.takeIf { it.isNotBlank() } ?: return null
            val serverIdleMs = clipboardIdleTimeoutMs + SERVER_IDLE_GRACE_MS
            return when (backendProvider()) {
                PrivilegedProcessLauncher.Backend.ROOT -> {
                    val targetUid =
                        if (role == DaemonRole.CLIPBOARD) PrivilegedActions.SHELL_UID
                        else PrivilegedActions.SYSTEM_UID
                    val args =
                        if (role == DaemonRole.CLIPBOARD) {
                            listOf(
                                "${PrivilegedDaemon.ARG_UID_PREFIX}$targetUid",
                                "${PrivilegedDaemon.ARG_IDLE_TIMEOUT_PREFIX}$serverIdleMs",
                            )
                        } else {
                            listOf("${PrivilegedDaemon.ARG_UID_PREFIX}$targetUid")
                        }
                    rootLauncher(path, args, targetUid)
                }
                PrivilegedProcessLauncher.Backend.SHIZUKU -> {
                    val isShizukuRoot = shizukuUidProvider() == 0
                    val launchUid =
                        when {
                            !isShizukuRoot -> null
                            role == DaemonRole.CLIPBOARD -> PrivilegedActions.SHELL_UID
                            else -> PrivilegedActions.SYSTEM_UID
                        }
                    val args =
                        when {
                            role == DaemonRole.CLIPBOARD ->
                                listOf(
                                    "${PrivilegedDaemon.ARG_UID_PREFIX}${PrivilegedActions.SHELL_UID}",
                                    "${PrivilegedDaemon.ARG_IDLE_TIMEOUT_PREFIX}$serverIdleMs",
                                )
                            isShizukuRoot ->
                                listOf(
                                    "${PrivilegedDaemon.ARG_UID_PREFIX}${PrivilegedActions.SYSTEM_UID}",
                                )
                            else ->
                                listOf(
                                    "${PrivilegedDaemon.ARG_UID_PREFIX}${PrivilegedActions.SHELL_UID}",
                                )
                        }
                    shizukuLauncher(path, args, launchUid)
                }
                PrivilegedProcessLauncher.Backend.NONE -> null
            }
        }
    }

    private class RootManagedProcess(private val proc: Process) : ManagedDaemonProcess {
        override val inputStream: InputStream
            get() = proc.inputStream

        override val outputStream: OutputStream
            get() = proc.outputStream

        override val isAlive: Boolean
            get() = proc.isAlive

        override fun exitsWithin(timeoutMs: Long): Boolean = proc.exitsWithin(timeoutMs)

        override fun forceKill() {
            RootExec.kill(proc)
        }
    }

    private class ShizukuManagedProcess(private val proc: Process) : ManagedDaemonProcess {
        override val inputStream: InputStream
            get() = proc.inputStream

        override val outputStream: OutputStream
            get() = proc.outputStream

        override val isAlive: Boolean
            get() = proc.isAlive

        override fun exitsWithin(timeoutMs: Long): Boolean = proc.exitsWithin(timeoutMs)

        override fun forceKill() {
            proc.destroy()
        }

        override fun release() {
            try {
                proc.destroy()
            } catch (_: Throwable) {}
        }
    }
}
