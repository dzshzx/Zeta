package com.dzshzx.zeta.core.hub

import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.SessionSearchProgress
import com.dzshzx.zeta.core.SessionSort
import com.dzshzx.zeta.core.SessionStatus
import com.dzshzx.zeta.core.SessionSummary
import com.dzshzx.zeta.core.conv.SessionActivity
import com.dzshzx.zeta.core.hub.wire.BackgroundChatWire
import com.dzshzx.zeta.core.hub.wire.HubWireJson
import com.dzshzx.zeta.core.hub.wire.SessionWire
import com.dzshzx.zeta.core.hub.wire.SideWire
import com.dzshzx.zeta.core.hub.wire.StateDeltaWire
import com.dzshzx.zeta.core.hub.wire.StateWire
import kotlinx.serialization.json.JsonObject

/** 指向某台设备上一个会话的轻量引用（供 `hub/mobile` 的批量会话操作 RPC 使用）。 */
data class SessionRef(val backend: String, val id: String)

/** 会话列表与 Go 共用中枢（`zeta-hub`）之间的命令通道抽象，便于生产环境接真进程、单测按需替换。 */
interface SessionHubBridge {
    fun refresh()

    /** 界面在不在眼前（中枢 `away`）：不在眼前时中枢断开会话列表订阅、关掉闲着的对话连接，回来时重新订阅。 */
    fun setAway(away: Boolean)

    fun listOnly(backend: String)

    fun listAll()

    fun setSort(sort: SessionSort)

    fun setSortSync(sort: SessionSort): Boolean

    fun move(session: SessionRef, target: SessionRef, below: Boolean)

    fun togglePin(backend: String, id: String)

    fun listPins(): Set<String>?

    fun importPins(pins: Collection<String>): Boolean

    fun rename(backend: String, id: String, title: String)

    fun archive(sessions: List<SessionRef>, archived: Boolean)

    fun delete(sessions: List<SessionRef>)

    fun end(sessions: List<SessionRef>)

    fun search(query: String)

    fun clearSearch()

    fun close()
}

/** 从 `zeta-hub` 的 `state.delta` 解码出的会话列表投影补丁。 */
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
    val sort: SessionSort? = null,
    val searching: Boolean? = null,
    val searchProgress: SessionSearchProgress? = null,
    val backgroundActivities: Map<String, Map<String, SessionActivity>>? = null,
    val failedMessage: String? = null,
)

/** 将 `hub/mobile` 的 `State` / `StateDelta` 经 `core/hub/wire` 解码为 [HubSessionPatch]。 */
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
            sort = side?.sort,
            searching = side?.searching,
            searchProgress = side?.searchProgress,
            backgroundActivities = side?.backgroundActivities,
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
            sort = side.sort,
            searching = side.searching,
            searchProgress = side.searchProgress,
            backgroundActivities = side.backgroundActivities,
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
        val sort: SessionSort,
        val searching: Boolean,
        val searchProgress: SessionSearchProgress,
        val backgroundActivities: Map<String, Map<String, SessionActivity>>,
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

    private fun toSessionSummary(item: SessionWire): SessionSummary? {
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
            archived = item.archived,
            backend = backend,
            live = !item.ended,
            harness = Harnesses.normalize(item.harness),
            pinned = item.pinned,
            today = item.today,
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

    private fun decodeSide(side: SideWire?): DecodedSide =
        DecodedSide(
            sort = SessionSort.of(side?.sort),
            searching = side?.searching == true,
            searchProgress = decodeSearchProgress(side?.search),
            backgroundActivities = decodeBackground(side?.background),
            failed = side?.failed?.ifEmpty { null },
        )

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
