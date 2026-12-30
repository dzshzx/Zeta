package com.dzshzx.zeta.core.hub

import androidx.compose.runtime.Immutable
import com.dzshzx.zeta.core.DeviceHarnessKey
import com.dzshzx.zeta.core.HarnessDesc
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.RemoteHost
import com.dzshzx.zeta.core.hub.wire.CoreSettingsWire
import com.dzshzx.zeta.core.hub.wire.DeviceWire
import com.dzshzx.zeta.core.hub.wire.DirPickerSnapshotWire
import com.dzshzx.zeta.core.hub.wire.DirShortcutWire
import com.dzshzx.zeta.core.hub.wire.HubWireJson
import com.dzshzx.zeta.core.hub.wire.ProbeReplyWire
import com.dzshzx.zeta.core.hub.wire.StateDeltaWire
import com.dzshzx.zeta.core.hub.wire.StateWire
import kotlinx.serialization.json.JsonObject

/** `device.check` 的结果：检查连接成功（已在中枢刷新元信息）、主机指纹变化，或失败。 */
sealed interface DeviceCheckResult {
    data class Ok(val summary: String) : DeviceCheckResult

    data class HostKeyChanged(val hostKey: String) : DeviceCheckResult

    data class Failed(val reason: String) : DeviceCheckResult
}

/**
 * 中枢加好的远程设备 [host]（`add` 答的 `device`）；[defaultHarness] 是中枢按探测结果给它定的新对话默认工具（设备的
 * `settings.default_harness`）。
 */
data class AddedHost(
    val host: RemoteHost,
    val defaultHarness: String = Harnesses.DEFAULT,
)

/** 远程目录选择器里的一个子文件夹（含指向目录的符号链接，[target] 非空时副标题显示 `→ target`）。 */
@Immutable data class RemoteDirEntry(val name: String, val target: String = "")

/** 快捷入口种类：固定三项（默认/家/根）由前端按本地词表出字，最近会话项使用中枢算好的 [RemoteDirShortcut.label]。 */
enum class RemoteDirShortcutKind(val key: String) {
    Default("default"),
    Home("home"),
    Root("root"),
    Recent("recent");

    companion object {
        fun fromKey(raw: String?): RemoteDirShortcutKind? = entries.firstOrNull { it.key == raw }
    }
}

/** 路径栏下方的一枚快捷入口芯片。 */
@Immutable
data class RemoteDirShortcut(
    val kind: RemoteDirShortcutKind,
    val path: String,
    val label: String = "",
)

/** 远程主机目录选择器的用途：决定选定核对查不成时放行还是弹窗问「仍然保存」。 */
enum class RemoteDirPickerMode(val key: String) {
    NewChat("new_chat"),
    DefaultCwd("default_cwd"),
}

/** 目录选择器视觉状态（与中枢 `hub/dirpicker` 一致）。 */
enum class RemoteDirPickerStatus(val key: String) {
    Ready("ready"),
    Editing("editing"),
    Problem("problem"),
    Unreachable("unreachable");

    companion object {
        fun fromKey(raw: String?): RemoteDirPickerStatus =
            entries.firstOrNull { it.key == raw } ?: Ready
    }
}

/** `dirpicker.confirm` 给出的选定结果。 */
enum class RemoteDirConfirmOutcome(val key: String) {
    Accept("accept"),
    Blocked("blocked"),
    AskSave("ask_save");

    companion object {
        fun fromKey(raw: String?): RemoteDirConfirmOutcome? = entries.firstOrNull { it.key == raw }
    }
}

/**
 * `dirpicker.open`、`dirpicker.go`、`dirpicker.set`、`dirpicker.confirm` 的统一快照应答：[entries] 已按
 * [showHidden] 过滤，[dirty]、[dimList]、[canConfirm] 由中枢 `hub/dirpicker.State` 算出。
 */
@Immutable
data class RemoteDirPickerSnapshot(
    val pickerId: String,
    val stateSeq: Long,
    val stale: Boolean = false,
    val closed: Boolean = false,
    val path: String = "",
    val parent: String = "",
    val input: String = "",
    val status: RemoteDirPickerStatus = RemoteDirPickerStatus.Ready,
    val loading: Boolean = false,
    val checking: Boolean = false,
    val entries: List<RemoteDirEntry> = emptyList(),
    val total: Int = entries.size,
    val truncated: Boolean = false,
    val problemKind: String = "",
    val problem: String = "",
    val unreachable: String = "",
    val shortcuts: List<RemoteDirShortcut> = emptyList(),
    val canConfirm: Boolean = false,
    val dirty: Boolean = false,
    val dimList: Boolean = false,
    val showHidden: Boolean = false,
    val confirmOutcome: RemoteDirConfirmOutcome? = null,
    val confirmPath: String = "",
    val uncheckedReason: String = "",
    val off: Boolean = false,
)

/** 主机级 FastGUI 单个 OpenAI 兼容视觉端点只读投影（绝不含明文密钥）。 */
@Immutable
data class HubFastGuiEndpoint(
    val id: String,
    val name: String,
    val baseUrl: String,
    val model: String,
    val reasoningEffort: String = "",
    val hasKey: Boolean = false,
    val keyRev: Long = 0L,
    val allowFailover: Boolean = false,
) {
    /** 该端点是否具备必需的 Base URL 与模型名称（API Key 可选以兼容无鉴权端点）。 */
    val complete: Boolean
        get() = baseUrl.trim().isNotEmpty() && model.trim().isNotEmpty()
}

@Immutable
data class HubDeviceCoreSettings(
    val autoTitle: Boolean = true,
    val idleMinutes: Int = 10,
    val nextSuggestion: Boolean = true,
    val thinkingTranslateEnabled: Boolean = false,
    val thinkingTranslateBaseUrl: String = "",
    val thinkingTranslateModel: String = "",
    val thinkingTranslateReasoningEffort: String = "",
    val thinkingTranslateHasKey: Boolean = false,
    val thinkingTranslateKeyRev: Long = 0L,
    val fastguiEnabled: Boolean = false,
    val fastguiActiveId: String = "",
    val fastguiEndpoints: List<HubFastGuiEndpoint> = emptyList(),
    val fastguiMaxTurns: Int = 0,
) {
    /** 思维链自动翻译是否已启用且具备可用端点配置（与核心 `CoreSettings.ThinkingTranslateReady()` 对齐）。 */
    val thinkingTranslateReady: Boolean
        get() =
            thinkingTranslateEnabled &&
                thinkingTranslateBaseUrl.trim().isNotEmpty() &&
                thinkingTranslateModel.trim().isNotEmpty()

    /** 当前激活的 FastGUI 端点（与核心 `CoreSettings.ActiveFastGUIEndpoint()` 对齐）。 */
    val activeFastGuiEndpoint: HubFastGuiEndpoint?
        get() =
            fastguiActiveId
                .takeIf { it.isNotEmpty() }
                ?.let { activeId ->
                    fastguiEndpoints.firstOrNull { it.id == activeId }
                }

    /** FastGUI 是否已启用且当前激活端点配置完整（与核心 `CoreSettings.FastGUIReady()` 对齐）。 */
    val fastguiReady: Boolean
        get() = fastguiEnabled && activeFastGuiEndpoint?.complete == true
}

internal fun CoreSettingsWire.toDomain(): HubDeviceCoreSettings =
    HubDeviceCoreSettings(
        autoTitle = autoTitle,
        idleMinutes = idleMinutes,
        nextSuggestion = nextSuggestion,
        thinkingTranslateEnabled = thinkingTranslateEnabled,
        thinkingTranslateBaseUrl = thinkingTranslateBaseUrl,
        thinkingTranslateModel = thinkingTranslateModel,
        thinkingTranslateReasoningEffort = thinkingTranslateReasoningEffort,
        thinkingTranslateHasKey = thinkingTranslateHasKey,
        thinkingTranslateKeyRev = thinkingTranslateKeyRev,
        fastguiEnabled = fastguiEnabled,
        fastguiActiveId = fastguiActiveId,
        fastguiEndpoints =
            fastguiEndpoints
                .orEmpty()
                .mapNotNull { ep ->
                    val id = ep.id.takeIf { it.isNotEmpty() } ?: return@mapNotNull null
                    HubFastGuiEndpoint(
                        id = id,
                        name = ep.name,
                        baseUrl = ep.baseUrl,
                        model = ep.model,
                        reasoningEffort = ep.reasoningEffort,
                        hasKey = ep.hasKey,
                        keyRev = ep.keyRev,
                        allowFailover = ep.allowFailover,
                    )
                }
                .distinctBy { it.id },
        fastguiMaxTurns = fastguiMaxTurns,
    )

internal data class HubDevicesPatch(
    val full: Boolean,
    val remoteHosts: List<RemoteHost>? = null,
    val devicesDegraded: Boolean = false,
    val defaultHarnesses: Map<String, String> = emptyMap(),
    val coreSettingsByBackend: Map<String, HubDeviceCoreSettings> = emptyMap(),
    val descriptions: Map<DeviceHarnessKey, HarnessDesc> = emptyMap(),
    val backend: String? = null,
    val listed: String? = null,
)

internal object HubDevicesDecoder {
    fun decodeSnapshot(state: JsonObject): HubDevicesPatch {
        val wire = HubWireJson.decode(StateWire.serializer(), state, "state")
        return fromStateWire(wire)
    }

    fun decodeDelta(delta: HubDelta): HubDevicesPatch? {
        val wire =
            delta.wire ?: HubWireJson.decode(StateDeltaWire.serializer(), delta.raw, "state.delta")
        if (wire.full && wire.state != null) return fromStateWire(wire.state)
        val devices = wire.devices.valueOrNull()
        val backend = wire.backend.valueOrNull()
        val listed = wire.listed.valueOrNull()
        if (devices == null && backend == null && listed == null) return null
        val decoded = devices?.let(::decodeDevices)
        return HubDevicesPatch(
            full = false,
            remoteHosts = decoded?.remotes,
            devicesDegraded = wire.devicesDegraded,
            defaultHarnesses = decoded?.defaultHarnesses.orEmpty(),
            coreSettingsByBackend = decoded?.coreSettingsByBackend.orEmpty(),
            descriptions = decoded?.descriptions.orEmpty(),
            backend = backend,
            listed = listed,
        )
    }

    internal fun fromStateWire(state: StateWire): HubDevicesPatch {
        val decoded = decodeDevices(state.devices)
        return HubDevicesPatch(
            full = true,
            remoteHosts = decoded.remotes,
            devicesDegraded = state.devicesDegraded,
            defaultHarnesses = decoded.defaultHarnesses,
            coreSettingsByBackend = decoded.coreSettingsByBackend,
            descriptions = decoded.descriptions,
            backend = state.backend,
            listed = state.listed,
        )
    }

    /** `add` 答的 `device`：远程设备和中枢给它定的默认工具。 */
    fun decodeAddedHost(obj: JsonObject): AddedHost? =
        decodeAddedHost(HubWireJson.decode(DeviceWire.serializer(), obj, "device"))

    internal fun decodeAddedHost(wire: DeviceWire): AddedHost? =
        toRemoteHost(wire)?.let { host ->
            AddedHost(
                host = host,
                defaultHarness = Harnesses.resolveOrDefault(wire.settings.defaultHarness),
            )
        }

    private fun toRemoteHost(wire: DeviceWire): RemoteHost? {
        val id =
            wire.id.ifEmpty {
                return null
            }
        val home = wire.home.ifEmpty { "/" }
        val defaultCwd = wire.defaultCwd.ifEmpty { home }
        return RemoteHost(
            id = id,
            customName = wire.customName.trim().ifEmpty { null },
            target = wire.target,
            home = home,
            defaultCwd = defaultCwd,
            hostKey = wire.hostKey.ifEmpty { null },
            hostname = wire.hostname.trim().ifEmpty { null },
            connected = !wire.off,
            key = wire.key.trim().ifEmpty { null },
        )
    }

    fun decodeDeviceCheck(obj: JsonObject): DeviceCheckResult {
        val wire = HubWireJson.decode(ProbeReplyWire.serializer(), obj, "device.check")
        return if (wire.hostKeyChanged) DeviceCheckResult.HostKeyChanged(wire.hostKey)
        else DeviceCheckResult.Ok(wire.summary)
    }

    fun decodeDirPickerSnapshot(obj: JsonObject): RemoteDirPickerSnapshot {
        val wire = HubWireJson.decode(DirPickerSnapshotWire.serializer(), obj, "dirpicker")
        val entries =
            wire.entries.orEmpty().mapNotNull { item ->
                val name = item.name.takeIf { it.isNotEmpty() } ?: return@mapNotNull null
                RemoteDirEntry(name = name, target = item.target)
            }
        return RemoteDirPickerSnapshot(
            pickerId = wire.pickerId,
            stateSeq = wire.stateSeq,
            stale = wire.stale,
            closed = wire.closed,
            path = wire.path,
            parent = wire.parent,
            input = wire.input,
            status = RemoteDirPickerStatus.fromKey(wire.status),
            loading = wire.loading,
            checking = wire.checking,
            entries = entries,
            total = wire.total ?: entries.size,
            truncated = wire.truncated,
            problemKind = wire.problemKind,
            problem = wire.problem,
            unreachable = wire.unreachable,
            shortcuts = toShortcuts(wire.shortcuts),
            canConfirm = wire.canConfirm,
            dirty = wire.dirty,
            dimList = wire.dimList,
            showHidden = wire.showHidden,
            confirmOutcome = RemoteDirConfirmOutcome.fromKey(wire.confirmOutcome),
            confirmPath = wire.confirmPath,
            uncheckedReason = wire.uncheckedReason,
            off = wire.off,
        )
    }

    private fun toShortcuts(list: List<DirShortcutWire>?): List<RemoteDirShortcut> =
        list.orEmpty().mapNotNull { item ->
            val kind = RemoteDirShortcutKind.fromKey(item.kind) ?: return@mapNotNull null
            val path = item.path.takeIf { it.isNotEmpty() } ?: return@mapNotNull null
            RemoteDirShortcut(kind = kind, path = path, label = item.label)
        }

    private class DecodedDevices(
        val remotes: List<RemoteHost>,
        val defaultHarnesses: Map<String, String>,
        val coreSettingsByBackend: Map<String, HubDeviceCoreSettings>,
        val descriptions: Map<DeviceHarnessKey, HarnessDesc>,
    )

    private fun decodeDevices(list: List<DeviceWire>?): DecodedDevices {
        val remotes = ArrayList<RemoteHost>(list?.size ?: 0)
        val harnesses = LinkedHashMap<String, String>()
        val coreSettings = LinkedHashMap<String, HubDeviceCoreSettings>()
        val descriptions = mutableMapOf<DeviceHarnessKey, HarnessDesc>()
        for (item in list.orEmpty()) {
            val host = toRemoteHost(item) ?: continue
            val id = host.id
            remotes.add(host)
            for (wire in item.harnesses.orEmpty()) {
                val desc = HarnessDesc.fromWire(wire) ?: continue
                descriptions[DeviceHarnessKey(id, desc.name)] = desc
            }
            item.settings.defaultHarness
                .takeIf { it.isNotEmpty() }
                ?.let { Harnesses.parseOrNull(it) }
                ?.let { harnesses[id] = it }
            if (item.settingsReady) {
                coreSettings[id] = item.settings.toDomain()
            }
        }
        return DecodedDevices(remotes, harnesses, coreSettings, descriptions)
    }
}
