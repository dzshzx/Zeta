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
import com.dzshzx.zeta.core.hub.wire.BackgroundChatWire
import com.dzshzx.zeta.core.hub.wire.DeviceAddParamsWire
import com.dzshzx.zeta.core.hub.wire.DeviceReplyWire
import com.dzshzx.zeta.core.hub.wire.DeviceSetViaParamsWire
import com.dzshzx.zeta.core.hub.wire.DirPickerCloseParamsWire
import com.dzshzx.zeta.core.hub.wire.DirPickerConfirmParamsWire
import com.dzshzx.zeta.core.hub.wire.DirPickerGoParamsWire
import com.dzshzx.zeta.core.hub.wire.DirPickerOpenParamsWire
import com.dzshzx.zeta.core.hub.wire.HubWireJson
import com.dzshzx.zeta.core.hub.wire.LocalConfigHostsReplyWire
import com.dzshzx.zeta.core.hub.wire.LocalEnsureHelperReplyWire
import com.dzshzx.zeta.core.hub.wire.PinsImportParamsWire
import com.dzshzx.zeta.core.hub.wire.PinsListReplyWire
import com.dzshzx.zeta.core.hub.wire.SessionArchiveParamsWire
import com.dzshzx.zeta.core.hub.wire.SessionBatchParamsWire
import com.dzshzx.zeta.core.hub.wire.SessionMoveParamsWire
import com.dzshzx.zeta.core.hub.wire.SessionRefWire
import com.dzshzx.zeta.core.hub.wire.SessionRenameParamsWire
import com.dzshzx.zeta.core.hub.wire.SessionWire
import com.dzshzx.zeta.core.hub.wire.SideWire
import com.dzshzx.zeta.core.hub.wire.StateDeltaWire
import com.dzshzx.zeta.core.hub.wire.StateWire
import com.dzshzx.zeta.i18n.Strings
import java.util.concurrent.ExecutorService
import java.util.concurrent.Executors
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicBoolean
import java.util.concurrent.atomic.AtomicInteger
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.put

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
    private val clientProvider: () -> HubTransport,
) : SessionHubBridge, DeviceHubBridge {
    private val main = MainHandler()
    private val rpcExecutor: ExecutorService = Executors.newSingleThreadExecutor { r ->
        Thread(r, "zeta-hub-sessions").apply { isDaemon = true }
    }

    private val initialSynced = AtomicBoolean(false)
    private val closed = AtomicBoolean(false)
    private val pendingWrites = AtomicInteger(0)

    private val childObserver =
        object : HubTransport.LifecycleObserver {
            override fun onStarted(pid: Long) {
                if (!closed.get() && !initialSynced.get()) {
                    runCatching { rpcExecutor.execute { ensureReadyClient() } }
                }
            }
        }

    private val binding = HubClientBinding(closed, clientProvider, childObserver, ::onDelta)

    /** 将监听挂到已创建的 [client] 上（幂等，不主动拉起子进程）。 */
    fun bindClient(client: HubTransport) = binding.bind(client)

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
        val params =
            HubWireJson.encodeObject(
                SessionMoveParamsWire.serializer(),
                SessionMoveParamsWire(
                    backend = session.backend,
                    id = session.id,
                    target = SessionRefWire(target.backend, target.id),
                    below = below,
                ),
            )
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
                val reply =
                    HubWireJson.decode(
                        PinsListReplyWire.serializer(),
                        client.call("pins.list").jsonObject,
                        "pins.list",
                    )
                reply.pins.orEmpty().toCollection(LinkedHashSet())
            }
                .onFailure { err ->
                    DiagLog.warn(DiagTopic.App, "zeta-hub 读取置顶列表失败：${err.message}")
                }
                .getOrNull()
        }

    override fun importPins(pins: Collection<String>): Boolean {
        val params =
            HubWireJson.encodeObject(
                PinsImportParamsWire.serializer(),
                PinsImportParamsWire(pins.toList()),
            )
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
            HubWireJson.encodeObject(
                SessionRenameParamsWire.serializer(),
                SessionRenameParamsWire(backend, id, title),
            ),
            notifyOnError = true,
        )

    override fun archive(sessions: List<SessionRef>, archived: Boolean) {
        if (sessions.isEmpty()) return
        submitRpc(
            "archive",
            HubWireJson.encodeObject(
                SessionArchiveParamsWire.serializer(),
                SessionArchiveParamsWire(sessions.toWireRefs(), archived),
            ),
            notifyOnError = true,
        )
    }

    override fun delete(sessions: List<SessionRef>) {
        if (sessions.isEmpty()) return
        submitRpc(
            "delete",
            HubWireJson.encodeObject(
                SessionBatchParamsWire.serializer(),
                SessionBatchParamsWire(sessions.toWireRefs()),
            ),
            notifyOnError = true,
        )
    }

    override fun end(sessions: List<SessionRef>) {
        if (sessions.isEmpty()) return
        submitRpc(
            "end",
            HubWireJson.encodeObject(
                SessionBatchParamsWire.serializer(),
                SessionBatchParamsWire(sessions.toWireRefs()),
            ),
            notifyOnError = true,
        )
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
            HubWireJson.encodeObject(
                DeviceAddParamsWire.serializer(),
                DeviceAddParamsWire(
                    target = target,
                    via = via.key,
                    home = home,
                    hostname = hostname?.ifEmpty { null },
                    hostKey = hostKey?.ifEmpty { null },
                    key = key?.ifEmpty { null },
                    claude = claude,
                    agy = agy,
                    codex = codex,
                    system = system,
                ),
            ),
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
            HubWireJson.encodeObject(
                DeviceSetViaParamsWire.serializer(),
                DeviceSetViaParamsWire(
                    id = id,
                    via = via.key,
                    target = target,
                    hostKey = hostKey?.ifEmpty { null },
                    key = key?.ifEmpty { null },
                ),
            ),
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
                    HubWireJson.encodeObject(
                        DirPickerOpenParamsWire.serializer(),
                        DirPickerOpenParamsWire(id = id, mode = mode.key, current = current),
                    ),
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
                    HubWireJson.encodeObject(
                        DirPickerGoParamsWire.serializer(),
                        DirPickerGoParamsWire(
                            pickerId = pickerId,
                            action = action,
                            path = path,
                            name = name,
                            input = input,
                        ),
                    ),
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
                    HubWireJson.encodeObject(
                        DirPickerConfirmParamsWire.serializer(),
                        DirPickerConfirmParamsWire(pickerId = pickerId, input = input),
                    ),
                )
                .jsonObject
        HubDevicesDecoder.decodeDirPickerSnapshot(reply)
    }

    override fun closeDirPicker(pickerId: String) =
        submitRpc(
            "dirpicker.close",
            HubWireJson.encodeObject(
                DirPickerCloseParamsWire.serializer(),
                DirPickerCloseParamsWire(pickerId),
            ),
        )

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
        val reply =
            HubWireJson.decode(
                LocalConfigHostsReplyWire.serializer(),
                client.call("local.config_hosts").jsonObject,
                "local.config_hosts",
            )
        reply.hosts.orEmpty()
    }

    override fun ensureLocalHelper(): Result<String> = runCatching {
        val client = ensureReadyClient() ?: throw HubException(Strings.sshNoResponse())
        val reply =
            HubWireJson.decode(
                LocalEnsureHelperReplyWire.serializer(),
                client.call("local.ensure_helper").jsonObject,
                "local.ensure_helper",
            )
        reply.path ?: throw HubException("missing path in local.ensure_helper reply")
    }

    override fun ensureSynced(): Boolean = start()

    override fun close() {
        if (!closed.compareAndSet(false, true)) return
        binding.unbind()
        rpcExecutor.shutdownNow()
    }

    private fun callAddHost(method: String, params: JsonObject): Result<AddedHost> = runCatching {
        val client = ensureReadyClient() ?: throw HubException(Strings.sshNoResponse())
        val reply =
            HubWireJson.decode(
                DeviceReplyWire.serializer(),
                client.call(method, params).jsonObject,
                method,
            )
        val device = reply.device ?: throw HubException("missing device in reply")
        HubDevicesDecoder.decodeAddedHost(device)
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
        block: (HubTransport) -> T,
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
        client: HubTransport,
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

    private fun ensureReadyClient(): HubTransport? = binding.obtainSynced(initialSynced, "sessions")

    private fun List<SessionRef>.toWireRefs(): List<SessionRefWire> = map {
        SessionRefWire(it.backend, it.id)
    }
}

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
