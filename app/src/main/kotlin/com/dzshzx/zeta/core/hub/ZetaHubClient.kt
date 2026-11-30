package com.dzshzx.zeta.core.hub

import android.os.Build
import com.dzshzx.zeta.core.RemoteHost
import com.dzshzx.zeta.core.RemoteHosts
import com.dzshzx.zeta.core.diag.DiagLevel
import com.dzshzx.zeta.core.diag.DiagLog
import com.dzshzx.zeta.core.diag.DiagTopic
import com.dzshzx.zeta.core.diag.HubExit
import com.dzshzx.zeta.core.diag.HubExitKind
import com.dzshzx.zeta.core.diag.HubExitLog
import com.dzshzx.zeta.core.diag.HubExits
import com.dzshzx.zeta.core.exitsWithin
import com.dzshzx.zeta.core.hub.ZetaHubProtocol.flag
import com.dzshzx.zeta.core.int
import com.dzshzx.zeta.core.long
import com.dzshzx.zeta.core.ssh.CandidateProbeReply
import com.dzshzx.zeta.core.ssh.ImportedKeyStore
import com.dzshzx.zeta.core.ssh.InvalidImportedKeyException
import com.dzshzx.zeta.core.ssh.KeyParseResult
import com.dzshzx.zeta.core.ssh.MemoryKeyCandidate
import com.dzshzx.zeta.core.ssh.MemorySshKeyStore
import com.dzshzx.zeta.core.ssh.SshBridge
import com.dzshzx.zeta.core.ssh.SshConfigParsed
import com.dzshzx.zeta.core.ssh.SshKey
import com.dzshzx.zeta.core.str
import com.dzshzx.zeta.i18n.Strings
import java.io.BufferedReader
import java.io.File
import java.net.InetAddress
import java.util.concurrent.CompletableFuture
import java.util.concurrent.ConcurrentHashMap
import java.util.concurrent.CopyOnWriteArrayList
import java.util.concurrent.CountDownLatch
import java.util.concurrent.ExecutorService
import java.util.concurrent.Executors
import java.util.concurrent.TimeUnit
import java.util.concurrent.TimeoutException
import java.util.concurrent.atomic.AtomicBoolean
import java.util.concurrent.atomic.AtomicInteger
import java.util.concurrent.atomic.AtomicLong
import kotlin.concurrent.thread
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.put

/**
 * Android 端管理 Go 共用中枢子进程 `zeta-hub` 的生命周期、JSON-line 请求应答、反向回调、增量状态同步与崩溃自动恢复。
 *
 * 协议对齐 `hub/androidbridge`：
 * - 启动后在 [helloTimeoutMs] 内等待首行 `hello`（记录 PID），随后发送最新 [initConfig] 完成 `init`。
 * - 反向回调接通 `public_key`、`sign`、`resolve`、`list_keys`、`imported_key`（绝不把私钥或口令写进日志）。
 * - 收到 `changed` 推送后在独立单线程自动拉取 `state.delta`（落后或 `full == true` 切全量），跟踪最新 [stateSeq]。
 * - 非主动关闭异常退出时：立即唤醒并失败所有在途请求，记一条退出记录（[HubExitLog]：退出码或信号、已运行多久、标准错误末尾、累计次数），按指数退避重启新进程（首次立即重拉，上限 5
 *   秒；连续启动失败和起来不到 [STABLE_UPTIME_MS] 就退出都算一次失败，稳定运行过再退出才归零），重放最新 `init` 状态并拉取 `state.snapshot`
 *   全量恢复，触发 [onRecovered] 与 [ChildObserver.onRecovered]。
 * - 子进程由应用进程直接 `ProcessBuilder` 起，与应用同一个 uid，退出码经 `Process.exitValue()` 拿得到。
 */
class ZetaHubClient(
    ownKey: () -> SshKey,
    override val keyStore: ImportedKeyStore = MemorySshKeyStore(),
    private val initConfig: () -> HubInitConfig,
    private val helloTimeoutMs: Long = DEFAULT_HELLO_TIMEOUT_MS,
    private val initTimeoutMs: Long = DEFAULT_INIT_TIMEOUT_MS,
    private val autoRestart: Boolean = true,
    private val resolver: (String) -> List<String> = ::defaultResolve,
    private val exitLog: HubExitLog = HubExitLog.shared,
    private val program: () -> File,
) : SshBridge {
    /** 观察 `zeta-hub` 子进程启停与自动恢复事件。 */
    interface ChildObserver {
        fun onStarted(pid: Long) {}

        /** 子进程意外结束（不含 [shutdown]）；[exit] 是记进 [HubExitLog] 的那一条。 */
        fun onExited(pid: Long, exit: HubExit) {}

        fun onRecovered(pid: Long, restartCount: Int, snapshot: JsonObject) {}
    }

    /** Zeta 自身 Keystore 密钥（首次需要时按需取，签名不出 Keystore）。 */
    override val key: SshKey by lazy(ownKey)

    /** 收到 `changed` 并拉取完 `state.delta`（或全量回退）后的回调。 */
    @Volatile var onStateDelta: ((HubDelta) -> Unit)? = null

    /** 子进程异常退出并自动重启、拉完 `state.snapshot` 后的全量恢复回调。 */
    @Volatile var onRecovered: ((JsonObject) -> Unit)? = null

    /** 收到 `event` 推送后的回调。 */
    @Volatile var onEvent: ((HubEvent) -> Unit)? = null

    /** 设备未指定密钥时自动试通某把私钥后的回调。 */
    @Volatile override var onKeyMatched: ((hostId: String, keyId: String) -> Unit)? = null

    private val stateLock = Any()
    private val startLock = Any()

    @Volatile private var child: Child? = null
    private val closed = AtomicBoolean(false)
    private val shutdownLatch = CountDownLatch(1)
    private val ids = AtomicLong(0L)
    private val syncedSeq = AtomicLong(0L)
    private val latestChangedSeq = AtomicLong(0L)
    private val deltaScheduled = AtomicBoolean(false)

    /**
     * 增量线程发出去的拉取次数和已经派发完的次数（拉不到的也算完）。中枢答增量和发事件不在同一个 goroutine 上写管道，事件那行可能先到、
     * 带的却是之后的状态；事件交出去之前先等读到它那一刻已经发出的拉取都派发完（[awaitDeltaPulls]），收的一方看到的先后才和中枢一致。
     */
    private val deltaPullsStarted = AtomicLong(0L)
    private val deltaPullsDone = AtomicLong(0L)
    private val deltaPullLock = Object()
    private val hasInitialized = AtomicBoolean(false)
    private val needsRecovery = AtomicBoolean(false)
    private val recoveryScheduled = AtomicBoolean(false)
    private val restarts = AtomicInteger(0)
    private val consecutiveFailures = AtomicInteger(0)

    private val observers = CopyOnWriteArrayList<ChildObserver>()
    private val eventListeners = CopyOnWriteArrayList<(HubEvent) -> Unit>()
    private val deltaListeners = CopyOnWriteArrayList<(HubDelta) -> Unit>()

    private val callbackPool: ExecutorService = Executors.newCachedThreadPool { r ->
        Thread(r, "zeta-hub-cb").apply { isDaemon = true }
    }
    private val deltaExecutor: ExecutorService = Executors.newSingleThreadExecutor { r ->
        Thread(r, "zeta-hub-delta").apply { isDaemon = true }
    }
    private val eventExecutor: ExecutorService = Executors.newSingleThreadExecutor { r ->
        Thread(r, "zeta-hub-event").apply { isDaemon = true }
    }
    private val recoveryExecutor: ExecutorService = Executors.newSingleThreadExecutor { r ->
        Thread(r, "zeta-hub-recover").apply { isDaemon = true }
    }

    /** 已发生的异常重启并恢复次数。 */
    val restartCount: Int
        get() = restarts.get()

    /** 当前已同步到的最新状态序号。 */
    val stateSeq: Long
        get() = syncedSeq.get()

    /** 当前是否有存活子进程。 */
    val isRunning: Boolean
        get() = currentChild() != null

    /** 当前存活子进程的 PID；未启动或已退出时为 null。 */
    fun currentPid(): Long? = currentChild()?.pid?.takeIf { it > 0L }

    fun addObserver(observer: ChildObserver) {
        observers.addIfAbsent(observer)
    }

    fun removeObserver(observer: ChildObserver) {
        observers.remove(observer)
    }

    fun addEventListener(listener: (HubEvent) -> Unit) {
        eventListeners.addIfAbsent(listener)
    }

    fun removeEventListener(listener: (HubEvent) -> Unit) {
        eventListeners.remove(listener)
    }

    fun addDeltaListener(listener: (HubDelta) -> Unit) {
        deltaListeners.addIfAbsent(listener)
    }

    fun removeDeltaListener(listener: (HubDelta) -> Unit) {
        deltaListeners.remove(listener)
    }

    /** 显式启动子进程并完成 `hello` + `init` 握手，返回子进程 PID。 */
    fun start(): Long = ensureRunning().pid

    /** 调用 `hub/mobile` 方法（经 `zeta-hub` `method:"call"`）。 */
    fun call(
        method: String,
        params: JsonObject = JsonObject(emptyMap()),
        timeoutMs: Long = DEFAULT_CALL_TIMEOUT_MS,
    ): JsonElement {
        val active = ensureRunning()
        val id = ids.incrementAndGet()
        val reply = active.request(id, ZetaHubProtocol.encodeCall(id, method, params), timeoutMs)
        return extractCallResult(reply)
    }

    /** 拉取全量状态快照，并更新内部跟踪的 [stateSeq]。 */
    fun stateSnapshot(timeoutMs: Long = DEFAULT_CALL_TIMEOUT_MS): JsonObject {
        val obj = call("state.snapshot", timeoutMs = timeoutMs).jsonObject
        obj.long("seq")?.let(::advanceSyncedSeq)
        return obj
    }

    /** 拉取自 [since] 以来的状态增量（落后或切换会话时服务端自动返回 `full: true` + `state`）。 */
    fun stateDelta(since: Long, timeoutMs: Long = DEFAULT_CALL_TIMEOUT_MS): JsonObject {
        val params = buildJsonObject { put("since", since) }
        val obj = call("state.delta", params, timeoutMs).jsonObject
        obj.long("seq")?.let(::advanceSyncedSeq)
        return obj
    }

    /** 断开所有远程连接（例如网络切换时调用）；子进程未运行时跳过。 */
    override fun dropAll() = dropAll(DEFAULT_CONTROL_TIMEOUT_MS)

    fun dropAll(timeoutMs: Long) {
        val active = currentChild() ?: return
        val id = ids.incrementAndGet()
        runCatching { active.request(id, ZetaHubProtocol.encodeSimple(id, "drop_all"), timeoutMs) }
    }

    /** 清除子进程缓存的导入私钥并断开相关连接；子进程未运行时跳过。 */
    override fun dropKey(keyId: String) = dropKey(keyId, DEFAULT_CONTROL_TIMEOUT_MS)

    fun dropKey(keyId: String, timeoutMs: Long) {
        if (keyId.isEmpty()) return
        val active = currentChild() ?: return
        val id = ids.incrementAndGet()
        runCatching { active.request(id, ZetaHubProtocol.encodeDropKey(id, keyId), timeoutMs) }
    }

    /** 通知运行中的 `zeta-hub` 更新界面语言并重新向已连接核心上报 `core.client`；子进程未运行时跳过。 */
    fun setLang(lang: String, timeoutMs: Long = DEFAULT_CONTROL_TIMEOUT_MS) {
        val active = currentChild() ?: return
        val id = ids.incrementAndGet()
        runCatching { active.request(id, ZetaHubProtocol.encodeSetLang(id, lang), timeoutMs) }
    }

    override fun probe(
        target: String,
        via: RemoteHost.Via,
        expectedHostKey: String?,
        key: String?,
    ): RemoteHosts.Probe {
        val params = buildJsonObject {
            put("target", target)
            put("via", via.key)
            if (!expectedHostKey.isNullOrEmpty()) put("expected", expectedHostKey)
            if (!key.isNullOrEmpty()) put("key", key)
        }
        val reply = runCatching {
            call("probe.via", params, timeoutMs = PROBE_TIMEOUT_MS).jsonObject
        }
            .getOrElse {
                return RemoteHosts.Probe.Failed(it.message ?: Strings.coreNotConnected())
            }
        val hostKey = reply.str("host_key")?.ifEmpty { null }
        if (reply.flag("host_key_changed") && hostKey != null) {
            return RemoteHosts.Probe.HostKeyChanged(hostKey)
        }
        return RemoteHosts.Probe.Ok(
            home = reply.str("home").orEmpty(),
            claude = reply.str("claude").orEmpty(),
            system = reply.str("system").orEmpty(),
            hostKey = hostKey,
            hostname = reply.str("hostname")?.ifEmpty { null },
            agy = reply.str("agy").orEmpty(),
            matchedKey = key?.ifEmpty { null },
        )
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
            active.request(id, ZetaHubProtocol.encodeParseKey(id, keyText, passphrase), timeoutMs)
        }
            .getOrElse {
                return KeyParseResult.Failed(it.message ?: Strings.sshNoResponse())
            }
        return ZetaHubProtocol.decodeParseKey(answer)
    }

    /** 交由 Go 共用纯函数解析 `ssh -G` 与 `ssh-keygen -F` 输出。 */
    override fun parseSshConfig(
        target: String,
        sshGOutput: String,
        home: String,
        localUser: String,
        knownHostsOutput: String,
    ): SshConfigParsed =
        parseSshConfig(
            target,
            sshGOutput,
            home,
            localUser,
            knownHostsOutput,
            DEFAULT_CONTROL_TIMEOUT_MS,
        )

    fun parseSshConfig(
        target: String,
        sshGOutput: String = "",
        home: String = "",
        localUser: String = "",
        knownHostsOutput: String = "",
        timeoutMs: Long = DEFAULT_CONTROL_TIMEOUT_MS,
    ): SshConfigParsed {
        val active = runCatching {
            ensureRunning()
        }
            .getOrElse {
                return SshConfigParsed(problem = it.message ?: Strings.sshNoResponse())
            }
        val id = ids.incrementAndGet()
        val answer = runCatching {
            active.request(
                id,
                ZetaHubProtocol.encodeParseSshConfig(
                    id,
                    target,
                    sshGOutput,
                    home,
                    localUser,
                    knownHostsOutput,
                ),
                timeoutMs,
            )
        }
            .getOrElse {
                return SshConfigParsed(problem = it.message ?: Strings.sshNoResponse())
            }
        return ZetaHubProtocol.decodeParseSshConfig(answer)
    }

    /** 在内存里用候选私钥（加可选密钥库与 Zeta 密钥）探测主机并校验指纹。 */
    override fun probeCandidates(
        target: String,
        command: String,
        linuxName: String,
        timeZone: String,
        trustedHostKeys: List<String>,
        acceptHostKey: String?,
        candidates: List<MemoryKeyCandidate>,
        includeStore: Boolean,
        timeoutMs: Long,
    ): CandidateProbeReply {
        val active = runCatching {
            ensureRunning()
        }
            .getOrElse {
                return CandidateProbeReply(problem = it.message ?: Strings.sshNoResponse())
            }
        val id = ids.incrementAndGet()
        val answer = runCatching {
            active.request(
                id,
                ZetaHubProtocol.encodeProbeCandidates(
                    id,
                    target,
                    command,
                    linuxName,
                    timeZone,
                    trustedHostKeys,
                    acceptHostKey,
                    candidates,
                    includeStore,
                    timeoutMs,
                ),
                timeoutMs + 60_000L,
            )
        }
            .getOrElse {
                return CandidateProbeReply(
                    problem = it.message ?: Strings.sshNoResponse(),
                )
            }
        return ZetaHubProtocol.decodeProbeCandidates(answer)
    }

    /** 优雅关闭 `zeta-hub`：发送 `shutdown` 并等待进程退出，彻底清理资源，关闭后不再触发自动重启。 */
    fun shutdown() {
        if (!closed.compareAndSet(false, true)) return
        shutdownLatch.countDown()
        val existing = synchronized(stateLock) { child.also { child = null } }
        existing?.stopGracefully()
        callbackPool.shutdownNow()
        deltaExecutor.shutdownNow()
        eventExecutor.shutdownNow()
        recoveryExecutor.shutdownNow()
    }

    private fun currentChild(): Child? = child?.takeIf { it.alive && it.ready }

    private fun ensureRunning(): Child {
        if (closed.get()) throw HubException("zeta-hub is shut down")
        currentChild()?.let {
            return it
        }
        return startAndInit()
    }

    private fun startAndInit(): Child {
        var startedPid = 0L
        var recoveredSnapshot: JsonObject? = null
        var recoveredCount = 0
        val created: Child =
            synchronized(startLock) {
                if (closed.get()) throw HubException("zeta-hub is shut down")
                currentChild()?.let {
                    return it
                }
                val spawned = Child(program())
                try {
                    spawned.handshake()
                    initializeChild(spawned)
                    val recovering = needsRecovery.compareAndSet(true, false)
                    val snapshot = if (recovering) fetchSnapshot(spawned) else null
                    if (closed.get()) {
                        spawned.discard()
                        throw HubException("zeta-hub is shut down")
                    }
                    spawned.ready = true
                    synchronized(stateLock) { child = spawned }
                    hasInitialized.set(true)
                    startedPid = spawned.pid
                    if (snapshot != null) {
                        recoveredCount = restarts.incrementAndGet()
                        recoveredSnapshot = snapshot
                    }
                    spawned
                } catch (e: Throwable) {
                    spawned.abandon()
                    throw e
                }
            }
        if (startedPid > 0L) {
            exitLog.started(startedPid)
            observers.forEach { runCatching { it.onStarted(startedPid) } }
        }
        recoveredSnapshot?.let { snap -> notifyRecovered(startedPid, recoveredCount, snap) }
        return created
    }

    private fun initializeChild(target: Child) {
        val id = ids.incrementAndGet()
        val reply = target.request(id, ZetaHubProtocol.encodeInit(id, initConfig()), initTimeoutMs)
        val result = extractCallResult(reply).jsonObject
        val seq = result.long("seq") ?: 0L
        if (seq > 0L) {
            syncedSeq.set(seq)
            latestChangedSeq.set(seq)
        }
    }

    private fun fetchSnapshot(target: Child): JsonObject {
        val id = ids.incrementAndGet()
        val reply =
            target.request(
                id,
                ZetaHubProtocol.encodeCall(id, "state.snapshot", JsonObject(emptyMap())),
                DEFAULT_CALL_TIMEOUT_MS,
            )
        val snapshot = extractCallResult(reply).jsonObject
        val seq = snapshot.long("seq") ?: 0L
        syncedSeq.set(seq)
        latestChangedSeq.set(seq)
        return snapshot
    }

    private fun notifyRecovered(pid: Long, count: Int, snapshot: JsonObject) {
        val total = exitLog.restarted()
        DiagLog.info(DiagTopic.App, "zeta-hub 已自动恢复 pid=$pid，本次运行第 $count 次，累计 $total 次")
        runCatching { onRecovered?.invoke(snapshot) }
        observers.forEach { runCatching { it.onRecovered(pid, count, snapshot) } }
    }

    private fun onChildLost(lostChild: Child, exit: HubExit) {
        val wasActive =
            synchronized(stateLock) {
                if (child === lostChild) {
                    child = null
                    true
                } else {
                    false
                }
            }
        recordExit(exit)
        // 起来很快又退出的与启动失败同样退避；启动中退出的由重启循环计数
        if (exit.started) {
            if (exit.uptimeMs >= STABLE_UPTIME_MS) consecutiveFailures.set(0)
            else consecutiveFailures.incrementAndGet()
        }
        observers.forEach { runCatching { it.onExited(exit.pid, exit) } }
        if (!closed.get() && autoRestart && (wasActive || hasInitialized.get())) {
            needsRecovery.set(true)
            scheduleRecovery()
        }
    }

    private fun recordExit(exit: HubExit) {
        val total = exitLog.record(exit)
        val level =
            when (exit.kind) {
                HubExitKind.GoPanic,
                HubExitKind.Error -> DiagLevel.Error
                else -> DiagLevel.Warn
            }
        DiagLog.log(level, DiagTopic.App, HubExits.logMessage(exit, total))
    }

    /** 下一次重启前要等多久（测试用来确认退避在累加）。 */
    internal val nextRestartDelayMs: Long
        get() = backoffMs(consecutiveFailures.get())

    private fun scheduleRecovery() {
        if (closed.get() || !recoveryScheduled.compareAndSet(false, true)) return
        runCatching { recoveryExecutor.execute(::runRecoveryLoop) }
            .onFailure { recoveryScheduled.set(false) }
    }

    private fun runRecoveryLoop() {
        try {
            while (!closed.get() && needsRecovery.get() && currentChild() == null) {
                val delay = backoffMs(consecutiveFailures.get())
                if (delay > 0L && shutdownLatch.await(delay, TimeUnit.MILLISECONDS)) return
                val attempt = runCatching { startAndInit() }
                if (attempt.isSuccess) return
                val failures = consecutiveFailures.incrementAndGet()
                val cause = attempt.exceptionOrNull()?.message.orEmpty()
                DiagLog.warn(
                    DiagTopic.App,
                    "zeta-hub 重启失败（第 $failures 次）：$cause",
                )
            }
        } finally {
            recoveryScheduled.set(false)
            if (!closed.get() && needsRecovery.get() && currentChild() == null) {
                scheduleRecovery()
            }
        }
    }

    private fun onChangedPushed(seq: Long) {
        latestChangedSeq.accumulateAndGet(seq, ::maxOf)
        scheduleDeltaSync()
    }

    private fun scheduleDeltaSync() {
        if (closed.get() || !deltaScheduled.compareAndSet(false, true)) return
        runCatching { deltaExecutor.execute(::drainDeltaSync) }
            .onFailure { deltaScheduled.set(false) }
    }

    /**
     * 拉增量直到对齐最新的 changed。拉不到（出错、答的格式不对、序号没往前走）时这一轮到此为止，等下一次 changed 再拉，不立刻重排：中枢那边一直答不对时重排会一圈圈空转。
     */
    private fun drainDeltaSync() {
        var stalled = false
        try {
            while (!closed.get() && latestChangedSeq.get() > syncedSeq.get()) {
                val active = currentChild() ?: return
                val since = syncedSeq.get()
                deltaPullsStarted.incrementAndGet()
                try {
                    val delta = fetchDelta(active, since)
                    if (delta == null) {
                        stalled = true
                        return
                    }
                    advanceSyncedSeq(delta.seq)
                    dispatchDelta(delta)
                    if (delta.seq <= since) {
                        stalled = true
                        return
                    }
                } finally {
                    markDeltaPullDone()
                }
            }
        } finally {
            deltaScheduled.set(false)
            if (
                !stalled &&
                    !closed.get() &&
                    latestChangedSeq.get() > syncedSeq.get() &&
                    currentChild() != null
            ) {
                scheduleDeltaSync()
            }
        }
    }

    /** 拉一次 [since] 以来的增量；拉不成或答的格式不对时记一条诊断日志，改取一次整份快照；快照也拿不到时是 null。 */
    private fun fetchDelta(active: Child, since: Long): HubDelta? {
        val id = ids.incrementAndGet()
        val params = buildJsonObject { put("since", since) }
        val obj = runCatching {
            val reply =
                active.request(
                    id,
                    ZetaHubProtocol.encodeCall(id, "state.delta", params),
                    DEFAULT_CALL_TIMEOUT_MS,
                )
            extractCallResult(reply).jsonObject
        }
            .getOrElse { err ->
                DiagLog.warn(
                    DiagTopic.App,
                    "拉取 zeta-hub 状态增量没成，改取整份：${err.message ?: err.javaClass.simpleName}",
                )
                return snapshotDelta(active, since)
            }
        return resolveFullDeltaIfNeeded(active, ZetaHubProtocol.decodeDelta(obj))
    }

    private fun snapshotDelta(active: Child, since: Long): HubDelta? = runCatching {
        fetchSnapshot(active)
    }
        .map { snap ->
            HubDelta(snap.long("seq") ?: 0L, since, full = true, state = snap, raw = snap)
        }
        .onFailure { err ->
            DiagLog.warn(
                DiagTopic.App,
                "拉取 zeta-hub 整份状态也没成，等下一次变化再拉：${err.message ?: err.javaClass.simpleName}",
            )
        }
        .getOrNull()

    private fun resolveFullDeltaIfNeeded(active: Child, delta: HubDelta): HubDelta {
        if (!delta.full || delta.state != null) return delta
        val snapshot = runCatching { fetchSnapshot(active) }.getOrNull() ?: return delta
        val seq = snapshot.long("seq") ?: delta.seq
        return delta.copy(seq = seq, state = snapshot)
    }

    private fun markDeltaPullDone() {
        synchronized(deltaPullLock) {
            deltaPullsDone.incrementAndGet()
            deltaPullLock.notifyAll()
        }
    }

    /** 等到第 [pulls] 次拉取派发完。一次拉取最多是一次增量加一次整份快照，各有调用超时，这里等两份超时多一点就不再等；关闭或线程被打断时也直接返回。 */
    private fun awaitDeltaPulls(pulls: Long) {
        val deadline =
            System.nanoTime() + TimeUnit.MILLISECONDS.toNanos(DEFAULT_CALL_TIMEOUT_MS * 2 + 1_000L)
        synchronized(deltaPullLock) {
            while (deltaPullsDone.get() < pulls && !closed.get()) {
                val left = TimeUnit.NANOSECONDS.toMillis(deadline - System.nanoTime())
                if (left <= 0L) return
                try {
                    deltaPullLock.wait(left)
                } catch (_: InterruptedException) {
                    Thread.currentThread().interrupt()
                    return
                }
            }
        }
    }

    private fun dispatchDelta(delta: HubDelta) {
        runCatching { onStateDelta?.invoke(delta) }
        deltaListeners.forEach { runCatching { it(delta) } }
    }

    private fun advanceSyncedSeq(seq: Long) {
        if (seq > 0L) syncedSeq.accumulateAndGet(seq, ::maxOf)
    }

    private fun extractCallResult(reply: JsonObject): JsonElement {
        val err = reply.str("error")
        if (!err.isNullOrEmpty()) throw HubException(err)
        return reply["result"] ?: JsonNull
    }

    private inner class Child(binary: File) {
        private val process: Process =
            ProcessBuilder(binary.path).redirectErrorStream(false).start()
        private val input = process.outputStream.buffered()
        private val output = process.inputStream.bufferedReader()
        private val pending = ConcurrentHashMap<Long, CompletableFuture<JsonObject>>()
        private val dead = AtomicBoolean(false)
        private val spawnedAt = System.nanoTime()

        /** 标准错误最近 [STDERR_KEEP_LINES] 行（Go 崩溃堆栈要整段留下）；只在持有它的锁时碰。 */
        private val stderrLines = ArrayDeque<String>()
        private val stderrDone = CountDownLatch(1)

        @Volatile var ready: Boolean = false
        @Volatile private var lastError: String = ""
        @Volatile var reason: String = ""

        val alive: Boolean
            get() = !dead.get()

        @Volatile
        var pid: Long = runCatching { process.pid() }.getOrDefault(0L)
            private set

        init {
            thread(name = "zeta-hub-stderr", isDaemon = true) { readStderr() }
        }

        /** 等首行 `hello` 并记下 PID，接着开始读应答；握手不成时结束进程、记退出并抛出。 */
        fun handshake() {
            val hello =
                readHelloLine()
                    ?: run {
                        val exit = abandon()
                        val detail =
                            exit?.reason?.ifEmpty { null } ?: "hello timeout or invalid handshake"
                        throw HubException(detail)
                    }
            hello.long("pid")?.takeIf { it > 0L }?.let { pid = it }
            thread(name = "zeta-hub-read", isDaemon = true) { readLoop(output) }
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

        private fun readHelloLine(): JsonObject? {
            val future =
                CompletableFuture.supplyAsync(
                    { runCatching { output.readLine() }.getOrNull() },
                    callbackPool,
                )
            val line = runCatching { future.get(helloTimeoutMs, TimeUnit.MILLISECONDS) }.getOrNull()
            val hello = line?.let { runCatching { ZetaHubProtocol.parseObject(it) }.getOrNull() }
            val valid =
                hello?.str("type") == "hello" &&
                    (hello.int("protocol") ?: ZetaHubProtocol.PROTOCOL_VERSION) ==
                        ZetaHubProtocol.PROTOCOL_VERSION
            if (!valid) {
                future.cancel(true)
                return null
            }
            return hello
        }

        fun send(message: JsonObject): Boolean =
            synchronized(input) {
                runCatching {
                    input.write((message.toString() + "\n").toByteArray(Charsets.UTF_8))
                    input.flush()
                }
                    .isSuccess
            }

        fun request(id: Long, message: JsonObject, timeoutMs: Long): JsonObject {
            val future = CompletableFuture<JsonObject>()
            pending[id] = future
            if (!alive) {
                pending
                    .remove(id)
                    ?.completeExceptionally(HubException(reason.ifEmpty { "zeta-hub exited" }))
            } else if (!send(message)) {
                markLost()
            }
            return runCatching { future.get(timeoutMs, TimeUnit.MILLISECONDS) }
                .getOrElse { err ->
                    pending.remove(id)
                    // 等到点了：说中枢没回应（界面上看得懂），不报 TimeoutException 没有内容的原文
                    if (err is TimeoutException) throw HubException(Strings.sshNoResponse(), err)
                    val cause = err.cause ?: err
                    if (cause is HubException) throw cause
                    throw HubException(cause.message ?: Strings.sshNoResponse(), cause)
                }
        }

        private fun readLoop(reader: BufferedReader) {
            runCatching {
                while (true) {
                    val line = reader.readLine() ?: break
                    runCatching { dispatch(ZetaHubProtocol.parseObject(line)) }
                        .onFailure { err -> malformed(err, line) }
                }
            }
            markLost()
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

        private fun dispatch(message: JsonObject) {
            when (message.str("type")) {
                "reply" -> {
                    val id = message.long("id") ?: return
                    pending.remove(id)?.complete(message)
                }
                "changed" -> {
                    val seq = message.long("seq") ?: return
                    onChangedPushed(seq)
                }
                "event" -> {
                    val eventObj =
                        message["event"] as? JsonObject
                            ?: throw HubFormatException("event", "an object")
                    val event = ZetaHubProtocol.decodeEvent(eventObj)
                    dispatchEvent(event, deltaPullsStarted.get())
                }
                "key_matched" -> {
                    val hostId = message.str("host_id")
                    val keyId = message.str("key")
                    if (!hostId.isNullOrEmpty() && !keyId.isNullOrEmpty()) {
                        submitCallback { onKeyMatched?.invoke(hostId, keyId) }
                    }
                }
                "call" -> submitCallback { answerCallback(message) }
            }
        }

        /** 交出事件；先等读到它时已经发出的 [pulls] 次增量拉取派发完（见 [deltaPullsStarted]）。 */
        private fun dispatchEvent(event: HubEvent, pulls: Long) {
            runCatching {
                eventExecutor.execute {
                    awaitDeltaPulls(pulls)
                    runCatching { onEvent?.invoke(event) }
                    eventListeners.forEach { runCatching { it(event) } }
                }
            }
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
                    if (err is InvalidImportedKeyException) Strings.sshImportedKeyInvalid()
                    else err.message ?: err.javaClass.simpleName
                CallbackAnswer(error = message)
            }

        /** 标准输出断了或写不进去：先让在途请求失败，再等进程自己结束（等不到就结束它），记下退出并安排重启。 */
        fun markLost() {
            val why = lastError.ifEmpty { "zeta-hub exited" }
            reason = why
            if (!dead.compareAndSet(false, true)) return
            val wasReady = ready
            ready = false
            failAllPending(why)
            val exitedAlone = process.exitsWithin(EXIT_WAIT_MS)
            if (!exitedAlone) stopProcess()
            onChildLost(this, collectExit(wasReady, killedByZeta = !exitedAlone))
        }

        /** 启动没成（握手超时、`init` 出错、关闭中）：结束进程并记一条启动中退出；已经记过（进程自己先退出了）时返回 null。 */
        fun abandon(): HubExit? {
            if (!dead.compareAndSet(false, true)) return null
            ready = false
            val alive = process.isAlive
            stopProcess()
            val exit = collectExit(started = false, killedByZeta = alive)
            failAllPending(exit.reason.ifEmpty { "zeta-hub exited" })
            if (!closed.get()) recordExit(exit)
            return exit
        }

        /** Zeta 自己关掉不要的进程（关闭中起来的那个），不记退出。 */
        fun discard() {
            dead.set(true)
            ready = false
            terminateProcess()
        }

        private fun collectExit(started: Boolean, killedByZeta: Boolean): HubExit {
            val uptimeMs = TimeUnit.NANOSECONDS.toMillis(System.nanoTime() - spawnedAt)
            // 进程结束后标准错误很快读到头；孙进程继承了它时读不到头，最多等这么久
            stderrDone.await(STDERR_WAIT_MS, TimeUnit.MILLISECONDS)
            val lines = synchronized(stderrLines) { stderrLines.toList() }
            closeStreams()
            val code = runCatching { process.exitValue() }.getOrNull()
            val said = HubExits.reason(lines, lastError)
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
                ready = false
                reason = "zeta-hub shutdown"
                val id = ids.incrementAndGet()
                send(ZetaHubProtocol.encodeSimple(id, "shutdown"))
                runCatching { synchronized(input) { input.close() } }
                if (!process.exitsWithin(SHUTDOWN_WAIT_MS)) {
                    terminateProcess()
                }
                failAllPending(reason)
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
                if (!process.exitsWithin(DESTROY_WAIT_MS)) {
                    process.destroyForcibly()
                    process.exitsWithin(DESTROY_WAIT_MS)
                }
            }
        }

        private fun closeStreams() {
            runCatching { synchronized(input) { input.close() } }
            runCatching { process.inputStream.close() }
            runCatching { process.errorStream.close() }
        }

        private fun failAllPending(why: String) {
            val exception = HubException(why)
            pending.values.forEach { it.completeExceptionally(exception) }
            pending.clear()
        }
    }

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
        const val DEFAULT_CALL_TIMEOUT_MS = 30_000L

        /** 默认控制命令（`drop_all`/`drop_key`/`parse_key`）超时时间（毫秒）。 */
        const val DEFAULT_CONTROL_TIMEOUT_MS = 15_000L

        /**
         * 探测（probe.via）最多等多久：中枢那边每批私钥拨号最多 15 秒（client/sshlink 的 dialTimeout），连上后探测脚本再跑最多 45 秒
         * （hub/host 的 probeTimeout），签名还要经应用回调；多留一分钟，让中枢说的原因（连不上、对方不认密钥、超时）先到。
         */
        const val PROBE_TIMEOUT_MS = 45_000L + 60_000L

        private const val INITIAL_RESTART_BACKOFF_MS = 250L
        private const val MAX_RESTART_BACKOFF_MS = 5_000L
        private const val SHUTDOWN_WAIT_MS = 2_000L
        private const val DESTROY_WAIT_MS = 1_500L

        /** 起来不到这么久就退出的，按启动失败退避。 */
        const val STABLE_UPTIME_MS = 30_000L

        /** 标准输出断了以后等进程自己结束多久，过了由 Zeta 结束它。 */
        private const val EXIT_WAIT_MS = 1_500L
        private const val STDERR_WAIT_MS = 1_000L
        private const val STDERR_KEEP_LINES = 400
        private const val STDERR_MAX_LINE = 500

        /** 选择 `nativeLibraryDir` 下适配当前 ABI 的 `zeta-hub` 可执行文件。 */
        fun selectBinary(nativeLibraryDir: File): File =
            File(nativeLibraryDir, EMULATOR_LIBRARY).takeIf {
                Build.SUPPORTED_ABIS.firstOrNull() == "x86_64" && it.isFile
            } ?: File(nativeLibraryDir, LIBRARY)

        /** 退避计算：首次失败前（[failures] == 0）立即重启，连续失败指数退避上限 5 秒。 */
        internal fun backoffMs(failures: Int): Long {
            if (failures <= 0) return 0L
            val shift = (failures - 1).coerceAtMost(10)
            return minOf(MAX_RESTART_BACKOFF_MS, INITIAL_RESTART_BACKOFF_MS shl shift)
        }

        private fun defaultResolve(host: String): List<String> =
            InetAddress.getAllByName(host).mapNotNull { it.hostAddress }
    }
}
