package com.dzshzx.zeta.core

import android.app.KeyguardManager
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.content.IntentFilter
import android.os.PowerManager
import android.os.SystemClock
import android.view.Display
import com.dzshzx.zeta.BuildConfig
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow

/**
 * 全应用唯一的锁屏、亮息屏状态源与派发口：无障碍悬浮层（顶部胶囊、边缘光、结果卡片）读 [locked]，[HubHost] 的息屏宽限与 [AgentService] 的通知脱敏随
 * [attach] 登记 [Listener]。
 *
 * 按持有者（owner）引用计数管理广播接收器：无障碍服务断开时不会误停别的持有者的监听，无障碍未开启时其他持有者仍能收到广播。每条广播都先更新 [locked]
 * 再派发事件，监听方里读到的状态已是最新。收到 `ACTION_SCREEN_OFF` 时直接当作锁上，避免息屏瞬间 `isInteractive == true &&
 * isKeyguardLocked == false` 的竞态漏掉脱敏。
 *
 * 调试构建的 [hides] 只管 0 号屏（测试时悬浮层在虚拟屏上，和手机锁没锁无关）；正式版一律随锁屏收起。
 */
internal object ScreenLock {
    const val OWNER_DEFAULT = "default"
    const val OWNER_ACCESSIBILITY = "accessibility"
    const val OWNER_AGENT_SERVICE = "agent-service"
    const val OWNER_HUB_HOST = "hub-host"
    const val OWNER_LOCK_REDACTED = "lock-redacted-notices"

    /** 亮息屏与解锁事件，在触发它的线程（广播与界面回调都是主线程）上同步调用。 */
    interface Listener {
        /** [locked] 真实翻转。 */
        fun onLockedChanged(locked: Boolean) = Unit

        fun onScreenOff() = Unit

        /** 亮屏，锁屏可能还在。 */
        fun onScreenOn() = Unit

        /** 已越过锁屏：`ACTION_USER_PRESENT`，或它没来时由主屏界面恢复、窗口切换查实。同一次解锁可能报不止一次。 */
        fun onUnlocked() = Unit
    }

    private val lock = Any()
    private val owners = LinkedHashMap<String, Listener?>()
    private val state = MutableStateFlow(false)

    val locked: StateFlow<Boolean>
        get() = state

    private var appContext: Context? = null
    private var receiverRegistered = false
    private var screenOffGuardUntil = 0L
    private var stateVersion = 0L

    /** 锁上之后还没派发过 [Listener.onUnlocked]。 */
    private var unlockPending = false

    @Volatile private var mainActivityResumed = false

    private val receiver =
        object : BroadcastReceiver() {
            override fun onReceive(context: Context, intent: Intent) {
                when (intent.action) {
                    Intent.ACTION_SCREEN_OFF -> {
                        mainActivityResumed = false
                        refreshInternal(context, forceLocked = true)
                        listeners().forEach { it.onScreenOff() }
                    }
                    Intent.ACTION_SCREEN_ON -> {
                        synchronized(lock) { screenOffGuardUntil = 0L }
                        refresh(context)
                        listeners().forEach { it.onScreenOn() }
                    }
                    Intent.ACTION_USER_PRESENT -> {
                        synchronized(lock) { screenOffGuardUntil = 0L }
                        refresh(context)
                        dispatchUnlocked()
                    }
                }
            }
        }

    /** [listener] 在按系统真值同步过一次状态之后才登记：附着本身不触发回调。 */
    fun attach(context: Context, owner: String = OWNER_DEFAULT, listener: Listener? = null) {
        val nextApp = context.applicationContext ?: context
        synchronized(lock) {
            val prevApp = appContext
            if (prevApp !== null && prevApp !== nextApp) {
                unregisterLocked()
                // 测试进程切换了 Application 实例时丢弃旧绑定，确保当前 owner 重新注册到新宿主
                owners.clear()
                appContext = null
                screenOffGuardUntil = 0L
                mainActivityResumed = false
            }
            if (!receiverRegistered) {
                val filter =
                    IntentFilter().apply {
                        addAction(Intent.ACTION_SCREEN_OFF)
                        addAction(Intent.ACTION_SCREEN_ON)
                        addAction(Intent.ACTION_USER_PRESENT)
                    }
                // 这几条都是系统发的受保护广播，不导出也收得到
                nextApp.registerReceiver(receiver, filter, Context.RECEIVER_NOT_EXPORTED)
                receiverRegistered = true
            }
            appContext = nextApp
            owners.putIfAbsent(owner, null)
        }
        refreshInternal(nextApp, owner = owner)
        if (listener == null) return
        synchronized(lock) { if (owner in owners) owners[owner] = listener }
    }

    fun detach(owner: String = OWNER_DEFAULT) {
        synchronized(lock) {
            if (owner !in owners) return
            owners.remove(owner)
            if (owners.isNotEmpty()) return
            unregisterLocked()
            appContext = null
            screenOffGuardUntil = 0L
            stateVersion++
            state.value = false
            unlockPending = false
        }
    }

    /** 主屏上有没有已恢复的 Zeta 界面；恢复的那一刻走 [onActivityResumed]，这里只管离开。 */
    internal fun setMainActivityResumed(resumed: Boolean) {
        mainActivityResumed = resumed
    }

    /**
     * Zeta 的界面恢复了，[mainResumed] 表示主屏上有恢复着的界面。主屏界面恢复即已越过锁屏（依据见 [HubHost] 的
     * `hasResumedMainActivity`），这时不等 `isKeyguardLocked` 翻成假，也不等 `ACTION_USER_PRESENT`。
     */
    internal fun onActivityResumed(context: Context, mainResumed: Boolean) {
        val interactive = isScreenInteractive(context)
        val wasLocked =
            synchronized(lock) { unlockPending } || isLocked(context, interactive = interactive)
        mainActivityResumed = mainResumed
        if (!refresh(context, interactive) && wasLocked) dispatchUnlocked()
    }

    /** 仅供测试重置进程级锁屏监听与状态，确保用例间隔离。 */
    internal fun resetForTest() {
        synchronized(lock) {
            unregisterLocked()
            owners.clear()
            appContext = null
            mainActivityResumed = false
            screenOffGuardUntil = 0L
            stateVersion = 0L
            unlockPending = false
            state.value = false
        }
    }

    /** 按系统当前状态算是否锁着，不更新 [locked]。主屏上有恢复着的 Zeta 界面时不看 `isKeyguardLocked`，解锁时它翻得比界面恢复晚。 */
    fun isLocked(
        context: Context,
        interactive: Boolean = isScreenInteractive(context),
    ): Boolean =
        screenLocked(
            interactive = interactive,
            keyguardLocked = !(interactive && mainActivityResumed) && isKeyguardLocked(context),
        )

    /** 按系统当前状态重算并更新 [locked]，返回更新后的值；[interactive] 给出时不再读屏幕是否亮着。 */
    fun refresh(context: Context, interactive: Boolean? = null): Boolean =
        refreshInternal(context = context, interactive = interactive)

    private fun refreshInternal(
        context: Context,
        owner: String? = null,
        forceLocked: Boolean = false,
        interactive: Boolean? = null,
    ): Boolean {
        val screenInteractive = !forceLocked && (interactive ?: isScreenInteractive(context))
        val assumeUnlocked = screenInteractive && mainActivityResumed
        val keyguardLocked = !forceLocked && !assumeUnlocked && isKeyguardLocked(context)
        val next: Boolean
        val changed: Boolean
        val version: Long
        synchronized(lock) {
            if (owner != null && (owner !in owners || appContext !== context)) {
                return state.value
            }
            val now = SystemClock.uptimeMillis()
            next =
                when {
                    forceLocked -> {
                        screenOffGuardUntil = now + SCREEN_OFF_RACE_WINDOW_MS
                        true
                    }
                    keyguardLocked -> {
                        screenOffGuardUntil = 0L
                        true
                    }
                    !screenInteractive -> {
                        // 系统自己报了灭屏才算状态落位；调用方转述的息屏不算，窗口内系统可能还报着亮屏未锁
                        if (interactive == null) screenOffGuardUntil = 0L
                        true
                    }
                    assumeUnlocked -> {
                        screenOffGuardUntil = 0L
                        false
                    }
                    else -> now < screenOffGuardUntil
                }
            if (next) unlockPending = true
            changed = state.value != next
            if (changed) {
                state.value = next
                stateVersion++
            }
            version = stateVersion
        }
        if (changed) dispatchLockedChanged(next, version)
        return next
    }

    /**
     * 有窗口切换时，锁上之后还没确认过解锁就按系统当前状态重读一次：HyperOS 不给冻结过的应用派发
     * `ACTION_USER_PRESENT`，只靠广播会在解锁后一直收着悬浮层和结果卡片、 通知一直脱敏、中枢一直静默。读的是系统真值，锁屏上不会因此放出悬浮层。
     */
    fun onWindowChanged() {
        val context = synchronized(lock) { appContext.takeIf { unlockPending } } ?: return
        if (!refresh(context)) dispatchUnlocked()
    }

    fun hides(displayId: Int): Boolean = overlayHiddenByLock(displayId, locked = state.value)

    internal fun isScreenInteractive(context: Context): Boolean =
        context.getSystemService(PowerManager::class.java)?.isInteractive != false

    private fun isKeyguardLocked(context: Context): Boolean =
        context.getSystemService(KeyguardManager::class.java)?.isKeyguardLocked == true

    private fun listeners(): List<Listener> = synchronized(lock) { owners.values.filterNotNull() }

    private fun dispatchLockedChanged(next: Boolean, version: Long) {
        for (listener in listeners()) {
            if (synchronized(lock) { stateVersion != version }) return
            listener.onLockedChanged(next)
        }
    }

    private fun dispatchUnlocked() {
        // 广播到了系统还可能报锁着：留着标记，等下一次窗口切换再重读
        synchronized(lock) { unlockPending = state.value }
        listeners().forEach { it.onUnlocked() }
    }

    private const val SCREEN_OFF_RACE_WINDOW_MS = 1500L

    private fun unregisterLocked() {
        if (!receiverRegistered) return
        receiverRegistered = false
        appContext?.let { runCatching { it.unregisterReceiver(receiver) }.getOrNull() }
    }
}

internal fun screenLocked(interactive: Boolean, keyguardLocked: Boolean): Boolean =
    !interactive || keyguardLocked

internal fun overlayHiddenByLock(
    displayId: Int,
    locked: Boolean,
    testBuild: Boolean = BuildConfig.TEST_BUILD,
): Boolean = locked && (!testBuild || displayId == Display.DEFAULT_DISPLAY)
