package com.dzshzx.zeta.core

import android.app.Activity
import android.app.Application
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.content.IntentFilter
import android.net.ConnectivityManager
import android.net.Network
import android.net.NetworkCapabilities
import android.os.Build
import android.os.Bundle
import android.os.Handler
import android.os.Looper
import android.os.PowerManager
import android.os.SystemClock
import android.util.Log
import android.view.Display
import android.widget.Toast
import com.dzshzx.zeta.core.diag.DiagLevel
import com.dzshzx.zeta.core.diag.DiagLog
import com.dzshzx.zeta.core.diag.DiagTopic
import com.dzshzx.zeta.core.diag.HubExit
import com.dzshzx.zeta.core.diag.HubExitLog
import com.dzshzx.zeta.core.hub.HubAssets
import com.dzshzx.zeta.core.hub.HubBridge
import com.dzshzx.zeta.core.hub.HubInitConfig
import com.dzshzx.zeta.core.hub.HubPhoneBridge
import com.dzshzx.zeta.core.hub.HubTransport
import com.dzshzx.zeta.core.hub.ZetaHubClient
import com.dzshzx.zeta.core.notify.NotificationArchive
import com.dzshzx.zeta.core.notify.NotificationSyncController
import com.dzshzx.zeta.core.notify.NotifyRuleStore
import com.dzshzx.zeta.core.schedule.ScheduleStore
import com.dzshzx.zeta.core.ssh.AndroidSshKeyStore
import com.dzshzx.zeta.core.ssh.ImportedKeyStore
import com.dzshzx.zeta.core.ssh.SshBridge
import com.dzshzx.zeta.core.ssh.SshKey
import com.dzshzx.zeta.core.ssh.keystore
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.i18n.UiLanguage
import com.dzshzx.zeta.phone.AccessibilityGuard
import com.dzshzx.zeta.phone.PhoneDeviceProfile
import com.dzshzx.zeta.phone.PhoneToolCatalog
import com.dzshzx.zeta.phone.browser.AgentBrowser
import com.dzshzx.zeta.ui.settings.hubExitCause
import java.io.File
import java.util.TimeZone
import java.util.concurrent.CopyOnWriteArraySet
import kotlin.concurrent.thread

/** 弹一句不用回应的提示（常规状态与成功提示默认短时，错误或需读完的说明设 [long] 为 true）。 */
fun interface ToastSink {
    operator fun invoke(text: String, long: Boolean)

    operator fun invoke(text: String) = invoke(text, false)
}

/** 手机端统一 Toast 入口：常规状态与成功提示默认短时，错误或需细读的说明设 [long] 为 true。 */
fun Context.showToast(text: String, long: Boolean = false) {
    Toast.makeText(this, text, if (long) Toast.LENGTH_LONG else Toast.LENGTH_SHORT).show()
}

/**
 * Android 端运行期宿主：管理 `zeta-hub` 子进程及其统一中枢桥接 [HubBridge]、SSH 代理、设备名、界面前后台与息屏/网络监听， 以及冷启动时的进程级联动入口。
 */
class HubHost
internal constructor(
    private val app: Application,
    private val settings: Settings,
    private val deviceSettingsProvider: () -> DeviceSettingsStore,
    private val conversationsProvider: () -> ConversationStore,
    private val sessionListProvider: () -> SessionList,
    private val draftsProvider: () -> ComposerDrafts,
    private val accountsProvider: () -> AccountsStore,
    private val platformProvider: () -> PlatformCoordinator,
    private val schedules: ScheduleStore = ScheduleStore(),
    private val notifyRules: NotifyRuleStore = NotifyRuleStore(),
    private val keyFactory: () -> SshKey,
    private val keyStore: ImportedKeyStore,
    private val hubProgram: () -> File,
    private val attachHubBridge: Boolean,
    private val startAndroidServices: Boolean = true,
    private val transportOverride: HubTransport? = null,
    private val browserScreenOff: () -> Unit = AgentBrowser::screenOff,
    private val browserScreenOn: () -> Unit = AgentBrowser::screenBack,
    private val activityDisplay: (Activity) -> Display? = {
        runCatching { it.display }.getOrNull()
    },
    private val lockGraceMs: Long = LOCK_GRACE_MS,
    private val acquireLockGraceWakeLock: () -> (() -> Unit)? = {
        acquireDefaultLockGraceWakeLock(app)
    },
) {
    /** `zeta-hub` 状态与配置目录（`files/hub/`）。 */
    val hubDir: File
        get() = File(app.filesDir, HUB_DIR_NAME)

    @Volatile
    var hubBridge: HubBridge? = null
        private set

    @Volatile private var notificationSync: NotificationSyncController? = null

    /** 手机工具后台保活控制器（充电 / WiFi / 临时在线 / 外部唤醒租约）。 */
    val keepAlive: PhoneKeepAliveController =
        PhoneKeepAliveController(
            phoneToolsEnabled = { settings.phoneTools },
            chargingEnabled = { settings.phoneKeepAliveCharging },
            wifiEnabled = { settings.phoneKeepAliveWifi },
            clock = SystemClock::elapsedRealtime,
            onStateChanged = ::onPhoneKeepAliveChanged,
        )

    internal var directStarted: Boolean = false
        private set

    private var timeZoneReceiver: BroadcastReceiver? = null
    private var networkCallback: ConnectivityManager.NetworkCallback? = null

    /** 测试会同时起多个实例，各占一个持有者名，互不注销对方的监听。 */
    private val lockOwner = "${ScreenLock.OWNER_HUB_HOST}:${System.identityHashCode(this)}"
    private val lockListener =
        object : ScreenLock.Listener {
            override fun onScreenOff() = handleScreenOff()

            override fun onScreenOn() {
                keepAlive.refresh()
                browserScreenOn()
                if (isUiInteractive(screenInteractive = true)) leaveSilent()
            }

            override fun onUnlocked() {
                keepAlive.refresh()
                browserScreenOn()
                leaveSilent()
            }
        }
    private var started = false
    private val lockGraceHandler = Handler(Looper.getMainLooper())
    private var lockGraceRunnable: Runnable? = null
    private var lockGraceWakeLockRelease: (() -> Unit)? = null
    @Volatile private var lockGraceActive: Boolean = false
    private var silentState: Boolean = false

    /** 界面是否在前台；按实例记：界面重建时新旧实例的 onStart/onStop 会交错，使用并发集合供工作线程安全读取。 */
    private val startedActivities = CopyOnWriteArraySet<Activity>()
    private val resumedActivities = CopyOnWriteArraySet<Activity>()

    /** 系统设置里的设备名（「关于手机」里能改），取不到时是型号。Zeta 开着时改了系统里的名字，下次启动才跟上。 */
    val deviceName: String by lazy {
        android.provider.Settings.Global.getString(
                app.contentResolver,
                android.provider.Settings.Global.DEVICE_NAME,
            )
            ?.trim()
            ?.ifEmpty { null } ?: Build.MODEL
    }

    /** 稳定匿名设备标识：`sha256(ANDROID_ID + ":" + packageName)[:12]`，区分同主机多台手机。 */
    val deviceId: String by lazy {
        val androidId = runCatching {
            android.provider.Settings.Secure.getString(
                app.contentResolver,
                android.provider.Settings.Secure.ANDROID_ID,
            )
        }
            .getOrNull()
            .orEmpty()
        HubPhoneBridge.computeDeviceId(androidId, app.packageName)
    }

    /** SSH 密钥管理、主机探测与连接回收（惰性代理到 `zeta-hub`，在访问公钥/密钥库时不提前拉起子进程）。 */
    val ssh: SshBridge =
        object : SshBridge {
            private val ownKeyLazy: SshKey by lazy(keyFactory)

            override val key: SshKey
                get() = if (zetaHubLazy.isInitialized()) zetaHubLazy.value.key else ownKeyLazy

            override val keyStore: ImportedKeyStore
                get() = this@HubHost.keyStore

            override fun parseKey(keyText: String, passphrase: String) =
                zetaHub.parseKey(keyText, passphrase)

            override suspend fun fetchHostKey(target: String) = zetaHub.fetchHostKey(target)

            override fun probe(
                target: String,
                expectedHostKey: String,
                key: String?,
            ) = zetaHub.probe(target, expectedHostKey, key)

            override fun dropKey(keyId: String) {
                if (zetaHubLazy.isInitialized()) zetaHubLazy.value.dropKey(keyId)
            }

            override fun dropAll() {
                if (zetaHubLazy.isInitialized()) zetaHubLazy.value.dropAll()
            }
        }

    private val zetaHubLazy: Lazy<ZetaHubClient> = lazy {
        ZetaHubClient(
                ownKey = keyFactory,
                keyStore = keyStore,
                initConfig = ::buildHubInitConfig,
                stableUptimeMs = TestTimer.HubStable.ms(ZetaHubClient.STABLE_UPTIME_MS),
                program = hubProgram,
            )
            .also { client ->
                client.addObserver(hubStartFailures)
                hubBridge?.bindClient(client)
            }
    }

    private val hubStartFailures =
        object : ZetaHubClient.ChildObserver {
            override fun onStartFailed(exit: HubExit, failures: Int) {
                val reason = exit.reason.ifEmpty { hubExitCause(exit) }
                android.os.Handler(android.os.Looper.getMainLooper()).post {
                    app.showToast(Strings.hubStartFailed(failures, reason), long = true)
                }
            }
        }

    /** 惰性持有的 `zeta-hub` 客户端实例（首次访问时创建）。 */
    val zetaHub: ZetaHubClient
        get() = zetaHubLazy.value

    internal fun initDiagnostics() {
        settings.observePhoneTools {
            if (!keepAlive.refresh()) hubBridge?.conversations?.syncPhoneConfig()
        }
        settings.observePhoneKeepAlive { keepAlive.refresh() }
        HubExitLog.shared.attach(File(app.filesDir, "diag/hub-exits.json"))
        DiagLog.init(File(app.filesDir, "diag/events.jsonl")) { level, text ->
            when (level) {
                DiagLevel.Info -> Log.i(TAG, text)
                DiagLevel.Warn -> Log.w(TAG, text)
                DiagLevel.Error -> Log.e(TAG, text)
            }
        }
    }

    internal fun start() {
        started = true
        activateHubBridge()
        if (startAndroidServices) {
            val connectivity = app.getSystemService(ConnectivityManager::class.java)
            keepAlive.start(
                app,
                initialWifi = connectivity?.hasWifi(connectivity.activeNetwork) == true,
            )
            registerTimeZoneReceiver()
            ScreenLock.attach(app, lockOwner, lockListener)
            registerLifecycleCallbacks()
            platformProvider().startServices()
            AccessibilityGuard.start(app)
            watchNetwork(connectivity)
        }
    }

    /** 外部显式唤醒手机工具：激活临时唤醒租约并在未发生状态翻转时主动同步中枢（租约期内绕过划掉抑制）。 */
    fun wakePhoneTools(durationMs: Long = PhoneKeepAliveController.DEFAULT_WAKE_LEASE_MS) {
        if (!settings.phoneTools || durationMs <= 0L) return
        if (!keepAlive.activateWakeLease(durationMs)) {
            val (active, wakeLeaseActive) = keepAlive.stateSnapshot()
            onPhoneKeepAliveChanged(active = active, wakeLeaseActive = wakeLeaseActive)
        }
    }

    private fun onPhoneKeepAliveChanged(
        active: Boolean,
        wakeLeaseActive: Boolean = keepAlive.isWakeLeaseActive,
    ) {
        val shouldStartHub =
            active &&
                shouldStartHubForPhoneKeepAlive() &&
                (wakeLeaseActive || !SwipedAway.lastExit(app))
        hubBridge?.conversations?.syncPhoneConfig(startIfStopped = shouldStartHub)
        if (MainLoop.isMainThread()) {
            platformProvider().turnEvents.activityChanged()
        } else {
            MainLoop.post { platformProvider().turnEvents.activityChanged() }
        }
    }

    private fun shouldStartHubForPhoneKeepAlive(): Boolean {
        val ds = deviceSettingsProvider()
        if (ds.devicesSynced) return ds.remoteHosts.any { it.connected }
        return transportOverride != null || File(hubDir, "zeta.json").isFile
    }

    /** 主界面或数字助理首次起来：拉取会话与偏好，并在已有可用远程主机时刷新空对话与默认值。 */
    fun onUiStarted() {
        if (directStarted) return
        directStarted = true
        sessionListProvider().refresh()
        hubBridge?.config?.refreshPrefs()
        val ds = deviceSettingsProvider()
        if (ds.backend.isEmpty()) return
        conversationsProvider().renewBlank()
        ds.refreshHarnessDefaults(ds.backend)
    }

    /** 通知运行中的 `zeta-hub` 更新界面语言并重新向核心上报 `core.client`（未运行时跳过）。 */
    fun setLanguage(lang: String) {
        if (zetaHubLazy.isInitialized() && zetaHubLazy.value.isRunning) {
            zetaHubLazy.value.setLang(lang)
        }
    }

    /** 等待已排队的运行期中枢同步任务执行完毕（供测试确定性等待），超时直接失败。 */
    fun flushSync(timeoutMs: Long = 10_000L) {
        hubBridge?.flush(timeoutMs)
    }

    /** 优雅关闭已创建的 `zeta-hub` 子进程与统一中枢桥；尚未创建时不做任何操作。 */
    fun shutdown() {
        silentState = false
        cancelLockGrace()
        networkCallback?.let { callback ->
            runCatching {
                app.getSystemService(ConnectivityManager::class.java)
                    ?.unregisterNetworkCallback(callback)
            }
            networkCallback = null
        }
        keepAlive.stop()
        resumedActivities.clear()
        ScreenLock.setMainActivityResumed(false)
        ScreenLock.detach(lockOwner)
        timeZoneReceiver?.let {
            runCatching { app.unregisterReceiver(it) }
            timeZoneReceiver = null
        }
        detachHubBridge()
        if (zetaHubLazy.isInitialized()) {
            zetaHubLazy.value.shutdown()
        }
        transportOverride?.shutdown()
    }

    /** 远程主机清单变了：已经删掉的主机（不在 [ids] 里）名下的定时任务和通知触发规则一起删。 */
    internal fun hostsRemoved(ids: Set<String>) {
        schedules.update(app) { list -> list.filter { it.backend in ids } }
        notifyRules.update(app) { list -> list.filter { it.backend in ids } }
        if (settings.assistantBackend?.let { it !in ids } == true) {
            settings.assistantBackend = null
        }
    }

    internal fun attachBridgeForTest(bridge: HubBridge) {
        detachHubBridge()
        hubBridge = bridge
        val ds = deviceSettingsProvider()
        ds.devicesSynced = false
        ds.prefsSynced = false
        sessionListProvider().attachHubBridge(bridge)
        draftsProvider().attachHubBridge(bridge)
        bridge.accounts.setForeground(conversationsProvider().foreground)
    }

    private fun activateHubBridge() {
        if (!attachHubBridge) return
        val platform = platformProvider()
        val conversations = conversationsProvider()
        val sessionList = sessionListProvider()
        val drafts = draftsProvider()
        val syncController =
            if (startAndroidServices) {
                NotificationSyncController(
                        archive = NotificationArchive.shared(app),
                        deviceName = { deviceName },
                        deviceId = { deviceId },
                        sendBatch = { _, params ->
                            hubBridge?.conversations?.syncNotifications(params)
                        },
                    )
                    .also {
                        it.attach()
                        notificationSync = it
                    }
            } else null
        val bridge =
            HubBridge(
                deviceSettings = deviceSettingsProvider(),
                conversations = conversations,
                sessionList = sessionList,
                drafts = drafts,
                accounts = accountsProvider(),
                phoneToolsEnabled = { settings.phoneTools },
                phoneRegistry = platform.phoneRegistry,
                deviceName = { deviceName },
                deviceId = { deviceId },
                phoneInstructions = ::currentPhoneInstructions,
                phoneKeepAlive = { keepAlive.isActive },
                onPhoneCallReceived = { keepAlive.extendWakeLeaseIfActive() },
                onPhoneProviderReady = { backend -> syncController?.onProviderReady(backend) },
                onClosed = { syncController?.onDisconnected() },
                isForeground = { conversations.foreground },
                toast = platform::toast,
                tempUploadDir = File(app.cacheDir, "hub-uploads"),
            ) {
                transportOverride ?: zetaHub
            }
        hubBridge = bridge
        val existingClient = transportOverride ?: zetaHubLazy.takeIf { it.isInitialized() }?.value
        if (existingClient != null) {
            bridge.bindClient(existingClient)
        }
        sessionList.attachHubBridge(bridge)
        drafts.attachHubBridge(bridge)
        bridge.accounts.setForeground(conversations.foreground)
    }

    private fun detachHubBridge() {
        notificationSync?.close()
        notificationSync = null
        val previous = hubBridge ?: return
        hubBridge = null
        if (started) {
            sessionListProvider().detachHubBridge()
            draftsProvider().detachHubBridge()
            val ds = deviceSettingsProvider()
            ds.devicesSynced = false
            ds.prefsSynced = false
        }
        previous.close()
    }

    private fun secondaryDisplayOf(activity: Activity): Display? =
        activityDisplay(activity)?.takeIf { it.displayId != Display.DEFAULT_DISPLAY }

    private fun hasInteractiveSecondaryActivity(): Boolean = startedActivities.any { activity ->
        secondaryDisplayOf(activity)?.let { it.state != Display.STATE_OFF } == true
    }

    /**
     * 主屏上有已恢复的 Zeta 界面，即已越过锁屏：系统只在撤锁屏之后才恢复不在锁屏上显示的界面，而解锁时界面恢复早于 `isKeyguardLocked` 翻成假，HyperOS
     * 又不给冻结过的应用派发 `ACTION_USER_PRESENT`，不认这一条就会一直停在静默。前提是 Zeta 没有在锁屏上显示的界面， 由
     * NoLockScreenActivityTest 守着。
     */
    private fun hasResumedMainActivity(): Boolean = resumedActivities.any {
        secondaryDisplayOf(it) == null
    }

    private fun isUiInteractive(
        screenInteractive: Boolean = ScreenLock.isScreenInteractive(app),
    ): Boolean =
        (screenInteractive &&
            (hasResumedMainActivity() || !ScreenLock.isLocked(app, interactive = true))) ||
            hasInteractiveSecondaryActivity()

    private fun hasReleasableRemoteConnection(): Boolean {
        val hubRunning =
            transportOverride != null ||
                (zetaHubLazy.isInitialized() && zetaHubLazy.value.isRunning)
        if (!hubRunning) return false
        if (deviceSettingsProvider().remoteHosts.isNotEmpty()) return true
        val convs = conversationsProvider()
        return convs.current.backend.isNotEmpty() ||
            convs.parkedConversations.any { it.backend.isNotEmpty() }
    }

    private fun startLockGrace() {
        cancelLockGrace()
        lockGraceActive = true
        lockGraceWakeLockRelease = runCatching { acquireLockGraceWakeLock() }.getOrNull()
        val task = Runnable {
            lockGraceRunnable = null
            lockGraceActive = false
            hubBridge
                ?.sessions
                ?.setPresence(
                    away = true,
                    silent = true,
                    grace = false,
                    startIfStopped = false,
                )
            releaseLockGraceWakeLock()
            platformProvider().turnEvents.activityChanged()
        }
        lockGraceRunnable = task
        lockGraceHandler.postDelayed(task, lockGraceMs)
    }

    private fun cancelLockGrace() {
        lockGraceRunnable?.let(lockGraceHandler::removeCallbacks)
        lockGraceRunnable = null
        lockGraceActive = false
        releaseLockGraceWakeLock()
    }

    private fun releaseLockGraceWakeLock() {
        val release = lockGraceWakeLockRelease ?: return
        lockGraceWakeLockRelease = null
        runCatching { release() }
    }

    private fun handleScreenOff() {
        platformProvider().phoneHost.sleepIdleScreens()
        browserScreenOff()
        if (hasInteractiveSecondaryActivity()) {
            silentState = false
            cancelLockGrace()
            hubBridge
                ?.sessions
                ?.setPresence(
                    away = false,
                    silent = false,
                    grace = false,
                    startIfStopped = false,
                )
            platformProvider().turnEvents.activityChanged(interactiveOverride = false)
            return
        }
        if (silentState) {
            platformProvider().turnEvents.activityChanged(interactiveOverride = false)
            return
        }
        silentState = true
        if (hasReleasableRemoteConnection()) {
            startLockGrace()
            hubBridge
                ?.sessions
                ?.setPresence(
                    away = true,
                    silent = true,
                    grace = true,
                    startIfStopped = false,
                )
        } else {
            cancelLockGrace()
            hubBridge
                ?.sessions
                ?.setPresence(
                    away = true,
                    silent = true,
                    grace = false,
                    startIfStopped = false,
                )
        }
        platformProvider().turnEvents.activityChanged(interactiveOverride = false)
    }

    private fun leaveSilent() {
        silentState = false
        cancelLockGrace()
        val foreground = startedActivities.isNotEmpty()
        hubBridge?.sessions?.cachePresence(silent = false, grace = false)
        if (conversationsProvider().foreground != foreground) {
            conversationsProvider().foreground = foreground
        }
        hubBridge
            ?.sessions
            ?.setPresence(
                away = !foreground,
                silent = false,
                grace = false,
                startIfStopped = foreground,
            )
        platformProvider().turnEvents.activityChanged()
    }

    private fun currentPhoneInstructions(): String =
        PhoneToolCatalog.instructionsFor(runCatching { PhoneDeviceProfile.read(app) }.getOrNull())

    private fun buildHubInitConfig(): HubInitConfig {
        val phoneSpec =
            hubBridge?.currentPhoneConfig()
                ?: HubPhoneBridge.phoneConfigFor(
                    enabled = settings.phoneTools,
                    device = deviceName,
                    deviceId = deviceId,
                    instructions = currentPhoneInstructions(),
                    keepAlive = keepAlive.isActive,
                )
        return HubInitConfig(
            dir = hubDir.path,
            device = deviceName,
            deviceId = deviceId,
            lang = UiLanguage.current,
            assetsDir = HubAssets.extract(app).path,
            timeZone = TimeZone.getDefault().id,
            trackRunning = true,
            away = !conversationsProvider().foreground,
            silent = !isUiInteractive(),
            phoneConfig = phoneSpec,
        )
    }

    private fun registerTimeZoneReceiver() {
        if (timeZoneReceiver != null) return
        val receiver =
            object : BroadcastReceiver() {
                override fun onReceive(context: Context, intent: Intent) {
                    val zone =
                        intent.getStringExtra(Intent.EXTRA_TIMEZONE) ?: TimeZone.getDefault().id
                    hubBridge?.conversations?.syncTimeZone(zone)
                }
            }
        app.registerReceiver(
            receiver,
            IntentFilter(Intent.ACTION_TIMEZONE_CHANGED),
            Context.RECEIVER_NOT_EXPORTED,
        )
        timeZoneReceiver = receiver
    }

    private fun onActivitiesChanged() {
        val interactive = isUiInteractive()
        val foreground = startedActivities.isNotEmpty()
        if (!interactive) {
            if (conversationsProvider().foreground) {
                hubBridge?.sessions?.cachePresence(silent = true, grace = lockGraceActive)
                conversationsProvider().foreground = false
            }
            return
        }
        silentState = false
        cancelLockGrace()
        if (conversationsProvider().foreground != foreground) {
            hubBridge?.sessions?.cachePresence(silent = false, grace = false)
            conversationsProvider().foreground = foreground
        } else {
            hubBridge
                ?.sessions
                ?.setPresence(
                    away = !foreground,
                    silent = false,
                    grace = false,
                    startIfStopped = foreground,
                )
        }
    }

    private fun registerLifecycleCallbacks() {
        app.registerActivityLifecycleCallbacks(
            object : Application.ActivityLifecycleCallbacks {
                override fun onActivityStarted(activity: Activity) {
                    startedActivities.add(activity)
                    onActivitiesChanged()
                }

                override fun onActivityStopped(activity: Activity) {
                    startedActivities.remove(activity)
                    onActivitiesChanged()
                }

                override fun onActivityDestroyed(activity: Activity) {
                    startedActivities.remove(activity)
                    resumedActivities.remove(activity)
                    ScreenLock.setMainActivityResumed(hasResumedMainActivity())
                    onActivitiesChanged()
                }

                override fun onActivityCreated(activity: Activity, savedInstanceState: Bundle?) =
                    Unit

                override fun onActivityResumed(activity: Activity) {
                    resumedActivities.add(activity)
                    ScreenLock.onActivityResumed(app, mainResumed = hasResumedMainActivity())
                }

                override fun onActivityPaused(activity: Activity) {
                    resumedActivities.remove(activity)
                    ScreenLock.setMainActivityResumed(hasResumedMainActivity())
                }

                override fun onActivitySaveInstanceState(activity: Activity, outState: Bundle) =
                    Unit
            },
        )
    }

    private fun watchNetwork(connectivity: ConnectivityManager?) {
        if (connectivity == null || networkCallback != null) return
        val callback =
            object : ConnectivityManager.NetworkCallback() {
                private val change = NetworkChange<Network>()

                override fun onAvailable(network: Network) {
                    val reconnect = change.available(network) ?: return
                    DiagLog.info(
                        DiagTopic.App,
                        "默认网络恢复或切换（${reconnect.previous} → $network，曾断网=${reconnect.wasLost}），通知中枢重连",
                    )
                    dropHubLinks()
                }

                override fun onCapabilitiesChanged(
                    network: Network,
                    networkCapabilities: NetworkCapabilities,
                ) {
                    if (!change.isCurrent(network)) return
                    keepAlive.setWifi(
                        networkCapabilities.hasTransport(NetworkCapabilities.TRANSPORT_WIFI),
                    )
                }

                override fun onLost(network: Network) {
                    if (change.lost(network)) {
                        val active = connectivity.activeNetwork
                        keepAlive.setWifi(
                            active != null && active != network && connectivity.hasWifi(active),
                        )
                    }
                    DiagLog.info(DiagTopic.App, "默认网络断开（$network）")
                }
            }
        val registered = runCatching {
            connectivity.registerDefaultNetworkCallback(callback)
        }
            .isSuccess
        if (registered) {
            networkCallback = callback
            // 回调注册成功后再核对一次当前默认网络，收口 keepAlive.start 与回调注册之间的断网窗口。
            keepAlive.setWifi(connectivity.hasWifi(connectivity.activeNetwork))
        }
    }

    private fun ConnectivityManager.hasWifi(network: Network?): Boolean =
        network != null &&
            runCatching {
                    getNetworkCapabilities(network)
                        ?.hasTransport(NetworkCapabilities.TRANSPORT_WIFI) == true
                }
                .getOrDefault(false)

    private fun dropHubLinks() {
        if (!zetaHubLazy.isInitialized() || !zetaHubLazy.value.isRunning) {
            DiagLog.info(DiagTopic.App, "中枢未运行，跳过网络切换断连")
            return
        }
        thread(name = "zeta-hub-drop", isDaemon = true) {
            val start = System.nanoTime()
            zetaHubLazy.value.dropAll()
            val ms = (System.nanoTime() - start) / 1_000_000L
            DiagLog.info(DiagTopic.App, "已通知中枢断开旧连接并触发重连（耗时 ${ms}ms）")
        }
    }

    companion object {
        private const val TAG = "Zeta"

        /** 锁屏短宽限时长（10s）：赶在 15s keepalive 与 HyperOS 15s inactive_to 之前干净断连。 */
        const val LOCK_GRACE_MS = 10_000L

        /** 锁屏短宽限最长 WakeLock 超时（12s）：保证 10s 计时器准时触发并自动兜底释放。 */
        const val LOCK_GRACE_WAKELOCK_MS = 12_000L

        private const val LOCK_GRACE_WAKELOCK_TAG = "zeta:lock-grace"

        private fun acquireDefaultLockGraceWakeLock(app: Application): (() -> Unit)? {
            val pm = app.getSystemService(PowerManager::class.java) ?: return null
            val wl =
                pm.newWakeLock(PowerManager.PARTIAL_WAKE_LOCK, LOCK_GRACE_WAKELOCK_TAG).apply {
                    setReferenceCounted(false)
                    acquire(LOCK_GRACE_WAKELOCK_MS)
                }
            return {
                if (wl.isHeld) {
                    runCatching { wl.release() }
                }
            }
        }

        /** Zeta 直连用的公钥那一行（authorized_keys 的写法），在应用私有目录 files/ 下；密钥第一次用时写出。 */
        const val PUBLIC_KEY_FILE = "zeta_ssh.pub"

        /** `zeta-hub` 状态与配置目录名（在应用私有目录 `files/` 下）。 */
        const val HUB_DIR_NAME = "hub"

        /** Zeta 自己的 Keystore 密钥（首次用时生成）。 */
        fun zetaKey(app: Application): () -> SshKey = {
            SshKey.keystore(
                    AppVariant.current.linuxName +
                        "@" +
                        Build.MODEL.replace(Regex("[^A-Za-z0-9._-]+"), "-"),
                )
                .also { key ->
                    runCatching {
                        File(app.filesDir, PUBLIC_KEY_FILE).writeText(key.authorizedKey + "\n")
                    }
                }
        }

        /** 加密保存的导入密钥库（`files/ssh_keys/`）。 */
        fun importedKeys(app: Application): ImportedKeyStore =
            AndroidSshKeyStore(File(app.filesDir, AndroidSshKeyStore.DIR_NAME))
    }
}
