package com.dzshzx.zeta.core

import android.app.Activity
import android.app.Application
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.content.IntentFilter
import android.net.ConnectivityManager
import android.net.Network
import android.os.Build
import android.os.Bundle
import android.util.Log
import android.widget.Toast
import com.dzshzx.zeta.core.diag.DiagLevel
import com.dzshzx.zeta.core.diag.DiagLog
import com.dzshzx.zeta.core.diag.DiagTopic
import com.dzshzx.zeta.core.diag.HubExit
import com.dzshzx.zeta.core.diag.HubExitLog
import com.dzshzx.zeta.core.hub.HubAccountsBridge
import com.dzshzx.zeta.core.hub.HubAssets
import com.dzshzx.zeta.core.hub.HubComposerBridge
import com.dzshzx.zeta.core.hub.HubConfigBridge
import com.dzshzx.zeta.core.hub.HubConversationBridge
import com.dzshzx.zeta.core.hub.HubInitConfig
import com.dzshzx.zeta.core.hub.HubSessionBridge
import com.dzshzx.zeta.core.hub.LocalEnvSpec
import com.dzshzx.zeta.core.hub.PhoneConfigSpec
import com.dzshzx.zeta.core.hub.SharedFolderSpec
import com.dzshzx.zeta.core.hub.ZetaHubClient
import com.dzshzx.zeta.core.hub.ZetaHubProtocol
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
import com.dzshzx.zeta.phone.PhoneTools
import com.dzshzx.zeta.phone.browser.AgentBrowser
import com.dzshzx.zeta.ui.components.ProcessHub
import com.dzshzx.zeta.ui.settings.hubExitCause
import java.io.File
import java.util.TimeZone
import kotlin.concurrent.thread

/** 弹一句不用回应的提示（常规状态与成功提示默认短时，错误或需读完的说明设 [long] 为 true）。 */
fun interface ToastSink {
    operator fun invoke(text: String, long: Boolean)

    operator fun invoke(text: String) = invoke(text, false)
}

/** 手机端统一 Toast 入口：常规状态与成功提示短时，错误或需细读的说明设 [long] 为 true。 */
fun Context.showToast(text: String, long: Boolean = false) {
    Toast.makeText(this, text, if (long) Toast.LENGTH_LONG else Toast.LENGTH_SHORT).show()
}

/**
 * Android 端运行期宿主：管理 `zeta-hub` 子进程及其五类桥接、SSH 代理、设备名、界面前后台与息屏/网络监听， 以及进程级 [ConversationHub] 单例登记。
 */
internal class HubHost(
    private val app: Application,
    private val settings: Settings,
    private val hub: ConversationHub,
    private val keyFactory: () -> SshKey,
    private val keyStore: ImportedKeyStore,
    private val hubProgram: () -> File,
    private val attachHubBridges: Boolean,
) {
    /** `zeta-hub` 状态与配置目录（`files/hub/`）。 */
    val hubDir: File
        get() = File(app.filesDir, HUB_DIR_NAME)

    @Volatile private var sessionBridge: HubSessionBridge? = null
    @Volatile private var conversationBridge: HubConversationBridge? = null
    @Volatile private var accountsBridge: HubAccountsBridge? = null
    @Volatile private var configBridge: HubConfigBridge? = null
    @Volatile private var composerBridge: HubComposerBridge? = null
    private var screenOffReceiver: BroadcastReceiver? = null
    private var started = false

    /** 界面是否在前台；按实例记：界面重建时新旧实例的 onStart/onStop 会交错。 */
    private val startedActivities = HashSet<Activity>()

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

    /**
     * Go 共用中枢子进程客户端（惰性创建）。启动时按最新设置、本机 Debian 环境、共享文件夹、时区与界面语言发 `init`，并按版本戳提取 APK 外部资产目录。
     * 子进程正常运行过后意外退出时客户端结束应用进程（由系统重新拉起），启动即失败时弹提示（[hubStartFailures]）。[hubDir] 下的文件由 `zeta-hub`
     * 统一维护。
     */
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
                sessionBridge?.bindClient(client)
                conversationBridge?.bindClient(client)
                accountsBridge?.bindClient(client)
                configBridge?.bindClient(client)
                composerBridge?.bindClient(client)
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
    fun initDiagnostics() {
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

    /** [ConversationHub] 各字段就绪后启动桥接、前后台/息屏/网络监听与后台入口。 */
    fun start() {
        started = true
        activateHubBridges()
        registerScreenOffReceiver()
        registerLifecycleCallbacks()
        hub.scheduleRunner.onAppStart()
        AccessibilityGuard.start(app)
        watchNetwork()
        hub.phoneHost.start()
    }

    /** 通知运行中的 `zeta-hub` 更新界面语言并重新向核心上报 `core.client`（未运行时跳过）。 */
    fun setLanguage(lang: String) {
        if (zetaHubLazy.isInitialized() && zetaHubLazy.value.isRunning) {
            zetaHubLazy.value.setLang(lang)
        }
    }

    /** 等待已排队的运行期中枢同步任务执行完毕（供测试确定性等待）。 */
    fun flushSync(timeoutMs: Long = 10_000L) {
        sessionBridge?.flush(timeoutMs)
        conversationBridge?.flush(timeoutMs)
        accountsBridge?.flush(timeoutMs)
        configBridge?.flush(timeoutMs)
        composerBridge?.flush(timeoutMs)
    }

    /** 优雅关闭已创建的 `zeta-hub` 子进程与中枢桥接；尚未创建时不做任何操作。 */
    fun shutdown() {
        screenOffReceiver?.let {
            runCatching { app.unregisterReceiver(it) }
            screenOffReceiver = null
        }
        detachAllBridges(started)
        if (zetaHubLazy.isInitialized()) {
            zetaHubLazy.value.shutdown()
        }
    }

    /** 本机 Debian 环境检查就绪后向已运行的 `zeta-hub` 补报 `local.set_env` 与时区。 */
    fun onLocalEnvironmentReady() {
        val bridge = conversationBridge ?: return
        val env = settings.env ?: return
        bridge.syncLocalEnv(buildLocalEnvSpec(env))
        bridge.syncTimeZone(TimeZone.getDefault().id)
    }

    /** 远程主机清单变了：已经删掉的主机（不在 [ids] 里）名下的定时任务和通知触发规则一起删。 */
    fun hostsRemoved(ids: Set<String>) {
        ScheduleStore.update(app) { list -> list.filter { it.backend in ids } }
        NotifyRuleStore.update(app) { list -> list.filter { it.backend in ids } }
    }

    private fun sharedFolderSpecs() =
        SharedFolders.current.map { SharedFolderSpec(it.name, it.source) }

    private fun activateHubBridges() {
        if (!attachHubBridges) return
        val bridge = HubSessionBridge(hub, hub.sessionList) { zetaHub }
        sessionBridge = bridge
        val acctBridge = HubAccountsBridge(hub) { zetaHub }
        accountsBridge = acctBridge
        val cfgBridge = HubConfigBridge(hub) { zetaHub }
        configBridge = cfgBridge
        val compBridge =
            HubComposerBridge(
                drafts = hub.drafts,
                tempUploadDir = File(app.cacheDir, "hub-uploads"),
            ) {
                zetaHub
            }
        composerBridge = compBridge
        val convBridge =
            HubConversationBridge(hub, { zetaHub }) {
                configBridge?.flushPendingWrites(10_000L)
                sessionBridge?.flushPendingWrites(10_000L)
            }
        conversationBridge = convBridge
        if (zetaHubLazy.isInitialized()) {
            val client = zetaHubLazy.value
            bridge.bindClient(client)
            acctBridge.bindClient(client)
            cfgBridge.bindClient(client)
            compBridge.bindClient(client)
            convBridge.bindClient(client)
        }
        hub.sessionList.attachHubBridge(bridge)
        hub.attachDeviceBridge(bridge)
        hub.attachAccountsBridge(acctBridge)
        hub.attachConfigBridge(cfgBridge)
        hub.attachComposerBridge(compBridge)
        hub.attachConversationBridge(convBridge)
    }

    private fun syncConversationRuntimeConfig(changedKeys: Set<String>) {
        val bridge = conversationBridge ?: return
        if ("phoneTools" in changedKeys) bridge.syncPhoneConfig()
        if ("sharedFolders" in changedKeys) {
            bridge.syncSharedFolders(sharedFolderSpecs())
        }
        if ("localEnv" in changedKeys) {
            val env = settings.env
            if (env == null) bridge.clearLocalEnv() else bridge.syncLocalEnv(buildLocalEnvSpec(env))
        }
    }

    private fun detachAllBridges(attached: Boolean) {
        composerBridge
            ?.also { composerBridge = null }
            ?.let { if (attached) hub.detachComposerBridge() else it.close() }
        conversationBridge
            ?.also { conversationBridge = null }
            ?.let { if (attached) hub.detachConversationBridge() else it.close() }
        sessionBridge
            ?.also { sessionBridge = null }
            ?.let {
                if (attached) {
                    hub.detachDeviceBridge()
                    hub.sessionList.detachHubBridge()
                } else {
                    it.close()
                }
            }
        accountsBridge
            ?.also { accountsBridge = null }
            ?.let { if (attached) hub.detachAccountsBridge() else it.close() }
        configBridge
            ?.also { configBridge = null }
            ?.let { if (attached) hub.detachConfigBridge() else it.close() }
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

    private fun buildHubInitConfig(): HubInitConfig {
        val localSpec = settings.env?.let(::buildLocalEnvSpec)
        val phoneSpec =
            conversationBridge?.currentPhoneConfig()
                ?: PhoneConfigSpec(
                    phone = true,
                    mcpConfig =
                        if (settings.phoneTools)
                            runCatching { ZetaHubProtocol.parseObject(PhoneTools.MCP_CONFIG) }
                                .getOrNull()
                        else null,
                )
        return HubInitConfig(
            dir = hubDir.path,
            device = deviceName,
            lang = UiLanguage.current,
            assetsDir = HubAssets.extract(app).path,
            localEnv = localSpec,
            sharedFolders = sharedFolderSpecs(),
            timeZone = TimeZone.getDefault().id,
            trackRunning = true,
            away = !hub.foreground,
            phoneConfig = phoneSpec,
        )
    }

    private fun registerScreenOffReceiver() {
        if (screenOffReceiver != null) return
        val receiver =
            object : BroadcastReceiver() {
                override fun onReceive(context: Context, intent: Intent) {
                    if (intent.action != Intent.ACTION_SCREEN_OFF) return
                    hub.phoneHost.sleepIdleScreens()
                    val anyBusy =
                        hub.liveConversations.any { it.active && !it.offline } ||
                            hub.phoneHost.phoneCallRunning()
                    if (!anyBusy) AgentBrowser.releaseIfIdleNow()
                }
            }
        app.registerReceiver(
            receiver,
            IntentFilter(Intent.ACTION_SCREEN_OFF),
            Context.RECEIVER_NOT_EXPORTED,
        )
        screenOffReceiver = receiver
    }

    private fun registerLifecycleCallbacks() {
        app.registerActivityLifecycleCallbacks(
            object : Application.ActivityLifecycleCallbacks {
                override fun onActivityStarted(activity: Activity) {
                    startedActivities.add(activity)
                    hub.foreground = true
                }

                override fun onActivityStopped(activity: Activity) {
                    startedActivities.remove(activity)
                    hub.foreground = startedActivities.isNotEmpty()
                }

                override fun onActivityDestroyed(activity: Activity) {
                    startedActivities.remove(activity)
                    hub.foreground = startedActivities.isNotEmpty()
                }

                override fun onActivityCreated(activity: Activity, savedInstanceState: Bundle?) =
                    Unit

                override fun onActivityResumed(activity: Activity) = Unit

                override fun onActivityPaused(activity: Activity) = Unit

                override fun onActivitySaveInstanceState(activity: Activity, outState: Bundle) =
                    Unit
            },
        )
    }

    /**
     * 手机换了网络或断网恢复（如 Wi-Fi 与移动数据切换、开关飞行模式）：通知已运行的 `zeta-hub` 统一断开全部远程连接 （直连 SSH 与经 Debian 的 OpenSSH
     * 主连接都归中枢管理）并立即唤醒重连退避，不等保活包超时。
     */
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

    /** 通知已运行的 `zeta-hub` 断开所有远程连接并唤醒退避（网络切换或恢复时调用，不因此惰性拉起子进程）。 */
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
                    // 公钥那一行也放进应用的私有目录：设备测试（和用 adb 的人）从这里取，不用开设置页
                    runCatching {
                        File(app.filesDir, PUBLIC_KEY_FILE).writeText(key.authorizedKey + "\n")
                    }
                }
        }

        /** 加密落盘的导入密钥库（`files/ssh_keys/`）。 */
        fun importedKeys(app: Application): ImportedKeyStore =
            AndroidSshKeyStore(File(app.filesDir, AndroidSshKeyStore.DIR_NAME))

        /** 本进程的那个 hub，登记在 [ProcessHub]（界面的 LocalHub 也从那里取）。 */
        fun hub(app: Application): ConversationHub =
            ProcessHub.current
                ?: synchronized(this) {
                    ProcessHub.current
                        ?: ConversationHub(app).also {
                            ProcessHub.current = it
                            val actions = awaitingHub.toList()
                            awaitingHub.clear()
                            if (actions.isNotEmpty()) MainLoop.post { actions.forEach { it() } }
                        }
                }

        /** 等着本进程的 hub 建出来再做的事（[whenHubCreated]），同一个只记一次。持本对象的锁读写。 */
        private val awaitingHub = LinkedHashSet<() -> Unit>()

        /** 本进程的 hub 已经有了就马上做 [action]，还没有就等它建出来后在主线程上做；自己不去建它。在主线程上调用。 */
        fun whenHubCreated(action: () -> Unit) {
            synchronized(this) {
                if (ProcessHub.current == null) {
                    awaitingHub.add(action)
                    return
                }
            }
            action()
        }
    }
}
