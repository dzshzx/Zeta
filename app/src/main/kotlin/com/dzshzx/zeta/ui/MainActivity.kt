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
import androidx.activity.compose.BackHandler
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.lifecycle.lifecycleScope
import com.dzshzx.zeta.BuildConfig
import com.dzshzx.zeta.core.Backends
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
import com.dzshzx.zeta.ui.chat.ClaudeConfigCommand
import com.dzshzx.zeta.ui.chat.IntakeChooser
import com.dzshzx.zeta.ui.chat.SubagentScreen
import com.dzshzx.zeta.ui.components.ConversationSidePaneScaffold
import com.dzshzx.zeta.ui.components.LocalAccounts
import com.dzshzx.zeta.ui.components.LocalConversations
import com.dzshzx.zeta.ui.components.LocalDeviceSettings
import com.dzshzx.zeta.ui.components.LocalIndicatorsActive
import com.dzshzx.zeta.ui.components.LocalSessionList
import com.dzshzx.zeta.ui.components.ProvidePageOcclusion
import com.dzshzx.zeta.ui.pane.SessionPane
import com.dzshzx.zeta.ui.pane.SessionReveal
import com.dzshzx.zeta.ui.settings.HostSettingsScreen
import com.dzshzx.zeta.ui.settings.SettingsLink
import com.dzshzx.zeta.ui.settings.SettingsScreen
import com.dzshzx.zeta.ui.setup.DiskImageScreen
import com.dzshzx.zeta.ui.setup.EnvInstallScreen
import com.dzshzx.zeta.ui.setup.LinuxScreen
import com.dzshzx.zeta.ui.setup.LocalHostSetup
import com.dzshzx.zeta.ui.setup.LoginScreen
import com.dzshzx.zeta.ui.setup.RemoteHostsScreen
import com.dzshzx.zeta.ui.setup.SshScreen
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

        /** 打开 Zeta 并切到对话 [key]（sessionId，新对话用它的 key）。可以在应用不在前台时调用。 */
        /**
         * 打开 Zeta 并切到对话 [key]。从胶囊上调用时 Zeta 在后台，直接 startActivity 会被后台启动限制拦下（不报错，任务就是不上来）： 照 Eta 用
         * PendingIntent 发，声明“胶囊这个可见窗口在，就允许”。[displayId] 不是 0 时（调试用的“主屏”）开到那块屏上。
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
    val accounts = LocalAccounts.current
    var paneOpen by rememberSaveable { mutableStateOf(false) }
    val pages = rememberPageStack()
    fun showChat(keepSetup: Boolean = false) {
        if (!keepSetup) {
            pages.pages.filterIsInstance<AppPage.Login>().forEach {
                accounts.accounts(Backends.LOCAL, it.harness).login.cancel()
            }
        }
        pages.closeAll(keepSetup)
        paneOpen = false
    }
    LaunchedEffect(conversationRequests) { if (conversationRequests > 0) showChat() }
    val incoming = conversations.incoming
    LaunchedEffect(incoming) { if (incoming != null) showChat(keepSetup = true) }
    LaunchedEffect(SettingsLink.pending, SettingsLink.pendingHost) {
        if (SettingsLink.pending != null || SettingsLink.pendingHost != null)
            pages.open(AppPage.Settings)
    }
    CompositionLocalProvider(LocalIndicatorsActive provides !pages.any) {
        ProvidePageOcclusion(occluded = { pages.occludesUnderlying }) {
            ConversationSidePaneScaffold(
                visible = paneOpen,
                backHandlerEnabled = !pages.any,
                onOpen = {
                    paneOpen = true
                    sessionList.refresh()
                },
                onDismiss = { paneOpen = false },
                pane = { width, revealed, modifier ->
                    SessionPane(
                        width = width,
                        sessions = sessionList.sessions,
                        currentSessionId = conversations.current.sessionId,
                        revealed = revealed,
                        active = paneOpen || revealed,
                        statusOf = sessionList::sessionStatus,
                        onNewChat = {
                            conversations.startNew()
                            paneOpen = false
                        },
                        onOpen = {
                            conversations.open(it)
                            paneOpen = false
                        },
                        onDelete = sessionList::delete,
                        onRename = sessionList::rename,
                        onOpenSettings = { pages.open(AppPage.Settings) },
                        onOpenBackgroundTasks = {
                            pages.open(AppPage.Tasks(AllConversations))
                            paneOpen = false
                        },
                        backHandlerEnabled = !pages.any,
                        modifier = modifier,
                    )
                },
            ) {
                ChatScreen(
                    onOpenPane = {
                        paneOpen = true
                        sessionList.refresh()
                    },
                    onOpenSettings = { pages.open(AppPage.Settings) },
                    onOpenInstall = { pages.open(AppPage.Install) },
                    onOpenLogin = { pages.open(AppPage.Login(it)) },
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
                    paneOpen = paneOpen,
                    onOpenClaudeConfig = { conversation, command ->
                        val cwd =
                            conversation.cwd.takeIf { command == ClaudeConfigCommand.Permissions }
                        pages.open(
                            AppPage.ClaudeConfig(conversation.backend, cwd, conversation.harness),
                        )
                    },
                )
            }
        }
    }
    // 返回键关最上面那页。放在页面前面注册：页面里自己的返回键处理器（关子页）后注册，先收到返回键
    BackHandler(enabled = pages.any) {
        (pages.top as? AppPage.Login)?.let {
            accounts.accounts(Backends.LOCAL, it.harness).login.cancel()
        }
        pages.pop()
    }
    PageStackHost(pages) { page ->
        when (page) {
            AppPage.Settings ->
                SettingsScreen(
                    onBack = { pages.close(page) },
                    onOpenLinux = { pages.open(AppPage.Linux) },
                    onRevealSession = { id ->
                        SessionReveal.request = id
                        pages.close(page)
                        paneOpen = true
                        sessionList.refresh()
                    },
                    onShowChat = { showChat() },
                )
            is AppPage.ClaudeConfig -> ClaudeConfigPage(pages, page, onShowChat = { showChat() })
            AppPage.Linux ->
                LinuxScreen(
                    onBack = { pages.close(page) },
                    onOpenInstall = { pages.open(AppPage.Install) },
                    onOpenLogin = { pages.open(AppPage.Login(it)) },
                    onOpenSsh = { pages.open(AppPage.Ssh) },
                    onOpenImage = { pages.open(AppPage.DiskImage) },
                )
            AppPage.Ssh -> SshScreen(onBack = { pages.close(page) })
            AppPage.DiskImage -> DiskImageScreen(onBack = { pages.close(page) })
            AppPage.Install ->
                EnvInstallScreen(
                    onBack = { pages.close(page) },
                    onOpenLogin = { pages.open(AppPage.Login(it)) },
                )
            is AppPage.Login ->
                LoginScreen(
                    backend = Backends.LOCAL,
                    onBack = { pages.close(page) },
                    harness = page.harness,
                )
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
    IntakeChooser()
}

@Composable
private fun ClaudeConfigPage(
    pages: PageStack,
    page: AppPage.ClaudeConfig,
    onShowChat: () -> Unit,
) {
    val deviceSettings = LocalDeviceSettings.current
    val close = { pages.close(page) }
    val cwd = page.permissionsCwd
    if (cwd != null) {
        val setup: (() -> Unit)? =
            if (deviceSettings.usable(page.backend)) null
            else {
                {
                    pages.open(
                        if (page.backend == Backends.LOCAL) AppPage.Linux
                        else AppPage.ClaudeConfig(page.backend),
                    )
                }
            }
        CompositionLocalProvider(LocalHostSetup provides setup) {
            ToolPermissionsScreen(
                page.backend,
                onBack = close,
                cwd = cwd,
                harness = Harnesses.normalize(page.harness),
            )
        }
    } else {
        HostSettingsScreen(
            backend = page.backend,
            onBack = close,
            onOpenLinux = { pages.open(AppPage.Linux) },
            onShowChat = onShowChat,
            initialHarness = page.harness,
        )
    }
}
