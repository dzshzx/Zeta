package com.dzshzx.zeta.core

import android.app.Activity
import android.app.Application
import android.app.KeyguardManager
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.content.IntentFilter
import android.net.ConnectivityManager
import android.net.Network
import android.os.Build
import android.os.Bundle
import android.os.Handler
import android.os.Looper
import android.os.PowerManager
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
import com.dzshzx.zeta.core.hub.LocalEnvSpec
import com.dzshzx.zeta.core.hub.SharedFolderSpec
import com.dzshzx.zeta.core.hub.ZetaHubClient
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
 * Android 端运行期宿主：管理 `zeta-hub` 子进程及其统一中枢桥接 [HubBridge]、SSH 代理、设备名、界面前后台与息屏/网络监听， 以及冷启动与 Debian
 * 就绪时的进程级联动入口。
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
    private val keyFactory: () -> SshKey,
    private val keyStore: ImportedKeyStore,
    private val hubProgram: () -> File,
    private val attachHubBridge: Boolean,
    private val startAndroidServices: Boolean = true,
    private val transportOverride: HubTransport? = null,
    private val releaseIdleBrowser: () -> Unit = AgentBrowser::releaseIfIdleNow,
    private val activityDisplay: (Activity) -> Display? = {
        runCatching { it.display }.getOrNull()
    },
    private val isKeyguardLocked: () -> Boolean = {
        app.getSystemService(KeyguardManager::class.java)?.isKeyguardLocked == true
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

    /** 已经在界面起来时读过 Zeta 直连的主机（[onUiStarted]）。 */
    internal var directStarted: Boolean = false
        private set

    private var screenOffReceiver: BroadcastReceiver? = null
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

            override fun parseSshConfig(
                target: String,
                sshGOutput: String,
                home: String,
                localUser: String,
                knownHostsOutput: String,
            ) = zetaHub.parseSshConfig(target, sshGOutput, home, localUser, knownHostsOutput)

            override fun probeCandidates(
                target: String,
                command: String,
                linuxName: String,
                timeZone: String,
                trustedHostKeys: List<String>,
                acceptHostKey: String?,
                candidates: List<com.dzshzx.zeta.core.ssh.MemoryKeyCandidate>,
                includeStore: Boolean,
                timeoutMs: Long,
            ) =
                zetaHub.probeCandidates(
                    target,
                    command,
                    linuxName,
                    timeZone,
                    trustedHostKeys,
                    acceptHostKey,
                    candidates,
                    includeStore,
                    timeoutMs,
                )

            override fun probe(
                target: String,
                via: RemoteHost.Via,
                expectedHostKey: String?,
                key: String?,
            ) = zetaHub.probe(target, via, expectedHostKey, key)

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

    /** 中枢启动即失败时在界面上弹一条提示：原因与连续失败次数（次数另记在诊断页「zeta-hub 子进程」一组）。 */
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

    /** 初始化诊断日志与运行期设置观察（早于第一次起 `zeta-hub`）。 */
    internal fun initDiagnostics() {
        settings.observeRuntimeConfig(::syncConversationRuntimeConfig)
        HubExitLog.shared.attach(File(app.filesDir, "diag/hub-exits.json"))
        DiagLog.init(File(app.filesDir, "diag/events.jsonl")) { level, text ->
            when (level) {
                DiagLevel.Info -> Log.i(TAG, text)
                DiagLevel.Warn -> Log.w(TAG, text)
                DiagLevel.Error -> Log.e(TAG, text)
            }
        }
    }

    /** 各模块就绪后启动统一中枢桥、前后台/息屏/网络监听与后台入口。 */
    internal fun start() {
        started = true
        activateHubBridge()
        if (startAndroidServices) {
            registerScreenOffReceiver()
            registerLifecycleCallbacks()
            platformProvider().startServices()
            AccessibilityGuard.start(app)
            watchNetwork()
        }
    }

    /** 主界面或数字助理首次起来：触发环境检查、拉取会话与偏好，并在非 Debian 设备上刷新空对话与默认值。 */
    fun onUiStarted() {
        platformProvider().ensureEnvironmentChecked()
        if (directStarted) return
        directStarted = true
        sessionListProvider().refresh()
        hubBridge?.config?.refreshPrefs()
        val ds = deviceSettingsProvider()
        if (ds.needsDebian(ds.backend)) return
        conversationsProvider().renewBlank()
        ds.refreshClaudeDefaults(ds.backend)
    }

    /** 本机 Debian 环境检查就绪后联动：向中枢补报环境与时区，并刷新依赖 Debian 的会话、空对话与待打开会话。 */
    fun onEnvironmentReady() {
        onLocalEnvironmentReady()
        val ds = deviceSettingsProvider()
        val convs = conversationsProvider()
        if (ds.needsDebian(ds.backend)) {
            convs.renewBlank()
            sessionListProvider().refresh()
            ds.refreshClaudeDefaults(ds.backend)
        }
        convs.consumePendingOpenOnReady()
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
        screenOffReceiver?.let {
            runCatching { app.unregisterReceiver(it) }
            screenOffReceiver = null
        }
        detachHubBridge()
        if (zetaHubLazy.isInitialized()) {
            zetaHubLazy.value.shutdown()
        }
        transportOverride?.shutdown()
    }

    /** 本机 Debian 环境检查就绪后向已运行的 `zeta-hub` 补报 `local.set_env` 与时区。 */
    internal fun onLocalEnvironmentReady() {
        val bridge = hubBridge ?: return
        val env = settings.env ?: return
        bridge.conversations.syncLocalEnv(buildLocalEnvSpec(env))
        bridge.conversations.syncTimeZone(TimeZone.getDefault().id)
    }

    /** 远程主机清单变了：已经删掉的主机（不在 [ids] 里）名下的定时任务和通知触发规则一起删。 */
    internal fun hostsRemoved(ids: Set<String>) {
        ScheduleStore.update(app) { list -> list.filter { it.backend in ids } }
        NotifyRuleStore.update(app) { list -> list.filter { it.backend in ids } }
    }

    /** 替换或显式挂载统一中枢桥（测试专用）。 */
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

    private fun sharedFolderSpecs() =
        SharedFolders.current.map { SharedFolderSpec(it.name, it.source) }

    private fun activateHubBridge() {
        if (!attachHubBridge) return
        val platform = platformProvider()
        val conversations = conversationsProvider()
        val sessionList = sessionListProvider()
        val drafts = draftsProvider()
        val bridge =
            HubBridge(
                deviceSettings = deviceSettingsProvider(),
                conversations = conversations,
                sessionList = sessionList,
                drafts = drafts,
                accounts = accountsProvider(),
                phoneToolsEnabled = { settings.phoneTools },
                phoneRegistry = platform.phoneRegistry,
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

    private fun syncConversationRuntimeConfig(changedKeys: Set<String>) {
        val bridge = hubBridge ?: return
        if ("phoneTools" in changedKeys) bridge.conversations.syncPhoneConfig()
        if ("sharedFolders" in changedKeys) {
            bridge.conversations.syncSharedFolders(sharedFolderSpecs())
        }
        if ("localEnv" in changedKeys) {
            val env = settings.env
            if (env == null) bridge.conversations.clearLocalEnv()
            else bridge.conversations.syncLocalEnv(buildLocalEnvSpec(env))
        }
    }

    private fun buildLocalEnvSpec(env: LinuxEnvConfig): LocalEnvSpec =
        LocalEnvSpec(
            rootfs = env.rootfs,
            user = env.user,
            uid = env.uid,
            gid = env.gid,
            home = env.home,
            defaultCwd = env.defaultCwd,
            linuxName = AppVariant.current.linuxName,
            androidUser = RootExec.androidUser,
            displayName = deviceName,
        )

    private fun isScreenInteractive(): Boolean =
        app.getSystemService(PowerManager::class.java)?.isInteractive ?: true

    /** 界面所在的副屏（后台虚拟屏）；在主屏或取不到所在屏幕时为空，按主屏算。 */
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

    private fun isUiInteractive(screenInteractive: Boolean = isScreenInteractive()): Boolean =
        (screenInteractive && (hasResumedMainActivity() || !isKeyguardLocked())) ||
            hasInteractiveSecondaryActivity()

    private fun hasReleasableRemoteConnection(): Boolean {
        val hubRunning =
            transportOverride != null ||
                (zetaHubLazy.isInitialized() && zetaHubLazy.value.isRunning)
        if (!hubRunning) return false
        if (deviceSettingsProvider().remoteHosts.isNotEmpty()) return true
        val convs = conversationsProvider()
        return convs.current.backend != Backends.LOCAL ||
            convs.parkedConversations.any { it.backend != Backends.LOCAL }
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
        releaseIdleBrowser()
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
            platformProvider().turnEvents.activityChanged()
            return
        }
        // 已在锁屏息屏静默态（如锁屏通知短暂亮屏后再次熄屏、全程未解锁）：不重开宽限期也不重置已有宽限计时
        if (silentState) {
            platformProvider().turnEvents.activityChanged()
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
        platformProvider().turnEvents.activityChanged()
    }

    private fun handleScreenOnOrUnlocked(isUserPresent: Boolean) {
        if (!isUserPresent && !isUiInteractive(screenInteractive = true)) {
            return
        }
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

    private fun buildHubInitConfig(): HubInitConfig {
        val localSpec = settings.env?.let(::buildLocalEnvSpec)
        val phoneSpec =
            hubBridge?.currentPhoneConfig() ?: HubPhoneBridge.phoneConfigFor(settings.phoneTools)
        return HubInitConfig(
            dir = hubDir.path,
            device = deviceName,
            lang = UiLanguage.current,
            assetsDir = HubAssets.extract(app).path,
            localEnv = localSpec,
            sharedFolders = sharedFolderSpecs(),
            timeZone = TimeZone.getDefault().id,
            trackRunning = true,
            away = !conversationsProvider().foreground,
            silent = !isUiInteractive(),
            phoneConfig = phoneSpec,
        )
    }

    private fun registerScreenOffReceiver() {
        if (screenOffReceiver != null) return
        val receiver =
            object : BroadcastReceiver() {
                override fun onReceive(context: Context, intent: Intent) {
                    when (intent.action) {
                        Intent.ACTION_SCREEN_OFF -> handleScreenOff()
                        Intent.ACTION_SCREEN_ON -> handleScreenOnOrUnlocked(isUserPresent = false)
                        Intent.ACTION_USER_PRESENT -> handleScreenOnOrUnlocked(isUserPresent = true)
                    }
                }
            }
        val filter =
            IntentFilter().apply {
                addAction(Intent.ACTION_SCREEN_OFF)
                addAction(Intent.ACTION_SCREEN_ON)
                addAction(Intent.ACTION_USER_PRESENT)
            }
        app.registerReceiver(receiver, filter, Context.RECEIVER_NOT_EXPORTED)
        screenOffReceiver = receiver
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
                    onActivitiesChanged()
                }

                override fun onActivityCreated(activity: Activity, savedInstanceState: Bundle?) =
                    Unit

                // 解锁回到 Zeta 时只有这里能知道已越过锁屏（见 hasResumedMainActivity）；平常切回已在 onActivitiesChanged 报过
                override fun onActivityResumed(activity: Activity) {
                    val wasInteractive = isUiInteractive()
                    resumedActivities.add(activity)
                    if (!wasInteractive && isUiInteractive()) {
                        handleScreenOnOrUnlocked(isUserPresent = true)
                    }
                }

                override fun onActivityPaused(activity: Activity) {
                    resumedActivities.remove(activity)
                }

                override fun onActivitySaveInstanceState(activity: Activity, outState: Bundle) =
                    Unit
            },
        )
    }

    private fun watchNetwork() {
        val connectivity = app.getSystemService(ConnectivityManager::class.java) ?: return
        runCatching {
            connectivity.registerDefaultNetworkCallback(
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

                    override fun onLost(network: Network) {
                        change.lost(network)
                        DiagLog.info(DiagTopic.App, "默认网络断开（$network）")
                    }
                },
            )
        }
    }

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
