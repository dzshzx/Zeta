package com.dzshzx.zeta.ui.chat

import androidx.compose.animation.core.MutableTransitionState
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxScope
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.WindowInsetsSides
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.lazy.LazyListState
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
import com.dzshzx.zeta.ui.components.miuix.PageBlurHost
import com.dzshzx.zeta.ui.components.miuix.PageLayerBackdrop
import com.dzshzx.zeta.ui.components.miuix.barSafeInsets
import com.dzshzx.zeta.ui.components.miuix.baseSurfaceColor
import com.dzshzx.zeta.ui.components.miuix.pageBlurSource
import com.dzshzx.zeta.ui.components.miuix.rememberPageBackdrop
import com.dzshzx.zeta.ui.components.whileStarted
import com.dzshzx.zeta.ui.markdown.LocalOpenConversationLink
import com.dzshzx.zeta.ui.markdown.LocalTextFinder
import com.dzshzx.zeta.ui.markdown.StreamingMarkdownStateCache
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.launch
import top.yukonga.miuix.kmp.basic.Scaffold

private const val MaxAttachments = 4

/**
 * 聊天页。根上是 Miuix 的 Scaffold（页面上的对话框、菜单都画在它里面），顶栏是 Miuix 的玻璃小顶栏，中间换成对话标题和模型切换。
 * 内容录进页面背景（[rememberPageBackdrop]），顶栏光晕、对话框和菜单拿它做毛玻璃；做法同 MiuixPageScaffold，
 * 只是聊天页铺整页底色（background），输入栏在内容里跟着键盘走。
 */
@Composable
fun ChatScreen(
    /** 打开侧栏（历史对话）；侧栏一直开着时是 null，顶栏不放这个钮。 */
    onOpenPane: (() -> Unit)?,
    onOpenSettings: () -> Unit,
    onOpenInstall: () -> Unit,
    onOpenLogin: (String) -> Unit,
    /** 打开远程主机设置页（手机上没有 Debian 环境时连远程主机）。 */
    onOpenRemoteHosts: () -> Unit = {},
    /** 打开后台任务面板，参数是对话的 key。 */
    onOpenTasks: (String) -> Unit = {},
    /** 只有协同工作板时从任务条一步直达看板页，参数是对话的 key。 */
    onOpenSwarm: (String) -> Unit = onOpenTasks,
    /** 只有多代理执行树时从任务条一步直达看板页，参数是对话的 key。 */
    onOpenAgentTree: (String) -> Unit = onOpenTasks,
    /** 打开对话产物页，参数是对话的 key。 */
    onOpenArtifacts: (String) -> Unit = {},
    /** 打开子代理查看页：对话的 key、发起子代理的那一步（tool_use id）。 */
    onOpenSubagent: (String, String) -> Unit = { _, _ -> },
    /** 侧栏开着：聊天页被推到一边，等用户回应的请求先不弹，收起侧栏后再弹。 */
    paneOpen: Boolean = false,
    onOpenClaudeConfig: ((Conversation, ClaudeConfigCommand) -> Unit)? = null,
) {
    val conversations = LocalConversations.current
    val deviceSettings = LocalDeviceSettings.current
    val conversation = conversations.current
    val find = remember(conversation) { ChatFindState() }
    val listState = remember(conversation) { LazyListState() }
    // 对话能不能显示：要靠 Debian 的主机等它就绪，直连的远程主机不用
    val usable = deviceSettings.usable(conversation.backend)
    SyncChatEntry(deviceSettings = deviceSettings, conversation = conversation, usable = usable)
    val pageBackdrop = rememberPageBackdrop()
    // 跨对话保持远程目录选择器打开序号单调递增；其他流转态随对话切换自动重置
    val remoteCwdKeys = remember { RemoteCwdKeyCounter() }
    val flow = remember(conversation) { ChatFlowState(remoteCwdKeys) }
    val mcp = remember(conversation) { McpPanelState(conversationMcp(conversation)) }
    val mcpAvailable = usable && Harnesses.desc(conversation.harness).caps.mcpPanel
    val context = LocalContext.current
    // 不以 conversation 为键：切对话时退场动画沿用上一次实测底栏高度，避免瞬间归零下坠
    val backToBottom = remember { BackToBottomOverlayState() }
    val bottomBarHeightPx = remember(backToBottom) { { backToBottom.bottomBarHeightPx } }
    // 挂在 Scaffold 外侧：Miuix 弹层（OverlayDialog / BottomSheetOverlayLayout，含计划审批页）
    // 在 Scaffold 的 MiuixPopupHost 内渲染，放内侧会收不到这些会话级上下文。
    val remoteDirTransition = remember(conversation) { MutableTransitionState(false) }
    val reloginTransition = remember(conversation) { MutableTransitionState(false) }
    val remoteDirVisible = flow.overlay is ChatOverlay.RemoteDirPicker
    val reloginVisible = flow.overlay is ChatOverlay.Relogin
    remoteDirTransition.targetState = remoteDirVisible
    reloginTransition.targetState = reloginVisible
    val overlayOccludesChat =
        (remoteDirVisible &&
            remoteDirTransition.currentState &&
            remoteDirTransition.targetState &&
            remoteDirTransition.isIdle) ||
            (reloginVisible &&
                reloginTransition.currentState &&
                reloginTransition.targetState &&
                reloginTransition.isIdle)
    CompositionLocalProvider(
        LocalChatBottomBarHeightPx provides bottomBarHeightPx,
        LocalToolDetailContext provides remember(conversation) { ToolDetailContext(conversation) },
        LocalOpenConversationLink provides rememberOpenConversationLink(conversation),
    ) {
        Box(Modifier.fillMaxSize()) {
            ProvidePageOcclusion(occluded = overlayOccludesChat) {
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
                            artifactCount = conversation.artifacts.size,
                            onArtifacts = openArtifactsAction,
                            onCopyLink = copySessionLinkAction(context, conversation.sessionLink),
                        ) {
                            ChatTopBarTitle(conversation = conversation, usable = usable)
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
                                onOpenTasks = onOpenTasks,
                                onOpenSwarm = onOpenSwarm,
                                onOpenAgentTree = onOpenAgentTree,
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
                            )
                            // 叠在 pageBlurSource 外面，经外层 PageBlurHost 自动取 pageBackdrop，和顶栏圆钮是同一套毛玻璃材质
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
        }
    }
}

/** 聊天页主区域：可用时渲染对话正文与底栏，否则渲染录进页面背景的断连或环境不可用提示。 */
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
    onOpenTasks: (String) -> Unit,
    onOpenSwarm: (String) -> Unit,
    onOpenAgentTree: (String) -> Unit,
    onOpenSubagent: (String, String) -> Unit,
    onOpenClaudeConfig: ((Conversation, ClaudeConfigCommand) -> Unit)?,
    backToBottom: BackToBottomOverlayState,
    pageBackdrop: PageLayerBackdrop?,
) {
    if (usable) {
        // 换对话时这一块整个重建：ConversationBody 里记住的东西（草稿、消息操作、列表项和输入栏各控件的状态）都从头来
        key(conversation) {
            CompositionLocalProvider(
                LocalTextFinder provides find,
                LocalBackend provides conversation.backend,
                LocalImageContext provides
                    remember(conversation) { ImageLoadContext(conversation) },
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
                    onOpenTasks = onOpenTasks,
                    onOpenSwarm = onOpenSwarm,
                    onOpenAgentTree = onOpenAgentTree,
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

/** 有可结束的对话：当前主机可用且中枢报告存在可结束的存活进程或外部占用。 */
private fun canEnd(usable: Boolean, conversation: Conversation): Boolean =
    usable && conversation.canEnd

/** 新对话发第一条消息前可改启动项（由中枢 `composer.can_edit_launch` 给出）。 */
private fun canEditLaunch(usable: Boolean, conversation: Conversation): Boolean =
    usable && conversation.canEditLaunch

@Composable
private fun SyncChatEntry(
    deviceSettings: DeviceSettingsStore,
    conversation: Conversation,
    usable: Boolean,
) {
    // 空白新对话没开成时由这里再开：进聊天页、设备可用状态变了、换了对话时。中枢晚起来时不另等它，
    // 它的第一份设备快照会换上新的空白对话（ConversationStore.renewBlank），这里跟着换了对话再开一次
    LaunchedEffect(conversation, usable) { if (usable) conversation.ensureOpened() }
    LaunchedEffect(deviceSettings, conversation.backend, conversation.harness, usable) {
        if (usable) deviceSettings.refreshClaudeDefaults(conversation.backend, conversation.harness)
    }
    val lifecycle = LocalLifecycleOwner.current.lifecycle
    LaunchedEffect(lifecycle, deviceSettings, conversation.backend, conversation.harness, usable) {
        if (!usable) return@LaunchedEffect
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
    onOpenTasks: (String) -> Unit,
    onOpenSwarm: (String) -> Unit,
    onOpenAgentTree: (String) -> Unit,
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
    // 回答流式输出时条目每秒变好几次；把 conversation.items 的订阅隔离在 ConversationMessagesLayer 内，
    // 保证流式出字只重组消息列表，不打脏底栏输入区与外层作用域；hasItems 同样走 whileStarted，避免与内层生命周期口径分裂
    val hasItems = whileStarted { conversation.hasItems }
    // 下面记住的这个对话的状态（草稿、消息操作、Markdown 缓存、引用路径等）不另以 conversation 做键：
    // ConversationBody 只在 ChatScreen 的 key(conversation) 里调用，换了对话整块重建，这些状态跟着换一套
    // 每一组步骤拿到的是同一个函数，列表里的步骤组不因上层重组而跟着重组
    val latestOpenSubagent by rememberUpdatedState(onOpenSubagent)
    val openSubagent = remember { { id: String -> latestOpenSubagent(conversation.key, id) } }
    // 输入栏的内容（文字、图片、附带的路径）是这个对话的草稿，由 ComposerDrafts 按对话保管：切走再回来、Zeta 重开后都还在
    val draft = remember { drafts.of(conversation) }
    val input = draft.input
    val uploads = draft.uploads
    val markdownCache = remember { StreamingMarkdownStateCache() }
    val expandedThinking = remember { ExpandedThinkingTracker() }
    val scope = rememberCoroutineScope()
    // 附件菜单里的“文件夹”“输入路径”：引用 Linux 里本来就有的路径
    val pathAttach = remember { PathAttach() }
    // 选的、分享来的文件复制进对话所在的主机，让 Claude 用工具去读；图片另带一张缩小的随消息给模型先看。截屏只当图片附件。
    // 读图片、复制文件在草稿那边跑，切到别的对话也会做完，落进这份草稿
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
    // 编辑、重新生成、删除一轮、分支
    val actions = remember {
        MessageActions(conversations, bridge, platform, conversation, draft, scope)
    }
    val pickers = rememberAttachmentPickers(sink::addFiles)
    // 从外面送进来、定了放进这个对话的东西（分享、用 Zeta 打开、截屏）
    val incoming = conversations.incoming
    LaunchedEffect(incoming) {
        if (incoming == null) return@LaunchedEffect
        conversations.incoming = null
        sink.accept(incoming)
    }
    // 撤回的排队消息（点了它，或按了停止）：放回输入框，接在已有草稿前面
    LaunchedEffect(conversation.recalled) {
        conversation.takeRecalled()?.let(sink::putBack)
    }
    SaveDraft(drafts, draft, actions)
    val prompts = rememberPromptsUi(input)
    // 贴底跟随：内容增长时自动滚到底；用户向上拖动后停止，回到底部或点按钮后恢复；编辑消息期间不因列表裁短自动恢复
    val follow = rememberFollowBottom(listState, canAutoResume = { actions.editing == null })
    // 打开查找时退出编辑，避免两套底栏状态交错
    LaunchedEffect(find.active) { if (find.active) actions.cancelEdit() }
    // 长对话先只载入最近的一段，往上翻到顶附近时再接上更早的；“更早的记录”那行是列表的第一项
    val earlierPaging = rememberEarlierPaging(conversation, listState, onLoad = follow::pause)
    // 列表到底后接着上拖调起输入法，输入法开着时下拖收起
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
                onOpenTasks = onOpenTasks,
                onOpenSwarm = onOpenSwarm,
                onOpenAgentTree = onOpenAgentTree,
                onLocateWork = { row ->
                    locateWorkRow(conversation, actions, follow, listState, scope, row)
                },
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
                    // 登录状态查的是手机上的 CLI；远程主机上的登没登录，发了才知道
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
}

/** 仅包裹 pageBlurSource 节点的隔离作用域：静止冻结态切换与容器尺寸更新只重组这里，不波及底栏与消息列表。 */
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
    // 列表与纯底板录进 pageBackdrop；空状态页、底部浮层与回到底部按钮在录制范围之外，直接复用外层 pageBackdrop，避免自采样与双倍录制
    Box(
        Modifier.fillMaxSize()
            .onSizeChanged { containerSize = it }
            .pageBlurSource(backdrop, frozen = blurFrozen, fallbackColor = baseSurfaceColor()),
        content = content,
    )
}

/** 聊天主体布局：先测量底栏拿本帧精确像素高度，再同帧测量消息列表与空状态页，最后仍按「主体内容 → 底栏」叠放。 待回应弹层展开导致底栏暂不渲染时沿用上次实测高度，避免底层列表突然下坠。 */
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

/** 仅包裹消息列表与查找驱动的内层作用域：流式出字只让这里重组，输入栏与外层对话壳完全跳过。 */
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
    val items = whileStarted { conversation.listItems }
    DiscardFinishedMarkdownStates(markdownCache, items)
    // 按值比较：回答逐字增长时各轮能做的操作不变，TurnIndex 还是原来那个，屏幕上别的消息不跟着重组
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

/** 点击轮次占用状态条的「定位」入口时，在可见列表范围内滚到对应工作组顶部。 */
private fun locateWorkRow(
    conversation: Conversation,
    actions: MessageActions,
    follow: FollowBottom,
    listState: LazyListState,
    scope: CoroutineScope,
    row: Int,
) {
    val shownCount = actions.visible(conversation.items).size
    if (row !in 0 until shownCount) return
    val offset = if (conversation.earlier != null) 1 else 0
    follow.pause()
    scope.launch { listState.animateScrollToItem(row + offset) }
}
