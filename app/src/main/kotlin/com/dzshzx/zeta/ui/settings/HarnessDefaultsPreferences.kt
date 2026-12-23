package com.dzshzx.zeta.ui.settings

import androidx.compose.runtime.Composable
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.ui.platform.LocalContext
import com.dzshzx.zeta.core.Conversation
import com.dzshzx.zeta.core.DeviceSettingsStore
import com.dzshzx.zeta.core.HarnessField
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.ServeError
import com.dzshzx.zeta.core.effortChoices
import com.dzshzx.zeta.core.effortLabel
import com.dzshzx.zeta.core.formatTokens
import com.dzshzx.zeta.core.harness.HarnessDefaults
import com.dzshzx.zeta.core.hub.HubDefaultsChange
import com.dzshzx.zeta.core.hub.HubModelChoices
import com.dzshzx.zeta.core.showToast
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.chat.permissionModeLabel
import com.dzshzx.zeta.ui.chat.permissionModesOf
import com.dzshzx.zeta.ui.chat.toolPermissionsOf
import com.dzshzx.zeta.ui.components.LocalDeviceSettings
import com.dzshzx.zeta.ui.components.LocalHubBridge
import com.dzshzx.zeta.ui.components.miuix.EmptyRow
import com.dzshzx.zeta.ui.components.miuix.ErrorRow
import com.dzshzx.zeta.ui.components.miuix.LoadingRow
import com.dzshzx.zeta.ui.setup.problem
import com.dzshzx.zeta.ui.setup.runConfig

private fun notReadFor(harness: String): String =
    Strings.settingsDefaultsNotRead(Harnesses.title(harness))

internal fun defaultModelFollowLabel(choices: HubModelChoices, harness: String): String =
    if (choices.isRelay) harnessFollowLabel(harness)
    else Strings.settingsDefaultsModelBuiltin(Harnesses.title(harness))

@Composable
private fun rememberDefaultsWriter(
    backend: String,
    harness: String = Harnesses.DEFAULT,
): (HubDefaultsChange) -> Unit {
    val deviceSettings = LocalDeviceSettings.current
    val config = LocalHubBridge.current?.config
    val scope = rememberCoroutineScope()
    val context = LocalContext.current
    return { change ->
        val epoch = deviceSettings.modelEpoch(backend, harness)
        scope.runConfig(
            {
                val ops = config ?: throw ServeError(Strings.coreNotConnected())
                ops.setDefaults(backend, harness, change)
            },
        ) { result ->
            result
                .onSuccess { updated ->
                    if (backend !in deviceSettings.backends) return@onSuccess
                    if (deviceSettings.isCurrentModelEpoch(backend, epoch, harness)) {
                        deviceSettings.acceptDefaults(backend, harness, updated)
                    } else {
                        deviceSettings.refreshHarnessDefaults(backend, harness)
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
    val defaults = deviceSettings.harnessDefaults(backend, harness)
    val choices = deviceSettings.modelChoices(backend, harness)
    val desc = deviceSettings.harnessDescription(backend, harness)
    val unavailable = choices.isUnknown
    ModelDropdownPreference(
        title = Strings.settingsDefaultsModel(),
        choices = choices,
        harness = harness,
        desc = desc,
        value = defaults?.model?.takeIf { it != Conversation.DEFAULT_MODEL },
        followLabel = defaultModelFollowLabel(choices, harness),
        summary =
            if (unavailable) pendingSummary ?: modelListPending(deviceSettings, backend) else null,
        enabled = !unavailable,
    ) { value ->
        if (deviceSettings.modelChoiceSelectable(backend, value, harness)) {
            write(HubDefaultsChange.Model(value))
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
            write(HubDefaultsChange.Effort(null, picked))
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
        value = deviceSettings.harnessDefaults(backend, harness)?.speed ?: speeds.first().first,
        unknown = { it.replaceFirstChar(Char::uppercase) },
        followLabel = null,
    ) { value ->
        value?.let { write(HubDefaultsChange.Speed(it)) }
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
    val defaults = deviceSettings.harnessDefaults(backend, harness)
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
            write(HubDefaultsChange.AutoCompactLimit(value?.toInt()))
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
    val defaults = deviceSettings.harnessDefaults(backend, harness)
    val choices =
        deviceSettings.harnessDescription(backend, harness).autoCompactLimitScopes.map {
            it.value to it.label
        }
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
        write(HubDefaultsChange.AutoCompactScope(value.orEmpty()))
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
    val defaults = deviceSettings.harnessDefaults(backend, harness)
    val canPick = enabled && defaults != null
    TokenChoicePreference(
        title = Strings.settingsDefaultsContextWindow(),
        presets =
            deviceSettings.harnessLocal(backend).effectiveCompactWindows().filter {
                it >= (defaults?.compactWindowMin ?: 0L)
            },
        current = defaults?.compactWindow,
        followLabel = if (defaults != null) Strings.settingsDefaultsContextWindowModel() else null,
        summary = if (canPick) null else pendingSummary,
        enabled = canPick,
    ) { tokens ->
        if (tokens == null || tokens >= (defaults?.compactWindowMin ?: 0L))
            write(HubDefaultsChange.CompactWindow(tokens))
    }
}

@Composable
internal fun DefaultPermissionModePreference(
    backend: String,
    harness: String = Harnesses.DEFAULT,
) {
    val deviceSettings = LocalDeviceSettings.current
    val write = rememberDefaultsWriter(backend, harness)
    val desc = deviceSettings.harnessDescription(backend, harness)
    FollowDropdownPreference(
        title =
            if (desc.caps.allowAll) Strings.settingsDefaultsAgyMode()
            else Strings.settingsDefaultsMode(),
        choices = permissionModesOf(desc),
        value = deviceSettings.defaultPermissionMode(backend, harness),
        unknown = { desc.permissionModeOption(it)?.label ?: permissionModeLabel(it, harness) },
        followLabel = null,
    ) { value ->
        value?.let { mode -> write(HubDefaultsChange.PermissionMode(mode)) }
    }
}

@Composable
internal fun PermissionFieldPreference(backend: String, harness: String, field: HarnessField) {
    val deviceSettings = LocalDeviceSettings.current
    val write = rememberDefaultsWriter(backend, harness)
    FollowDropdownPreference(
        title = field.label,
        choices = field.options.map { it.value to it.label },
        value = deviceSettings.harnessDefaults(backend, harness)?.permissionFields?.get(field.key),
        unknown = field::unlistedLabel,
        followLabel = null,
    ) { value ->
        value?.let { write(HubDefaultsChange.PermissionField(field.key, it)) }
    }
}

internal fun effectiveToolPermission(
    stored: String?,
    choices: List<Pair<String, String>>,
): String? = stored?.takeIf { it.isNotEmpty() } ?: choices.firstOrNull()?.first

@Composable
internal fun DefaultToolPermissionPreference(
    backend: String,
    harness: String,
) {
    val deviceSettings = LocalDeviceSettings.current
    val write = rememberDefaultsWriter(backend, harness)
    val defaults = deviceSettings.harnessDefaults(backend, harness)
    val choices = toolPermissionsOf(deviceSettings.harnessDescription(backend, harness))
    FollowDropdownPreference(
        title = Strings.settingsDefaultsAgyToolPerm(),
        choices = choices,
        value = effectiveToolPermission(defaults?.toolPermission, choices),
        followLabel = null,
    ) { value ->
        value?.let { write(HubDefaultsChange.ToolPermission(it)) }
    }
}

internal fun hostDefaultsSummary(
    defaults: HarnessDefaults,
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
    problem: String? = null,
) {
    val deviceSettings = LocalDeviceSettings.current
    val shown = problem ?: hostProblem(deviceSettings, backend)
    val error = deviceSettings.harnessDefaultsError(backend, harness)
    when {
        shown != null -> EmptyRow(notReadFor(harness), shown)
        error != null ->
            ErrorRow(
                title = notReadFor(harness),
                summary = error,
                onRetry = { deviceSettings.refreshHarnessDefaults(backend, harness) },
            )
        else -> LoadingRow(Strings.settingsDefaultsReading(Harnesses.title(harness)))
    }
}

internal fun modelListPending(
    deviceSettings: DeviceSettingsStore,
    backend: String,
): String = hostProblem(deviceSettings, backend) ?: Strings.settingsModelListReading()
