package com.dzshzx.zeta.ui.settings

import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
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
import top.yukonga.miuix.kmp.preference.SwitchPreference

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
        // 只有没有跟随项、又还没读到值（null）时对不上：不显示值
        unknownValue = "",
        onSelectedIndexChange = { index -> options.getOrNull(index)?.let { onChange(it.first) } },
    )
}

/** 「跟随」项（[followLabel] 为 null 时没有）+ [choices]，[value] 不在 [choices] 里时末尾补一项 [unknown] 给的名字。 */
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

/**
 * 模型下拉：有 Orchestrator 预设或旧版本模型时收进「Orchestrator」「更多模型」二级菜单。设备页默认模型与任务、助理的模型选择共用。
 * 选中的值不在清单里（清单还没读到、是别处设的别名）时，按工具 [harness] 的叫法显示（sonnet 是 Sonnet），不显示原样的别名。
 */
@Composable
internal fun ModelDropdownPreference(
    title: String,
    choices: HubModelChoices,
    harness: String,
    value: String?,
    followLabel: String,
    summary: String? = null,
    enabled: Boolean = true,
    onChange: (String?) -> Unit,
) {
    val grouped = remember(choices.models) { groupHubModelChoices(choices.models) }
    val known = remember(grouped) { grouped.orchestrators + grouped.latest + grouped.older }
    val latestWithUnknown =
        remember(grouped.latest, known, value) {
            val extra =
                value
                    ?.takeIf { v -> known.none { it.first == v } }
                    ?.let { it to Harnesses.desc(harness).subagentModelLabel(it) }
            grouped.latest + listOfNotNull(extra)
        }
    val currentOnChange by rememberUpdatedState(onChange)
    val shownValue =
        remember(choices.models, value, followLabel, harness) {
            if (value == null) followLabel
            else
                choices.models.firstOrNull { it.value == value }?.label
                    ?: Harnesses.desc(harness).subagentModelLabel(value)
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

/** 列表副标题里的工具名：默认工具（[Harnesses.DEFAULT]）不写，其他工具写短名。 */
internal fun harnessBadge(harness: String): String? =
    if (Harnesses.normalize(harness) == Harnesses.DEFAULT) null else Harnesses.shortTitle(harness)

/** 设备可用时加载对应工具的模型清单，断线重连后重新检查。 */
@Composable
internal fun rememberDeviceModelChoices(backend: String, harness: String): HubModelChoices {
    val settings = LocalDeviceSettings.current
    val usable = settings.usable(backend)
    LaunchedEffect(settings, backend, harness, usable) {
        if (usable) settings.ensureModelChoices(backend, harness)
    }
    return settings.modelChoices(backend, harness)
}

/**
 * 「模型」：跟随对应工具的默认，或中枢清单里的一个（旧版本在「更多模型」里）。列的是主机 [backend] 上 [harness]
 * 的模型：定时任务、通知触发是它们所在的那台，数字助理是手机本机。还没拿到清单时灰着，副标题写原因（[modelListPending]）。
 */
@Composable
internal fun ModelPreference(
    backend: String,
    model: String?,
    harness: String = Harnesses.DEFAULT,
    pendingSummary: String? = null,
    onChange: (String?) -> Unit,
) {
    val deviceSettings = LocalDeviceSettings.current
    val choices = rememberDeviceModelChoices(backend, harness)
    ModelDropdownPreference(
        title = Strings.settingsFollowModel(),
        choices = choices,
        harness = harness,
        value = model,
        followLabel = harnessFollowLabel(harness),
        summary =
            if (choices.isUnknown) pendingSummary ?: modelListPending(deviceSettings, backend)
            else null,
        enabled = !choices.isUnknown,
    ) { value ->
        if (deviceSettings.modelChoiceSelectable(backend, value, harness)) onChange(value)
    }
}

/** 「思考强度」：跟随对应工具的默认（按模型存的），或可选思考强度档位之一。[allowed] 非空时仅列该模型支持的档位。 */
@Composable
internal fun EffortPreference(
    effort: String?,
    harness: String = Harnesses.DEFAULT,
    allowed: List<String>? = null,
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
        onChange = onChange,
    )
}

/** 后台运行（定时任务、通知触发）的「命令行工具」选择：Claude Code 或 Antigravity。 */
@Composable
internal fun HarnessPreference(harness: String, onChange: (String) -> Unit) =
    HarnessPreference(Harnesses.normalize(harness), followLabel = null) { it?.let(onChange) }

/** 带「跟随」选项的「命令行工具」选择（如数字助理的跟随设备默认 / Claude Code / Antigravity）；[followLabel] 为 null 时没有跟随项。 */
@Composable
internal fun HarnessPreference(
    harness: String?,
    followLabel: String?,
    onChange: (String?) -> Unit,
) =
    FollowDropdownPreference(
        Strings.setupInstallCli(),
        Harnesses.DISPLAY.map { it to Harnesses.shortTitle(it) },
        harness,
        followLabel = followLabel,
        onChange = onChange,
    )

/** 切换工具时规整权限模式与全部放行：完全放行切到没有这一模式、另有全部放行的工具时拆成自动判断加全部放行；切到没有全部放行的工具时清掉。 */
internal fun migratePermissionForHarness(
    targetHarness: String,
    mode: String,
    allowAll: Boolean,
): Pair<String, Boolean> = Harnesses.normalizePermission(targetHarness, mode, allowAll)

/** 后台运行（定时任务、通知触发）的权限设置：没有“跟随”，在任务上明确选一个，没人看着的运行能做什么不随别处的默认值变。模式下拉列工具描述里的模式； 工具有全部放行时另加一个开关。 */
@Composable
internal fun PermissionModePreference(
    harness: String,
    mode: String,
    allowAll: Boolean,
    onMode: (String) -> Unit,
    onAllowAll: (Boolean) -> Unit,
) {
    FollowDropdownPreference(
        title = permissionModeTitle(harness),
        choices = permissionModesOf(harness),
        value = mode,
        unknown = ::permissionModeLabel,
        followLabel = null,
    ) {
        it?.let(onMode)
    }
    if (Harnesses.desc(harness).caps.allowAll) {
        SwitchPreference(
            title = Strings.settingsFollowAgyAllowAll(),
            summary = Strings.settingsFollowAgyAllowAllSummary(),
            checked = allowAll,
            onCheckedChange = onAllowAll,
        )
    }
}
