package com.dzshzx.zeta.core

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import com.dzshzx.zeta.core.conv.SessionActivity
import com.dzshzx.zeta.core.hub.HubSessionPatch
import com.dzshzx.zeta.core.hub.SessionHubBridge
import com.dzshzx.zeta.core.hub.SessionRef
import com.dzshzx.zeta.i18n.Strings
import kotlin.concurrent.thread
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

/** 会话全文搜索进行到哪一步（对齐 `hub/mobile.Side.Search`）。 */
enum class SessionSearchProgress {
    Idle,
    Running,
    Done,
    Partial,
    Failed,
}

/** 侧栏的会话列表：由 Go 共用中枢 `zeta-hub` 经 [SessionHubBridge] 驱动并投射到界面状态；[sessions] 可观察，在主线程上读写。 */
class SessionList constructor(private val hub: ConversationHub) {
    private val main = MainHandler()

    var sessions by mutableStateOf<List<SessionSummary>>(emptyList())

    /** Go 共用中枢 `zeta-hub` 会话列表桥接。 */
    @Volatile private var hubBridge: SessionHubBridge? = null
    private var hubDrivenState by mutableStateOf(false)

    internal val bridge: SessionHubBridge?
        get() = hubBridge

    val hubDriven: Boolean
        get() = hubDrivenState

    /** Go 共用中枢投射的搜索状态、搜索结果列表与内容命中片段。 */
    var searching by mutableStateOf(false)
        private set

    var searchProgress by mutableStateOf(SessionSearchProgress.Idle)
        private set

    var searchResults by mutableStateOf<List<SessionSummary>>(emptyList())
        private set

    var searchSnippets by mutableStateOf<Map<String, String>>(emptyMap())
        private set

    private var hubProblem by mutableStateOf<String?>(null)
    private var hubPinnedKeys by mutableStateOf<Set<String>>(emptySet())
    private var hubSort by mutableStateOf(SessionSort.Replied)
    private var hubSessionActivities: Map<String, Map<String, SessionActivity>> = emptyMap()
    private var hubBackgroundActivities: Map<String, Map<String, SessionActivity>> = emptyMap()

    /** 当前生效的置顶会话键集合（由中枢投影并随本端操作乐观更新）。可观察。 */
    val pinnedKeys: Set<String>
        get() = hubPinnedKeys

    /** 当前生效的排序方式（由中枢投影并随本端操作乐观更新）。可观察。 */
    val sort: SessionSort
        get() = hubSort

    /** 刚自动起好、列表可能还没读到的标题，按会话。在主线程上用。 */
    private val freshTitles = HashMap<String, String>()

    /** 挂载 Go 共用中枢桥接。在主线程上调用。 */
    fun attachHubBridge(bridge: SessionHubBridge) {
        if (hubBridge === bridge) return
        hubBridge?.close()
        hubBridge = bridge
        hubDrivenState = true
    }

    /** 卸下当前 Go 共用中枢桥接（供测试或关闭时清理）。 */
    fun detachHubBridge() {
        hubBridge?.close()
        hubBridge = null
        hubDrivenState = false
    }

    /** 各台主机的核心报的会话忙闲（[SessionActivity]）：主机 → 会话号 → 样子。 */
    private var activity by mutableStateOf<Map<String, Map<String, SessionActivity>>>(emptyMap())

    /** 会话 [sessionId] 在核心那边的样子；侧栏列着的主机上没有它时为 null。可观察。 */
    fun activityOf(sessionId: String): SessionActivity? =
        activity.values.firstNotNullOfOrNull { it[sessionId] }

    /** 各台主机没读成的原因（未接中枢时由测试注入）。 */
    private var problems by mutableStateOf<Map<String, String>>(emptyMap())

    /** 没读成的原因，都读成了是 null；列着几台主机时每条前面注明是哪台。可观察。 */
    val problem: String?
        get() {
            if (hubDrivenState) return hubProblem
            val listed = hub.listedBackends
            val mine = listed.mapNotNull { b -> problems[b]?.let { b to it } }
            return when {
                mine.isEmpty() -> null
                listed.size == 1 -> mine.single().second
                else ->
                    mine.joinToString("\n") { (b, why) ->
                        Strings.coreSessionsHostProblem(hub.backendName(b), why)
                    }
            }
        }

    /** 界面退到后台时暂停了刷新（[pause]）：回到前台时刷新（[resume]）。 */
    private var paused = false

    /** 通知共用中枢刷新侧栏会话列表。在主线程上调用。 */
    fun refresh(backends: List<String> = hub.listedBackends) {
        paused = false
        hubBridge?.refresh()
    }

    /** 切换为只列主机 [backend] 的会话。在主线程上调用。 */
    fun listOnly(backend: String) {
        sessions = sessions.filter { it.backend == backend }
        problems = problems.filterKeys { it == backend }
        hubBridge?.listOnly(backend)
    }

    /** 切换为列出全部主机的会话。在主线程上调用。 */
    fun listAll(addedBackends: List<String> = hub.backends) {
        hubBridge?.listAll()
    }

    /** 切换侧栏会话排序方式，仅经共用中枢 `sort` 请求同步与落盘。在主线程上调用。 */
    fun setSort(next: SessionSort) {
        hubSort = next
        hubBridge?.setSort(next)
    }

    /** 仅更新本端投影排序（用于中枢偏好读取或备份同步回显，不再发 `sort` 请求）。 */
    internal fun applyHubSort(next: SessionSort) {
        hubSort = next
    }

    /** 置顶或取消置顶 [summary]：乐观更新本地投影，接有中枢桥接时经 `pin` RPC 同步到核心。在主线程上调用。 */
    fun togglePin(summary: SessionSummary) {
        val nextPinned = summary.pinKey !in hubPinnedKeys
        hubPinnedKeys =
            if (nextPinned) hubPinnedKeys + summary.pinKey else hubPinnedKeys - summary.pinKey
        patchSession(summary.backend, summary.id) { it.copy(pinned = nextPinned) }
        hubBridge?.togglePin(summary.backend, summary.id)
    }

    /** 仅更新本端置顶投影（用于离线清理失效远期置顶、备份导入回显或单测准备）。 */
    internal fun dropPinnedKeys(keys: Set<String>) {
        if (keys.isNotEmpty()) hubPinnedKeys = hubPinnedKeys - keys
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
        val bridge = hubBridge ?: return
        val needle = query.trim()
        if (needle.isEmpty()) {
            clearSearch()
            return
        }
        searching = true
        searchProgress = SessionSearchProgress.Running
        bridge.search(needle)
    }

    /** 清空会话全文搜索，恢复常规列表。在主线程上调用。 */
    fun clearSearch() {
        val bridge = hubBridge ?: return
        if (!searching && searchResults.isEmpty() && searchProgress == SessionSearchProgress.Idle) {
            return
        }
        searching = false
        searchProgress = SessionSearchProgress.Idle
        searchResults = emptyList()
        searchSnippets = emptyMap()
        bridge.clearSearch()
    }

    /** 将 [com.dzshzx.zeta.core.hub.HubSessionBridge] 解码后的状态快照或增量投射到可观察状态。在主线程上调用。 */
    internal fun applyHubPatch(patch: HubSessionPatch) {
        if (patch.sideUpdated) applyHubSide(patch)
        if (patch.sessions != null) applyHubSessions(patch)
        if (patch.problemUpdated) hubProblem = patch.problem
        applyHubActivities(patch)
    }

    private fun applyHubSide(patch: HubSessionPatch) {
        patch.sort?.let { hubSort = it }
        val nowSearching = patch.searching == true
        searching = nowSearching
        searchProgress = patch.searchProgress ?: SessionSearchProgress.Idle
        if (!nowSearching) {
            searchResults = emptyList()
            searchSnippets = emptyMap()
        }
    }

    private fun applyHubSessions(patch: HubSessionPatch) {
        val incoming = patch.sessions ?: return
        if (searching) {
            searchResults = incoming
            searchSnippets = patch.snippets.orEmpty()
            val touchedKeys = incoming.mapTo(HashSet()) { it.pinKey }
            hubPinnedKeys = (hubPinnedKeys - touchedKeys) + patch.pinnedKeys.orEmpty()
        } else {
            listed(incoming)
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
        for ((backend, map) in combined) {
            hub.openRunning(backend, map)
        }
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
        val out = LinkedHashMap<String, MutableMap<String, SessionActivity>>()
        for ((backend, map) in base) {
            out[backend] = LinkedHashMap(map)
        }
        for ((backend, map) in overlay) {
            val bucket = out.getOrPut(backend) { LinkedHashMap() }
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

    /** 主机 [backend] 推来了各会话的忙闲（供测试或离线状态投射）。在主线程上调用。 */
    fun activityReceived(backend: String, sessions: Map<String, SessionActivity>) {
        activity = activity + (backend to sessions)
        hub.openRunning(backend, sessions)
    }

    /** 界面退到后台：标记暂停。在主线程上调用。 */
    fun pause() {
        paused = true
    }

    /** 回到前台：若退到后台时已暂停，刷新一次列表。在主线程上调用。 */
    fun resume() {
        if (paused) refresh()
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
            val fresh = freshTitles[s.id] ?: return@map s
            if (s.title == fresh) freshTitles.remove(s.id)
            s.copy(title = fresh)
        }
    }

    /** 重读了其中几项（[found]）：换掉列表里的同一会话，没有的加进去。在主线程上调用。 */
    fun merged(found: List<SessionSummary>) {
        val ids = found.mapTo(HashSet()) { it.id }
        listed(found + sessions.filterNot { it.id in ids })
    }

    /** 给会话 [sessionId] 起好了标题：列表里只改这一项。在主线程上调用。 */
    fun titled(sessionId: String, title: String) {
        freshTitles[sessionId] = title
        sessions = sessions.map { if (it.id == sessionId) it.copy(title = title) else it }
    }

    /** 在主机 [backend] 上按 id 查会话概要（`sessions.lookup`）。耗时，别在主线程调用。 */
    fun find(ids: Collection<String>, backend: String): List<SessionSummary>? = runCatching {
        hub.callCore(
            backend,
            "sessions.lookup",
            buildJsonObject { put("sessions", jsonStrings(ids)) },
        )
    }
        .getOrNull()
        ?.let { lookedUpSessions(it, backend) }

    /** 按 id 查一个会话；查到了在主线程上交给 [then]。一台能用的主机都没有（比如 Debian 环境还没就绪）、没去查时返回 false。 */
    fun lookup(id: String, then: (SessionSummary) -> Unit): Boolean {
        val order = (listOf(hub.backend) + hub.backends).distinct().filter { hub.usable(it) }
        if (order.isEmpty()) return false
        thread(name = "zeta-sessions", isDaemon = true) {
            for (backend in order) {
                val summary = find(listOf(id), backend)?.firstOrNull() ?: continue
                main.post { then(summary) }
                return@thread
            }
        }
        return true
    }

    fun rename(summary: SessionSummary, title: String) {
        val clean = title.trim().replace(Regex("\\s+"), " ").take(200)
        if (clean.isEmpty()) return
        freshTitles.remove(summary.id)
        patchSession(summary.backend, summary.id) { it.copy(title = clean) }
        hubBridge?.rename(summary.backend, summary.id, clean)
    }

    fun archive(summary: SessionSummary, archived: Boolean) = archive(listOf(summary), archived)

    /** 归档或取消归档：只影响列表里显不显示，会话记录不动。 */
    fun archive(summaries: List<SessionSummary>, archived: Boolean) {
        val ids = summaries.mapTo(LinkedHashSet()) { it.id }
        if (ids.isEmpty()) return
        if (archived && hub.current.sessionId in ids) hub.startNew()
        val markArchived: (SessionSummary) -> SessionSummary = {
            if (it.id in ids) it.copy(archived = archived) else it
        }
        sessions = sessions.map(markArchived)
        if (searching) searchResults = searchResults.map(markArchived)
        hubBridge?.archive(summaries.map { SessionRef(it.backend, it.id) }, archived)
    }

    fun delete(summary: SessionSummary) = delete(listOf(summary))

    /** 删除会话：开着的对话、置顶标记、没发出的草稿一并去掉。 */
    fun delete(summaries: List<SessionSummary>) {
        val ids = summaries.mapTo(HashSet()) { it.id }
        if (ids.isEmpty()) return
        hub.closeSessions(ids)
        sessions = sessions.filterNot { it.id in ids }
        hub.drafts.forget(ids)
        val pinKeys = summaries.mapTo(HashSet()) { it.pinKey }
        hubPinnedKeys = hubPinnedKeys - pinKeys
        if (searching) searchResults = searchResults.filterNot { it.id in ids }
        hubBridge?.delete(summaries.map { SessionRef(it.backend, it.id) })
    }

    /** 批量结束进行中的会话（经中枢单次 `end` RPC 转发）。 */
    fun end(summaries: List<SessionSummary>) {
        val refs = summaries.map { SessionRef(it.backend, it.id) }.distinct()
        if (refs.isEmpty()) return
        hubBridge?.end(refs)
    }

    /** 结束 [backend] 上正占着会话 [sessionId] 的外部进程。 */
    fun endElsewhere(sessionId: String, backend: String) {
        hubBridge?.end(listOf(SessionRef(backend, sessionId)))
    }

    /** 结束 [backend] 上本包占着会话 [sessionId] 的进程。 */
    fun end(sessionId: String, backend: String) {
        hubBridge?.end(listOf(SessionRef(backend, sessionId)))
    }

    /** 换了环境或主机：原来的会话都不再列出。 */
    fun clear() {
        sessions = emptyList()
        problems = emptyMap()
        hubProblem = null
        hubPinnedKeys = emptySet()
        hubSessionActivities = emptyMap()
        hubBackgroundActivities = emptyMap()
        activity = emptyMap()
        searching = false
        searchProgress = SessionSearchProgress.Idle
        searchResults = emptyList()
        searchSnippets = emptyMap()
    }
}
