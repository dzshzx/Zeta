package com.dzshzx.zeta.core.hub

import com.dzshzx.zeta.core.AccountsState
import com.dzshzx.zeta.core.AccountsStore
import com.dzshzx.zeta.core.DeviceSettingsStore
import com.dzshzx.zeta.core.Harnesses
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
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicBoolean
import java.util.concurrent.atomic.AtomicLong
import java.util.concurrent.locks.ReentrantLock
import kotlin.concurrent.withLock
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonObjectBuilder
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.put

private data class AccountsTargetKey(val backend: String, val harness: String)

/** 合并进统一 [HubBridge] 的账号、中转与额度操作子模块：复用 [HubBridgeRuntime] 共享工作池上的三条轻量串行桶，不再独占常驻线程与重复监听。 */
class HubAccountsOps
internal constructor(
    private val accounts: AccountsStore?,
    private val deviceSettings: DeviceSettingsStore?,
    isForeground: () -> Boolean,
    private val runtime: HubBridgeRuntime,
) {
    private val deltaLock = ReentrantLock()
    private val deltaCondition = deltaLock.newCondition()
    private val deltaEpoch = AtomicLong(0L)
    private val foreground = AtomicBoolean(isForeground())
    private val syncScheduled = AtomicBoolean(false)
    private val syncDirty = AtomicBoolean(false)
    private val watched = ConcurrentHashMap.newKeySet<AccountsTargetKey>()
    private val paused = ConcurrentHashMap.newKeySet<AccountsTargetKey>()

    private val rpcLane = runtime.newLane()
    private val relayLane = runtime.newLane()
    private val readLane = runtime.newLane()

    fun onDelta(delta: HubDelta) {
        if (runtime.closed.get()) return
        notifyDeltaSignal()
        if (foreground.get() && mayAffectAccounts(delta)) {
            scheduleSyncWatched()
        }
    }

    fun onClosed() {
        notifyDeltaSignal()
    }

    private fun mayAffectAccounts(delta: HubDelta): Boolean {
        if (delta.full) return true
        val wire = delta.wire
        if (wire != null) return wire.devices.isPresent || wire.accountsChanged
        return "devices" in delta.raw || delta.raw.flag("accounts_changed")
    }

    fun openSettings() {
        submitRpc("settings.open")
    }

    fun refreshAccounts(
        backend: String,
        harness: String,
        then: (AccountsState?) -> Unit,
    ) {
        val target = track(backend, harness)
        if (runtime.closed.get()) {
            runtime.main.post { then(null) }
            return
        }
        val queued =
            runtime.executeTracked(readLane) {
                val client = runtime.obtainClient()
                if (client == null) {
                    runtime.main.post { then(null) }
                    return@executeTracked
                }
                runCatching { client.call("accounts.open", targetParams(target)) }
                val patch = awaitAccountsRead(client, target)
                runtime.main.post {
                    patch?.let { applyPatch(target, it) }
                    then(patch?.state)
                }
            }
        if (!queued) runtime.main.post { then(null) }
    }

    fun dismissProblem(backend: String, harness: String) {
        val target = track(backend, harness)
        submitRpc("accounts.dismiss", targetParams(target), target)
    }

    fun switchAccount(backend: String, harness: String, name: String) {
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

    fun switchRelay(backend: String, harness: String, name: String) {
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

    fun removeAccount(backend: String, harness: String, name: String) {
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

    fun saveAccount(backend: String, harness: String) {
        val target = track(backend, harness)
        submitRpc("accounts.save", targetParams(target), target)
    }

    fun startLogin(backend: String, harness: String) {
        val target = track(backend, harness)
        submitRpc("accounts.login", targetParams(target), target)
    }

    fun submitLoginCode(backend: String, harness: String, code: String) {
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

    fun cancelLogin(backend: String, harness: String) {
        val target = track(backend, harness)
        submitRpc("accounts.cancel", targetParams(target), target)
    }

    fun saveRelay(
        backend: String,
        harness: String,
        draft: RelayDraft,
        create: Boolean,
        onDone: (String?) -> Unit,
    ) {
        val target = track(backend, harness)
        submitRelayTask {
            val error = runSaveRelay(target, draft, create)
            runtime.main.post { onDone(error) }
        }
    }

    fun removeRelay(
        backend: String,
        harness: String,
        name: String,
        onDone: (String?) -> Unit,
    ) {
        val target = track(backend, harness)
        submitRelayTask {
            val error = runRemoveRelay(target, name)
            runtime.main.post { onDone(error) }
        }
    }

    fun relayModels(
        backend: String,
        harness: String,
        draft: RelayDraft,
        existingRelay: Boolean,
        onDone: (Result<List<RelayModel>>) -> Unit,
    ) {
        val target = track(backend, harness)
        submitRelayTask {
            val result = runRelayModels(target, draft, existingRelay)
            runtime.main.post { onDone(result) }
        }
    }

    fun watchQuota(backend: String, harness: String) {
        val target = track(backend, harness)
        paused.remove(target)
        submitRpc("accounts.open", targetParams(target), target)
    }

    fun consumeResetCredit(backend: String, harness: String, key: String) {
        val target = track(backend, harness)
        submitRpc(
            "accounts.consumeResetCredit",
            buildJsonObject {
                putTarget(target)
                put("key", key)
            },
            target,
        )
    }

    fun refreshQuota(backend: String, harness: String, force: Boolean) {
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

    fun rereadQuota() = scheduleSyncWatched()

    fun pauseQuota(backend: String, harness: String) {
        paused += AccountsTargetKey(backend, Harnesses.normalize(harness))
    }

    fun resumeQuota(backend: String, harness: String) {
        val target = AccountsTargetKey(backend, Harnesses.normalize(harness))
        if (paused.remove(target) && target in watched) {
            submitRpc("accounts.open", targetParams(target), target)
        }
    }

    fun setForeground(foreground: Boolean) {
        if (foreground) {
            if (this.foreground.compareAndSet(false, true) && activeTargets().isNotEmpty()) {
                scheduleSyncWatched()
            }
        } else {
            this.foreground.set(false)
            syncDirty.set(false)
        }
    }

    fun closeQuota(backend: String, harness: String) {
        val target = AccountsTargetKey(backend, Harnesses.normalize(harness))
        paused.remove(target)
        watched.remove(target)
    }

    fun logout(backend: String, harness: String) {
        if (runtime.closed.get()) throw HubException(Strings.coreHubNotRunning())
        val client = runtime.obtainClientOrThrow()
        client.call("accounts.logout", targetParams(track(backend, harness)), LOGOUT_TIMEOUT_MS)
    }

    fun logoutAsync(backend: String, harness: String, onDone: (String?) -> Unit) {
        if (runtime.closed.get()) return
        runtime.executeTracked(rpcLane) {
            val err = runCatching {
                logout(backend, harness)
            }
                .exceptionOrNull()
                ?.let { it.message?.ifBlank { null } ?: Strings.coreFailed() }
            runtime.main.post { onDone(err) }
        }
    }

    private fun track(backend: String, harness: String): AccountsTargetKey =
        AccountsTargetKey(backend, Harnesses.normalize(harness)).also { watched += it }

    private fun submitRpc(
        method: String,
        params: JsonObject = JsonObject(emptyMap()),
        syncTarget: AccountsTargetKey? = null,
    ) {
        if (runtime.closed.get()) return
        runtime.executeTracked(rpcLane) {
            val client = runtime.obtainClient() ?: return@executeTracked
            runCatching { client.call(method, params) }
                .onFailure { err ->
                    DiagLog.warn(
                        DiagTopic.App,
                        "zeta-hub 账号调用 $method 失败：${err.message ?: err.javaClass.simpleName}",
                    )
                }
            if (syncTarget != null) {
                val patch = fetchPatch(client, syncTarget)
                if (patch != null) runtime.main.post { applyPatch(syncTarget, patch) }
            }
        }
    }

    private fun submitRelayTask(block: () -> Unit) {
        if (runtime.closed.get()) return
        runtime.executeTracked(relayLane, block)
    }

    private fun runSaveRelay(
        target: AccountsTargetKey,
        draft: RelayDraft,
        create: Boolean,
    ): String? {
        val client = runtime.obtainClient() ?: return Strings.coreHubNotRunning()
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
                fetchPatch(client, target)?.let { patch ->
                    runtime.main.post { applyPatch(target, patch) }
                }
            }
            .fold(
                onSuccess = { it },
                onFailure = { it.message ?: it.javaClass.simpleName },
            )
    }

    private fun awaitRelaySaveDone(client: HubTransport, target: AccountsTargetKey): String? {
        val deadline = System.currentTimeMillis() + RELAY_OP_TIMEOUT_MS
        while (!runtime.closed.get()) {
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

    private fun runRemoveRelay(target: AccountsTargetKey, name: String): String? {
        val client = runtime.obtainClient() ?: return Strings.coreHubNotRunning()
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
                fetchPatch(client, target)?.let { patch ->
                    runtime.main.post { applyPatch(target, patch) }
                }
            }
            .fold(
                onSuccess = { it },
                onFailure = { it.message ?: it.javaClass.simpleName },
            )
    }

    private fun awaitRelayRemoveDone(
        client: HubTransport,
        target: AccountsTargetKey,
        name: String,
    ): String? {
        val deadline = System.currentTimeMillis() + RELAY_OP_TIMEOUT_MS
        while (!runtime.closed.get()) {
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
        target: AccountsTargetKey,
        draft: RelayDraft,
        existingRelay: Boolean,
    ): Result<List<RelayModel>> {
        val client =
            runtime.obtainClient() ?: return Result.failure(ServeError(Strings.coreHubNotRunning()))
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
        client: HubTransport,
        target: AccountsTargetKey,
    ): List<RelayModel> {
        val deadline = System.currentTimeMillis() + RELAY_OP_TIMEOUT_MS
        while (!runtime.closed.get()) {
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

    private fun awaitAccountsRead(
        client: HubTransport,
        target: AccountsTargetKey,
    ): HubAccountsPatch? {
        val deadline = System.currentTimeMillis() + READ_TIMEOUT_MS
        var last: HubAccountsPatch? = null
        while (!runtime.closed.get()) {
            val epoch = deltaEpoch.get()
            val raw = readAccounts(client, target) ?: return last
            val patch = decodeAccounts(raw) ?: return last
            last = patch
            if (!patch.reading || !waitNextDelta(epoch, deadline)) return last
        }
        return last
    }

    private fun waitNextDelta(seenEpoch: Long, deadline: Long): Boolean {
        val stepDeadline = (System.currentTimeMillis() + FALLBACK_POLL_MS).coerceAtMost(deadline)
        deltaLock.withLock {
            while (deltaEpoch.get() == seenEpoch && !runtime.closed.get()) {
                val remaining = stepDeadline - System.currentTimeMillis()
                if (remaining <= 0L) break
                runCatching { deltaCondition.await(remaining, TimeUnit.MILLISECONDS) }
            }
        }
        return !runtime.closed.get() && System.currentTimeMillis() < deadline
    }

    private fun notifyDeltaSignal() {
        deltaEpoch.incrementAndGet()
        deltaLock.withLock { deltaCondition.signalAll() }
    }

    private fun scheduleSyncWatched() {
        if (runtime.closed.get() || !foreground.get() || activeTargets().isEmpty()) return
        syncDirty.set(true)
        if (!syncScheduled.compareAndSet(false, true)) return
        if (!runtime.executeTracked(rpcLane, ::drainSyncWatched)) {
            syncScheduled.set(false)
        }
    }

    private fun drainSyncWatched() {
        try {
            while (
                !runtime.closed.get() && foreground.get() && syncDirty.compareAndSet(true, false)
            ) {
                val client = runtime.binding.client ?: return
                for (target in activeTargets()) {
                    if (runtime.closed.get() || !foreground.get()) return
                    val patch = fetchPatch(client, target) ?: continue
                    runtime.main.post { applyPatch(target, patch) }
                }
            }
        } finally {
            syncScheduled.set(false)
            if (
                syncDirty.get() &&
                    !runtime.closed.get() &&
                    foreground.get() &&
                    activeTargets().isNotEmpty()
            ) {
                scheduleSyncWatched()
            }
        }
    }

    private fun activeTargets(): List<AccountsTargetKey> = watched.filter { it !in paused }

    private fun fetchPatch(client: HubTransport, target: AccountsTargetKey): HubAccountsPatch? =
        readAccounts(client, target)?.let(::decodeAccounts)

    private fun decodeAccounts(raw: JsonObject): HubAccountsPatch? = runCatching {
        HubAccountsDecoder.decode(raw)
    }
        .onFailure { err -> DiagLog.warn(DiagTopic.App, "zeta-hub 账号页的应答格式不对：${err.message}") }
        .getOrNull()

    private fun readAccounts(client: HubTransport, target: AccountsTargetKey): JsonObject? =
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

    private fun applyPatch(target: AccountsTargetKey, patch: HubAccountsPatch) {
        val store = accounts ?: return
        val knownBackends = deviceSettings?.backends
        if (runtime.closed.get() || (knownBackends != null && target.backend !in knownBackends)) {
            return
        }
        store.accounts(target.backend, target.harness).applyHubPatch(patch)
        store.quota(target.backend, target.harness).applyHubPatch(patch)
    }

    private fun targetParams(target: AccountsTargetKey): JsonObject = buildJsonObject {
        putTarget(target)
    }

    private fun relayDraftParams(target: AccountsTargetKey, draft: RelayDraft): JsonObject =
        buildJsonObject {
            putTarget(target)
            put("name", draft.name.trim())
            put("base_url", draft.baseUrl.trim())
            put("key", draft.key)
            put("model", draft.model.trim())
        }

    private fun JsonObjectBuilder.putTarget(target: AccountsTargetKey) {
        put("id", target.backend)
        put("harness", target.harness)
    }

    companion object {
        private const val RELAY_OP_TIMEOUT_MS = 60_000L
        private const val LOGOUT_TIMEOUT_MS = 150_000L
        private const val READ_TIMEOUT_MS = 60_000L
        private const val FALLBACK_POLL_MS = 2_000L
    }
}
