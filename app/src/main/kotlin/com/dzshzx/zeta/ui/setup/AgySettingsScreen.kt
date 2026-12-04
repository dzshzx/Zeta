package com.dzshzx.zeta.ui.setup

import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.listSaver
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.text.input.KeyboardType
import com.dzshzx.zeta.core.Conversation
import com.dzshzx.zeta.core.ConversationHub
import com.dzshzx.zeta.core.EffortLevels
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.claude.AgyGCP
import com.dzshzx.zeta.core.claude.AgyOrchestrator
import com.dzshzx.zeta.core.claude.AgyOrchestratorPatch
import com.dzshzx.zeta.core.claude.AgySandboxProxy
import com.dzshzx.zeta.core.claude.AgySandboxProxyPatch
import com.dzshzx.zeta.core.claude.AgySettings
import com.dzshzx.zeta.core.claude.AgySettingsPatch
import com.dzshzx.zeta.core.claude.readAgySettings
import com.dzshzx.zeta.core.claude.updateAgySettings
import com.dzshzx.zeta.core.hub.HubModelChoice
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.BackHandler
import com.dzshzx.zeta.ui.components.miuix.ConfirmDialog
import com.dzshzx.zeta.ui.components.miuix.FieldGroup
import com.dzshzx.zeta.ui.components.miuix.IconActionButton
import com.dzshzx.zeta.ui.components.miuix.MiuixPage
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.PreferenceGroup
import com.dzshzx.zeta.ui.components.miuix.PreferenceGroupScope
import com.dzshzx.zeta.ui.components.miuix.TextField
import com.dzshzx.zeta.ui.settings.DangerRow
import com.dzshzx.zeta.ui.settings.FollowDropdownPreference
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

private val AgySettingsDraftSaver =
    listSaver<AgySettingsDraft?, Any>(
        save = { d ->
            if (d == null) emptyList()
            else
                listOf(
                    d.enableTerminalSandbox,
                    d.allowNonWorkspaceAccess,
                    d.artifactReviewPolicy,
                    d.useG1Credits,
                    d.queuedMessages,
                    d.plannerModel,
                    d.plannerEffort,
                    d.executorModel,
                    d.executorEffort,
                    d.customModels,
                    d.gcpProject,
                    d.gcpLocation,
                    d.proxyHttp,
                    d.proxyHttps,
                    d.proxyNo,
                    d.proxyUser,
                    d.proxyPass,
                    d.clearProxyPass,
                    d.workspaces,
                )
        },
        restore = { list ->
            if (list.isEmpty()) null
            else
                AgySettingsDraft(
                    enableTerminalSandbox = list[0] as Boolean,
                    allowNonWorkspaceAccess = list[1] as Boolean,
                    artifactReviewPolicy = list[2] as String,
                    useG1Credits = list[3] as Boolean,
                    queuedMessages = list[4] as String,
                    plannerModel = list[5] as String,
                    plannerEffort = list[6] as String,
                    executorModel = list[7] as String,
                    executorEffort = list[8] as String,
                    customModels = list[9] as String,
                    gcpProject = list[10] as String,
                    gcpLocation = list[11] as String,
                    proxyHttp = list[12] as String,
                    proxyHttps = list[13] as String,
                    proxyNo = list[14] as String,
                    proxyUser = list[15] as String,
                    proxyPass = list[16] as String,
                    clearProxyPass = list[17] as Boolean,
                    workspaces = list[18] as String,
                )
        },
    )

private val AgySettingsBaselineSaver =
    listSaver<AgySettings?, Any>(
        save = { s ->
            if (s == null) emptyList()
            else
                listOf(
                    s.enableTerminalSandbox,
                    s.allowNonWorkspaceAccess,
                    s.artifactReviewPolicy,
                    s.useG1Credits,
                    s.queuedMessages,
                    s.orchestrator.planner,
                    s.orchestrator.executor,
                    s.orchestrator.plannerModel,
                    s.orchestrator.plannerEffort,
                    s.orchestrator.executorModel,
                    s.orchestrator.executorEffort,
                    s.sandboxProxy.http,
                    s.sandboxProxy.https,
                    s.sandboxProxy.noProxy,
                    s.sandboxProxy.username,
                    s.sandboxProxy.hasPassword,
                    ArrayList(s.trustedWorkspaces),
                    s.customModelsConfig,
                    s.gcp.project,
                    s.gcp.location,
                )
        },
        restore = { list ->
            if (list.isEmpty()) null
            else
                AgySettings(
                    enableTerminalSandbox = list[0] as Boolean,
                    allowNonWorkspaceAccess = list[1] as Boolean,
                    artifactReviewPolicy = list[2] as String,
                    useG1Credits = list[3] as Boolean,
                    queuedMessages = list[4] as String,
                    orchestrator =
                        AgyOrchestrator(
                            planner = list[5] as String,
                            executor = list[6] as String,
                            plannerModel = list[7] as String,
                            plannerEffort = list[8] as String,
                            executorModel = list[9] as String,
                            executorEffort = list[10] as String,
                        ),
                    sandboxProxy =
                        AgySandboxProxy(
                            http = list[11] as String,
                            https = list[12] as String,
                            noProxy = list[13] as String,
                            username = list[14] as String,
                            hasPassword = list[15] as Boolean,
                        ),
                    trustedWorkspaces = (list[16] as List<*>).filterIsInstance<String>(),
                    customModelsConfig = list[17] as String,
                    gcp = AgyGCP(project = list[18] as String, location = list[19] as String),
                )
        },
    )

internal fun parseTrustedWorkspaces(raw: String): List<String> =
    raw.lines().map { it.trim() }.filter { it.isNotEmpty() }

internal fun matchOrchestratorModel(
    candidates: List<HubModelChoice>,
    target: String,
): HubModelChoice? {
    if (target.isEmpty()) return null
    return candidates.firstOrNull { it.value == target || (it.id.isNotEmpty() && it.id == target) }
}

internal fun resolveDraftOrchestratorEffort(
    pickedModel: String,
    currentEffort: String,
    candidates: List<HubModelChoice>,
): String {
    if (pickedModel.isEmpty()) return ""
    val matched = matchOrchestratorModel(candidates, pickedModel) ?: return ""
    val allowed = matched.effortLevels.orEmpty()
    if (allowed.isEmpty()) return ""
    return when {
        currentEffort.isNotEmpty() && currentEffort in allowed -> currentEffort
        "high" in allowed -> "high"
        else -> allowed.first()
    }
}

private fun diffOrchestratorRole(
    baseModel: String,
    baseEffort: String,
    draftModel: String,
    draftEffort: String,
    candidates: List<HubModelChoice>,
): Pair<String, String?>? {
    if (draftModel == baseModel && draftEffort == baseEffort) return null
    if (draftModel.isEmpty()) return "" to null
    val model = matchOrchestratorModel(candidates, draftModel)?.value ?: draftModel
    return model to draftEffort.ifEmpty { null }
}

private fun diffOrchestratorPatch(
    base: AgyOrchestrator,
    draft: AgySettingsDraft,
    candidates: List<HubModelChoice>,
): AgyOrchestratorPatch? {
    val planner =
        diffOrchestratorRole(
            base.plannerModel.ifBlank { base.planner },
            base.plannerEffort,
            draft.plannerModel,
            draft.plannerEffort,
            candidates,
        )
    val executor =
        diffOrchestratorRole(
            base.executorModel.ifBlank { base.executor },
            base.executorEffort,
            draft.executorModel,
            draft.executorEffort,
            candidates,
        )
    if (planner == null && executor == null) return null
    return AgyOrchestratorPatch(
        plannerModel = planner?.first,
        plannerEffort = planner?.second,
        executorModel = executor?.first,
        executorEffort = executor?.second,
    )
}

private fun diffSandboxProxyPatch(
    base: AgySandboxProxy,
    draft: AgySettingsDraft,
): AgySandboxProxyPatch? {
    val clearPass = draft.clearProxyPass && base.hasPassword
    val http = draft.proxyHttp.takeIf { it != base.http }
    val https = draft.proxyHttps.takeIf { it != base.https }
    val noProxy = draft.proxyNo.takeIf { it != base.noProxy }
    val username = draft.proxyUser.takeIf { it != base.username }
    val password = draft.proxyPass.takeIf { it.isNotEmpty() && !clearPass }
    val changed =
        http != null ||
            https != null ||
            noProxy != null ||
            username != null ||
            password != null ||
            clearPass
    if (!changed) return null
    return AgySandboxProxyPatch(
        http = http,
        https = https,
        noProxy = noProxy,
        username = username,
        password = password,
        clearPassword = clearPass,
    )
}

internal fun diffAgySettingsPatch(
    baseline: AgySettings,
    draft: AgySettingsDraft,
    candidates: List<HubModelChoice>,
): AgySettingsPatch? {
    val enableSandbox = draft.enableTerminalSandbox.takeIf { it != baseline.enableTerminalSandbox }
    val allowNonWs = draft.allowNonWorkspaceAccess.takeIf { it != baseline.allowNonWorkspaceAccess }
    val reviewPolicy = draft.artifactReviewPolicy.takeIf { it != baseline.artifactReviewPolicy }
    val useG1 = draft.useG1Credits.takeIf { it != baseline.useG1Credits }
    val queued = draft.queuedMessages.takeIf { it != baseline.queuedMessages }
    val orchestrator = diffOrchestratorPatch(baseline.orchestrator, draft, candidates)
    val proxy = diffSandboxProxyPatch(baseline.sandboxProxy, draft)
    val ws = parseTrustedWorkspaces(draft.workspaces).takeIf { it != baseline.trustedWorkspaces }
    val customModels = draft.customModels.takeIf { it != baseline.customModelsConfig }
    val gcp =
        AgyGCP(project = draft.gcpProject, location = draft.gcpLocation).takeIf {
            draft.gcpProject != baseline.gcp.project || draft.gcpLocation != baseline.gcp.location
        }
    val patch =
        AgySettingsPatch(
            enableTerminalSandbox = enableSandbox,
            allowNonWorkspaceAccess = allowNonWs,
            artifactReviewPolicy = reviewPolicy,
            useG1Credits = useG1,
            queuedMessages = queued,
            orchestrator = orchestrator,
            sandboxProxy = proxy,
            trustedWorkspaces = ws,
            customModelsConfig = customModels,
            gcp = gcp,
        )
    return patch.takeUnless { it == AgySettingsPatch() }
}

@Composable
internal fun AgySettingsScreen(hub: ConversationHub, backend: String, onBack: () -> Unit) {
    val state = rememberConfigState<AgySettings>()
    val working = state.working
    val loaded = state.value
    var baseline by
        rememberSaveable(backend, stateSaver = AgySettingsBaselineSaver) { mutableStateOf(null) }
    var draft by
        rememberSaveable(backend, stateSaver = AgySettingsDraftSaver) { mutableStateOf(null) }
    var confirmLeave by remember { mutableStateOf(false) }

    val models = hub.modelChoices(backend, Harnesses.AGY).models
    val candidates =
        remember(models) {
            models.filter { it.value != Conversation.DEFAULT_MODEL && !it.orchestrator }
        }
    val pendingPatch = computePendingPatch(baseline, draft, candidates)
    val dirty = pendingPatch != null

    LaunchedEffect(loaded) {
        if (shouldSyncLoaded(loaded, baseline, draft, dirty)) {
            baseline = loaded
            draft = AgySettingsDraft.from(loaded!!)
        }
    }

    fun load() {
        if (hub.usable(backend)) hub.ensureModelChoices(backend, Harnesses.AGY)
        state.load(Strings.setupAgySettingsLoadFailed()) { hub.readAgySettings(backend) }
    }
    LaunchedEffect(backend) { load() }

    fun save() {
        val patch = pendingPatch ?: return
        if (working) return
        state.change(
            done = {
                val saved = state.value ?: return@change
                baseline = saved
                draft = AgySettingsDraft.from(saved)
            },
        ) {
            hub.updateAgySettings(backend, patch)
        }
    }

    val leave = { if (dirty) confirmLeave = true else onBack() }
    BackHandler(enabled = dirty && !confirmLeave) { confirmLeave = true }

    MiuixPage(
        title = Strings.setupAgySettingsTitle(),
        onBack = leave,
        actions = {
            IconActionButton(
                icon = MiuixSymbolIcons.Ok,
                contentDescription = Strings.setupClaudeSave(),
                enabled = dirty && !working,
                busy = working,
                onClick = ::save,
            )
        },
        dialogs = {
            AgySettingsDialogs(
                notice = state.notice,
                onDismissNotice = { state.notice = null },
                confirmLeave = confirmLeave,
                onConfirmLeave = {
                    confirmLeave = false
                    onBack()
                },
                onDismissLeave = { confirmLeave = false },
            )
        },
    ) {
        agySettingsBody(
            base = baseline,
            draft = draft,
            loadError = state.loadError,
            models = models,
            working = working,
            onRetry = ::load,
            onDraft = { draft = it },
        )
    }
}

private fun computePendingPatch(
    baseline: AgySettings?,
    draft: AgySettingsDraft?,
    candidates: List<HubModelChoice>,
): AgySettingsPatch? =
    if (baseline != null && draft != null) diffAgySettingsPatch(baseline, draft, candidates)
    else null

private fun shouldSyncLoaded(
    loaded: AgySettings?,
    baseline: AgySettings?,
    draft: AgySettingsDraft?,
    dirty: Boolean,
): Boolean = loaded != null && (baseline == null || draft == null || (!dirty && loaded != baseline))

@Composable
private fun AgySettingsDialogs(
    notice: ConfigNotice?,
    onDismissNotice: () -> Unit,
    confirmLeave: Boolean,
    onConfirmLeave: () -> Unit,
    onDismissLeave: () -> Unit,
) {
    ConfigNoticeDialog(notice, onDismissNotice)
    ConfirmDialog(
        show = confirmLeave,
        title = Strings.setupClaudeDiscardTitle(),
        summary = null,
        confirmText = Strings.setupClaudeDiscard(),
        destructive = true,
        onConfirm = onConfirmLeave,
        onDismissRequest = onDismissLeave,
    )
}

private fun LazyListScope.agySettingsBody(
    base: AgySettings?,
    draft: AgySettingsDraft?,
    loadError: String?,
    models: List<HubModelChoice>,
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
    item(key = "orchestrator") { AgyOrchestratorGroup(draft, models, working, onDraft) }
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
        followLabel = Strings.commonFollowTool(Harnesses.title(Harnesses.AGY)),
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
    models: List<HubModelChoice>,
    working: Boolean,
    onDraft: (AgySettingsDraft) -> Unit,
) {
    val candidates =
        remember(models) {
            models.filter { it.value != Conversation.DEFAULT_MODEL && !it.orchestrator }
        }
    val modelChoices =
        remember(candidates) { candidates.map { it.value to it.label.ifBlank { it.value } } }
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
            candidates = candidates,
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
            candidates = candidates,
            modelChoices = modelChoices,
            enabled = !working,
        )
    }
}

private fun PreferenceGroupScope.orchestratorRoleItems(
    role: OrchestratorRole,
    candidates: List<HubModelChoice>,
    modelChoices: List<Pair<String, String>>,
    enabled: Boolean,
) {
    val matched = matchOrchestratorModel(candidates, role.model)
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
                val nextEffort = resolveDraftOrchestratorEffort(picked, role.effort, candidates)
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
                        role.onChange(role.model, next)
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
