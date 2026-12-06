package com.dzshzx.zeta.ui.setup

import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.Stable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.input.KeyboardType
import com.dzshzx.zeta.core.ConversationHub
import com.dzshzx.zeta.core.HarnessDesc
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.claude.ClaudeConfigCore
import com.dzshzx.zeta.core.claude.McpConnector
import com.dzshzx.zeta.core.claude.McpServer
import com.dzshzx.zeta.core.claude.McpState
import com.dzshzx.zeta.core.claude.McpStatus
import com.dzshzx.zeta.core.claude.McpTool
import com.dzshzx.zeta.core.clipLine
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.ListNotice
import com.dzshzx.zeta.ui.components.SlideInPage
import com.dzshzx.zeta.ui.components.StatusTone
import com.dzshzx.zeta.ui.components.miuix.ButtonBar
import com.dzshzx.zeta.ui.components.miuix.ButtonBarAction
import com.dzshzx.zeta.ui.components.miuix.ButtonRole
import com.dzshzx.zeta.ui.components.miuix.ConfirmDialog
import com.dzshzx.zeta.ui.components.miuix.DangerRow
import com.dzshzx.zeta.ui.components.miuix.DialogTextField
import com.dzshzx.zeta.ui.components.miuix.EmptyRow
import com.dzshzx.zeta.ui.components.miuix.ErrorRow
import com.dzshzx.zeta.ui.components.miuix.IconActionButton
import com.dzshzx.zeta.ui.components.miuix.LoadingRow
import com.dzshzx.zeta.ui.components.miuix.MiuixPage
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.PageBottomSheet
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

/** 服务器状态的语义：连上、连不上各一种，部分连上、要登录算警告，连接中算进行中；其余不上色（用设置行值的默认颜色）。 */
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

/** 配置的范围：user 是用户配置，local 是默认工作目录的本地配置（claude mcp add --scope 的叫法）。 */
private fun scopeLabel(scope: String): String =
    when (scope) {
        "user" -> Strings.setupMcpScopeUser()
        "local" -> Strings.setupMcpScopeLocal()
        "project" -> Strings.setupMcpScopeProject()
        else -> scope
    }

private fun McpServer.target(): String =
    if (type == "stdio") (listOf(command) + args).joinToString(" ") else url

/** 列表和详情里显示的状态：被同名服务器盖住的不会被用到，不看健康检查的结果。 */
private fun McpStatus?.of(server: McpServer, failed: Boolean): McpState? {
    val shadowedBy = server.shadowedBy
    return when {
        shadowedBy != null ->
            McpState("shadowed", Strings.setupMcpShadowedBy(scopeLabel(shadowedBy)))
        else ->
            this?.of(server.scope, server.name)
                ?: if (failed || this != null) McpState("unknown", "") else null
    }
}

/** 把一行参数拆开：空白分隔，单双引号里的空白不拆。 */
internal fun splitArgs(line: String): List<String> {
    val result = mutableListOf<String>()
    val current = StringBuilder()
    var quote: Char? = null
    var started = false
    for (c in line) {
        when {
            quote != null && c == quote -> quote = null
            quote != null -> current.append(c)
            c == '"' || c == '\'' -> {
                quote = c
                started = true
            }
            c.isWhitespace() -> {
                if (started || current.isNotEmpty()) result.add(current.toString())
                current.clear()
                started = false
            }
            else -> current.append(c)
        }
    }
    if (started || current.isNotEmpty()) result.add(current.toString())
    return result
}

private val ServerName = Regex("[A-Za-z0-9_-]{1,64}")
private val EnvLine = Regex("([A-Za-z_][A-Za-z0-9_]*)=(.*)")

/**
 * “MCP 服务器”：Claude Code 自己的 MCP 配置，经 `claude mcp` 增删，和终端里 claude mcp 看到的一样。 列出用户配置，加上默认工作目录的本地配置和
 * .mcp.json；新加的放在用户配置里。 状态来自 claude mcp list，它会把命令行启动的服务器都起一遍来检查，所以慢，和读配置分两步。 Zeta 运行时另外塞给 Claude
 * 的手机工具（SDK 类型的 phone 服务器）不在配置里，这里不显示。
 */
@Composable
internal fun ClaudeMcpScreen(
    hub: ConversationHub,
    backend: String,
    onBack: () -> Unit,
    harness: String = Harnesses.DEFAULT,
) {
    val client = rememberConfigClient(hub, backend, harness)
    val scope = rememberCoroutineScope()
    val cwd = hub.defaultCwd(backend)
    val state = rememberConfigState<List<McpServer>>()
    var status by remember { mutableStateOf<McpStatus?>(null) }
    var statusError by remember { mutableStateOf<String?>(null) }
    var showAdd by remember { mutableStateOf(false) }
    var detail by remember { mutableStateOf<McpServer?>(null) }

    // 配置马上就能读出来；健康检查要逐个连接，慢，分两步
    val reload: () -> Unit = {
        state.load(Strings.setupMcpLoadFailed()) { client.mcpServers(cwd) }
        status = null
        statusError = null
        scope.runConfig({ client.mcpStatus(cwd) }) { result ->
            result.onSuccess { status = it }.onFailure { statusError = it.problem() }
        }
    }
    LaunchedEffect(harness) { reload() }

    MiuixPage(
        title = Strings.setupMcpTitle(),
        onBack = onBack,
        actions = {
            // 一次也没读出来时，卡片里的出错行自带重试或去设置，顶栏不放刷新；读不出配置也加不了，不放添加
            if (state.value != null || state.loadError == null) {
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
        // 配置都没读出来时，服务器一组里的出错行已经说了原因，状态检查没成不再另说一遍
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
            hub = hub,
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

/** 「服务器」一组：配置里的每个服务器和它的状态。 */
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
                        // 摘要只放地址或命令；类型和被谁盖住在详情里看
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

/** 列表里一个服务器的摘要：不是用户配置的先写范围，再是截短的地址或命令。 */
private fun serverSummary(server: McpServer): String =
    (if (server.scope != "user") scopeLabel(server.scope) + " · " else "") +
        server.target().clipLine(36)

/** 「<工具> 账号的连接器」一组，只能看：显示名由核心给，在哪管照工具描述的账号网站说（没有时不说）。 */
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

/** 按草稿的类型加一个命令行（stdio）或 HTTP / SSE 服务器。 */
private fun ClaudeConfigCore.addFromDraft(draft: ServerDraft) {
    when (draft.type) {
        "stdio" -> addStdioServer(draft.name, draft.command, draft.args, draft.env)
        else -> addHttpServer(draft.name, draft.type, draft.url, draft.token)
    }
}

private class ServerDraft(
    val type: String,
    val name: String,
    val url: String,
    val token: String,
    val command: String,
    val args: List<String>,
    val env: Map<String, String>,
)

/** 添加服务器：照 Eta 的对话框（名称、地址、可选的 Bearer Token），另加命令行（stdio）这一种。 */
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
        val envLines = env.lines().map { it.trim() }.filter { it.isNotEmpty() }
        error = draftProblem(type, name, url, command, envLines)
        if (error == null) {
            working = true
            val draft =
                ServerDraft(
                    type = type,
                    name = name.trim(),
                    url = url.trim(),
                    token = token.trim(),
                    command = command.trim(),
                    args = splitArgs(args),
                    env =
                        envLines.associate { line ->
                            EnvLine.matchEntire(line)!!.let {
                                it.groupValues[1] to it.groupValues[2]
                            }
                        },
                )
            onAdd(draft) { problem ->
                working = false
                error = problem
            }
        }
    }
    PageBottomSheet(
        show = visible,
        onDismissRequest = { if (!working) onDismiss() },
        title = Strings.setupMcpAdd(),
        allowDismiss = !working,
        bottomBar = {
            ButtonBar(
                ButtonBarAction(
                    Strings.commonCancel(),
                    enabled = !working,
                    onClick = { if (!working) onDismiss() },
                ),
                ButtonBarAction(
                    if (working) Strings.setupMcpAdding() else Strings.setupAdd(),
                    enabled = !working,
                    role = ButtonRole.Primary,
                    onClick = confirm,
                ),
            )
        },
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

/** 服务器类型的分段标签。 */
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

/** 添加服务器时填的内容哪里不对；都对时是 null。 */
private fun draftProblem(
    type: String,
    name: String,
    url: String,
    command: String,
    envLines: List<String>,
): String? =
    when {
        !ServerName.matches(name.trim()) -> Strings.setupMcpNameInvalid()
        type != "stdio" && !Regex("https?://\\S+").matches(url.trim()) ->
            Strings.setupMcpUrlInvalid()
        type == "stdio" && command.isBlank() -> Strings.setupMcpCommandMissing()
        type == "stdio" && envLines.any { !EnvLine.matches(it) } -> Strings.setupMcpEnvInvalid()
        else -> null
    }

/** 一个服务器的详情：配置（秘密都只显示“有没有”）、身份认证、工具清单、删除。 */
@Composable
private fun McpServerDetail(
    hub: ConversationHub,
    backend: String,
    harness: String,
    server: McpServer,
    state: McpState?,
    onBack: () -> Unit,
    onChanged: () -> Unit,
    onRemoved: () -> Unit,
) {
    val client = rememberConfigClient(hub, backend, harness)
    val scope = rememberCoroutineScope()
    val cwd = hub.defaultCwd(backend)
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
                // 经 claude mcp remove 从配置里移除
                item {
                    DangerRow(Strings.setupMcpDelete(), enabled = !working) { confirmDelete = true }
                }
            }
        }
    }
}

/** 详情里的「服务器」一组：状态、范围、类型，再按类型列命令或地址、请求头和身份认证。 */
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
    // 照 Eta：身份认证是“服务器”组里的一行。项目的 .mcp.json 可能来自别人的仓库，不替它改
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

/** [auth] 是（有 Bearer Token，有 Authorization 请求头）。 */
private fun authSummary(command: String, auth: Pair<Boolean, Boolean>, oauth: Boolean): String =
    when {
        auth.first -> "Bearer Token"
        auth.second -> Strings.setupMcpAuthHeader()
        oauth -> Strings.setupMcpAuthOauth(command)
        else -> Strings.setupMcpStateUnconfigured()
    }

/**
 * 一个 MCP 服务器的工具清单：Zeta 自己按 MCP 协议连上去取（[ClaudeConfigCore.mcpTools]），和 Claude Code 连接时看到的一样。 MCP
 * 页的服务器详情和工具权限页的服务器页共用。
 */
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

/**
 * 服务器（[serverScope] 里叫 [name]）的工具清单，进页面就去取；项目里的 .mcp.json 可能来自别人的仓库，要 OAuth 登录的取不到，这两种不自动取，要看时手动点。
 */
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

/** 顶栏上重新取工具清单的按钮。 */
@Composable
internal fun RefreshToolsButton(tools: McpTools) {
    IconActionButton(
        MiuixSymbolIcons.Refresh,
        Strings.setupMcpRefreshTools(),
        enabled = !tools.loading,
        onClick = tools::load,
    )
}

/** 服务器页上的「工具」一组：连接中、出错、还没取（可以手动取）、空的，或者每个工具一行（[row]）。 */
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
                    BasicComponent(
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
