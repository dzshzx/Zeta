package com.dzshzx.zeta.core

import androidx.compose.runtime.Immutable
import androidx.compose.runtime.Stable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import com.dzshzx.zeta.core.conv.SessionActivity
import com.dzshzx.zeta.core.hub.HubBridge
import com.dzshzx.zeta.core.hub.HubSessionOps
import com.dzshzx.zeta.core.hub.HubSessionPatch
import com.dzshzx.zeta.core.hub.SessionRef
import kotlin.concurrent.thread
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow

/** 中枢统一投影的跨 Agent 待办中心条目（对齐 `hub/mobile.ActiveChat`）。 */
@Immutable
data class ActiveChatItem(
    val backend: String,
    val id: String,
    val title: String,
    val device: String = "",
    val harness: String = Harnesses.DEFAULT,
    val activity: SessionStatus.Activity? = null,
    val tasks: Int = 0,
    val current: Boolean = false,
    val pendingCount: Int = 0,
    val pendingSummary: String = "",
    val swarmAlertKind: String = "",
    val swarmAlertDetail: String = "",
    val unread: Boolean = false,
    val unreadOutcome: String = "",
    val unreadPreview: String = "",
    val unreadTurnEnd: Long = 0L,
) {
    val needsApproval: Boolean
        get() = activity == SessionStatus.Activity.Waiting || pendingCount > 0

    val hasSwarmAlert: Boolean
        get() = swarmAlertKind.isNotEmpty()

    val isUnreadFailed: Boolean
        get() = unread && (unreadOutcome == "failed" || unreadOutcome == "interrupted")

    val key: String
        get() = if (id.isNotEmpty()) "$backend/$id" else "current:$backend"
}

/** 中枢统一计算的待办中心分类计数（对齐 `hub/mobile.ActiveChatCounts`）。 */
@Immutable
data class ActiveChatCounts(
    val waiting: Int = 0,
    val swarmAlerts: Int = 0,
    val answering: Int = 0,
    val background: Int = 0,
    val unreadDone: Int = 0,
    val unreadFailed: Int = 0,
) {
    val total: Int
        get() = waiting + swarmAlerts + answering + background + unreadDone + unreadFailed

    companion object {
        internal fun fromItems(items: List<ActiveChatItem>): ActiveChatCounts {
            if (items.isEmpty()) return ActiveChatCounts()
            var waiting = 0
            var swarm = 0
            var answering = 0
            var background = 0
            var unreadDone = 0
            var unreadFailed = 0
            for (item in items) {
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
    }
}

/** 会话全文搜索进行到哪一步（对齐 `hub/mobile.Side.Search`）。 */
enum class SessionSearchProgress {
    Idle,
    Running,
    Done,
    Partial,
    Failed,
}

/** 侧栏的会话列表：由 Go 共用中枢 `zeta-hub` 经 [HubBridge.sessions] 驱动并投射到界面状态；[sessions] 可观察，在主线程上读写。 */
@Stable
class SessionList(
    private val deviceSettings: DeviceSettingsStore,
    private val currentSessionId: () -> String? = { null },
    private val onStartNew: () -> Unit = {},
    private val onCloseSessions: (Set<SessionRef>) -> Unit = {},
) {
    private val main = MainHandler()

    private val _revealRequests = MutableStateFlow<String?>(null)

    /** 跨页定位到侧栏会话的待处理请求（如存储页跳转）。 */
    val revealRequests: StateFlow<String?> = _revealRequests.asStateFlow()

    /** 请求侧栏定位到指定会话：侧栏展示后滚至该行并短暂高亮。 */
    fun requestReveal(sessionId: String) {
        _revealRequests.value = sessionId
    }

    /** 消费已处理的侧栏定位请求（仅当当前请求仍匹配 [sessionId] 时清除）。 */
    fun consumeReveal(sessionId: String) {
        _revealRequests.compareAndSet(sessionId, null)
    }

    var sessions by mutableStateOf<List<SessionSummary>>(emptyList())

    @Volatile private var hubBridge: HubBridge? = null

    internal val bridge: HubBridge?
        get() = hubBridge

    private val sessionOps: HubSessionOps?
        get() = hubBridge?.sessions

    /** Go 共用中枢投射的搜索状态、搜索结果列表与内容命中片段。 */
    var searching by mutableStateOf(false)
        private set

    var searchProgress by mutableStateOf(SessionSearchProgress.Idle)
        private set

    var searchResults by mutableStateOf<List<SessionSummary>>(emptyList())
        private set

    var searchSnippets by mutableStateOf<Map<String, String>>(emptyMap())
        private set

    /** 没读成的原因，都读成了是 null；列着几台主机时每条前面注明是哪台（由中枢拼好）。可观察。 */
    var problem by mutableStateOf<String?>(null)
        private set

    /** 中枢统一的跨 Agent 待办中心列表（待审批置顶、协同提醒、进行中与未读完工/报错）。可观察。 */
    var activeChats by mutableStateOf<List<ActiveChatItem>>(emptyList())
        private set

    /** 中枢统一的待办中心各分类计数。可观察。 */
    var activeChatCounts by mutableStateOf(ActiveChatCounts())
        private set

    private var hubPinnedKeys by mutableStateOf<Set<String>>(emptySet())
    private var hubSessionActivities: Map<String, Map<String, SessionActivity>> = emptyMap()
    private var hubBackgroundActivities: Map<String, Map<String, SessionActivity>> = emptyMap()

    /** 当前生效的置顶会话键集合（由中枢投影并随本端操作乐观更新）。可观察。 */
    val pinnedKeys: Set<String>
        get() = hubPinnedKeys

    private data class PendingTitle(val old: String, val title: String)

    private val freshTitles = HashMap<SessionRef, PendingTitle>()

    /** 挂载 Go 共用中枢桥接。在主线程上调用。 */
    fun attachHubBridge(bridge: HubBridge) {
        hubBridge = bridge
    }

    /** 卸下当前 Go 共用中枢桥接（供测试或关闭时清理）。 */
    fun detachHubBridge() {
        hubBridge = null
    }

    private var activity by mutableStateOf<Map<String, Map<String, SessionActivity>>>(emptyMap())

    /** 会话 [sessionId] 在核心那边的样子；侧栏列着的主机上没有它时为 null。可观察。 */
    fun activityOf(sessionId: String): SessionActivity? =
        activity.values.firstNotNullOfOrNull { it[sessionId] }

    /** 会话 [sessionId] 的状态摘要（供侧栏与存储页展示）。可观察。 */
    fun sessionStatus(sessionId: String): SessionStatus? =
        activityOf(sessionId)?.let { core -> core.activity?.let { SessionStatus(it, core.tasks) } }

    /** 会话 [sessionId] 当前是否处于活跃运行状态。可观察。 */
    fun isActive(sessionId: String): Boolean = activityOf(sessionId)?.active == true

    private var away = true

    /** 通知共用中枢刷新侧栏会话列表。在主线程上调用。 */
    fun refresh() {
        sessionOps?.refresh()
    }

    /** 切换为只列主机 [backend] 的会话。在主线程上调用。 */
    fun listOnly(backend: String) {
        sessions = sessions.filter { it.backend == backend }
        sessionOps?.listOnly(backend)
    }

    /** 切换为列出全部主机的会话。在主线程上调用。 */
    fun listAll() {
        sessionOps?.listAll()
    }

    /**
     * 移动会话 [session] 到目标组（[targetPinned] 决定置顶或对话组）里 [target] 的上面或下面（[target]
     * 为空表示移入当前为空的目标组，或放到目标组首位）。 先乐观更新本地列表与置顶集合，再经中枢 `move` 保存；新顺序由中枢算好推来。
     */
    fun move(
        session: SessionSummary,
        target: SessionSummary?,
        targetPinned: Boolean,
        below: Boolean,
    ) {
        if (target != null && session.pinKey == target.pinKey) return
        hubPinnedKeys =
            if (targetPinned) hubPinnedKeys + session.pinKey else hubPinnedKeys - session.pinKey
        sessions = sessions.movedTo(session.pinKey, target?.pinKey, targetPinned, below)
        sessionOps?.move(
            SessionRef(session.backend, session.id),
            target?.let { SessionRef(it.backend, it.id) },
            targetPinned,
            below,
        )
    }

    /** 置顶或取消置顶 [summary]：乐观更新本地投影与分组落位并经 `pin` RPC 同步到中枢。在主线程上调用。 */
    fun togglePin(summary: SessionSummary) {
        val key = summary.pinKey
        val nextPinned = key !in hubPinnedKeys
        val latest =
            (if (searching) searchResults else sessions).firstOrNull { it.pinKey == key } ?: summary
        hubPinnedKeys = if (nextPinned) hubPinnedKeys + key else hubPinnedKeys - key
        if (!latest.archived || nextPinned) {
            sessions =
                sessions.enteredGroup(
                    key = key,
                    targetPinned = nextPinned,
                    pins = hubPinnedKeys,
                    clearArchived = nextPinned,
                )
        } else {
            patchSession(summary.backend, summary.id) { it.copy(pinned = false) }
        }
        if (searching) {
            patchPinnedSearchResult(summary.backend, summary.id, nextPinned)
        }
        sessionOps?.togglePin(summary.backend, summary.id)
    }

    private fun patchPinnedSearchResult(backend: String, id: String, nextPinned: Boolean) {
        searchResults = searchResults.map {
            if (it.backend == backend && it.id == id) {
                it.copy(pinned = nextPinned, archived = it.archived && !nextPinned)
            } else {
                it
            }
        }
    }

    internal fun replacePinnedKeys(keys: Set<String>) {
        hubPinnedKeys = keys
    }

    private fun patchSession(
        backend: String,
        id: String,
        transform: (SessionSummary) -> SessionSummary,
    ) {
        val update: (SessionSummary) -> SessionSummary = { s ->
            if (s.backend == backend && s.id == id) transform(s) else s
        }
        sessions = sessions.map(update)
        if (searching) searchResults = searchResults.map(update)
    }

    /** 按关键词 [query] 发起会话全文搜索（转发至 `zeta-hub`）。在主线程上调用。 */
    fun search(query: String) {
        val ops = sessionOps ?: return
        val needle = query.trim()
        if (needle.isEmpty()) {
            clearSearch()
            return
        }
        searching = true
        searchProgress = SessionSearchProgress.Running
        ops.search(needle)
    }

    /** 清空会话全文搜索，恢复常规列表。在主线程上调用。 */
    fun clearSearch() {
        val ops = sessionOps ?: return
        if (!searching && searchResults.isEmpty() && searchProgress == SessionSearchProgress.Idle) {
            return
        }
        searching = false
        searchProgress = SessionSearchProgress.Idle
        searchResults = emptyList()
        searchSnippets = emptyMap()
        ops.clearSearch()
    }

    /** 将 [com.dzshzx.zeta.core.hub.HubSessionDecoder] 解码后的状态快照或增量投射到可观察状态。在主线程上调用。 */
    internal fun applyHubPatch(patch: HubSessionPatch) {
        if (patch.sideUpdated) applyHubSide(patch)
        if (patch.sessions != null) applyHubSessions(patch)
        if (patch.problemUpdated) problem = patch.problem
        applyHubActivities(patch)
    }

    /** 标记某条未读会话为已读，并通知共用中枢同步清除。在主线程上调用。 */
    fun markSeen(backend: String, id: String) {
        if (backend.isEmpty() || id.isEmpty()) return
        val next = activeChats.filterNot { it.unread && it.backend == backend && it.id == id }
        if (next.size != activeChats.size) {
            activeChats = next
            activeChatCounts = ActiveChatCounts.fromItems(next)
        }
        sessionOps?.markSeen(backend, id)
    }

    /** 上报当前前台对话列表是否处于底部（可读到最新回合），供中枢门禁自动标已读。在主线程上调用。 */
    fun setReadingAtBottom(atBottom: Boolean) {
        sessionOps?.setReadingAtBottom(atBottom)
    }

    /** 上报当前应用窗口焦点状态（与前后台 away 独立），供中枢在分屏失焦时暂停自动标已读。在主线程上调用。 */
    fun setWindowFocused(focused: Boolean) {
        sessionOps?.setWindowFocused(focused)
    }

    private fun applyHubSide(patch: HubSessionPatch) {
        val nowSearching = patch.searching == true
        searching = nowSearching
        searchProgress = patch.searchProgress ?: SessionSearchProgress.Idle
        if (!nowSearching) {
            searchResults = emptyList()
            searchSnippets = emptyMap()
        }
        patch.activeChats?.let { activeChats = it }
        patch.activeChatCounts?.let { activeChatCounts = it }
    }

    private fun applyHubSessions(patch: HubSessionPatch) {
        val incoming = patch.sessions ?: return
        if (searching) {
            searchResults = incoming
            searchSnippets = patch.snippets.orEmpty()
            val touchedKeys = incoming.mapTo(HashSet()) { it.pinKey }
            hubPinnedKeys = (hubPinnedKeys - touchedKeys) + patch.pinnedKeys.orEmpty()
        } else {
            // 解码器已交出独立的只读快照。没有待确认的改名时无需为每个会话再构造键、复制列表。
            if (freshTitles.isEmpty()) sessions = incoming else listed(incoming)
            hubPinnedKeys = patch.pinnedKeys.orEmpty()
        }
    }

    private fun applyHubActivities(patch: HubSessionPatch) {
        if (patch.sessionActivities == null && patch.backgroundActivities == null) return
        patch.sessionActivities?.let { incoming ->
            hubSessionActivities =
                if (searching && !patch.full) {
                    replaceTouchedActivities(
                        hubSessionActivities,
                        patch.sessions.orEmpty(),
                        incoming,
                    )
                } else {
                    incoming
                }
        }
        patch.backgroundActivities?.let { hubBackgroundActivities = it }
        val combined =
            if (hubBackgroundActivities.isEmpty()) hubSessionActivities
            else mergeActivities(hubSessionActivities, hubBackgroundActivities)
        activity = combined
    }

    private fun replaceTouchedActivities(
        base: Map<String, Map<String, SessionActivity>>,
        touched: List<SessionSummary>,
        incoming: Map<String, Map<String, SessionActivity>>,
    ): Map<String, Map<String, SessionActivity>> {
        val out = LinkedHashMap<String, MutableMap<String, SessionActivity>>()
        for ((backend, map) in base) {
            out[backend] = LinkedHashMap(map)
        }
        for (s in touched) {
            val bucket = out[s.backend] ?: continue
            bucket.remove(s.id)
            if (bucket.isEmpty()) out.remove(s.backend)
        }
        for ((backend, map) in incoming) {
            out.getOrPut(backend) { LinkedHashMap() }.putAll(map)
        }
        return out
    }

    private fun mergeActivities(
        base: Map<String, Map<String, SessionActivity>>,
        overlay: Map<String, Map<String, SessionActivity>>,
    ): Map<String, Map<String, SessionActivity>> {
        val out = LinkedHashMap(base)
        for ((backend, map) in overlay) {
            val bucket = LinkedHashMap(base[backend].orEmpty())
            out[backend] = bucket
            for ((id, next) in map) {
                val prev = bucket[id]
                bucket[id] =
                    if (prev == null || activityRank(next) >= activityRank(prev)) next else prev
            }
        }
        return out
    }

    private fun activityRank(value: SessionActivity): Int =
        when (value.activity) {
            SessionStatus.Activity.Waiting -> 5
            SessionStatus.Activity.Answering -> 4
            SessionStatus.Activity.Background -> 3
            SessionStatus.Activity.Unread -> 2
            SessionStatus.Activity.Idle -> 1
            else -> 0
        }

    /** 界面退到后台：中枢断开会话列表订阅（设备那边的 zeta-helper serve 随之退出），列表留着上次的。在主线程上调用。 */
    fun pause() {
        away = true
        sessionOps?.setAway(true)
    }

    /** 回到前台：退到过后台时中枢重新订阅，先收到整份。在主线程上调用。 */
    fun resume() {
        if (!away) return
        away = false
        sessionOps?.setAway(false)
    }

    /** 主机 [backend] 推来了列表（供测试或增量更新）。在主线程上调用。 */
    fun received(
        backend: String,
        full: Boolean,
        upsert: List<SessionSummary>,
        remove: List<String>,
    ) {
        if (full) return listedOn(backend, upsert)
        val dropped = remove.toHashSet().apply { upsert.mapTo(this) { it.id } }
        listed(upsert + sessions.filterNot { it.backend == backend && it.id in dropped })
    }

    /** 读到了主机 [backend] 的整份列表：换掉列表里它的那些，别的主机的留着。在主线程上调用。 */
    fun listedOn(backend: String, list: List<SessionSummary>) {
        listed(list + sessions.filter { it.backend != backend })
    }

    /** 读到了整份列表。在主线程上调用。 */
    fun listed(list: List<SessionSummary>) {
        sessions = list.map { s ->
            val key = SessionRef(s.backend, s.id)
            val fresh = freshTitles[key] ?: return@map s
            if (s.title == fresh.old) s.copy(title = fresh.title)
            else {
                freshTitles.remove(key)
                s
            }
        }
    }

    /** 重读了其中几项（[found]）：换掉列表里的同一会话，没有的加进去。在主线程上调用。 */
    fun merged(found: List<SessionSummary>) {
        val keys = found.mapTo(HashSet()) { it.pinKey }
        listed(found + sessions.filterNot { it.pinKey in keys })
    }

    /** 给会话 [sessionId] 起好了标题：列表里只改这一项。在主线程上调用。 */
    fun titled(backend: String, sessionId: String, title: String) {
        val key = SessionRef(backend, sessionId)
        val current = sessions.firstOrNull { it.backend == backend && it.id == sessionId }
        if (current != null && current.title != title) {
            freshTitles[key] = PendingTitle(freshTitles[key]?.old ?: current.title, title)
        }
        patchSession(backend, sessionId) { it.copy(title = title) }
    }

    /** 在主机 [backend] 上经中枢按 id 批量查会话投影概要（`sessions.lookup`）。失败返回 null，未命中返回空列表。耗时，别在主线程调用。 */
    fun find(ids: Collection<String>, backend: String): List<SessionSummary>? =
        sessionOps?.lookup(backend, ids)

    /**
     * 按 id 查一个会话；[backend] 非空时只查该台主机，否则跨全部可用远程主机并行查找；查到了在主线程上交给 [then]。一台能用的远程主机都没有、没去查时返回 false。
     */
    fun lookup(id: String, backend: String? = null, then: (SessionSummary) -> Unit): Boolean {
        val ops = sessionOps ?: return false
        val fetch: () -> SessionSummary? =
            if (!backend.isNullOrEmpty()) {
                if (!deviceSettings.usable(backend)) return false
                ({ ops.lookup(backend, listOf(id))?.firstOrNull() })
            } else {
                if (deviceSettings.remoteHosts.none { it.connected }) return false
                val preferred = deviceSettings.backend
                ({ ops.lookupAny(id, preferred) })
            }
        thread(name = "zeta-sessions", isDaemon = true) {
            val summary = fetch() ?: return@thread
            main.post { then(summary) }
        }
        return true
    }

    fun rename(summary: SessionSummary, title: String) {
        val clean = title.trim().replace(Regex("\\s+"), " ").take(200)
        if (clean.isEmpty()) return
        freshTitles.remove(SessionRef(summary.backend, summary.id))
        patchSession(summary.backend, summary.id) { it.copy(title = clean) }
        sessionOps?.rename(summary.backend, summary.id, clean)
    }

    fun archive(
        summary: SessionSummary,
        archived: Boolean,
        confirmed: Boolean = false,
        onConfirm: (ActionConfirm) -> Unit = {},
        onDone: () -> Unit = {},
    ) = archive(listOf(summary), archived, confirmed, onConfirm, onDone)

    /** 归档或取消归档：确认判定、确认文案与归档前停进程均由中枢编排，中枢受理后同步更新本地投影并回调 [onDone]。 */
    fun archive(
        summaries: List<SessionSummary>,
        archived: Boolean,
        confirmed: Boolean = false,
        onConfirm: (ActionConfirm) -> Unit = {},
        onDone: () -> Unit = {},
    ) {
        val refs = summaries.map { SessionRef(it.backend, it.id) }.distinct()
        if (refs.isEmpty()) return
        val ops = sessionOps
        if (ops == null) {
            applyArchivedLocally(summaries, archived)
            onDone()
            return
        }
        ops.archive(
            sessions = refs,
            archived = archived,
            confirmed = confirmed,
            onConfirm = onConfirm,
            onDone = {
                applyArchivedLocally(summaries, archived)
                onDone()
            },
        )
    }

    private fun applyArchivedLocally(summaries: List<SessionSummary>, archived: Boolean) {
        val pinKeys = summaries.mapTo(LinkedHashSet()) { it.pinKey }
        val ids = summaries.mapTo(LinkedHashSet()) { it.id }
        if (archived && currentSessionId() in ids) onStartNew()
        val markArchived: (SessionSummary) -> SessionSummary = {
            if (it.pinKey in pinKeys) it.copy(archived = archived) else it
        }
        sessions = sessions.map(markArchived)
        if (searching) searchResults = searchResults.map(markArchived)
    }

    fun delete(summary: SessionSummary) = delete(listOf(summary))

    /** 删除会话：开着的对话与置顶标记马上收掉，草稿待中枢确认删除后由中枢清理并回推。 */
    fun delete(summaries: List<SessionSummary>) {
        val refs = summaries.mapTo(linkedSetOf()) { SessionRef(it.backend, it.id) }
        if (refs.isEmpty()) return
        onCloseSessions(refs)
        val pinKeys = summaries.mapTo(HashSet()) { it.pinKey }
        summaries.forEach { freshTitles.remove(SessionRef(it.backend, it.id)) }
        sessions = sessions.filterNot { it.pinKey in pinKeys }
        hubPinnedKeys = hubPinnedKeys - pinKeys
        if (searching) searchResults = searchResults.filterNot { it.pinKey in pinKeys }
        sessionOps?.delete(refs.toList())
    }

    /** 结束进行中的会话（经中枢单次 `end` RPC 转发，需要确认时经 [onConfirm] 交回确认文案）。 */
    fun end(
        summaries: List<SessionSummary>,
        confirmed: Boolean = false,
        onConfirm: (ActionConfirm) -> Unit = {},
        onDone: () -> Unit = {},
    ) = endRefs(summaries.map { SessionRef(it.backend, it.id) }, confirmed, onConfirm, onDone)

    internal fun endRefs(
        refs: List<SessionRef>,
        confirmed: Boolean = false,
        onConfirm: (ActionConfirm) -> Unit = {},
        onDone: () -> Unit = {},
    ) {
        val unique = refs.distinct()
        if (unique.isEmpty()) return
        sessionOps?.end(unique, confirmed = confirmed, onConfirm = onConfirm, onDone = onDone)
    }
}

/**
 * 把键为 [key] 的会话移到目标组（[targetPinned]）里 [target] 的上面（[below] 为真时是下面），[target] 为空时放到列表最前；找不到被移会话时原样返回。
 */
internal fun List<SessionSummary>.movedTo(
    key: String,
    target: String?,
    targetPinned: Boolean,
    below: Boolean,
): List<SessionSummary> {
    val moving = firstOrNull { it.pinKey == key }?.copy(pinned = targetPinned) ?: return this
    val rest = filterNot { it.pinKey == key }.toMutableList()
    if (target == null) {
        rest.add(0, moving)
        return rest
    }
    val at = rest.indexOfFirst { it.pinKey == target }
    if (at < 0) return this
    rest.add(if (below) at + 1 else at, moving)
    return rest
}

/**
 * 把键为 [key] 的会话移入目标组（[targetPinned] 决定置顶或对话组）开头：
 * 进置顶组放首位；进对话组时，活动会话放首位，已结束会话放最后一个活动会话的下方（无活动会话时即首位）。 找不到该会话时原样返回。
 */
internal fun List<SessionSummary>.enteredGroup(
    key: String,
    targetPinned: Boolean,
    pins: Set<String>,
    clearArchived: Boolean = false,
): List<SessionSummary> {
    val existing = firstOrNull { it.pinKey == key } ?: return this
    val updated =
        existing.copy(
            pinned = targetPinned,
            archived = if (clearArchived) false else existing.archived,
        )
    val rest = filterNot { it.pinKey == key }.toMutableList()
    val inTargetGroup: (SessionSummary) -> Boolean = {
        !it.archived && (it.pinKey in pins) == targetPinned
    }
    val at =
        if (targetPinned || updated.live) {
            rest.indexOfFirst(inTargetGroup).coerceAtLeast(0)
        } else {
            val lastLive = rest.indexOfLast { inTargetGroup(it) && it.live }
            if (lastLive >= 0) lastLive + 1 else rest.indexOfFirst(inTargetGroup).coerceAtLeast(0)
        }
    rest.add(at, updated)
    return rest
}
