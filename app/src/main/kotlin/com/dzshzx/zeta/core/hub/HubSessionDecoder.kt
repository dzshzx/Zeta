package com.dzshzx.zeta.core.hub

import com.dzshzx.zeta.core.ActiveChatCounts
import com.dzshzx.zeta.core.ActiveChatItem
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.SessionSearchProgress
import com.dzshzx.zeta.core.SessionStatus
import com.dzshzx.zeta.core.SessionSummary
import com.dzshzx.zeta.core.conv.SessionActivity
import com.dzshzx.zeta.core.hub.wire.ActiveChatCountsWire
import com.dzshzx.zeta.core.hub.wire.ActiveChatWire
import com.dzshzx.zeta.core.hub.wire.BackgroundChatWire
import com.dzshzx.zeta.core.hub.wire.HubWireJson
import com.dzshzx.zeta.core.hub.wire.SessionWire
import com.dzshzx.zeta.core.hub.wire.SideWire
import com.dzshzx.zeta.core.hub.wire.StateDeltaWire
import com.dzshzx.zeta.core.hub.wire.StateWire
import kotlinx.serialization.json.JsonObject

/** 指向某台设备上一个会话的轻量引用（供 `hub/mobile` 的批量会话操作 RPC 使用）。 */
data class SessionRef(val backend: String, val id: String)

internal data class HubSessionPatch(
    val full: Boolean,
    val devices: HubDevicesPatch? = null,
    val sessions: List<SessionSummary>? = null,
    val pinnedKeys: Set<String>? = null,
    val snippets: Map<String, String>? = null,
    val sessionActivities: Map<String, Map<String, SessionActivity>>? = null,
    val problemUpdated: Boolean = false,
    val problem: String? = null,
    val sideUpdated: Boolean = false,
    val searching: Boolean? = null,
    val searchProgress: SessionSearchProgress? = null,
    val backgroundActivities: Map<String, Map<String, SessionActivity>>? = null,
    val activeChats: List<ActiveChatItem>? = null,
    val activeChatCounts: ActiveChatCounts? = null,
    val failedMessage: String? = null,
)

internal object HubSessionDecoder {
    fun decodeSnapshot(state: JsonObject): HubSessionPatch {
        val wire = HubWireJson.decode(StateWire.serializer(), state, "state")
        return fromStateWire(wire)
    }

    fun decodeDelta(delta: HubDelta): HubSessionPatch {
        val wire =
            delta.wire ?: HubWireJson.decode(StateDeltaWire.serializer(), delta.raw, "state.delta")
        if (wire.full && wire.state != null) return fromStateWire(wire.state)
        val rawSessions = wire.sessions.valueOrNull()
        val decoded = rawSessions?.let(::decodeSessionList)
        val rawProblem = wire.problem.valueOrNull()
        val rawSide = wire.side.valueOrNull()
        val side = rawSide?.let(::decodeSide)
        return HubSessionPatch(
            full = false,
            devices = HubDevicesDecoder.decodeDelta(delta),
            sessions = decoded?.sessions,
            pinnedKeys = decoded?.pinnedKeys,
            snippets = decoded?.snippets,
            sessionActivities = decoded?.activities,
            problemUpdated = rawProblem != null,
            problem = rawProblem?.ifEmpty { null },
            sideUpdated = rawSide != null,
            searching = side?.searching,
            searchProgress = side?.searchProgress,
            backgroundActivities = side?.backgroundActivities,
            activeChats = side?.activeChats,
            activeChatCounts = side?.activeChatCounts,
            failedMessage = side?.failed,
        )
    }

    private fun fromStateWire(state: StateWire): HubSessionPatch {
        val decoded = decodeSessionList(state.sessions)
        val side = decodeSide(state.side)
        return HubSessionPatch(
            full = true,
            devices = HubDevicesDecoder.fromStateWire(state),
            sessions = decoded.sessions,
            pinnedKeys = decoded.pinnedKeys,
            snippets = decoded.snippets,
            sessionActivities = decoded.activities,
            problemUpdated = true,
            problem = state.problem.ifEmpty { null },
            sideUpdated = true,
            searching = side.searching,
            searchProgress = side.searchProgress,
            backgroundActivities = side.backgroundActivities,
            activeChats = side.activeChats,
            activeChatCounts = side.activeChatCounts,
            failedMessage = side.failed,
        )
    }

    private class DecodedSessions(
        val sessions: List<SessionSummary>,
        val pinnedKeys: Set<String>,
        val snippets: Map<String, String>,
        val activities: Map<String, Map<String, SessionActivity>>,
    )

    private class DecodedSide(
        val searching: Boolean,
        val searchProgress: SessionSearchProgress,
        val backgroundActivities: Map<String, Map<String, SessionActivity>>,
        val activeChats: List<ActiveChatItem>,
        val activeChatCounts: ActiveChatCounts,
        val failed: String?,
    )

    private fun decodeSessionList(list: List<SessionWire>?): DecodedSessions {
        val sessions = ArrayList<SessionSummary>(list?.size ?: 0)
        val pinnedKeys = LinkedHashSet<String>()
        val snippets = LinkedHashMap<String, String>()
        val activities = LinkedHashMap<String, MutableMap<String, SessionActivity>>()
        for (item in list.orEmpty()) {
            val summary = toSessionSummary(item) ?: continue
            sessions += summary
            if (summary.pinned) pinnedKeys += summary.pinKey
            item.snippet.takeIf { it.isNotEmpty() }?.let { snippets[summary.id] = it }
            recordSessionActivity(item, summary, activities)
        }
        return DecodedSessions(sessions, pinnedKeys, snippets, activities)
    }

    internal fun toSessionSummary(item: SessionWire): SessionSummary? {
        val id = item.id.takeIf { it.isNotEmpty() } ?: return null
        val backend = item.backend.takeIf { it.isNotEmpty() } ?: return null
        val cwd = item.cwd.ifEmpty { item.place }
        return SessionSummary(
            id = id,
            file = item.file,
            cwd = cwd,
            title = item.title,
            preview = item.preview,
            previewCode = item.previewCode,
            updated = item.updated,
            external = item.external,
            canEnd = !item.ended && item.canEnd,
            archived = item.archived,
            backend = backend,
            live = !item.ended,
            harness = Harnesses.resolveOrDefault(item.harness),
            pinned = item.pinned,
            sessionLink = item.sessionLink,
        )
    }

    private fun recordSessionActivity(
        item: SessionWire,
        summary: SessionSummary,
        activities: MutableMap<String, MutableMap<String, SessionActivity>>,
    ) {
        val act = decodeActivity(item.activity) ?: return
        activities.getOrPut(summary.backend) { LinkedHashMap() }[summary.id] =
            SessionActivity(activity = act, tasks = item.tasks)
    }

    private fun decodeSide(side: SideWire?): DecodedSide {
        val activeChats = decodeActiveChats(side?.activeChats)
        val counts = decodeActiveCounts(side?.activeCounts, activeChats)
        return DecodedSide(
            searching = side?.searching == true,
            searchProgress = decodeSearchProgress(side?.search),
            backgroundActivities = decodeBackground(side?.background),
            activeChats = activeChats,
            activeChatCounts = counts,
            failed = side?.failed?.ifEmpty { null },
        )
    }

    private fun decodeActiveChats(list: List<ActiveChatWire>?): List<ActiveChatItem> =
        list.orEmpty().mapNotNull { item ->
            if (item.backend.isEmpty()) return@mapNotNull null
            ActiveChatItem(
                backend = item.backend,
                id = item.id,
                title = item.title,
                device = item.device,
                harness = Harnesses.resolveOrDefault(item.harness),
                activity = decodeActivity(item.activity),
                tasks = item.tasks,
                current = item.current,
                pendingCount = item.pendingCount,
                pendingSummary = item.pendingSummary,
                swarmAlertKind = item.swarmAlertKind,
                swarmAlertDetail = item.swarmAlertDetail,
                unread = item.unread,
                unreadOutcome = item.unreadOutcome,
                unreadPreview = item.unreadPreview,
                unreadTurnEnd = item.unreadTurnEnd,
            )
        }

    private fun decodeActiveCounts(
        wire: ActiveChatCountsWire?,
        chats: List<ActiveChatItem>,
    ): ActiveChatCounts {
        if (wire != null) {
            return ActiveChatCounts(
                waiting = wire.waiting,
                swarmAlerts = wire.swarmAlerts,
                answering = wire.answering,
                background = wire.background,
                unreadDone = wire.unreadDone,
                unreadFailed = wire.unreadFailed,
            )
        }
        if (chats.isEmpty()) return ActiveChatCounts()
        var waiting = 0
        var swarm = 0
        var answering = 0
        var background = 0
        var unreadDone = 0
        var unreadFailed = 0
        for (item in chats) {
            when {
                item.needsApproval -> waiting++
                item.hasSwarmAlert -> swarm++
                item.unread -> if (item.isUnreadFailed) unreadFailed++ else unreadDone++
                item.activity == SessionStatus.Activity.Answering -> answering++
                else -> background++
            }
        }
        return ActiveChatCounts(waiting, swarm, answering, background, unreadDone, unreadFailed)
    }

    private fun decodeBackground(
        list: List<BackgroundChatWire>?,
    ): Map<String, Map<String, SessionActivity>> {
        val out = LinkedHashMap<String, MutableMap<String, SessionActivity>>()
        for (item in list.orEmpty()) {
            val backend = item.backend.takeIf { it.isNotEmpty() } ?: continue
            val id = item.id.takeIf { it.isNotEmpty() } ?: continue
            val act = decodeActivity(item.activity) ?: continue
            out.getOrPut(backend) { LinkedHashMap() }[id] =
                SessionActivity(activity = act, tasks = item.tasks)
        }
        return out
    }

    internal fun decodeActivity(raw: String): SessionStatus.Activity? =
        when (raw) {
            "waiting" -> SessionStatus.Activity.Waiting
            "answering" -> SessionStatus.Activity.Answering
            "background" -> SessionStatus.Activity.Background
            "unread" -> SessionStatus.Activity.Unread
            "idle" -> SessionStatus.Activity.Idle
            else -> null
        }

    internal fun decodeSearchProgress(raw: String?): SessionSearchProgress =
        when (raw) {
            "running" -> SessionSearchProgress.Running
            "done" -> SessionSearchProgress.Done
            "partial" -> SessionSearchProgress.Partial
            "failed" -> SessionSearchProgress.Failed
            else -> SessionSearchProgress.Idle
        }
}
