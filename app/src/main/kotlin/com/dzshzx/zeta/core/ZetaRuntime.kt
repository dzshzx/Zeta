package com.dzshzx.zeta.core

import android.app.Application
import com.dzshzx.zeta.core.hub.HubBridge
import com.dzshzx.zeta.core.hub.HubTransport
import com.dzshzx.zeta.core.hub.ZetaHubClient
import com.dzshzx.zeta.core.notify.NotifyRuleStore
import com.dzshzx.zeta.core.schedule.ScheduleStore
import com.dzshzx.zeta.core.ssh.ImportedKeyStore
import com.dzshzx.zeta.core.ssh.SshKey
import java.io.File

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

    /** 定时任务清单（由本 runtime 持有，测试隔离不串扰）。 */
    internal val schedules: ScheduleStore = ScheduleStore()

    /** 通知触发规则清单（由本 runtime 持有，测试隔离不串扰）。 */
    internal val notifyRules: NotifyRuleStore = NotifyRuleStore()

    /** 思维链展开懒翻译的长生命周期有界 LRU 缓存与单飞请求控制器。 */
    val thinkingTranslations: ThinkingTranslationStore = ThinkingTranslationStore()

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
            schedules = schedules,
            notifyRules = notifyRules,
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

    /** 手机工具后台保活控制器（供界面读写临时在线模式）。 */
    val keepAlive: PhoneKeepAliveController
        get() = host.keepAlive

    /** 独立 Android 平台协调模块（手机工具、超级岛、定时任务）。 */
    val platform: PlatformCoordinator =
        PlatformCoordinator(
            context = context,
            settings = settings,
            deviceSettingsProvider = { deviceSettings },
            conversationsProvider = { conversations },
            sessionListProvider = { sessionList },
            bridgeProvider = { host.hubBridge },
            schedules = schedules,
            notifyRules = notifyRules,
            turnEventsOverride = turnEventsOverride,
            phoneRegistryOverride = phoneRegistryOverride,
            focusCoordinator = focusCoordinator,
            phoneKeepAliveProvider = { host.keepAlive.isActive },
        )

    /** 独立设备与设置缓存模块。 */
    val deviceSettings: DeviceSettingsStore =
        DeviceSettingsStore(
            settings = settings,
            bridgeProvider = { host.hubBridge },
            configCoreProvider = { backend, harness -> accounts.accounts(backend, harness).config },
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
            onApplyImportedSessionState = { pins ->
                pins?.let(sessionList::replacePinnedKeys)
            },
            onDirectStartedQuery = { host.directStarted },
            onDeleteImportedKeyFromStore = { host.ssh.keyStore.delete(it) },
            onCoreSettingsChanged = { backend, cs ->
                thinkingTranslations.reconcileHostSettings(backend, cs)
            },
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
            overlayFactory = { store, conv, phone ->
                platform.createOverlayFocus(store, conv, phone)
            },
            onForegroundChanged = ::handleForegroundChanged,
        )

    /** 唯一统一中枢桥接实例（当 [attachHubBridge] 为真时就绪）。 */
    val bridge: HubBridge
        get() = host.hubBridge ?: error("HubBridge 尚未装配")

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
        thinkingTranslations.retainBackends(ids)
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

        internal fun setForTest(runtime: ZetaRuntime?) {
            synchronized(this) {
                current = runtime
                if (runtime == null) awaiting.clear()
            }
        }
    }
}
