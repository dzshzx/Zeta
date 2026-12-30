package com.dzshzx.zeta.core

import com.dzshzx.zeta.i18n.Strings
import kotlinx.serialization.json.JsonObject

internal data class ConversationStatus(
    val key: String,
    val title: String,
    /** 对话所在主机（远程主机 ID 等）。 */
    val backend: String,
    /** 保活意义上的活跃：在回答、等确认、或有后台任务（对应 [Conversation.active]）。 */
    val active: Boolean,
    val busy: Boolean,
    val backgroundTasks: Int = 0,
    val offline: Boolean = false,
    /** 后台运行（定时任务/通知触发）托管的对话保持静默，不上超级岛、不发通用完成通知。 */
    val quiet: Boolean = false,
    val pending: UserPrompt? = null,
    val step: Step = Step("", StepKind.THINKING),
    val agentDisplayApp: String? = null,
    /** 定时任务/通知触发名（优先级高于对话标题）。 */
    val scheduleName: String? = null,
)

internal data class FocusSnapshot(
    val conversations: List<ConversationStatus>,
    val externalClientConnected: Boolean = false,
    val phoneCallRunning: Boolean = false,
    val phoneKeepAlive: Boolean = false,
    val capsuleVisible: Boolean = false,
    val capsuleConversationKey: String? = null,
    /** 底部结果卡片是否正在展示（屏蔽并发进行中超级岛防闪现，绝不压制高优 Waiting 审批）。 */
    val resultCardVisible: Boolean = false,
    val watchingKey: String? = null,
    val interactive: Boolean = true,
    val monoNowMs: Long = 0L,
    val wallNowMs: Long = 0L,
)

internal sealed interface CompletedNoticeAction {
    data object Keep : CompletedNoticeAction

    data object Clear : CompletedNoticeAction

    data class Post(
        val key: String,
        val title: String,
        val text: String,
        val bigText: String? = null,
        val silent: Boolean,
    ) : CompletedNoticeAction
}

internal data class ToolDetailFetch(
    val key: String,
    val requestId: String,
    val toolName: String,
    val input: JsonObject?,
)

internal data class FocusDecision(
    val service: StatusNotice,
    val completed: CompletedNoticeAction,
    val fetchToolDetail: ToolDetailFetch? = null,
    val liveTickDelayMs: Long? = null,
    val progressFlushDelayMs: Long? = null,
)

internal class FocusCoordinator {
    private val rungRequests = HashSet<String>()
    private val toolDetails = HashMap<String, String>()
    private var lastActivePendingIds: Set<String> = emptySet()
    private var fetchingDetailRequestId: String? = null

    private var completedKey: String? = null
    private var clearedStaleAlerts = false

    private val turnStarts = HashMap<String, Long>()
    private var progressThrottle: Throttle<LiveStatus>? = null
    private var lastProgress: AgentFocus.Progress? = null

    private var lastBaseStatus: StatusNotice? = null
    private var lastEmittedStatus: StatusNotice? = null

    /** 有活跃工作（外部客户端连接或任意对话活跃）：用于判断是否抑制普通完成通知 `ID_ALERT`。 */
    fun hasActiveWork(snapshot: FocusSnapshot): Boolean =
        snapshot.externalClientConnected || snapshot.conversations.any { it.active }

    /** 统一保活判定：有活跃工作或手机工具后台保活开启时，必须由前台服务保活（`ID_STATUS`）。 */
    fun isActive(snapshot: FocusSnapshot): Boolean =
        hasActiveWork(snapshot) || snapshot.phoneKeepAlive

    /** 根据当前快照归约出前台服务、唯一超级岛焦点、完成通知清理与调度间隔。 */
    fun reconcile(snapshot: FocusSnapshot): FocusDecision {
        prunePendingState(snapshot.conversations)
        if (!hasActiveWork(snapshot)) return reconcileInactive(snapshot)
        val completed = clearCompletedOnActive()
        val hasAnswering = syncTurnStarts(snapshot)
        val outcome = resolveFocus(snapshot)
        val liveTickDelayMs = liveTickDelay(snapshot, hasAnswering, outcome.focus)
        val (runningText, runningCount) =
            if (outcome.focus == null) runningSummary(snapshot) else null to 0
        val base =
            StatusNotice(
                active = true,
                busy = isBusy(snapshot),
                runningText = runningText,
                runningCount = runningCount,
                wakeLock = needsWakeLock(snapshot),
                focus = outcome.focus,
            )
        return FocusDecision(
            service = applyRingDedup(base),
            completed = completed,
            fetchToolDetail = outcome.fetchToolDetail,
            liveTickDelayMs = liveTickDelayMs,
            progressFlushDelayMs =
                if (snapshot.interactive) progressThrottle?.dueIn(snapshot.monoNowMs) else null,
        )
    }

    /** 一轮结束时决定是否发出唯一一条普通完成通知（不上超级岛）；仍有保活需求、静默或用户叫停时不发。 */
    fun onTurnFinished(
        snapshot: FocusSnapshot,
        conversationKey: String,
        title: String,
        conversationActive: Boolean,
        stopped: Boolean,
        quiet: Boolean,
        showedResultCard: Boolean,
        text: String,
        preview: String = "",
    ): CompletedNoticeAction {
        val stillActive = conversationActive || hasActiveWork(snapshot)
        if (!stopped && !quiet && !stillActive) {
            completedKey = conversationKey
            val trimmed = preview.trim()
            return CompletedNoticeAction.Post(
                key = conversationKey,
                title = title.ifBlank { "Zeta" },
                text = trimmed.ifEmpty { text },
                bigText = trimmed.ifEmpty { null },
                silent = showedResultCard,
            )
        }
        if (completedKey == conversationKey) {
            completedKey = null
            return CompletedNoticeAction.Clear
        }
        return CompletedNoticeAction.Keep
    }

    /** 补拉到的工具确认详情到达：若对应请求仍在等待则返回 true，调用方随即重新 [reconcile]。 */
    fun onToolDetail(requestId: String, detail: String?): Boolean {
        if (fetchingDetailRequestId == requestId) fetchingDetailRequestId = null
        if (requestId !in lastActivePendingIds) return false
        toolDetails[requestId] = detail.orEmpty()
        return true
    }

    /** 新对话拿到正式会话号时，把已完成通知、轮次开始时间与最近进度一并换键。 */
    fun onSessionChanged(from: String, to: String) {
        if (completedKey == from) completedKey = to
        turnStarts.remove(from)?.let { turnStarts.putIfAbsent(to, it) }
        lastProgress
            ?.takeIf { it.key == from }
            ?.let {
                lastProgress = it.copy(live = it.live.copy(key = to))
            }
    }

    /** 跨端同步得知会话 [sessionId] 已读：仅撤回对应的已完成通知，不动进行中焦点或审批请求。 */
    fun onSessionRead(sessionId: String): CompletedNoticeAction {
        if (sessionId.isNotEmpty() && completedKey == sessionId) {
            completedKey = null
            return CompletedNoticeAction.Clear
        }
        return CompletedNoticeAction.Keep
    }

    private fun reconcileInactive(snapshot: FocusSnapshot): FocusDecision {
        clearActiveFocusState()
        val completed = clearWatchedCompleted(snapshot)
        val keepAlive = snapshot.phoneKeepAlive
        val base =
            StatusNotice(
                active = keepAlive,
                busy = false,
                wakeLock = keepAlive && needsWakeLock(snapshot),
                phoneKeepAlive = keepAlive,
            )
        lastBaseStatus = base
        lastEmittedStatus = base
        return FocusDecision(service = base, completed = completed)
    }

    private fun clearWatchedCompleted(snapshot: FocusSnapshot): CompletedNoticeAction =
        if (snapshot.watchingKey != null && completedKey == snapshot.watchingKey) {
            completedKey = null
            CompletedNoticeAction.Clear
        } else {
            CompletedNoticeAction.Keep
        }

    private fun clearCompletedOnActive(): CompletedNoticeAction {
        if (completedKey == null && clearedStaleAlerts) return CompletedNoticeAction.Keep
        clearedStaleAlerts = true
        completedKey = null
        return CompletedNoticeAction.Clear
    }

    private fun prunePendingState(conversations: List<ConversationStatus>) {
        val activePendingIds = conversations.mapNotNullTo(HashSet()) { it.pending?.requestId }
        lastActivePendingIds = activePendingIds
        rungRequests.retainAll(activePendingIds)
        toolDetails.keys.retainAll(activePendingIds)
        if (fetchingDetailRequestId !in activePendingIds) fetchingDetailRequestId = null
    }

    private fun syncTurnStarts(snapshot: FocusSnapshot): Boolean {
        val answering = snapshot.conversations.filter { it.busy }
        val answeringKeys = answering.mapTo(HashSet()) { it.key }
        turnStarts.keys.retainAll(answeringKeys)
        answering.forEach { turnStarts.putIfAbsent(it.key, snapshot.wallNowMs) }
        return answering.isNotEmpty()
    }

    private fun liveTickDelay(
        snapshot: FocusSnapshot,
        hasAnswering: Boolean,
        focus: AgentFocus?,
    ): Long? {
        if (!hasAnswering || !snapshot.interactive) return null
        return when {
            snapshot.capsuleVisible -> LIVE_TICK_MS
            focus is AgentFocus.Progress -> BACKGROUND_TICK_MS
            else -> null
        }
    }

    private data class FocusOutcome(
        val focus: AgentFocus?,
        val fetchToolDetail: ToolDetailFetch? = null,
    )

    private fun resolveFocus(snapshot: FocusSnapshot): FocusOutcome {
        val visible = snapshot.conversations.filterNot { it.quiet }
        // 高优 Waiting 审批永不被胶囊或结果卡片压制；未在看着的后台等待优先于当前正在看的对话
        val waitingConv =
            visible.firstOrNull { it.pending != null && it.key != snapshot.watchingKey }
                ?: visible.firstOrNull { it.pending != null }
        if (waitingConv != null) {
            return resolveWaiting(
                conversation = waitingConv,
                request = waitingConv.pending!!,
                visible = visible,
                watchingKey = snapshot.watchingKey,
            )
        }
        if (snapshot.resultCardVisible) {
            progressThrottle = null
            lastProgress = null
            return FocusOutcome(null)
        }
        val capsuleKey = snapshot.capsuleConversationKey.takeIf { snapshot.capsuleVisible }
        val running = visible.filter { it.busy && it.key != capsuleKey }
        if (running.isNotEmpty()) {
            if (!snapshot.interactive) {
                val frozen =
                    lastProgress
                        ?: resolveProgress(running, snapshot.watchingKey, snapshot.monoNowMs)
                return FocusOutcome(frozen)
            }
            return FocusOutcome(resolveProgress(running, snapshot.watchingKey, snapshot.monoNowMs))
        }
        progressThrottle = null
        lastProgress = null
        return FocusOutcome(null)
    }

    private fun resolveWaiting(
        conversation: ConversationStatus,
        request: UserPrompt,
        visible: List<ConversationStatus>,
        watchingKey: String?,
    ): FocusOutcome {
        progressThrottle = null
        val tool = AlertNotice.detailed(request)
        val detail =
            when {
                tool == null -> ""
                request.requestId in toolDetails -> toolDetails.getValue(request.requestId)
                else -> {
                    val fetch =
                        if (fetchingDetailRequestId != request.requestId) {
                            fetchingDetailRequestId = request.requestId
                            ToolDetailFetch(
                                key = conversation.key,
                                requestId = request.requestId,
                                toolName = tool.toolName,
                                input = tool.input,
                            )
                        } else {
                            null
                        }
                    val held =
                        lastProgress
                            ?.takeIf { lp -> visible.any { it.key == lp.key && it.busy } }
                            ?.let { lp ->
                                if (watchingKey != null && lp.key == watchingKey) {
                                    lp.copy(silent = true)
                                } else {
                                    lp
                                }
                            }
                            .also { lastProgress = it }
                    return FocusOutcome(held, fetch)
                }
            }
        lastProgress = null
        val notice = AlertNotice.waiting(request, detail)
        return FocusOutcome(
            AgentFocus.Waiting(
                key = conversation.key,
                requestId = request.requestId,
                title = conversation.title.ifBlank { "Zeta" },
                text = notice.text,
                short = AlertNotice.waitingStep(request).kind.short,
                right = notice.subject,
                detail = notice.detail,
                replies = notice.replies,
                silent = watchingKey != null && conversation.key == watchingKey,
            ),
        )
    }

    private fun resolveProgress(
        running: List<ConversationStatus>,
        watchingKey: String?,
        monoNowMs: Long,
    ): AgentFocus.Progress {
        val lead =
            running.firstOrNull { it.step.kind.needsUser && it.key != watchingKey }
                ?: running.firstOrNull { it.step.kind.needsUser }
                ?: running.first()
        val throttle =
            progressThrottle
                ?: Throttle(LIVE_INTERVAL_MS, LiveUpdate::minorChange).also {
                    progressThrottle = it
                }
        val status =
            LiveUpdate.status(
                key = lead.key,
                title = lead.title,
                scheduleName = lead.scheduleName,
                step = lead.step,
                startedAt = turnStarts.getValue(lead.key),
                runningCount = running.size,
            )
        val next = throttle.offer(status, monoNowMs)
        val live =
            when {
                next != null -> next
                else ->
                    lastProgress?.live?.takeIf { it == throttle.published } ?: throttle.published!!
            }
        val watched = watchingKey != null && live.key == watchingKey
        return AgentFocus.Progress(live, silent = watched || !live.kind.needsUser).also {
            lastProgress = it
        }
    }

    private fun applyRingDedup(base: StatusNotice): StatusNotice {
        val previous = lastEmittedStatus
        if (base == lastBaseStatus && previous != null) return previous
        val emitted =
            when (val focus = base.focus) {
                is AgentFocus.Waiting -> {
                    if (focus.silent) base
                    else {
                        val first = rungRequests.add(focus.requestId)
                        if (first) base else base.copy(focus = focus.copy(silent = true))
                    }
                }
                else -> base
            }
        lastBaseStatus = base
        lastEmittedStatus = emitted
        return emitted
    }

    private fun clearActiveFocusState() {
        progressThrottle = null
        lastProgress = null
        turnStarts.clear()
    }

    private fun isBusy(snapshot: FocusSnapshot): Boolean =
        snapshot.conversations.any { it.active && !it.offline }

    private fun needsWakeLock(snapshot: FocusSnapshot): Boolean = snapshot.phoneCallRunning

    private fun runningSummary(snapshot: FocusSnapshot): Pair<String?, Int> {
        val busy = snapshot.conversations.filter { it.busy }
        val lead = busy.firstOrNull() ?: return null to 0
        val text =
            LiveUpdate.formatRunTitle(
                title = lead.title,
                scheduleName = lead.scheduleName,
                runningCount = busy.size,
            ) { title ->
                lead.agentDisplayApp?.let { Strings.coreStatusRunningInBackground(title, it) }
                    ?: title
            }
        return text to busy.size
    }

    internal companion object {
        /** 悬浮胶囊显示时多久看一次当前步骤，以便退场时及时由通知接上。 */
        const val LIVE_TICK_MS = 1_000L

        /** 退后台或息屏后由通知承接进度时的轮询间隔（对齐 [LIVE_INTERVAL_MS]）。 */
        const val BACKGROUND_TICK_MS = 5_000L

        /** 同一个对话的通知上只是步骤、进度变了时，两次更新至少隔这么久。 */
        const val LIVE_INTERVAL_MS = 5_000L
    }
}
