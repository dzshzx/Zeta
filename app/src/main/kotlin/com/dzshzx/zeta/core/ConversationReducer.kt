package com.dzshzx.zeta.core

import com.dzshzx.zeta.core.conv.ConvState
import com.dzshzx.zeta.core.conv.ConvView
import com.dzshzx.zeta.core.hub.HubBackgroundInfo
import com.dzshzx.zeta.core.hub.HubChatState

internal enum class ConversationOpenPhase {
    /** 尚未向中枢发起打开请求。 */
    Idle,

    /** 空白新对话已向中枢发出 `new`，等待有效 `conv_id` 或失败复位。 */
    OpeningBlank,

    /** 已有会话或分支正在中枢打开并载入历史。 */
    OpeningSession,

    /** 已与中枢活跃对话建立关联。 */
    Attached,

    /** 本地已释放或断开追踪，等待后续重新打开。 */
    Released,
}

internal data class ConversationSnapshot(
    val key: String,
    val initialCwd: String,
    val initialSession: String?,
    val initialTitle: String,
    val initialHarness: String,
    val knownSession: String? = initialSession,
    val view: ConvView = ConvView(),
    val openPhase: ConversationOpenPhase = ConversationOpenPhase.Idle,
    val everOpened: Boolean = false,
    val sending: Boolean = false,
    val turnRunning: Boolean = false,
    /** 已经重新连上，但 busy 还是断线时清掉的旧值：只听到过不带 busy 的消息，断线时那一轮怎样了还不知道。 */
    val busyUnconfirmed: Boolean = false,
    val hubItemsStale: Boolean = false,
    val lastProjectionSeq: Long = 0L,
    val revision: Long = 0L,
    val releasedAt: Long = 0L,
    val closedAt: Long = 0L,
    val busySettledAt: Long = 0L,
    val promptsSettledAt: Long = 0L,
    val activeBgStartRev: Long? = null,
    val localNotices: List<NoticeItem> = emptyList(),
    val localRecalled: QueuedMessage? = null,
    val earlierState: EarlierState = EarlierState.Idle,
) {
    val released: Boolean
        get() = openPhase == ConversationOpenPhase.Released

    /** view 里的 busy 说明不了那一轮还在不在跑。 */
    val busyStale: Boolean
        get() = !view.connected || busyUnconfirmed

    val sessionId: String?
        get() = view.state.session ?: initialSession

    val busy: Boolean
        get() = !released && (view.state.busy || sending || turnRunning)

    val swarmWorkingCount: Int
        get() = if (released || !view.state.process) 0 else view.state.swarm?.workingCount ?: 0

    val backgroundTasks: Int
        get() = if (released) 0 else ConversationReducer.countRunning(view.state)

    val prompts: List<UserPrompt>
        get() = if (released) emptyList() else view.state.prompts

    val active: Boolean
        get() = busy || prompts.isNotEmpty() || backgroundTasks > 0

    val rewinding: Boolean
        get() = !released && view.state.rewinding

    val harness: String
        get() = if (everOpened) view.state.harness else initialHarness
}

internal sealed interface ConversationEvent {
    data object BeginBlankOpen : ConversationEvent

    data object BlankOpenSucceeded : ConversationEvent

    data object BlankOpenFailed : ConversationEvent

    data object HubBound : ConversationEvent

    data class MirrorView(val next: ConvView) : ConversationEvent

    data class HubProjection(
        val chat: HubChatState,
        val seq: Long = 0L,
        val full: Boolean = false,
    ) : ConversationEvent

    data class HubBackgroundSnapshot(
        val info: HubBackgroundInfo,
        val baseRevision: Long? = null,
    ) : ConversationEvent

    data class HubSessionMetadata(
        val sessionId: String?,
        val key: String = "",
        val title: String = "",
    ) : ConversationEvent

    data class HubTurnEnding(val text: String) : ConversationEvent

    data class HubTurnFinished(
        val stopped: Boolean,
        val text: String,
        val preview: String = "",
        val answer: String,
        val seq: Long = 0L,
        val preserveNewerState: Boolean = false,
    ) : ConversationEvent

    data object HubClosed : ConversationEvent

    data class HubPendingChanged(
        val prompts: List<UserPrompt>,
        val seq: Long = 0L,
    ) : ConversationEvent

    data object SendStarted : ConversationEvent

    data object SendSucceeded : ConversationEvent

    data class SendFailed(val notice: NoticeItem, val putBack: QueuedMessage) : ConversationEvent

    data object BackgroundSendStarted : ConversationEvent

    data class BackgroundSendFinished(val errorNotice: NoticeItem?) : ConversationEvent

    data class BackgroundSendRejected(val errorNotice: NoticeItem) : ConversationEvent

    data class ReleaseRequested(val hasUnattended: Boolean) : ConversationEvent

    data class DetachLocally(val hasUnattended: Boolean) : ConversationEvent

    data class LocalNoticeAdded(val notice: NoticeItem) : ConversationEvent

    data object LocalRecalledTaken : ConversationEvent

    data class EarlierStateUpdated(val state: EarlierState) : ConversationEvent

    data class InitialHarnessUpdated(val harness: String) : ConversationEvent
}

internal data class ConversationEffects(
    val itemsFit: Boolean = true,
    val releaseAccepted: Boolean = false,
    val sessionChanged: Pair<String, String>? = null,
    val titleChanged: Pair<String, String>? = null,
    val pendingChanged: Boolean = false,
    val detachPhone: Boolean = false,
    val clearSubagentsAndSwarm: Boolean = false,
    val occupantChanged: Boolean = false,
    val handoffState: Pair<Boolean, String?>? = null,
    val backgroundTasksDone: Boolean = false,
    val activityChanged: Boolean = false,
    val stateChanged: Boolean = false,
    val busyChanged: Boolean = false,
    val turnEndingText: String? = null,
    val turnFinished: TurnFinishedEffect? = null,
    /** 重连后不忙：断线时若还有一轮在跑，它已经结束，中枢不补发结束事件。 */
    val turnEndedOffline: Boolean = false,
)

internal data class TurnFinishedEffect(
    val stopped: Boolean,
    val text: String,
    val preview: String,
    val answer: String,
)

internal data class ConversationReduceResult(
    val snapshot: ConversationSnapshot,
    val effects: ConversationEffects = ConversationEffects(),
)

internal object ConversationReducer {
    fun reduce(
        current: ConversationSnapshot,
        event: ConversationEvent,
    ): ConversationReduceResult =
        when (event) {
            ConversationEvent.BeginBlankOpen -> reduceBeginBlankOpen(current)
            ConversationEvent.BlankOpenSucceeded -> reduceBlankOpenSucceeded(current)
            ConversationEvent.BlankOpenFailed -> reduceBlankOpenFailed(current)
            ConversationEvent.HubBound -> reduceHubBound(current)
            is ConversationEvent.MirrorView -> reduceMirror(current, event.next)
            is ConversationEvent.HubProjection -> reduceProjection(current, event)
            is ConversationEvent.HubBackgroundSnapshot -> reduceBackgroundInfo(current, event)
            is ConversationEvent.HubSessionMetadata -> reduceSessionMetadata(current, event)
            is ConversationEvent.HubTurnEnding -> reduceTurnEnding(current, event)
            is ConversationEvent.HubTurnFinished -> reduceTurnFinished(current, event)
            ConversationEvent.HubClosed -> reduceHubClosed(current)
            is ConversationEvent.HubPendingChanged -> reducePendingChanged(current, event)
            ConversationEvent.SendStarted -> reduceSendStarted(current)
            ConversationEvent.SendSucceeded -> reduceSendSucceeded(current)
            is ConversationEvent.SendFailed -> reduceSendFailed(current, event)
            ConversationEvent.BackgroundSendStarted -> reduceBackgroundSendStarted(current)
            is ConversationEvent.BackgroundSendFinished ->
                reduceBackgroundSendFinished(current, event)
            is ConversationEvent.BackgroundSendRejected ->
                reduceBackgroundSendRejected(current, event)
            is ConversationEvent.ReleaseRequested -> reduceRelease(current, event.hasUnattended)
            is ConversationEvent.DetachLocally -> reduceDetachLocally(current, event.hasUnattended)
            is ConversationEvent.LocalNoticeAdded ->
                ConversationReduceResult(
                    current.copy(localNotices = current.localNotices + event.notice),
                )
            ConversationEvent.LocalRecalledTaken ->
                ConversationReduceResult(current.copy(localRecalled = null))
            is ConversationEvent.EarlierStateUpdated ->
                ConversationReduceResult(current.copy(earlierState = event.state))
            is ConversationEvent.InitialHarnessUpdated ->
                ConversationReduceResult(current.copy(initialHarness = event.harness))
        }

    private fun reduceBeginBlankOpen(cur: ConversationSnapshot): ConversationReduceResult {
        if (cur.openPhase != ConversationOpenPhase.Idle || cur.everOpened) {
            return ConversationReduceResult(cur)
        }
        return ConversationReduceResult(
            cur.copy(openPhase = ConversationOpenPhase.OpeningBlank, revision = cur.revision + 1),
        )
    }

    private fun reduceBlankOpenSucceeded(cur: ConversationSnapshot): ConversationReduceResult {
        if (cur.openPhase != ConversationOpenPhase.OpeningBlank) {
            return ConversationReduceResult(cur)
        }
        return ConversationReduceResult(
            cur.copy(openPhase = ConversationOpenPhase.Attached, revision = cur.revision + 1),
        )
    }

    private fun reduceBlankOpenFailed(cur: ConversationSnapshot): ConversationReduceResult {
        if (
            cur.openPhase != ConversationOpenPhase.OpeningBlank &&
                cur.openPhase != ConversationOpenPhase.OpeningSession
        ) {
            return ConversationReduceResult(cur)
        }
        return ConversationReduceResult(
            cur.copy(openPhase = ConversationOpenPhase.Idle, revision = cur.revision + 1),
        )
    }

    private fun reduceHubBound(cur: ConversationSnapshot): ConversationReduceResult {
        if (
            cur.openPhase == ConversationOpenPhase.Attached ||
                cur.openPhase == ConversationOpenPhase.Released
        ) {
            return ConversationReduceResult(cur)
        }
        return ConversationReduceResult(
            cur.copy(openPhase = ConversationOpenPhase.Attached, revision = cur.revision + 1),
        )
    }

    private fun reduceMirror(cur: ConversationSnapshot, next: ConvView): ConversationReduceResult {
        if (next === cur.view) return ConversationReduceResult(cur)
        val updated =
            cur.copy(
                view = next,
                turnRunning = nextTurnRunning(cur, next),
                busyUnconfirmed = false,
                everOpened = cur.everOpened || next.connected,
                revision = cur.revision + 1,
            )
        return finalizeViewTransition(cur, updated, turnEndedOffline(cur, next))
    }

    private fun reduceProjection(
        cur: ConversationSnapshot,
        event: ConversationEvent.HubProjection,
    ): ConversationReduceResult {
        if (!event.full && event.seq > 0L && event.seq < cur.lastProjectionSeq) {
            return ConversationReduceResult(cur, ConversationEffects(itemsFit = true))
        }
        val chat = event.chat
        val mergedState = chat.mergeState(cur.view.state)
        val merged = chat.mergeItems(cur.view.items, stale = cur.hubItemsStale)
        val nextRev = cur.revision + 1
        val nextView = chat.toConvView(merged.items, mergedState)
        val updated =
            buildProjectedSnapshot(cur, event, mergedState, nextView, merged.fits, nextRev)
        return finalizeProjectionTransition(cur, updated, chat, merged.fits)
    }

    private fun buildProjectedSnapshot(
        cur: ConversationSnapshot,
        event: ConversationEvent.HubProjection,
        mergedState: ConvState,
        nextView: ConvView,
        itemsFit: Boolean,
        nextRev: Long,
    ): ConversationSnapshot {
        val chat = event.chat
        val parkedBlank = isParkedUnstartedBlank(cur, chat, mergedState)
        val nextPhase = resolveOpenPhase(cur, chat, mergedState, parkedBlank)
        val everOpened =
            if (parkedBlank) false
            else
                cur.everOpened ||
                    nextView.connected ||
                    (!chat.opening && (chat.connected || chat.convId.isNotEmpty()))
        val sending =
            if (chat.parked || mergedState.busy || (chat.connected && !chat.opening)) false
            else cur.sending
        val turnRunning =
            if (chat.parked && !mergedState.busy) false else nextTurnRunning(cur, nextView)
        return cur.copy(
            view = nextView,
            openPhase = nextPhase,
            everOpened = everOpened,
            sending = sending,
            turnRunning = turnRunning,
            busyUnconfirmed = false,
            hubItemsStale = !itemsFit,
            lastProjectionSeq = resolveProjectionSeq(cur.lastProjectionSeq, event.seq, event.full),
            revision = nextRev,
            busySettledAt = nextRev,
            promptsSettledAt = nextRev,
        )
    }

    private fun isParkedUnstartedBlank(
        cur: ConversationSnapshot,
        chat: HubChatState,
        mergedState: ConvState,
    ): Boolean =
        chat.parked &&
            chat.convId.isEmpty() &&
            cur.initialSession == null &&
            mergedState.session == null &&
            cur.view.items.isEmpty() &&
            !mergedState.busy

    private fun resolveOpenPhase(
        cur: ConversationSnapshot,
        chat: HubChatState,
        mergedState: ConvState,
        parkedBlank: Boolean,
    ): ConversationOpenPhase {
        if (parkedBlank) return ConversationOpenPhase.Idle
        if (!chat.opening) return ConversationOpenPhase.Attached
        return if (cur.initialSession != null || mergedState.session != null) {
            ConversationOpenPhase.OpeningSession
        } else {
            ConversationOpenPhase.OpeningBlank
        }
    }

    private fun nextTurnRunning(cur: ConversationSnapshot, nextView: ConvView): Boolean =
        cur.turnRunning && !turnEndedOffline(cur, nextView)

    private fun turnEndedOffline(cur: ConversationSnapshot, nextView: ConvView): Boolean =
        nextView.connected && cur.busyStale && !nextView.state.busy

    private fun resolveProjectionSeq(prev: Long, incoming: Long, full: Boolean): Long =
        when {
            full -> incoming
            incoming > prev -> incoming
            else -> prev
        }

    private fun finalizeProjectionTransition(
        before: ConversationSnapshot,
        after: ConversationSnapshot,
        chat: HubChatState,
        itemsFit: Boolean,
    ): ConversationReduceResult {
        val base = finalizeViewTransition(before, after, turnEndedOffline(before, after.view))
        val extraBusyOrLink =
            (after.view === before.view &&
                (before.busy != after.busy || before.view.connected != after.view.connected)) ||
                (before.busy != after.busy && before.view.state.busy == after.view.state.busy)
        return base.copy(
            effects =
                base.effects.copy(
                    itemsFit = itemsFit,
                    handoffState = chat.handing to chat.handoffProblem,
                    stateChanged = base.effects.stateChanged || extraBusyOrLink,
                    activityChanged = base.effects.activityChanged || extraBusyOrLink,
                ),
        )
    }

    private fun reduceBackgroundInfo(
        cur: ConversationSnapshot,
        event: ConversationEvent.HubBackgroundSnapshot,
    ): ConversationReduceResult {
        val base = event.baseRevision ?: cur.activeBgStartRev
        if (cur.released || (base != null && cur.releasedAt > base)) {
            return reduceReleasedBackgroundInfo(cur)
        }
        val closedSince = base != null && cur.closedAt > base
        val keepBusy = closedSince || (base != null && cur.busySettledAt > base)
        val keepPrompts = closedSince || (base != null && cur.promptsSettledAt > base)
        val nextState = mergeBackgroundState(cur.view.state, event.info, keepBusy, keepPrompts)
        val nextView =
            cur.view.copy(
                state = nextState,
                connected = if (closedSince) cur.view.connected else true,
            )
        val updated =
            cur.copy(
                view = nextView,
                openPhase = ConversationOpenPhase.Attached,
                everOpened = true,
                sending = false,
                turnRunning = if (keepBusy) cur.turnRunning else nextTurnRunning(cur, nextView),
                busyUnconfirmed = keepBusy && cur.busyStale,
                revision = cur.revision + 1,
            )
        val result =
            finalizeViewTransition(cur, updated, !keepBusy && turnEndedOffline(cur, nextView))
        val extraBusy =
            cur.busy != updated.busy &&
                (nextView === cur.view || cur.view.state.busy == nextState.busy)
        return result.copy(
            effects =
                result.effects.copy(
                    stateChanged = result.effects.stateChanged || extraBusy,
                    activityChanged = result.effects.activityChanged || extraBusy,
                ),
        )
    }

    private fun reduceReleasedBackgroundInfo(cur: ConversationSnapshot): ConversationReduceResult {
        val next = cur.copy(sending = false, revision = cur.revision + 1)
        val changed = cur.busy != next.busy
        return ConversationReduceResult(
            next,
            ConversationEffects(
                stateChanged = changed,
                activityChanged = changed,
                busyChanged = changed,
            ),
        )
    }

    private fun mergeBackgroundState(
        cur: ConvState,
        info: HubBackgroundInfo,
        keepBusy: Boolean,
        keepPrompts: Boolean,
    ): ConvState =
        cur.copy(
            key = if (keepBusy) cur.key.ifEmpty { info.key } else info.key.ifEmpty { cur.key },
            session =
                if (keepBusy) cur.session ?: info.sessionId else info.sessionId ?: cur.session,
            title =
                if (keepBusy) cur.title.ifEmpty { info.title }
                else info.title.ifEmpty { cur.title },
            cwd = if (keepBusy) cur.cwd.ifEmpty { info.cwd } else info.cwd.ifEmpty { cur.cwd },
            harness = if (keepBusy) cur.harness else info.harness,
            busy = if (keepBusy) cur.busy else info.busy,
            prompts = if (keepPrompts) cur.prompts else info.prompts,
        )

    private fun reduceSessionMetadata(
        cur: ConversationSnapshot,
        event: ConversationEvent.HubSessionMetadata,
    ): ConversationReduceResult {
        val state = cur.view.state
        val nextSession = event.sessionId?.takeIf { it.isNotEmpty() } ?: state.session
        val nextKey = event.key.ifEmpty { state.key }
        val nextTitle =
            event.title.ifEmpty { if (nextSession == cur.sessionId) state.title else "" }
        if (nextSession == state.session && nextKey == state.key && nextTitle == state.title) {
            return ConversationReduceResult(cur)
        }
        val nextState = state.copy(session = nextSession, key = nextKey, title = nextTitle)
        val updated =
            cur.copy(
                view = cur.view.copy(state = nextState),
                revision = cur.revision + 1,
            )
        return attachSessionAndTitleEffects(cur, updated)
    }

    private fun reduceTurnEnding(
        cur: ConversationSnapshot,
        event: ConversationEvent.HubTurnEnding,
    ): ConversationReduceResult =
        ConversationReduceResult(
            cur.copy(turnRunning = true, revision = cur.revision + 1),
            ConversationEffects(turnEndingText = event.text),
        )

    private fun reduceTurnFinished(
        cur: ConversationSnapshot,
        event: ConversationEvent.HubTurnFinished,
    ): ConversationReduceResult {
        val nextRev = cur.revision + 1
        val preserveNewer =
            event.preserveNewerState || (event.seq > 0L && event.seq <= cur.lastProjectionSeq)
        val nextView =
            if (!preserveNewer && cur.view.state.busy) {
                cur.view.copy(state = cur.view.state.copy(busy = false))
            } else {
                cur.view
            }
        val next =
            cur.copy(
                view = nextView,
                turnRunning = false,
                sending = if (preserveNewer) cur.sending else false,
                revision = nextRev,
                busySettledAt = nextRev,
            )
        return ConversationReduceResult(
            next,
            ConversationEffects(
                activityChanged = true,
                turnFinished =
                    TurnFinishedEffect(event.stopped, event.text, event.preview, event.answer),
            ),
        )
    }

    private fun reduceHubClosed(cur: ConversationSnapshot): ConversationReduceResult {
        val wasActive =
            cur.active ||
                cur.openPhase == ConversationOpenPhase.OpeningSession ||
                cur.view.connected
        val hadPrompts = cur.view.state.prompts.isNotEmpty()
        val nextRev = cur.revision + 1
        val st = cur.view.state
        val finished = st.workflows.filterNot { it.running }
        val retained = finished.mapTo(mutableSetOf()) { it.id }
        val records = buildMap {
            for ((id, group) in st.crewRecords) {
                val runs = group.workflows.filter { it in retained }
                if (runs.isEmpty()) continue
                put(
                    id,
                    group.copy(
                        workflows = runs,
                        swarm = false,
                        hidden = if (group.swarm) emptyList() else group.hidden,
                    ),
                )
            }
        }
        val cleared =
            st.copy(
                process = false,
                busy = false,
                prompts = emptyList(),
                tasks = st.tasks.filterNot { it.running },
                swarm = null,
                agentTree = null,
                workflows = finished,
                crewRecords = records,
                swarmCrew = null,
                activeTasks = 0,
                watchedRev = 0L,
                workflowRev = 0L,
                rewinding = false,
                canRewind = false,
                canEnd = false,
                canSwitchHarness = false,
                canEditLaunch = false,
            )
        val nextView =
            if (cleared != st || cur.view.connected) {
                cur.view.copy(state = cleared, connected = false)
            } else {
                cur.view
            }
        val nextPhase =
            if (cur.openPhase == ConversationOpenPhase.Released) ConversationOpenPhase.Released
            else ConversationOpenPhase.Idle
        val next =
            cur.copy(
                view = nextView,
                openPhase = nextPhase,
                sending = false,
                turnRunning = false,
                activeBgStartRev = null,
                revision = nextRev,
                closedAt = nextRev,
                busySettledAt = nextRev,
                promptsSettledAt = nextRev,
            )
        return ConversationReduceResult(
            next,
            ConversationEffects(
                pendingChanged = hadPrompts,
                detachPhone = true,
                stateChanged = true,
                activityChanged = wasActive,
            ),
        )
    }

    private fun reducePendingChanged(
        cur: ConversationSnapshot,
        event: ConversationEvent.HubPendingChanged,
    ): ConversationReduceResult {
        if (event.seq > 0L && event.seq <= cur.lastProjectionSeq) {
            return ConversationReduceResult(cur)
        }
        val nextRev = cur.revision + 1
        if (cur.view.state.prompts == event.prompts) {
            return ConversationReduceResult(
                cur.copy(revision = nextRev, promptsSettledAt = nextRev),
            )
        }
        val nextView =
            cur.view.copy(
                state = cur.view.state.copy(prompts = event.prompts),
                connected = true,
            )
        val updated =
            cur.copy(
                view = nextView,
                everOpened = true,
                // 重连后这个事件可能抢在整份状态前面到，它不带 busy，那一轮结束没有要等后面的整份状态来定
                busyUnconfirmed = cur.busyStale,
                revision = nextRev,
                promptsSettledAt = nextRev,
            )
        return finalizeViewTransition(cur, updated, turnEndedOffline = false)
    }

    private fun reduceSendStarted(cur: ConversationSnapshot): ConversationReduceResult =
        ConversationReduceResult(
            cur.copy(localNotices = emptyList(), sending = true, revision = cur.revision + 1),
            ConversationEffects(activityChanged = true),
        )

    private fun reduceSendSucceeded(cur: ConversationSnapshot): ConversationReduceResult {
        val nextPhase =
            if (cur.sending && cur.openPhase == ConversationOpenPhase.Idle) {
                ConversationOpenPhase.Attached
            } else {
                cur.openPhase
            }
        return ConversationReduceResult(
            cur.copy(openPhase = nextPhase, sending = false, revision = cur.revision + 1),
            ConversationEffects(activityChanged = true),
        )
    }

    private fun reduceSendFailed(
        cur: ConversationSnapshot,
        event: ConversationEvent.SendFailed,
    ): ConversationReduceResult {
        val mergedRecalled = mergePutBack(cur.localRecalled, event.putBack)
        return ConversationReduceResult(
            cur.copy(
                sending = false,
                localRecalled = mergedRecalled,
                localNotices = cur.localNotices + event.notice,
                revision = cur.revision + 1,
            ),
            ConversationEffects(activityChanged = true),
        )
    }

    private fun mergePutBack(existing: QueuedMessage?, incoming: QueuedMessage): QueuedMessage {
        if (existing == null) return incoming
        return QueuedMessage(
            existing.uuid,
            listOf(existing.text, incoming.text).filter { it.isNotBlank() }.joinToString("\n"),
            existing.attachments + incoming.attachments,
            existing.files + incoming.files,
        )
    }

    private fun reduceBackgroundSendStarted(cur: ConversationSnapshot): ConversationReduceResult {
        val nextRev = cur.revision + 1
        return ConversationReduceResult(
            cur.copy(
                localNotices = emptyList(),
                sending = true,
                revision = nextRev,
                activeBgStartRev = nextRev,
            ),
        )
    }

    private fun reduceBackgroundSendFinished(
        cur: ConversationSnapshot,
        event: ConversationEvent.BackgroundSendFinished,
    ): ConversationReduceResult {
        val notices =
            if (event.errorNotice != null) cur.localNotices + event.errorNotice
            else cur.localNotices
        val next =
            cur.copy(
                sending = false,
                activeBgStartRev = null,
                localNotices = notices,
                revision = cur.revision + 1,
            )
        val busyChanged = cur.busy != next.busy
        return ConversationReduceResult(
            next,
            ConversationEffects(busyChanged = busyChanged, stateChanged = busyChanged),
        )
    }

    private fun reduceBackgroundSendRejected(
        cur: ConversationSnapshot,
        event: ConversationEvent.BackgroundSendRejected,
    ): ConversationReduceResult =
        ConversationReduceResult(
            cur.copy(
                localNotices = listOf(event.errorNotice),
                sending = false,
                activeBgStartRev = null,
                revision = cur.revision + 1,
            ),
        )

    private fun reduceRelease(
        cur: ConversationSnapshot,
        hasUnattended: Boolean,
    ): ConversationReduceResult {
        if (!canRelease(cur, hasUnattended)) return ConversationReduceResult(cur)
        val nextRev = cur.revision + 1
        return ConversationReduceResult(
            cur.copy(
                openPhase = ConversationOpenPhase.Released,
                sending = false,
                turnRunning = false,
                activeBgStartRev = null,
                revision = nextRev,
                releasedAt = nextRev,
                busySettledAt = nextRev,
            ),
            ConversationEffects(
                releaseAccepted = true,
                detachPhone = true,
                clearSubagentsAndSwarm = true,
                stateChanged = true,
                activityChanged = true,
            ),
        )
    }

    private fun reduceDetachLocally(
        cur: ConversationSnapshot,
        hasUnattended: Boolean,
    ): ConversationReduceResult {
        if (canRelease(cur, hasUnattended)) return reduceRelease(cur, hasUnattended)
        if (cur.released) return ConversationReduceResult(cur)
        val nextRev = cur.revision + 1
        return ConversationReduceResult(
            cur.copy(
                openPhase = ConversationOpenPhase.Released,
                sending = false,
                turnRunning = false,
                activeBgStartRev = null,
                revision = nextRev,
                releasedAt = nextRev,
                busySettledAt = nextRev,
            ),
            ConversationEffects(stateChanged = true, activityChanged = true),
        )
    }

    private fun canRelease(cur: ConversationSnapshot, hasUnattended: Boolean): Boolean =
        !cur.released &&
            (cur.everOpened ||
                cur.openPhase != ConversationOpenPhase.Idle ||
                cur.sending ||
                hasUnattended)

    private fun finalizeViewTransition(
        before: ConversationSnapshot,
        after: ConversationSnapshot,
        turnEndedOffline: Boolean,
    ): ConversationReduceResult {
        val prevState = before.view.state
        val nextState = after.view.state
        val linkChanged = before.view.connected != after.view.connected
        val runningBefore = countRunning(prevState)
        val runningNow = countRunning(nextState)
        val sessionResult = attachSessionAndTitleEffects(before, after)
        val stateChanged =
            before.busy != after.busy ||
                before.rewinding != after.rewinding ||
                before.view.connected != after.view.connected
        val activityChanged =
            linkChanged ||
                prevState.busy != nextState.busy ||
                prevState.rewinding != nextState.rewinding ||
                prevState.process != nextState.process ||
                runningBefore != runningNow
        return sessionResult.copy(
            effects =
                sessionResult.effects.copy(
                    pendingChanged =
                        prevState.prompts.firstOrNull()?.requestId !=
                            nextState.prompts.firstOrNull()?.requestId,
                    detachPhone = prevState.process && !nextState.process,
                    occupantChanged = prevState.occupant != nextState.occupant,
                    backgroundTasksDone = runningBefore > 0 && runningNow == 0 && !after.busy,
                    activityChanged = activityChanged,
                    stateChanged = stateChanged,
                    turnEndedOffline = turnEndedOffline,
                ),
        )
    }

    private fun attachSessionAndTitleEffects(
        before: ConversationSnapshot,
        after: ConversationSnapshot,
    ): ConversationReduceResult {
        val nowSession = after.sessionId
        val wasSession = before.knownSession
        val sessionChanged =
            if (nowSession != wasSession) (wasSession ?: after.key) to (nowSession ?: after.key)
            else null
        val updated = if (sessionChanged != null) after.copy(knownSession = nowSession) else after
        val nextTitle = updated.view.state.title
        val titleChanged =
            if (
                nextTitle != before.view.state.title &&
                    nextTitle.isNotEmpty() &&
                    !updated.view.state.untitled &&
                    updated.sessionId != null
            ) {
                updated.sessionId!! to nextTitle
            } else {
                null
            }
        return ConversationReduceResult(
            updated,
            ConversationEffects(sessionChanged = sessionChanged, titleChanged = titleChanged),
        )
    }

    internal fun countRunning(state: ConvState): Int =
        dedupActiveTasks(
            activeTasks = state.activeTasks,
            process = state.process,
            tasks = state.tasks,
            swarm = state.swarm,
            agentTree = state.agentTree,
        )
}

/** 计算对话的活跃后台任务数：优先使用中枢下发的去重 `active_tasks`；缺省时按节点与成员去重回退（无存活进程时不计入执行树与协同工作板活跃数）。 */
internal fun dedupActiveTasks(
    activeTasks: Int,
    process: Boolean,
    tasks: List<BackgroundTask>,
    swarm: com.dzshzx.zeta.core.conv.SwarmState?,
    agentTree: com.dzshzx.zeta.core.conv.ChatAgentTree?,
): Int {
    if (activeTasks > 0) return activeTasks
    if (!process) return tasks.count { it.running }
    val treeActive = agentTree?.activeCount ?: 0
    val swarmWorking = swarm?.workingCount ?: 0
    if (treeActive <= 0)
        return tasks.count { it.running } + treeActive + swarmWorking.coerceAtLeast(0)
    val roots = agentTree?.roots.orEmpty()
    val treeRootStatus =
        if (tasks.isEmpty()) emptyMap()
        else
            buildMap {
                for (root in roots) if (!root.swarm || root.hasNonSwarmChild)
                    put(root.id, root.status)
            }
    val extraRunningTasks = tasks.count { task ->
        if (!task.running) return@count false
        val st = treeRootStatus[task.id] ?: task.toolUseId?.let(treeRootStatus::get)
        st != "running" && st != "waiting"
    }
    val swarmInTree =
        if (swarmWorking <= 0) 0
        else
            roots.count {
                it.swarm && it.hasNonSwarmChild && it.status == "running"
            }
    val extraSwarmWorking = (swarmWorking - swarmInTree).coerceAtLeast(0)
    return extraRunningTasks + treeActive + extraSwarmWorking
}
