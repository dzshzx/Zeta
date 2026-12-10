package com.dzshzx.zeta.core.hub

import com.dzshzx.zeta.core.diag.HubExit
import com.dzshzx.zeta.core.hub.wire.HubWireJson
import com.dzshzx.zeta.core.hub.wire.StateDeltaWire
import com.dzshzx.zeta.core.hub.wire.StateWire
import java.util.concurrent.CompletableFuture
import java.util.concurrent.ConcurrentHashMap
import java.util.concurrent.CopyOnWriteArrayList
import java.util.concurrent.CountDownLatch
import java.util.concurrent.LinkedBlockingQueue
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicBoolean
import java.util.concurrent.atomic.AtomicInteger
import java.util.concurrent.atomic.AtomicLong
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

/**
 * [HubTransport] 的纯 JVM 内存测试适配器：不启动真实 `zeta-hub` 子进程， 支持注册 RPC
 * 处理器、记录请求序列、模拟启动失败、确定性推送增量/事件及全量快照重同步， 让上层桥接与业务单元测试直接穿过真实 `@Serializable` 解码与状态投影路径。
 */
internal class InMemoryHubTransport(
    private val syntheticPid: Long = 10_001L,
    initialSeq: Long = 1L,
) : HubTransport {
    /** 记录一次经 [call] 或 [callAsync] 发出的中枢 RPC 请求。 */
    data class RecordedCall(
        val method: String,
        val params: JsonObject,
        val timeoutMs: Long,
    )

    private val lifecycleLock = Any()
    private val running = AtomicBoolean(false)
    private val closed = AtomicBoolean(false)
    private val initialSnapshotRequested = AtomicBoolean(false)
    private val seq = AtomicLong(initialSeq)
    private val snapshotCount = AtomicInteger(0)

    @Volatile private var startFailure: Pair<HubExit, Int>? = null
    @Volatile private var startedHold: StartedHold? = null
    @Volatile private var startErrorMessage: String? = null
    @Volatile private var snapshotProvider: () -> HubDelta = ::defaultSnapshotDelta
    @Volatile private var defaultHandler: (String, JsonObject) -> JsonElement = { _, _ -> OK_REPLY }

    private val handlers = ConcurrentHashMap<String, (JsonObject) -> JsonElement>()
    private val coreHandlers = ConcurrentHashMap<String, (JsonObject) -> JsonElement?>()
    private val calls = CopyOnWriteArrayList<RecordedCall>()
    private val callQueue = LinkedBlockingQueue<RecordedCall>()
    private val convSeq = AtomicInteger(0)
    private val observers = CopyOnWriteArrayList<HubTransport.LifecycleObserver>()
    private val deltaListeners = CopyOnWriteArrayList<(HubDelta) -> Unit>()
    private val eventListeners = CopyOnWriteArrayList<(HubEvent) -> Unit>()

    override val stateSeq: Long
        get() = seq.get()

    override val isRunning: Boolean
        get() = running.get() && !closed.get()

    override fun currentPid(): Long? = if (isRunning) syntheticPid else null

    /** 已记录的全部 RPC 请求（按发起顺序）。 */
    val recordedCalls: List<RecordedCall>
        get() = calls.toList()

    /** 累计触发 [requestSnapshot]（含首次快照与错误重同步）的次数。 */
    val snapshotRequests: Int
        get() = snapshotCount.get()

    /** 按方法名筛选已记录的 RPC 请求。 */
    fun calls(method: String): List<RecordedCall> = calls.filter { it.method == method }

    /** 返回最近一次指定方法的请求；未调用过时为 null。 */
    fun lastCall(method: String): RecordedCall? = calls.lastOrNull { it.method == method }

    /** 清空已记录的请求历史。 */
    fun clearCalls() {
        calls.clear()
        callQueue.clear()
    }

    /** 分配一个单调递增的新状态序号，供测试推送增量使用。 */
    fun nextSeq(): Long = seq.incrementAndGet()

    /** 阻塞等待下一条指定 [method] 的 RPC 请求（跳过期间其他方法），超时抛 [AssertionError]。 */
    fun awaitCall(method: String, timeoutMs: Long = 5_000L): RecordedCall {
        val deadline = System.currentTimeMillis() + timeoutMs
        while (true) {
            val left = deadline - System.currentTimeMillis()
            if (left <= 0L) throw AssertionError("${timeoutMs}ms 内没有收到中枢调用 $method")
            val call = callQueue.poll(left, TimeUnit.MILLISECONDS) ?: continue
            if (call.method == method) return call
        }
    }

    /** 注册转发型 `core` RPC 处理器（按内层 `params.method` 分发，传给处理器的是 `params.params` 与完整外层参数）。 */
    fun onCore(
        coreMethod: String,
        handler: (params: JsonObject, envelope: JsonObject) -> JsonElement?,
    ): InMemoryHubTransport = apply {
        coreHandlers[coreMethod] = { envelope ->
            val inner = envelope["params"] as? JsonObject ?: JsonObject(emptyMap())
            handler(inner, envelope)
        }
        handlers.putIfAbsent("core") { envelope -> dispatchCore(envelope) }
    }

    /** 注册简化版 `core` RPC 处理器（仅按内层 `params` 处理）。 */
    fun onCore(coreMethod: String, handler: (JsonObject) -> JsonElement?): InMemoryHubTransport =
        onCore(coreMethod) { inner, _ -> handler(inner) }

    /** 按内层 `core` 方法名筛选已记录的 `core` 转发请求，返回内层 `params`。 */
    fun coreCalls(coreMethod: String): List<JsonObject> =
        calls("core")
            .filter { (it.params["method"] as? JsonPrimitive)?.content == coreMethod }
            .map { it.params["params"] as? JsonObject ?: JsonObject(emptyMap()) }

    /** 注册标准对话生命周期应答（`open`/`new`/`fork`/`bg.open_and_send` 返回递增 `conv_id`），便于集成测试穿过真实桥接。 */
    fun installDefaultConvHandlers(): InMemoryHubTransport = apply {
        onCall("open") { buildJsonObject { put("conv_id", "c${convSeq.incrementAndGet()}") } }
        onCall("new") { buildJsonObject { put("conv_id", "c${convSeq.incrementAndGet()}") } }
        onCall("fork") { buildJsonObject { put("conv_id", "c${convSeq.incrementAndGet()}") } }
        onCall("bg.open_and_send") { params ->
            val convId = "c${convSeq.incrementAndGet()}"
            val session =
                (params["session_id"] as? JsonPrimitive)?.content
                    ?: (params["session"] as? JsonPrimitive)?.content.orEmpty()
            val cwd = (params["cwd"] as? JsonPrimitive)?.content.orEmpty()
            val harness = (params["harness"] as? JsonPrimitive)?.content.orEmpty()
            buildJsonObject {
                put("conv_id", convId)
                put("key", "k-$convId")
                put("session_id", session)
                put("cwd", cwd)
                put("harness", harness)
                put("busy", true)
            }
        }
    }

    /** 构造并推送一条仅含对话集合变化的 `state.delta`，穿过真实 `@Serializable` 解码与投影管线。 */
    fun pushConversationsDelta(
        conversations: List<JsonObject>,
        foregroundConvId: String? = null,
        removedConvIds: List<String> = emptyList(),
        full: Boolean = false,
        devices: List<JsonObject>? = null,
        sessions: List<JsonObject>? = null,
        deltaSeq: Long = nextSeq(),
    ) {
        val raw =
            if (full) {
                buildFullConversationsDelta(
                    deltaSeq = deltaSeq,
                    conversations = conversations,
                    foregroundConvId = foregroundConvId,
                    devices = devices,
                    sessions = sessions,
                )
            } else {
                buildIncrementalConversationsDelta(
                    deltaSeq = deltaSeq,
                    conversations = conversations,
                    foregroundConvId = foregroundConvId,
                    removedConvIds = removedConvIds,
                    devices = devices,
                    sessions = sessions,
                )
            }
        pushDelta(raw)
    }

    private fun buildFullConversationsDelta(
        deltaSeq: Long,
        conversations: List<JsonObject>,
        foregroundConvId: String?,
        devices: List<JsonObject>?,
        sessions: List<JsonObject>?,
    ): JsonObject = buildJsonObject {
        put("seq", deltaSeq)
        put("base_seq", 0L)
        put("full", true)
        put(
            "state",
            buildJsonObject {
                put("seq", deltaSeq)
                foregroundConvId?.let { put("foreground_conv_id", it) }
                put("devices", JsonArray(devices.orEmpty()))
                put("sessions", JsonArray(sessions.orEmpty()))
                put("conversations", JsonArray(conversations))
            },
        )
    }

    private fun buildIncrementalConversationsDelta(
        deltaSeq: Long,
        conversations: List<JsonObject>,
        foregroundConvId: String?,
        removedConvIds: List<String>,
        devices: List<JsonObject>?,
        sessions: List<JsonObject>?,
    ): JsonObject = buildJsonObject {
        put("seq", deltaSeq)
        put("base_seq", deltaSeq - 1L)
        put("full", false)
        foregroundConvId?.let { put("foreground_conv_id", it) }
        devices?.let { put("devices", JsonArray(it)) }
        sessions?.let { put("sessions", JsonArray(it)) }
        if (conversations.isNotEmpty()) put("conversations", JsonArray(conversations))
        if (removedConvIds.isNotEmpty()) {
            put("removed_conv_ids", JsonArray(removedConvIds.map(::JsonPrimitive)))
        }
    }

    private fun dispatchCore(envelope: JsonObject): JsonElement {
        val coreMethod = (envelope["method"] as? JsonPrimitive)?.content.orEmpty()
        val handler = coreHandlers[coreMethod]
        return if (handler != null) handler(envelope) ?: JsonNull
        else defaultHandler("core", envelope)
    }

    /** 注册指定 [method] 的应答处理器。 */
    fun onCall(method: String, handler: (JsonObject) -> JsonElement): InMemoryHubTransport = apply {
        handlers[method] = handler
    }

    /** 让指定 [method] 抛出带 [error] 的 [HubException]。 */
    fun failCall(method: String, error: String): InMemoryHubTransport =
        onCall(method) { throw HubException(error) }

    /** 设置未命中显式处理器时的默认处理器。 */
    fun onCallDefault(handler: (String, JsonObject) -> JsonElement): InMemoryHubTransport = apply {
        defaultHandler = handler
    }

    /**
     * 模拟启动失败：调用 [start] / [call] 时通知 [HubTransport.LifecycleObserver.onStartFailed] 并抛
     * [HubException]。
     */
    fun failStart(
        exit: HubExit,
        failures: Int = 1,
        message: String = exit.reason,
    ): InMemoryHubTransport = apply {
        startFailure = exit to failures
        startErrorMessage = message.ifEmpty { "hub start failed" }
    }

    /** 清除启动失败模拟，恢复正常启动。 */
    fun clearStartFailure(): InMemoryHubTransport = apply {
        startFailure = null
        startErrorMessage = null
    }

    /** 配置全量快照提供者（在 [requestSnapshot] 与 [ensureInitialSnapshot] 时派发）。 */
    fun setSnapshot(state: JsonObject, snapshotSeq: Long = seq.get()): InMemoryHubTransport =
        apply {
            snapshotProvider = {
                val resolvedSeq = maxOf(snapshotSeq, seq.get())
                val raw = buildJsonObject {
                    put("seq", resolvedSeq)
                    put("base_seq", 0L)
                    put("full", true)
                    put("state", state)
                }
                ZetaHubProtocol.decodeDelta(raw)
            }
        }

    /** 用强类型 [StateWire] 配置全量快照。 */
    fun setSnapshot(state: StateWire): InMemoryHubTransport =
        setSnapshot(HubWireJson.encodeObject(StateWire.serializer(), state), state.seq)

    /** 自定义 [requestSnapshot] 行为（例如首轮失败、二轮成功）。 */
    fun setSnapshotProvider(provider: () -> HubDelta): InMemoryHubTransport = apply {
        snapshotProvider = provider
    }

    /** 模拟冷启动首份设备快照尚未就绪：[ready] 为假时返回非全量空增量，为真时返回空全量快照。 */
    fun setPendingSnapshot(ready: () -> Boolean = { false }): InMemoryHubTransport =
        setSnapshotProvider {
            val isReady = ready()
            ZetaHubProtocol.decodeDelta(
                buildJsonObject {
                    put("seq", if (isReady) 1L else 0L)
                    put("base_seq", 0L)
                    put("full", isReady)
                    if (isReady) put("state", buildJsonObject { put("seq", 1L) })
                },
            )
        }

    override fun start(): Long {
        if (closed.get()) throw HubException("zeta-hub is shut down")
        val newlyStarted =
            synchronized(lifecycleLock) {
                if (closed.get()) throw HubException("zeta-hub is shut down")
                if (running.get()) return syntheticPid
                val failure = startFailure
                if (failure != null) {
                    observers.forEach {
                        notifyQuietly { it.onStartFailed(failure.first, failure.second) }
                    }
                    throw HubException(startErrorMessage ?: "hub start failed")
                }
                initialSnapshotRequested.set(false)
                running.set(true)
                true
            }
        if (newlyStarted) {
            startedHold?.let { hold ->
                startedHold = null
                hold.reached.countDown()
                check(hold.release.await(60, TimeUnit.SECONDS)) { "启动回调的闸门 60 秒没放开" }
            }
            observers.forEach { notifyQuietly { it.onStarted(syntheticPid) } }
        }
        return syntheticPid
    }

    /** 启动回调闸门：[reached] 表示启动线程已标记运行中、停在通知 onStarted 之前；放开 [release] 后它才接着通知。 */
    class StartedHold {
        val reached = CountDownLatch(1)
        val release = CountDownLatch(1)
    }

    /**
     * 让下一次启动停在「已标记运行中、还没通知 onStarted」之间，摆出真实中枢客户端里的那个空档：启动线程在锁外才通知观察者， 别的线程这时调用 [start]
     * 直接返回，可能先拉到并解码首份快照。
     */
    fun holdStartedCallbacks(): StartedHold = StartedHold().also { startedHold = it }

    override fun call(
        method: String,
        params: JsonObject,
        timeoutMs: Long,
        onResult: ((JsonElement) -> Unit)?,
    ): JsonElement {
        start()
        val recorded = RecordedCall(method, params, timeoutMs)
        calls.add(recorded)
        callQueue.offer(recorded)
        val handler = handlers[method]
        val result = if (handler != null) handler(params) else defaultHandler(method, params)
        onResult?.invoke(result)
        return result
    }

    override fun callAsync(
        method: String,
        params: JsonObject,
        timeoutMs: Long,
    ): CompletableFuture<JsonElement> =
        try {
            CompletableFuture.completedFuture(call(method, params, timeoutMs))
        } catch (err: Throwable) {
            CompletableFuture<JsonElement>().apply { completeExceptionally(err) }
        }

    override fun requestSnapshot() {
        if (closed.get()) return
        snapshotCount.incrementAndGet()
        val delta = snapshotProvider()
        deliverDelta(delta)
    }

    override fun ensureInitialSnapshot() {
        start()
        if (!initialSnapshotRequested.compareAndSet(false, true)) return
        runCatching { requestSnapshot() }
            .onFailure {
                initialSnapshotRequested.set(false)
                throw it
            }
    }

    /** 主动向所有已注册监听者推送一条状态增量（更新 [stateSeq]；监听者抛错且非全量时触发 [requestSnapshot]）。 */
    fun pushDelta(delta: HubDelta) {
        if (closed.get()) return
        deliverDelta(delta)
    }

    /** 解码原始 JSON 增量并推送。 */
    fun pushDelta(raw: JsonObject) = pushDelta(ZetaHubProtocol.decodeDelta(raw))

    /** 编码强类型 [StateDeltaWire] 并推送。 */
    fun pushDelta(wire: StateDeltaWire) =
        pushDelta(HubWireJson.encodeObject(StateDeltaWire.serializer(), wire))

    /** 主动向所有已注册监听者推送一条结构化事件（按协议不推高 [stateSeq]）。 */
    fun pushEvent(event: HubEvent) {
        if (closed.get()) return
        eventListeners.forEach { notifyQuietly { it(event) } }
    }

    /** 解码原始事件 JSON 并推送。 */
    fun pushEvent(raw: JsonObject, eventSeq: Long = 0L) =
        pushEvent(ZetaHubProtocol.decodeEvent(raw, eventSeq))

    override fun addObserver(observer: HubTransport.LifecycleObserver) {
        observers.addIfAbsent(observer)
    }

    override fun removeObserver(observer: HubTransport.LifecycleObserver) {
        observers.remove(observer)
    }

    override fun addDeltaListener(listener: (HubDelta) -> Unit) {
        deltaListeners.addIfAbsent(listener)
    }

    override fun removeDeltaListener(listener: (HubDelta) -> Unit) {
        deltaListeners.remove(listener)
    }

    override fun addEventListener(listener: (HubEvent) -> Unit) {
        eventListeners.addIfAbsent(listener)
    }

    override fun removeEventListener(listener: (HubEvent) -> Unit) {
        eventListeners.remove(listener)
    }

    override fun shutdown() {
        if (!closed.compareAndSet(false, true)) return
        running.set(false)
    }

    private fun notifyQuietly(action: () -> Unit) {
        try {
            action()
        } catch (_: Throwable) {
            // 测试通知与 ZetaHubClient 一致，隔离单个监听者异常
        }
    }

    private fun deliverDelta(delta: HubDelta) {
        if (delta.seq > 0L) {
            seq.accumulateAndGet(delta.seq, ::maxOf)
        }
        val failed =
            deltaListeners.mapNotNull { runCatching { it(delta) }.exceptionOrNull() }.firstOrNull()
        if (failed != null && !delta.full) {
            requestSnapshot()
        }
    }

    private fun defaultSnapshotDelta(): HubDelta {
        val currentSeq = seq.get()
        val state =
            StateWire(
                seq = currentSeq,
                devices = emptyList(),
                sessions = emptyList(),
                conversations = emptyList(),
            )
        val raw = buildJsonObject {
            put("seq", currentSeq)
            put("base_seq", 0L)
            put("full", true)
            put("state", HubWireJson.encodeObject(StateWire.serializer(), state))
        }
        return ZetaHubProtocol.decodeDelta(raw)
    }

    companion object {
        val OK_REPLY: JsonObject = buildJsonObject { put("ok", true) }
    }
}
