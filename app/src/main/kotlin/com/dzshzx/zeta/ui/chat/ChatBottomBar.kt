package com.dzshzx.zeta.ui.chat

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.WindowInsetsSides
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.text.input.clearText
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.Stable
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.layout.Layout
import androidx.compose.ui.layout.MeasurePolicy
import androidx.compose.ui.layout.MeasureScope
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.unit.Constraints
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.LayoutDirection
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.AttachedPaths
import com.dzshzx.zeta.core.Attachment
import com.dzshzx.zeta.core.ComposerDraft
import com.dzshzx.zeta.core.ComposerDrafts
import com.dzshzx.zeta.core.Conversation
import com.dzshzx.zeta.core.ConversationStore
import com.dzshzx.zeta.core.EarlierState
import com.dzshzx.zeta.core.FileUpload
import com.dzshzx.zeta.core.PeerHoldRequest
import com.dzshzx.zeta.core.PermissionReply
import com.dzshzx.zeta.core.PermissionRequest
import com.dzshzx.zeta.core.hub.HubBridge
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.DynamicInsetPadding
import com.dzshzx.zeta.ui.components.LocalConversations
import com.dzshzx.zeta.ui.components.LocalDrafts
import com.dzshzx.zeta.ui.components.LocalHubBridge
import com.dzshzx.zeta.ui.components.LocalSidePaneProgress
import com.dzshzx.zeta.ui.components.miuix.BottomBarVerticalPadding
import com.dzshzx.zeta.ui.components.miuix.CardGroupHorizontalPadding
import com.dzshzx.zeta.ui.components.miuix.FloatingBarHost
import com.dzshzx.zeta.ui.components.miuix.barSafeInsets
import com.dzshzx.zeta.ui.components.miuix.barSafeWithImeInsets
import com.dzshzx.zeta.ui.components.miuix.baseSurfaceColor
import com.dzshzx.zeta.ui.components.miuix.floatingBottomEdgeFade
import com.dzshzx.zeta.ui.components.toStableList
import com.dzshzx.zeta.ui.components.whileStarted
import com.dzshzx.zeta.ui.layout.rememberWindowLayout
import com.dzshzx.zeta.ui.voice.TalkBar
import com.dzshzx.zeta.ui.voice.isDictating
import com.dzshzx.zeta.ui.voice.rememberTalk
import java.util.UUID
import kotlin.math.roundToInt
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.CoroutineStart
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.collectLatest
import kotlinx.coroutines.flow.drop
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

private const val DraftSaveDelayMs = 600L

internal fun scaledImeBottomPx(
    baseBottomPx: Int,
    withImeBottomPx: Int,
    drawerProgress: Float,
): Int {
    val progress = if (drawerProgress.isFinite()) drawerProgress.coerceIn(0f, 1f) else 0f
    val extraIme = (withImeBottomPx - baseBottomPx).coerceAtLeast(0)
    return baseBottomPx + (extraIme * (1f - progress)).roundToInt()
}

@Stable
internal class DrawerScaledBottomImeInsets(
    private val base: WindowInsets,
    private val withIme: WindowInsets,
    private val drawerProgress: () -> Float,
) : WindowInsets {
    override fun getLeft(density: Density, layoutDirection: LayoutDirection): Int = 0

    override fun getTop(density: Density): Int = 0

    override fun getRight(density: Density, layoutDirection: LayoutDirection): Int = 0

    override fun getBottom(density: Density): Int =
        scaledImeBottomPx(
            baseBottomPx = base.getBottom(density),
            withImeBottomPx = withIme.getBottom(density),
            drawerProgress = drawerProgress(),
        )

    override fun equals(other: Any?): Boolean =
        this === other ||
            (other is DrawerScaledBottomImeInsets &&
                base == other.base &&
                withIme == other.withIme &&
                drawerProgress == other.drawerProgress)

    override fun hashCode(): Int {
        var result = base.hashCode()
        result = 31 * result + withIme.hashCode()
        result = 31 * result + drawerProgress.hashCode()
        return result
    }
}

@Composable
internal fun ConversationBottomOverlay(
    conversation: Conversation,
    hasItems: Boolean,
    readOnlyOffline: Boolean = false,
    draft: ComposerDraft,
    follow: FollowBottom,
    prompts: PromptsUi,
    pathAttach: PathAttach,
    pickers: AttachmentPickers,
    sink: IntakeSink,
    find: ChatFindState,
    paneOpen: Boolean,
    flow: ChatFlowState,
    composerFocus: FocusRequester,
    onInputFocused: (() -> Unit)? = null,
    onOpenHarnessConfig: ((Conversation, HarnessConfigCommand) -> Unit)?,
    backToBottom: BackToBottomOverlayState,
    pagesOpen: Boolean = false,
    hasFullScreenPreview: Boolean = false,
    onUserMessageSent: (() -> Unit)? = null,
    onUserMessageSendCancelled: (() -> Unit)? = null,
) {
    val blockedByExternal = whileStarted { conversation.blockedByExternal }
    var fullScreenEditorOpen by remember(conversation, draft) { mutableStateOf(false) }
    val shortcuts = LocalChatShortcutHost.current
    val currentHasItems by rememberUpdatedState(hasItems)
    val currentPaneOpen by rememberUpdatedState(paneOpen)
    val currentPagesOpen by rememberUpdatedState(pagesOpen)
    val currentHasFullScreenPreview by rememberUpdatedState(hasFullScreenPreview)
    DisposableEffect(shortcuts, conversation, draft, find, flow) {
        if (shortcuts == null) return@DisposableEffect onDispose {}
        val promptSheetVisible: () -> Boolean = {
            !conversation.blockedByExternal &&
                flow.isPromptSheetVisible(
                    pending = conversation.pending,
                    paneOpen = currentPaneOpen,
                    pagesOpen = currentPagesOpen,
                    hasFullScreenPreview = currentHasFullScreenPreview,
                    findBarOpen = find.active,
                )
        }
        val overlayCheck: () -> Boolean = {
            fullScreenEditorOpen ||
                currentHasFullScreenPreview ||
                flow.overlay != ChatOverlay.None ||
                promptSheetVisible()
        }
        val openFind: () -> Boolean = {
            if (
                !canDispatchChatShortcut(
                    pagesOpen = currentPagesOpen,
                    paneOpen = currentPaneOpen,
                    hasOverlay =
                        currentHasFullScreenPreview ||
                            flow.overlay != ChatOverlay.None ||
                            promptSheetVisible(),
                    fullScreenEditorOpen = fullScreenEditorOpen,
                ) || !currentHasItems
            ) {
                false
            } else {
                find.open()
                true
            }
        }
        val escapeChat: () -> Boolean = {
            if (currentPagesOpen || currentHasFullScreenPreview || promptSheetVisible()) {
                false
            } else {
                when (
                    resolveEscapeAction(
                        fullScreenEditorOpen = fullScreenEditorOpen,
                        hasOverlay = flow.overlay != ChatOverlay.None,
                        findOpen = find.active,
                        paneOpen = currentPaneOpen,
                        streaming = conversation.busy,
                    )
                ) {
                    EscapeAction.DismissFullScreenEditor -> {
                        fullScreenEditorOpen = false
                        true
                    }
                    EscapeAction.DismissOverlay -> {
                        flow.dismiss()
                        true
                    }
                    EscapeAction.CloseFind -> {
                        find.close()
                        true
                    }
                    EscapeAction.ClosePane -> false // 交由 MainActivity 关闭侧栏
                    EscapeAction.StopStreaming -> {
                        conversation.interrupt()
                        true
                    }
                    EscapeAction.None -> false
                }
            }
        }
        shortcuts.isChatBlockedByOverlay = overlayCheck
        shortcuts.openFindAction = openFind
        shortcuts.escapeChatAction = escapeChat
        onDispose {
            if (shortcuts.isChatBlockedByOverlay === overlayCheck) {
                shortcuts.isChatBlockedByOverlay = null
            }
            if (shortcuts.openFindAction === openFind) shortcuts.openFindAction = null
            if (shortcuts.escapeChatAction === escapeChat) shortcuts.escapeChatAction = null
        }
    }
    val baseBottomInsets = barSafeInsets().only(WindowInsetsSides.Bottom)
    val imeBottomInsets = barSafeWithImeInsets().only(WindowInsetsSides.Bottom)
    val sidePaneProgress = LocalSidePaneProgress.current
    val drawerProgress: () -> Float =
        remember(sidePaneProgress, paneOpen) {
            sidePaneProgress ?: { if (paneOpen) 1f else 0f }
        }
    val bottomInsets =
        remember(baseBottomInsets, imeBottomInsets, drawerProgress) {
            DrawerScaledBottomImeInsets(
                base = baseBottomInsets,
                withIme = imeBottomInsets,
                drawerProgress = drawerProgress,
            )
        }
    Box(
        modifier =
            Modifier.fillMaxWidth()
                .floatingBottomEdgeFade(
                    bottomInsets = bottomInsets,
                    surface = baseSurfaceColor(),
                    fadeSpan = 48.dp,
                    midStop = 0.72f,
                    midAlpha = 0.92f,
                ),
    ) {
        FloatingBarHost {
            val horizontalModifier =
                Modifier.windowInsetsPadding(
                        barSafeInsets().only(WindowInsetsSides.Horizontal),
                    )
                    .padding(horizontal = CardGroupHorizontalPadding)
            val solidBottomModifier =
                Modifier.onSizeChanged {
                        backToBottom.bottomBarHeightPx = it.height
                        backToBottom.anchorBottomBarHeightPx = it.height
                    }
                    .windowInsetsPadding(bottomInsets)
                    .then(horizontalModifier)
                    .padding(top = 4.dp, bottom = BottomBarVerticalPadding)
            when {
                find.active -> {
                    val earlierLeft = whileStarted { conversation.skippedHistory }
                    val earlierProblem = whileStarted {
                        (conversation.earlierState as? EarlierState.Failed)?.message
                    }
                    ChatFindBar(
                        find = find,
                        earlierLeft = earlierLeft,
                        earlierProblem = earlierProblem,
                        modifier = solidBottomModifier,
                        backEnabled = !paneOpen,
                    )
                }
                blockedByExternal ->
                    ExternalSessionNotice(conversation, modifier = solidBottomModifier)
                else ->
                    // 审批期间始终保持 ConversationInput 与 Talk 挂载（P0-05），零丢语音稿与草稿；
                    // 最小化审批条停靠在 Composer/CrewDock 上方。
                    ConversationInput(
                        conversation = conversation,
                        hasItems = hasItems,
                        readOnlyOffline = readOnlyOffline,
                        draft = draft,
                        follow = follow,
                        prompts = prompts,
                        pathAttach = pathAttach,
                        flow = flow,
                        paneOpen = paneOpen,
                        pagesOpen = pagesOpen,
                        hasFullScreenPreview = hasFullScreenPreview,
                        onPickImages = pickers.pickImages,
                        onTakePhoto = pickers.takePhoto,
                        onPickFiles = pickers.pickFiles,
                        onRemoveFile = sink::remove,
                        composerFocus = composerFocus,
                        onInputFocused = onInputFocused,
                        onOpenHarnessConfig = onOpenHarnessConfig,
                        onUserMessageSent = onUserMessageSent,
                        onUserMessageSendCancelled = onUserMessageSendCancelled,
                        bottomInsets = bottomInsets,
                        onBarHeights = { totalPx, anchorPx ->
                            backToBottom.bottomBarHeightPx = totalPx
                            backToBottom.anchorBottomBarHeightPx = anchorPx
                        },
                        fullScreenEditorOpen = fullScreenEditorOpen,
                        onFullScreenEditorOpenChange = { fullScreenEditorOpen = it },
                        modifier = horizontalModifier,
                    )
            }
        }
    }
}

@Composable
private fun ConversationInput(
    conversation: Conversation,
    hasItems: Boolean,
    readOnlyOffline: Boolean,
    draft: ComposerDraft,
    follow: FollowBottom,
    prompts: PromptsUi,
    pathAttach: PathAttach,
    flow: ChatFlowState,
    paneOpen: Boolean,
    pagesOpen: Boolean,
    hasFullScreenPreview: Boolean,
    onPickImages: () -> Unit,
    onTakePhoto: () -> Unit,
    onPickFiles: () -> Unit,
    onRemoveFile: (FileUpload) -> Unit,
    composerFocus: FocusRequester,
    onInputFocused: (() -> Unit)? = null,
    onOpenHarnessConfig: ((Conversation, HarnessConfigCommand) -> Unit)?,
    onUserMessageSent: (() -> Unit)?,
    onUserMessageSendCancelled: (() -> Unit)?,
    bottomInsets: WindowInsets,
    onBarHeights: (totalPx: Int, anchorPx: Int) -> Unit,
    fullScreenEditorOpen: Boolean,
    onFullScreenEditorOpenChange: (Boolean) -> Unit,
    modifier: Modifier = Modifier,
) {
    val conversations = LocalConversations.current
    val drafts = LocalDrafts.current
    val bridge = LocalHubBridge.current
    val scope = rememberCoroutineScope()
    val slashSend = remember(conversation, draft) { SlashSendHandle() }
    DisposableEffect(conversation, conversation.sessionId, draft) {
        onDispose { slashSend.cancel() }
    }
    val input = draft.input
    val attachments = draft.attachments
    val uploads = draft.uploads
    val promptsQueue = whileStarted { conversation.prompts }
    val pending = promptsQueue.firstOrNull()
    val canShowPrompt =
        flow.canShowPromptSheet(
            pending = pending,
            paneOpen = paneOpen,
            pagesOpen = pagesOpen,
            hasFullScreenPreview = hasFullScreenPreview,
            findBarOpen = false,
        )
    val pinnedPrompt = pending.takeIf { canShowPrompt && flow.isPromptMinimized(it) }
    val pinnedGuardActive =
        rememberApprovalSwitchGuard(
            activeRequestId = pinnedPrompt?.requestId,
            resetKey = conversation,
        )
    val hasLiveCrew = whileStarted {
        conversation.workflows.any { it.running } || conversation.swarmCrew?.live == true
    }
    BottomBarColumn(
        keepHeaderInAnchor = hasLiveCrew || pinnedPrompt != null,
        resetStickyHeader = follow.following,
        bottomInsetPx = { bottomInsets.getBottom(this) },
        onHeights = onBarHeights,
        modifier = modifier,
        header = {
            Column(Modifier.fillMaxWidth()) {
                if (pinnedPrompt != null) {
                    val quickDeny: (() -> Unit)?
                    val quickAllow: (() -> Unit)?
                    when {
                        pinnedPrompt is PermissionRequest &&
                            pinnedPrompt.questions.isEmpty() &&
                            !pinnedPrompt.isPlan &&
                            pinnedPrompt.options.isEmpty() &&
                            pinnedPrompt.delegatedTaskId.isEmpty() -> {
                            quickDeny = {
                                conversation.reply(pinnedPrompt, PermissionReply.Deny(""))
                            }
                            quickAllow = {
                                conversation.reply(pinnedPrompt, PermissionReply.Allow)
                            }
                        }
                        pinnedPrompt is PeerHoldRequest && pinnedPrompt.peerCanDeliver -> {
                            quickDeny = {
                                conversation.replyPeerHold(pinnedPrompt, PermissionReply.Deny(""))
                            }
                            quickAllow = {
                                conversation.replyPeerHold(pinnedPrompt, PermissionReply.Allow)
                            }
                        }
                        else -> {
                            quickDeny = null
                            quickAllow = null
                        }
                    }
                    PendingPromptBar(
                        prompt = pinnedPrompt,
                        onExpand = { flow.expandPrompt(pinnedPrompt) },
                        queueIndex = 0,
                        queueCount = promptsQueue.size.coerceAtLeast(1),
                        guardActive = pinnedGuardActive,
                        onQuickDeny = quickDeny,
                        onQuickAllow = quickAllow,
                        modifier = Modifier.padding(bottom = 6.dp),
                    )
                }
                ComposerStatusLane(
                    conversation = conversation,
                    follow = follow,
                    flow = flow,
                    modifier = Modifier.padding(bottom = 6.dp),
                )
            }
        },
        body = {
            Column(
                modifier =
                    Modifier.windowInsetsPadding(bottomInsets)
                        .padding(bottom = BottomBarVerticalPadding),
            ) {
                val queued = whileStarted { conversation.queued }
                val steering = whileStarted { conversation.steering }
                QueueStrip(
                    queued = queued,
                    steering = steering,
                    waitNote = { conversation.turnActivity?.queueNote },
                    onSteer = conversation::steerNow,
                    onRecall = { conversation.cancelQueued(it.uuid, recall = true) },
                    onRemove = { conversation.cancelQueued(it.uuid, recall = false) },
                    modifier = Modifier.padding(bottom = 6.dp),
                )
                val talk = rememberTalk()
                // 换了对话就丢掉这一场，免得话进了别的对话的草稿
                DisposableEffect(talk, draft) { onDispose { talk?.cancel() } }
                if (talk != null && !fullScreenEditorOpen) {
                    TalkBar(talk, Modifier.padding(bottom = 6.dp))
                }
                val openConfig = onOpenHarnessConfig
                val slashController =
                    rememberHubSlash(
                        conversation = conversation,
                        input = input,
                        allowSettings = openConfig != null,
                        bridge = bridge,
                    )
                val mentionController =
                    rememberFileMention(
                        conversation = conversation,
                        input = input,
                        bridge = bridge,
                        slashActive = slashController.state.suggestions.isNotEmpty(),
                    )
                val busy = whileStarted { conversation.busy }
                val loadingHistory = whileStarted { conversation.loadingHistory }
                val harness = whileStarted { conversation.harness }
                val shortcuts = LocalChatShortcutHost.current
                val currentLoading by rememberUpdatedState(loadingHistory)
                val currentReadOnlyOffline by rememberUpdatedState(readOnlyOffline)
                val currentOpenConfig by rememberUpdatedState(openConfig)
                val currentFullScreen by rememberUpdatedState(fullScreenEditorOpen)
                val currentOnUserMessageSent by rememberUpdatedState(onUserMessageSent)
                val currentOnUserMessageSendCancelled by
                    rememberUpdatedState(
                        onUserMessageSendCancelled,
                    )
                val currentPaneOpen by rememberUpdatedState(paneOpen)
                val currentPagesOpen by rememberUpdatedState(pagesOpen)
                val currentHasFullScreenPreview by rememberUpdatedState(hasFullScreenPreview)
                DisposableEffect(
                    shortcuts,
                    conversation,
                    draft,
                    follow,
                    bridge,
                    scope,
                    slashSend,
                    flow,
                    talk,
                ) {
                    if (shortcuts == null) return@DisposableEffect onDispose {}
                    val sendHandler: () -> Boolean = {
                        val promptSheetOpen =
                            flow.isPromptSheetVisible(
                                pending = conversation.pending,
                                paneOpen = currentPaneOpen,
                                pagesOpen = currentPagesOpen,
                                hasFullScreenPreview = currentHasFullScreenPreview,
                                findBarOpen = false,
                            )
                        if (
                            flow.overlay != ChatOverlay.None ||
                                currentFullScreen ||
                                currentReadOnlyOffline ||
                                promptSheetOpen
                        ) {
                            false
                        } else {
                            val dictating = talk != null && talk.isDictating()
                            if (dictating) {
                                talk.finish(send = true)
                                true
                            } else {
                                val canSendNow =
                                    !currentLoading &&
                                        uploads.none { it.uploading } &&
                                        (input.text.isNotBlank() ||
                                            attachments.isNotEmpty() ||
                                            uploads.any { it.path != null })
                                if (!canSendNow) {
                                    false
                                } else {
                                    sendDraft(
                                        text = input.text.toString(),
                                        conversations = conversations,
                                        drafts = drafts,
                                        conversation = conversation,
                                        draft = draft,
                                        follow = follow,
                                        openConfig = currentOpenConfig,
                                        bridge = bridge,
                                        scope = scope,
                                        slashSend = slashSend,
                                        flow = flow,
                                        onDispatched = currentOnUserMessageSent,
                                        onSendCancelled = currentOnUserMessageSendCancelled,
                                    )
                                    true
                                }
                            }
                        }
                    }
                    shortcuts.sendAction = sendHandler
                    onDispose {
                        if (shortcuts.sendAction === sendHandler) shortcuts.sendAction = null
                    }
                }
                val stableAttachments by
                    remember(attachments) { derivedStateOf { attachments.toStableList() } }
                val stableUploads by remember(uploads) { derivedStateOf { uploads.toStableList() } }
                Composer(
                    state = input,
                    busy = busy,
                    enabled = !loadingHistory,
                    sendEnabled = !loadingHistory && !readOnlyOffline,
                    offlineHint = if (readOnlyOffline) Strings.chatOfflineReadOnlyHint() else null,
                    attachments = stableAttachments,
                    files = stableUploads,
                    modifier = Modifier.weight(1f, fill = false),
                    slash = slashController.state,
                    onPickSlash = slashController.onPick,
                    mention = mentionController.state,
                    onPickMention = mentionController.onPick,
                    fullScreenOpen = fullScreenEditorOpen,
                    onFullScreenOpenChange = onFullScreenEditorOpenChange,
                    onPickImages = onPickImages,
                    onTakePhoto = onTakePhoto,
                    onPickFiles = onPickFiles,
                    onEnterPath = pathAttach::openPath,
                    onOpenPrompts = prompts::open,
                    onRemoveAttachment = { attachments.remove(it) },
                    onRemoveFile = onRemoveFile,
                    onSend = { text ->
                        sendDraft(
                            text = text,
                            conversations = conversations,
                            drafts = drafts,
                            conversation = conversation,
                            draft = draft,
                            follow = follow,
                            openConfig = openConfig,
                            bridge = bridge,
                            scope = scope,
                            slashSend = slashSend,
                            flow = flow,
                            onDispatched = onUserMessageSent,
                            onSendCancelled = onUserMessageSendCancelled,
                        )
                    },
                    clearOnSend = false,
                    onStop = conversation::interrupt,
                    harness = harness,
                    tools = {
                        LivePermissionModeChip(conversation)
                        ModelButton(conversation)
                        LiveEffortChip(conversation)
                        LiveUsageButton(conversation, onClick = flow::openUsage)
                    },
                    talk = talk,
                    focus = composerFocus,
                    onInputFocused = onInputFocused,
                )
            }
        },
    )
}

/**
 * 底部输入区两段测量布局：在摆放阶段同步上报含上方状态条的总高（供列表底留白）与回底按钮锚点高，避免固有尺寸查询写入试探值。
 * - 普通步骤/代理胶囊（[keepHeaderInAnchor] 为 false）不计入锚点高，上滑收起时回底按钮原地浮现不下坠；
 * - 常驻停靠栏（工作流 / 蜂群，[keepHeaderInAnchor] 为 true）计入锚点高；在离底状态下任务结束并播放退场动画期间， 保持粘性计入直到状态条高度归零（或
 *   [resetStickyHeader] 回到贴底态），防止回底按钮首帧瞬移叠压在退场停靠栏上。
 */
private val MinComposerBodyReserve = 120.dp
private val CompactMinComposerBodyReserve = 56.dp

@Composable
internal fun BottomBarColumn(
    keepHeaderInAnchor: Boolean,
    onHeights: (totalPx: Int, anchorPx: Int) -> Unit,
    modifier: Modifier = Modifier,
    resetStickyHeader: Boolean = false,
    bottomInsetPx: MeasureScope.() -> Int = { 0 },
    header: @Composable () -> Unit,
    body: @Composable () -> Unit,
) {
    val latestKeep by rememberUpdatedState(keepHeaderInAnchor)
    val latestReset by rememberUpdatedState(resetStickyHeader)
    val latestOnHeights by rememberUpdatedState(onHeights)
    val latestBottomInsetPx by rememberUpdatedState(bottomInsetPx)
    val compactReserve = rememberWindowLayout().isLandscapeCompact
    val latestReserveDp by
        rememberUpdatedState(
            if (compactReserve) CompactMinComposerBodyReserve else MinComposerBodyReserve,
        )
    val tracker = remember { BottomBarHeightTracker() }
    val measurePolicy = remember {
        MeasurePolicy { measurables, constraints ->
            val topPad = 4.dp.roundToPx()
            val bounded = constraints.hasBoundedHeight
            val maxTotal = constraints.maxHeight
            val headerMaxHeight =
                if (bounded) {
                    val insetPx = latestBottomInsetPx().coerceAtLeast(0)
                    val reservePx = latestReserveDp.roundToPx()
                    (maxTotal - topPad - insetPx - reservePx).coerceAtLeast(0)
                } else {
                    Constraints.Infinity
                }
            val headerPlaceable =
                measurables[0].measure(constraints.copy(minHeight = 0, maxHeight = headerMaxHeight))
            val bodyMaxHeight =
                if (bounded) {
                    (maxTotal - topPad - headerPlaceable.height).coerceAtLeast(0)
                } else {
                    Constraints.Infinity
                }
            val bodyPlaceable =
                measurables[1].measure(constraints.copy(minHeight = 0, maxHeight = bodyMaxHeight))
            val width = maxOf(headerPlaceable.width, bodyPlaceable.width)
            val rawTotal = topPad + headerPlaceable.height + bodyPlaceable.height
            val totalHeight = if (bounded) rawTotal.coerceAtMost(maxTotal) else rawTotal
            layout(width, totalHeight) {
                val rawAnchor =
                    topPad +
                        tracker.headerForAnchor(
                            headerHeight = headerPlaceable.height,
                            keep = latestKeep,
                            resetSticky = latestReset,
                        ) +
                        bodyPlaceable.height
                val anchorHeight = rawAnchor.coerceAtMost(totalHeight)
                if (tracker.shouldReport(totalHeight, anchorHeight)) {
                    latestOnHeights(totalHeight, anchorHeight)
                }
                headerPlaceable.placeRelative(0, topPad)
                bodyPlaceable.placeRelative(0, topPad + headerPlaceable.height)
            }
        }
    }
    Layout(
        modifier = modifier,
        content = {
            Box { header() }
            Box { body() }
        },
        measurePolicy = measurePolicy,
    )
}

private class BottomBarHeightTracker {
    private var stickyHeader = false
    private var lastTotal = -1
    private var lastAnchor = -1

    fun headerForAnchor(headerHeight: Int, keep: Boolean, resetSticky: Boolean): Int {
        if (keep) {
            stickyHeader = true
        } else if (headerHeight == 0 || resetSticky) {
            stickyHeader = false
        }
        return if (stickyHeader) headerHeight else 0
    }

    fun shouldReport(total: Int, anchor: Int): Boolean {
        if (total == lastTotal && anchor == lastAnchor) return false
        lastTotal = total
        lastAnchor = anchor
        return true
    }
}

@Composable
private fun LivePermissionModeChip(conversation: Conversation) {
    val harness = whileStarted { conversation.harness }
    val shownMode = whileStarted { conversation.shownPermissionMode }
    val shownModeLabel = whileStarted { conversation.permissionModeLabel }
    val modes = whileStarted { conversation.permissionModes }
    val allowAll = whileStarted { conversation.allowAll }
    val permissions = whileStarted { conversation.permissions }
    PermissionModeChip(
        harness = harness,
        mode = shownMode,
        modes = modes,
        allowAll = allowAll,
        onChange = conversation::choosePermissionMode,
        onAllowAll = conversation::setAllowAll,
        permissions = permissions,
        onPermission = conversation::togglePermission,
        modeLabel = shownModeLabel,
    )
}

@Composable
private fun LiveEffortChip(conversation: Conversation) {
    val effort = whileStarted { conversation.appliedEffort }
    val modes = whileStarted { conversation.effortModes }
    val enabled = whileStarted { !conversation.loadingHistory }
    val allowed = whileStarted { conversation.effortLevels.orEmpty() }
    val speed = whileStarted { conversation.speed }
    EffortChip(
        effort = effort,
        modes = modes,
        enabled = enabled,
        allowed = allowed,
        onChange = conversation::chooseEffort,
        speed = speed,
        onSpeed = conversation::chooseSpeed,
    )
}

@Composable
private fun LiveUsageButton(conversation: Conversation, onClick: () -> Unit) {
    val usage = whileStarted { conversation.usage }
    UsageButton(usage, onClick = onClick)
}

@Composable
internal fun rememberBottomBarPadding(
    base: PaddingValues,
    topExtra: Dp = 0.dp,
    bottomExtra: Dp = 0.dp,
    bottomPx: () -> Int,
): PaddingValues {
    val density = LocalDensity.current
    return remember(base, topExtra, bottomExtra, bottomPx, density) {
        DynamicInsetPadding(
            density = density,
            base = base,
            topExtra = topExtra,
            bottomExtra = bottomExtra,
            bottomPx = bottomPx,
        )
    }
}

internal data class SlashSessionBinding(
    val conversationKey: String,
    val sessionId: String?,
) {
    fun matches(current: Conversation, target: Conversation): Boolean =
        current === target &&
            !target.isReleased &&
            target.key == conversationKey &&
            target.sessionId == sessionId

    companion object {
        fun of(conversation: Conversation): SlashSessionBinding =
            SlashSessionBinding(
                conversationKey = conversation.key,
                sessionId = conversation.sessionId,
            )
    }
}

internal class SlashSendHandle {
    private var activeJob: Job? = null

    fun launch(scope: CoroutineScope, block: suspend CoroutineScope.() -> Unit): Job {
        activeJob?.cancel()
        return scope.launch(start = CoroutineStart.UNDISPATCHED, block = block).also {
            activeJob = it
        }
    }

    fun cancel() {
        activeJob?.cancel()
        activeJob = null
    }
}

private fun sendDraft(
    text: String,
    conversations: ConversationStore,
    drafts: ComposerDrafts,
    conversation: Conversation,
    draft: ComposerDraft,
    follow: FollowBottom,
    openConfig: ((Conversation, HarnessConfigCommand) -> Unit)?,
    bridge: HubBridge?,
    scope: CoroutineScope,
    slashSend: SlashSendHandle,
    flow: ChatFlowState,
    onDispatched: (() -> Unit)? = null,
    onSendCancelled: (() -> Unit)? = null,
) {
    if (openConfig != null && text.trimStart().startsWith("/")) {
        sendSlashCandidate(
            text = text,
            conversations = conversations,
            drafts = drafts,
            conversation = conversation,
            draft = draft,
            follow = follow,
            openConfig = openConfig,
            bridge = bridge,
            scope = scope,
            slashSend = slashSend,
            flow = flow,
            onDispatched = onDispatched,
            onSendCancelled = onSendCancelled,
        )
        return
    }
    slashSend.cancel()
    dispatchSendDraft(
        text = text,
        drafts = drafts,
        conversation = conversation,
        draft = draft,
        follow = follow,
        flow = flow,
        onDispatched = onDispatched,
        onSendCancelled = onSendCancelled,
    )
}

private fun sendSlashCandidate(
    text: String,
    conversations: ConversationStore,
    drafts: ComposerDrafts,
    conversation: Conversation,
    draft: ComposerDraft,
    follow: FollowBottom,
    openConfig: (Conversation, HarnessConfigCommand) -> Unit,
    bridge: HubBridge?,
    scope: CoroutineScope,
    slashSend: SlashSendHandle,
    flow: ChatFlowState,
    onDispatched: (() -> Unit)? = null,
    onSendCancelled: (() -> Unit)? = null,
) {
    val harness = conversation.harness
    if (bridge == null) {
        val target = HarnessConfigCommand.fallback(text, harness)
        if (target != null) {
            draft.input.clearText()
            drafts.save(draft, cleared = draft.isEmpty())
            openConfig(conversation, target)
            return
        }
        dispatchSendDraft(
            text = text,
            drafts = drafts,
            conversation = conversation,
            draft = draft,
            follow = follow,
            flow = flow,
            onDispatched = onDispatched,
            onSendCancelled = onSendCancelled,
        )
        return
    }
    val convId = bridge.convIdOf(conversation)
    val binding = SlashSessionBinding.of(conversation)
    val snapshotAttachments = draft.attachments.toList()
    val snapshotUploads = draft.uploads.filter { it.path != null }
    val snapshotImages =
        snapshotAttachments +
            snapshotUploads.mapNotNull { upload ->
                upload.path?.let { path -> upload.inline?.withOriginal(path) }
            }
    val snapshotFiles = snapshotUploads.mapNotNull { it.path }
    val snapshotAttachmentIds = snapshotAttachments.mapTo(HashSet()) { it.id }
    val snapshotUploadIds = snapshotUploads.mapTo(HashSet()) { it.id }
    val snapshotAttachmentCount = snapshotAttachments.size + snapshotUploads.size
    // 可取消协程且在解析确认前保留草稿：IO 挂起期间切会话/换 sessionId 立即取消，既不向旧会话误发也不丢草稿（P1-08）。
    slashSend.launch(scope) {
        val raw =
            withContext(Dispatchers.IO) {
                bridge.composer.resolveSettingsCommand(
                    convId = convId,
                    text = text,
                    editing = false,
                    harness = harness,
                )
            }
        if (!isActive || !binding.matches(conversations.current, conversation)) return@launch
        if (draft.input.text.toString() != text) return@launch
        val target =
            if (raw != null) HarnessConfigCommand.fromHubName(raw)
            else HarnessConfigCommand.fallback(text, harness)
        if (target != null) {
            draft.input.clearText()
            drafts.save(draft, cleared = draft.isEmpty())
            openConfig(conversation, target)
        } else {
            dispatchSendDraft(
                text = text,
                drafts = drafts,
                conversation = conversation,
                draft = draft,
                follow = follow,
                flow = flow,
                onDispatched = onDispatched,
                onSendCancelled = onSendCancelled,
                images = snapshotImages,
                files = snapshotFiles,
                attachmentCount = snapshotAttachmentCount,
                sentAttachmentIds = snapshotAttachmentIds,
                sentUploadIds = snapshotUploadIds,
            )
        }
    }
}

private fun dispatchSendDraft(
    text: String,
    drafts: ComposerDrafts,
    conversation: Conversation,
    draft: ComposerDraft,
    follow: FollowBottom,
    flow: ChatFlowState,
    onDispatched: (() -> Unit)? = null,
    onSendCancelled: (() -> Unit)? = null,
    images: List<Attachment> = draft.outgoingImages(),
    files: List<String> = draft.outgoingFiles(),
    attachmentCount: Int = draft.attachments.size + draft.uploads.size,
    sentAttachmentIds: Set<String> = draft.attachments.mapTo(HashSet()) { it.id },
    sentUploadIds: Set<String> = draft.uploads.mapTo(HashSet()) { it.id },
) {
    if (text.isBlank() && images.isEmpty() && files.isEmpty()) return
    if (onDispatched != null) {
        onDispatched()
    } else {
        follow.resume()
    }
    conversation.send(
        text = text,
        attachments = images,
        files = files,
        attachmentCount = attachmentCount,
        onConfirmEnd = { confirm ->
            onSendCancelled?.invoke()
            flow.openEndConfirm(confirm)
        },
    )
    draft.input.clearText()
    draft.attachments.removeAll { it.id in sentAttachmentIds }
    draft.uploads.removeAll { it.id in sentUploadIds }
    drafts.save(draft, cleared = draft.isEmpty())
}

@Composable
internal fun SaveDraft(drafts: ComposerDrafts, draft: ComposerDraft) {
    LaunchedEffect(draft) {
        snapshotFlow {
                listOf(
                    draft.input.text.toString(),
                    draft.attachments.map { it.id },
                    draft.uploads.map { it.path to it.failed },
                )
            }
            .drop(1)
            .collectLatest {
                delay(DraftSaveDelayMs)
                drafts.save(draft)
            }
    }
    DisposableEffect(draft) { onDispose { drafts.save(draft) } }
}

fun MutableList<FileUpload>.addPath(path: String) {
    if (none { it.path == path })
        add(
            FileUpload(UUID.randomUUID().toString(), AttachedPaths.label(path)).also {
                it.path = path
            },
        )
}
