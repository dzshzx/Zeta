package com.dzshzx.zeta.core.hub

import com.dzshzx.zeta.core.ActionConfirm
import com.dzshzx.zeta.core.DeviceSettingsStore
import com.dzshzx.zeta.core.SessionList
import com.dzshzx.zeta.core.SessionSummary
import com.dzshzx.zeta.core.diag.DiagLog
import com.dzshzx.zeta.core.diag.DiagTopic
import com.dzshzx.zeta.core.hub.ZetaHubProtocol.flag
import com.dzshzx.zeta.core.hub.wire.DeviceReplyWire
import com.dzshzx.zeta.core.hub.wire.DirPickerCloseParamsWire
import com.dzshzx.zeta.core.hub.wire.DirPickerConfirmParamsWire
import com.dzshzx.zeta.core.hub.wire.DirPickerGoParamsWire
import com.dzshzx.zeta.core.hub.wire.DirPickerOpenParamsWire
import com.dzshzx.zeta.core.hub.wire.DirPickerSetParamsWire
import com.dzshzx.zeta.core.hub.wire.HubWireJson
import com.dzshzx.zeta.core.hub.wire.PinsImportParamsWire
import com.dzshzx.zeta.core.hub.wire.PinsListReplyWire
import com.dzshzx.zeta.core.hub.wire.SessionArchiveParamsWire
import com.dzshzx.zeta.core.hub.wire.SessionBatchParamsWire
import com.dzshzx.zeta.core.hub.wire.SessionLookupAnyParamsWire
import com.dzshzx.zeta.core.hub.wire.SessionLookupAnyReplyWire
import com.dzshzx.zeta.core.hub.wire.SessionLookupParamsWire
import com.dzshzx.zeta.core.hub.wire.SessionLookupReplyWire
import com.dzshzx.zeta.core.hub.wire.SessionMoveParamsWire
import com.dzshzx.zeta.core.hub.wire.SessionRefWire
import com.dzshzx.zeta.core.hub.wire.SessionRenameParamsWire
import com.dzshzx.zeta.i18n.Strings
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.put

/** 合并进统一 [HubBridge] 的会话列表与设备操作子模块：共享 [HubBridgeRuntime] 的单一有序控制队列，不再单独持线程与监听绑定。 */
class HubSessionOps
internal constructor(
    private val deviceSettings: DeviceSettingsStore?,
    private val sessionList: SessionList?,
    private val isForeground: () -> Boolean,
    private val toast: (String, Boolean) -> Unit,
    private val runtime: HubBridgeRuntime,
    private val isWatchingLive: () -> Boolean,
) {

    fun start(): Boolean {
        if (runtime.closed.get()) return false
        return runtime.ensureReadyClient("sessions") != null
    }

    /** 解码会话/设备补丁并在主线程投射；格式错误时原样抛出以便传输层触发全量重同步。 */
    internal fun decodeDelta(delta: HubDelta): HubSessionPatch =
        HubSessionDecoder.decodeDelta(delta)

    internal fun applyOnMain(patch: HubSessionPatch) {
        if (runtime.closed.get()) return
        patch.devices?.let { deviceSettings?.applyHubDevices(it) }
        sessionList?.applyHubPatch(patch)
        val failed = patch.failedMessage?.takeIf { it.isNotEmpty() }
        if (failed != null && isForeground()) {
            toast(failed, true)
        }
    }

    fun refresh() = submitRpc("refresh")

    @Volatile private var silentState: Boolean? = null
    @Volatile private var graceState: Boolean = false

    fun setAway(away: Boolean) =
        sendPresence(
            away = away,
            silent = silentState,
            grace = graceState,
            startIfStopped = !away && silentState != true,
        )

    internal fun cachePresence(silent: Boolean, grace: Boolean) {
        silentState = silent
        graceState = grace
    }

    fun setPresence(
        away: Boolean,
        silent: Boolean,
        grace: Boolean = false,
        startIfStopped: Boolean = !away && !silent,
    ) {
        silentState = silent
        graceState = grace
        sendPresence(away = away, silent = silent, grace = grace, startIfStopped = startIfStopped)
    }

    private fun sendPresence(
        away: Boolean,
        silent: Boolean?,
        grace: Boolean,
        startIfStopped: Boolean,
    ) {
        if (runtime.closed.get()) return
        runtime.executeOnControl {
            if (runtime.closed.get()) return@executeOnControl
            val client =
                if (startIfStopped) runtime.ensureReadyClient("sessions")
                else runtime.binding.running
            if (client == null) return@executeOnControl
            val watching = isWatchingLive()
            val currentSilent = silent ?: silentState
            runCatching {
                client.setAway(
                    away = away,
                    watching = watching,
                    silent = currentSilent,
                    grace = grace,
                )
            }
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

    fun listOnly(backend: String) = submitRpc("list", buildJsonObject { put("id", backend) })

    fun listAll() = submitRpc("list", buildJsonObject { put("id", "") })

    fun move(
        session: SessionRef,
        target: SessionRef?,
        targetPinned: Boolean,
        below: Boolean,
    ) {
        if (runtime.closed.get()) return
        val params =
            HubWireJson.encodeObject(
                SessionMoveParamsWire.serializer(),
                SessionMoveParamsWire(
                    backend = session.backend,
                    id = session.id,
                    target = target?.let { SessionRefWire(it.backend, it.id) },
                    targetPinned = targetPinned,
                    below = below,
                ),
            )
        runtime.executeOnControl {
            if (runtime.closed.get()) return@executeOnControl
            val client = runtime.ensureReadyClient("sessions") ?: return@executeOnControl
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
        }
    }

    fun togglePin(backend: String, id: String) =
        submitRpc(
            "pin",
            buildJsonObject {
                put("backend", backend)
                put("id", id)
            },
            notifyOnError = true,
            resyncOnError = true,
        )

    fun listPins(): Set<String>? =
        runtime.runSyncOnControl(null) { client ->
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

    fun importPins(pins: Collection<String>): Boolean {
        val params =
            HubWireJson.encodeObject(
                PinsImportParamsWire.serializer(),
                PinsImportParamsWire(pins.toList()),
            )
        return runtime.runSyncOnControl(false) { client ->
            runCatching { client.call("pins.import", params) }
                .onFailure { err ->
                    DiagLog.warn(DiagTopic.App, "zeta-hub 导入置顶列表失败：${err.message}")
                }
                .isSuccess
        }
    }

    fun rename(backend: String, id: String, title: String) =
        submitRpc(
            "rename",
            HubWireJson.encodeObject(
                SessionRenameParamsWire.serializer(),
                SessionRenameParamsWire(backend, id, title),
            ),
            notifyOnError = true,
        )

    fun archive(
        sessions: List<SessionRef>,
        archived: Boolean,
        confirmed: Boolean = false,
        onConfirm: (ActionConfirm) -> Unit = {},
        onDone: () -> Unit = {},
    ) {
        if (sessions.isEmpty()) return
        submitActionRpc(
            method = "archive",
            params =
                HubWireJson.encodeObject(
                    SessionArchiveParamsWire.serializer(),
                    SessionArchiveParamsWire(sessions.toWireRefs(), archived, confirmed),
                ),
            onConfirm = onConfirm,
            onDone = onDone,
        )
    }

    fun delete(sessions: List<SessionRef>) {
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

    fun end(
        sessions: List<SessionRef>,
        confirmed: Boolean = false,
        onConfirm: (ActionConfirm) -> Unit = {},
        onDone: () -> Unit = {},
    ) {
        if (sessions.isEmpty()) return
        submitActionRpc(
            method = "end",
            params =
                HubWireJson.encodeObject(
                    SessionBatchParamsWire.serializer(),
                    SessionBatchParamsWire(sessions.toWireRefs(), confirmed),
                ),
            onConfirm = onConfirm,
            onDone = onDone,
        )
    }

    fun search(query: String) {
        val needle = query.trim()
        if (needle.isEmpty()) {
            clearSearch()
            return
        }
        submitRpc("search", buildJsonObject { put("query", needle) })
    }

    fun clearSearch() = submitRpc("search.clear")

    fun markSeen(backend: String, id: String) =
        submitRpc(
            "session.seen",
            HubWireJson.encodeObject(SessionRefWire.serializer(), SessionRefWire(backend, id)),
            resyncOnError = true,
        )

    fun setReadingAtBottom(atBottom: Boolean) =
        submitRpc(
            "session.reading_bottom",
            buildJsonObject { put("at_bottom", atBottom) },
        )

    fun setWindowFocused(focused: Boolean) =
        submitRpc(
            "session.window_focused",
            buildJsonObject { put("focused", focused) },
        )

    fun addProbed(token: String): Result<AddedHost> =
        callAddHost("add", buildJsonObject { put("token", token) })

    fun removeDevice(id: String) =
        submitRpc(
            "remove",
            buildJsonObject { put("id", id) },
            notifyOnError = true,
            resyncOnError = true,
        )

    fun setConnected(id: String, connected: Boolean, onDone: (() -> Unit)? = null) =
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

    fun renameDevice(id: String, name: String) =
        submitRpc(
            "device.rename",
            buildJsonObject {
                put("id", id)
                put("name", name)
            },
            notifyOnError = true,
            resyncOnError = true,
        )

    fun setDeviceCwd(id: String, path: String) =
        submitRpc(
            "device.setcwd",
            buildJsonObject {
                put("id", id)
                put("path", path)
            },
            notifyOnError = true,
            resyncOnError = true,
        )

    fun selectBackend(backend: String) =
        submitRpc("backend", buildJsonObject { put("id", backend) })

    fun trustHostKey(id: String, hostKey: String) =
        submitRpc(
            "device.trust_hostkey",
            buildJsonObject {
                put("id", id)
                put("host_key", hostKey)
            },
            notifyOnError = true,
            resyncOnError = true,
        )

    fun setDeviceKey(id: String, key: String?) =
        submitRpc(
            "device.setkey",
            buildJsonObject {
                put("id", id)
                put("key", key.orEmpty())
            },
            notifyOnError = true,
            resyncOnError = true,
        )

    fun clearDeviceKey(keyId: String) =
        submitRpc(
            "device.clear_key",
            buildJsonObject { put("key", keyId) },
            notifyOnError = true,
            resyncOnError = true,
        )

    /** 在指定主机 [backend] 上经中枢按会话 id 批量查找投影概要（`sessions.lookup`）。失败返回 null，未命中返回空列表。耗时，别在主线程调用。 */
    fun lookup(backend: String, ids: Collection<String>): List<SessionSummary>? {
        if (backend.isEmpty()) return null
        val clean = ids.asSequence().filter { it.isNotEmpty() }.distinct().toList()
        if (clean.isEmpty()) return emptyList()
        val client = runtime.ensureReadyClient("sessions") ?: return null
        return runCatching {
            val reply =
                HubWireJson.decode(
                    SessionLookupReplyWire.serializer(),
                    client
                        .call(
                            "sessions.lookup",
                            HubWireJson.encodeObject(
                                SessionLookupParamsWire.serializer(),
                                SessionLookupParamsWire(backend = backend, ids = clean),
                            ),
                        )
                        .jsonObject,
                    "sessions.lookup",
                )
            reply.sessions.mapNotNull(HubSessionDecoder::toSessionSummary)
        }
            .getOrNull()
    }

    /** 跨全部已启用远程主机并行按会话 id 查找概要（`sessions.lookup_any`），任一命中即中断其余慢连。耗时，别在主线程调用。 */
    fun lookupAny(id: String, preferredBackend: String = ""): SessionSummary? {
        if (id.isEmpty()) return null
        val client = runtime.ensureReadyClient("sessions") ?: return null
        return runCatching {
            val reply =
                HubWireJson.decode(
                    SessionLookupAnyReplyWire.serializer(),
                    client
                        .call(
                            "sessions.lookup_any",
                            HubWireJson.encodeObject(
                                SessionLookupAnyParamsWire.serializer(),
                                SessionLookupAnyParamsWire(
                                    id = id,
                                    preferredBackend = preferredBackend,
                                ),
                            ),
                        )
                        .jsonObject,
                    "sessions.lookup_any",
                )
            if (reply.found) reply.session?.let(HubSessionDecoder::toSessionSummary) else null
        }
            .getOrNull()
    }

    fun checkDevice(id: String): DeviceCheckResult {
        val client =
            runtime.ensureReadyClient("sessions")
                ?: return DeviceCheckResult.Failed(Strings.sshNoResponse())
        return runCatching {
            val reply =
                client
                    .call(
                        "device.check",
                        buildJsonObject { put("id", id) },
                        timeoutMs = ZetaHubClient.PROBE_TIMEOUT_MS,
                    )
                    .jsonObject
            HubDevicesDecoder.decodeDeviceCheck(reply)
        }
            .getOrElse { DeviceCheckResult.Failed(it.message ?: Strings.coreNotConnected()) }
    }

    private fun callDirPicker(
        method: String,
        params: JsonObject,
    ): Result<RemoteDirPickerSnapshot> = runCatching {
        val client =
            runtime.ensureReadyClient("sessions") ?: throw HubException(Strings.sshNoResponse())
        HubDevicesDecoder.decodeDirPickerSnapshot(client.call(method, params).jsonObject)
    }

    fun openDirPicker(
        id: String,
        mode: RemoteDirPickerMode,
        current: String = "",
    ): Result<RemoteDirPickerSnapshot> =
        callDirPicker(
            "dirpicker.open",
            HubWireJson.encodeObject(
                DirPickerOpenParamsWire.serializer(),
                DirPickerOpenParamsWire(id = id, mode = mode.key, current = current),
            ),
        )

    fun goDirPicker(
        pickerId: String,
        action: String = "",
        path: String = "",
        name: String = "",
        input: String? = null,
    ): Result<RemoteDirPickerSnapshot> =
        callDirPicker(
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

    fun setDirPicker(
        pickerId: String,
        input: String? = null,
        showHidden: Boolean? = null,
    ): Result<RemoteDirPickerSnapshot> =
        callDirPicker(
            "dirpicker.set",
            HubWireJson.encodeObject(
                DirPickerSetParamsWire.serializer(),
                DirPickerSetParamsWire(
                    pickerId = pickerId,
                    input = input,
                    showHidden = showHidden,
                ),
            ),
        )

    fun confirmDirPicker(
        pickerId: String,
        input: String? = null,
    ): Result<RemoteDirPickerSnapshot> =
        callDirPicker(
            "dirpicker.confirm",
            HubWireJson.encodeObject(
                DirPickerConfirmParamsWire.serializer(),
                DirPickerConfirmParamsWire(pickerId = pickerId, input = input),
            ),
        )

    fun closeDirPicker(pickerId: String) =
        submitRpc(
            "dirpicker.close",
            HubWireJson.encodeObject(
                DirPickerCloseParamsWire.serializer(),
                DirPickerCloseParamsWire(pickerId),
            ),
        )

    private fun callAddHost(method: String, params: JsonObject): Result<AddedHost> = runCatching {
        val client =
            runtime.ensureReadyClient("sessions") ?: throw HubException(Strings.sshNoResponse())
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

    private fun submitActionRpc(
        method: String,
        params: JsonObject,
        onConfirm: (ActionConfirm) -> Unit,
        onDone: () -> Unit,
    ) =
        submitRpcResult(
            method = method,
            params = params,
            notifyOnError = true,
            parse = HubChatDecoder::decodeActionConfirm,
        ) { confirm ->
            if (confirm != null) onConfirm(confirm) else onDone()
        }

    private fun submitRpc(
        method: String,
        params: JsonObject = JsonObject(emptyMap()),
        notifyOnError: Boolean = false,
        resyncOnError: Boolean = false,
        onDone: (() -> Unit)? = null,
    ) =
        submitRpcResult(
            method = method,
            params = params,
            notifyOnError = notifyOnError,
            resyncOnError = resyncOnError,
            parse = {},
            onResult = onDone?.let { cb -> { cb() } },
        )

    private fun <T> submitRpcResult(
        method: String,
        params: JsonObject = JsonObject(emptyMap()),
        notifyOnError: Boolean = false,
        resyncOnError: Boolean = false,
        parse: (JsonElement) -> T,
        onResult: ((T) -> Unit)? = null,
    ) {
        if (runtime.closed.get()) return
        runtime.executeOnControl {
            if (runtime.closed.get()) return@executeOnControl
            val client = runtime.ensureReadyClient("sessions") ?: return@executeOnControl
            runCatching { parse(client.call(method, params)) }
                .onSuccess { value ->
                    if (onResult != null) {
                        runtime.main.post {
                            if (!runtime.closed.get()) onResult(value)
                        }
                    }
                }
                .onFailure { err ->
                    handleRpcFailure(client, method, err, notifyOnError, resyncOnError)
                }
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
        runtime.main.post {
            if (!runtime.closed.get() && isForeground()) toast(detail, true)
        }
    }

    private fun List<SessionRef>.toWireRefs(): List<SessionRefWire> = map {
        SessionRefWire(it.backend, it.id)
    }
}
