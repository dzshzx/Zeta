package com.dzshzx.zeta.core

import android.app.Application
import android.os.SystemClock
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import com.dzshzx.zeta.core.hub.HubBridge
import com.dzshzx.zeta.core.voice.ReadAloud
import com.dzshzx.zeta.core.voice.VoiceInput
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.phone.AccessibilityGuard
import com.dzshzx.zeta.phone.OverlayFocus
import com.dzshzx.zeta.phone.OverlayRuntimeState
import com.dzshzx.zeta.phone.PhoneTools
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow

/** 一轮的进展交给谁提醒（手机上是 [TurnAlerts]：胶囊、结果卡片、对话那条通知）。 */
interface TurnEvents {
    /** 界面上的当前对话或前后台变了：正看着的那个的提醒不必留着。 */
    fun watchChanged()

    /** [conversation] 这一轮就要结束，[text] 是停留的那一句（“已完成”）。 */
    fun turnEnding(conversation: Conversation, text: String)

    /**
     * [conversation] 这一轮结束了：[stopped] 是用户叫停的，[text] 是结束的那一句，[preview] 是回复（或失败提示）的纯文本开头，[answer]
     * 是本轮最终回答正文。
     */
    fun turnFinished(
        conversation: Conversation,
        stopped: Boolean,
        text: String = Strings.coreTurnDone(),
        preview: String = "",
        answer: String = "",
    )

    /** [conversation] 等用户回答的请求变了。 */
    fun pendingChanged(conversation: Conversation)

    /** 对话的标识从 [from] 换成了 [to]（新对话拿到会话号）。 */
    fun sessionChanged(from: String, to: String) {}

    /** 活跃对话、环境维护或手机工具状态发生变化，需刷新保活与焦点状态。 */
    fun activityChanged() {}

    /** 息屏等已知交互态的场景：透传 [interactiveOverride]，避免读取到滞后的系统交互态。 */
    fun activityChanged(interactiveOverride: Boolean?) = activityChanged()

    /** [conversation] 当前是否正在悬浮胶囊或结果卡片中展示，延迟回收时需排除。 */
    fun isRetainedByOverlay(conversation: Conversation): Boolean = false

    /** 终态原子收尾屏障入口：进入期间暂缓中间 [activityChanged]/[sync] 避免超级岛在结果卡出现前闪现。 */
    fun beginTurnFinalizing(conversation: Conversation) {}

    /** 终态原子收尾屏障出口：退出后统一执行单次 [sync]。 */
    fun endTurnFinalizing(conversation: Conversation) {}
}

/**
 * 对话在 Zeta 之外怎么让用户知道：顶部状态胶囊显示哪个对话（[overlayFocus]）、一轮结束时的完成提醒和屏幕底部的结果卡片、 回答自动朗读，以及驱动
 * [FocusCoordinator] 将全应用唯一保活/超级岛焦点决策渲染到 [AgentService] 与 [Notifier]。 在主线程上调用。
 */
class TurnAlerts
internal constructor(
    private val app: Application,
    private val settings: Settings,
    private val conversationsProvider: () -> ConversationStore,
    private val phoneHostProvider: () -> PhoneHost,
    private val bridgeProvider: () -> HubBridge?,
    private val coordinator: FocusCoordinator = FocusCoordinator(),
    private val scheduleNameProvider: (Conversation) -> String? = { null },
    private val phoneKeepAliveProvider: () -> Boolean = { false },
    private val overlayState: StateFlow<OverlayRuntimeState> =
        MutableStateFlow(OverlayRuntimeState()),
) : TurnEvents {
    private val conversations: ConversationStore
        get() = conversationsProvider()

    private val main = MainHandler()

    /**
     * 顶部状态胶囊要显示的对话或外部客户端：正在用手机工具的那个（几个都在用时取最近操作的），没有时为 null。
     * 可观察（随对话、手机工具、外部客户端的调用、界面前后台的状态自动更新），在主线程上读。挑法见 [pickFocus]。
     */
    val overlayFocus: OverlayFocus?
        get() = focusState.value

    private val focusState = derivedStateOf { pickFocus() }

    /**
     * 正显示在胶囊上的对话答完了一轮，[text] 是那一轮结束的那一句。先停留一会儿（[lingering]），停留完了 [text]
     * 还留着，退场动画读它；对话又开始一轮或放开了才整个丢掉（[dropStaleEnding]）。
     */
    private class Ending(val focus: ConversationFocus, val text: String) {
        var lingering by mutableStateOf(true)

        /** 那一轮已经收尾完。收尾途中对话还算在忙，置真以后再忙起来就是下一轮了。 */
        var settled = false
    }

    private var ending by mutableStateOf<Ending?>(null)
    private var viewingDisplayOwner by mutableStateOf<PhoneTools?>(null)
    private val endLinger = Runnable {
        ending?.let {
            it.lingering = false
            conversations.onWatchOrOverlayReleased(it.focus.conversation)
        }
    }

    /**
     * 屏幕底部的结果卡片要显示的那一轮；没有时为 null。一轮结束时按 [ResultCardPolicy.shows] 建， 悬浮层在 [keepsResultCard]
     * 不成立或用户关掉时 [dismissResultCard]。可观察，在主线程上读写。
     */
    var resultCard by mutableStateOf<TurnResult?>(null)
        private set

    private var endingWithPhone: Conversation? = null

    private var carded: String? = null

    /** 终态原子收尾屏障：进入期间跳过中间 sync，退出后合并为单次 sync，消除胶囊退场与结果卡之间的超级岛闪现。 */
    private var finalizingDepth = 0
    private var pendingInteractiveOverride: Boolean? = null

    /** 聊天内全屏查看器（`AgentDisplayViewer`）打开/关闭时上报当前正在查看的手机工具实例，防止浮窗叠加并避免双路采集帧。 */
    internal fun setViewingVirtualDisplay(phone: PhoneTools, viewing: Boolean) {
        val next =
            when {
                viewing -> phone
                viewingDisplayOwner === phone -> null
                else -> return
            }
        if (viewingDisplayOwner === next) return
        viewingDisplayOwner = next
        activityChanged()
    }

    private fun pickFocus(): OverlayFocus? {
        fun visible(c: Conversation): Boolean {
            val phone = c.phoneTools
            val hasAny = phone?.agentDisplayAlive == true
            val hasAwake = hasAny && !phone!!.agentDisplayAsleep
            val viewingInApp = phone != null && viewingDisplayOwner === phone
            return CapsulePresentationPolicy.resolve(
                zetaForeground = conversations.foreground,
                watchingOwner = conversations.isWatching(c),
                hasAnyVirtualDisplay = hasAny,
                hasAwakeVirtualDisplay = hasAwake,
                viewingVirtualDisplayInApp = viewingInApp,
                actingOnMain = phone?.actingOnMain == true,
            ) != CapsuleVisibility.HIDDEN
        }
        val items =
            conversations.liveConversations.mapNotNull { c ->
                val phone = c.phoneTools ?: return@mapNotNull null
                val focus = c.overlay ?: return@mapNotNull null
                val eligible =
                    (phone.userControlling || phone.paused || (c.busy && phone.engagedThisTurn)) &&
                        visible(c)
                if (eligible) FocusCandidate(focus, phone.engagedAt) else null
            }
        val clients =
            phoneHostProvider().bridgeFoci.filter { it.shown }.map { FocusCandidate(it, it.usedAt) }
        val candidates = items + clients
        // 高优先级接管/暂停态绝不被另一会话的 FinishingLinger 压制
        val heldCandidate = candidates.filter { it.focus.phase.held }
        if (heldCandidate.isNotEmpty()) return choose(heldCandidate)
        ending
            ?.takeIf { it.lingering }
            ?.focus
            ?.takeIf { !it.conversation.busy && visible(it.conversation) }
            ?.let {
                return it
            }
        return choose(candidates)
    }

    /** [focus] 上一轮结束的那一句。停留完了也给，退场动画要用；这时又暂停或接管着的除外，胶囊是为它们显示的。 */
    internal fun finishingText(focus: ConversationFocus): String? =
        ending
            ?.takeIf {
                it.focus === focus &&
                    !focus.conversation.busy &&
                    (it.lingering || !(focus.phone.paused || focus.userControlling))
            }
            ?.text

    private fun dropStaleEnding() {
        val last = ending ?: return
        val conversation = last.focus.conversation
        if (conversation.isReleased || (last.settled && conversation.busy)) {
            ending = null
            main.removeCallbacks(endLinger)
        }
    }

    /** 对话的这一轮就要结束（还没清 busy 和手机工具的状态）。正显示在胶囊上的话，先停留一会儿显示 [text]（“已完成”；后台还有任务时见 [endText]）。 */
    override fun turnEnding(conversation: Conversation, text: String) {
        dropStaleEnding()
        endingWithPhone = conversation.takeIf { it.phoneTools?.usedPhoneInTurn == true }
        val focus = conversation.overlay ?: return
        if (focusState.value !== focus) return
        ending = Ending(focus, endText(conversation, text))
        main.removeCallbacks(endLinger)
        main.postDelayed(endLinger, FINISHED_LINGER_MS)
    }

    /**
     * 一轮结束了：弹不弹结果卡片、要不要提醒、念不念回答。[text] 是结束的那一句（“已完成”“出错了”“已中断”），[preview]
     * 是本轮回复或失败提示的纯文本开头（非空时优先用作完成通知正文）。[stopped]：这一轮是用户叫停的（聊天页或通知栏），不再提醒。
     */
    override fun turnFinished(
        conversation: Conversation,
        stopped: Boolean,
        text: String,
        preview: String,
        answer: String,
    ) {
        ending?.takeIf { it.focus.conversation === conversation }?.settled = true
        dropStaleEnding()
        val showed =
            offerResultCard(
                conversation,
                usedPhone = endingWithPhone === conversation,
                stopped = stopped,
            )
        // 结果卡片命中时立即撤掉 2s ending 停留，避免“已完成”胶囊与底部结果卡片叠显
        if (showed && ending?.focus?.conversation === conversation) {
            ending = null
            main.removeCallbacks(endLinger)
        }
        endingWithPhone = null
        val action =
            coordinator.onTurnFinished(
                snapshot = snapshot(),
                conversationKey = conversation.openKey,
                title = title(conversation),
                conversationActive = conversation.active,
                stopped = stopped,
                quiet = suppressCompletion(conversation),
                showedResultCard = showed,
                text = text,
                preview = preview,
            )
        applyCompleted(action)
        if (!stopped) autoRead(conversation, answer)
    }

    /** 对话等着的请求变了（来了一个、处理掉了、CLI 撤回了、进程没了）：统一经协调器刷新焦点与响铃状态。 */
    override fun pendingChanged(conversation: Conversation) = sync()

    /** 用户看着的对话变了（回到前台、切到后台、切了对话）：看着的那个的完成通知撤掉，并刷新前台服务唯一通知。 */
    override fun watchChanged() = sync()

    /** 活跃对话、环境维护或手机工具状态发生变化，统一经协调器刷新保活与焦点状态。 */
    override fun activityChanged() = sync()

    /** 息屏等已知交互态的场景：将 [interactiveOverride] 透传给 [sync]，避免带着滞后的交互态刷新通知。 */
    override fun activityChanged(interactiveOverride: Boolean?) = sync(interactiveOverride)

    /** 新对话拿到正式会话号时，把记录的完成通知、结果卡片标记与轮次开始时间一并换键，避免点击跳转和已读清理对不上。 */
    override fun sessionChanged(from: String, to: String) {
        if (carded == from) carded = to
        coordinator.onSessionChanged(from, to)
        sync()
    }

    /** 通用完成通知静默条件：用户正看着该对话或它由后台运行托管（各自另有提醒机制）。 */
    private fun suppressCompletion(conversation: Conversation) =
        conversations.isWatching(conversation) || conversation.unattended != null

    override fun beginTurnFinalizing(conversation: Conversation) {
        finalizingDepth++
    }

    override fun endTurnFinalizing(conversation: Conversation) {
        if (finalizingDepth == 0) return
        finalizingDepth--
        if (finalizingDepth == 0) {
            val override = pendingInteractiveOverride
            pendingInteractiveOverride = null
            sync(override)
        }
    }

    internal fun sync(interactiveOverride: Boolean? = null) {
        if (finalizingDepth > 0) {
            if (interactiveOverride != null) {
                pendingInteractiveOverride =
                    if (pendingInteractiveOverride == false || !interactiveOverride) false else true
            }
            return
        }
        dropStaleEnding()
        var snap = snapshot(interactiveOverride)
        var decision = coordinator.reconcile(snap)
        var clearCompleted = decision.completed == CompletedNoticeAction.Clear
        val fetch = decision.fetchToolDetail
        if (fetch != null && fetchToolDetailSync(fetch)) {
            snap = snapshot(interactiveOverride)
            decision = coordinator.reconcile(snap)
            clearCompleted = clearCompleted || decision.completed == CompletedNoticeAction.Clear
        }
        if (clearCompleted) Notifier.clearAlerts(app)
        applyServiceDecision(decision)
    }

    private fun fetchToolDetailSync(fetch: ToolDetailFetch): Boolean {
        var inSync = true
        var fetchedSync = false
        val bridge = bridgeProvider()
        if (bridge == null) {
            if (coordinator.onToolDetail(fetch.requestId, null)) fetchedSync = true
        } else {
            val conversation =
                conversations.liveConversations.firstOrNull { it.openKey == fetch.key }
            bridge.toolDetail(
                conversation = conversation,
                promptId = fetch.requestId,
                name = fetch.toolName,
                input = fetch.input,
            ) { detail ->
                if (!coordinator.onToolDetail(fetch.requestId, detail?.text)) return@toolDetail
                if (inSync) fetchedSync = true else sync()
            }
        }
        inSync = false
        return fetchedSync
    }

    override fun isRetainedByOverlay(conversation: Conversation): Boolean =
        (overlayFocus as? ConversationFocus)?.conversation === conversation ||
            resultCard?.conversation === conversation

    private fun snapshot(interactiveOverride: Boolean? = null): FocusSnapshot {
        // 停靠在侧边的小标记看不到在做什么：当作没显示，超级岛和完成通知照常
        val capsuleVisible = overlayState.value.capsuleVisible
        val capsuleKey =
            if (capsuleVisible) (overlayFocus as? ConversationFocus)?.conversation?.openKey
            else null
        val watchingKey = if (conversations.foreground) conversations.current.openKey else null
        val statuses =
            conversations.liveConversations.map { conv ->
                ConversationStatus(
                    key = conv.openKey,
                    title = conv.title,
                    backend = conv.backend,
                    active = conv.active,
                    busy = conv.busy,
                    backgroundTasks = conv.backgroundTasks,
                    offline = conv.offline,
                    // 仅后台运行托管对话彻底静默不上岛；用户正看着的对话保留静默焦点通知，使 HyperOS 置于应用态并在切回桌面时直接上岛
                    quiet = conv.unattended != null,
                    pending = conv.pending,
                    step = conv.overlay?.stepInfo ?: Step("", StepKind.THINKING),
                    agentDisplayApp = conv.phoneSession?.agentDisplayApp,
                    scheduleName =
                        if (conv.unattended != null) scheduleNameProvider(conv) else null,
                )
            }
        val phoneHost = phoneHostProvider()
        val interactive = interactiveOverride ?: ScreenLock.isScreenInteractive(app)
        return FocusSnapshot(
            conversations = statuses,
            externalClientConnected = phoneHost.externalClientConnected,
            phoneCallRunning = phoneHost.phoneCallRunning(),
            phoneKeepAlive = phoneKeepAliveProvider(),
            capsuleVisible = capsuleVisible,
            capsuleConversationKey = capsuleKey,
            resultCardVisible = resultCard != null,
            watchingKey = watchingKey,
            interactive = interactive,
            monoNowMs = SystemClock.elapsedRealtime(),
            wallNowMs = System.currentTimeMillis(),
        )
    }

    private fun applyServiceDecision(decision: FocusDecision) {
        main.removeCallbacks(liveTick)
        decision.liveTickDelayMs?.let { main.postDelayed(liveTick, it) }
        main.removeCallbacks(flushProgress)
        decision.progressFlushDelayMs?.let { main.postDelayed(flushProgress, it) }
        AgentService.update(app, decision.service)
    }

    private fun applyCompleted(action: CompletedNoticeAction) {
        when (action) {
            CompletedNoticeAction.Keep -> Unit
            CompletedNoticeAction.Clear -> Notifier.clearAlerts(app)
            is CompletedNoticeAction.Post ->
                Notifier.completed(
                    app,
                    action.key,
                    action.title,
                    action.text,
                    bigText = action.bigText,
                    silent = action.silent,
                )
        }
    }

    /**
     * 对话 [key] 的提醒上第 [index] 个按钮按下了（[AlertReplyReceiver]），按钮是为请求 [requestId] 发的。那个请求还在等就照按钮回答，
     * 回答后请求没了，[pendingChanged] 随即刷新通知；已经处理掉的不再回答，顺手刷新掉过时的焦点。
     */
    internal fun reply(key: String, requestId: String, index: Int) {
        val conversation = conversations.findConversation(key)
        val pending = conversation?.pending
        if (conversation == null || pending == null) {
            sync()
            return
        }
        if (pending.requestId != requestId) return
        val reply = AlertNotice.replies(pending).getOrNull(index) ?: return
        if (pending is PermissionRequest)
            conversation.reply(pending, AlertNotice.permissionReply(pending, reply))
    }

    /**
     * 一轮结束时说的那句：这一轮答完了、后台任务（子代理、后台命令）还在跑时，活还没干完，不说 [text]（“已完成”），说还有几个在跑。 它们做完后 CLI
     * 会接着答一轮，那一轮结束时才是“已完成”。
     */
    private fun endText(conversation: Conversation, text: String): String {
        val tasks = conversation.backgroundTasks
        return if (tasks > 0 && text == Strings.coreTurnDone()) Strings.coreTurnDoneWithTasks(tasks)
        else text
    }

    private fun title(conversation: Conversation) = conversation.title.ifBlank { "Zeta" }

    private fun offerResultCard(
        conversation: Conversation,
        usedPhone: Boolean,
        stopped: Boolean,
    ): Boolean {
        val others = conversations.liveConversations.filter { it !== conversation }
        val show =
            conversation.unattended?.quiet != true &&
                ResultCardPolicy.shows(
                    usedPhone = usedPhone,
                    stopped = stopped,
                    zetaForeground = conversations.foreground,
                    locked = ScreenLock.hides(settings.phoneDisplay),
                    overlayReady = AccessibilityGuard.connected,
                    phoneInUse = others.any { it.busy && it.phoneTools?.engagedThisTurn == true },
                )
        carded = conversation.openKey.takeIf { show }
        if (show) resultCard = TurnResult(conversation, others.filterTo(HashSet()) { it.busy })
        return show
    }

    /** 显示着的结果卡片还留不留（见 [ResultCardPolicy.keeps]）。只读可观察的状态，悬浮层据此收起；[locked] 是锁屏或息屏。 */
    internal fun keepsResultCard(card: TurnResult, locked: Boolean): Boolean {
        val others = conversations.liveConversations.filter { it !== card.conversation }
        return ResultCardPolicy.keeps(
            zetaForeground = conversations.foreground,
            locked = locked,
            newTurn = card.conversation.busy || others.any { it.busy && it !in card.busyBefore },
            phoneInUse = others.any { it.busy && it.phoneTools?.engagedThisTurn == true },
        )
    }

    /** 收起结果卡片（用户关掉、超时，或不再留），并立即同步焦点以恢复并发超级岛。 */
    fun dismissResultCard(card: TurnResult) {
        if (resultCard === card) {
            resultCard = null
            conversations.onWatchOrOverlayReleased(card.conversation)
            sync()
        }
    }

    /** [conversation] 最近一次结束时弹了结果卡片：它的完成提醒不必再响铃。 */
    internal fun showedResultCard(conversation: Conversation): Boolean =
        carded == conversation.openKey

    private fun autoRead(conversation: Conversation, eventAnswer: String = "") {
        if (
            !settings.autoReadAnswers ||
                VoiceInput.active ||
                conversation !== conversations.current ||
                conversation.unattended != null
        )
            return
        val localAnswer = conversation.items.lastOrNull() as? AnswerItem
        if (eventAnswer.isNotBlank()) {
            val readId =
                if (localAnswer != null && localAnswer.text.trim() == eventAnswer.trim()) {
                    localAnswer.id
                } else {
                    "turn:${conversation.openKey}:${SystemClock.elapsedRealtime()}"
                }
            ReadAloud.speak(app, readId, eventAnswer)
            return
        }
        val interactive = ScreenLock.isScreenInteractive(app)
        if (!interactive) return
        if (localAnswer != null && localAnswer.text.isNotBlank()) {
            ReadAloud.speak(app, localAnswer.id, localAnswer.text)
        }
    }

    private val liveTick = Runnable { sync() }

    private val flushProgress = Runnable { sync() }

    internal class FocusCandidate(val focus: OverlayFocus, val usedAt: Long)

    internal companion object {
        /** 几个候选里胶囊显示哪个：严格按 `USER_CONTROLLING > PAUSED > RUNNING` 排序，同档取最近用手机的；没有候选时为 null。 */
        fun choose(candidates: List<FocusCandidate>): OverlayFocus? =
            candidates
                .maxWithOrNull(
                    compareBy<FocusCandidate> {
                            if (it.focus.userControlling) GuiControlMode.USER_CONTROLLING.priority
                            else GuiControlMode.from(it.focus.phase).priority
                        }
                        .thenBy { it.usedAt },
                )
                ?.focus

        private const val FINISHED_LINGER_MS = 2_000L
    }
}
