package com.dzshzx.zeta.ui.setup

import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import com.dzshzx.zeta.core.Conversation
import com.dzshzx.zeta.core.ConversationHub
import com.dzshzx.zeta.core.EffortLevels
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.claude.AgyGCP
import com.dzshzx.zeta.core.claude.AgyOrchestrator
import com.dzshzx.zeta.core.claude.AgyOrchestratorPatch
import com.dzshzx.zeta.core.claude.AgySandboxProxyPatch
import com.dzshzx.zeta.core.claude.AgySettings
import com.dzshzx.zeta.core.claude.AgySettingsPatch
import com.dzshzx.zeta.core.claude.readAgySettings
import com.dzshzx.zeta.core.claude.updateAgySettings
import com.dzshzx.zeta.core.hub.HubModelChoice
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.miuix.FieldGroup
import com.dzshzx.zeta.ui.components.miuix.MiuixPage
import com.dzshzx.zeta.ui.components.miuix.PreferenceGroup
import com.dzshzx.zeta.ui.components.miuix.PreferenceGroupScope
import com.dzshzx.zeta.ui.components.miuix.TextField
import com.dzshzx.zeta.ui.components.miuix.TopBarTextButton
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

@Composable
internal fun AgySettingsScreen(hub: ConversationHub, backend: String, onBack: () -> Unit) {
    val scope = rememberCoroutineScope()
    var data by remember { mutableStateOf<AgySettings?>(null) }
    var working by remember { mutableStateOf(false) }
    var notice by remember { mutableStateOf<ConfigNotice?>(null) }
    var loadError by remember { mutableStateOf<String?>(null) }
    var loads by remember { mutableStateOf(0) }
    var customModels by remember { mutableStateOf("") }
    var gcpProject by remember { mutableStateOf("") }
    var gcpLocation by remember { mutableStateOf("") }
    var proxyHttp by remember { mutableStateOf("") }
    var proxyHttps by remember { mutableStateOf("") }
    var proxyNo by remember { mutableStateOf("") }
    var proxyUser by remember { mutableStateOf("") }
    var proxyPass by remember { mutableStateOf("") }
    var workspaces by remember { mutableStateOf("") }

    fun applyData(d: AgySettings) {
        data = d
        customModels = d.customModelsConfig
        gcpProject = d.gcp.project
        gcpLocation = d.gcp.location
        proxyHttp = d.sandboxProxy.http
        proxyHttps = d.sandboxProxy.https
        proxyNo = d.sandboxProxy.noProxy
        proxyUser = d.sandboxProxy.username
        proxyPass = ""
        workspaces = d.trustedWorkspaces.joinToString("\n")
    }

    fun patch(body: AgySettingsPatch) {
        if (working) return
        working = true
        scope.runConfig({ hub.updateAgySettings(backend, body) }) { res ->
            working = false
            res.onSuccess(::applyData).onFailure {
                notice = ConfigNotice(Strings.setupClaudeChangeFailed(), it.problem())
            }
        }
    }

    LaunchedEffect(backend, loads) {
        if (hub.usable(backend)) hub.ensureModelChoices(backend, Harnesses.AGY)
        scope.runConfig({ hub.readAgySettings(backend) }) { res ->
            res.onSuccess(::applyData).onFailure { loadError = it.problem() }
        }
    }

    fun saveFields() {
        val ws = workspaces.lines().map { it.trim() }.filter { it.isNotEmpty() }
        patch(
            AgySettingsPatch(
                sandboxProxy =
                    AgySandboxProxyPatch(
                        http = proxyHttp,
                        https = proxyHttps,
                        noProxy = proxyNo,
                        username = proxyUser,
                        password = proxyPass.ifEmpty { null },
                    ),
                trustedWorkspaces = ws,
                customModelsConfig = customModels,
                gcp = AgyGCP(project = gcpProject, location = gcpLocation),
            ),
        )
    }

    MiuixPage(
        title = Strings.setupAgySettingsTitle(),
        onBack = onBack,
        actions = {
            TopBarTextButton(
                text = if (working) Strings.setupClaudeSaving() else Strings.setupClaudeSave(),
                enabled = data != null && !working,
                onClick = ::saveFields,
            )
        },
        dialogs = { ConfigNoticeDialog(notice) { notice = null } },
    ) {
        val current = data
        if (current == null) {
            item(key = "loading") {
                PreferenceGroup {
                    loadPendingItem(loadError, Strings.setupAgySettingsLoadFailed()) {
                        loadError = null
                        loads++
                    }
                }
            }
            return@MiuixPage
        }
        item(key = "policy") { AgyPolicyGroup(current, working, ::patch) }
        item(key = "orchestrator") {
            AgyOrchestratorGroup(
                current.orchestrator,
                hub.modelChoices(backend, Harnesses.AGY).models,
                working,
                ::patch,
            )
        }
        item(key = "models") {
            AgyModelsGroup(
                customModels = customModels,
                onCustomModels = { customModels = it },
                gcpProject = gcpProject,
                onGcpProject = { gcpProject = it },
                gcpLocation = gcpLocation,
                onGcpLocation = { gcpLocation = it },
                working = working,
            )
        }
        item(key = "proxy") {
            AgyProxyGroup(
                hasPassword = current.sandboxProxy.hasPassword,
                http = proxyHttp,
                onHttp = { proxyHttp = it },
                https = proxyHttps,
                onHttps = { proxyHttps = it },
                noProxy = proxyNo,
                onNoProxy = { proxyNo = it },
                username = proxyUser,
                onUsername = { proxyUser = it },
                password = proxyPass,
                onPassword = { proxyPass = it },
                working = working,
                onClearPassword = {
                    patch(
                        AgySettingsPatch(sandboxProxy = AgySandboxProxyPatch(clearPassword = true)),
                    )
                },
            )
        }
        item(key = "workspaces") {
            FieldGroup(
                title = Strings.setupAgyTrustedWorkspaces(),
                footer = Strings.setupAgyTrustedWorkspacesFooter(),
            ) {
                TextField(
                    value = workspaces,
                    onValueChange = { workspaces = it },
                    label = "/path/to/workspace",
                    enabled = !working,
                    minLines = 3,
                    maxLines = 8,
                )
            }
        }
    }
}

@Composable
private fun AgyPolicyGroup(
    current: AgySettings,
    working: Boolean,
    onPatch: (AgySettingsPatch) -> Unit,
) {
    // 工具放行（toolPermission）在设备页「新对话默认」的「默认工具放行」里改，这里不重复
    PreferenceGroup(title = Strings.setupAgyPolicyGroup()) {
        item {
            SwitchPreference(
                title = Strings.setupAgySandbox(),
                checked = current.enableTerminalSandbox,
                enabled = !working,
                onCheckedChange = { onPatch(AgySettingsPatch(enableTerminalSandbox = it)) },
            )
        }
        item {
            SwitchPreference(
                title = Strings.setupAgyNonWorkspace(),
                checked = current.allowNonWorkspaceAccess,
                enabled = !working,
                onCheckedChange = { onPatch(AgySettingsPatch(allowNonWorkspaceAccess = it)) },
            )
        }
        item {
            AgyDropdown(
                title = Strings.setupAgyArtifactReview(),
                values = AgyReviewPols,
                selected = current.artifactReviewPolicy,
                enabled = !working,
            ) {
                onPatch(AgySettingsPatch(artifactReviewPolicy = it))
            }
        }
        item {
            SwitchPreference(
                title = Strings.setupAgyUseG1Credits(),
                checked = current.useG1Credits,
                enabled = !working,
                onCheckedChange = { onPatch(AgySettingsPatch(useG1Credits = it)) },
            )
        }
        item {
            AgyDropdown(
                title = Strings.setupAgyQueuedMessages(),
                values = AgyQueuePols,
                selected = current.queuedMessages,
                enabled = !working,
            ) {
                onPatch(AgySettingsPatch(queuedMessages = it))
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
    val raw: String,
    val resolvedModel: String,
    val resolvedEffort: String,
    val makePatch: (model: String, effort: String?) -> AgyOrchestratorPatch,
)

@Composable
internal fun AgyOrchestratorGroup(
    orchestrator: AgyOrchestrator,
    models: List<HubModelChoice>,
    working: Boolean,
    onPatch: (AgySettingsPatch) -> Unit,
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
                    raw = orchestrator.planner,
                    resolvedModel = orchestrator.plannerModel,
                    resolvedEffort = orchestrator.plannerEffort,
                    makePatch = AgyOrchestratorPatch::planner,
                ),
            candidates = candidates,
            modelChoices = modelChoices,
            enabled = !working,
            onPatch = onPatch,
        )
        orchestratorRoleItems(
            role =
                OrchestratorRole(
                    slot = OrchestratorSlot.Executor,
                    modelTitle = Strings.setupAgyExecutor(),
                    effortTitle = Strings.setupAgyExecutorEffort(),
                    raw = orchestrator.executor,
                    resolvedModel = orchestrator.executorModel,
                    resolvedEffort = orchestrator.executorEffort,
                    makePatch = AgyOrchestratorPatch::executor,
                ),
            candidates = candidates,
            modelChoices = modelChoices,
            enabled = !working,
            onPatch = onPatch,
        )
    }
}

private fun PreferenceGroupScope.orchestratorRoleItems(
    role: OrchestratorRole,
    candidates: List<HubModelChoice>,
    modelChoices: List<Pair<String, String>>,
    enabled: Boolean,
    onPatch: (AgySettingsPatch) -> Unit,
) {
    val effective = role.resolvedModel.ifBlank { role.raw }
    val matched = candidates.firstOrNull {
        it.value == role.resolvedModel || it.id == role.resolvedModel
    }
    item(key = "${role.slot.name}-model") {
        FollowDropdownPreference(
            title = role.modelTitle,
            choices = modelChoices,
            value = effective.ifEmpty { null },
            followLabel = Strings.setupAgyOrchestratorFollowDefault(),
            enabled = enabled,
        ) { next ->
            val picked = next.orEmpty()
            if (picked != effective) {
                onPatch(AgySettingsPatch(orchestrator = role.makePatch(picked, null)))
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
                    value = role.resolvedEffort.takeIf { s -> levels.any { it.first == s } },
                    followLabel = null,
                    enabled = enabled,
                ) { next ->
                    if (next != null && next != role.resolvedEffort) {
                        onPatch(
                            AgySettingsPatch(orchestrator = role.makePatch(matched.value, next)),
                        )
                    }
                }
            }
        }
    }
}

@Composable
private fun AgyModelsGroup(
    customModels: String,
    onCustomModels: (String) -> Unit,
    gcpProject: String,
    onGcpProject: (String) -> Unit,
    gcpLocation: String,
    onGcpLocation: (String) -> Unit,
    working: Boolean,
) {
    FieldGroup(title = Strings.setupAgyModelsGcpGroup()) {
        TextField(
            value = customModels,
            onValueChange = onCustomModels,
            title = Strings.setupAgyCustomModels(),
            label = "/path/to/models.json",
            enabled = !working,
            singleLine = true,
        )
        TextField(
            value = gcpProject,
            onValueChange = onGcpProject,
            title = Strings.setupAgyGcpProject(),
            label = "my-project-id",
            enabled = !working,
            singleLine = true,
        )
        TextField(
            value = gcpLocation,
            onValueChange = onGcpLocation,
            title = Strings.setupAgyGcpLocation(),
            label = "us-central1",
            enabled = !working,
            singleLine = true,
        )
    }
}

@Composable
private fun AgyProxyGroup(
    hasPassword: Boolean,
    http: String,
    onHttp: (String) -> Unit,
    https: String,
    onHttps: (String) -> Unit,
    noProxy: String,
    onNoProxy: (String) -> Unit,
    username: String,
    onUsername: (String) -> Unit,
    password: String,
    onPassword: (String) -> Unit,
    working: Boolean,
    onClearPassword: () -> Unit,
) {
    FieldGroup(title = Strings.setupAgyProxyGroup()) {
        TextField(
            value = http,
            onValueChange = onHttp,
            title = Strings.setupAgyProxyHttp(),
            label = "http://127.0.0.1:7890",
            enabled = !working,
            singleLine = true,
        )
        TextField(
            value = https,
            onValueChange = onHttps,
            title = Strings.setupAgyProxyHttps(),
            label = "http://127.0.0.1:7890",
            enabled = !working,
            singleLine = true,
        )
        TextField(
            value = noProxy,
            onValueChange = onNoProxy,
            title = Strings.setupAgyProxyBypass(),
            label = "localhost,127.0.0.1",
            enabled = !working,
            singleLine = true,
        )
        TextField(
            value = username,
            onValueChange = onUsername,
            title = Strings.setupAgyProxyUser(),
            label = Strings.setupAgyProxyOptional(),
            enabled = !working,
            singleLine = true,
        )
        TextField(
            value = password,
            onValueChange = onPassword,
            title = Strings.setupAgyProxyPassword(),
            label =
                if (hasPassword) Strings.setupAgyProxyPassSet()
                else Strings.setupAgyProxyOptional(),
            enabled = !working,
            singleLine = true,
            password = true,
        )
        if (hasPassword) {
            BasicComponent(
                title = Strings.setupAgyProxyClearPass(),
                enabled = !working,
                onClick = onClearPassword,
            )
        }
    }
}
