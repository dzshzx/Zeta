package com.dzshzx.zeta.core

import android.os.Handler
import android.os.Looper
import java.util.concurrent.Callable
import java.util.concurrent.ExecutionException
import java.util.concurrent.FutureTask
import java.util.concurrent.TimeUnit
import java.util.concurrent.TimeoutException

/**
 * 界面线程（Compose 的状态只在它上面改）：Android 主线程。撤任务要用发它的同一个 Handler，所以留着一个；主线程 Looper 换了（Robolectric 测试之间）才换。
 */
object MainLoop {
    @Volatile private var cached: Handler? = null

    private val handler: Handler
        get() {
            val looper = Looper.getMainLooper()
            val current = cached
            if (current != null && current.looper === looper) return current
            return Handler(looper).also { cached = it }
        }

    fun isMainThread(): Boolean = Looper.myLooper() == Looper.getMainLooper()

    fun post(task: Runnable) {
        handler.post(task)
    }

    fun postDelayed(task: Runnable, delayMs: Long) {
        handler.postDelayed(task, delayMs)
    }

    /** 撤下还没执行的 [task]（按对象认，和 post 时传的是同一个才撤得掉）。 */
    fun removeCallbacks(task: Runnable) = handler.removeCallbacks(task)
}

/** 往界面线程上排任务，用法和 Android 的 Handler(Looper.getMainLooper()) 一样。 */
class MainHandler {
    fun post(task: Runnable) = MainLoop.post(task)

    fun postDelayed(task: Runnable, delayMs: Long) = MainLoop.postDelayed(task, delayMs)

    fun removeCallbacks(task: Runnable) = MainLoop.removeCallbacks(task)
}

/** [onMain] 等主线程超时：还没开始执行的已经撤下，不会过后再执行。 */
class MainThreadTimeout(timeoutMs: Long) : RuntimeException("Zeta 的界面线程 ${timeoutMs / 1000} 秒内没有响应")

/**
 * 在主线程上执行 [block] 并等它的结果，给工具线程这类后台线程用；本来就在主线程上时直接执行。 [timeoutMs] 内没做完就抛出
 * [MainThreadTimeout]，排着队还没开始的撤下不做（已经在执行的做完，结果不要了）。 [block] 自己抛出的异常原样抛出，不包一层 ExecutionException。
 */
fun <T> onMain(timeoutMs: Long = 15_000, block: () -> T): T {
    if (MainLoop.isMainThread()) return block()
    val task = FutureTask(Callable { block() })
    MainLoop.post(task)
    return try {
        task.get(timeoutMs, TimeUnit.MILLISECONDS)
    } catch (_: TimeoutException) {
        MainLoop.removeCallbacks(task)
        task.cancel(false)
        throw MainThreadTimeout(timeoutMs)
    } catch (failure: ExecutionException) {
        throw failure.cause ?: failure
    }
}
