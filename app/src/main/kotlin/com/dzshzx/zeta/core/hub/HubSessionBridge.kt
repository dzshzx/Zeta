package com.dzshzx.zeta.core.hub

import com.dzshzx.zeta.core.ConversationHub
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.MainHandler
import com.dzshzx.zeta.core.SessionList
import com.dzshzx.zeta.core.SessionSearchProgress
import com.dzshzx.zeta.core.SessionSort
import com.dzshzx.zeta.core.SessionStatus
import com.dzshzx.zeta.core.SessionSummary
import com.dzshzx.zeta.core.conv.SessionActivity
import com.dzshzx.zeta.core.diag.DiagLog
import com.dzshzx.zeta.core.diag.DiagTopic
import com.dzshzx.zeta.core.hub.ZetaHubProtocol.flag
import com.dzshzx.zeta.core.hub.ZetaHubProtocol.int
import com.dzshzx.zeta.core.hub.ZetaHubProtocol.long
import com.dzshzx.zeta.core.hub.ZetaHubProtocol.str
import java.util.concurrent.ExecutorService
import java.util.concurrent.Executors
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicBoolean
import java.util.concurrent.atomic.AtomicLong
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.addJsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import kotlinx.serialization.json.putJsonArray

/** 指向某台设备上一个会话的轻量引用（供 `hub/mobile` 的批量会话操作 RPC 使用）。 */
data class SessionRef(val backend: String, val id: String)

/** 会话列表与 Go 共用中枢（`zeta-hub`）之间的命令通道抽象，便于生产环境接真进程、单测按需替换。 */
interface SessionHubBridge {
    fun refresh()

    fun listOnly(backend: String)

    fun listAll()

    fun setSort(sort: SessionSort)

    fun togglePin(backend: String, id: String)

    fun rename(backend: String, id: String, title: String)

    fun archive(sessions: List<SessionRef>, archived: Boolean)

    fun delete(sessions: List<SessionRef>)

    fun end(sessions: List<SessionRef>)

    fun search(query: String)

    fun clearSearch()

    fun close()
}

/** 从 `zeta-hub` 的 `state.snapshot` 或 `state.delta` 解码出的会话列表投影补丁。 */
internal data class HubSessionPatch(
    val full: Boolean,
    val sessions: List<SessionSummary>? = null,
    val pinnedKeys: Set<String>? = null,
    val snippets: Map<String, String>? = null,
    val sessionActivities: Map<String, Map<String, SessionActivity>>? = null,
    val unreadSessions: List<String> = emptyList(),
    val problemUpdated: Boolean = false,
    val problem: String? = null,
    val sideUpdated: Boolean = false,
    val sort: SessionSort? = null,
    val searching: Boolean? = null,
    val searchProgress: SessionSearchProgress? = null,
    val backgroundActivities: Map<String, Map<String, SessionActivity>>? = null,
    val failedMessage: String? = null,
)

/**
 * 将 Go 共用中枢 `zeta-hub` 的会话列表状态与操作桥接到 Android [SessionList]。
 *
 * - 监听 [ZetaHubClient] 的增量状态推送（`state.delta`）与崩溃重启全量恢复（`onRecovered`），在主线程将
 *   `sessions`、`problem`、`side`（排序、搜索结果与进度、置顶标记、活动状态、后台对话与失败提示）投射至 [SessionList]。
 * - 将所有会话列表查询与写操作按序经单线程执行器转发给 `zeta-hub` RPC，不在 Kotlin 侧重复拉起 `HelperServe` 订阅连接。
 */
class HubSessionBridge(
    private val hub: ConversationHub,
    private val sessionList: SessionList,
    private val clientProvider: () -> ZetaHubClient,
) : SessionHubBridge {
    private val main = MainHandler()
    private val bindLock = Any()
    private val rpcExecutor: ExecutorService = Executors.newSingleThreadExecutor { r ->
        Thread(r, "zeta-hub-sessions").apply { isDaemon = true }
    }

    @Volatile private var boundClient: ZetaHubClient? = null
    private val initialSynced = AtomicBoolean(false)
    private val closed = AtomicBoolean(false)
    private val generation = AtomicLong(0L)

    // 以下两个字段仅在主线程读写，避免崩溃重启前的旧增量覆盖恢复后的全量快照
    private var appliedGeneration = -1L
    private var appliedSeq = -1L

    private val deltaListener: (HubDelta) -> Unit = ::onDelta
    private val childObserver =
        object : ZetaHubClient.ChildObserver {
            override fun onStarted(pid: Long) {
                if (!closed.get() && !initialSynced.get()) {
                    runCatching { rpcExecutor.execute { ensureReadyClient() } }
                }
            }

            override fun onRecovered(pid: Long, restartCount: Int, snapshot: JsonObject) {
                if (closed.get()) return
                val gen = generation.incrementAndGet()
                val seq = snapshot.long("seq") ?: 0L
                initialSynced.set(true)
                postPatch(gen, seq, HubSessionDecoder.decodeSnapshot(snapshot))
            }
        }

    /** 将监听挂到已创建的 [client] 上（幂等，不主动拉起子进程）。 */
    fun bindClient(client: ZetaHubClient) {
        synchronized(bindLock) {
            if (closed.get() || boundClient === client) return
            boundClient?.let { old ->
                old.removeDeltaListener(deltaListener)
                old.removeObserver(childObserver)
            }
            boundClient = client
            client.addDeltaListener(deltaListener)
            client.addObserver(childObserver)
        }
    }

    /** 显式激活桥接：绑定客户端并拉取首份全量状态快照投射到 [SessionList]。 */
    fun start(): Boolean {
        if (closed.get()) return false
        return ensureReadyClient() != null
    }

    /** 等待已排队的会话列表 RPC 任务执行完毕（供测试确定性等待）。 */
    fun flush(timeoutMs: Long = 10_000L) {
        if (closed.get()) return
        runCatching { rpcExecutor.submit {}.get(timeoutMs, TimeUnit.MILLISECONDS) }
    }

    override fun refresh() = submitRpc("refresh")

    override fun listOnly(backend: String) =
        submitRpc("list", buildJsonObject { put("id", backend) })

    override fun listAll() = submitRpc("list", buildJsonObject { put("id", "") })

    override fun setSort(sort: SessionSort) =
        submitRpc("sort", buildJsonObject { put("sort", sort.key) })

    override fun togglePin(backend: String, id: String) =
        submitRpc(
            "pin",
            buildJsonObject {
                put("backend", backend)
                put("id", id)
            },
            notifyOnError = true,
        )

    override fun rename(backend: String, id: String, title: String) =
        submitRpc(
            "rename",
            buildJsonObject {
                put("backend", backend)
                put("id", id)
                put("title", title)
            },
            notifyOnError = true,
        )

    override fun archive(sessions: List<SessionRef>, archived: Boolean) {
        if (sessions.isEmpty()) return
        submitRpc(
            "archive",
            buildJsonObject {
                putSessionRefs(sessions)
                put("archived", archived)
            },
            notifyOnError = true,
        )
    }

    override fun delete(sessions: List<SessionRef>) {
        if (sessions.isEmpty()) return
        submitRpc("delete", buildJsonObject { putSessionRefs(sessions) }, notifyOnError = true)
    }

    override fun end(sessions: List<SessionRef>) {
        if (sessions.isEmpty()) return
        submitRpc("end", buildJsonObject { putSessionRefs(sessions) }, notifyOnError = true)
    }

    override fun search(query: String) {
        val needle = query.trim()
        if (needle.isEmpty()) {
            clearSearch()
            return
        }
        submitRpc("search", buildJsonObject { put("query", needle) })
    }

    override fun clearSearch() = submitRpc("search.clear")

    override fun close() {
        if (!closed.compareAndSet(false, true)) return
        synchronized(bindLock) {
            boundClient?.let { client ->
                client.removeDeltaListener(deltaListener)
                client.removeObserver(childObserver)
            }
            boundClient = null
        }
        rpcExecutor.shutdownNow()
    }

    private fun onDelta(delta: HubDelta) {
        if (closed.get()) return
        val gen = generation.get()
        val patch = HubSessionDecoder.decodeDelta(delta)
        postPatch(gen, delta.seq, patch)
    }

    private fun postPatch(gen: Long, seq: Long, patch: HubSessionPatch) {
        main.post { applyOnMain(gen, seq, patch) }
    }

    private fun applyOnMain(gen: Long, seq: Long, patch: HubSessionPatch) {
        if (closed.get() || gen < appliedGeneration) return
        if (gen == appliedGeneration && !patch.full && seq > 0L && seq < appliedSeq) return
        appliedGeneration = gen
        if (seq > 0L) appliedSeq = seq
        sessionList.applyHubPatch(patch)
        val failed = patch.failedMessage?.takeIf { it.isNotEmpty() }
        if (failed != null && hub.foreground) {
            hub.platform.toast(failed, long = true)
        }
    }

    private fun submitRpc(
        method: String,
        params: JsonObject = JsonObject(emptyMap()),
        notifyOnError: Boolean = false,
    ) {
        if (closed.get()) return
        runCatching { rpcExecutor.execute { executeRpc(method, params, notifyOnError) } }
    }

    private fun executeRpc(method: String, params: JsonObject, notifyOnError: Boolean) {
        if (closed.get()) return
        val client = ensureReadyClient() ?: return
        runCatching { client.call(method, params) }
            .onFailure { err ->
                val detail = err.message ?: err.javaClass.simpleName
                DiagLog.warn(DiagTopic.App, "zeta-hub 会话列表调用 $method 失败：$detail")
                if (notifyOnError) {
                    main.post {
                        if (!closed.get() && hub.foreground) hub.platform.toast(detail, long = true)
                    }
                }
            }
    }

    private fun ensureReadyClient(): ZetaHubClient? {
        val client =
            runCatching(clientProvider).getOrElse { err ->
                DiagLog.warn(
                    DiagTopic.App,
                    "获取 zeta-hub 客户端失败：${err.message ?: err.javaClass.simpleName}",
                )
                return null
            }
        bindClient(client)
        if (initialSynced.compareAndSet(false, true)) {
            val snapshot = runCatching {
                client.stateSnapshot()
            }
                .getOrElse { err ->
                    initialSynced.set(false)
                    DiagLog.warn(
                        DiagTopic.App,
                        "拉取 zeta-hub 初始会话快照失败：${err.message ?: err.javaClass.simpleName}",
                    )
                    return null
                }
            val gen = generation.get()
            val seq = snapshot.long("seq") ?: 0L
            postPatch(gen, seq, HubSessionDecoder.decodeSnapshot(snapshot))
        }
        return client
    }

    private fun kotlinx.serialization.json.JsonObjectBuilder.putSessionRefs(
        sessions: List<SessionRef>,
    ) {
        putJsonArray("sessions") {
            sessions.forEach { ref ->
                addJsonObject {
                    put("backend", ref.backend)
                    put("id", ref.id)
                }
            }
        }
    }
}

/** 将 `hub/mobile` 的 `State` / `StateDelta` JSON 解码为 [HubSessionPatch]。 */
internal object HubSessionDecoder {
    fun decodeSnapshot(state: JsonObject): HubSessionPatch {
        val decoded = decodeSessionArray(state["sessions"] as? JsonArray)
        val sideObj = state["side"] as? JsonObject
        val side = decodeSide(sideObj)
        val problem = state.str("problem")?.takeIf { it.isNotEmpty() }
        return HubSessionPatch(
            full = true,
            sessions = decoded.sessions,
            pinnedKeys = decoded.pinnedKeys,
            snippets = decoded.snippets,
            sessionActivities = decoded.activities,
            unreadSessions = (decoded.unread + side.finishedAlerts).distinct(),
            problemUpdated = true,
            problem = problem,
            sideUpdated = true,
            sort = side.sort,
            searching = side.searching,
            searchProgress = side.searchProgress,
            backgroundActivities = side.backgroundActivities,
            failedMessage = side.failed,
        )
    }

    fun decodeDelta(delta: HubDelta): HubSessionPatch {
        if (delta.full && delta.state != null) return decodeSnapshot(delta.state)
        val raw = delta.raw
        val hasSessions = "sessions" in raw && raw["sessions"] !is JsonNull
        val decoded = if (hasSessions) decodeSessionArray(raw["sessions"] as? JsonArray) else null
        val hasProblem = "problem" in raw && raw["problem"] !is JsonNull
        val problem = if (hasProblem) raw.str("problem")?.takeIf { it.isNotEmpty() } else null
        val hasSide = "side" in raw && raw["side"] is JsonObject
        val side = if (hasSide) decodeSide(raw["side"] as? JsonObject) else null
        return HubSessionPatch(
            full = false,
            sessions = decoded?.sessions,
            pinnedKeys = decoded?.pinnedKeys,
            snippets = decoded?.snippets,
            sessionActivities = decoded?.activities,
            unreadSessions =
                (decoded?.unread.orEmpty() + side?.finishedAlerts.orEmpty()).distinct(),
            problemUpdated = hasProblem,
            problem = problem,
            sideUpdated = hasSide,
            sort = side?.sort,
            searching = side?.searching,
            searchProgress = side?.searchProgress,
            backgroundActivities = side?.backgroundActivities,
            failedMessage = side?.failed,
        )
    }

    private class DecodedSessions(
        val sessions: List<SessionSummary>,
        val pinnedKeys: Set<String>,
        val snippets: Map<String, String>,
        val activities: Map<String, Map<String, SessionActivity>>,
        val unread: List<String>,
    )

    private class DecodedSide(
        val sort: SessionSort,
        val searching: Boolean,
        val searchProgress: SessionSearchProgress,
        val backgroundActivities: Map<String, Map<String, SessionActivity>>,
        val finishedAlerts: List<String>,
        val failed: String?,
    )

    private fun decodeSessionArray(array: JsonArray?): DecodedSessions {
        val sessions = ArrayList<SessionSummary>(array?.size ?: 0)
        val pinnedKeys = LinkedHashSet<String>()
        val snippets = LinkedHashMap<String, String>()
        val activities = LinkedHashMap<String, MutableMap<String, SessionActivity>>()
        val unread = ArrayList<String>()
        for (element in array.orEmpty()) {
            val obj = element as? JsonObject ?: continue
            val summary = decodeSession(obj) ?: continue
            sessions += summary
            if (summary.pinned) pinnedKeys += summary.pinKey
            obj.str("snippet")?.takeIf { it.isNotEmpty() }?.let { snippets[summary.id] = it }
            recordSessionActivity(obj, summary, activities, unread)
        }
        return DecodedSessions(sessions, pinnedKeys, snippets, activities, unread)
    }

    private fun decodeSession(obj: JsonObject): SessionSummary? {
        val id = obj.str("id")?.takeIf { it.isNotEmpty() } ?: return null
        val backend = obj.str("backend")?.takeIf { it.isNotEmpty() } ?: return null
        val updated = obj.long("updated") ?: 0L
        val cwd = obj.str("cwd")?.takeIf { it.isNotEmpty() } ?: obj.str("place").orEmpty()
        return SessionSummary(
            id = id,
            file = obj.str("file").orEmpty(),
            cwd = cwd,
            title = obj.str("title").orEmpty(),
            preview = obj.str("preview").orEmpty(),
            previewCode = obj.str("preview_code").orEmpty(),
            updated = updated,
            created = obj.long("created")?.takeIf { it > 0L } ?: updated,
            replied = obj.long("replied")?.takeIf { it > 0L } ?: updated,
            external = obj.flag("external"),
            archived = obj.flag("archived"),
            backend = backend,
            live = !obj.flag("ended"),
            harness = Harnesses.normalize(obj.str("harness")),
            pinned = obj.flag("pinned"),
        )
    }

    private fun recordSessionActivity(
        obj: JsonObject,
        summary: SessionSummary,
        activities: MutableMap<String, MutableMap<String, SessionActivity>>,
        unread: MutableList<String>,
    ) {
        val raw = obj.str("activity").orEmpty()
        if (raw == "unread") {
            unread += summary.id
            return
        }
        val act = decodeActivity(raw) ?: return
        val tasks = obj.int("tasks") ?: 0
        activities.getOrPut(summary.backend) { LinkedHashMap() }[summary.id] =
            SessionActivity(activity = act, tasks = tasks)
    }

    private fun decodeSide(obj: JsonObject?): DecodedSide {
        val sort = SessionSort.of(obj?.str("sort"))
        val searching = obj?.flag("searching") == true
        val progress = decodeSearchProgress(obj?.str("search"))
        val background = decodeBackground(obj?.get("background") as? JsonArray)
        val finished = decodeFinishedAlerts(obj?.get("alerts") as? JsonArray)
        val failed = obj?.str("failed")?.takeIf { it.isNotEmpty() }
        return DecodedSide(sort, searching, progress, background, finished, failed)
    }

    private fun decodeBackground(array: JsonArray?): Map<String, Map<String, SessionActivity>> {
        val out = LinkedHashMap<String, MutableMap<String, SessionActivity>>()
        for (element in array.orEmpty()) {
            val obj = element as? JsonObject ?: continue
            val backend = obj.str("backend")?.takeIf { it.isNotEmpty() } ?: continue
            val id = obj.str("id")?.takeIf { it.isNotEmpty() } ?: continue
            val act = decodeActivity(obj.str("activity").orEmpty()) ?: continue
            val tasks = obj.int("tasks") ?: 0
            out.getOrPut(backend) { LinkedHashMap() }[id] =
                SessionActivity(activity = act, tasks = tasks)
        }
        return out
    }

    private fun decodeFinishedAlerts(array: JsonArray?): List<String> =
        array.orEmpty().mapNotNull { element ->
            val obj = element as? JsonObject ?: return@mapNotNull null
            if (obj.str("kind") != "finished") return@mapNotNull null
            obj.str("id")?.takeIf { it.isNotEmpty() }
        }

    internal fun decodeActivity(raw: String): SessionStatus.Activity? =
        when (raw) {
            "waiting" -> SessionStatus.Activity.Waiting
            "answering" -> SessionStatus.Activity.Answering
            "background" -> SessionStatus.Activity.Background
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
