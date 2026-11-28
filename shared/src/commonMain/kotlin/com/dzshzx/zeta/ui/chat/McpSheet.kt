package com.dzshzx.zeta.ui.chat

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalClipboardManager
import androidx.compose.ui.platform.LocalUriHandler
import androidx.compose.ui.platform.UriHandler
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.conv.McpServer
import com.dzshzx.zeta.core.conv.McpServerStatus
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.StatusWarning
import com.dzshzx.zeta.ui.components.miuix.CompactButton
import com.dzshzx.zeta.ui.components.miuix.LocalInGlassTopBar
import com.dzshzx.zeta.ui.components.miuix.LocalPageBackdrop
import com.dzshzx.zeta.ui.components.miuix.LongPressMenu
import com.dzshzx.zeta.ui.components.miuix.MenuEntry
import com.dzshzx.zeta.ui.components.miuix.MenuItem
import com.dzshzx.zeta.ui.components.miuix.TextField
import com.dzshzx.zeta.ui.components.miuix.TopBarTextButton
import com.dzshzx.zeta.ui.components.success
import kotlinx.coroutines.launch
import top.yukonga.miuix.kmp.basic.InfiniteProgressIndicator
import top.yukonga.miuix.kmp.basic.Switch
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.glass.GlassBottomSheet
import top.yukonga.miuix.kmp.glass.GlassCard
import top.yukonga.miuix.kmp.glass.GlassDialogButton
import top.yukonga.miuix.kmp.glass.GlassDialogButtonRole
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
        if (show) state.refresh() else state.closeLogin()
    }
    val login = state.login
    GlassBottomSheet(
        show = show,
        onDismissRequest = onDismissRequest,
        backdrop = LocalPageBackdrop.current,
        title = login?.let { Strings.chatMcpLoginTitle(it.name) } ?: Strings.chatMcpServers(),
        endAction = {
            CompositionLocalProvider(LocalInGlassTopBar provides true) {
                if (login != null) TopBarTextButton(Strings.commonCancel(), state::closeLogin)
                else
                    TopBarTextButton(
                        Strings.chatMcpRefresh(),
                        { scope.launch { state.refresh() } },
                        enabled = !state.loading,
                    )
            }
        },
    ) { padding ->
        Column(
            modifier =
                Modifier.fillMaxWidth()
                    .verticalScroll(rememberScrollState())
                    .padding(padding)
                    .navigationBarsPadding()
                    .padding(bottom = 16.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            if (login != null)
                McpLoginBody(
                    view = login,
                    onOpen = { openUrl(uris, login.authUrl) },
                    onSubmit = { url -> scope.launch { state.submitCallback(url) } },
                    onRefresh = { scope.launch { state.finishLogin() } },
                )
            else
                McpListBody(
                    state = state,
                    onToggle = { name, on -> scope.launch { state.toggle(name, on) } },
                    onReconnect = { scope.launch { state.reconnect(it) } },
                    onLogout = { scope.launch { state.logout(it) } },
                    onLogin = { name ->
                        scope.launch { state.startLogin(name)?.let { openUrl(uris, it) } }
                    },
                )
        }
    }
}

/** 列表视图：说明、出错原因、用户配置的服务器一组、Zeta 挂的一组。 */
@Composable
private fun McpListBody(
    state: McpPanelState,
    onToggle: (String, Boolean) -> Unit,
    onReconnect: (String) -> Unit,
    onLogout: (String) -> Unit,
    onLogin: (String) -> Unit,
) {
    val colors = MiuixTheme.colorScheme
    Note(Strings.chatMcpHint())
    state.error?.let { Note(it, colors.error) }
    val servers = state.servers
    when {
        servers == null && state.loading -> LoadingLine()
        servers?.isEmpty() == true -> Note(Strings.chatMcpEmpty())
    }
    val rowActions =
        McpRowCallbacks(
            onToggle = onToggle,
            onReconnect = onReconnect,
            onLogout = onLogout,
            onLogin = onLogin,
        )
    listOf(state.configured, state.providedByZeta)
        .filter { it.isNotEmpty() }
        .forEach { group ->
            GlassCard(modifier = Modifier.fillMaxWidth()) {
                group.forEach { server ->
                    McpServerRow(
                        server = server,
                        busy = server.name in state.busy,
                        error = state.rowErrors[server.name],
                        callbacks = rowActions,
                    )
                }
            }
        }
}

/** 一行上的操作交给面板。 */
private class McpRowCallbacks(
    val onToggle: (String, Boolean) -> Unit,
    val onReconnect: (String) -> Unit,
    val onLogout: (String) -> Unit,
    val onLogin: (String) -> Unit,
)

/** 一台服务器：状态点、名字、一行小字，右侧按状态一个操作；在等结果时换成转圈。连着的远程服务器长按可退出登录。 */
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
    LongPressMenu(entries = logout) {
        Row(
            modifier = Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 12.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Box(Modifier.size(8.dp).background(statusColor(server.status), CircleShape))
            Spacer(Modifier.size(12.dp))
            Column(Modifier.weight(1f)) {
                Text(
                    text = server.name,
                    style = MiuixTheme.textStyles.body1,
                    fontWeight = FontWeight.Medium,
                    color = colors.onSurface,
                )
                Text(
                    text = server.summary(),
                    style = MiuixTheme.textStyles.footnote1,
                    color =
                        if (server.status == McpServerStatus.Failed && !server.providedByZeta)
                            colors.error
                        else colors.onSurfaceVariantSummary,
                )
                error?.let {
                    Text(text = it, style = MiuixTheme.textStyles.footnote1, color = colors.error)
                }
            }
            Spacer(Modifier.size(12.dp))
            if (busy) InfiniteProgressIndicator(size = 20.dp) else RowAction(server, callbacks)
        }
    }
}

@Composable
private fun RowAction(server: McpServer, callbacks: McpRowCallbacks) {
    when (server.rowAction()) {
        McpRowAction.SwitchOn,
        McpRowAction.SwitchOff ->
            Switch(
                checked = server.rowAction() == McpRowAction.SwitchOn,
                onCheckedChange = { callbacks.onToggle(server.name, it) },
            )
        McpRowAction.Login ->
            CompactButton(
                Strings.chatMcpLogin(),
                { callbacks.onLogin(server.name) },
                primary = true,
            )
        McpRowAction.Reconnect ->
            CompactButton(Strings.chatMcpReconnect(), { callbacks.onReconnect(server.name) })
        McpRowAction.None -> Unit
    }
}

/** 状态点：已连接绿、需要登录橙、出错红，已关闭、连接中和别的灰。 */
@Composable
private fun statusColor(status: McpServerStatus): Color {
    val colors = MiuixTheme.colorScheme
    return when (status) {
        McpServerStatus.Connected -> colors.success
        McpServerStatus.NeedsAuth -> StatusWarning
        McpServerStatus.Failed -> colors.error
        else -> colors.disabledOnSecondaryVariant
    }
}

/**
 * 登录视图：浏览器已经打开登录页（[McpPanelState.startLogin] 之后）。要粘回网址的说三步、给「再次打开」「复制网址」和输入框； 不用粘贴的（claude.ai
 * 连接器）只说做完回来点刷新。
 */
@Composable
private fun McpLoginBody(
    view: McpLoginView,
    onOpen: () -> Unit,
    onSubmit: (String) -> Unit,
    onRefresh: () -> Unit,
) {
    GlassCard(modifier = Modifier.fillMaxWidth()) {
        Column(
            Modifier.padding(horizontal = 16.dp, vertical = 14.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            if (view.callbackExpected) CallbackLogin(view, onOpen, onSubmit)
            else {
                Steps(listOf(Strings.chatMcpLoginNoCallback()))
                CompactButton(Strings.chatMcpLoginReopen(), onOpen)
                LoginButton(Strings.chatMcpRefresh(), enabled = true, busy = false, onRefresh)
            }
        }
    }
}

/** 要粘回网址的登录：三步说明、两个次按钮、输入框、出错原因和「提交」。 */
@Composable
private fun CallbackLogin(view: McpLoginView, onOpen: () -> Unit, onSubmit: (String) -> Unit) {
    @Suppress("DEPRECATION") val clipboard = LocalClipboardManager.current
    var draft by remember(view.name, view.authUrl) { mutableStateOf("") }
    Steps(
        listOf(
            Strings.chatMcpLoginStep1(),
            Strings.chatMcpLoginStep2(),
            Strings.chatMcpLoginStep3(),
        ),
    )
    Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
        CompactButton(Strings.chatMcpLoginReopen(), onOpen)
        CompactButton(
            Strings.chatMcpLoginCopy(),
            { clipboard.setText(AnnotatedString(view.authUrl)) },
        )
    }
    TextField(
        value = draft,
        // 一整段网址：显示时可以折行，回车不换行
        onValueChange = { draft = it.replace("\n", "") },
        modifier = Modifier.fillMaxWidth(),
        label = Strings.chatMcpLoginPaste(),
        enabled = !view.submitting,
        maxLines = 4,
    )
    view.error?.let {
        Text(
            text = it,
            style = MiuixTheme.textStyles.footnote1,
            color = MiuixTheme.colorScheme.error,
        )
    }
    LoginButton(
        Strings.chatMcpLoginSubmit(),
        enabled = !view.submitting && draft.isNotBlank(),
        busy = view.submitting,
    ) {
        onSubmit(draft)
    }
}

/** 登录视图底部的主按钮；[busy] 时换成转圈。 */
@Composable
private fun LoginButton(text: String, enabled: Boolean, busy: Boolean, onClick: () -> Unit) {
    GlassDialogButton(
        onClick = onClick,
        modifier = Modifier.fillMaxWidth(),
        enabled = enabled,
        role = GlassDialogButtonRole.Primary,
    ) {
        if (busy) InfiniteProgressIndicator(size = 20.dp)
        else Text(text, style = MiuixTheme.textStyles.button)
    }
}

/** 编号的几步说明；只有一步时不编号。 */
@Composable
private fun Steps(lines: List<String>) {
    Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
        lines.forEachIndexed { index, line ->
            Text(
                text = if (lines.size > 1) "${index + 1}. $line" else line,
                style = MiuixTheme.textStyles.body2,
                color = MiuixTheme.colorScheme.onSurface,
            )
        }
    }
}

/** 面板里的一段小字说明（出错时红色）。 */
@Composable
private fun Note(text: String, color: Color = MiuixTheme.colorScheme.onSurfaceVariantSummary) {
    Text(
        text = text,
        style = MiuixTheme.textStyles.footnote1,
        color = color,
        modifier = Modifier.padding(horizontal = 4.dp),
    )
}

@Composable
private fun LoadingLine() {
    Row(
        modifier = Modifier.fillMaxWidth().padding(vertical = 24.dp),
        horizontalArrangement = Arrangement.Center,
        verticalAlignment = Alignment.CenterVertically,
    ) {
        InfiniteProgressIndicator(size = 20.dp)
        Spacer(Modifier.size(8.dp))
        Text(
            text = Strings.chatMcpLoading(),
            style = MiuixTheme.textStyles.body2,
            color = MiuixTheme.colorScheme.onSurfaceVariantSummary,
        )
    }
}

/** 用浏览器打开登录页；没有能打开的应用时不做什么（还能复制网址自己去开）。 */
private fun openUrl(uris: UriHandler, url: String) {
    runCatching { uris.openUri(url) }
}
