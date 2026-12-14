package com.dzshzx.zeta.core

import androidx.annotation.VisibleForTesting
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import com.dzshzx.zeta.core.claude.ClaudeConfigCore
import com.dzshzx.zeta.core.claude.ClaudeDefaults
import com.dzshzx.zeta.core.hub.AddedHost
import com.dzshzx.zeta.core.hub.BusySendModes
import com.dzshzx.zeta.core.hub.DeviceCheckResult
import com.dzshzx.zeta.core.hub.HubBridge
import com.dzshzx.zeta.core.hub.HubClaudeLocal
import com.dzshzx.zeta.core.hub.HubDevicesPatch
import com.dzshzx.zeta.core.hub.HubEffortConfig
import com.dzshzx.zeta.core.hub.HubModelChoices
import com.dzshzx.zeta.core.hub.HubPrefs
import com.dzshzx.zeta.core.hub.HubPrefsPatch
import com.dzshzx.zeta.core.hub.RemoteDirPickerMode
import com.dzshzx.zeta.core.hub.RemoteDirPickerSnapshot
import com.dzshzx.zeta.i18n.Strings
import java.util.concurrent.ConcurrentHashMap
import java.util.concurrent.atomic.AtomicLong
import kotlin.concurrent.thread
import kotlin.reflect.KMutableProperty1

/** 强类型备份导入同步载荷：用于在备份写盘完成后一次性同步内存缓存并推进对应域写代次。 */
data class HubImportedSettings(
    val darkSet: Boolean = false,
    val dark: Boolean? = null,
    val autoLoadRemoteImages: Boolean? = null,
    val wrapLines: Boolean? = null,
    val busySendMode: String? = null,
    val pinnedSessions: Set<String>? = null,
    val autoCompact: Boolean? = null,
    val autoCompactPercentSet: Boolean = false,
    val autoCompactPercent: Int? = null,
    val autoTitle: Boolean? = null,
    val localCwd: String? = null,
    val defaultHarness: String? = null,
) {
    val hasPrefsChanges: Boolean
        get() = darkSet || autoLoadRemoteImages != null || wrapLines != null || busySendMode != null

    val hasLocalClaudeChanges: Boolean
        get() = autoCompact != null || autoCompactPercentSet || autoTitle != null

    companion object {
        /** 从设置备份核心产出的键表构造强类型导入对象（过渡兼容既有 `SettingsBackupScreen` 调用）。 */
        fun fromWrites(writes: Map<String, Any?>): HubImportedSettings =
            HubImportedSettings(
                darkSet = "dark" in writes,
                dark = writes["dark"] as? Boolean,
                autoLoadRemoteImages = writes["autoLoadRemoteImages"] as? Boolean,
                wrapLines = writes["wrapLines"] as? Boolean,
                busySendMode = (writes["busySendMode"] as? String)?.let(BusySendModes::normalize),
                pinnedSessions =
                    if ("pinnedSessions" in writes) {
                        (writes["pinnedSessions"] as? Set<*>)
                            .orEmpty()
                            .filterIsInstance<String>()
                            .toSet()
                    } else {
                        null
                    },
                autoCompact = writes["autoCompact"] as? Boolean,
                autoCompactPercentSet = "autoCompactPercent" in writes,
                autoCompactPercent = writes["autoCompactPercent"] as? Int,
                autoTitle = writes["autoTitle"] as? Boolean,
                localCwd = writes["cwd"] as? String,
                defaultHarness = (writes["defaultHarness"] as? String)?.let(Harnesses::normalize),
            )
    }
}

internal data class DeviceHarnessKey(val backend: String, val harness: String)

/** 统一单一写代次防旧器：按域键（偏好、单设备本地 Claude 选项、设备工具模型状态）维护单调递增写代次，避免晚到的异步读取结果覆盖最新修改。 */
internal class SettingsWriteGenerations {
    private val gens = ConcurrentHashMap<String, AtomicLong>()

    fun current(domain: String): Long = gens[domain]?.get() ?: 0L

    fun advance(domain: String): Long =
        gens.computeIfAbsent(domain) { AtomicLong(0L) }.incrementAndGet()

    fun isCurrent(domain: String, expected: Long): Boolean = current(domain) == expected

    fun removePrefix(prefix: String) {
        gens.keys.removeIf { it.startsWith(prefix) }
    }

    companion object {
        const val PREFS = "prefs"

        fun localClaude(backend: String): String = "claude_local:$backend"

        fun defaultHarness(backend: String): String = "default_harness:$backend"

        fun idle(backend: String): String = "idle:$backend"

        fun model(backend: String, harness: String): String =
            "model:$backend:${Harnesses.normalize(harness)}"
    }
}

/**
 * 设备与设置缓存深度模块：统一管理远程主机清单、本机名与默认目录、侧栏选中设备、中枢偏好、本地 Claude 选项、 模型清单与新对话默认值，并以
 * [SettingsWriteGenerations] 单一写代次保护所有异步回写不覆盖最新修改。
 */
class DeviceSettingsStore
internal constructor(
    private val settings: Settings,
    private val deviceNameProvider: () -> String = { "Android" },
    private val isLocalDebianReady: () -> Boolean = { settings.env != null },
    private val localHomeProvider: () -> String? = { settings.env?.home },
    private val localEnvDefaultCwdProvider: () -> String? = { settings.env?.defaultCwd },
    private val bridgeProvider: () -> HubBridge? = { null },
    private val configCoreProvider: (backend: String, harness: String) -> ClaudeConfigCore =
        { backend, harness ->
            ClaudeConfigCore(Harnesses.normalize(harness)) { method, params, timeoutMs ->
                val active = bridgeProvider() ?: throw ServeError(Strings.coreNotConnected())
                active.callCore(backend, method, params, timeoutMs)
            }
        },
    private val onHostWorkingQuery: (String) -> Boolean = { false },
    private val onReleaseHost: (String) -> Unit = {},
    private val onDisconnectHost: (RemoteHost) -> Unit = {},
    private val onReconnectHost: (String) -> Unit = {},
    private val onCleanupRemovedHosts: (Set<String>) -> Unit = {},
    private val onRenewBlank: () -> Unit = {},
    private val onStartNew: () -> Unit = {},
    private val onSelectCurrentBackendIfUnusable: (String) -> Unit = {},
    private val onCurrentBackend: () -> String = { Backends.LOCAL },
    private val onRelistBackend: (String) -> Unit = {},
    private val onListAllSessions: () -> Unit = {},
    private val onApplyImportedSessionState: (pins: Set<String>?) -> Unit = {},
    private val onDirectStartedQuery: () -> Boolean = { false },
    private val onDeleteImportedKeyFromStore: (String) -> Unit = {},
) {
    private val main = MainHandler()

    internal val writeGens = SettingsWriteGenerations()

    /** 中枢设备清单是否已同步过至少一次全量/设备快照（可观察，供聊天页等待首帧设备态后再开空白对话）。 */
    var devicesSynced by mutableStateOf(false)
        internal set

    /** 中枢用户偏好（`prefs`）是否已同步过至少一次。 */
    @Volatile
    var prefsSynced: Boolean = false
        internal set

    private var hubRemoteHosts by mutableStateOf<List<RemoteHost>>(emptyList())
    private var hubLocalCustomName by mutableStateOf<String?>(null)
    private var hubLocalDefaultCwd by mutableStateOf<String?>(null)
    private var rawBackend by mutableStateOf(Backends.LOCAL)
    private var rawPaneAll by mutableStateOf(false)
    private var hubDarkTheme by mutableStateOf(settings.darkThemeCache)
    private var hubAutoLoadRemoteImages by mutableStateOf(false)
    private var hubWrapLines by mutableStateOf(true)
    private var hubBusySendMode by mutableStateOf(BusySendModes.AFTER_STEP)
    private val hubClaudeLocals = mutableStateMapOf<String, HubClaudeLocal>()
    private val hubDefaultHarnesses = mutableStateMapOf<String, String>()
    private val hubCoreIdleMinutes = mutableStateMapOf<String, Int>()
    private val hubNeedsDebian = mutableStateMapOf<String, Boolean>()
    private var descriptions by mutableStateOf<Map<DeviceHarnessKey, HarnessDesc>>(emptyMap())
    private val modelStates = mutableStateMapOf<DeviceHarnessKey, DeviceModelState>()

    /** 当前所有远程主机（由中枢 `state.devices` 投影）。 */
    val remoteHosts: List<RemoteHost>
        get() = hubRemoteHosts

    /** 外观深浅色（null 跟随系统，true 深色，false 浅色）。 */
    val darkTheme: Boolean?
        get() = hubDarkTheme

    /** 回答里的网络图片是否自动加载。 */
    val autoLoadRemoteImages: Boolean
        get() = hubAutoLoadRemoteImages

    /** 代码块、改动对比与等宽文本框是否自动折行。 */
    val wrapLines: Boolean
        get() = hubWrapLines

    /** 回复进行中发新消息的默认行为（after_step 当前步骤完成后 / interrupt 立即打断 / after_turn 整轮回复完成后）。 */
    val busySendMode: String
        get() = hubBusySendMode

    /** 侧栏正看着的主机；已删除时回退第一台可用主机。 */
    val backend: String
        get() = rawBackend.takeIf { it in backends } ?: backends.firstOrNull() ?: Backends.LOCAL

    /** 侧栏会话列表是否列出全部主机。 */
    val allHosts: Boolean
        get() = rawPaneAll && remoteHosts.isNotEmpty()

    /** 侧栏会话列表当前列出的主机集合。 */
    val listedBackends: List<String>
        get() = if (allHosts) backends else listOf(backend)

    /** 全部主机：手机本机在前，随后是远程主机。 */
    val backends: List<String>
        get() = listOf(Backends.LOCAL) + remoteHosts.map { it.id }

    /** 添加远程主机默认连法。 */
    val defaultVia: RemoteHost.Via
        get() = RemoteHost.Via.Direct

    fun remoteHost(id: String): RemoteHost? = remoteHosts.firstOrNull { it.id == id }

    /** 主机 [backend] 是否依赖手机本机 Debian 环境：优先中枢下发字段，缺省回退 `backend == Backends.LOCAL`。 */
    internal fun needsDebian(backend: String): Boolean =
        hubNeedsDebian[backend] ?: (backend == Backends.LOCAL)

    fun usable(backend: String): Boolean {
        if (backend !in backends) return false
        if (remoteHost(backend)?.connected == false) return false
        return !needsDebian(backend) || isLocalDebianReady()
    }

    /** 同 [unavailable]，可用时也给一句通用兜底原因。 */
    fun unavailableReason(backend: String): String =
        unavailable(backend) ?: Strings.coreNoLinuxEnv()

    /** 主机 [backend] 不可用原因；可用返回 null。 */
    fun unavailable(backend: String): String? {
        if (usable(backend)) return null
        val host = remoteHost(backend)
        return when {
            backend == Backends.LOCAL -> Strings.coreHubNoLinuxEnv()
            host == null -> Strings.coreHubHostRemoved()
            !host.connected -> Strings.coreHubHostOff(host.name)
            else -> Strings.coreHubHostNoDebian(host.name)
        }
    }

    fun setDarkTheme(dark: Boolean?) {
        writeGens.advance(SettingsWriteGenerations.PREFS)
        hubDarkTheme = dark
        settings.updateDarkThemeCache(dark)
        bridgeProvider()?.config?.setPrefs(HubPrefsPatch(darkSet = true, dark = dark))
    }

    fun setAutoLoadRemoteImages(enabled: Boolean) {
        writeGens.advance(SettingsWriteGenerations.PREFS)
        hubAutoLoadRemoteImages = enabled
        bridgeProvider()?.config?.setPrefs(HubPrefsPatch(autoLoadRemoteImages = enabled))
    }

    fun setWrapLines(enabled: Boolean) {
        writeGens.advance(SettingsWriteGenerations.PREFS)
        hubWrapLines = enabled
        bridgeProvider()?.config?.setPrefs(HubPrefsPatch(wrapLines = enabled))
    }

    fun setBusySendMode(mode: String) {
        val normalized = BusySendModes.normalize(mode)
        writeGens.advance(SettingsWriteGenerations.PREFS)
        hubBusySendMode = normalized
        bridgeProvider()?.config?.setPrefs(HubPrefsPatch(busySendMode = normalized))
    }

    /** 接收中枢 `prefs` 快照并单向刷新冷启动主题缓存；若 [expectedGen] 已过期则忽略。在主线程调用。 */
    internal fun applyHubPrefs(prefs: HubPrefs, expectedGen: Long? = null) {
        if (
            expectedGen != null && !writeGens.isCurrent(SettingsWriteGenerations.PREFS, expectedGen)
        ) {
            return
        }
        hubDarkTheme = prefs.dark
        settings.updateDarkThemeCache(prefs.dark)
        hubAutoLoadRemoteImages = prefs.autoLoadRemoteImages
        hubWrapLines = prefs.wrapLines
        hubBusySendMode = prefs.busySendMode
        prefsSynced = true
    }

    /** 核心推送缓存的该主机闲置自动结束时长（分钟）；尚未收到该主机核心推送时为 null。 */
    fun coreIdleMinutes(backend: String): Int? = hubCoreIdleMinutes[backend]

    /** 只接收该主机最近一次闲置时长请求的结果。新的读写或设备推送都会使旧回调失效。 */
    internal fun beginIdleRequest(backend: String): (Int) -> Unit {
        val domain = SettingsWriteGenerations.idle(backend)
        val generation = writeGens.advance(domain)
        return { minutes ->
            if (writeGens.isCurrent(domain, generation)) hubCoreIdleMinutes[backend] = minutes
        }
    }

    fun claudeLocal(backend: String): HubClaudeLocal =
        hubClaudeLocals[backend]
            ?: HubClaudeLocal(
                autoCompact = true,
                compactPercent = null,
                autoTitle = true,
                cwd = defaultCwd(backend),
            )

    fun setLocalClaude(
        backend: String,
        autoCompact: Boolean? = null,
        compactPercent: Int? = null,
        clearCompactPercent: Boolean = false,
        autoTitle: Boolean? = null,
        harness: String? = null,
    ) {
        writeGens.advance(SettingsWriteGenerations.localClaude(backend))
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
        bridgeProvider()
            ?.config
            ?.setLocalClaude(
                backend = backend,
                autoCompact = autoCompact,
                compactPercent = compactPercent,
                clearCompactPercent = clearCompactPercent,
                autoTitle = autoTitle,
                harness = harness,
            )
    }

    /** 接收中枢 `claudecfg.local` / `claudecfg.setlocal` 返回；若 [expectedGen] 已过期则忽略。在主线程调用。 */
    internal fun applyHubClaudeLocal(
        backend: String,
        local: HubClaudeLocal,
        expectedGen: Long? = null,
    ) {
        val domain = SettingsWriteGenerations.localClaude(backend)
        if (expectedGen != null && !writeGens.isCurrent(domain, expectedGen)) return
        hubClaudeLocals[backend] = local
    }

    fun defaultHarness(backend: String): String = hubDefaultHarnesses[backend] ?: Harnesses.DEFAULT

    fun setDefaultHarness(backend: String, harness: String) {
        val normalized = Harnesses.normalize(harness)
        hubDefaultHarnesses[backend] = normalized
        bridgeProvider()?.config?.setDefaultHarness(backend, normalized, ifUnset = false)
    }

    fun setDefaultHarnessIfUnset(backend: String, harness: String) {
        val normalized = Harnesses.normalize(harness)
        if (backend !in hubDefaultHarnesses) hubDefaultHarnesses[backend] = normalized
        bridgeProvider()?.config?.setDefaultHarness(backend, normalized, ifUnset = true)
    }

    /** 强类型备份导入写盘完成后同步内存状态并推进对应写代次（不重复发 RPC）。在主线程调用。 */
    fun applyImported(imported: HubImportedSettings) {
        if (imported.hasPrefsChanges) {
            writeGens.advance(SettingsWriteGenerations.PREFS)
        }
        if (imported.darkSet) {
            hubDarkTheme = imported.dark
            settings.updateDarkThemeCache(imported.dark)
        }
        imported.autoLoadRemoteImages?.let { hubAutoLoadRemoteImages = it }
        imported.wrapLines?.let { hubWrapLines = it }
        imported.busySendMode?.let { hubBusySendMode = BusySendModes.normalize(it) }
        onApplyImportedSessionState(imported.pinnedSessions)
        if (imported.hasLocalClaudeChanges) {
            writeGens.advance(SettingsWriteGenerations.localClaude(Backends.LOCAL))
            val cur = claudeLocal(Backends.LOCAL)
            hubClaudeLocals[Backends.LOCAL] =
                cur.copy(
                    autoCompact = imported.autoCompact ?: cur.autoCompact,
                    compactPercent =
                        if (imported.autoCompactPercentSet) imported.autoCompactPercent
                        else cur.compactPercent,
                    autoTitle = imported.autoTitle ?: cur.autoTitle,
                )
        }
        imported.localCwd?.let { hubLocalDefaultCwd = it }
        imported.defaultHarness?.let {
            hubDefaultHarnesses[Backends.LOCAL] = Harnesses.normalize(it)
        }
    }

    fun addRemoteHost(
        target: String,
        via: RemoteHost.Via,
        probe: RemoteHosts.Probe.Ok,
    ): Result<AddedHost> {
        val bridge =
            bridgeProvider()?.sessions
                ?: return Result.failure(IllegalStateException("hub bridge not attached"))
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
                codex = probe.codex,
                system = probe.system,
            )
        }
    }

    fun onRemoteHostAdded(added: AddedHost) {
        val host = added.host
        if (hubRemoteHosts.none { it.id == host.id }) hubRemoteHosts = hubRemoteHosts + host
        Harnesses.ALL.forEach { h -> initFreshModelState(host.id, h) }
        val before = defaultHarness(host.id)
        hubDefaultHarnesses[host.id] = added.defaultHarness
        hubNeedsDebian[host.id] = added.needsDebian
        if (before != added.defaultHarness && onCurrentBackend() == host.id) onRenewBlank()
        onSelectCurrentBackendIfUnusable(host.id)
    }

    fun removeRemoteHost(id: String) {
        if (remoteHost(id) == null) return
        hubRemoteHosts = hubRemoteHosts.filterNot { it.id == id }
        cleanupRemovedDeviceCaches()
        bridgeProvider()?.sessions?.removeDevice(id)
    }

    fun changeViaRemote(
        id: String,
        via: RemoteHost.Via,
        target: String,
        hostKey: String?,
        key: String? = null,
    ): Result<Unit> {
        val bridge =
            bridgeProvider()?.sessions
                ?: return Result.failure(IllegalStateException("hub bridge not attached"))
        return bridge.setDeviceVia(id, via, target, hostKey, key)
    }

    fun applyViaChanged(
        id: String,
        via: RemoteHost.Via,
        target: String,
        hostKey: String?,
        key: String? = null,
    ): Boolean {
        val host = remoteHost(id) ?: return false
        if (onHostWorkingQuery(id)) return false
        onReleaseHost(id)
        val updated =
            host.copy(
                via = via,
                target = target,
                hostKey = hostKey.takeIf { via == RemoteHost.Via.Direct },
                key = key?.takeIf { via == RemoteHost.Via.Direct && it.isNotEmpty() },
            )
        hubRemoteHosts = hubRemoteHosts.map { if (it.id == id) updated else it }
        hubNeedsDebian[id] = via == RemoteHost.Via.Debian
        Harnesses.ALL.forEach { h -> resetModels(id, h) }
        return true
    }

    fun trustHostKey(id: String, hostKey: String) {
        val host = remoteHost(id) ?: return
        if (host.via != RemoteHost.Via.Direct || host.hostKey == hostKey) return
        hubRemoteHosts = hubRemoteHosts.map {
            if (it.id == id) it.copy(hostKey = hostKey) else it
        }
        bridgeProvider()?.sessions?.trustHostKey(id, hostKey)
    }

    fun setHostKey(id: String, key: String?) {
        val clean = key?.trim()?.ifEmpty { null }
        val host = remoteHost(id) ?: return
        if (host.via != RemoteHost.Via.Direct || host.key == clean) return
        hubRemoteHosts = hubRemoteHosts.map { if (it.id == id) it.copy(key = clean) else it }
        bridgeProvider()?.sessions?.setDeviceKey(id, clean)
    }

    fun hostsUsingKey(keyId: String): List<RemoteHost> = remoteHosts.filter {
        it.via == RemoteHost.Via.Direct && it.key == keyId
    }

    fun deleteImportedKey(keyId: String) {
        onDeleteImportedKeyFromStore(keyId)
        if (hubRemoteHosts.any { it.key == keyId }) {
            hubRemoteHosts = hubRemoteHosts.map {
                if (it.key == keyId) it.copy(key = null) else it
            }
        }
        bridgeProvider()?.sessions?.clearDeviceKey(keyId)
    }

    fun checkRemoteHost(id: String): DeviceCheckResult =
        bridgeProvider()?.sessions?.checkDevice(id)
            ?: DeviceCheckResult.Failed(unavailableReason(id))

    fun openDirPicker(
        id: String,
        mode: RemoteDirPickerMode,
        current: String = "",
    ): Result<RemoteDirPickerSnapshot> =
        bridgeProvider()?.sessions?.openDirPicker(id, mode, current)
            ?: Result.failure(IllegalStateException(unavailableReason(id)))

    fun goDirPicker(
        pickerId: String,
        action: String = "",
        path: String = "",
        name: String = "",
        input: String? = null,
    ): Result<RemoteDirPickerSnapshot> =
        bridgeProvider()?.sessions?.goDirPicker(pickerId, action, path, name, input)
            ?: Result.failure(IllegalStateException(Strings.coreNotConnected()))

    fun setDirPicker(
        pickerId: String,
        input: String? = null,
        showHidden: Boolean? = null,
    ): Result<RemoteDirPickerSnapshot> =
        bridgeProvider()?.sessions?.setDirPicker(pickerId, input, showHidden)
            ?: Result.failure(IllegalStateException(Strings.coreNotConnected()))

    fun confirmDirPicker(pickerId: String, input: String? = null): Result<RemoteDirPickerSnapshot> =
        bridgeProvider()?.sessions?.confirmDirPicker(pickerId, input)
            ?: Result.failure(IllegalStateException(Strings.coreNotConnected()))

    fun closeDirPicker(pickerId: String) {
        bridgeProvider()?.sessions?.closeDirPicker(pickerId)
    }

    fun home(backend: String): String? =
        if (backend == Backends.LOCAL) localHomeProvider() else remoteHost(backend)?.home

    fun backendName(backend: String): String =
        if (backend == Backends.LOCAL) customName(Backends.LOCAL) ?: deviceNameProvider()
        else remoteHost(backend)?.name ?: Strings.coreHubDeletedDevice()

    fun originalName(backend: String): String {
        val host = remoteHost(backend) ?: return deviceNameProvider()
        return host.hostname ?: RemoteHosts.displayTarget(host.target)
    }

    fun customName(backend: String): String? =
        if (backend == Backends.LOCAL) hubLocalCustomName else remoteHost(backend)?.customName

    fun rename(backend: String, name: String?) {
        val clean = name?.trim()?.ifEmpty { null }
        if (backend == Backends.LOCAL) {
            hubLocalCustomName = clean
        } else {
            hubRemoteHosts = hubRemoteHosts.map {
                if (it.id == backend) it.copy(customName = clean) else it
            }
        }
        bridgeProvider()?.sessions?.renameDevice(backend, clean.orEmpty())
    }

    fun defaultCwd(backend: String): String =
        if (backend == Backends.LOCAL) {
            hubLocalDefaultCwd ?: localEnvDefaultCwdProvider() ?: "/workspace"
        } else {
            remoteHost(backend)?.defaultCwd ?: "/"
        }

    fun setDefaultCwd(backend: String, path: String) {
        applyDefaultCwdLocally(backend, path)
        bridgeProvider()?.sessions?.setDeviceCwd(backend, path)
    }

    /** 仅当目标主机核心尚未显式设过默认目录时写入（用于旧版 `zeta.xml` 一次性上迁）。 */
    internal fun migrateLegacyCwd() {
        val path = settings.legacyCwd() ?: return
        if (path == settings.env?.home) {
            settings.clearLegacyCwd(path)
            return
        }
        if (hubLocalDefaultCwd == null) hubLocalDefaultCwd = path
        bridgeProvider()?.sessions?.setDeviceCwd(Backends.LOCAL, path, ifUnset = true) {
            settings.clearLegacyCwd(path)
        }
    }

    fun applyDefaultCwdLocally(backend: String, path: String) {
        if (backend == Backends.LOCAL) {
            hubLocalDefaultCwd = path
        } else {
            hubRemoteHosts = hubRemoteHosts.map {
                if (it.id == backend) it.copy(defaultCwd = path) else it
            }
        }
        onRenewBlank()
    }

    fun setConnected(id: String, connected: Boolean) {
        val host = remoteHost(id)?.takeIf { it.connected != connected } ?: return
        if (!connected) onDisconnectHost(host)
        hubRemoteHosts = hubRemoteHosts.map {
            if (it.id == id) it.copy(connected = connected) else it
        }
        Harnesses.ALL.forEach { h -> resetModels(id, h) }
        val bridge = bridgeProvider()?.sessions
        if (bridge != null) {
            bridge.setConnected(
                id,
                connected,
                onDone = if (connected) ({ onReconnectHost(id) }) else null,
            )
        } else if (connected) {
            onReconnectHost(id)
        }
    }

    fun selectBackend(backend: String) {
        if (backend !in backends) return
        if (backend == rawBackend && onCurrentBackend() == backend) return
        followBackend(backend)
        if (onCurrentBackend() != backend) onStartNew()
    }

    fun listOnly(backend: String) {
        if (backend !in backends) return
        val wasAll = allHosts
        rawPaneAll = false
        if (wasAll && backend == rawBackend) onRelistBackend(backend)
        selectBackend(backend)
    }

    fun selectAllHosts() {
        if (allHosts || remoteHosts.isEmpty()) return
        rawPaneAll = true
        onListAllSessions()
    }

    internal fun followBackend(backend: String) {
        if (backend == rawBackend) return
        rawBackend = backend
        if (allHosts) bridgeProvider()?.sessions?.selectBackend(backend)
        else onRelistBackend(backend)
        refreshClaudeDefaults(backend)
    }

    internal fun applyHubDevices(patch: HubDevicesPatch) {
        val firstSync = !devicesSynced
        val before = hubRemoteHosts.associateBy { it.id }
        val prevLocalCwd = hubLocalDefaultCwd
        val remoteHosts = patch.remoteHosts
        if (remoteHosts != null) {
            val configOps = bridgeProvider()?.config
            hubRemoteHosts = remoteHosts
            if (!patch.hasLocalDevice) {
                hubLocalDefaultCwd = null
                writeGens.advance(SettingsWriteGenerations.idle(Backends.LOCAL))
                hubCoreIdleMinutes.remove(Backends.LOCAL)
                hubDefaultHarnesses.remove(Backends.LOCAL)
                hubClaudeLocals.remove(Backends.LOCAL)
            } else {
                patch.localDefaultCwd?.let { hubLocalDefaultCwd = it }
            }
            if (patch.localCustomName != null || patch.hasLocalDevice) {
                hubLocalCustomName = patch.localCustomName
            }
            if (patch.defaultHarnesses.isNotEmpty()) {
                patch.defaultHarnesses.forEach { (id, harness) ->
                    if (configOps?.hasPendingDefaultHarnessWrite(id) != true) {
                        hubDefaultHarnesses[id] = harness
                    }
                }
            }
            if (patch.coreSettingsByBackend.isNotEmpty()) {
                patch.coreSettingsByBackend.forEach { (id, cs) ->
                    writeGens.advance(SettingsWriteGenerations.idle(id))
                    hubCoreIdleMinutes[id] = cs.idleMinutes
                    if (configOps?.hasPendingLocalClaudeWrite(id) != true) {
                        val cur = claudeLocal(id)
                        hubClaudeLocals[id] =
                            cur.copy(
                                autoTitle = cs.autoTitle,
                                compactPercent = cs.compactPercent,
                                cwd = defaultCwd(id),
                            )
                    }
                }
            }
            hubNeedsDebian.clear()
            hubNeedsDebian.putAll(patch.needsDebianByBackend)
        }
        if (patch.localNameUpdated) hubLocalCustomName = patch.localName
        applyHubSelection(patch)
        if (remoteHosts != null || patch.full) devicesSynced = true
        if (remoteHosts != null) {
            reconcileHubHostChanges(before, hubRemoteHosts, firstSync, prevLocalCwd)
            updateDescriptions(patch.descriptions)
        } else if (patch.backendUpdated && onCurrentBackend() != backend) {
            onRenewBlank()
        }
    }

    internal fun harnessDescription(backend: String, harness: String): HarnessDesc =
        descriptions[harnessKey(backend, harness)] ?: Harnesses.desc(harness)

    private fun updateDescriptions(next: Map<DeviceHarnessKey, HarnessDesc>) {
        val previous = descriptions
        if (previous == next) return
        descriptions = next
        for ((key, state) in modelStates) {
            if (state.choices == null && state.readingChoices == null) continue
            val old = previous[key] ?: Harnesses.desc(key.harness)
            val new = next[key] ?: Harnesses.desc(key.harness)
            if (
                old.caps.subagentDeviceModels == new.caps.subagentDeviceModels &&
                    old.subagentModels == new.subagentModels &&
                    old.caps.effort == new.caps.effort &&
                    old.effortMenu == new.effortMenu
            )
                continue
            state.readingChoices = null
            state.choices = null
            refreshModelChoices(key.backend, key.harness)
        }
    }

    private fun applyHubSelection(patch: HubDevicesPatch) {
        if (patch.backendUpdated && !patch.backend.isNullOrEmpty()) {
            rawBackend = patch.backend
        }
        val listed = patch.listed ?: return
        val hasDevices =
            if (patch.remoteHosts != null) patch.hasLocalDevice || hubRemoteHosts.isNotEmpty()
            else true
        if (hasDevices) rawPaneAll = listed.isEmpty()
    }

    private fun reconcileHubHostChanges(
        before: Map<String, RemoteHost>,
        after: List<RemoteHost>,
        firstSync: Boolean,
        prevLocalCwd: String?,
    ) {
        val afterIds = after.mapTo(HashSet()) { it.id }
        val removed = before.keys - afterIds
        if (!firstSync) resetChangedHostModels(before, after)
        if (firstSync || removed.isNotEmpty()) cleanupRemovedDeviceCaches()
        val cwdChanged =
            prevLocalCwd != hubLocalDefaultCwd ||
                after.any { host -> before[host.id]?.defaultCwd != host.defaultCwd }
        if (firstSync || cwdChanged || onCurrentBackend() != backend) {
            onRenewBlank()
        }
        if (firstSync && onDirectStartedQuery() && !needsDebian(backend)) {
            refreshClaudeDefaults(backend)
        }
    }

    private fun resetChangedHostModels(before: Map<String, RemoteHost>, after: List<RemoteHost>) {
        after
            .filter { it.id !in before }
            .forEach { host -> Harnesses.ALL.forEach { h -> initFreshModelState(host.id, h) } }
        after
            .filter { host ->
                before[host.id]?.let {
                    it.connected != host.connected || it.target != host.target || it.via != host.via
                } == true
            }
            .forEach { host -> Harnesses.ALL.forEach { h -> resetModels(host.id, h) } }
    }

    internal fun cleanupRemovedDeviceCaches() {
        val ids = backends.toSet()
        modelStates.keys.retainAll { it.backend in ids }
        hubClaudeLocals.keys.retainAll { it == Backends.LOCAL || it in ids }
        hubDefaultHarnesses.keys.retainAll { it == Backends.LOCAL || it in ids }
        hubCoreIdleMinutes.keys.retainAll { it == Backends.LOCAL || it in ids }
        onCleanupRemovedHosts(ids)
        if (rawBackend !in ids) {
            selectBackend(backends.firstOrNull() ?: Backends.LOCAL)
        } else {
            onRenewBlank()
        }
    }

    private fun harnessKey(backend: String, harness: String = Harnesses.DEFAULT): DeviceHarnessKey =
        DeviceHarnessKey(backend, Harnesses.normalize(harness))

    private fun modelState(backend: String, harness: String = Harnesses.DEFAULT): DeviceModelState =
        modelStates.getOrPut(harnessKey(backend, harness)) { DeviceModelState() }

    private fun initFreshModelState(backend: String, harness: String) {
        writeGens.advance(SettingsWriteGenerations.model(backend, harness))
        modelStates[harnessKey(backend, harness)] = DeviceModelState()
    }

    fun claudeDefaults(backend: String, harness: String = Harnesses.DEFAULT): ClaudeDefaults? =
        modelStates[harnessKey(backend, harness)]?.defaults

    fun effortConfig(backend: String, harness: String = Harnesses.DEFAULT): HubEffortConfig? =
        modelStates[harnessKey(backend, harness)]?.effortConfig

    fun effortConfigError(backend: String, harness: String = Harnesses.DEFAULT): String? =
        modelStates[harnessKey(backend, harness)]?.effortError

    fun claudeDefaultsError(backend: String, harness: String = Harnesses.DEFAULT): String? =
        modelStates[harnessKey(backend, harness)]?.defaultsError

    fun defaultPermissionMode(backend: String, harness: String = Harnesses.DEFAULT): String? =
        claudeDefaults(backend, harness)?.let {
            it.permissionMode ?: Harnesses.desc(harness).defaultMode.ifEmpty { "default" }
        }

    fun updateClaudeDefaults(
        backend: String,
        defaults: ClaudeDefaults,
        harness: String = Harnesses.DEFAULT,
        effortConfig: HubEffortConfig? = null,
        preserveEffort: Boolean = false,
    ) {
        val state = modelState(backend, harness)
        state.readingDefaults = null
        state.defaultsError = null
        state.defaults = defaults
        when {
            effortConfig != null -> {
                state.readingEffort = null
                state.effortError = null
                state.effortConfig = effortConfig
            }
            preserveEffort -> {
                if (state.effortConfig == null) {
                    refreshEffortConfig(backend, harness, defaults)
                }
            }
            else -> {
                state.effortConfig = null
                state.effortError = null
                refreshEffortConfig(backend, harness, defaults)
            }
        }
    }

    /** 在后台线程向中枢请求当前默认思考强度投影；中枢不可用或测试未模拟 `claudecfg.effort` 时返回 null。 */
    internal fun fetchEffortConfigOrNull(
        backend: String,
        harness: String,
        defaults: ClaudeDefaults,
    ): HubEffortConfig? {
        val activeBridge = bridgeProvider()?.config ?: return null
        return runCatching { activeBridge.fetchEffortConfig(backend, harness, defaults) }
            .getOrNull()
    }

    fun retryEffortConfig(backend: String, harness: String = Harnesses.DEFAULT) {
        val state = modelStates[harnessKey(backend, harness)] ?: return
        val cur = state.defaults ?: return
        refreshEffortConfig(backend, harness, cur)
    }

    private fun refreshEffortConfig(
        backend: String,
        harness: String,
        defaults: ClaudeDefaults,
    ) {
        val activeBridge = bridgeProvider()?.config ?: return
        modelState(backend, harness).effortError = null
        readOnce(
            backend,
            harness,
            "zeta-effort",
            { activeBridge.fetchEffortConfig(backend, harness, defaults) },
            DeviceModelState::readingEffort,
            onFailure = { err ->
                effortError = err.message?.trim().orEmpty().ifEmpty { err.javaClass.simpleName }
            },
        ) { next ->
            if (this.defaults == defaults) {
                effortError = null
                effortConfig = next
            }
        }
    }

    fun ensureClaudeDefaults(
        backend: String,
        harness: String = defaultHarness(backend),
    ) {
        if (claudeDefaults(backend, harness) != null) return
        ensureModelChoices(backend, harness)
        readClaudeDefaults(backend, harness)
    }

    fun refreshClaudeDefaults(
        backend: String,
        harness: String = defaultHarness(backend),
    ) {
        refreshModelChoices(backend, harness)
        readClaudeDefaults(backend, harness)
    }

    private fun readClaudeDefaults(backend: String, harness: String = Harnesses.DEFAULT) {
        val key = harnessKey(backend, harness)
        if (modelStates[key]?.readingDefaults != null) return
        val activeBridge = bridgeProvider()?.config ?: return
        if (!usable(backend)) return
        val state = modelState(backend, harness)
        state.defaultsError = null
        val localGen = writeGens.current(SettingsWriteGenerations.localClaude(backend))
        val choicesGenAtStart = state.choicesGen
        readOnce(
            backend,
            harness,
            "zeta-defaults",
            { activeBridge.fetchDeviceDefaults(backend, harness) },
            DeviceModelState::readingDefaults,
            onFailure = { err ->
                defaultsError = err.message?.trim().orEmpty().ifEmpty { err.javaClass.simpleName }
            },
        ) { merged ->
            defaultsError = null
            defaults = merged.defaults
            if (merged.effort != null && choicesGen == choicesGenAtStart) {
                readingEffort = null
                effortError = null
                effortConfig = merged.effort
            } else {
                effortConfig = null
                effortError = null
                refreshEffortConfig(backend, harness, merged.defaults)
            }
            merged.local?.let { applyHubClaudeLocal(backend, it, localGen) }
        }
    }

    fun modelEpoch(backend: String, harness: String = Harnesses.DEFAULT): Any =
        writeGens.current(SettingsWriteGenerations.model(backend, harness))

    internal fun choicesGen(backend: String, harness: String = Harnesses.DEFAULT): Long =
        modelStates[harnessKey(backend, harness)]?.choicesGen ?: 0L

    fun isCurrentModelEpoch(
        backend: String,
        epoch: Any?,
        harness: String = Harnesses.DEFAULT,
    ): Boolean {
        val cur = writeGens.current(SettingsWriteGenerations.model(backend, harness))
        return when (epoch) {
            null -> cur == 0L
            is Long -> cur == epoch
            else -> false
        }
    }

    fun modelChoices(
        backend: String,
        harness: String = Harnesses.DEFAULT,
    ): HubModelChoices =
        modelStates[harnessKey(backend, harness)]?.choices ?: HubModelChoices.UNKNOWN

    /**
     * 测试直接塞入设备上报的模型清单，并作废在途的读取。生产代码只经 [refreshModelChoices] 的读取回调写入：
     * 那里还要比对新旧来源、来源变了时重读默认值，与这里的直接覆盖不是同一件事，所以不合并。
     */
    @VisibleForTesting
    fun updateModelChoices(
        backend: String,
        choices: HubModelChoices,
        harness: String = Harnesses.DEFAULT,
    ) {
        val state = modelState(backend, harness)
        state.readingChoices = null
        state.choices = choices
    }

    fun modelChoiceSelectable(
        backend: String,
        value: String?,
        harness: String = Harnesses.DEFAULT,
    ): Boolean {
        val choices = modelChoices(backend, harness)
        return !choices.isUnknown && (value == null || choices.models.any { it.value == value })
    }

    fun ensureModelChoices(backend: String, harness: String = Harnesses.DEFAULT) {
        if (modelChoices(backend, harness).isUnknown) refreshModelChoices(backend, harness)
    }

    fun ensureEffortConfig(backend: String, harness: String = Harnesses.DEFAULT) {
        val state = modelStates[harnessKey(backend, harness)] ?: return
        if (
            state.effortConfig != null || state.readingEffort != null || state.effortError != null
        ) {
            return
        }
        val cur = state.defaults ?: return
        refreshEffortConfig(backend, harness, cur)
    }

    fun refreshModelChoices(backend: String, harness: String = Harnesses.DEFAULT) {
        val key = harnessKey(backend, harness)
        if (modelStates[key]?.readingChoices != null || !usable(backend)) return
        val activeBridge = bridgeProvider()?.config ?: return
        readOnce(
            backend,
            harness,
            "zeta-models",
            { activeBridge.fetchModels(backend, harness) },
            DeviceModelState::readingChoices,
        ) { next ->
            val prev = choices
            choices = next
            if (prev != next) {
                choicesGen++
            }
            if (prev != null && !prev.isUnknown && !next.isUnknown && prev.source != next.source) {
                writeGens.advance(SettingsWriteGenerations.model(backend, harness))
                defaults = null
                effortConfig = null
                effortError = null
                readClaudeDefaults(backend, harness)
            } else if (effortConfig == null || prev != next) {
                defaults?.let { refreshEffortConfig(backend, harness, it) }
            }
        }
    }

    internal fun resetModels(
        backend: String,
        harness: String = Harnesses.DEFAULT,
        reread: Boolean = true,
    ) {
        if (backend !in backends) return
        initFreshModelState(backend, harness)
        if (reread) refreshClaudeDefaults(backend, harness)
    }

    private fun <T : Any> readOnce(
        backend: String,
        harness: String,
        name: String,
        read: (ClaudeConfigCore) -> T,
        pending: KMutableProperty1<DeviceModelState, Any?>,
        onFailure: DeviceModelState.(Throwable) -> Unit = {},
        accept: DeviceModelState.(T) -> Unit,
    ) {
        val domain = SettingsWriteGenerations.model(backend, harness)
        val gen = writeGens.current(domain)
        val state = modelState(backend, harness)
        val request = Any()
        pending.set(state, request)
        val config = configCoreProvider(backend, harness)
        thread(name = name, isDaemon = true) {
            val result = runCatching { read(config) }
            main.post {
                if (writeGens.isCurrent(domain, gen) && pending.get(state) === request) {
                    pending.set(state, null)
                    result.fold(
                        onSuccess = { state.accept(it) },
                        onFailure = { state.onFailure(it) },
                    )
                }
            }
        }
    }

    private class DeviceModelState {
        var defaults by mutableStateOf<ClaudeDefaults?>(null)
        var effortConfig by mutableStateOf<HubEffortConfig?>(null)
        var effortError by mutableStateOf<String?>(null)
        var defaultsError by mutableStateOf<String?>(null)
        var choices by mutableStateOf<HubModelChoices?>(null)
        var choicesGen: Long = 0L
        var readingDefaults by mutableStateOf<Any?>(null)
        var readingChoices by mutableStateOf<Any?>(null)
        var readingEffort by mutableStateOf<Any?>(null)
    }
}
