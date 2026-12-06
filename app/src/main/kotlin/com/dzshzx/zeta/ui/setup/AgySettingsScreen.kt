package com.dzshzx.zeta.ui.setup

import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.text.input.KeyboardType
import com.dzshzx.zeta.core.EffortLevels
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.ServeError
import com.dzshzx.zeta.core.claude.AgyGCP
import com.dzshzx.zeta.core.claude.AgyOrchestratorDraft
import com.dzshzx.zeta.core.claude.AgySandboxProxyDraft
import com.dzshzx.zeta.core.claude.AgySettings
import com.dzshzx.zeta.core.claude.AgySettingsSaveDraft
import com.dzshzx.zeta.core.claude.readAgySettings
import com.dzshzx.zeta.core.claude.saveAgySettings
import com.dzshzx.zeta.core.hub.HubOrchestratorModel
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.LocalDeviceSettings
import com.dzshzx.zeta.ui.components.LocalHubBridge
import com.dzshzx.zeta.ui.components.miuix.DangerRow
import com.dzshzx.zeta.ui.components.miuix.EditorPage
import com.dzshzx.zeta.ui.components.miuix.FieldGroup
import com.dzshzx.zeta.ui.components.miuix.PreferenceGroup
import com.dzshzx.zeta.ui.components.miuix.PreferenceGroupScope
import com.dzshzx.zeta.ui.components.miuix.TextField
import com.dzshzx.zeta.ui.components.nullableJsonSaver
import com.dzshzx.zeta.ui.settings.FollowDropdownPreference
import com.dzshzx.zeta.ui.settings.harnessFollowLabel
import kotlinx.serialization.Serializable
import top.yukonga.miuix.kmp.basic.BasicComponent
import top.yukonga.miuix.kmp.preference.SwitchPreference

// 空字符串是跟随 Antigravity，菜单里是第一项「跟随」；认不出的值照原样显示
private val AgyReviewPols: List<Pair<String, String>>
    get() =
        listOf(
            "asks-for-review" to Strings.setupAgyReviewAsk(),
            "agent-decides" to Strings.setupAgyReviewAgent(),
            "always-proceed" to Strings.setupAgyReviewProceed(),
        )
private val AgyQueuePols: List<Pair<String, String>>
    get() =
        listOf(
            "queue" to Strings.setupAgyQueueWait(),
            "send-immediately" to Strings.setupAgyQueueSend(),
        )

@Serializable
internal data class AgySettingsDraft(
    val enableTerminalSandbox: Boolean = false,
    val allowNonWorkspaceAccess: Boolean = false,
    val artifactReviewPolicy: String = "",
    val useG1Credits: Boolean = false,
    val queuedMessages: String = "",
    val plannerModel: String = "",
    val plannerEffort: String = "",
    val executorModel: String = "",
    val executorEffort: String = "",
    val customModels: String = "",
    val gcpProject: String = "",
    val gcpLocation: String = "",
    val proxyHttp: String = "",
    val proxyHttps: String = "",
    val proxyNo: String = "",
    val proxyUser: String = "",
    val proxyPass: String = "",
    val clearProxyPass: Boolean = false,
    val workspaces: String = "",
) {
    companion object {
        fun from(s: AgySettings): AgySettingsDraft =
            AgySettingsDraft(
                enableTerminalSandbox = s.enableTerminalSandbox,
                allowNonWorkspaceAccess = s.allowNonWorkspaceAccess,
                artifactReviewPolicy = s.artifactReviewPolicy,
                useG1Credits = s.useG1Credits,
                queuedMessages = s.queuedMessages,
                plannerModel = s.orchestrator.plannerModel.ifBlank { s.orchestrator.planner },
                plannerEffort = s.orchestrator.plannerEffort,
                executorModel = s.orchestrator.executorModel.ifBlank { s.orchestrator.executor },
                executorEffort = s.orchestrator.executorEffort,
                customModels = s.customModelsConfig,
                gcpProject = s.gcp.project,
                gcpLocation = s.gcp.location,
                proxyHttp = s.sandboxProxy.http,
                proxyHttps = s.sandboxProxy.https,
                proxyNo = s.sandboxProxy.noProxy,
                proxyUser = s.sandboxProxy.username,
                workspaces = s.trustedWorkspaces.joinToString("\n"),
            )
    }
}

private val AgySettingsDraftSaver = nullableJsonSaver<AgySettingsDraft>()

private val AgySettingsBaselineSaver = nullableJsonSaver<AgySettings>()

internal fun parseTrustedWorkspaces(raw: String): List<String> =
    raw.lines().map { it.trim() }.filter { it.isNotEmpty() }

internal fun AgySettingsDraft.toSaveDraft(hasSavedPassword: Boolean): AgySettingsSaveDraft {
    val clearPass = clearProxyPass && hasSavedPassword
    return AgySettingsSaveDraft(
        toolPermission = null,
        enableTerminalSandbox = enableTerminalSandbox,
        allowNonWorkspaceAccess = allowNonWorkspaceAccess,
        artifactReviewPolicy = artifactReviewPolicy,
        useG1Credits = useG1Credits,
        queuedMessages = queuedMessages,
        orchestrator =
            AgyOrchestratorDraft(
                plannerModel = plannerModel,
                plannerEffort = plannerEffort,
                executorModel = executorModel,
                executorEffort = executorEffort,
            ),
        sandboxProxy =
            AgySandboxProxyDraft(
                http = proxyHttp,
                https = proxyHttps,
                noProxy = proxyNo,
                username = proxyUser,
                password = proxyPass.takeIf { it.isNotEmpty() && !clearPass },
                clearPassword = clearPass,
            ),
        trustedWorkspaces = parseTrustedWorkspaces(workspaces),
        customModelsConfig = customModels,
        gcp = AgyGCP(project = gcpProject, location = gcpLocation),
    )
}

internal fun agySettingsDirty(baseline: AgySettings?, draft: AgySettingsDraft?): Boolean {
    if (baseline == null || draft == null) return false
    val initial = AgySettingsDraft.from(baseline)
    val baseClear = draft.clearProxyPass && baseline.sandboxProxy.hasPassword
    return draft.copy(proxyPass = "", clearProxyPass = false, workspaces = "") !=
        initial.copy(workspaces = "") ||
        parseTrustedWorkspaces(draft.workspaces) != baseline.trustedWorkspaces ||
        draft.proxyPass.isNotEmpty() ||
        baseClear
}

@Composable
internal fun AgySettingsScreen(backend: String, onBack: () -> Unit) {
    val deviceSettings = LocalDeviceSettings.current
    val bridge = LocalHubBridge.current
    val state = rememberConfigState<AgySettings>()
    val working = state.working
    val loaded = state.value
    var baseline by
        rememberSaveable(backend, stateSaver = AgySettingsBaselineSaver) { mutableStateOf(null) }
    var draft by
        rememberSaveable(backend, stateSaver = AgySettingsDraftSaver) { mutableStateOf(null) }

    val orchestratorModels = deviceSettings.modelChoices(backend, Harnesses.AGY).orchestratorModels
    val dirty = remember(baseline, draft) { agySettingsDirty(baseline, draft) }

    LaunchedEffect(loaded) {
        if (shouldSyncLoaded(loaded, baseline, draft, dirty)) {
            baseline = loaded
            draft = AgySettingsDraft.from(loaded!!)
        }
    }

    fun load() {
        if (deviceSettings.usable(backend))
            deviceSettings.ensureModelChoices(backend, Harnesses.AGY)
        state.load(Strings.setupAgySettingsLoadFailed()) {
            (bridge ?: throw ServeError(Strings.coreNotConnected())).readAgySettings(backend)
        }
    }
    LaunchedEffect(backend, bridge) { load() }

    fun save() {
        val base = baseline ?: return
        val currentDraft = draft ?: return
        if (!dirty || working) return
        val saveDraft = currentDraft.toSaveDraft(base.sandboxProxy.hasPassword)
        state.change(
            done = {
                val saved = state.value ?: return@change
                baseline = saved
                draft = AgySettingsDraft.from(saved)
            },
        ) {
            (bridge ?: throw ServeError(Strings.coreNotConnected())).saveAgySettings(
                backend,
                base,
                saveDraft,
            )
        }
    }

    EditorPage(
        title = Strings.setupAgySettingsTitle(),
        dirty = dirty,
        canSave = dirty && !working,
        saving = working,
        onSave = ::save,
        onBack = onBack,
        saveDescription = Strings.setupClaudeSave(),
        dialogs = { ConfigNoticeDialog(state.notice) { state.notice = null } },
    ) {
        agySettingsBody(
            base = baseline,
            draft = draft,
            loadError = state.loadError,
            orchestratorModels = orchestratorModels,
            working = working,
            onRetry = ::load,
            onDraft = { draft = it },
        )
    }
}

private fun shouldSyncLoaded(
    loaded: AgySettings?,
    baseline: AgySettings?,
    draft: AgySettingsDraft?,
    dirty: Boolean,
): Boolean = loaded != null && (baseline == null || draft == null || (!dirty && loaded != baseline))

private fun LazyListScope.agySettingsBody(
    base: AgySettings?,
    draft: AgySettingsDraft?,
    loadError: String?,
    orchestratorModels: List<HubOrchestratorModel>,
    working: Boolean,
    onRetry: () -> Unit,
    onDraft: (AgySettingsDraft) -> Unit,
) {
    if (base == null || draft == null) {
        item(key = "loading") {
            PreferenceGroup {
                loadPendingItem(loadError, Strings.setupAgySettingsLoadFailed(), onRetry)
            }
        }
        return
    }
    item(key = "policy") { AgyPolicyGroup(draft, working, onDraft) }
    item(key = "orchestrator") { AgyOrchestratorGroup(draft, orchestratorModels, working, onDraft) }
    item(key = "models") { AgyModelsGroup(draft, working, onDraft) }
    item(key = "proxy") { AgyProxyGroup(base.sandboxProxy.hasPassword, draft, working, onDraft) }
    item(key = "workspaces") {
        AgyWorkspacesGroup(draft.workspaces, working) { onDraft(draft.copy(workspaces = it)) }
    }
}

@Composable
private fun AgyWorkspacesGroup(
    workspaces: String,
    working: Boolean,
    onWorkspaces: (String) -> Unit,
) {
    FieldGroup(
        title = Strings.setupAgyTrustedWorkspaces(),
        footer = Strings.setupAgyTrustedWorkspacesFooter(),
    ) {
        TextField(
            value = workspaces,
            onValueChange = onWorkspaces,
            label = "/path/to/workspace",
            enabled = !working,
            minLines = 3,
            maxLines = 8,
        )
    }
}

@Composable
private fun AgyPolicyGroup(
    draft: AgySettingsDraft,
    working: Boolean,
    onDraft: (AgySettingsDraft) -> Unit,
) {
    // 工具放行（toolPermission）在设备页「新对话默认」的「默认工具放行」里改，这里不重复
    PreferenceGroup(title = Strings.setupAgyPolicyGroup()) {
        item {
            SwitchPreference(
                title = Strings.setupAgySandbox(),
                checked = draft.enableTerminalSandbox,
                enabled = !working,
                onCheckedChange = { onDraft(draft.copy(enableTerminalSandbox = it)) },
            )
        }
        item {
            SwitchPreference(
                title = Strings.setupAgyNonWorkspace(),
                checked = draft.allowNonWorkspaceAccess,
                enabled = !working,
                onCheckedChange = { onDraft(draft.copy(allowNonWorkspaceAccess = it)) },
            )
        }
        item {
            AgyDropdown(
                title = Strings.setupAgyArtifactReview(),
                values = AgyReviewPols,
                selected = draft.artifactReviewPolicy,
                enabled = !working,
            ) {
                onDraft(draft.copy(artifactReviewPolicy = it))
            }
        }
        item {
            SwitchPreference(
                title = Strings.setupAgyUseG1Credits(),
                checked = draft.useG1Credits,
                enabled = !working,
                onCheckedChange = { onDraft(draft.copy(useG1Credits = it)) },
            )
        }
        item {
            AgyDropdown(
                title = Strings.setupAgyQueuedMessages(),
                values = AgyQueuePols,
                selected = draft.queuedMessages,
                enabled = !working,
            ) {
                onDraft(draft.copy(queuedMessages = it))
            }
        }
    }
}

@Composable
private fun AgyDropdown(
    title: String,
    values: List<Pair<String, String>>,
    selected: String,
    enabled: Boolean,
    onSelect: (String) -> Unit,
) =
    FollowDropdownPreference(
        title = title,
        choices = values,
        value = selected.ifEmpty { null },
        followLabel = harnessFollowLabel(Harnesses.AGY),
        enabled = enabled,
    ) {
        onSelect(it.orEmpty())
    }

private enum class OrchestratorSlot {
    Planner,
    Executor,
}

private data class OrchestratorRole(
    val slot: OrchestratorSlot,
    val modelTitle: String,
    val effortTitle: String,
    val model: String,
    val effort: String,
    val onChange: (model: String, effort: String) -> Unit,
)

@Composable
internal fun AgyOrchestratorGroup(
    draft: AgySettingsDraft,
    models: List<HubOrchestratorModel>,
    working: Boolean,
    onDraft: (AgySettingsDraft) -> Unit,
) {
    val modelChoices = remember(models) { models.map { it.value to it.label.ifBlank { it.value } } }
    PreferenceGroup(
        title = Strings.setupAgyOrchestratorGroup(),
        footer = Strings.setupAgyOrchestratorFooter(),
    ) {
        orchestratorRoleItems(
            role =
                OrchestratorRole(
                    slot = OrchestratorSlot.Planner,
                    modelTitle = Strings.setupAgyPlanner(),
                    effortTitle = Strings.setupAgyPlannerEffort(),
                    model = draft.plannerModel,
                    effort = draft.plannerEffort,
                    onChange = { m, e -> onDraft(draft.copy(plannerModel = m, plannerEffort = e)) },
                ),
            candidates = models,
            modelChoices = modelChoices,
            enabled = !working,
        )
        orchestratorRoleItems(
            role =
                OrchestratorRole(
                    slot = OrchestratorSlot.Executor,
                    modelTitle = Strings.setupAgyExecutor(),
                    effortTitle = Strings.setupAgyExecutorEffort(),
                    model = draft.executorModel,
                    effort = draft.executorEffort,
                    onChange = { m, e ->
                        onDraft(draft.copy(executorModel = m, executorEffort = e))
                    },
                ),
            candidates = models,
            modelChoices = modelChoices,
            enabled = !working,
        )
    }
}

private fun findOrchestratorModel(
    candidates: List<HubOrchestratorModel>,
    target: String,
): HubOrchestratorModel? =
    if (target.isEmpty()) null
    else candidates.firstOrNull { it.value == target || (it.id.isNotEmpty() && it.id == target) }

private fun defaultEffortForModel(
    matched: HubOrchestratorModel?,
    currentEffort: String,
): String {
    val allowed = matched?.effortLevels.orEmpty()
    if (allowed.isEmpty()) return ""
    return when {
        currentEffort.isNotEmpty() && currentEffort in allowed -> currentEffort
        "high" in allowed -> "high"
        else -> allowed.first()
    }
}

private fun PreferenceGroupScope.orchestratorRoleItems(
    role: OrchestratorRole,
    candidates: List<HubOrchestratorModel>,
    modelChoices: List<Pair<String, String>>,
    enabled: Boolean,
) {
    val matched = findOrchestratorModel(candidates, role.model)
    val shownModel = matched?.value ?: role.model
    item(key = "${role.slot.name}-model") {
        FollowDropdownPreference(
            title = role.modelTitle,
            choices = modelChoices,
            value = shownModel.ifEmpty { null },
            followLabel = Strings.setupAgyOrchestratorFollowDefault(),
            enabled = enabled,
        ) { next ->
            val picked = next.orEmpty()
            if (picked != shownModel) {
                val nextEffort =
                    defaultEffortForModel(findOrchestratorModel(candidates, picked), role.effort)
                role.onChange(picked, nextEffort)
            }
        }
    }
    val allowed = matched?.effortLevels.orEmpty()
    if (matched != null && allowed.isNotEmpty()) {
        item(key = "${role.slot.name}-effort") {
            val levels = remember(allowed) { EffortLevels.filter { it.first in allowed } }
            if (levels.isNotEmpty()) {
                FollowDropdownPreference(
                    title = role.effortTitle,
                    choices = levels,
                    value = role.effort.takeIf { s -> levels.any { it.first == s } },
                    followLabel = null,
                    enabled = enabled,
                ) { next ->
                    if (next != null && next != role.effort) {
                        role.onChange(shownModel, next)
                    }
                }
            }
        }
    }
}

@Composable
private fun AgyModelsGroup(
    draft: AgySettingsDraft,
    working: Boolean,
    onDraft: (AgySettingsDraft) -> Unit,
) {
    FieldGroup(title = Strings.setupAgyModelsGcpGroup()) {
        TextField(
            value = draft.customModels,
            onValueChange = { onDraft(draft.copy(customModels = it)) },
            title = Strings.setupAgyCustomModels(),
            label = "/path/to/models.json",
            enabled = !working,
            showClearButton = true,
            singleLine = true,
        )
        TextField(
            value = draft.gcpProject,
            onValueChange = { onDraft(draft.copy(gcpProject = it)) },
            title = Strings.setupAgyGcpProject(),
            label = "my-project-id",
            enabled = !working,
            showClearButton = true,
            singleLine = true,
        )
        TextField(
            value = draft.gcpLocation,
            onValueChange = { onDraft(draft.copy(gcpLocation = it)) },
            title = Strings.setupAgyGcpLocation(),
            label = "us-central1",
            enabled = !working,
            showClearButton = true,
            singleLine = true,
        )
    }
}

@Composable
private fun AgyProxyGroup(
    hasPassword: Boolean,
    draft: AgySettingsDraft,
    working: Boolean,
    onDraft: (AgySettingsDraft) -> Unit,
) {
    val uriKeyboard = KeyboardOptions(keyboardType = KeyboardType.Uri)
    val passPlaceholder =
        when {
            draft.clearProxyPass && hasPassword -> Strings.setupAgyProxyClearPassPending()
            hasPassword -> Strings.setupAgyProxyPassSet()
            else -> Strings.setupAgyProxyOptional()
        }
    FieldGroup(title = Strings.setupAgyProxyGroup()) {
        TextField(
            value = draft.proxyHttp,
            onValueChange = { onDraft(draft.copy(proxyHttp = it)) },
            title = Strings.setupAgyProxyHttp(),
            label = "http://127.0.0.1:7890",
            enabled = !working,
            showClearButton = true,
            keyboardOptions = uriKeyboard,
            singleLine = true,
        )
        TextField(
            value = draft.proxyHttps,
            onValueChange = { onDraft(draft.copy(proxyHttps = it)) },
            title = Strings.setupAgyProxyHttps(),
            label = "https://127.0.0.1:7890",
            enabled = !working,
            showClearButton = true,
            keyboardOptions = uriKeyboard,
            singleLine = true,
        )
        TextField(
            value = draft.proxyNo,
            onValueChange = { onDraft(draft.copy(proxyNo = it)) },
            title = Strings.setupAgyProxyBypass(),
            label = "localhost,127.0.0.1",
            enabled = !working,
            showClearButton = true,
            singleLine = true,
        )
        TextField(
            value = draft.proxyUser,
            onValueChange = { onDraft(draft.copy(proxyUser = it)) },
            title = Strings.setupAgyProxyUser(),
            label = Strings.setupAgyProxyOptional(),
            enabled = !working,
            showClearButton = true,
            singleLine = true,
        )
        TextField(
            value = draft.proxyPass,
            onValueChange = { next ->
                val clear = if (next.isNotEmpty()) false else draft.clearProxyPass
                onDraft(draft.copy(proxyPass = next, clearProxyPass = clear))
            },
            title = Strings.setupAgyProxyPassword(),
            label = passPlaceholder,
            enabled = !working,
            singleLine = true,
            password = true,
        )
        if (hasPassword) {
            if (draft.clearProxyPass) {
                BasicComponent(
                    title = Strings.setupAgyProxyCancelClearPass(),
                    summary = Strings.setupAgyProxyClearPassPending(),
                    enabled = !working,
                    onClick = { onDraft(draft.copy(clearProxyPass = false)) },
                )
            } else {
                DangerRow(
                    title = Strings.setupAgyProxyClearPass(),
                    enabled = !working,
                    onClick = { onDraft(draft.copy(clearProxyPass = true, proxyPass = "")) },
                )
            }
        }
    }
}
