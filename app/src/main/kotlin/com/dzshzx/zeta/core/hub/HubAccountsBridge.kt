package com.dzshzx.zeta.core.hub

import com.dzshzx.zeta.core.AccountsState
import com.dzshzx.zeta.core.ClaudeAccount
import com.dzshzx.zeta.core.ClaudeRelay
import com.dzshzx.zeta.core.ConversationHub
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.MainHandler
import com.dzshzx.zeta.core.Quota
import com.dzshzx.zeta.core.QuotaView
import com.dzshzx.zeta.core.RelayDraft
import com.dzshzx.zeta.core.RelayModel
import com.dzshzx.zeta.core.ServeError
import com.dzshzx.zeta.core.diag.DiagLog
import com.dzshzx.zeta.core.diag.DiagTopic
import com.dzshzx.zeta.core.hub.ZetaHubProtocol.flag
import com.dzshzx.zeta.core.hub.ZetaHubProtocol.objectList
import com.dzshzx.zeta.core.hub.ZetaHubProtocol.optObject
import com.dzshzx.zeta.core.relayModel
import com.dzshzx.zeta.core.str
import com.dzshzx.zeta.i18n.Strings
import java.util.concurrent.ConcurrentHashMap
import java.util.concurrent.ExecutorService
import java.util.concurrent.Executors
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicBoolean
import java.util.concurrent.atomic.AtomicLong
import java.util.concurrent.locks.ReentrantLock
import kotlin.concurrent.withLock
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.put

/** 从 `zeta-hub` 的 `accounts` RPC 解码出的单台设备单工具账号与额度补丁。 */
internal data class HubAccountsPatch(
    val loaded: Boolean,
    val state: AccountsState?,
    val working: String?,
    val problem: String?,
    val loginUrl: String?,
    val loginNotice: String?,
    val relay: String?,
    /** 中枢写好的订阅额度（`quota`）；在用中转、中枢说不显示时为 null。 */
    val quota: QuotaView?,
    /** 中枢仍在重读账号列表（`accounts.open` / `accounts.refresh` 尚未应答）。 */
    val reading: Boolean = false,
) {
    /** 该目标当前是否有异步账号、登录或额度刷新尚未收敛。 */
    val inFlight: Boolean
        get() = reading || working != null || loginUrl != null || quota?.refreshing == true
}

/** 账号、中转、登录与额度和 Go 共用中枢（`zeta-hub`）之间的命令通道抽象，便于单测替换。 */
interface AccountsHubBridge {
    fun openSettings()

    fun refreshAccounts(backend: String, harness: String, then: (AccountsState?) -> Unit)

    fun dismissProblem(backend: String, harness: String)

    fun switchAccount(backend: String, harness: String, name: String)

    fun switchRelay(backend: String, harness: String, name: String)

    fun removeAccount(backend: String, harness: String, name: String)

    fun saveAccount(backend: String, harness: String)

    fun startLogin(backend: String, harness: String)

    fun submitLoginCode(backend: String, harness: String, code: String)

    fun cancelLogin(backend: String, harness: String)

    fun saveRelay(
        backend: String,
        harness: String,
        draft: RelayDraft,
        create: Boolean,
        onDone: (String?) -> Unit,
    )

    fun removeRelay(
        backend: String,
        harness: String,
        name: String,
        onDone: (String?) -> Unit,
    )

    fun relayModels(
        backend: String,
        harness: String,
        draft: RelayDraft,
        existingRelay: Boolean,
        onDone: (Result<List<RelayModel>>) -> Unit,
    )

    fun watchQuota(backend: String, harness: String)

    fun refreshQuota(backend: String, harness: String, force: Boolean)

    /** 不问 Claude Code，只向中枢重读开着的几台的账号页：额度里相对现在的话（几分钟后重置）是中枢按读的那一刻写的。 */
    fun rereadQuota()

    fun pauseQuota(backend: String, harness: String)

    fun resumeQuota(backend: String, harness: String)

    fun closeQuota(backend: String, harness: String)

    /**
     * 退出主机 [backend] 上工具 [harness] 在用的登录（中枢 `accounts.logout`：怎么退由核心按工具定，做完中枢重读账号与额度）。
     * 阻塞到退完，别在主线程上调用；没退成时抛出，message 是原因。
     */
    fun logout(backend: String, harness: String)

    /** 异步退出主机 [backend] 上工具 [harness] 在用的登录，做完在主线程上调 [onDone]（没成时带原因）。 */
    fun logoutAsync(backend: String, harness: String, onDone: (String?) -> Unit) {
        onDone(runCatching { logout(backend, harness) }.exceptionOrNull()?.let { it.message ?: "" })
    }

    /** 界面进入或离开前台：退后台时取消节流同步并暂停被动增量同步，回到前台对观察目标补同步。 */
    fun setForeground(foreground: Boolean) {}

    fun close()
}

private data class AccountTarget(val backend: String, val harness: String)

/**
 * 将 Android 的 [com.dzshzx.zeta.core.AccountService] 与 [com.dzshzx.zeta.core.QuotaService] 桥接到 Go
 * 共用中枢 `zeta-hub`：
 * - 账号列表、切换、移除、登录（授权网址与授权码）、中转增删改与拉模型、订阅额度查询与刷新都经 `zeta-hub` RPC 执行；
 * - 监听 [ZetaHubClient] 的增量状态推送（`state.delta`）按需拉取最新 `accounts` 视图并投射至主线程。
 */
class HubAccountsBridge(
    private val hub: ConversationHub,
    private val clientProvider: () -> ZetaHubClient,
) : AccountsHubBridge {
    private val main = MainHandler()
    private val deltaLock = ReentrantLock()
    private val deltaCondition = deltaLock.newCondition()
    private val deltaEpoch = AtomicLong(0L)
    private val closed = AtomicBoolean(false)
    private val foreground = AtomicBoolean(hub.foreground)
    private val syncScheduled = AtomicBoolean(false)
    private val syncDirty = AtomicBoolean(false)
    private val watched = ConcurrentHashMap.newKeySet<AccountTarget>()
    private val paused = ConcurrentHashMap.newKeySet<AccountTarget>()
    private val inFlight = ConcurrentHashMap.newKeySet<AccountTarget>()

    private val rpcExecutor: ExecutorService = Executors.newSingleThreadExecutor { r ->
        Thread(r, "zeta-hub-accounts").apply { isDaemon = true }
    }
    private val relayExecutor: ExecutorService = Executors.newSingleThreadExecutor { r ->
        Thread(r, "zeta-hub-relays").apply { isDaemon = true }
    }

    /** 等账号重读完（[refreshAccounts]）在这条线程上，不挡 [rpcExecutor] 上排着的操作。 */
    private val readExecutor: ExecutorService = Executors.newSingleThreadExecutor { r ->
        Thread(r, "zeta-hub-accounts-read").apply { isDaemon = true }
    }

    private val throttledSyncScheduled = AtomicBoolean(false)
    private val throttledSyncTask = Runnable {
        throttledSyncScheduled.set(false)
        if (!closed.get() && foreground.get() && hasActiveInFlight()) {
            scheduleSyncWatched()
        }
    }

    private val deltaListener: (HubDelta) -> Unit = { delta ->
        if (!closed.get()) {
            notifyDeltaSignal()
            if (foreground.get()) onForegroundDelta(delta)
        }
    }

    private fun onForegroundDelta(delta: HubDelta) {
        when {
            mayAffectAccounts(delta) -> {
                cancelThrottledSync()
                scheduleSyncWatched()
            }
            hasActiveInFlight() && throttledSyncScheduled.compareAndSet(false, true) ->
                main.postDelayed(throttledSyncTask, THROTTLED_SYNC_MS)
        }
    }

    /** 只对全量对齐、设备变化或无载荷推进（账号变更广播）触发账号页同步，跳过聊天/会话等无关增量。 */
    private fun mayAffectAccounts(delta: HubDelta): Boolean {
        if (delta.full) return true
        val keys = delta.raw.keys
        return "devices" in keys || keys.all { it in EMPTY_DELTA_KEYS }
    }

    private fun hasActiveInFlight(): Boolean = inFlight.any { it !in paused }

    private fun cancelThrottledSync() {
        throttledSyncScheduled.set(false)
        main.removeCallbacks(throttledSyncTask)
    }

    private val binding = HubClientBinding(closed, clientProvider, deltaListener = deltaListener)

    /** 将监听挂到已创建的 [client] 上（幂等，不主动拉起子进程）。 */
    fun bindClient(client: ZetaHubClient) = binding.bind(client)

    /** 等待已排队的账号与中转 RPC 执行完毕（供测试确定性等待）。 */
    fun flush(timeoutMs: Long = 10_000L) {
        if (closed.get()) return
        runCatching { rpcExecutor.submit {}.get(timeoutMs, TimeUnit.MILLISECONDS) }
        runCatching { relayExecutor.submit {}.get(timeoutMs, TimeUnit.MILLISECONDS) }
        runCatching { readExecutor.submit {}.get(timeoutMs, TimeUnit.MILLISECONDS) }
    }

    override fun openSettings() {
        submitRpc("settings.open")
    }

    override fun refreshAccounts(
        backend: String,
        harness: String,
        then: (AccountsState?) -> Unit,
    ) {
        val target = track(backend, harness)
        if (closed.get()) {
            main.post { then(null) }
            return
        }
        runCatching {
            readExecutor.execute {
                val client = binding.obtain()
                if (client == null) {
                    main.post { then(null) }
                    return@execute
                }
                runCatching { client.call("accounts.open", targetParams(target)) }
                val patch = awaitAccountsRead(client, target)
                main.post {
                    patch?.let { applyPatch(target, it) }
                    then(patch?.state)
                }
            }
        }
            .onFailure { main.post { then(null) } }
    }

    override fun dismissProblem(backend: String, harness: String) {
        val target = track(backend, harness)
        submitRpc("accounts.dismiss", targetParams(target), target)
    }

    override fun switchAccount(backend: String, harness: String, name: String) {
        val target = track(backend, harness)
        submitRpc(
            "accounts.switch",
            buildJsonObject {
                putTarget(target)
                put("name", name)
            },
            target,
        )
    }

    override fun switchRelay(backend: String, harness: String, name: String) {
        val target = track(backend, harness)
        submitRpc(
            "relay.switch",
            buildJsonObject {
                putTarget(target)
                put("name", name)
            },
            target,
        )
    }

    override fun removeAccount(backend: String, harness: String, name: String) {
        val target = track(backend, harness)
        submitRpc(
            "accounts.remove",
            buildJsonObject {
                putTarget(target)
                put("name", name)
            },
            target,
        )
    }

    override fun saveAccount(backend: String, harness: String) {
        val target = track(backend, harness)
        submitRpc("accounts.save", targetParams(target), target)
    }

    override fun startLogin(backend: String, harness: String) {
        val target = track(backend, harness)
        submitRpc("accounts.login", targetParams(target), target)
    }

    override fun submitLoginCode(backend: String, harness: String, code: String) {
        val target = track(backend, harness)
        submitRpc(
            "accounts.code",
            buildJsonObject {
                putTarget(target)
                put("code", code)
            },
            target,
        )
    }

    override fun cancelLogin(backend: String, harness: String) {
        val target = track(backend, harness)
        submitRpc("accounts.cancel", targetParams(target), target)
    }

    override fun saveRelay(
        backend: String,
        harness: String,
        draft: RelayDraft,
        create: Boolean,
        onDone: (String?) -> Unit,
    ) {
        val target = track(backend, harness)
        submitRelayTask {
            val error = runSaveRelay(target, draft, create)
            main.post { onDone(error) }
        }
    }

    override fun removeRelay(
        backend: String,
        harness: String,
        name: String,
        onDone: (String?) -> Unit,
    ) {
        val target = track(backend, harness)
        submitRelayTask {
            val error = runRemoveRelay(target, name)
            main.post { onDone(error) }
        }
    }

    override fun relayModels(
        backend: String,
        harness: String,
        draft: RelayDraft,
        existingRelay: Boolean,
        onDone: (Result<List<RelayModel>>) -> Unit,
    ) {
        val target = track(backend, harness)
        submitRelayTask {
            val result = runRelayModels(target, draft, existingRelay)
            main.post { onDone(result) }
        }
    }

    override fun watchQuota(backend: String, harness: String) {
        val target = track(backend, harness)
        paused.remove(target)
        submitRpc("accounts.open", targetParams(target), target)
    }

    override fun refreshQuota(backend: String, harness: String, force: Boolean) {
        val target = track(backend, harness)
        paused.remove(target)
        submitRpc(
            "accounts.refresh",
            buildJsonObject {
                putTarget(target)
                put("force", force)
            },
            target,
        )
    }

    override fun rereadQuota() = scheduleSyncWatched()

    override fun pauseQuota(backend: String, harness: String) {
        paused += AccountTarget(backend, Harnesses.normalize(harness))
    }

    override fun resumeQuota(backend: String, harness: String) {
        val target = AccountTarget(backend, Harnesses.normalize(harness))
        if (paused.remove(target) && target in watched) {
            submitRpc("accounts.open", targetParams(target), target)
        }
    }

    override fun setForeground(foreground: Boolean) {
        if (foreground) {
            if (this.foreground.compareAndSet(false, true) && activeTargets().isNotEmpty()) {
                scheduleSyncWatched()
            }
        } else {
            this.foreground.set(false)
            syncDirty.set(false)
            cancelThrottledSync()
        }
    }

    override fun closeQuota(backend: String, harness: String) {
        val target = AccountTarget(backend, Harnesses.normalize(harness))
        paused.remove(target)
        watched.remove(target)
        inFlight.remove(target)
    }

    override fun close() {
        if (!closed.compareAndSet(false, true)) return
        cancelThrottledSync()
        notifyDeltaSignal()
        binding.unbind()
        rpcExecutor.shutdownNow()
        relayExecutor.shutdownNow()
        readExecutor.shutdownNow()
    }

    override fun logout(backend: String, harness: String) {
        clientProvider()
            .call("accounts.logout", targetParams(track(backend, harness)), LOGOUT_TIMEOUT_MS)
    }

    override fun logoutAsync(backend: String, harness: String, onDone: (String?) -> Unit) {
        if (closed.get()) return
        runCatching {
            rpcExecutor.execute {
                val err = runCatching {
                    logout(backend, harness)
                }
                    .exceptionOrNull()
                    ?.let { it.message?.ifBlank { null } ?: Strings.coreFailed() }
                main.post { onDone(err) }
            }
        }
    }

    private fun track(backend: String, harness: String): AccountTarget =
        AccountTarget(backend, Harnesses.normalize(harness)).also { watched += it }

    private fun submitRpc(
        method: String,
        params: JsonObject = JsonObject(emptyMap()),
        syncTarget: AccountTarget? = null,
    ) {
        if (closed.get()) return
        runCatching {
            rpcExecutor.execute {
                val client = binding.obtain() ?: return@execute
                runCatching { client.call(method, params) }
                    .onFailure { err ->
                        DiagLog.warn(
                            DiagTopic.App,
                            "zeta-hub 账号调用 $method 失败：${err.message ?: err.javaClass.simpleName}",
                        )
                    }
                if (syncTarget != null) {
                    val patch = fetchPatch(client, syncTarget)
                    if (patch != null) main.post { applyPatch(syncTarget, patch) }
                }
            }
        }
    }

    private fun submitRelayTask(block: () -> Unit) {
        if (closed.get()) return
        runCatching { relayExecutor.execute(block) }
    }

    private fun runSaveRelay(
        target: AccountTarget,
        draft: RelayDraft,
        create: Boolean,
    ): String? {
        val client = binding.obtain() ?: return Strings.coreNoLinuxEnv()
        val editName = if (create) "" else draft.name.trim()
        return runCatching {
                client.call(
                    "relay.edit",
                    buildJsonObject {
                        putTarget(target)
                        put("name", editName)
                    },
                )
                client.call("relay.draft", relayDraftParams(target, draft))
                client.call("relay.save", targetParams(target))
                awaitRelaySaveDone(client, target)
            }
            .also {
                runCatching { client.call("relay.close") }
                fetchPatch(client, target)?.let { patch -> main.post { applyPatch(target, patch) } }
            }
            .fold(
                onSuccess = { it },
                onFailure = { it.message ?: it.javaClass.simpleName },
            )
    }

    private fun awaitRelaySaveDone(client: ZetaHubClient, target: AccountTarget): String? {
        val deadline = System.currentTimeMillis() + RELAY_OP_TIMEOUT_MS
        while (!closed.get()) {
            val epoch = deltaEpoch.get()
            val raw = client.call("accounts", targetParams(target)).jsonObject
            val draftObj = raw.optObject("draft")
            if (draftObj?.flag("saved") == true) return null
            val working = raw.str("working").orEmpty()
            val problem = raw.str("problem").orEmpty()
            if (working.isEmpty()) {
                if (problem.isNotEmpty()) return problem
                if (draftObj == null || !draftObj.flag("ready")) {
                    return Strings.coreAccountsBadReply()
                }
            }
            if (!waitNextDelta(epoch, deadline)) return Strings.coreHelperTimeout()
        }
        return Strings.coreHelperTimeout()
    }

    private fun runRemoveRelay(target: AccountTarget, name: String): String? {
        val client = binding.obtain() ?: return Strings.coreNoLinuxEnv()
        return runCatching {
                client.call(
                    "relay.remove",
                    buildJsonObject {
                        putTarget(target)
                        put("name", name)
                    },
                )
                awaitRelayRemoveDone(client, target, name)
            }
            .also {
                fetchPatch(client, target)?.let { patch -> main.post { applyPatch(target, patch) } }
            }
            .fold(
                onSuccess = { it },
                onFailure = { it.message ?: it.javaClass.simpleName },
            )
    }

    private fun awaitRelayRemoveDone(
        client: ZetaHubClient,
        target: AccountTarget,
        name: String,
    ): String? {
        val deadline = System.currentTimeMillis() + RELAY_OP_TIMEOUT_MS
        while (!closed.get()) {
            val epoch = deltaEpoch.get()
            val raw = client.call("accounts", targetParams(target)).jsonObject
            val working = raw.str("working").orEmpty()
            val problem = raw.str("problem").orEmpty()
            if (working.isEmpty()) {
                if (problem.isNotEmpty()) return problem
                val stillExists = raw.objectList("relays").any { it.str("name") == name }
                if (!stillExists) return null
            }
            if (!waitNextDelta(epoch, deadline)) return Strings.coreHelperTimeout()
        }
        return Strings.coreHelperTimeout()
    }

    private fun runRelayModels(
        target: AccountTarget,
        draft: RelayDraft,
        existingRelay: Boolean,
    ): Result<List<RelayModel>> {
        val client = binding.obtain() ?: return Result.failure(ServeError(Strings.coreNoLinuxEnv()))
        val editName = if (existingRelay) draft.name.trim() else ""
        return runCatching {
            client.call(
                "relay.edit",
                buildJsonObject {
                    putTarget(target)
                    put("name", editName)
                },
            )
            client.call("relay.draft", relayDraftParams(target, draft))
            client.call("relay.fetch", targetParams(target))
            awaitRelayModelsDone(client, target)
        }
            .also { runCatching { client.call("relay.close") } }
    }

    private fun awaitRelayModelsDone(
        client: ZetaHubClient,
        target: AccountTarget,
    ): List<RelayModel> {
        val deadline = System.currentTimeMillis() + RELAY_OP_TIMEOUT_MS
        while (!closed.get()) {
            val epoch = deltaEpoch.get()
            val raw = client.call("accounts", targetParams(target)).jsonObject
            val draftObj =
                raw.optObject("draft") ?: throw ServeError(Strings.coreAccountsBadReply())
            if (!draftObj.flag("loading")) {
                val problem = draftObj.str("models_problem").orEmpty()
                if (problem.isNotEmpty()) throw ServeError(problem)
                if (draftObj.flag("fetched") || !draftObj.flag("can_fetch")) {
                    return draftObj.objectList("models").mapNotNull(::relayModel)
                }
            }
            if (!waitNextDelta(epoch, deadline)) throw ServeError(Strings.coreHelperTimeout())
        }
        throw ServeError(Strings.coreHelperTimeout())
    }

    /**
     * 等 accounts.open 发出的重读答回来（accounts 的 reading 变假），返回那时的账号页：账号已是重读到的（读失败时是原来的）。 读不到账号页时是 null；等了
     * [READ_TIMEOUT_MS] 还没读完时返回最后读到的。
     */
    private fun awaitAccountsRead(client: ZetaHubClient, target: AccountTarget): HubAccountsPatch? {
        val deadline = System.currentTimeMillis() + READ_TIMEOUT_MS
        var last: HubAccountsPatch? = null
        while (!closed.get()) {
            val epoch = deltaEpoch.get()
            val raw = readAccounts(client, target) ?: return last
            val patch = decodeAccounts(raw) ?: return last
            recordPatchState(target, patch)
            last = patch
            if (!patch.reading || !waitNextDelta(epoch, deadline)) return last
        }
        return last
    }

    private fun waitNextDelta(seenEpoch: Long, deadline: Long): Boolean {
        val stepDeadline = (System.currentTimeMillis() + FALLBACK_POLL_MS).coerceAtMost(deadline)
        deltaLock.withLock {
            while (deltaEpoch.get() == seenEpoch && !closed.get()) {
                val remaining = stepDeadline - System.currentTimeMillis()
                if (remaining <= 0L) break
                runCatching { deltaCondition.await(remaining, TimeUnit.MILLISECONDS) }
            }
        }
        return !closed.get() && System.currentTimeMillis() < deadline
    }

    private fun notifyDeltaSignal() {
        deltaEpoch.incrementAndGet()
        deltaLock.withLock { deltaCondition.signalAll() }
    }

    private fun scheduleSyncWatched() {
        if (closed.get() || !foreground.get() || activeTargets().isEmpty()) return
        syncDirty.set(true)
        if (!syncScheduled.compareAndSet(false, true)) return
        runCatching { rpcExecutor.execute(::drainSyncWatched) }
            .onFailure { syncScheduled.set(false) }
    }

    private fun drainSyncWatched() {
        try {
            while (!closed.get() && foreground.get() && syncDirty.compareAndSet(true, false)) {
                val client = binding.client ?: return
                for (target in activeTargets()) {
                    if (closed.get() || !foreground.get()) return
                    val patch = fetchPatch(client, target) ?: continue
                    main.post { applyPatch(target, patch) }
                }
            }
        } finally {
            syncScheduled.set(false)
            if (
                syncDirty.get() && !closed.get() && foreground.get() && activeTargets().isNotEmpty()
            ) {
                scheduleSyncWatched()
            }
        }
    }

    private fun activeTargets(): List<AccountTarget> = watched.filter { it !in paused }

    private fun fetchPatch(client: ZetaHubClient, target: AccountTarget): HubAccountsPatch? =
        readAccounts(client, target)?.let(::decodeAccounts)?.also { recordPatchState(target, it) }

    private fun recordPatchState(target: AccountTarget, patch: HubAccountsPatch) {
        if (patch.inFlight) inFlight += target else inFlight.remove(target)
    }

    /** 解账号页；格式不对时记一条诊断日志、这一份不用（不当成没有账号把界面清空），返回 null。 */
    private fun decodeAccounts(raw: JsonObject): HubAccountsPatch? = runCatching {
        HubAccountsDecoder.decode(raw)
    }
        .onFailure { err -> DiagLog.warn(DiagTopic.App, "zeta-hub 账号页的应答格式不对：${err.message}") }
        .getOrNull()

    /**
     * 读一次 [target] 的账号页；读不到时是 null。调用出错（设备断开等，中枢说了原因）照常跳过，应答格式不对（不是对象）记一条诊断日志：
     * 那是两边对不上，不当成没有账号页悄悄过去。
     */
    private fun readAccounts(client: ZetaHubClient, target: AccountTarget): JsonObject? =
        runCatching {
            client.call("accounts", targetParams(target)).jsonObject
        }
        .onFailure { err ->
            if (err !is HubException) {
                DiagLog.warn(
                    DiagTopic.App,
                    "zeta-hub 账号页的应答格式不对：${err.message ?: err.javaClass.simpleName}",
                )
            }
        }
        .getOrNull()

    private fun applyPatch(target: AccountTarget, patch: HubAccountsPatch) {
        if (closed.get() || target.backend !in hub.backends) return
        hub.accounts(target.backend, target.harness).applyHubPatch(patch)
        hub.quota(target.backend, target.harness).applyHubPatch(patch)
    }

    private fun targetParams(target: AccountTarget): JsonObject = buildJsonObject {
        putTarget(target)
    }

    private fun relayDraftParams(target: AccountTarget, draft: RelayDraft): JsonObject =
        buildJsonObject {
            putTarget(target)
            put("name", draft.name.trim())
            put("base_url", draft.baseUrl.trim())
            put("key", draft.key)
            put("model", draft.model.trim())
        }

    private fun kotlinx.serialization.json.JsonObjectBuilder.putTarget(target: AccountTarget) {
        put("id", target.backend)
        put("harness", target.harness)
    }

    companion object {
        private const val RELAY_OP_TIMEOUT_MS = 60_000L

        /** 退出登录最多等多久：中枢等核心最多约 2 分钟（hub/mobile 的 logoutTimeout），这里多留一点。 */
        private const val LOGOUT_TIMEOUT_MS = 150_000L

        /** 等账号重读完最多多久：中枢读一次账号最多等 2 分钟（hub/accounts 的 opTimeout），界面不等那么久，到点用读到的。 */
        private const val READ_TIMEOUT_MS = 60_000L

        /** 未收到新 delta 时的兜底重查间隔，避免 100ms 级别高频空转 RPC。 */
        private const val FALLBACK_POLL_MS = 2_000L

        /** 有账号或额度操作在途时，非空增量合并携带变更的节流同步间隔。 */
        private const val THROTTLED_SYNC_MS = 1_500L
        private val EMPTY_DELTA_KEYS = setOf("seq", "base_seq", "full")
    }
}

/** 将 `hub/mobile` 的 `accounts` JSON 解码为 [HubAccountsPatch]。 */
internal object HubAccountsDecoder {
    fun decode(obj: JsonObject): HubAccountsPatch {
        val loaded = obj.flag("loaded")
        val state = if (loaded) decodeState(obj) else null
        val loginObj = obj.optObject("login")
        val relay = obj.str("relay")?.ifBlank { null }
        return HubAccountsPatch(
            loaded = loaded,
            state = state,
            working = obj.str("working")?.ifBlank { null },
            problem = obj.str("problem")?.ifBlank { null },
            loginUrl = loginObj?.str("url")?.ifBlank { null },
            loginNotice = loginObj?.str("notice")?.ifBlank { null },
            relay = relay,
            quota = if (relay == null) Quota.fromHub(obj.optObject("quota")) else null,
            reading = obj.flag("reading"),
        )
    }

    private fun decodeState(obj: JsonObject): AccountsState {
        val rows = obj.objectList("accounts")
        val accounts = rows.map(::decodeAccount)
        val currentRow =
            rows.firstOrNull { it.flag("current") }?.let(::decodeAccount)
                ?: obj.optObject("current_account")?.let(::decodeAccount)
        val relays = obj.objectList("relays").mapNotNull(::decodeRelay)
        return AccountsState(
            current = currentRow,
            all = accounts,
            blocker = obj.str("blocker")?.ifBlank { null },
            relays = relays,
        )
    }

    private fun decodeAccount(obj: JsonObject): ClaudeAccount {
        val email = obj.str("email").orEmpty()
        val displayName =
            obj.str("display_name")?.ifEmpty { null }
                ?: obj.str("title").orEmpty().takeUnless { it == email || it == obj.str("name") }
                ?: ""
        return ClaudeAccount(
            id = obj.str("name").orEmpty(),
            email = email,
            organization = obj.str("organization").orEmpty(),
            displayName = displayName,
            subscription = obj.str("subscription").orEmpty(),
            planName = obj.str("plan").orEmpty(),
            expired = obj.flag("expired"),
        )
    }

    private fun decodeRelay(obj: JsonObject): ClaudeRelay? {
        val name = obj.str("name")?.ifBlank { null } ?: return null
        return ClaudeRelay(
            name = name,
            baseUrl = obj.str("baseUrl").orEmpty(),
            model = obj.str("model").orEmpty(),
            hasKey = obj.flag("hasKey"),
            keyEditable = obj.flag("keyEditable"),
            current = obj.flag("current"),
        )
    }
}
