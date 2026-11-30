package com.dzshzx.zeta.core

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateListOf
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import com.dzshzx.zeta.core.claude.ClaudeConfigCore
import com.dzshzx.zeta.core.claude.ClaudeDefaults
import com.dzshzx.zeta.core.conv.SessionActivity
import com.dzshzx.zeta.core.hub.AccountsHubBridge
import com.dzshzx.zeta.core.hub.ConfigHubBridge
import com.dzshzx.zeta.core.hub.ConversationHubBridge
import com.dzshzx.zeta.core.hub.DeviceCheckResult
import com.dzshzx.zeta.core.hub.DeviceHubBridge
import com.dzshzx.zeta.core.hub.HubClaudeLocal
import com.dzshzx.zeta.core.hub.HubDevicesPatch
import com.dzshzx.zeta.core.hub.HubModelChoices
import com.dzshzx.zeta.core.hub.HubPrefs
import com.dzshzx.zeta.core.hub.HubPrefsPatch
import com.dzshzx.zeta.core.ssh.SshBridge
import com.dzshzx.zeta.i18n.Strings
import kotlin.concurrent.thread
import kotlin.reflect.KMutableProperty1

/**
 * 应用级的单例：当前对话和切到后台还在跑的对话（打开、切换、分支、收掉，跟上核心里在跑的），界面前后台，各台主机，以及挂在它上面的几块： 设置 [settings]、会话列表
 * [sessionList]、额度 [quota]、账号 [accounts]。碰 Android 的（手机本机的 Linux 环境、 各会话的手机工具、胶囊与提醒、前台服务）在平台
 * [platform] 里，见 [HubPlatform]。
 *
 * hub 是对话事件的入口：Conversation 的事件（一轮就要结束、结束了、等确认、后台任务做完、活动变化）都调 hub 上的 on… 方法， 由 hub
 * 分给上面这几块，Conversation 不直接找它们。只转给一处的（[onTurnEnding]）也照样经 hub 转。
 */
class ConversationHub(val platform: HubPlatform) {
    init {
        platform.attach(this)
    }

    /** SSH 密钥管理、主机探测、配置解析与连接回收（由 `zeta-hub` 实现）。 */
    val ssh: SshBridge
        get() = platform.ssh

    /** Go 共用中枢对话桥接。 */
    @Volatile
    var conversationBridge: ConversationHubBridge? = null
        private set

    /** 对话是否由 Go `zeta-hub` 中枢驱动。 */
    val conversationHubDriven: Boolean
        get() = conversationBridge != null

    /** 挂载对话中枢桥接。 */
    fun attachConversationBridge(bridge: ConversationHubBridge) {
        conversationBridge?.takeIf { it !== bridge }?.close()
        conversationBridge = bridge
    }

    /** 卸载并关闭对话中枢桥接。 */
    fun detachConversationBridge() {
        conversationBridge?.close()
        conversationBridge = null
    }

    /** 设备清单与本机名/目录改动的 Go 中枢桥接；非空时设备清单以中枢 state.devices 投影为唯一来源。 */
    @Volatile
    internal var deviceBridge: DeviceHubBridge? = null
        private set

    /** 中枢设备清单是否已同步过至少一次全量/设备快照。 */
    @Volatile
    var devicesSynced: Boolean = false
        private set

    private var hubRemoteHosts by mutableStateOf<List<RemoteHost>>(emptyList())
    private var hubLocalCustomName by mutableStateOf<String?>(null)
    private var hubLocalDefaultCwd by mutableStateOf<String?>(null)
    private var rawBackend by mutableStateOf(Backends.LOCAL)
    private var rawPaneAll by mutableStateOf(false)
    private var hubDarkTheme by mutableStateOf(platform.settings.darkThemeCache)
    private var hubAutoLoadRemoteImages by mutableStateOf(false)
    private var hubAutoUpdateCheck by mutableStateOf(true)
    private var hubUpdateCheckedAt by mutableStateOf(0L)
    private var hubUpdateNotified by mutableStateOf(0)
    private val hubClaudeLocals = mutableStateMapOf<String, HubClaudeLocal>()
    private val hubDefaultHarnesses = mutableStateMapOf<String, String>()

    /** 挂载设备清单中枢桥接（替换旧桥接时会关闭旧实例）。 */
    fun attachDeviceBridge(bridge: DeviceHubBridge) {
        val previous = deviceBridge
        deviceBridge = bridge
        devicesSynced = false
        if (previous != null && previous !== bridge) previous.close()
    }

    /** 卸载设备清单中枢桥接。 */
    fun detachDeviceBridge() {
        val previous = deviceBridge ?: return
        deviceBridge = null
        devicesSynced = false
        previous.close()
    }

    val settings: Settings
        get() = platform.settings

    /** 当前所有远程主机（由中枢 state.devices 投影；离线单测经 [updateRemoteHosts] 注入）。 */
    val remoteHosts: List<RemoteHost>
        get() = hubRemoteHosts

    /** 外观深浅色（null 跟随系统，true 深色，false 浅色）：冷启动首帧取单向缓存，随后以中枢 `prefs` 为准。 */
    val darkTheme: Boolean?
        get() = hubDarkTheme

    /** 回答里的网络图片是否自动加载（归属中枢 `prefs`）。 */
    val autoLoadRemoteImages: Boolean
        get() = hubAutoLoadRemoteImages

    /** 是否每天最多自动检查一次更新（归属中枢 `prefs`）。 */
    val autoUpdateCheck: Boolean
        get() = hubAutoUpdateCheck

    /** 上次检查更新的毫秒时间戳（归属中枢 `prefs`）。 */
    val updateCheckedAt: Long
        get() = hubUpdateCheckedAt

    /** 最近已发通知的新版本 versionCode（归属中枢 `prefs`）。 */
    val updateNotified: Int
        get() = hubUpdateNotified

    /** 修改外观深浅色：写入中枢 `prefs.set` 并单向刷新冷启动首帧缓存。 */
    fun setDarkTheme(dark: Boolean?) {
        hubDarkTheme = dark
        settings.updateDarkThemeCache(dark)
        configBridge?.setPrefs(HubPrefsPatch(darkSet = true, dark = dark))
    }

    /** 修改回答内网络图片自动加载开关（写入中枢 `prefs.set`）。 */
    fun setAutoLoadRemoteImages(enabled: Boolean) {
        hubAutoLoadRemoteImages = enabled
        configBridge?.setPrefs(HubPrefsPatch(autoLoadRemoteImages = enabled))
    }

    /** 修改自动检查更新开关（写入中枢 `prefs.set`）。 */
    fun setAutoUpdateCheck(enabled: Boolean) {
        hubAutoUpdateCheck = enabled
        configBridge?.setPrefs(HubPrefsPatch(autoUpdateCheck = enabled))
    }

    /** 记录上次检查更新的时间戳（写入中枢 `prefs.set`）。 */
    fun setUpdateCheckedAt(at: Long) {
        hubUpdateCheckedAt = at
        configBridge?.setPrefs(HubPrefsPatch(updateCheckedAt = at))
    }

    /** 记录已通知的新版本号（写入中枢 `prefs.set`）。 */
    fun setUpdateNotified(versionCode: Int) {
        hubUpdateNotified = versionCode
        configBridge?.setPrefs(HubPrefsPatch(updateNotified = versionCode))
    }

    /** 接收中枢 `prefs` 快照并单向刷新冷启动主题缓存。在主线程上调用。 */
    internal fun applyHubPrefs(prefs: HubPrefs) {
        hubDarkTheme = prefs.dark
        settings.updateDarkThemeCache(prefs.dark)
        hubAutoLoadRemoteImages = prefs.autoLoadRemoteImages
        hubAutoUpdateCheck = prefs.autoUpdateCheck
        hubUpdateCheckedAt = prefs.updateCheckedAt
        hubUpdateNotified = prefs.updateNotified
    }

    /** 设备 [backend] 上 Zeta 启动 Claude 对话的本地选项（自动压缩、压缩时机、自动标题）。 */
    fun claudeLocal(backend: String): HubClaudeLocal =
        hubClaudeLocals[backend]
            ?: HubClaudeLocal(
                autoCompact = true,
                compactPercent = null,
                autoTitle = true,
                cwd = defaultCwd(backend),
            )

    /** 修改设备 [backend] 的本地 Claude 选项：立即更新本端投影并写入中枢 `claudecfg.setlocal`。 */
    fun setLocalClaude(
        backend: String,
        autoCompact: Boolean? = null,
        compactPercent: Int? = null,
        clearCompactPercent: Boolean = false,
        autoTitle: Boolean? = null,
    ) {
        val current = claudeLocal(backend)
        hubClaudeLocals[backend] =
            current.copy(
                autoCompact = autoCompact ?: current.autoCompact,
                compactPercent =
                    when {
                        clearCompactPercent -> null
                        compactPercent != null -> compactPercent
                        else -> current.compactPercent
                    },
                autoTitle = autoTitle ?: current.autoTitle,
            )
        configBridge?.setLocalClaude(
            backend = backend,
            autoCompact = autoCompact,
            compactPercent = compactPercent,
            clearCompactPercent = clearCompactPercent,
            autoTitle = autoTitle,
        )
    }

    /** 接收中枢 `claudecfg.local` / `claudecfg.setlocal` 返回的本地 Claude 选项。在主线程上调用。 */
    internal fun applyHubClaudeLocal(backend: String, local: HubClaudeLocal) {
        hubClaudeLocals[backend] = local
    }

    /** 设备 [backend] 上新对话默认使用的命令行工具（[Harnesses.CLAUDE] 或 [Harnesses.AGY]）。 */
    fun defaultHarness(backend: String): String = hubDefaultHarnesses[backend] ?: Harnesses.CLAUDE

    /** 修改设备 [backend] 的新对话默认工具：立即更新本端投影并写入中枢 `device.setharness`。 */
    fun setDefaultHarness(backend: String, harness: String) {
        val normalized = Harnesses.normalize(harness)
        hubDefaultHarnesses[backend] = normalized
        configBridge?.setDefaultHarness(backend, normalized, ifUnset = false)
    }

    /** 仅在设备 [backend] 尚未显式配置默认工具时写入 [harness]（交由中枢按 `zeta.json` 裁定）。 */
    fun setDefaultHarnessIfUnset(backend: String, harness: String) {
        val normalized = Harnesses.normalize(harness)
        val bridge = configBridge
        if (bridge != null) {
            if (backend !in hubDefaultHarnesses) hubDefaultHarnesses[backend] = normalized
            bridge.setDefaultHarness(backend, normalized, ifUnset = true)
            return
        }
        if (backend !in hubDefaultHarnesses) hubDefaultHarnesses[backend] = normalized
    }

    /** 备份导入写盘完成后在主线程同步内存状态（不重复发 RPC）。 */
    internal fun applyImportedHubState(writes: Map<String, Any?>) {
        if ("dark" in writes) {
            val dark = writes["dark"] as? Boolean
            hubDarkTheme = dark
            settings.updateDarkThemeCache(dark)
        }
        (writes["autoLoadRemoteImages"] as? Boolean)?.let { hubAutoLoadRemoteImages = it }
        (writes["autoUpdateCheck"] as? Boolean)?.let { hubAutoUpdateCheck = it }
        (writes["sessionSort"] as? String)?.let { sessionList.applyHubSort(SessionSort.of(it)) }
        if ("pinnedSessions" in writes) {
            val pins = (writes["pinnedSessions"] as? Set<*>).orEmpty().filterIsInstance<String>()
            sessionList.replacePinnedKeys(pins.toSet())
        }
        if ("autoCompact" in writes || "autoCompactPercent" in writes || "autoTitle" in writes) {
            val cur = claudeLocal(Backends.LOCAL)
            hubClaudeLocals[Backends.LOCAL] =
                cur.copy(
                    autoCompact = (writes["autoCompact"] as? Boolean) ?: cur.autoCompact,
                    compactPercent =
                        if ("autoCompactPercent" in writes) writes["autoCompactPercent"] as? Int
                        else cur.compactPercent,
                    autoTitle = (writes["autoTitle"] as? Boolean) ?: cur.autoTitle,
                )
        }
        (writes["cwd"] as? String)?.let { hubLocalDefaultCwd = it }
    }

    /** 手机本机 Debian 单次执行 `zeta-helper` 子命令的封装（文件浏览、共享文件夹与 `core-takeover`）。 */
    private val localHelper = LocalHelper(platform::asset, AppVariant.current.linuxName)

    /**
     * 侧栏正看着的主机（[Backends]）：新对话默认开在它上面，会话列表列它的（[allHosts] 时列全部主机的）。存着的那台已经删掉时回退到第一台可用主机。 可观察。换主机用
     * [selectBackend]。
     */
    val backend: String
        get() = rawBackend.takeIf { it in backends } ?: backends.firstOrNull() ?: Backends.LOCAL

    /** 侧栏的会话列表列全部主机的（设备胶囊里选了「全部设备」）；没有远程主机时不算。可观察。用 [selectAllHosts] 开，[listOnly] 关。 */
    val allHosts: Boolean
        get() = rawPaneAll && remoteHosts.isNotEmpty()

    /** 侧栏的会话列表列哪几台主机的。 */
    val listedBackends: List<String>
        get() = if (allHosts) backends else listOf(backend)

    /** 全部主机：手机本机在前（有这一台时，见 [HubPlatform.local]），然后是各台远程主机。 */
    val backends: List<String>
        get() =
            (if (platform.local != null) listOf(Backends.LOCAL) else emptyList()) +
                remoteHosts.map { it.id }

    /** 远程主机 [id]；手机本机、已经删掉的是 null。 */
    fun remoteHost(id: String): RemoteHost? = remoteHosts.firstOrNull { it.id == id }

    /** 主机 [backend] 要靠手机的 Debian：手机本机，和经 Debian 连的远程主机。 */
    private fun needsDebian(backend: String): Boolean =
        backend == Backends.LOCAL || remoteHost(backend)?.via == RemoteHost.Via.Debian

    /**
     * 主机 [backend] 现在能用：要靠手机 Debian 的，等环境检查完、就绪；Zeta 直连的远程主机随时能用。删掉的、「连接」关着的 （[setConnected]）主机不能用。
     * 界面据此决定显示对话还是「去配置」，可观察。不建 [shell]，重组时调用开销也小。
     */
    fun usable(backend: String): Boolean {
        if (backend !in backends) return false
        if (remoteHost(backend)?.connected == false) return false
        return !needsDebian(backend) || (settings.env != null && platform.local?.ready == true)
    }

    /** 手机本机 Debian 单次执行命令的入口（[EnvShell]）；仅对 [Backends.LOCAL] 返回实例，远程主机由 Go `zeta-hub` 接管。 */
    fun shell(backend: String): LinuxShell? =
        if (backend == Backends.LOCAL) settings.env?.let(::EnvShell) else null

    /** 同 [unavailable]，用得了时也给一句通用的「没有 Linux 环境」（调用方已确定走不通时用）。 */
    fun unavailableReason(backend: String): String =
        unavailable(backend) ?: Strings.coreNoLinuxEnv()

    /** 主机 [backend] 为什么用不了（[usable] 是 false 的原因）；用得了是 null。 */
    fun unavailable(backend: String): String? {
        if (usable(backend)) return null
        val host = remoteHost(backend)
        return when {
            backend == Backends.LOCAL && platform.local == null -> Strings.coreHubNoRemote()
            backend == Backends.LOCAL -> Strings.coreHubNoLinuxEnv()
            host == null -> Strings.coreHubHostRemoved()
            !host.connected -> Strings.coreHubHostOff(host.name)
            else -> Strings.coreHubHostNoDebian(host.name)
        }
    }

    /** 加远程主机时默认的连法：统一默认 Zeta 直连（已有主机保持原连法不动）。 */
    val defaultVia: RemoteHost.Via
        get() = RemoteHost.Via.Direct

    /** 远程主机 [id] 上有对话在进行：在回答、等你确认，或还有后台任务在跑。这时不改它的连法（[changeVia]）。 */
    fun hostWorking(id: String): Boolean = liveConversations.any { it.backend == id && it.active }

    /**
     * 添加远程主机：挂有中枢桥接时经 `add`（有 probe token）或 `device.add`（Debian 转直连）写盘并返回中枢生成的设备；
     * 阻塞，别在主线程上调用。成功后在主线程调用 [onRemoteHostAdded]。
     */
    fun addRemoteHost(
        target: String,
        via: RemoteHost.Via,
        probe: RemoteHosts.Probe.Ok,
    ): Result<RemoteHost> {
        val bridge = deviceBridge
        if (bridge != null) {
            val token = probe.token
            return if (!token.isNullOrEmpty()) {
                bridge.addProbed(token)
            } else {
                bridge.addDirect(
                    target = target,
                    via = via,
                    home = probe.home,
                    hostname = probe.hostname,
                    hostKey = probe.hostKey,
                    key = probe.matchedKey,
                    claude = probe.claude,
                    agy = probe.agy,
                    system = probe.system,
                )
            }
        }
        return Result.success(
            RemoteHost(
                Backends.newId(),
                null,
                target,
                probe.home,
                probe.home,
                via,
                probe.hostKey,
                probe.hostname,
                key = probe.matchedKey.takeIf { via == RemoteHost.Via.Direct },
            ),
        )
    }

    /** [addRemoteHost] 成功后在主线程更新本端设备投影；当前对话的主机用不了时直接切到新加的这台。 */
    fun onRemoteHostAdded(host: RemoteHost, probe: RemoteHosts.Probe.Ok) {
        val agyOnly = probe.claude.isEmpty() && probe.agy.isNotEmpty()
        if (deviceBridge != null) {
            if (hubRemoteHosts.none { it.id == host.id }) hubRemoteHosts = hubRemoteHosts + host
            Harnesses.ALL.forEach { h ->
                modelStates[harnessKey(host.id, h)] = DeviceModelState()
            }
        } else {
            updateRemoteHosts(hubRemoteHosts + host)
        }
        if (agyOnly) applyAddedAgyHarness(host.id)
        if (!usable(current.backend)) selectBackend(host.id)
    }

    private fun applyAddedAgyHarness(hostId: String) {
        hubDefaultHarnesses[hostId] = Harnesses.AGY
        if (current.backend == hostId) renewBlank()
    }

    /** 删掉远程主机 [id]：通知中枢落盘并立刻收掉本地该设备上的对话、模型状态与定时/通知规则。在主线程上调用。 */
    fun removeRemoteHost(id: String) {
        if (remoteHost(id) == null) return
        val bridge = deviceBridge
        if (bridge != null) {
            hubRemoteHosts = hubRemoteHosts.filterNot { it.id == id }
            cleanupRemovedHosts()
            bridge.removeDevice(id)
        } else {
            updateRemoteHosts(hubRemoteHosts.filterNot { it.id == id })
        }
    }

    /** 在后台线程把远程主机 [id] 的连法切换写进中枢（`device.setvia`）；成功后再在主线程调 [applyViaChanged]。 */
    fun changeViaRemote(
        id: String,
        via: RemoteHost.Via,
        target: String,
        hostKey: String?,
        key: String? = null,
    ): Result<Unit> {
        val bridge = deviceBridge ?: return Result.success(Unit)
        return bridge.setDeviceVia(id, via, target, hostKey, key)
    }

    /** 在主线程落地连接方式切换：放开旧连法上的对话、重置模型状态并更新设备投影。 */
    fun applyViaChanged(
        id: String,
        via: RemoteHost.Via,
        target: String,
        hostKey: String?,
        key: String? = null,
    ): Boolean {
        val host = remoteHost(id) ?: return false
        if (hostWorking(id)) return false
        // 对话的连接是按原来的连法连的，下次按新的连
        releaseHost(id)
        val updated =
            host.copy(
                via = via,
                target = target,
                hostKey = hostKey.takeIf { via == RemoteHost.Via.Direct },
                key = key?.takeIf { via == RemoteHost.Via.Direct && it.isNotEmpty() },
            )
        if (deviceBridge != null) {
            hubRemoteHosts = hubRemoteHosts.map { if (it.id == id) updated else it }
            Harnesses.ALL.forEach { h -> resetModels(id, h) }
        } else {
            updateRemoteHosts(hubRemoteHosts.map { if (it.id == id) updated else it })
        }
        return true
    }

    /**
     * 把远程主机 [id] 改成连法 [via]：地址 [target] 已经按这种连法写好（[RemoteHosts.targetFor]）、检查过能连上， 直连的 [hostKey]
     * 是检查时记下的主机公钥。对话进程是按原来的连法接着的，所以那台上有对话在进行（[hostWorking]）时不改、 返回 false；闲着的放开（进程留给那台的闲置超时，下次发消息时
     * 经新的连法接上）。在主线程上调用。
     */
    fun changeVia(
        id: String,
        via: RemoteHost.Via,
        target: String,
        hostKey: String?,
        key: String? = null,
    ): Boolean {
        if (!applyViaChanged(id, via, target, hostKey, key)) return false
        deviceBridge?.let { bridge ->
            thread(name = "zeta-setvia", isDaemon = true) {
                bridge.setDeviceVia(id, via, target, hostKey, key)
            }
        }
        return true
    }

    /** 信任直连远程主机 [id] 变更后的新主机公钥 [hostKey]。在主线程上调用。 */
    fun trustHostKey(id: String, hostKey: String) {
        val host = remoteHost(id) ?: return
        if (host.via != RemoteHost.Via.Direct || host.hostKey == hostKey) return
        val bridge = deviceBridge
        if (bridge != null) {
            hubRemoteHosts = hubRemoteHosts.map {
                if (it.id == id) it.copy(hostKey = hostKey) else it
            }
            bridge.trustHostKey(id, hostKey)
        } else {
            updateRemoteHosts(
                hubRemoteHosts.map { if (it.id == id) it.copy(hostKey = hostKey) else it },
            )
        }
    }

    /** 修改直连远程主机 [id] 使用的登录密钥（null 或空串为自动）。在主线程上调用。 */
    fun setHostKey(id: String, key: String?) {
        val clean = key?.trim()?.ifEmpty { null }
        val host = remoteHost(id) ?: return
        if (host.via != RemoteHost.Via.Direct || host.key == clean) return
        val bridge = deviceBridge
        if (bridge != null) {
            hubRemoteHosts = hubRemoteHosts.map { if (it.id == id) it.copy(key = clean) else it }
            bridge.setDeviceKey(id, clean)
        } else {
            hubRemoteHosts = hubRemoteHosts.map { if (it.id == id) it.copy(key = clean) else it }
        }
    }

    /** 返回当前绑定了指定导入密钥 [keyId] 的远程设备列表。 */
    fun hostsUsingKey(keyId: String): List<RemoteHost> = remoteHosts.filter {
        it.via == RemoteHost.Via.Direct && it.key == keyId
    }

    /** 删除已导入的密钥 [keyId]：清掉密文与子进程缓存，并把正使用该密钥的设备改回自动。在主线程上调用。 */
    fun deleteImportedKey(keyId: String) {
        ssh.keyStore.delete(keyId)
        val bridge = deviceBridge
        if (bridge != null) {
            clearKeyInList(hubRemoteHosts, keyId)?.let { hubRemoteHosts = it }
            bridge.clearDeviceKey(keyId)
        } else {
            ssh.dropKey(keyId)
            clearKeyInList(hubRemoteHosts, keyId)?.let(::updateRemoteHosts)
        }
    }

    private fun clearKeyInList(hosts: List<RemoteHost>, keyId: String): List<RemoteHost>? =
        if (hosts.any { it.key == keyId }) {
            hosts.map { if (it.key == keyId) it.copy(key = null) else it }
        } else {
            null
        }

    /** 检查远程主机 [id] 的连接并在中枢刷新其家目录/主机名/试通密钥。阻塞，别在主线程上调用。 */
    fun checkRemoteHost(id: String): DeviceCheckResult {
        val bridge = deviceBridge
        if (bridge != null) return bridge.checkDevice(id)
        val host = remoteHost(id) ?: return DeviceCheckResult.Failed(Strings.coreHubHostRemoved())
        return checkRemoteHostOffline(host)
    }

    private fun checkRemoteHostOffline(host: RemoteHost): DeviceCheckResult =
        when (val probe = probeRemote(host.target, host.via, host.hostKey, key = host.key)) {
            is RemoteHosts.Probe.Failed -> DeviceCheckResult.Failed(probe.reason)
            is RemoteHosts.Probe.HostKeyChanged ->
                DeviceCheckResult.HostKeyChanged(
                    hostKey = probe.hostKey,
                    fingerprint = RemoteHosts.fingerprint(probe.hostKey).orEmpty(),
                )
            is RemoteHosts.Probe.Ok -> {
                refreshOfflineHost(host, probe)
                DeviceCheckResult.Ok(
                    summary = "",
                    home = probe.home,
                    hostname = probe.hostname,
                    claude = probe.claude,
                    agy = probe.agy,
                    system = probe.system,
                    matchedKey = probe.matchedKey,
                )
            }
        }

    private fun refreshOfflineHost(host: RemoteHost, probe: RemoteHosts.Probe.Ok) {
        val learnedKey =
            if (host.via == RemoteHost.Via.Direct && host.key.isNullOrEmpty()) probe.matchedKey
            else host.key
        val refreshed =
            host.copy(
                home = probe.home,
                defaultCwd = if (host.defaultCwd == host.home) probe.home else host.defaultCwd,
                hostname = probe.hostname ?: host.hostname,
                key = learnedKey,
            )
        if (refreshed == host) return
        main.post {
            updateRemoteHosts(hubRemoteHosts.map { if (it.id == host.id) refreshed else it })
        }
    }

    /**
     * 连一次远程主机 [target] 看看（连法 [via]）：家目录、claude、CPU 架构。直连的只认 [expectedHostKey]，加主机时是 null（记下对方的）。
     * 阻塞，别在主线程上调用。
     */
    fun probeRemote(
        target: String,
        via: RemoteHost.Via,
        expectedHostKey: String? = null,
        key: String? = null,
    ): RemoteHosts.Probe = ssh.probe(target, via, expectedHostKey, key)

    /** 主机 [backend] 上那个用户的家目录；还不知道时为 null。 */
    fun home(backend: String): String? =
        if (backend == Backends.LOCAL) settings.env?.home else remoteHost(backend)?.home

    /** 界面上设备 [backend] 的名字：用户起的，没起时是它自己的名字（[originalName]）。 */
    fun backendName(backend: String): String =
        if (backend == Backends.LOCAL) customName(Backends.LOCAL) ?: platform.deviceName
        else remoteHost(backend)?.name ?: Strings.coreHubDeletedDevice()

    /** 设备 [backend] 自己的名字（用户没起名字时显示它）：手机是系统里的设备名，远程设备是它报的主机名，还没记下时是地址。 */
    fun originalName(backend: String): String {
        val host = remoteHost(backend) ?: return platform.deviceName
        return host.hostname ?: RemoteHosts.displayTarget(host.target)
    }

    /** 用户给设备 [backend] 起的名字；没起是 null。 */
    fun customName(backend: String): String? =
        if (backend == Backends.LOCAL) hubLocalCustomName else remoteHost(backend)?.customName

    /** 给设备 [backend] 起名字；[name] 为空是不起，显示它自己的名字（[originalName]）。在主线程上调用。 */
    fun rename(backend: String, name: String?) {
        val clean = name?.trim()?.ifEmpty { null }
        val bridge = deviceBridge
        if (bridge != null) {
            if (backend == Backends.LOCAL) {
                hubLocalCustomName = clean
            } else {
                hubRemoteHosts = hubRemoteHosts.map {
                    if (it.id == backend) it.copy(customName = clean) else it
                }
            }
            bridge.renameDevice(backend, clean.orEmpty())
            return
        }
        if (backend == Backends.LOCAL) hubLocalCustomName = clean
        else
            updateRemoteHosts(
                hubRemoteHosts.map {
                    if (it.id == backend) it.copy(customName = clean) else it
                },
            )
    }

    /** 主机 [backend] 上新对话的默认工作目录。 */
    fun defaultCwd(backend: String): String =
        if (backend == Backends.LOCAL) {
            hubLocalDefaultCwd ?: settings.env?.defaultCwd ?: "/workspace"
        } else {
            remoteHost(backend)?.defaultCwd ?: "/"
        }

    /** 修改设备 [backend]（含手机本机与远程主机）的默认工作目录，并刷新尚未开始的空白新对话。在主线程上调用。 */
    fun setDefaultCwd(backend: String, path: String) {
        val bridge = deviceBridge
        if (bridge != null) {
            if (backend == Backends.LOCAL) {
                hubLocalDefaultCwd = path
            } else {
                hubRemoteHosts = hubRemoteHosts.map {
                    if (it.id == backend) it.copy(defaultCwd = path) else it
                }
            }
            renewBlank()
            bridge.setDeviceCwd(backend, path)
            return
        }
        if (backend == Backends.LOCAL) {
            hubLocalDefaultCwd = path
            settings.env?.let { settings.env = it.copy(defaultCwd = path) }
            renewBlank()
        } else {
            updateRemoteHosts(
                hubRemoteHosts.map {
                    if (it.id == backend) it.copy(defaultCwd = path) else it
                },
            )
        }
    }

    /**
     * 在手机本机 Debian 上单次执行 `zeta-helper` 子命令 [subcommand]（文件浏览 `ls`/`read`/`file-image`、共享文件夹
     * `mounts`/`core-takeover`）。阻塞，别在主线程上调用。
     */
    fun helper(
        subcommand: String,
        arguments: List<String> = emptyList(),
        timeoutMs: Long = 30_000,
        backend: String = Backends.LOCAL,
    ): HelperResult {
        val shell = shell(backend) ?: return HelperResult.Failed(unavailableReason(backend))
        val result = runCatching {
            localHelper.run(shell, subcommand, arguments, timeoutMs)
        }
            .getOrNull()
        return HelperResult.of(result)
    }

    /**
     * 各台设备的配置页默认值与模型清单（设备加工具 → [DeviceModelState]）：新对话的默认值（~/.claude/settings.json，见
     * [ClaudeDefaults]）和由中枢 `claudecfg.models` 返回的模型来源与清单（[HubModelChoices]）。
     * 来源变了整个换成新对象（[resetModels]），删设备时删掉那一项。读的那一侧不建状态，还没有的当作还没读到。可观察，只在主线程上改。
     */
    private data class HarnessKey(val backend: String, val harness: String)

    private val modelStates = mutableStateMapOf<HarnessKey, DeviceModelState>()

    private fun harnessKey(backend: String, harness: String = Harnesses.CLAUDE): HarnessKey =
        HarnessKey(backend, Harnesses.normalize(harness))

    /** 设备 [backend] 的配置状态，没有就建一个（从启动起就没作废过的那一份，见 [DeviceModelState.initial]）。在主线程上调用。 */
    private fun modelState(backend: String, harness: String = Harnesses.CLAUDE): DeviceModelState =
        modelStates.getOrPut(harnessKey(backend, harness)) { DeviceModelState(initial = true) }

    /** 主机 [backend] 上新对话的默认值；还没读到时为 null。 */
    fun claudeDefaults(backend: String, harness: String = Harnesses.CLAUDE): ClaudeDefaults? =
        modelStates[harnessKey(backend, harness)]?.defaults

    /**
     * 主机 [backend] 上 Claude Code 的默认权限模式（settings.json 没设时是逐项确认）；还没读到时为 null。
     * 核心还没推来对话的状态（新对话还没打开）、或核心读不到默认值时，输入栏显示它（[Conversation.shownPermissionMode]）。
     */
    fun defaultPermissionMode(backend: String, harness: String = Harnesses.CLAUDE): String? =
        claudeDefaults(backend, harness)?.let { it.permissionMode ?: "default" }

    /** 读到或改了主机 [backend] 上 Claude Code 的默认值；正在读的那次作废。在主线程上调用。 */
    fun updateClaudeDefaults(
        backend: String,
        defaults: ClaudeDefaults,
        harness: String = Harnesses.CLAUDE,
    ) {
        val state = modelState(backend, harness)
        state.readingDefaults = null
        state.defaults = defaults
    }

    /**
     * 重读主机 [backend] 上的模型清单（`claudecfg.models`）和新对话默认值（`config.defaults.read`）：侧栏正看着的那台在环境就绪、
     * 换过去时读，设置首页上还没读过的主机读一次，打开一台主机的页面时重读那台（默认值可能在终端里改过）。正在读就不再读；读不到就照旧。在主线程上调用。
     */
    fun refreshClaudeDefaults(
        backend: String,
        harness: String = defaultHarness(backend),
    ) {
        refreshModelChoices(backend, harness)
        readClaudeDefaults(backend, harness)
    }

    private fun readClaudeDefaults(backend: String, harness: String = Harnesses.CLAUDE) {
        val key = harnessKey(backend, harness)
        if (modelStates[key]?.readingDefaults != null) return
        if (configBridge != null) {
            if (!usable(backend)) return
        } else if (shell(backend) == null) {
            return
        }
        readOnce(
            backend,
            harness,
            "zeta-defaults",
            ClaudeConfigCore::defaults,
            DeviceModelState::readingDefaults,
        ) {
            defaults = it
        }
    }

    /**
     * 在后台线程上读一次设备 [backend] 的 [read]，读的这次记在状态的 [pending] 里（同一项同时只读一次）。读完回到主线程， 这次没作废（状态没换、[pending]
     * 还是它）才清掉 [pending]、把读到的交给 [accept]；读不到就照旧。在主线程上调用。
     */
    private fun <T : Any> readOnce(
        backend: String,
        harness: String,
        name: String,
        read: (ClaudeConfigCore) -> T,
        pending: KMutableProperty1<DeviceModelState, Any?>,
        accept: DeviceModelState.(T) -> Unit,
    ) {
        val key = harnessKey(backend, harness)
        val state = modelState(backend, harness)
        val request = Any()
        pending.set(state, request)
        val config = accounts(backend, harness).config
        thread(name = name, isDaemon = true) {
            val result = runCatching { read(config) }.getOrNull()
            main.post {
                if (modelStates[key] === state && pending.get(state) === request) {
                    pending.set(state, null)
                    if (result != null) state.accept(result)
                }
            }
        }
    }

    /**
     * 主机页的「连接」开关：远程主机 [id] 连不连。关掉时 Zeta 这边放开那台上的对话（进行中的在那边照样跑完，进程留给那台的闲置超时）， 断开对话和会话列表的 serve
     * 连接、SSH 连接（直连的，经 Debian 的主连接），之后不再自动重连，[usable] 为 false、[shell] 为 null；
     * 当前对话留在那台上，聊天页说已断开。打开时马上连回去：列着它的会话列表重新订阅，侧栏在它上面时重读默认值，
     * 当前对话在它上面、已经有会话的重新打开（接上还在跑的进程、载入历史），后台在进行的由核心推来的忙闲打开（[openRunning]）。在主线程上调用。
     */
    fun setConnected(id: String, connected: Boolean) {
        val host = remoteHost(id)?.takeIf { it.connected != connected } ?: return
        // 先放开再改清单：改清单时直连的 SSH 连接就断开了
        if (!connected) disconnect(host)
        val bridge = deviceBridge
        if (bridge != null) {
            hubRemoteHosts = hubRemoteHosts.map {
                if (it.id == id) it.copy(connected = connected) else it
            }
            Harnesses.ALL.forEach { h -> resetModels(id, h) }
            bridge.setConnected(
                id,
                connected,
                onDone = if (connected) ({ reconnect(id) }) else null,
            )
            return
        }
        updateRemoteHosts(
            hubRemoteHosts.map { if (it.id == id) it.copy(connected = connected) else it },
        )
        sessionList.refresh()
        if (connected) reconnect(id)
    }

    /** 「连接」关掉的远程主机 [host]：放开它上面的对话，额度订阅和经 Debian 的 ssh 主连接一起断开。 */
    private fun disconnect(host: RemoteHost) {
        val there = liveConversations.filter { it.backend == host.id }
        openedFromActivity.removeAll(there.mapNotNullTo(HashSet()) { it.sessionId })
        releaseHost(host.id)
        quotas.keys.filter { it.backend == host.id }.forEach { quotas.remove(it)?.close() }
        if (host.via == RemoteHost.Via.Debian) closeDebianMasters(listOf(host.target))
    }

    /** 「连接」打开的远程主机 [id]：侧栏在它上面时重读默认值，当前对话在它上面、已经有会话的重新打开。 */
    private fun reconnect(id: String) {
        if (backend == id) refreshClaudeDefaults(id)
        val shown = current
        val session = shown.sessionId ?: return
        if (shown.backend == id) {
            val next =
                Conversation(
                    this,
                    shown.cwd,
                    session,
                    shown.title,
                    null,
                    backend = id,
                    harness = shown.harness,
                )
            replaceCurrent(next)
            conversationBridge?.openSession(
                conversation = next,
                backend = id,
                sessionId = session,
                file = null,
                cwd = next.cwd,
                title = next.title,
                harness = next.harness,
            )
        }
    }

    /** 远程主机 [id] 上的对话 Zeta 都放开（进程留给那台的闲置超时）：改连法、断开时。 */
    private fun releaseHost(id: String) {
        val there = liveConversations.filter { it.backend == id }
        val bridge = conversationBridge
        if (bridge != null) {
            there.forEach { it.detachLocally() }
            bridge.detachBackend(id)
        } else {
            there.forEach { it.leave() }
        }
        parked.removeAll(there.toSet())
        platform.prunePhones()
    }

    /**
     * 关掉手机 Debian 里到 [targets] 的 ssh 主连接（[RemoteHosts.closeDebianMastersScript]），挂在上面的命令随即结束：
     * 手机换了网络、远程主机断开时。Debian 没就绪时不做。在后台线程上做，哪个线程上都能调。
     */
    fun closeDebianMasters(targets: List<String>) {
        if (targets.isEmpty()) return
        val local = shell(Backends.LOCAL)?.takeIf { usable(Backends.LOCAL) } ?: return
        thread(name = "zeta-ssh-close", isDaemon = true) {
            runCatching {
                local.run(RemoteHosts.closeDebianMastersScript(targets), timeoutMs = 15_000)
            }
        }
    }

    /**
     * 当前对话还没开始（没有内容、没有会话）时，按现在的默认工作目录重建它：环境就绪时， 设置从备份导入后（[Settings.restore]
     * 已经让各项按导入的值重读），换了默认工作目录时。用户已经在里面选了的模型、思考强度和权限模式留着； 原来那个可能已经在核心里打开了（选模型时就会），照换对话那样放开。在主线程上调用。
     */
    fun renewBlank() {
        val old = current
        if (!old.notStarted) return
        replaceCurrent(blank().also { if (it.backend == old.backend) it.takeChoicesFrom(old) })
    }

    /** 从外面送进来（分享、打开、截屏）、还等用户选放进哪个对话的东西，见 [offerIntake]。 */
    var pendingIntake by mutableStateOf<Intake?>(null)

    /** 已经定了放进当前对话、等它的输入栏取走的东西。 */
    var incoming by mutableStateOf<Intake?>(null)

    /** 设备 [backend] 模型状态现在的版本，供配置写回时核对来源有没有在请求期间切换。还没有状态时是 null，见 [isCurrentModelEpoch]。 */
    fun modelEpoch(backend: String, harness: String = Harnesses.CLAUDE): Any? =
        modelStates[harnessKey(backend, harness)]

    /** 先前记下的版本 [epoch]（[modelEpoch]）还是设备 [backend] 现在的：状态没作废过。 */
    fun isCurrentModelEpoch(
        backend: String,
        epoch: Any?,
        harness: String = Harnesses.CLAUDE,
    ): Boolean {
        val state = modelStates[harnessKey(backend, harness)]
        return state === epoch || (epoch == null && state?.initial != false)
    }

    /**
     * 设备 [backend] 指定 [harness] 的中枢模型来源与清单（`claudecfg.models`）；尚未读到或来源切换中时返回
     * [HubModelChoices.UNKNOWN]。
     */
    fun modelChoices(
        backend: String,
        harness: String = Harnesses.CLAUDE,
    ): HubModelChoices =
        modelStates[harnessKey(backend, harness)]?.choices ?: HubModelChoices.UNKNOWN

    /** 写入设备 [backend] 的模型清单（测试与截图摆状态用）；正在读的那次作废。在主线程上调用。 */
    fun updateModelChoices(
        backend: String,
        choices: HubModelChoices,
        harness: String = Harnesses.CLAUDE,
    ) {
        val state = modelState(backend, harness)
        state.readingChoices = null
        state.choices = choices
    }

    /** 设备 [backend] 上能选模型 [value]（null 是跟随默认）：来源已知，且 [value] 在清单里（或为 null）。 */
    fun modelChoiceSelectable(
        backend: String,
        value: String?,
        harness: String = Harnesses.CLAUDE,
    ): Boolean {
        val choices = modelChoices(backend, harness)
        return !choices.isUnknown && (value == null || choices.models.any { it.value == value })
    }

    /** 还没读到设备 [backend] 的模型清单（或为 unknown）时向中枢拉取一次；已读到则沿用。 */
    fun ensureModelChoices(backend: String, harness: String = Harnesses.CLAUDE) {
        if (modelChoices(backend, harness).isUnknown) refreshModelChoices(backend, harness)
    }

    /** 经中枢 `claudecfg.models` 拉取设备 [backend] 指定 [harness] 的模型来源与清单。在主线程上调用。 */
    fun refreshModelChoices(backend: String, harness: String = Harnesses.CLAUDE) {
        val key = harnessKey(backend, harness)
        if (modelStates[key]?.readingChoices != null || !usable(backend)) return
        val activeBridge = configBridge ?: return
        readOnce(
            backend,
            harness,
            "zeta-models",
            { activeBridge.fetchModels(backend, harness) },
            DeviceModelState::readingChoices,
        ) { next ->
            val prev = choices
            choices = next
            if (prev != null && !prev.isUnknown && !next.isUnknown && prev.source != next.source) {
                defaults = null
                readClaudeDefaults(backend, harness)
            }
        }
    }

    /** 切换账号/中转或修改正在用的中转后，配置页模型清单与默认值都不能沿用。 */
    internal fun accountSourceChanged(backend: String, service: AccountService) {
        val key = harnessKey(backend, service.harness)
        if (accountServices[key] === service) resetModels(backend, service.harness)
    }

    /** 设备 [backend] 的模型来源变了：状态整个换成新的（读到新清单前为 unknown），[reread] 时马上重读。在主线程上调用。 */
    private fun resetModels(
        backend: String,
        harness: String = Harnesses.CLAUDE,
        reread: Boolean = true,
    ) {
        if (backend !in backends) return
        modelStates[harnessKey(backend, harness)] = DeviceModelState()
        if (reread) refreshClaudeDefaults(backend, harness)
    }

    /** 各对话没发出的输入草稿，按会话号保管，Zeta 重开后还在。 */
    val drafts =
        ComposerDrafts(
            platform.prefs(ComposerDrafts.PREFS),
            java.io.File(platform.filesDir, "drafts"),
            settings,
            ::shell,
        )

    /** 界面上的当前对话（可观察）。换了就告诉 [alerts]：看着的那个的提醒不必留着。 */
    var current: Conversation
        get() = currentState
        private set(value) {
            currentState = value
            platform.alerts.watchChanged()
        }

    private var currentState by mutableStateOf(blank())

    /** 侧栏的会话列表。 */
    val sessionList = SessionList(this)

    private val quotas = HashMap<HarnessKey, QuotaService>()
    private val accountServices = HashMap<HarnessKey, AccountService>()

    /** 账号与额度页的 Go `zeta-hub` 桥接；非空时由中枢驱动，不再在 Kotlin 侧另开连接。 */
    @Volatile
    internal var accountsBridge: AccountsHubBridge? = null
        private set

    /** 配置页与新对话默认值的 Go `zeta-hub` 桥接；非空时经中枢转发并同步。 */
    @Volatile
    internal var configBridge: ConfigHubBridge? = null
        private set

    /**
     * 输入栏、草稿、常用指令与附件/路径校验的 Go `zeta-hub` 桥接；非空时走中枢 RPC，不再经 Kotlin `LinuxShell` 或写旧 `zeta_drafts`。
     */
    @Volatile
    internal var composerBridge: com.dzshzx.zeta.core.hub.ComposerHubBridge? = null
        private set

    /** 挂载账号与额度桥接（替换旧桥接时会关闭旧实例）。 */
    fun attachAccountsBridge(bridge: AccountsHubBridge) {
        val previous = accountsBridge
        accountsBridge = bridge
        if (previous != null && previous !== bridge) previous.close()
    }

    /** 卸载账号与额度桥接并回退旧路径。 */
    fun detachAccountsBridge() {
        val previous = accountsBridge ?: return
        accountsBridge = null
        previous.close()
    }

    /** 挂载配置与默认值桥接（替换旧桥接时会关闭旧实例）。 */
    fun attachConfigBridge(bridge: ConfigHubBridge) {
        val previous = configBridge
        configBridge = bridge
        if (previous != null && previous !== bridge) previous.close()
    }

    /** 卸载配置与默认值桥接并回退旧路径。 */
    fun detachConfigBridge() {
        val previous = configBridge ?: return
        configBridge = null
        previous.close()
    }

    /** 挂载输入栏与草稿桥接（同时挂到 [drafts]；替换旧桥接时会关闭旧实例）。 */
    fun attachComposerBridge(bridge: com.dzshzx.zeta.core.hub.ComposerHubBridge) {
        val previous = composerBridge
        composerBridge = bridge
        drafts.attachHubBridge(bridge)
        if (previous != null && previous !== bridge) previous.close()
    }

    /** 卸载输入栏与草稿桥接并回退旧路径。 */
    fun detachComposerBridge() {
        val previous = composerBridge ?: return
        composerBridge = null
        drafts.detachHubBridge()
        previous.close()
    }

    /** 主机 [backend] 上登录着的账号的订阅额度（那台上的对话共用）：各台登录的可能是不同的账号，各记各的。在主线程上调用。 */
    fun quota(backend: String, harness: String = Harnesses.CLAUDE): QuotaService {
        val key = harnessKey(backend, harness)
        return quotas.getOrPut(key) { QuotaService(this, backend, key.harness) }
    }

    /** 主机 [backend] 上的账号与中转服务。在主线程上调用。 */
    fun accounts(backend: String, harness: String = Harnesses.CLAUDE): AccountService {
        val key = harnessKey(backend, harness)
        return accountServices.getOrPut(key) { AccountService(this, backend, key.harness) }
    }

    private var shown by mutableStateOf(false)

    /**
     * 界面是否正在显示（可观察：胶囊据此避开正显示着同一对话的聊天页）。 按实例记：界面重建时新旧实例的 onStart/onStop 会交错，单个布尔值会被覆盖错。
     * 切到后台时当前对话也不再有人看着，闲着就放开（[retireWhenIdle]）；会话列表和额度的订阅在后台断开、回来再接上。
     */
    var foreground: Boolean
        get() = shown
        set(value) {
            shown = value
            if (value) sessionList.resume() else sessionList.pause()
            quotas.values.forEach { if (value) it.resume() else it.pause() }
            if (!value) retireWhenIdle(current)
            platform.alerts.watchChanged()
        }

    /** 用户正看着这个对话（Zeta 在前台、显示的就是它）：完成、确认都不用另外提醒。 */
    fun isWatching(conversation: Conversation): Boolean = foreground && conversation === current

    /** 已经在界面起来时读过 Zeta 直连的主机（[onUiStarted]）。 */
    private var directStarted = false

    /**
     * 界面（主界面、数字助理）起来了：手机的 Linux 环境还没就绪就去检查，就绪后要靠 Debian 的主机由 [onEnvironmentReady] 接着做。 Zeta
     * 直连的主机不用等 Debian：第一次时侧栏正看着其中一台的话就读会话列表和默认值。 和手机本机一样等界面起来才做，系统为无障碍服务、定时任务拉起应用时不去连远程主机。在主线程上调用。
     */
    fun onUiStarted() {
        platform.local?.takeIf { !it.ready }?.checkSetup()
        if (directStarted) return
        directStarted = true
        if (sessionList.hubDriven) {
            sessionList.refresh()
        }
        configBridge?.refreshPrefs()
        if (needsDebian(backend)) return
        renewBlank()
        if (!sessionList.hubDriven) sessionList.refresh()
        refreshClaudeDefaults(backend)
    }

    /**
     * 切走的对话（parked）：不在前台显示、进程还留着的对话，按切走的先后排，最后一个是最近的（[IntakeRouting.pick] 要它）。
     * 切走时还没做完的保留到这一轮结束。可观察，只在主线程上改。按 [Conversation.openKey] 找（[parkedFor]），
     * 会话号后来才到也找得到，从列表打开这个会话时不会另建一个对话对象、和它抢同一份手机工具。
     */
    private val parked = mutableStateListOf<Conversation>()

    /** 切走的对话里会话号（新对话是 key）为 [key] 的那个。 */
    private fun parkedFor(key: String): Conversation? = parked.firstOrNull { it.openKey == key }

    /** Zeta 手上的全部对话：当前对话和切到后台还在跑的，当前的在前（可观察）。后台任务面板、胶囊、通知都按它挑。 */
    val liveConversations: List<Conversation>
        get() = listOf(current) + parkedConversations

    /** 切到后台还在跑的对话（定时任务起的也在这里），不含当前对话，按切走的先后排（可观察）。 */
    val parkedConversations: List<Conversation>
        get() = parked.filter { it !== current }

    private val main = MainHandler()

    private fun blank(backend: String = this.backend, cwd: String = defaultCwd(backend)) =
        Conversation(
            this,
            cwd,
            sessionId = null,
            title = "",
            historyFile = null,
            backend = backend,
            harness = defaultHarness(backend),
        )

    /** 不在眼前时答完了一轮、用户还没点开看的会话；只记在内存里，应用进程结束就没了。 */
    private val unread = mutableStateListOf<String>()

    /** 会话列表里这个会话的状态；只是历史记录的没有。忙闲看主机上的核心报的（[SessionList.activityOf]，别的客户端开的对话也在里面）。 */
    fun sessionStatus(sessionId: String): SessionStatus? {
        val core = sessionList.activityOf(sessionId)
        return SessionStatus.of(
            waiting = core?.activity == SessionStatus.Activity.Waiting,
            busy = core?.activity == SessionStatus.Activity.Answering,
            tasks = core?.tasks ?: 0,
            unread = sessionId in unread,
            alive = core?.activity != null,
        )
    }

    /** 这个会话的对话还在进行：在跑、等确认，或者后台任务没做完（主机上的核心报的）。批量删除跳过这些。 */
    fun isActive(sessionId: String): Boolean =
        sessionList.activityOf(sessionId)?.activity.let {
            it != null && it != SessionStatus.Activity.Idle
        }

    /** 主机上的核心说这几个会话各结束了一轮（可能是别的客户端开的）：不在眼前的记成有新回答。在主线程上调用。 */
    fun onTurnsEnded(sessions: List<String>) {
        for (session in sessions) if (session != current.sessionId && session !in unread)
            unread += session
    }

    /**
     * 环境检查完、就绪了（[EnvController.checkSetup]）：侧栏正看着要靠 Debian 的主机的话读会话列表和 Claude Code 的默认值。 直连的主机由
     * [onUiStarted] 管。在主线程上调用。
     */
    fun onEnvironmentReady() {
        platform.onLocalEnvironmentReady()
        if (needsDebian(backend)) {
            renewBlank()
            sessionList.refresh()
            refreshClaudeDefaults(backend)
        }
        openWhenReady?.let {
            openWhenReady = null
            openConversation(it)
        }
    }

    /**
     * 侧栏换到主机 [backend]：Claude Code 的默认值换成它的，会话列表也换成它的（列着全部主机时列表不变），当前对话还没开始的话换成它上面的新对话。
     * 别的主机上正在进行的对话留在后台照常跑完。列不列全部主机不归它管，见 [listOnly]、 [selectAllHosts]。在主线程上调用。
     */
    fun selectBackend(backend: String) {
        if (backend !in backends) return
        // 和存着的比，不和 [this.backend] 比：存着的那台刚删掉时它已经是手机本机，但列表、默认值还是那台的
        if (backend == rawBackend && current.backend == backend) return
        followBackend(backend)
        if (current.backend != backend) startNew()
    }

    /** 侧栏的会话列表只列主机 [backend] 的，侧栏也换到它（[selectBackend]）。在主线程上调用。 */
    fun listOnly(backend: String) {
        if (backend !in backends) return
        val wasAll = allHosts
        rawPaneAll = false
        // 换到别的主机时 followBackend 会换列表；还是这台就在这里收窄
        if (wasAll && backend == rawBackend) relist(backend)
        selectBackend(backend)
    }

    /** 侧栏的会话列表改成列全部主机的。新对话仍开在 [backend] 上，当前对话不动。在主线程上调用。 */
    fun selectAllHosts() {
        if (allHosts || remoteHosts.isEmpty()) return
        val listed = listedBackends
        rawPaneAll = true
        sessionList.listAll(backends - listed)
    }

    /** 会话列表换成只列主机 [backend] 的：已经读到的它的那些先留着，再重读。 */
    private fun relist(backend: String) {
        sessionList.listOnly(backend)
    }

    /**
     * 侧栏换成主机 [backend] 的：Claude Code 的默认值，会话列表换成它的（列着全部主机时列表不用换，只发 `backend` RPC 持久默认设备）。当前对话不动。
     */
    private fun followBackend(backend: String) {
        if (backend == rawBackend) return
        rawBackend = backend
        if (allHosts) deviceBridge?.selectBackend(backend) else relist(backend)
        refreshClaudeDefaults(backend)
    }

    /** 接收来自 Go `zeta-hub` 的 `state.devices` / `local_name` / `backend` / `listed` 投影补丁。在主线程上调用。 */
    internal fun applyHubDevices(patch: HubDevicesPatch) {
        val firstSync = !devicesSynced
        val before = hubRemoteHosts.associateBy { it.id }
        val prevLocalCwd = hubLocalDefaultCwd
        if (patch.devicesUpdated) {
            hubRemoteHosts = patch.remoteHosts.orEmpty()
            patch.localDefaultCwd?.let { hubLocalDefaultCwd = it }
            if (patch.localCustomName != null || patch.hasLocalDevice) {
                hubLocalCustomName = patch.localCustomName
            }
            syncDefaultHarnessesFromHub(patch.defaultHarnesses)
        }
        if (patch.localNameUpdated) hubLocalCustomName = patch.localName
        applyHubSelection(patch)
        if (patch.devicesUpdated || patch.full) devicesSynced = true
        if (patch.devicesUpdated) {
            reconcileHubHostChanges(before, hubRemoteHosts, firstSync, prevLocalCwd)
        } else if (patch.backendUpdated && current.backend != backend) {
            renewBlank()
        }
    }

    private fun applyHubSelection(patch: HubDevicesPatch) {
        if (patch.backendUpdated && !patch.backend.isNullOrEmpty()) {
            rawBackend = patch.backend
        }
        if (!patch.listedUpdated) return
        val hasDevices =
            if (patch.devicesUpdated) patch.hasLocalDevice || hubRemoteHosts.isNotEmpty()
            else hubRemoteHosts.isNotEmpty() || platform.local != null
        if (hasDevices) rawPaneAll = patch.listed.isNullOrEmpty()
    }

    private fun syncDefaultHarnessesFromHub(harnesses: Map<String, String>) {
        if (harnesses.isEmpty()) return
        harnesses.forEach { (id, harness) -> hubDefaultHarnesses[id] = harness }
    }

    private fun reconcileHubHostChanges(
        before: Map<String, RemoteHost>,
        after: List<RemoteHost>,
        firstSync: Boolean,
        prevLocalCwd: String?,
    ) {
        val afterIds = after.mapTo(HashSet()) { it.id }
        val removed = before.keys - afterIds
        if (!firstSync) {
            resetChangedHostModels(before, after)
        }
        if (firstSync || removed.isNotEmpty()) {
            cleanupRemovedHosts()
        }
        val cwdChanged =
            prevLocalCwd != hubLocalDefaultCwd ||
                after.any { host -> before[host.id]?.defaultCwd != host.defaultCwd }
        if (firstSync || cwdChanged || current.backend != backend) {
            renewBlank()
        }
        if (firstSync && directStarted && !needsDebian(backend)) {
            refreshClaudeDefaults(backend)
        }
    }

    private fun resetChangedHostModels(before: Map<String, RemoteHost>, after: List<RemoteHost>) {
        after
            .filter { it.id !in before }
            .forEach { host ->
                Harnesses.ALL.forEach { h ->
                    modelStates[harnessKey(host.id, h)] = DeviceModelState()
                }
            }
        after
            .filter { host ->
                before[host.id]?.let {
                    it.connected != host.connected || it.target != host.target || it.via != host.via
                } == true
            }
            .forEach { host -> Harnesses.ALL.forEach { h -> resetModels(host.id, h) } }
    }

    /** 离线/单测模式直接改远程主机清单。在主线程上调用。 */
    internal fun updateRemoteHosts(hosts: List<RemoteHost>) {
        val before = hubRemoteHosts.associateBy { it.id }
        hubRemoteHosts = hosts
        resetChangedHostModels(before, hosts)
        cleanupRemovedHosts()
    }

    /**
     * 远程主机清单变了：删掉的主机上的对话收掉，Claude Code 在那台上报的模型、那台上的定时任务和通知触发规则一起删； 正看着的那台删了就回到手机本机；
     * 还没开始的新对话按（可能改过的）默认工作目录重建。在主线程上调用。
     */
    private fun cleanupRemovedHosts() {
        val ids = backends.toSet()
        val gone = liveConversations.filter { it.backend !in ids }
        if (gone.isNotEmpty()) {
            for (conversation in gone) parked.remove(conversation)
            gone.forEach { it.shutdown() }
            if (current.backend !in ids) current = blank()
            platform.prunePhones()
        }
        modelStates.keys.retainAll { it.backend in ids }
        quotas.filterKeys { it.backend !in ids }.values.forEach(QuotaService::close)
        quotas.keys.retainAll { it.backend in ids }
        accountServices.keys.retainAll { it.backend in ids }
        hubClaudeLocals.keys.retainAll { it == Backends.LOCAL || it in ids }
        hubDefaultHarnesses.keys.retainAll { it == Backends.LOCAL || it in ids }
        platform.hostsRemoved(ids)
        if (rawBackend !in ids) {
            selectBackend(backends.firstOrNull() ?: Backends.LOCAL)
        } else {
            renewBlank()
        }
    }

    /** 已经照核心报的忙闲打开过的会话（[openRunning]）：每个只打开一次。只在主线程上用。 */
    private val openedFromActivity = HashSet<String>()

    /**
     * 核心推来了主机 [backend] 上各会话的忙闲（[SessionList.activityReceived]）。在进行（[SessionActivity.active]）、
     * 这里却还没有对话对象的会话，比如应用被回收重开后核心接着跑的那些，按会话号打开放在后台（conv.open 拿到的就是核心里接着的那个），
     * 提醒和胶囊才跟得上它；当前对话不换。每个会话只打开一次。 这里自己的新对话还在进行、还没拿到会话号时，核心报的忙着的会话可能就是它，这次先不打开，等下一次推来。在主线程上调用。
     */
    fun openRunning(backend: String, sessions: Map<String, SessionActivity>) {
        if (conversationBridge != null) return
        if (liveConversations.any { it.backend == backend && it.sessionId == null && it.active })
            return
        val running = sessions.filter { (session, activity) ->
            activity.active && session !in openedFromActivity && findConversation(session) == null
        }
        if (running.isEmpty()) return
        for (session in running.keys) {
            openedFromActivity += session
            val summary =
                sessionList.sessions.firstOrNull { it.id == session && it.backend == backend }
            // 列表里还没有它时，工作目录和标题等核心推来
            park(
                summary?.let(::conversationOf)
                    ?: Conversation(
                        this,
                        defaultCwd(backend),
                        session,
                        "",
                        null,
                        backend = backend,
                        harness = defaultHarness(backend),
                    ),
            )
        }
        onActivityChanged()
    }

    /** 换上一个新对话，开在侧栏正看着的主机上，工作目录是 [cwd]（默认用那台主机的）。 */
    fun startNew(cwd: String? = null) {
        val next = if (cwd == null) blank() else blank(cwd = cwd)
        replaceCurrent(next)
        next.ensureOpened()
    }

    /**
     * 结束当前对话（[Conversation.shutdown]），界面换成空的新对话。和 [startNew] 的差别只在对话还在进行时：
     * 这里一并停掉，那边留在后台跑完。会话正被别处占着的（[Conversation.blockedByExternal]，比如终端、tmux 里开着的）， 那边的 Claude Code
     * 进程也结束（[SessionList.endElsewhere]）。在主线程上调用。
     */
    fun endCurrent() {
        val leaving = current
        replaceCurrent(blank(), end = true)
        val sessionId = leaving.sessionId
        if (leaving.blockedByExternal && sessionId != null)
            sessionList.endElsewhere(sessionId, leaving.backend)
    }

    /**
     * 换了环境（[EnvController.redetect]）：要靠 Debian 的主机上的会话都不再接着用，进程和后台屏幕一并收掉， 当前对话是其中之一的话换上一个空的新对话。Zeta
     * 直连的主机上的对话不受影响。在主线程上调用。
     */
    fun dropConversations() {
        backends.filter(::needsDebian).forEach { id ->
            Harnesses.ALL.forEach { h -> resetModels(id, h, reread = false) }
        }
        val dropped = liveConversations.filter { needsDebian(it.backend) }
        val bridge = conversationBridge
        if (bridge != null) {
            dropped.forEach { it.detachLocally() }
        } else {
            dropped.forEach { it.leave() }
        }
        parked.removeAll(dropped)
        if (current in dropped) current = blank()
        platform.dropPhones(liveConversations.mapNotNullTo(HashSet()) { it.phoneSession })
        bridge?.dropDebianConversations()
        if (needsDebian(backend)) sessionList.clear()
    }

    /** 要靠 Debian 的主机上有对话在进行：在回答、等你确认，或还有后台任务在跑（换环境会把它们一起收掉）。 */
    val conversationsWorking: Boolean
        get() = liveConversations.any { it.active && needsDebian(it.backend) }

    /**
     * 主机 [backend] 上换 Claude 账号前：关掉那台上闲着的对话背后的 Claude Code 进程（内容不丢，下次发消息时用 --resume 接上）。
     * 有对话在进行时什么都不做，返回 false。在主线程上调用。
     */
    fun closeIdleConversations(backend: String, harness: String? = null): Boolean {
        if (!canChangeLogin(backend, harness)) return false
        val matches = onHost(backend, harness)
        if (matches(current)) current.shutdown()
        val there = parked.filter(matches)
        there.forEach { it.shutdown() }
        parked.removeAll(there)
        platform.prunePhones()
        return true
    }

    /**
     * 主机 [backend] 上指定工具没有对话在进行（手机本机还要没在装、维护环境），能动那台的登录状态。只看那台自己对应工具的对话： 经手机 Debian
     * 连的远程主机用的是它自己的登录，那边的对话不挡手机本机换号。
     */
    fun canChangeLogin(backend: String, harness: String? = null): Boolean {
        val matches = onHost(backend, harness)
        return liveConversations.none { it.active && matches(it) } &&
            (backend != Backends.LOCAL || platform.local?.working != true)
    }

    /** 挑出主机 [backend] 上的对话；给了 [harness] 时只要用它的。 */
    private fun onHost(backend: String, harness: String?): (Conversation) -> Boolean {
        val target = harness?.let(Harnesses::normalize)
        return {
            it.backend == backend && (target == null || Harnesses.normalize(it.harness) == target)
        }
    }

    fun open(summary: SessionSummary) {
        if (current.sessionId == summary.id) return
        val next = parkedFor(summary.id) ?: conversationOf(summary)
        replaceCurrent(next)
        followBackend(current.backend)
        conversationBridge?.openSession(
            conversation = next,
            backend = summary.backend,
            sessionId = summary.id,
            file = summary.file.ifBlank { null },
            cwd = next.cwd,
            title = next.title,
            harness = summary.harness,
        )
    }

    /** 按会话列表里的 [summary] 打开的对话对象（建好就 conv.open）。 */
    private fun conversationOf(summary: SessionSummary) =
        Conversation(
            this,
            summary.cwd.ifBlank { defaultCwd(summary.backend) },
            summary.id,
            summary.title.ifBlank { summary.shownPreview.take(40) },
            summary.file,
            backend = summary.backend,
            harness = summary.harness,
        )

    /**
     * 从当前对话 [turnItemId] 所在那一轮之后分支（这一轮里的任何一项都行，界面传用户消息的）：切到一个新对话，先显示到那一轮为止的内容，原对话不动（核心的 conv.fork）。
     * 新会话由 Claude Code 从原会话复制，发出第一条消息后才写出记录、出现在侧栏里。
     */
    fun branch(turnItemId: String) {
        val source = current
        if (source.sessionId == null || !source.canRewind) return
        val child =
            Conversation(
                this,
                source.cwd,
                sessionId = null,
                title = "",
                historyFile = null,
                backend = source.backend,
                fork = Conversation.Fork(source, turnItemId),
                harness = source.harness,
            )
        replaceCurrent(child)
        conversationBridge?.fork(child, turnItemId)
    }

    /**
     * 胶囊上的“在 Zeta 中打开”：切到会话 [key]（sessionId，新对话用它的 key）。
     * 还在后台跑的直接接过来；已经收掉的按会话列表重新打开；都找不到就不动。在主线程上调用。
     */
    fun openConversation(key: String) {
        val running = findConversation(key)
        if (running === current) return
        if (running != null) {
            replaceCurrent(running)
            // 别的主机上的对话：侧栏跟过去，接着开的新对话也在那台上
            followBackend(running.backend)
            running.sessionId?.let { sid ->
                conversationBridge?.openSession(
                    conversation = running,
                    backend = running.backend,
                    sessionId = sid,
                    file = null,
                    cwd = running.cwd,
                    title = running.title,
                    harness = running.harness,
                )
            }
            return
        }
        val listed = sessionList.sessions.filter { it.id == key }.maxByOrNull { it.updated }
        when {
            listed != null -> open(listed)
            !sessionList.lookup(key, ::open) -> openWhenReady = key
        }
    }

    /** 冷启动时 Debian 环境还没就绪、哪台主机都查不了的会话（[openConversation]）：环境就绪（[onEnvironmentReady]）后再打开一次。 */
    private var openWhenReady: String? = null

    /** 会话 [key]（sessionId，新对话用它的 key）当前或在后台的那个对话对象；没有就是 null。 */
    fun findConversation(key: String): Conversation? =
        if (current.sessionId == key || current.key == key) current else parkedFor(key)

    /** 放进切走的对话（定时任务在后台起的、切走时还在进行的）：不切换界面上的当前对话，跑完照常收掉。在主线程上调用。 */
    fun park(conversation: Conversation) {
        if (conversation !in parked) parked += conversation
    }

    /**
     * 侧栏里结束会话 [list]（长按菜单或多选的「结束」，同终端里的 /exit），已经结束的跳过：正看着的照顶栏的结束对话收掉
     * （[endCurrent]），切到后台的结束进程，在别处运行的停掉那边的进程，这边没开着的请那台的核心结束（[SessionList.end]）。 对话内容都保留。在主线程上调用。
     */
    fun endSessions(list: List<SessionSummary>) {
        val batchForHub = ArrayList<SessionSummary>()
        for (session in list.filter { it.live }) {
            val open = findConversation(session.id)?.takeIf { it.backend == session.backend }
            when {
                open === current -> endCurrent()
                session.external ->
                    if (sessionList.hubDriven) batchForHub += session
                    else sessionList.endElsewhere(session.id, session.backend)
                open != null -> closeParked(open)
                else ->
                    if (sessionList.hubDriven) batchForHub += session
                    else sessionList.end(session.id, session.backend)
            }
        }
        if (batchForHub.isNotEmpty()) sessionList.end(batchForHub)
        platform.prunePhones()
    }

    /** 会话 [ids] 要删了（[SessionList.delete]）：开着的对话收掉，后台屏幕一并收掉。在主线程上调用。 */
    fun closeSessions(ids: Set<String>) {
        if (current.sessionId in ids) replaceCurrent(blank(), end = true)
        parked.filter { it.openKey in ids }.forEach(::closeParked)
        unread.removeAll(ids)
        platform.prunePhones(ids)
    }

    /** 结束切到后台的对话 [conversation] 的进程，不再拿着它。在主线程上调用。 */
    private fun closeParked(conversation: Conversation) {
        parked.remove(conversation)
        conversation.shutdown()
    }

    /**
     * 换上 [next] 作当前对话。原来那个：[end] 时结束进程；闲着时不再接着（[Conversation.leave]，进程留给那台主机的闲置超时）；
     * 还在进行的（包括有后台任务的）留在后台跑完。 在主线程上调用。
     */
    private fun replaceCurrent(next: Conversation, end: Boolean = false) {
        val leaving = current
        if (end || !leaving.active) {
            parked.remove(leaving)
            if (end) leaving.shutdown() else leaving.leave()
        } else {
            park(leaving)
        }
        parked.remove(next)
        next.sessionId?.let(unread::remove)
        current = next
        platform.prunePhones()
    }

    /**
     * 对话 [conversation] 的会话号从 [from] 换成了 [to]（新对话拿到会话号、/clear 换了新会话；还没有会话号时用对话的 key）。
     * 按会话登记的都在这里换键：手机工具（之后重新打开才找得回那块后台屏幕）、输入栏草稿；切走的对话按 openKey 找，不用换。
     * 新加按会话登记的东西也在这里跟着换（SessionRekeyTest 核对）。在主线程上调用。
     */
    fun sessionChanged(conversation: Conversation, from: String, to: String) {
        conversation.phoneSession?.let { platform.rekeyPhone(it, from, to) }
        drafts.rekey(conversation, from, to)
        if (unread.remove(from)) unread += to
    }

    /** 对话的这一轮就要结束（还没清 busy 和手机工具的状态），[text] 是胶囊上停留的那一句（“已完成”）。在主线程上调用。 */
    fun onTurnEnding(conversation: Conversation, text: String) =
        platform.alerts.turnEnding(conversation, text)

    /**
     * 一轮结束了：切走的对话闲下来就收掉，提醒交给 [alerts]，会话列表里这个会话重读。[stopped]：这一轮是用户叫停的；[text]
     * 是结束的那一句（“已完成”“出错了”“已中断”）。
     */
    fun onTurnFinished(
        conversation: Conversation,
        stopped: Boolean = false,
        text: String = Strings.coreTurnDone(),
    ) {
        retireWhenIdle(conversation)
        if (conversation !== current && !stopped) markUnread(conversation)
        platform.alerts.turnFinished(conversation, stopped, text)
        // 侧栏列的是别的主机的话，这一轮没改到它
        if (conversation.backend !in listedBackends) return
        // 有会话编号的，中枢会推来它的新列表项，不用重读
        if (conversation.sessionId == null) sessionList.refresh()
    }

    private fun markUnread(conversation: Conversation) {
        val session = conversation.sessionId ?: return
        if (session !in unread) unread += session
    }

    /** 闲着的对话最后一个后台任务也结束了（这一轮早已结束）。 */
    fun onBackgroundTasksDone(conversation: Conversation) = retireWhenIdle(conversation)

    /**
     * 没人看着（切走了，或 Zeta 不在前台，[isWatching]）又没事（没有进行中的一轮、没有后台任务、没有等确认的调用，[Conversation.active]）
     * 的对话就放开（[Conversation.leave]），内容不丢，下次发消息时接上。放开以后它背后的 Claude Code 进程多久结束只看那台主机的闲置超时
     * （docs/core.md「主机」的 system.idle），和 Zeta 在不在、被没被系统回收都无关：托管的进程不随应用退出。 稍等一下再看：后台任务跑完后 Claude Code
     * 会紧接着自己另起一轮汇报结果（实测不到 0.2 秒），立刻放开就把这一轮掐掉了； 起了新的一轮、或这时又回来看着了的，等下一次再说。
     */
    private fun retireWhenIdle(conversation: Conversation) {
        main.postDelayed(
            {
                if (!isWatching(conversation) && !conversation.active) {
                    if (conversation !== current) parked.remove(conversation)
                    conversation.leave()
                    platform.prunePhones()
                }
            },
            RETIRE_DELAY_MS,
        )
    }

    /** 对话等着用户回答的请求变了（来了、处理掉了、撤回了）：提醒交给 [alerts]，胶囊和对话那条通知跟着更新。在主线程上调用。 */
    fun onPendingChanged(conversation: Conversation) {
        onActivityChanged()
        platform.alerts.pendingChanged(conversation)
    }

    /** 对话的活动变了：交给平台（手机上据此保持前台服务、更新对话那条通知和胶囊）。 */
    fun onActivityChanged() = platform.activityChanged()

    init {
        // 放在各项之后：平台这时才开始监听网络、生命周期并挂载中枢桥接，它们可能马上回调 hub
        platform.started()
        // 离线/单测模式（无中枢桥接）启动时即清理残留定时任务与通知规则；有中枢桥接时待首份 state.devices 到达后清理
        if (deviceBridge == null) platform.hostsRemoved(backends.toSet())
    }

    /** 通知栏的“停止”：打断所有正在回答的对话，和聊天页的停止键一样。 */
    fun interruptAll() {
        liveConversations.filter { it.busy }.forEach { it.interrupt() }
    }

    /**
     * 一台设备一个工具的配置页状态（[modelStates]）。来源变了整个换一个新对象，对象本身就是版本（[modelEpoch]）： 旧的读取回来对不上现在的对象就丢掉。只在主线程上改。
     *
     * [initial]：从启动起没作废过的那一份（第一次用到时建的）。
     */
    private class DeviceModelState(val initial: Boolean = false) {
        /** 那台工具设置里新对话的默认值；还没读到时为 null。 */
        var defaults by mutableStateOf<ClaudeDefaults?>(null)

        /** 中枢 `claudecfg.models` 返回的模型来源与清单；还没读到时为 null（按 [HubModelChoices.UNKNOWN] 处理）。 */
        var choices by mutableStateOf<HubModelChoices?>(null)

        /** 正在读默认值、模型清单的那一次（[readOnce]），没在读是 null。 */
        var readingDefaults by mutableStateOf<Any?>(null)
        var readingChoices by mutableStateOf<Any?>(null)
    }

    companion object {
        /** 没人看着又闲着的对话等多久再放开（[retireWhenIdle]）。 */
        const val RETIRE_DELAY_MS = 5_000L
    }
}
