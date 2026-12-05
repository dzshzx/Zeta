package com.dzshzx.zeta.core

import android.os.SystemClock
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import com.dzshzx.zeta.core.voice.ReadAloud
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.phone.AccessibilityGuard
import com.dzshzx.zeta.phone.OverlayBridge
import com.dzshzx.zeta.phone.OverlayFocus
import com.dzshzx.zeta.ui.overlay.ScreenLock

/**
 * 对话在 Zeta 之外怎么让用户知道：顶部状态胶囊显示哪个对话（[overlayFocus]）、一轮结束时的完成提醒和屏幕底部的结果卡片、
 * 回答自动朗读，以及全应用唯一那条通知的焦点计算（[syncFocus]）。 有对话在忙时，由 [AgentService]
 * 唯一的前台服务通知直接承接超级岛（优先等你确认，其次正在进行，都没要看的则退回普通保活通知）；
 * 全部对话都结束后，才发最多一条普通完成通知（[Notifier.completed]）。在主线程上调用。
 */
class TurnAlerts
internal constructor(
    private val hub: ConversationHub,
    private val keepAliveNeeded: () -> Boolean = { false },
) : TurnEvents {
    private val app
        get() = hub.context

    private val main = MainHandler()

    /**
     * 顶部状态胶囊要显示的对话或外部客户端：正在用手机工具的那个（几个都在用时取最近操作的），没有时为 null。
     * 可观察（随对话、手机工具、外部客户端的调用、界面前后台的状态自动更新），在主线程上读。挑法见 [pickFocus]。
     */
    val overlayFocus: OverlayFocus?
        get() = focusState.value

    private val focusState = derivedStateOf { pickFocus() }

    /** 刚结束一轮、胶囊还停留着显示“已完成”的那个，及那一句。 */
    private class Linger(val focus: ConversationFocus, val text: String)

    private var linger by mutableStateOf<Linger?>(null)
    private val endLinger = Runnable { linger = null }

    /**
     * 屏幕底部的结果卡片要显示的那一轮；没有时为 null。一轮结束时按 [ResultCardPolicy.shows] 建， 悬浮层在 [keepsResultCard]
     * 不成立或用户关掉时 [dismissResultCard]。可观察，在主线程上读写。
     */
    var resultCard by mutableStateOf<TurnResult?>(null)
        private set

    /** 正在结束的这一轮用过手机工具的那个对话（[turnEnding] 记下，紧接着的 [turnFinished] 取走：那时手机工具的状态已经清了）。 */
    private var endingWithPhone: Conversation? = null

    /** 最近一次结束时弹了结果卡片的对话的 [Conversation.openKey]：完成提醒据此不响铃（后台运行的也是）。只记 key，不留住对话。 */
    private var carded: String? = null

    /**
     * 胶囊显示谁：
     * - 刚结束一轮的那个先停留 [FINISHED_LINGER_MS]（显示“已完成”），期间它又开始了就照常显示；
     * - 否则在进行中、这一轮用过手机（看屏或动手）的对话，暂停着、用户正接管着的对话，以及正在显示的外部客户端（[BridgeFocus.shown]）里， 照 [choose]
     *   挑：接管着的优先，其余取最近用手机的；
     * - Zeta 的聊天页正显示着这个对话、它又没有后台屏幕时不显示（聊天页上已经看得到进度，照 Eta）。 只读可观察的状态，由 [focusState] 缓存。
     */
    private fun pickFocus(): OverlayFocus? {
        fun visible(c: Conversation) = !(hub.isWatching(c) && c.phone.agentDisplay == null)
        linger
            ?.focus
            ?.takeIf { !it.conversation.busy && visible(it.conversation) }
            ?.let {
                return it
            }
        val conversations =
            hub.liveConversations
                .filter { c ->
                    val phone = c.phone
                    (phone.userControlling || phone.paused || (c.busy && phone.engagedThisTurn)) &&
                        visible(c)
                }
                .map { FocusCandidate(it.overlay, it.phone.engagedAt) }
        val clients = hub.bridgeFoci.filter { it.shown }.map { FocusCandidate(it, it.usedAt) }
        return choose(conversations + clients)
    }

    /** [focus] 正停留在“已完成”时的那一句，否则为 null。 */
    internal fun finishingText(focus: ConversationFocus): String? =
        linger?.takeIf { it.focus === focus && !focus.conversation.busy }?.text

    /** 对话的这一轮就要结束（还没清 busy 和手机工具的状态）。正显示在胶囊上的话，先停留一会儿显示 [text]（“已完成”；后台还有任务时见 [endText]）。 */
    override fun turnEnding(conversation: Conversation, text: String) {
        endingWithPhone = conversation.takeIf { it.phone.engagedThisTurn }
        val focus = conversation.overlay
        if (focusState.value !== focus) return
        linger = Linger(focus, endText(conversation, text))
        main.removeCallbacks(endLinger)
        main.postDelayed(endLinger, FINISHED_LINGER_MS)
    }

    /**
     * 一轮结束了：弹不弹结果卡片、要不要提醒、念不念回答。[text] 是结束的那一句（“已完成”“出错了”“已中断”），提醒上也写它。
     * [stopped]：这一轮是用户叫停的（聊天页或通知栏），不再提醒。
     */
    override fun turnFinished(conversation: Conversation, stopped: Boolean, text: String) {
        val showed =
            offerResultCard(
                conversation,
                usedPhone = endingWithPhone === conversation,
                stopped = stopped,
            )
        endingWithPhone = null
        val key = conversation.openKey
        val othersActive = hub.liveConversations.any { it !== conversation && it.active }
        val stillActive = conversation.active || othersActive || keepAliveNeeded()
        // 后台运行起的对话由 ScheduleRunner 自己提醒；还有其他活跃对话、后台任务或后台保活需求时由前台服务唯一通知承接，不另发完成通知
        if (!stopped && !quiet(conversation) && !stillActive) {
            completedKey = key
            // 弹了结果卡片就不再响铃，免得打扰两次；普通通知留在通知栏里，不占超级岛黑卡片
            Notifier.completed(app, key, title(conversation), text, silent = showed)
        } else if (completedKey == key) {
            clearCompleted()
        }
        if (!stopped) autoRead(conversation)
    }

    /** 当前挂在前台服务上的「等你确认」状态：记录异步取回的工具详情，响铃去重由 [AgentService] 真正发出时统一判断。 */
    private data class WaitingState(
        val key: String,
        val requestId: String,
        val detail: String?,
    )

    private var waiting: WaitingState? = null
    private var progressThrottle: Throttle<LiveStatus>? = null
    private var lastProgress: AgentFocus.Progress? = null

    /** 当前通知栏里那唯一一条普通完成通知对应的对话标识；没有时为 null。 */
    private var completedKey: String? = null

    /** 本进程是否已清理过跨进程/升级遗留的完成通知：首次激活清一次，后续高频刷新不再扫通知栏。 */
    private var clearedStaleAlerts = false

    /** 对话等着的请求变了（来了一个、处理掉了、Claude Code 撤回了、进程没了）：忘掉不再等的请求响过的记录，并刷新前台服务唯一通知。 */
    override fun pendingChanged(conversation: Conversation) {
        if (conversation.pending == null)
            Notifier.forgetRings(
                hub.liveConversations.mapNotNullTo(HashSet()) { it.pending?.requestId },
            )
        hub.onActivityChanged()
    }

    /** 用户看着的对话变了（回到前台、切到后台、切了对话）：看着的那个的完成通知撤掉，并刷新前台服务唯一通知。 */
    override fun watchChanged() {
        if (hub.foreground && completedKey == hub.current.openKey) clearCompleted()
        hub.onActivityChanged()
    }

    /** 新对话拿到正式会话号时，把记录的完成通知、结果卡片标记与等待焦点一并换键，避免点击跳转和已读清理对不上。 */
    override fun sessionChanged(from: String, to: String) {
        if (completedKey == from) completedKey = to
        if (carded == from) carded = to
        if (waiting?.key == from) waiting = waiting?.copy(key = to)
        hub.onActivityChanged()
    }

    /** 用户看着的、后台运行起的对话不发通知（后台运行的由 ScheduleRunner 提醒）。 */
    private fun quiet(conversation: Conversation) =
        hub.isWatching(conversation) || conversation.unattended != null

    /** 触发一次完整的前台服务与焦点同步。 */
    internal fun sync() = hub.onActivityChanged()

    /**
     * 算出前台服务那唯一一条通知当前要承接的对话焦点（由 [AndroidHubPlatform.activityChanged] 统一调用）：
     * - 最高优先级：未静默且停下来等用户确认/回答的对话（上超级岛、带操作按钮，同一请求只响一次）。
     * - 次优先级：未静默、正在回答且没被顶部胶囊占着的对话（上超级岛、走秒，多对话时附注总数，带节流）。
     * - 都没有：返回 null，前台服务退回安静的普通保活通知。
     */
    internal fun syncFocus(conversations: List<Conversation> = hub.liveConversations): AgentFocus? {
        if (completedKey != null || !clearedStaleAlerts) {
            clearedStaleAlerts = true
            clearCompleted()
        }
        val answering = conversations.filter { it.busy }
        val now = System.currentTimeMillis()
        turnStarts.keys.removeAll { !it.busy || it !in conversations }
        answering.forEach { turnStarts.putIfAbsent(it, now) }
        main.removeCallbacks(liveTick)
        val capsule = OverlayBridge.capsuleBounds != null
        // 都停下来等用户时步骤不会自己变，不必再轮询；胶囊显示着时每秒看一次以便退场即接上，否则放宽间隔省电
        if (answering.isNotEmpty() && (capsule || answering.any { it.pending == null })) {
            main.postDelayed(liveTick, if (capsule) LIVE_TICK_MS else BACKGROUND_TICK_MS)
        }
        val visible = conversations.filterNot(::quiet)
        val waitingConv = visible.firstOrNull { it.pending != null }
        if (waitingConv != null) {
            return resolveWaiting(waitingConv, waitingConv.pending!!, visible)
        }
        val capsuleKey =
            (overlayFocus as? ConversationFocus)?.conversation?.openKey?.takeIf { capsule }
        val running = visible.filter { it.busy && it.openKey != capsuleKey }
        if (running.isNotEmpty()) {
            return resolveProgress(running, SystemClock.elapsedRealtime())
        }
        clearProgressState()
        waiting = null
        lastProgress = null
        return null
    }

    /** 前台服务停掉时清空焦点与定时器状态。 */
    internal fun clearFocus() {
        main.removeCallbacks(liveTick)
        clearProgressState()
        waiting = null
        lastProgress = null
        turnStarts.clear()
    }

    private fun resolveWaiting(
        conversation: Conversation,
        request: UserPrompt,
        visible: List<Conversation>,
    ): AgentFocus? {
        clearProgressState()
        val key = conversation.openKey
        val existing = waiting?.takeIf { it.key == key && it.requestId == request.requestId }
        val state = existing ?: startWaiting(conversation, request)
        val detail =
            state.detail
                ?: return lastProgress
                    ?.takeIf { lp -> visible.any { it.openKey == lp.key && it.busy } }
                    .also { lastProgress = it }
        lastProgress = null
        val notice = AlertNotice.waiting(request, detail)
        return AgentFocus.Waiting(
            key = key,
            requestId = request.requestId,
            title = title(conversation),
            text = notice.text,
            short = AlertNotice.waitingStep(request).kind.short,
            right = notice.subject,
            detail = notice.detail,
            replies = notice.replies,
            silent = false,
        )
    }

    private fun startWaiting(conversation: Conversation, request: UserPrompt): WaitingState {
        val key = conversation.openKey
        val tool = AlertNotice.detailed(request)
        if (tool == null) {
            return WaitingState(key, request.requestId, detail = "").also { waiting = it }
        }
        val pending = WaitingState(key, request.requestId, detail = null)
        // 先写 waiting 再调 toolDetail：无中枢或单测里回调可能同步触发
        waiting = pending
        var syncCall = true
        hub.toolDetail(tool.toolName, tool.input) { detail ->
            val current = waiting
            if (current != null && current.requestId == request.requestId) {
                waiting = current.copy(detail = detail.orEmpty())
                if (!syncCall) hub.onActivityChanged()
            }
        }
        syncCall = false
        return waiting ?: pending
    }

    private fun resolveProgress(running: List<Conversation>, clock: Long): AgentFocus {
        waiting = null
        val lead = running.first()
        val throttle =
            progressThrottle
                ?: Throttle(LIVE_INTERVAL_MS, LiveUpdate::minorChange).also {
                    progressThrottle = it
                }
        val status =
            LiveUpdate.status(
                lead.openKey,
                lead.title,
                lead.overlay.stepInfo,
                turnStarts.getValue(lead),
                runningCount = running.size,
            )
        val next = throttle.offer(status, clock)
        val focus =
            when {
                next != null -> AgentFocus.Progress(next).also { lastProgress = it }
                else ->
                    lastProgress?.takeIf { it.live == throttle.published }
                        ?: AgentFocus.Progress(throttle.published!!).also { lastProgress = it }
            }
        scheduleFlush(clock)
        return focus
    }

    private fun clearProgressState() {
        progressThrottle = null
        main.removeCallbacks(flushProgress)
    }

    private fun clearCompleted() {
        completedKey = null
        Notifier.clearAlerts(app)
    }

    /**
     * 对话 [key] 的提醒上第 [index] 个按钮按下了（[AlertReplyReceiver]），按钮是为请求 [requestId] 发的。那个请求还在等就照按钮回答，
     * 回答后请求没了，[pendingChanged] 随即刷新通知；已经处理掉的不再回答，顺手刷新掉过时的焦点。
     */
    internal fun reply(key: String, requestId: String, index: Int) {
        val conversation = hub.findConversation(key)
        val pending = conversation?.pending
        if (conversation == null || pending == null) {
            hub.onActivityChanged()
            return
        }
        if (pending.requestId != requestId) return
        val reply = AlertNotice.replies(pending).getOrNull(index) ?: return
        if (pending is PermissionRequest)
            conversation.reply(pending, AlertNotice.permissionReply(pending, reply))
    }

    /**
     * 一轮结束时说的那句：这一轮答完了、后台任务（子代理、后台命令）还在跑时，活还没干完，不说 [text]（“已完成”），说还有几个在跑。 它们做完后 Claude Code
     * 会接着答一轮，那一轮结束时才是“已完成”。
     */
    private fun endText(conversation: Conversation, text: String): String {
        val tasks = conversation.backgroundTasks
        return if (tasks > 0 && text == Strings.coreTurnDone()) Strings.coreTurnDoneWithTasks(tasks)
        else text
    }

    /** 提醒的标题：对话标题。 */
    private fun title(conversation: Conversation) = conversation.title.ifBlank { "Zeta" }

    /** 一轮结束时要不要弹结果卡片（见 [ResultCardPolicy.shows]），要的话换上这一轮的。返回弹了没有。 */
    private fun offerResultCard(
        conversation: Conversation,
        usedPhone: Boolean,
        stopped: Boolean,
    ): Boolean {
        val others = hub.liveConversations.filter { it !== conversation }
        // 后台运行上报了没有变化：跑完不提醒，卡片也不弹
        val show =
            conversation.unattended?.quiet != true &&
                ResultCardPolicy.shows(
                    usedPhone = usedPhone,
                    stopped = stopped,
                    zetaForeground = hub.foreground,
                    locked = ScreenLock.hides(hub.settings.phoneDisplay),
                    overlayReady = AccessibilityGuard.connected,
                    phoneInUse = others.any { it.busy && it.phone.engagedThisTurn },
                )
        carded = conversation.openKey.takeIf { show }
        if (show) resultCard = TurnResult(conversation, others.filterTo(HashSet()) { it.busy })
        return show
    }

    /** 显示着的结果卡片还留不留（见 [ResultCardPolicy.keeps]）。只读可观察的状态，悬浮层据此收起；[locked] 是锁屏或息屏。 */
    internal fun keepsResultCard(card: TurnResult, locked: Boolean): Boolean {
        val others = hub.liveConversations.filter { it !== card.conversation }
        return ResultCardPolicy.keeps(
            zetaForeground = hub.foreground,
            locked = locked,
            newTurn = card.conversation.busy || others.any { it.busy && it !in card.busyBefore },
            phoneInUse = others.any { it.busy && it.phone.engagedThisTurn },
        )
    }

    /** 收起结果卡片（用户关掉、超时，或不再留）。 */
    fun dismissResultCard(card: TurnResult) {
        if (resultCard === card) resultCard = null
    }

    /** [conversation] 最近一次结束时弹了结果卡片：它的完成提醒不必再响铃。 */
    internal fun showedResultCard(conversation: Conversation): Boolean =
        carded == conversation.openKey

    /** 开了“回答自动朗读”时，正显示着的对话这一轮以回答收尾就念出来（出错、停在工具步骤上的不念）。 定时任务起的对话不念：用户多半不在跟前。 */
    private fun autoRead(conversation: Conversation) {
        if (
            !hub.settings.autoReadAnswers ||
                conversation !== hub.current ||
                conversation.unattended != null
        )
            return
        val answer = conversation.items.lastOrNull() as? AnswerItem ?: return
        if (answer.text.isNotBlank()) ReadAloud.speak(app, answer.id, answer.text)
    }

    /** 正在回答的对话这一轮从什么时候开始（墙上时钟），通知上走秒用。 */
    private val turnStarts = HashMap<Conversation, Long>()

    /** 有对话在回答（不全是在等用户）时每秒看一次当前步骤：步骤变了不会调 [ConversationHub.onActivityChanged]。 */
    private val liveTick = Runnable { hub.onActivityChanged() }

    /** 节流记下的那份到点了就刷新前台服务通知。 */
    private val flushProgress = Runnable {
        val now = SystemClock.elapsedRealtime()
        if (progressThrottle?.poll(now) != null) {
            hub.onActivityChanged()
        }
        scheduleFlush(now)
    }

    private fun scheduleFlush(now: Long) {
        main.removeCallbacks(flushProgress)
        progressThrottle?.dueIn(now)?.let { main.postDelayed(flushProgress, it) }
    }

    /** 胶囊的一个候选：[usedAt] 是它最近一次用手机的时间（墙上时钟）。 */
    internal class FocusCandidate(val focus: OverlayFocus, val usedAt: Long)

    internal companion object {
        /** 几个候选里胶囊显示哪个：接管着的优先，其余取最近用手机的；没有候选时为 null。 */
        fun choose(candidates: List<FocusCandidate>): OverlayFocus? =
            candidates
                .maxWithOrNull(
                    compareBy<FocusCandidate> { it.focus.userControlling }.thenBy { it.usedAt },
                )
                ?.focus

        /** 悬浮胶囊显示时多久看一次当前步骤，以便退场时及时由通知接上。 */
        private const val LIVE_TICK_MS = 1_000L

        /** 退后台或息屏后由通知承接时的轮询间隔。 */
        private const val BACKGROUND_TICK_MS = 2_000L

        /** 同一个对话的通知上只是步骤、进度变了时，两次更新至少隔这么久。 */
        private const val LIVE_INTERVAL_MS = 5_000L

        /** 一轮结束后胶囊停留显示“已完成”多久。 */
        private const val FINISHED_LINGER_MS = 2_000L
    }
}
