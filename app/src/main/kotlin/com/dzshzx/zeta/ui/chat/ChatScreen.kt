package com.dzshzx.zeta.ui.chat

import androidx.compose.animation.core.MutableTransitionState
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.WindowInsetsSides
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.foundation.text.input.setTextAndPlaceCursorAtEnd
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.SideEffect
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.compose.runtime.snapshots.Snapshot
import androidx.compose.runtime.withFrameNanos
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clipToBounds
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.input.nestedscroll.NestedScrollConnection
import androidx.compose.ui.layout.Layout
import androidx.compose.ui.layout.MeasurePolicy
import androidx.compose.ui.layout.onGloballyPositioned
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalWindowInfo
import androidx.compose.ui.semantics.isTraversalGroup
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.Constraints
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleEventObserver
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.repeatOnLifecycle
import com.dzshzx.zeta.core.ChatItem
import com.dzshzx.zeta.core.Conversation
import com.dzshzx.zeta.core.DeviceSettingsStore
import com.dzshzx.zeta.core.NoticeItem
import com.dzshzx.zeta.core.UsageView
import com.dzshzx.zeta.core.UserItem
import com.dzshzx.zeta.core.WallClock
import com.dzshzx.zeta.core.addPath
import com.dzshzx.zeta.core.conv.HostCpu
import com.dzshzx.zeta.core.showToast
import com.dzshzx.zeta.core.userTurns
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.LocalConversations
import com.dzshzx.zeta.ui.components.LocalDeviceSettings
import com.dzshzx.zeta.ui.components.LocalDrafts
import com.dzshzx.zeta.ui.components.LocalHubBridge
import com.dzshzx.zeta.ui.components.LocalPageOccluded
import com.dzshzx.zeta.ui.components.LocalPlatform
import com.dzshzx.zeta.ui.components.LocalSessionList
import com.dzshzx.zeta.ui.components.LocalSettings
import com.dzshzx.zeta.ui.components.ProvidePageOcclusion
import com.dzshzx.zeta.ui.components.ZetaSpacing
import com.dzshzx.zeta.ui.components.isSettledVisible
import com.dzshzx.zeta.ui.components.isVisibleOrTransitioning
import com.dzshzx.zeta.ui.components.miuix.LoadingPlaceholder
import com.dzshzx.zeta.ui.components.miuix.barSafeInsets
import com.dzshzx.zeta.ui.components.miuix.baseSurfaceColor
import com.dzshzx.zeta.ui.components.rememberRetained
import com.dzshzx.zeta.ui.components.toStableList
import com.dzshzx.zeta.ui.components.whileStarted
import com.dzshzx.zeta.ui.markdown.LocalOpenConversationLink
import com.dzshzx.zeta.ui.markdown.LocalTextFinder
import com.dzshzx.zeta.ui.markdown.StreamingMarkdownStateCache
import kotlinx.coroutines.flow.distinctUntilChanged
import top.yukonga.miuix.kmp.basic.Scaffold

private const val MaxAttachments = 4

@Composable
fun ChatScreen(
    onOpenPane: (() -> Unit)?,
    onOpenSettings: () -> Unit,
    onOpenRemoteHosts: () -> Unit = {},
    onOpenTasks: (String) -> Unit = {},
    onOpenSwarm: (String) -> Unit = onOpenTasks,
    onOpenAgentTree: (String) -> Unit = onOpenTasks,
    onOpenWorkflow: (String, String) -> Unit = { key, _ -> onOpenTasks(key) },
    onOpenArtifacts: (String) -> Unit = {},
    onOpenSubagent: (String, String) -> Unit = { _, _ -> },
    onOpenTask: (String, String) -> Unit = { key, _ -> onOpenTasks(key) },
    paneOpen: Boolean = false,
    pagesOpen: Boolean = false,
    onOpenHarnessConfig: ((Conversation, HarnessConfigCommand) -> Unit)? = null,
) {
    val conversations = LocalConversations.current
    val sessionList = LocalSessionList.current
    val deviceSettings = LocalDeviceSettings.current
    val windowInfo = LocalWindowInfo.current
    val lifecycle = LocalLifecycleOwner.current.lifecycle
    // 不经 repeatOnLifecycle(STARTED)，确保退后台/分屏失焦期间仍上报 focused=false。
    LaunchedEffect(windowInfo, sessionList, lifecycle) {
        val started = mutableStateOf(lifecycle.currentState.isAtLeast(Lifecycle.State.STARTED))
        val observer = LifecycleEventObserver { source, _ ->
            started.value = source.lifecycle.currentState.isAtLeast(Lifecycle.State.STARTED)
        }
        lifecycle.addObserver(observer)
        try {
            snapshotFlow { windowInfo.isWindowFocused && started.value }
                .distinctUntilChanged()
                .collect { focused -> sessionList.setWindowFocused(focused) }
        } finally {
            lifecycle.removeObserver(observer)
        }
    }
    val conversation = conversations.current
    val find = remember(conversation) { ChatFindState() }
    val listState = remember(conversation) { LazyListState() }
    val usable = deviceSettings.usable(conversation.backend)
    SyncChatEntry(deviceSettings = deviceSettings, conversation = conversation, usable = usable)
    val remoteCwdKeys = remember { RemoteCwdKeyCounter() }
    val flow = remember(conversation) { ChatFlowState(remoteCwdKeys) }
    val context = LocalContext.current
    val backToBottom = remember { BackToBottomOverlayState() }
    val bottomBarHeightPx = remember(backToBottom) { { backToBottom.bottomBarHeightPx } }
    // 挂在 Scaffold 外侧：Miuix 弹层（OverlayDialog / BottomSheetOverlayLayout，含计划审批页）
    // 在 Scaffold 的 MiuixPopupHost 内渲染，放内侧会收不到这些会话级上下文。
    val remoteDirTransition = remember(conversation) { MutableTransitionState(false) }
    val currentOpenAgent by rememberUpdatedState(onOpenSubagent)
    val currentOpenTask by rememberUpdatedState(onOpenTask)
    val currentOpenWorkflow by rememberUpdatedState(onOpenWorkflow)
    val currentOpenSwarm by rememberUpdatedState(onOpenSwarm)
    val reloginTransition = remember(conversation) { MutableTransitionState(false) }
    val compactionTransition = remember(conversation) { MutableTransitionState(false) }
    val filePreview = rememberFilePreviewHost(conversation.backend, conversation)
    val linkBase = rememberFileLinkBase(conversation)
    var selectingText by remember(conversation) { mutableStateOf<String?>(null) }
    val openSelectText = remember(conversation) { { text: String -> selectingText = text } }
    val hasHistory = whileStarted { conversation.hasItems }
    val hostDisconnected = deviceSettings.remoteHost(conversation.backend)?.connected == false
    val convOffline = whileStarted { conversation.offline }
    val offlineStatus = whileStarted { conversation.status }
    val showHistory = usable || hasHistory
    val readOnlyOffline = !usable || convOffline
    val showOfflineStrip = showHistory && (hostDisconnected || convOffline)
    val offlineSinceMs =
        remember(conversation.backend, showOfflineStrip) {
            if (showOfflineStrip) WallClock.millis() else 0L
        }
    val reconnectAction =
        remember(deviceSettings, conversations, conversation.backend, hostDisconnected) {
            {
                if (hostDisconnected) deviceSettings.setConnected(conversation.backend, true)
                else conversations.reconnectHost(conversation.backend)
            }
        }
    ProvideFilePreviewMarkdownLocals(filePreview = filePreview, linkBase = linkBase) {
        ProvideConversationRenderContext(
            backend = conversation.backend,
            conversation = conversation,
        ) {
            CompositionLocalProvider(
                LocalChatBottomBarHeightPx provides bottomBarHeightPx,
                LocalSelectText provides openSelectText,
                LocalOpenConversationLink provides rememberOpenConversationLink(conversation),
                LocalCrewPages provides
                    remember(conversation) {
                        CrewPages(
                            openWorkflow = { run -> currentOpenWorkflow(conversation.key, run) },
                            openSwarm = { currentOpenSwarm(conversation.key) },
                            openSubagent = { id -> currentOpenAgent(conversation.key, id) },
                            openTask = { id -> currentOpenTask(conversation.key, id) },
                        )
                    },
            ) {
                Box(Modifier.fillMaxSize()) {
                    val remoteDirScrubbing = remember(conversation) { mutableStateOf(false) }
                    val reloginScrubbing = remember(conversation) { mutableStateOf(false) }
                    val compactionScrubbing = remember(conversation) { mutableStateOf(false) }
                    val hasFullScreenPreviewState =
                        remember(filePreview, flow, remoteDirTransition, reloginTransition) {
                            derivedStateOf {
                                hasFullScreenChatOverlay(
                                    filePreviewVisible = filePreview.hasVisibleOverlay,
                                    overlay = flow.overlay,
                                    remoteDirVisibleOrTransitioning =
                                        remoteDirTransition.isVisibleOrTransitioning,
                                    reloginVisibleOrTransitioning =
                                        reloginTransition.isVisibleOrTransitioning,
                                )
                            }
                        }
                    val visibleCompaction = whileStarted {
                        if (flow.overlay !is ChatOverlay.Compaction) {
                            null
                        } else {
                            (flow.visibleOverlay(
                                    usable = usable,
                                    hasItems = conversation.hasItems,
                                    paneOpen = paneOpen,
                                    pending = conversation.pending,
                                    pagesOpen = pagesOpen,
                                    hasFullScreenPreview = hasFullScreenPreviewState.value,
                                    findBarOpen = find.active,
                                ) as? ChatOverlay.Compaction)
                                ?.notice
                        }
                    }
                    val compactionVisibleState = rememberUpdatedState(visibleCompaction != null)
                    val blocksChatSheets by
                        remember(hasFullScreenPreviewState, compactionTransition) {
                            derivedStateOf {
                                shouldBlockChatSheets(
                                    hasFullScreenPreview = hasFullScreenPreviewState.value,
                                    compactionVisible = compactionVisibleState.value,
                                    compactionVisibleOrTransitioning =
                                        compactionTransition.isVisibleOrTransitioning,
                                )
                            }
                        }
                    ProvidePageOcclusion(
                        occluded = {
                            (flow.overlay is ChatOverlay.RemoteDirPicker &&
                                remoteDirTransition.isSettledVisible &&
                                !remoteDirScrubbing.value) ||
                                (flow.overlay is ChatOverlay.Relogin &&
                                    reloginTransition.isSettledVisible &&
                                    !reloginScrubbing.value) ||
                                (visibleCompaction != null &&
                                    compactionTransition.isSettledVisible &&
                                    !compactionScrubbing.value) ||
                                filePreview.occludesUnderlying
                        },
                        isolateNavigation = { blocksChatSheets },
                    ) {
                        Scaffold(
                            modifier = Modifier.fillMaxSize(),
                            containerColor = baseSurfaceColor(),
                            contentWindowInsets =
                                barSafeInsets()
                                    .only(
                                        WindowInsetsSides.Top + WindowInsetsSides.Horizontal,
                                    ),
                            topBar = {
                                val endAction =
                                    remember(conversations, flow) {
                                        {
                                            conversations.endCurrent(
                                                confirmed = false,
                                                onConfirm = flow::openEndConfirm,
                                            )
                                        }
                                    }
                                val openArtifactsAction =
                                    remember(onOpenArtifacts, conversation.key) {
                                        { onOpenArtifacts(conversation.key) }
                                    }
                                val topBarSnapshot = whileStarted {
                                    ChatTopBarSnapshot(
                                        sessionLink = conversation.sessionLink,
                                        canEnd = canEnd(usable, conversation),
                                        hasItems = conversation.hasItems,
                                        canEditLaunch = canEditLaunch(usable, conversation),
                                        launchActive = conversation.hasLaunchOptions(),
                                        artifactCount = conversation.artifacts.size,
                                    )
                                }
                                val copyLinkAction =
                                    remember(context, topBarSnapshot.sessionLink) {
                                        copySessionLinkAction(context, topBarSnapshot.sessionLink)
                                    }
                                val statusSummary = rememberComposerStatusSummary(conversation)
                                ChatTopBar(
                                    listState = listState.takeIf { showHistory },
                                    onOpenPane = onOpenPane,
                                    onNewChat = conversations::startNew,
                                    onEnd = endAction.takeIf { topBarSnapshot.canEnd },
                                    onOpenSettings = onOpenSettings,
                                    onFind =
                                        find::open.takeIf {
                                            showHistory && topBarSnapshot.hasItems
                                        },
                                    onLaunch =
                                        flow::openLaunch.takeIf { topBarSnapshot.canEditLaunch },
                                    launchActive = topBarSnapshot.launchActive,
                                    backgroundCount = statusSummary.background?.total,
                                    onBackground =
                                        remember(flow) {
                                            { flow.openStatusSheet(StatusSheetTab.Agents) }
                                        },
                                    artifactCount = topBarSnapshot.artifactCount,
                                    onArtifacts = openArtifactsAction,
                                    onCopyLink = copyLinkAction,
                                    offline = showOfflineStrip,
                                    offlineReason =
                                        offlineStatus?.takeIf { it.isNotBlank() }
                                            ?: Strings.chatDisconnectedTitle(
                                                deviceSettings.backendName(conversation.backend),
                                            ),
                                    offlineSinceMs = offlineSinceMs,
                                    onReconnect = reconnectAction,
                                ) {
                                    ChatTopBarTitle(
                                        conversation = conversation,
                                        usable = usable,
                                        lane =
                                            statusSummary.agents != null ||
                                                statusSummary.todos != null,
                                    )
                                }
                            },
                        ) { padding ->
                            Box(Modifier.fillMaxSize()) {
                                ChatMainContent(
                                    conversation = conversation,
                                    usable = usable,
                                    showHistory = showHistory,
                                    readOnlyOffline = readOnlyOffline,
                                    padding = padding,
                                    listState = listState,
                                    find = find,
                                    paneOpen = paneOpen,
                                    pagesOpen = pagesOpen,
                                    hasFullScreenPreview = blocksChatSheets,
                                    flow = flow,
                                    onOpenRemoteHosts = onOpenRemoteHosts,
                                    onOpenSettings = onOpenSettings,
                                    onOpenSubagent = onOpenSubagent,
                                    onOpenHarnessConfig = onOpenHarnessConfig,
                                    backToBottom = backToBottom,
                                )
                                ChatScreenSheets(
                                    conversation = conversation,
                                    paneOpen = paneOpen,
                                    pagesOpen = pagesOpen,
                                    hasFullScreenPreview = blocksChatSheets,
                                    findBarOpen = find.active,
                                    flow = flow,
                                    usable = usable,
                                    onOpenTasks = onOpenTasks,
                                    onOpenSwarm = onOpenSwarm,
                                    onOpenAgentTree = onOpenAgentTree,
                                    onOpenWorkflow = onOpenWorkflow,
                                    onOpenSubagent = onOpenSubagent,
                                    onOpenTask = onOpenTask,
                                )
                                SelectTextSheet(
                                    text = selectingText,
                                    onDismiss = { selectingText = null },
                                )
                                BackToBottomOverlay(
                                    usable = showHistory,
                                    state = backToBottom,
                                    topClearance =
                                        padding.calculateTopPadding() + BottomBarTopBarGap,
                                )
                            }
                        }
                    }
                    ChatRemoteDirPickerOverlay(
                        conversation = conversation,
                        flow = flow,
                        state = remoteDirTransition,
                        onBackScrubChange = { remoteDirScrubbing.value = it },
                    )
                    ChatReloginOverlay(
                        conversation = conversation,
                        flow = flow,
                        state = reloginTransition,
                        onBackScrubChange = { reloginScrubbing.value = it },
                    )
                    ChatCompactionOverlay(
                        conversation = conversation,
                        notice = visibleCompaction,
                        flow = flow,
                        state = compactionTransition,
                        onBackScrubChange = { compactionScrubbing.value = it },
                    )
                    FilePreviewOverlays(filePreview)
                }
            }
        }
    }
}

@Composable
private fun ChatMainContent(
    conversation: Conversation,
    usable: Boolean,
    showHistory: Boolean,
    readOnlyOffline: Boolean,
    padding: PaddingValues,
    listState: LazyListState,
    find: ChatFindState,
    paneOpen: Boolean,
    pagesOpen: Boolean,
    hasFullScreenPreview: Boolean,
    flow: ChatFlowState,
    onOpenRemoteHosts: () -> Unit,
    onOpenSettings: () -> Unit,
    onOpenSubagent: (String, String) -> Unit,
    onOpenHarnessConfig: ((Conversation, HarnessConfigCommand) -> Unit)?,
    backToBottom: BackToBottomOverlayState,
) {
    if (showHistory) {
        key(conversation) {
            CompositionLocalProvider(LocalTextFinder provides find) {
                ConversationBody(
                    conversation = conversation,
                    readOnlyOffline = readOnlyOffline,
                    padding = padding,
                    listState = listState,
                    find = find,
                    paneOpen = paneOpen,
                    pagesOpen = pagesOpen,
                    hasFullScreenPreview = hasFullScreenPreview,
                    flow = flow,
                    onOpenSubagent = onOpenSubagent,
                    onOpenHarnessConfig = onOpenHarnessConfig,
                    backToBottom = backToBottom,
                )
            }
        }
        return
    }
    val deviceSettings = LocalDeviceSettings.current
    if (!usable && deviceSettings.remoteHost(conversation.backend)?.connected == false) {
        DisconnectedMessage(conversation.backend, padding)
    } else if (!deviceSettings.devicesSynced) {
        LoadingPlaceholder(Modifier.padding(padding), fill = true)
    } else {
        NoRemoteHostMessage(padding, onOpenRemoteHosts, onOpenSettings)
    }
}

@Composable
private fun rememberOpenConversationLink(conversation: Conversation): (String) -> Unit {
    val context = LocalContext.current
    val conversations = LocalConversations.current
    return remember(conversation, conversations, context) {
        { targetId ->
            conversations.openConversationLink(
                backend = conversation.backend,
                sessionId = targetId,
                onMissing = { context.showToast(Strings.chatConversationNotFound()) },
            )
        }
    }
}

private fun canEnd(usable: Boolean, conversation: Conversation): Boolean =
    usable && conversation.canEnd

private fun canEditLaunch(usable: Boolean, conversation: Conversation): Boolean =
    usable && conversation.canEditLaunch

@Composable
private fun SyncChatEntry(
    deviceSettings: DeviceSettingsStore,
    conversation: Conversation,
    usable: Boolean,
) {
    if (!usable || !deviceSettings.devicesSynced) return
    LaunchedEffect(conversation) { conversation.ensureOpened() }
    val lifecycle = LocalLifecycleOwner.current.lifecycle
    LaunchedEffect(lifecycle, deviceSettings, conversation.backend, conversation.harness) {
        deviceSettings.refreshHarnessDefaults(conversation.backend, conversation.harness)
        lifecycle.repeatOnLifecycle(Lifecycle.State.RESUMED) {
            deviceSettings.ensureHarnessDefaults(conversation.backend, conversation.harness)
        }
    }
}

@Composable
private fun ConversationBody(
    conversation: Conversation,
    readOnlyOffline: Boolean,
    padding: PaddingValues,
    listState: LazyListState,
    find: ChatFindState,
    paneOpen: Boolean,
    pagesOpen: Boolean,
    hasFullScreenPreview: Boolean,
    flow: ChatFlowState,
    onOpenSubagent: (String, String) -> Unit,
    onOpenHarnessConfig: ((Conversation, HarnessConfigCommand) -> Unit)?,
    backToBottom: BackToBottomOverlayState,
) {
    val conversations = LocalConversations.current
    val sessionList = LocalSessionList.current
    val deviceSettings = LocalDeviceSettings.current
    val settings = LocalSettings.current
    val drafts = LocalDrafts.current
    val platform = LocalPlatform.current
    val bridge = LocalHubBridge.current
    val hasItems = whileStarted { conversation.hasItems }
    val latestOpenSubagent by rememberUpdatedState(onOpenSubagent)
    val openSubagent = remember { { id: String -> latestOpenSubagent(conversation.key, id) } }
    val draft = remember { drafts.of(conversation) }
    val input = draft.input
    val uploads = draft.uploads
    val markdownCache = remember { StreamingMarkdownStateCache() }
    val scope = rememberCoroutineScope()
    val pathAttach = remember { PathAttach() }
    val sink = remember {
        IntakeSink(
            deviceSettings = deviceSettings,
            platform = platform,
            bridge = bridge,
            scope = drafts.scope,
            draft = draft,
            maxImages = MaxAttachments,
            backend = conversation.backend,
        )
    }
    val actions = remember(conversations) { MessageActions(conversations) }
    val pickers = rememberAttachmentPickers(sink::addFiles)
    val incoming = conversations.incoming
    LaunchedEffect(incoming) {
        if (incoming == null) return@LaunchedEffect
        conversations.incoming = null
        sink.accept(incoming)
    }
    LaunchedEffect(conversation.recalled) {
        conversation.takeRecalled()?.let(sink::putBack)
    }
    LaunchedEffect(conversation.prompts, draft.questionDrafts.revision) {
        val restored = draft.questionDrafts.recover(conversation.prompts)
        if (restored.isNotBlank())
            input.setTextAndPlaceCursorAtEnd(
                listOf(input.text.toString(), restored)
                    .filter { it.isNotBlank() }
                    .joinToString("\n\n"),
            )
    }
    SaveDraft(drafts, draft)
    val prompts = rememberPromptsUi(input)
    val flattenedIndex = remember(conversation) { FlattenedChatIndexHolder() }
    val turnTopReading = settings.turnTopReading
    var turnTopAnchorUserId by remember(conversation) { mutableStateOf<String?>(null) }
    var pendingTurnTopScroll by remember(conversation) { mutableStateOf(false) }
    var lastTurnTopUserId by remember(conversation) { mutableStateOf<String?>(null) }
    val baselineQueuedCount = remember(conversation) { intArrayOf(0) }
    LaunchedEffect(conversation.recalled) {
        if (conversation.recalled != null) {
            pendingTurnTopScroll = false
        }
    }
    val canAutoResumeAtBottom: () -> Boolean = {
        if (pendingTurnTopScroll) {
            false
        } else {
            val anchor = turnTopAnchorUserId
            if (anchor == null) {
                true
            } else {
                val rowsList = conversation.messageRows
                val leading = if (conversation.earlier != null) 1 else 0
                val anchorIdx = flattenedIndex.indexOfKey(anchor, rowsList, leading)
                if (anchorIdx < 0) {
                    true
                } else {
                    val spacerIdx =
                        (listState.layoutInfo.totalItemsCount - 1).coerceAtLeast(anchorIdx + 1)
                    computeTurnTopSpacerState(
                            info = listState.layoutInfo,
                            anchorKey = anchor,
                            anchorListIndex = anchorIdx,
                            spacerListIndex = spacerIdx,
                        )
                        .overflowed
                }
            }
        }
    }
    val follow = rememberFollowBottom(listState, canAutoResume = canAutoResumeAtBottom)
    val earlierPaging = rememberEarlierPaging(conversation, listState, onLoad = follow::pause)
    val composerFocus = remember { FocusRequester() }
    val resumeFollowIfAtBottom = {
        if (!listState.canScrollForward && canAutoResumeAtBottom()) {
            follow.resumeForKeyboardOpen()
        }
    }
    val swipeKeyboard =
        rememberSwipeKeyboard(
            field = composerFocus,
            onBeforeClose = follow::suppressNextAutoResume,
            onOpened = resumeFollowIfAtBottom,
            canOpenFromHidden = {
                !find.active && !conversation.blockedByExternal && !conversation.loadingHistory
            },
        )
    val bottomBarHeightPx = LocalChatBottomBarHeightPx.current
    LoadEarlierWhileFinding(find, conversation, onLoadEarlier = follow::pause)

    LaunchedEffect(turnTopReading) {
        if (!turnTopReading) {
            turnTopAnchorUserId = null
            pendingTurnTopScroll = false
        }
    }
    LaunchedEffect(follow) {
        snapshotFlow { follow.following }
            .collect { following ->
                if (following) {
                    turnTopAnchorUserId = null
                    pendingTurnTopScroll = false
                }
            }
    }
    val lifecycle = LocalLifecycleOwner.current.lifecycle
    val pageOccluded = LocalPageOccluded.current
    val pending = whileStarted { conversation.pending }
    val agentDisplayOpen =
        flow.overlay is ChatOverlay.AgentDisplayViewer &&
            conversation.phoneTools != null &&
            !find.active &&
            !flow.isPromptSheetVisible(
                pending = pending,
                paneOpen = paneOpen,
                pagesOpen = pagesOpen,
                hasFullScreenPreview = hasFullScreenPreview,
                findBarOpen = find.active,
            )
    val chatObscured =
        pageOccluded || paneOpen || pagesOpen || hasFullScreenPreview || agentDisplayOpen
    LaunchedEffect(conversation, follow, listState, sessionList, lifecycle, chatObscured) {
        if (chatObscured) {
            sessionList.setReadingAtBottom(false)
            return@LaunchedEffect
        }
        lifecycle.repeatOnLifecycle(Lifecycle.State.STARTED) {
            snapshotFlow { follow.following || !listState.canScrollForward }
                .distinctUntilChanged()
                .collect { atBottom -> sessionList.setReadingAtBottom(atBottom) }
        }
    }
    LaunchedEffect(conversation, listState, turnTopReading, lifecycle) {
        if (!turnTopReading) return@LaunchedEffect
        lifecycle.repeatOnLifecycle(Lifecycle.State.STARTED) {
            snapshotFlow {
                if (!pendingTurnTopScroll) return@snapshotFlow null
                val lastUser = conversation.messageRows.lastOrNull { it is UserItem } as? UserItem
                lastUser?.id to conversation.queued.size
            }
                .collect { payload ->
                    if (payload == null) return@collect
                    val (latestUserId, queuedSize) = payload
                    if (latestUserId == lastTurnTopUserId) {
                        if (queuedSize > baselineQueuedCount[0]) {
                            pendingTurnTopScroll = false
                        }
                        return@collect
                    }
                    if (latestUserId == null) return@collect
                    lastTurnTopUserId = latestUserId
                    turnTopAnchorUserId = latestUserId
                    pendingTurnTopScroll = false
                    // 等待 TurnTopSpacerKey 与展平块索引完成组合与排版后再滚动，防止长列表底部尚无 Spacer 导致提前截断。
                    withFrameNanos {}
                    val freshRows = conversation.messageRows
                    val leading = if (conversation.earlier != null) 1 else 0
                    val idx = flattenedIndex.indexOfKey(latestUserId, freshRows, leading)
                    if (idx >= 0) {
                        listState.animateScrollToItem(idx, 0)
                    }
                }
        }
    }

    val backToBottomThresholdPx = with(LocalDensity.current) { BackToBottomMinDistance.roundToPx() }
    LaunchedEffect(follow, listState, backToBottom, conversation, backToBottomThresholdPx) {
        backToBottom.onClick = {
            turnTopAnchorUserId = null
            pendingTurnTopScroll = false
            follow.resume()
        }
        snapshotFlow {
            !follow.following &&
                conversation.hasItems &&
                (listState.isScrolledAwayFromBottom(backToBottomThresholdPx) ||
                    (listState.canScrollForward &&
                        (backToBottom.unreadCount > 0 || backToBottom.hasPendingApproval)))
        }
            .collect { visible ->
                backToBottom.visible = visible
                if (!visible) backToBottom.unreadCount = 0
            }
    }
    LaunchedEffect(backToBottom, conversation, follow, lifecycle) {
        var seenTailId: String? = conversation.messageRows.lastOrNull()?.id
        lifecycle.repeatOnLifecycle(Lifecycle.State.STARTED) {
            snapshotFlow {
                BackToBottomTick(
                    busy = conversation.busy,
                    hasPending = conversation.pending != null,
                    rows = conversation.messageRows,
                    following = follow.following,
                )
            }
                .collect { tick ->
                    backToBottom.streaming = tick.busy
                    backToBottom.hasPendingApproval = tick.hasPending
                    if (tick.following) {
                        backToBottom.unreadCount = 0
                    } else {
                        backToBottom.unreadCount += countAppendedTailItems(seenTailId, tick.rows)
                    }
                    seenTailId = tick.rows.lastOrNull()?.id
                }
        }
    }
    DisposableEffect(backToBottom) {
        onDispose {
            backToBottom.visible = false
            backToBottom.streaming = false
            backToBottom.unreadCount = 0
            backToBottom.hasPendingApproval = false
            backToBottom.onClick = {}
        }
    }
    val showEmpty = whileStarted { shouldShowNewChatEmptyState(conversation) } && !hasItems
    val hasPendingSheet =
        flow.isPromptSheetVisible(
            pending = pending,
            paneOpen = paneOpen,
            pagesOpen = pagesOpen,
            hasFullScreenPreview = hasFullScreenPreview,
            findBarOpen = find.active,
        ) || flow.overlay != ChatOverlay.None
    val imeScrollEnabled = !paneOpen && !hasPendingSheet
    SideEffect { swipeKeyboard.enabled = imeScrollEnabled }
    val bottomInsets = rememberChatBottomInsets(paneOpen)
    val openUsage = remember(flow) { flow::openUsage }
    val openCompaction = remember(flow) { flow::openCompaction }
    ChatBottomAwareLayout(
        modifier = Modifier.fillMaxSize().findViewport(find),
        topPadding = padding.calculateTopPadding(),
        bottomInsets = bottomInsets,
        initialBottomBarHeightPx = bottomBarHeightPx,
        onBottomBarPositioned = { follow.pinIfFollowing(listState) },
        bottomBar = {
            ConversationBottomOverlay(
                conversation = conversation,
                hasItems = hasItems,
                readOnlyOffline = readOnlyOffline,
                draft = draft,
                follow = follow,
                prompts = prompts,
                pathAttach = pathAttach,
                pickers = pickers,
                sink = sink,
                find = find,
                paneOpen = paneOpen,
                pagesOpen = pagesOpen,
                hasFullScreenPreview = hasFullScreenPreview,
                flow = flow,
                composerFocus = composerFocus,
                onInputFocused = resumeFollowIfAtBottom,
                onOpenHarnessConfig = onOpenHarnessConfig,
                backToBottom = backToBottom,
                bottomInsets = bottomInsets,
                onUserMessageSent = {
                    if (turnTopReading) {
                        lastTurnTopUserId =
                            (conversation.messageRows.lastOrNull { it is UserItem } as? UserItem)
                                ?.id
                        baselineQueuedCount[0] = conversation.queued.size
                        follow.pause()
                        pendingTurnTopScroll = true
                    } else {
                        turnTopAnchorUserId = null
                        pendingTurnTopScroll = false
                        follow.resume()
                    }
                },
                onUserMessageSendCancelled = { pendingTurnTopScroll = false },
            )
        },
        content = { measuredBottomHeightPx ->
            Box(Modifier.fillMaxSize().swipeKeyboard(swipeKeyboard)) {
                ConversationMessagesLayer(
                    conversation = conversation,
                    showEmpty = showEmpty,
                    actions = actions,
                    find = find,
                    prompts = prompts,
                    markdownCache = markdownCache,
                    openSubagent = openSubagent,
                    openUsage = openUsage,
                    openCompaction = openCompaction,
                    listState = listState,
                    padding = padding,
                    bottomBarHeightPx = measuredBottomHeightPx,
                    earlierPaging = earlierPaging,
                    follow = follow,
                    flattenedIndex = flattenedIndex,
                    turnTopAnchorUserId = turnTopAnchorUserId,
                )
                if (showEmpty) {
                    val emptyPadding =
                        rememberBottomBarPadding(
                            base = padding,
                            bottomExtra = ZetaSpacing.Xxl,
                            bottomPx = measuredBottomHeightPx,
                        )
                    val cwd = whileStarted { conversation.cwd }
                    EmptyState(
                        conversation = conversation,
                        cwd = cwd,
                        flow = flow,
                        contentPadding = emptyPadding,
                    )
                }
            }
        },
    )
    ConversationUsageDialog(conversation = conversation, flow = flow, hasItems = hasItems)
    IntakeProblemsDialog(sink)
    SavedPromptsDialogs(prompts)
    AttachPathDialogs(pathAttach, conversation, onAttach = uploads::addPath)
    val filePreview = LocalFilePreviewHost.current
    if (filePreview != null && !hasFullScreenPreview) {
        FilePreviewDialogs(filePreview)
    }
}

@Immutable
private data class ChatTopBarSnapshot(
    val sessionLink: String,
    val canEnd: Boolean,
    val hasItems: Boolean,
    val canEditLaunch: Boolean,
    val launchActive: Boolean,
    val artifactCount: Int,
)

@Immutable
private data class UsageDialogSnapshot(
    val usage: UsageView,
    val canCompact: Boolean,
    val harness: String,
)

private class RetainedHostCpu(var value: HostCpu? = null)

@Composable
private fun ConversationUsageDialog(
    conversation: Conversation,
    flow: ChatFlowState,
    hasItems: Boolean,
) {
    val viewingUsage = flow.overlay is ChatOverlay.Usage
    val live =
        if (viewingUsage) {
            whileStarted {
                UsageDialogSnapshot(
                    usage = conversation.usage,
                    canCompact = !conversation.busy && !conversation.loadingHistory && hasItems,
                    harness = conversation.harness,
                )
            }
        } else {
            null
        }
    val shown = rememberRetained(live) ?: return
    val hostCpu = rememberHostCpu(backend = conversation.backend, active = viewingUsage)
    val lastHostCpu = remember(conversation.backend) { RetainedHostCpu() }
    val deviceSettings = LocalDeviceSettings.current
    UsageDialog(
        visible = viewingUsage,
        usage = shown.usage,
        canCompact = shown.canCompact,
        onCompact = conversation::compact,
        onDismissRequest = { flow.dismissIf<ChatOverlay.Usage>() },
        hostLoad = {
            val shownCpu =
                if (viewingUsage) {
                    hostCpu.value.also { lastHostCpu.value = it }
                } else {
                    lastHostCpu.value
                }
            HostCpuSection(
                host = deviceSettings.backendName(conversation.backend),
                cpu = shownCpu,
            )
        },
        quota = {
            QuotaDialogSection(
                backend = conversation.backend,
                visible = viewingUsage,
                harness = shown.harness,
                onRelogin = flow::openRelogin,
            )
        },
    )
}

private val BottomBarTopBarGap = ZetaSpacing.Sm
private val BackToBottomMinDistance = 56.dp

internal fun LazyListState.isScrolledAwayFromBottom(thresholdPx: Int): Boolean {
    if (!canScrollForward) return false
    val info = layoutInfo
    val total = info.totalItemsCount
    if (total <= 0) return false
    val lastVisible = info.visibleItemsInfo.lastOrNull() ?: return true
    if (lastVisible.index < total - 1) return true
    val viewportContentEnd = info.viewportEndOffset - info.afterContentPadding
    val remainingPx = (lastVisible.offset + lastVisible.size) - viewportContentEnd
    return remainingPx > thresholdPx
}

private data class BackToBottomTick(
    val busy: Boolean,
    val hasPending: Boolean,
    val rows: List<ChatItem>,
    val following: Boolean,
)

/** 仅统计出现在 [previousTailId] 之后的新增尾部消息数；头部 prepend 更早历史时返回 0。 */
internal fun countAppendedTailItems(previousTailId: String?, currentRows: List<ChatItem>): Int {
    if (currentRows.isEmpty()) return 0
    if (previousTailId == null) return currentRows.size
    if (currentRows.last().id == previousTailId) return 0
    val prevIdx = currentRows.indexOfLast { it.id == previousTailId }
    if (prevIdx < 0) return 0
    return (currentRows.lastIndex - prevIdx).coerceAtLeast(0)
}

@Composable
internal fun ChatBottomAwareLayout(
    modifier: Modifier,
    topPadding: Dp,
    initialBottomBarHeightPx: () -> Int,
    bottomInsets: WindowInsets = WindowInsets(0, 0, 0, 0),
    onBottomBarPositioned: (() -> Unit)? = null,
    bottomBar: @Composable () -> Unit,
    content: @Composable (bottomBarHeightPx: () -> Int) -> Unit,
) {
    val density = LocalDensity.current
    val initialInsetPx =
        remember(bottomInsets, density) {
            Snapshot.withoutReadObservation { bottomInsets.getBottom(density) }
        }
    val initialChrome = remember {
        (Snapshot.withoutReadObservation(initialBottomBarHeightPx) - initialInsetPx).coerceAtLeast(
            0,
        )
    }
    val retainedBottomHeight = remember {
        IntArray(1).apply { this[0] = initialChrome + initialInsetPx }
    }
    val publishedChromeHeight = remember { IntArray(1).apply { this[0] = initialChrome } }
    val chromeHeightState = remember { mutableIntStateOf(initialChrome) }
    val latestBottomInsets by rememberUpdatedState(bottomInsets)
    val readBottomHeightPx = remember(chromeHeightState) { { chromeHeightState.intValue } }
    val latestTopPadding by rememberUpdatedState(topPadding)
    val measurePolicy =
        remember(retainedBottomHeight, publishedChromeHeight, chromeHeightState) {
            MeasurePolicy { measurables, constraints ->
                val topClearancePx =
                    (latestTopPadding + BottomBarTopBarGap).roundToPx().coerceAtLeast(0)
                val maxBottomHeight =
                    if (constraints.hasBoundedHeight) {
                        (constraints.maxHeight - topClearancePx).coerceAtLeast(0)
                    } else {
                        Constraints.Infinity
                    }
                val loose =
                    constraints.copy(minWidth = 0, minHeight = 0, maxHeight = maxBottomHeight)
                val bottomPlaceables =
                    measurables.subList(1, measurables.size).map { it.measure(loose) }
                val bottomHeight =
                    if (bottomPlaceables.isNotEmpty()) {
                        bottomPlaceables.maxOf { it.height }.also { retainedBottomHeight[0] = it }
                    } else {
                        retainedBottomHeight[0]
                    }
                val insetPx = latestBottomInsets.getBottom(this).coerceAtLeast(0)
                val chromeHeight = (bottomHeight - insetPx).coerceAtLeast(0)
                if (publishedChromeHeight[0] != chromeHeight) {
                    publishedChromeHeight[0] = chromeHeight
                    chromeHeightState.intValue = chromeHeight
                }
                val width = constraints.maxWidth
                val height = constraints.maxHeight
                val contentHeight = (height - insetPx).coerceAtLeast(0)
                val contentPlaceable =
                    measurables[0].measure(Constraints.fixed(width, contentHeight))
                layout(width, height) {
                    contentPlaceable.placeRelative(0, 0)
                    bottomPlaceables.forEach { placeable ->
                        val x = (width - placeable.width) / 2
                        val y = height - placeable.height
                        placeable.placeRelative(x, y)
                    }
                }
            }
        }
    val latestOnBottomBarPositioned by rememberUpdatedState(onBottomBarPositioned)
    Layout(
        modifier = modifier,
        content = {
            Box(Modifier.fillMaxSize().clipToBounds().semantics { isTraversalGroup = true }) {
                content(readBottomHeightPx)
            }
            Box(
                Modifier.semantics { isTraversalGroup = true }
                    .onGloballyPositioned { latestOnBottomBarPositioned?.invoke() },
            ) {
                bottomBar()
            }
        },
        measurePolicy = measurePolicy,
    )
}

internal fun shouldShowNewChatEmptyState(conversation: Conversation): Boolean =
    conversation.notStarted && !conversation.loadingHistory

internal fun hasFullScreenChatOverlay(
    filePreviewVisible: Boolean,
    overlay: ChatOverlay,
    remoteDirVisibleOrTransitioning: Boolean,
    reloginVisibleOrTransitioning: Boolean,
): Boolean =
    filePreviewVisible ||
        overlay is ChatOverlay.RemoteDirPicker ||
        remoteDirVisibleOrTransitioning ||
        overlay is ChatOverlay.Relogin ||
        reloginVisibleOrTransitioning

internal fun shouldBlockChatSheets(
    hasFullScreenPreview: Boolean,
    compactionVisible: Boolean,
    compactionVisibleOrTransitioning: Boolean,
): Boolean = hasFullScreenPreview || compactionVisible || compactionVisibleOrTransitioning

@Composable
private fun ConversationMessagesLayer(
    conversation: Conversation,
    showEmpty: Boolean,
    actions: MessageActions,
    find: ChatFindState,
    prompts: PromptsUi,
    markdownCache: StreamingMarkdownStateCache,
    openSubagent: (String) -> Unit,
    openUsage: () -> Unit,
    openCompaction: (NoticeItem) -> Unit,
    listState: LazyListState,
    padding: PaddingValues,
    bottomBarHeightPx: () -> Int,
    earlierPaging: NestedScrollConnection,
    follow: FollowBottom,
    flattenedIndex: FlattenedChatIndexHolder,
    turnTopAnchorUserId: String? = null,
) {
    val items = whileStarted { conversation.messageRows }
    DiscardFinishedMarkdownStates(markdownCache, items)
    val turnList = remember(items) { userTurns(items) }
    val turns = remember(turnList) { TurnIndex(turnList) }
    val turnsHolder = remember(conversation) { TurnIndexHolder(turns) }
    SideEffect {
        if (turnsHolder.value !== turns) turnsHolder.value = turns
    }
    val shown = items
    val leading = if (whileStarted { conversation.earlier != null }) 1 else 0
    KeepReadingPosition(listState, shown.firstOrNull()?.id) { key ->
        flattenedIndex.indexOfKey(key, shown, leading)
    }
    ChatFindDriver(
        find = find,
        items = shown,
        listState = listState,
        leading = leading,
        topInset = padding.calculateTopPadding(),
        bottomInsetPx = bottomBarHeightPx,
        onJump = follow::pause,
        resolveIndex = { match -> flattenedIndex.indexOfMatch(match, shown, leading) },
    )
    val rows =
        remember(
            conversation,
            turnsHolder,
            actions,
            find,
            prompts,
            markdownCache,
            openSubagent,
            openUsage,
            openCompaction,
            bottomBarHeightPx,
        ) {
            ChatRows(
                conversation,
                turnsHolder,
                actions,
                find,
                prompts,
                markdownCache,
                openSubagent,
                openUsage,
                openCompaction = openCompaction,
                bottomBarHeightPx = bottomBarHeightPx,
            )
        }
    if (!showEmpty) {
        val stableShown = remember(shown) { shown.toStableList() }
        ChatContent(
            conversation = conversation,
            shown = stableShown,
            listState = listState,
            padding = padding,
            bottomBarHeightPx = bottomBarHeightPx,
            earlierPaging = earlierPaging,
            follow = follow,
            rows = rows,
            indexHolder = flattenedIndex,
            turnTopAnchorUserId = turnTopAnchorUserId,
        )
    }
}
