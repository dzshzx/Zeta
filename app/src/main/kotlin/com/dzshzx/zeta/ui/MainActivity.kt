package com.dzshzx.zeta.ui

import android.Manifest
import android.app.ActivityOptions
import android.app.PendingIntent
import android.app.UiModeManager
import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import android.net.Uri
import android.os.Build
import android.os.Bundle
import androidx.activity.ComponentActivity
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.lifecycle.lifecycleScope
import com.dzshzx.zeta.BuildConfig
import com.dzshzx.zeta.core.ConversationStore
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.Intake
import com.dzshzx.zeta.core.RootExec
import com.dzshzx.zeta.core.ZetaRuntime
import com.dzshzx.zeta.core.fromIntent
import com.dzshzx.zeta.core.offerIntake
import com.dzshzx.zeta.core.update.AppUpdates
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.i18n.UiLanguage
import com.dzshzx.zeta.ui.app.SystemBarsFollowTheme
import com.dzshzx.zeta.ui.app.ZetaWindowRoot
import com.dzshzx.zeta.ui.chat.ArtifactsScreen
import com.dzshzx.zeta.ui.chat.ChatScreen
import com.dzshzx.zeta.ui.chat.ChatShortcutHandlers
import com.dzshzx.zeta.ui.chat.ChatShortcutHost
import com.dzshzx.zeta.ui.chat.HarnessConfigCommand
import com.dzshzx.zeta.ui.chat.IntakeChooser
import com.dzshzx.zeta.ui.chat.LocalChatShortcutHost
import com.dzshzx.zeta.ui.chat.SessionSearchFocus
import com.dzshzx.zeta.ui.chat.SubagentScreen
import com.dzshzx.zeta.ui.chat.chatKeyboardShortcuts
import com.dzshzx.zeta.ui.components.ConversationSidePaneScaffold
import com.dzshzx.zeta.ui.components.LocalConversations
import com.dzshzx.zeta.ui.components.LocalDeviceSettings
import com.dzshzx.zeta.ui.components.LocalPageNavigationIsolated
import com.dzshzx.zeta.ui.components.LocalSessionList
import com.dzshzx.zeta.ui.components.ProvidePageOcclusion
import com.dzshzx.zeta.ui.components.whileStarted
import com.dzshzx.zeta.ui.layout.rememberWindowLayout
import com.dzshzx.zeta.ui.pane.SessionPane
import com.dzshzx.zeta.ui.settings.HostSettingsScreen
import com.dzshzx.zeta.ui.settings.SettingsLink
import com.dzshzx.zeta.ui.settings.SettingsScreen
import com.dzshzx.zeta.ui.setup.HarnessMcpScreen
import com.dzshzx.zeta.ui.setup.RemoteHostsScreen
import com.dzshzx.zeta.ui.setup.ToolPermissionsScreen
import com.dzshzx.zeta.ui.tasks.AgentTreeBoardScreen
import com.dzshzx.zeta.ui.tasks.AllConversations
import com.dzshzx.zeta.ui.tasks.BackgroundTasksScreen
import com.dzshzx.zeta.ui.tasks.SwarmBoardScreen
import com.dzshzx.zeta.ui.tasks.WorkflowScreen
import java.lang.ref.WeakReference
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch

class MainActivity : ComponentActivity() {
    private lateinit var runtime: ZetaRuntime
    private lateinit var conversations: ConversationStore

    private var conversationRequests by mutableIntStateOf(0)

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        // 首屏一定会用到界面文字。和运行时装配并行读取，纯后台拉起不预加载。
        lifecycleScope.launch(Dispatchers.IO) { Strings.catalog.messages(UiLanguage.current) }
        enableEdgeToEdge()
        // 规避 Android 17 部分 OEM 窗口私有标记导致冷启动首次预测性返回 progress 恒为 0
        window.attributes = window.attributes
        runtime = ZetaRuntime.get(application)
        conversations = runtime.conversations
        live = WeakReference(this)
        runtime.host.onUiStarted()
        if (
            savedInstanceState == null &&
                checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS) !=
                    PackageManager.PERMISSION_GRANTED
        ) {
            requestPermissions(arrayOf(Manifest.permission.POST_NOTIFICATIONS), 1)
        }
        acceptShared(intent)
        if (savedInstanceState == null) {
            acceptConversation(intent)
            acceptNewChat(intent)
        }
        SettingsLink.accept(intent)
        setContent {
            val darkTheme = runtime.deviceSettings.darkTheme
            SystemBarsFollowTheme(darkTheme)
            // 系统画启动窗口（冷启动、Android 12 起的启动画面）时按应用自己选的深浅色，不只看系统的；跟随系统时不覆盖
            LaunchedEffect(darkTheme) { applyNightMode(darkTheme) }
            ZetaWindowRoot(runtime) { ZetaApp(conversationRequests) }
        }
    }

    /**
     * 把应用里选的深浅色交给系统（[UiModeManager.setApplicationNightMode]，系统记着，下次冷启动的启动窗口就照它画）。跟随系统传 AUTO： 系统里
     * AUTO 和 CUSTOM 都换成「不覆盖」，应用跟着系统的深浅色走。
     */
    private fun applyNightMode(dark: Boolean?) {
        val mode =
            when (dark) {
                null -> UiModeManager.MODE_NIGHT_AUTO
                true -> UiModeManager.MODE_NIGHT_YES
                false -> UiModeManager.MODE_NIGHT_NO
            }
        getSystemService(UiModeManager::class.java)?.setApplicationNightMode(mode)
    }

    override fun onStart() {
        super.onStart()
        AppUpdates.get(this).onForeground()
    }

    override fun onStop() {
        AppUpdates.get(this).onBackground()
        super.onStop()
    }

    override fun onNewIntent(intent: Intent) {
        super.onNewIntent(intent)
        acceptShared(intent)
        acceptConversation(intent)
        acceptNewChat(intent)
        SettingsLink.accept(intent)
    }

    private fun acceptConversation(intent: Intent?) {
        val key = intent?.getStringExtra(EXTRA_CONVERSATION) ?: return
        intent.removeExtra(EXTRA_CONVERSATION)
        conversations.openConversation(key)
        conversationRequests++
    }

    private fun acceptNewChat(intent: Intent?) {
        if (!wantsNewChat(intent)) return
        conversations.startNew()
        conversationRequests++
    }

    private fun acceptShared(intent: Intent?) {
        val intake = Intake.fromIntent(intent) ?: return
        conversations.offerIntake(intake)
        intent?.action = Intent.ACTION_MAIN
    }

    companion object {
        private const val EXTRA_CONVERSATION = "com.dzshzx.zeta.extra.CONVERSATION"
        internal const val EXTRA_NEW_CHAT = "com.dzshzx.zeta.extra.NEW_CHAT"
        private const val CONVERSATION_SCHEME = "zeta-conversation"

        /**
         * [intent] 要开新对话：带着 [EXTRA_NEW_CHAT]，取完把它去掉（界面重建时不再开一次）。只有测试版（[testBuild]）认：MainActivity
         * 是导出的，正式版里任何应用都能发这个参数。`testBuild` 参数只给单元测试用。
         */
        internal fun wantsNewChat(
            intent: Intent?,
            testBuild: Boolean = BuildConfig.TEST_BUILD,
        ): Boolean {
            if (!testBuild || intent?.getBooleanExtra(EXTRA_NEW_CHAT, false) != true) return false
            intent.removeExtra(EXTRA_NEW_CHAT)
            return true
        }

        private var live = WeakReference<MainActivity>(null)

        val liveDisplay: Int?
            get() = live.get()?.takeUnless { it.isDestroyed }?.display?.displayId

        /**
         * 点了打开 Zeta 并切到对话 [key] 的 Intent（通知用，点通知时系统允许从后台打开界面）。data 里也带上 [key]：系统认 PendingIntent 时不看
         * extras，各对话的 Intent 只差在 extras 上就会被当成同一个，后发的通知覆盖前面的跳转目标。
         */
        fun conversationIntent(context: Context, key: String): Intent =
            Intent(context, MainActivity::class.java)
                .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_ACTIVITY_SINGLE_TOP)
                .setData(Uri.fromParts(CONVERSATION_SCHEME, key, null))
                .putExtra(EXTRA_CONVERSATION, key)

        /**
         * 打开 Zeta 并切到对话 [key]（sessionId，新对话用它的 key），可在应用不在前台时调用。 从胶囊调用时 Zeta 在后台，直接 startActivity
         * 会被后台启动限制拦下（不报错但任务切不上来）， 需经 PendingIntent 声明“胶囊这个可见窗口在，就允许”。[displayId] 非 0
         * 时（调试用的“主屏”）开到对应屏幕。
         */
        fun openConversation(context: Context, key: String, displayId: Int = 0) {
            val intent =
                Intent(context, MainActivity::class.java)
                    .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_ACTIVITY_SINGLE_TOP)
                    .putExtra(EXTRA_CONVERSATION, key)
            val mode =
                if (Build.VERSION.SDK_INT >= 36) {
                    ActivityOptions.MODE_BACKGROUND_ACTIVITY_START_ALLOW_IF_VISIBLE
                } else {
                    @Suppress("DEPRECATION") ActivityOptions.MODE_BACKGROUND_ACTIVITY_START_ALLOWED
                }
            val creator =
                ActivityOptions.makeBasic().apply {
                    pendingIntentCreatorBackgroundActivityStartMode = mode
                }
            val sender =
                ActivityOptions.makeBasic().apply {
                    pendingIntentBackgroundActivityStartMode = mode
                    if (displayId != 0) launchDisplayId = displayId
                }
            val pending =
                PendingIntent.getActivity(
                    context,
                    OPEN_CONVERSATION_REQUEST,
                    intent,
                    PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE,
                    creator.toBundle(),
                )
            runCatching { pending.send(context, 0, null, null, null, null, sender.toBundle()) }
                .onFailure { runCatching { context.startActivity(intent, sender.toBundle()) } }
        }

        /**
         * 经 root 打开（[openConversation] 被拦下时的兜底）。MIUI 另有一道“后台弹出界面”权限，Zeta 没有时上面那次
         * 系统照样回“已送达”，界面却不会到前台。root 的 am start 不受这道限制。在后台线程上调用。
         */
        fun openConversationAsRoot(context: Context, key: String, displayId: Int = 0) {
            val display = if (displayId != 0) " --display $displayId" else ""
            val script =
                "am start --activity-single-top -n \"\$2\" --es \"\$3\" \"\$4\"$display >/dev/null 2>&1"
            val component = context.packageName + "/" + MainActivity::class.java.name
            runCatching {
                RootExec.run(
                    RootExec.busyboxScript(script, component, EXTRA_CONVERSATION, key),
                    10_000,
                )
            }
        }

        private const val OPEN_CONVERSATION_REQUEST = 7
    }
}

@Composable
internal fun ZetaApp(conversationRequests: Int) {
    val conversations = LocalConversations.current
    val sessionList = LocalSessionList.current
    val windowLayout = rememberWindowLayout()
    val permanentPane = windowLayout.supportsPermanentSidePane
    var paneOpen by rememberSaveable { mutableStateOf(false) }
    var permanentPaneExpanded by rememberSaveable { mutableStateOf(true) }
    val paneVisible = if (permanentPane) permanentPaneExpanded else paneOpen
    val overlayPaneOpen = !permanentPane && paneOpen
    val pages = rememberPageStack()
    val shortcuts = remember { ChatShortcutHost() }
    fun setPaneVisible(open: Boolean) {
        if (permanentPane) permanentPaneExpanded = open else paneOpen = open
    }
    fun closeOverlayPane() {
        if (!permanentPane) paneOpen = false
    }
    fun canRunChatShortcut(): Boolean =
        !pages.hasVisiblePages &&
            !overlayPaneOpen &&
            shortcuts.isChatBlockedByOverlay?.invoke() != true
    fun showChat() {
        pages.closeAll()
        closeOverlayPane()
    }
    LaunchedEffect(permanentPane) {
        if (permanentPane && permanentPaneExpanded) sessionList.refresh()
    }
    LaunchedEffect(conversationRequests) { if (conversationRequests > 0) showChat() }
    val incoming = conversations.incoming
    LaunchedEffect(incoming) { if (incoming != null) showChat() }
    LaunchedEffect(SettingsLink.pending, SettingsLink.pendingHost) {
        if (SettingsLink.pending != null || SettingsLink.pendingHost != null)
            pages.open(AppPage.Settings)
    }
    CompositionLocalProvider(LocalChatShortcutHost provides shortcuts) {
        Box(
            modifier =
                Modifier.fillMaxSize()
                    .chatKeyboardShortcuts(
                        ChatShortcutHandlers(
                            onSend = {
                                canRunChatShortcut() && shortcuts.sendAction?.invoke() == true
                            },
                            onOpenSessionSearch = {
                                pages.closeAll()
                                setPaneVisible(true)
                                sessionList.refresh()
                                SessionSearchFocus.trigger()
                                true
                            },
                            onNewChat = {
                                conversations.startNew()
                                showChat()
                                true
                            },
                            onOpenFind = {
                                canRunChatShortcut() && shortcuts.openFindAction?.invoke() == true
                            },
                            onEscape = {
                                when {
                                    pages.handleEscape() -> true
                                    shortcuts.escapeChatAction?.invoke() == true -> true
                                    overlayPaneOpen -> {
                                        closeOverlayPane()
                                        true
                                    }
                                    else -> false
                                }
                            },
                            onPrevUserTurn = {
                                canRunChatShortcut() &&
                                    shortcuts.jumpUserTurnAction?.invoke(-1) == true
                            },
                            onNextUserTurn = {
                                canRunChatShortcut() &&
                                    shortcuts.jumpUserTurnAction?.invoke(1) == true
                            },
                        ),
                    ),
        ) {
            ProvidePageOcclusion(
                occluded = { pages.occludesUnderlying },
                isolateNavigation = {
                    pages.hasVisiblePages || conversations.pendingIntake != null
                },
            ) {
                ConversationSidePaneScaffold(
                    visible = paneVisible,
                    backHandlerEnabled = !pages.hasVisiblePages,
                    onOpen = {
                        setPaneVisible(true)
                        sessionList.refresh()
                    },
                    onDismiss = { setPaneVisible(false) },
                    pane = { width, revealed, isClosing, modifier ->
                        SessionPane(
                            width = width,
                            sessions = whileStarted { sessionList.sessions },
                            currentSessionId = whileStarted { conversations.current.sessionId },
                            revealed = revealed,
                            active = paneVisible || revealed,
                            closing = isClosing,
                            statusOf = sessionList::sessionStatus,
                            onNewChat = {
                                conversations.startNew()
                                closeOverlayPane()
                            },
                            onOpen = {
                                conversations.open(it)
                                closeOverlayPane()
                            },
                            onDelete = sessionList::delete,
                            onRename = sessionList::rename,
                            onOpenSettings = { pages.open(AppPage.Settings) },
                            onOpenBackgroundTasks = {
                                pages.open(AppPage.Tasks(AllConversations))
                                closeOverlayPane()
                            },
                            backHandlerEnabled = !pages.hasVisiblePages,
                            modifier = modifier,
                        )
                    },
                ) {
                    ChatScreen(
                        onOpenPane = {
                            val next = if (permanentPane) !permanentPaneExpanded else true
                            setPaneVisible(next)
                            if (next) sessionList.refresh()
                        },
                        onOpenSettings = { pages.open(AppPage.Settings) },
                        onOpenRemoteHosts = { pages.open(AppPage.RemoteHosts) },
                        onOpenTasks = { pages.open(AppPage.Tasks(it)) },
                        onOpenSwarm = { pages.open(AppPage.SwarmBoard(it)) },
                        onOpenAgentTree = { pages.open(AppPage.AgentTreeBoard(it)) },
                        onOpenWorkflow = { conversation, run ->
                            pages.open(AppPage.Workflow(conversation, run))
                        },
                        onOpenArtifacts = { pages.open(AppPage.Artifacts(it)) },
                        onOpenSubagent = { conversation, use ->
                            pages.open(AppPage.Subagent(conversation, use))
                        },
                        onOpenTask = { conversation, task ->
                            pages.open(AppPage.Tasks(conversation, task))
                        },
                        paneOpen = overlayPaneOpen,
                        pagesOpen = pages.hasVisiblePages,
                        onOpenHarnessConfig = { conversation, command ->
                            val cwd =
                                conversation.cwd.takeIf { command != HarnessConfigCommand.Config }
                            pages.open(
                                AppPage.HarnessConfig(
                                    backend = conversation.backend,
                                    cwd = cwd,
                                    harness = conversation.harness,
                                    subpage = command,
                                ),
                            )
                        },
                    )
                }
            }
        }
    }
    CompositionLocalProvider(
        LocalPageNavigationIsolated provides
            (LocalPageNavigationIsolated.current || conversations.pendingIntake != null),
    ) {
        PageStackHost(pages) { page ->
            when (page) {
                AppPage.Settings ->
                    SettingsScreen(
                        onBack = { pages.close(page) },
                        onRevealSession = { id ->
                            sessionList.requestReveal(id)
                            pages.close(page)
                            setPaneVisible(true)
                            sessionList.refresh()
                        },
                        onShowChat = { showChat() },
                    )
                is AppPage.HarnessConfig ->
                    HarnessConfigPage(pages, page, onShowChat = { showChat() })
                AppPage.RemoteHosts -> RemoteHostsScreen(onBack = { pages.close(page) })
                is AppPage.Tasks ->
                    BackgroundTasksScreen(
                        scope = page.scope,
                        task = page.task,
                        onBack = { pages.close(page) },
                        onOpenConversation = { key ->
                            conversations.openConversation(key)
                            showChat()
                        },
                    )
                is AppPage.Subagent ->
                    SubagentScreen(
                        conversationKey = page.conversation,
                        toolUseId = page.toolUse,
                        onBack = { pages.close(page) },
                    )
                is AppPage.SwarmBoard ->
                    SwarmBoardScreen(
                        conversationKey = page.conversation,
                        onBack = { pages.close(page) },
                        onOpenConversation = { key ->
                            conversations.openConversation(key)
                            showChat()
                        },
                    )
                is AppPage.AgentTreeBoard ->
                    AgentTreeBoardScreen(
                        conversationKey = page.conversationKey,
                        onBack = { pages.close(page) },
                        onOpenConversation = { key ->
                            conversations.openConversation(key)
                            showChat()
                        },
                    )
                is AppPage.Workflow ->
                    WorkflowScreen(
                        conversationKey = page.conversation,
                        runId = page.run,
                        onBack = { pages.close(page) },
                        onOpenConversation = { key ->
                            conversations.openConversation(key)
                            showChat()
                        },
                    )
                is AppPage.Artifacts ->
                    ArtifactsScreen(
                        conversationKey = page.conversation,
                        onBack = { pages.close(page) },
                    )
            }
        }
    }
    IntakeChooser()
}

@Composable
private fun HarnessConfigPage(
    pages: PageStack,
    page: AppPage.HarnessConfig,
    onShowChat: () -> Unit,
) {
    val deviceSettings = LocalDeviceSettings.current
    val close = { pages.close(page) }
    when (val subpage = page.subpage) {
        HarnessConfigCommand.Config ->
            HostSettingsScreen(
                backend = page.backend,
                onBack = close,
                onShowChat = onShowChat,
                initialHarness = page.harness,
            )
        HarnessConfigCommand.Mcp,
        HarnessConfigCommand.Permissions -> {
            val setup: (() -> Unit)? =
                if (deviceSettings.usable(page.backend)) null
                else {
                    { pages.open(AppPage.HarnessConfig(page.backend)) }
                }
            val resolvedCwd =
                page.cwd?.takeIf { it.isNotEmpty() } ?: deviceSettings.defaultCwd(page.backend)
            val resolvedHarness = Harnesses.resolveOrDefault(page.harness)
            if (subpage == HarnessConfigCommand.Mcp) {
                HarnessMcpScreen(
                    backend = page.backend,
                    onBack = close,
                    cwd = resolvedCwd,
                    harness = resolvedHarness,
                    onOpenSetup = setup,
                )
            } else {
                ToolPermissionsScreen(
                    backend = page.backend,
                    onBack = close,
                    cwd = resolvedCwd,
                    harness = resolvedHarness,
                    onOpenSetup = setup,
                )
            }
        }
    }
}
