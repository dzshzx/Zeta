package com.dzshzx.zeta.core.hub

import com.dzshzx.zeta.core.MainHandler
import java.util.concurrent.Executor
import java.util.concurrent.ExecutorService
import java.util.concurrent.Executors
import java.util.concurrent.Future
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicBoolean
import java.util.concurrent.atomic.AtomicInteger
import java.util.concurrent.locks.ReentrantLock
import kotlin.concurrent.withLock

/**
 * 统一中枢桥接运行时：集中管理唯一的 [HubClientBinding]、生命周期标记（[closed]/[initialSynced]）、 单一有序控制写队列（
 * [controlExecutor]）以及共享工作池（[workerPool] + [SerialLane]）。
 *
 * 所有设置写、会话/设备写与对话焦点控制均走 [controlExecutor] 单线 FIFO； 后台/分桶写操作在需要看到之前排队的控制写时，通过 [awaitControlSettled]
 * 轻量等待当前控制队尾（队列为空时零锁直返）。
 */
internal class HubBridgeRuntime(
    private val clientProvider: () -> HubTransport,
    private val onStartedCallback: (Long) -> Unit,
    private val onDeltaCallback: (HubDelta) -> Unit,
    private val onEventCallback: (HubEvent) -> Unit,
    private val onCloseExtra: () -> Unit,
) {
    val main = MainHandler()
    val closed = AtomicBoolean(false)
    val initialSynced = AtomicBoolean(false)

    private val inFlightLock = ReentrantLock()
    private val inFlightIdle = inFlightLock.newCondition()
    private var inFlightCount = 0

    private val controlPending = AtomicInteger(0)
    @Volatile private var controlThread: Thread? = null

    /** 单线有序控制通道：统一承载设置修改、会话与设备写操作、对话焦点控制（open/new/close）及环境同步。 */
    private val controlExecutor: ExecutorService = Executors.newSingleThreadExecutor { r ->
        Thread(r, "zeta-hub-control").apply {
            isDaemon = true
            controlThread = this
        }
    }

    private val workerSeq = AtomicInteger(0)

    /** 共享按需工作池：承载按对话分桶写通道、紧急交互直通通道以及草稿/账号/详情轻量串行桶。 */
    val workerPool: ExecutorService = Executors.newCachedThreadPool { r ->
        Thread(r, "zeta-hub-worker-${workerSeq.incrementAndGet()}").apply { isDaemon = true }
    }

    private val childObserver =
        object : HubTransport.LifecycleObserver {
            override fun onStarted(pid: Long) {
                if (closed.get()) return
                onStartedCallback(pid)
            }
        }

    val binding =
        HubClientBinding(
            closed = closed,
            provider = clientProvider,
            observer = childObserver,
            deltaListener = { delta -> if (!closed.get()) onDeltaCallback(delta) },
            eventListener = { event -> if (!closed.get()) onEventCallback(event) },
        )

    fun bindClient(client: HubTransport) = binding.bind(client)

    fun ensureReadyClient(label: String = "hub"): HubTransport? =
        binding.obtainSynced(initialSynced, label)

    fun obtainClient(): HubTransport? = binding.obtain()

    /** 同 [obtainClient]，但取不到时把原异常抛给调用方，好让界面显示真实原因（如连不上主机）。 */
    fun obtainClientOrThrow(): HubTransport {
        if (closed.get()) throw HubException("zeta-hub bridge is closed")
        val client = clientProvider()
        binding.bind(client)
        return client
    }

    fun newLane(): SerialLane = SerialLane(workerPool)

    /** 向单一有序控制队列提交任务；队列关闭或拒收时调用 [onRejected]。 */
    fun executeOnControl(onRejected: (() -> Unit)? = null, task: () -> Unit): Boolean {
        if (closed.get()) {
            onRejected?.invoke()
            return false
        }
        controlPending.incrementAndGet()
        val queued =
            executeTracked(controlExecutor) {
                try {
                    task()
                } finally {
                    controlPending.decrementAndGet()
                }
            }
        if (!queued) {
            controlPending.decrementAndGet()
            onRejected?.invoke()
        }
        return queued
    }

    /** 在控制队列上同步执行并等待结果（用于备份导入等需与异步控制写保序的同步写）。 */
    fun <T> runSyncOnControl(fallback: T, block: (HubTransport) -> T): T =
        submitSyncOnControl(fallback) {
            val client = ensureReadyClient("control") ?: return@submitSyncOnControl fallback
            block(client)
        }

    /**
     * 在控制队列上同步执行（不强拉全量快照，供配置同步写使用）。[onFinish] 在任务真正执行完或排不进队时调用一次， 调用方等待超时返回 [fallback]
     * 后任务仍可能稍后执行，靠它得知写入何时落地。
     */
    fun <T> runObtainSyncOnControl(
        fallback: T,
        onFinish: (() -> Unit)? = null,
        block: (HubTransport) -> T,
    ): T =
        submitSyncOnControl(fallback, onFinish) {
            val client = obtainClient() ?: return@submitSyncOnControl fallback
            block(client)
        }

    private fun <T> submitSyncOnControl(
        fallback: T,
        onFinish: (() -> Unit)? = null,
        block: () -> T,
    ): T {
        if (closed.get()) {
            onFinish?.invoke()
            return fallback
        }
        // 已在控制线程上（控制任务里又发起同步调用）时直接执行，排队等自己会死锁
        if (Thread.currentThread() === controlThread) {
            return try {
                block()
            } finally {
                onFinish?.invoke()
            }
        }
        controlPending.incrementAndGet()
        val future = runCatching {
            controlExecutor.submit<T> {
                try {
                    if (closed.get()) return@submit fallback
                    block()
                } finally {
                    controlPending.decrementAndGet()
                    onFinish?.invoke()
                }
            }
        }
            .getOrElse {
                controlPending.decrementAndGet()
                onFinish?.invoke()
                return fallback
            }
        return runCatching { future.get(SYNC_CONTROL_TIMEOUT_MS, TimeUnit.MILLISECONDS) }
            .getOrElse {
                if (it is InterruptedException) Thread.currentThread().interrupt()
                fallback
            }
    }

    /**
     * 等待在调用时刻之前已进入控制队列的设置/设备/焦点控制写操作完成；控制队列为空或在控制线程自身调用时零锁直返。 供工作池上的 `fork` / `bg.open_and_send` /
     * `ensureCurrentOpened` 消费，单向无环。
     */
    fun isControlThread(): Boolean = Thread.currentThread() === controlThread

    fun awaitControlSettled(timeoutMs: Long = 10_000L) {
        if (closed.get() || controlPending.get() <= 0 || isControlThread()) {
            return
        }
        runCatching { controlExecutor.submit {}.get(timeoutMs, TimeUnit.MILLISECONDS) }
            .onFailure {
                if (it is InterruptedException) Thread.currentThread().interrupt()
            }
    }

    /** 在指定执行器（控制队列、分桶 [SerialLane] 或紧急 [workerPool]）上执行并纳入 [flush] 追踪。 */
    fun executeTracked(dispatcher: Executor, task: () -> Unit): Boolean {
        inFlightLock.withLock {
            if (closed.get()) return false
            inFlightCount++
        }
        val queued = runCatching {
            dispatcher.execute {
                try {
                    task()
                } finally {
                    finishTrackedTask()
                }
            }
        }
        if (queued.isFailure) {
            finishTrackedTask()
            return false
        }
        return true
    }

    /**
     * 尽力等待控制队列与全部在途工作池任务执行完毕，到时限就返回（关机收尾用，等不完也要往下走）。返回 null
     * 表示已排空或桥已关闭，否则返回还在等的内容；线程被中断时立即返回原因并保留中断标志。
     */
    fun awaitIdle(timeoutMs: Long = 10_000L): String? {
        if (closed.get()) return null
        val deadline = System.currentTimeMillis() + timeoutMs
        awaitInFlight(deadline)?.let {
            return it
        }
        val remain = (deadline - System.currentTimeMillis()).coerceAtLeast(1L)
        val failure = runCatching {
            controlExecutor.submit {}.get(remain, TimeUnit.MILLISECONDS)
        }
            .exceptionOrNull()
        return when {
            failure == null || closed.get() -> null
            failure is InterruptedException -> {
                Thread.currentThread().interrupt()
                "等待控制队列时线程被中断"
            }
            else -> "控制队列此前排队的任务未跑完（${failure.javaClass.simpleName}）"
        }
    }

    /** 等在途任务跑完到 deadline 为止：跑完或桥已关闭返回 null，否则返回还剩什么；被中断就不再等，恢复中断标志交给调用方，免得白等到时限。 */
    private fun awaitInFlight(deadline: Long): String? {
        var interrupted = false
        val busy = inFlightLock.withLock {
            while (inFlightCount > 0 && !closed.get()) {
                val remain = deadline - System.currentTimeMillis()
                if (remain <= 0L) break
                try {
                    inFlightIdle.await(remain, TimeUnit.MILLISECONDS)
                } catch (_: InterruptedException) {
                    interrupted = true
                    break
                }
            }
            if (closed.get()) 0 else inFlightCount
        }
        if (interrupted) Thread.currentThread().interrupt()
        return when {
            // 桥已关闭就算排空，与下面等控制队列时的判断一致
            closed.get() -> null
            interrupted -> "等待在途任务时线程被中断"
            busy > 0 -> "还有 $busy 个在途任务（控制队列、分桶或紧急工作池）未跑完"
            else -> null
        }
    }

    /** 等待控制队列与全部在途工作池任务执行完毕（供测试确定性等待）；超时直接失败并说明在等什么，免得后面的断言读到半成品状态。 */
    fun flush(timeoutMs: Long = 10_000L) {
        awaitIdle(timeoutMs)?.let { error("中枢桥 flush 等待 ${timeoutMs}ms 超时：$it") }
    }

    fun close() {
        if (!closed.compareAndSet(false, true)) return
        binding.unbind()
        onCloseExtra()
        inFlightLock.withLock { inFlightIdle.signalAll() }
        // 还没轮到的同步任务要取消，否则在 future.get 上等的调用方要等到超时
        controlExecutor.shutdownNow().forEach { (it as? Future<*>)?.cancel(false) }
        workerPool.shutdownNow()
    }

    private fun finishTrackedTask() {
        inFlightLock.withLock {
            inFlightCount--
            if (inFlightCount <= 0) {
                inFlightCount = 0
                inFlightIdle.signalAll()
            }
        }
    }

    private companion object {
        // 同步控制调用里的 RPC 自带 45 秒超时，再给排队留一些余量
        const val SYNC_CONTROL_TIMEOUT_MS = 60_000L
    }

    /** 基于共享线程池的轻量串行执行桶：保证桶内任务 FIFO，互不阻塞其他桶且不占独立常驻线程。 */
    class SerialLane(private val pool: ExecutorService) : Executor {
        private val queue = ArrayDeque<Runnable>()
        private var running = false

        override fun execute(command: Runnable) {
            val start =
                synchronized(queue) {
                    queue.addLast(command)
                    if (running) {
                        false
                    } else {
                        running = true
                        true
                    }
                }
            if (start) scheduleNext()
        }

        private fun scheduleNext() {
            val next =
                synchronized(queue) {
                    if (queue.isEmpty()) {
                        running = false
                        null
                    } else {
                        queue.removeFirst()
                    }
                } ?: return
            try {
                pool.execute {
                    try {
                        next.run()
                    } finally {
                        scheduleNext()
                    }
                }
            } catch (err: RuntimeException) {
                synchronized(queue) {
                    running = false
                    queue.clear()
                }
                throw err
            }
        }
    }
}
