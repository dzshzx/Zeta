package com.dzshzx.zeta.ui.chat

import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.core.MutableTransitionState
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.scaleIn
import androidx.compose.animation.scaleOut
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxScope
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.WindowInsetsSides
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.drawWithContent
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.layout.Layout
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.dzshzx.zeta.core.Conversation
import com.dzshzx.zeta.core.NoticeItem
import com.dzshzx.zeta.core.RemoteHosts
import com.dzshzx.zeta.core.hub.RemoteDirPickerMode
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.FloatingOverlayVisibility
import com.dzshzx.zeta.ui.components.IndicatorPace
import com.dzshzx.zeta.ui.components.LocalAccounts
import com.dzshzx.zeta.ui.components.LocalConversations
import com.dzshzx.zeta.ui.components.LocalDeviceSettings
import com.dzshzx.zeta.ui.components.LocalDrafts
import com.dzshzx.zeta.ui.components.LocalPageLeaving
import com.dzshzx.zeta.ui.components.LocalPageOccluded
import com.dzshzx.zeta.ui.components.SlideInPage
import com.dzshzx.zeta.ui.components.StatusTone
import com.dzshzx.zeta.ui.components.ZetaFontWeight
import com.dzshzx.zeta.ui.components.ZetaMotion
import com.dzshzx.zeta.ui.components.ZetaSpacing
import com.dzshzx.zeta.ui.components.ZetaStroke
import com.dzshzx.zeta.ui.components.isVisibleOrTransitioning
import com.dzshzx.zeta.ui.components.miuix.ButtonBar
import com.dzshzx.zeta.ui.components.miuix.ButtonBarAction
import com.dzshzx.zeta.ui.components.miuix.ButtonRole
import com.dzshzx.zeta.ui.components.miuix.CardGroupHorizontalPadding
import com.dzshzx.zeta.ui.components.miuix.ConfirmDialog
import com.dzshzx.zeta.ui.components.miuix.IconButtonSize
import com.dzshzx.zeta.ui.components.miuix.LocalScaffoldExtraDialogs
import com.dzshzx.zeta.ui.components.miuix.PageMessage
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import com.dzshzx.zeta.ui.components.miuix.barSafeInsets
import com.dzshzx.zeta.ui.components.pingPong
import com.dzshzx.zeta.ui.components.rememberIndicatorClock
import com.dzshzx.zeta.ui.components.rememberRetained
import com.dzshzx.zeta.ui.components.rememberRetainedWhile
import com.dzshzx.zeta.ui.components.statusColor
import com.dzshzx.zeta.ui.components.whileStarted
import com.dzshzx.zeta.ui.setup.LoginScreen
import com.dzshzx.zeta.ui.setup.RemoteDirPickerScreen
import top.yukonga.miuix.kmp.basic.Icon
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

@Composable
internal fun ChatScreenSheets(
    conversation: Conversation,
    paneOpen: Boolean,
    flow: ChatFlowState,
    usable: Boolean,
    pagesOpen: Boolean = false,
    hasFullScreenPreview: Boolean = false,
    findBarOpen: Boolean = false,
    onOpenTasks: (String) -> Unit = {},
    onOpenSwarm: (String) -> Unit = onOpenTasks,
    onOpenAgentTree: (String) -> Unit = onOpenTasks,
    onOpenWorkflow: (String, String) -> Unit = { key, _ -> onOpenTasks(key) },
    onOpenSubagent: (String, String) -> Unit = { _, _ -> },
    onOpenTask: (String, String) -> Unit = { key, _ -> onOpenTasks(key) },
) {
    val conversations = LocalConversations.current
    val hasItems = whileStarted { conversation.hasItems }
    val pending = whileStarted { conversation.pending }
    val promptCount = whileStarted { conversation.prompts.size.coerceAtLeast(1) }
    val harness = whileStarted { conversation.harness }
    val visible =
        flow.visibleOverlay(
            usable = usable,
            hasItems = hasItems,
            paneOpen = paneOpen,
            pending = pending,
            pagesOpen = pagesOpen,
            hasFullScreenPreview = hasFullScreenPreview,
            findBarOpen = findBarOpen,
        )
    key(conversation) {
        val drafts = LocalDrafts.current.of(conversation).questionDrafts
        val promptForSheet = pending.takeIf {
            flow.canShowPromptSheet(
                pending = it,
                paneOpen = paneOpen,
                pagesOpen = pagesOpen,
                hasFullScreenPreview = hasFullScreenPreview,
                findBarOpen = findBarOpen,
            )
        }
        PromptSheet(
            prompt = promptForSheet,
            questionDrafts = drafts,
            onReply = { request, reply ->
                if (request.asyncQuestion)
                    drafts.submit(request) { done -> conversation.reply(request, reply, done) }
                else conversation.reply(request, reply)
            },
            onElicit = conversation::answerElicitation,
            harness = harness,
            minimized = flow.isPromptMinimized(pending),
            onMinimize = { conversation.pending?.let(flow::minimizePrompt) },
            onReplyPeerHold = conversation::replyPeerHold,
            queueIndex = 0,
            queueCount = promptCount,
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
    if (phoneTools != null) {
        AgentDisplayViewer(
            show = visible is ChatOverlay.AgentDisplayViewer,
            phone = phoneTools,
        ) {
            flow.dismissIf<ChatOverlay.AgentDisplayViewer>()
        }
    }
    ConversationLaunchDialog(
        conversation = conversation,
        open = visible is ChatOverlay.LaunchOptions,
        available = usable,
        onDismiss = { flow.dismissIf<ChatOverlay.LaunchOptions>() },
    )
}

@Composable
internal fun ChatCompactionOverlay(
    conversation: Conversation,
    notice: NoticeItem?,
    flow: ChatFlowState,
    state: MutableTransitionState<Boolean>,
    onBackScrubChange: ((Boolean) -> Unit)? = null,
    onDismiss: () -> Unit = { flow.dismissIf<ChatOverlay.Compaction>() },
) {
    state.targetState = notice != null
    val shown =
        rememberRetainedWhile(
            value = notice?.let { conversation to it },
            keepWhenNull = state.isVisibleOrTransitioning,
        )
    val filePreview = LocalFilePreviewHost.current
    val previewDialogs: (@Composable () -> Unit)? =
        remember(filePreview) {
            filePreview?.let { host -> @Composable { FilePreviewDialogs(host) } }
        }
    SlideInPage(state, onBack = onDismiss, onBackScrubChange = onBackScrubChange) {
        val extraDialogs =
            if (
                filePreview != null &&
                    previewDialogs != null &&
                    notice != null &&
                    !filePreview.hasVisibleOverlay &&
                    !LocalPageLeaving.current &&
                    !LocalPageOccluded.current
            ) {
                previewDialogs
            } else {
                null
            }
        CompositionLocalProvider(LocalScaffoldExtraDialogs provides extraDialogs) {
            shown?.let { (ownerConversation, target) ->
                val currentNotice = whileStarted {
                    ownerConversation.messageRows.firstOrNull { row ->
                        row is NoticeItem && row.id == target.id
                    } as? NoticeItem ?: target
                }
                CompactionPage(
                    notice = currentNotice,
                    conversation = ownerConversation,
                    onBack = onDismiss,
                )
            }
        }
    }
}

@Composable
internal fun ChatReloginOverlay(
    conversation: Conversation,
    flow: ChatFlowState,
    state: MutableTransitionState<Boolean>,
    onBackScrubChange: ((Boolean) -> Unit)? = null,
) {
    state.targetState = flow.overlay is ChatOverlay.Relogin
    val accounts = LocalAccounts.current
    val dismiss = { flow.dismissIf<ChatOverlay.Relogin>() }
    val leave = {
        accounts.accounts(conversation.backend, conversation.harness).login.cancel()
        dismiss()
    }
    SlideInPage(state, onBack = leave, onBackScrubChange = onBackScrubChange) {
        LoginScreen(
            backend = conversation.backend,
            harness = conversation.harness,
            onBack = dismiss,
        )
    }
}

private data class RetainedRemoteDirPicker(
    val backend: String,
    val openKey: Int,
    val initialPath: String,
)

@Composable
internal fun ChatRemoteDirPickerOverlay(
    conversation: Conversation,
    flow: ChatFlowState,
    state: MutableTransitionState<Boolean>,
    onBackScrubChange: ((Boolean) -> Unit)? = null,
) {
    val conversations = LocalConversations.current
    val picker = flow.overlay as? ChatOverlay.RemoteDirPicker
    val visible = picker != null
    state.targetState = visible
    val shown =
        rememberRetainedWhile(
            value =
                picker?.let {
                    RetainedRemoteDirPicker(
                        backend = conversation.backend,
                        openKey = it.openKey,
                        initialPath = conversation.cwd,
                    )
                },
            keepWhenNull = state.isVisibleOrTransitioning,
        )
    val dismiss = { flow.dismissIf<ChatOverlay.RemoteDirPicker>() }
    SlideInPage(state, onBack = dismiss, onBackScrubChange = onBackScrubChange) {
        shown?.let { target ->
            RemoteDirPickerScreen(
                backend = target.backend,
                mode = RemoteDirPickerMode.NewChat,
                initialPath = target.initialPath,
                openKey = target.openKey,
                active = visible,
                onSelected = { picked ->
                    dismiss()
                    conversations.startNew(picked)
                },
                onBack = dismiss,
            )
        }
    }
}

@Composable
internal fun BoxScope.BackToBottomOverlay(
    usable: Boolean,
    state: BackToBottomOverlayState,
    topClearance: Dp = 0.dp,
) {
    val density = LocalDensity.current
    var containerHeightPx by remember { mutableIntStateOf(Int.MAX_VALUE) }
    val buttonHeightPx = with(density) { IconButtonSize.Medium.box.roundToPx() }
    val minYPx = with(density) { topClearance.roundToPx().coerceAtLeast(0) }
    val hasRoom by
        remember(usable, state, buttonHeightPx, minYPx) {
            derivedStateOf {
                if (!usable || !state.visible) {
                    true
                } else {
                    containerHeightPx - buttonHeightPx - state.anchorBottomBarHeightPx >= minYPx
                }
            }
        }
    Layout(
        modifier =
            Modifier.fillMaxSize()
                .windowInsetsPadding(barSafeInsets().only(WindowInsetsSides.Horizontal))
                .padding(end = CardGroupHorizontalPadding, bottom = ZetaSpacing.Xs)
                .onSizeChanged { containerHeightPx = it.height },
        content = {
            BackToBottomButton(
                visible = usable && state.visible && hasRoom,
                onClick = state.onClick,
                streaming = state.streaming,
                unreadCount = state.unreadCount,
                hasPendingApproval = state.hasPendingApproval,
            )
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
    streaming: Boolean = false,
    unreadCount: Int = 0,
    hasPendingApproval: Boolean = false,
) {
    val colors = MiuixTheme.colorScheme
    val ringColor = if (hasPendingApproval) statusColor(StatusTone.AwaitingUser) else colors.primary
    val breathingActive = visible && (streaming || hasPendingApproval)
    val clock = if (breathingActive) rememberIndicatorClock(IndicatorPace.Slow) else null
    val ringModifier =
        if (clock != null) {
            Modifier.drawWithContent {
                drawContent()
                val alpha = pingPong(clock.value, halfMs = 850, from = 0.22f, to = 0.82f)
                val strokeWidth = ZetaStroke.Emphasis.toPx()
                drawCircle(
                    color = ringColor.copy(alpha = alpha),
                    radius = (size.minDimension - strokeWidth) / 2f,
                    style = Stroke(width = strokeWidth),
                )
            }
        } else {
            Modifier
        }
    val buttonStateDescription = if (hasPendingApproval) Strings.coreStepNeedsApproval() else null
    FloatingOverlayVisibility(
        visible = visible,
        modifier = modifier,
        label = "back-to-bottom",
    ) {
        Box(contentAlignment = Alignment.Center) {
            BarButton(
                description = Strings.chatScrollToBottom(),
                onClick = onClick,
                visualModifier = ringModifier,
                stateDescription = buttonStateDescription,
            ) {
                Icon(imageVector = ZetaIcons.ArrowDown, contentDescription = null)
            }
            val showBadge = hasPendingApproval || unreadCount > 0
            val badgeBg =
                if (hasPendingApproval) statusColor(StatusTone.AwaitingUser) else colors.primary
            val badgeText =
                when {
                    unreadCount > 99 -> "99+"
                    unreadCount > 0 -> unreadCount.toString()
                    else -> ""
                }
            val retainedBadge = rememberRetained((badgeBg to badgeText).takeIf { showBadge })
            AnimatedVisibility(
                visible = showBadge,
                modifier = Modifier.align(Alignment.TopEnd),
                enter =
                    fadeIn(ZetaMotion.EffectsFast) +
                        scaleIn(ZetaMotion.SpatialSnappy, initialScale = 0.72f),
                exit =
                    fadeOut(ZetaMotion.EffectsFast) +
                        scaleOut(ZetaMotion.EffectsFast, targetScale = 0.72f),
                label = "back-to-bottom-badge",
            ) {
                val (shownBg, shownText) = retainedBadge ?: (badgeBg to badgeText)
                Box(
                    modifier =
                        Modifier.offset(
                                x = if (shownText.isEmpty()) 0.dp else ZetaSpacing.Xxs,
                                y = if (shownText.isEmpty()) 0.dp else -ZetaSpacing.Xxs,
                            )
                            .then(
                                if (shownText.isEmpty()) Modifier.size(10.dp)
                                else Modifier.defaultMinSize(minWidth = 18.dp, minHeight = 18.dp),
                            )
                            .clip(CircleShape)
                            .background(shownBg, CircleShape)
                            .then(
                                if (shownText.isEmpty()) Modifier.clearAndSetSemantics {}
                                else Modifier.padding(horizontal = ZetaSpacing.Xs),
                            ),
                    contentAlignment = Alignment.Center,
                ) {
                    if (shownText.isNotEmpty()) {
                        Text(
                            text = shownText,
                            style =
                                MiuixTheme.textStyles.footnote2.copy(
                                    fontSize = 10.sp,
                                    lineHeight = 12.sp,
                                ),
                            fontWeight = ZetaFontWeight.Selected,
                            color = colors.onPrimary,
                            maxLines = 1,
                            overflow = TextOverflow.Clip,
                        )
                    }
                }
            }
        }
    }
}

@Composable
internal fun DisconnectedMessage(backend: String, padding: PaddingValues) {
    val deviceSettings = LocalDeviceSettings.current
    PageMessage(
        modifier =
            Modifier.padding(padding).semantics(mergeDescendants = true) {
                liveRegion = LiveRegionMode.Polite
            },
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
