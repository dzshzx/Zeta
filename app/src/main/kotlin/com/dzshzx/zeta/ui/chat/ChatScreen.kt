package com.dzshzx.zeta.ui.chat

import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.core.tween
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.scaleIn
import androidx.compose.animation.scaleOut
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxScope
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.WindowInsetsSides
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.ime
import androidx.compose.foundation.layout.navigationBars
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.text.input.setTextAndPlaceCursorAtEnd
import androidx.compose.foundation.verticalScroll
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.Stable
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.produceState
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.drawWithCache
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.input.nestedscroll.NestedScrollConnection
import androidx.compose.ui.input.nestedscroll.nestedScroll
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.IntOffset
import androidx.compose.ui.unit.IntSize
import androidx.compose.ui.unit.LayoutDirection
import androidx.compose.ui.unit.dp
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.repeatOnLifecycle
import com.dzshzx.zeta.core.AnswerItem
import com.dzshzx.zeta.core.AttachedPaths
import com.dzshzx.zeta.core.Backends
import com.dzshzx.zeta.core.ChatItem
import com.dzshzx.zeta.core.ComposerDraft
import com.dzshzx.zeta.core.ComposerDrafts
import com.dzshzx.zeta.core.Conversation
import com.dzshzx.zeta.core.CwdProblem
import com.dzshzx.zeta.core.DeviceSettingsStore
import com.dzshzx.zeta.core.EarlierState
import com.dzshzx.zeta.core.EnvController
import com.dzshzx.zeta.core.FileUpload
import com.dzshzx.zeta.core.HandoffCard
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.NoticeItem
import com.dzshzx.zeta.core.RemoteHosts
import com.dzshzx.zeta.core.ThoughtItem
import com.dzshzx.zeta.core.UserItem
import com.dzshzx.zeta.core.UserPrompt
import com.dzshzx.zeta.core.WallClock
import com.dzshzx.zeta.core.WorkItem
import com.dzshzx.zeta.core.conv.ComposerModelMenu
import com.dzshzx.zeta.core.hub.RemoteDirPickerMode
import com.dzshzx.zeta.core.userTurns
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.LocalAccounts
import com.dzshzx.zeta.ui.components.LocalConversations
import com.dzshzx.zeta.ui.components.LocalDeviceSettings
import com.dzshzx.zeta.ui.components.LocalDrafts
import com.dzshzx.zeta.ui.components.LocalHubBridge
import com.dzshzx.zeta.ui.components.LocalPlatform
import com.dzshzx.zeta.ui.components.SlideInPage
import com.dzshzx.zeta.ui.components.miuix.AnchoredMenu
import com.dzshzx.zeta.ui.components.miuix.ButtonBar
import com.dzshzx.zeta.ui.components.miuix.ButtonBarAction
import com.dzshzx.zeta.ui.components.miuix.ButtonRole
import com.dzshzx.zeta.ui.components.miuix.ClearGlassActionPill
import com.dzshzx.zeta.ui.components.miuix.ClearGlassButton
import com.dzshzx.zeta.ui.components.miuix.ConfirmDialog
import com.dzshzx.zeta.ui.components.miuix.DropdownPill
import com.dzshzx.zeta.ui.components.miuix.EdgeBarBackdropHost
import com.dzshzx.zeta.ui.components.miuix.IconActionButton
import com.dzshzx.zeta.ui.components.miuix.LoadingPlaceholder
import com.dzshzx.zeta.ui.components.miuix.MenuEntry
import com.dzshzx.zeta.ui.components.miuix.MenuItem
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.PageBlurHost
import com.dzshzx.zeta.ui.components.miuix.PageLayerBackdrop
import com.dzshzx.zeta.ui.components.miuix.PageMessage
import com.dzshzx.zeta.ui.components.miuix.PageTopBar
import com.dzshzx.zeta.ui.components.miuix.SquircleShape
import com.dzshzx.zeta.ui.components.miuix.TextInputDialog
import com.dzshzx.zeta.ui.components.miuix.TopBarMoreMenu
import com.dzshzx.zeta.ui.components.miuix.TypingRow
import com.dzshzx.zeta.ui.components.miuix.ZetaCorner
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import com.dzshzx.zeta.ui.components.miuix.baseSurfaceColor
import com.dzshzx.zeta.ui.components.miuix.bottomBarGlass
import com.dzshzx.zeta.ui.components.miuix.currentGlassBackdrop
import com.dzshzx.zeta.ui.components.miuix.pageBlurSource
import com.dzshzx.zeta.ui.components.miuix.rememberEdgeBarGlass
import com.dzshzx.zeta.ui.components.miuix.rememberPageBackdrop
import com.dzshzx.zeta.ui.components.rememberRetained
import com.dzshzx.zeta.ui.components.whileStarted
import com.dzshzx.zeta.ui.markdown.LocalTextFinder
import com.dzshzx.zeta.ui.markdown.StreamingMarkdownStateCache
import com.dzshzx.zeta.ui.pane.HostSwitcher
import com.dzshzx.zeta.ui.settings.choiceEntries
import com.dzshzx.zeta.ui.settings.harnessBadge
import com.dzshzx.zeta.ui.setup.LoginScreen
import com.dzshzx.zeta.ui.setup.RemoteDirPickerScreen
import com.dzshzx.zeta.ui.tasks.BackgroundTaskStrip
import java.util.UUID
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.collectLatest
import kotlinx.coroutines.flow.drop
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import top.yukonga.miuix.kmp.basic.Icon
import top.yukonga.miuix.kmp.basic.Scaffold
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

/**
 * 结束一个对话的确认框说明（结束一律先问，顶栏和侧栏同一条规则）：正在别处运行的（[external]）优先用中枢算好的 [HandoffCard.endSummary]，
 * 缺省（如侧栏未打开的外部会话）用「别处」；还在进行的（[busy]）一并停掉；闲着的只停掉背后的进程。
 */
fun endConfirmSummary(external: Boolean, handoff: HandoffCard?, busy: Boolean): String =
    if (external)
        handoff?.endSummary?.takeIf { it.isNotEmpty() }
            ?: Strings.chatEndSummaryAt(Strings.chatPlaceElsewhere())
    else if (busy) Strings.chatEndSummaryActive() else Strings.chatEndSummaryIdle()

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
    val platform = LocalPlatform.current
    val conversation = conversations.current
    val colors = MiuixTheme.colorScheme
    val find = remember(conversation) { ChatFindState() }
    val listState = remember(conversation) { LazyListState() }
    // 对话能不能显示：要靠 Debian 的主机等它就绪，直连的远程主机不用
    val usable = deviceSettings.usable(conversation.backend)
    SyncChatEntry(deviceSettings = deviceSettings, conversation = conversation, usable = usable)
    val pageBackdrop = rememberPageBackdrop()
    // MCP 服务器面板：只在 Claude Code 对话里有，换对话时连状态一起换
    var viewingMcp by remember(conversation) { mutableStateOf(false) }
    val mcp = remember(conversation) { McpPanelState(conversationMcp(conversation)) }
    val mcpAvailable = usable && Harnesses.desc(conversation.harness).caps.mcpPanel
    val context = LocalContext.current
    // 新对话启动项弹窗：发第一条消息前可改，换对话时收起
    var editingLaunch by remember(conversation) { mutableStateOf(false) }
    // 远程主机新对话工作目录选择器：换对话时收起
    var pickingRemoteCwd by remember(conversation) { mutableStateOf(false) }
    var remoteCwdOpenKey by remember { mutableStateOf(0) }
    // 结束确认框的说明，打开时定下（框开着时对话闲下来，说明也不跟着变）；null 是没开着
    var endSummary by remember(conversation) { mutableStateOf<String?>(null) }
    // 用量弹窗里点了「重新登录」、准备好了：盖上这台设备的登录页（和账号页里的重新登录同一个流程）
    var relogging by remember(conversation) { mutableStateOf(false) }
    // 不以 conversation 为键：切对话时退场动画沿用上一次实测底栏高度，避免瞬间归零下坠
    val backToBottom = remember { BackToBottomOverlayState() }
    // 待回应弹层收起状态：按当前对话记住，换对话自动展开；新请求到来时因 requestId 变化自动展开
    val promptMinimize = remember(conversation) { PromptMinimizeState() }
    val promptOpen =
        conversation.pending != null && !promptMinimize.isMinimized(conversation.pending)
    val bottomBarHeightPx = remember(backToBottom) { { backToBottom.bottomBarHeightPx } }
    CompositionLocalProvider(LocalChatBottomBarHeightPx provides bottomBarHeightPx) {
        Box(Modifier.fillMaxSize()) {
            Scaffold(
                modifier = Modifier.fillMaxSize(),
                containerColor = baseSurfaceColor(),
                contentWindowInsets =
                    WindowInsets.safeDrawing.only(
                        WindowInsetsSides.Top + WindowInsetsSides.Horizontal,
                    ),
                topBar = {
                    ChatTopBar(
                        backdrop = pageBackdrop,
                        listState = listState.takeIf { usable },
                        onOpenPane = onOpenPane,
                        onNewChat = conversations::startNew,
                        onEnd = {
                                endSummary =
                                    endConfirmSummary(
                                        conversation.blockedByExternal,
                                        conversation.handoffCard,
                                        conversation.active,
                                    )
                            }
                                .takeIf {
                                    canEnd(platform.environment, conversation)
                                },
                        onOpenSettings = onOpenSettings,
                        onFind = find::open.takeIf { usable && conversation.hasItems },
                        onLaunch =
                            { editingLaunch = true }.takeIf { canEditLaunch(usable, conversation) },
                        launchActive = conversation.hasLaunchOptions(),
                        onMcp = { viewingMcp = true }.takeIf { mcpAvailable },
                        artifactCount = conversation.artifacts.size,
                        onArtifacts = { onOpenArtifacts(conversation.key) },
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
                            padding = padding,
                            listState = listState,
                            find = find,
                            paneOpen = paneOpen,
                            overlayOpen =
                                paneOpen ||
                                    promptOpen ||
                                    endSummary != null ||
                                    (viewingMcp && mcpAvailable) ||
                                    editingLaunch ||
                                    pickingRemoteCwd ||
                                    relogging,
                            onOpenLogin = onOpenLogin,
                            onOpenInstall = onOpenInstall,
                            onOpenRemoteHosts = onOpenRemoteHosts,
                            onOpenSettings = onOpenSettings,
                            onOpenTasks = onOpenTasks,
                            onOpenSwarm = onOpenSwarm,
                            onOpenSubagent = onOpenSubagent,
                            onOpenClaudeConfig = onOpenClaudeConfig,
                            onRelogin = { relogging = true },
                            onPickRemoteCwd = {
                                remoteCwdOpenKey++
                                pickingRemoteCwd = true
                            },
                            promptMinimize = promptMinimize,
                            backToBottom = backToBottom,
                            pageBackdrop = pageBackdrop,
                        )
                        ChatScreenSheets(
                            conversation = conversation,
                            paneOpen = paneOpen,
                            promptMinimize = promptMinimize,
                            endSummary = endSummary,
                            onClearEndSummary = { endSummary = null },
                            viewingMcp = viewingMcp && mcpAvailable,
                            mcp = mcp,
                            onDismissMcp = { viewingMcp = false },
                            editingLaunch = editingLaunch,
                            usable = usable,
                            onDismissLaunch = { editingLaunch = false },
                        )
                        // 叠在 pageBlurSource 外面，经外层 PageBlurHost 自动取 pageBackdrop，和顶栏圆钮是同一套毛玻璃材质
                        BackToBottomOverlay(usable = usable, state = backToBottom)
                    }
                }
            }
            ChatRemoteDirPickerOverlay(
                conversation = conversation,
                visible = pickingRemoteCwd,
                openKey = remoteCwdOpenKey,
                onDismiss = { pickingRemoteCwd = false },
            )
            ChatReloginOverlay(conversation, relogging, onDismiss = { relogging = false })
        }
    }
}

/** 聊天页主区域：可用时渲染对话正文与底栏，否则渲染录进页面背景的断连或环境不可用提示。 */
@Composable
private fun ChatMainContent(
    conversation: Conversation,
    usable: Boolean,
    padding: PaddingValues,
    listState: LazyListState,
    find: ChatFindState,
    paneOpen: Boolean,
    overlayOpen: Boolean,
    onOpenLogin: (String) -> Unit,
    onOpenInstall: () -> Unit,
    onOpenRemoteHosts: () -> Unit,
    onOpenSettings: () -> Unit,
    onOpenTasks: (String) -> Unit,
    onOpenSwarm: (String) -> Unit,
    onOpenSubagent: (String, String) -> Unit,
    onOpenClaudeConfig: ((Conversation, ClaudeConfigCommand) -> Unit)?,
    onRelogin: () -> Unit,
    onPickRemoteCwd: () -> Unit,
    promptMinimize: PromptMinimizeState,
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
                    padding = padding,
                    listState = listState,
                    onOpenLogin = onOpenLogin,
                    find = find,
                    paneOpen = paneOpen,
                    overlayOpen = overlayOpen,
                    onOpenTasks = onOpenTasks,
                    onOpenSwarm = onOpenSwarm,
                    onOpenSubagent = onOpenSubagent,
                    onOpenClaudeConfig = onOpenClaudeConfig,
                    onRelogin = onRelogin,
                    onPickRemoteCwd = onPickRemoteCwd,
                    promptMinimize = promptMinimize,
                    backToBottom = backToBottom,
                    pageBackdrop = pageBackdrop,
                )
            }
        }
        return
    }
    val deviceSettings = LocalDeviceSettings.current
    Box(Modifier.fillMaxSize().pageBlurSource(pageBackdrop).background(baseSurfaceColor())) {
        if (deviceSettings.remoteHost(conversation.backend)?.connected == false) {
            DisconnectedMessage(conversation.backend, padding)
        } else {
            PhoneUnavailable(padding, onOpenInstall, onOpenRemoteHosts, onOpenSettings)
        }
    }
}

/** 对话所在设备的登录页（用量弹窗里「重新登录」打开）：返回时取消没走完的登录，和账号页一样。 */
@Composable
private fun ChatReloginOverlay(
    conversation: Conversation,
    visible: Boolean,
    onDismiss: () -> Unit,
) {
    val accounts = LocalAccounts.current
    val leave = {
        accounts.accounts(conversation.backend, conversation.harness).login.cancel()
        onDismiss()
    }
    SlideInPage(visible, onBack = leave) {
        LoginScreen(
            backend = conversation.backend,
            harness = conversation.harness,
            onBack = onDismiss,
        )
    }
}

@Composable
private fun ChatRemoteDirPickerOverlay(
    conversation: Conversation,
    visible: Boolean,
    openKey: Int,
    onDismiss: () -> Unit,
) {
    val conversations = LocalConversations.current
    SlideInPage(visible, onBack = onDismiss) {
        RemoteDirPickerScreen(
            backend = conversation.backend,
            mode = RemoteDirPickerMode.NewChat,
            initialPath = conversation.cwd,
            openKey = openKey,
            active = visible,
            onSelected = { picked ->
                onDismiss()
                conversations.startNew(picked)
            },
            onBack = onDismiss,
        )
    }
}

/** 有可结束的对话：环境就绪，且不是空的新对话。 */
private fun canEnd(environment: EnvController, conversation: Conversation): Boolean =
    environment.ready && (conversation.sessionId != null || conversation.hasItems)

/** 新对话发第一条消息前可改启动项。 */
private fun canEditLaunch(usable: Boolean, conversation: Conversation): Boolean =
    usable && conversation.canSwitchHarness

/** 顶栏中间内容：空新对话放最高层的主机切换胶囊，有内容或不可用时显示标题/模型。 */
@Composable
private fun ChatTopBarTitle(conversation: Conversation, usable: Boolean) {
    if (usable && !conversation.hasItems && !conversation.loadingHistory) {
        HostSwitcher()
    } else {
        ChatHeader(conversation = conversation)
    }
}

/**
 * 聊天页顶栏：共用的玻璃小顶栏（[PageTopBar]；左边历史对话，右边“更多”菜单，都是玻璃圆钮），标题位置放 [title]。页面录进了 [backdrop]
 * 时是渐进模糊的玻璃，聊天列表离开顶部时显出（[listState] 为 null 时不显）。
 */
@Composable
private fun ChatTopBar(
    backdrop: PageLayerBackdrop?,
    listState: LazyListState?,
    onOpenPane: (() -> Unit)?,
    onNewChat: () -> Unit,
    /** 结束当前对话；没有可结束的（空的新对话）时为 null。 */
    onEnd: (() -> Unit)?,
    onOpenSettings: () -> Unit,
    onFind: (() -> Unit)?,
    /** 打开新对话启动项弹窗；不可编辑时为 null，菜单里没有这一项。 */
    onLaunch: (() -> Unit)?,
    launchActive: Boolean,
    /** 打开 MCP 服务器面板；不是 Claude Code 对话时为 null，菜单里没有这一项。 */
    onMcp: (() -> Unit)?,
    /** 对话产物的个数；有产物时菜单里才有打开产物页 [onArtifacts] 的那一项。 */
    artifactCount: Int,
    onArtifacts: () -> Unit,
    /** 把会话链接放进剪贴板；还没有会话号（空白新对话）时为 null，菜单里没有这一项。 */
    onCopyLink: (() -> Unit)?,
    title: @Composable () -> Unit,
) {
    val scrolled by remember(listState) { derivedStateOf { listState?.canScrollBackward == true } }
    PageTopBar(
        title = "",
        isContentScrolled = scrolled,
        backdrop = backdrop,
        centeredTitle = true,
        navigationIcon = {
            onOpenPane?.let {
                IconActionButton(
                    MiuixSymbolIcons.Sidebar,
                    Strings.chatHistory(),
                    onClick = it,
                )
            }
        },
        actions = {
            val entries =
                overflowEntries(
                    onNewChat = onNewChat,
                    onEnd = onEnd,
                    onOpenSettings = onOpenSettings,
                    onFind = onFind,
                    onLaunch = onLaunch,
                    launchActive = launchActive,
                    onMcp = onMcp,
                    artifactCount = artifactCount,
                    onArtifacts = onArtifacts,
                    onCopyLink = onCopyLink,
                )
            TopBarMoreMenu(entries)
        },
        titleContent = title,
    )
}

/** 当前对话所在的远程主机「连接」关着（[DeviceSettingsStore.setConnected]）：说一声，点「连接」马上连回去、接着看这个对话。 */
@Composable
private fun DisconnectedMessage(backend: String, padding: PaddingValues) {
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
private fun ConversationBody(
    conversation: Conversation,
    padding: PaddingValues,
    listState: LazyListState,
    onOpenLogin: (String) -> Unit,
    find: ChatFindState,
    paneOpen: Boolean,
    overlayOpen: Boolean,
    onOpenTasks: (String) -> Unit,
    onOpenSwarm: (String) -> Unit,
    onOpenSubagent: (String, String) -> Unit,
    onOpenClaudeConfig: ((Conversation, ClaudeConfigCommand) -> Unit)?,
    onRelogin: () -> Unit,
    onPickRemoteCwd: () -> Unit,
    promptMinimize: PromptMinimizeState,
    backToBottom: BackToBottomOverlayState,
    pageBackdrop: PageLayerBackdrop?,
) {
    val conversations = LocalConversations.current
    val deviceSettings = LocalDeviceSettings.current
    val drafts = LocalDrafts.current
    val platform = LocalPlatform.current
    val bridge = LocalHubBridge.current
    // 回答流式输出时条目每秒变好几次；界面看不见时这一整页不跟着重组、测量（贴底跟随还会强制测量列表）
    val items = whileStarted { conversation.items }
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
    DiscardFinishedMarkdownStates(markdownCache, items)
    SaveDraft(drafts, draft, actions)
    val prompts = rememberPromptsUi(input)
    // 按值比较：回答逐字增长时各轮能做的操作不变，TurnIndex 还是原来那个，屏幕上别的消息不跟着重组
    val turnList = remember(items) { userTurns(items) }
    val turns = remember(turnList) { TurnIndex(turnList) }
    val shown = actions.visible(items)
    val leading = if (conversation.earlier != null) 1 else 0
    // 贴底跟随：内容增长时自动滚到底；用户向上拖动后停止，回到底部或点按钮后恢复；编辑消息期间不因列表裁短自动恢复
    val follow = rememberFollowBottom(listState, canAutoResume = { actions.editing == null })
    // 打开查找时退出编辑，避免两套底栏状态交错
    LaunchedEffect(find.active) { if (find.active) actions.cancelEdit() }
    // 长对话先只载入最近的一段，往上翻到顶附近时再接上更早的；“更早的记录”那行是列表的第一项
    val earlierPaging = rememberEarlierPaging(conversation, listState, onLoad = follow::pause)
    // 列表到底后接着上拖调起输入法，输入法开着时下拖收起
    val composerFocus = remember { FocusRequester() }
    val swipeKeyboard = rememberSwipeKeyboard(composerFocus)
    KeepReadingPosition(listState, shown.firstOrNull()?.id) { key ->
        listIndexOf(shown, key, leading)
    }
    val bottomBarHeightPx = remember(backToBottom) { { backToBottom.bottomBarHeightPx } }
    ChatFindDriver(
        find = find,
        items = shown,
        listState = listState,
        leading = leading,
        topInset = padding.calculateTopPadding(),
        bottomInsetPx = bottomBarHeightPx,
        onJump = follow::pause,
    )
    LoadEarlierWhileFinding(find, conversation)

    // 记住同一份：列表里各条消息的内容不因上层重组而换成新的、跟着重组
    val rows =
        remember(
            conversation,
            turns,
            actions,
            find,
            prompts,
            markdownCache,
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
            )
        }
    val hasItems = rememberUpdatedState(items.isNotEmpty())
    LaunchedEffect(follow, listState, backToBottom) {
        backToBottom.onClick = follow::resume
        snapshotFlow { !follow.following && listState.canScrollForward && hasItems.value }
            .collect { backToBottom.visible = it }
    }
    DisposableEffect(backToBottom) { onDispose { backToBottom.visible = false } }
    Box(modifier = Modifier.fillMaxSize().findViewport(find)) {
        val showEmpty = !conversation.loadingHistory && items.isEmpty()
        var containerSize by remember { mutableStateOf(IntSize.Zero) }
        val blurFrozen =
            rememberChatBlurFrozen(
                backdrop = pageBackdrop,
                conversation = conversation,
                listState = listState,
                items = items,
                shown = shown,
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
            )
        // 列表与纯底板录进 pageBackdrop；空状态页、底部浮层与回到底部按钮在录制范围之外，直接复用外层 pageBackdrop，避免自采样与双倍录制
        Box(
            Modifier.fillMaxSize()
                .onSizeChanged { containerSize = it }
                .pageBlurSource(pageBackdrop, frozen = blurFrozen)
                .background(baseSurfaceColor()),
        ) {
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
        if (showEmpty) {
            val emptyPadding =
                rememberBottomBarPadding(
                    base = padding,
                    bottomExtra = 24.dp,
                    bottomPx = bottomBarHeightPx,
                )
            EmptyState(
                conversation = conversation,
                cwd = conversation.cwd,
                // 登录状态查的是手机上的 CLI；远程主机上的登没登录，发了才知道
                needsLogin =
                    conversation.backend == Backends.LOCAL &&
                        platform.environment.loggedOut(conversation.harness),
                onLogin = onOpenLogin,
                onChangeCwd = { conversations.startNew(it) },
                onPickRemoteCwd = onPickRemoteCwd,
                contentPadding = emptyPadding,
            )
        }
        ConversationBottomOverlay(
            conversation = conversation,
            items = items,
            draft = draft,
            actions = actions,
            follow = follow,
            prompts = prompts,
            pathAttach = pathAttach,
            pickers = pickers,
            sink = sink,
            find = find,
            paneOpen = paneOpen,
            onOpenTasks = onOpenTasks,
            onOpenSwarm = onOpenSwarm,
            composerFocus = composerFocus,
            onOpenClaudeConfig = onOpenClaudeConfig,
            onRelogin = onRelogin,
            promptMinimize = promptMinimize,
            backToBottom = backToBottom,
            pageBackdrop = pageBackdrop,
        )
    }
    MessageActionDialogs(actions)
    IntakeProblemsDialog(sink)
    SavedPromptsDialogs(prompts)
    AttachPathDialogs(pathAttach, conversation, onAttach = uploads::addPath)
}

/** 叠在 pageBlurSource 外面的底部容器：查找栏、外部会话卡、待回应收起条或输入区；毛玻璃关闭时垫底部渐隐兜底。 */
@Composable
private fun BoxScope.ConversationBottomOverlay(
    conversation: Conversation,
    items: List<ChatItem>,
    draft: ComposerDraft,
    actions: MessageActions,
    follow: FollowBottom,
    prompts: PromptsUi,
    pathAttach: PathAttach,
    pickers: AttachmentPickers,
    sink: IntakeSink,
    find: ChatFindState,
    paneOpen: Boolean,
    onOpenTasks: (String) -> Unit,
    onOpenSwarm: (String) -> Unit,
    composerFocus: FocusRequester,
    onOpenClaudeConfig: ((Conversation, ClaudeConfigCommand) -> Unit)?,
    onRelogin: () -> Unit,
    promptMinimize: PromptMinimizeState,
    backToBottom: BackToBottomOverlayState,
    pageBackdrop: PageLayerBackdrop?,
) {
    val pending = conversation.pending
    val promptMinimized = promptMinimize.isMinimized(pending)
    // 待回应弹层展开且侧栏未遮挡时底栏退让，避免悬浮卡片底边缝隙露出一截收起条或无用输入框
    if (
        pending != null &&
            !promptMinimized &&
            !paneOpen &&
            !find.active &&
            !conversation.blockedByExternal
    ) {
        return
    }
    val bottomGlass = pageBackdrop?.let { rememberEdgeBarGlass(it) }
    val fallbackFade = if (bottomGlass == null) Modifier.bottomEdgeFade() else Modifier
    // 侧栏展开时忽略全局软键盘高度，避免侧栏搜索弹出键盘把右侧被推开的聊天输入栏一并顶起
    val bottomInsets =
        if (paneOpen) {
            WindowInsets.navigationBars.only(WindowInsetsSides.Bottom)
        } else {
            WindowInsets.safeDrawing.only(WindowInsetsSides.Bottom)
        }
    Box(modifier = Modifier.align(Alignment.BottomCenter).fillMaxWidth().then(fallbackFade)) {
        if (bottomGlass != null) {
            // 渐进模糊铺在独立兄弟背景层并贴齐输入浮岛上沿，绝不能挂在包含子内容的父 Box 上防自采样死循环
            Box(Modifier.matchParentSize().bottomBarGlass(bottomGlass))
        }
        EdgeBarBackdropHost(bottomGlass?.buttons) {
            val bottomModifier =
                Modifier.onSizeChanged { backToBottom.bottomBarHeightPx = it.height }
                    .windowInsetsPadding(bottomInsets)
                    .windowInsetsPadding(
                        WindowInsets.safeDrawing.only(WindowInsetsSides.Horizontal),
                    )
                    .padding(start = 12.dp, end = 12.dp, top = 4.dp, bottom = 8.dp)
            when {
                find.active ->
                    ChatFindBar(
                        find = find,
                        earlierLeft = conversation.skippedHistory,
                        earlierProblem =
                            (conversation.earlierState as? EarlierState.Failed)?.message,
                        modifier = bottomModifier,
                        backEnabled = !paneOpen,
                    )
                conversation.blockedByExternal ->
                    ExternalSessionNotice(conversation, modifier = bottomModifier)
                pending != null ->
                    PendingPromptBar(
                        prompt = pending,
                        onExpand = promptMinimize::expand,
                        modifier = bottomModifier,
                    )
                else ->
                    ConversationInput(
                        conversation = conversation,
                        items = items,
                        draft = draft,
                        actions = actions,
                        follow = follow,
                        prompts = prompts,
                        pathAttach = pathAttach,
                        onPickImages = pickers.pickImages,
                        onTakePhoto = pickers.takePhoto,
                        onPickFiles = pickers.pickFiles,
                        onRemoveFile = sink::remove,
                        onOpenTasks = onOpenTasks,
                        onOpenSwarm = onOpenSwarm,
                        composerFocus = composerFocus,
                        onOpenClaudeConfig = onOpenClaudeConfig,
                        onRelogin = onRelogin,
                        modifier = bottomModifier,
                    )
            }
        }
    }
}

/** 消息 [key] 在聊天列表里是第几项（前面有 [leading] 项不是消息）；不在了是 -1。 */
private fun listIndexOf(shown: List<ChatItem>, key: Any, leading: Int): Int =
    shown.indexOfFirst { it.id == key }.let { if (it < 0) -1 else it + leading }

/** 查找查整个对话：打开查找栏时把还没载入的更早记录一次载完（整份记录只读一遍），之后只在载入的内容里查。 没读成就停下，查找栏里说明；点“更早的记录”那行重试成功后接着载。 */
@Composable
private fun LoadEarlierWhileFinding(find: ChatFindState, conversation: Conversation) {
    LaunchedEffect(find.active) {
        if (!find.active) return@LaunchedEffect
        snapshotFlow {
            conversation.earlier.takeIf {
                conversation.earlierState == EarlierState.Idle && !conversation.loadingHistory
            }
        }
            .collect { if (it != null) conversation.loadEarlier(rest = true) }
    }
}

/** 输入栏上面那一块：载入历史时转圈，有内容就是聊天列表（空对话页作为兄弟层叠在 pageBlurSource 之外）。 */
@Composable
private fun ChatContent(
    conversation: Conversation,
    shown: List<ChatItem>,
    listState: LazyListState,
    padding: PaddingValues,
    bottomBarHeightPx: () -> Int,
    earlierPaging: NestedScrollConnection,
    swipeKeyboard: NestedScrollConnection,
    follow: FollowBottom,
    rows: ChatRows,
) {
    if (conversation.loadingHistory) {
        val loadingPadding = rememberBottomBarPadding(base = padding, bottomPx = bottomBarHeightPx)
        LoadingPlaceholder(Modifier.padding(loadingPadding), fill = true)
    } else {
        val listPadding =
            rememberBottomBarPadding(
                base = padding,
                topExtra = 4.dp,
                bottomExtra = 16.dp,
                bottomPx = bottomBarHeightPx,
            )
        ConversationList(
            conversation = conversation,
            items = shown,
            shown = shown,
            listState = listState,
            contentPadding = listPadding,
            earlierPaging = earlierPaging,
            swipeKeyboard = swipeKeyboard,
            follow = follow,
            rows = rows,
        )
    }
}

/** 未弹键盘时托在屏幕底边与输入栏下半截之间的轻渐隐，遮住手势条后的碎字而不盖住输入栏上方；弹键盘后直接透出悬浮卡片。 */
@Composable
private fun Modifier.bottomEdgeFade(): Modifier {
    val surface = baseSurfaceColor()
    val ime = WindowInsets.ime
    val navBars = WindowInsets.navigationBars
    return drawWithCache {
        val fadeHeight = (navBars.getBottom(this) + 48.dp.toPx()).coerceAtMost(size.height)
        val top = size.height - fadeHeight
        val brush =
            if (fadeHeight > 0f) {
                Brush.verticalGradient(
                    0f to Color.Transparent,
                    0.72f to surface.copy(alpha = 0.92f),
                    1f to surface,
                    startY = top,
                    endY = size.height,
                )
            } else null
        onDrawBehind {
            if (brush == null || ime.getBottom(this) > 0) return@onDrawBehind
            drawRect(brush = brush, topLeft = Offset(0f, top), size = Size(size.width, fadeHeight))
        }
    }
}

@Composable
private fun rememberBottomBarPadding(
    base: PaddingValues,
    topExtra: Dp = 0.dp,
    bottomExtra: Dp = 0.dp,
    bottomPx: () -> Int,
): PaddingValues {
    val density = LocalDensity.current
    return remember(base, topExtra, bottomExtra, bottomPx, density) {
        DynamicBottomPadding(base, topExtra, bottomExtra, bottomPx, density)
    }
}

/** 在测量阶段才读取动态底栏像素高度的留白，避免键盘动画或输入增高时触发列表与空状态页逐帧重组。 */
@Stable
private class DynamicBottomPadding(
    private val base: PaddingValues,
    private val topExtra: Dp,
    private val bottomExtra: Dp,
    private val bottomPx: () -> Int,
    private val density: Density,
) : PaddingValues {
    override fun calculateLeftPadding(layoutDirection: LayoutDirection): Dp =
        base.calculateLeftPadding(layoutDirection)

    override fun calculateTopPadding(): Dp = base.calculateTopPadding() + topExtra

    override fun calculateRightPadding(layoutDirection: LayoutDirection): Dp =
        base.calculateRightPadding(layoutDirection)

    override fun calculateBottomPadding(): Dp = with(density) { bottomPx().toDp() } + bottomExtra
}

/** 聊天页顶层弹层（审批、结束确认、MCP 面板、启动项）：挂在 PageBlurHost 内以复用页面背景。 */
@Composable
private fun ChatScreenSheets(
    conversation: Conversation,
    paneOpen: Boolean,
    promptMinimize: PromptMinimizeState,
    endSummary: String?,
    onClearEndSummary: () -> Unit,
    viewingMcp: Boolean,
    mcp: McpPanelState,
    onDismissMcp: () -> Unit,
    editingLaunch: Boolean,
    usable: Boolean,
    onDismissLaunch: () -> Unit,
) {
    val conversations = LocalConversations.current
    PromptSheet(
        prompt = conversation.pending.takeUnless { paneOpen },
        onReply = conversation::reply,
        onElicit = conversation::answerElicitation,
        harness = conversation.harness,
        minimized = promptMinimize.isMinimized(conversation.pending),
        onMinimize = { conversation.pending?.let(promptMinimize::minimize) },
    )
    val shownEndSummary = rememberRetained(endSummary)
    ConfirmDialog(
        show = endSummary != null,
        title = Strings.chatEndTitle(),
        summary = shownEndSummary,
        confirmText = Strings.chatEnd(),
        destructive = true,
        onConfirm = {
            onClearEndSummary()
            if (conversations.current === conversation) conversations.endCurrent()
        },
        onDismissRequest = onClearEndSummary,
    )
    McpSheet(show = viewingMcp, state = mcp, onDismissRequest = onDismissMcp)
    ConversationLaunchDialog(
        conversation = conversation,
        open = editingLaunch,
        available = usable,
        onDismiss = onDismissLaunch,
    )
}

/** 叠在 pageBlurSource 外面的回到底部玻璃圆钮，按底部栏实测高度紧贴其右上方。 */
@Composable
private fun BoxScope.BackToBottomOverlay(usable: Boolean, state: BackToBottomOverlayState) {
    BackToBottomButton(
        visible = usable && state.visible,
        onClick = state.onClick,
        modifier =
            Modifier.align(Alignment.BottomEnd)
                .windowInsetsPadding(WindowInsets.safeDrawing.only(WindowInsetsSides.Horizontal))
                .padding(end = 12.dp, bottom = 8.dp)
                .offset { IntOffset(0, -state.bottomBarHeightPx) },
    )
}

/** 跨出 pageBlurSource 给外层回到底部按钮同步显示状态和底部栏高度。 */
@Stable
private class BackToBottomOverlayState {
    var visible by mutableStateOf(false)
    var onClick: () -> Unit by mutableStateOf({})
    var bottomBarHeightPx by mutableIntStateOf(0)
}

/** 记录用户主动收起哪一条待回应弹层；新请求（requestId 不同）到来时自动恢复展开。 */
@Stable
private class PromptMinimizeState {
    var minimizedRequestId by mutableStateOf<String?>(null)
        private set

    fun isMinimized(prompt: UserPrompt?): Boolean =
        prompt != null && minimizedRequestId == prompt.requestId

    fun minimize(prompt: UserPrompt) {
        minimizedRequestId = prompt.requestId
    }

    fun expand() {
        minimizedRequestId = null
    }
}

/** 不贴底时浮在列表底部的“回到底部”按钮：与底栏圆钮同尺寸（36dp）、同透明液态玻璃材质。 */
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
        ClearGlassButton(
            onClick = onClick,
            backdrop = currentGlassBackdrop(),
            size = BarButtonSize,
        ) {
            Icon(
                imageVector = ZetaIcons.ArrowDown,
                contentDescription = Strings.chatScrollToBottom(),
                modifier = Modifier.size(BarIconSize),
                tint = MiuixTheme.colorScheme.onBackground,
            )
        }
    }
}

/** 聊天列表里画一条消息要用的东西：这个对话、各轮能做的操作、Markdown 缓存和打开子代理查看页。 */
private class ChatRows(
    val conversation: Conversation,
    val turns: TurnIndex,
    val actions: MessageActions,
    val find: ChatFindState,
    val prompts: PromptsUi,
    val markdownCache: StreamingMarkdownStateCache,
    val openSubagent: (String) -> Unit,
)

/** 有内容的对话：“更早的记录”那行、各条消息，在等输出时最后是等待行。 */
@Composable
private fun ConversationList(
    conversation: Conversation,
    items: List<ChatItem>,
    shown: List<ChatItem>,
    listState: LazyListState,
    contentPadding: PaddingValues,
    earlierPaging: NestedScrollConnection,
    swipeKeyboard: NestedScrollConnection,
    follow: FollowBottom,
    rows: ChatRows,
) {
    // 每秒看一次离上次输出多久，够长要显示时才有值：回答流式输出时这一页不因它重组；退到后台时暂停计时
    val lifecycle = LocalLifecycleOwner.current.lifecycle
    val idleSeconds by
        produceState<Int?>(null, conversation.busy, lifecycle) {
            value = null
            if (!conversation.busy) return@produceState
            lifecycle.repeatOnLifecycle(Lifecycle.State.STARTED) {
                while (conversation.busy) {
                    value =
                        conversation.lastActivityAt
                            ?.let { ((WallClock.millis() - it) / 1000).toInt() }
                            ?.takeIf { it >= IdleHintSeconds }
                    delay(1000)
                }
            }
        }
    val statusText = conversation.status ?: idleSeconds?.let { Strings.chatWaitedSeconds(it) }
    val waiting = showsWaiting(conversation, items.last(), statusText)
    LazyColumn(
        state = listState,
        modifier = Modifier.fillMaxSize().nestedScroll(earlierPaging).nestedScroll(swipeKeyboard),
        contentPadding = contentPadding,
    ) {
        conversation.earlier?.let { earlier ->
            item(key = EarlierRowKey, contentType = EarlierRowKey) {
                EarlierHistoryRow(
                    skipped = earlier,
                    state = conversation.earlierState,
                    onLoad = {
                        follow.pause()
                        conversation.loadEarlier()
                    },
                )
            }
        }
        items(shown, key = { it.id }, contentType = { it::class }) { item -> ChatRow(item, rows) }
        if (waiting) item(key = CHAT_WAITING_ITEM_KEY) { TypingRow(statusText) }
    }
}

/** 要不要在列表末尾显示等待行：这一轮在跑，又看不出在出东西（有状态说明，或最后一条不是正在写的回答、正在跑的步骤）。 等的是用户自己（确认或提问弹层开着）时不算"已等待"。 */
private fun showsWaiting(conversation: Conversation, last: ChatItem, statusText: String?): Boolean {
    if (!conversation.busy || conversation.pending != null) return false
    if (statusText != null) return true
    val producing =
        (last is AnswerItem && last.streaming) ||
            (last is ThoughtItem && last.streaming) ||
            (last is WorkItem && last.running)
    return !producing
}

/** 聊天列表里的一条：提问气泡、回答、一组步骤或提示，后面跟着这一轮能做的操作。 */
@Composable
private fun ChatRow(item: ChatItem, rows: ChatRows) {
    val conversation = rows.conversation
    val turns = rows.turns
    val actions = rows.actions
    when (item) {
        is UserItem -> {
            val turn =
                turns.byUser[item.id]?.takeIf {
                    it.user.rewindable && conversation.canRewind && actions.editing == null
                }
            UserBubble(
                item,
                editing = actions.editing?.user?.id == item.id,
                onEdit =
                    turn?.let {
                        {
                            rows.find.close()
                            actions.beginEdit(it)
                        }
                    },
                onDelete = turn?.let { { actions.askDelete(it) } },
                onSave = { rows.prompts.saveMessage(item.text) }.takeIf { item.text.isNotBlank() },
            )
        }
        is AnswerItem ->
            AnswerBlock(
                item,
                rows.markdownCache,
                actions = {
                    ReadAloudButton(item)
                    TurnActionButtons(item.id, turns, conversation, actions)
                },
            )
        is ThoughtItem ->
            Column {
                ThoughtBlock(item, rows.markdownCache)
                TurnActionRow(item.id, turns, conversation, actions)
            }
        is WorkItem ->
            Column {
                WorkGroup(item, onOpenSubagent = rows.openSubagent)
                TurnActionRow(item.id, turns, conversation, actions)
            }
        is NoticeItem ->
            Column {
                NoticeRow(item)
                TurnActionRow(item.id, turns, conversation, actions)
            }
    }
}

/** 输入区：后台屏幕、后台任务、待办、编辑和排队几条横条，下面是输入栏，加上用量对话框。 */
@Composable
private fun ConversationInput(
    conversation: Conversation,
    items: List<ChatItem>,
    draft: ComposerDraft,
    actions: MessageActions,
    follow: FollowBottom,
    prompts: PromptsUi,
    pathAttach: PathAttach,
    onPickImages: () -> Unit,
    onTakePhoto: () -> Unit,
    onPickFiles: () -> Unit,
    onRemoveFile: (FileUpload) -> Unit,
    onOpenTasks: (String) -> Unit,
    onOpenSwarm: (String) -> Unit,
    composerFocus: FocusRequester,
    onOpenClaudeConfig: ((Conversation, ClaudeConfigCommand) -> Unit)?,
    onRelogin: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val deviceSettings = LocalDeviceSettings.current
    val drafts = LocalDrafts.current
    val input = draft.input
    val attachments = draft.attachments
    val uploads = draft.uploads
    Column(modifier = modifier) {
        var viewingUsage by remember { mutableStateOf(false) }
        var viewingCpu by remember { mutableStateOf(false) }
        // 负载标识只在对话里有了消息以后显示、去问：还没发过消息的新对话不为它连主机
        val hasMessages = items.isNotEmpty()
        val hostCpu = rememberHostCpu(conversation.backend, active = hasMessages)
        AgentDisplayRow(conversation, Modifier.padding(bottom = 6.dp))
        BackgroundTaskStrip(
            conversation,
            onOpen = { onOpenTasks(conversation.key) },
            onOpenSwarm = { onOpenSwarm(conversation.key) },
            modifier = Modifier.padding(bottom = 6.dp),
        )
        TodoStrip(
            conversation.todos,
            conversation.busy,
            Modifier.padding(bottom = 6.dp),
        )
        actions.editing?.let {
            EditStrip(
                it,
                onCancel = actions::cancelEdit,
                modifier = Modifier.padding(bottom = 6.dp),
            )
        }
        QueueStrip(
            queued = conversation.queued,
            steering = conversation.steering,
            onSteer = conversation::steerNow,
            onRecall = { conversation.cancelQueued(it.uuid, recall = true) },
            onRemove = { conversation.cancelQueued(it.uuid, recall = false) },
            modifier = Modifier.padding(bottom = 6.dp),
        )
        val voice = rememberHoldToTalk()
        val openConfig = onOpenClaudeConfig?.takeIf { actions.editing == null }
        Composer(
            state = input,
            busy = conversation.busy,
            enabled = !conversation.loadingHistory && !conversation.rewinding,
            attachments = attachments,
            files = uploads,
            commands = conversation.commands,
            configCommandsEnabled = openConfig != null,
            onPickImages = onPickImages,
            onTakePhoto = onTakePhoto,
            onPickFiles = onPickFiles,
            // 手机上的文件夹只有手机本机的 Debian 绑得进去
            onPickFolder = pathAttach::openFolder.takeIf { conversation.backend == Backends.LOCAL },
            onEnterPath = pathAttach::openPath,
            onOpenPrompts = prompts::open,
            onRemoveAttachment = { attachments.remove(it) },
            onRemoveFile = onRemoveFile,
            onSlashTyped = conversation::prepare,
            onSend = { text ->
                sendDraft(text, drafts, conversation, draft, actions, follow, openConfig)
            },
            onStop = conversation::interrupt,
            harness = conversation.harness,
            tools = {
                val shownMode = conversation.shownPermissionMode
                val shownModeLabel = conversation.permissionModeLabel
                PermissionModeChip(
                    harness = conversation.harness,
                    mode = shownMode,
                    modes = conversation.permissionModes,
                    allowAll = conversation.allowAll,
                    onChange = conversation::choosePermissionMode,
                    onAllowAll = conversation::setAllowAll,
                    modeLabel = shownModeLabel,
                )
                // 载入历史期间不能改：载完要照会话记录恢复思考强度
                EffortChip(
                    effort = conversation.effort,
                    applied = conversation.usage.appliedEffort,
                    enabled = !conversation.loadingHistory,
                    allowed = conversation.effortLevels,
                    onChange = conversation::chooseEffort,
                )
                UsageButton(conversation.usage, onClick = { viewingUsage = true })
                if (hasMessages) HostCpuButton({ hostCpu.value }, onClick = { viewingCpu = true })
            },
            voice = voice,
            focus = composerFocus,
        )
        HostCpuDialog(
            visible = viewingCpu,
            host = deviceSettings.backendName(conversation.backend),
            cpu = { hostCpu.value },
            onDismissRequest = { viewingCpu = false },
        )
        UsageDialog(
            visible = viewingUsage,
            usage = conversation.usage,
            skippedHistory = conversation.skippedHistory,
            canCompact = !conversation.busy && !conversation.loadingHistory && items.isNotEmpty(),
            onCompact = conversation::compact,
            onDismissRequest = { viewingUsage = false },
            supportsAutoCompact = Harnesses.desc(conversation.harness).caps.autoCompact,
            modelLabel = { conversation.usageModelLabel },
            quota = {
                QuotaDialogSection(
                    backend = conversation.backend,
                    visible = viewingUsage,
                    harness = conversation.harness,
                    onRelogin = {
                        viewingUsage = false
                        onRelogin()
                    },
                )
            },
        )
    }
}

/** 发出输入栏里的内容（正在编辑旧消息时是改写那一轮）；还不能改写时内容留在输入框里。发出去了就清空附件，马上存草稿。 */
private fun sendDraft(
    text: String,
    drafts: ComposerDrafts,
    conversation: Conversation,
    draft: ComposerDraft,
    actions: MessageActions,
    follow: FollowBottom,
    openConfig: ((Conversation, ClaudeConfigCommand) -> Unit)?,
) {
    if (openConfig != null) {
        ClaudeConfigCommand.from(text, conversation.harness)?.let {
            drafts.save(draft)
            openConfig(conversation, it)
            return
        }
    }
    follow.resume()
    val images = draft.outgoingImages()
    val files = draft.outgoingFiles()
    if (actions.editing == null) {
        conversation.send(text, images, files)
    } else if (!actions.submitEdit(text, images, files)) {
        // 还不能改写：内容留在输入框里
        draft.input.setTextAndPlaceCursorAtEnd(text)
        return
    }
    draft.attachments.clear()
    draft.uploads.clear()
    // 发出去了：存着的那份马上清掉，不等停手存盘
    drafts.save(draft, cleared = true)
}

private const val MaxAttachments = 4

/** 一轮里多久没有输出就在等待行上显示“已等待 N 秒”。 */
private const val IdleHintSeconds = 15

/** 停手这么久后把草稿存盘。 */
private const val DraftSaveDelayMs = 600L

/**
 * 输入栏的内容随手存盘（[ComposerDrafts]）：内容变了、停手 [DraftSaveDelayMs] 后存一次（只挪光标不算），离开这个对话（切走、界面重建）时马上存。
 * 编辑旧消息时输入框里是那条消息，不存，存着的仍是编辑前的草稿；离开时先取消编辑，把编辑前的草稿放回来再存。
 */
@Composable
private fun SaveDraft(drafts: ComposerDrafts, draft: ComposerDraft, actions: MessageActions) {
    LaunchedEffect(draft) {
        snapshotFlow {
                if (actions.editing != null) null
                else
                    listOf(
                        draft.input.text.toString(),
                        draft.attachments.map { it.id },
                        draft.uploads.map { it.path to it.failed },
                    )
            }
            .drop(1)
            .collectLatest { shape ->
                if (shape == null) return@collectLatest
                delay(DraftSaveDelayMs)
                drafts.save(draft)
            }
    }
    DisposableEffect(draft) {
        onDispose {
            actions.cancelEdit()
            drafts.save(draft)
        }
    }
}

/** 引用 Linux 里已有的一个路径（不用上传，一开始就是传好的样子）；已经引用过的不再加。 */
fun MutableList<FileUpload>.addPath(path: String) {
    if (none { it.path == path })
        add(
            FileUpload(UUID.randomUUID().toString(), AttachedPaths.label(path)).also {
                it.path = path
            },
        )
}

/**
 * 顶栏中间：有标题时是“标题 + 模型”两行，新对话时是模型胶囊；点击弹出模型菜单。显示的是中枢推来的 [Conversation.shownModelName]。
 * 接旧会话又没在这个对话里选过模型时，模型由工具照会话记录定，菜单不勾「默认」。菜单分层（Orchestrator / 最新 / 更多模型）由中枢算好下发。
 */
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
}

@Composable
private fun ChatHeader(conversation: Conversation) {
    if (conversation.title.isBlank()) {
        AgentModelPill(conversation = conversation, belowAnchor = true)
        return
    }
    val deviceSettings = LocalDeviceSettings.current
    val colors = MiuixTheme.colorScheme
    val harness = conversation.harness
    val host =
        deviceSettings.backendName(conversation.backend).takeIf {
            conversation.backend != Backends.LOCAL
        }
    val modelName = conversation.shownModelName
    AgentModelMenuBox(conversation = conversation, belowAnchor = true) { openMenu ->
        Column(
            horizontalAlignment = Alignment.CenterHorizontally,
            modifier =
                Modifier.clip(SquircleShape(ZetaCorner.M))
                    .clickable(
                        interactionSource = remember { MutableInteractionSource() },
                        indication = null,
                        onClick = openMenu,
                    )
                    .padding(horizontal = 10.dp, vertical = 3.dp),
        ) {
            Text(
                text = conversation.title,
                style = MiuixTheme.textStyles.headline2,
                fontWeight = FontWeight.SemiBold,
                color = colors.onBackground,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
            Row(verticalAlignment = Alignment.CenterVertically) {
                Text(
                    text =
                        listOfNotNull(host, harnessBadge(harness), modelName).joinToString(" · "),
                    style = MiuixTheme.textStyles.footnote2,
                    color = colors.onSurfaceVariantSummary,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.weight(1f, fill = false),
                )
                Icon(
                    ZetaIcons.ChevronDown,
                    contentDescription = null,
                    modifier = Modifier.size(13.dp),
                    tint = colors.onSurfaceVariantActions,
                )
            }
        }
    }
}

/** 切换 Agent 与模型的胶囊控件：空对话页中央带前置图标，未出标题的进行中对话顶栏不带前置图标。 */
@Composable
private fun AgentModelPill(
    conversation: Conversation,
    modifier: Modifier = Modifier,
    leadIcon: ImageVector? = null,
    belowAnchor: Boolean = false,
    glass: Boolean = com.dzshzx.zeta.ui.components.miuix.LocalInGlassTopBar.current,
) {
    val harness = conversation.harness
    val modelName = conversation.shownModelName
    AgentModelMenuBox(
        conversation = conversation,
        modifier = modifier,
        belowAnchor = belowAnchor,
    ) { openMenu ->
        DropdownPill(
            text = "${Harnesses.shortTitle(harness)} · $modelName",
            chevronDescription = Strings.chatSwitchModel(),
            onClick = openMenu,
            leadIcon = leadIcon,
            showIndication = false,
            glass = glass,
        )
    }
}

/** 聊天页底栏的实测像素高度，供顶栏/空状态页的模型切换菜单限高，避免伸到底栏下面。 */
private val LocalChatBottomBarHeightPx = staticCompositionLocalOf<() -> Int> { { 0 } }

/** Agent / 模型下拉菜单的公共锚点容器，收口展开状态、懒加载菜单项与 [AnchoredMenu]。 */
@Composable
private fun AgentModelMenuBox(
    conversation: Conversation,
    modifier: Modifier = Modifier,
    belowAnchor: Boolean = false,
    content: @Composable (openMenu: () -> Unit) -> Unit,
) {
    var expanded by remember(conversation) { mutableStateOf(false) }
    val menu = conversation.composerModel
    val showMenu = expanded && (menu.canOpen || conversation.canSwitchHarness)
    val entries = rememberAgentModelEntries(conversation, menu, showMenu)
    val bottomBarHeightPx = LocalChatBottomBarHeightPx.current
    Box(modifier) {
        content { expanded = true }
        AnchoredMenu(
            show = showMenu,
            entries = entries,
            onDismiss = { expanded = false },
            coverAnchor = true,
            belowAnchor = belowAnchor,
            bottomMarginPx = bottomBarHeightPx,
        )
    }
}

@Composable
private fun rememberAgentModelEntries(
    conversation: Conversation,
    menu: ComposerModelMenu,
    show: Boolean,
): List<MenuEntry> {
    // 首次点开前不构造模型菜单树；开过一次后保留到换对话，确保关闭退场动画期间 entries 不变。
    // 标记用普通数组而不是 State：它在组合期间写，只给本次组合读，不需要触发重组
    val opened = remember(conversation) { BooleanArray(1) }
    if (show) opened[0] = true
    if (!opened[0]) return emptyList()
    val harness = conversation.harness
    val canSwitchHarness = conversation.canSwitchHarness
    val modelFromSession = conversation.modelFromSession
    return remember(menu, harness, canSwitchHarness, modelFromSession, conversation) {
        buildAgentModelEntries(
            menu = menu,
            harness = harness,
            canSwitchHarness = canSwitchHarness,
            modelFromSession = modelFromSession,
            onSelectHarness = conversation::setHarness,
            onSelectModel = conversation::chooseModel,
        )
    }
}

internal fun buildAgentModelEntries(
    menu: ComposerModelMenu,
    harness: String,
    canSwitchHarness: Boolean,
    modelFromSession: Boolean,
    onSelectHarness: (String) -> Unit,
    onSelectModel: (String?) -> Unit,
): List<MenuEntry> {
    val harnessMenu =
        if (canSwitchHarness) harnessMenuEntries(harness, onSelectHarness) else emptyList()
    if (!menu.canOpen) return harnessMenu
    val lead = if (menu.harness) listOf("" to Strings.coreModelDefault()) else emptyList()
    val selected =
        when {
            menu.chosen.isNotEmpty() -> menu.chosen
            !modelFromSession -> ""
            else -> null
        }
    val modelMenu =
        choiceEntries(
            latest = menu.latest.map { it.value to it.name },
            older = menu.older.map { it.value to it.name },
            selected = selected,
            onPick = { value -> onSelectModel(value.ifEmpty { null }) },
            lead = lead,
            orchestrators = menu.orchestrators.map { it.value to it.name },
        )
    return harnessMenu + modelMenu
}

private fun overflowEntries(
    onNewChat: () -> Unit,
    onEnd: (() -> Unit)?,
    onOpenSettings: () -> Unit,
    onFind: (() -> Unit)?,
    onLaunch: (() -> Unit)?,
    launchActive: Boolean,
    onMcp: (() -> Unit)?,
    artifactCount: Int,
    onArtifacts: () -> Unit,
    onCopyLink: (() -> Unit)?,
): List<MenuEntry> =
    listOf(
        MenuEntry(
            items =
                listOfNotNull(
                    MenuItem(Strings.chatNewChat(), ZetaIcons.NewChat, onNewChat),
                    MenuItem(
                        Strings.chatEndChat(),
                        ZetaIcons.Exit,
                        { onEnd?.invoke() },
                        enabled = onEnd != null,
                    ),
                    MenuItem(
                        Strings.chatFindInChat(),
                        MiuixSymbolIcons.Search,
                        { onFind?.invoke() },
                        enabled = onFind != null,
                    ),
                    onLaunch?.let {
                        MenuItem(
                            text = Strings.composerLaunch(),
                            icon = MiuixSymbolIcons.Tune,
                            onClick = it,
                            selected = launchActive,
                        )
                    },
                    onMcp?.let { MenuItem(Strings.chatMcpServers(), ZetaIcons.Puzzle, it) },
                    MenuItem(
                            Strings.chatArtifactsCount(artifactCount),
                            MiuixSymbolIcons.Folder,
                            onArtifacts,
                        )
                        .takeIf { artifactCount > 0 },
                    onCopyLink?.let {
                        MenuItem(Strings.chatCopySessionLink(), MiuixSymbolIcons.Link, it)
                    },
                    MenuItem(Strings.chatSettings(), MiuixSymbolIcons.Settings, onOpenSettings),
                ),
        ),
    )

private fun harnessMenuEntries(current: String, onSelect: (String) -> Unit): List<MenuEntry> =
    listOf(
        MenuEntry(
            items =
                Harnesses.ALL.map { h ->
                    MenuItem(
                        text = Harnesses.title(h),
                        selected = current == h,
                        onClick = { onSelect(h) },
                    )
                },
        ),
    )

@Composable
private fun EmptyState(
    conversation: Conversation,
    cwd: String,
    needsLogin: Boolean,
    onLogin: (String) -> Unit,
    onChangeCwd: (String) -> Unit,
    onPickRemoteCwd: () -> Unit,
    contentPadding: PaddingValues,
) {
    val colors = MiuixTheme.colorScheme
    var editingCwd by remember { mutableStateOf(false) }
    var cwdDraft by remember { mutableStateOf(cwd) }
    // 键盘弹出后地方不够时内容照原样排、能上下滚，不让 Column 把下面的登录提示压扁；地方够时在上下留白之间居中
    BoxWithConstraints(modifier = Modifier.fillMaxSize()) {
        Column(
            modifier =
                Modifier.fillMaxWidth()
                    .verticalScroll(rememberScrollState())
                    .heightIn(min = maxHeight)
                    .padding(contentPadding),
            horizontalAlignment = Alignment.CenterHorizontally,
            verticalArrangement = Arrangement.Center,
        ) {
            Text(
                text = Strings.chatEmptyGreeting(),
                style = MiuixTheme.textStyles.title2,
                color = colors.onBackground,
            )
            Spacer(Modifier.height(16.dp))
            AgentModelPill(
                conversation = conversation,
                leadIcon = ZetaIcons.Sparkle,
                glass = true,
                modifier = Modifier.padding(bottom = 10.dp),
            )
            Row(
                verticalAlignment = Alignment.CenterVertically,
                modifier =
                    Modifier.clip(CircleShape)
                        .clickable {
                            if (conversation.backend == Backends.LOCAL) {
                                cwdDraft = cwd
                                editingCwd = true
                            } else {
                                onPickRemoteCwd()
                            }
                        }
                        .padding(horizontal = 10.dp, vertical = 6.dp),
            ) {
                Icon(
                    ZetaIcons.FolderOpen,
                    contentDescription = null,
                    modifier = Modifier.size(13.dp),
                    tint = colors.onSurfaceVariantSummary,
                )
                Spacer(Modifier.width(5.dp))
                Text(
                    text = cwd,
                    style = MiuixTheme.textStyles.footnote1,
                    color = colors.onSurfaceVariantSummary,
                    maxLines = 1,
                    overflow = TextOverflow.StartEllipsis,
                    modifier = Modifier.widthIn(max = 248.dp),
                )
                Spacer(Modifier.width(4.dp))
                Icon(
                    MiuixSymbolIcons.Edit,
                    contentDescription = null,
                    modifier = Modifier.size(12.dp),
                    tint = colors.onSurfaceVariantSummary,
                )
            }
            // 还没登录时发什么都只会报错，先把人领去登录
            if (needsLogin) {
                Spacer(Modifier.height(18.dp))
                Text(
                    text = Strings.chatNotSignedIn(Harnesses.cliName(conversation.harness)),
                    style = MiuixTheme.textStyles.body2,
                    color = colors.onSurfaceVariantSummary,
                )
                Spacer(Modifier.height(14.dp))
                ClearGlassActionPill(
                    text = Strings.chatSignInShort(),
                    accent = true,
                    onClick = { onLogin(conversation.harness) },
                )
            }
        }
    }
    CwdEditDialog(
        backend = conversation.backend,
        show = editingCwd,
        cwd = cwd,
        draft = cwdDraft,
        onDraftChange = { cwdDraft = it },
        onDismiss = { editingCwd = false },
        onChangeCwd = {
            editingCwd = false
            onChangeCwd(it)
        },
    )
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
