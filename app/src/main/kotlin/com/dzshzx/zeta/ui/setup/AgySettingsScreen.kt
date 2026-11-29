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
import com.dzshzx.zeta.core.ModelOption
import com.dzshzx.zeta.core.claude.AgyConfigCore
import com.dzshzx.zeta.core.claude.AgyOrchestrator
import com.dzshzx.zeta.core.claude.AgySettings
import com.dzshzx.zeta.core.claude.jsonStringArray
import com.dzshzx.zeta.core.isOrchestratorModel
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.miuix.DropdownPreference
import com.dzshzx.zeta.ui.components.miuix.FieldGroup
import com.dzshzx.zeta.ui.components.miuix.MiuixPage
import com.dzshzx.zeta.ui.components.miuix.PreferenceGroup
import com.dzshzx.zeta.ui.components.miuix.PreferenceGroupScope
import com.dzshzx.zeta.ui.components.miuix.TextField
import com.dzshzx.zeta.ui.components.miuix.TopBarTextButton
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import top.yukonga.miuix.kmp.basic.BasicComponent
import top.yukonga.miuix.kmp.preference.SwitchPreference

private val AgyToolPerms =
    listOf("", "request-review", "proceed-in-sandbox", "always-proceed", "strict")
private val AgyReviewPols = listOf("", "asks-for-review", "agent-decides", "always-proceed")
private val AgyQueuePols = listOf("", "queue", "send-immediately")

@Composable
internal fun AgySettingsScreen(hub: ConversationHub, backend: String, onBack: () -> Unit) {
    val client = remember(hub, backend) { AgyConfigCore.of(hub, backend) }
    val scope = rememberCoroutineScope()
    var data by remember { mutableStateOf<AgySettings?>(null) }
    var working by remember { mutableStateOf(false) }
    var notice by remember { mutableStateOf<ConfigNotice?>(null) }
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

    fun patch(body: JsonObject) {
        working = true
        scope.runConfig({ client.updateAgySettings(body) }) { res ->
            working = false
            res.onSuccess(::applyData).onFailure {
                notice = ConfigNotice(Strings.setupClaudeChangeFailed(), it.problem())
            }
        }
    }

    LaunchedEffect(backend) {
        if (hub.usable(backend)) hub.ensureModelSource(backend, Harnesses.AGY)
        scope.runConfig({ client.agySettings() }) { res ->
            res.onSuccess(::applyData).onFailure {
                notice = ConfigNotice(Strings.setupAgySettingsLoadFailed(), it.problem())
            }
        }
    }

    fun saveFields() {
        val ws = workspaces.lines().map { it.trim() }.filter { it.isNotEmpty() }
        val proxy = buildJsonObject {
            put("http", proxyHttp)
            put("https", proxyHttps)
            put("noProxy", proxyNo)
            put("username", proxyUser)
            if (proxyPass.isNotEmpty()) put("password", proxyPass)
        }
        patch(
            buildJsonObject {
                put("sandboxProxy", proxy)
                put("trustedWorkspaces", jsonStringArray(ws))
                put("customModelsConfig", customModels)
                put(
                    "gcp",
                    buildJsonObject {
                        put("project", gcpProject)
                        put("location", gcpLocation)
                    },
                )
            },
        )
    }

    val models = hub.modelOptions(backend, Harnesses.AGY)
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
            item(key = "loading") { PreferenceGroup { item { ConfigLoadingRow() } } }
            return@MiuixPage
        }
        item(key = "policy") { AgyPolicyGroup(current, working, ::patch) }
        item(key = "orchestrator") {
            AgyOrchestratorGroup(current.orchestrator, models, working, ::patch)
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
                        buildJsonObject {
                            put("sandboxProxy", buildJsonObject { put("clearPassword", true) })
                        },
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
    onPatch: (JsonObject) -> Unit,
) {
    PreferenceGroup(title = Strings.setupAgyPolicyGroup()) {
        item {
            AgyDropdown(
                title = Strings.setupAgyToolPerm(),
                values = AgyToolPerms,
                selected = current.toolPermission,
                enabled = !working,
            ) {
                onPatch(buildJsonObject { put("toolPermission", it) })
            }
        }
        item {
            SwitchPreference(
                title = Strings.setupAgySandbox(),
                checked = current.enableTerminalSandbox,
                enabled = !working,
                onCheckedChange = {
                    onPatch(buildJsonObject { put("enableTerminalSandbox", it) })
                },
            )
        }
        item {
            SwitchPreference(
                title = Strings.setupAgyNonWorkspace(),
                checked = current.allowNonWorkspaceAccess,
                enabled = !working,
                onCheckedChange = {
                    onPatch(buildJsonObject { put("allowNonWorkspaceAccess", it) })
                },
            )
        }
        item {
            AgyDropdown(
                title = Strings.setupAgyArtifactReview(),
                values = AgyReviewPols,
                selected = current.artifactReviewPolicy,
                enabled = !working,
            ) {
                onPatch(buildJsonObject { put("artifactReviewPolicy", it) })
            }
        }
        item {
            SwitchPreference(
                title = Strings.setupAgyUseG1Credits(),
                checked = current.useG1Credits,
                enabled = !working,
                onCheckedChange = { onPatch(buildJsonObject { put("useG1Credits", it) }) },
            )
        }
        item {
            AgyDropdown(
                title = Strings.setupAgyQueuedMessages(),
                values = AgyQueuePols,
                selected = current.queuedMessages,
                enabled = !working,
            ) {
                onPatch(buildJsonObject { put("queuedMessages", it) })
            }
        }
    }
}

@Composable
private fun AgyDropdown(
    title: String,
    values: List<String>,
    selected: String,
    enabled: Boolean,
    onSelect: (String) -> Unit,
) {
    val labels = values.map { it.ifEmpty { Strings.commonFollowAntigravity() } }
    val idx = values.indexOf(selected).coerceAtLeast(0)
    DropdownPreference(
        items = labels,
        selectedIndex = idx,
        title = title,
        enabled = enabled,
        onSelectedIndexChange = { i -> values.getOrNull(i)?.let(onSelect) },
    )
}

@Composable
internal fun AgyOrchestratorGroup(
    orchestrator: AgyOrchestrator,
    models: List<ModelOption>,
    working: Boolean,
    onPatch: (JsonObject) -> Unit,
) {
    val candidates =
        remember(models) {
            models.filter {
                it.value != Conversation.DEFAULT_MODEL && !isOrchestratorModel(it.value)
            }
        }
    PreferenceGroup(
        title = Strings.setupAgyOrchestratorGroup(),
        footer = Strings.setupAgyOrchestratorFooter(),
    ) {
        orchestratorRoleItems(
            roleKey = "planner",
            modelTitle = Strings.setupAgyPlanner(),
            effortTitle = Strings.setupAgyPlannerEffort(),
            raw = orchestrator.planner,
            resolvedModel = orchestrator.plannerModel,
            resolvedEffort = orchestrator.plannerEffort,
            candidates = candidates,
            enabled = !working,
            onPickModel = { next ->
                onPatch(
                    buildJsonObject {
                        put("orchestrator", buildJsonObject { put("plannerModel", next) })
                    },
                )
            },
            onPickEffort = { model, effort ->
                onPatch(
                    buildJsonObject {
                        put(
                            "orchestrator",
                            buildJsonObject {
                                put("plannerModel", model)
                                put("plannerEffort", effort)
                            },
                        )
                    },
                )
            },
        )
        orchestratorRoleItems(
            roleKey = "executor",
            modelTitle = Strings.setupAgyExecutor(),
            effortTitle = Strings.setupAgyExecutorEffort(),
            raw = orchestrator.executor,
            resolvedModel = orchestrator.executorModel,
            resolvedEffort = orchestrator.executorEffort,
            candidates = candidates,
            enabled = !working,
            onPickModel = { next ->
                onPatch(
                    buildJsonObject {
                        put("orchestrator", buildJsonObject { put("executorModel", next) })
                    },
                )
            },
            onPickEffort = { model, effort ->
                onPatch(
                    buildJsonObject {
                        put(
                            "orchestrator",
                            buildJsonObject {
                                put("executorModel", model)
                                put("executorEffort", effort)
                            },
                        )
                    },
                )
            },
        )
    }
}

private fun PreferenceGroupScope.orchestratorRoleItems(
    roleKey: String,
    modelTitle: String,
    effortTitle: String,
    raw: String,
    resolvedModel: String,
    resolvedEffort: String,
    candidates: List<ModelOption>,
    enabled: Boolean,
    onPickModel: (String) -> Unit,
    onPickEffort: (model: String, effort: String) -> Unit,
) {
    val effective = resolvedModel.ifBlank { raw }
    val matched = candidates.firstOrNull { it.value == resolvedModel }
    item(key = "$roleKey-model") {
        OrchestratorModelRow(
            title = modelTitle,
            effective = effective,
            candidates = candidates,
            enabled = enabled,
            onPick = onPickModel,
        )
    }
    val allowed = matched?.effortLevels.orEmpty()
    val levels = EffortLevels.filter { it.first in allowed }
    if (matched != null && levels.isNotEmpty()) {
        item(key = "$roleKey-effort") {
            OrchestratorEffortRow(
                title = effortTitle,
                levels = levels,
                selected = resolvedEffort,
                enabled = enabled,
                onPick = { onPickEffort(matched.value, it) },
            )
        }
    }
}

@Composable
private fun OrchestratorModelRow(
    title: String,
    effective: String,
    candidates: List<ModelOption>,
    enabled: Boolean,
    onPick: (String) -> Unit,
) {
    val options =
        remember(candidates, effective) {
            buildList {
                add("" to Strings.setupAgyOrchestratorFollowDefault())
                candidates.forEach { add(it.value to it.displayName.ifBlank { it.value }) }
                if (effective.isNotEmpty() && none { it.first == effective }) {
                    add(effective to effective)
                }
            }
        }
    val selectedIdx = options.indexOfFirst { it.first == effective }.coerceAtLeast(0)
    DropdownPreference(
        title = title,
        items = options.map { it.second },
        selectedIndex = selectedIdx,
        enabled = enabled,
        onSelectedIndexChange = { i ->
            val next = options.getOrNull(i)?.first ?: return@DropdownPreference
            if (next != effective) onPick(next)
        },
    )
}

@Composable
private fun OrchestratorEffortRow(
    title: String,
    levels: List<Pair<String, String>>,
    selected: String,
    enabled: Boolean,
    onPick: (String) -> Unit,
) {
    val selectedIdx = levels.indexOfFirst { it.first == selected }
    DropdownPreference(
        title = title,
        items = levels.map { it.second },
        selectedIndex = selectedIdx,
        enabled = enabled,
        onSelectedIndexChange = { i ->
            val next = levels.getOrNull(i)?.first ?: return@DropdownPreference
            if (next != selected) onPick(next)
        },
    )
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
            label = Strings.setupAgyCustomModels(),
            enabled = !working,
            singleLine = true,
        )
        TextField(
            value = gcpProject,
            onValueChange = onGcpProject,
            label = "GCP Project",
            enabled = !working,
            singleLine = true,
        )
        TextField(
            value = gcpLocation,
            onValueChange = onGcpLocation,
            label = "GCP Location",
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
            label = "HTTP Proxy",
            enabled = !working,
            singleLine = true,
        )
        TextField(
            value = https,
            onValueChange = onHttps,
            label = "HTTPS Proxy",
            enabled = !working,
            singleLine = true,
        )
        TextField(
            value = noProxy,
            onValueChange = onNoProxy,
            label = "No Proxy",
            enabled = !working,
            singleLine = true,
        )
        TextField(
            value = username,
            onValueChange = onUsername,
            label = "Username",
            enabled = !working,
            singleLine = true,
        )
        TextField(
            value = password,
            onValueChange = onPassword,
            label =
                if (hasPassword) Strings.setupAgyProxyPassSet()
                else Strings.setupAgyProxyPassUnset(),
            enabled = !working,
            singleLine = true,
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
