package com.dzshzx.zeta.core.hub

import androidx.compose.runtime.Immutable
import com.dzshzx.zeta.core.EffortLevels
import com.dzshzx.zeta.core.claude.ClaudeDefaults
import com.dzshzx.zeta.core.hub.wire.ClaudeDefaultsWire
import com.dzshzx.zeta.core.hub.wire.ClaudeLocalWire
import com.dzshzx.zeta.core.hub.wire.DeviceDefaultsWire
import com.dzshzx.zeta.core.hub.wire.EffortConfigParamsWire
import com.dzshzx.zeta.core.hub.wire.EffortConfigWire
import com.dzshzx.zeta.core.hub.wire.EffortDefaultsWire
import com.dzshzx.zeta.core.hub.wire.HubWireJson
import com.dzshzx.zeta.core.hub.wire.ModelChoicesWire
import com.dzshzx.zeta.core.hub.wire.ModelEffortWire
import com.dzshzx.zeta.core.hub.wire.OptionalField
import com.dzshzx.zeta.core.hub.wire.PrefsPatchWire
import com.dzshzx.zeta.core.hub.wire.PrefsWire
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

/** 从 `zeta-hub` 的 `prefs` 返回的中枢偏好项。 */
data class HubPrefs(
    val dark: Boolean?,
    val autoLoadRemoteImages: Boolean,
    val autoUpdateCheck: Boolean,
    val updateCheckedAt: Long,
    val updateNotified: Int,
    val busySendMode: String = BusySendModes.AFTER_STEP,
    val wrapLines: Boolean = true,
)

/** 发往 `zeta-hub` `prefs.set` 的局部更新补丁；[darkSet]=true 且 [dark]=null 表示清空回跟随系统。 */
data class HubPrefsPatch(
    val darkSet: Boolean = false,
    val dark: Boolean? = null,
    val autoLoadRemoteImages: Boolean? = null,
    val autoUpdateCheck: Boolean? = null,
    val updateCheckedAt: Long? = null,
    val updateNotified: Int? = null,
    val busySendMode: String? = null,
    val wrapLines: Boolean? = null,
) {
    val isEmpty: Boolean
        get() =
            !darkSet &&
                autoLoadRemoteImages == null &&
                autoUpdateCheck == null &&
                updateCheckedAt == null &&
                updateNotified == null &&
                busySendMode == null &&
                wrapLines == null
}

/** 从 `zeta-hub` 的 `claudecfg.local` 返回的单台设备本地 Claude 设置。 */
data class HubClaudeLocal(
    val autoCompact: Boolean,
    val compactPercent: Int?,
    val autoTitle: Boolean,
    val cwd: String,
    val compactPercents: List<Int> = emptyList(),
    val compactWindows: List<Long> = emptyList(),
    val autoCompactLimits: List<Long> = emptyList(),
    val idleChoices: List<Int> = emptyList(),
) {
    fun effectiveCompactPercents(): List<Int> =
        compactPercents.filter { it in 1..100 }.ifEmpty { DEFAULT_COMPACT_PERCENTS }

    fun effectiveCompactWindows(): List<Long> =
        compactWindows.filter { it > 0L }.ifEmpty { DEFAULT_COMPACT_WINDOWS }

    fun effectiveAutoCompactLimits(): List<Long> =
        autoCompactLimits.filter { it > 0L }.ifEmpty { DEFAULT_AUTO_COMPACT_LIMITS }

    fun effectiveIdleChoices(): List<Int> =
        idleChoices.filter { it >= 0 }.ifEmpty { DEFAULT_IDLE_CHOICES }

    companion object {
        private val DEFAULT_COMPACT_PERCENTS = listOf(50, 60, 70, 80, 90)
        private val DEFAULT_COMPACT_WINDOWS =
            listOf(200_000L, 300_000L, 400_000L, 500_000L, 600_000L, 800_000L, 1_000_000L)
        private val DEFAULT_AUTO_COMPACT_LIMITS =
            listOf(100_000L, 150_000L, 200_000L, 300_000L, 400_000L, 500_000L)
        private val DEFAULT_IDLE_CHOICES = listOf(5, 10, 30, 60, 120, 0)
    }
}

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
 * 从 `zeta-hub` 的 `claudecfg.defaults` / `claudecfg.effort` 返回的默认思考强度配置页单行（对应
 * `hub/claudecfg.EffortRow`）。
 */
@Immutable
data class HubEffortRow(
    val model: String,
    val title: String = "",
    val value: String = "",
    val levels: List<String> = emptyList(),
)

/**
 * 从 `zeta-hub` 的 `claudecfg.defaults` / `claudecfg.effort` 返回的默认思考强度配置统一投影（对应
 * `hub/claudecfg.EffortConfig`）；`inlineLevels` 非空即表示内联思考强度下拉可见。
 */
@Immutable
data class HubEffortConfig(
    val mode: String = "",
    val rows: List<HubEffortRow> = emptyList(),
    val inlineValue: String = "",
    val inlineLevels: List<String> = emptyList(),
    val inlineClearable: Boolean = false,
)

/** 从 `zeta-hub` 的 `claudecfg.defaults` 返回的设备本地偏好与远端默认值合并快照。 */
data class HubDeviceDefaults(
    val local: HubClaudeLocal?,
    val defaults: ClaudeDefaults,
    val effort: HubEffortConfig? = null,
)

/** 从 `zeta-hub` 的 `claudecfg.models` 返回的 Orchestrator 可选基础模型与支持思考强度档位。 */
@Immutable
data class HubOrchestratorModel(
    val value: String,
    val label: String,
    val id: String = "",
    val effortLevels: List<String> = emptyList(),
    val defaultEffort: String = "",
)

/** 从 `zeta-hub` 的 `claudecfg.models` 返回的模型来源与清单。 */
@Immutable
data class HubModelChoices(
    val source: String,
    val models: List<HubModelChoice>,
    val orchestratorModels: List<HubOrchestratorModel> = emptyList(),
    /** 「默认速度」的选项（值和叫法，第一项是标准）；空的不显示那一行。 */
    val speeds: List<Pair<String, String>> = emptyList(),
    val agentModels: List<HubModelChoice> = emptyList(),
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
            busySendMode = BusySendModes.normalize(wire.busySendMode),
            wrapLines = wire.wrapLines,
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
                busySendMode = patch.busySendMode,
                wrapLines = patch.wrapLines,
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
            compactPercents = wire.compactPercents.orEmpty(),
            compactWindows = wire.compactWindows.orEmpty(),
            autoCompactLimits = wire.autoCompactLimits.orEmpty(),
            idleChoices = wire.idleChoices.orEmpty(),
        )

    fun decodeDeviceDefaults(obj: JsonObject): HubDeviceDefaults {
        val wire = HubWireJson.decode(DeviceDefaultsWire.serializer(), obj, "claudecfg.defaults")
        return HubDeviceDefaults(
            local = decodeLocalWire(wire.local),
            defaults = decodeDefaultsWire(wire.defaults),
            effort = wire.effort?.let(::decodeEffortConfigWire),
        )
    }

    internal fun decodeDefaults(obj: JsonObject): ClaudeDefaults {
        val wire = HubWireJson.decode(ClaudeDefaultsWire.serializer(), obj, "claudecfg.defaults")
        return decodeDefaultsWire(wire)
    }

    private fun decodeDefaultsWire(wire: ClaudeDefaultsWire?): ClaudeDefaults {
        val w = wire ?: ClaudeDefaultsWire()
        return ClaudeDefaults(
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
            toolPermission = w.toolPermission.ifEmpty { null },
            autoCompactEnabled = w.autoCompactEnabled,
            autoCompactTokenLimit = w.autoCompactTokenLimit.takeIf { it > 0 },
            autoCompactTokenLimitScope = w.autoCompactTokenLimitScope,
            speed = w.speed.ifEmpty { null },
        )
    }

    fun decodeEffortConfig(obj: JsonObject): HubEffortConfig {
        val wire = HubWireJson.decode(EffortConfigWire.serializer(), obj, "claudecfg.effort")
        return decodeEffortConfigWire(wire)
    }

    fun encodeEffortConfigParams(
        backend: String,
        harness: String,
        defaults: ClaudeDefaults,
    ): JsonObject =
        HubWireJson.encodeObject(
            EffortConfigParamsWire.serializer(),
            EffortConfigParamsWire(
                backend = backend,
                harness = harness,
                defaults =
                    EffortDefaultsWire(
                        model = defaults.model.orEmpty(),
                        effort = defaults.effort.orEmpty(),
                        efforts =
                            defaults.efforts.map { (model, level) ->
                                ModelEffortWire(model = model, level = level)
                            },
                    ),
            ),
        )

    private fun decodeEffortConfigWire(wire: EffortConfigWire): HubEffortConfig =
        HubEffortConfig(
            mode = wire.mode,
            rows =
                wire.rows.orEmpty().map { row ->
                    HubEffortRow(
                        model = row.model,
                        title = row.title,
                        value = row.value,
                        levels = row.levels.orEmpty(),
                    )
                },
            inlineValue = wire.inlineValue,
            inlineLevels = wire.inlineLevels.orEmpty(),
            inlineClearable = wire.inlineClearable,
        )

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
