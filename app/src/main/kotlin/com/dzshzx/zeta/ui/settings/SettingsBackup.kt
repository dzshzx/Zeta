package com.dzshzx.zeta.ui.settings

import com.dzshzx.zeta.core.BackupChange
import com.dzshzx.zeta.core.BackupKeySpec
import com.dzshzx.zeta.core.BackupPlan
import com.dzshzx.zeta.core.BackupSkip
import com.dzshzx.zeta.core.EffortLevels
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.ParsedBackup
import com.dzshzx.zeta.core.SavedPrompts
import com.dzshzx.zeta.core.SettingsBackupCore
import com.dzshzx.zeta.core.hub.BusySendModes
import com.dzshzx.zeta.core.notify.NotifyRules
import com.dzshzx.zeta.core.schedule.Schedules
import com.dzshzx.zeta.i18n.Strings
import kotlin.math.roundToInt
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.booleanOrNull
import kotlinx.serialization.json.contentOrNull
import kotlinx.serialization.json.floatOrNull
import kotlinx.serialization.json.intOrNull

internal class BackupItem(
    private val spec: BackupKeySpec,
    private val labelOf: () -> String,
    val show: (JsonElement) -> String,
) {
    val key: String
        get() = spec.key

    val label: String
        get() = labelOf()
}

internal data class SkippedItem(val key: String, val label: String, val reason: String)

internal data class ItemChange(val key: String, val label: String, val from: String, val to: String)

internal sealed interface BackupFile {
    data class Invalid(val reason: String) : BackupFile

    /** [values] 是校验通过的项（键 → 规整后的值）；[skipped] 是文件里有、但不导入的项。 */
    data class Valid(
        val version: Int,
        val app: String?,
        val exportedAt: String?,
        val values: Map<String, JsonElement>,
        val skipped: List<SkippedItem>,
        internal val core: ParsedBackup.Valid,
    ) : BackupFile
}

internal data class ImportPlan(
    val changes: List<ItemChange>,
    val unchanged: List<String>,
    val skipped: List<SkippedItem>,
    internal val core: BackupPlan,
)

internal object SettingsBackup {
    const val FORMAT = SettingsBackupCore.FORMAT
    const val VERSION = SettingsBackupCore.VERSION
    const val MAX_BYTES = SettingsBackupCore.MAX_BYTES

    val machineKeys: Map<String, () -> String>
        get() = SettingsBackupCore.machineKeys

    val HUB_KEYS: Set<String>
        get() = SettingsBackupCore.HUB_KEYS

    val HUB_ONLY_KEYS: Set<String>
        get() = SettingsBackupCore.HUB_ONLY_KEYS

    private data class Presentation(
        val labelOf: () -> String,
        val show: (JsonElement) -> String,
    )

    private val presentations: Map<String, Presentation> =
        mapOf(
            "dark" to
                Presentation(Strings::settingsTitleAppearance) { v ->
                    when ((v as? JsonPrimitive)?.booleanOrNull) {
                        null -> Strings.commonFollowSystem()
                        true -> Strings.commonThemeDark()
                        false -> Strings.commonThemeLight()
                    }
                },
            "interfaceScale" to
                Presentation(Strings::settingsAppearanceScale) { v ->
                    "${(((v as? JsonPrimitive)?.floatOrNull ?: 1f) * 100).roundToInt()}%"
                },
            "keepScreenOn" to boolPresentation(Strings::settingsBackupKeepScreenOn),
            "autoLoadRemoteImages" to boolPresentation(Strings::settingsHomeAutoLoadImages),
            "wrapLines" to boolPresentation(Strings::settingsHomeWrapLines),
            "busySendMode" to
                Presentation(Strings::settingsHomeBusySendMode) { v ->
                    when (BusySendModes.normalize(v.text())) {
                        BusySendModes.INTERRUPT -> Strings.settingsBusySendInterrupt()
                        BusySendModes.AFTER_TURN -> Strings.settingsBusySendAfterTurn()
                        else -> Strings.settingsBusySendAfterStep()
                    }
                },
            "autoReadAnswers" to boolPresentation(Strings::settingsHomeAutoRead),
            "autoTitle" to boolPresentation(Strings::settingsCompactAutoTitle),
            "phoneTools" to boolPresentation(Strings::settingsTitlePhone),
            "backgroundScreen" to boolPresentation(Strings::settingsPhoneAgentDisplay),
            "accessibilityGuard" to boolPresentation(Strings::settingsBackupAccessibilityGuard),
            "defaultHarness" to
                Presentation(Strings::settingsHostDefaultHarness) { v ->
                    Harnesses.shortTitle(Harnesses.normalize(v.text()))
                },
            "assistantHarness" to
                optionalPresentation(
                    Strings::settingsBackupAssistantHarness,
                    Strings::commonFollowDeviceDefault,
                ) {
                    Harnesses.ALL.associateWith(Harnesses::shortTitle)
                },
            "assistantModel" to
                optionalPresentation(
                    Strings::settingsBackupAssistantModel,
                    Strings::commonFollowDefaultTool,
                ),
            "assistantEffort" to
                optionalPresentation(
                    Strings::settingsBackupAssistantEffort,
                    Strings::commonFollowDefaultTool,
                ) {
                    EffortLevels.toMap()
                },
            "autoCompact" to boolPresentation(Strings::settingsCompactAuto),
            "autoUpdateCheck" to boolPresentation(Strings::settingsAutoCheckUpdates),
            "autoCompactPercent" to
                Presentation(Strings::settingsCompactTiming) { v ->
                    compactPercentLabel((v as? JsonPrimitive)?.intOrNull)
                },
            "cwd" to Presentation(Strings::settingsBackupDefaultCwd) { v -> v.text().orEmpty() },
            "pinnedSessions" to
                Presentation(Strings::settingsBackupPinned) { v ->
                    (v as? JsonArray)
                        ?.size
                        ?.takeIf { it > 0 }
                        ?.let(Strings::settingsBackupPinnedCount) ?: Strings.commonNone()
                },
            "sharedFolders" to
                Presentation(Strings::settingsBackupSharedFolders) { v ->
                    SettingsBackupCore.foldersOf(v)
                        .joinToString(Strings.commonListSeparator()) { it.name }
                        .ifEmpty { Strings.commonNone() }
                },
            SavedPrompts.KEY to
                Presentation(Strings::settingsBackupSavedPrompts) { v ->
                    (v as? JsonArray)
                        ?.size
                        ?.takeIf { it > 0 }
                        ?.let(Strings::settingsBackupPromptCount) ?: Strings.commonNone()
                },
            Schedules.KEY to Presentation(Strings::settingsTitleSchedules, ::names),
            NotifyRules.KEY to Presentation(Strings::settingsTitleNotifyTriggers, ::names),
        )

    val items: List<BackupItem> =
        SettingsBackupCore.specs.map { spec ->
            val p = presentations.getValue(spec.key)
            BackupItem(spec, p.labelOf, p.show)
        }

    private val byKey = items.associateBy { it.key }

    fun export(prefs: Map<String, *>, app: String, exportedAt: String): String =
        SettingsBackupCore.export(prefs, app, exportedAt)

    fun parse(text: String): BackupFile =
        when (val parsed = SettingsBackupCore.parse(text)) {
            is ParsedBackup.Invalid -> BackupFile.Invalid(parsed.reason)
            is ParsedBackup.Valid ->
                BackupFile.Valid(
                    version = parsed.version,
                    app = parsed.app,
                    exportedAt = parsed.exportedAt,
                    values = parsed.values,
                    skipped = parsed.skipped.map(::toSkippedItem),
                    core = parsed,
                )
        }

    fun plan(
        backup: BackupFile.Valid,
        prefs: Map<String, *>,
        extraSkips: Map<String, String> = emptyMap(),
    ): ImportPlan {
        val corePlan = SettingsBackupCore.plan(backup.core, prefs, extraSkips)
        val fromHarness =
            effectiveAssistantHarness(
                prefs["assistantHarness"] as? String,
                prefs["defaultHarness"] as? String,
            )
        val toAssistantHarness =
            if ("assistantHarness" in backup.values) backup.values["assistantHarness"]?.text()
            else prefs["assistantHarness"] as? String
        val toDefaultHarness =
            if ("defaultHarness" in backup.values) backup.values["defaultHarness"]?.text()
            else prefs["defaultHarness"] as? String
        val toHarness = effectiveAssistantHarness(toAssistantHarness, toDefaultHarness)
        return ImportPlan(
            changes = corePlan.changes.map { toItemChange(it, fromHarness, toHarness) },
            unchanged = corePlan.unchangedKeys.map { byKey.getValue(it).label },
            skipped = corePlan.skipped.map(::toSkippedItem),
            core = corePlan,
        )
    }

    fun writes(backup: BackupFile.Valid, plan: ImportPlan): Map<String, Any?> =
        SettingsBackupCore.writes(backup.core, plan.core)

    private fun toSkippedItem(skip: BackupSkip): SkippedItem =
        SkippedItem(skip.key, byKey[skip.key]?.label ?: skip.key, skip.reason)

    private fun toItemChange(
        change: BackupChange,
        fromHarness: String?,
        toHarness: String?,
    ): ItemChange {
        val item = byKey.getValue(change.key)
        return ItemChange(
            change.key,
            item.label,
            formatBackupValue(item, change.from, fromHarness),
            formatBackupValue(item, change.to, toHarness),
        )
    }

    private fun formatBackupValue(
        item: BackupItem,
        value: JsonElement,
        assistantHarness: String?,
    ): String {
        if (
            (item.key == "assistantModel" || item.key == "assistantEffort") && value.text() == null
        ) {
            return followAssistantToolLabel(assistantHarness)
        }
        return item.show(value)
    }

    private fun effectiveAssistantHarness(
        assistantHarness: String?,
        defaultHarness: String?,
    ): String? =
        assistantHarness?.takeIf { it in Harnesses.ALL }
            ?: defaultHarness?.takeIf { it in Harnesses.ALL }

    private fun followAssistantToolLabel(harness: String?): String =
        harness?.let { Strings.commonFollowTool(Harnesses.title(it)) }
            ?: Strings.commonFollowDefaultTool()

    private fun JsonElement.text(): String? =
        (this as? JsonPrimitive)?.takeIf { it.isString }?.contentOrNull

    private fun boolPresentation(labelOf: () -> String) =
        Presentation(labelOf) { v ->
            if ((v as? JsonPrimitive)?.booleanOrNull == true) Strings.settingsBackupOn()
            else Strings.settingsBackupOff()
        }

    private fun optionalPresentation(
        labelOf: () -> String,
        unset: () -> String,
        labels: () -> Map<String, String> = { emptyMap() },
    ) = Presentation(labelOf) { v -> v.text()?.let { labels()[it] ?: it } ?: unset() }

    private fun names(v: JsonElement): String =
        (v as? JsonArray)
            .orEmpty()
            .mapNotNull { (it as? JsonObject)?.get("name")?.text() }
            .joinToString(Strings.commonListSeparator())
            .ifEmpty { Strings.commonNone() }
}
