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
import java.util.concurrent.CopyOnWriteArraySet
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow

/**
 * 统一的锁屏、息屏状态源：同时服务于无障碍悬浮层（顶部胶囊、边缘光、结果卡片）与 [AgentService] 通知脱敏刷新。
 *
 * 按持有者（[owner]）引用计数管理广播接收器：无障碍服务断开时不会误停 [AgentService] 的锁屏监听，无障碍未开启时 [AgentService] 仍能收到锁屏广播。 收到
 * `ACTION_SCREEN_OFF` 时传入 `forceLocked = true`，避免息屏瞬间 `isInteractive == true && isKeyguardLocked ==
 * false` 的竞态漏掉脱敏；状态真实翻转时通知所有通过 [addListener] 注册的订阅方。
 *
 * 调试构建的 [hides] 只管 0 号屏（测试时悬浮层在虚拟屏上，和手机锁没锁无关）；正式版一律随锁屏收起。
 */
internal object ScreenLock {
    const val OWNER_DEFAULT = "default"
    const val OWNER_ACCESSIBILITY = "accessibility"
    const val OWNER_AGENT_SERVICE = "agent-service"

    private val lock = Any()
    private val owners = LinkedHashSet<String>()
    private val listeners = CopyOnWriteArraySet<(Boolean) -> Unit>()
    private val state = MutableStateFlow(false)

    val locked: StateFlow<Boolean>
        get() = state

    private var appContext: Context? = null
    private var receiverRegistered = false
    private var screenOffGuardUntil = 0L
    private var stateVersion = 0L

    @Volatile private var mainActivityResumed = false

    private val receiver =
        object : BroadcastReceiver() {
            override fun onReceive(context: Context, intent: Intent) {
                when (intent.action) {
                    Intent.ACTION_SCREEN_OFF -> {
                        mainActivityResumed = false
                        refresh(context, forceLocked = true, assumeUnlocked = false)
                    }
                    Intent.ACTION_SCREEN_ON,
                    Intent.ACTION_USER_PRESENT -> {
                        synchronized(lock) { screenOffGuardUntil = 0L }
                        refresh(
                            context,
                            forceLocked = false,
                            assumeUnlocked = mainActivityResumed,
                        )
                    }
                }
            }
        }

    fun attach(context: Context, owner: String = OWNER_DEFAULT) {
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
            owners.add(owner)
        }
        refreshInternal(nextApp, owner = owner)
    }

    fun detach(owner: String = OWNER_DEFAULT) {
        synchronized(lock) {
            if (!owners.remove(owner)) return
            if (owners.isNotEmpty()) return
            unregisterLocked()
            appContext = null
            screenOffGuardUntil = 0L
            stateVersion++
            state.value = false
        }
    }

    fun addListener(listener: (Boolean) -> Unit) {
        listeners.add(listener)
    }

    fun removeListener(listener: (Boolean) -> Unit) {
        listeners.remove(listener)
    }

    internal fun setMainActivityResumed(resumed: Boolean) {
        mainActivityResumed = resumed
    }

    internal fun isMainActivityResumed(): Boolean = mainActivityResumed

    /** 仅供测试重置进程级锁屏监听与状态，确保用例间隔离。 */
    internal fun resetForTest() {
        synchronized(lock) {
            unregisterLocked()
            owners.clear()
            appContext = null
            mainActivityResumed = false
            screenOffGuardUntil = 0L
            stateVersion = 0L
            state.value = false
        }
        listeners.clear()
    }

    fun isLocked(
        context: Context,
        forceLocked: Boolean = false,
        interactive: Boolean? = null,
    ): Boolean =
        forceLocked ||
            screenLocked(
                interactive = interactive ?: isScreenInteractive(context),
                keyguardLocked =
                    context.getSystemService(KeyguardManager::class.java)?.isKeyguardLocked == true,
            )

    fun refresh(
        context: Context,
        forceLocked: Boolean = false,
        assumeUnlocked: Boolean = false,
        interactive: Boolean? = null,
    ): Boolean =
        refreshInternal(
            context = context,
            owner = null,
            forceLocked = forceLocked,
            assumeUnlocked = assumeUnlocked,
            interactive = interactive,
        )

    private fun refreshInternal(
        context: Context,
        owner: String?,
        forceLocked: Boolean = false,
        assumeUnlocked: Boolean = false,
        interactive: Boolean? = null,
    ): Boolean {
        val screenInteractive =
            if (forceLocked) false else interactive ?: isScreenInteractive(context)
        val keyguardLocked =
            if (forceLocked || (assumeUnlocked && screenInteractive)) {
                false
            } else {
                context.getSystemService(KeyguardManager::class.java)?.isKeyguardLocked == true
            }
        val next: Boolean
        val changed: Boolean
        val version: Long
        synchronized(lock) {
            if (owner != null && (owner !in owners || appContext !== context)) {
                return state.value
            }
            next =
                if (forceLocked) {
                    screenOffGuardUntil = SystemClock.uptimeMillis() + SCREEN_OFF_RACE_WINDOW_MS
                    true
                } else {
                    when {
                        !screenInteractive || keyguardLocked -> {
                            screenOffGuardUntil = 0L
                            true
                        }
                        assumeUnlocked && screenInteractive -> {
                            screenOffGuardUntil = 0L
                            false
                        }
                        SystemClock.uptimeMillis() < screenOffGuardUntil -> true
                        else -> {
                            screenOffGuardUntil = 0L
                            false
                        }
                    }
                }
            val result = updateStateLocked(next)
            changed = result.first
            version = result.second
        }
        if (changed) {
            dispatchListeners(next, version)
        }
        return next
    }

    /**
     * 有窗口切换时，还当作锁着就按系统当前状态重读一次：HyperOS 不给冻结过的应用派发 `ACTION_USER_PRESENT`，只靠广播会在解锁后一直收着悬浮层和结果卡片。
     * 读的是系统真值，锁屏上不会因此放出悬浮层；状态翻为解锁时会同步通知订阅方刷新通知。
     */
    fun onWindowChanged() {
        val context = synchronized(lock) { appContext } ?: return
        if (state.value) refresh(context)
    }

    fun hides(displayId: Int): Boolean = overlayHiddenByLock(displayId, locked = state.value)

    internal fun isScreenInteractive(context: Context): Boolean =
        context.getSystemService(PowerManager::class.java)?.isInteractive != false

    private fun updateStateLocked(next: Boolean): Pair<Boolean, Long> {
        val changed = state.value != next
        if (changed) {
            state.value = next
            stateVersion++
        }
        return changed to stateVersion
    }

    private fun dispatchListeners(next: Boolean, version: Long) {
        for (listener in listeners) {
            if (synchronized(lock) { stateVersion != version }) return
            listener(next)
        }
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
