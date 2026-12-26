package com.dzshzx.zeta.ui.settings

import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.text.input.KeyboardType
import com.dzshzx.zeta.core.FastGuiEffortLevels
import com.dzshzx.zeta.core.ServeError
import com.dzshzx.zeta.core.ThinkingTranslateDraft
import com.dzshzx.zeta.core.coreSettings
import com.dzshzx.zeta.core.effortLabel
import com.dzshzx.zeta.core.hub.HubDeviceCoreSettings
import com.dzshzx.zeta.core.testThinkingTranslate
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.i18n.UiLanguage
import com.dzshzx.zeta.ui.components.ListNotice
import com.dzshzx.zeta.ui.components.LocalDeviceSettings
import com.dzshzx.zeta.ui.components.LocalHubBridge
import com.dzshzx.zeta.ui.components.StatusTone
import com.dzshzx.zeta.ui.components.miuix.ActionRow
import com.dzshzx.zeta.ui.components.miuix.DangerRow
import com.dzshzx.zeta.ui.components.miuix.EditorPage
import com.dzshzx.zeta.ui.components.miuix.ErrorRow
import com.dzshzx.zeta.ui.components.miuix.FieldGroup
import com.dzshzx.zeta.ui.components.miuix.PreferenceGroup
import com.dzshzx.zeta.ui.components.miuix.SwitchPreference
import com.dzshzx.zeta.ui.components.miuix.TextField
import com.dzshzx.zeta.ui.components.miuix.TrimInputTransformation
import com.dzshzx.zeta.ui.setup.problem
import com.dzshzx.zeta.ui.setup.runConfig
import java.util.concurrent.atomic.AtomicBoolean
import top.yukonga.miuix.kmp.preference.ArrowPreference

/** 设备页「这台设备」分组的「思维链翻译」入口行：仅展示当前状态摘要，点进 [ThinkingTranslateScreen] 配置。 */
@Composable
internal fun ThinkingTranslateEntry(
    backend: String,
    ready: Boolean,
    problem: String? = null,
    onOpen: () -> Unit,
) {
    val deviceSettings = LocalDeviceSettings.current
    val bridge = LocalHubBridge.current
    val current = deviceSettings.coreSettings(backend)
    var loadError by remember(backend) { mutableStateOf<String?>(null) }

    DisposableEffect(backend, ready, bridge) {
        if (!ready) {
            loadError = null
            return@DisposableEffect onDispose {}
        }
        if (deviceSettings.coreSettings(backend) != null) {
            return@DisposableEffect onDispose {}
        }
        var active = true
        deviceSettings.requestCoreSettings(backend, bridge, onlyIfMissing = true) { result ->
            if (!active) return@requestCoreSettings
            result.onSuccess { loadError = null }.onFailure { err -> loadError = err.problem() }
        }
        onDispose { active = false }
    }

    val hostError = problem ?: hostProblem(deviceSettings, backend)
    val summary =
        when {
            hostError != null -> hostError
            current != null -> thinkingTranslateStatusSummary(current)
            loadError != null -> Strings.settingsThinkingTranslateLoadFailed()
            else -> Strings.commonReading()
        }

    ArrowPreference(
        title = Strings.settingsThinkingTranslateTitle(),
        summary = summary,
        enabled = ready,
        onClick = onOpen,
    )
}

internal fun thinkingTranslateStatusSummary(settings: HubDeviceCoreSettings): String =
    when {
        settings.thinkingTranslateReady ->
            Strings.settingsThinkingTranslateOnSummary(settings.thinkingTranslateModel)
        settings.thinkingTranslateEnabled -> Strings.settingsThinkingTranslateIncomplete()
        else -> Strings.settingsThinkingTranslateOff()
    }

private data class DraftValidation(
    val originChanged: Boolean,
    val needsOriginKeyAction: Boolean,
    val problem: String?,
    val canTest: Boolean,
)

private sealed interface TestOutcome {
    data object Ok : TestOutcome

    data class Failed(val reason: String) : TestOutcome
}

/**
 * 单主机思维链翻译配置子页：配置 5 项（开关、Base URL、API Key、Model、思考强度）+ 测试连接按钮 + 轻量非推理模型建议提示。 API Key
 * 为密码输入且绝不回显已存值，支持清除与更改 Base URL 源站防泄密校验，经 `system.set_settings` 直写远端主机、绝不进 `SettingsBackupCore`。
 */
@Composable
internal fun ThinkingTranslateScreen(
    backend: String,
    onBack: () -> Unit,
) {
    val deviceSettings = LocalDeviceSettings.current
    val bridge = LocalHubBridge.current
    val scope = rememberCoroutineScope()
    val ready = deviceSettings.usable(backend)
    val saved = deviceSettings.coreSettings(backend)

    var loadError by remember(backend) { mutableStateOf<String?>(null) }
    var reloads by remember(backend) { mutableIntStateOf(0) }
    var initial by remember(backend) { mutableStateOf(ThinkingTranslateDraft.of(saved)) }
    var draft by remember(backend) { mutableStateOf(ThinkingTranslateDraft.of(saved)) }
    var initialized by remember(backend) { mutableStateOf(saved != null) }

    var saving by remember(backend) { mutableStateOf(false) }
    var saveError by remember(backend) { mutableStateOf<String?>(null) }
    var testing by remember(backend) { mutableStateOf(false) }
    var testOutcome by remember(backend) { mutableStateOf<TestOutcome?>(null) }
    var testToken by remember(backend) { mutableIntStateOf(0) }
    val alive = remember { AtomicBoolean(true) }
    DisposableEffect(Unit) { onDispose { alive.set(false) } }

    LaunchedEffect(backend, ready, reloads, bridge) {
        if (!ready) {
            loadError = null
            return@LaunchedEffect
        }
        val apply = deviceSettings.beginCoreSettingsRequest(backend)
        runConfig(
            { (bridge ?: throw ServeError(Strings.coreNotConnected())).coreSettings(backend) },
        ) { result ->
            result
                .onSuccess { fetched ->
                    loadError = null
                    apply(fetched)
                }
                .onFailure { err ->
                    if (deviceSettings.coreSettings(backend) == null) {
                        loadError = err.problem()
                    }
                }
        }
    }

    LaunchedEffect(saved) {
        if (saved == null) return@LaunchedEffect
        val latest = ThinkingTranslateDraft.of(saved)
        if (!initialized) {
            initial = latest
            draft = latest
            initialized = true
        } else if (draft == initial && !saving) {
            initial = latest
            draft = latest
        }
    }

    val savedBaseUrl = saved?.thinkingTranslateBaseUrl.orEmpty()
    val savedHasKey = saved?.thinkingTranslateHasKey == true
    val lang = UiLanguage.current
    val validation =
        remember(initialized, draft, savedBaseUrl, savedHasKey, lang) {
            if (!initialized) {
                DraftValidation(
                    originChanged = false,
                    needsOriginKeyAction = false,
                    problem = null,
                    canTest = false,
                )
            } else {
                DraftValidation(
                    originChanged = draft.originChanged(savedBaseUrl, savedHasKey),
                    needsOriginKeyAction = draft.needsOriginKeyAction(savedBaseUrl, savedHasKey),
                    problem = draft.problem(savedBaseUrl, savedHasKey),
                    canTest = draft.canTest(savedBaseUrl, savedHasKey),
                )
            }
        }
    val dirty = initialized && draft != initial
    val validationProblem = validation.problem
    val canSave = initialized && ready && dirty && validationProblem == null && !saving
    val canTest = initialized && ready && !saving && !testing && validation.canTest
    val originChanged = validation.originChanged
    val needsOriginKeyAction = validation.needsOriginKeyAction

    fun updateDraft(next: ThinkingTranslateDraft) {
        draft = next
        saveError = null
        testOutcome = null
        testToken++
        testing = false
    }

    fun save() {
        if (!canSave) return
        saving = true
        saveError = null
        val patch = draft.toSetPatch()
        deviceSettings.saveThinkingTranslateSettings(backend, patch, bridge) { result ->
            if (!alive.get()) return@saveThinkingTranslateSettings
            saving = false
            result
                .onSuccess { updated ->
                    val synced = ThinkingTranslateDraft.of(updated)
                    initial = synced
                    draft = synced
                    onBack()
                }
                .onFailure { err ->
                    saveError = Strings.settingsThinkingTranslateSaveFailed(err.problem())
                }
        }
    }

    fun runTest() {
        if (!canTest) return
        val token = ++testToken
        testing = true
        testOutcome = null
        val url = draft.normalizedBaseUrl()
        val model = draft.normalizedModel()
        val effort = draft.normalizedReasoningEffort()
        val apiKey = draft.toTestApiKey()
        scope.runConfig(
            {
                (bridge ?: throw ServeError(Strings.coreNotConnected())).testThinkingTranslate(
                    backend = backend,
                    baseUrl = url,
                    apiKey = apiKey,
                    model = model,
                    reasoningEffort = effort,
                )
            },
        ) { result ->
            if (token != testToken) return@runConfig
            testing = false
            result
                .onSuccess { reply ->
                    testOutcome =
                        if (reply.ok) {
                            TestOutcome.Ok
                        } else {
                            TestOutcome.Failed(
                                reply.error.ifBlank { Strings.coreNotConnected() },
                            )
                        }
                }
                .onFailure { err ->
                    testOutcome = TestOutcome.Failed(err.problem())
                }
        }
    }

    EditorPage(
        title = Strings.settingsThinkingTranslateTitle(),
        dirty = dirty,
        canSave = canSave,
        saving = saving,
        onSave = ::save,
        onBack = onBack,
    ) {
        if (!initialized && loadError != null) {
            item(key = "load-error") {
                PreferenceGroup {
                    item {
                        ErrorRow(
                            title = Strings.settingsThinkingTranslateLoadFailed(),
                            summary = loadError,
                            onRetry = {
                                loadError = null
                                reloads++
                            },
                        )
                    }
                }
            }
            return@EditorPage
        }

        item(key = "enable") {
            PreferenceGroup(footer = Strings.settingsThinkingTranslateEnableFooter()) {
                item {
                    SwitchPreference(
                        title = Strings.settingsThinkingTranslateEnable(),
                        checked = draft.enabled,
                        enabled = initialized && ready && !saving,
                        onCheckedChange = { on -> updateDraft(draft.copy(enabled = on)) },
                    )
                }
            }
        }

        item(key = "base-url") {
            FieldGroup(
                title = Strings.settingsThinkingTranslateBaseUrl(),
                footer = Strings.settingsThinkingTranslateBaseUrlFooter(),
            ) {
                TextField(
                    value = draft.baseUrl,
                    onValueChange = { updateDraft(draft.copy(baseUrl = it.trim())) },
                    label = Strings.settingsThinkingTranslateBaseUrlHint(),
                    enabled = initialized && ready && !saving,
                    showClearButton = true,
                    inputTransformation = TrimInputTransformation,
                    singleLine = true,
                    keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Uri),
                )
            }
        }

        item(key = "api-key") {
            val keyPlaceholder =
                when {
                    draft.clearApiKey -> Strings.settingsThinkingTranslateKeyWillClear()
                    savedHasKey -> Strings.settingsThinkingTranslateKeySavedKeep()
                    else -> Strings.settingsThinkingTranslateKeyOptionalHint()
                }
            FieldGroup(title = Strings.settingsThinkingTranslateApiKey()) {
                TextField(
                    value = draft.apiKey,
                    onValueChange = { next ->
                        val cleaned = next.trim()
                        updateDraft(
                            draft.copy(
                                apiKey = cleaned,
                                clearApiKey =
                                    if (cleaned.isNotEmpty()) false else draft.clearApiKey,
                            ),
                        )
                    },
                    label = keyPlaceholder,
                    enabled = initialized && ready && !saving,
                    inputTransformation = TrimInputTransformation,
                    singleLine = true,
                    password = true,
                )
            }
        }

        if (savedHasKey && draft.apiKey.isEmpty()) {
            item(key = "api-key-action") {
                PreferenceGroup {
                    item {
                        if (!draft.clearApiKey) {
                            DangerRow(
                                title = Strings.settingsThinkingTranslateKeyClear(),
                                enabled = initialized && ready && !saving,
                                onClick = {
                                    updateDraft(draft.copy(apiKey = "", clearApiKey = true))
                                },
                            )
                        } else if (!originChanged) {
                            ActionRow(
                                title = Strings.settingsThinkingTranslateKeyKeepAction(),
                                enabled = initialized && ready && !saving,
                                onClick = {
                                    updateDraft(draft.copy(clearApiKey = false))
                                },
                            )
                        }
                    }
                }
            }
        }

        if (needsOriginKeyAction) {
            item(key = "origin-warning") {
                ListNotice(
                    Strings.settingsThinkingTranslateOriginChangedWarning(),
                    StatusTone.Warning,
                )
            }
        }

        item(key = "model") {
            FieldGroup(
                title = Strings.settingsThinkingTranslateModel(),
                footer = Strings.settingsThinkingTranslateModelFooter(),
            ) {
                TextField(
                    value = draft.model,
                    onValueChange = { updateDraft(draft.copy(model = it.trim())) },
                    label = Strings.settingsThinkingTranslateModelHint(),
                    enabled = initialized && ready && !saving,
                    showClearButton = true,
                    inputTransformation = TrimInputTransformation,
                    singleLine = true,
                    keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Ascii),
                )
            }
        }

        item(key = "reasoning-effort") {
            PreferenceGroup(footer = Strings.settingsThinkingTranslateReasoningEffortFooter()) {
                item {
                    FollowDropdownPreference(
                        title = Strings.settingsThinkingTranslateReasoningEffort(),
                        choices = FastGuiEffortLevels,
                        value = draft.reasoningEffort.ifEmpty { null },
                        unknown = { effortLabel(it) ?: it },
                        followLabel = Strings.settingsThinkingTranslateEffortDefault(),
                        enabled = initialized && ready && !saving,
                        onChange = { picked ->
                            updateDraft(draft.copy(reasoningEffort = picked.orEmpty()))
                        },
                    )
                }
            }
        }

        item(key = "test") {
            PreferenceGroup {
                item {
                    ActionRow(
                        title =
                            if (testing) Strings.settingsThinkingTranslateTesting()
                            else Strings.settingsThinkingTranslateTest(),
                        busy = testing,
                        enabled = canTest,
                        onClick = ::runTest,
                    )
                }
            }
        }

        testOutcome?.let { outcome ->
            item(key = "test-outcome") {
                when (outcome) {
                    TestOutcome.Ok ->
                        ListNotice(
                            Strings.settingsThinkingTranslateTestSuccess(),
                            StatusTone.Success,
                        )
                    is TestOutcome.Failed ->
                        ListNotice(
                            Strings.settingsThinkingTranslateTestFailed(outcome.reason),
                            StatusTone.Error,
                        )
                }
            }
        }

        val noticeError = saveError ?: validationProblem?.takeIf { dirty && !needsOriginKeyAction }
        noticeError?.let { text ->
            item(key = "error") { ListNotice(text, StatusTone.Error) }
        }
    }
}
