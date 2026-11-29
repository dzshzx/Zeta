package com.dzshzx.zeta.core

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import com.dzshzx.zeta.core.conv.SessionActivity
import com.dzshzx.zeta.core.conv.sessionActivitiesOf
import com.dzshzx.zeta.core.hub.HubSessionPatch
import com.dzshzx.zeta.core.hub.SessionHubBridge
import com.dzshzx.zeta.core.hub.SessionRef
import com.dzshzx.zeta.i18n.Strings
import java.util.concurrent.ConcurrentHashMap
import kotlin.concurrent.thread
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.contentOrNull
import kotlinx.serialization.json.put

/** 会话全文搜索进行到哪一步（对齐 `hub/mobile.Side.Search` 与本地内容搜索）。 */
enum class SessionSearchProgress {
    Idle,
    Running,
    Done,
    Partial,
    Failed,
}

/**
 * 侧栏的会话列表：侧栏列着的主机（[ConversationHub.listedBackends]：正看着的那台，或全部主机）上 Claude Code 存在 ~/.claude/projects
 * 下的会话：列表经那边的 `zeta-helper serve` 订阅（[refresh]，那边一变就推来），改名、归档、删除、按 id 查调那边核心的方法
 * （[ConversationHub.callCore]，订阅着时借同一条连接）。改名、归档、删除按会话自己所在的主机（[SessionSummary.backend]）做。 [sessions]
 * 可观察，在主线程上读写；读写会话记录在后台线程上跑。 正开着的对话对象归 [hub] 管：改名后它的标题由核心推来，删除时先由 hub 收掉。
 */
class SessionList constructor(private val hub: ConversationHub) {
    private val main = MainHandler()

    var sessions by mutableStateOf<List<SessionSummary>>(emptyList())

    /** 当前是否由 Go 共用中枢 `zeta-hub` 驱动会话列表（为真时不再在 Kotlin 侧重复拉起 `HelperServe` 订阅）。 */
    @Volatile private var hubBridge: SessionHubBridge? = null
    private var hubDrivenState by mutableStateOf(false)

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
    private var hubSort by mutableStateOf(hub.settings.sessionSort)
    private var hubSessionActivities: Map<String, Map<String, SessionActivity>> = emptyMap()
    private var hubBackgroundActivities: Map<String, Map<String, SessionActivity>> = emptyMap()

    /** 当前生效的置顶会话键集合：由中枢驱动时取中枢投影，否则沿用本地设置。可观察。 */
    val pinnedKeys: Set<String>
        get() = if (hubDrivenState) hubPinnedKeys else hub.settings.pinnedSessions

    /** 当前生效的排序方式：由中枢驱动时取中枢投影，否则沿用本地设置。可观察。 */
    val sort: SessionSort
        get() = if (hubDrivenState) hubSort else hub.settings.sessionSort

    /** 刚自动起好、列表可能还没读到的标题，按会话。在主线程上用。 */
    private val freshTitles = HashMap<String, String>()

    /** 挂载 Go 共用中枢桥接并关闭 Kotlin 侧遗留的直连列表订阅。在主线程上调用。 */
    fun attachHubBridge(bridge: SessionHubBridge) {
        if (hubBridge === bridge) return
        hubBridge?.close()
        watches.keys.toList().forEach(::unwatch)
        hubBridge = bridge
        hubDrivenState = true
        hubSort = hub.settings.sessionSort
    }

    /** 卸下当前 Go 共用中枢桥接（回退到无中枢模式，供测试或关闭时清理）。 */
    fun detachHubBridge() {
        hubBridge?.close()
        hubBridge = null
        hubDrivenState = false
    }

    /**
     * 各台主机的核心报的会话忙闲（[SessionActivity]）：主机 → 会话号 → 样子。和列表同一条连接订阅（`conv.activity`），推来就整份换掉，
     * 断开订阅时去掉那台的（不留过时的）。会话列表的进行中、等确认、有新回答这些标记用它（[ConversationHub.sessionStatus]）。
     */
    private var activity by mutableStateOf<Map<String, Map<String, SessionActivity>>>(emptyMap())

    /** 会话 [sessionId] 在核心那边的样子；侧栏列着的主机上没有它时为 null。可观察。 */
    fun activityOf(sessionId: String): SessionActivity? =
        activity.values.firstNotNullOfOrNull { it[sessionId] }

    /** 各台主机没读成的原因（远程主机连不上之类），读成了的不在里面。 */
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

    /**
     * 订阅着的各台主机（[HelperServe] 到那边的 `zeta-helper serve`）：订阅上就收到整份列表，之后那边的会话目录一变就推来变了的几项，
     * 答完一轮、改名、删除、终端里开的会话都不用另外重读。只在主线程上改；别的线程经 [connection] 借它调核心的方法。
     */
    private val watches = ConcurrentHashMap<String, HelperServe>()

    /** 界面退到后台时断开了订阅（[pause]）：回到前台时再订阅（[resume]）。 */
    private var paused = false

    /**
     * 让侧栏列着的各台主机（或只是其中的 [backends]）的列表跟上那边：还没订阅的订阅上，订阅着但连不上的马上重连（不等退避），不再列着的断开。
     * 没读成的那台留着原来的，不当作一个会话都没有。在主线程上调用。
     */
    fun refresh(backends: List<String> = hub.listedBackends) {
        paused = false
        val bridge = hubBridge
        if (bridge != null) {
            bridge.refresh()
            return
        }
        val listed = hub.listedBackends
        (watches.keys - listed.toSet()).forEach(::unwatch)
        for (backend in backends) {
            if (backend !in listed) continue
            if (hub.shell(backend) == null) {
                unwatch(backend)
                noted(backend, hub.unavailable(backend))
                continue
            }
            if (live(backend)) continue
            unwatch(backend)
            watches[backend] = watch(backend)
        }
    }

    /** 切换为只列主机 [backend] 的会话。在主线程上调用。 */
    fun listOnly(backend: String) {
        val bridge = hubBridge
        if (bridge != null) {
            sessions = sessions.filter { it.backend == backend }
            bridge.listOnly(backend)
            return
        }
        keepOnly(backend)
        refresh()
    }

    /** 切换为列出全部主机的会话；未接中枢时只补订新增的 [addedBackends]。在主线程上调用。 */
    fun listAll(addedBackends: List<String> = hub.backends) {
        val bridge = hubBridge
        if (bridge != null) {
            bridge.listAll()
            return
        }
        refresh(addedBackends)
    }

    /** 切换侧栏会话排序方式，并同步给设置与共用中枢。在主线程上调用。 */
    fun setSort(next: SessionSort) {
        hubSort = next
        hub.settings.sessionSort = next
        hubBridge?.setSort(next)
    }

    /** 置顶或取消置顶 [summary]：中枢驱动时经 `pin` RPC 同步到核心并乐观更新，否则写本地设置。在主线程上调用。 */
    fun togglePin(summary: SessionSummary) {
        val bridge = hubBridge
        if (bridge == null) {
            val pins = hub.settings.pinnedSessions
            val key = summary.pinKey
            hub.settings.pinnedSessions = if (key in pins) pins - key else pins + key
            return
        }
        val nextPinned = summary.pinKey !in hubPinnedKeys
        hubPinnedKeys =
            if (nextPinned) hubPinnedKeys + summary.pinKey else hubPinnedKeys - summary.pinKey
        patchSession(summary.backend, summary.id) { it.copy(pinned = nextPinned) }
        bridge.togglePin(summary.backend, summary.id)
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

    /** 按关键词 [query] 发起会话全文搜索（仅在中枢驱动模式下转发至 `zeta-hub`）。在主线程上调用。 */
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

    /** 清空会话全文搜索，恢复常规列表（仅在中枢驱动模式下转发至 `zeta-hub`）。在主线程上调用。 */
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
        if (patch.unreadSessions.isNotEmpty()) hub.onTurnsEnded(patch.unreadSessions)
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
                if (searching && !patch.full) mergeActivities(hubSessionActivities, incoming)
                else incoming
        }
        patch.backgroundActivities?.let { hubBackgroundActivities = it }
        val combined = mergeActivities(hubSessionActivities, hubBackgroundActivities)
        activity = combined
        for ((backend, map) in combined) {
            hub.openRunning(backend, map)
        }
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
            SessionStatus.Activity.Waiting -> 4
            SessionStatus.Activity.Answering -> 3
            SessionStatus.Activity.Background -> 2
            SessionStatus.Activity.Idle -> 1
            else -> 0
        }

    /** 主机 [backend] 的列表订阅着、而且连着：那边一变就会推来，不用自己去查。 */
    private fun live(backend: String): Boolean =
        watches.containsKey(backend) && backend !in problems

    /** 订阅主机 [backend] 的列表、而且连着的那条连接：调核心的方法时借它（[ConversationHub.callCore]）。哪个线程上都能调。 */
    fun connection(backend: String): HelperServe? =
        watches[backend]?.takeIf { backend !in problems }

    private fun watch(backend: String): HelperServe {
        lateinit var self: HelperServe
        fun current() = watches[backend] === self && backend in hub.listedBackends
        self =
            HelperServe(
                name = backend,
                open = hub.serveOpener(backend),
                subscriptions = listOf("sessions.watch", "conv.activity"),
                onMessage = { o -> pushed(backend, o) { current() } },
                onHello = hub.helloFrom(backend),
                onProblem = { why ->
                    main.post {
                        if (current()) noted(backend, why?.let(Strings::coreSessionsReadFailed))
                    }
                },
            )
        return self
    }

    /** 主机 [backend] 的订阅推来一条（在连接自己的线程上）：解析后交到主线程，那时这条订阅还 [current] 才用。 */
    private fun pushed(backend: String, o: JsonObject, current: () -> Boolean) {
        when (o.str("type")) {
            "conv.activity" -> {
                val sessions = sessionActivitiesOf(o)
                main.post { if (current()) activityReceived(backend, sessions) }
            }
            "zeta_sessions" -> {
                val full = o.bool("full") == true
                val upsert =
                    o.arr("upsert").orEmpty().mapNotNull { item ->
                        (item as? JsonObject)?.let { sessionSummaryOf(it, backend) }
                    }
                val remove =
                    o.arr("remove").orEmpty().mapNotNull { (it as? JsonPrimitive)?.contentOrNull }
                main.post { if (current()) received(backend, full, upsert, remove) }
            }
        }
    }

    private fun unwatch(backend: String) {
        watches.remove(backend)?.close()
        activity = activity - backend
    }

    /**
     * 主机 [backend] 的核心推来了各会话的忙闲（整份）：换掉那台的，结束了一轮的交给 hub 记成有新回答（不在眼前的才记）， 在进行、这里还没打开的交给 hub
     * 打开（[ConversationHub.openRunning]）。在主线程上调用。
     */
    fun activityReceived(backend: String, sessions: Map<String, SessionActivity>) {
        val before = activity[backend].orEmpty()
        // 两份里都有、结束时刻往后挪了的；第一次见的不算（不知道它是不是刚结束）
        val ended = sessions.mapNotNull { (session, now) ->
            val was = before[session] ?: return@mapNotNull null
            session.takeIf { (now.turnEnd ?: 0) > (was.turnEnd ?: 0) }
        }
        activity = activity + (backend to sessions)
        if (ended.isNotEmpty()) hub.onTurnsEnded(ended)
        hub.openRunning(backend, sessions)
    }

    /** 界面退到后台：断开全部订阅，那边的 serve 随之退出，后台不留连接。在主线程上调用。 */
    fun pause() {
        if (hubBridge != null) {
            paused = true
            return
        }
        if (watches.isEmpty()) return
        watches.keys.toList().forEach(::unwatch)
        paused = true
    }

    /** 回到前台：退到后台时订阅着的话，重新订阅（重连后先收到整份）。在主线程上调用。 */
    fun resume() {
        if (paused) refresh()
    }

    /**
     * 主机 [backend] 推来了列表：[full] 时是那台的整份（同 [listedOn]），否则 [upsert] 是新出现或变了的项、[remove] 是不再列出的
     * id，那台别的项和别的主机的都留着。在主线程上调用。
     */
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

    private fun noted(backend: String, why: String?) {
        problems = if (why == null) problems - backend else problems + (backend to why)
    }

    /** 读到了主机 [backend] 的整份列表：换掉列表里它的那些，别的主机的留着。在主线程上调用。 */
    fun listedOn(backend: String, list: List<SessionSummary>) {
        listed(list + sessions.filter { it.backend != backend })
    }

    /** 只留主机 [backend] 的：换成只列它时，已经读到的不用等重读。在主线程上调用。 */
    fun keepOnly(backend: String) {
        (watches.keys - backend).forEach(::unwatch)
        sessions = sessions.filter { it.backend == backend }
        problems = problems.filterKeys { it == backend }
    }

    /**
     * 读到了整份列表。先后不保证：侧栏按设置里选的时间自己排（SessionPane 的
     * withFarSessions）。自动起的标题：读到了就不再替它补；这份列表要是在标题写进去之前读的，先用记着的。在主线程上调用。
     */
    fun listed(list: List<SessionSummary>) {
        sessions = list.map { s ->
            val fresh = freshTitles[s.id] ?: return@map s
            if (s.title == fresh) freshTitles.remove(s.id)
            s.copy(title = fresh)
        }
    }

    /**
     * 侧栏列着的主机 [backend] 上的会话 [sessionId] 刚答完一轮：订阅着的话那边已经推来了，什么也不做；没订阅着（界面在后台、
     * 连不上）时只重读这一项（新开的对话加进列表，时间、预览换新），不整份重读。没查成就不动，下次打开侧栏时再订阅。在主线程上调用。
     */
    fun touched(sessionId: String, backend: String) {
        // 中枢或本地订阅着的话那边已经推来了
        if (hubBridge != null || live(backend) || hub.shell(backend) == null) return
        thread(name = "zeta-sessions", isDaemon = true) {
            val found = find(listOf(sessionId), backend) ?: return@thread
            main.post { if (backend in hub.listedBackends) merged(found) }
        }
    }

    /** 重读了其中几项（[found]）：换掉列表里的同一会话，没有的加进去。在主线程上调用。 */
    fun merged(found: List<SessionSummary>) {
        val ids = found.mapTo(HashSet()) { it.id }
        listed(found + sessions.filterNot { it.id in ids })
    }

    /** Claude Code 给会话 [sessionId] 起好了标题（已经写进会话记录）：列表里只改这一项，不整份重读。在主线程上调用。 */
    fun titled(sessionId: String, title: String) {
        freshTitles[sessionId] = title
        sessions = sessions.map { if (it.id == sessionId) it.copy(title = title) else it }
    }

    /**
     * 在主机 [backend] 上按 id 查会话概要（核心的 `sessions.lookup`）：列表里可能没有（最近 100 个之外的，或者列表还没读出来）。
     * 返回找到的那些；没查成（那台用不了、出错或超时、连不上）返回 null，这时不能当作“都不在了”。界面在后台时也会调（答完一轮、定时任务），
     * 那时没有订阅着的连接，[ConversationHub.callCore] 单起一条。耗时，别在主线程调用。
     */
    fun find(ids: Collection<String>, backend: String): List<SessionSummary>? = runCatching {
        hub.callCore(
            backend,
            "sessions.lookup",
            buildJsonObject { put("sessions", jsonStrings(ids)) },
        )
    }
        .getOrNull()
        ?.let { lookedUpSessions(it, backend) }

    /**
     * 按 id 查一个会话（列表里可能还没有，比如点通知冷启动、列表还没读出来）；查到了在主线程上交给 [then]。
     * 先查侧栏所在的主机，再查手机和其余的远程主机：通知里的会话可能在别的主机上。
     */
    fun lookup(id: String, then: (SessionSummary) -> Unit) {
        val order = (listOf(hub.backend) + hub.backends).distinct().filter { hub.shell(it) != null }
        if (order.isEmpty()) return
        thread(name = "zeta-sessions", isDaemon = true) {
            for (backend in order) {
                val summary = find(listOf(id), backend)?.firstOrNull() ?: continue
                main.post { then(summary) }
                return@thread
            }
        }
    }

    fun rename(summary: SessionSummary, title: String) {
        val bridge = hubBridge
        if (bridge == null && hub.shell(summary.backend) == null) return
        val clean = title.trim().replace(Regex("\\s+"), " ").take(200)
        if (clean.isEmpty()) return
        freshTitles.remove(summary.id)
        patchSession(summary.backend, summary.id) { it.copy(title = clean) }
        if (bridge != null) {
            bridge.rename(summary.backend, summary.id, clean)
            return
        }
        writeRename(summary, clean)
    }

    private fun writeRename(summary: SessionSummary, clean: String) {
        write(
            Strings::coreSessionsRenameFailed,
            summary.backend,
            "sessions.rename",
            buildJsonObject {
                put("session", summary.id)
                put("title", clean)
            },
            undo = {
                // 这期间又改过的不动
                sessions = sessions.map {
                    if (it.id == summary.id && it.title == clean) it.copy(title = summary.title)
                    else it
                }
            },
        )
    }

    fun archive(summary: SessionSummary, archived: Boolean) = archive(listOf(summary), archived)

    /** 归档或取消归档：只影响列表里显不显示，会话记录不动。归档的里面有聊天页正开着的对话时，聊天页离开它、换成空的新对话 （和点“新对话”一样：闲着的放开，还在进行的留在后台跑完）。 */
    fun archive(summaries: List<SessionSummary>, archived: Boolean) {
        val ids = summaries.mapTo(LinkedHashSet()) { it.id }
        if (ids.isEmpty()) return
        if (archived && hub.current.sessionId in ids) hub.startNew()
        val markArchived: (SessionSummary) -> SessionSummary = {
            if (it.id in ids) it.copy(archived = archived) else it
        }
        sessions = sessions.map(markArchived)
        val bridge = hubBridge
        if (bridge != null) {
            if (searching) searchResults = searchResults.map(markArchived)
            bridge.archive(summaries.map { SessionRef(it.backend, it.id) }, archived)
            return
        }
        archiveViaCore(summaries, archived)
    }

    private fun archiveViaCore(summaries: List<SessionSummary>, archived: Boolean) {
        // 归档标记存在各自主机上 Zeta 的目录里；归档的会话在电脑那边的窗口一并关掉
        for ((backend, group) in summaries.groupBy { it.backend }) {
            writeArchived(backend, group, archived)
            if (archived) DeskWindows.close(hub, backend, group.map { it.id })
        }
    }

    /** 把 [group]（都在 [backend] 上）的归档标记一个个写到那台主机（`sessions.archive` 一次一个会话）；没写成的只把它这次改了的改回去。 */
    private fun writeArchived(backend: String, group: List<SessionSummary>, archived: Boolean) {
        for (summary in group.distinctBy { it.id }) {
            val changed = summary.archived != archived
            write(
                if (archived) Strings::coreSessionsArchiveFailed
                else Strings::coreSessionsUnarchiveFailed,
                backend,
                "sessions.archive",
                buildJsonObject {
                    put("session", summary.id)
                    put("archived", archived)
                },
                undo = {
                    if (changed)
                        sessions = sessions.map {
                            if (it.id == summary.id && it.archived == archived)
                                it.copy(archived = !archived)
                            else it
                        }
                },
            )
        }
    }

    fun delete(summary: SessionSummary) = delete(listOf(summary))

    /** 删除会话：记录文件，连同 Claude Code 存在同名目录里的工具结果、子代理记录等；开着的对话、置顶标记、没发出的草稿一并去掉。 */
    fun delete(summaries: List<SessionSummary>) {
        val ids = summaries.mapTo(HashSet()) { it.id }
        if (ids.isEmpty()) return
        hub.closeSessions(ids)
        sessions = sessions.filterNot { it.id in ids }
        hub.drafts.forget(ids)
        val bridge = hubBridge
        if (bridge != null) {
            val pinKeys = summaries.mapTo(HashSet()) { it.pinKey }
            hubPinnedKeys = hubPinnedKeys - pinKeys
            if (searching) searchResults = searchResults.filterNot { it.id in ids }
            bridge.delete(summaries.map { SessionRef(it.backend, it.id) })
            return
        }
        val pinKeys = summaries.mapTo(HashSet()) { it.pinKey }
        hub.settings.pinnedSessions
            .takeIf { pins -> pins.any { it in pinKeys } }
            ?.let { hub.settings.pinnedSessions = it - pinKeys }
        // 开着的对话、置顶、草稿已经去掉，撤不回来；没删掉的会话由重读列表放回去。电脑那边的窗口一并关掉
        for ((backend, group) in summaries.groupBy { it.backend }) {
            DeskWindows.close(hub, backend, group.map { it.id })
            // sessions.delete 一次一个会话：核心里开着它的对话时要先等进程退出
            for (id in group.map { it.id }.distinct()) write(
                Strings::coreSessionsDeleteFailed,
                backend,
                "sessions.delete",
                buildJsonObject { put("session", id) },
                timeoutMs = 60_000,
                done = ::refresh,
            )
        }
    }

    /** 批量结束进行中的会话（中枢驱动时单次 `end` RPC 转发，由 Go 中枢按 `external` 区分本包或外部进程）。 */
    fun end(summaries: List<SessionSummary>) {
        val refs = summaries.map { SessionRef(it.backend, it.id) }.distinct()
        if (refs.isEmpty()) return
        val bridge = hubBridge
        if (bridge != null) {
            bridge.end(refs)
            return
        }
        for (summary in summaries) {
            if (summary.external) endElsewhere(summary.id, summary.backend)
            else end(summary.id, summary.backend)
        }
    }

    /**
     * 结束 [backend] 上正占着会话 [sessionId] 的、Zeta 之外的 Claude Code 进程（核心的 `sessions.end_elsewhere`：先
     * SIGTERM， 不退再 SIGKILL，最多十几秒），完了重读列表，侧栏不再标它在别处运行。
     */
    fun endElsewhere(sessionId: String, backend: String) {
        val bridge = hubBridge
        if (bridge != null) {
            bridge.end(listOf(SessionRef(backend, sessionId)))
            return
        }
        write(
            Strings::coreSessionsEndElsewhereFailed,
            backend,
            "sessions.end_elsewhere",
            buildJsonObject { put("session", sessionId) },
            done = ::refresh,
        )
    }

    /**
     * 结束 [backend] 上本包占着会话 [sessionId] 的 Claude Code 进程（`sessions.end`，等于终端里的 /exit），等它退出，
     * 完了重读列表，侧栏把它灰着显示：侧栏里结束一个这边没开着的对话时（[ConversationHub.endSessions]）。经对话用的连接发
     * （[ConvLinks.endSession]），同放开过的对话结束时。
     */
    fun end(sessionId: String, backend: String) {
        val bridge = hubBridge
        if (bridge != null) {
            bridge.end(listOf(SessionRef(backend, sessionId)))
            return
        }
        inBackground(Strings::coreSessionsEndFailed, done = ::refresh) {
            hub.convLinks.endSession(backend, sessionId)
        }
    }

    /**
     * 把界面上已经改了的经核心的方法 [method] 写进 [backend] 上的会话记录：界面先改，操作马上看得到；写在后台跑。没写成时在主线程上做 [undo]
     * （把界面改回去，和会话记录对上），Zeta 在前台时用 [failed] 说一声没成功和原因。[done] 在写完（成没成都算）后在主线程上调用。
     */
    private fun write(
        failed: (error: String) -> String,
        backend: String,
        method: String,
        params: JsonObject,
        timeoutMs: Long = 30_000,
        undo: () -> Unit = {},
        done: () -> Unit = {},
    ) = inBackground(failed, undo, done) { hub.callCore(backend, method, params, timeoutMs) }

    /** [write] 的做法，做的事是 [call]：在后台跑，没成时在主线程上做 [undo]、提示 [failed]，完了做 [done]。 */
    private fun inBackground(
        failed: (error: String) -> String,
        undo: () -> Unit = {},
        done: () -> Unit = {},
        call: () -> Unit,
    ) {
        thread(name = "zeta-sessions", isDaemon = true) {
            val failure = runCatching(call).exceptionOrNull()
            main.post {
                if (failure != null) {
                    undo()
                    if (hub.foreground) {
                        hub.platform.toast(failed(failure.message.toString()), long = true)
                    }
                }
                done()
            }
        }
    }

    /** 换了环境或主机：原来的会话都不再列出。 */
    fun clear() {
        watches.keys.toList().forEach(::unwatch)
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
