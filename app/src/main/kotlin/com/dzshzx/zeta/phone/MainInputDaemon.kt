package com.dzshzx.zeta.phone

import android.content.Context
import android.os.SystemClock
import android.util.Log
import com.dzshzx.zeta.core.RootExec
import com.dzshzx.zeta.core.exitsWithin
import com.dzshzx.zeta.phone.tools.appProcess
import java.util.concurrent.CountDownLatch
import java.util.concurrent.LinkedBlockingQueue
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicBoolean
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
    val safeToFallback =
        detail.contains("bad ") ||
            detail.contains("no display") ||
            detail.contains("no InputManager") ||
            detail.contains("inject down failed") ||
            detail.contains("inject swipe down failed") ||
            detail == "released"
    return if (safeToFallback) InjectOutcome.UNAVAILABLE else InjectOutcome.UNCERTAIN
}

/** 跨屏幕常驻特权输入注入接口：真机走 [MainInputDaemon]（`VdHelper --input-only`），单测可注入假实现或 [NoopInputInjector]。 */
internal interface DisplayInputInjector {
    fun injectTap(displayId: Int, x: Int, y: Int, durationMs: Long = 25L): InjectOutcome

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

/**
 * 进程级懒加载的主屏/任意屏常驻输入守护进程：通过 `su` 拉起 `VdHelper --input-only`（不建虚拟屏、不占 ImageReader）， 直接调用
 * `InputManagerGlobal.injectInputEvent` 以原生 `SOURCE_TOUCHSCREEN` 注入触摸（~2ms，绕过 Compose 模态弹窗对
 * `AccessibilityService.dispatchGesture` 的静默免疫与 ANR 时冷启 `su input` 风暴）。
 *
 * - 跨任务热复用，`release_gui()` 不销毁，保持毫秒级响应；
 * - 无 Root 或启动后连续闪退时负缓存 60 秒直接返回 [InjectOutcome.UNAVAILABLE] 走无障碍回退；
 * - 命令写出前管道断开自动重启一次，命令已 `flush()` 后遇 EOF/超时/中断仅回收守护进程并返回 [InjectOutcome.UNCERTAIN] 防双点。
 */
internal class MainInputDaemon(private val apkPath: () -> String) : DisplayInputInjector {
    private val lock = Any()
    private var process: Process? = null
    private var readerClosed = AtomicBoolean(true)
    private var replies = LinkedBlockingQueue<String>()
    private var failedAtMs: Long = 0L
    private var crashesWithoutSuccess: Int = 0

    override fun injectTap(displayId: Int, x: Int, y: Int, durationMs: Long): InjectOutcome {
        val dur = durationMs.coerceIn(5L, 5_000L)
        return send("tap_d $displayId $x $y $dur", timeoutMs = maxOf(BASE_TIMEOUT_MS, dur + 1_500L))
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
        return send(
            "swipe_d $displayId $x1 $y1 $x2 $y2 $dur $press $hold",
            timeoutMs = maxOf(BASE_TIMEOUT_MS, dur + press + hold + 1_500L),
        )
    }

    override fun injectKey(displayId: Int, keyCode: Int): InjectOutcome =
        send("key_d $displayId $keyCode", timeoutMs = BASE_TIMEOUT_MS)

    private fun send(line: String, timeoutMs: Long): InjectOutcome =
        synchronized(lock) {
            for (attempt in 0 until 2) {
                val proc = ensureStartedLocked() ?: return InjectOutcome.UNAVAILABLE
                replies.clear()
                val sent = runCatching {
                    proc.outputStream.write("$line\n".toByteArray(Charsets.UTF_8))
                    proc.outputStream.flush()
                }
                    .isSuccess
                if (!sent) {
                    teardownLocked()
                    continue
                }
                val reply =
                    try {
                        replies.poll(timeoutMs, TimeUnit.MILLISECONDS)
                    } catch (_: InterruptedException) {
                        Thread.currentThread().interrupt()
                        Log.w(TAG, "command '$line' interrupted; tearing down daemon")
                        teardownLocked()
                        return InjectOutcome.UNCERTAIN
                    }
                if (reply == VdHelper.INJECTED) {
                    crashesWithoutSuccess = 0
                    return InjectOutcome.INJECTED
                }
                if (reply == VdHelper.ERROR + "eof") {
                    // 命令已写入管道后守护进程退出：事件可能已派发，回收进程且绝不重发；连续闪退触发 60s 负缓存
                    Log.w(TAG, "command '$line' hit daemon eof after flush; tearing down")
                    teardownLocked()
                    crashesWithoutSuccess++
                    if (crashesWithoutSuccess >= CRASH_NEG_CACHE_THRESHOLD) {
                        failedAtMs = SystemClock.uptimeMillis()
                    }
                    return InjectOutcome.UNCERTAIN
                }
                if (reply != null && reply.startsWith(VdHelper.ERROR)) {
                    Log.w(TAG, "command '$line' failed: $reply")
                    return classifyDaemonError(reply)
                }
                // poll 超时说明事件可能已进入 InputDispatcher：回收守护进程但绝不自动重发，避免非幂等按钮被点两次
                Log.w(
                    TAG,
                    "command '$line' timed out after ${timeoutMs}ms; tearing down without retry",
                )
                teardownLocked()
                return InjectOutcome.UNCERTAIN
            }
            InjectOutcome.UNAVAILABLE
        }

    private fun ensureStartedLocked(): Process? {
        val existing = process
        if (existing != null && existing.isAlive && !readerClosed.get()) return existing
        if (existing != null) teardownLocked()
        val now = SystemClock.uptimeMillis()
        if (failedAtMs != 0L && now - failedAtMs < NEGATIVE_CACHE_MS) return null
        val path = runCatching(apkPath).getOrNull()?.takeIf { it.isNotBlank() } ?: return null
        val script = appProcess(path, HELPER, listOf(VdHelper.INPUT_ONLY_ARG))
        val started =
            runCatching { RootExec.start(script) }
                .onFailure { err ->
                    Log.w(TAG, "failed to start input daemon: ${err.message}")
                    failedAtMs = now
                }
                .getOrNull() ?: return null
        val ready = CountDownLatch(1)
        val ok = AtomicReference(false)
        val queue = LinkedBlockingQueue<String>()
        val closed = AtomicBoolean(false)
        replies = queue
        readerClosed = closed
        thread(name = "zeta-main-input", isDaemon = true) {
            try {
                started.inputStream.bufferedReader().forEachLine { raw ->
                    val trimmed = raw.trim()
                    when {
                        trimmed == VdHelper.READY + VdHelper.INPUT_READY_TAG -> {
                            ok.set(true)
                            ready.countDown()
                        }
                        trimmed == VdHelper.INJECTED || trimmed.startsWith(VdHelper.ERROR) -> {
                            queue.offer(trimmed)
                            if (!ok.get() && trimmed.startsWith(VdHelper.ERROR)) {
                                ready.countDown()
                            }
                        }
                    }
                }
            } catch (_: Throwable) {} finally {
                closed.set(true)
                ready.countDown()
                queue.offer(VdHelper.ERROR + "eof")
            }
        }
        val signaled =
            try {
                ready.await(READY_TIMEOUT_SEC, TimeUnit.SECONDS)
            } catch (_: InterruptedException) {
                Thread.currentThread().interrupt()
                false
            }
        if (!signaled || !ok.get() || !started.isAlive || closed.get()) {
            Log.w(
                TAG,
                "input daemon not ready (signaled=$signaled ok=${ok.get()} alive=${started.isAlive} closed=${closed.get()})",
            )
            RootExec.kill(started)
            failedAtMs = SystemClock.uptimeMillis()
            return null
        }
        failedAtMs = 0L
        process = started
        Log.i(TAG, "main input daemon ready")
        return started
    }

    private fun teardownLocked() {
        val proc = process ?: return
        process = null
        readerClosed.set(true)
        runCatching {
            proc.outputStream.write("release\n".toByteArray(Charsets.UTF_8))
            proc.outputStream.close()
        }
        if (!runCatching { proc.exitsWithin(1_000) }.getOrDefault(false)) {
            RootExec.kill(proc)
        }
    }

    companion object {
        private const val TAG = "ZetaMainInput"
        private const val HELPER = "com.dzshzx.zeta.phone.VdHelper"
        private const val READY_TIMEOUT_SEC = 10L
        private const val BASE_TIMEOUT_MS = 2_000L
        private const val NEGATIVE_CACHE_MS = 60_000L
        private const val CRASH_NEG_CACHE_THRESHOLD = 2

        @Volatile private var singleton: MainInputDaemon? = null

        fun forContext(context: Context): DisplayInputInjector {
            singleton?.let {
                return it
            }
            val appCtx = context.applicationContext ?: context
            return synchronized(this) {
                singleton
                    ?: MainInputDaemon { appCtx.applicationInfo.sourceDir }
                        .also {
                            singleton = it
                        }
            }
        }
    }
}
