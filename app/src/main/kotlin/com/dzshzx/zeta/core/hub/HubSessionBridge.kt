package com.dzshzx.zeta.core.hub

import com.dzshzx.zeta.core.ConversationHub
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.MainHandler
import com.dzshzx.zeta.core.RemoteHost
import com.dzshzx.zeta.core.SessionList
import com.dzshzx.zeta.core.SessionSearchProgress
import com.dzshzx.zeta.core.SessionSort
import com.dzshzx.zeta.core.SessionStatus
import com.dzshzx.zeta.core.SessionSummary
import com.dzshzx.zeta.core.conv.SessionActivity
import com.dzshzx.zeta.core.diag.DiagLog
import com.dzshzx.zeta.core.diag.DiagTopic
import com.dzshzx.zeta.core.hub.ZetaHubProtocol.flag
import com.dzshzx.zeta.core.hub.ZetaHubProtocol.optArray
import com.dzshzx.zeta.core.hub.ZetaHubProtocol.stringList
import com.dzshzx.zeta.core.int
import com.dzshzx.zeta.core.long
import com.dzshzx.zeta.core.str
import com.dzshzx.zeta.i18n.Strings
import java.util.concurrent.ExecutorService
import java.util.concurrent.Executors
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicBoolean
import java.util.concurrent.atomic.AtomicInteger
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.addJsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.put
import kotlinx.serialization.json.putJsonArray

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

/**
 * 将 Go 共用中枢 `zeta-hub` 的会话列表状态与操作桥接到 Android [SessionList]。
 *
 * - 监听 [ZetaHubClient] 的增量状态推送（`state.delta`），在主线程将
 *   `sessions`、`problem`、`side`（排序、搜索结果与进度、置顶标记、活动状态、后台对话与失败提示）投射至 [SessionList]。
 * - 将所有会话列表查询与写操作按序经单线程执行器转发给 `zeta-hub` RPC，由中枢统一维护会话列表订阅连接。
 */
class HubSessionBridge(
    private val hub: ConversationHub,
    private val sessionList: SessionList,
    private val clientProvider: () -> ZetaHubClient,
) : SessionHubBridge, DeviceHubBridge {
    private val main = MainHandler()
    private val rpcExecutor: ExecutorService = Executors.newSingleThreadExecutor { r ->
        Thread(r, "zeta-hub-sessions").apply { isDaemon = true }
    }

    private val initialSynced = AtomicBoolean(false)
    private val closed = AtomicBoolean(false)
    private val pendingWrites = AtomicInteger(0)

    private val childObserver =
        object : ZetaHubClient.ChildObserver {
            override fun onStarted(pid: Long) {
                if (!closed.get() && !initialSynced.get()) {
                    runCatching { rpcExecutor.execute { ensureReadyClient() } }
                }
            }
        }

    private val binding = HubClientBinding(closed, clientProvider, childObserver, ::onDelta)

    /** 将监听挂到已创建的 [client] 上（幂等，不主动拉起子进程）。 */
    fun bindClient(client: ZetaHubClient) = binding.bind(client)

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

    /** 等待在途会话/设备写操作执行完毕；无写操作排队时直接返回，不碰执行器。 */
    fun flushPendingWrites(timeoutMs: Long = 10_000L) {
        if (closed.get() || pendingWrites.get() == 0) return
        runCatching { rpcExecutor.submit {}.get(timeoutMs, TimeUnit.MILLISECONDS) }
    }

    override fun refresh() = submitRpc("refresh", trackWrite = false)

    /**
     * 退到后台只告诉在跑的中枢，不为这个拉起它（没起的中枢起来时 `init` 带着当时在不在眼前）；回到前台照 [refresh] 那样，没起时拉起来。
     * 同时携带当前是否有后台观察者（悬浮胶囊/数字助理面板）正在观看流式输出（`watching`）。
     */
    override fun setAway(away: Boolean) {
        if (away && binding.running == null) return
        if (closed.get()) return
        runCatching {
            rpcExecutor.execute {
                if (closed.get()) return@execute
                val client = ensureReadyClient() ?: return@execute
                val watching = hub.conversationBridge?.isWatchingLive == true
                runCatching { client.setAway(away = away, watching = watching) }
                    .onFailure { err ->
                        handleRpcFailure(
                            client,
                            "away",
                            err,
                            notifyOnError = false,
                            resyncOnError = false,
                        )
                    }
            }
        }
    }

    override fun listOnly(backend: String) =
        submitRpc("list", buildJsonObject { put("id", backend) })

    override fun listAll() = submitRpc("list", buildJsonObject { put("id", "") })

    override fun setSort(sort: SessionSort) =
        submitRpc("sort", buildJsonObject { put("sort", sort.key) })

    override fun setSortSync(sort: SessionSort): Boolean =
        runSync(false, trackWrite = true) { client ->
            runCatching { client.call("sort", buildJsonObject { put("sort", sort.key) }) }
                .onFailure { err ->
                    DiagLog.warn(DiagTopic.App, "zeta-hub 同步排序失败：${err.message}")
                }
                .isSuccess
        }

    override fun move(session: SessionRef, target: SessionRef, below: Boolean) {
        if (closed.get()) return
        val params = buildJsonObject {
            put("backend", session.backend)
            put("id", session.id)
            put(
                "target",
                buildJsonObject {
                    put("backend", target.backend)
                    put("id", target.id)
                },
            )
            put("below", below)
        }
        pendingWrites.incrementAndGet()
        val submitted = runCatching {
            rpcExecutor.execute {
                try {
                    if (closed.get()) return@execute
                    val client = ensureReadyClient() ?: return@execute
                    runCatching { client.call("move", params) }
                        .onSuccess { reply ->
                            val ok = (reply as? JsonObject)?.flag("ok") == true
                            if (!ok) client.requestSnapshot()
                        }
                        .onFailure { err ->
                            handleRpcFailure(
                                client,
                                "move",
                                err,
                                notifyOnError = true,
                                resyncOnError = true,
                            )
                        }
                } finally {
                    pendingWrites.decrementAndGet()
                }
            }
        }
        if (submitted.isFailure) pendingWrites.decrementAndGet()
    }

    override fun togglePin(backend: String, id: String) =
        submitRpc(
            "pin",
            buildJsonObject {
                put("backend", backend)
                put("id", id)
            },
            notifyOnError = true,
        )

    override fun listPins(): Set<String>? =
        runSync(null) { client ->
            runCatching {
                client.call("pins.list").jsonObject.stringList("pins").toCollection(LinkedHashSet())
            }
                .onFailure { err ->
                    DiagLog.warn(DiagTopic.App, "zeta-hub 读取置顶列表失败：${err.message}")
                }
                .getOrNull()
        }

    override fun importPins(pins: Collection<String>): Boolean {
        val params = buildJsonObject {
            putJsonArray("pins") { pins.forEach { add(JsonPrimitive(it)) } }
        }
        return runSync(false, trackWrite = true) { client ->
            runCatching { client.call("pins.import", params) }
                .onFailure { err ->
                    DiagLog.warn(DiagTopic.App, "zeta-hub 导入置顶列表失败：${err.message}")
                }
                .isSuccess
        }
    }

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
        submitRpc("search", buildJsonObject { put("query", needle) }, trackWrite = false)
    }

    override fun clearSearch() = submitRpc("search.clear", trackWrite = false)

    override fun addProbed(token: String): Result<AddedHost> =
        callAddHost("add", buildJsonObject { put("token", token) })

    override fun addDirect(
        target: String,
        via: RemoteHost.Via,
        home: String,
        hostname: String?,
        hostKey: String?,
        key: String?,
        claude: String,
        agy: String,
        codex: String,
        system: String,
    ): Result<AddedHost> =
        callAddHost(
            "device.add",
            buildJsonObject {
                put("target", target)
                put("via", via.key)
                put("home", home)
                if (!hostname.isNullOrEmpty()) put("hostname", hostname)
                if (!hostKey.isNullOrEmpty()) put("host_key", hostKey)
                if (!key.isNullOrEmpty()) put("key", key)
                if (claude.isNotEmpty()) put("claude", claude)
                if (agy.isNotEmpty()) put("agy", agy)
                if (codex.isNotEmpty()) put("codex", codex)
                if (system.isNotEmpty()) put("system", system)
            },
        )

    override fun removeDevice(id: String) =
        submitRpc(
            "remove",
            buildJsonObject { put("id", id) },
            notifyOnError = true,
            resyncOnError = true,
        )

    override fun setConnected(id: String, connected: Boolean, onDone: (() -> Unit)?) =
        submitRpc(
            "connect",
            buildJsonObject {
                put("id", id)
                put("on", connected)
            },
            notifyOnError = true,
            resyncOnError = true,
            onDone = onDone,
        )

    override fun renameDevice(id: String, name: String) =
        submitRpc(
            "device.rename",
            buildJsonObject {
                put("id", id)
                put("name", name)
            },
            notifyOnError = true,
            resyncOnError = true,
        )

    override fun setDeviceCwd(id: String, path: String) =
        submitRpc(
            "device.setcwd",
            buildJsonObject {
                put("id", id)
                put("path", path)
            },
            notifyOnError = true,
            resyncOnError = true,
        )

    override fun setDeviceCwdSync(id: String, path: String): Boolean {
        val params = buildJsonObject {
            put("id", id)
            put("path", path)
        }
        return runSync(false, trackWrite = true) { client ->
            runCatching { client.call("device.setcwd", params) }
                .onFailure { err ->
                    DiagLog.warn(DiagTopic.App, "zeta-hub 同步工作目录失败（$id）：${err.message}")
                }
                .isSuccess
        }
    }

    override fun selectBackend(backend: String) =
        submitRpc("backend", buildJsonObject { put("id", backend) })

    override fun setDeviceVia(
        id: String,
        via: RemoteHost.Via,
        target: String,
        hostKey: String?,
        key: String?,
    ): Result<Unit> = runCatching {
        val client = ensureReadyClient() ?: throw HubException(Strings.sshNoResponse())
        client.call(
            "device.setvia",
            buildJsonObject {
                put("id", id)
                put("via", via.key)
                put("target", target)
                if (!hostKey.isNullOrEmpty()) put("host_key", hostKey)
                if (!key.isNullOrEmpty()) put("key", key)
            },
        )
    }
        .map {}

    override fun trustHostKey(id: String, hostKey: String) =
        submitRpc(
            "device.trust_hostkey",
            buildJsonObject {
                put("id", id)
                put("host_key", hostKey)
            },
            notifyOnError = true,
            resyncOnError = true,
        )

    override fun setDeviceKey(id: String, key: String?) =
        submitRpc(
            "device.setkey",
            buildJsonObject {
                put("id", id)
                put("key", key.orEmpty())
            },
            notifyOnError = true,
            resyncOnError = true,
        )

    override fun clearDeviceKey(keyId: String) =
        submitRpc(
            "device.clear_key",
            buildJsonObject { put("key", keyId) },
            notifyOnError = true,
            resyncOnError = true,
        )

    override fun checkDevice(id: String): DeviceCheckResult {
        val client = ensureReadyClient() ?: return DeviceCheckResult.Failed(Strings.sshNoResponse())
        val reply = runCatching {
            client
                .call(
                    "device.check",
                    buildJsonObject { put("id", id) },
                    timeoutMs = ZetaHubClient.PROBE_TIMEOUT_MS,
                )
                .jsonObject
        }
            .getOrElse {
                return DeviceCheckResult.Failed(it.message ?: Strings.coreNotConnected())
            }
        return HubDevicesDecoder.decodeDeviceCheck(reply)
    }

    override fun openDirPicker(
        id: String,
        mode: RemoteDirPickerMode,
        current: String,
    ): Result<RemoteDirPickerSnapshot> = runCatching {
        val client = ensureReadyClient() ?: throw HubException(Strings.sshNoResponse())
        val reply =
            client
                .call(
                    "dirpicker.open",
                    buildJsonObject {
                        put("id", id)
                        put("mode", mode.key)
                        if (current.isNotEmpty()) put("current", current)
                    },
                )
                .jsonObject
        HubDevicesDecoder.decodeDirPickerSnapshot(reply)
    }

    override fun goDirPicker(
        pickerId: String,
        action: String,
        path: String,
        name: String,
        input: String?,
    ): Result<RemoteDirPickerSnapshot> = runCatching {
        val client = ensureReadyClient() ?: throw HubException(Strings.sshNoResponse())
        val reply =
            client
                .call(
                    "dirpicker.go",
                    buildJsonObject {
                        put("picker_id", pickerId)
                        if (action.isNotEmpty()) put("action", action)
                        if (path.isNotEmpty()) put("path", path)
                        if (name.isNotEmpty()) put("name", name)
                        if (input != null) put("input", input)
                    },
                )
                .jsonObject
        HubDevicesDecoder.decodeDirPickerSnapshot(reply)
    }

    override fun confirmDirPicker(
        pickerId: String,
        input: String?,
    ): Result<RemoteDirPickerSnapshot> = runCatching {
        val client = ensureReadyClient() ?: throw HubException(Strings.sshNoResponse())
        val reply =
            client
                .call(
                    "dirpicker.confirm",
                    buildJsonObject {
                        put("picker_id", pickerId)
                        if (input != null) put("input", input)
                    },
                )
                .jsonObject
        HubDevicesDecoder.decodeDirPickerSnapshot(reply)
    }

    override fun closeDirPicker(pickerId: String) =
        submitRpc("dirpicker.close", buildJsonObject { put("picker_id", pickerId) })

    override fun checkDeviceCwd(id: String, path: String): Result<RemoteCwdCheck> = runCatching {
        val client = ensureReadyClient() ?: throw HubException(Strings.sshNoResponse())
        val reply =
            client
                .call(
                    "device.checkcwd",
                    buildJsonObject {
                        put("id", id)
                        put("path", path)
                    },
                )
                .jsonObject
        HubDevicesDecoder.decodeCwdCheck(reply)
    }

    override fun configHosts(): Result<List<String>> = runCatching {
        val client = ensureReadyClient() ?: throw HubException(Strings.sshNoResponse())
        client.call("local.config_hosts").jsonObject.stringList("hosts")
    }

    override fun ensureLocalHelper(): Result<String> = runCatching {
        val client = ensureReadyClient() ?: throw HubException(Strings.sshNoResponse())
        client.call("local.ensure_helper").jsonObject.str("path")
            ?: throw HubException("missing path in local.ensure_helper reply")
    }

    override fun ensureSynced(): Boolean = start()

    override fun close() {
        if (!closed.compareAndSet(false, true)) return
        binding.unbind()
        rpcExecutor.shutdownNow()
    }

    private fun callAddHost(method: String, params: JsonObject): Result<AddedHost> = runCatching {
        val client = ensureReadyClient() ?: throw HubException(Strings.sshNoResponse())
        val reply = client.call(method, params).jsonObject
        val devObj = reply["device"] as? JsonObject ?: throw HubException("missing device in reply")
        HubDevicesDecoder.decodeAddedHost(devObj)
            ?: throw HubException("invalid device in $method reply")
    }

    /** 会话列表、设备或置顶解不出来时照直抛出去：[ZetaHubClient] 派发时接住，记日志并请中枢整份重发。 */
    private fun onDelta(delta: HubDelta) {
        if (closed.get()) return
        postPatch(HubSessionDecoder.decodeDelta(delta))
    }

    private fun postPatch(patch: HubSessionPatch) {
        main.post { applyOnMain(patch) }
    }

    private fun applyOnMain(patch: HubSessionPatch) {
        if (closed.get()) return
        patch.devices?.let(hub::applyHubDevices)
        sessionList.applyHubPatch(patch)
        val failed = patch.failedMessage?.takeIf { it.isNotEmpty() }
        if (failed != null && hub.foreground) {
            hub.toast(failed, long = true)
        }
    }

    private fun submitRpc(
        method: String,
        params: JsonObject = JsonObject(emptyMap()),
        notifyOnError: Boolean = false,
        resyncOnError: Boolean = false,
        trackWrite: Boolean = true,
        onDone: (() -> Unit)? = null,
    ) {
        if (closed.get()) return
        if (trackWrite) pendingWrites.incrementAndGet()
        val submitted = runCatching {
            rpcExecutor.execute {
                try {
                    executeRpc(method, params, notifyOnError, resyncOnError, onDone)
                } finally {
                    if (trackWrite) pendingWrites.decrementAndGet()
                }
            }
        }
        if (submitted.isFailure && trackWrite) pendingWrites.decrementAndGet()
    }

    private fun <T> runSync(
        fallback: T,
        trackWrite: Boolean = false,
        block: (ZetaHubClient) -> T,
    ): T {
        if (closed.get()) return fallback
        if (trackWrite) pendingWrites.incrementAndGet()
        val future = runCatching {
            rpcExecutor.submit<T> {
                try {
                    if (closed.get()) return@submit fallback
                    val client = ensureReadyClient() ?: return@submit fallback
                    block(client)
                } finally {
                    if (trackWrite) pendingWrites.decrementAndGet()
                }
            }
        }
            .getOrElse {
                if (trackWrite) pendingWrites.decrementAndGet()
                return fallback
            }
        return runCatching { future.get() }
            .getOrElse {
                if (it is InterruptedException) Thread.currentThread().interrupt()
                fallback
            }
    }

    private fun executeRpc(
        method: String,
        params: JsonObject,
        notifyOnError: Boolean,
        resyncOnError: Boolean,
        onDone: (() -> Unit)?,
    ) {
        if (closed.get()) return
        val client = ensureReadyClient() ?: return
        runCatching { client.call(method, params) }
            .onSuccess { if (onDone != null) main.post { if (!closed.get()) onDone() } }
            .onFailure { err ->
                handleRpcFailure(client, method, err, notifyOnError, resyncOnError)
            }
    }

    private fun handleRpcFailure(
        client: ZetaHubClient,
        method: String,
        err: Throwable,
        notifyOnError: Boolean,
        resyncOnError: Boolean,
    ) {
        val detail = err.message ?: err.javaClass.simpleName
        DiagLog.warn(DiagTopic.App, "zeta-hub 调用 $method 失败：$detail")
        if (resyncOnError) client.requestSnapshot()
        if (!notifyOnError) return
        main.post {
            if (!closed.get() && hub.foreground) hub.toast(detail, long = true)
        }
    }

    private fun ensureReadyClient(): ZetaHubClient? =
        binding.obtainSynced(initialSynced, "sessions")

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
        val decoded = decodeSessionArray(state.optArray("sessions"))
        val sideObj = state["side"] as? JsonObject
        val side = decodeSide(sideObj)
        val problem = state.str("problem")?.takeIf { it.isNotEmpty() }
        return HubSessionPatch(
            full = true,
            devices = HubDevicesDecoder.decodeSnapshot(state),
            sessions = decoded.sessions,
            pinnedKeys = decoded.pinnedKeys,
            snippets = decoded.snippets,
            sessionActivities = decoded.activities,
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
        val decoded = if (hasSessions) decodeSessionArray(raw.optArray("sessions")) else null
        val hasProblem = "problem" in raw && raw["problem"] !is JsonNull
        val problem = if (hasProblem) raw.str("problem")?.takeIf { it.isNotEmpty() } else null
        val hasSide = "side" in raw && raw["side"] is JsonObject
        val side = if (hasSide) decodeSide(raw["side"] as? JsonObject) else null
        return HubSessionPatch(
            full = false,
            devices = HubDevicesDecoder.decodeDelta(delta),
            sessions = decoded?.sessions,
            pinnedKeys = decoded?.pinnedKeys,
            snippets = decoded?.snippets,
            sessionActivities = decoded?.activities,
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
    )

    private class DecodedSide(
        val sort: SessionSort,
        val searching: Boolean,
        val searchProgress: SessionSearchProgress,
        val backgroundActivities: Map<String, Map<String, SessionActivity>>,
        val failed: String?,
    )

    private fun decodeSessionArray(array: JsonArray?): DecodedSessions {
        val sessions = ArrayList<SessionSummary>(array?.size ?: 0)
        val pinnedKeys = LinkedHashSet<String>()
        val snippets = LinkedHashMap<String, String>()
        val activities = LinkedHashMap<String, MutableMap<String, SessionActivity>>()
        for (element in array.orEmpty()) {
            val obj = element as? JsonObject ?: continue
            val summary = decodeSession(obj) ?: continue
            sessions += summary
            if (summary.pinned) pinnedKeys += summary.pinKey
            obj.str("snippet")?.takeIf { it.isNotEmpty() }?.let { snippets[summary.id] = it }
            recordSessionActivity(obj, summary, activities)
        }
        return DecodedSessions(sessions, pinnedKeys, snippets, activities)
    }

    private fun decodeSession(obj: JsonObject): SessionSummary? {
        val id = obj.str("id")?.takeIf { it.isNotEmpty() } ?: return null
        val backend = obj.str("backend")?.takeIf { it.isNotEmpty() } ?: return null
        val cwd = obj.str("cwd")?.takeIf { it.isNotEmpty() } ?: obj.str("place").orEmpty()
        return SessionSummary(
            id = id,
            file = obj.str("file").orEmpty(),
            cwd = cwd,
            title = obj.str("title").orEmpty(),
            preview = obj.str("preview").orEmpty(),
            previewCode = obj.str("preview_code").orEmpty(),
            updated = obj.long("updated") ?: 0L,
            external = obj.flag("external"),
            archived = obj.flag("archived"),
            backend = backend,
            live = !obj.flag("ended"),
            harness = Harnesses.normalize(obj.str("harness")),
            pinned = obj.flag("pinned"),
            today = obj.flag("today"),
            sessionLink = obj.str("session_link").orEmpty(),
        )
    }

    private fun recordSessionActivity(
        obj: JsonObject,
        summary: SessionSummary,
        activities: MutableMap<String, MutableMap<String, SessionActivity>>,
    ) {
        val act = decodeActivity(obj.str("activity").orEmpty()) ?: return
        val tasks = obj.int("tasks") ?: 0
        activities.getOrPut(summary.backend) { LinkedHashMap() }[summary.id] =
            SessionActivity(activity = act, tasks = tasks)
    }

    private fun decodeSide(obj: JsonObject?): DecodedSide {
        val sort = SessionSort.of(obj?.str("sort"))
        val searching = obj?.flag("searching") == true
        val progress = decodeSearchProgress(obj?.str("search"))
        val background = decodeBackground(obj?.get("background") as? JsonArray)
        val failed = obj?.str("failed")?.takeIf { it.isNotEmpty() }
        return DecodedSide(sort, searching, progress, background, failed)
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
