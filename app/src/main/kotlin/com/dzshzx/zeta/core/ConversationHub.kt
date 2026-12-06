package com.dzshzx.zeta.core

import android.app.Application
import com.dzshzx.zeta.core.claude.ClaudeDefaults
import com.dzshzx.zeta.core.hub.AccountsHubBridge
import com.dzshzx.zeta.core.hub.AddedHost
import com.dzshzx.zeta.core.hub.ComposerHubBridge
import com.dzshzx.zeta.core.hub.ConfigHubBridge
import com.dzshzx.zeta.core.hub.ConversationHubBridge
import com.dzshzx.zeta.core.hub.DeviceCheckResult
import com.dzshzx.zeta.core.hub.DeviceHubBridge
import com.dzshzx.zeta.core.hub.HubBridge
import com.dzshzx.zeta.core.hub.HubClaudeLocal
import com.dzshzx.zeta.core.hub.HubDevicesPatch
import com.dzshzx.zeta.core.hub.HubModelChoices
import com.dzshzx.zeta.core.hub.HubPrefs
import com.dzshzx.zeta.core.hub.RemoteCwdCheck
import com.dzshzx.zeta.core.hub.RemoteDirPickerMode
import com.dzshzx.zeta.core.hub.RemoteDirPickerSnapshot
import com.dzshzx.zeta.core.hub.ZetaHubClient
import com.dzshzx.zeta.core.schedule.ScheduleRunner
import com.dzshzx.zeta.core.ssh.ImportedKeyStore
import com.dzshzx.zeta.core.ssh.SshBridge
import com.dzshzx.zeta.core.ssh.SshKey
import com.dzshzx.zeta.i18n.Strings
import java.io.File

/**
 * 应用级过渡装配门面：持有三个独立深度模块——[platform]（Android 平台协调）、[deviceSettings]（设备与设置缓存）、
 * [conversations]（对话管理）——以及 [sessionList]、[drafts]、[prompts]、[host]，为既有界面与测试提供薄转发，待下一步拆散迁离后移除。
 */
class ConversationHub
internal constructor(
    val context: Application,
    keyFactory: () -> SshKey = HubHost.zetaKey(context),
    keyStore: ImportedKeyStore = HubHost.importedKeys(context),
    attachHubBridges: Boolean = true,
    hubProgram: () -> File = {
        ZetaHubClient.selectBinary(File(context.applicationInfo.nativeLibraryDir.orEmpty()))
    },
    turnEventsOverride: TurnEvents? = null,
    phoneRegistryOverride: PhoneRegistry? = null,
    focusCoordinator: FocusCoordinator = FocusCoordinator(),
) {
    /** Zeta 自己的设置（全进程一份，界面也读写同一份）。 */
    val settings: Settings = Settings.of(context)

    /** Android 运行期宿主：`zeta-hub` 子进程、统一中枢桥、SSH 代理与网络/生命周期监听。 */
    internal val host =
        HubHost(context, settings, this, keyFactory, keyStore, hubProgram, attachHubBridges)

    init {
        host.initDiagnostics()
    }

    /** 独立 Android 平台协调模块（Debian、手机工具、超级岛、定时任务）。 */
    val platform: PlatformCoordinator =
        PlatformCoordinator(
            context = context,
            settings = settings,
            hub = this,
            deviceNameProvider = { host.deviceName },
            needsDebian = { deviceSettings.needsDebian(it) },
            unavailableReason = { deviceSettings.unavailableReason(it) },
            ensureLocalHelper = {
                deviceBridge?.ensureLocalHelper()
                    ?: Result.failure(IllegalStateException(Strings.sshNoResponse()))
            },
            turnEventsOverride = turnEventsOverride,
            phoneRegistryOverride = phoneRegistryOverride,
            focusCoordinator = focusCoordinator,
        )

    /** 独立设备与设置缓存模块（统一单一写代次与类型化备份导入）。 */
    val deviceSettings: DeviceSettingsStore =
        DeviceSettingsStore(
            settings = settings,
            deviceNameProvider = { host.deviceName },
            isLocalDebianReady = platform::isLocalDebianReady,
            localHomeProvider = { platform.localHome },
            localEnvDefaultCwdProvider = { platform.localEnvDefaultCwd },
            deviceBridgeProvider = { deviceBridge },
            configBridgeProvider = { configBridge },
            configCoreProvider = { backend, harness -> accounts(backend, harness).config },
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
            onDirectStartedQuery = { directStarted },
            onDeleteImportedKeyFromStore = { ssh.keyStore.delete(it) },
        )

    /** 各对话没发出的输入草稿，按会话号保管并由共用中枢落盘。 */
    val drafts = ComposerDrafts()

    /** 侧栏的会话列表。 */
    val sessionList = SessionList(this)

    /** 常用指令（聊天页输入框左边的“+”里），经 [composerBridge] 持久化到共用中枢。 */
    val prompts: SavedPromptStore = SavedPromptStore { composerBridge }

    private val quotas = HashMap<DeviceHarnessKey, QuotaService>()
    private val accountServices = HashMap<DeviceHarnessKey, AccountService>()

    /** Go 共用中枢桥接槽位（生产环境全部指向同一个合并后的 [HubBridge]，测试仍可分别挂载）。 */
    @Volatile
    var conversationBridge: ConversationHubBridge? = null
        private set

    @Volatile
    internal var deviceBridge: DeviceHubBridge? = null
        private set

    @Volatile
    internal var accountsBridge: AccountsHubBridge? = null
        private set

    @Volatile
    internal var configBridge: ConfigHubBridge? = null
        private set

    @Volatile
    internal var composerBridge: ComposerHubBridge? = null
        private set

    /** 独立对话管理模块（唯一前台对话、停放列表、后台运行观察者与生命周期编排）。 */
    val conversations: ConversationStore =
        ConversationStore(
            hub = this,
            deviceSettings = deviceSettings,
            platform = platform,
            bridgeProvider = { conversationBridge },
            sessionListProvider = { sessionList },
            onForegroundChanged = ::handleForegroundChanged,
            onDropDebianExtra = {
                accountServices.keys.removeAll { deviceSettings.needsDebian(it.backend) }
            },
        )

    /** 已经在界面起来时读过 Zeta 直连的主机（[onUiStarted]）。 */
    private var directStarted = false

    // ---- 平台与宿主薄转 ----

    val filesDir: File
        get() = platform.filesDir

    val deviceName: String
        get() = platform.deviceName

    val hubDir: File
        get() = host.hubDir

    val zetaHub: ZetaHubClient
        get() = host.zetaHub

    val ssh: SshBridge
        get() = host.ssh

    val environment: EnvController
        get() = platform.environment

    internal val phoneHost: PhoneHost
        get() = platform.phoneHost

    internal val phoneRegistry: PhoneRegistry
        get() = platform.phoneRegistry

    val alerts: TurnAlerts
        get() = platform.alerts

    val scheduleRunner: ScheduleRunner
        get() = platform.scheduleRunner

    internal val bridgeFoci: List<BridgeFocus>
        get() = platform.bridgeFoci

    fun toast(text: String, long: Boolean = false) = platform.toast(text, long)

    fun sharedFile(uri: String): PickedFile = platform.sharedFile(uri)

    fun unattendedName(conversation: Conversation): String? = platform.unattendedName(conversation)

    fun setHubLanguage(lang: String) = host.setLanguage(lang)

    internal fun flushHubSync(timeoutMs: Long = 10_000L) = host.flushSync(timeoutMs)

    fun shutdownHub() = host.shutdown()

    fun shell(backend: String): LinuxShell? = platform.shell(backend)

    fun whenLocalChecked(backend: String, action: () -> Unit): Boolean =
        platform.whenLocalChecked(backend, action)

    fun helper(
        subcommand: String,
        arguments: List<String> = emptyList(),
        timeoutMs: Long = 30_000,
        backend: String = Backends.LOCAL,
    ): HelperResult = platform.helper(subcommand, arguments, timeoutMs, backend)

    // ---- 中枢桥接挂载（统一入口 + 过渡独立入口） ----

    /** 一次性将合并后的统一 [HubBridge] 挂载到全部过渡桥位。 */
    internal fun attachHubBridge(bridge: HubBridge) {
        sessionList.attachHubBridge(bridge)
        attachDeviceBridge(bridge)
        attachAccountsBridge(bridge)
        attachConfigBridge(bridge)
        attachComposerBridge(bridge)
        attachConversationBridge(bridge)
    }

    /** 一次性卸载全部中枢桥位（幂等关闭共享的 [HubBridge]）。 */
    internal fun detachHubBridge() {
        detachComposerBridge()
        detachConversationBridge()
        detachDeviceBridge()
        sessionList.detachHubBridge()
        detachAccountsBridge()
        detachConfigBridge()
    }

    fun attachConversationBridge(bridge: ConversationHubBridge) {
        val previous = conversationBridge
        conversationBridge = bridge
        if (previous != null && previous !== bridge) closeIfUnused(previous, previous::close)
    }

    fun detachConversationBridge() {
        val previous = conversationBridge ?: return
        conversationBridge = null
        closeIfUnused(previous, previous::close)
    }

    fun attachDeviceBridge(bridge: DeviceHubBridge) {
        val previous = deviceBridge
        deviceBridge = bridge
        deviceSettings.devicesSynced = false
        if (previous != null && previous !== bridge) closeIfUnused(previous, previous::close)
    }

    fun detachDeviceBridge() {
        val previous = deviceBridge ?: return
        deviceBridge = null
        deviceSettings.devicesSynced = false
        closeIfUnused(previous, previous::close)
    }

    fun attachAccountsBridge(bridge: AccountsHubBridge) {
        val previous = accountsBridge
        accountsBridge = bridge
        bridge.setForeground(conversations.foreground)
        if (previous != null && previous !== bridge) closeIfUnused(previous, previous::close)
    }

    fun detachAccountsBridge() {
        val previous = accountsBridge ?: return
        accountsBridge = null
        closeIfUnused(previous, previous::close)
    }

    fun attachConfigBridge(bridge: ConfigHubBridge) {
        val previous = configBridge
        configBridge = bridge
        deviceSettings.prefsSynced = false
        if (previous != null && previous !== bridge) closeIfUnused(previous, previous::close)
    }

    fun detachConfigBridge() {
        val previous = configBridge ?: return
        configBridge = null
        deviceSettings.prefsSynced = false
        closeIfUnused(previous, previous::close)
    }

    fun attachComposerBridge(bridge: ComposerHubBridge) {
        val previous = composerBridge
        composerBridge = bridge
        drafts.attachHubBridge(bridge)
        if (previous != null && previous !== bridge) closeIfUnused(previous, previous::close)
    }

    fun detachComposerBridge() {
        val previous = composerBridge ?: return
        composerBridge = null
        drafts.detachHubBridge()
        closeIfUnused(previous, previous::close)
    }

    internal fun closeIfUnused(candidate: Any, closeAction: () -> Unit) {
        val stillAttached =
            conversationBridge === candidate ||
                deviceBridge === candidate ||
                accountsBridge === candidate ||
                configBridge === candidate ||
                composerBridge === candidate ||
                sessionList.bridge === candidate
        if (!stillAttached) closeAction()
    }

    // ---- 设备与设置薄转 ----

    val devicesSynced: Boolean
        get() = deviceSettings.devicesSynced

    val prefsSynced: Boolean
        get() = deviceSettings.prefsSynced

    val remoteHosts: List<RemoteHost>
        get() = deviceSettings.remoteHosts

    val darkTheme: Boolean?
        get() = deviceSettings.darkTheme

    val autoLoadRemoteImages: Boolean
        get() = deviceSettings.autoLoadRemoteImages

    val autoUpdateCheck: Boolean
        get() = deviceSettings.autoUpdateCheck

    val updateCheckedAt: Long
        get() = deviceSettings.updateCheckedAt

    val updateNotified: Int
        get() = deviceSettings.updateNotified

    fun setDarkTheme(dark: Boolean?) = deviceSettings.setDarkTheme(dark)

    fun setAutoLoadRemoteImages(enabled: Boolean) = deviceSettings.setAutoLoadRemoteImages(enabled)

    fun setAutoUpdateCheck(enabled: Boolean) = deviceSettings.setAutoUpdateCheck(enabled)

    fun setUpdateCheckedAt(at: Long) = deviceSettings.setUpdateCheckedAt(at)

    fun setUpdateNotified(versionCode: Int) = deviceSettings.setUpdateNotified(versionCode)

    internal fun applyHubPrefs(prefs: HubPrefs, expectedGen: Long? = null) =
        deviceSettings.applyHubPrefs(prefs, expectedGen)

    fun claudeLocal(backend: String): HubClaudeLocal = deviceSettings.claudeLocal(backend)

    fun setLocalClaude(
        backend: String,
        autoCompact: Boolean? = null,
        compactPercent: Int? = null,
        clearCompactPercent: Boolean = false,
        autoTitle: Boolean? = null,
        harness: String? = null,
    ) =
        deviceSettings.setLocalClaude(
            backend,
            autoCompact,
            compactPercent,
            clearCompactPercent,
            autoTitle,
            harness,
        )

    internal fun applyHubClaudeLocal(
        backend: String,
        local: HubClaudeLocal,
        expectedGen: Long? = null,
    ) = deviceSettings.applyHubClaudeLocal(backend, local, expectedGen)

    fun defaultHarness(backend: String): String = deviceSettings.defaultHarness(backend)

    fun setDefaultHarness(backend: String, harness: String) =
        deviceSettings.setDefaultHarness(backend, harness)

    fun setDefaultHarnessIfUnset(backend: String, harness: String) =
        deviceSettings.setDefaultHarnessIfUnset(backend, harness)

    /** 强类型备份导入同步入口。 */
    internal fun applyImportedHubState(imported: HubImportedSettings) =
        deviceSettings.applyImported(imported)

    /** 过渡兼容：把设置备份产出的键表转为强类型 [HubImportedSettings] 后交由 [deviceSettings] 同步。 */
    internal fun applyImportedHubState(writes: Map<String, Any?>) =
        deviceSettings.applyImported(HubImportedSettings.fromWrites(writes))

    val backend: String
        get() = deviceSettings.backend

    val allHosts: Boolean
        get() = deviceSettings.allHosts

    val listedBackends: List<String>
        get() = deviceSettings.listedBackends

    val backends: List<String>
        get() = deviceSettings.backends

    fun remoteHost(id: String): RemoteHost? = deviceSettings.remoteHost(id)

    internal fun needsDebian(backend: String): Boolean = deviceSettings.needsDebian(backend)

    fun usable(backend: String): Boolean = deviceSettings.usable(backend)

    fun unavailableReason(backend: String): String = deviceSettings.unavailableReason(backend)

    fun unavailable(backend: String): String? = deviceSettings.unavailable(backend)

    val defaultVia: RemoteHost.Via
        get() = deviceSettings.defaultVia

    fun addRemoteHost(
        target: String,
        via: RemoteHost.Via,
        probe: RemoteHosts.Probe.Ok,
    ): Result<AddedHost> = deviceSettings.addRemoteHost(target, via, probe)

    fun onRemoteHostAdded(added: AddedHost) = deviceSettings.onRemoteHostAdded(added)

    fun removeRemoteHost(id: String) = deviceSettings.removeRemoteHost(id)

    fun changeViaRemote(
        id: String,
        via: RemoteHost.Via,
        target: String,
        hostKey: String?,
        key: String? = null,
    ): Result<Unit> = deviceSettings.changeViaRemote(id, via, target, hostKey, key)

    fun applyViaChanged(
        id: String,
        via: RemoteHost.Via,
        target: String,
        hostKey: String?,
        key: String? = null,
    ): Boolean = deviceSettings.applyViaChanged(id, via, target, hostKey, key)

    fun trustHostKey(id: String, hostKey: String) = deviceSettings.trustHostKey(id, hostKey)

    fun setHostKey(id: String, key: String?) = deviceSettings.setHostKey(id, key)

    fun hostsUsingKey(keyId: String): List<RemoteHost> = deviceSettings.hostsUsingKey(keyId)

    fun deleteImportedKey(keyId: String) = deviceSettings.deleteImportedKey(keyId)

    fun checkRemoteHost(id: String): DeviceCheckResult = deviceSettings.checkRemoteHost(id)

    fun openDirPicker(
        id: String,
        mode: RemoteDirPickerMode,
        current: String = "",
    ): Result<RemoteDirPickerSnapshot> = deviceSettings.openDirPicker(id, mode, current)

    fun goDirPicker(
        pickerId: String,
        action: String = "",
        path: String = "",
        name: String = "",
        input: String? = null,
    ): Result<RemoteDirPickerSnapshot> =
        deviceSettings.goDirPicker(pickerId, action, path, name, input)

    fun confirmDirPicker(pickerId: String, input: String? = null): Result<RemoteDirPickerSnapshot> =
        deviceSettings.confirmDirPicker(pickerId, input)

    fun closeDirPicker(pickerId: String) = deviceSettings.closeDirPicker(pickerId)

    fun checkRemoteCwd(id: String, path: String): Result<RemoteCwdCheck> =
        deviceSettings.checkRemoteCwd(id, path)

    fun probeRemote(
        target: String,
        via: RemoteHost.Via,
        expectedHostKey: String? = null,
        key: String? = null,
    ): RemoteHosts.Probe = ssh.probe(target, via, expectedHostKey, key)

    fun home(backend: String): String? = deviceSettings.home(backend)

    fun backendName(backend: String): String = deviceSettings.backendName(backend)

    fun originalName(backend: String): String = deviceSettings.originalName(backend)

    fun customName(backend: String): String? = deviceSettings.customName(backend)

    fun rename(backend: String, name: String?) = deviceSettings.rename(backend, name)

    fun defaultCwd(backend: String): String = deviceSettings.defaultCwd(backend)

    fun setDefaultCwd(backend: String, path: String) = deviceSettings.setDefaultCwd(backend, path)

    fun applyDefaultCwdLocally(backend: String, path: String) =
        deviceSettings.applyDefaultCwdLocally(backend, path)

    fun claudeDefaults(backend: String, harness: String = Harnesses.DEFAULT): ClaudeDefaults? =
        deviceSettings.claudeDefaults(backend, harness)

    fun defaultPermissionMode(backend: String, harness: String = Harnesses.DEFAULT): String? =
        deviceSettings.defaultPermissionMode(backend, harness)

    fun updateClaudeDefaults(
        backend: String,
        defaults: ClaudeDefaults,
        harness: String = Harnesses.DEFAULT,
    ) = deviceSettings.updateClaudeDefaults(backend, defaults, harness)

    fun refreshClaudeDefaults(
        backend: String,
        harness: String = defaultHarness(backend),
    ) = deviceSettings.refreshClaudeDefaults(backend, harness)

    fun setConnected(id: String, connected: Boolean) = deviceSettings.setConnected(id, connected)

    fun modelEpoch(backend: String, harness: String = Harnesses.DEFAULT): Any =
        deviceSettings.modelEpoch(backend, harness)

    fun isCurrentModelEpoch(
        backend: String,
        epoch: Any?,
        harness: String = Harnesses.DEFAULT,
    ): Boolean = deviceSettings.isCurrentModelEpoch(backend, epoch, harness)

    fun modelChoices(backend: String, harness: String = Harnesses.DEFAULT): HubModelChoices =
        deviceSettings.modelChoices(backend, harness)

    fun updateModelChoices(
        backend: String,
        choices: HubModelChoices,
        harness: String = Harnesses.DEFAULT,
    ) = deviceSettings.updateModelChoices(backend, choices, harness)

    fun modelChoiceSelectable(
        backend: String,
        value: String?,
        harness: String = Harnesses.DEFAULT,
    ): Boolean = deviceSettings.modelChoiceSelectable(backend, value, harness)

    fun ensureModelChoices(backend: String, harness: String = Harnesses.DEFAULT) =
        deviceSettings.ensureModelChoices(backend, harness)

    fun refreshModelChoices(backend: String, harness: String = Harnesses.DEFAULT) =
        deviceSettings.refreshModelChoices(backend, harness)

    internal fun accountSourceChanged(backend: String, service: AccountService) {
        val key = DeviceHarnessKey(backend, Harnesses.normalize(service.harness))
        if (accountServices[key] === service) deviceSettings.resetModels(backend, service.harness)
    }

    fun selectBackend(backend: String) = deviceSettings.selectBackend(backend)

    fun listOnly(backend: String) = deviceSettings.listOnly(backend)

    fun selectAllHosts() = deviceSettings.selectAllHosts()

    internal fun applyHubDevices(patch: HubDevicesPatch) = deviceSettings.applyHubDevices(patch)

    internal fun updateRemoteHosts(hosts: List<RemoteHost>) =
        deviceSettings.updateRemoteHosts(hosts)

    // ---- 账号与额度服务 ----

    fun quota(backend: String, harness: String = Harnesses.DEFAULT): QuotaService {
        val key = DeviceHarnessKey(backend, Harnesses.normalize(harness))
        return quotas.getOrPut(key) { QuotaService(this, backend, key.harness) }
    }

    fun accounts(backend: String, harness: String = Harnesses.DEFAULT): AccountService {
        val key = DeviceHarnessKey(backend, Harnesses.normalize(harness))
        return accountServices.getOrPut(key) { AccountService(this, backend, key.harness) }
    }

    // ---- 对话管理薄转 ----

    var pendingIntake: Intake?
        get() = conversations.pendingIntake
        set(value) {
            conversations.pendingIntake = value
        }

    var incoming: Intake?
        get() = conversations.incoming
        set(value) {
            conversations.incoming = value
        }

    val current: Conversation
        get() = conversations.current

    var foreground: Boolean
        get() = conversations.foreground
        set(value) {
            conversations.foreground = value
        }

    fun isWatching(conversation: Conversation): Boolean = conversations.isWatching(conversation)

    val liveConversations: List<Conversation>
        get() = conversations.liveConversations

    val parkedConversations: List<Conversation>
        get() = conversations.parkedConversations

    fun hostWorking(id: String): Boolean = conversations.hostWorking(id)

    val conversationsWorking: Boolean
        get() = conversations.conversationsWorking

    fun sessionStatus(sessionId: String): SessionStatus? =
        sessionList.activityOf(sessionId)?.let { core ->
            core.activity?.let { SessionStatus(it, core.tasks) }
        }

    fun isActive(sessionId: String): Boolean = sessionList.activityOf(sessionId)?.active == true

    fun onUiStarted() {
        platform.ensureEnvironmentChecked()
        if (directStarted) return
        directStarted = true
        sessionList.refresh()
        configBridge?.refreshPrefs()
        if (needsDebian(backend)) return
        conversations.renewBlank()
        deviceSettings.refreshClaudeDefaults(backend)
    }

    fun onEnvironmentReady() {
        host.onLocalEnvironmentReady()
        if (needsDebian(backend)) {
            conversations.renewBlank()
            sessionList.refresh()
            deviceSettings.refreshClaudeDefaults(backend)
        }
        conversations.consumePendingOpenOnReady()
    }

    fun renewBlank() = conversations.renewBlank()

    fun startNew(cwd: String? = null) = conversations.startNew(cwd)

    fun endCurrent() = conversations.endCurrent()

    fun dropConversations() = conversations.dropConversations()

    fun closeIdleConversations(backend: String, harness: String? = null): Boolean =
        conversations.closeIdleConversations(backend, harness)

    fun canChangeLogin(backend: String, harness: String? = null): Boolean =
        conversations.canChangeLogin(backend, harness)

    fun open(summary: SessionSummary) = conversations.open(summary)

    fun branch(turnItemId: String) = conversations.branch(turnItemId)

    fun openConversation(key: String) = conversations.openConversation(key)

    fun findConversation(key: String): Conversation? = conversations.findConversation(key)

    fun park(conversation: Conversation) = conversations.park(conversation)

    internal fun unpark(conversation: Conversation) = conversations.unpark(conversation)

    fun runInBackground(
        request: BackgroundRunRequest,
        observer: BackgroundRunObserver? = null,
    ): BackgroundRunHandle? = conversations.runInBackground(request, observer)

    fun endSessions(list: List<SessionSummary>) = conversations.endSessions(list)

    fun closeSessions(ids: Set<String>) = conversations.closeSessions(ids)

    fun sessionChanged(conversation: Conversation, from: String, to: String) =
        conversations.sessionChanged(conversation, from, to)

    fun onTurnEnding(conversation: Conversation, text: String) =
        conversations.onTurnEnding(conversation, text)

    fun onTurnFinished(
        conversation: Conversation,
        stopped: Boolean = false,
        text: String = Strings.coreTurnDone(),
        answer: String = "",
    ) = conversations.onTurnFinished(conversation, stopped, text, answer)

    fun onBackgroundTasksDone(conversation: Conversation) =
        conversations.onBackgroundTasksDone(conversation)

    fun onPendingChanged(conversation: Conversation) = conversations.onPendingChanged(conversation)

    internal fun onConversationStateChanged(conversation: Conversation) =
        conversations.onConversationStateChanged(conversation)

    fun onActivityChanged() = conversations.onActivityChanged()

    fun interruptAll() = conversations.interruptAll()

    // ---- 跨模块联动钩子 ----

    private fun handleForegroundChanged(foreground: Boolean) {
        if (foreground) {
            sessionList.resume()
            accountsBridge?.setForeground(true)
            quotas.values.forEach { it.resume() }
        } else {
            sessionList.pause()
            quotas.values.forEach { it.pause() }
            accountsBridge?.setForeground(false)
        }
    }

    private fun disconnectHostResources(host: RemoteHost) {
        conversations.releaseHost(host.id)
        quotas.keys.filter { it.backend == host.id }.forEach { quotas.remove(it)?.close() }
    }

    private fun cleanupRemovedHostResources(ids: Set<String>) {
        conversations.removeHostsNotIn(ids)
        quotas.filterKeys { it.backend !in ids }.values.forEach(QuotaService::close)
        quotas.keys.retainAll { it.backend in ids }
        accountServices.keys.retainAll { it.backend in ids }
        host.hostsRemoved(ids)
    }

    init {
        host.start()
        if (deviceBridge == null) host.hostsRemoved(backends.toSet())
    }

    companion object {
        /** 没人看着又闲着的对话等多久再放开（[ConversationStore] 延迟释放）。 */
        const val RETIRE_DELAY_MS = 5_000L

        /** Zeta 直连用的公钥那一行写在应用私有目录 files/ 下的这个文件里。 */
        const val PUBLIC_KEY_FILE: String = HubHost.PUBLIC_KEY_FILE

        /** 本进程的那个 hub。 */
        fun get(app: Application): ConversationHub = HubHost.hub(app)

        /** 本进程的 hub 已经有了就马上做 [action]，还没有就等它建出来后在主线程上做；自己不去建它。在主线程上调用。 */
        fun whenHubCreated(action: () -> Unit) = HubHost.whenHubCreated(action)
    }
}
