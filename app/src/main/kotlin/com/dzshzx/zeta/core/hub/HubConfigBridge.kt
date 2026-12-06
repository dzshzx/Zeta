package com.dzshzx.zeta.core.hub

import androidx.compose.runtime.Immutable
import com.dzshzx.zeta.core.ConversationHub
import com.dzshzx.zeta.core.SessionSort
import com.dzshzx.zeta.core.claude.ClaudeDefaults
import com.dzshzx.zeta.core.claude.parseDefaults
import com.dzshzx.zeta.core.hub.wire.ClaudeLocalWire
import com.dzshzx.zeta.core.hub.wire.DeviceDefaultsWire
import com.dzshzx.zeta.core.hub.wire.HubWireJson
import com.dzshzx.zeta.core.hub.wire.ModelChoicesWire
import com.dzshzx.zeta.core.hub.wire.OptionalField
import com.dzshzx.zeta.core.hub.wire.PrefsPatchWire
import com.dzshzx.zeta.core.hub.wire.PrefsWire
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject

/** 从 `zeta-hub` 的 `prefs` 返回的中枢偏好项（含只读的当前排序，写排序走 `sort`）。 */
data class HubPrefs(
    val dark: Boolean?,
    val autoLoadRemoteImages: Boolean,
    val autoUpdateCheck: Boolean,
    val updateCheckedAt: Long,
    val updateNotified: Int,
    val sessionSort: SessionSort,
)

/** 发往 `zeta-hub` `prefs.set` 的局部更新补丁；[darkSet]=true 且 [dark]=null 表示清空回跟随系统。 */
data class HubPrefsPatch(
    val darkSet: Boolean = false,
    val dark: Boolean? = null,
    val autoLoadRemoteImages: Boolean? = null,
    val autoUpdateCheck: Boolean? = null,
    val updateCheckedAt: Long? = null,
    val updateNotified: Int? = null,
) {
    val isEmpty: Boolean
        get() =
            !darkSet &&
                autoLoadRemoteImages == null &&
                autoUpdateCheck == null &&
                updateCheckedAt == null &&
                updateNotified == null
}

/** 从 `zeta-hub` 的 `claudecfg.local` 返回的单台设备本地 Claude 设置。 */
data class HubClaudeLocal(
    val autoCompact: Boolean,
    val compactPercent: Int?,
    val autoTitle: Boolean,
    val cwd: String,
)

/** 从 `zeta-hub` 的 `claudecfg.models` 返回的单个模型选项（对应 `hub/chat.ModelChoice`）。 */
@Immutable
data class HubModelChoice(
    val value: String,
    val label: String,
    val id: String = "",
    /**
     * 完整 ID [id] 给人看的名字（中枢的 `chat.ReadableModel`：claude-opus-5-5 是 Opus 5.5，认不出时同 ID）；没有完整 ID 时为空。
     */
    val idName: String = "",
    val older: Boolean = false,
    val effortLevels: List<String>? = null,
    val orchestrator: Boolean = false,
    val preset: String = "",
) {
    /**
     * 按模型说是哪个模型时给人看的名字（按模型存的思考强度、主机那一行的默认模型）：中转（[relay]）用叫法 [label]；否则用中枢给的 [idName]，认不出完整 ID（和 ID
     * 一样或没有）时用 [label]。
     */
    fun shownName(relay: Boolean): String =
        if (!relay && idName.isNotEmpty() && idName != id) idName else label

    /** Orchestrator 二级菜单短名（如 `"Neon"`）；缺省回退 [label]。 */
    val presetLabel: String
        get() = preset.ifEmpty { label }
}

/** 从 `zeta-hub` 的 `claudecfg.defaults` 返回的设备本地偏好与远端默认值合并快照。 */
data class HubDeviceDefaults(
    val local: HubClaudeLocal?,
    val defaults: ClaudeDefaults,
)

/** 从 `zeta-hub` 的 `claudecfg.models` 返回的 Orchestrator 可选基础模型与支持思考强度档位。 */
@Immutable
data class HubOrchestratorModel(
    val value: String,
    val label: String,
    val id: String = "",
    val effortLevels: List<String> = emptyList(),
)

/** 从 `zeta-hub` 的 `claudecfg.models` 返回的模型来源与清单。 */
@Immutable
data class HubModelChoices(
    val source: String,
    val models: List<HubModelChoice>,
    val orchestratorModels: List<HubOrchestratorModel> = emptyList(),
) {
    val isHarness: Boolean
        get() = source == SOURCE_HARNESS

    val isRelay: Boolean
        get() = source == SOURCE_RELAY

    val isUnknown: Boolean
        get() = source == SOURCE_UNKNOWN

    /** 完整模型 ID [id] 给人看的名字：清单里有这个 ID 时照那一项的 [HubModelChoice.shownName]，没有时照原样。 */
    fun idName(id: String): String = models.firstOrNull { it.id == id }?.shownName(isRelay) ?: id

    companion object {
        const val SOURCE_HARNESS = "harness"
        const val SOURCE_RELAY = "relay"
        const val SOURCE_UNKNOWN = "unknown"

        val UNKNOWN = HubModelChoices(source = SOURCE_UNKNOWN, models = emptyList())
    }
}

/** 配置页、用户偏好、模型清单与新对话默认值和 Go 共用中枢（`zeta-hub`）之间的命令通道抽象，便于单测替换。 */
interface ConfigHubBridge {
    /**
     * 将核心方法 [method] 经 `zeta-hub` 的 `core` RPC 转发到设备 [backend]（能转哪些见 hub/mobile/routes.go 的
     * `forwarded`）。
     */
    fun callCore(
        backend: String,
        method: String,
        params: JsonObject,
        timeoutMs: Long,
    ): JsonElement?

    /** 拉取设备 [backend] 指定 [harness] 的模型来源与清单（`claudecfg.models`）。 */
    fun fetchModels(backend: String, harness: String): HubModelChoices

    /** 合并拉取设备 [backend] 本地偏好与指定 [harness] 的远端默认值（`claudecfg.defaults`）。 */
    fun fetchDeviceDefaults(backend: String, harness: String): HubDeviceDefaults

    /** 异步拉取中枢偏好项（`prefs`）并投射到 [ConversationHub]。 */
    fun refreshPrefs()

    /** 同步读取中枢偏好项（`prefs`，供备份与自动检查更新在后台线程调用）。 */
    fun readPrefs(): HubPrefs?

    /** 同步读取中枢偏好项（`prefs`），若期间无新的写入则在主线程投射到 [ConversationHub]（供自动检查更新调用）。 */
    fun readAndSyncPrefs(): HubPrefs?

    /** 异步局部更新中枢偏好项（`prefs.set`）。 */
    fun setPrefs(patch: HubPrefsPatch)

    /** 同步局部更新中枢偏好项（`prefs.set`，供备份导入在后台线程调用）。 */
    fun setPrefsSync(patch: HubPrefsPatch): Boolean

    /** 异步读取设备 [backend] 的本地 Claude 设置（`claudecfg.local`）并投射到 [ConversationHub]。 */
    fun refreshLocalClaude(backend: String)

    /** 同步读取设备 [backend] 的本地 Claude 设置（`claudecfg.local`，供备份在后台线程调用）。 */
    fun readLocalClaude(backend: String): HubClaudeLocal?

    /** 异步写入设备 [backend] 的本地 Claude 设置（`claudecfg.setlocal`），带 [harness] 时由中枢同步远端设置。 */
    fun setLocalClaude(
        backend: String,
        autoCompact: Boolean? = null,
        compactPercent: Int? = null,
        clearCompactPercent: Boolean = false,
        autoTitle: Boolean? = null,
        harness: String? = null,
    )

    /** 同步写入设备 [backend] 的本地 Claude 设置（`claudecfg.setlocal`，供备份导入在后台线程调用）。 */
    fun setLocalClaudeSync(
        backend: String,
        autoCompact: Boolean? = null,
        compactPercent: Int? = null,
        clearCompactPercent: Boolean = false,
        autoTitle: Boolean? = null,
        harness: String? = null,
    ): HubClaudeLocal?

    /** 写入设备 [backend] 的新对话默认工具（`device.setharness`）；[ifUnset] 为真时仅在该设备尚未显式配置过时写入。 */
    fun setDefaultHarness(backend: String, harness: String, ifUnset: Boolean = false)

    /** 同步写入设备 [backend] 的新对话默认工具（`device.setharness`，供备份导入在后台线程调用）。 */
    fun setDefaultHarnessSync(backend: String, harness: String): Boolean

    fun close()
}

/** 解码 `prefs`、`claudecfg.local` 与 `claudecfg.models` 中的配置相关字段（经 `core/hub/wire` 实现）。 */
internal object HubConfigDecoder {
    fun decodePrefs(obj: JsonObject): HubPrefs {
        val wire = HubWireJson.decode(PrefsWire.serializer(), obj, "prefs")
        return HubPrefs(
            dark = wire.dark,
            autoLoadRemoteImages = wire.autoLoadRemoteImages,
            autoUpdateCheck = wire.autoUpdateCheck,
            updateCheckedAt = wire.updateCheckedAt,
            updateNotified = wire.updateNotified,
            sessionSort = SessionSort.of(wire.sessionSort),
        )
    }

    fun encodePrefsPatch(patch: HubPrefsPatch): JsonObject =
        HubWireJson.encodeObject(
            PrefsPatchWire.serializer(),
            PrefsPatchWire(
                dark =
                    if (patch.darkSet) OptionalField.Present(patch.dark) else OptionalField.Absent,
                autoLoadRemoteImages = patch.autoLoadRemoteImages,
                autoUpdateCheck = patch.autoUpdateCheck,
                updateCheckedAt = patch.updateCheckedAt,
                updateNotified = patch.updateNotified,
            ),
        )

    fun decodeLocal(obj: JsonObject): HubClaudeLocal {
        val wire = HubWireJson.decode(ClaudeLocalWire.serializer(), obj, "claudecfg.local")
        return decodeLocalWire(wire)
    }

    private fun decodeLocalWire(wire: ClaudeLocalWire): HubClaudeLocal =
        HubClaudeLocal(
            autoCompact = wire.autoCompact,
            compactPercent = wire.compactPercent.takeIf { it in 1..100 },
            autoTitle = wire.autoTitle,
            cwd = wire.cwd,
        )

    fun decodeDeviceDefaults(obj: JsonObject): HubDeviceDefaults {
        val wire = HubWireJson.decode(DeviceDefaultsWire.serializer(), obj, "claudecfg.defaults")
        return HubDeviceDefaults(
            local = decodeLocalWire(wire.local),
            defaults = parseDefaults(wire.defaults ?: JsonObject(emptyMap())),
        )
    }

    fun decodeModels(obj: JsonObject): HubModelChoices {
        val wire = HubWireJson.decode(ModelChoicesWire.serializer(), obj, "claudecfg.models")
        val source = wire.source.ifEmpty { HubModelChoices.SOURCE_UNKNOWN }
        val models =
            wire.models.orEmpty().mapNotNull { row ->
                if (row.value.isEmpty() && row.id.isEmpty()) return@mapNotNull null
                HubModelChoice(
                    value = row.value.ifEmpty { row.id },
                    label = row.label.ifEmpty { row.id.ifEmpty { row.value } },
                    id = row.id,
                    idName = row.idName,
                    older = row.older,
                    effortLevels = row.effortLevels,
                    orchestrator = row.orchestrator,
                    preset = row.preset,
                )
            }
        val orchestratorModels =
            wire.orchestratorModels.orEmpty().mapNotNull { row ->
                if (row.value.isEmpty() && row.id.isEmpty()) return@mapNotNull null
                HubOrchestratorModel(
                    value = row.value.ifEmpty { row.id },
                    label = row.label.ifEmpty { row.id.ifEmpty { row.value } },
                    id = row.id,
                    effortLevels = row.effortLevels.orEmpty(),
                )
            }
        return HubModelChoices(
            source = source,
            models = models,
            orchestratorModels = orchestratorModels,
        )
    }
}
