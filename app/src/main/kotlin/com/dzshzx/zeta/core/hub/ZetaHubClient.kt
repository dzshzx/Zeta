package com.dzshzx.zeta.core.hub

import android.os.Build
import androidx.annotation.VisibleForTesting
import com.dzshzx.zeta.core.RemoteHosts
import com.dzshzx.zeta.core.diag.DiagLevel
import com.dzshzx.zeta.core.diag.DiagLog
import com.dzshzx.zeta.core.diag.DiagTopic
import com.dzshzx.zeta.core.diag.HubExit
import com.dzshzx.zeta.core.diag.HubExitKind
import com.dzshzx.zeta.core.diag.HubExitLog
import com.dzshzx.zeta.core.diag.HubExits
import com.dzshzx.zeta.core.exitsWithin
import com.dzshzx.zeta.core.hub.wire.AwayParamsWire
import com.dzshzx.zeta.core.hub.wire.FetchHostKeyParamsWire
import com.dzshzx.zeta.core.hub.wire.HostKeyInfoWire
import com.dzshzx.zeta.core.hub.wire.HubWireJson
import com.dzshzx.zeta.core.hub.wire.ProbeParamsWire
import com.dzshzx.zeta.core.hub.wire.ProbeReplyWire
import com.dzshzx.zeta.core.hub.wire.StateDeltaParamsWire
import com.dzshzx.zeta.core.long
import com.dzshzx.zeta.core.ssh.ImportedKeyStore
import com.dzshzx.zeta.core.ssh.InvalidImportedKeyException
import com.dzshzx.zeta.core.ssh.KeyParseResult
import com.dzshzx.zeta.core.ssh.MemorySshKeyStore
import com.dzshzx.zeta.core.ssh.SshBridge
import com.dzshzx.zeta.core.ssh.SshKey
import com.dzshzx.zeta.core.str
import com.dzshzx.zeta.i18n.CoreStrings
import com.dzshzx.zeta.i18n.Strings
import java.io.BufferedReader
import java.io.File
import java.net.InetAddress
import java.util.PriorityQueue
import java.util.concurrent.CompletableFuture
import java.util.concurrent.CompletionException
import java.util.concurrent.ConcurrentHashMap
import java.util.concurrent.CopyOnWriteArrayList
import java.util.concurrent.CountDownLatch
import java.util.concurrent.ExecutionException
import java.util.concurrent.ExecutorService
import java.util.concurrent.Executors
import java.util.concurrent.RejectedExecutionException
import java.util.concurrent.TimeUnit
import java.util.concurrent.TimeoutException
import java.util.concurrent.atomic.AtomicBoolean
import java.util.concurrent.atomic.AtomicLong
import java.util.concurrent.atomic.AtomicReference
import kotlin.concurrent.thread
import kotlin.coroutines.resume
import kotlin.coroutines.resumeWithException
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.suspendCancellableCoroutine
import kotlinx.coroutines.withContext
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.intOrNull
import kotlinx.serialization.json.jsonObject

/**
 * Android 端管理 Go 共用中枢子进程 `zeta-hub` 的生命周期、JSON-line 请求应答、反向回调与增量状态同步。
 *
 * 协议对齐 `hub/androidbridge`：
 * - 第一次调用时拉起子进程：在 [helloTimeoutMs] 内等待首行 `hello`（记录 PID），随后发送最新 [initConfig] 完成 `init`。
 * - 反向回调接通 `public_key`、`sign`、`resolve`、`list_keys`、`imported_key`（绝不把私钥或口令写进日志）。
 * - 收到 `changed` / `event` 推送与显式快照请求后在独立单线程（`zeta-hub-push`）按统一 `seq` 顺序拉取状态与派发事件，跟踪最新 [stateSeq]。
 * - 一个应用进程里至多有一个就绪过的子进程，不自动重启。意外退出时先让在途请求失败，再记一条退出记录（[HubExitLog]：退出码或信号、已运行多久、标准错误末尾）。
 * - 就绪过的子进程意外退出：记录写入文件后结束应用进程（[exitApp]），由系统把应用重新拉起。起来不到 [stableUptimeMs] 就退出的另记一次连续启动失败；连续启动失败达到
 *   [MAX_START_FAILURES] 次时不再结束应用（防止拉起、再崩、再拉起的循环），交给
 *   [ChildObserver.onStartFailed]（界面报错），这个应用进程里之后的调用都以带原因的报错失败。
 * - 就绪之前就失败的（起不来、握手或 `init` 不成）：不结束应用，记一次连续启动失败并交给 [ChildObserver.onStartFailed]，下一次调用再试。
 * - 连续启动失败次数存在退出记录里，子进程稳定运行满 [stableUptimeMs] 后归零。
 * - 子进程由应用进程直接 `ProcessBuilder` 起，与应用同一个 uid，退出码经 `Process.exitValue()` 拿得到。
 */
class ZetaHubClient(
    ownKey: () -> SshKey,
    override val keyStore: ImportedKeyStore = MemorySshKeyStore(),
    private val initConfig: () -> HubInitConfig,
    private val helloTimeoutMs: Long = DEFAULT_HELLO_TIMEOUT_MS,
    private val initTimeoutMs: Long = DEFAULT_INIT_TIMEOUT_MS,
    private val resolver: (String) -> List<String> = ::defaultResolve,
    private val exitLog: HubExitLog = HubExitLog.shared,
    private val stableUptimeMs: Long = STABLE_UPTIME_MS,
    private val exitWaitMs: Long = EXIT_WAIT_MS,
    private val destroyWaitMs: Long = DESTROY_WAIT_MS,
    private val exitApp: (HubExit) -> Unit = { endAppProcess() },
    private val deltaThrottleMs: Long = DEFAULT_DELTA_THROTTLE_MS,
    private val program: () -> File,
) : SshBridge, HubTransport {
    /** 观察 `zeta-hub` 子进程启动成功与启动失败。 */
    interface ChildObserver : HubTransport.LifecycleObserver

    /** Zeta 自身 Keystore 密钥（首次需要时按需取，签名不出 Keystore）。 */
    override val key: SshKey by lazy(ownKey)

    private val stateLock = Any()
    private val startLock = Any()

    @Volatile private var child: Child? = null
    private val closed = AtomicBoolean(false)
    private val inReadLoop = ThreadLocal.withInitial { false }
    private val initialSnapshotRequested = AtomicBoolean(false)
    @Volatile private var initialSnapshotDelivered = false
    private val shutdownLatch = CountDownLatch(1)
    private val ids = AtomicLong(0L)

    private val pushLock = Object()
    private var syncedSeq: Long = 0L
    private var syncedCursor: String? = null
    private var latestChangedSeq: Long = 0L
    private var snapshotRequested: Boolean = false
    private var deltaStalled: Boolean = false
    private var pushScheduled: Boolean = false
    private var lastDeltaDeliveredNs: Long = 0L
    private var eventArrivalSeq: Long = 0L
    private val pendingEvents =
        PriorityQueue<QueuedEvent>(compareBy({ eventSortSeq(it.event.seq) }, { it.arrival }))

    /** 不可变终态故障记录，统一受 [stateLock] 保护。 */
    private data class TerminalFailure(
        val message: String,
        val code: String,
        val reported: Boolean,
    )

    private var terminalState: TerminalFailure? = null

    private val observers = CopyOnWriteArrayList<HubTransport.LifecycleObserver>()
    private val eventListeners = CopyOnWriteArrayList<(HubEvent) -> Unit>()
    private val deltaListeners = CopyOnWriteArrayList<(HubDelta) -> Unit>()

    private val callbackPool: ExecutorService = Executors.newCachedThreadPool { r ->
        Thread(r, "zeta-hub-cb").apply { isDaemon = true }
    }
    private val pushExecutor: ExecutorService = Executors.newSingleThreadExecutor { r ->
        Thread(r, "zeta-hub-push").apply { isDaemon = true }
    }

    /** 当前已同步到的最新状态序号。 */
    override val stateSeq: Long
        get() = synchronized(pushLock) { syncedSeq }

    /** 当前是否有存活子进程。 */
    override val isRunning: Boolean
        get() = currentChild() != null

    /** 当前存活子进程的 PID；未启动或已退出时为 null。 */
    override fun currentPid(): Long? = currentChild()?.pid?.takeIf { it > 0L }

    @VisibleForTesting
    internal fun pendingRequestCount(): Int = synchronized(stateLock) { child?.pendingCount() ?: 0 }

    override fun addObserver(observer: HubTransport.LifecycleObserver) {
        observers.addIfAbsent(observer)
    }

    override fun removeObserver(observer: HubTransport.LifecycleObserver) {
        observers.remove(observer)
    }

    override fun addEventListener(listener: (HubEvent) -> Unit) {
        eventListeners.addIfAbsent(listener)
    }

    override fun removeEventListener(listener: (HubEvent) -> Unit) {
        eventListeners.remove(listener)
    }

    override fun addDeltaListener(listener: (HubDelta) -> Unit) {
        deltaListeners.addIfAbsent(listener)
    }

    override fun removeDeltaListener(listener: (HubDelta) -> Unit) {
        deltaListeners.remove(listener)
    }

    /** 显式启动子进程并完成 `hello` + `init` 握手，返回子进程 PID。 */
    override fun start(): Long = ensureRunning().pid

    /**
     * 调用 `hub/mobile` 方法（经 `zeta-hub` `method:"call"`）。 若传入
     * [onResult]，会在读循环收到成功应答时、继续读取后续推送行之前同步回调（不可阻塞等待中枢）。
     */
    override fun call(
        method: String,
        params: JsonObject,
        timeoutMs: Long,
        onResult: ((JsonElement) -> Unit)?,
    ): JsonElement {
        val active = ensureRunning()
        val id = ids.incrementAndGet()
        val reply =
            active.request(id, ZetaHubProtocol.encodeCall(id, method, params), timeoutMs, onResult)
        return extractCallResult(reply)
    }

    override fun callAsync(
        method: String,
        params: JsonObject,
        timeoutMs: Long,
    ): CompletableFuture<JsonElement> {
        if (closed.get()) {
            return CompletableFuture.failedFuture(HubException("zeta-hub is shut down"))
        }
        terminalFailure()?.let {
            return CompletableFuture.failedFuture(it)
        }
        val active = currentChild()
        if (active != null) {
            return dispatchCallAsync(active, method, params, timeoutMs)
        }
        val result = CompletableFuture<JsonElement>()
        val activeRequest = AtomicReference<CompletableFuture<JsonElement>?>(null)
        result.whenComplete { _, _ ->
            if (result.isCancelled) {
                activeRequest.getAndSet(null)?.cancel(false)
            }
        }
        try {
            callbackPool.execute {
                try {
                    if (result.isCancelled) return@execute
                    val started = ensureRunning()
                    if (result.isCancelled) return@execute
                    val inner =
                        dispatchCallAsync(
                            started,
                            method,
                            params,
                            timeoutMs,
                            isCancelled = { result.isCancelled },
                        )
                    activeRequest.set(inner)
                    if (result.isCancelled) {
                        activeRequest.getAndSet(null)?.cancel(false)
                        return@execute
                    }
                    inner.whenComplete { value, err ->
                        activeRequest.compareAndSet(inner, null)
                        if (result.isCancelled) return@whenComplete
                        if (err == null) result.complete(value) else result.failOrCancel(err)
                    }
                } catch (err: Throwable) {
                    activeRequest.getAndSet(null)?.cancel(false)
                    if (!result.isCancelled) result.failOrCancel(err)
                }
            }
        } catch (err: RejectedExecutionException) {
            result.completeExceptionally(HubException("zeta-hub is shut down", err))
        }
        return result
    }

    private fun dispatchCallAsync(
        active: Child,
        method: String,
        params: JsonObject,
        timeoutMs: Long,
        isCancelled: () -> Boolean = { false },
    ): CompletableFuture<JsonElement> {
        val id = ids.incrementAndGet()
        return active.requestAsync(
            id,
            ZetaHubProtocol.encodeCall(id, method, params),
            timeoutMs,
            isCancelled,
            ::extractCallResult,
        )
    }

    private fun CompletableFuture<*>.failOrCancel(err: Throwable) {
        val cause = unwrapCompletionError(err)
        if (cause is CancellationException) {
            cancel(false)
        } else {
            completeExceptionally(cause)
        }
    }

    private suspend fun <T> CompletableFuture<T>.awaitCancellable(): T {
        if (isDone) {
            return try {
                get()
            } catch (err: ExecutionException) {
                throw unwrapCompletionError(err)
            }
        }
        return suspendCancellableCoroutine { cont ->
            cont.invokeOnCancellation { cancel(true) }
            whenComplete { value, err ->
                if (err == null) {
                    cont.resume(value)
                } else {
                    val cause = unwrapCompletionError(err)
                    if (cause is CancellationException) {
                        cont.cancel(cause)
                    } else {
                        cont.resumeWithException(cause)
                    }
                }
            }
        }
    }

    /** 请求在统一推送线程拉取一次整份快照，并与 `changed` / `event` 按序号串行。 */
    override fun requestSnapshot() {
        synchronized(pushLock) {
            snapshotRequested = true
            deltaStalled = false
            pushLock.notifyAll()
        }
        schedulePushDrain()
    }

    /**
     * 按当前子进程生命周期去重触发一次初始全量快照：首个调用者负责入队 `state.delta(since=0)`，共用监听器的其他 Bridge 不再重复并发拉取；
     * 若启动或首次拉取失败则回滚标记允许后续重试。
     */
    override fun ensureInitialSnapshot() {
        ensureRunning()
        if (!initialSnapshotRequested.compareAndSet(false, true)) return
        runCatching { requestSnapshot() }
            .onFailure {
                initialSnapshotRequested.set(false)
                throw it
            }
    }

    /** 通知中枢界面是否在后台、是否有后台观察者（悬浮胶囊）、屏幕是否息屏静默及是否处于锁屏宽限期。 */
    override fun setAway(away: Boolean, watching: Boolean, silent: Boolean?, grace: Boolean?) {
        call(
            "away",
            HubWireJson.encodeObject(
                AwayParamsWire.serializer(),
                AwayParamsWire(away, watching, silent, grace),
            ),
        )
    }

    /** 断开所有远程连接（例如网络切换时调用）；子进程未运行时跳过。 */
    override fun dropAll() = dropAll(DEFAULT_CONTROL_TIMEOUT_MS)

    fun dropAll(timeoutMs: Long) {
        val active = currentChild() ?: return
        val id = ids.incrementAndGet()
        runCatching {
            active.request(id, ZetaHubProtocol.encodeSimple(id, "drop_all"), timeoutMs)
        }
    }

    /** 清除子进程缓存的导入私钥并断开相关连接；子进程未运行时跳过。 */
    override fun dropKey(keyId: String) = dropKey(keyId, DEFAULT_CONTROL_TIMEOUT_MS)

    fun dropKey(keyId: String, timeoutMs: Long) {
        if (keyId.isEmpty()) return
        val active = currentChild() ?: return
        val id = ids.incrementAndGet()
        runCatching {
            active.request(id, ZetaHubProtocol.encodeDropKey(id, keyId), timeoutMs)
        }
    }

    /** 通知运行中的 `zeta-hub` 更新界面语言并重新向已连接核心上报 `core.client`；子进程未运行时跳过。 */
    fun setLang(lang: String, timeoutMs: Long = DEFAULT_CONTROL_TIMEOUT_MS) {
        val active = currentChild() ?: return
        val id = ids.incrementAndGet()
        runCatching {
            active.request(id, ZetaHubProtocol.encodeSetLang(id, lang), timeoutMs)
        }
    }

    override suspend fun fetchHostKey(target: String): RemoteHosts.HostKeyFetch {
        currentCoroutineContext().ensureActive()
        val params =
            HubWireJson.encodeObject(
                FetchHostKeyParamsWire.serializer(),
                FetchHostKeyParamsWire(target = target),
            )
        val reply =
            try {
                withContext(Dispatchers.IO) {
                    val raw =
                        callAsync("hostkey.fetch", params, timeoutMs = FETCH_HOST_KEY_TIMEOUT_MS)
                            .awaitCancellable()
                            .jsonObject
                    HubWireJson.decode(HostKeyInfoWire.serializer(), raw, "hostkey.fetch")
                }
            } catch (err: CancellationException) {
                throw err
            } catch (err: Throwable) {
                return RemoteHosts.HostKeyFetch.Failed(err.message ?: Strings.coreNotConnected())
            }
        if (reply.hostKey.isBlank() || reply.fingerprint.isBlank()) {
            return RemoteHosts.HostKeyFetch.Failed(Strings.setupRemoteFingerprintMismatch())
        }
        val algorithm =
            reply.algorithm.ifBlank {
                RemoteHosts.decodeKey(reply.hostKey)?.let(SshKey::hostKeyType).orEmpty()
            }
        return RemoteHosts.HostKeyFetch.Ok(
            RemoteHosts.HostKeyInfo(
                target = reply.target.ifBlank { target },
                hostKey = reply.hostKey,
                fingerprint = reply.fingerprint,
                algorithm = algorithm,
            ),
        )
    }

    override fun probe(
        target: String,
        expectedHostKey: String,
        key: String?,
    ): RemoteHosts.Probe {
        val expected = expectedHostKey.trim()
        if (expected.isEmpty()) {
            return RemoteHosts.Probe.Failed(Strings.setupRemoteFingerprintMismatch())
        }
        val params =
            HubWireJson.encodeObject(
                ProbeParamsWire.serializer(),
                ProbeParamsWire(
                    target = target,
                    expected = expected,
                    key = key?.ifEmpty { null },
                ),
            )
        val reply = runCatching {
            val raw = call("probe", params, timeoutMs = PROBE_TIMEOUT_MS).jsonObject
            HubWireJson.decode(ProbeReplyWire.serializer(), raw, "probe")
        }
            .getOrElse {
                return RemoteHosts.Probe.Failed(it.message ?: Strings.coreNotConnected())
            }
        if (reply.hostKeyChanged) return RemoteHosts.Probe.HostKeyChanged(reply.hostKey)
        return RemoteHosts.Probe.Ok(token = reply.token, summary = reply.summary)
    }

    /** 校验并解开导入的 SSH 私钥（支持口令），绝不把私钥或口令写进日志。 */
    override fun parseKey(keyText: String, passphrase: String): KeyParseResult =
        parseKey(keyText, passphrase, DEFAULT_CONTROL_TIMEOUT_MS)

    fun parseKey(
        keyText: String,
        passphrase: String = "",
        timeoutMs: Long = DEFAULT_CONTROL_TIMEOUT_MS,
    ): KeyParseResult {
        val active = runCatching {
            ensureRunning()
        }
            .getOrElse {
                return KeyParseResult.Failed(it.message ?: Strings.sshNoResponse())
            }
        val id = ids.incrementAndGet()
        val answer = runCatching {
            active.request(
                id,
                ZetaHubProtocol.encodeParseKey(id, keyText, passphrase),
                timeoutMs,
            )
        }
            .getOrElse {
                return KeyParseResult.Failed(it.message ?: Strings.sshNoResponse())
            }
        return ZetaHubProtocol.decodeParseKey(answer)
    }

    /** 优雅关闭 `zeta-hub`：发送 `shutdown` 并等待进程退出，彻底清理资源。这样结束的不算意外退出，不记退出记录。 */
    override fun shutdown() {
        if (!closed.compareAndSet(false, true)) return
        shutdownLatch.countDown()
        synchronized(pushLock) { pushLock.notifyAll() }
        val existing = synchronized(stateLock) { child.also { child = null } }
        existing?.stopGracefully()
        callbackPool.shutdownNow()
        pushExecutor.shutdownNow()
    }

    private fun currentChild(): Child? =
        synchronized(stateLock) {
            if (terminalState != null) null else child?.takeIf { it.alive && it.ready }
        }

    private fun terminalFailure(): HubException? =
        synchronized(stateLock) {
            terminalState?.let { HubException(it.message, code = it.code) }
        }

    private fun protocolMismatchMessageLocked(): String? =
        terminalState?.takeIf { ZetaHubProtocol.isProtocolMismatch(it.code) }?.message

    private fun protocolMismatchMessage(): String? =
        synchronized(stateLock) { protocolMismatchMessageLocked() }

    private fun throwIfProtocolMismatch(target: Child?) {
        if (closed.get()) return
        val message = protocolMismatchMessage() ?: return
        throw enterProtocolMismatch(target, message)
    }

    /** 在持有 [stateLock] 时原子写入 `protocol_mismatch` 终态并摘除目标子进程，防止窗口内重复拉起。 */
    private fun recordProtocolMismatchLocked(target: Child?, detail: String): String {
        val normalized = detail.ifEmpty { ZetaHubProtocol.CODE_PROTOCOL_MISMATCH }
        if (!closed.get() && terminalState == null) {
            terminalState =
                TerminalFailure(
                    message = normalized,
                    code = ZetaHubProtocol.CODE_PROTOCOL_MISMATCH,
                    reported = false,
                )
        }
        if (target != null && child === target) child = null
        return terminalState?.message ?: normalized
    }

    private fun isProtocolMismatchError(err: Throwable): Boolean =
        (err as? HubException)?.isProtocolMismatch == true

    /** 仅在未握手即退出的 hello/stderr 路径做协议版本不匹配判定。 */
    private fun isProtocolMismatchExit(exit: HubExit): Boolean =
        !exit.started &&
            (exit.reason.contains(ZetaHubProtocol.CODE_PROTOCOL_MISMATCH) ||
                exit.stderr.contains(ZetaHubProtocol.CODE_PROTOCOL_MISMATCH))

    /** 提取未握手即退出时的 `protocol_mismatch` 诊断说明，避免被后续普通 stderr 行覆盖。 */
    private fun protocolMismatchDetail(exit: HubExit): String? {
        if (!isProtocolMismatchExit(exit)) return null
        if (exit.reason.contains(ZetaHubProtocol.CODE_PROTOCOL_MISMATCH)) return exit.reason
        return exit.stderr.lineSequence().map(String::trim).lastOrNull {
            it.isNotEmpty() && it.contains(ZetaHubProtocol.CODE_PROTOCOL_MISMATCH)
        } ?: ZetaHubProtocol.CODE_PROTOCOL_MISMATCH
    }

    /** 唯一的外层 `protocol_mismatch` 终态转换入口：先原子占位摘子进程，再于锁外清理进程并定型通知。 */
    private fun enterProtocolMismatch(target: Child?, detail: String): HubException {
        val normalized = synchronized(stateLock) { recordProtocolMismatchLocked(target, detail) }
        target?.cleanupForProtocolMismatch(normalized)
        val finalMessage = protocolMismatchMessage() ?: normalized
        return HubException(finalMessage, code = ZetaHubProtocol.CODE_PROTOCOL_MISMATCH)
    }

    private fun ensureRunning(): Child {
        if (closed.get()) throw HubException("zeta-hub is shut down")
        terminalFailure()?.let { throw it }
        currentChild()?.let {
            return it
        }
        return startAndInit()
    }

    private fun startAndInit(): Child {
        var startedPid = 0L
        val created: Child =
            synchronized(startLock) {
                if (closed.get()) throw HubException("zeta-hub is shut down")
                terminalFailure()?.let { throw it }
                currentChild()?.let {
                    return it
                }
                val spawned = spawn()
                try {
                    spawned.handshake()
                    initializeChild(spawned)
                    initialSnapshotRequested.set(false)
                    initialSnapshotDelivered = false
                    val installed =
                        synchronized(stateLock) {
                            if (closed.get() || terminalState != null) {
                                false
                            } else {
                                spawned.ready = true
                                child = spawned
                                true
                            }
                        }
                    if (!installed) {
                        if (closed.get()) {
                            spawned.discard()
                            throw HubException("zeta-hub is shut down")
                        }
                        val terminal = terminalFailure() ?: error("terminal failure disappeared")
                        if (terminal.isProtocolMismatch) {
                            throw enterProtocolMismatch(spawned, terminal.message.orEmpty())
                        }
                        spawned.discard()
                        throw terminal
                    }
                    startedPid = spawned.pid
                    spawned
                } catch (e: Throwable) {
                    if (isProtocolMismatchError(e)) {
                        throw enterProtocolMismatch(spawned, e.message.orEmpty())
                    }
                    throwIfProtocolMismatch(spawned)
                    spawned.abandon()
                    throw e
                }
            }
        exitLog.started(startedPid)
        observers.forEach { runCatching { it.onStarted(startedPid) } }
        watchStable(created)
        if (synchronized(pushLock) { hasPendingPushWorkLocked() }) {
            schedulePushDrain()
        }
        return created
    }

    private fun spawn(): Child = runCatching {
        Child(program())
    }
        .getOrElse { err ->
            val why = err.message ?: err.javaClass.simpleName
            startFailed(
                HubExit(
                    at = System.currentTimeMillis(),
                    pid = 0L,
                    uptimeMs = 0L,
                    exitCode = null,
                    killedByZeta = false,
                    started = false,
                    reason = why,
                    stderr = "",
                ),
            )
            throw HubException(why, err)
        }

    private fun watchStable(target: Child) {
        runCatching {
            callbackPool.execute {
                val stopped = runCatching {
                    shutdownLatch.await(stableUptimeMs, TimeUnit.MILLISECONDS)
                }
                    .getOrDefault(true)
                if (
                    !stopped &&
                        synchronized(stateLock) { terminalState == null && child === target } &&
                        target.alive
                ) {
                    exitLog.stable()
                }
            }
        }
    }

    private fun initializeChild(target: Child) {
        val id = ids.incrementAndGet()
        val reply = target.request(id, ZetaHubProtocol.encodeInit(id, initConfig()), initTimeoutMs)
        val result = extractCallResult(reply).jsonObject
        val seq = result.long("seq") ?: 0L
        synchronized(pushLock) {
            syncedCursor = null
            if (seq > 0L) {
                syncedSeq = maxOf(syncedSeq, seq)
                latestChangedSeq = maxOf(latestChangedSeq, seq)
            }
        }
    }

    private fun fetchFullDelta(target: Child): HubDelta {
        val id = ids.incrementAndGet()
        val params =
            HubWireJson.encodeObject(StateDeltaParamsWire.serializer(), StateDeltaParamsWire(0L))
        val reply =
            target.request(
                id,
                ZetaHubProtocol.encodeCall(id, "state.delta", params),
                DEFAULT_CALL_TIMEOUT_MS,
            )
        val obj = extractCallResult(reply).jsonObject
        val delta = ZetaHubProtocol.decodeDelta(obj)
        if (!delta.full || delta.state == null) {
            throw HubFormatException("state", "a full state object")
        }
        return delta
    }

    private fun onChildLost(lostChild: Child, exit: HubExit, mismatchDetail: String?) {
        val mismatch =
            synchronized(stateLock) {
                val recorded = protocolMismatchMessageLocked()
                val raw = mismatchDetail ?: recorded ?: protocolMismatchDetail(exit)
                if (raw != null && !closed.get()) {
                    recordProtocolMismatchLocked(lostChild, raw)
                } else {
                    if (child === lostChild) child = null
                    null
                }
            }
        synchronized(pushLock) { pushLock.notifyAll() }
        if (closed.get()) return
        if (mismatch != null) {
            completeProtocolMismatch(exit, mismatch)
            return
        }
        if (!exit.started) return startFailed(exit)
        if (exit.uptimeMs >= stableUptimeMs) return endWithHub(exit, exitLog.record(exit), 0)
        val failures = exitLog.failed(exit)
        if (failures < MAX_START_FAILURES) {
            endWithHub(exit, exitLog.snapshot().exits, failures)
        } else {
            reportFailed(exit, failures, terminal = true)
        }
    }

    private fun endWithHub(exit: HubExit, total: Int, failures: Int) {
        DiagLog.log(
            levelOf(exit),
            DiagTopic.App,
            HubExits.logMessage(exit, total) +
                (if (failures > 0) "\n连续启动失败 $failures 次" else "") +
                "\nZeta 跟着退出，由系统重新拉起",
        )
        DiagLog.flush(EXIT_FLUSH_MS)
        exitApp(exit)
    }

    private fun startFailed(exit: HubExit) =
        reportFailed(exit, exitLog.failed(exit), terminal = false)

    private fun completeProtocolMismatch(exit: HubExit, fallbackDetail: String) {
        val normalizedFallback = fallbackDetail.ifEmpty { ZetaHubProtocol.CODE_PROTOCOL_MISMATCH }
        val finalExit =
            if (exit.reason.contains(ZetaHubProtocol.CODE_PROTOCOL_MISMATCH)) exit
            else exit.copy(reason = normalizedFallback)
        val reason = finalExit.reason.ifEmpty { normalizedFallback }
        val shouldReport =
            synchronized(stateLock) {
                if (closed.get()) return
                val current = terminalState
                when {
                    current == null -> {
                        terminalState =
                            TerminalFailure(
                                message = reason,
                                code = ZetaHubProtocol.CODE_PROTOCOL_MISMATCH,
                                reported = true,
                            )
                        true
                    }
                    ZetaHubProtocol.isProtocolMismatch(current.code) && !current.reported -> {
                        terminalState = current.copy(reported = true)
                        true
                    }
                    else -> false
                }
            }
        if (!shouldReport) return
        val failures = exitLog.failed(finalExit)
        val terminalMessage = Strings.hubStartFailed(failures, reason)
        synchronized(stateLock) {
            if (closed.get()) return
            val current = terminalState
            if (current != null && ZetaHubProtocol.isProtocolMismatch(current.code)) {
                terminalState = current.copy(message = terminalMessage, reported = true)
            }
        }
        val total = exitLog.snapshot().exits
        DiagLog.log(
            DiagLevel.Error,
            DiagTopic.App,
            HubExits.logMessage(finalExit, total) + "\n协议版本不匹配，已停止重连",
        )
        notifyStartFailed(finalExit, failures)
    }

    private fun reportFailed(exit: HubExit, failures: Int, terminal: Boolean) {
        val total = exitLog.snapshot().exits
        DiagLog.log(
            levelOf(exit),
            DiagTopic.App,
            HubExits.logMessage(exit, total) + "\n连续启动失败 $failures 次",
        )
        if (terminal) {
            val message =
                Strings.hubStartFailed(failures, exit.reason.ifEmpty { HubExits.cause(exit) })
            synchronized(stateLock) {
                if (!closed.get() && terminalState == null) {
                    terminalState = TerminalFailure(message = message, code = "", reported = true)
                }
            }
        }
        notifyStartFailed(exit, failures)
    }

    /** 读循环线程内经 [callbackPool] 异步回调观察者防阻塞/死锁；调用方线程（不持 [stateLock]）同步送达，避免抛错后立即 [shutdown] 丢失通知。 */
    private fun notifyStartFailed(exit: HubExit, failures: Int) {
        if (inReadLoop.get() == true) {
            runCatching {
                callbackPool.execute {
                    observers.forEach { runCatching { it.onStartFailed(exit, failures) } }
                }
            }
            return
        }
        observers.forEach { runCatching { it.onStartFailed(exit, failures) } }
    }

    private fun levelOf(exit: HubExit): DiagLevel =
        when (exit.kind) {
            HubExitKind.GoPanic,
            HubExitKind.Error -> DiagLevel.Error
            else -> DiagLevel.Warn
        }

    private fun onChangedPushed(seq: Long) {
        synchronized(pushLock) {
            latestChangedSeq = maxOf(latestChangedSeq, seq)
            deltaStalled = false
        }
        schedulePushDrain()
    }

    private fun onEventPushed(event: HubEvent) {
        synchronized(pushLock) {
            pendingEvents.add(QueuedEvent(event, ++eventArrivalSeq))
            pushLock.notifyAll()
        }
        schedulePushDrain()
    }

    private fun eventSortSeq(seq: Long): Long = if (seq > 0L) seq else Long.MAX_VALUE

    private fun hasPendingPushWorkLocked(): Boolean {
        if (snapshotRequested) return true
        if (!deltaStalled && latestChangedSeq > syncedSeq) return true
        return pendingEvents.isNotEmpty()
    }

    private fun schedulePushDrain() {
        if (closed.get()) return
        synchronized(pushLock) {
            if (pushScheduled) return
            pushScheduled = true
        }
        runCatching { pushExecutor.execute(::runPushDrain) }
            .onFailure { synchronized(pushLock) { pushScheduled = false } }
    }

    private fun runPushDrain() {
        try {
            drainPush()
        } finally {
            val reschedule =
                synchronized(pushLock) {
                    pushScheduled = false
                    !closed.get() && currentChild() != null && hasPendingPushWorkLocked()
                }
            if (reschedule) schedulePushDrain()
        }
    }

    private fun drainPush() {
        while (!closed.get()) {
            val active = currentChild() ?: return
            if (tryPullSnapshot(active)) continue
            if (dispatchReadyEvents()) continue
            if (tryPullDelta(active)) continue
            if (dispatchNextQueuedEvent()) continue
            return
        }
    }

    private fun tryPullSnapshot(active: Child): Boolean {
        synchronized(pushLock) {
            if (!snapshotRequested) return false
            snapshotRequested = false
            deltaStalled = false
        }
        val delta =
            runCatching { fetchFullDelta(active) }
                .onFailure { err ->
                    synchronized(pushLock) { deltaStalled = true }
                    if (!initialSnapshotDelivered) initialSnapshotRequested.set(false)
                    DiagLog.warn(
                        DiagTopic.App,
                        "拉取 zeta-hub 整份状态没成：${err.message ?: err.javaClass.simpleName}",
                    )
                }
                .getOrNull() ?: return true
        initialSnapshotDelivered = true
        recordSyncedDelta(delta)
        dispatchDelta(delta)
        return true
    }

    private fun dispatchReadyEvents(): Boolean {
        val queued =
            synchronized(pushLock) {
                if (snapshotRequested) return false
                val head = pendingEvents.peek() ?: return false
                if (head.event.seq !in 1L..syncedSeq) return false
                pendingEvents.poll()
            } ?: return false
        deliverEvent(queued.event)
        return true
    }

    private enum class ThrottleOutcome {
        Proceed,
        SnapshotRequested,
        Abort,
    }

    /** 上游条件节流等待：仅在无快照请求、无待派发事件且距上次增量送达不足 [deltaThrottleMs] 时短睡，避免高频流式推送风暴。 */
    private fun awaitDeltaThrottle(active: Child): ThrottleOutcome {
        if (deltaThrottleMs <= 0L) return ThrottleOutcome.Proceed
        synchronized(pushLock) {
            if (snapshotRequested) return ThrottleOutcome.SnapshotRequested
            if (closed.get() || !active.alive) return ThrottleOutcome.Abort
            if (lastDeltaDeliveredNs <= 0L) return ThrottleOutcome.Proceed
            while (
                !closed.get() &&
                    active.alive &&
                    !snapshotRequested &&
                    pendingEvents.isEmpty() &&
                    !deltaStalled &&
                    latestChangedSeq > syncedSeq
            ) {
                val elapsedMs =
                    TimeUnit.NANOSECONDS.toMillis(System.nanoTime() - lastDeltaDeliveredNs)
                val remainingMs = deltaThrottleMs - elapsedMs
                if (remainingMs <= 0L) break
                try {
                    pushLock.wait(remainingMs)
                } catch (_: InterruptedException) {
                    Thread.currentThread().interrupt()
                    return ThrottleOutcome.Abort
                }
            }
            if (snapshotRequested) return ThrottleOutcome.SnapshotRequested
            if (closed.get() || !active.alive) return ThrottleOutcome.Abort
            return ThrottleOutcome.Proceed
        }
    }

    private fun tryPullDelta(active: Child): Boolean {
        val pending = synchronized(pushLock) { !deltaStalled && latestChangedSeq > syncedSeq }
        if (!pending) return false
        when (awaitDeltaThrottle(active)) {
            ThrottleOutcome.SnapshotRequested -> return true
            ThrottleOutcome.Abort -> return false
            ThrottleOutcome.Proceed -> Unit
        }
        val (since, cursor) =
            synchronized(pushLock) {
                if (deltaStalled || latestChangedSeq <= syncedSeq) return false
                syncedSeq to syncedCursor
            }
        val delta = fetchDelta(active, since, cursor)
        if (delta == null) {
            synchronized(pushLock) { deltaStalled = true }
            return true
        }
        recordSyncedDelta(delta)
        dispatchDelta(delta)
        synchronized(pushLock) { lastDeltaDeliveredNs = System.nanoTime() }
        if (delta.seq <= since) {
            synchronized(pushLock) { deltaStalled = true }
        }
        return true
    }

    private fun dispatchNextQueuedEvent(): Boolean {
        val queued =
            synchronized(pushLock) {
                if (snapshotRequested || (!deltaStalled && latestChangedSeq > syncedSeq)) {
                    return false
                }
                pendingEvents.poll()
            } ?: return false
        deliverEvent(queued.event)
        return true
    }

    private fun fetchDelta(active: Child, since: Long, cursor: String?): HubDelta? {
        val id = ids.incrementAndGet()
        val params =
            HubWireJson.encodeObject(
                StateDeltaParamsWire.serializer(),
                StateDeltaParamsWire(since = since, cursor = cursor?.ifEmpty { null }),
            )
        val delta = runCatching {
            val reply =
                active.request(
                    id,
                    ZetaHubProtocol.encodeCall(id, "state.delta", params),
                    DEFAULT_CALL_TIMEOUT_MS,
                )
            ZetaHubProtocol.decodeDelta(extractCallResult(reply).jsonObject)
        }
            .getOrElse { err ->
                if (since <= 0L) {
                    DiagLog.warn(
                        DiagTopic.App,
                        "拉取 zeta-hub 整份状态没成，等下一次变化再拉：${err.message ?: err.javaClass.simpleName}",
                    )
                    return null
                }
                DiagLog.warn(
                    DiagTopic.App,
                    "拉取 zeta-hub 状态增量没成，改取整份：${err.message ?: err.javaClass.simpleName}",
                )
                return fallbackFullDelta(active)
            }
        if (delta.full && delta.state == null) {
            return if (since > 0L) fallbackFullDelta(active) else null
        }
        return delta
    }

    private fun fallbackFullDelta(active: Child): HubDelta? = runCatching {
        fetchFullDelta(active)
    }
        .onFailure { err ->
            DiagLog.warn(
                DiagTopic.App,
                "拉取 zeta-hub 整份状态也没成，等下一次变化再拉：${err.message ?: err.javaClass.simpleName}",
            )
        }
        .getOrNull()

    private fun dispatchDelta(delta: HubDelta) {
        val failure =
            deltaListeners.mapNotNull { runCatching { it(delta) }.exceptionOrNull() }.firstOrNull()
                ?: return
        DiagLog.warn(
            DiagTopic.App,
            "zeta-hub 推来的状态没处理成${if (delta.full) "" else "，请它整份重发"}：${failure.message ?: failure.javaClass.simpleName}",
        )
        if (!delta.full) requestSnapshot()
    }

    private fun deliverEvent(event: HubEvent) {
        eventListeners.forEach { runCatching { it(event) } }
    }

    private fun recordSyncedDelta(delta: HubDelta) {
        synchronized(pushLock) {
            if (delta.seq > 0L) {
                syncedSeq = maxOf(syncedSeq, delta.seq)
                latestChangedSeq = maxOf(latestChangedSeq, delta.seq)
            }
            syncedCursor = delta.cursor
        }
    }

    private fun extractCallResult(reply: JsonObject): JsonElement {
        val err = reply.str("error")
        if (!err.isNullOrEmpty()) throw HubException(err, code = reply.str("code").orEmpty())
        return reply["result"] ?: JsonNull
    }

    private fun unwrapCompletionError(err: Throwable): Throwable {
        var current = err
        while (current is ExecutionException || current is CompletionException) {
            current = current.cause ?: break
        }
        return current
    }

    private sealed interface HelloResult {
        data class Ok(val hello: JsonObject) : HelloResult

        data class ProtocolMismatch(val reason: String, val pid: Long? = null) : HelloResult

        data object InvalidOrTimeout : HelloResult
    }

    private inner class Child(binary: File) {
        private val process: Process =
            ProcessBuilder(binary.path).redirectErrorStream(false).start()
        private val input = process.outputStream.buffered()
        private val output = process.inputStream.bufferedReader()
        private val pending = ConcurrentHashMap<Long, PendingRequest>()
        private val dead = AtomicBoolean(false)
        private val lostDone = CountDownLatch(1)
        private val spawnedAt = System.nanoTime()

        private val stderrLines = ArrayDeque<String>()
        private val stderrDone = CountDownLatch(1)

        @Volatile var ready: Boolean = false
        @Volatile private var lastError: String = ""
        @Volatile var reason: String = ""
        @Volatile private var readThread: Thread? = null

        val alive: Boolean
            get() = !dead.get()

        fun pendingCount(): Int = pending.size

        @Volatile
        var pid: Long = runCatching { process.pid() }.getOrDefault(0L)
            private set

        init {
            thread(name = "zeta-hub-stderr", isDaemon = true) { readStderr() }
        }

        /** 等首行 `hello` 并记下 PID，接着开始读应答；握手不成时结束进程、记退出并抛出。 */
        fun handshake() {
            val hello =
                when (val result = readHelloLine()) {
                    is HelloResult.Ok -> result.hello
                    is HelloResult.ProtocolMismatch -> {
                        result.pid?.let { pid = it }
                        throw enterProtocolMismatch(this, result.reason)
                    }
                    HelloResult.InvalidOrTimeout -> {
                        val exit = abandon()
                        if (!closed.get()) {
                            protocolMismatchMessage()?.let {
                                throw HubException(
                                    it,
                                    code = ZetaHubProtocol.CODE_PROTOCOL_MISMATCH,
                                )
                            }
                        }
                        val detail =
                            exit?.reason?.ifEmpty { null } ?: "hello timeout or invalid handshake"
                        throw HubException(detail)
                    }
                }
            hello.long("pid")?.takeIf { it > 0L }?.let { pid = it }
            readThread = thread(name = "zeta-hub-read", isDaemon = true) { readLoop(output) }
        }

        private fun readStderr() {
            runCatching {
                process.errorStream.bufferedReader().forEachLine { raw ->
                    val line = raw.trimEnd().take(STDERR_MAX_LINE)
                    if (line.isNotBlank()) lastError = line.trim()
                    synchronized(stderrLines) {
                        stderrLines.addLast(line)
                        while (stderrLines.size > STDERR_KEEP_LINES) stderrLines.removeFirst()
                    }
                }
            }
            stderrDone.countDown()
        }

        private fun readHelloLine(): HelloResult {
            val future =
                CompletableFuture.supplyAsync(
                    { runCatching { output.readLine() }.getOrNull() },
                    callbackPool,
                )
            val line = runCatching { future.get(helloTimeoutMs, TimeUnit.MILLISECONDS) }.getOrNull()
            val hello = line?.let { runCatching { ZetaHubProtocol.parseObject(it) }.getOrNull() }
            if (hello == null) {
                future.cancel(true)
                return HelloResult.InvalidOrTimeout
            }
            val helloPid = hello.long("pid")?.takeIf { it > 0L }
            if (hello.str("type") != "hello") {
                val code = hello.str("code")
                val err = hello.str("error")
                if (ZetaHubProtocol.isProtocolMismatch(code)) {
                    val detail = err?.ifEmpty { null } ?: ZetaHubProtocol.CODE_PROTOCOL_MISMATCH
                    return HelloResult.ProtocolMismatch(detail, helloPid)
                }
                future.cancel(true)
                return HelloResult.InvalidOrTimeout
            }
            val protocolElem = hello["protocol"]
            if (protocolElem == null || protocolElem is JsonNull) {
                return HelloResult.ProtocolMismatch(
                    "${ZetaHubProtocol.CODE_PROTOCOL_MISMATCH}: hello missing protocol (expected ${ZetaHubProtocol.PROTOCOL_VERSION})",
                    helloPid,
                )
            }
            val protocol = (protocolElem as? JsonPrimitive)?.takeIf { !it.isString }?.intOrNull
            if (protocol == null) {
                return HelloResult.ProtocolMismatch(
                    "${ZetaHubProtocol.CODE_PROTOCOL_MISMATCH}: hello invalid protocol (expected ${ZetaHubProtocol.PROTOCOL_VERSION})",
                    helloPid,
                )
            }
            if (protocol != ZetaHubProtocol.PROTOCOL_VERSION) {
                return HelloResult.ProtocolMismatch(
                    "${ZetaHubProtocol.CODE_PROTOCOL_MISMATCH}: hello protocol=$protocol (expected ${ZetaHubProtocol.PROTOCOL_VERSION})",
                    helloPid,
                )
            }
            return HelloResult.Ok(hello)
        }

        fun send(message: JsonObject): Boolean =
            synchronized(input) {
                runCatching {
                    input.write((message.toString() + "\n").toByteArray(Charsets.UTF_8))
                    input.flush()
                }
                    .isSuccess
            }

        fun request(
            id: Long,
            message: JsonObject,
            timeoutMs: Long,
            onResult: ((JsonElement) -> Unit)? = null,
        ): JsonObject {
            val future = enqueueRequest(id, message, onResult)
            val reply = runCatching {
                future.get(timeoutMs, TimeUnit.MILLISECONDS)
            }
                .getOrElse { err ->
                    pending.remove(id)
                    throwIfProtocolMismatch(this)
                    throw translateRequestError(err)
                }
            interceptProtocolMismatch(reply)
            return reply
        }

        fun <T> requestAsync(
            id: Long,
            message: JsonObject,
            timeoutMs: Long,
            isCancelled: () -> Boolean = { false },
            transform: (JsonObject) -> T,
        ): CompletableFuture<T> {
            val result = CompletableFuture<T>()
            if (isCancelled()) {
                result.cancel(false)
                return result
            }
            val future =
                enqueueRequest(
                    id,
                    message,
                    onResult = null,
                    isCancelled = { result.isCancelled || isCancelled() },
                )
            if (timeoutMs > 0L) {
                future.orTimeout(timeoutMs, TimeUnit.MILLISECONDS)
            }
            result.whenComplete { _, _ ->
                if (result.isCancelled) {
                    pending.remove(id)
                    future.cancel(false)
                }
            }
            if (future.isCancelled || result.isCancelled) {
                pending.remove(id)
                result.cancel(false)
                return result
            }
            future.whenComplete { value, err ->
                if (err != null || result.isCancelled) pending.remove(id)
                if (result.isCancelled) return@whenComplete
                val finish: () -> Unit = {
                    if (!result.isCancelled) {
                        if (err == null) {
                            try {
                                interceptProtocolMismatch(value)
                                result.complete(transform(value))
                            } catch (transformErr: Throwable) {
                                result.completeExceptionally(transformErr)
                            }
                        } else {
                            val cause = unwrapCompletionError(err)
                            if (cause is CancellationException) {
                                result.cancel(false)
                            } else {
                                try {
                                    throwIfProtocolMismatch(this)
                                    result.completeExceptionally(translateRequestError(cause))
                                } catch (mismatchErr: Throwable) {
                                    result.completeExceptionally(mismatchErr)
                                }
                            }
                        }
                    }
                }
                if (closed.get() && inReadLoop.get() != true) {
                    finish()
                    return@whenComplete
                }
                try {
                    callbackPool.execute(finish)
                } catch (rej: RejectedExecutionException) {
                    pending.remove(id)
                    result.completeExceptionally(HubException("zeta-hub is shut down", rej))
                }
            }
            return result
        }

        private fun interceptProtocolMismatch(reply: JsonObject) {
            val code = reply.str("code")
            if (ZetaHubProtocol.isProtocolMismatch(code)) {
                val detail =
                    reply.str("error")?.ifEmpty { null } ?: ZetaHubProtocol.CODE_PROTOCOL_MISMATCH
                throw enterProtocolMismatch(this, detail)
            }
        }

        private fun enqueueRequest(
            id: Long,
            message: JsonObject,
            onResult: ((JsonElement) -> Unit)?,
            isCancelled: () -> Boolean = { false },
        ): CompletableFuture<JsonObject> {
            val future = CompletableFuture<JsonObject>()
            if (isCancelled()) {
                future.cancel(false)
                return future
            }
            pending[id] = PendingRequest(future, onResult)
            val precheckError =
                when {
                    closed.get() -> HubException("zeta-hub is shut down")
                    else ->
                        terminalFailure()
                            ?: if (!alive) HubException(reason.ifEmpty { "zeta-hub exited" })
                            else null
                }
            if (precheckError != null) {
                pending.remove(id)?.future?.completeExceptionally(precheckError)
            } else if (isCancelled()) {
                pending.remove(id)
                future.cancel(false)
            } else if (!send(message)) {
                markLost()
            }
            return future
        }

        private fun translateRequestError(err: Throwable): HubException {
            val cause = unwrapCompletionError(err)
            if (cause is TimeoutException) {
                return HubException(Strings.sshNoResponse(), cause)
            }
            if (cause is HubException) return cause
            return HubException(cause.message ?: Strings.sshNoResponse(), cause)
        }

        private fun readLoop(reader: BufferedReader) {
            inReadLoop.set(true)
            try {
                var mismatchDetail: String? = null
                runCatching {
                    while (alive) {
                        val line = reader.readLine() ?: break
                        val parsed =
                            runCatching { ZetaHubProtocol.parseObject(line) }
                                .onFailure { err -> malformed(err, line) }
                                .getOrNull() ?: continue
                        val detail = runCatching {
                            dispatch(parsed)
                        }
                            .onFailure { err -> malformed(err, line) }
                            .getOrNull()
                        if (detail != null) {
                            mismatchDetail = detail
                            break
                        }
                    }
                }
                markLost(mismatchDetail)
            } finally {
                inReadLoop.remove()
            }
        }

        /**
         * 一行解不开或格式不对（两边对不上了）：记一条诊断日志后跳过这一行，读下去，不让一行坏的断掉整条管道。 行里可能有私钥（parse_key
         * 的应答），日志只记错误种类和长度，不记内容。
         */
        private fun malformed(err: Throwable, line: String) {
            DiagLog.warn(
                DiagTopic.App,
                "zeta-hub 发来的一行格式不对（${err.javaClass.simpleName}，${line.length} 字符），跳过",
            )
        }

        private fun dispatch(message: JsonObject): String? {
            when (message.str("type")) {
                "reply" -> {
                    val id = message.long("id") ?: return null
                    val pendingReq = pending.remove(id)
                    if (pendingReq == null) {
                        if (ZetaHubProtocol.isProtocolMismatch(message.str("code"))) {
                            val detail =
                                message.str("error").orEmpty().ifBlank {
                                    ZetaHubProtocol.CODE_PROTOCOL_MISMATCH
                                }
                            synchronized(stateLock) { recordProtocolMismatchLocked(this, detail) }
                            return detail
                        }
                        return null
                    }
                    return deliverReply(pendingReq, message)
                }
                "changed" -> {
                    val seq = message.long("seq") ?: return null
                    onChangedPushed(seq)
                }
                "event" -> {
                    val eventObj =
                        message["event"] as? JsonObject
                            ?: throw HubFormatException("event", "an object")
                    val seq = message.long("seq") ?: 0L
                    onEventPushed(ZetaHubProtocol.decodeEvent(eventObj, seq))
                }
                "call" -> submitCallback { answerCallback(message) }
            }
            return null
        }

        private fun deliverReply(req: PendingRequest, message: JsonObject): String? {
            val code = message.str("code")
            val err = message.str("error")
            val mismatch = ZetaHubProtocol.isProtocolMismatch(code)
            val mismatchDetail =
                if (mismatch) {
                    val detail = err?.ifEmpty { null } ?: ZetaHubProtocol.CODE_PROTOCOL_MISMATCH
                    synchronized(stateLock) { recordProtocolMismatchLocked(this, detail) }
                    detail
                } else {
                    null
                }
            val callback = req.onResult
            if (callback != null && !mismatch && err.isNullOrEmpty()) {
                val callbackError = runCatching {
                    callback(message["result"] ?: JsonNull)
                }
                    .exceptionOrNull()
                if (callbackError != null) {
                    req.future.completeExceptionally(callbackError)
                    return null
                }
            }
            req.future.complete(message)
            return mismatchDetail
        }

        private fun submitCallback(task: () -> Unit) {
            runCatching { callbackPool.execute(task) }
        }

        private fun answerCallback(call: JsonObject) {
            val id = call.long("id") ?: 0L
            val reply = executeCallback(call)
            send(
                ZetaHubProtocol.encodeAnswer(
                    id = id,
                    data = reply.data,
                    addrs = reply.addrs,
                    keys = reply.keys,
                    error = reply.error,
                ),
            )
        }

        private fun executeCallback(call: JsonObject): CallbackAnswer = runCatching {
            when (call.str("method")) {
                "public_key" -> CallbackAnswer(data = key.blob)
                "sign" ->
                    CallbackAnswer(data = key.sign(ZetaHubProtocol.decodeBase64(call.str("data"))))
                "list_keys" -> CallbackAnswer(keys = keyStore.list().map { it.id })
                "imported_key" -> {
                    val keyId = call.str("key").orEmpty()
                    // 私钥明文仅经管道回传，不写日志
                    CallbackAnswer(data = keyStore.readPem(keyId).toByteArray(Charsets.UTF_8))
                }
                "resolve" -> {
                    val host = call.str("host").orEmpty()
                    CallbackAnswer(addrs = resolver(host))
                }
                else -> CallbackAnswer(error = "unknown request")
            }
        }
            .getOrElse { err ->
                val message =
                    if (err is InvalidImportedKeyException) CoreStrings.sshImportedKeyInvalid()
                    else err.message ?: err.javaClass.simpleName
                CallbackAnswer(error = message)
            }

        /** 标准输出断了、写不进去或读到 `protocol_mismatch`：先让在途请求失败，再等进程自己结束（等不到就结束它），交给 [onChildLost]。 */
        fun markLost(mismatchDetail: String? = null) {
            var knownMismatch = mismatchDetail ?: protocolMismatchMessage()
            val why = knownMismatch ?: lastError.ifEmpty { "zeta-hub exited" }
            if (!dead.compareAndSet(false, true)) return
            reason = why
            try {
                val wasReady = ready
                ready = false
                if (knownMismatch == null) knownMismatch = protocolMismatchMessage()
                val code = if (knownMismatch != null) ZetaHubProtocol.CODE_PROTOCOL_MISMATCH else ""
                failAllPending(knownMismatch ?: why, code)
                val exitedAlone = process.exitsWithin(exitWaitMs)
                if (!exitedAlone) stopProcess()
                if (knownMismatch == null) knownMismatch = protocolMismatchMessage()
                val exit =
                    collectExit(
                        wasReady,
                        killedByZeta = !exitedAlone,
                        overrideReason = knownMismatch,
                    )
                onChildLost(this, exit, knownMismatch)
            } finally {
                lostDone.countDown()
            }
        }

        private fun stopAndCollect(
            useReadyAsStarted: Boolean,
            overrideReason: String? = null,
            afterCollect: (HubExit) -> Unit,
        ): HubExit? {
            if (!dead.compareAndSet(false, true)) {
                awaitLostDone()
                return null
            }
            try {
                val wasReady = ready
                ready = false
                val alive = process.isAlive
                stopProcess()
                val exit =
                    collectExit(
                        started = if (useReadyAsStarted) wasReady else false,
                        killedByZeta = alive,
                        overrideReason = overrideReason,
                    )
                afterCollect(exit)
                return exit
            } finally {
                lostDone.countDown()
            }
        }

        /** 启动没成（握手超时、`init` 出错、关闭中）：结束进程并记一条启动中退出；已经记过（进程自己先退出了）时返回 null。 */
        fun abandon(): HubExit? =
            stopAndCollect(useReadyAsStarted = false) { exit ->
                val recordedMismatch = if (closed.get()) null else protocolMismatchMessage()
                val mismatch =
                    recordedMismatch
                        ?: protocolMismatchDetail(exit)?.let { detail ->
                            synchronized(stateLock) { recordProtocolMismatchLocked(this, detail) }
                        }
                if (mismatch != null) {
                    failAllPending(mismatch, ZetaHubProtocol.CODE_PROTOCOL_MISMATCH)
                    completeProtocolMismatch(exit, mismatch)
                } else {
                    failAllPending(exit.reason.ifEmpty { "zeta-hub exited" })
                    if (!closed.get()) startFailed(exit)
                }
            }

        /** 协议版本不匹配：结束进程并经外层单一终态入口定型通知（绝不调用 [exitApp]）。 */
        fun cleanupForProtocolMismatch(detail: String): HubExit? {
            val mismatch = detail.ifEmpty { ZetaHubProtocol.CODE_PROTOCOL_MISMATCH }
            return stopAndCollect(useReadyAsStarted = true, overrideReason = mismatch) { exit ->
                failAllPending(mismatch, ZetaHubProtocol.CODE_PROTOCOL_MISMATCH)
                if (!closed.get()) completeProtocolMismatch(exit, mismatch)
            }
        }

        private fun awaitLostDone() {
            if (Thread.currentThread() === readThread) return
            runCatching {
                lostDone.await(
                    exitWaitMs + 2 * destroyWaitMs + STDERR_WAIT_MS + 500L,
                    TimeUnit.MILLISECONDS,
                )
            }
        }

        /** Zeta 自己关掉不要的进程（关闭中或已进入非协议不匹配终态时起来的那个），不记退出。 */
        fun discard() {
            dead.set(true)
            ready = false
            terminateProcess()
            lostDone.countDown()
        }

        private fun collectExit(
            started: Boolean,
            killedByZeta: Boolean,
            overrideReason: String? = null,
        ): HubExit {
            val uptimeMs = TimeUnit.NANOSECONDS.toMillis(System.nanoTime() - spawnedAt)
            // 进程结束后标准错误很快读到头；孙进程继承了它时读不到头，最多等这么久
            stderrDone.await(STDERR_WAIT_MS, TimeUnit.MILLISECONDS)
            val lines = synchronized(stderrLines) { stderrLines.toList() }
            closeStreams()
            val code = runCatching { process.exitValue() }.getOrNull()
            val said = overrideReason?.ifEmpty { null } ?: HubExits.reason(lines, lastError)
            reason = said.ifEmpty { "zeta-hub exited" }
            return HubExit(
                at = System.currentTimeMillis(),
                pid = pid,
                uptimeMs = uptimeMs,
                exitCode = code,
                killedByZeta = killedByZeta,
                started = started,
                reason = said,
                stderr = HubExits.stderrExcerpt(lines),
            )
        }

        fun stopGracefully() {
            if (dead.compareAndSet(false, true)) {
                try {
                    ready = false
                    reason = "zeta-hub shutdown"
                    val id = ids.incrementAndGet()
                    send(ZetaHubProtocol.encodeSimple(id, "shutdown"))
                    runCatching { synchronized(input) { input.close() } }
                    if (!process.exitsWithin(SHUTDOWN_WAIT_MS)) {
                        terminateProcess()
                    }
                    failAllPending(reason)
                } finally {
                    lostDone.countDown()
                }
            } else {
                terminateProcess()
            }
        }

        fun terminateProcess() {
            stopProcess()
            closeStreams()
        }

        private fun stopProcess() {
            if (process.isAlive) {
                process.destroy()
                if (!process.exitsWithin(destroyWaitMs)) {
                    process.destroyForcibly()
                    process.exitsWithin(destroyWaitMs)
                }
            }
        }

        private fun closeStreams() {
            runCatching { synchronized(input) { input.close() } }
            runCatching { process.inputStream.close() }
            runCatching { process.errorStream.close() }
        }

        private fun failAllPending(why: String, code: String = "") {
            val exception = HubException(why, code = code)
            pending.values.forEach { it.future.completeExceptionally(exception) }
            pending.clear()
        }
    }

    private class QueuedEvent(val event: HubEvent, val arrival: Long)

    private class PendingRequest(
        val future: CompletableFuture<JsonObject>,
        val onResult: ((JsonElement) -> Unit)? = null,
    )

    private class CallbackAnswer(
        val data: ByteArray? = null,
        val addrs: List<String>? = null,
        val keys: List<String>? = null,
        val error: String? = null,
    )

    companion object {
        /** 真机 arm64 打包在 `lib/arm64-v8a/` 下的可执行文件名。 */
        const val LIBRARY = "libzeta_hub.so"

        /** debug 版为 x86_64 模拟器附带的 linux/amd64 可执行文件名。 */
        const val EMULATOR_LIBRARY = "libzeta_hub_x86_64.so"

        /** 默认首行 `hello` 握手超时时间（毫秒）。 */
        const val DEFAULT_HELLO_TIMEOUT_MS = 10_000L

        /** 默认 `init` 握手超时时间（毫秒）。 */
        const val DEFAULT_INIT_TIMEOUT_MS = 15_000L

        /** 默认 `call` RPC 超时时间（毫秒）。 */
        const val DEFAULT_CALL_TIMEOUT_MS = 45_000L

        /** 默认控制命令（`drop_all`/`drop_key`/`parse_key`）超时时间（毫秒）。 */
        const val DEFAULT_CONTROL_TIMEOUT_MS = 15_000L

        /** 默认增量状态拉取合帧节流窗口（毫秒，对齐约 60Hz 单帧）；紧急事件与快照请求会立即唤醒跳过等待。 */
        const val DEFAULT_DELTA_THROTTLE_MS = 16L

        /** 获取主机公钥（`hostkey.fetch`）最多等多久：仅完成 DNS 与 SSH 握手，不认证、不跑探测脚本。 */
        const val FETCH_HOST_KEY_TIMEOUT_MS = DEFAULT_CALL_TIMEOUT_MS

        /**
         * 探测（probe）最多等多久：中枢那边每批私钥拨号最多 15 秒（client/sshlink 的 dialTimeout），连上后探测脚本再跑最多 45 秒 （hub/host
         * 的 probeTimeout），签名还要经应用回调；多留一分钟，让中枢说的原因（连不上、对方不认密钥、超时）先到。
         */
        const val PROBE_TIMEOUT_MS = 45_000L + 60_000L

        private const val SHUTDOWN_WAIT_MS = 2_000L
        private const val DESTROY_WAIT_MS = 1_500L

        /** 起来不到这么久就退出的记一次连续启动失败；运行满这么久归零（见类注释）。 */
        const val STABLE_UPTIME_MS = 30_000L

        /** 连续启动失败到这么多次时，就绪过的子进程很快退出也不再结束应用，留在界面上报错（防止拉起、再崩、再拉起的循环）。 */
        const val MAX_START_FAILURES = 3

        private const val EXIT_FLUSH_MS = 2_000L

        internal const val EXIT_WAIT_MS = 1_500L
        private const val STDERR_WAIT_MS = 1_000L
        private const val STDERR_KEEP_LINES = 400
        private const val STDERR_MAX_LINE = 500

        /** 选择 `nativeLibraryDir` 下适配当前 ABI 的 `zeta-hub` 可执行文件。 */
        fun selectBinary(nativeLibraryDir: File): File =
            File(nativeLibraryDir, EMULATOR_LIBRARY).takeIf {
                Build.SUPPORTED_ABIS.firstOrNull() == "x86_64" && it.isFile
            } ?: File(nativeLibraryDir, LIBRARY)

        /** 结束应用进程（自己给自己发 SIGKILL）；系统因为绑着无障碍服务会把应用重新拉起。 */
        fun endAppProcess() {
            android.os.Process.killProcess(android.os.Process.myPid())
        }

        private fun defaultResolve(host: String): List<String> =
            InetAddress.getAllByName(host).mapNotNull { it.hostAddress }
    }
}
