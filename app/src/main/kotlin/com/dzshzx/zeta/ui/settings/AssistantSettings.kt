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
import com.dzshzx.zeta.core.Backends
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

/** 默认数字助理现在是谁；每次回到页面（从系统设置回来）重新查。 */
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

/**
 * 设置首页的「数字助理」：默认数字助理是谁（[AssistantOwner.summary]），点开是 [AssistantSettingsScreen]（默认助理、模型、思考强度）。
 * [owner] 给了就不查（截图测试用）。
 */
@Composable
internal fun AssistantEntry(owner: AssistantOwner? = null, onOpen: () -> Unit) {
    val current = owner ?: rememberAssistantOwner(AssistantRole::owner)
    ArrowPreference(
        title = Strings.settingsAssistantTitle(),
        startAction = { SettingsIcon(MiuixSymbolIcons.Mic) },
        endActions = {
            // 和助理页、诊断页「默认数字助理」那一行同一种说法：是谁，或者未设置（默认是别的应用时不说「未设置」）
            PreferenceValue(current?.summary ?: Strings.commonReading())
        },
        onClick = onOpen,
    )
}

/**
 * 数字助理页：默认数字助理是谁，以及数字助理新开的对话用的模型和思考强度（跟随 Claude Code 的默认，或单独定一个； 只影响数字助理开的对话）。[owner] 给了就不查（截图测试用）。
 */
@Composable
internal fun AssistantSettingsScreen(
    onBack: () -> Unit,
    owner: AssistantOwner? = null,
) {
    val settings = LocalSettings.current
    val deviceSettings = LocalDeviceSettings.current
    val current = owner ?: rememberAssistantOwner(AssistantRole::owner)
    var harness by remember { mutableStateOf(settings.assistantHarness) }
    val effectiveHarness = harness ?: deviceSettings.defaultHarness(Backends.LOCAL)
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
                harness = harness,
                effectiveHarness = effectiveHarness,
                onHarnessChange = { harness = it },
            )
        }
    }
}

@Composable
private fun AssistantConversationGroup(
    harness: String?,
    effectiveHarness: String,
    onHarnessChange: (String?) -> Unit,
) {
    val settings = LocalSettings.current
    val deviceSettings = LocalDeviceSettings.current
    var model by remember { mutableStateOf(settings.assistantModel) }
    var effort by remember { mutableStateOf(settings.assistantEffort) }
    LaunchedEffect(effectiveHarness) {
        deviceSettings.ensureClaudeDefaults(Backends.LOCAL, effectiveHarness)
    }
    val caps = Harnesses.desc(effectiveHarness).caps
    val defaults = deviceSettings.claudeDefaults(Backends.LOCAL, effectiveHarness)
    val choices = deviceSettings.modelChoices(Backends.LOCAL, effectiveHarness)
    val activeModel = model ?: defaults?.model?.takeUnless { it == Conversation.DEFAULT_MODEL }
    val projectedEffort by
        produceState<HubEffortConfig?>(
            initialValue = null,
            effectiveHarness,
            activeModel,
            choices,
            caps.effortPerModel,
        ) {
            value =
                if (caps.effortPerModel) {
                    withContext(Dispatchers.IO) {
                        deviceSettings.fetchEffortConfigOrNull(
                            Backends.LOCAL,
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
        assistantAllowedEfforts(deviceSettings, effectiveHarness, model, projectedEffort)
    PreferenceGroup(
        title = Strings.settingsAssistantConversations(),
        footer =
            Strings.settingsAssistantConversationsFooter(
                harnessFollowLabel(effectiveHarness),
                Harnesses.title(effectiveHarness),
            ),
    ) {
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
        item {
            ModelPreference(Backends.LOCAL, model, effectiveHarness) { value ->
                model = value
                settings.assistantModel = value
                val nextAllowed = assistantAllowedEfforts(deviceSettings, effectiveHarness, value)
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

internal fun assistantAllowedEfforts(
    deviceSettings: DeviceSettingsStore,
    effectiveHarness: String,
    model: String?,
    projected: HubEffortConfig? = null,
): List<String>? {
    // 思考强度固定几档的工具不限；按模型分档的优先采用中枢 BuildEffortConfig 投影，
    // 投影尚未到达或离线测试时按与中枢相同的规则回退（不把未命中的非独立工具放回 6 档全集）。
    val caps = Harnesses.desc(effectiveHarness).caps
    if (!caps.effortPerModel) return null
    if (projected != null && projected.mode == "per_model") {
        return projected.inlineLevels
    }
    val active =
        model
            ?: deviceSettings.claudeDefaults(Backends.LOCAL, effectiveHarness)?.model?.takeUnless {
                it == Conversation.DEFAULT_MODEL
            }
    val choices = deviceSettings.modelChoices(Backends.LOCAL, effectiveHarness)
    val choice = active?.let { matchAssistantModelChoice(choices.models, it) }
    if (!caps.effortStandalone) {
        if (!choices.isHarness || choice == null || choice.orchestrator) return emptyList()
        return choice.effortLevels.orEmpty()
    }
    if (choice?.orchestrator == true) return emptyList()
    return choice?.effortLevels
}

/** 对齐 hub/chat.MatchModelTarget 的两轮匹配：先精确匹配 value/id，未命中时剥离思考强度变体后缀再查一次。 */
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

/** 「默认数字助理」：现在是谁，点了打开系统的默认助理设置让用户自己选（不替用户换）。设置页和诊断页共用。 */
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

/** 诊断页的「数字助理」：默认助理是谁、电源键接管模块装没装上，以及模块最近的记录（每次长按电源键走了哪条路）。 [status] 给了就不读日志（截图测试用）。 */
@Composable
internal fun AssistantDiagnosticsGroup(
    reloads: Int,
    owner: AssistantOwner? = null,
    status: PowerKeyStatus? = null,
    loaded: Boolean = status != null,
) {
    val current = owner ?: rememberAssistantOwner(AssistantRole::owner)
    var reading by remember { mutableStateOf(!loaded) }
    val log =
        status
            ?: produceState<PowerKeyStatus?>(null, reloads) {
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
        item { DefaultAssistantPreference(current) }
        item { RecognizerPreference(current) }
        item { PowerKeyPreference(log, reading) }
    }
}

/** 数字助理一组下面的说明：模块最近的记录，没有记录时说怎么启用；还在读时不写。 */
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
    if (row.warning == null) {
        ValueRow(title = Strings.settingsAssistantRecognizer(), value = row.value)
        return
    }
    val context = LocalContext.current
    ArrowPreference(
        title = Strings.settingsAssistantRecognizer(),
        summary = row.warning,
        endActions = {
            PreferenceValue(row.value, color = statusTextColor(StatusTone.Error))
        },
        onClick = {
            if (!AssistantRole.openSettings(context)) {
                context.showToast(Strings.settingsAssistantCantOpenSettings(), long = true)
            }
        },
    )
}

/** 「系统语音识别」那一行：右边的字 [value]；开机保不住默认助理时 [warning] 是标红那一行副标题上的提醒，保得住时为 null。 */
internal data class RecognizerRow(val value: String, val warning: String?)

internal fun recognizerRow(current: AssistantOwner?): RecognizerRow {
    val broken = current?.keepsOnBoot == false
    return RecognizerRow(
        if (broken) Strings.settingsAssistantNotZeta()
        else current?.recognizerSummary ?: Strings.commonReading(),
        Strings.settingsAssistantRecognizerBroken().takeIf { broken },
    )
}

/** 长按电源键接管：模块装没装上（没装上时说明怎么装）。 */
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
