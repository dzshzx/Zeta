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
import java.util.concurrent.atomic.AtomicReference
import kotlin.concurrent.thread

/** 跨屏幕常驻特权输入注入接口：真机走 [MainInputDaemon]（`VdHelper --input-only`），单测可注入假实现或 [NoopInputInjector]。 */
internal interface DisplayInputInjector {
    fun injectTap(displayId: Int, x: Int, y: Int, durationMs: Long = 25L): Boolean

    fun injectSwipe(
        displayId: Int,
        x1: Int,
        y1: Int,
        x2: Int,
        y2: Int,
        durationMs: Long = 220L,
        pressMs: Long = 0L,
        holdMs: Long = 0L,
    ): Boolean

    fun injectKey(displayId: Int, keyCode: Int): Boolean
}

internal object NoopInputInjector : DisplayInputInjector {
    override fun injectTap(displayId: Int, x: Int, y: Int, durationMs: Long): Boolean = false

    override fun injectSwipe(
        displayId: Int,
        x1: Int,
        y1: Int,
        x2: Int,
        y2: Int,
        durationMs: Long,
        pressMs: Long,
        holdMs: Long,
    ): Boolean = false

    override fun injectKey(displayId: Int, keyCode: Int): Boolean = false
}

/**
 * 进程级懒加载的主屏/任意屏常驻输入守护进程：通过 `su` 拉起 `VdHelper --input-only`（不建虚拟屏、不占 ImageReader）， 直接调用
 * `InputManagerGlobal.injectInputEvent` 以原生 `SOURCE_TOUCHSCREEN` 注入触摸（~2ms，绕过 Compose 模态弹窗对
 * `AccessibilityService.dispatchGesture` 的静默免疫与 ANR 时冷启 `su input` 风暴）。
 *
 * - 跨任务热复用，`release_gui()` 不销毁，保持毫秒级响应；
 * - 无 Root 时负缓存 60 秒直接返回 false 走无障碍回退；
 * - 进程意外退出自动重启一次。
 */
internal class MainInputDaemon(private val apkPath: () -> String) : DisplayInputInjector {
    private val lock = Any()
    private var process: Process? = null
    private var replies = LinkedBlockingQueue<String>()
    private var failedAtMs: Long = 0L

    override fun injectTap(displayId: Int, x: Int, y: Int, durationMs: Long): Boolean {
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
    ): Boolean {
        val dur = durationMs.coerceIn(30L, 5_000L)
        val press = pressMs.coerceIn(0L, 5_000L)
        val hold = holdMs.coerceIn(0L, 5_000L)
        return send(
            "swipe_d $displayId $x1 $y1 $x2 $y2 $dur $press $hold",
            timeoutMs = maxOf(BASE_TIMEOUT_MS, dur + press + hold + 1_500L),
        )
    }

    override fun injectKey(displayId: Int, keyCode: Int): Boolean =
        send("key_d $displayId $keyCode", timeoutMs = BASE_TIMEOUT_MS)

    private fun send(line: String, timeoutMs: Long): Boolean =
        synchronized(lock) {
            for (attempt in 0 until 2) {
                val proc = ensureStartedLocked() ?: return false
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
                val reply = replies.poll(timeoutMs, TimeUnit.MILLISECONDS)
                if (reply == VdHelper.INJECTED) return true
                if (reply == VdHelper.ERROR + "eof") {
                    // 守护进程在返回前已退出：清理后允许重启重试一次
                    Log.w(
                        TAG,
                        "command '$line' hit daemon eof (attempt ${attempt + 1}), restarting",
                    )
                    teardownLocked()
                    continue
                }
                if (reply != null && reply.startsWith(VdHelper.ERROR)) {
                    Log.w(TAG, "command '$line' failed: $reply")
                    return false
                }
                // poll 超时说明事件可能已进入 InputDispatcher：回收守护进程但绝不自动重发，避免非幂等按钮被点两次
                Log.w(
                    TAG,
                    "command '$line' timed out after ${timeoutMs}ms; tearing down without retry",
                )
                teardownLocked()
                return false
            }
            false
        }

    private fun ensureStartedLocked(): Process? {
        val existing = process
        if (existing != null && existing.isAlive) return existing
        process = null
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
        replies = queue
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
            } catch (_: Throwable) {}
            ready.countDown()
            queue.offer(VdHelper.ERROR + "eof")
        }
        val signaled = ready.await(READY_TIMEOUT_SEC, TimeUnit.SECONDS)
        if (!signaled || !ok.get() || !started.isAlive) {
            Log.w(
                TAG,
                "input daemon not ready (signaled=$signaled ok=${ok.get()} alive=${started.isAlive})",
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
