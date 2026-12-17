package com.dzshzx.zeta.ui.settings

import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.produceState
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalContext
import androidx.lifecycle.compose.LifecycleResumeEffect
import com.dzshzx.zeta.assistant.AssistantOwner
import com.dzshzx.zeta.assistant.AssistantRole
import com.dzshzx.zeta.assistant.PowerKeyLog
import com.dzshzx.zeta.assistant.PowerKeyStatus
import com.dzshzx.zeta.core.AppVariant
import com.dzshzx.zeta.core.Conversation
import com.dzshzx.zeta.core.DeviceSettingsStore
import com.dzshzx.zeta.core.EffortLevels
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.claude.ClaudeDefaults
import com.dzshzx.zeta.core.hub.HubEffortConfig
import com.dzshzx.zeta.core.hub.HubModelChoice
import com.dzshzx.zeta.core.showToast
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.LocalDeviceSettings
import com.dzshzx.zeta.ui.components.LocalSettings
import com.dzshzx.zeta.ui.components.StatusTone
import com.dzshzx.zeta.ui.components.miuix.DropdownPreference
import com.dzshzx.zeta.ui.components.miuix.MiuixPage
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.PreferenceGroup
import com.dzshzx.zeta.ui.components.miuix.PreferenceValue
import com.dzshzx.zeta.ui.components.miuix.SettingsIcon
import com.dzshzx.zeta.ui.components.miuix.ValueRow
import com.dzshzx.zeta.ui.components.statusTextColor
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import top.yukonga.miuix.kmp.preference.ArrowPreference

@Composable
private fun rememberAssistantOwner(
    load: (android.content.Context) -> AssistantOwner,
): AssistantOwner? {
    val context = LocalContext.current
    var resumes by remember { mutableIntStateOf(0) }
    LifecycleResumeEffect(Unit) {
        resumes++
        onPauseOrDispose {}
    }
    return produceState<AssistantOwner?>(null, resumes) {
            value = withContext(Dispatchers.IO) { load(context) }
        }
        .value
}

@Composable
internal fun AssistantEntry(onOpen: () -> Unit) {
    val current = rememberAssistantOwner(AssistantRole::owner)
    ArrowPreference(
        title = Strings.settingsAssistantTitle(),
        startAction = { SettingsIcon(MiuixSymbolIcons.Mic) },
        endActions = {
            PreferenceValue(current?.summary ?: Strings.commonReading())
        },
        onClick = onOpen,
    )
}

@Composable
internal fun AssistantSettingsScreen(
    onBack: () -> Unit,
) {
    val settings = LocalSettings.current
    val deviceSettings = LocalDeviceSettings.current
    val current = rememberAssistantOwner(AssistantRole::owner)
    var backend by remember { mutableStateOf(settings.assistantBackend) }
    val validBackend = backend?.takeIf { deviceSettings.remoteHost(it) != null }
    var harness by remember { mutableStateOf(settings.assistantHarness) }
    val effectiveHarness =
        harness ?: validBackend?.let(deviceSettings::defaultHarness) ?: Harnesses.DEFAULT
    MiuixPage(title = Strings.settingsAssistantTitle(), onBack = onBack) {
        // HyperOS 的长按电源键默认直接拉起小爱，要靠 Zeta 自带的 LSPosed 模块交给
        // Zeta；模块装没装上、最近的记录在诊断页（AssistantDiagnosticsGroup）
        item(key = "owner") {
            PreferenceGroup(
                footer = Strings.settingsAssistantFooter(Harnesses.shortTitle(effectiveHarness)),
            ) {
                item { DefaultAssistantPreference(current) }
            }
        }
        item(key = "conversation") {
            AssistantConversationGroup(
                backend = validBackend,
                onBackendChange = { next ->
                    backend = next
                    settings.assistantBackend = next
                },
                harness = harness,
                effectiveHarness = effectiveHarness,
                onHarnessChange = { harness = it },
            )
        }
    }
}

@Composable
private fun AssistantConversationGroup(
    backend: String?,
    onBackendChange: (String?) -> Unit,
    harness: String?,
    effectiveHarness: String,
    onHarnessChange: (String?) -> Unit,
) {
    val settings = LocalSettings.current
    val deviceSettings = LocalDeviceSettings.current
    var model by remember { mutableStateOf(settings.assistantModel) }
    var effort by remember { mutableStateOf(settings.assistantEffort) }
    LaunchedEffect(backend, effectiveHarness) {
        if (backend != null) deviceSettings.ensureClaudeDefaults(backend, effectiveHarness)
    }
    val caps = Harnesses.desc(effectiveHarness).caps
    val defaults = backend?.let { deviceSettings.claudeDefaults(it, effectiveHarness) }
    val choices = backend?.let { deviceSettings.modelChoices(it, effectiveHarness) }
    val activeModel = model ?: defaults?.model?.takeUnless { it == Conversation.DEFAULT_MODEL }
    val projectedEffort by
        produceState<HubEffortConfig?>(
            initialValue = null,
            backend,
            effectiveHarness,
            activeModel,
            choices,
            caps.effortPerModel,
        ) {
            value =
                if (backend != null && caps.effortPerModel) {
                    withContext(Dispatchers.IO) {
                        deviceSettings.fetchEffortConfigOrNull(
                            backend,
                            effectiveHarness,
                            ClaudeDefaults(
                                model = activeModel,
                                permissionMode = null,
                                efforts = emptyMap(),
                                effort = null,
                            ),
                        )
                    }
                } else {
                    null
                }
        }
    val allowedEfforts =
        if (backend != null) {
            assistantAllowedEfforts(
                deviceSettings,
                backend,
                effectiveHarness,
                model,
                projectedEffort,
            )
        } else {
            null
        }
    val hosts = deviceSettings.remoteHosts
    PreferenceGroup(
        title = Strings.settingsAssistantConversations(),
        footer =
            Strings.settingsAssistantConversationsFooter(
                harnessFollowLabel(effectiveHarness),
                Harnesses.title(effectiveHarness),
            ),
    ) {
        item {
            if (hosts.isEmpty()) {
                ValueRow(
                    title = Strings.settingsHostDevice(),
                    value = Strings.commonNone(),
                )
            } else {
                val options = listOf(Strings.commonNone()) + hosts.map { it.name }
                val selectedIndex =
                    backend?.let { id ->
                        hosts.indexOfFirst { it.id == id }.takeIf { it >= 0 }?.plus(1)
                    } ?: 0
                DropdownPreference(
                    title = Strings.settingsHostDevice(),
                    items = options,
                    selectedIndex = selectedIndex,
                    onSelectedIndexChange = { idx ->
                        val next = if (idx <= 0) null else hosts.getOrNull(idx - 1)?.id
                        if (next != backend) {
                            onBackendChange(next)
                            model = null
                            settings.assistantModel = null
                            effort = null
                            settings.assistantEffort = null
                        }
                    },
                )
            }
        }
        item {
            HarnessPreference(harness, Strings.commonFollowDeviceDefault()) { value ->
                if (value != harness) {
                    onHarnessChange(value)
                    settings.assistantHarness = value
                    model = null
                    settings.assistantModel = null
                    effort = null
                    settings.assistantEffort = null
                }
            }
        }
        if (backend != null) {
            item {
                ModelPreference(backend, model, effectiveHarness) { value ->
                    model = value
                    settings.assistantModel = value
                    val nextAllowed =
                        assistantAllowedEfforts(deviceSettings, backend, effectiveHarness, value)
                    if (nextAllowed != null && effort != null && effort !in nextAllowed) {
                        effort = null
                        settings.assistantEffort = null
                    }
                }
            }
            if (allowedEfforts == null || allowedEfforts.isNotEmpty()) {
                item {
                    EffortPreference(effort, effectiveHarness, allowedEfforts) { value ->
                        effort = value
                        settings.assistantEffort = value
                    }
                }
            }
        }
    }
}

internal fun assistantAllowedEfforts(
    deviceSettings: DeviceSettingsStore,
    backend: String,
    effectiveHarness: String,
    model: String?,
    projected: HubEffortConfig? = null,
): List<String>? {
    val caps = Harnesses.desc(effectiveHarness).caps
    if (!caps.effortPerModel) return null
    if (projected != null && projected.mode == "per_model") {
        return projected.inlineLevels
    }
    val active =
        model
            ?: deviceSettings.claudeDefaults(backend, effectiveHarness)?.model?.takeUnless {
                it == Conversation.DEFAULT_MODEL
            }
    val choices = deviceSettings.modelChoices(backend, effectiveHarness)
    val choice = active?.let { matchAssistantModelChoice(choices.models, it) }
    if (!caps.effortStandalone) {
        if (!choices.isHarness || choice == null || choice.orchestrator) return emptyList()
        return choice.effortLevels.orEmpty()
    }
    if (choice?.orchestrator == true) return emptyList()
    return choice?.effortLevels
}

private fun matchAssistantModelChoice(
    models: List<HubModelChoice>,
    target: String,
): HubModelChoice? {
    models
        .firstOrNull { it.value == target || (it.id.isNotEmpty() && it.id == target) }
        ?.let {
            return it
        }
    val base =
        EffortLevels.firstNotNullOfOrNull { (lv, _) ->
            val suffix = "-$lv"
            if (target.endsWith(suffix) && target.length > suffix.length) {
                target.removeSuffix(suffix)
            } else {
                null
            }
        } ?: return null
    return models.firstOrNull { it.value == base || (it.id.isNotEmpty() && it.id == base) }
}

@Composable
private fun DefaultAssistantPreference(current: AssistantOwner?) {
    val context = LocalContext.current
    ArrowPreference(
        title = Strings.settingsAssistantDefault(),
        summary = Strings.settingsAssistantDefaultSummary(),
        endActions = {
            PreferenceValue(
                text = current?.summary ?: Strings.commonReading(),
            )
        },
        onClick = {
            if (!AssistantRole.openSettings(context)) {
                context.showToast(Strings.settingsAssistantCantOpenSettings(), long = true)
            }
        },
    )
}

@Composable
internal fun AssistantDiagnosticsGroup(
    reloads: Int,
) {
    val current = rememberAssistantOwner(AssistantRole::owner)
    var reading by remember { mutableStateOf(true) }
    val log =
        produceState<PowerKeyStatus?>(null, reloads) {
                reading = true
                value = withContext(Dispatchers.IO) { PowerKeyLog.read() }
                reading = false
            }
            .value
    val recent = log?.recent.orEmpty()
    // HyperOS 长按电源键默认直接拉起小爱，要交给本包得在 LSPosed 里启用本包的模块（作用域「系统框架」）并重启；
    // 正式版、测试版的模块各管各的。记录取自 LSPosed 的模块日志和 logcat，标签 AppVariant.powerKeyTag
    PreferenceGroup(
        title = Strings.settingsAssistantTitle(),
        footer = assistantFootnote(reading, log, recent),
    ) {
        item {
            ValueRow(
                title = Strings.settingsAssistantDefault(),
                value = current?.summary ?: Strings.commonReading(),
            )
        }
        item { RecognizerPreference(current) }
        item { PowerKeyPreference(log, reading) }
    }
}

private fun assistantFootnote(
    reading: Boolean,
    log: PowerKeyStatus?,
    recent: List<String>,
): String? =
    when {
        reading && log == null -> null
        log == null -> Strings.settingsAssistantNoLog()
        recent.isEmpty() -> Strings.settingsAssistantEnableModule(AppVariant.current.packageName)
        else -> Strings.settingsAssistantRecentLog(recent.takeLast(8).joinToString("\n"))
    }

/**
 * 系统语音识别：默认助理是 Zeta 时，系统默认语音识别也要是本包自己的识别服务（测试版就要是测试版的），开机时系统才不会把默认助理换掉
 * （docs/assistant.md「开机保持默认助理」）。别家的识别服务显示的是包名，太长，出问题时右边只写「不是 Zeta」（短状态词，用出错色），
 * 这一行可点：去系统的默认助理设置重新选一次 Zeta，Zeta 的助理服务连上时会把识别服务换回本包。
 */
@Composable
private fun RecognizerPreference(current: AssistantOwner?) {
    val row = recognizerRow(current)
    ValueRow(
        title = Strings.settingsAssistantRecognizer(),
        value = row.value,
        summary = row.warning,
        color = if (row.warning != null) statusTextColor(StatusTone.Error) else Color.Unspecified,
    )
}

internal data class RecognizerRow(val value: String, val warning: String?)

internal fun recognizerRow(current: AssistantOwner?): RecognizerRow {
    val broken = current?.keepsOnBoot == false
    return RecognizerRow(
        if (broken) Strings.settingsAssistantNotZeta()
        else current?.recognizerSummary ?: Strings.commonReading(),
        Strings.settingsAssistantRecognizerBroken().takeIf { broken },
    )
}

@Composable
private fun PowerKeyPreference(log: PowerKeyStatus?, reading: Boolean) {
    ValueRow(
        title = Strings.settingsAssistantPowerKey(),
        value = powerKeyValue(log, reading),
        summary = log?.installNote?.takeIf { log.installed == false },
        color =
            if (log?.installed == false) statusTextColor(StatusTone.Error) else Color.Unspecified,
    )
}

private fun powerKeyValue(log: PowerKeyStatus?, reading: Boolean): String =
    when {
        log != null -> log.summary
        reading -> Strings.commonReading()
        else -> Strings.commonUnknown()
    }
