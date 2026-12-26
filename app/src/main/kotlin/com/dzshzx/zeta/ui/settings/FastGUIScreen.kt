package com.dzshzx.zeta.ui.settings

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.text.input.KeyboardType
import com.dzshzx.zeta.core.FastGuiEffortIds
import com.dzshzx.zeta.core.FastGuiEffortLevels
import com.dzshzx.zeta.core.FastGuiEndpointSaveParams
import com.dzshzx.zeta.core.FastGuiSettingsPatch
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.OpenAiEndpointRules
import com.dzshzx.zeta.core.ServeError
import com.dzshzx.zeta.core.coreSettings
import com.dzshzx.zeta.core.effortLabel
import com.dzshzx.zeta.core.harness.PhoneMcpHarnessStatus
import com.dzshzx.zeta.core.harness.PhoneMcpStatus
import com.dzshzx.zeta.core.hub.HubDeviceCoreSettings
import com.dzshzx.zeta.core.hub.HubFastGuiEndpoint
import com.dzshzx.zeta.core.testFastGui
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.i18n.UiLanguage
import com.dzshzx.zeta.ui.components.ListNotice
import com.dzshzx.zeta.ui.components.LocalDeviceSettings
import com.dzshzx.zeta.ui.components.LocalHubBridge
import com.dzshzx.zeta.ui.components.SlideInPage
import com.dzshzx.zeta.ui.components.StatusTone
import com.dzshzx.zeta.ui.components.miuix.ActionRow
import com.dzshzx.zeta.ui.components.miuix.ConfirmDialog
import com.dzshzx.zeta.ui.components.miuix.DangerRow
import com.dzshzx.zeta.ui.components.miuix.EditorPage
import com.dzshzx.zeta.ui.components.miuix.EmptyRow
import com.dzshzx.zeta.ui.components.miuix.ErrorRow
import com.dzshzx.zeta.ui.components.miuix.FieldGroup
import com.dzshzx.zeta.ui.components.miuix.LoadingRow
import com.dzshzx.zeta.ui.components.miuix.LoadingSpinner
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.PreferenceGroup
import com.dzshzx.zeta.ui.components.miuix.PreferenceValue
import com.dzshzx.zeta.ui.components.miuix.RowEndIconButton
import com.dzshzx.zeta.ui.components.miuix.SwitchPreference
import com.dzshzx.zeta.ui.components.miuix.TextField
import com.dzshzx.zeta.ui.components.miuix.TrimInputTransformation
import com.dzshzx.zeta.ui.components.miuix.UnavailablePage
import com.dzshzx.zeta.ui.components.rememberJsonState
import com.dzshzx.zeta.ui.setup.problem
import com.dzshzx.zeta.ui.setup.rememberConfigClient
import com.dzshzx.zeta.ui.setup.runConfig
import java.util.concurrent.atomic.AtomicBoolean
import kotlinx.serialization.Serializable
import kotlinx.serialization.Transient
import top.yukonga.miuix.kmp.basic.BasicComponent
import top.yukonga.miuix.kmp.preference.ArrowPreference

/** 供单测与设备验收测试定位「手机快速操作（FastGUI）」入口与表单控件的稳定语义标记。 */
object FastGuiTestTags {
    const val ENTRY = "fastgui_entry"
    const val ENABLE_SWITCH = "fastgui_enable_switch"
    const val MAX_TURNS_FIELD = "fastgui_max_turns_field"
    const val ADD_ENDPOINT = "fastgui_add_endpoint"
    const val NAME_FIELD = "fastgui_endpoint_name"
    const val BASE_URL_FIELD = "fastgui_endpoint_base_url"
    const val API_KEY_FIELD = "fastgui_endpoint_api_key"
    const val MODEL_FIELD = "fastgui_endpoint_model"
    const val EFFORT_DROPDOWN = "fastgui_endpoint_effort"
    const val ALLOW_FAILOVER_SWITCH = "fastgui_endpoint_allow_failover"
    const val TEST_BUTTON = "fastgui_endpoint_test"
    const val TEST_OUTCOME = "fastgui_endpoint_test_outcome"
    const val DELETE_BUTTON = "fastgui_endpoint_delete"
    const val MCP_REPAIR_BUTTON = "fastgui_mcp_repair_button"

    fun endpointRow(id: String): String = "fastgui_endpoint_$id"
}

internal object FastGuiLimits {
    const val DEFAULT_MAX_TURNS = 45
    const val MIN_MAX_TURNS = 1
    const val MAX_MAX_TURNS = 200
    const val MAX_NAME_RUNES = 80
    const val MAX_ENDPOINTS = 16
}

/** FastGUI 主配置页（总开关与可选最大轮数）草稿。 */
@Immutable
@Serializable
internal data class FastGuiGeneralDraft(
    val enabled: Boolean = false,
    val maxTurnsText: String = "",
) {
    /** 将可选数字框解析为协议值：留空为 `0`（默认 45），非空须为 `1..200` 整数，非法返回 `null`。 */
    fun parsedMaxTurns(): Int? {
        val trimmed = maxTurnsText.trim()
        if (trimmed.isEmpty()) return 0
        if (!trimmed.all { it.isDigit() }) return null
        val value = trimmed.toIntOrNull() ?: return null
        return value.takeIf { it in FastGuiLimits.MIN_MAX_TURNS..FastGuiLimits.MAX_MAX_TURNS }
    }

    fun problem(): String? =
        if (parsedMaxTurns() == null) Strings.settingsFastGuiErrMaxTurnsInvalid() else null

    fun toSetPatch(): FastGuiSettingsPatch =
        FastGuiSettingsPatch(
            enabled = enabled,
            maxTurns = parsedMaxTurns(),
        )

    companion object {
        fun of(settings: HubDeviceCoreSettings?): FastGuiGeneralDraft =
            if (settings == null) {
                FastGuiGeneralDraft()
            } else {
                FastGuiGeneralDraft(
                    enabled = settings.fastguiEnabled,
                    maxTurnsText = settings.fastguiMaxTurns.takeIf { it > 0 }?.toString().orEmpty(),
                )
            }
    }
}

/** FastGUI 单个端点配置编辑表单草稿：密钥只写不回显，支持清除与换源站防泄密校验。 */
@Immutable
@Serializable
internal data class FastGuiEndpointDraft(
    val name: String = "",
    val baseUrl: String = "",
    val model: String = "",
    val reasoningEffort: String = "",
    val allowFailover: Boolean = false,
    @Transient val apiKey: String = "",
    val clearApiKey: Boolean = false,
) {
    fun normalizedName(): String = name.trim()

    fun normalizedBaseUrl(): String = baseUrl.trim()

    fun normalizedModel(): String = model.trim()

    fun normalizedApiKey(): String = apiKey.trim()

    fun originChanged(savedBaseUrl: String, savedHasKey: Boolean): Boolean =
        OpenAiEndpointRules.originChanged(baseUrl, savedBaseUrl, savedHasKey)

    fun needsOriginKeyAction(savedBaseUrl: String, savedHasKey: Boolean): Boolean =
        OpenAiEndpointRules.needsOriginKeyAction(
            baseUrl,
            savedBaseUrl,
            savedHasKey,
            apiKey,
            clearApiKey,
        )

    fun problem(savedBaseUrl: String, savedHasKey: Boolean): String? {
        val n = normalizedName()
        val url = normalizedBaseUrl()
        val m = normalizedModel()
        val key = normalizedApiKey()
        return when {
            n.isEmpty() -> Strings.settingsFastGuiErrNameRequired()
            !validName(n) -> Strings.settingsFastGuiErrNameInvalid()
            url.isEmpty() -> Strings.settingsFastGuiErrBaseUrlRequired()
            !OpenAiEndpointRules.validBaseUrl(url) -> Strings.settingsFastGuiErrBaseUrlInvalid()
            m.isEmpty() -> Strings.settingsFastGuiErrModelRequired()
            !OpenAiEndpointRules.validModel(m) -> Strings.settingsFastGuiErrModelInvalid()
            !OpenAiEndpointRules.validApiKey(key) -> Strings.settingsFastGuiErrKeyInvalid()
            !validReasoningEffort(reasoningEffort) -> Strings.settingsFastGuiErrEffortInvalid()
            needsOriginKeyAction(savedBaseUrl, savedHasKey) ->
                Strings.settingsFastGuiOriginChangedWarning()
            else -> null
        }
    }

    fun canTest(savedBaseUrl: String, savedHasKey: Boolean): Boolean {
        val url = normalizedBaseUrl()
        val m = normalizedModel()
        val key = normalizedApiKey()
        return OpenAiEndpointRules.validBaseUrl(url) &&
            OpenAiEndpointRules.validModel(m) &&
            OpenAiEndpointRules.validApiKey(key) &&
            validReasoningEffort(reasoningEffort) &&
            !needsOriginKeyAction(savedBaseUrl, savedHasKey)
    }

    /** 三态密钥参数：非空传草稿密钥；显式清除传 `""`；否则传 `null`（省略键，同源站沿用已存密钥）。 */
    fun toApiKeyParam(): String? = OpenAiEndpointRules.triStateApiKey(apiKey, clearApiKey)

    fun toSaveParams(endpointId: String?): FastGuiEndpointSaveParams =
        FastGuiEndpointSaveParams(
            endpointId = endpointId?.takeIf { it.isNotEmpty() },
            name = normalizedName(),
            baseUrl = normalizedBaseUrl(),
            model = normalizedModel(),
            reasoningEffort = reasoningEffort,
            apiKey = toApiKeyParam(),
            allowFailover = allowFailover,
        )

    companion object {
        fun of(endpoint: HubFastGuiEndpoint): FastGuiEndpointDraft =
            FastGuiEndpointDraft(
                name = endpoint.name,
                baseUrl = endpoint.baseUrl,
                model = endpoint.model,
                reasoningEffort = endpoint.reasoningEffort,
                allowFailover = endpoint.allowFailover,
            )

        /** 复制已有端点用于新建草稿：保留地址、模型、思考强度与故障转移开关，绝不复制 API Key。 */
        fun copyOf(endpoint: HubFastGuiEndpoint): FastGuiEndpointDraft =
            FastGuiEndpointDraft(
                name = Strings.settingsFastGuiCopyName(endpoint.name.ifBlank { endpoint.model }),
                baseUrl = endpoint.baseUrl,
                model = endpoint.model,
                reasoningEffort = endpoint.reasoningEffort,
                allowFailover = endpoint.allowFailover,
            )

        fun validName(raw: String): Boolean {
            val trimmed = raw.trim()
            return trimmed.isNotEmpty() &&
                trimmed.codePointCount(0, trimmed.length) <= FastGuiLimits.MAX_NAME_RUNES &&
                trimmed.none { it.isISOControl() }
        }

        fun validReasoningEffort(raw: String): Boolean = raw.isEmpty() || raw in FastGuiEffortIds
    }
}

/** 设备页「这台设备」分组中「手机快速操作（FastGUI）」入口行：单行状态摘要，点进 [FastGUIScreen]。 */
@Composable
internal fun FastGuiEntry(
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
            current != null -> fastGuiStatusSummary(current)
            loadError != null -> Strings.settingsFastGuiLoadFailed()
            else -> Strings.commonReading()
        }

    ArrowPreference(
        modifier = Modifier.testTag(FastGuiTestTags.ENTRY),
        title = Strings.settingsFastGuiTitle(),
        summary = summary,
        enabled = ready,
        onClick = onOpen,
    )
}

internal fun fastGuiStatusSummary(settings: HubDeviceCoreSettings): String =
    when {
        !settings.fastguiEnabled -> Strings.settingsFastGuiOff()
        settings.fastguiReady -> {
            val active = settings.activeFastGuiEndpoint!!
            val label = active.name.trim().ifEmpty { active.model.trim() }
            Strings.settingsFastGuiOnSummary(label)
        }
        else -> Strings.settingsFastGuiIncomplete()
    }

internal fun fastGuiEndpointSummary(endpoint: HubFastGuiEndpoint): String {
    val effort =
        endpoint.reasoningEffort.trim().takeIf { it.isNotEmpty() }?.let { effortLabel(it) ?: it }
            ?: Strings.settingsFastGuiEffortDefault()
    val failoverBadge =
        if (endpoint.allowFailover) Strings.settingsFastGuiAllowFailoverBadge() else null
    return listOfNotNull(
            endpoint.baseUrl.trim().ifEmpty { null },
            endpoint.model.trim().ifEmpty { null },
            effort,
            failoverBadge,
        )
        .joinToString(" · ")
}

internal fun phoneMcpRepairTargets(status: PhoneMcpStatus?): List<PhoneMcpHarnessStatus> =
    status?.harnesses.orEmpty().filter { it.cliInstalled && (!it.configured || !it.upToDate) }

private data class FastGuiEndpointValidation(
    val originChanged: Boolean,
    val needsOriginKeyAction: Boolean,
    val problem: String?,
    val canTest: Boolean,
)

private sealed interface FastGuiTestOutcome {
    data class Ok(val latencyMs: Long = 0L) : FastGuiTestOutcome

    data class Failed(val reason: String) : FastGuiTestOutcome
}

/**
 * 单主机「手机快速操作（FastGUI）」主设置页（独立 `EditorPage`）：
 * 1. 总开关 + 可选最大执行轮数（留空存 `0` 占位「默认 45」，非空 `1..200`）；
 * 2. 多套端点配置列表（当前激活标「当前」，点非当前项一键切换 `fastgui_active_id`，行尾编辑，底部添加）。
 */
@Composable
internal fun FastGUIScreen(
    backend: String,
    onBack: () -> Unit,
) {
    val deviceSettings = LocalDeviceSettings.current
    val bridge = LocalHubBridge.current
    val configClient = rememberConfigClient(backend)
    val scope = rememberCoroutineScope()
    val ready = deviceSettings.usable(backend)
    val saved = deviceSettings.coreSettings(backend)

    var loadError by remember(backend) { mutableStateOf<String?>(null) }
    var reloads by remember(backend) { mutableIntStateOf(0) }
    var initial by rememberJsonState(backend) { FastGuiGeneralDraft.of(saved) }
    var draft by rememberJsonState(backend) { FastGuiGeneralDraft.of(saved) }
    var initialized by rememberSaveable(backend) { mutableStateOf(saved != null) }

    var saving by remember(backend) { mutableStateOf(false) }
    var togglingEnabled by remember(backend) { mutableStateOf(false) }
    var switchingId by remember(backend) { mutableStateOf<String?>(null) }
    var mcpStatus by remember(backend) { mutableStateOf<PhoneMcpStatus?>(null) }
    var repairingMcp by remember(backend) { mutableStateOf(false) }
    var actionError by remember(backend) { mutableStateOf<String?>(null) }
    var nextOpenId by rememberSaveable(backend) { mutableIntStateOf(0) }
    var copySourceId by rememberSaveable(backend) { mutableStateOf<String?>(null) }
    var editing by
        rememberSaveable(backend, stateSaver = OpenTargetSaver) {
            mutableStateOf<OpenTarget?>(null)
        }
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

    val effectiveEnabled = saved?.fastguiEnabled == true || draft.enabled
    LaunchedEffect(backend, ready, effectiveEnabled, bridge) {
        if (!ready || !effectiveEnabled || bridge == null) {
            mcpStatus = null
            return@LaunchedEffect
        }
        runConfig({ configClient.phoneMcpStatus() }) { result ->
            if (!alive.get()) return@runConfig
            mcpStatus = result.getOrNull()
        }
    }

    LaunchedEffect(saved) {
        if (saved == null) return@LaunchedEffect
        val latest = FastGuiGeneralDraft.of(saved)
        if (!initialized) {
            initial = latest
            draft = latest
            initialized = true
        } else if (draft == initial && !saving && !togglingEnabled) {
            initial = latest
            draft = latest
        }
    }

    val lang = UiLanguage.current
    val generalProblem =
        remember(initialized, draft, lang) { if (initialized) draft.problem() else null }
    val dirty = initialized && draft != initial
    val busy = saving || togglingEnabled || switchingId != null
    val controlsEnabled = initialized && ready && !busy
    val canSave = controlsEnabled && dirty && generalProblem == null
    val endpoints = saved?.fastguiEndpoints.orEmpty()
    val activeId = saved?.fastguiActiveId.orEmpty()
    val hasActiveComplete = endpoints.any { it.id == activeId && it.complete }
    val repairTargets = remember(mcpStatus) { phoneMcpRepairTargets(mcpStatus) }

    fun updateDraft(next: FastGuiGeneralDraft) {
        if (next == draft) return
        draft = next
        actionError = null
    }

    fun toggleEnabled(on: Boolean) {
        if (!controlsEnabled) return
        togglingEnabled = true
        actionError = null
        deviceSettings.saveFastGuiSettings(
            backend,
            FastGuiSettingsPatch(enabled = on),
            bridge,
        ) { result ->
            if (!alive.get()) return@saveFastGuiSettings
            togglingEnabled = false
            result
                .onSuccess { updated ->
                    initial = initial.copy(enabled = updated.fastguiEnabled)
                    draft = draft.copy(enabled = updated.fastguiEnabled)
                }
                .onFailure { err ->
                    actionError = Strings.settingsFastGuiSaveFailed(err.problem())
                }
        }
    }

    fun repairMcp() {
        if (!ready || repairingMcp || repairTargets.isEmpty()) return
        repairingMcp = true
        actionError = null
        scope.runConfig({ configClient.installPhoneMcp(repairTargets.map { it.harness }) }) { result
            ->
            if (!alive.get()) return@runConfig
            repairingMcp = false
            result
                .onSuccess { updated -> mcpStatus = updated }
                .onFailure { err -> actionError = err.problem() }
        }
    }

    fun save() {
        if (!canSave) return
        saving = true
        actionError = null
        val patch = draft.toSetPatch()
        deviceSettings.saveFastGuiSettings(backend, patch, bridge) { result ->
            if (!alive.get()) return@saveFastGuiSettings
            saving = false
            result
                .onSuccess { updated ->
                    val synced = FastGuiGeneralDraft.of(updated)
                    initial = synced
                    draft = synced
                }
                .onFailure { err ->
                    actionError = Strings.settingsFastGuiSaveFailed(err.problem())
                }
        }
    }

    fun switchActive(endpointId: String) {
        if (!controlsEnabled || endpointId == activeId) return
        switchingId = endpointId
        actionError = null
        deviceSettings.saveFastGuiSettings(
            backend,
            FastGuiSettingsPatch(activeId = endpointId),
            bridge,
        ) { result ->
            if (!alive.get()) return@saveFastGuiSettings
            switchingId = null
            result.onFailure { err ->
                actionError = Strings.settingsFastGuiSwitchFailed(err.problem())
            }
        }
    }

    Box(Modifier.fillMaxSize()) {
        EditorPage(
            title = Strings.settingsFastGuiTitle(),
            dirty = dirty,
            canSave = canSave,
            saving = saving,
            interceptBack = editing == null,
            onSave = ::save,
            onBack = onBack,
        ) {
            if (!initialized) {
                item(key = "load-state") {
                    PreferenceGroup {
                        item {
                            if (loadError != null) {
                                ErrorRow(
                                    title = Strings.settingsFastGuiLoadFailed(),
                                    summary = loadError,
                                    onRetry = {
                                        loadError = null
                                        reloads++
                                    },
                                )
                            } else {
                                LoadingRow()
                            }
                        }
                    }
                }
                return@EditorPage
            }

            if (effectiveEnabled && repairTargets.isNotEmpty()) {
                item(key = "mcp-repair-notice") {
                    val toolLabels =
                        repairTargets.joinToString(", ") { Harnesses.shortTitle(it.harness) }
                    ListNotice(
                        Strings.settingsFastGuiMcpNeedsRepair(toolLabels),
                        StatusTone.Warning,
                    )
                }
                item(key = "mcp-repair-action") {
                    PreferenceGroup {
                        item {
                            Box(Modifier.testTag(FastGuiTestTags.MCP_REPAIR_BUTTON)) {
                                ActionRow(
                                    title =
                                        if (repairingMcp) Strings.settingsFastGuiMcpRepairing()
                                        else Strings.settingsFastGuiMcpRepair(),
                                    busy = repairingMcp,
                                    enabled = ready && !repairingMcp,
                                    onClick = ::repairMcp,
                                )
                            }
                        }
                    }
                }
            }

            item(key = "enable") {
                PreferenceGroup(footer = Strings.settingsFastGuiEnableFooter()) {
                    item {
                        SwitchPreference(
                            modifier = Modifier.testTag(FastGuiTestTags.ENABLE_SWITCH),
                            title = Strings.settingsFastGuiEnable(),
                            checked = draft.enabled,
                            enabled = controlsEnabled,
                            onCheckedChange = ::toggleEnabled,
                        )
                    }
                }
            }

            if (draft.enabled && !hasActiveComplete) {
                item(key = "need-active-endpoint") {
                    ListNotice(
                        Strings.settingsFastGuiNeedActiveEndpointHint(),
                        StatusTone.Warning,
                    )
                }
            }

            item(key = "max-turns") {
                FieldGroup(
                    title = Strings.settingsFastGuiMaxTurns(),
                    footer = Strings.settingsFastGuiMaxTurnsFooter(),
                ) {
                    TextField(
                        modifier = Modifier.testTag(FastGuiTestTags.MAX_TURNS_FIELD),
                        value = draft.maxTurnsText,
                        onValueChange = { updateDraft(draft.copy(maxTurnsText = it.trim())) },
                        label = Strings.settingsFastGuiMaxTurnsHint(),
                        enabled = controlsEnabled,
                        showClearButton = true,
                        inputTransformation = TrimInputTransformation,
                        singleLine = true,
                        keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Number),
                    )
                }
            }

            item(key = "endpoints") {
                val atLimit = endpoints.size >= FastGuiLimits.MAX_ENDPOINTS
                PreferenceGroup(
                    title = Strings.settingsFastGuiEndpointsGroup(),
                    footer = Strings.settingsFastGuiEndpointsFooter(),
                ) {
                    if (endpoints.isEmpty()) {
                        item(key = "endpoints-empty") {
                            EmptyRow(Strings.settingsFastGuiEndpointsEmpty())
                        }
                    } else {
                        endpoints.forEach { endpoint ->
                            val isCurrent = endpoint.id == activeId
                            val isSwitchingThis = switchingId == endpoint.id
                            item(key = "endpoint:${endpoint.id}") {
                                BasicComponent(
                                    modifier =
                                        Modifier.testTag(FastGuiTestTags.endpointRow(endpoint.id)),
                                    title = endpoint.name.ifBlank { endpoint.model },
                                    summary = fastGuiEndpointSummary(endpoint),
                                    enabled = controlsEnabled,
                                    onClick =
                                        if (isCurrent) null else ({ switchActive(endpoint.id) }),
                                    endActions = {
                                        if (isSwitchingThis) {
                                            LoadingSpinner()
                                        } else if (isCurrent) {
                                            PreferenceValue(
                                                Strings.commonCurrent(),
                                                enabled = controlsEnabled,
                                            )
                                        }
                                        RowEndIconButton(
                                            MiuixSymbolIcons.Copy,
                                            Strings.settingsFastGuiDuplicateEndpoint(
                                                endpoint.name.ifBlank { endpoint.model },
                                            ),
                                            enabled = controlsEnabled && !atLimit,
                                        ) {
                                            copySourceId = endpoint.id
                                            editing = OpenTarget(++nextOpenId, null)
                                        }
                                        RowEndIconButton(
                                            MiuixSymbolIcons.Edit,
                                            Strings.settingsFastGuiEditEndpoint(
                                                endpoint.name.ifBlank { endpoint.model },
                                            ),
                                            enabled = controlsEnabled,
                                        ) {
                                            copySourceId = null
                                            editing = OpenTarget(++nextOpenId, endpoint.id)
                                        }
                                    },
                                )
                            }
                        }
                    }
                    item(key = "endpoint-add") {
                        ArrowPreference(
                            modifier = Modifier.testTag(FastGuiTestTags.ADD_ENDPOINT),
                            title = Strings.settingsFastGuiAddEndpoint(),
                            summary =
                                if (atLimit)
                                    Strings.settingsFastGuiEndpointsLimit(
                                        FastGuiLimits.MAX_ENDPOINTS,
                                    )
                                else null,
                            enabled = controlsEnabled && !atLimit,
                            onClick = {
                                copySourceId = null
                                editing = OpenTarget(++nextOpenId, null)
                            },
                        )
                    }
                }
            }

            val noticeError = actionError ?: generalProblem?.takeIf { dirty }
            noticeError?.let { text ->
                item(key = "error") { ListNotice(text, StatusTone.Error) }
            }
        }

        SlideInPage(
            editing,
            onBack = {
                editing = null
                copySourceId = null
            },
        ) { target ->
            key(target.openId) {
                val liveEndpoint = target.id?.let { id -> endpoints.firstOrNull { it.id == id } }
                val prefill =
                    if (target.id == null) {
                        copySourceId
                            ?.let { srcId -> endpoints.firstOrNull { it.id == srcId } }
                            ?.let(FastGuiEndpointDraft::copyOf)
                    } else null
                FastGuiEndpointEditorScreen(
                    backend = backend,
                    endpointId = target.id,
                    original = liveEndpoint,
                    prefill = prefill,
                    settingsLoaded = saved != null,
                    isActive = target.id != null && target.id == activeId,
                    onBack = {
                        editing = null
                        copySourceId = null
                    },
                )
            }
        }
    }
}

/** FastGUI 单个端点新增/编辑子页（独立 `EditorPage`）。 */
@Composable
internal fun FastGuiEndpointEditorScreen(
    backend: String,
    original: HubFastGuiEndpoint?,
    isActive: Boolean,
    onBack: () -> Unit,
    endpointId: String? = original?.id,
    settingsLoaded: Boolean = true,
    prefill: FastGuiEndpointDraft? = null,
) {
    val deviceSettings = LocalDeviceSettings.current
    val bridge = LocalHubBridge.current
    val scope = rememberCoroutineScope()
    val ready = deviceSettings.usable(backend)

    val effectiveEndpointId = endpointId?.takeIf { it.isNotEmpty() } ?: original?.id
    val isEditingExisting = effectiveEndpointId != null
    val editorKey = effectiveEndpointId.orEmpty()

    val effectiveOriginal = heldWhileLeaving(original)
    val isWaitingOriginal = isEditingExisting && effectiveOriginal == null && !settingsLoaded
    val isMissingOriginal = isEditingExisting && effectiveOriginal == null && settingsLoaded

    var initial by
        rememberJsonState(editorKey) {
            effectiveOriginal?.let(FastGuiEndpointDraft::of) ?: FastGuiEndpointDraft()
        }
    var draft by
        rememberJsonState(editorKey) {
            effectiveOriginal?.let(FastGuiEndpointDraft::of) ?: prefill ?: FastGuiEndpointDraft()
        }
    var initialBound by
        rememberSaveable(editorKey) {
            mutableStateOf(effectiveOriginal != null || !isEditingExisting)
        }

    var saving by remember(editorKey) { mutableStateOf(false) }
    var deleting by remember(editorKey) { mutableStateOf(false) }
    var testing by remember(editorKey) { mutableStateOf(false) }
    var confirmDelete by remember(editorKey) { mutableStateOf(false) }
    var saveError by remember(editorKey) { mutableStateOf<String?>(null) }
    var testOutcome by remember(editorKey) { mutableStateOf<FastGuiTestOutcome?>(null) }
    var testToken by remember(editorKey) { mutableIntStateOf(0) }
    val alive = remember { AtomicBoolean(true) }
    DisposableEffect(Unit) { onDispose { alive.set(false) } }

    LaunchedEffect(effectiveOriginal, initialBound) {
        val currentOriginal = effectiveOriginal ?: return@LaunchedEffect
        val loaded = FastGuiEndpointDraft.of(currentOriginal)
        if (!initialBound) {
            initial = loaded
            if (draft == FastGuiEndpointDraft()) {
                draft = loaded
            }
            initialBound = true
        } else if (draft == initial && !saving && !deleting) {
            if (loaded != draft) {
                testOutcome = null
                testToken++
                testing = false
            }
            initial = loaded
            draft = loaded
        }
    }

    if (isMissingOriginal) {
        UnavailablePage(
            title = Strings.settingsFastGuiEditEndpointTitle(),
            message = Strings.settingsFastGuiEndpointMissing(),
            onBack = onBack,
        )
        return
    }

    val savedBaseUrl = effectiveOriginal?.baseUrl.orEmpty()
    val hasStoredKey = effectiveOriginal?.hasKey == true
    val hasKeyRecord = effectiveOriginal?.let { it.hasKey || it.keyRev > 0L } == true
    val keyMissingOnHost = !hasStoredKey && hasKeyRecord
    val lang = UiLanguage.current
    val effortChoices = remember(lang) { FastGuiEffortLevels }
    val validation =
        remember(draft, savedBaseUrl, hasKeyRecord, lang) {
            FastGuiEndpointValidation(
                originChanged = draft.originChanged(savedBaseUrl, hasKeyRecord),
                needsOriginKeyAction = draft.needsOriginKeyAction(savedBaseUrl, hasKeyRecord),
                problem = draft.problem(savedBaseUrl, hasKeyRecord),
                canTest = draft.canTest(savedBaseUrl, hasKeyRecord),
            )
        }
    val originalReady = !isEditingExisting || effectiveOriginal != null
    val dirty = originalReady && draft != initial
    val busy = saving || deleting || testing
    val fieldsEnabled = originalReady && ready && !saving && !deleting
    val canSave = originalReady && ready && dirty && validation.problem == null && !busy
    val canTest = originalReady && ready && validation.canTest && !busy
    val canDelete = isEditingExisting && effectiveOriginal != null && ready && !busy

    fun updateDraft(next: FastGuiEndpointDraft) {
        if (next == draft) return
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
        val params = draft.toSaveParams(effectiveEndpointId)
        deviceSettings.saveFastGuiEndpoint(backend, params, bridge) { result ->
            if (!alive.get()) return@saveFastGuiEndpoint
            saving = false
            result
                .onSuccess { onBack() }
                .onFailure { err ->
                    saveError = Strings.settingsFastGuiSaveFailed(err.problem())
                }
        }
    }

    fun delete() {
        val targetId = effectiveEndpointId ?: return
        if (!canDelete) return
        confirmDelete = false
        deleting = true
        saveError = null
        deviceSettings.deleteFastGuiEndpoint(backend, targetId, bridge) { result ->
            if (!alive.get()) return@deleteFastGuiEndpoint
            deleting = false
            result
                .onSuccess { onBack() }
                .onFailure { err ->
                    saveError = Strings.settingsFastGuiDeleteFailed(err.problem())
                }
        }
    }

    fun runTest() {
        if (!canTest) return
        val token = ++testToken
        testing = true
        testOutcome = null
        saveError = null
        val url = draft.normalizedBaseUrl()
        val apiKey = draft.toApiKeyParam()
        val model = draft.normalizedModel()
        val effort = draft.reasoningEffort
        scope.runConfig(
            {
                (bridge ?: throw ServeError(Strings.coreNotConnected())).testFastGui(
                    backend = backend,
                    endpointId = effectiveEndpointId,
                    baseUrl = url,
                    apiKey = apiKey,
                    model = model,
                    reasoningEffort = effort,
                )
            },
        ) { result ->
            if (!alive.get() || token != testToken) return@runConfig
            testing = false
            result
                .onSuccess { reply ->
                    testOutcome =
                        if (reply.ok) {
                            FastGuiTestOutcome.Ok(reply.latencyMs)
                        } else {
                            FastGuiTestOutcome.Failed(
                                reply.error.ifBlank { Strings.coreNotConnected() },
                            )
                        }
                }
                .onFailure { err ->
                    testOutcome = FastGuiTestOutcome.Failed(err.problem())
                }
        }
    }

    EditorPage(
        title =
            if (!isEditingExisting) Strings.settingsFastGuiAddEndpoint()
            else Strings.settingsFastGuiEditEndpointTitle(),
        dirty = dirty,
        canSave = canSave,
        saving = saving || deleting,
        onSave = ::save,
        onBack = onBack,
        dialogs = {
            if (effectiveOriginal != null) {
                ConfirmDialog(
                    show = confirmDelete,
                    title =
                        Strings.settingsFastGuiDeleteTitle(
                            effectiveOriginal.name.ifBlank { effectiveOriginal.model },
                        ),
                    summary =
                        if (isActive) Strings.settingsFastGuiDeleteActiveSummary()
                        else Strings.settingsFastGuiDeleteSummary(),
                    confirmText = Strings.commonDelete(),
                    destructive = true,
                    onConfirm = ::delete,
                    onDismissRequest = { confirmDelete = false },
                )
            }
        },
    ) {
        if (isWaitingOriginal) {
            item(key = "loading-original") {
                PreferenceGroup { item { LoadingRow() } }
            }
            return@EditorPage
        }

        item(key = "name") {
            FieldGroup(title = Strings.settingsFastGuiEndpointName()) {
                TextField(
                    modifier = Modifier.testTag(FastGuiTestTags.NAME_FIELD),
                    value = draft.name,
                    onValueChange = { updateDraft(draft.copy(name = it)) },
                    label = Strings.settingsFastGuiEndpointNameHint(),
                    enabled = fieldsEnabled,
                    showClearButton = true,
                    singleLine = true,
                )
            }
        }

        item(key = "base-url") {
            FieldGroup(
                title = Strings.settingsFastGuiBaseUrl(),
                footer = Strings.settingsFastGuiBaseUrlFooter(),
            ) {
                TextField(
                    modifier = Modifier.testTag(FastGuiTestTags.BASE_URL_FIELD),
                    value = draft.baseUrl,
                    onValueChange = { updateDraft(draft.copy(baseUrl = it.trim())) },
                    label = Strings.settingsFastGuiBaseUrlHint(),
                    enabled = fieldsEnabled,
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
                    draft.clearApiKey -> Strings.settingsFastGuiKeyWillClear()
                    hasStoredKey -> Strings.settingsFastGuiKeySavedKeep()
                    keyMissingOnHost -> Strings.settingsFastGuiKeyUnavailableHint()
                    else -> Strings.settingsFastGuiKeyOptionalHint()
                }
            FieldGroup(title = Strings.settingsFastGuiApiKey()) {
                TextField(
                    modifier = Modifier.testTag(FastGuiTestTags.API_KEY_FIELD),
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
                    enabled = fieldsEnabled,
                    inputTransformation = TrimInputTransformation,
                    singleLine = true,
                    password = true,
                )
            }
        }

        if (
            hasKeyRecord &&
                draft.apiKey.isEmpty() &&
                (!draft.clearApiKey || !validation.originChanged)
        ) {
            item(key = "api-key-action") {
                PreferenceGroup {
                    item {
                        if (!draft.clearApiKey) {
                            DangerRow(
                                title = Strings.settingsFastGuiKeyClear(),
                                enabled = fieldsEnabled,
                                onClick = {
                                    updateDraft(draft.copy(apiKey = "", clearApiKey = true))
                                },
                            )
                        } else {
                            ActionRow(
                                title = Strings.settingsFastGuiKeyKeepAction(),
                                enabled = fieldsEnabled,
                                onClick = {
                                    updateDraft(draft.copy(clearApiKey = false))
                                },
                            )
                        }
                    }
                }
            }
        }

        if (validation.needsOriginKeyAction) {
            item(key = "origin-warning") {
                ListNotice(
                    Strings.settingsFastGuiOriginChangedWarning(),
                    StatusTone.Warning,
                )
            }
        }

        item(key = "model") {
            FieldGroup(
                title = Strings.settingsFastGuiModel(),
                footer = Strings.settingsFastGuiModelFooter(),
            ) {
                TextField(
                    modifier = Modifier.testTag(FastGuiTestTags.MODEL_FIELD),
                    value = draft.model,
                    onValueChange = { updateDraft(draft.copy(model = it.trim())) },
                    label = Strings.settingsFastGuiModelHint(),
                    enabled = fieldsEnabled,
                    showClearButton = true,
                    inputTransformation = TrimInputTransformation,
                    singleLine = true,
                    keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Ascii),
                )
            }
        }

        item(key = "effort") {
            PreferenceGroup(footer = Strings.settingsFastGuiReasoningEffortFooter()) {
                item {
                    Box(Modifier.testTag(FastGuiTestTags.EFFORT_DROPDOWN)) {
                        FollowDropdownPreference(
                            title = Strings.settingsFastGuiReasoningEffort(),
                            choices = effortChoices,
                            value = draft.reasoningEffort.ifEmpty { null },
                            unknown = { effortLabel(it) ?: it },
                            followLabel = Strings.settingsFastGuiEffortDefault(),
                            enabled = fieldsEnabled,
                            onChange = { picked ->
                                updateDraft(draft.copy(reasoningEffort = picked.orEmpty()))
                            },
                        )
                    }
                }
            }
        }

        item(key = "allow-failover") {
            PreferenceGroup(footer = Strings.settingsFastGuiAllowFailoverFooter()) {
                item {
                    SwitchPreference(
                        modifier = Modifier.testTag(FastGuiTestTags.ALLOW_FAILOVER_SWITCH),
                        title = Strings.settingsFastGuiAllowFailover(),
                        checked = draft.allowFailover,
                        enabled = fieldsEnabled,
                        onCheckedChange = { on -> updateDraft(draft.copy(allowFailover = on)) },
                    )
                }
            }
        }

        item(key = "test") {
            PreferenceGroup {
                item {
                    Box(Modifier.testTag(FastGuiTestTags.TEST_BUTTON)) {
                        ActionRow(
                            title =
                                if (testing) Strings.settingsFastGuiTesting()
                                else Strings.settingsFastGuiTest(),
                            busy = testing,
                            enabled = canTest,
                            onClick = ::runTest,
                        )
                    }
                }
            }
        }

        testOutcome?.let { outcome ->
            item(key = "test-outcome") {
                Box(Modifier.testTag(FastGuiTestTags.TEST_OUTCOME)) {
                    when (outcome) {
                        is FastGuiTestOutcome.Ok ->
                            ListNotice(
                                if (outcome.latencyMs > 0L) {
                                    Strings.settingsFastGuiTestSuccessLatency(
                                        outcome.latencyMs.toString(),
                                    )
                                } else {
                                    Strings.settingsFastGuiTestSuccess()
                                },
                                StatusTone.Success,
                            )
                        is FastGuiTestOutcome.Failed ->
                            ListNotice(
                                Strings.settingsFastGuiTestFailed(outcome.reason),
                                StatusTone.Error,
                            )
                    }
                }
            }
        }

        val noticeError =
            saveError ?: validation.problem?.takeIf { dirty && !validation.needsOriginKeyAction }
        noticeError?.let { text ->
            item(key = "error") { ListNotice(text, StatusTone.Error) }
        }

        if (isEditingExisting && effectiveOriginal != null) {
            item(key = "delete") {
                PreferenceGroup {
                    item {
                        Box(Modifier.testTag(FastGuiTestTags.DELETE_BUTTON)) {
                            DangerRow(
                                title = Strings.settingsFastGuiDeleteEndpoint(),
                                enabled = canDelete,
                                onClick = { confirmDelete = true },
                            )
                        }
                    }
                }
            }
        }
    }
}
