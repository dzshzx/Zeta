package com.dzshzx.zeta.ui.chat

import androidx.compose.animation.core.MutableTransitionState
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxScope
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.WindowInsetsSides
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.foundation.text.input.setTextAndPlaceCursorAtEnd
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.compose.runtime.snapshots.Snapshot
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.input.nestedscroll.NestedScrollConnection
import androidx.compose.ui.layout.SubcomposeLayout
import androidx.compose.ui.layout.SubcomposeMeasureScope
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.unit.Constraints
import androidx.compose.ui.unit.IntSize
import androidx.compose.ui.unit.dp
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.repeatOnLifecycle
import com.dzshzx.zeta.core.Backends
import com.dzshzx.zeta.core.Conversation
import com.dzshzx.zeta.core.DeviceSettingsStore
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.showToast
import com.dzshzx.zeta.core.userTurns
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.LocalConversations
import com.dzshzx.zeta.ui.components.LocalDeviceSettings
import com.dzshzx.zeta.ui.components.LocalDrafts
import com.dzshzx.zeta.ui.components.LocalHubBridge
import com.dzshzx.zeta.ui.components.LocalPlatform
import com.dzshzx.zeta.ui.components.ProvidePageOcclusion
import com.dzshzx.zeta.ui.components.isSettledVisible
import com.dzshzx.zeta.ui.components.miuix.PageBlurHost
import com.dzshzx.zeta.ui.components.miuix.PageLayerBackdrop
import com.dzshzx.zeta.ui.components.miuix.barSafeInsets
import com.dzshzx.zeta.ui.components.miuix.baseSurfaceColor
import com.dzshzx.zeta.ui.components.miuix.pageBlurSource
import com.dzshzx.zeta.ui.components.miuix.rememberPageBackdrop
import com.dzshzx.zeta.ui.components.whileStarted
import com.dzshzx.zeta.ui.markdown.LocalOpenConversationLink
import com.dzshzx.zeta.ui.markdown.LocalOpenFileLink
import com.dzshzx.zeta.ui.markdown.LocalTextFinder
import com.dzshzx.zeta.ui.markdown.StreamingMarkdownStateCache
import top.yukonga.miuix.kmp.basic.Scaffold

private const val MaxAttachments = 4

@Composable
fun ChatScreen(
    onOpenPane: (() -> Unit)?,
    onOpenSettings: () -> Unit,
    onOpenInstall: () -> Unit,
    onOpenLogin: (String) -> Unit,
    onOpenRemoteHosts: () -> Unit = {},
    onOpenTasks: (String) -> Unit = {},
    onOpenSwarm: (String) -> Unit = onOpenTasks,
    onOpenAgentTree: (String) -> Unit = onOpenTasks,
    onOpenWorkflow: (String, String) -> Unit = { key, _ -> onOpenTasks(key) },
    onOpenArtifacts: (String) -> Unit = {},
    onOpenSubagent: (String, String) -> Unit = { _, _ -> },
    onOpenTask: (String, String) -> Unit = { key, _ -> onOpenTasks(key) },
    paneOpen: Boolean = false,
    onOpenClaudeConfig: ((Conversation, ClaudeConfigCommand) -> Unit)? = null,
) {
    val conversations = LocalConversations.current
    val deviceSettings = LocalDeviceSettings.current
    val conversation = conversations.current
    val find = remember(conversation) { ChatFindState() }
    val listState = remember(conversation) { LazyListState() }
    val usable = deviceSettings.usable(conversation.backend)
    SyncChatEntry(deviceSettings = deviceSettings, conversation = conversation, usable = usable)
    val pageBackdrop = rememberPageBackdrop()
    val remoteCwdKeys = remember { RemoteCwdKeyCounter() }
    val flow = remember(conversation) { ChatFlowState(remoteCwdKeys) }
    val mcp = remember(conversation) { McpPanelState(conversationMcp(conversation)) }
    val mcpAvailable = usable && Harnesses.desc(conversation.harness).caps.mcpPanel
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
    val filePreview = rememberFilePreviewHost(conversation.backend, conversation)
    CompositionLocalProvider(
        LocalChatBottomBarHeightPx provides bottomBarHeightPx,
        LocalImageContext provides remember(conversation) { ImageLoadContext(conversation) },
        LocalToolDetailContext provides remember(conversation) { ToolDetailContext(conversation) },
        LocalOpenConversationLink provides rememberOpenConversationLink(conversation),
        LocalOpenFileLink provides filePreview::openFileLink,
        LocalFilePreviewHost provides filePreview,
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
            ProvidePageOcclusion(
                occluded = {
                    (flow.overlay is ChatOverlay.RemoteDirPicker &&
                        remoteDirTransition.isSettledVisible) ||
                        (flow.overlay is ChatOverlay.Relogin &&
                            reloginTransition.isSettledVisible) ||
                        filePreview.hasOverlayOpen
                },
            ) {
                Scaffold(
                    modifier = Modifier.fillMaxSize(),
                    containerColor = Color.Transparent,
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
                        val statusSummary = rememberComposerStatusSummary(conversation)
                        ChatTopBar(
                            backdrop = pageBackdrop,
                            listState = listState.takeIf { usable },
                            onOpenPane = onOpenPane,
                            onNewChat = conversations::startNew,
                            onEnd = endAction.takeIf { canEnd(usable, conversation) },
                            onOpenSettings = onOpenSettings,
                            onFind = find::open.takeIf { usable && conversation.hasItems },
                            onLaunch =
                                flow::openLaunch.takeIf { canEditLaunch(usable, conversation) },
                            launchActive = conversation.hasLaunchOptions(),
                            onMcp = flow::openMcp.takeIf { mcpAvailable },
                            backgroundCount = statusSummary.background?.total,
                            onBackground =
                                remember(flow) { { flow.openStatusSheet(StatusSheetTab.Agents) } },
                            artifactCount = conversation.artifacts.size,
                            onArtifacts = openArtifactsAction,
                            onCopyLink = copySessionLinkAction(context, conversation.sessionLink),
                        ) {
                            ChatTopBarTitle(
                                conversation = conversation,
                                usable = usable,
                                lane = statusSummary.agents != null || statusSummary.todos != null,
                            )
                        }
                    },
                ) { padding ->
                    PageBlurHost(pageBackdrop) {
                        Box(Modifier.fillMaxSize()) {
                            ChatMainContent(
                                conversation = conversation,
                                usable = usable,
                                mcpAvailable = mcpAvailable,
                                padding = padding,
                                listState = listState,
                                find = find,
                                paneOpen = paneOpen,
                                flow = flow,
                                onOpenLogin = onOpenLogin,
                                onOpenInstall = onOpenInstall,
                                onOpenRemoteHosts = onOpenRemoteHosts,
                                onOpenSettings = onOpenSettings,
                                onOpenSubagent = onOpenSubagent,
                                onOpenClaudeConfig = onOpenClaudeConfig,
                                backToBottom = backToBottom,
                                pageBackdrop = pageBackdrop,
                            )
                            ChatScreenSheets(
                                conversation = conversation,
                                paneOpen = paneOpen,
                                flow = flow,
                                mcp = mcp,
                                mcpAvailable = mcpAvailable,
                                usable = usable,
                                onOpenTasks = onOpenTasks,
                                onOpenSwarm = onOpenSwarm,
                                onOpenAgentTree = onOpenAgentTree,
                                onOpenWorkflow = onOpenWorkflow,
                                onOpenSubagent = onOpenSubagent,
                                onOpenTask = onOpenTask,
                            )
                            BackToBottomOverlay(usable = usable, state = backToBottom)
                        }
                    }
                }
            }
            ChatRemoteDirPickerOverlay(
                conversation = conversation,
                flow = flow,
                state = remoteDirTransition,
            )
            ChatReloginOverlay(conversation = conversation, flow = flow, state = reloginTransition)
            FilePreviewOverlays(filePreview)
        }
    }
}

@Composable
private fun ChatMainContent(
    conversation: Conversation,
    usable: Boolean,
    mcpAvailable: Boolean,
    padding: PaddingValues,
    listState: LazyListState,
    find: ChatFindState,
    paneOpen: Boolean,
    flow: ChatFlowState,
    onOpenLogin: (String) -> Unit,
    onOpenInstall: () -> Unit,
    onOpenRemoteHosts: () -> Unit,
    onOpenSettings: () -> Unit,
    onOpenSubagent: (String, String) -> Unit,
    onOpenClaudeConfig: ((Conversation, ClaudeConfigCommand) -> Unit)?,
    backToBottom: BackToBottomOverlayState,
    pageBackdrop: PageLayerBackdrop?,
) {
    if (usable) {
        key(conversation) {
            CompositionLocalProvider(
                LocalTextFinder provides find,
                LocalBackend provides conversation.backend,
            ) {
                ConversationBody(
                    conversation = conversation,
                    mcpAvailable = mcpAvailable,
                    padding = padding,
                    listState = listState,
                    onOpenLogin = onOpenLogin,
                    find = find,
                    paneOpen = paneOpen,
                    flow = flow,
                    onOpenSubagent = onOpenSubagent,
                    onOpenClaudeConfig = onOpenClaudeConfig,
                    backToBottom = backToBottom,
                    pageBackdrop = pageBackdrop,
                )
            }
        }
        return
    }
    val deviceSettings = LocalDeviceSettings.current
    Box(
        Modifier.fillMaxSize().pageBlurSource(pageBackdrop, fallbackColor = baseSurfaceColor()),
    ) {
        if (deviceSettings.remoteHost(conversation.backend)?.connected == false) {
            DisconnectedMessage(conversation.backend, padding)
        } else {
            PhoneUnavailable(padding, onOpenInstall, onOpenRemoteHosts, onOpenSettings)
        }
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
        deviceSettings.refreshClaudeDefaults(conversation.backend, conversation.harness)
        lifecycle.repeatOnLifecycle(Lifecycle.State.RESUMED) {
            deviceSettings.ensureClaudeDefaults(conversation.backend, conversation.harness)
        }
    }
}

@Composable
private fun ConversationBody(
    conversation: Conversation,
    mcpAvailable: Boolean,
    padding: PaddingValues,
    listState: LazyListState,
    onOpenLogin: (String) -> Unit,
    find: ChatFindState,
    paneOpen: Boolean,
    flow: ChatFlowState,
    onOpenSubagent: (String, String) -> Unit,
    onOpenClaudeConfig: ((Conversation, ClaudeConfigCommand) -> Unit)?,
    backToBottom: BackToBottomOverlayState,
    pageBackdrop: PageLayerBackdrop?,
) {
    val conversations = LocalConversations.current
    val deviceSettings = LocalDeviceSettings.current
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
    val expandedThinking = remember { ExpandedThinkingTracker() }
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
    val actions = remember {
        MessageActions(conversations, bridge, platform, conversation, draft, scope)
    }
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
    SaveDraft(drafts, draft, actions)
    val prompts = rememberPromptsUi(input)
    val follow = rememberFollowBottom(listState, canAutoResume = { actions.editing == null })
    LaunchedEffect(find.active) { if (find.active) actions.cancelEdit() }
    val earlierPaging = rememberEarlierPaging(conversation, listState, onLoad = follow::pause)
    val composerFocus = remember { FocusRequester() }
    val swipeKeyboard = rememberSwipeKeyboard(composerFocus)
    val bottomBarHeightPx = LocalChatBottomBarHeightPx.current
    LoadEarlierWhileFinding(find, conversation)

    LaunchedEffect(follow, listState, backToBottom, conversation) {
        backToBottom.onClick = follow::resume
        snapshotFlow { !follow.following && listState.canScrollForward && conversation.hasItems }
            .collect { backToBottom.visible = it }
    }
    DisposableEffect(backToBottom) { onDispose { backToBottom.visible = false } }
    val showEmpty = !conversation.loadingHistory && !hasItems
    ChatBottomAwareLayout(
        modifier = Modifier.fillMaxSize().findViewport(find),
        initialBottomBarHeightPx = bottomBarHeightPx,
        bottomBar = {
            ConversationBottomOverlay(
                conversation = conversation,
                hasItems = hasItems,
                draft = draft,
                actions = actions,
                follow = follow,
                prompts = prompts,
                pathAttach = pathAttach,
                pickers = pickers,
                sink = sink,
                find = find,
                paneOpen = paneOpen,
                flow = flow,
                composerFocus = composerFocus,
                onOpenClaudeConfig = onOpenClaudeConfig,
                backToBottom = backToBottom,
            )
        },
        content = { measuredBottomHeightPx ->
            ChatBlurSourceBox(
                backdrop = pageBackdrop,
                conversation = conversation,
                listState = listState,
                showEmpty = showEmpty,
                overlayOpen =
                    flow.hasOverlayOpen(
                        paneOpen = paneOpen,
                        pending = conversation.pending,
                        usable = true,
                        hasItems = hasItems,
                        mcpAvailable = mcpAvailable,
                    ),
                find = find,
                actions = actions,
                prompts = prompts,
                pathAttach = pathAttach,
                sink = sink,
                markdownCache = markdownCache,
                bottomBarHeightPx = bottomBarHeightPx,
                expandedThinking = expandedThinking,
            ) {
                ConversationMessagesLayer(
                    conversation = conversation,
                    showEmpty = showEmpty,
                    actions = actions,
                    find = find,
                    prompts = prompts,
                    markdownCache = markdownCache,
                    expandedThinking = expandedThinking,
                    openSubagent = openSubagent,
                    listState = listState,
                    padding = padding,
                    bottomBarHeightPx = measuredBottomHeightPx,
                    earlierPaging = earlierPaging,
                    swipeKeyboard = swipeKeyboard,
                    follow = follow,
                )
            }
            if (showEmpty) {
                val emptyPadding =
                    rememberBottomBarPadding(
                        base = padding,
                        bottomExtra = 24.dp,
                        bottomPx = measuredBottomHeightPx,
                    )
                EmptyState(
                    conversation = conversation,
                    cwd = conversation.cwd,
                    needsLogin =
                        conversation.backend == Backends.LOCAL &&
                            platform.environment.loggedOut(conversation.harness),
                    onLogin = onOpenLogin,
                    flow = flow,
                    contentPadding = emptyPadding,
                )
            }
        },
    )
    MessageActionDialogs(actions)
    IntakeProblemsDialog(sink)
    SavedPromptsDialogs(prompts)
    AttachPathDialogs(pathAttach, conversation, onAttach = uploads::addPath)
    val filePreview = LocalFilePreviewHost.current
    if (filePreview != null && !filePreview.hasOverlayOpen) {
        FilePreviewDialogs(filePreview)
    }
}

@Composable
private fun ChatBlurSourceBox(
    backdrop: PageLayerBackdrop?,
    conversation: Conversation,
    listState: LazyListState,
    showEmpty: Boolean,
    overlayOpen: Boolean,
    find: ChatFindState,
    actions: MessageActions,
    prompts: PromptsUi,
    pathAttach: PathAttach,
    sink: IntakeSink,
    markdownCache: StreamingMarkdownStateCache,
    bottomBarHeightPx: () -> Int,
    expandedThinking: ExpandedThinkingTracker,
    content: @Composable BoxScope.() -> Unit,
) {
    var containerSize by remember { mutableStateOf(IntSize.Zero) }
    val blurFrozen =
        rememberChatBlurFrozen(
            backdrop = backdrop,
            conversation = conversation,
            listState = listState,
            showEmpty = showEmpty,
            overlayOpen = overlayOpen,
            find = find,
            actions = actions,
            prompts = prompts,
            pathAttach = pathAttach,
            sink = sink,
            markdownCache = markdownCache,
            bottomBarHeightPx = bottomBarHeightPx,
            containerSize = containerSize,
            expandedThinking = expandedThinking,
        )
    Box(
        Modifier.fillMaxSize()
            .onSizeChanged { containerSize = it }
            .pageBlurSource(backdrop, frozen = blurFrozen, fallbackColor = baseSurfaceColor()),
        content = content,
    )
}

@Composable
private fun ChatBottomAwareLayout(
    modifier: Modifier,
    initialBottomBarHeightPx: () -> Int,
    bottomBar: @Composable () -> Unit,
    content: @Composable (bottomBarHeightPx: Int) -> Unit,
) {
    val retainedBottomHeight = remember {
        IntArray(1).apply { this[0] = Snapshot.withoutReadObservation(initialBottomBarHeightPx) }
    }
    val latestBottomBar by rememberUpdatedState(bottomBar)
    val latestContent by rememberUpdatedState(content)
    val measurePolicy =
        remember(retainedBottomHeight) {
            { scope: SubcomposeMeasureScope, constraints: Constraints ->
                with(scope) {
                    val loose = constraints.copy(minWidth = 0, minHeight = 0)
                    val bottomPlaceables =
                        subcompose("bottom") { latestBottomBar() }.map { it.measure(loose) }
                    val bottomHeight =
                        if (bottomPlaceables.isNotEmpty()) {
                            bottomPlaceables
                                .maxOf { it.height }
                                .also {
                                    retainedBottomHeight[0] = it
                                }
                        } else {
                            retainedBottomHeight[0]
                        }
                    val width = constraints.maxWidth
                    val height = constraints.maxHeight
                    val full = Constraints.fixed(width, height)
                    val contentPlaceables =
                        subcompose("content") { latestContent(bottomHeight) }
                            .map { it.measure(full) }
                    layout(width, height) {
                        contentPlaceables.forEach { it.placeRelative(0, 0) }
                        bottomPlaceables.forEach { placeable ->
                            val x = (width - placeable.width) / 2
                            val y = height - placeable.height
                            placeable.placeRelative(x, y)
                        }
                    }
                }
            }
        }
    SubcomposeLayout(modifier = modifier, measurePolicy = measurePolicy)
}

@Composable
private fun ConversationMessagesLayer(
    conversation: Conversation,
    showEmpty: Boolean,
    actions: MessageActions,
    find: ChatFindState,
    prompts: PromptsUi,
    markdownCache: StreamingMarkdownStateCache,
    expandedThinking: ExpandedThinkingTracker,
    openSubagent: (String) -> Unit,
    listState: LazyListState,
    padding: PaddingValues,
    bottomBarHeightPx: Int,
    earlierPaging: NestedScrollConnection,
    swipeKeyboard: NestedScrollConnection,
    follow: FollowBottom,
) {
    val items = whileStarted { conversation.messageRows }
    DiscardFinishedMarkdownStates(markdownCache, items)
    val turnList = remember(items) { userTurns(items) }
    val turns = remember(turnList) { TurnIndex(turnList) }
    val shown = actions.visible(items)
    val leading = if (conversation.earlier != null) 1 else 0
    KeepReadingPosition(listState, shown.firstOrNull()?.id) { key ->
        listIndexOf(shown, key, leading)
    }
    ChatFindDriver(
        find = find,
        items = shown,
        listState = listState,
        leading = leading,
        topInset = padding.calculateTopPadding(),
        bottomInsetPx = { bottomBarHeightPx },
        onJump = follow::pause,
    )
    val rows =
        remember(
            conversation,
            turns,
            actions,
            find,
            prompts,
            markdownCache,
            expandedThinking,
            openSubagent,
        ) {
            ChatRows(
                conversation,
                turns,
                actions,
                find,
                prompts,
                markdownCache,
                openSubagent,
                expandedThinking,
            )
        }
    if (!showEmpty) {
        ChatContent(
            conversation = conversation,
            shown = shown,
            listState = listState,
            padding = padding,
            bottomBarHeightPx = bottomBarHeightPx,
            earlierPaging = earlierPaging,
            swipeKeyboard = swipeKeyboard,
            follow = follow,
            rows = rows,
        )
    }
}
