package com.dzshzx.zeta.ui.settings

import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import com.dzshzx.zeta.core.HarnessDesc
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.defaultEffortLevels
import com.dzshzx.zeta.core.effortLabel
import com.dzshzx.zeta.core.filterEffortLevels
import com.dzshzx.zeta.core.hub.HubModelChoice
import com.dzshzx.zeta.core.hub.HubModelChoices
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.i18n.UiLanguage
import com.dzshzx.zeta.ui.chat.permissionModeLabel
import com.dzshzx.zeta.ui.chat.permissionModeTitle
import com.dzshzx.zeta.ui.chat.permissionModesOf
import com.dzshzx.zeta.ui.components.LocalDeviceSettings
import com.dzshzx.zeta.ui.components.miuix.DropdownPreference
import com.dzshzx.zeta.ui.components.miuix.SwitchPreference

/**
 * 「跟随」（[followLabel]）加 [choices]（值和显示名）的扁平下拉；null 表示跟随。[followLabel] 为 null 时没有跟随这一项，只能选 [choices]
 * 里的。[value] 不在 [choices] 里时补一项，显示 [unknown] 给的名字。主机页的新对话默认值，以及定时任务、通知触发、 数字助理、Antigravity
 * 高级设置里的下拉都用它。[enabled] 为 false 时灰着，[summary] 写为什么。[ignoreCase] 时值和选项不分大小写比（模型别名）。
 */
@Composable
internal fun FollowDropdownPreference(
    title: String,
    choices: List<Pair<String, String>>,
    value: String?,
    unknown: (String) -> String = { it },
    followLabel: String?,
    summary: String? = null,
    enabled: Boolean = true,
    ignoreCase: Boolean = false,
    onChange: (String?) -> Unit,
) {
    val lang = UiLanguage.current
    val options =
        remember(choices, value, followLabel, ignoreCase, lang) {
            followOptions(followLabel, choices, value, unknown, ignoreCase)
        }
    DropdownPreference(
        title = title,
        summary = summary,
        enabled = enabled,
        items = remember(options) { options.map { it.second } },
        selectedIndex = options.indexOfFirst { it.first.equals(value, ignoreCase) },
        unknownValue = "",
        onSelectedIndexChange = { index -> options.getOrNull(index)?.let { onChange(it.first) } },
    )
}

private fun followOptions(
    followLabel: String?,
    choices: List<Pair<String, String>>,
    value: String?,
    unknown: (String) -> String,
    ignoreCase: Boolean,
): List<Pair<String?, String>> =
    listOfNotNull<Pair<String?, String>>(followLabel?.let { null to it }) +
        choices +
        listOfNotNull(
            value
                ?.takeIf { v -> choices.none { it.first.equals(v, ignoreCase) } }
                ?.let { it to unknown(it) },
        )

private data class GroupedModelChoices(
    val orchestrators: List<Pair<String, String>>,
    val latest: List<Pair<String, String>>,
    val older: List<Pair<String, String>>,
)

private fun groupHubModelChoices(models: List<HubModelChoice>): GroupedModelChoices {
    val top = models.filterNot { it.older }
    val older = models.filter { it.older }.map { it.value to it.label }
    val (orch, regular) = top.partition { it.orchestrator }
    return if (orch.size >= 2) {
        GroupedModelChoices(
            orchestrators = orch.map { it.value to it.presetLabel },
            latest = regular.map { it.value to it.label },
            older = older,
        )
    } else {
        GroupedModelChoices(
            orchestrators = emptyList(),
            latest = (orch + regular).map { it.value to it.label },
            older = older,
        )
    }
}

@Composable
internal fun ModelDropdownPreference(
    title: String,
    choices: HubModelChoices,
    harness: String,
    value: String?,
    followLabel: String,
    summary: String? = null,
    enabled: Boolean = true,
    desc: HarnessDesc = Harnesses.desc(harness),
    onChange: (String?) -> Unit,
) {
    val grouped = remember(choices.models) { groupHubModelChoices(choices.models) }
    val known = remember(grouped) { grouped.orchestrators + grouped.latest + grouped.older }
    val latestWithUnknown =
        remember(grouped.latest, known, value, desc) {
            val extra =
                value
                    ?.takeIf { v -> known.none { it.first == v } }
                    ?.let { it to desc.subagentModelLabel(it) }
            grouped.latest + listOfNotNull(extra)
        }
    val currentOnChange by rememberUpdatedState(onChange)
    val shownValue =
        remember(choices.models, value, followLabel, desc) {
            if (value == null) followLabel
            else
                choices.models.firstOrNull { it.value == value }?.label
                    ?: desc.subagentModelLabel(value)
        }
    DropdownPreference(
        title = title,
        entries =
            remember(latestWithUnknown, grouped, value, followLabel) {
                choiceEntries(
                    latest = latestWithUnknown,
                    older = grouped.older,
                    selected = value,
                    onPick = { currentOnChange(it) },
                    lead = listOf(null to followLabel),
                    orchestrators = grouped.orchestrators,
                )
            },
        summary = summary,
        value = shownValue,
        enabled = enabled,
    )
}

internal fun harnessFollowLabel(harness: String): String =
    Strings.commonFollowTool(Harnesses.title(harness))

internal fun harnessBadge(harness: String): String? {
    val active = Harnesses.parseOrNull(harness) ?: return harness.trim().ifEmpty { null }
    return if (active == Harnesses.DEFAULT) null else Harnesses.shortTitle(active)
}

@Composable
internal fun rememberDeviceModelChoices(backend: String, harness: String): HubModelChoices {
    val settings = LocalDeviceSettings.current
    val usable = settings.usable(backend)
    LaunchedEffect(settings, backend, harness, usable) {
        if (usable) settings.ensureModelChoices(backend, harness)
    }
    return settings.modelChoices(backend, harness)
}

@Composable
internal fun ModelPreference(
    backend: String,
    model: String?,
    harness: String = Harnesses.DEFAULT,
    pendingSummary: String? = null,
    enabled: Boolean = true,
    onChange: (String?) -> Unit,
) {
    val deviceSettings = LocalDeviceSettings.current
    val choices = rememberDeviceModelChoices(backend, harness)
    ModelDropdownPreference(
        title = Strings.settingsFollowModel(),
        choices = choices,
        harness = harness,
        desc = deviceSettings.harnessDescription(backend, harness),
        value = model,
        followLabel = harnessFollowLabel(harness),
        summary =
            if (choices.isUnknown) pendingSummary ?: modelListPending(deviceSettings, backend)
            else null,
        enabled = enabled && !choices.isUnknown,
    ) { value ->
        if (deviceSettings.modelChoiceSelectable(backend, value, harness)) onChange(value)
    }
}

@Composable
internal fun EffortPreference(
    effort: String?,
    harness: String = Harnesses.DEFAULT,
    allowed: List<String>? = null,
    enabled: Boolean = true,
    summary: String? = null,
    onChange: (String?) -> Unit,
) {
    val lang = UiLanguage.current
    val choices =
        remember(allowed, harness, lang) {
            if (allowed == null) defaultEffortLevels(harness) else filterEffortLevels(allowed)
        }
    FollowDropdownPreference(
        Strings.settingsFollowEffort(),
        choices,
        effort,
        unknown = { effortLabel(it) ?: it },
        followLabel = harnessFollowLabel(harness),
        summary = summary,
        enabled = enabled,
        onChange = onChange,
    )
}

@Composable
internal fun HarnessPreference(
    harness: String,
    enabled: Boolean = true,
    onChange: (String) -> Unit,
) {
    val shown = Harnesses.parseOrNull(harness) ?: harness.trim().ifEmpty { Harnesses.DEFAULT }
    HarnessPreference(shown, followLabel = null, enabled = enabled) { it?.let(onChange) }
}

@Composable
internal fun HarnessPreference(
    harness: String?,
    followLabel: String?,
    enabled: Boolean = true,
    onChange: (String?) -> Unit,
) =
    FollowDropdownPreference(
        Strings.setupInstallCli(),
        Harnesses.DISPLAY.map { it to Harnesses.shortTitle(it) },
        harness,
        followLabel = followLabel,
        enabled = enabled,
        onChange = onChange,
    )

internal fun migratePermissionForHarness(
    targetHarness: String,
    mode: String,
    allowAll: Boolean,
): Pair<String, Boolean> = Harnesses.normalizePermission(targetHarness, mode, allowAll)

@Composable
internal fun PermissionModePreference(
    harness: String,
    mode: String,
    allowAll: Boolean,
    enabled: Boolean = true,
    onMode: (String) -> Unit,
    onAllowAll: (Boolean) -> Unit,
) {
    FollowDropdownPreference(
        title = permissionModeTitle(harness),
        choices = permissionModesOf(harness),
        value = mode,
        unknown = ::permissionModeLabel,
        followLabel = null,
        enabled = enabled,
    ) {
        it?.let(onMode)
    }
    if (Harnesses.desc(harness).caps.allowAll) {
        SwitchPreference(
            title = Strings.settingsFollowAgyAllowAll(),
            summary = Strings.settingsFollowAgyAllowAllSummary(),
            checked = allowAll,
            enabled = enabled,
            onCheckedChange = onAllowAll,
        )
    }
}
