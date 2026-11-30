package com.dzshzx.zeta.ui.settings

import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import com.dzshzx.zeta.core.Conversation
import com.dzshzx.zeta.core.ConversationHub
import com.dzshzx.zeta.core.EffortLevels
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.ModelOption
import com.dzshzx.zeta.core.isOrchestratorModel
import com.dzshzx.zeta.core.readableModelId
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.chat.AgyModes
import com.dzshzx.zeta.ui.chat.PermissionModes
import com.dzshzx.zeta.ui.chat.permissionModeLabel
import com.dzshzx.zeta.ui.components.miuix.DropdownPreference
import com.dzshzx.zeta.ui.components.miuix.DropdownValuePreference
import top.yukonga.miuix.kmp.preference.SwitchPreference

/**
 * 「跟随」（[followLabel]）加 [choices]（值和显示名）的扁平下拉；null 表示跟随。[followLabel] 为 null 时没有跟随这一项，只能选 [choices]
 * 里的。[value] 不在 [choices] 里时补一项，显示 [unknown] 给的名字。主机页的新对话默认值，以及定时任务、通知触发、 数字助理、Antigravity
 * 高级设置里的下拉都用它。[enabled] 为 false 时灰着，[summary] 写为什么。
 */
@Composable
internal fun FollowDropdownPreference(
    title: String,
    choices: List<Pair<String, String>>,
    value: String?,
    unknown: (String) -> String = { it },
    followLabel: String? = Strings.commonFollowClaudeCode(),
    summary: String? = null,
    enabled: Boolean = true,
    onChange: (String?) -> Unit,
) {
    val options =
        remember(choices, value, followLabel) {
            followOptions(followLabel, choices, value, unknown)
        }
    DropdownPreference(
        title = title,
        summary = summary,
        enabled = enabled,
        items = remember(options) { options.map { it.second } },
        selectedIndex = options.indexOfFirst { it.first == value },
        onSelectedIndexChange = { index -> options.getOrNull(index)?.let { onChange(it.first) } },
    )
}

/** 「跟随」项（[followLabel] 为 null 时没有）+ [choices]，[value] 不在 [known] 里时末尾补一项 [unknown] 给的名字。 */
private fun followOptions(
    followLabel: String?,
    choices: List<Pair<String, String>>,
    value: String?,
    unknown: (String) -> String,
    known: List<Pair<String, String>> = choices,
): List<Pair<String?, String>> =
    listOfNotNull<Pair<String?, String>>(followLabel?.let { null to it }) +
        choices +
        listOfNotNull(
            value?.takeIf { v -> known.none { it.first == v } }?.let { it to unknown(it) },
        )

/** 带「Orchestrator」与「更多模型」二级菜单的模型下拉，供设备页默认模型与任务/助理模型选择共用。 */
@Composable
internal fun ModelDropdownPreference(
    title: String,
    models: List<ModelOption>,
    value: String?,
    followLabel: String,
    summary: String? = null,
    enabled: Boolean = true,
    excludeDefault: Boolean = false,
    onChange: (String?) -> Unit,
) {
    val menu =
        remember(models, excludeDefault) {
            val base = modelChoices(models)
            val latest =
                if (excludeDefault) base.latest.filter { it.first != Conversation.DEFAULT_MODEL }
                else base.latest
            base.copy(latest = latest)
        }
    val hasSubmenu =
        remember(menu) {
            menu.older.isNotEmpty() || menu.latest.count { isOrchestratorModel(it.first) } >= 2
        }
    if (!hasSubmenu) {
        val ordered = remember(menu.latest) { orderSingleOrchestrator(menu.latest) }
        FollowDropdownPreference(
            title = title,
            choices = ordered,
            value = value,
            unknown = ::readableModelId,
            followLabel = followLabel,
            summary = summary,
            enabled = enabled,
            onChange = onChange,
        )
        return
    }
    val options =
        remember(menu, value, followLabel) {
            followOptions(
                followLabel,
                menu.latest,
                value,
                ::readableModelId,
                menu.latest + menu.older,
            )
        }
    val currentOnChange by rememberUpdatedState(onChange)
    val shownValue =
        remember(options, menu.older, value) {
            (options.firstOrNull { it.first == value }
                    ?: menu.older.firstOrNull { it.first == value })
                ?.second
        }
    DropdownValuePreference(
        title = title,
        entries =
            remember(options, menu.older, value) {
                choiceEntries(options, menu.older, value) { currentOnChange(it) }
            },
        summary = summary,
        value = shownValue,
        enabled = enabled,
    )
}

internal fun harnessFollowLabel(harness: String): String =
    if (Harnesses.normalize(harness) == Harnesses.AGY) Strings.commonFollowAntigravity()
    else Strings.commonFollowClaudeCode()

/** 列表副标题里的工具名：默认工具（Claude Code）不写，其他工具写短名。 */
internal fun harnessBadge(harness: String): String? =
    if (Harnesses.normalize(harness) == Harnesses.CLAUDE) null else Harnesses.shortTitle(harness)

/**
 * 「模型」：跟随对应工具的默认，或 [modelChoices] 里的一个（旧版本在「更多模型」里）。列的是主机 [backend] 上 [harness]
 * 报的模型：定时任务、通知触发是它们所在的那台，数字助理是手机本机。
 */
@Composable
internal fun ModelPreference(
    hub: ConversationHub,
    backend: String,
    model: String?,
    harness: String = Harnesses.CLAUDE,
    onChange: (String?) -> Unit,
) {
    val usable = hub.usable(backend)
    LaunchedEffect(hub, backend, harness, usable) {
        if (usable) hub.ensureModelSource(backend, harness)
    }
    ModelDropdownPreference(
        title = Strings.settingsFollowModel(),
        models = hub.modelOptions(backend, harness),
        value = model,
        followLabel = harnessFollowLabel(harness),
        enabled = !hub.modelSourceChanging(backend, harness),
    ) { value ->
        if (hub.modelSelectable(backend, value, harness)) onChange(value)
    }
}

/** 「思考强度」：跟随对应工具的默认（按模型存的），或可选思考强度档位之一。[allowed] 非空时仅列该模型支持的档位。 */
@Composable
internal fun EffortPreference(
    effort: String?,
    harness: String = Harnesses.CLAUDE,
    allowed: List<String>? = null,
    onChange: (String?) -> Unit,
) {
    val choices =
        remember(allowed) {
            if (allowed == null) EffortLevels else EffortLevels.filter { it.first in allowed }
        }
    FollowDropdownPreference(
        Strings.settingsFollowEffort(),
        choices,
        effort,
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
        Harnesses.ALL.map { it to Harnesses.shortTitle(it) },
        harness,
        unknown = Harnesses::shortTitle,
        followLabel = followLabel,
        onChange = onChange,
    )

/** 切换工具时规整权限模式与全部放行：Claude 的完全放行切到 Antigravity 拆成自动判断加全部放行；切回 Claude 清掉全部放行。 */
internal fun migratePermissionForHarness(
    targetHarness: String,
    mode: String,
    allowAll: Boolean,
): Pair<String, Boolean> =
    if (Harnesses.normalize(targetHarness) == Harnesses.AGY) {
        if (mode == "bypassPermissions") "auto" to true else mode to allowAll
    } else {
        mode to false
    }

/**
 * 后台运行（定时任务、通知触发）的权限设置：没有“跟随”，在任务上明确选一个，没人看着的运行能做什么不随别处的默认值变。 Claude Code 仍是五项权限模式下拉；Antigravity
 * 为四项模式（[AgyModes]）下拉加独立的「全部放行」开关。
 */
@Composable
internal fun PermissionModePreference(
    harness: String,
    mode: String,
    allowAll: Boolean,
    onMode: (String) -> Unit,
    onAllowAll: (Boolean) -> Unit,
) {
    val isAgy = Harnesses.normalize(harness) == Harnesses.AGY
    FollowDropdownPreference(
        title = if (isAgy) Strings.settingsFollowAgyMode() else Strings.settingsFollowMode(),
        choices = if (isAgy) AgyModes else PermissionModes,
        value = mode,
        unknown = ::permissionModeLabel,
        followLabel = null,
    ) {
        it?.let(onMode)
    }
    if (isAgy) {
        SwitchPreference(
            title = Strings.settingsFollowAgyAllowAll(),
            summary = Strings.settingsFollowAgyAllowAllSummary(),
            checked = allowAll,
            onCheckedChange = onAllowAll,
        )
    }
}
