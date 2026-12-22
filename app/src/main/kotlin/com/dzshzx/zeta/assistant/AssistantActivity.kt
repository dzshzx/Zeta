package com.dzshzx.zeta.assistant

import android.animation.ValueAnimator
import android.app.ActivityOptions
import android.app.SearchManager
import android.content.Context
import android.content.Intent
import android.graphics.Color
import android.os.Bundle
import android.view.RoundedCorner
import androidx.activity.ComponentActivity
import androidx.activity.SystemBarStyle
import androidx.activity.compose.BackHandler
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.text.input.TextFieldState
import androidx.compose.foundation.text.input.setTextAndPlaceCursorAtEnd
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.Stable
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.lifecycle.lifecycleScope
import com.dzshzx.zeta.core.BackgroundRunHandle
import com.dzshzx.zeta.core.BackgroundRunObserver
import com.dzshzx.zeta.core.BackgroundRunRequest
import com.dzshzx.zeta.core.Conversation
import com.dzshzx.zeta.core.ConversationStore
import com.dzshzx.zeta.core.DeviceSettingsStore
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.Intake
import com.dzshzx.zeta.core.IntakeSource
import com.dzshzx.zeta.core.NoticeItem
import com.dzshzx.zeta.core.Settings
import com.dzshzx.zeta.core.ZetaRuntime
import com.dzshzx.zeta.core.conv.ConvImage
import com.dzshzx.zeta.core.diag.DiagLog
import com.dzshzx.zeta.core.diag.DiagTopic
import com.dzshzx.zeta.core.hub.HubBackgroundSendSpec
import com.dzshzx.zeta.core.offerIntake
import com.dzshzx.zeta.core.showToast
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.phone.OverlayPhase
import com.dzshzx.zeta.ui.MainActivity
import com.dzshzx.zeta.ui.app.SystemBarsFollowTheme
import com.dzshzx.zeta.ui.app.ZetaWindowRoot
import com.dzshzx.zeta.ui.chat.ImageLoadContext
import com.dzshzx.zeta.ui.chat.LocalBackend
import com.dzshzx.zeta.ui.chat.LocalImageContext
import com.dzshzx.zeta.ui.chat.LocalToolDetailContext
import com.dzshzx.zeta.ui.chat.ToolDetailContext
import com.dzshzx.zeta.ui.components.miuix.LocalLongPressMenuEnabled
import com.dzshzx.zeta.ui.markdown.LocalOpenConversationLink
import com.dzshzx.zeta.ui.overlay.EdgeGlow
import com.dzshzx.zeta.ui.voice.rememberTalk
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch

/**
 * 数字助理的浮窗：半透明的 activity，盖在当前应用上（[AssistantScreen]）。
 *
 * 唤起时页面轻轻压暗，屏幕边缘播一次唤起光效，同时带上的屏幕、建议问题和输入栏几个浮起的胶囊淡入上来；发出去以后铺成贴底的半屏面板，一问一答排下来，回答期间可以点停止键打断这一轮。
 *
 * 两个入口：系统助理会话（[ZetaVoiceInteractionSession]，带截图和应用内容）；ACTION_ASSIST（默认助理是按 activity
 * 选的、或别的应用发来，只带前台应用的包名）。
 *
 * 发出去时新开一个对话：截图作图片附件，应用内容整理成精简的文字接在问题后面（[ScreenDigest]）， 对话放在后台跑，不打扰 Zeta
 * 主界面正开着的对话；回答显示在面板上。上推把手或点「在 Zeta 中继续」打开 Zeta 接着这个对话。 切走（按主屏、锁屏）就收起；在后台的对话照样跑完，Zeta 照常提醒。
 */
class AssistantActivity : ComponentActivity() {
    private lateinit var runtime: ZetaRuntime
    private lateinit var conversations: ConversationStore
    private lateinit var deviceSettings: DeviceSettingsStore
    private var chat by mutableStateOf<AssistantChat?>(null)
    private var panelVisible by mutableStateOf(true)
    private val windowState = AssistantWindowMachine()
    private var dismissJob: Job? = null

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        enableEdgeToEdge(
            statusBarStyle = SystemBarStyle.dark(Color.TRANSPARENT),
            navigationBarStyle = SystemBarStyle.dark(Color.TRANSPARENT),
        )
        runtime = ZetaRuntime.get(application)
        conversations = runtime.conversations
        deviceSettings = runtime.deviceSettings
        runtime.host.onUiStarted()
        showing = windowState.isShowing
        chat = createChat(intent, applyQuery = savedInstanceState == null)
        val onMainScreen = displayId() == 0
        val corner = cornerRadius(RoundedCorner.POSITION_TOP_LEFT)
        val bottomCorner = cornerRadius(RoundedCorner.POSITION_BOTTOM_RIGHT)
        setContent {
            SystemBarsFollowTheme(deviceSettings.darkTheme)
            ZetaWindowRoot(runtime) {
                val currentChat = chat ?: return@ZetaWindowRoot
                // 浮窗里没有 Miuix Scaffold，统一关闭长按菜单
                CompositionLocalProvider(
                    LocalLongPressMenuEnabled provides false,
                    LocalBackend provides
                        (currentChat.conversation?.backend ?: deviceSettings.backend),
                    LocalImageContext provides
                        remember(currentChat.conversation) {
                            ImageLoadContext(currentChat.conversation)
                        },
                    LocalToolDetailContext provides
                        remember(currentChat.conversation) {
                            ToolDetailContext(currentChat.conversation)
                        },
                    LocalOpenConversationLink provides
                        remember(conversations, deviceSettings, currentChat) {
                            { targetId ->
                                val backend =
                                    currentChat.conversation?.backend ?: deviceSettings.backend
                                conversations.openConversationLink(
                                    backend = backend,
                                    sessionId = targetId,
                                    onOpened = {
                                        val intent =
                                            MainActivity.conversationIntent(
                                                this@AssistantActivity,
                                                conversations.current.openKey,
                                            )
                                        val options =
                                            ActivityOptions.makeBasic().apply {
                                                displayId()
                                                    .takeIf { it != 0 }
                                                    ?.let {
                                                        launchDisplayId = it
                                                    }
                                            }
                                        runCatching { startActivity(intent, options.toBundle()) }
                                        close()
                                    },
                                    onMissing = {
                                        showToast(Strings.chatConversationNotFound())
                                    },
                                )
                            }
                        },
                ) {
                    val talk =
                        rememberTalk(
                            autoSend = true,
                            onAsking = { asking ->
                                windowState.onAskingMic(asking)
                                showing = windowState.isShowing
                            },
                        )
                    key(currentChat) {
                        Box(modifier = Modifier.fillMaxSize()) {
                            AssistantScreen(
                                screen = currentChat.screenChip,
                                reply = currentChat.reply,
                                draft = currentChat.draft,
                                suggestions = currentChat.suggestions,
                                sending = currentChat.sending,
                                problem = currentChat.problem,
                                visible = panelVisible,
                                onSend = { currentChat.send(it, lifecycleScope) },
                                onToggleScreen = currentChat::toggleScreen,
                                onOpen = ::openInZeta,
                                onDismiss = ::dismiss,
                                autoFocus = onMainScreen,
                                onStop = { currentChat.conversation?.interrupt() },
                                bottomCornerRadius = bottomCorner,
                                inputHint = currentChat.inputHint,
                                talk = talk,
                                onExitSettled = ::onExitSettled,
                            )
                            EdgeGlow(
                                phase = OverlayPhase.RUNNING,
                                visible = panelVisible && currentChat.thinking,
                                hidden = false,
                                cornerRadius = corner,
                            )
                        }
                    }
                    BackHandler(onBack = ::dismiss)
                }
            }
        }
    }

    private fun createChat(intent: Intent?, applyQuery: Boolean = true): AssistantChat =
        AssistantChat(
                settings = runtime.settings,
                deviceSettings = runtime.deviceSettings,
                conversations = runtime.conversations,
                capture = captureFrom(intent),
            )
            .also { created -> if (applyQuery) applyAssistQuery(intent, created) }

    private fun applyAssistQuery(intent: Intent?, target: AssistantChat) {
        if (intent?.action != Intent.ACTION_ASSIST) return
        intent
            .getStringExtra(SearchManager.QUERY)
            ?.trim()
            ?.takeIf { it.isNotEmpty() }
            ?.let { target.draft.setTextAndPlaceCursorAtEnd(it.take(2000)) }
    }

    /** 浮窗所在屏幕的编号；取不到时当作主屏 0（不关联屏幕的 Context 上 getDisplay 会抛，Robolectric 里的 activity 就是这样）。 */
    private fun displayId(): Int = runCatching { display?.displayId }.getOrNull() ?: 0

    private fun cornerRadius(position: Int): Float =
        runCatching { display?.getRoundedCorner(position)?.radius?.toFloat() }.getOrNull() ?: 0f

    override fun onResume() {
        super.onResume()
        windowState.onResume()
        showing = windowState.isShowing
    }

    /** 浮窗开着时又唤起一次：前台可见时屏幕就是浮窗自己，保持原样（新带来的采集不要）； 若此前因权限框滞留后台或正在退场，立即清理僵尸态并按新 intent 刷新会话与 query。 */
    override fun onNewIntent(intent: Intent) {
        super.onNewIntent(intent)
        setIntent(intent)
        val decision = windowState.onNewIntent()
        showing = windowState.isShowing
        if (decision.cancelDismiss) {
            dismissJob?.cancel()
            dismissJob = null
            panelVisible = true
        }
        if (decision.replaceChat) {
            val previous = chat
            previous?.close()
            AssistCaptures.release(previous?.capture)
            chat = createChat(intent, applyQuery = true)
            panelVisible = true
            return
        }
        val current = chat
        intent.getStringExtra(EXTRA_CAPTURE)?.let { id ->
            AssistCaptures.find(id)
                ?.takeIf { it !== current?.capture }
                ?.let(AssistCaptures::release)
        }
        if (current != null && current.conversation == null) {
            applyAssistQuery(intent, current)
        }
    }

    override fun onStop() {
        super.onStop()
        val decision = windowState.onStop(isChangingConfigurations, isFinishing)
        showing = windowState.isShowing
        if (decision.closeWindow) {
            finishClosed()
        } else if (decision.releaseSession) {
            ZetaVoiceInteractionSession.hideActive()
        }
    }

    override fun onDestroy() {
        dismissJob?.cancel()
        dismissJob = null
        if (windowState.close()) {
            showing = false
            ZetaVoiceInteractionSession.hideActive()
        }
        chat?.close()
        AssistCaptures.release(chat?.capture)
        super.onDestroy()
    }

    private fun currentAnimationScale(): Float =
        if (!ValueAnimator.areAnimatorsEnabled()) 0f
        else ValueAnimator.getDurationScale().coerceAtLeast(0f)

    private fun dismiss() {
        val decision = windowState.beginDismiss(currentAnimationScale())
        if (decision.ignored) return
        showing = windowState.isShowing
        ZetaVoiceInteractionSession.hideActive()
        if (decision.closeImmediately) {
            finishClosed()
            return
        }
        panelVisible = false
        dismissJob?.cancel()
        dismissJob = lifecycleScope.launch {
            delay(decision.fallbackDelayMs)
            if (windowState.close()) finishClosed()
        }
    }

    private fun onExitSettled() {
        if (windowState.onExitSettled()) finishClosed()
    }

    private fun close() {
        if (!windowState.close()) return
        finishClosed()
    }

    private fun finishClosed() {
        dismissJob?.cancel()
        dismissJob = null
        showing = false
        ZetaVoiceInteractionSession.hideActive()
        finish()
        @Suppress("DEPRECATION") overridePendingTransition(0, 0)
    }

    internal fun dismissForTest() = dismiss()

    internal fun setAskingMicForTest(asking: Boolean) {
        windowState.onAskingMic(asking)
        showing = windowState.isShowing
    }

    private fun openInZeta() {
        if (windowState.isClosed || windowState.isDismissing) return
        val current = chat ?: return
        val conversation = current.conversation
        val intent =
            if (conversation != null) {
                MainActivity.conversationIntent(this, conversation.openKey)
            } else {
                val shot = current.capture?.screenshot?.takeIf { current.includeScreen }
                val text = current.draft.text.toString().trim().ifEmpty { null }
                if (shot != null || text != null)
                    conversations.offerIntake(
                        Intake(IntakeSource.Screenshot, text = text, images = listOfNotNull(shot)),
                    )
                Intent(this, MainActivity::class.java)
                    .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_ACTIVITY_SINGLE_TOP)
            }
        val options =
            ActivityOptions.makeBasic().apply {
                displayId().takeIf { it != 0 }?.let { launchDisplayId = it }
            }
        runCatching { startActivity(intent, options.toBundle()) }
            .onFailure { DiagLog.warn(DiagTopic.App, "数字助理打不开 Zeta：${it.javaClass.simpleName}") }
        close()
    }

    private fun captureFrom(intent: Intent?): AssistCapture? {
        intent ?: return null
        intent.getStringExtra(EXTRA_CAPTURE)?.let {
            return AssistCaptures.find(it)
        }
        if (intent.action == Intent.ACTION_ASSIST) {
            DiagLog.info(DiagTopic.App, "数字助理被唤起（ASSIST）")
            return AssistCaptures.fromIntent(
                this,
                intent.getStringExtra(Intent.EXTRA_ASSIST_PACKAGE),
            )
        }
        return null
    }

    companion object {
        private const val EXTRA_CAPTURE = "com.dzshzx.zeta.extra.ASSIST_CAPTURE"

        /** 浮窗开着（没销毁）：再唤起时不重新采屏幕。主线程上读写。 */
        @Volatile
        var showing = false
            private set

        internal fun intent(context: Context, captureId: String): Intent =
            Intent(context, AssistantActivity::class.java)
                .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
                .putExtra(EXTRA_CAPTURE, captureId)
    }
}

/** 助手绑定的设备 [stored]；没绑定或已经从清单里删掉时是 null（设备清单还没到时说不准，先照绑定的算）。 */
internal fun assistantHost(deviceSettings: DeviceSettingsStore, stored: String?): String? =
    stored?.takeIf {
        !deviceSettings.devicesSynced || deviceSettings.remoteHost(it) != null
    }

/** 助手在设备 [backend]（[assistantHost]）上用哪种工具：选了 [stored] 就是它，没选时跟随设备的默认工具。 */
internal fun assistantHarness(
    deviceSettings: DeviceSettingsStore,
    backend: String?,
    stored: String?,
): String = Harnesses.resolveOrDefault(stored ?: backend?.let(deviceSettings::defaultHarness))

/** 浮窗这一次的状态和发送：带上的屏幕、草稿、发出去以后的那个对话。只在主线程上用。 */
@Stable
internal class AssistantChat(
    private val settings: Settings,
    private val deviceSettings: DeviceSettingsStore,
    private val conversations: ConversationStore,
    val capture: AssistCapture?,
) {
    val backend: String?
        get() = assistantHost(deviceSettings, settings.assistantBackend)

    val harness: String
        get() = assistantHarness(deviceSettings, backend, settings.assistantHarness)

    val inputHint: String
        get() = Strings.assistantInputHint(Harnesses.shortTitle(harness))

    val draft = TextFieldState()

    /** 用户没把屏幕内容去掉。 */
    var includeScreen by mutableStateOf(capture != null)
        private set

    var conversation by mutableStateOf<Conversation?>(null)
        private set

    var problem by mutableStateOf<String?>(null)
        private set

    private var runHandle: BackgroundRunHandle? = null

    private var pending by mutableStateOf<String?>(null)

    val sending: Boolean
        get() = pending != null

    val thinking: Boolean
        get() =
            sending ||
                conversation?.let {
                    it.busy && it.pending == null && (reply?.answerLength ?: 0) == 0
                } == true

    /** 带上的屏幕；什么都没采到时为 null。和 [reply] 一样一次快照只算一遍。 */
    val screenChip: ScreenChip? by derivedStateOf {
        val capture = capture?.takeIf { !it.empty } ?: return@derivedStateOf null
        ScreenChip(
            app =
                capture.focusedApp?.label?.trim()?.takeIf { it.isNotEmpty() }
                    ?: Strings.assistantCurrentScreen(),
            thumbnail = capture.screenshot?.preview,
            removed = !includeScreen,
        )
    }

    val suggestions: List<String>
        get() = AssistantSuggestions.forContext(includeScreen && screenChip != null)

    /** 面板上的对话，还没发时为 null；用户去掉了的屏幕不画在问题上面。一次快照只算一遍：流式输出时每出一个字都要重新整理整份对话， 浮窗上又有几处读它。 */
    val reply: ReplyView? by derivedStateOf {
        val sent = screenChip?.takeIf { !it.removed }
        val c = conversation
        if (c != null) {
            AssistantReplies.view(c.items, c.busy, c.pending?.noticeSaid(), sent)
        } else {
            pending?.let {
                AssistantReplies.view(
                    emptyList(),
                    busy = true,
                    waitingFor = null,
                    screen = sent,
                    asking = it,
                )
            }
        }
    }

    fun close() {
        runHandle?.close()
        runHandle = null
        conversation?.watchLive(false)
        conversation = null
    }

    fun toggleScreen() {
        includeScreen = !includeScreen
    }

    /** 第一次：新开一个对话，把问题和屏幕内容发出去，对话放到后台跑。之后：在同一个对话里接着问。 发之前最多等系统把截图和应用内容交齐（[AssistCapture.settle]）。 */
    fun send(text: String, scope: CoroutineScope) {
        val question = text.trim()
        if (question.isEmpty() || sending) return
        problem = null
        conversation?.let {
            it.send(question)
            return
        }
        val targetBackend = backend
        if (targetBackend == null) {
            problem = Strings.assistantNoEnv()
            return
        }
        pending = question
        scope.launch {
            // 长按电源键把进程拉起来时设备清单还没到
            deviceSettings.awaitDevices()
            if (!deviceSettings.usable(targetBackend)) {
                pending = null
                problem =
                    if (backend == null) Strings.assistantNoEnv()
                    else deviceSettings.unavailableReason(targetBackend)
                return@launch
            }
            val capture = capture?.takeIf { includeScreen }
            capture?.settle()
            val shot = capture?.screenshot
            val block = capture?.let { ScreenDigest.contextBlock(it.apps, shot != null) }
            val started =
                Conversation(
                    conversations,
                    deviceSettings.defaultCwd(targetBackend),
                    sessionId = null,
                    title = "",
                    backend = targetBackend,
                    harness = harness,
                )
            val spec =
                HubBackgroundSendSpec(
                    backend = started.backend,
                    cwd = started.cwd,
                    harness = started.harness,
                    model = settings.assistantModel.orEmpty(),
                    effort = settings.assistantEffort.orEmpty(),
                    hint = HINT,
                    text = ScreenDigest.message(question, block),
                    images =
                        listOfNotNull(shot).map {
                            ConvImage(it.mediaType, it.base64, it.original.orEmpty())
                        },
                )
            var sendError: String? = null
            val handle =
                conversations.runInBackground(
                    BackgroundRunRequest(
                        conversation = started,
                        spec = spec,
                        watchLive = true,
                    ),
                    object : BackgroundRunObserver {
                        override fun onSendDone(convId: String?, error: String?) {
                            if (error != null) sendError = error
                        }
                    },
                )
            pending = null
            if (handle == null || (sendError != null && !started.busy)) {
                handle?.close()
                problem =
                    started.items.filterIsInstance<NoticeItem>().lastOrNull { it.error }?.said()
                        ?: sendError
                        ?: Strings.assistantNotSent()
                return@launch
            }
            runHandle = handle
            conversation = started
            DiagLog.info(
                DiagTopic.App,
                "数字助理开了新对话" +
                    if (capture != null) "（带屏幕内容${if (shot != null) "和截图" else ""}）" else "",
            )
        }
    }

    companion object {
        const val HINT =
            "The user invoked Zeta as the phone's digital assistant (for example by long-pressing the power button) " +
                "while another app was on screen. When the message has a <screen_context> block, it describes that screen " +
                "(app name, package, visible text) and the attached image is a screenshot of it. Answer about that screen directly. " +
                "Your reply first appears in a small panel over the app, so lead with the answer and keep it short unless asked for more."
    }
}
