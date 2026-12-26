package com.dzshzx.zeta.phone

import android.content.Context
import android.hardware.display.DisplayManager
import android.os.Handler
import android.os.Looper
import android.util.DisplayMetrics
import android.view.Display
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import com.dzshzx.zeta.core.TestTimer
import com.dzshzx.zeta.core.ms
import java.util.ArrayDeque
import java.util.concurrent.atomic.AtomicBoolean
import java.util.concurrent.atomic.AtomicReference
import java.util.concurrent.locks.ReentrantLock
import kotlin.concurrent.thread
import kotlin.concurrent.withLock

/**
 * 休眠虚拟屏回收池（纯 JVM 可测）：
 * - 与活跃屏共同计入 [maxScreens] 总上限；超限时优先淘汰最旧的休眠屏；
 * - 健康、可回收的虚拟屏入池后异步休眠并启动 [ttlMs]（默认 4 分钟）超时销毁定时器；
 * - 新任务领用前必须先执行 [AgentDisplay.clearTasks] 清场，再 [AgentDisplay.wake] 唤醒； 任一步失败或屏已失效立即销毁，确保跨任务零界面残留。
 */
internal class VirtualDisplayPool(
    private val maxScreens: Int = DEFAULT_MAX_SCREENS,
    private val ttlMs: Long = DEFAULT_TTL_MS,
    private val clockMs: () -> Long = System::currentTimeMillis,
    private val schedule: (Long, Runnable) -> Unit,
    private val cancel: (Runnable) -> Unit,
    private val runOffMain: (() -> Unit) -> Unit = { block ->
        thread(name = "zeta-vd-pool", isDaemon = true) { block() }
    },
) {
    private class Entry(
        val screen: AgentDisplay,
        val pooledAtMs: Long,
        val claimed: AtomicBoolean = AtomicBoolean(false),
    ) {
        lateinit var expireTask: Runnable
    }

    private val lock = Any()
    private val entries = ArrayDeque<Entry>()

    val size: Int
        get() = synchronized(lock) { entries.size }

    fun offer(screen: AgentDisplay, activeCount: Int): Boolean {
        if (!screen.alive || !screen.supportsRecycle || activeCount >= maxScreens) {
            runCatching { screen.close() }
            return false
        }
        runOffMain {
            if (!screen.alive) {
                runCatching { screen.close() }
                return@runOffMain
            }
            // 先完成休眠再入池，避免 claim() 并发领走未睡屏后被后台线程强行休眠
            runCatching { screen.sleep() }
            if (!screen.alive || !screen.asleep.value) {
                runCatching { screen.close() }
                return@runOffMain
            }
            val toClose = ArrayList<AgentDisplay>()
            synchronized(lock) {
                purgeExpiredLocked(toClose)
                while (activeCount + entries.size >= maxScreens && entries.isNotEmpty()) {
                    val oldest = entries.removeFirst()
                    oldest.claimed.set(true)
                    cancel(oldest.expireTask)
                    toClose += oldest.screen
                }
                if (
                    activeCount + entries.size >= maxScreens ||
                        !screen.alive ||
                        !screen.asleep.value
                ) {
                    toClose += screen
                } else {
                    val entry = Entry(screen, clockMs())
                    val task = Runnable { expire(entry) }
                    entry.expireTask = task
                    entries.addLast(entry)
                    schedule(ttlMs, task)
                }
            }
            toClose.forEach { runCatching { it.close() } }
        }
        return true
    }

    fun claim(): AgentDisplay? {
        while (true) {
            val toClose = ArrayList<AgentDisplay>()
            val candidate: Entry?
            synchronized(lock) {
                purgeExpiredLocked(toClose)
                candidate =
                    entries.pollLast()?.also {
                        it.claimed.set(true)
                        cancel(it.expireTask)
                    }
            }
            toClose.forEach { runCatching { it.close() } }
            val entry = candidate ?: return null
            val screen = entry.screen
            if (!screen.alive) {
                runCatching { screen.close() }
                continue
            }
            val cleared = runCatching { screen.clearTasks() }.getOrDefault(false)
            if (!cleared) {
                runCatching { screen.close() }
                continue
            }
            val woke = runCatching { screen.wake() }.getOrDefault(false)
            if (!woke || !screen.alive) {
                runCatching { screen.close() }
                continue
            }
            return screen
        }
    }

    fun evictOldestIfOverCapacity(
        activeOtherCount: Int,
        maxScreens: Int = this.maxScreens,
    ): Int {
        val toClose = ArrayList<AgentDisplay>()
        var evicted = 0
        synchronized(lock) {
            purgeExpiredLocked(toClose)
            val excess = activeOtherCount + entries.size - maxScreens + 1
            repeat(excess.coerceAtLeast(0)) {
                val oldest = entries.pollFirst() ?: return@repeat
                oldest.claimed.set(true)
                cancel(oldest.expireTask)
                toClose += oldest.screen
                evicted++
            }
        }
        toClose.forEach { runCatching { it.close() } }
        return evicted
    }

    fun clear() {
        val toClose = ArrayList<AgentDisplay>()
        synchronized(lock) {
            while (entries.isNotEmpty()) {
                val entry = entries.removeFirst()
                entry.claimed.set(true)
                cancel(entry.expireTask)
                toClose += entry.screen
            }
        }
        toClose.forEach { runCatching { it.close() } }
    }

    private fun expire(entry: Entry) {
        val shouldClose =
            synchronized(lock) {
                if (entry.claimed.get() || !entries.remove(entry)) {
                    false
                } else {
                    entry.claimed.set(true)
                    true
                }
            }
        if (shouldClose) runCatching { entry.screen.close() }
    }

    private fun purgeExpiredLocked(toClose: MutableList<AgentDisplay>) {
        val now = clockMs()
        val it = entries.iterator()
        while (it.hasNext()) {
            val entry = it.next()
            if (!entry.screen.alive || now - entry.pooledAtMs >= ttlMs) {
                it.remove()
                entry.claimed.set(true)
                cancel(entry.expireTask)
                toClose += entry.screen
            }
        }
    }

    companion object {
        const val DEFAULT_MAX_SCREENS = 3
        const val DEFAULT_TTL_MS = 4 * 60_000L
    }
}

internal interface MainThread {
    /** 对应的线程 [Handler]；单元测试假实现可为 null。 */
    val handler: Handler?
        get() = null

    fun post(action: Runnable)

    fun post(action: () -> Unit) = post(Runnable(action))

    fun postDelayed(action: Runnable, delayMs: Long)

    fun removeCallbacks(action: Runnable)

    /** 已在主线程上时当场执行，否则投递过去。 */
    fun runOrPost(block: () -> Unit) = post(block)

    companion object {
        fun android(): MainThread = AndroidMainThread
    }
}

private object AndroidMainThread : MainThread {
    override val handler: Handler by lazy { Handler(Looper.getMainLooper()) }

    override fun post(action: Runnable) {
        handler.post(action)
    }

    override fun postDelayed(action: Runnable, delayMs: Long) {
        handler.postDelayed(action, delayMs)
    }

    override fun removeCallbacks(action: Runnable) {
        handler.removeCallbacks(action)
    }

    override fun runOrPost(block: () -> Unit) {
        if (Looper.myLooper() == Looper.getMainLooper()) block() else handler.post(block)
    }
}

/** 生产环境的后台屏幕工厂：按物理主屏尺寸创建 [VirtualScreen]。 */
internal fun defaultAgentDisplay(context: Context): AgentDisplay {
    val metrics = DisplayMetrics()
    val physical =
        context.getSystemService(DisplayManager::class.java)?.getDisplay(Display.DEFAULT_DISPLAY)
            ?: throw IllegalStateException("读不到主屏的尺寸")
    @Suppress("DEPRECATION") physical.getRealMetrics(metrics)
    return VirtualScreen.create(
        context,
        metrics.widthPixels,
        metrics.heightPixels,
        metrics.densityDpi,
    )
}

/**
 * 一个对话的后台屏幕（agent display：代理操作手机用的那块虚拟显示屏，[AgentDisplay]）的一生，[PhoneTools] 持有：要用时建（[ensure]），一轮结束后闲置
 * [IDLE_SLEEP_MS] 睡下，
 * 对话的进程结束时也睡下（[detach]），要用时唤醒（[wakeIfAsleep]）；用户在界面上关掉、全应用屏幕太多被腾掉（[releaseAsync]）、
 * 对话没了、太久没人用（[destroy]，由登记处定）或辅助进程意外退出时释放。屏醒着时上面的应用不抢音频焦点（[audio]），睡下就还给它们。
 *
 * 同步照 PhoneTools 的说明：建、睡、醒与常规释放持着 PhoneTools 的屏幕锁 [lock]（标着“持锁调用”的由调用方拿锁， 自己起线程的这里拿；`release_gui`
 * 抢占超时路径可在不持 [lock] 时直接调用 [release] 与 [markPreemptedRelease]，由 [trackingLock] 保证原子性）；界面看的
 * [agentDisplay]、[agentDisplayApp] 只在主线程上改，工具线程看 [current]。
 */
internal class AgentDisplaySlot(
    private val context: Context,
    private val lock: ReentrantLock,
    private val gate: ControlGate,
    /** 要新建后台屏幕之前调用（工具线程上，持着锁）：全应用的后台屏幕有上限，满了由登记处先腾出一块。 */
    private val beforeCreate: () -> Unit,
    /** 后台屏幕没了（在主线程上调用）：登记处据此丢掉没有屏、也没有对话在用的那些。 */
    private val onScreenGone: () -> Unit,
    /** 后台屏幕要醒来：把还在它上面的应用的音频焦点重新禁掉。调用时不一定持着 [lock]，全屏查看唤醒它时就没有。 */
    private val muteApps: (AgentDisplay) -> Unit,
    /** 用它的对话是否正在进行（闲置休眠、腾地方时要避开），任何线程上都可能调用。 */
    val busy: () -> Boolean,
    /** 后台屏幕有了、没了或换了应用（在主线程上调用）。 */
    private val onChanged: () -> Unit,
    /** 后台屏幕失联或关闭时的即时回调（可在任意线程触发，无锁幂等：供 [PhoneTools] 立刻毒化画布并作废旧观察）。 */
    private val onDisconnected: (AgentDisplay, DisconnectReason) -> Unit = { _, _ -> },
    private val main: MainThread = MainThread.android(),
    private val clock: () -> Long = System::currentTimeMillis,
    private val sleep: (Long) -> Unit = Thread::sleep,
    private val createDisplay: () -> AgentDisplay = { defaultAgentDisplay(context) },
    private val audioProvider: () -> AudioFocusGuard = { AudioFocusGuard.of(context) },
    private val idleSleepMsProvider: () -> Long = { TestTimer.AgentDisplayIdle.ms(IDLE_SLEEP_MS) },
    private val resolveAppLabel: (String) -> String = { pkg -> InstalledApps.label(context, pkg) },
    private val mainForegroundProvider: () -> String? = {
        ZetaAccessibilityService.instance?.topApp(Display.DEFAULT_DISPLAY)
    },
) {
    private var uiDisplay by mutableStateOf<AgentDisplay?>(null)

    /** 这个对话的后台屏幕（界面渲染用，只在主线程上改；internal set 供界面测试摆状态用）。 */
    var agentDisplay: VirtualScreen?
        get() = uiDisplay as? VirtualScreen
        internal set(value) {
            uiDisplay = value
            agentDisplayAsleep = value?.asleep?.value == true
        }

    internal val displayOnUi: AgentDisplay?
        get() = uiDisplay

    /** 供纯逻辑测试注入轻量 [AgentDisplay] 替身，免去创建真实 [VirtualScreen] 的线程与 ImageReader。 */
    internal fun setDisplayForTest(display: AgentDisplay?) {
        uiDisplay = display
        agentDisplayAsleep = display?.asleep?.value == true
    }

    /** 后台屏幕是否处于休眠态（Compose 响应式状态，只在主线程上改，供 TurnAlerts `derivedStateOf` 实时响应）。 */
    var agentDisplayAsleep by mutableStateOf(false)
        internal set

    /** 后台屏幕上最近打开的应用名（界面用，同上）。 */
    var agentDisplayApp by mutableStateOf<String?>(null)
        internal set

    private val currentRef = AtomicReference<AgentDisplay?>(null)
    private val trackingLock = Any()
    private var releaseEpoch = 0L
    private val displayListenerLock = Any()
    private var displayListener: DisplayManager.DisplayListener? = null

    /** 由 [PhoneHost] 挂载：新建虚拟屏前优先从休眠回收池领用（已清场并唤醒）。 */
    @Volatile internal var claimPooled: (() -> AgentDisplay?)? = null

    /** 由 `release_gui` 无锁抢占路径调用：推进释放纪元，拦截正在 `createDisplay()` 中的过期 `ensure()` 注册出孤儿后台屏。 */
    internal fun markPreemptedRelease() {
        synchronized(trackingLock) { releaseEpoch++ }
    }

    /** 工具线程看到的后台屏幕（醒着或睡着；释放后是 null）。 */
    var current: AgentDisplay?
        get() = currentRef.get()
        private set(value) {
            currentRef.set(value)
        }

    /** 最近一次被 CLI 调用的时间，工具调用从开始到结束都算，还没调用过就是刚建好的时候：闲置休眠、没人用了到点收掉看它，腾地方时先收最久没用的。 */
    @Volatile var lastUse = clock()

    /** [destroy] 过了：不再建后台屏幕，免得还没结束的工具调用给已经没人要的会话建出一块没人管的屏。 */
    @Volatile private var destroyed = false

    /** 这次调用前刚把休眠的后台屏幕唤醒：观察结果里提一句（持锁读写，[takeWokeNote] 取走时清掉）。 */
    var justWoke = false

    /** 后台屏幕醒着时，上面的应用不抢音频焦点（生产全进程一份，单元测试可注入）。 */
    val audio by lazy(audioProvider)

    /** 有后台屏幕（醒着或睡着）。 */
    val alive: AgentDisplay?
        get() = current?.takeIf { it.alive }

    /** 后台屏幕在休眠就唤醒它（持锁调用）。返回问题，没有问题返回 null；[gone] 是屏已经没了时的说明。 */
    fun wakeIfAsleep(screen: AgentDisplay, gone: () -> String?): String? {
        if (!screen.asleep.value) return null
        if (!screen.wake())
            return if (screen.alive) "后台屏幕在休眠，没能唤醒。可以再试一次，或者用 open_app 重新打开应用" else gone()
        // wake() 已等首帧到达，仅短等画面稳态或退回短延迟，不再硬睡 200ms
        if (
            !screen.awaitFrameStable(
                screen.frameCount,
                quietMs = 40L,
                initialWaitMs = 50L,
                maxWaitMs = 120L,
            )
        ) {
            sleep(40L)
        }
        justWoke = true
        return null
    }

    /** 观察结果开头要说的话：这次调用前刚唤醒过后台屏幕就提一句，说过就清掉（持锁调用）。 */
    fun takeWokeNote(): List<String> {
        if (!justWoke) return emptyList()
        justWoke = false
        return listOf(WOKE_NOTE)
    }

    /** 这个对话的后台屏幕，没有就建一块（和主屏一样大）；在休眠就唤醒（持锁调用）。失败时抛出异常，[gone] 同 [wakeIfAsleep]。 */
    fun ensure(gone: () -> String?): AgentDisplay {
        alive?.let { existing ->
            wakeIfAsleep(existing, gone)?.let { throw IllegalStateException(it) }
            return existing
        }
        check(!destroyed) { "这个会话已经结束" }
        val startReleaseEpoch = synchronized(trackingLock) { releaseEpoch }
        audio.restoreLeftovers()
        val created =
            claimPooled?.invoke()
                ?: run {
                    beforeCreate()
                    createDisplay()
                }
        if (destroyed) {
            created.close()
            throw IllegalStateException("这个会话已经结束")
        }
        created.onGone = { onGone(created, DisconnectReason.HELPER_EXITED) }
        created.onAsleep = {
            audio.unregisterVirtualDisplay(created.displayId)
            audio.screenGone(created.displayId)
            main.post {
                if (uiDisplay === created) {
                    agentDisplayAsleep = true
                    onChanged()
                }
            }
        }
        created.onAwake = {
            main.post {
                if (uiDisplay === created) {
                    agentDisplayAsleep = false
                    onChanged()
                }
            }
        }
        created.beforeWake = {
            registerVirtualTracking(created)
            muteApps(created)
        }
        val registered =
            synchronized(trackingLock) {
                if (destroyed || releaseEpoch != startReleaseEpoch) return@synchronized false
                current = created
                registerDisplayListenerLocked(created)
                registerVirtualTrackingLocked(created)
                true
            }
        if (!registered) {
            created.close()
            throw IllegalStateException(
                if (destroyed) "这个会话已经结束" else "后台屏幕已被释放请求抢占取消",
            )
        }
        main.post {
            if (currentRef.get() === created) {
                uiDisplay = created
                agentDisplayApp = null
                agentDisplayAsleep = created.asleep.value
                onChanged()
            }
        }
        return created
    }

    private fun registerDisplayListenerLocked(screen: AgentDisplay) {
        unregisterDisplayListenerLocked()
        val manager =
            runCatching { context.getSystemService(DisplayManager::class.java) }.getOrNull()
                ?: return
        val listener =
            object : DisplayManager.DisplayListener {
                override fun onDisplayAdded(displayId: Int) = Unit

                override fun onDisplayChanged(displayId: Int) = Unit

                override fun onDisplayRemoved(displayId: Int) {
                    if (displayId == screen.displayId) {
                        onGone(screen, DisconnectReason.DISPLAY_REMOVED)
                    }
                }
            }
        val listenerHandler =
            main.handler ?: runCatching { Handler(Looper.getMainLooper()) }.getOrNull()
        runCatching {
            manager.registerDisplayListener(listener, listenerHandler)
            displayListener = listener
        }
    }

    private fun unregisterDisplayListenerLocked() {
        val listener = displayListener ?: return
        displayListener = null
        runCatching {
            context
                .getSystemService(DisplayManager::class.java)
                ?.unregisterDisplayListener(listener)
        }
    }

    private fun registerVirtualTracking(screen: AgentDisplay) {
        synchronized(trackingLock) {
            if (currentRef.get() !== screen) return
            registerVirtualTrackingLocked(screen)
        }
    }

    private fun registerVirtualTrackingLocked(screen: AgentDisplay) {
        audio.registerVirtualDisplay(screen.displayId, mainForegroundProvider) { pkg ->
            if (current !== screen || !screen.alive || screen.asleep.value)
                return@registerVirtualDisplay
            val label = resolveAppLabel(pkg)
            if (label.isNotBlank()) opened(screen, label)
        }
    }

    /** 在 [screen] 上打开了应用 [label]（界面上显示）。 */
    fun opened(screen: AgentDisplay, label: String) = main.post {
        if (uiDisplay === screen) agentDisplayApp = label
        onChanged()
    }

    /** 屏上的应用变了（比如移走了一个）。 */
    fun changed() = main.post { onChanged() }

    private fun onGone(screen: AgentDisplay, reason: DisconnectReason) {
        val removed =
            synchronized(trackingLock) {
                if (!currentRef.compareAndSet(screen, null)) return@synchronized false
                unregisterDisplayListenerLocked()
                audio.unregisterVirtualDisplay(screen.displayId)
                true
            }
        if (!removed) return
        audio.screenGone(screen.displayId)
        onDisconnected(screen, reason)
        cleared(screen)
    }

    /** 将健康、可回收且未被用户接管/暂停的后台屏幕从当前槽位安全摘除（不调用 `close()`），供 [PhoneHost] 放入休眠回收池。 不满足条件时返回 null。 */
    internal fun takeScreenForPool(): AgentDisplay? {
        val screen =
            synchronized(trackingLock) {
                if (destroyed || gate.userControlling || gate.paused) return@synchronized null
                val cur = currentRef.get() ?: return@synchronized null
                if (!cur.alive || !cur.supportsRecycle) return@synchronized null
                releaseEpoch++
                currentRef.set(null)
                unregisterDisplayListenerLocked()
                audio.unregisterVirtualDisplay(cur.displayId)
                cur
            } ?: return null
        screen.onGone = null
        screen.onAsleep = null
        screen.onAwake = null
        screen.beforeWake = null
        audio.screenGone(screen.displayId)
        main.post {
            if (uiDisplay === screen) {
                uiDisplay = null
                agentDisplayApp = null
                agentDisplayAsleep = false
            }
            onChanged()
        }
        return screen
    }

    /**
     * 释放后台屏幕（屏上的应用随之关闭）。常规路径持 [lock] 调用，`release_gui` 抢占超时路径可无 [lock] 调用（内部由 [trackingLock]
     * 保证单次原子摘除）。当前屏幕若是它，PhoneTools 保持毒化态，好让模型下次调用时收到 `DISPLAY_UNAVAILABLE`。
     */
    fun release(reason: DisconnectReason = DisconnectReason.USER_CLOSED) {
        val screen =
            synchronized(trackingLock) {
                releaseEpoch++
                val cur = currentRef.getAndSet(null) ?: return
                unregisterDisplayListenerLocked()
                audio.unregisterVirtualDisplay(cur.displayId)
                cur
            }
        // 先毒化画布并立即通知主线程撤除 uiDisplay，避免阻塞等待 screen.close()（最长 2s）期间胶囊滞留
        onDisconnected(screen, reason)
        cleared(screen)
        screen.close()
        audio.screenGone(screen.displayId)
    }

    private fun cleared(screen: AgentDisplay) = main.post {
        if (uiDisplay === screen) {
            uiDisplay = null
            agentDisplayApp = null
            agentDisplayAsleep = false
            if (gate.userControlling) gate.set(pause = true, control = false)
        }
        onChanged()
        onScreenGone()
    }

    /** 另起线程拿锁释放：界面上的“关闭”，或全应用的后台屏幕满了、登记处挑中这块腾出来。 和 [release] 一样，当前屏幕保持毒化态，模型下次调用时会知道它没了。 */
    fun releaseAsync(reason: DisconnectReason = DisconnectReason.USER_CLOSED) {
        thread(name = "zeta-phone-release", isDaemon = true) {
            lock.withLock { release(reason) }
        }
    }

    /** 一轮结束：过一阵还没再用就让后台屏幕休眠，省电；应用和页面都留着，下次用时唤醒。 */
    fun onTurnEnded() {
        if (current == null) return
        main.removeCallbacks(idleCheck)
        main.postDelayed(idleCheck, idleSleepMs)
    }

    /** 物理息屏时若没有对话或工具在忙，立刻让后台屏幕休眠，不等闲置计时。 */
    fun sleepIfIdle() {
        val screen = current ?: return
        if (!screen.alive || screen.asleep.value || busy()) return
        main.removeCallbacks(idleCheck)
        thread(name = "zeta-phone-screenoff", isDaemon = true) {
            lock.withLock { if (!busy()) current?.sleep() }
        }
    }

    private val idleCheck: Runnable = Runnable {
        when {
            current == null -> Unit
            // 后台任务能比闲置时间还长，做完以后不一定有新一轮来重新排
            busy() -> main.postDelayed(idleCheck, idleSleepMs)
            // 一轮被停止后，手上的调用可能过一会儿才做完，从那时算起还没闲够
            !idle() -> main.postDelayed(idleCheck, idleSleepMs - idleFor())
            else ->
                thread(name = "zeta-phone-idle", isDaemon = true) {
                    lock.withLock { if (idle()) current?.sleep() else main.post(idleCheck) }
                }
        }
    }

    private fun idleFor() = clock() - lastUse

    private fun idle() = idleFor() >= idleSleepMs - 1000

    /** 对话的进程结束了：屏和上面的应用留着，只让它睡下（马上就睡，不再等闲置检查）。[also] 在同一把锁里接着做。 */
    fun detach(also: () -> Unit) {
        main.removeCallbacks(idleCheck)
        thread(name = "zeta-phone-detach", isDaemon = true) {
            lock.withLock {
                if (destroyed) return@thread
                current?.sleep()
                also()
            }
        }
    }

    /** 彻底释放：收掉后台屏幕，之后也不再建。[also] 在同一把锁里接着做。 */
    fun destroy(also: () -> Unit) {
        destroyed = true
        main.removeCallbacks(idleCheck)
        thread(name = "zeta-phone-stop", isDaemon = true) {
            lock.withLock {
                release(DisconnectReason.SESSION_DESTROYED)
                also()
            }
        }
    }

    private val idleSleepMs
        get() = idleSleepMsProvider()

    companion object {
        private const val IDLE_SLEEP_MS = 10 * 60_000L
        private const val WAKE_SETTLE_MS = 200L

        const val WOKE_NOTE = "后台屏幕刚从休眠中唤醒（应用和页面都还在）"
    }
}
