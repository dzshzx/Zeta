package com.dzshzx.zeta.core

import android.app.Application
import com.dzshzx.zeta.core.hub.HubBridge
import com.dzshzx.zeta.core.hub.HubTransport
import com.dzshzx.zeta.core.hub.ZetaHubClient
import com.dzshzx.zeta.core.ssh.ImportedKeyStore
import com.dzshzx.zeta.core.ssh.SshKey
import com.dzshzx.zeta.i18n.Strings
import java.io.File

/**
 * 应用启动处的纯模块装配容器：只持有并装配各自独立的深度模块（[deviceSettings]、[conversations]、
 * [sessionList]、[drafts]、[prompts]、[accounts]、[platform]、[host]、[bridge]），不提供任何薄转发门面方法。
 *
 * 界面、服务、广播接收器与单测均按需直接取用自己真正依赖的单个模块。
 */
class ZetaRuntime
internal constructor(
    val context: Application,
    keyFactory: () -> SshKey = HubHost.zetaKey(context),
    keyStore: ImportedKeyStore = HubHost.importedKeys(context),
    attachHubBridge: Boolean = true,
    startAndroidServices: Boolean = true,
    transportOverride: HubTransport? = null,
    hubProgram: () -> File = {
        ZetaHubClient.selectBinary(File(context.applicationInfo.nativeLibraryDir.orEmpty()))
    },
    turnEventsOverride: TurnEvents? = null,
    phoneRegistryOverride: PhoneRegistry? = null,
    focusCoordinator: FocusCoordinator = FocusCoordinator(),
) {
    /** Zeta 本机设置（全进程一份）。 */
    val settings: Settings = Settings.of(context)

    /** 各对话未发出的输入草稿。 */
    val drafts: ComposerDrafts = ComposerDrafts()

    /** 常用指令存取入口。 */
    val prompts: SavedPromptStore = SavedPromptStore { host.hubBridge }

    /** Android 运行期宿主：`zeta-hub` 子进程、统一中枢桥、SSH 代理与系统监听。 */
    val host: HubHost =
        HubHost(
            app = context,
            settings = settings,
            deviceSettingsProvider = { deviceSettings },
            conversationsProvider = { conversations },
            sessionListProvider = { sessionList },
            draftsProvider = { drafts },
            accountsProvider = { accounts },
            platformProvider = { platform },
            keyFactory = keyFactory,
            keyStore = keyStore,
            hubProgram = hubProgram,
            attachHubBridge = attachHubBridge,
            startAndroidServices = startAndroidServices,
            transportOverride = transportOverride,
        )

    init {
        host.initDiagnostics()
    }

    /** 独立 Android 平台协调模块（本机 Debian、手机工具、超级岛、定时任务）。 */
    val platform: PlatformCoordinator =
        PlatformCoordinator(
            context = context,
            settings = settings,
            deviceSettingsProvider = { deviceSettings },
            conversationsProvider = { conversations },
            sessionListProvider = { sessionList },
            accountsProvider = { accounts },
            bridgeProvider = { host.hubBridge },
            onEnvironmentReady = { host.onEnvironmentReady() },
            deviceNameProvider = { host.deviceName },
            ensureLocalHelper = {
                host.hubBridge?.sessions?.ensureLocalHelper()
                    ?: Result.failure(IllegalStateException(Strings.sshNoResponse()))
            },
            turnEventsOverride = turnEventsOverride,
            phoneRegistryOverride = phoneRegistryOverride,
            focusCoordinator = focusCoordinator,
        )

    /** 独立设备与设置缓存模块。 */
    val deviceSettings: DeviceSettingsStore =
        DeviceSettingsStore(
            settings = settings,
            deviceNameProvider = { host.deviceName },
            isLocalDebianReady = platform::isLocalDebianReady,
            localHomeProvider = { platform.localHome },
            localEnvDefaultCwdProvider = { platform.localEnvDefaultCwd },
            bridgeProvider = { host.hubBridge },
            configCoreProvider = { backend, harness -> accounts.accounts(backend, harness).config },
            onHostWorkingQuery = { conversations.hostWorking(it) },
            onReleaseHost = { conversations.releaseHost(it) },
            onDisconnectHost = ::disconnectHostResources,
            onReconnectHost = { conversations.reconnectHost(it) },
            onCleanupRemovedHosts = ::cleanupRemovedHostResources,
            onRenewBlank = { conversations.renewBlank() },
            onStartNew = { conversations.startNew() },
            onSelectCurrentBackendIfUnusable = { id ->
                if (!deviceSettings.usable(conversations.current.backend)) {
                    deviceSettings.selectBackend(id)
                }
            },
            onCurrentBackend = { conversations.current.backend },
            onRelistBackend = { sessionList.listOnly(it) },
            onListAllSessions = { sessionList.listAll() },
            onApplyImportedSessionState = { sort, pins ->
                sort?.let(sessionList::applyHubSort)
                pins?.let(sessionList::replacePinnedKeys)
            },
            onDirectStartedQuery = { host.directStarted },
            onDeleteImportedKeyFromStore = { host.ssh.keyStore.delete(it) },
        )

    /** 侧栏会话列表模块。 */
    val sessionList: SessionList =
        SessionList(
            deviceSettings = deviceSettings,
            currentSessionId = { conversations.current.sessionId },
            onStartNew = { conversations.startNew() },
            onCloseSessions = { conversations.closeSessions(it) },
        )

    /** 独立账号与订阅额度仓库模块。 */
    val accounts: AccountsStore =
        AccountsStore(
            deviceSettings = deviceSettings,
            bridgeProvider = { host.hubBridge },
            canChangeLogin = { backend, harness -> conversations.canChangeLogin(backend, harness) },
            closeIdleConversations = { backend, harness ->
                conversations.closeIdleConversations(backend, harness)
            },
            syncLocalAccountView = ::syncLocalAccountView,
        )

    /** 独立对话管理模块。 */
    val conversations: ConversationStore =
        ConversationStore(
            deviceSettings = deviceSettings,
            bridgeProvider = { host.hubBridge },
            sessionListProvider = { sessionList },
            draftsProvider = { drafts },
            phoneRegistryProvider = { platform.phoneRegistry },
            turnEventsProvider = { platform.turnEvents },
            isEnvironmentWorking = { platform.isEnvironmentWorking },
            overlayFactory = { store, conv, phone ->
                platform.createOverlayFocus(store, conv, phone)
            },
            onForegroundChanged = ::handleForegroundChanged,
            onDropDebianExtra = { accounts.dropDebian() },
        )

    /** 唯一统一中枢桥接实例（当 [attachHubBridge] 为真时就绪）。 */
    val bridge: HubBridge
        get() = host.hubBridge ?: error("HubBridge 尚未装配")

    private fun syncLocalAccountView(harness: String, listed: AccountsState) {
        val local = platform.environment
        listed.relay?.let {
            local.showRelay(harness, it.name, it.baseUrl)
            return
        }
        val current =
            listed.current?.takeIf {
                listed.loggedIn && it.email.isNotBlank() && it.subscription.isNotBlank()
            }
        if (current != null) local.showAccount(harness, current.email, current.plan)
        else local.refreshAccount()
    }

    private fun handleForegroundChanged(foreground: Boolean) {
        if (foreground) sessionList.resume() else sessionList.pause()
        accounts.onForegroundChanged(foreground)
    }

    private fun disconnectHostResources(remote: RemoteHost) {
        conversations.releaseHost(remote.id)
        accounts.disconnectHost(remote.id)
    }

    private fun cleanupRemovedHostResources(ids: Set<String>) {
        conversations.removeHostsNotIn(ids)
        accounts.retainHosts(ids)
        host.hostsRemoved(ids)
    }

    init {
        host.start()
        if (host.hubBridge == null) host.hostsRemoved(deviceSettings.backends.toSet())
    }

    companion object {
        @Volatile private var current: ZetaRuntime? = null
        private val awaiting = LinkedHashSet<(ZetaRuntime) -> Unit>()

        /** 获取本进程唯一装配实例（尚未创建时按应用上下文创建）。 */
        fun get(app: Application): ZetaRuntime =
            current
                ?: synchronized(this) {
                    current
                        ?: ZetaRuntime(app).also { created ->
                            current = created
                            val callbacks = awaiting.toList()
                            awaiting.clear()
                            if (callbacks.isNotEmpty()) {
                                MainLoop.post { callbacks.forEach { it(created) } }
                            }
                        }
                }

        /** 本进程已经装配好时返回它，否则返回 null（不触发创建）。 */
        fun ifCreated(): ZetaRuntime? = current

        /** 本进程已经装配好就立刻执行 [action]，否则等装配完成后在主线程执行；自己不去触发创建。 */
        fun whenCreated(action: (ZetaRuntime) -> Unit) {
            val existing =
                synchronized(this) {
                    val now = current
                    if (now == null) awaiting.add(action)
                    now
                }
            if (existing != null) action(existing)
        }

        /** 测试专用：替换或清空进程级装配单例。 */
        internal fun setForTest(runtime: ZetaRuntime?) {
            synchronized(this) {
                current = runtime
                if (runtime == null) awaiting.clear()
            }
        }
    }
}
