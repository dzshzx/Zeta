package com.dzshzx.zeta.core.hub

import androidx.compose.runtime.Immutable
import com.dzshzx.zeta.core.EffortLevels
import com.dzshzx.zeta.core.clipChars
import com.dzshzx.zeta.core.harness.AutoCompactChoice
import com.dzshzx.zeta.core.harness.HarnessDefaults
import com.dzshzx.zeta.core.hub.wire.ArchivedAutomationWire
import com.dzshzx.zeta.core.hub.wire.ArchivedAutomationsReplyWire
import com.dzshzx.zeta.core.hub.wire.AssistantEffortWire
import com.dzshzx.zeta.core.hub.wire.DeviceDefaultsWire
import com.dzshzx.zeta.core.hub.wire.EffortConfigWire
import com.dzshzx.zeta.core.hub.wire.HarnessDefaultsWire
import com.dzshzx.zeta.core.hub.wire.HarnessLocalWire
import com.dzshzx.zeta.core.hub.wire.HubWireJson
import com.dzshzx.zeta.core.hub.wire.ModelChoicesWire
import com.dzshzx.zeta.core.hub.wire.ModelEffortWire
import com.dzshzx.zeta.core.hub.wire.OptionalField
import com.dzshzx.zeta.core.hub.wire.PermissionFieldPatchWire
import com.dzshzx.zeta.core.hub.wire.PrefsPatchWire
import com.dzshzx.zeta.core.hub.wire.PrefsWire
import com.dzshzx.zeta.core.hub.wire.SetDefaultsParamsWire
import kotlinx.serialization.json.JsonObject

/** 回复进行中发新消息的默认行为常量与规整。 */
object BusySendModes {
    const val AFTER_STEP = "after_step"
    const val INTERRUPT = "interrupt"
    const val AFTER_TURN = "after_turn"

    fun parseOrNull(raw: String?): String? =
        when (raw?.trim()) {
            AFTER_STEP,
            "queue" -> AFTER_STEP
            INTERRUPT,
            "steer" -> INTERRUPT
            AFTER_TURN -> AFTER_TURN
            else -> null
        }

    fun normalize(raw: String?): String = parseOrNull(raw) ?: AFTER_STEP
}

/** 从 `zeta-hub` 的 `prefs` 返回的中枢偏好项（纯 Android 更新配置存在本地 `zeta.xml`）。 */
data class HubPrefs(
    val dark: Boolean?,
    val autoLoadRemoteImages: Boolean,
    val busySendMode: String = BusySendModes.AFTER_STEP,
    val wrapLines: Boolean = true,
)

/** 从 `zeta-hub` 的 `settings.archived_automations` 返回的单条历史归档自动化只读视图。 */
@Immutable
data class HubArchivedAutomation(
    val id: String,
    val name: String,
    val prompt: String,
    val backend: String,
    val harness: String,
)

/** 从 `zeta-hub` 的 `settings.archived_automations` 返回的历史归档定时任务与通知规则。 */
@Immutable
data class HubArchivedAutomations(
    val scheduledTasks: List<HubArchivedAutomation> = emptyList(),
    val notifyRules: List<HubArchivedAutomation> = emptyList(),
)

/** 发往 `zeta-hub` `prefs.set` 的局部更新补丁；[darkSet]=true 且 [dark]=null 表示清空回跟随系统。 */
data class HubPrefsPatch(
    val darkSet: Boolean = false,
    val dark: Boolean? = null,
    val autoLoadRemoteImages: Boolean? = null,
    val busySendMode: String? = null,
    val wrapLines: Boolean? = null,
) {
    val isEmpty: Boolean
        get() =
            !darkSet && autoLoadRemoteImages == null && busySendMode == null && wrapLines == null
}

/** 从 `zeta-hub` 的 `harnesscfg.local` 返回的单台设备本地配置。 */
data class HubHarnessLocal(
    val autoTitle: Boolean,
    val cwd: String,
    val compactWindows: List<Long> = emptyList(),
    val idleChoices: List<Int> = emptyList(),
) {
    fun effectiveCompactWindows(): List<Long> =
        compactWindows.filter { it > 0L }.ifEmpty { DEFAULT_COMPACT_WINDOWS }

    fun effectiveIdleChoices(): List<Int> =
        idleChoices.filter { it >= 0 }.ifEmpty { DEFAULT_IDLE_CHOICES }

    companion object {
        private val DEFAULT_COMPACT_WINDOWS =
            listOf(200_000L, 300_000L, 400_000L, 500_000L, 600_000L, 800_000L, 1_000_000L)
        private val DEFAULT_IDLE_CHOICES = listOf(5, 10, 30, 60, 120, 0)
    }
}

/** 从 `zeta-hub` 的 `harnesscfg.models` 返回的单个模型选项（对应 `hub/chat.ModelChoice`）。 */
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
    val defaultEffort: String = "",
    val fixed: Boolean = false,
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

/**
 * 随 `zeta-hub` 的默认配置与模型清单返回的默认思考强度统一投影（对应 `hub/harnesscfg.EffortConfig`）； `inlineLevels`
 * 非空即表示内联思考强度下拉可见。
 */
@Immutable
data class HubEffortConfig(
    val inlineValue: String = "",
    val inlineLevels: List<String> = emptyList(),
    val inlineClearable: Boolean = false,
)

/**
 * 从 `zeta-hub` 的 `harnesscfg.defaults` / `harnesscfg.setdefaults` 返回的设备本地偏好与远端默认值合并快照。 [rev]
 * 按中枢算出投影的先后递增，回包可能乱序到达，比手上小的不采用。
 */
data class HubDeviceDefaults(
    val local: HubHarnessLocal?,
    val defaults: HarnessDefaults,
    val effort: HubEffortConfig = HubEffortConfig(),
    val rev: Long = 0L,
)

/**
 * 从 `zeta-hub` 的 `harnesscfg.assistant_effort` 返回的数字助理可选思考强度。[ready] 为 false
 * 时中枢还没读到模型清单或默认配置，[levels] 不作数。
 */
data class HubAssistantEffort(val ready: Boolean, val levels: List<String>)

/** 从 `zeta-hub` 的 `harnesscfg.models` 返回的清单，以及按它重算的思考强度投影（中枢还没读到默认配置时为 null）。 */
data class HubModelsReply(
    val choices: HubModelChoices,
    val effort: HubEffortConfig? = null,
    val rev: Long = 0L,
)

/** 发往 `zeta-hub` `harnesscfg.setdefaults` 的一项默认配置改动；空串或 0 是清回工具默认。 */
sealed interface HubDefaultsChange {
    data class Model(val value: String?) : HubDefaultsChange

    /** [model] 是完整模型 ID，为 null 是没单独设的模型共用的那一档。 */
    data class Effort(val model: String?, val level: String?) : HubDefaultsChange

    data class Speed(val value: String) : HubDefaultsChange

    data class PermissionMode(val value: String) : HubDefaultsChange

    data class PermissionField(val key: String, val value: String) : HubDefaultsChange

    data class ToolPermission(val value: String) : HubDefaultsChange

    data class CompactWindow(val tokens: Long?) : HubDefaultsChange

    data class AutoCompactLimit(val percent: Int?) : HubDefaultsChange

    data class AutoCompactScope(val scope: String) : HubDefaultsChange
}

/** 从 `zeta-hub` 的 `harnesscfg.models` 返回的 Orchestrator 可选基础模型与支持思考强度档位。 */
@Immutable
data class HubOrchestratorModel(
    val value: String,
    val label: String,
    val id: String = "",
    val effortLevels: List<String> = emptyList(),
    val defaultEffort: String = "",
)

/** 从 `zeta-hub` 的 `harnesscfg.models` 返回的模型来源与清单。 */
@Immutable
data class HubModelChoices(
    val source: String,
    val models: List<HubModelChoice>,
    val orchestratorModels: List<HubOrchestratorModel> = emptyList(),
    /** 「默认速度」的选项（值和叫法，第一项是标准）；空的不显示那一行。 */
    val speeds: List<Pair<String, String>> = emptyList(),
    val agentModels: List<HubModelChoice> = emptyList(),
) {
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

internal object HubConfigDecoder {
    fun decodePrefs(obj: JsonObject): HubPrefs {
        val wire = HubWireJson.decode(PrefsWire.serializer(), obj, "prefs")
        return HubPrefs(
            dark = wire.dark,
            autoLoadRemoteImages = wire.autoLoadRemoteImages,
            busySendMode = BusySendModes.normalize(wire.busySendMode),
            wrapLines = wire.wrapLines,
        )
    }

    fun decodeArchivedAutomations(obj: JsonObject): HubArchivedAutomations {
        val wire =
            HubWireJson.decode(
                ArchivedAutomationsReplyWire.serializer(),
                obj,
                "settings.archived_automations",
            )
        return HubArchivedAutomations(
            scheduledTasks = wire.scheduledTasks.orEmpty().mapNotNull(::decodeArchivedAutomation),
            notifyRules = wire.notifyRules.orEmpty().mapNotNull(::decodeArchivedAutomation),
        )
    }

    private const val ARCHIVED_NAME_MAX_CHARS = 40

    private fun decodeArchivedAutomation(wire: ArchivedAutomationWire): HubArchivedAutomation? {
        val id = wire.id.trim().takeIf { it.isNotEmpty() } ?: return null
        val name =
            wire.name.takeIf { it.isNotBlank() }
                ?: wire.prompt
                    .lineSequence()
                    .map { it.trim() }
                    .firstOrNull { it.isNotEmpty() }
                    ?.clipChars(ARCHIVED_NAME_MAX_CHARS)
                ?: id
        return HubArchivedAutomation(
            id = id,
            name = name,
            prompt = wire.prompt,
            backend = wire.backend,
            harness = wire.harness,
        )
    }

    fun encodePrefsPatch(patch: HubPrefsPatch): JsonObject =
        HubWireJson.encodeObject(
            PrefsPatchWire.serializer(),
            PrefsPatchWire(
                dark =
                    if (patch.darkSet) OptionalField.Present(patch.dark) else OptionalField.Absent,
                autoLoadRemoteImages = patch.autoLoadRemoteImages,
                busySendMode = patch.busySendMode,
                wrapLines = patch.wrapLines,
            ),
        )

    fun decodeLocal(obj: JsonObject): HubHarnessLocal {
        val wire = HubWireJson.decode(HarnessLocalWire.serializer(), obj, "harnesscfg.local")
        return decodeLocalWire(wire)
    }

    private fun decodeLocalWire(wire: HarnessLocalWire): HubHarnessLocal =
        HubHarnessLocal(
            autoTitle = wire.autoTitle,
            cwd = wire.cwd,
            compactWindows = wire.compactWindows.orEmpty(),
            idleChoices = wire.idleChoices.orEmpty(),
        )

    fun decodeDeviceDefaults(obj: JsonObject): HubDeviceDefaults {
        val wire = HubWireJson.decode(DeviceDefaultsWire.serializer(), obj, "harnesscfg.defaults")
        return HubDeviceDefaults(
            local = decodeLocalWire(wire.local),
            defaults = decodeDefaultsWire(wire.defaults),
            effort = wire.effort?.let(::decodeEffortConfigWire) ?: HubEffortConfig(),
            rev = wire.rev,
        )
    }

    private fun decodeDefaultsWire(wire: HarnessDefaultsWire?): HarnessDefaults {
        val w = wire ?: HarnessDefaultsWire()
        return HarnessDefaults(
            model = w.model.ifEmpty { null },
            permissionMode = w.permissionMode.ifEmpty { null },
            efforts =
                w.efforts
                    .orEmpty()
                    .filterNotNull()
                    .mapNotNull { e ->
                        val model = e.model.ifEmpty { null } ?: return@mapNotNull null
                        e.level.ifEmpty { null }?.let { model to it }
                    }
                    .toMap(),
            effort = w.effort.ifEmpty { null },
            compactWindow = w.compactWindow.takeIf { it > 0 },
            compactWindowMin = w.compactWindowMin,
            toolPermission = w.toolPermission.ifEmpty { null },
            autoCompactPercent = w.autoCompactPercent.takeIf { it > 0 },
            autoCompactChoices =
                w.autoCompactChoices.orEmpty().map { AutoCompactChoice(it.percent, it.tokens) },
            autoCompactTokenLimit = w.autoCompactTokenLimit.takeIf { it > 0 },
            autoCompactTokenLimitScope = w.autoCompactTokenLimitScope,
            permissionFields = w.permissionFields.orEmpty(),
            speed = w.speed.ifEmpty { null },
        )
    }

    fun decodeAssistantEffort(obj: JsonObject): HubAssistantEffort {
        val wire =
            HubWireJson.decode(
                AssistantEffortWire.serializer(),
                obj,
                "harnesscfg.assistant_effort",
            )
        return HubAssistantEffort(wire.ready, wire.levels.orEmpty())
    }

    fun encodeDefaultsChange(
        backend: String,
        harness: String,
        change: HubDefaultsChange,
    ): JsonObject {
        val target = SetDefaultsParamsWire(backend = backend, harness = harness)
        val params =
            when (change) {
                is HubDefaultsChange.Model -> target.copy(model = change.value.orEmpty())
                is HubDefaultsChange.Effort ->
                    target.copy(
                        effort =
                            ModelEffortWire(
                                model = change.model.orEmpty(),
                                level = change.level.orEmpty(),
                            ),
                    )
                is HubDefaultsChange.Speed -> target.copy(speed = change.value)
                is HubDefaultsChange.PermissionMode -> target.copy(permissionMode = change.value)
                is HubDefaultsChange.PermissionField ->
                    target.copy(
                        permissionField = PermissionFieldPatchWire(change.key, change.value),
                    )
                is HubDefaultsChange.ToolPermission -> target.copy(toolPermission = change.value)
                is HubDefaultsChange.CompactWindow ->
                    target.copy(compactWindow = change.tokens ?: 0L)
                is HubDefaultsChange.AutoCompactLimit ->
                    target.copy(autoCompactLimit = change.percent ?: 0)
                is HubDefaultsChange.AutoCompactScope ->
                    target.copy(autoCompactScope = change.scope)
            }
        return HubWireJson.encodeObject(SetDefaultsParamsWire.serializer(), params)
    }

    private fun decodeEffortConfigWire(wire: EffortConfigWire): HubEffortConfig =
        HubEffortConfig(
            inlineValue = wire.inlineValue,
            inlineLevels = wire.inlineLevels.orEmpty(),
            inlineClearable = wire.inlineClearable,
        )

    fun decodeModelsReply(obj: JsonObject): HubModelsReply {
        val wire = HubWireJson.decode(ModelChoicesWire.serializer(), obj, "harnesscfg.models")
        return HubModelsReply(
            choices = decodeModelsWire(wire),
            effort = wire.effort?.let(::decodeEffortConfigWire),
            rev = wire.rev,
        )
    }

    private fun decodeModelsWire(wire: ModelChoicesWire): HubModelChoices {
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
                    defaultEffort = row.defaultEffort,
                )
            }
        return HubModelChoices(
            source = source,
            models = models,
            orchestratorModels = orchestratorModels,
            speeds = wire.speeds.orEmpty().map { it.value to it.name },
            agentModels =
                wire.agentModels.orEmpty().map {
                    HubModelChoice(
                        it.value,
                        it.label,
                        effortLevels = it.effortLevels,
                        defaultEffort = it.defaultEffort,
                        fixed = it.fixed,
                    )
                },
        )
    }
}

/** 按精确值、完整 ID 或剥离思考强度后缀在编排模型候选中匹配目标模型。 */
internal fun findOrchestratorModel(
    candidates: List<HubOrchestratorModel>,
    target: String,
): HubOrchestratorModel? {
    if (target.isEmpty()) return null
    fun match(want: String): HubOrchestratorModel? = candidates.firstOrNull {
        it.value == want || (it.id.isNotEmpty() && it.id == want)
    }
    match(target)?.let {
        return it
    }
    val base = EffortLevels.firstNotNullOfOrNull { (lv, _) ->
        target.removeSuffix("-$lv").takeIf { it != target && it.isNotEmpty() }
    }
    return base?.let(::match)
}

/** 计算编排模型默认思考强度：优先保留合法当前值，其次采用中枢模型声明的默认强度，再次回落 high 或首个允许档位。 */
internal fun defaultEffortForModel(
    matched: HubOrchestratorModel?,
    currentEffort: String,
): String {
    val allowed = matched?.effortLevels.orEmpty()
    if (allowed.isEmpty()) return ""
    val modelDefault = matched?.defaultEffort.orEmpty()
    return when {
        currentEffort.isNotEmpty() && currentEffort in allowed -> currentEffort
        modelDefault.isNotEmpty() && modelDefault in allowed -> modelDefault
        "high" in allowed -> "high"
        else -> allowed.first()
    }
}
