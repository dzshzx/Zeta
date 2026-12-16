package com.dzshzx.zeta.ui.chat

import androidx.compose.animation.core.MutableTransitionState
import androidx.compose.foundation.layout.BoxScope
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.WindowInsetsSides
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.key
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.ui.Modifier
import androidx.compose.ui.layout.Layout
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.Conversation
import com.dzshzx.zeta.core.CwdProblem
import com.dzshzx.zeta.core.RemoteHosts
import com.dzshzx.zeta.core.hub.RemoteDirPickerMode
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.FloatingOverlayVisibility
import com.dzshzx.zeta.ui.components.LocalAccounts
import com.dzshzx.zeta.ui.components.LocalConversations
import com.dzshzx.zeta.ui.components.LocalDeviceSettings
import com.dzshzx.zeta.ui.components.LocalDrafts
import com.dzshzx.zeta.ui.components.LocalHubBridge
import com.dzshzx.zeta.ui.components.LocalPlatform
import com.dzshzx.zeta.ui.components.SlideInPage
import com.dzshzx.zeta.ui.components.miuix.BottomBarVerticalPadding
import com.dzshzx.zeta.ui.components.miuix.ButtonBar
import com.dzshzx.zeta.ui.components.miuix.ButtonBarAction
import com.dzshzx.zeta.ui.components.miuix.ButtonRole
import com.dzshzx.zeta.ui.components.miuix.CardGroupHorizontalPadding
import com.dzshzx.zeta.ui.components.miuix.ConfirmDialog
import com.dzshzx.zeta.ui.components.miuix.PageMessage
import com.dzshzx.zeta.ui.components.miuix.TextInputDialog
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import com.dzshzx.zeta.ui.components.miuix.barSafeInsets
import com.dzshzx.zeta.ui.components.rememberRetained
import com.dzshzx.zeta.ui.setup.LoginScreen
import com.dzshzx.zeta.ui.setup.RemoteDirPickerScreen
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import top.yukonga.miuix.kmp.basic.Icon

@Composable
internal fun ChatScreenSheets(
    conversation: Conversation,
    paneOpen: Boolean,
    flow: ChatFlowState,
    mcp: McpPanelState,
    mcpAvailable: Boolean,
    usable: Boolean,
    onOpenTasks: (String) -> Unit = {},
    onOpenSwarm: (String) -> Unit = onOpenTasks,
    onOpenAgentTree: (String) -> Unit = onOpenTasks,
    onOpenWorkflow: (String, String) -> Unit = { key, _ -> onOpenTasks(key) },
    onOpenSubagent: (String, String) -> Unit = { _, _ -> },
    onOpenTask: (String, String) -> Unit = { key, _ -> onOpenTasks(key) },
) {
    val conversations = LocalConversations.current
    val visible =
        flow.visibleOverlay(
            usable = usable,
            hasItems = conversation.hasItems,
            mcpAvailable = mcpAvailable,
            paneOpen = paneOpen,
            pending = conversation.pending,
        )
    LaunchedEffect(conversation.hasItems) {
        if (conversation.hasItems) flow.dismissIf<ChatOverlay.LocalCwd>()
    }
    key(conversation) {
        val drafts = LocalDrafts.current.of(conversation).questionDrafts
        PromptSheet(
            prompt = conversation.pending.takeUnless { paneOpen },
            questionDrafts = drafts,
            onReply = { request, reply ->
                if (request.asyncQuestion)
                    drafts.submit(request) { done -> conversation.reply(request, reply, done) }
                else conversation.reply(request, reply)
            },
            onElicit = conversation::answerElicitation,
            harness = conversation.harness,
            minimized = flow.isPromptMinimized(conversation.pending),
            onMinimize = { conversation.pending?.let(flow::minimizePrompt) },
            onReplyPeerHold = conversation::replyPeerHold,
        )
    }
    val endConfirm = visible as? ChatOverlay.EndConfirm
    val shownConfirm = rememberRetained(endConfirm?.confirm)
    ConfirmDialog(
        show = endConfirm != null,
        title = shownConfirm?.title,
        summary = shownConfirm?.summary,
        confirmText = shownConfirm?.button.orEmpty(),
        destructive = true,
        onConfirm = {
            flow.dismissIf<ChatOverlay.EndConfirm>()
            if (conversations.current === conversation) conversations.endCurrent(confirmed = true)
        },
        onDismissRequest = { flow.dismissIf<ChatOverlay.EndConfirm>() },
    )
    McpSheet(
        show = visible is ChatOverlay.McpPanel,
        state = mcp,
        onDismissRequest = { flow.dismissIf<ChatOverlay.McpPanel>() },
    )
    val statusSheet = visible as? ChatOverlay.StatusSheet
    ComposerStatusSheet(
        show = statusSheet != null,
        initialTab = statusSheet?.initialTab ?: StatusSheetTab.Todos,
        conversation = conversation,
        onOpen = { target ->
            val key = conversation.key
            if (target != SheetTarget.ScreenViewer && target !is SheetTarget.Subagent)
                flow.dismissIf<ChatOverlay.StatusSheet>()
            when (target) {
                is SheetTarget.Subagent -> onOpenSubagent(key, target.id)
                is SheetTarget.Task -> onOpenTask(key, target.id)
                SheetTarget.AgentTreeBoard -> onOpenAgentTree(key)
                SheetTarget.SwarmBoard -> onOpenSwarm(key)
                is SheetTarget.Workflow -> onOpenWorkflow(key, target.run)
                SheetTarget.TasksPanel -> onOpenTasks(key)
                SheetTarget.ScreenViewer -> flow.openAgentDisplayViewer()
            }
        },
        onDismissRequest = { flow.dismissIf<ChatOverlay.StatusSheet>() },
    )
    val phoneTools = conversation.phoneTools
    if (visible is ChatOverlay.AgentDisplayViewer && phoneTools != null) {
        AgentDisplayViewer(phoneTools) { flow.dismissIf<ChatOverlay.AgentDisplayViewer>() }
    }
    ConversationLaunchDialog(
        conversation = conversation,
        open = visible is ChatOverlay.LaunchOptions,
        available = usable,
        onDismiss = { flow.dismissIf<ChatOverlay.LaunchOptions>() },
    )
    val localCwd = visible as? ChatOverlay.LocalCwd
    val retainedCwdDraft = rememberRetained(localCwd?.draft) ?: ""
    key(conversation) {
        CwdEditDialog(
            backend = conversation.backend,
            show = localCwd != null,
            cwd = conversation.cwd,
            draft = localCwd?.draft ?: retainedCwdDraft,
            onDraftChange = flow::updateLocalCwdDraft,
            onDismiss = { flow.dismissIf<ChatOverlay.LocalCwd>() },
            onChangeCwd = { path ->
                flow.dismissIf<ChatOverlay.LocalCwd>()
                conversations.startNew(path)
            },
        )
    }
}

@Composable
internal fun ChatReloginOverlay(
    conversation: Conversation,
    flow: ChatFlowState,
    state: MutableTransitionState<Boolean>,
) {
    state.targetState = flow.overlay is ChatOverlay.Relogin
    val accounts = LocalAccounts.current
    val dismiss = { flow.dismissIf<ChatOverlay.Relogin>() }
    val leave = {
        accounts.accounts(conversation.backend, conversation.harness).login.cancel()
        dismiss()
    }
    SlideInPage(state, onBack = leave) {
        LoginScreen(
            backend = conversation.backend,
            harness = conversation.harness,
            onBack = dismiss,
        )
    }
}

@Composable
internal fun ChatRemoteDirPickerOverlay(
    conversation: Conversation,
    flow: ChatFlowState,
    state: MutableTransitionState<Boolean>,
) {
    val conversations = LocalConversations.current
    val picker = flow.overlay as? ChatOverlay.RemoteDirPicker
    val visible = picker != null
    state.targetState = visible
    val dismiss = { flow.dismissIf<ChatOverlay.RemoteDirPicker>() }
    SlideInPage(state, onBack = dismiss) {
        RemoteDirPickerScreen(
            backend = conversation.backend,
            mode = RemoteDirPickerMode.NewChat,
            initialPath = conversation.cwd,
            openKey = picker?.openKey ?: flow.remoteCwdOpenKey,
            active = visible,
            onSelected = { picked ->
                dismiss()
                conversations.startNew(picked)
            },
            onBack = dismiss,
        )
    }
}

@Composable
internal fun BoxScope.BackToBottomOverlay(
    usable: Boolean,
    state: BackToBottomOverlayState,
    topClearance: Dp = 0.dp,
) {
    Layout(
        modifier =
            Modifier.fillMaxSize()
                .windowInsetsPadding(barSafeInsets().only(WindowInsetsSides.Horizontal))
                .padding(end = CardGroupHorizontalPadding, bottom = BottomBarVerticalPadding),
        content = {
            BackToBottomButton(visible = usable && state.visible, onClick = state.onClick)
        },
    ) { measurables, constraints ->
        val width = constraints.maxWidth
        val height = constraints.maxHeight
        val placeable =
            measurables.firstOrNull()?.measure(constraints.copy(minWidth = 0, minHeight = 0))
        val minY = topClearance.roundToPx().coerceAtLeast(0)
        layout(width, height) {
            if (placeable != null) {
                val rawY = height - placeable.height - state.anchorBottomBarHeightPx
                val y = rawY.coerceAtLeast(minY)
                placeable.placeRelative(width - placeable.width, y)
            }
        }
    }
}

@Composable
internal fun BackToBottomButton(
    visible: Boolean,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
) {
    FloatingOverlayVisibility(
        visible = visible,
        modifier = modifier,
        label = "back-to-bottom",
    ) {
        BarButton(description = Strings.chatScrollToBottom(), onClick = onClick) {
            Icon(imageVector = ZetaIcons.ArrowDown, contentDescription = null)
        }
    }
}

@Composable
internal fun DisconnectedMessage(backend: String, padding: PaddingValues) {
    val deviceSettings = LocalDeviceSettings.current
    PageMessage(
        modifier = Modifier.padding(padding),
        title = Strings.chatDisconnectedTitle(deviceSettings.backendName(backend)),
        message = Strings.chatDisconnectedBody(RemoteHosts.OFF_NOTE),
    ) {
        ButtonBar(
            ButtonBarAction(Strings.chatConnect(), role = ButtonRole.Primary) {
                deviceSettings.setConnected(backend, true)
            },
        )
    }
}

@Composable
private fun CwdEditDialog(
    backend: String,
    show: Boolean,
    cwd: String,
    draft: String,
    onDraftChange: (String) -> Unit,
    onDismiss: () -> Unit,
    onChangeCwd: (String) -> Unit,
) {
    val deviceSettings = LocalDeviceSettings.current
    val bridge = LocalHubBridge.current
    val platform = LocalPlatform.current
    val scope = rememberCoroutineScope()
    TextInputDialog(
        show = show,
        title = Strings.chatCwdTitle(),
        summary = Strings.chatCwdLocal(),
        value = draft,
        onValueChange = onDraftChange,
        label = "/workspace",
        confirmText = Strings.chatOk(),
        confirmEnabled = draft.trim().startsWith("/"),
        onConfirm = {
            val path = draft.trim()
            scope.launch {
                val problem =
                    withContext(Dispatchers.IO) {
                        CwdProblem.check(deviceSettings, bridge, backend, path)
                    }
                if (problem == null) {
                    if (path != cwd) onChangeCwd(path) else onDismiss()
                } else platform.toast(problem, long = true)
            }
        },
        onDismissRequest = onDismiss,
    )
}
