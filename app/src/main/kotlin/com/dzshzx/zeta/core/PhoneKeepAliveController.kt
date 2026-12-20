package com.dzshzx.zeta.core

import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.content.IntentFilter
import android.net.ConnectivityManager
import android.net.Network
import android.net.NetworkCapabilities
import android.os.BatteryManager

/** 到期重算的可取消句柄（供纯 JVM 单测注入假时钟与假调度器）。 */
fun interface KeepAliveCancellable {
    fun cancel()
}

/** 延迟调度器抽象：Android 上使用主线程 Handler，纯 JVM 测试可注入可控实现。 */
interface KeepAliveScheduler {
    fun schedule(delayMs: Long, action: () -> Unit): KeepAliveCancellable
}

/**
 * 手机工具后台保活控制器：聚合 4 个保持在线来源（均以 `phoneToolsEnabled` 为前提）：
 * 1. 充电条件：`chargingEnabled && isCharging`
 * 2. WiFi 条件：`wifiEnabled && isWifi`
 * 3. 临时在线：`temporaryUntilMs > now`（支持 30 分钟 / 2 小时 / 关闭）
 * 4. 外部唤醒宽限：`wakeUntilMs > now`（收到 `phone.call` 时若处于唤醒窗口内则自动续期）
 *
 * 核心判定与定时逻辑不依赖 Android 框架，可直接做纯 JVM 单测；[start] / [stop] 负责挂卸充电广播、WiFi 网络回调与主线程定时器。
 */
class PhoneKeepAliveController(
    private val phoneToolsEnabled: () -> Boolean,
    private val chargingEnabled: () -> Boolean,
    private val wifiEnabled: () -> Boolean,
    private val clock: () -> Long = { System.nanoTime() / 1_000_000L },
    scheduler: KeepAliveScheduler? = null,
    initialCharging: Boolean = false,
    initialWifi: Boolean = false,
    private val onChanged: (Boolean) -> Unit = {},
) {
    private val lock = Any()
    private var activeScheduler: KeepAliveScheduler? = scheduler
    private var isCharging: Boolean = initialCharging
    private var isWifi: Boolean = initialWifi
    private var temporaryUntilMs: Long = 0L
    private var _temporaryDurationMs: Long = 0L
    private var wakeUntilMs: Long = 0L
    private var lastActive: Boolean = computeActiveLocked(clock())
    private var scheduledTask: KeepAliveCancellable? = null
    private var scheduleGen: Long = 0L
    private var stopped: Boolean = false

    private var androidContext: Context? = null
    private var powerReceiver: BroadcastReceiver? = null
    private var networkCallback: ConnectivityManager.NetworkCallback? = null

    /** 当前是否需要保持手机工具后台在线。 */
    val isActive: Boolean
        get() = synchronized(lock) { computeActiveLocked(clock()) }

    /** 当前是否处于外部唤醒宽限窗口内（供诊断或测试检查）。 */
    val isWakeLeaseActive: Boolean
        get() = synchronized(lock) { phoneToolsEnabled() && wakeUntilMs > clock() }

    /** 当前选择的临时保持在线档位毫秒数（如 30 分钟 / 2 小时）；未开启或已到期返回 0。 */
    val temporaryDurationMs: Long
        get() = synchronized(lock) { if (temporaryUntilMs > clock()) _temporaryDurationMs else 0L }

    /** 启动 Android 系统监听（充电广播、默认网络 WiFi 状态及初始状态读取）。 */
    fun start(context: Context) {
        val appContext = context.applicationContext
        synchronized(lock) {
            if (androidContext != null) return
            androidContext = appContext
            if (activeScheduler == null) {
                activeScheduler = mainLooperScheduler()
            }
        }
        val initialBatteryCharging = runCatching {
            appContext.getSystemService(BatteryManager::class.java)?.isCharging == true
        }
            .getOrDefault(false)
        val connectivity = appContext.getSystemService(ConnectivityManager::class.java)
        val initialHasWifi =
            connectivity?.let { cm ->
                runCatching { cm.hasWifi(cm.activeNetwork) }.getOrDefault(false)
            } == true
        synchronized(lock) {
            stopped = false
            isCharging = initialBatteryCharging
            isWifi = initialHasWifi
        }
        registerPowerReceiver(appContext)
        if (connectivity != null) registerNetworkCallback(connectivity)
        refresh()
    }

    /** 注销 Android 系统监听并取消到期定时器。 */
    fun stop() {
        val ctx: Context?
        val receiver: BroadcastReceiver?
        val callback: ConnectivityManager.NetworkCallback?
        val task: KeepAliveCancellable?
        synchronized(lock) {
            stopped = true
            scheduleGen++
            activeScheduler = null
            ctx = androidContext
            androidContext = null
            receiver = powerReceiver
            powerReceiver = null
            callback = networkCallback
            networkCallback = null
            task = scheduledTask
            scheduledTask = null
        }
        task?.cancel()
        if (ctx != null && receiver != null) {
            runCatching { ctx.unregisterReceiver(receiver) }
        }
        if (ctx != null && callback != null) {
            runCatching {
                ctx.getSystemService(ConnectivityManager::class.java)
                    ?.unregisterNetworkCallback(callback)
            }
        }
    }

    /** 更新充电状态并重算。 */
    fun setCharging(charging: Boolean) {
        synchronized(lock) {
            if (isCharging == charging) return
            isCharging = charging
        }
        refresh()
    }

    /** 更新 WiFi 连接状态并重算。 */
    fun setWifi(wifi: Boolean) {
        synchronized(lock) {
            if (isWifi == wifi) return
            isWifi = wifi
        }
        refresh()
    }

    /** 开启或重置临时保持在线（[durationMs] <= 0 时等效关闭）。 */
    fun enableTemporary(durationMs: Long) {
        if (durationMs <= 0L) {
            clearTemporary()
            return
        }
        synchronized(lock) {
            temporaryUntilMs = clock() + durationMs
            _temporaryDurationMs = durationMs
        }
        refresh()
    }

    /** 关闭临时保持在线。 */
    fun clearTemporary() {
        synchronized(lock) {
            temporaryUntilMs = 0L
            _temporaryDurationMs = 0L
        }
        refresh()
    }

    /** 当前临时保持在线剩余毫秒数；未开启或已到期返回 0。 */
    fun temporaryRemainingMs(): Long =
        synchronized(lock) { (temporaryUntilMs - clock()).coerceAtLeast(0L) }

    /** 激活外部唤醒宽限租约（单调延长，不缩短更长的已有租约）；返回本次是否发生保活状态翻转。 */
    fun activateWakeLease(durationMs: Long = DEFAULT_WAKE_LEASE_MS): Boolean =
        updateWakeLease(durationMs, requireActive = false)

    /** 若当前处于外部唤醒宽限窗口内则续期；非唤醒状态下不做任何改动。 */
    fun extendWakeLeaseIfActive(durationMs: Long = DEFAULT_WAKE_LEASE_MS) {
        updateWakeLease(durationMs, requireActive = true)
    }

    private fun updateWakeLease(durationMs: Long, requireActive: Boolean): Boolean {
        if (durationMs <= 0L || !phoneToolsEnabled()) return false
        val clamped = durationMs.coerceIn(MIN_WAKE_LEASE_MS, MAX_WAKE_LEASE_MS)
        val shouldRefresh =
            synchronized(lock) {
                val now = clock()
                if (requireActive && wakeUntilMs <= now) {
                    false
                } else {
                    wakeUntilMs = maxOf(wakeUntilMs, now + clamped)
                    true
                }
            }
        return if (shouldRefresh) refresh() else false
    }

    /** 按当前时间与设置开关重算保活状态并重排到期定时器；状态翻转时回调 [onChanged]，返回本次是否发生翻转。 */
    fun refresh(): Boolean {
        val nextActive: Boolean
        val changed: Boolean
        val schedulerToUse: KeepAliveScheduler?
        val delayMs: Long?
        val previousTask: KeepAliveCancellable?
        val gen: Long
        synchronized(lock) {
            val now = clock()
            val toolsOn = phoneToolsEnabled()
            if (temporaryUntilMs <= now) {
                temporaryUntilMs = 0L
                _temporaryDurationMs = 0L
            }
            if (!toolsOn || wakeUntilMs <= now) wakeUntilMs = 0L
            nextActive = toolsOn && computeActiveLocked(now)
            changed = nextActive != lastActive
            lastActive = nextActive
            previousTask = scheduledTask
            scheduledTask = null
            scheduleGen++
            gen = scheduleGen
            val tempDeadline = if (temporaryUntilMs > now) temporaryUntilMs else Long.MAX_VALUE
            val wakeDeadline = if (wakeUntilMs > now) wakeUntilMs else Long.MAX_VALUE
            val nextDeadline = minOf(tempDeadline, wakeDeadline)
            schedulerToUse = if (stopped) null else activeScheduler
            delayMs =
                if (nextDeadline < Long.MAX_VALUE) (nextDeadline - now).coerceAtLeast(1L) else null
        }
        previousTask?.cancel()
        if (schedulerToUse != null && delayMs != null) {
            val handle = schedulerToUse.schedule(delayMs) { refresh() }
            synchronized(lock) {
                if (!stopped && scheduleGen == gen && scheduledTask == null) {
                    scheduledTask = handle
                } else {
                    handle.cancel()
                }
            }
        }
        if (changed) onChanged(nextActive)
        return changed
    }

    private fun computeActiveLocked(now: Long): Boolean {
        if (!phoneToolsEnabled()) return false
        if (chargingEnabled() && isCharging) return true
        if (wifiEnabled() && isWifi) return true
        if (temporaryUntilMs > now) return true
        if (wakeUntilMs > now) return true
        return false
    }

    private fun registerPowerReceiver(context: Context) {
        val receiver =
            object : BroadcastReceiver() {
                override fun onReceive(context: Context, intent: Intent) {
                    when (intent.action) {
                        Intent.ACTION_POWER_CONNECTED -> setCharging(true)
                        Intent.ACTION_POWER_DISCONNECTED -> setCharging(false)
                    }
                }
            }
        val filter =
            IntentFilter().apply {
                addAction(Intent.ACTION_POWER_CONNECTED)
                addAction(Intent.ACTION_POWER_DISCONNECTED)
            }
        val registered = runCatching {
            context.registerReceiver(receiver, filter, Context.RECEIVER_NOT_EXPORTED)
        }
            .isSuccess
        if (registered) {
            synchronized(lock) { powerReceiver = receiver }
        }
    }

    private fun registerNetworkCallback(connectivity: ConnectivityManager) {
        val callback =
            object : ConnectivityManager.NetworkCallback() {
                override fun onAvailable(network: Network) {
                    setWifi(connectivity.hasWifi(network))
                }

                override fun onCapabilitiesChanged(
                    network: Network,
                    capabilities: NetworkCapabilities,
                ) {
                    setWifi(capabilities.hasTransport(NetworkCapabilities.TRANSPORT_WIFI))
                }

                override fun onLost(network: Network) {
                    setWifi(false)
                }
            }
        val registered = runCatching {
            connectivity.registerDefaultNetworkCallback(callback)
        }
            .isSuccess
        if (registered) {
            synchronized(lock) { networkCallback = callback }
        }
    }

    private fun ConnectivityManager.hasWifi(network: Network?): Boolean =
        network != null &&
            runCatching {
                    getNetworkCapabilities(network)
                        ?.hasTransport(NetworkCapabilities.TRANSPORT_WIFI) == true
                }
                .getOrDefault(false)

    private fun mainLooperScheduler(): KeepAliveScheduler =
        object : KeepAliveScheduler {
            override fun schedule(delayMs: Long, action: () -> Unit): KeepAliveCancellable {
                val runnable = Runnable(action)
                MainLoop.postDelayed(runnable, delayMs)
                return KeepAliveCancellable { MainLoop.removeCallbacks(runnable) }
            }
        }

    companion object {
        const val MIN_WAKE_LEASE_MS = 15_000L
        const val MAX_WAKE_LEASE_MS = 600_000L
        const val DEFAULT_WAKE_LEASE_MS = 120_000L
        const val TEMP_30_MIN_MS = 30L * 60_000L
        const val TEMP_2_HOUR_MS = 120L * 60_000L
    }
}
