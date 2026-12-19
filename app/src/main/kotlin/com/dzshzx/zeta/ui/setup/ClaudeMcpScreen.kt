package com.dzshzx.zeta.ui.setup

import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.Stable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.input.KeyboardType
import com.dzshzx.zeta.core.HarnessDesc
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.claude.ClaudeConfigCore
import com.dzshzx.zeta.core.claude.McpConnector
import com.dzshzx.zeta.core.claude.McpServer
import com.dzshzx.zeta.core.claude.McpState
import com.dzshzx.zeta.core.claude.McpStatus
import com.dzshzx.zeta.core.claude.McpTool
import com.dzshzx.zeta.core.claude.McpToolBudget
import com.dzshzx.zeta.core.clipLine
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.ListNotice
import com.dzshzx.zeta.ui.components.LocalDeviceSettings
import com.dzshzx.zeta.ui.components.SlideInPage
import com.dzshzx.zeta.ui.components.StatusTone
import com.dzshzx.zeta.ui.components.miuix.ActionPill
import com.dzshzx.zeta.ui.components.miuix.ActionRow
import com.dzshzx.zeta.ui.components.miuix.ConfirmDialog
import com.dzshzx.zeta.ui.components.miuix.ConfirmSheet
import com.dzshzx.zeta.ui.components.miuix.DangerRow
import com.dzshzx.zeta.ui.components.miuix.DialogTextField
import com.dzshzx.zeta.ui.components.miuix.EmptyRow
import com.dzshzx.zeta.ui.components.miuix.ErrorRow
import com.dzshzx.zeta.ui.components.miuix.IconActionButton
import com.dzshzx.zeta.ui.components.miuix.LoadingRow
import com.dzshzx.zeta.ui.components.miuix.MiuixPage
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.NoticeRow
import com.dzshzx.zeta.ui.components.miuix.PreferenceGroup
import com.dzshzx.zeta.ui.components.miuix.PreferenceGroupScope
import com.dzshzx.zeta.ui.components.miuix.PreferenceValue
import com.dzshzx.zeta.ui.components.miuix.SegmentedTabs
import com.dzshzx.zeta.ui.components.miuix.SmallNote
import com.dzshzx.zeta.ui.components.miuix.ValueRow
import com.dzshzx.zeta.ui.components.statusTextColor
import kotlinx.coroutines.CoroutineScope
import top.yukonga.miuix.kmp.basic.BasicComponent
import top.yukonga.miuix.kmp.preference.ArrowPreference

private fun stateLabel(state: McpState?): String =
    when (state?.state) {
        null -> Strings.setupMcpStateChecking()
        "connected" -> Strings.setupMcpStateConnected()
        "partial" -> Strings.setupMcpStatePartial()
        "failed" -> Strings.setupMcpStateFailed()
        "auth" -> Strings.setupMcpStateAuth()
        "pending" -> Strings.setupMcpStatePending()
        "rejected" -> Strings.setupMcpStateRejected()
        "disabled" -> Strings.setupClaudeDisabled()
        "unconfigured" -> Strings.setupMcpStateUnconfigured()
        "shadowed" -> Strings.setupMcpStateShadowed()
        else -> Strings.setupMcpStateUnknown()
    }

private fun stateTone(state: McpState?): StatusTone? =
    when (state?.state) {
        "connected" -> StatusTone.Success
        "failed" -> StatusTone.Error
        "partial",
        "auth" -> StatusTone.Warning
        "pending" -> StatusTone.Running
        else -> null
    }

@Composable
private fun stateColor(state: McpState?): Color =
    statusTextColor(stateTone(state), Color.Unspecified)

private fun typeLabel(type: String): String =
    when (type) {
        "http" -> "HTTP"
        "sse" -> "SSE"
        "stdio" -> Strings.setupMcpTypeCommand()
        "ws" -> "WebSocket"
        else -> type
    }

private fun scopeLabel(scope: String): String =
    when (scope) {
        "user" -> Strings.setupMcpScopeUser()
        "local" -> Strings.setupMcpScopeLocal()
        "project" -> Strings.setupMcpScopeProject()
        else -> scope
    }

private fun McpServer.target(): String =
    if (type == "stdio") (listOf(command) + args).joinToString(" ") else url

private fun McpStatus?.of(server: McpServer, failed: Boolean): McpState? =
    server.state
        ?: this?.of(server.scope, server.name)
        ?: if (failed || this != null) McpState("unknown", "") else null

@Composable
internal fun ClaudeMcpScreen(
    backend: String,
    onBack: () -> Unit,
    harness: String = Harnesses.DEFAULT,
) {
    key(backend, harness) {
        val client = rememberConfigClient(backend, harness)
        val scope = rememberCoroutineScope()
        val cwd = LocalDeviceSettings.current.defaultCwd(backend)
        val state = rememberConfigState<List<McpServer>>()
        var status by remember { mutableStateOf<McpStatus?>(null) }
        var statusError by remember { mutableStateOf<String?>(null) }
        var budget by remember { mutableStateOf<McpToolBudget?>(null) }
        var budgetBusy by remember { mutableStateOf(false) }
        var showAdd by remember { mutableStateOf(false) }
        var detail by remember { mutableStateOf<McpServer?>(null) }

        val loadBudget: (Boolean) -> Unit = { refresh ->
            budgetBusy = true
            scope.runConfig({ client.mcpToolBudget(cwd, refresh = refresh) }) { result ->
                budgetBusy = false
                result.onSuccess { budget = it.takeIf { b -> b.limit > 0 } }
            }
        }

        val reload: () -> Unit = {
            state.load(Strings.setupMcpLoadFailed()) { client.mcpServers(cwd) }
            status = null
            statusError = null
            budget = null
            scope.runConfig({ client.mcpStatus(cwd) }) { result ->
                result.onSuccess { status = it }.onFailure { statusError = it.problem() }
            }
            loadBudget(false)
        }
        LaunchedEffect(harness) { reload() }

        MiuixPage(
            title = Strings.setupMcpTitle(),
            onBack = onBack,
            actions = {
                if (state.value != null) {
                    IconActionButton(
                        MiuixSymbolIcons.Refresh,
                        Strings.setupMcpRecheck(),
                        enabled = status != null || statusError != null,
                        onClick = reload,
                    )
                    IconActionButton(
                        MiuixSymbolIcons.Add,
                        Strings.setupMcpAdd(),
                        onClick = { showAdd = true },
                    )
                }
            },
            dialogs = {
                ConfigNoticeDialog(state.notice) { state.notice = null }
                AddServerDialog(
                    visible = showAdd,
                    onDismiss = { showAdd = false },
                    onAdd = { draft, done ->
                        scope.runConfig({ client.addFromDraft(draft) }) { result ->
                            done(result.exceptionOrNull()?.problem())
                            if (result.isSuccess) {
                                showAdd = false
                                reload()
                            }
                        }
                    },
                )
            },
        ) {
            val list = state.value
            budget
                ?.takeIf { it.limit > 0 }
                ?.let { b ->
                    item(key = "codex-budget") {
                        McpToolBudgetGroup(
                            budget = b,
                            busy = budgetBusy,
                            onRefresh = { loadBudget(true) },
                        )
                    }
                }
            statusError
                ?.takeIf { list != null }
                ?.let { error ->
                    item(key = "status-error") {
                        ListNotice(Strings.setupMcpStatusFailed(error), StatusTone.Error)
                    }
                }
            item(key = "servers") {
                ServersGroup(
                    list,
                    status,
                    statusError != null,
                    loadError = state.loadError,
                    onRetry = reload,
                    onOpen = { detail = it },
                )
            }
            val connectors = status?.connectors.orEmpty()
            if (connectors.isNotEmpty()) {
                item(key = "connectors") { ConnectorsGroup(connectors, Harnesses.desc(harness)) }
            }
        }

        SlideInPage(detail, onBack = { detail = null }) { server ->
            McpServerDetail(
                backend = backend,
                harness = harness,
                server = server,
                state = status.of(server, statusError != null),
                onBack = { detail = null },
                onChanged = reload,
                onRemoved = {
                    detail = null
                    reload()
                },
            )
        }
    }
}

@Composable
private fun ServersGroup(
    list: List<McpServer>?,
    status: McpStatus?,
    statusFailed: Boolean,
    loadError: String?,
    onRetry: () -> Unit,
    onOpen: (McpServer) -> Unit,
) {
    PreferenceGroup(
        title = groupTitle(Strings.setupMcpServers(), list?.size),
        footer = Strings.setupMcpServersFooter(),
    ) {
        when {
            list == null -> loadPendingItem(loadError, Strings.setupMcpLoadFailed(), onRetry)
            list.isEmpty() ->
                item { EmptyRow(Strings.setupMcpNone(), Strings.setupClaudeTapPlusToAdd()) }
            else ->
                list.forEach { server ->
                    item(key = server.scope + "/" + server.name) {
                        val state = status.of(server, statusFailed)
                        ArrowPreference(
                            title = server.name,
                            summary = serverSummary(server),
                            endActions = {
                                PreferenceValue(stateLabel(state), color = stateColor(state))
                            },
                            onClick = { onOpen(server) },
                        )
                    }
                }
        }
    }
}

private fun serverSummary(server: McpServer): String =
    (if (server.scope != "user") scopeLabel(server.scope) + " · " else "") +
        server.target().clipLine(36)

@Composable
internal fun McpToolBudgetGroup(
    budget: McpToolBudget,
    busy: Boolean,
    onRefresh: (() -> Unit)? = null,
) {
    val tone =
        when (budget.level) {
            "exceeded" -> StatusTone.Error
            "warning",
            "caution" -> StatusTone.Warning
            else -> StatusTone.Success
        }
    val baseSummary =
        when (budget.level) {
            "exceeded" -> Strings.mcpBudgetSummaryExceeded()
            "warning" -> Strings.mcpBudgetSummaryWarning()
            "caution" -> Strings.mcpBudgetSummaryCaution()
            else -> Strings.mcpBudgetSummaryOk()
        }
    val summary =
        if (budget.unknownServers > 0)
            baseSummary + "\n" + Strings.mcpBudgetUnknownNote(budget.unknownServers)
        else baseSummary
    PreferenceGroup(title = Strings.mcpBudgetGroupTitle()) {
        item(key = "budget-row") {
            NoticeRow(
                title = Strings.mcpBudgetUsage(budget.totalTools, budget.limit),
                tone = tone,
                summary = summary,
                endActions =
                    if (onRefresh != null) {
                        {
                            ActionPill(
                                text = Strings.mcpBudgetRefresh(),
                                enabled = !busy,
                                onClick = onRefresh,
                            )
                        }
                    } else null,
            )
        }
    }
}

@Composable
private fun ConnectorsGroup(connectors: List<McpConnector>, desc: HarnessDesc) {
    PreferenceGroup(
        title = Strings.setupMcpConnectors(desc.short),
        footer = desc.site.ifEmpty { null }?.let(Strings::setupManagedOnSite),
    ) {
        connectors.forEach {
            item(key = it.name) {
                ValueRow(
                    it.label,
                    stateLabel(it.state),
                    color = stateColor(it.state),
                )
            }
        }
    }
}

private fun ClaudeConfigCore.addFromDraft(draft: ServerDraft) {
    when (draft.type) {
        "stdio" -> addStdioServerForm(draft.name, draft.command, draft.argsText, draft.envText)
        else -> addHttpServer(draft.name, draft.type, draft.url, draft.token)
    }
}

private class ServerDraft(
    val type: String,
    val name: String,
    val url: String,
    val token: String,
    val command: String,
    val argsText: String,
    val envText: String,
)

@Composable
private fun AddServerDialog(
    visible: Boolean,
    onDismiss: () -> Unit,
    onAdd: (ServerDraft, (String?) -> Unit) -> Unit,
) {
    var type by remember { mutableStateOf("http") }
    var name by remember { mutableStateOf("") }
    var url by remember { mutableStateOf("") }
    var token by remember { mutableStateOf("") }
    var command by remember { mutableStateOf("") }
    var args by remember { mutableStateOf("") }
    var env by remember { mutableStateOf("") }
    var working by remember { mutableStateOf(false) }
    var error by remember { mutableStateOf<String?>(null) }
    LaunchedEffect(visible) {
        if (visible) {
            name = ""
            url = ""
            token = ""
            command = ""
            args = ""
            env = ""
            error = null
        }
    }
    val confirm = {
        error = draftProblem(type, name, command)
        if (error == null) {
            working = true
            val draft =
                ServerDraft(
                    type = type,
                    name = name.trim(),
                    url = url.trim(),
                    token = token.trim(),
                    command = command.trim(),
                    argsText = args,
                    envText = env,
                )
            onAdd(draft) { problem ->
                working = false
                error = problem
            }
        }
    }
    ConfirmSheet(
        show = visible,
        onDismissRequest = onDismiss,
        title = Strings.setupMcpAdd(),
        confirmText = if (working) Strings.setupMcpAdding() else Strings.setupAdd(),
        busy = working,
        onConfirm = confirm,
    ) {
        ServerTypeTabs(type = type, enabled = !working, onSelect = { type = it })
        DialogTextField(
            value = name,
            onValueChange = { name = it },
            title = Strings.setupMcpName(),
            hint = Strings.setupMcpNameHint(),
            enabled = !working,
            showClearButton = true,
        )
        if (type == "stdio") {
            DialogTextField(
                value = command,
                onValueChange = { command = it },
                title = Strings.setupMcpTypeCommand(),
                hint = Strings.setupMcpCommandHint(),
                enabled = !working,
                showClearButton = true,
            )
            DialogTextField(
                value = args,
                onValueChange = { args = it },
                title = Strings.setupMcpArgs(),
                hint = "-y @modelcontextprotocol/server-everything",
                enabled = !working,
                showClearButton = true,
            )
            DialogTextField(
                value = env,
                onValueChange = { env = it },
                title = Strings.setupMcpEnv(),
                hint = "API_KEY=…",
                singleLine = false,
                minLines = 2,
                maxLines = 4,
                enabled = !working,
            )
        } else {
            DialogTextField(
                value = url,
                onValueChange = { url = it },
                title = Strings.setupMcpUrl(),
                hint = "https://",
                enabled = !working,
                showClearButton = true,
                keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Uri),
            )
            DialogTextField(
                value = token,
                onValueChange = { token = it },
                title = Strings.setupMcpTokenOptional(),
                hint = Strings.setupMcpTokenHint(),
                enabled = !working,
                password = true,
            )
        }
        error?.let { SmallNote(it, error = true) }
    }
}

@Composable
private fun ServerTypeTabs(type: String, enabled: Boolean, onSelect: (String) -> Unit) {
    val types = listOf("http" to "HTTP", "sse" to "SSE", "stdio" to Strings.setupMcpTypeCommand())
    SegmentedTabs(
        tabs = types.map { it.second },
        selectedIndex = types.indexOfFirst { it.first == type }.coerceAtLeast(0),
        onSelect = { index -> types.getOrNull(index)?.let { onSelect(it.first) } },
        modifier = Modifier.fillMaxWidth(),
        enabled = enabled,
    )
}

private fun draftProblem(type: String, name: String, command: String): String? =
    when {
        name.isBlank() -> Strings.setupMcpNameMissing()
        type == "stdio" && command.isBlank() -> Strings.setupMcpCommandMissing()
        else -> null
    }

@Composable
private fun McpServerDetail(
    backend: String,
    harness: String,
    server: McpServer,
    state: McpState?,
    onBack: () -> Unit,
    onChanged: () -> Unit,
    onRemoved: () -> Unit,
) {
    val client = rememberConfigClient(backend, harness)
    val scope = rememberCoroutineScope()
    val cwd = LocalDeviceSettings.current.defaultCwd(backend)
    val tools = rememberMcpTools(client, server.scope, server.name, server.oauth, cwd)
    var showToken by remember { mutableStateOf(false) }
    var token by remember { mutableStateOf("") }
    var confirmDelete by remember { mutableStateOf(false) }
    var working by remember { mutableStateOf(false) }
    var notice by remember { mutableStateOf<ConfigNotice?>(null) }
    var auth by remember(server) { mutableStateOf(server.bearer to server.authHeader) }
    val tokenEditable = server.type != "stdio" && server.scope in setOf("user", "local")

    fun saveToken() {
        showToken = false
        working = true
        val value = token
        token = ""
        scope.runConfig({ client.setMcpToken(server, cwd, value) }) { result ->
            working = false
            result
                .onSuccess {
                    auth = value.isNotBlank() to value.isNotBlank()
                    onChanged()
                    tools.load()
                }
                .onFailure {
                    notice = ConfigNotice(Strings.setupClaudeChangeFailed(), it.problem())
                }
        }
    }

    fun remove() {
        confirmDelete = false
        working = true
        scope.runConfig({ client.removeMcp(server, cwd) }) { result ->
            working = false
            result
                .onSuccess { onRemoved() }
                .onFailure {
                    notice = ConfigNotice(Strings.setupClaudeDeleteFailed(), it.problem())
                }
        }
    }

    MiuixPage(
        title = server.name,
        onBack = onBack,
        actions = { RefreshToolsButton(tools) },
        dialogs = {
            ConfigNoticeDialog(notice) { notice = null }
            ConfirmDialog(
                show = showToken,
                title = Strings.setupMcpAuth(),
                summary = Strings.setupMcpAuthSummary(),
                confirmText = Strings.setupClaudeSave(),
                onConfirm = ::saveToken,
                onDismissRequest = {
                    token = ""
                    showToken = false
                },
            ) {
                DialogTextField(
                    value = token,
                    onValueChange = { token = it },
                    hint = "Bearer Token",
                    password = true,
                )
            }
            ConfirmDialog(
                show = confirmDelete,
                title = Strings.setupMcpDelete(),
                summary = Strings.setupMcpDeleteSummary(server.name),
                confirmText = Strings.setupClaudeDelete(),
                destructive = true,
                onConfirm = ::remove,
                onDismissRequest = { confirmDelete = false },
            )
        },
    ) {
        item(key = "server") {
            ServerInfoGroup(
                command = Harnesses.desc(harness).command,
                server = server,
                state = state,
                auth = auth,
                tokenEditable = tokenEditable,
                working = working,
                onEditToken = {
                    token = ""
                    showToken = true
                },
            )
        }
        item(key = "tools") {
            McpToolsGroup(tools, server.oauth) { tool ->
                BasicComponent(
                    title = tool.name,
                    summary = tool.description.trim().ifBlank { null },
                )
            }
        }
        item(key = "delete") {
            PreferenceGroup {
                item {
                    DangerRow(Strings.setupMcpDelete(), enabled = !working) { confirmDelete = true }
                }
            }
        }
    }
}

@Composable
private fun ServerInfoGroup(
    command: String,
    server: McpServer,
    state: McpState?,
    auth: Pair<Boolean, Boolean>,
    tokenEditable: Boolean,
    working: Boolean,
    onEditToken: () -> Unit,
) {
    PreferenceGroup(title = Strings.setupMcpServer()) {
        item {
            ValueRow(
                Strings.setupStatus(),
                stateLabel(state),
                summary = state?.issue?.ifBlank { null },
                color = stateColor(state),
            )
        }
        item { ValueRow(Strings.setupMcpScope(), scopeLabel(server.scope)) }
        item { ValueRow(Strings.setupMcpType(), typeLabel(server.type)) }
        if (server.type == "stdio") {
            stdioRows(server)
        } else {
            remoteRows(command, server, auth, tokenEditable, working, onEditToken)
        }
    }
}

private fun PreferenceGroupScope.stdioRows(server: McpServer) {
    item { BasicComponent(title = Strings.setupMcpTypeCommand(), summary = server.target()) }
    if (server.envKeys.isNotEmpty()) {
        item {
            ValueRow(
                Strings.setupMcpEnvKeys(),
                Strings.setupMcpValuesHidden(),
                summary = server.envKeys.joinToString(Strings.setupListSeparator()),
            )
        }
    }
}

private fun PreferenceGroupScope.remoteRows(
    command: String,
    server: McpServer,
    auth: Pair<Boolean, Boolean>,
    tokenEditable: Boolean,
    working: Boolean,
    onEditToken: () -> Unit,
) {
    item { BasicComponent(title = Strings.setupMcpAddress(), summary = server.url) }
    if (server.headerKeys.isNotEmpty()) {
        item {
            ValueRow(
                Strings.setupMcpHeaders(),
                Strings.setupMcpValuesHidden(),
                summary = server.headerKeys.joinToString(Strings.setupListSeparator()),
            )
        }
    }
    item {
        BasicComponent(
            title = Strings.setupMcpAuth(),
            summary =
                authSummary(command, auth, server.oauth).let {
                    if (tokenEditable) it else Strings.setupMcpAuthInProject(it)
                },
            enabled = tokenEditable && !working,
            onClick = if (tokenEditable) onEditToken else null,
        )
    }
}

private fun authSummary(command: String, auth: Pair<Boolean, Boolean>, oauth: Boolean): String =
    when {
        auth.first -> "Bearer Token"
        auth.second -> Strings.setupMcpAuthHeader()
        oauth -> Strings.setupMcpAuthOauth(command)
        else -> Strings.setupMcpStateUnconfigured()
    }

@Stable
internal class McpTools(
    private val scope: CoroutineScope,
    private val fetch: () -> List<McpTool>,
) {
    /** 取到的清单；还没取过时为 null。 */
    var tools by mutableStateOf<List<McpTool>?>(null)
        private set

    var loading by mutableStateOf(false)
        private set

    var error by mutableStateOf<String?>(null)
        private set

    fun load() {
        loading = true
        error = null
        scope.runConfig(fetch) { result ->
            loading = false
            result.onSuccess { tools = it }.onFailure { error = it.problem() }
        }
    }
}

@Composable
internal fun rememberMcpTools(
    client: ClaudeConfigCore,
    serverScope: String,
    name: String,
    oauth: Boolean,
    cwd: String,
): McpTools {
    val scope = rememberCoroutineScope()
    val tools =
        remember(client, serverScope, name, cwd) {
            McpTools(scope) { client.mcpTools(serverScope, name, cwd) }
        }
    LaunchedEffect(tools) { if (serverScope != "project" && !oauth) tools.load() }
    return tools
}

@Composable
internal fun RefreshToolsButton(tools: McpTools) {
    if (tools.tools == null || tools.error != null) return
    IconActionButton(
        MiuixSymbolIcons.Refresh,
        Strings.setupMcpRefreshTools(),
        enabled = !tools.loading,
        onClick = tools::load,
    )
}

@Composable
internal fun McpToolsGroup(
    tools: McpTools,
    oauth: Boolean,
    footer: String? = null,
    row: @Composable (McpTool) -> Unit,
) {
    val list = tools.tools
    PreferenceGroup(
        title = list?.let { Strings.setupClaudeToolsCount(it.size) } ?: Strings.setupClaudeTools(),
        footer = footer,
    ) {
        val error = tools.error
        when {
            tools.loading -> item { LoadingRow(Strings.setupClaudeConnecting()) }
            error != null ->
                item {
                    ErrorRow(
                        Strings.setupClaudeToolsError(),
                        summary = error,
                        onRetry = tools::load,
                    )
                }
            list == null ->
                item {
                    ActionRow(
                        title = Strings.setupClaudeListTools(),
                        summary =
                            if (oauth) Strings.setupClaudeListToolsOauth()
                            else Strings.setupClaudeListToolsHint(),
                        enabled = !oauth,
                        onClick = tools::load,
                    )
                }
            list.isEmpty() -> item { EmptyRow(Strings.setupClaudeNoTools()) }
            else -> list.forEach { tool -> item(key = tool.name) { row(tool) } }
        }
    }
}
