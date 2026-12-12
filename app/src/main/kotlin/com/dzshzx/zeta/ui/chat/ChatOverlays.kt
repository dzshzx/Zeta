package com.dzshzx.zeta.ui.chat

import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.core.MutableTransitionState
import androidx.compose.animation.core.tween
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.scaleIn
import androidx.compose.animation.scaleOut
import androidx.compose.foundation.layout.BoxScope
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.WindowInsetsSides
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.key
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.IntOffset
import com.dzshzx.zeta.core.Conversation
import com.dzshzx.zeta.core.CwdProblem
import com.dzshzx.zeta.core.DeviceSettingsStore
import com.dzshzx.zeta.core.RemoteHosts
import com.dzshzx.zeta.core.hub.RemoteDirPickerMode
import com.dzshzx.zeta.i18n.Strings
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

/** 聊天页顶层弹层（审批、结束确认、MCP 面板、启动项、本机目录编辑）：挂在 PageBlurHost 内以复用页面背景。 */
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
    /** 打开子代理查看页：对话的 key、子代理节点 ID 或 tool_use id。 */
    onOpenSubagent: (String, String) -> Unit = { _, _ -> },
    /** 打开普通后台任务的详情：对话的 key、任务 ID。 */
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
            if (target != SheetTarget.ScreenViewer) flow.dismissIf<ChatOverlay.StatusSheet>()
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
    // 按对话分键：切走对话时取消还在跑的目录检查，免得检查通过后把用户带进以旧对话目录新建的对话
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

/** 对话所在设备的登录页（用量弹窗里「重新登录」打开）：返回时取消没走完的登录，和账号页一样。 */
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

/** 叠在 pageBlurSource 外面的回到底部玻璃圆钮，按底部栏实测高度紧贴其右上方。 */
@Composable
internal fun BoxScope.BackToBottomOverlay(usable: Boolean, state: BackToBottomOverlayState) {
    BackToBottomButton(
        visible = usable && state.visible,
        onClick = state.onClick,
        modifier =
            Modifier.align(Alignment.BottomEnd)
                .windowInsetsPadding(barSafeInsets().only(WindowInsetsSides.Horizontal))
                .padding(end = CardGroupHorizontalPadding, bottom = BottomBarVerticalPadding)
                .offset { IntOffset(0, -state.bottomBarHeightPx) },
    )
}

/** 不贴底时浮在列表底部的“回到底部”按钮：就是一个底栏圆钮（[BarButton]），尺寸、材质、长按说明都和底栏一样。 */
@Composable
internal fun BackToBottomButton(
    visible: Boolean,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
) {
    AnimatedVisibility(
        visible = visible,
        modifier = modifier,
        enter = fadeIn(tween(160)) + scaleIn(tween(180), initialScale = 0.82f),
        exit = fadeOut(tween(100)) + scaleOut(tween(120), targetScale = 0.86f),
    ) {
        BarButton(description = Strings.chatScrollToBottom(), onClick = onClick) {
            Icon(imageVector = ZetaIcons.ArrowDown, contentDescription = null)
        }
    }
}

/** 当前对话所在的远程主机「连接」关着（[DeviceSettingsStore.setConnected]）：说一声，点「连接」马上连回去、接着看这个对话。 */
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
            // 先看那台上进不进得去：进不去就留着对话框让用户改，不然发出消息才知道起不来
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
