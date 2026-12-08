package com.dzshzx.zeta.ui.chat

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.padding
import androidx.compose.runtime.Composable
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalClipboardManager
import androidx.compose.ui.platform.LocalUriHandler
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.conv.McpServer
import com.dzshzx.zeta.core.conv.McpServerStatus
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.BackHandler
import com.dzshzx.zeta.ui.components.StatusDot
import com.dzshzx.zeta.ui.components.StatusTone
import com.dzshzx.zeta.ui.components.miuix.ActionPill
import com.dzshzx.zeta.ui.components.miuix.ButtonBar
import com.dzshzx.zeta.ui.components.miuix.ButtonBarAction
import com.dzshzx.zeta.ui.components.miuix.ButtonRole
import com.dzshzx.zeta.ui.components.miuix.DialogTextField
import com.dzshzx.zeta.ui.components.miuix.GlassSectionCard
import com.dzshzx.zeta.ui.components.miuix.IconActionButton
import com.dzshzx.zeta.ui.components.miuix.LoadingPlaceholder
import com.dzshzx.zeta.ui.components.miuix.LoadingSpinner
import com.dzshzx.zeta.ui.components.miuix.LongPressMenu
import com.dzshzx.zeta.ui.components.miuix.MenuEntry
import com.dzshzx.zeta.ui.components.miuix.MenuItem
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.PageBottomSheet
import com.dzshzx.zeta.ui.components.miuix.SmallNote
import kotlinx.coroutines.launch
import top.yukonga.miuix.kmp.basic.BasicComponent
import top.yukonga.miuix.kmp.basic.Switch
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

/**
 * 聊天页「更多」里的 MCP 服务器面板（只在 Claude Code 对话里有）：列出这个对话的进程连着的服务器，开关、重连、登录、退出登录， 只对这个进程生效。打开时取一次状态；点「登录」后
 * 面板里换成登录视图（[McpLoginBody]），不另开页。
 */
@Composable
fun McpSheet(show: Boolean, state: McpPanelState, onDismissRequest: () -> Unit) {
    val scope = rememberCoroutineScope()
    val uris = LocalUriHandler.current
    LaunchedEffect(show) {
        if (show) scope.launch { state.refresh() } else state.closeLogin()
    }
    val login = state.login
    val draftState = remember(login?.name, login?.authUrl) { mutableStateOf("") }
    PageBottomSheet(
        show = show,
        onDismissRequest = onDismissRequest,
        title = login?.let { Strings.chatMcpLoginTitle(it.name) } ?: Strings.chatMcpServers(),
        startAction =
            login?.let {
                {
                    IconActionButton(
                        MiuixSymbolIcons.ChevronBackward,
                        Strings.commonBack(),
                        onClick = state::closeLogin,
                    )
                }
            },
        endAction =
            if (login == null) {
                {
                    IconActionButton(
                        MiuixSymbolIcons.Refresh,
                        Strings.chatMcpRefresh(),
                        enabled = !state.loading,
                    ) {
                        scope.launch { state.refresh() }
                    }
                }
            } else {
                null
            },
        bottomBar =
            login?.let { view ->
                {
                    McpLoginBottomBar(
                        view = view,
                        draftState = draftState,
                        onOpen = { openUrl(uris, view.authUrl) },
                        onSubmit = { scope.launch { state.submitCallback(draftState.value) } },
                        onRefresh = { scope.launch { state.finishLogin() } },
                    )
                }
            },
    ) {
        // 登录子视图里系统返回先退回服务器列表，与左上角返回钮一致；列表态不拦截，交由弹层本身关闭。
        BackHandler(enabled = show && login != null, onBack = state::closeLogin)
        if (login != null)
            McpLoginBody(
                view = login,
                draftState = draftState,
                onOpen = { openUrl(uris, login.authUrl) },
            )
        else {
            val callbacks =
                remember(state, scope, uris) {
                    McpRowCallbacks(
                        onToggle = { name, on -> scope.launch { state.toggle(name, on) } },
                        onReconnect = { scope.launch { state.reconnect(it) } },
                        onLogout = { scope.launch { state.logout(it) } },
                        onLogin = { name ->
                            scope.launch {
                                state.startLogin(name)?.let { openUrl(uris, it) }
                            }
                        },
                    )
                }
            McpListBody(state = state, callbacks = callbacks)
        }
    }
}

/** 列表视图：说明、出错原因、用户配置的服务器一组、Zeta 挂的一组。 */
@Composable
private fun McpListBody(state: McpPanelState, callbacks: McpRowCallbacks) {
    Note(Strings.chatMcpHint())
    state.error?.let { Note(it, error = true) }
    val servers = state.servers
    when {
        servers == null && state.loading -> LoadingPlaceholder(text = Strings.chatMcpLoading())
        servers?.isEmpty() == true -> Note(Strings.chatMcpEmpty())
    }
    listOf(state.configured, state.builtin)
        .filter { it.isNotEmpty() }
        .forEach { group ->
            GlassSectionCard {
                group.forEach { server ->
                    McpServerRow(
                        server = server,
                        busy = server.name in state.busy,
                        error = state.rowErrors[server.name],
                        callbacks = callbacks,
                    )
                }
            }
        }
}

/** 一行上的操作交给面板。 */
@Immutable
private class McpRowCallbacks(
    val onToggle: (String, Boolean) -> Unit,
    val onReconnect: (String) -> Unit,
    val onLogout: (String) -> Unit,
    val onLogin: (String) -> Unit,
)

/** 一台服务器：状态点、名字、核心给的一行小字，右侧照核心给的一个操作；在等结果或正在连接时换成转圈。能退出登录的长按可退出登录。 */
@Composable
private fun McpServerRow(
    server: McpServer,
    busy: Boolean,
    error: String?,
    callbacks: McpRowCallbacks,
) {
    val colors = MiuixTheme.colorScheme
    val logout =
        if (server.canLogout && !busy)
            listOf(
                MenuEntry(
                    listOf(
                        MenuItem(
                            Strings.chatMcpLogout(),
                            onClick = { callbacks.onLogout(server.name) },
                            alert = true,
                        ),
                    ),
                ),
            )
        else emptyList()
    val loading = busy || server.status == McpServerStatus.Pending
    val toggleClick: (() -> Unit)? =
        if (!loading && server.rowAction() == McpRowAction.Switch) {
            { callbacks.onToggle(server.name, server.status != McpServerStatus.Connected) }
        } else null
    // Miuix 标准行：名字是标题，核心给的一行是说明（连不上的原因也在这里，出错由红色圆点表示）；刚才的操作失败时在说明下面加一行出错的小字
    LongPressMenu(entries = logout) {
        BasicComponent(
            onClick = toggleClick,
            startAction = { StatusDot(statusTone(server.status)) },
            endActions = {
                // 在等操作结果、或服务器自己正在连接时转圈，和全应用的读取中行一样
                if (loading) LoadingSpinner() else RowAction(server, callbacks)
            },
        ) {
            Text(
                text = server.name,
                style = MiuixTheme.textStyles.body1,
                color = colors.onBackground,
            )
            Text(
                text = server.summary,
                style = MiuixTheme.textStyles.body2,
                color = colors.onSurfaceVariantSummary,
            )
            error?.let { SmallNote(it, Modifier.padding(top = 2.dp), error = true) }
        }
    }
}

@Composable
private fun RowAction(server: McpServer, callbacks: McpRowCallbacks) {
    when (server.rowAction()) {
        McpRowAction.Switch ->
            Switch(
                checked = server.status == McpServerStatus.Connected,
                onCheckedChange = { callbacks.onToggle(server.name, it) },
            )
        McpRowAction.Login ->
            ActionPill(Strings.chatMcpLogin(), { callbacks.onLogin(server.name) }, primary = true)
        McpRowAction.Reconnect ->
            ActionPill(Strings.chatMcpReconnect(), { callbacks.onReconnect(server.name) })
        McpRowAction.None -> Unit
    }
}

/** 状态点的语义：已连接成功、需要登录警告、出错、连接中进行中，已关闭和别的算停用。 */
private fun statusTone(status: McpServerStatus): StatusTone =
    when (status) {
        McpServerStatus.Connected -> StatusTone.Success
        McpServerStatus.NeedsAuth -> StatusTone.Warning
        McpServerStatus.Failed -> StatusTone.Error
        McpServerStatus.Pending -> StatusTone.Running
        else -> StatusTone.Disabled
    }

/**
 * 登录视图：浏览器已经打开登录页（[McpPanelState.startLogin] 之后）。要粘回网址的说三步、给「再次打开」「复制网址」和输入框； 不用粘贴的（claude.ai
 * 连接器）只说做完回来点刷新。
 */
@Composable
private fun McpLoginBottomBar(
    view: McpLoginView,
    draftState: androidx.compose.runtime.State<String>,
    onOpen: () -> Unit,
    onSubmit: () -> Unit,
    onRefresh: () -> Unit,
) {
    if (view.callbackExpected) {
        ButtonBar(
            ButtonBarAction(
                Strings.chatMcpLoginSubmit(),
                enabled = draftState.value.isNotBlank(),
                role = ButtonRole.Primary,
                busy = view.submitting,
                onClick = onSubmit,
            ),
        )
    } else {
        ButtonBar(
            ButtonBarAction(Strings.chatMcpLoginReopen(), onClick = onOpen),
            ButtonBarAction(
                Strings.chatMcpRefresh(),
                role = ButtonRole.Primary,
                onClick = onRefresh,
            ),
        )
    }
}

@Composable
private fun McpLoginBody(
    view: McpLoginView,
    draftState: androidx.compose.runtime.MutableState<String>,
    onOpen: () -> Unit,
) {
    GlassSectionCard(
        insideMargin =
            androidx.compose.foundation.layout.PaddingValues(horizontal = 16.dp, vertical = 14.dp),
    ) {
        Column(verticalArrangement = Arrangement.spacedBy(12.dp)) {
            if (view.callbackExpected) CallbackLogin(view, draftState, onOpen)
            else {
                Text(
                    Strings.chatMcpLoginNoCallback(),
                    style = MiuixTheme.textStyles.body2,
                    color = MiuixTheme.colorScheme.onSurface,
                )
            }
        }
    }
}

/** 要粘回网址的登录：三步说明、两个次按钮、输入框和出错原因（「提交」在面板固定底栏）。 */
@Composable
private fun CallbackLogin(
    view: McpLoginView,
    draftState: androidx.compose.runtime.MutableState<String>,
    onOpen: () -> Unit,
) {
    @Suppress("DEPRECATION") val clipboard = LocalClipboardManager.current
    Steps(
        listOf(
            Strings.chatMcpLoginStep1(),
            Strings.chatMcpLoginStep2(),
            Strings.chatMcpLoginStep3(),
        ),
    )
    ButtonBar(
        ButtonBarAction(Strings.chatMcpLoginReopen(), onClick = onOpen),
        ButtonBarAction(Strings.chatMcpLoginCopy()) {
            clipboard.setText(AnnotatedString(view.authUrl))
        },
    )
    DialogTextField(
        value = draftState.value,
        // 一整段网址：显示时可以折行，回车不换行
        onValueChange = { draftState.value = it.replace("\n", "") },
        hint = Strings.chatMcpLoginPaste(),
        enabled = !view.submitting,
        singleLine = false,
        maxLines = 4,
        showClearButton = true,
    )
    view.error?.let { SmallNote(it, error = true) }
}

/** 编号的几步说明（字和不用粘贴时的那一句说明一样）：编号单占一列，一步折成几行时后面的行和第一行的字对齐（悬挂缩进）。 */
@Composable
private fun Steps(lines: List<String>) {
    val style = MiuixTheme.textStyles.body2
    val color = MiuixTheme.colorScheme.onSurface
    Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
        lines.forEachIndexed { index, line ->
            Row {
                Text(
                    "${index + 1}. ",
                    style = style,
                    color = color,
                    modifier = Modifier.alignByBaseline(),
                )
                Text(
                    line,
                    style = style,
                    color = color,
                    modifier = Modifier.weight(1f).alignByBaseline(),
                )
            }
        }
    }
}

/** 卡片外面的一段说明：左右留白和卡片里 Miuix 标准行的内边距（16dp）一样，左缘和各行的行首圆点对齐。 */
@Composable
private fun Note(text: String, error: Boolean = false) {
    SmallNote(text, Modifier.padding(horizontal = 16.dp), error = error)
}
