package com.dzshzx.zeta.ui.settings

import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.ui.platform.LocalContext
import com.dzshzx.zeta.core.Conversation
import com.dzshzx.zeta.core.DeviceSettingsStore
import com.dzshzx.zeta.core.HarnessField
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.SetupState
import com.dzshzx.zeta.core.claude.ClaudeConfigCore
import com.dzshzx.zeta.core.claude.ClaudeDefaults
import com.dzshzx.zeta.core.effortChoices
import com.dzshzx.zeta.core.effortLabel
import com.dzshzx.zeta.core.formatTokens
import com.dzshzx.zeta.core.hub.HubEffortConfig
import com.dzshzx.zeta.core.hub.HubEffortRow
import com.dzshzx.zeta.core.hub.HubModelChoices
import com.dzshzx.zeta.core.showToast
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.chat.permissionModeLabel
import com.dzshzx.zeta.ui.chat.permissionModesOf
import com.dzshzx.zeta.ui.chat.toolPermissionsOf
import com.dzshzx.zeta.ui.components.LocalDeviceSettings
import com.dzshzx.zeta.ui.components.miuix.EmptyRow
import com.dzshzx.zeta.ui.components.miuix.ErrorRow
import com.dzshzx.zeta.ui.components.miuix.LoadingRow
import com.dzshzx.zeta.ui.components.miuix.MiuixPage
import com.dzshzx.zeta.ui.components.miuix.PreferenceGroup
import com.dzshzx.zeta.ui.components.miuix.PreferenceGroupScope
import com.dzshzx.zeta.ui.components.miuix.ValuePickerRow
import com.dzshzx.zeta.ui.setup.problem
import com.dzshzx.zeta.ui.setup.rememberConfigClient
import com.dzshzx.zeta.ui.setup.runConfig

private fun notReadFor(harness: String): String =
    Strings.settingsDefaultsNotRead(Harnesses.title(harness))

internal fun defaultModelFollowLabel(choices: HubModelChoices, harness: String): String =
    if (choices.isRelay) harnessFollowLabel(harness)
    else Strings.settingsDefaultsModelBuiltin(Harnesses.title(harness))

internal fun effortFooter(waiting: Boolean, harness: String): String {
    val desc = Harnesses.desc(harness)
    val cmd = desc.effortCommand
    return when {
        waiting && cmd.isNotEmpty() ->
            Strings.settingsDefaultsEffortFooterPendingWithCommand(cmd, desc.title)
        waiting -> Strings.settingsDefaultsEffortFooterPending(desc.title)
        cmd.isNotEmpty() -> Strings.settingsDefaultsEffortFooterWithCommand(cmd)
        else -> Strings.settingsDefaultsEffortFooter()
    }
}

@Composable
private fun rememberDefaultsWriter(
    backend: String,
    harness: String = Harnesses.DEFAULT,
): (ClaudeConfigCore.() -> ClaudeDefaults) -> Unit {
    val deviceSettings = LocalDeviceSettings.current
    val client = rememberConfigClient(backend, harness)
    val scope = rememberCoroutineScope()
    val context = LocalContext.current
    return { change ->
        val epoch = deviceSettings.modelEpoch(backend, harness)
        val choicesGenAtStart = deviceSettings.choicesGen(backend, harness)
        val prevDefaults = deviceSettings.claudeDefaults(backend, harness)
        scope.runConfig(
            {
                val updated = client.change()
                val effortInputsUnchanged =
                    prevDefaults != null &&
                        prevDefaults.model == updated.model &&
                        prevDefaults.effort == updated.effort &&
                        prevDefaults.efforts == updated.efforts
                val effort =
                    if (effortInputsUnchanged) {
                        null
                    } else {
                        deviceSettings.fetchEffortConfigOrNull(backend, harness, updated)
                    }
                Triple(updated, effort, effortInputsUnchanged)
            },
        ) { result ->
            result
                .onSuccess { (updated, effort, effortInputsUnchanged) ->
                    if (
                        deviceSettings.isCurrentModelEpoch(backend, epoch, harness) &&
                            backend in deviceSettings.backends
                    ) {
                        val choicesUnchanged =
                            deviceSettings.choicesGen(backend, harness) == choicesGenAtStart
                        deviceSettings.updateClaudeDefaults(
                            backend,
                            updated,
                            harness,
                            effortConfig = effort.takeIf { choicesUnchanged },
                            preserveEffort = effortInputsUnchanged && choicesUnchanged,
                        )
                    } else if (backend in deviceSettings.backends) {
                        deviceSettings.refreshClaudeDefaults(backend, harness)
                    }
                }
                .onFailure {
                    context.showToast(
                        Strings.settingsDefaultsChangeFailed(it.problem()),
                        long = true,
                    )
                }
        }
    }
}

@Composable
internal fun DefaultModelPreference(
    backend: String,
    harness: String = Harnesses.DEFAULT,
    pendingSummary: String? = null,
) {
    val deviceSettings = LocalDeviceSettings.current
    val write = rememberDefaultsWriter(backend, harness)
    val defaults = deviceSettings.claudeDefaults(backend, harness)
    val choices = deviceSettings.modelChoices(backend, harness)
    val unavailable = choices.isUnknown
    ModelDropdownPreference(
        title = Strings.settingsDefaultsModel(),
        choices = choices,
        harness = harness,
        value = defaults?.model?.takeIf { it != Conversation.DEFAULT_MODEL },
        followLabel = defaultModelFollowLabel(choices, harness),
        summary =
            if (unavailable) pendingSummary ?: modelListPending(deviceSettings, backend) else null,
        enabled = !unavailable,
    ) { value ->
        if (deviceSettings.modelChoiceSelectable(backend, value, harness)) {
            write { setDefaultModel(value) }
        }
    }
}

@Composable
internal fun PerModelEffortPreference(
    backend: String,
    harness: String,
    levels: List<String>,
    value: String?,
    clearable: Boolean = false,
) {
    val write = rememberDefaultsWriter(backend, harness)
    FollowDropdownPreference(
        title = Strings.settingsDefaultsEffort(),
        choices = effortChoices(levels),
        value = value,
        unknown = { effortLabel(it) ?: it },
        followLabel = if (clearable) harnessFollowLabel(harness) else null,
    ) { picked ->
        if (clearable || picked != null) {
            write { setDefaultEffort(null, picked) }
        }
    }
}

@Composable
internal fun DefaultSpeedPreference(backend: String, harness: String) {
    val deviceSettings = LocalDeviceSettings.current
    val write = rememberDefaultsWriter(backend, harness)
    val speeds = deviceSettings.modelChoices(backend, harness).speeds
    FollowDropdownPreference(
        title = Strings.settingsDefaultsSpeed(),
        choices = speeds,
        value = deviceSettings.claudeDefaults(backend, harness)?.speed ?: speeds.first().first,
        unknown = { it.replaceFirstChar(Char::uppercase) },
        followLabel = null,
    ) { value ->
        value?.let { write { setDefaultSpeed(it) } }
    }
}

@Composable
private fun TokenChoicePreference(
    title: String,
    presets: List<Long>,
    current: Long?,
    followLabel: String?,
    summary: String? = null,
    enabled: Boolean = true,
    onSelect: (Long?) -> Unit,
) {
    FollowDropdownPreference(
        title = title,
        choices = presets.map { it.toString() to formatTokens(it) },
        value = current?.toString(),
        unknown = { it.toLongOrNull()?.let(::formatTokens) ?: it },
        followLabel = followLabel,
        summary = summary,
        enabled = enabled,
    ) { value ->
        onSelect(value?.toLong())
    }
}

@Composable
internal fun AutoCompactLimitPreference(
    backend: String,
    harness: String = Harnesses.CODEX,
    enabled: Boolean = true,
    pendingSummary: String? = null,
) {
    val deviceSettings = LocalDeviceSettings.current
    val write = rememberDefaultsWriter(backend, harness)
    val defaults = deviceSettings.claudeDefaults(backend, harness)
    val choices =
        defaults?.autoCompactChoices.orEmpty().map { (percent, tokens) ->
            percent.toString() to
                Strings.settingsDefaultsAutoCompactChoice(percent, formatTokens(tokens))
        }
    val current =
        defaults?.autoCompactPercent?.toString()
            ?: defaults?.autoCompactTokenLimit?.let { "fixed:${formatTokens(it)}" }
    val canPick = enabled && defaults != null && (choices.isNotEmpty() || current != null)
    FollowDropdownPreference(
        title = Strings.settingsDefaultsAutoCompactLimit(),
        unknown = { it.removePrefix("fixed:") },
        choices = choices,
        value = current,
        followLabel =
            if (defaults != null) Strings.settingsDefaultsAutoCompactLimitDefault() else null,
        enabled = canPick,
        summary =
            when {
                defaults == null || !enabled -> pendingSummary
                choices.isEmpty() -> Strings.settingsDefaultsAutoCompactNeedsWindow()
                else -> null
            },
    ) { value ->
        if (value != current) {
            write { setAutoCompactLimit(value?.toInt()) }
        }
    }
}

@Composable
internal fun AutoCompactLimitScopePreference(
    backend: String,
    harness: String = Harnesses.CODEX,
    enabled: Boolean = true,
    pendingSummary: String? = null,
) {
    val deviceSettings = LocalDeviceSettings.current
    val write = rememberDefaultsWriter(backend, harness)
    val defaults = deviceSettings.claudeDefaults(backend, harness)
    val choices = Harnesses.desc(harness).autoCompactLimitScopes.map { it.value to it.label }
    val canPick = enabled && defaults != null
    FollowDropdownPreference(
        title = Strings.settingsDefaultsAutoCompactScope(),
        choices = choices,
        value = defaults?.autoCompactTokenLimitScope?.ifEmpty { null },
        followLabel =
            if (defaults != null) Strings.settingsDefaultsAutoCompactScopeDefault() else null,
        summary = if (canPick) null else pendingSummary,
        enabled = canPick,
    ) { value ->
        write { setAutoCompactScope(value.orEmpty()) }
    }
}

@Composable
internal fun CompactWindowPreference(
    backend: String,
    harness: String = Harnesses.DEFAULT,
    enabled: Boolean = true,
    pendingSummary: String? = null,
) {
    val deviceSettings = LocalDeviceSettings.current
    val write = rememberDefaultsWriter(backend, harness)
    val defaults = deviceSettings.claudeDefaults(backend, harness)
    val canPick = enabled && defaults != null
    TokenChoicePreference(
        title = Strings.settingsDefaultsContextWindow(),
        presets =
            deviceSettings.claudeLocal(backend).effectiveCompactWindows().filter {
                it >= (defaults?.compactWindowMin ?: 0L)
            },
        current = defaults?.compactWindow,
        followLabel = if (defaults != null) Strings.settingsDefaultsContextWindowModel() else null,
        summary = if (canPick) null else pendingSummary,
        enabled = canPick,
    ) { tokens ->
        if (tokens == null || tokens >= (defaults?.compactWindowMin ?: 0L))
            write { setCompactWindow(tokens) }
    }
}

@Composable
internal fun DefaultPermissionModePreference(
    backend: String,
    harness: String = Harnesses.DEFAULT,
) {
    val deviceSettings = LocalDeviceSettings.current
    val write = rememberDefaultsWriter(backend, harness)
    FollowDropdownPreference(
        title =
            if (Harnesses.desc(harness).caps.allowAll) Strings.settingsDefaultsAgyMode()
            else Strings.settingsDefaultsMode(),
        choices = permissionModesOf(harness),
        value = deviceSettings.defaultPermissionMode(backend, harness),
        unknown = ::permissionModeLabel,
        followLabel = null,
    ) { value ->
        value?.let { mode -> write { setDefaultPermissionMode(mode) } }
    }
}

@Composable
internal fun PermissionFieldPreference(backend: String, harness: String, field: HarnessField) {
    val deviceSettings = LocalDeviceSettings.current
    val write = rememberDefaultsWriter(backend, harness)
    FollowDropdownPreference(
        title = field.label,
        choices = field.options.map { it.value to it.label },
        value = deviceSettings.claudeDefaults(backend, harness)?.permissionFields?.get(field.key),
        unknown = field::unlistedLabel,
        followLabel = null,
    ) { value ->
        value?.let { write { setPermissionField(field.key, it) } }
    }
}

@Composable
internal fun DefaultToolPermissionPreference(
    backend: String,
    harness: String,
) {
    val deviceSettings = LocalDeviceSettings.current
    val write = rememberDefaultsWriter(backend, harness)
    val defaults = deviceSettings.claudeDefaults(backend, harness)
    FollowDropdownPreference(
        title = Strings.settingsDefaultsAgyToolPerm(),
        choices = toolPermissionsOf(harness),
        value = defaults?.toolPermission,
        followLabel = null,
    ) { value ->
        value?.let { write { setDefaultToolPermission(it) } }
    }
}

@Composable
internal fun DefaultEffortEntry(
    backend: String,
    harness: String,
    onOpen: () -> Unit,
) {
    val deviceSettings = LocalDeviceSettings.current
    val defaults = deviceSettings.claudeDefaults(backend, harness) ?: return
    val choices = deviceSettings.modelChoices(backend, harness)
    val effortConfig = deviceSettings.effortConfig(backend, harness)
    ValuePickerRow(
        Strings.settingsDefaultsEffort(),
        effortSummary(defaults, choices, harness, effortConfig),
        onOpen,
    )
}

@Composable
internal fun DefaultEffortScreen(
    backend: String,
    harness: String,
    onBack: () -> Unit,
    problem: HostState? = null,
) {
    val deviceSettings = LocalDeviceSettings.current
    val write = rememberDefaultsWriter(backend, harness)
    val defaults = deviceSettings.claudeDefaults(backend, harness)
    val effortConfig = deviceSettings.effortConfig(backend, harness)
    val effortError = deviceSettings.effortConfigError(backend, harness)
    val choices = deviceSettings.modelChoices(backend, harness)
    val waiting = choices.isUnknown
    val usable = deviceSettings.usable(backend)
    LaunchedEffect(deviceSettings, backend, harness, usable, defaults) {
        if (usable) {
            deviceSettings.ensureModelChoices(backend, harness)
            deviceSettings.ensureEffortConfig(backend, harness)
        }
    }
    MiuixPage(title = Strings.settingsDefaultsEffort(), onBack = onBack) {
        item(key = "efforts") {
            PreferenceGroup(footer = effortFooter(waiting, harness)) {
                when {
                    defaults == null -> item { DefaultsGroupPending(backend, harness, problem) }
                    effortConfig != null ->
                        effortItems(
                            effortConfig.rows,
                            harnessFollowLabel(harness),
                            write,
                        )
                    effortError != null ->
                        item {
                            ErrorRow(
                                title = notReadFor(harness),
                                summary = effortError,
                                onRetry = { deviceSettings.retryEffortConfig(backend, harness) },
                            )
                        }
                    else ->
                        item {
                            LoadingRow(Strings.settingsDefaultsReading(Harnesses.title(harness)))
                        }
                }
            }
        }
    }
}

private fun PreferenceGroupScope.effortItems(
    rows: List<HubEffortRow>,
    followLabel: String,
    write: (ClaudeConfigCore.() -> ClaudeDefaults) -> Unit,
) {
    for (row in rows) {
        item {
            val title = row.title.ifEmpty { Strings.settingsDefaultsOtherModels() }
            FollowDropdownPreference(
                title = title,
                choices = effortChoices(row.levels),
                value = row.value.ifEmpty { null },
                unknown = { effortLabel(it) ?: it },
                followLabel = followLabel,
            ) { level ->
                write { setDefaultEffort(row.model.ifEmpty { null }, level) }
            }
        }
    }
}

internal fun effortSummary(
    defaults: ClaudeDefaults,
    choices: HubModelChoices,
    harness: String,
    effortConfig: HubEffortConfig? = null,
): String {
    val perModel: List<String>
    val rest: String?
    if (effortConfig != null) {
        perModel =
            effortConfig.rows
                .filter { it.model.isNotEmpty() && it.value.isNotEmpty() }
                .map { row ->
                    Strings.settingsDefaultsModelEffort(
                        row.title,
                        effortLabel(row.value) ?: row.value,
                    )
                }
        rest =
            effortConfig.rows
                .firstOrNull { it.model.isEmpty() }
                ?.value
                ?.ifEmpty { null }
                ?.let { effortLabel(it) ?: it }
    } else {
        perModel =
            defaults.efforts.map { (model, level) ->
                Strings.settingsDefaultsModelEffort(
                    choices.idName(model),
                    effortLabel(level) ?: level,
                )
            }
        rest = defaults.effort?.let { effortLabel(it) ?: it }
    }
    return when {
        perModel.isEmpty() -> rest ?: Strings.settingsDefaultsEffortUnset(Harnesses.title(harness))
        rest == null -> perModel.joinToString(Strings.settingsDefaultsCommaSeparator())
        else ->
            (perModel +
                    Strings.settingsDefaultsModelEffort(
                        Strings.settingsDefaultsOtherModels(),
                        rest,
                    ))
                .joinToString(Strings.settingsDefaultsCommaSeparator())
    }
}

internal fun hostDefaultsSummary(
    defaults: ClaudeDefaults,
    choices: HubModelChoices,
    harness: String = Harnesses.DEFAULT,
): String {
    val model = defaults.model?.takeUnless { it == Conversation.DEFAULT_MODEL }
    val choice = model?.let { m -> choices.models.firstOrNull { it.value == m || it.id == m } }
    val id = choice?.id?.ifEmpty { null } ?: model
    val name =
        when {
            model == null && choices.isRelay -> defaultModelFollowLabel(choices, harness)
            model == null -> Strings.settingsHomeModelBuiltin()
            choice == null -> model
            else -> choice.shownName(choices.isRelay)
        }
    val effort = effortLabel(id?.let(defaults.efforts::get) ?: defaults.effort)
    return listOfNotNull(name, effort).joinToString(" · ")
}

@Composable
internal fun DefaultsGroupPending(
    backend: String,
    harness: String,
    problem: HostState? = null,
) {
    val deviceSettings = LocalDeviceSettings.current
    val shown = problem ?: hostProblem(deviceSettings, backend)
    val error = deviceSettings.claudeDefaultsError(backend, harness)
    when {
        shown != null -> EmptyRow(notReadFor(harness), shown.text)
        error != null ->
            ErrorRow(
                title = notReadFor(harness),
                summary = error,
                onRetry = { deviceSettings.refreshClaudeDefaults(backend, harness) },
            )
        else -> LoadingRow(Strings.settingsDefaultsReading(Harnesses.title(harness)))
    }
}

internal fun modelListPending(
    deviceSettings: DeviceSettingsStore,
    backend: String,
    setup: SetupState? = null,
    linuxUser: String? = null,
): String =
    hostProblem(deviceSettings, backend, setup, linuxUser)?.text
        ?: Strings.settingsModelListReading()
